//go:build !android

package mobile

import "github.com/dyike/keel/ui/window"

func syncLocalTimezone() {
	window.SyncLocalTimezone()
}
