package keeldesktop

import (
	"context"
	"os/exec"
	"runtime"
	"time"
)

// The command receives only a fixed local title. No event payload, task
// contents, credentials or user-supplied script reaches another process.
func teamSystemNotice(parent context.Context, title string) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		_ = exec.CommandContext(ctx, "/usr/bin/osascript", "-e", `on run argv
 display notification (item 1 of argv) with title "OneCatch · 自主团队"
end run`, title).Run()
	case "linux":
		_ = exec.CommandContext(ctx, "notify-send", "--app-name=OneCatch", "OneCatch · 自主团队", title).Run()
	}
}
func (a *app) teamWatching() bool { return a.teamHome() || a.ui.Preferences.TeamNotifications }
