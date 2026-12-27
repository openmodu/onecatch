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

type hyprlandWorkspace struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type hyprlandClient struct {
	Address   string            `json:"address"`
	PID       int               `json:"pid"`
	Title     string            `json:"title"`
	Floating  bool              `json:"floating"`
	Workspace hyprlandWorkspace `json:"workspace"`
}

func isValidHyprlandAddress(addr string) bool {
	if !strings.HasPrefix(addr, "0x") || len(addr) <= 2 {
		return false
	}
	for _, r := range addr[2:] {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

// selectHyprlandClient picks this process's main window from `hyprctl -j
// clients`, preferring exact title match ("OneCatch") when helper windows such
// as Settings or Detached Workbench are also open.
func selectHyprlandClient(raw []byte, pid int, title string) (hyprlandClient, bool) {
	var clients []hyprlandClient
	if json.Unmarshal(raw, &clients) != nil {
		return hyprlandClient{}, false
	}
	var fallback hyprlandClient
	hasFallback := false
	for _, c := range clients {
		if c.PID != pid || !isValidHyprlandAddress(strings.TrimSpace(c.Address)) {
			continue
		}
		c.Address = strings.TrimSpace(c.Address)
		if c.Title == title {
			return c, true
		}
		if !hasFallback {
			fallback, hasFallback = c, true
		}
	}
	return fallback, hasFallback
}

func activeHyprlandWorkspaceID(ctx context.Context) int {
	out, err := runCompositorCmd(ctx, "hyprctl", "-j", "activeworkspace")
	if err != nil {
		return 0
	}
	var ws hyprlandWorkspace
	if json.Unmarshal(out, &ws) != nil || ws.ID < 1 {
		return 0
	}
	return ws.ID
}

func hyprlandFocusLua(target string, moveToWorkspace int) string {
	var b strings.Builder
	fmt.Fprintf(&b, `function() local w = hl.get_window("%s"); if not w then return end; `, target)
	if moveToWorkspace >= 1 {
		fmt.Fprintf(&b, `hl.dispatch(hl.dsp.window.move({ workspace = "%d", window = w })); `, moveToWorkspace)
	}
	b.WriteString(`hl.dispatch(hl.dsp.focus({ window = w })); if w.floating then hl.dispatch(hl.dsp.window.alter_zorder({ mode = "top", window = w })) end end`)
	return b.String()
}

func focusHyprlandWindow(pid int, title string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	target := fmt.Sprintf("pid:%d", pid)
	floating := false
	moveToWorkspace := 0
	if out, err := runCompositorCmd(ctx, "hyprctl", "-j", "clients"); err == nil {
		if client, ok := selectHyprlandClient(out, pid, title); ok {
			target = "address:" + client.Address
			floating = client.Floating
			if client.Workspace.ID < 0 || strings.HasPrefix(client.Workspace.Name, "special:") {
				moveToWorkspace = activeHyprlandWorkspaceID(ctx)
			}
		}
	}
	// Hyprland 0.57+ uses Lua dispatchers (`hl.dsp.*`) and requires explicit
	// `alter_zorder({ mode = "top" })` to raise floating windows above peers.
	if out, err := runCompositorCmd(ctx, "hyprctl", "dispatch", hyprlandFocusLua(target, moveToWorkspace)); err == nil && strings.TrimSpace(string(out)) == "ok" {
		return
	}
	// Fallback for classic Hyprland (< 0.57) string dispatchers.
	if moveToWorkspace >= 1 {
		_, _ = runCompositorCmd(ctx, "hyprctl", "dispatch", "movetoworkspace", fmt.Sprintf("%d,%s", moveToWorkspace, target))
	}
	_, _ = runCompositorCmd(ctx, "hyprctl", "dispatch", "focuswindow", target)
	if floating {
		_, _ = runCompositorCmd(ctx, "hyprctl", "dispatch", "alterzorder", "top,"+target)
	}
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
