//go:build !ios

package mobile

import (
	"image/color"

	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
)

func platformIsPad() bool                           { return false }
func platformPalette(p mobilePalette) mobilePalette { return p }
func tabletIcon(cx *el.Context, name string, size float32, tint color.NRGBA) el.Element {
	return assets.Lucide(cx, name, size, tint)
}
