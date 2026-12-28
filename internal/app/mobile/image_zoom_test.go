package mobile

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
)

func TestImagePreviewPinch(t *testing.T) {
	a := &client{page: conversation}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	src := paint.NewImageOp(image.NewRGBA(image.Rect(0, 0, 400, 400)))
	a.openImagePreview("photo", src)
	root := el.Root(a)
	var r input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		root.Layout(layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(390, 812))})
		r.Frame(&ops)
	}
	touch := func(kind pointer.Kind, id pointer.ID, x float32) {
		r.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: id, Position: f32.Pt(x, 400)})
		frame()
	}
	frame()
	touch(pointer.Press, 0, 115)
	touch(pointer.Press, 3, 215)
	touch(pointer.Move, 3, 315)
	g := &a.imagePreview.gesture
	if g.zoom != 2 || g.offset.X != 80 {
		t.Fatalf("pinch anchor: %+v", g)
	}
	touch(pointer.Release, 0, 115)
	touch(pointer.Move, 3, 285)
	touch(pointer.Release, 3, 285)
	if !a.imagePreview.open || g.offset.X != 50 || g.offset.Y != 0 {
		t.Fatalf("pan after pinch: %+v", g)
	}
	touch(pointer.Press, 0, 100)
	touch(pointer.Press, 3, 200)
	touch(pointer.Move, 3, 120)
	touch(pointer.Release, 3, 120)
	touch(pointer.Release, 0, 100)
	if !a.imagePreview.open || g.zoom != 1 || g.offset != (f32.Point{}) {
		t.Fatalf("fit: %+v", g)
	}
	touch(pointer.Press, 0, 200)
	touch(pointer.Release, 0, 200)
	if a.imagePreview.open {
		t.Fatal("tap did not dismiss preview")
	}
}

func TestImageZoomBoundsAndCancel(t *testing.T) {
	g := imageGesture{zoom: 1}
	g.handle(pointer.Event{Kind: pointer.Press}, 8)
	g.handle(pointer.Event{Kind: pointer.Press, PointerID: 1, Position: f32.Pt(20, 0)}, 8)
	g.handle(pointer.Event{Kind: pointer.Drag, PointerID: 1, Position: f32.Pt(300, 0)}, 8)
	g.constrain(f32.Pt(200, 400), f32.Pt(50, 380))
	if g.zoom != 6 || g.offset.X != 50 {
		t.Fatalf("bounds: %+v", g)
	}
	g.handle(pointer.Event{Kind: pointer.Cancel}, 8)
	if g.count != 0 || g.tap || g.zoom != 6 {
		t.Fatalf("cancel: %+v", g)
	}
}
