//go:build linux && !android

package keeldesktop

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/dyike/keel/ui/window"
)

func TestSingleInstanceHandoffAndReacquire(t *testing.T) {
	root := t.TempDir()
	first, handedOff, err := acquireSingleInstance(root)
	if err != nil || handedOff || first == nil {
		t.Fatalf("first acquire: inst=%v handedOff=%v err=%v", first, handedOff, err)
	}
	defer first.Close()

	// Separate data directory (e.g. candidate/test client) stays independent.
	otherRoot := t.TempDir()
	other, otherHandedOff, err := acquireSingleInstance(otherRoot)
	if err != nil || otherHandedOff || other == nil {
		t.Fatalf("independent root acquire: inst=%v handedOff=%v err=%v", other, otherHandedOff, err)
	}
	_ = other.Close()

	// A wakeup arriving before setHandler is buffered and delivered once set.
	t.Setenv("XDG_ACTIVATION_TOKEN", "wayland-token-early")
	second, handedOff, err := acquireSingleInstance(root)
	if err != nil || !handedOff || second != nil {
		t.Fatalf("second acquire should hand off: inst=%v handedOff=%v err=%v", second, handedOff, err)
	}
	received := make(chan string, 2)
	first.setHandler(func(token string) { received <- token })
	select {
	case got := <-received:
		if got != "wayland-token-early" {
			t.Fatalf("buffered token = %q, want wayland-token-early", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for buffered wakeup")
	}

	// A subsequent launch delivers its activation token immediately.
	t.Setenv("XDG_ACTIVATION_TOKEN", "wayland-token-live")
	third, handedOff, err := acquireSingleInstance(root)
	if err != nil || !handedOff || third != nil {
		t.Fatalf("third acquire should hand off: inst=%v handedOff=%v err=%v", third, handedOff, err)
	}
	select {
	case got := <-received:
		if got != "wayland-token-live" {
			t.Fatalf("live token = %q, want wayland-token-live", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for live wakeup")
	}

	// Closing the primary releases the lock and socket for the next launch.
	if err := first.Close(); err != nil {
		t.Fatalf("close primary: %v", err)
	}
	reacquired, handedOff, err := acquireSingleInstance(root)
	if err != nil || handedOff || reacquired == nil {
		t.Fatalf("reacquire after close: inst=%v handedOff=%v err=%v", reacquired, handedOff, err)
	}
	_ = reacquired.Close()
}

func TestSelectHyprlandClientPrefersMainWindow(t *testing.T) {
	raw := []byte(`[
		{"address":"0x111","pid":999,"title":"OneCatch","floating":true},
		{"address":"0x222","pid":4242,"title":"设置","floating":true},
		{"address":"0x333","pid":4242,"title":"OneCatch","floating":true,"workspace":{"id":31,"name":"31"}}
	]`)
	client, ok := selectHyprlandClient(raw, 4242, "OneCatch")
	if !ok || client.Address != "0x333" || !client.Floating || client.Workspace.ID != 31 {
		t.Fatalf("client = %+v ok=%v, want 0x333 floating ws=31", client, ok)
	}
	fallback, ok := selectHyprlandClient(raw, 4242, "Other")
	if !ok || fallback.Address != "0x222" {
		t.Fatalf("fallback = %+v ok=%v, want 0x222", fallback, ok)
	}
	if _, ok := selectHyprlandClient(raw, 1234, "OneCatch"); ok {
		t.Fatal("unexpected match for missing pid")
	}
}

func TestFocusHyprlandAndSwayCommands(t *testing.T) {
	origCmd := runCompositorCmd
	defer func() { runCompositorCmd = origCmd }()

	// Hyprland 0.57+ Lua path (including minimized special workspace restore + floating z-order raise).
	var calls [][]string
	runCompositorCmd = func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		if name == "hyprctl" && len(args) == 2 && args[0] == "-j" && args[1] == "clients" {
			return []byte(`[{"address":"0xabc","pid":777,"title":"OneCatch","floating":true,"workspace":{"id":-98,"name":"special:minimized"}}]`), nil
		}
		if name == "hyprctl" && len(args) == 2 && args[0] == "-j" && args[1] == "activeworkspace" {
			return []byte(`{"id":31,"name":"31"}`), nil
		}
		return []byte("ok\n"), nil
	}
	focusHyprlandWindow(777, "OneCatch")
	wantLua := hyprlandFocusLua("address:0xabc", 31)
	if len(calls) != 3 || !slices.Equal(calls[2], []string{"hyprctl", "dispatch", wantLua}) {
		t.Fatalf("hyprland lua calls = %#v", calls)
	}

	// Classic Hyprland (< 0.57) fallback when Lua dispatcher is rejected.
	calls = nil
	runCompositorCmd = func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		if name == "hyprctl" && len(args) == 2 && args[0] == "-j" && args[1] == "clients" {
			return []byte(`[{"address":"0xdef","pid":777,"title":"OneCatch","floating":true,"workspace":{"id":31,"name":"31"}}]`), nil
		}
		if name == "hyprctl" && len(args) == 2 && args[0] == "dispatch" {
			return []byte("Invalid dispatcher\n"), nil
		}
		return []byte("ok\n"), nil
	}
	focusHyprlandWindow(777, "OneCatch")
	if len(calls) != 4 ||
		!slices.Equal(calls[2], []string{"hyprctl", "dispatch", "focuswindow", "address:0xdef"}) ||
		!slices.Equal(calls[3], []string{"hyprctl", "dispatch", "alterzorder", "top,address:0xdef"}) {
		t.Fatalf("hyprland classic fallback calls = %#v", calls)
	}

	// Clients query failure falls back to pid target.
	calls = nil
	runCompositorCmd = func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		if name == "hyprctl" && len(args) == 2 && args[0] == "-j" {
			return nil, errors.New("clients unavailable")
		}
		return []byte("ok\n"), nil
	}
	focusHyprlandWindow(777, "OneCatch")
	if len(calls) != 2 || !slices.Equal(calls[1], []string{"hyprctl", "dispatch", hyprlandFocusLua("pid:777", 0)}) {
		t.Fatalf("hyprland pid fallback calls = %#v", calls)
	}

	calls = nil
	focusSwayWindow(888)
	if len(calls) != 1 || !slices.Equal(calls[0], []string{"swaymsg", "[pid=888] focus"}) {
		t.Fatalf("sway calls = %#v", calls)
	}
}

func TestMainWindowClosedForIgnoresReplacedWindow(t *testing.T) {
	a := conversationFixture(t)
	a.tray.icon = &testTrayIcon{}
	oldWin := new(window.Window)
	newWin := new(window.Window)
	a.window = newWin
	a.mainWindowClosedFor(oldWin)
	if a.window != newWin {
		t.Fatal("stale OnClose cleared the newly opened window")
	}
	a.mainWindowClosedFor(newWin)
	if a.window != nil {
		t.Fatal("active window OnClose did not clear a.window")
	}
}
