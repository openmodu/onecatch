package mobile

import (
	"math"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
)

const pullThreshold = 64
const pullSuccessHold = 360 * time.Millisecond

type inboxPullGesture struct {
	pullTouch
	motion pullMotion
}

type pullTouch struct {
	active   bool
	id       pointer.ID
	start    f32.Point
	distance float32
}

// The list moves almost with the finger at first, then approaches a
// soft limit. The 64dp trigger corresponds to 40dp of visible space.
func pullHeight(distance float32) float32 {
	return 80 * distance / (64 + distance)
}

type pullMotion struct {
	from                  float32
	released, returning   time.Time
	refreshing, completed bool
}

func (p *inboxPullGesture) release(now time.Time, refresh bool) {
	if p.distance > 0 {
		p.motion = pullMotion{from: pullHeight(p.distance), released: now, refreshing: refresh}
	}
	p.pullTouch = pullTouch{}
}

// Sample from frame time, so dropped frames don't slow the return.
func (m *pullMotion) sample(now time.Time, busy, failed bool) (height, angle float32) {
	age := now.Sub(m.released)
	height = m.from
	if m.refreshing {
		t := min(1, max(0, float32(age)/float32(180*time.Millisecond)))
		height = 40 + (height-40)*(1-t)*(1-t)*(1-t)
		angle = float32(age.Seconds()) * 2 * math.Pi / 0.85
		if m.returning.IsZero() && (busy || age < 320*time.Millisecond) {
			return
		}
		if m.returning.IsZero() {
			m.returning = now
			if !failed {
				m.completed = true
				m.returning = now.Add(pullSuccessHold)
			}
		}
		if m.completed {
			angle = 0
		}
	} else {
		m.returning = m.released
	}
	t := min(1, max(0, float32(now.Sub(m.returning))/float32(280*time.Millisecond)))
	// Ease out with a soft start so the list doesn't snap out of its hold.
	height *= (1 - t) * (1 - t) * (1 + 2*t)
	if t >= 1 {
		*m = pullMotion{}
	}
	return
}

func (p *inboxPullGesture) indicator(cx *el.Context, busy, failed bool) el.Element {
	height := pullHeight(p.distance)
	var angle float32
	var wake time.Time
	m := &p.motion
	if m.from > 0 {
		now := cx.Now()
		if el.ReducedMotion() {
			height = 40
			if !m.refreshing || (!busy && failed) {
				*m = pullMotion{}
				height = 0
			} else if !busy {
				if !m.completed {
					m.completed = true
					m.returning = now.Add(pullSuccessHold)
				}
				if now.Before(m.returning) {
					wake = m.returning
				} else {
					*m = pullMotion{}
					height = 0
				}
			}
		} else {
			height, angle = m.sample(now, busy, failed)
			switch {
			case now.Before(m.returning):
				wake = m.returning
			case m.refreshing && m.returning.IsZero() && now.Sub(m.released) >= 180*time.Millisecond:
				cx.AnimatingAmbient()
			case m.from > 0:
				cx.Animating()
			}
		}
	}
	slot := el.Div().H(el.Dp(height)).NoShrink().Center()
	if height <= 4 {
		return slot
	}
	name, ink, bg := "refresh-cw", ui.accentInk, ui.accentSoft
	switch {
	case m.completed:
		slot.Name("刷新完成")
		name, ink, bg = "check", ui.success, ui.successSoft
	case p.motion.refreshing:
		slot.Name("正在刷新")
	case p.distance >= pullThreshold:
		slot.Name("松开刷新")
	case p.active:
		slot.Name("下拉刷新")
	}
	progress := min(1, (height-4)/36)
	scale := 0.55 + 0.45*progress
	if !el.ReducedMotion() && !p.motion.refreshing {
		angle = (progress - 1) * math.Pi
	}
	icon := el.Div().W(el.Dp(30)).H(el.Dp(30)).NoShrink().Center().Rounded(15).Bg(bg).
		Opacity(progress * progress).Decorate(func(gtx core.C, draw func()) {
		if !wake.IsZero() && gtx.Enabled() {
			gtx.Execute(op.InvalidateCmd{At: wake})
		}
		size := gtx.Constraints.Max
		center := f32.Pt(float32(size.X)/2, float32(size.Y)/2)
		transform := f32.AffineId().Scale(center, f32.Pt(scale, scale)).Rotate(center, angle)
		defer op.Affine(transform).Push(gtx.Ops).Pop()
		draw()
	}).Child(assets.Lucide(cx, name, 16, ink))
	return slot.Child(icon)
}

// Observe before the scroll container takes the drag. Only capture downward
// strokes that started at the top, leaving taps and upward swipes to the list.
func (p *inboxPullGesture) watch(ready bool, refresh func()) func(core.C, func()) {
	return func(gtx core.C, draw func()) {
		if !gtx.Enabled() {
			draw()
			return
		}
		defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, p)
		before := p.distance
		if !ready {
			p.release(gtx.Now, false)
		}
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: p, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
			if !ok {
				break
			}
			e := ev.(pointer.Event)
			switch e.Kind {
			case pointer.Press:
				p.pullTouch = pullTouch{active: ready && !p.active && e.Source == pointer.Touch, id: e.PointerID, start: e.Position}
			case pointer.Drag:
				if !p.active || e.PointerID != p.id {
					continue
				}
				delta := e.Position.Sub(p.start).Div(gtx.Metric.PxPerDp)
				if p.distance == 0 {
					if delta.X*delta.X+delta.Y*delta.Y < 16 {
						continue
					}
					if delta.Y <= float32(math.Abs(float64(delta.X))) {
						p.active = false
						continue
					}
					gtx.Execute(pointer.GrabCmd{Tag: p, ID: p.id})
				}
				p.motion = pullMotion{}
				p.distance = max(0, delta.Y)
			case pointer.Release:
				if !p.active || e.PointerID != p.id {
					continue
				}
				trigger := p.distance >= pullThreshold
				p.release(gtx.Now, trigger)
				if trigger {
					refresh()
					ready = false
					gtx.Execute(op.InvalidateCmd{})
				}
			case pointer.Cancel:
				p.release(gtx.Now, false)
			}
		}
		if p.distance != before {
			gtx.Execute(op.InvalidateCmd{})
		}
		draw()
	}
}
