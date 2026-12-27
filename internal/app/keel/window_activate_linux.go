//go:build linux && !android

package keeldesktop

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

var (
	linuxEnv         = os.Getenv
	linuxPID         = os.Getpid
	runCompositorCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).Output()
	}
)

type hyprlandClient struct {
	Address string `json:"address"`
	PID     int    `json:"pid"`
	Title   string `json:"title"`
}

// selectHyprlandAddress picks this process's main window address from
// `hyprctl -j clients`, preferring exact title match ("OneCatch") when helper
// windows such as Settings or Detached Workbench are also open.
func selectHyprlandAddress(raw []byte, pid int, title string) string {
	var clients []hyprlandClient
	if json.Unmarshal(raw, &clients) != nil {
		return ""
	}
	fallback := ""
	for _, c := range clients {
		if c.PID != pid || strings.TrimSpace(c.Address) == "" {
			continue
		}
		if c.Title == title {
			return c.Address
		}
		if fallback == "" {
			fallback = c.Address
		}
	}
	return fallback
}

func focusHyprlandWindow(pid int, title string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	target := fmt.Sprintf("pid:%d", pid)
	if out, err := runCompositorCmd(ctx, "hyprctl", "-j", "clients"); err == nil {
		if addr := selectHyprlandAddress(out, pid, title); addr != "" {
			target = "address:" + addr
		}
	}
	_, _ = runCompositorCmd(ctx, "hyprctl", "dispatch", "focuswindow", target)
}

func focusSwayWindow(pid int) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _ = runCompositorCmd(ctx, "swaymsg", fmt.Sprintf("[pid=%d] focus", pid))
}

// raiseMainWindow brings an already-open main window to the foreground on Linux.
// Keel's Wayland backend ignores system.ActionRaise (no-op in os_wayland.go),
// and SNI tray clicks do not supply an xdg-activation token. Use compositor
// focus commands on Hyprland/Sway, xdg-activation when a token is available,
// and native surface reopen on other Wayland compositors so clicking "显示
// OneCatch" reliably raises the window without losing UI state.
func (a *app) raiseMainWindow(token string) {
	if a.window == nil || a.window.Closed() {
		return
	}
	wayland := a.window.WaylandDisplay() != nil || linuxEnv("WAYLAND_DISPLAY") != ""
	if !wayland {
		if token != "" {
			a.window.Activate(token)
		} else {
			a.window.Raise()
		}
		return
	}
	if token != "" {
		a.window.Activate(token)
	}
	if linuxEnv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		pid := linuxPID()
		go focusHyprlandWindow(pid, "OneCatch")
		return
	}
	if linuxEnv("SWAYSOCK") != "" {
		pid := linuxPID()
		go focusSwayWindow(pid)
		return
	}
	if token != "" {
		return
	}
	// Generic Wayland fallback: reopen the top-level surface reusing a.tray.root
	// so the compositor maps it on the active workspace without losing scroll or
	// draft state.
	if a.tray.icon != nil {
		old := a.window
		a.window = nil
		a.openMainWindow()
		old.Close()
		return
	}
	a.window.Raise()
}
