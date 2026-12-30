package mobile

import (
	"image"
	"image/color"
	"image/draw"
	"runtime"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
)

func platformIsPad() bool { return window.IsTablet() }

func platformPalette(p mobilePalette) mobilePalette {
	if !platformIsPad() {
		return p
	}
	if p.dark {
		p.canvas, p.surface, p.subtle = theme.RGB(0x101012), theme.RGB(0x242426), theme.RGB(0x1c1c1e)
		p.seam, p.subtleHover = theme.RGB(0x38383a), theme.RGB(0x333336)
		p.muted, p.faint = theme.RGB(0xb3b3ba), theme.RGB(0x9999a2)
	} else {
		p.canvas, p.surface, p.subtle, p.subtleHover = theme.RGB(0xf7f7f9), theme.RGB(0xffffff), theme.RGB(0xefeff4), theme.RGB(0xe5e5ea)
		p.seam, p.border = theme.RGB(0xe2e2e8), theme.RGB(0xd1d1d6)
		p.muted, p.faint = theme.RGB(0x606066), theme.RGB(0x707078)
		p.accentSoft = theme.RGB(0xd8ebe9)
	}
	return p
}

var systemSymbols = map[string]string{
	"panel-left-open": "sidebar.left", "panel-left-close": "sidebar.left", "square-pen": "square.and.pencil",
	"chart-no-axes-column": "chart.bar", "sun-moon": "circle.lefthalf.filled", "refresh-cw": "arrow.clockwise",
	"ellipsis": "ellipsis", "plus": "plus", "chevron-down": "chevron.down", "chevron-up": "chevron.up", "chevron-right": "chevron.right",
	"chevron-left": "chevron.left", "paperclip": "paperclip", "arrow-up": "arrow.up", "folder": "folder",
	"x": "xmark", "lock": "lock", "shield-check": "checkmark.shield", "shield-alert": "exclamationmark.shield",
	"monitor": "desktopcomputer", "users-round": "person.2", "sparkles": "sparkles",
	"message-square": "bubble.left.and.bubble.right", "file-text": "doc.text", "list-tree": "list.bullet.indent",
	"blocks": "number", "check": "checkmark", "clock": "clock", "triangle-alert": "exclamationmark.triangle", "search": "magnifyingglass",
}

type symbolKey struct {
	name string
	size float32
	tint color.NRGBA
}

// Only used with fixed toolbar sizes and palette colors, under the frame lock.
var symbols = map[symbolKey]*kit.ImageView{}

func loadTabletSymbol(name string, pixels int) (image.Image, bool) {
	if runtime.GOOS == "ios" {
		// Keel v0.6.22 creates an NSAutoreleasePool and drains it on return.
		// The goroutine must stay on the pool's thread across PNG decoding.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
	}
	return window.SystemSymbol(name, pixels)
}

func tabletIcon(cx *el.Context, name string, size float32, tint color.NRGBA) el.Element {
	key := symbolKey{name, size, tint}
	view, ok := symbols[key]
	if !ok {
		if system := systemSymbols[name]; system != "" {
			if mask, ok := loadTabletSymbol(system, int(size*3)); ok && mask != nil {
				b := mask.Bounds()
				tinted := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
				draw.DrawMask(tinted, tinted.Bounds(), image.NewUniform(tint), image.Point{}, mask, b.Min, draw.Src)
				view = kit.Image(tinted, "").Size(size, size)
			}
		}
		symbols[key] = view
	}
	if view == nil {
		return assets.Lucide(cx, name, size, tint)
	}
	return view.Render(cx)
}
