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
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
)

func TestInboxMore(t *testing.T) {
	a := &client{page: inbox}
	a.host.Projects = []worker.WorkspaceMapping{{ID: "a", Name: "Alpha"}}
	for i := 0; i < 13; i++ {
		title := fmt.Sprintf("session-%02d", i)
		a.host.Runs = append(a.host.Runs, mobile.RunView{ID: title, WorkspaceID: "a", Title: title, StartedAt: time.Unix(int64(100-i), 0)})
	}
	screen := windowtest.New(t, window.Options{Width: 320, Height: 1100, Content: el.Root(a)})
	screen.Want("session-09")
	screen.WantNot("session-10")
	screen.Click("查看更多 Alpha")
	screen.Want("session-12")
	screen.WantNot("查看更多 Alpha")
	screen.Click("收起 Alpha")
	screen.Click("展开 Alpha")
	screen.WantNot("session-10")
}

func TestInboxPull(t *testing.T) {
	var p inboxPullGesture
	var r input.Router
	var ops op.Ops
	var refreshes int
	var offset float32
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		offset, _, _ = cx.ScrollState("test")
		list := body("test")
		for range 30 {
			list.Child(el.Div().H(el.Dp(55)).NoShrink().OnClick(func() { t.Error("drag clicked row") }))
		}
		return el.Div().WFull().HFull().Decorate(p.watch(offset == 0, false, func() { refreshes++ })).Child(list)
	}))
	frame := func() {
		ops.Reset()
		root.Layout(layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(390, 812))})
		r.Frame(&ops)
	}
	touch := func(kind pointer.Kind, y float32) {
		r.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(80, y)})
		frame()
	}
	frame()
	for _, dy := range []float32{32, 90, -120, 100} {
		before := refreshes
		touch(pointer.Press, 180)
		touch(pointer.Move, 180+dy/3)
		touch(pointer.Move, 180+dy)
		touch(pointer.Release, 180+dy)
		frame()
		if (refreshes > before) != (dy == 90) {
			t.Fatalf("unexpected refresh behavior for swipe %v", dy)
		}
		if dy < 0 && offset <= 0 {
			t.Fatal("upward swipe did not scroll")
		}
	}
	if refreshes != 1 || p.distance != 0 {
		t.Fatalf("refresh count %d, pull %+v", refreshes, p)
	}
}

func TestInboxPullMotion(t *testing.T) {
	start := time.Unix(1, 0)
	var p inboxPullGesture
	if pullHeight(pullThreshold) != 40 || pullHeight(128)-pullHeight(64) >= pullHeight(64) {
		t.Fatal("expected increasing resistance past trigger")
	}
	for _, tc := range []struct {
		distance float32
		latency  time.Duration
	}{
		{36, 0}, {64, 20 * time.Millisecond}, {140, 2 * time.Second},
	} {
		p.distance = tc.distance
		triggered := tc.distance >= pullThreshold
		p.release(start, triggered)
		initial := pullHeight(tc.distance)
		previous := initial
		for elapsed := time.Duration(0); elapsed <= tc.latency+time.Second; elapsed += 10 * time.Millisecond {
			height, _ := p.motion.sample(start.Add(elapsed), elapsed < tc.latency, false)
			if elapsed == 0 && height != initial || height < 0 || height > previous+0.001 || previous-height > 4 {
				t.Fatalf("discontinuous return at %v: %.2f -> %.2f", elapsed, previous, height)
			}
			if triggered && elapsed >= 180*time.Millisecond && elapsed < max(tc.latency, 320*time.Millisecond) && height != 40 {
				t.Fatalf("refresh did not hold at %v: %f", elapsed, height)
			}
			previous = height
			if p.motion.from == 0 {
				break
			}
		}
		if previous != 0 || p.motion != (pullMotion{}) {
			t.Fatalf("animation did not settle: %+v", p.motion)
		}
	}
}

