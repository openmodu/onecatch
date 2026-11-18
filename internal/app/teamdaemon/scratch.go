package teamdaemon

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/openmodu/onecatch/internal/repo/workspacelock"
)

// Keep child CLI scratch separate from the user's system temp directory. Only
// reap our own expired, unleased directories after an unclean shutdown.
func daemonScratch(ctx context.Context, root string) (func(), error) {
	base := filepath.Join(root, "team-scratch")
	if err := os.MkdirAll(base, 0700); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil, err
	}
	locks := workspacelock.New(filepath.Join(root, "locks"))
	pattern := regexp.MustCompile(`^session-[0-9]+$`)
	for _, entry := range entries {
		if !entry.IsDir() || !pattern.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil || time.Since(info.ModTime()) < 7*24*time.Hour {
			continue
		}
		path := filepath.Join(base, entry.Name())
		release, err := locks.Acquire(ctx, "scratch-"+entry.Name(), path, "team-daemon")
		if err == nil {
			os.RemoveAll(path)
			release()
		}
	}
	dir, err := os.MkdirTemp(base, "session-")
	if err != nil {
		return nil, err
	}
	release, err := locks.Acquire(ctx, "scratch-"+filepath.Base(dir), dir, "team-daemon")
	if err != nil {
		return nil, err
	}
	// Go's Unix subprocesses inherit TMPDIR; Windows honors TMP and TEMP.
	keys := []string{"TMPDIR", "TMP", "TEMP"}
	old := map[string]*string{}
	restore := func() {
		for k, v := range old {
			if v == nil {
				os.Unsetenv(k)
			} else {
				os.Setenv(k, *v)
			}
		}
		os.RemoveAll(dir)
		release()
	}
	for _, k := range keys {
		if v, ok := os.LookupEnv(k); ok {
			old[k] = &v
		} else {
			old[k] = nil
		}
		if err := os.Setenv(k, dir); err != nil {
			restore()
			return nil, err
		}
	}
	return restore, nil
}
