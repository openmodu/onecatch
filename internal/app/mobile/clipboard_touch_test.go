package mobile

import (
	"image"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/transfer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestAndroidReplyDockLongPressPasteAcrossKeyboardAndExpansion(t *testing.T) {
	locale.Apply(locale.Chinese())
	prev := theme.ReducedMotion
	defer func() { theme.ReducedMotion = prev }()
	theme.ReducedMotion = false

	a := &client{
		page:   conversation,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		run:    mobile.RunView{ID: "r1", Title: "Test", Status: "succeeded", Runtime: "codex", WorkspaceID: "p1", Prompt: "hi"},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	root := el.Root(a)
	root.RetainFrames()
	var router input.Router
	var ops op.Ops
	now := time.Unix(3000, 0)
	frame := func(h int) input.TextInputState {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(390, h)),
			Now:         now,
		}
		root.Layout(gtx)
		router.Frame(&ops)
		return router.TextInputState()
	}

	frame(812)
	pos, ok := findSemanticTextboxCenter(&router, "追加指令")
	if !ok {
		t.Fatal("reply textbox not found")
	}

	// User directly long-presses the unfocused empty reply dock to paste:
	// focusing expands the dock AND Android raises the soft keyboard (shrinking height 812 -> 440).
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: pos})
	for _, h := range []int{812, 740, 620, 510, 440, 440} {
		now = now.Add(40 * time.Millisecond)
		if st := frame(h); st == input.TextInputClose {
			t.Fatalf("keyboard closed during hold at height %d", h)
		}
	}
	now = now.Add(300 * time.Millisecond)
	frame(440)
	if !root.HasTouchOverlay() {
		t.Fatal("long-press on bottom reply dock was cancelled when dock expanded / keyboard opened")
	}
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: pos})
	frame(440)
	frame(440)
	pastePos, ok := findSemanticTextboxCenter(&router, "粘贴")
	if !ok {
		t.Fatal("expected 粘贴 pill after long-pressing reply dock")
	}
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 2, Position: pastePos})
	frame(440)
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 2, Position: pastePos})
	frame(440)
	frame(440)
	if !router.ClipboardRequested() {
		t.Fatal("tapping 粘贴 did not request clipboard read")
	}
	router.Queue(transfer.DataEvent{
		Type: "application/text",
		Open: func() io.ReadCloser {
			return io.NopCloser(strings.NewReader("从剪贴板粘贴的消息"))
		},
	})
	frame(440)
	if a.draft != "从剪贴板粘贴的消息" {
		t.Fatalf("draft = %q, want %q", a.draft, "从剪贴板粘贴的消息")
	}
}

