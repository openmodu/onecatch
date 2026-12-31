// Package teamdaemon runs the managed Team Hub server without a window.
package teamdaemon

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/openmodu/onecatch/internal/repo/localstore"
	"github.com/openmodu/onecatch/internal/service/teamengine"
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
	paths, err := localstore.ResolvePaths(*root)
	if err != nil {
		return err
	}
	restore, err := daemonScratch(ctx, paths.Root)
	if err != nil {
		return err
	}
	defer restore()
	return teamengine.New(paths.Root).Run(ctx, []string{"start"}, io.Discard, stderr)
}
