//go:build ios

package mobile

/*
#cgo LDFLAGS: -framework CoreGraphics -framework UIKit
#include <stdlib.h>
extern int onecatchTablet(void);
extern char *onecatchTimezone(int *offset);
extern int onecatchSymbol(const char *name, int pixels, void *rgba);
*/
import "C"

import (
	"image"
	"image/color"
	"image/draw"
	"time"
	_ "time/tzdata"
	"unsafe"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
)

func syncLocalTimezone() {
	var offset C.int
	name := C.onecatchTimezone(&offset)
	defer C.free(unsafe.Pointer(name))
	id := C.GoString(name)
	loc, err := time.LoadLocation(id)
	if id == "" || err != nil {
		loc = time.FixedZone(id, int(offset))
	}
	time.Local = loc
}

func platformIsPad() bool { return C.onecatchTablet() != 0 }

func platformPalette(p mobilePalette) mobilePalette {
	if !platformIsPad() {
		return p
	}
	if p.dark {
		p.canvas, p.surface, p.subtle = theme.RGB(0x101012), theme.RGB(0x242426), theme.RGB(0x1c1c1e)
		p.seam, p.subtleHover = theme.RGB(0x38383a), theme.RGB(0x333336)
		p.muted, p.faint = theme.RGB(0xb3b3ba), theme.RGB(0x9999a2)
	} else {
		p.canvas, p.subtle, p.subtleHover = theme.RGB(0xffffff), theme.RGB(0xf3f3f7), theme.RGB(0xe5e5ea)
		p.seam, p.border = theme.RGB(0xe2e2e7), theme.RGB(0xd1d1d6)
		p.muted, p.faint = theme.RGB(0x606066), theme.RGB(0x707078)
		p.accentSoft = theme.RGB(0xd8ebe9)
	}
	return p
}

var systemSymbols = map[string]string{
	"panel-left-open": "sidebar.left", "panel-left-close": "sidebar.left", "square-pen": "square.and.pencil",
	"chart-no-axes-column": "chart.bar", "sun-moon": "circle.lefthalf.filled", "refresh-cw": "arrow.clockwise",
	"ellipsis": "ellipsis", "plus": "plus", "chevron-down": "chevron.down", "chevron-right": "chevron.right",
	"paperclip": "paperclip", "arrow-up": "arrow.up", "folder": "folder",
	"x": "xmark", "lock": "lock", "shield-check": "checkmark.shield", "shield-alert": "exclamationmark.shield",
}

type symbolKey struct {
	name string
	size float32
	tint color.NRGBA
}

// Only used with fixed toolbar sizes and palette colors, under the frame lock.
var symbols = map[symbolKey]*kit.ImageView{}

func tabletIcon(cx *el.Context, name string, size float32, tint color.NRGBA) el.Element {
	key := symbolKey{name, size, tint}
	view, ok := symbols[key]
	if !ok {
		if system := systemSymbols[name]; system != "" {
			symbol := C.CString(system)
			defer C.free(unsafe.Pointer(symbol))
			px := int(size * 3)
			img := image.NewRGBA(image.Rect(0, 0, px, px))
			if C.onecatchSymbol(symbol, C.int(px), unsafe.Pointer(&img.Pix[0])) != 0 {
				draw.DrawMask(img, img.Bounds(), image.NewUniform(tint), image.Point{}, img, image.Point{}, draw.Src)
				view = kit.Image(img, "").Size(size, size)
			}
		}
		symbols[key] = view
	}
	if view == nil {
		return assets.Lucide(cx, name, size, tint)
	}
	return view.Render(cx)
}
