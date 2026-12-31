package teamdaemon

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/openmodu/onecatch/internal/repo/localstore"
	"github.com/openmodu/onecatch/internal/service/teamengine"
)

// Doctor checks the same runtime that serves the desktop and paired phones.
func Doctor(ctx context.Context, args []string, out, stderr io.Writer) error {
	flags := flag.NewFlagSet("team-doctor", flag.ContinueOnError)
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
	return teamengine.New(paths.Root).Run(ctx, []string{"doctor"}, out, stderr)
}
