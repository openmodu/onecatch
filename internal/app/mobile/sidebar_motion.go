package mobile

import (
	"image"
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
	from, width        float32
	lastTime           time.Duration
	lastX, velocity    float32
}

func clipSidebarPage(radius float32) func(core.C, func()) {
	return func(gtx core.C, draw func()) {
		r := int(radius*gtx.Metric.PxPerDp + 0.5)
		defer clip.RRect{Rect: image.Rectangle{Max: gtx.Constraints.Max}, NW: r, SW: r}.Push(gtx.Ops).Pop()
		draw()
	}
}

func (m *sidebarMotion) sample(x float32, at time.Duration) {
	dt := at - m.lastTime
	if dt > 100*time.Millisecond {
		m.velocity = 0
	} else if dt > 0 && x != m.lastX {
		m.velocity = (x - m.lastX) / float32(dt.Seconds())
	}
	if x != m.lastX {
		m.lastTime, m.lastX = at, x
	}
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
		return target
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
					m.tracking, m.id, m.start = true, e.PointerID, e.Position
					m.lastTime, m.lastX, m.velocity = e.Time, 0, 0
				}
			case pointer.Drag, pointer.Release:
				if !m.tracking || m.id != e.PointerID {
					continue
				}
				delta := e.Position.Sub(m.start).Div(gtx.Metric.PxPerDp)
				if !m.dragging {
					if e.Kind == pointer.Release {
						m.tracking = false
						continue
					}
					if delta.X*delta.X+delta.Y*delta.Y < 36 {
						continue
					}
					// Allow either direction while interrupting a settling page.
					m.from = m.fraction.Get()
					outward := (m.from == 0 && delta.X < 0) || (m.from == 1 && delta.X > 0)
					if outward || delta.Y*delta.Y >= delta.X*delta.X {
						m.tracking = false
						continue
					}
					m.dragging = true
					gtx.Execute(pointer.GrabCmd{Tag: m, ID: m.id})
				}
				m.sample(delta.X, e.Time)
				m.fraction.Set(min(1, max(0, m.from+delta.X/width)))
				if e.Kind == pointer.Release {
					// Project a short flick, but ignore incidental movement.
					if max(delta.X, -delta.X) >= 18 && max(m.velocity, -m.velocity) > 650 {
						a.overlayDrawerOpen = m.velocity > 0
					} else if a.overlayDrawerOpen {
						a.overlayDrawerOpen = m.fraction.Get() > 0.65
					} else {
						a.overlayDrawerOpen = m.fraction.Get() >= 0.35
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
