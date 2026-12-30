//go:build darwin && !ios

package keeldesktop

import (
	"fmt"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
)

func TestTrayDockReopen(t *testing.T) {
	base := objc.GetClass("GioAppDelegate")
	if base == 0 {
		t.Fatal("Keel did not register its application delegate")
	}
	// A private subclass exercises native dispatch without altering the app.
	class, err := objc.RegisterClass(fmt.Sprintf("OneCatchDockTest%d", time.Now().UnixNano()), base, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// An unbuffered queue models a blocked redraw. AppKit must get its
	// return value before the window goroutine can consume the update.
	updates := make(chan func())
	stop := make(chan struct{})
	defer close(stop)
	a := &app{}
	a.postUpdate = func(fn func()) {
		select {
		case updates <- fn:
		case <-stop:
		}
	}
	calls := 0
	if !addDockReopen(class, a.trayAction(func() { calls++ })) {
		t.Fatal("failed to register Dock callback")
	}
	delegate := objc.ID(class).Send(objc.RegisterName("new"))
	defer delegate.Send(objc.RegisterName("release"))
	sel := objc.RegisterName("applicationShouldHandleReopen:hasVisibleWindows:")
	var pending []func()
	for _, visible := range []uintptr{0, 1} {
		returned := make(chan uintptr, 1)
		go func() {
			returned <- objc.Send[uintptr](delegate, sel, objc.ID(0), visible)
		}()
		select {
		case got := <-returned:
			if got&1 != visible {
				t.Fatalf("default handling = %d, visible = %d", got, visible)
			}
		case <-time.After(time.Second):
			t.Fatal("Dock callback blocked on UI invalidation")
		}
		select {
		case fn := <-updates:
			pending = append(pending, fn)
		case <-time.After(time.Second):
			t.Fatal("Dock reopen did not post a UI update")
		}
	}
	if calls != 0 || len(pending) != 2 {
		t.Fatal("Dock must marshal both reopen events to the UI thread")
	}
	pending[0]()
	a.closed = true
	pending[1]()
	if calls != 1 {
		t.Fatal("reopen must ignore requests queued before quit")
	}
}