func TestAndroidConversationMessageLongPressCopyWithRetainFrames(t *testing.T) {
	locale.Apply(locale.Chinese())
	a := &client{
		page:   conversation,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		run: mobile.RunView{
			ID:          "r1",
			Title:       "Test",
			Status:      "succeeded",
			Runtime:     "codex",
			WorkspaceID: "p1",
			Prompt:      "用户消息测试复制功能",
			Result:      &agentrun.Result{FinalMessage: "助手回复 **Markdown** 复制测试"},
		},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	root := el.Root(a)
	root.RetainFrames()
	var router input.Router
	var ops op.Ops
	now := time.Unix(4000, 0)
	frame := func() {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(390, 812)),
			Now:         now,
		}
		root.Layout(gtx)
		router.Frame(&ops)
	}
	findLabel := func(match func(string) bool) (f32.Point, bool) {
		nodes := router.AppendSemantics(nil)
		var walk func(n input.SemanticNode) (f32.Point, bool)
		walk = func(n input.SemanticNode) (f32.Point, bool) {
			if match(n.Desc.Label) && !n.Desc.Bounds.Empty() {
				b := n.Desc.Bounds
				return f32.Pt(float32(b.Min.X+b.Max.X)/2, float32(b.Min.Y+b.Max.Y)/2), true
			}
			for _, c := range n.Children {
				if pt, ok := walk(c); ok {
					return pt, true
				}
			}
			return f32.Point{}, false
		}
		for _, n := range nodes {
			if pt, ok := walk(n); ok {
				return pt, true
			}
		}
		return f32.Point{}, false
	}

	frame()
	frame()

	// 1. User bubble: long-press with realistic sub-pixel touch jitter -> Select All -> Copy.
	userPos, ok := findLabel(func(s string) bool { return s == "用户消息测试复制功能" })
	if !ok {
		t.Fatal("user bubble text not found in semantics")
	}
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: userPos})
	frame()
	now = now.Add(520 * time.Millisecond)
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(userPos.X+0.5, userPos.Y+0.5)})
	frame()
	if !root.HasTouchOverlay() {
		t.Fatal("user bubble long-press did not activate touch overlay")
	}
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: userPos})
	frame()
	frame()
	selAllPos, ok := findLabel(func(s string) bool { return s == "全选" })
	if !ok {
		t.Fatal("missing 全选 pill on user bubble")
	}
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 2, Position: selAllPos})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 2, Position: selAllPos})
	frame()
	frame()
	copyPos, ok := findLabel(func(s string) bool { return s == "复制" })
	if !ok {
		t.Fatal("missing 复制 pill on user bubble after Select All")
	}
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 3, Position: copyPos})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 3, Position: copyPos})
	frame()
	_, data, copied := router.WriteClipboard()
	if !copied || string(data) != "用户消息测试复制功能" {
		t.Fatalf("user bubble Copy wrote %q (copied=%v), want full text", string(data), copied)
	}

	// 2. Assistant Markdown message: long-press with jitter -> Select All -> Copy.
	frame()
	mdPos, ok := findLabel(func(s string) bool { return strings.Contains(s, "助手回复") })
	if !ok {
		t.Fatal("assistant markdown text not found in semantics")
	}
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 4, Position: mdPos})
	frame()
	now = now.Add(520 * time.Millisecond)
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Touch, PointerID: 4, Position: f32.Pt(mdPos.X+0.5, mdPos.Y+0.5)})
	frame()
	if !root.HasTouchOverlay() {
		t.Fatal("markdown long-press did not activate touch overlay")
	}
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 4, Position: mdPos})
	frame()
	frame()
	selAllPos, ok = findLabel(func(s string) bool { return s == "全选" })
	if !ok {
		t.Fatal("missing 全选 pill on markdown message")
	}
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 5, Position: selAllPos})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 5, Position: selAllPos})
	frame()
	frame()
	copyPos, ok = findLabel(func(s string) bool { return s == "复制" })
	if !ok {
		t.Fatal("missing 复制 pill on markdown message after Select All")
	}
	// Tap near the top-left rounded corner of the 复制 pill with slight thumb jitter
	// (the old UniformRRect + unbacked padding leaked through to RootWidget.blur).
	var copyBounds image.Rectangle
	var walkBounds func(n input.SemanticNode)
	walkBounds = func(n input.SemanticNode) {
		if n.Desc.Label == "复制" && !n.Desc.Bounds.Empty() {
			copyBounds = n.Desc.Bounds
		}
		for _, c := range n.Children {
			walkBounds(c)
		}
	}
	for _, n := range router.AppendSemantics(nil) {
		walkBounds(n)
	}
	cornerPos := f32.Pt(float32(copyBounds.Min.X)+1, float32(copyBounds.Min.Y)+1)
	_ = copyPos
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 6, Position: cornerPos})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Touch, PointerID: 6, Position: f32.Pt(cornerPos.X+3, cornerPos.Y+2)})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 6, Position: f32.Pt(cornerPos.X+3, cornerPos.Y+2)})
	frame()
	_, data, copied = router.WriteClipboard()
	if !copied || string(data) != "助手回复 Markdown 复制测试" {
		t.Fatalf("markdown corner-tap Copy wrote %q (copied=%v), want full markdown text", string(data), copied)
	}
}
