//go:build ios

package mobile

import (
	"image/color"

	"github.com/dyike/keel/ui/window"
)

func syncSystemBars(_ *window.Window, _ color.NRGBA) {
	appearance := window.AppearanceLight
	if ui.dark {
		appearance = window.AppearanceDark
	}
	_ = window.SetNativeAppearance(appearance)
}
