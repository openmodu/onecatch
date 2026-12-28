package mobile

import (
	"math"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/ui/core"
)

type imageFinger struct {
	id  pointer.ID
	pos f32.Point
}

type imageGesture struct {
	zoom            float32
	offset          f32.Point
	fingers         [2]imageFinger
	count           int
	tap             bool
	start           f32.Point
	startZoom, span float32
	anchor          f32.Point
}

func (g *imageGesture) constrain(view, fitted f32.Point) {
	limit := fitted.Mul(g.zoom).Sub(view).Mul(.5)
	x, y := max(0, limit.X), max(0, limit.Y)
	g.offset = f32.Pt(min(x, max(-x, g.offset.X)), min(y, max(-y, g.offset.Y)))
}

// Positions are relative to the canvas center. A pinch keeps the image
// point initially under the midpoint attached to the moving midpoint.
func (g *imageGesture) handle(e pointer.Event, slop float32) bool {
	p := e.Position
	switch e.Kind {
	case pointer.Cancel:
		g.count, g.tap = 0, false
	case pointer.Press:
		if g.count == len(g.fingers) {
			return false
		}
		g.fingers[g.count] = imageFinger{e.PointerID, p}
		g.count++
		g.tap = g.count == 1
		if g.tap {
			g.start = p
		} else {
			q := g.fingers[0].pos
			g.span = max(1, float32(math.Sqrt(float64(dist2(p, q)))))
			g.startZoom = g.zoom
			g.anchor = p.Add(q).Mul(.5).Sub(g.offset)
		}
	case pointer.Drag, pointer.Release:
		for i := 0; i < g.count; i++ {
			f := &g.fingers[i]
			if f.id != e.PointerID {
				continue
			}
			if e.Kind == pointer.Release {
				g.count--
				g.fingers[i] = g.fingers[g.count]
				return g.tap && dist2(p, g.start) <= slop*slop
			}
			prev := f.pos
			f.pos = p
			if g.count == 2 {
				q := g.fingers[1-i].pos
				span := float32(math.Sqrt(float64(dist2(p, q))))
				g.zoom = min(6, max(1, g.startZoom*span/g.span))
				g.offset = p.Add(q).Mul(.5).Sub(g.anchor.Mul(g.zoom / g.startZoom))
			} else {
				if dist2(p, g.start) > slop*slop {
					g.tap = false
				}
				g.offset = g.offset.Add(p.Sub(prev))
			}
			break
		}
	}
	return false
}

func (a *client) layoutImagePreview(gtx core.C) core.D {
	size := gtx.Constraints.Max
	dims := core.D{Size: size}
	src := a.imagePreview.view
	pixels := src.Size()
	if size.X <= 0 || size.Y <= 0 || pixels.X <= 0 || pixels.Y <= 0 {
		return dims
	}
	view := f32.Pt(float32(size.X), float32(size.Y))
	center := view.Mul(.5)
	pad := float32(gtx.Dp(24))
	natural := f32.Pt(float32(pixels.X), float32(pixels.Y))
	fit := min(max(1, view.X-pad)/natural.X, max(1, view.Y-pad)/natural.Y)
	fitted := natural.Mul(fit)
	g := &a.imagePreview.gesture
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	if gtx.Enabled() {
		event.Op(gtx.Ops, g)
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: g, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
			if !ok {
				break
			}
			e := ev.(pointer.Event)
			e.Position = e.Position.Sub(center)
			if g.handle(e, float32(gtx.Dp(8))) {
				a.closeImagePreview()
				gtx.Execute(op.InvalidateCmd{})
				return dims
			}
			g.constrain(view, fitted)
		}
	}
	g.constrain(view, fitted)
	scale := fit * g.zoom
	origin := center.Add(g.offset).Sub(fitted.Mul(g.zoom * .5))
	transform := f32.AffineId().Scale(f32.Point{}, f32.Pt(scale, scale)).Offset(origin)
	defer op.Affine(transform).Push(gtx.Ops).Pop()
	src.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	return dims
}