func TestPullSuccessBeforeReturn(t *testing.T) {
	start := time.Unix(1, 0)
	done := start.Add(time.Second)
	for _, failed := range []bool{false, true} {
		m := pullMotion{from: 40, released: start, refreshing: true}
		m.sample(done.Add(-time.Millisecond), true, false)
		if m.completed {
			t.Fatal("showed success before refresh finished")
		}
		h, angle := m.sample(done, false, failed)
		if m.completed == failed || h != 40 || (!failed && angle != 0) {
			t.Fatalf("wrong result: %+v", m)
		}
		h, _ = m.sample(done.Add(200*time.Millisecond), false, failed)
		if (h == 40) == failed {
			t.Fatalf("incorrect hold for failed=%v", failed)
		}
		if !failed {
			h, angle = m.sample(done.Add(pullSuccessHold+100*time.Millisecond), false, false)
			if !m.completed || h <= 0 || h >= 40 || angle != 0 {
				t.Fatal("check should stay upright during return")
			}
		}
	}
}

func TestInboxEndMotion(t *testing.T) {
	var p inboxPullGesture
	now := time.Unix(1, 0)
	p.endShift(now, 240, 300)
	if shift, moving := p.endShift(now, 300, 300); shift != 0 || !moving {
		t.Fatal("arrival must start at rest position")
	}
	peak, _ := p.endShift(now.Add(75*time.Millisecond), 300, 300)
	if peak <= 0 || peak > 16.01 {
		t.Fatalf("impact %f", peak)
	}
	if shift, moving := p.endShift(now.Add(300*time.Millisecond), 300, 300); shift != 0 || moving {
		t.Fatal("impact did not settle")
	}
	p.pullTouch = pullTouch{bottom: true, distance: 100}
	held, moving := p.endShift(now, 300, 300)
	if moving || held <= 0 || held >= 44 {
		t.Fatalf("held: %f", held)
	}
	p.release(now, false)
	if shift, _ := p.endShift(now, 300, 300); shift != held {
		t.Fatal("jump on release")
	}
	if shift, _ := p.endShift(now.Add(150*time.Millisecond), 300, 300); shift <= 0 || shift >= held {
		t.Fatal("expected gradual return")
	}
	if shift, moving := p.endShift(now.Add(180*time.Millisecond), 250, 250); shift != 0 || moving {
		t.Fatal("layout change caused rebound")
	}
}

func TestInboxEndTouch(t *testing.T) {
	previous := theme.ReducedMotion
	theme.ReducedMotion = false
	t.Cleanup(func() { theme.ReducedMotion = previous })
	a := &client{page: inbox}
	a.host.Projects = []worker.WorkspaceMapping{{ID: "a", Name: "Alpha"}}
	for i := 0; i < 10; i++ {
		title := fmt.Sprintf("session-%02d", i)
		a.host.Runs = append(a.host.Runs, mobile.RunView{ID: title, WorkspaceID: "a", Title: title, StartedAt: time.Unix(int64(100-i), 0)})
	}
	root := el.Root(a)
	var ops op.Ops
	var r input.Router
	now := time.Unix(10, 0)
	frame := func() {
		now = now.Add(16 * time.Millisecond)
		ops.Reset()
		root.Layout(layout.Context{Now: now, Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(360, 510))})
		r.Frame(&ops)
	}
	frame()
	frame()
	r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(100, 180), Scroll: f32.Pt(0, 1000)})
	for range 25 {
		frame()
	}
	if a.inboxPull.end.limit <= 0 || a.inboxPull.end.offset < a.inboxPull.end.limit-0.5 {
		t.Fatalf("not at bottom: %+v", a.inboxPull.end)
	}
	touch := func(kind pointer.Kind, y float32) {
		r.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(80, y)})
		frame()
	}
	touch(pointer.Press, 300)
	touch(pointer.Move, 260)
	touch(pointer.Move, 190)
	frame()
	if !a.inboxPull.bottom || a.inboxPull.distance <= 0 {
		t.Fatalf("missing bottom drag %+v", a.inboxPull)
	}
	touch(pointer.Release, 190)
	if a.inboxPull.end.amplitude <= 0 || a.busy || a.inboxPull.motion.refreshing {
		t.Fatalf("unexpected release %+v", a.inboxPull)
	}
	for range 25 {
		frame()
	}
	if a.inboxPull.end.amplitude != 0 {
		t.Fatal("still bouncing")
	}
}
