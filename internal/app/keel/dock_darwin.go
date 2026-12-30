//go:build darwin && !ios

package keeldesktop

import (
	"runtime"

	"github.com/ebitengine/purego/objc"
)

// Gio registers the class during package initialization and assigns its
// instance to NSApplication in appMain. Add the optional method before that
// assignment, without replacing the delegate or its launch and URL handlers.
func installDockReopen(show func()) bool {
	return addDockReopen(objc.GetClass("GioAppDelegate"), show)
}

func addDockReopen(delegate objc.Class, show func()) bool {
	if delegate == 0 {
		return false
	}
	// Objective-C BOOL is signed char on Intel macOS and bool on Apple Silicon.
	types := "B@:@B"
	if runtime.GOARCH == "amd64" {
		types = "c@:@c"
	}
	sel := objc.RegisterName("applicationShouldHandleReopen:hasVisibleWindows:")
	return delegate.AddMethod(sel, objc.NewIMP(func(_ objc.ID, _ objc.SEL, _ objc.ID, visible uintptr) uintptr {
		// core.Update also invalidates Gio windows. On the AppKit thread
		// that can deliver events inline while Keel holds its queue lock.
		// Only post from a goroutine; trayAction keeps UI work on the queue.
		go show()
		// Preserve normal AppKit ordering for visible windows. When closed,
		// the queued action recreates the native window itself.
		return visible & 1
	}), types)
}
