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

func TestSelectHyprlandAddressPrefersMainWindow(t *testing.T) {
	raw := []byte(`[
		{"address":"0x111","pid":999,"title":"OneCatch"},
		{"address":"0x222","pid":4242,"title":"设置"},
		{"address":"0x333","pid":4242,"title":"OneCatch"}
	]`)
	if got := selectHyprlandAddress(raw, 4242, "OneCatch"); got != "0x333" {
		t.Fatalf("address = %q, want 0x333", got)
	}
	if got := selectHyprlandAddress(raw, 4242, "Other"); got != "0x222" {
		t.Fatalf("fallback address = %q, want 0x222", got)
	}
	if got := selectHyprlandAddress(raw, 1234, "OneCatch"); got != "" {
		t.Fatalf("unexpected address for missing pid: %q", got)
	}
}

func TestFocusHyprlandAndSwayCommands(t *testing.T) {
	origCmd := runCompositorCmd
	defer func() { runCompositorCmd = origCmd }()

	var calls [][]string
	runCompositorCmd = func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		if name == "hyprctl" && len(args) == 2 && args[0] == "-j" && args[1] == "clients" {
			return []byte(`[{"address":"0xabc","pid":777,"title":"OneCatch"}]`), nil
		}
		return nil, nil
	}
	focusHyprlandWindow(777, "OneCatch")
	if len(calls) != 2 || !slices.Equal(calls[1], []string{"hyprctl", "dispatch", "focuswindow", "address:0xabc"}) {
		t.Fatalf("hyprland calls = %#v", calls)
	}

	calls = nil
	runCompositorCmd = func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		if name == "hyprctl" && len(args) == 2 && args[0] == "-j" {
			return nil, errors.New("clients unavailable")
		}
		return nil, nil
	}
	focusHyprlandWindow(777, "OneCatch")
	if len(calls) != 2 || !slices.Equal(calls[1], []string{"hyprctl", "dispatch", "focuswindow", "pid:777"}) {
		t.Fatalf("hyprland fallback calls = %#v", calls)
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
