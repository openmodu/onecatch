package mobile

import (
	"image"
	"image/color"

	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
)

// Keep the refraction near the edge so scrolling text doesn't stretch across
// the icons. The glass shader supplies the highlight in physical pixels.
func dockGlass(radius float32, wrap func(core.C, func())) *el.DivEl {
	sheen := theme.Gradient{
		Angle: 86,
		From:  color.NRGBA{R: 255, G: 255, B: 255, A: 58},
		To:    color.NRGBA{R: 172, G: 192, B: 207, A: 22},
	}
	if ui.dark {
		sheen.From = color.NRGBA{R: 216, G: 232, B: 255, A: 6}
		sheen.To = color.NRGBA{R: 216, G: 232, B: 255}
	}
	// A transparent inset preserves alignment of absolute controls with the
	// editor without painting a second outline over the glass.
	return el.Div().Rounded(radius).Border(1, transparent()).BgGradient(sheen).
		Decorate(func(gtx core.C, draw func()) {
			scale := gtx.Metric.PxPerDp
			r := radius * scale
			glass := paint.GlassOp{
				Rect:  image.Rectangle{Max: gtx.Constraints.Max},
				Radii: [4]float32{r, r, r, r},
				Blur:  4.8 * scale, Bezel: 16 * scale, Refraction: 13 * scale,
				LightX: -.6, LightY: -.8, Rim: .29, RimWidth: 1.25,
				ToneLow: .36, ToneHigh: 1, ToneCurve: 1.2, Saturation: 1.56,
				Tint: ui.surface,
			}
			glass.Tint.A = 83
			if ui.dark {
				glass.Tint.A = 91
				glass.ToneLow, glass.ToneHigh = .115, .51
				glass.ToneCurve, glass.Saturation = 1.22, 1.75
			}
			glass.Add(gtx.Ops)
			if wrap != nil {
				wrap(gtx, draw)
			} else {
				draw()
			}
		})
}
