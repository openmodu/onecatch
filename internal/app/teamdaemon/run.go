// Package teamdaemon runs the local team scheduler without a window.
package teamdaemon

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/openmodu/onecatch/internal/app/headless"
	"github.com/openmodu/onecatch/internal/repo/localstore"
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
	service, err := headless.Open(ctx, store)
	if err != nil {
		return err
	}
	defer service.Close()
	closeReplies, err := service.ServeTeamReplies(ctx)
	if err != nil {
		return err
	}
	defer closeReplies()
	service.StartDaemonScheduler()
	<-ctx.Done()
	return nil
}
