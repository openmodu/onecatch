package mobile

import (
	"image"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/gio/op/clip"
)

type reliableTapState struct {
	tag         struct{}
	pressed     bool
	ptrID       pointer.ID
	pressRoot   f32.Point
	lastOrigin  image.Point
	lastFiredAt time.Time
}

// attachReliableTap makes a button survive Android IME dismissal mid-tap.
// When a focused editor loses focus on pointer.Press, the soft keyboard begins
// closing and can shift a bottom submit button downward by 300+ dp before
// pointer.Release arrives. Gio's standard gesture.Click sees local Release
// coordinates outside the moved button and cancels the click, forcing a second
// tap. Tracking Press and Release in root (screen) coordinates fires reliably
// on the very first tap while still canceling genuine slide-off drags.
func (a *client) attachReliableTap(cx *el.Context, key string, btn *el.DivEl, disabled bool, fn func()) *el.DivEl {
	if a.taps == nil {
		a.taps = make(map[string]*reliableTapState)
	}
	st := a.taps[key]
	if st == nil {
		st = &reliableTapState{}
		a.taps[key] = st
	}
	fire := func() {
		if disabled || fn == nil {
			return
		}
		now := time.Now()
		if !st.lastFiredAt.IsZero() && now.Sub(st.lastFiredAt) < 250*time.Millisecond {
			return
		}
		st.lastFiredAt = now
		fn()
	}
	btn.OnClick(fire)
	btn.Decorate(func(gtx core.C, draw func()) {
		origin := image.Point{}
		if cx != nil {
			origin, _ = cx.PaintGeometry()
		}
		inputOrigin := st.lastOrigin
		if gtx.Enabled() {
			st.lastOrigin = origin
		}
		bounds := image.Rectangle{Max: gtx.Constraints.Max}
		if bounds.Empty() {
			draw()
			return
		}
		area := clip.Rect(bounds).Push(gtx.Ops)
		event.Op(gtx.Ops, &st.tag)
		draw()
		area.Pop()

		if !gtx.Enabled() {
			return
		}
		slop := float32(gtx.Dp(28))
		slop2 := slop * slop
		for {
			ev, ok := gtx.Event(pointer.Filter{
				Target: &st.tag,
				Kinds:  pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel,
			})
			if !ok {
				break
			}
			pe, ok := ev.(pointer.Event)
			if !ok {
				continue
			}
			rootPt := f32.Pt(pe.Position.X+float32(inputOrigin.X), pe.Position.Y+float32(inputOrigin.Y))
			switch pe.Kind {
			case pointer.Press:
				if disabled {
					st.pressed = false
					continue
				}
				st.pressed = true
				st.ptrID = pe.PointerID
				st.pressRoot = rootPt
				gtx.Execute(pointer.GrabCmd{Tag: &st.tag, ID: pe.PointerID})
			case pointer.Drag:
				if st.pressed && pe.PointerID == st.ptrID {
					if dist2(rootPt, st.pressRoot) > slop2 {
						st.pressed = false
					}
				}
			case pointer.Release:
				if st.pressed && pe.PointerID == st.ptrID {
					st.pressed = false
					if !disabled && dist2(rootPt, st.pressRoot) <= slop2 {
						core.Call(gtx, fire)
					}
				}
			case pointer.Cancel:
				if pe.PointerID == st.ptrID {
					st.pressed = false
				}
			}
		}
	})
	return btn
}
