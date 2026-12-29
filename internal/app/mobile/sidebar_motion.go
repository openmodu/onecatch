package mobile

import (
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
)

type sidebarMotion struct {
	fraction           el.AnimatedFloat
	tracking, dragging bool
	id                 pointer.ID
	start              f32.Point
	from               float32
}

func (a *client) sidebarProgress(cx *el.Context) float32 {
	m := &a.drawer
	if m.dragging {
		return m.fraction.Get()
	}
	var target float32
	if a.overlayDrawerOpen {
		target = 1
	}
	if a.win == nil {
		m.fraction.Set(target)
	}
	return m.fraction.Sample(cx, target, el.Tween(230*time.Millisecond, el.EaseOut))
}

// Observe touches in a stationary strip above the drawer. Keep taps and
// vertical scrolls with the controls beneath it until a horizontal swipe wins.
func (a *client) sidebarPan(width float32) func(core.C, func()) {
	return func(gtx core.C, draw func()) {
		draw()
		if !gtx.Enabled() {
			return
		}
		m := &a.drawer
		defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
		defer pointer.PassOp{}.Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, m)
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: m, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
			if !ok {
				return
			}
			e := ev.(pointer.Event)
			switch e.Kind {
			case pointer.Press:
				if !m.tracking && e.Source == pointer.Touch {
					m.tracking, m.id, m.start, m.from = true, e.PointerID, e.Position, m.fraction.Get()
				}
			case pointer.Drag, pointer.Release:
				if !m.tracking || m.id != e.PointerID {
					continue
				}
				delta := e.Position.Sub(m.start).Div(gtx.Metric.PxPerDp)
				distance := delta.X
				if a.overlayDrawerOpen {
					distance = -distance
				}
				if !m.dragging {
					if e.Kind == pointer.Release {
						m.tracking = false
						continue
					}
					if delta.X*delta.X+delta.Y*delta.Y < 36 {
						continue
					}
					if distance <= max(delta.Y, -delta.Y) {
						m.tracking = false
						continue
					}
					m.dragging = true
					gtx.Execute(pointer.GrabCmd{Tag: m, ID: m.id})
				}
				m.fraction.Set(min(1, max(0, m.from+delta.X/width)))
				if e.Kind == pointer.Release {
					if distance >= width*0.25 {
						a.overlayDrawerOpen = !a.overlayDrawerOpen
					}
					m.tracking, m.dragging = false, false
				}
				gtx.Execute(op.InvalidateCmd{})
			case pointer.Cancel:
				if m.dragging {
					gtx.Execute(op.InvalidateCmd{})
				}
				m.tracking, m.dragging = false, false
			}
		}
	}
}
