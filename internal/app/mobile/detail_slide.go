package mobile

import (
	"image/color"
	"time"

	"github.com/dyike/keel/ui/el"
)

// position is the visible fraction of the conversation. A quick Back starts
// from the current position instead of jumping to a fully opened page.
type detailSlide struct {
	active, back   bool
	start          time.Time
	from, position float32
}

func (s *detailSlide) reverse() {
	from := float32(1)
	if s.active {
		from = s.position
	}
	*s = detailSlide{active: true, back: true, from: from, position: from}
}

func (s *detailSlide) sample(now time.Time) float32 {
	if s.start.IsZero() {
		s.start = now
	}
	duration := 240 * time.Millisecond
	if s.back {
		duration = time.Duration(float32(210*time.Millisecond) * s.from)
	}
	if duration <= 0 || now.Sub(s.start) >= duration {
		s.active = false
		if s.back {
			return 0
		}
		return 1
	}
	t := max(0, float32(now.Sub(s.start))/float32(duration))
	if s.back {
		s.position = s.from * (1 - t) * (1 - t) * (1 + 2*t)
	} else {
		s.position = 1 - (1-t)*(1-t)*(1-t)*(1+3*t)
	}
	return s.position
}

func (a *client) slidePosition(cx *el.Context) float32 {
	s := &a.detailSlide
	if !s.active {
		return 1
	}
	if !el.ReducedMotion() {
		position := s.sample(cx.Now())
		if s.active {
			cx.Animating()
			return position
		}
	}
	if s.back {
		a.finishBack()
	} else {
		*s = detailSlide{}
	}
	return 1
}

func (a *client) inboxLayer(cx *el.Context, root *el.DivEl, position float32) {
	width, _ := a.usableSize(cx)
	wide := a.usesWorkspaceShell(width)
	layer := el.Div().ID("inbox-page").Absolute().Left(0).Right(0).Top(0).Bottom(0).Bg(ui.canvas).
		Translate(-width*.18*position, 0).Disabled(a.page != inbox && !wide)
	if wide {
		layer.Right(width - sidebarWidth(width)).Bg(ui.subtle)
	}
	a.renderInbox(cx, layer)
	root.Child(layer)
	if position > 0 {
		root.Child(el.Div().Absolute().Left(0).Right(0).Top(0).Bottom(0).Bg(color.NRGBA{A: uint8(36 * position)}))
	}
}
