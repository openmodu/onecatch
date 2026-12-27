package mobile

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
)

func findSemanticTextboxCenter(r *input.Router, label string) (f32.Point, bool) {
	nodes := r.AppendSemantics(nil)
	var walk func(n input.SemanticNode) (f32.Point, bool)
	walk = func(n input.SemanticNode) (f32.Point, bool) {
		if n.Desc.Label == label && n.Desc.Bounds.Dy() >= 30 {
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

func assertTouchInputStaysOpenWhenKeyboardShrinks(t *testing.T, name, label string, a *client) {
	t.Helper()
	root := el.Root(a)
	var router input.Router
	var ops op.Ops
	frame := func(h int) input.TextInputState {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(390, h)),
		}
		root.Layout(gtx)
		router.Frame(gtx.Ops)
		return router.TextInputState()
	}

	frame(812)
	tapPos, ok := findSemanticTextboxCenter(&router, label)
	if !ok {
		t.Fatalf("%s: textbox %q not found", name, label)
	}
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: tapPos})
	frame(812)
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: tapPos})
	if st := frame(812); st != input.TextInputOpen {
		t.Fatalf("%s: expected TextInputOpen on release, got %v", name, st)
	}
	for _, h := range []int{812, 620, 480, 400, 340, 340} {
		if st := frame(h); st == input.TextInputClose {
			t.Fatalf("%s: soft keyboard unexpectedly closed when viewport shrank to height %d", name, h)
		}
	}
}

func TestInputsStayOpenWhenKeyboardShrinksViewport(t *testing.T) {
	a := &client{
		page:    pairing,
		device:  worker.Info{ID: "mac", Name: "MacBook Pro"},
		devices: []worker.Info{{ID: "mac", Name: "MacBook Pro", BaseURL: "https://192.168.1.10:9232"}},
		host: mobile.HostSnapshot{
			Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}, {ID: "p2", Name: "Keel"}},
			Runtimes: map[string]bool{"codex": true, "claude": true, "agy": true},
		},
	}
	assertTouchInputStaysOpenWhenKeyboardShrinks(t, "pair-address", "电脑地址", a)
	assertTouchInputStaysOpenWhenKeyboardShrinks(t, "pair-code", "一次性配对码", a)

	a.page = compose
	a.project = "p1"
	a.harness = "codex"
	assertTouchInputStaysOpenWhenKeyboardShrinks(t, "compose-task", "任务内容", a)

	a.page = conversation
	a.run = mobile.RunView{ID: "r1", Title: "Test", Status: "running", Runtime: "codex", WorkspaceID: "p1", Prompt: "hi"}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	assertTouchInputStaysOpenWhenKeyboardShrinks(t, "chat-dock", "追加指令", a)

	a.openQueuedEdit("q1", "queued text")
	assertTouchInputStaysOpenWhenKeyboardShrinks(t, "queued-sheet", "待发送消息内容", a)

	a.closeQueuedEdit()
	a.openRunMenu(a.run, true)
	a.runMenu.mode = runMenuRename
	assertTouchInputStaysOpenWhenKeyboardShrinks(t, "rename-sheet", "会话标题", a)
}

func TestSingleTapSendSurvivesKeyboardCloseShift(t *testing.T) {
	fired := 0
	a := &client{
		page:    compose,
		device:  worker.Info{ID: "mac", Name: "MacBook Pro"},
		project: "p1",
		harness: "codex",
		host: mobile.HostSnapshot{
			Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}},
			Runtimes: map[string]bool{"codex": true},
		},
	}
	// Render a view with a bottom button attached via attachReliableTap that shifts
	// downward by 380dp between Press and Release (exact Android IME close behavior).
	v := el.ViewFunc(func(cx *el.Context) el.Element {
		btn := primaryButton("发送测试", nil, false)
		a.attachReliableTap(cx, "test-send", btn, false, func() { fired++ })
		return el.Div().WFull().HFull().Child(
			el.Div().Grow(),
			el.Div().Px(16).Pb(14).Child(btn),
		)
	})
	root := el.Root(v)
	var router input.Router
	var ops op.Ops
	frame := func(h int) {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(390, h)),
		}
		root.Layout(gtx)
		router.Frame(gtx.Ops)
	}
	// Frame with IME open (height 420): button is near Y=380.
	frame(420)
	btnPos, ok := findSemanticTextboxCenter(&router, "发送测试")
	if !ok {
		t.Fatal("send button not found")
	}
	// Press at IME-open position.
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: btnPos})
	frame(420)
	// Simulate Android IME closing BEFORE Release: viewport jumps to 812, shifting button down by 392dp!
	frame(812)
	// Release at the EXACT same glass coordinates where the finger pressed!
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: btnPos})
	frame(812)
	if fired != 1 {
		t.Fatalf("expected 1-tap send to fire once after IME shift, got fired=%d", fired)
	}
}
