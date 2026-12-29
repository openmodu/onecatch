//go:build !android && !ios

package mobile

import (
	"image/color"

	"github.com/dyike/keel/ui/window"
)

func syncSystemBars(*window.Window, color.NRGBA) {}
