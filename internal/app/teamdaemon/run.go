// Package teamdaemon runs the local team scheduler without a window.
package teamdaemon

import (
	"context"
	"flag"
	"fmt"
	gitrepo "github.com/openmodu/onecatch/internal/repo/git"
	"github.com/openmodu/onecatch/internal/repo/localstore"
	"github.com/openmodu/onecatch/internal/repo/workspacelock"
	"github.com/openmodu/onecatch/internal/service/desktop"
	workflow "github.com/openmodu/onecatch/internal/usecase/workflows"
	"io"
)

func Run(ctx context.Context, args []string, stderr io.Writer) error {
	flags := flag.NewFlagSet("team-daemon", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("data-dir", "", "OneCatch data directory")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	store, err := localstore.OpenStore(*root)
	if err != nil {
		return err
	}
	restore, err := daemonScratch(ctx, store.Data.Paths.Root)
	if err != nil {
		store.Close()
		return err
	}
	defer restore()
	runtimes, err := desktop.NewRuntimeRegistry(store.Data.Paths.Root)
	if err != nil {
		store.Close()
		return err
	}
	git := gitrepo.New("")
	engine := workflow.NewUsecase(store.Repos.Tasks, store.Repos.Workflows, runtimes, workspacelock.New(store.Data.Paths.Locks), git)
	service := desktop.NewService(store, engine, runtimes, git)
	defer service.Close()
	if err := service.InitializeSettings(ctx); err != nil {
		return err
	}
	if err := service.EnsureBuiltinDefinitions(ctx); err != nil {
		return err
	}
	closeReplies, err := service.ServeTeamReplies(ctx)
	if err != nil {
		return err
	}
	defer closeReplies()
	service.StartDaemonScheduler()
	<-ctx.Done()
	return nil
}
