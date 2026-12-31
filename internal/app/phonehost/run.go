// Package phonehost serves OneCatch projects to mobile clients without a window.
package phonehost

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/openmodu/onecatch/internal/app/headless"
	"github.com/openmodu/onecatch/internal/repo/localstore"
	repoworkflows "github.com/openmodu/onecatch/internal/repo/workflows"
	"github.com/openmodu/onecatch/internal/service/desktop"
	"github.com/openmodu/onecatch/internal/service/desktop/runstate"
	"github.com/openmodu/onecatch/internal/service/desktop/runstream"
	"github.com/openmodu/onecatch/internal/service/worker/hosting"
)

func Run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("data-dir", "", "OneCatch data directory (default ~/.onecatch)")
	pair := flags.Bool("pair", false, "issue a one-time phone pairing code")
	port := flags.Int("port", hosting.DefaultPort, "HTTPS port on all interfaces")
	var projects []string
	flags.Func("project", "add a local directory (repeatable); all visible projects in the data directory are shared", func(path string) error {
		if strings.TrimSpace(path) == "" {
			return fmt.Errorf("empty project path")
		}
		projects = append(projects, path)
		return nil
	})
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q (use --project PATH)", flags.Arg(0))
	}
	if *port < 1 || *port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	store, err := localstore.OpenStore(*root)
	if err != nil {
		return err
	}
	// Install the notifier before Open captures the workflow repository.
	states := runstate.NewHub()
	defer states.Close()
	store.Repos.Workflows = repoworkflows.WithNotifier(store.Repos.Workflows, states)
	service, err := headless.Open(ctx, store)
	if err != nil {
		return err
	}
	defer service.Close()
	service.SetRunStateHub(states)
	service.SetRunStreamHub(runstream.NewHub())
	service.StartConfiguredTeamEngine()
	if err := addProjects(ctx, service, projects); err != nil {
		return err
	}
	host := service.NewPhoneHost(*port)
	status, err := host.Start(ctx)
	if err != nil {
		return err
	}
	defer host.Stop(context.Background())
	fmt.Fprintf(stdout, "Serving all visible projects from %s on HTTPS port %d\n", service.DataRoot(), status.Port)
	for _, addr := range status.Addresses {
		fmt.Fprintln(stdout, addr)
	}
	if len(status.Addresses) == 0 {
		fmt.Fprintf(stdout, "Use https://<LAN-IP>:%d on your phone\n", status.Port)
	}
	fmt.Fprintln(stdout, "Certificate SHA-256:", status.Fingerprint)
	if *pair {
		code, err := host.Pair()
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Pairing code: %s (expires %s)\n", code.Code, code.ExpiresAt.Local().Format(time.RFC3339))
	}
	<-ctx.Done()
	return nil
}

// Re-adding a project on restart must preserve its name and worktree settings.
func addProjects(ctx context.Context, service *desktop.Service, paths []string) error {
	existing, err := service.ListWorkspaces(ctx)
	if err != nil {
		return err
	}
	known := make(map[string]bool)
	for _, w := range existing {
		if w.RemoteFS == nil {
			known[w.Path] = true
		}
	}
	for _, path := range paths {
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		resolved, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return err
		}
		if known[resolved] {
			continue
		}
		w, err := service.AddWorkspace(ctx, desktop.AddWorkspaceInput{Path: resolved})
		if err != nil {
			return fmt.Errorf("add project %q: %w", path, err)
		}
		known[w.Path] = true
	}
	return nil
}
