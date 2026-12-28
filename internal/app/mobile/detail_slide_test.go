package mobile

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/service/mobile"
)

func TestDetailSlideReverse(t *testing.T) {
	s := detailSlide{active: true}
	start := time.Unix(50, 0)
	if s.sample(start) != 0 {
		t.Fatal("expected list initially")
	}
	now := start.Add(60 * time.Millisecond)
	x := s.sample(now)
	if x <= 0 || x >= 1 {
		t.Fatal(x)
	}
	s.reverse()
	if s.sample(now) != x {
		t.Fatal("jump when reversing")
	}
	if y := s.sample(now.Add(50 * time.Millisecond)); y <= 0 || y >= x {
		t.Fatal(y)
	}
	if s.sample(now.Add(time.Second)) != 0 || s.active {
		t.Fatal("did not settle")
	}
}

func TestDetailSlideRestoresInbox(t *testing.T) {
	prev := theme.ReducedMotion
	defer func() { theme.ReducedMotion = prev }()
	for _, reduced := range []bool{false, true} {
		theme.ReducedMotion = reduced
		a := &client{page: inbox}
		for i := 0; i < 10; i++ {
			a.host.Runs = append(a.host.Runs, mobile.RunView{Title: fmt.Sprintf("session-%02d", i), WorkspaceID: "one"})
		}
		root := el.Root(a)
		var ops op.Ops
		var router input.Router
		now := time.Unix(50, 0)
		frame := func() {
			now = now.Add(16 * time.Millisecond)
			ops.Reset()
			root.Layout(layout.Context{Now: now, Ops: &ops, Source: router.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(360, 510))})
			router.Frame(&ops)
		}
		frame()
		frame()
		router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(100, 180), Scroll: f32.Pt(0, 202)})
		frame()
		frame()
		offset := a.inboxOffset
		if offset <= 0 {
			t.Fatal("list did not scroll")
		}
		a.navigate(conversation)
		a.opening = true
		if a.detailSlide.active == reduced {
			t.Fatal("reduced motion not respected")
		}
		for range 22 {
			frame()
		}
		if a.detailSlide.active {
			t.Fatal("entry not finished")
		}
		a.back()
		if reduced && a.page != inbox {
			t.Fatal("back should be immediate")
		}
		for range 22 {
			frame()
		}
		if a.page != inbox || a.inboxOffset != offset || a.detailSlide.active {
			t.Fatalf("reduced=%v page=%v offset=%v want %v", reduced, a.page, a.inboxOffset, offset)
		}
		router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(100, 180), Scroll: f32.Pt(0, -100)})
		frame()
		frame()
		if a.inboxOffset >= offset {
			t.Fatal("list stayed locked after back")
		}
	}
}
