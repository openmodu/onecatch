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
	"github.com/dyike/keel/ui/kit"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestSheetPullDown(t *testing.T) {
	for _, kind := range []string{"status", "actions", "picker", "queued"} {
		t.Run(kind, func(t *testing.T) {
			a := &client{page: conversation}
			a.run.ID = "r"
			a.run.Status = "running"
			a.run.Result = &agentrun.Result{Usage: agentrun.Usage{InputTokens: 200}}
			a.scroll = kit.MessageScroller(nil, 92, a.row)
			a.setMessages()
			switch kind {
			case "picker":
				a.page = compose
				a.composePicker = composePickerAgent
			case "queued":
				a.openQueuedEdit("msg", "draft")
			default:
				a.openRunMenu(a.run, kind == "status")
				if kind == "status" {
					a.runMenu.mode = runMenuStatus
				}
			}
			router, frame := mobileTestFrames(a)
			for range 16 {
				frame()
			}
			pt, ok := findSemanticTextboxCenter(router, "下拉关闭")
			if !ok {
				t.Fatal("missing sheet handle")
			}
			send := func(k pointer.Kind, dy float32) {
				router.Queue(pointer.Event{Kind: k, Source: pointer.Touch, PointerID: 1, Position: pt.Add(f32.Pt(0, dy))})
				frame()
			}
			settle := func() {
				for range 16 {
					frame()
				}
			}
			open := func() bool { return a.runMenu.open || a.composePicker != composePickerNone || a.queuedEdit.open }
			send(pointer.Press, 0)
			send(pointer.Move, 22)
			send(pointer.Release, 22)
			settle()
			if !open() || a.sheet.y.Get() != 0 {
				t.Fatal("short pull failed to return")
			}
			send(pointer.Press, 0)
			send(pointer.Move, 36)
			frame()
			if a.sheet.y.Get() < 30 {
				t.Fatalf("sheet did not track drag: %+v", a.sheet)
			}
			send(pointer.Move, 90)
			send(pointer.Release, 90)
			settle()
			if open() {
				t.Fatal("sheet still open")
			}
		})
	}
}

func mobileTestFrames(a *client) (*input.Router, func()) {
	return mobileTestFramesAt(a, 360, 680)
}

func mobileTestFramesAt(a *client, width, height int) (*input.Router, func()) {
	root := &mobileRoot{a, el.Root(a)}
	var router input.Router
	var ops op.Ops
	now := time.Now()
	frame := func() {
		ops.Reset()
		now = now.Add(time.Second / 60)
		root.Layout(layout.Context{Ops: &ops, Source: router.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(width, height))})
		router.Frame(&ops)
	}
	return &router, frame
}
