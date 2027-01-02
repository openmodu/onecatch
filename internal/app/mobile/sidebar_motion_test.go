package mobile

import (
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
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"
)

func TestTabletSidebarSwipe(t *testing.T) {
	a := inboxStatusFixture()
	a.host.Runtimes = map[string]bool{"codex": true}
	a.draft = "保留草稿"
	root := &mobileRoot{a, el.Root(a)}
	var router input.Router
	var ops op.Ops
	width := 834
	frame := func() {
		ops.Reset()
		root.Layout(layout.Context{
			Ops: &ops, Source: router.Source(), Now: time.Now(),
			Metric:      unit.Metric{PxPerDp: 2, PxPerSp: 2},
			Constraints: layout.Exact(image.Pt(width*2, 1800)),
		})
		router.Frame(&ops)
	}
	frame()
	frame()
	var at time.Duration
	step := 80 * time.Millisecond
	touch := func(kind pointer.Kind, x, y float32) {
		at += step
		router.Queue(pointer.Event{Time: at, Kind: kind, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(2*x, 2*y)})
		frame()
		frame()
	}
	swipe := func(x, y, dx, dy float32) {
		touch(pointer.Press, x, y)
		touch(pointer.Move, x+dx/2, y+dy/2)
		touch(pointer.Release, x+dx, y+dy)
	}
	swipe(60, 200, 200, 0)
	swipe(10, 200, 25, 0)
	swipe(10, 200, 115, 170)
	if a.overlayDrawerOpen {
		t.Fatal("opened on a non-edge, short or vertical swipe")
	}
	touch(pointer.Press, 10, 240)
	touch(pointer.Move, 170, 240)
	if f := a.drawer.fraction.Get(); f < 0.4 || f > 0.55 {
		t.Fatalf("drawer did not follow finger: %v", f)
	}
	touch(pointer.Release, 230, 240)
	if !a.overlayDrawerOpen {
		t.Fatal("did not open from the left edge")
	}
	swipe(170, 280, -20, -90)
	if !a.overlayDrawerOpen {
		t.Fatal("vertical scroll closed drawer")
	}
	swipe(205, 145, -150, 0)
	if a.overlayDrawerOpen || a.page != inbox {
		t.Fatal("swiping on a session should close the drawer without opening a session")
	}
	swipe(10, 240, 200, 0)
	width = 1210
	frame()
	frame()
	if a.overlayDrawerOpen {
		t.Fatal("rotation left the drawer open")
	}
	touch(pointer.Press, 8, 240)
	touch(pointer.Move, 235, 240)
	touch(pointer.Move, 44, 240)
	touch(pointer.Release, 44, 240)
	if a.overlayDrawerOpen {
		t.Fatal("returning the page to the edge should cancel opening")
	}
	step = 25 * time.Millisecond
	swipe(8, 240, 60, 0)
	if !a.overlayDrawerOpen {
		t.Fatal("short, fast swipe did not open landscape drawer")
	}
	touch(pointer.Press, 800, 240)
	touch(pointer.Move, 730, 240)
	step = 180 * time.Millisecond
	touch(pointer.Release, 730, 240)
	if !a.overlayDrawerOpen {
		t.Fatal("stale velocity closed drawer after holding still")
	}
	step = 25 * time.Millisecond
	swipe(800, 240, -60, 0)
	if a.overlayDrawerOpen {
		t.Fatal("could not flick the page back from outside the list")
	}
	swipe(8, 240, 200, 0)
	width = 834
	frame()
	if a.overlayDrawerOpen || a.drawer.dragging || a.draft != "保留草稿" {
		t.Fatal("unexpected drawer or draft after rotation")
	}
}

func TestTabletSidebarTapTargets(t *testing.T) {
	a := inboxStatusFixture()
	a.host.Runtimes = map[string]bool{"codex": true}
	w := windowtest.New(t, window.Options{Width: 1024, Height: 768, Content: &mobileRoot{a, el.Root(a)}})
	for _, name := range []string{"展开会话列表", "开始任务", "添加图片"} {
		if b := w.Find(name); b.Width < 44 || b.Height < 44 {
			t.Errorf("%s target is only %dx%d", name, b.Width, b.Height)
		}
	}
	w.Click("展开会话列表")
	for _, name := range []string{"关闭会话列表", "刷新", "新建任务", "在 onecatch 新建任务", "更多操作 " + a.host.Runs[0].Title, "用量", "切换深浅外观"} {
		b := w.Find(name)
		if b.Width < 44 || b.Height < 44 {
			t.Errorf("%s target is only %dx%d", name, b.Width, b.Height)
		}
	}
}
