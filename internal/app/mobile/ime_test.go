package mobile

import (
	"image"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/transfer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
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

func focusTouchInput(t *testing.T, name, label string, a el.View) (*input.Router, func(int) input.TextInputState) {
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
	return &router, frame
}
func assertTouchInputStaysOpenWhenKeyboardShrinks(t *testing.T, name, label string, a *client) {
	t.Helper()
	_, frame := focusTouchInput(t, name, label, a)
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

func TestInputLongPressKeepsKeyboardOpenAndOpensActionMenu(t *testing.T) {
	a := &client{
		page:   conversation,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		draft:  "hello world 测试文本",
		run:    mobile.RunView{ID: "r1", Title: "Test", Status: "succeeded", Runtime: "codex", WorkspaceID: "p1", Prompt: "hi"},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	root := el.Root(a)
	var router input.Router
	var ops op.Ops
	now := time.Unix(1000, 0)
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
		router.Frame(gtx.Ops)
		return router.TextInputState()
	}

	frame(812)
	tapPos, ok := findSemanticTextboxCenter(&router, "追加指令")
	if !ok {
		t.Fatal("reply textbox not found")
	}
	// Tap once to focus & open IME.
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: tapPos})
	frame(812)
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: tapPos})
	if st := frame(812); st != input.TextInputOpen {
		t.Fatalf("expected TextInputOpen on tap, got %v", st)
	}

	// Viewport shrinks for soft keyboard; locate updated textbox position.
	frame(440)
	holdPos, ok := findSemanticTextboxCenter(&router, "追加指令")
	if !ok {
		t.Fatal("reply textbox not found when IME open")
	}

	// Press and hold inside the focused input: keyboard must NEVER close!
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 2, Position: holdPos})
	if st := frame(440); st == input.TextInputClose {
		t.Fatal("touch press inside focused input closed the soft keyboard")
	}
	now = now.Add(480 * time.Millisecond)
	if st := frame(440); st == input.TextInputClose {
		t.Fatal("long press hold inside focused input closed the soft keyboard")
	}
	if !root.HasTouchOverlay() {
		t.Fatal("expected caret scrub indicator active while holding")
	}

	// Lift finger without dragging: floating Paste / Select All menu opens and keyboard stays open.
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 2, Position: holdPos})
	if st := frame(440); st == input.TextInputClose {
		t.Fatal("lifting after long press closed the soft keyboard")
	}
	if !root.HasTouchOverlay() {
		t.Fatal("expected floating input action menu to open after stationary long press")
	}
	frame(440)
	if _, ok := findSemanticTextboxCenter(&router, "粘贴"); !ok {
		t.Fatal("expected 粘贴 button in floating input menu")
	}
	selAllPos, ok := findSemanticTextboxCenter(&router, "全选")
	if !ok {
		t.Fatal("expected 全选 button in floating input menu")
	}

	// Tapping 全选 after a realistic human delay (> 250ms) must NOT self-dismiss
	// the floating menu on pointer.Press; it keeps keyboard open and reveals 复制/剪切.
	now = now.Add(1500 * time.Millisecond)
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 3, Position: selAllPos})
	if st := frame(440); st == input.TextInputClose {
		t.Fatal("pressing 全选 on floating menu closed the soft keyboard")
	}
	if !root.HasTouchOverlay() {
		t.Fatal("floating input menu self-dismissed on pointer.Press before Release")
	}
	now = now.Add(60 * time.Millisecond)
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 3, Position: selAllPos})
	frame(440)
	frame(440)
	if _, ok := findSemanticTextboxCenter(&router, "复制"); !ok {
		t.Fatal("expected 复制 button after 全选")
	}
	if _, ok := findSemanticTextboxCenter(&router, "剪切"); !ok {
		t.Fatal("expected 剪切 button after 全选")
	}

	// Now wait another 2 seconds and tap 粘贴: it must request clipboard read and
	// actually replace the selected text with the pasted content.
	pastePos, ok := findSemanticTextboxCenter(&router, "粘贴")
	if !ok {
		t.Fatal("expected 粘贴 button after 全选")
	}
	now = now.Add(2 * time.Second)
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 4, Position: pastePos})
	if st := frame(440); st == input.TextInputClose {
		t.Fatal("pressing 粘贴 on floating menu closed the soft keyboard")
	}
	if !root.HasTouchOverlay() {
		t.Fatal("floating input menu self-dismissed when pressing 粘贴 after 2s delay")
	}
	now = now.Add(60 * time.Millisecond)
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 4, Position: pastePos})
	frame(440)
	frame(440)
	if !router.ClipboardRequested() {
		t.Fatal("tapping 粘贴 did not request clipboard read")
	}
	router.Queue(transfer.DataEvent{
		Type: "application/text",
		Open: func() io.ReadCloser {
			return io.NopCloser(strings.NewReader("粘贴进来的内容"))
		},
	})
	frame(440)
	if a.draft != "粘贴进来的内容" {
		t.Fatalf("draft after paste = %q, want %q", a.draft, "粘贴进来的内容")
	}
}

func TestInputLongPressAndSlideMovesCaretWithoutClosingKeyboard(t *testing.T) {
	a := &client{
		page:   conversation,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		draft:  "abcdefghijkl 测试光标左右滑动",
		run:    mobile.RunView{ID: "r1", Title: "Test", Status: "succeeded", Runtime: "codex", WorkspaceID: "p1", Prompt: "hi"},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	root := el.Root(a)
	var router input.Router
	var ops op.Ops
	now := time.Unix(2000, 0)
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
		router.Frame(gtx.Ops)
		return router.TextInputState()
	}

	frame(812)
	tapPos, ok := findSemanticTextboxCenter(&router, "追加指令")
	if !ok {
		t.Fatal("reply textbox not found")
	}
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: tapPos})
	frame(812)
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: tapPos})
	frame(812)
	frame(440)

	centerPos, ok := findSemanticTextboxCenter(&router, "追加指令")
	if !ok {
		t.Fatal("reply textbox not found when IME open")
	}

	// Press & hold, then drag left and right to slide caret.
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 2, Position: centerPos})
	if st := frame(440); st == input.TextInputClose {
		t.Fatal("press closed keyboard")
	}
	now = now.Add(480 * time.Millisecond)
	frame(440)

	leftPos := f32.Pt(centerPos.X-90, centerPos.Y)
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Touch, PointerID: 2, Position: leftPos})
	if st := frame(440); st == input.TextInputClose {
		t.Fatal("left scrub closed keyboard")
	}
	if !root.HasTouchOverlay() {
		t.Fatal("expected scrub magnifier while dragging left")
	}

	// Lift after scrubbing left: magnifier closes, no popup menu interrupts typing,
	// keyboard stays open, and typing inserts near the scrubbed caret instead of the end.
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 2, Position: leftPos})
	if st := frame(440); st == input.TextInputClose {
		t.Fatal("release after cursor scrub closed keyboard")
	}
	if root.HasTouchOverlay() {
		t.Fatal("expected scrub magnifier and menu cleared on release after scrubbing")
	}
	router.Queue(key.EditEvent{Text: "X"})
	frame(440)
	if !strings.Contains(a.draft, "X") || strings.HasSuffix(a.draft, "X") {
		t.Fatalf("expected scrubbed caret to insert before end, got %q", a.draft)
	}
}

func TestSendKeepsConversationMounted(t *testing.T) {
	for _, label := range []string{"发送", "排队"} {
		t.Run(label, func(t *testing.T) {
			a := &client{page: conversation, draft: "继续", run: mobile.RunView{ID: "r", ConversationID: "c", Shared: true, Status: "succeeded", Prompt: "原始消息"}}
			if label != "发送" {
				a.run.Status = "running"
				a.run.CanSteer = true
			}
			a.scroll = kit.MessageScroller(nil, 92, a.row)
			a.setMessages()
			scroller := a.scroll
			defer a.stopPoll()
			router, frame := focusTouchInput(t, "send", "追加指令", a)
			check := func(stage string) {
				t.Helper()
				if frame(480) == input.TextInputClose {
					t.Fatalf("keyboard closed during %s", stage)
				}
				if _, ok := findSemanticTextboxCenter(router, "追加指令"); !ok {
					t.Fatalf("composer disappeared during %s", stage)
				}
			}
			check("typing")
			if _, ok := findSemanticTextboxCenter(router, "立即调整"); ok {
				t.Fatal("unexpected direct steer button")
			}
			pos, ok := findSemanticTextboxCenter(router, label)
			if !ok {
				t.Fatal("missing send button")
			}
			router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 2, Position: pos})
			check("press")
			// Cancel the network action and drive the pending and success frames directly.
			router.Queue(pointer.Event{Kind: pointer.Cancel, Source: pointer.Touch, PointerID: 2})
			a.busy = true
			check("pending")
			a.busy = false
			next := a.run
			next.Status = "running"
			next.CanSteer = true
			a.finishSend(next)
			check("success")
			if stop, ok := findSemanticTextboxCenter(router, "中断"); !ok || stop.X != pos.X || stop.Y < pos.Y-1 || stop.Y > pos.Y+1 {
				t.Fatalf("stop button at %v (present %v), want send position %v", stop, ok, pos)
			}
			if a.opening || a.scroll != scroller || len(a.messages) == 0 || a.draft != "" {
				t.Fatal("send reset conversation or left draft in place")
			}
		})
	}
}

func TestFastSendTapsKeepIME(t *testing.T) {
	a := &client{}
	fired := 0
	v := el.ViewFunc(func(cx *el.Context) el.Element {
		btn := primaryButton("发送", nil, false)
		a.attachTap(cx, "send", btn, false, func() { fired++ }, "reply")
		return el.Div().WFull().HFull().Child(el.TextArea().ID("reply").Name("输入").Bind(&a.draft).MinH(el.Dp(48)), btn)
	})
	router, frame := focusTouchInput(t, "fast send", "输入", v)
	frame(480)
	for i := 1; i <= 3; i++ {
		pos, ok := findSemanticTextboxCenter(router, "发送")
		if !ok {
			t.Fatal("missing send button")
		}
		a.taps["send"].lastFiredAt = time.Time{}
		router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 2, Position: pos}, pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 2, Position: pos})
		for j := 0; j < 3; j++ {
			if frame(480) == input.TextInputClose {
				t.Fatalf("keyboard closed at tap %d frame %d", i, j)
			}
		}
		if fired != i {
			t.Fatalf("tap %d: fired %d times", i, fired)
		}
	}
}

func TestReplyGrowth(t *testing.T) {
	prev := theme.ReducedMotion
	defer func() { theme.ReducedMotion = prev }()
	theme.ReducedMotion = false
	a := &client{page: conversation, draft: "一", run: mobile.RunView{ID: "r1", Status: "running", Runtime: "codex"}}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	root := el.Root(a)
	var router input.Router
	var ops op.Ops
	now := time.Unix(1000, 0)
	buttons := map[string]float32{}
	frame := func() int {
		ops.Reset()
		now = now.Add(16 * time.Millisecond)
		root.Layout(layout.Context{Ops: &ops, Source: router.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(390, 440)), Now: now})
		router.Frame(&ops)
		for _, name := range []string{"添加图片", "排队"} {
			pt, ok := findSemanticTextboxCenter(&router, name)
			if !ok {
				t.Fatalf("missing %s", name)
			}
			if y, seen := buttons[name]; seen && y != pt.Y {
				t.Fatalf("%s moved from %v to %v", name, y, pt.Y)
			}
			buttons[name] = pt.Y
		}
		for _, n := range router.AppendSemantics(nil) {
			if n.Desc.Label == "追加指令" && n.Desc.Bounds.Dy() >= 30 {
				return n.Desc.Bounds.Min.Y
			}
		}
		t.Fatal("missing reply input")
		return 0
	}
	one := frame()
	a.draft = "一\n二\n三"
	var positions []int
	for range 14 {
		positions = append(positions, frame())
	}
	three := positions[len(positions)-1]

	if one-three < 25 || positions[4] >= one || positions[4] <= three {
		t.Fatalf("expansion from %d: %v", one, positions)
	}
	a.draft = "一\n二\n三\n四"
	for range 14 {
		if y := frame(); y != three {
			t.Fatalf("four lines moved top to %d from %d", y, three)
		}
	}
	a.draft = "一"
	for i := range positions {
		positions[i] = frame()
	}
	if positions[4] <= three || positions[4] >= one || positions[len(positions)-1] != one {
		t.Fatalf("collapse from %d: %v", three, positions)
	}
	a.draft = "一\n二"
	for range 4 {
		frame()
	}
	a.draft = "一"
	for range 14 {
		frame()
	}
	if y := frame(); y != one {
		t.Fatalf("interrupted expansion top = %d want %d", y, one)
	}
	theme.ReducedMotion = true
	a.draft = strings.Repeat("多行输入", 30)
	if y := frame(); y != three {
		t.Fatalf("reduced motion soft wrap top = %d want %d", y, three)
	}
}

func TestTapOutsideDismissesKeyboardOnFirstTap(t *testing.T) {
	prev := theme.ReducedMotion
	defer func() { theme.ReducedMotion = prev }()
	theme.ReducedMotion = false

	makeConv := func() *client {
		a := &client{
			page:   conversation,
			device: worker.Info{ID: "mac", Name: "MacBook Pro"},
			host: mobile.HostSnapshot{
				Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}},
				Runtimes: map[string]bool{"codex": true},
				Runs: []mobile.RunView{
					{ID: "r1", ConversationID: "c1", WorkspaceID: "p1", Title: "Alpha", Status: "succeeded", Runtime: "codex"},
				},
			},
			run: mobile.RunView{
				ID:             "r1",
				ConversationID: "c1",
				WorkspaceID:    "p1",
				Title:          "Alpha",
				Status:         "succeeded",
				Runtime:        "codex",
				Prompt:         "请帮我排查这个问题，这里有很多文字内容。",
			},
		}
		for i := range 2 {
			a.run.Events = append(a.run.Events, agentrun.Event{
				Kind: agentrun.KindMessage,
				Text: "### 排查结果\n\n第一段回复内容，用来模拟真实的长对话场景。\n\n第二段回复内容。\n\n" + strings.Repeat("长消息内容测试 ", 4) + string(rune('A'+i)),
			})
		}
		a.scroll = kit.MessageScroller(nil, 92, a.row)
		a.setMessages()
		return a
	}

	makeCompose := func() *client {
		return &client{
			page:    compose,
			device:  worker.Info{ID: "mac", Name: "MacBook Pro"},
			project: "p1",
			harness: "codex",
			host: mobile.HostSnapshot{
				Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}},
				Runtimes: map[string]bool{"codex": true},
			},
		}
	}

	findContains := func(r *input.Router, sub string) (f32.Point, bool) {
		var walk func(n input.SemanticNode) (f32.Point, bool)
		walk = func(n input.SemanticNode) (f32.Point, bool) {
			if strings.Contains(n.Desc.Label, sub) && n.Desc.Bounds.Dx() > 10 && n.Desc.Bounds.Dy() > 10 {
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
		for _, n := range r.AppendSemantics(nil) {
			if pt, ok := walk(n); ok {
				return pt, true
			}
		}
		return f32.Point{}, false
	}

	for _, tc := range []struct {
		name   string
		build  func() *client
		label  string
		w, h   int
		target string
	}{
		{"conv-user-bubble", makeConv, "追加指令", 834, 900, "请帮我排查这个问题"},
		{"conv-markdown-body", makeConv, "追加指令", 834, 900, "第一段回复内容"},
		{"compose-dropdown", makeCompose, "任务内容", 834, 900, "选择项目"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := tc.build()
			root := &mobileRoot{a, el.Root(a)}
			var router input.Router
			var ops op.Ops
			now := time.Unix(1000, 0)
			frame := func() input.TextInputState {
				ops.Reset()
				now = now.Add(16 * time.Millisecond)
				root.Layout(layout.Context{
					Ops:         &ops,
					Source:      router.Source(),
					Now:         now,
					Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
					Constraints: layout.Exact(image.Pt(tc.w, tc.h)),
				})
				router.Frame(&ops)
				return router.TextInputState()
			}
			frame()
			fieldPos, ok := findSemanticTextboxCenter(&router, tc.label)
			if !ok {
				t.Fatalf("missing %s", tc.label)
			}
			router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: fieldPos})
			frame()
			router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: fieldPos})
			if st := frame(); st != input.TextInputOpen {
				t.Fatalf("expected TextInputOpen, got %v", st)
			}
			for range 10 {
				frame()
			}
			out, ok := findContains(&router, tc.target)
			if !ok {
				t.Fatalf("target %q not found", tc.target)
			}
			router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 2, Position: out})
			st1 := frame()
			router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 2, Position: out})
			st2 := frame()
			st3 := frame()
			t.Logf("tap #1 on %q at %v -> press=%v release=%v after=%v", tc.target, out, st1, st2, st3)
			if st1 != input.TextInputClose && st2 != input.TextInputClose && st3 != input.TextInputClose {
				t.Fatalf("tap #1 on %q at %v did NOT close keyboard (press=%v release=%v after=%v)", tc.target, out, st1, st2, st3)
			}
		})
	}
}

func TestTeamCancellationKeepsDraftAcrossKeyboardResize(t *testing.T) {
	a := teamTestClient(t)
	a.mode = "team"
	a.openTeamJob("j1")
	a.team.session.session.Status = "cancelling"
	draft := a.teamDraftPtr(&a.team.jobFollowDrafts, "j1")
	*draft = "取消期间保留的草稿"
	_, frame := focusTouchInput(t, "team-cancelling", "任务追加指令", a)
	for _, h := range []int{812, 580, 420, 340, 340, 480, 812} {
		if h == 340 {
			a.team.session.session.Status = "cancelled"
		}
		if st := frame(h); st == input.TextInputClose || *draft != "取消期间保留的草稿" {
			t.Fatalf("lost draft or focus at %d: %q, %v", h, *draft, st)
		}
	}
}

func workbenchQueuedEditorClient(t *testing.T) *client {
	t.Helper()
	a := &client{
		page: conversation, device: worker.Info{ID: "mac", Name: "Mac"},
		run: mobile.RunView{ID: "r1", Status: "running", Runtime: "codex", Prompt: "hi"},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	a.openQueuedEdit("q1", "编辑队列消息的光标与选区测试")
	return a
}

func TestWorkbenchQueuedEditorKeyboardResize(t *testing.T) {
	for _, width := range []int{390, 1200} {
		a := workbenchQueuedEditorClient(t)
		root := el.Root(a)
		var router input.Router
		var ops op.Ops
		var top int
		for i, h := range []int{812, 812, 600, 520, 455, 340, 340, 600, 812} {
			ops.Reset()
			root.Layout(layout.Context{Ops: &ops, Source: router.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(width, h))})
			router.Frame(&ops)
			state := router.TextInputState()
			if i == 1 && state != input.TextInputOpen || i > 1 && (state == input.TextInputClose || a.queuedEdit.focusPending) {
				t.Fatalf("lost editor focus at %dx%d", width, h)
			}
			var bounds image.Rectangle
			var walk func([]input.SemanticNode)
			walk = func(nodes []input.SemanticNode) {
				for _, n := range nodes {
					if n.Desc.Label == "待发送消息内容" {
						bounds = n.Desc.Bounds
					}
					walk(n.Children)
				}
			}
			walk(router.AppendSemantics(nil))
			if i == 0 {
				top = bounds.Min.Y
			}
			if bounds.Empty() || bounds.Min.Y != top {
				t.Fatalf("editor moved at %dx%d: expected top %d, got %v", width, h, top, bounds)
			}
		}
	}
}

func TestTouchInputCommandArrowsAcrossKeyboardResize(t *testing.T) {
	for _, multi := range []bool{false, true} {
		a := &client{draft: "开头🙂结尾"}
		var edit el.InputEdit
		v := el.ViewFunc(func(cx *el.Context) el.Element {
			edit, _ = cx.InputSelection("reply")
			if multi {
				return a.boundDraftEditor(cx, "reply", "输入", "", &a.draft, false, 4, 48)
			}
			return a.styledInput(cx, "reply", "输入", "", &a.draft, false)
		})
		router, frame := focusTouchInput(t, "command arrows", "输入", v)
		frame(480)
		router.Queue(key.Event{Name: key.NameRightArrow, Modifiers: key.ModCommand, State: key.Press})
		frame(480)
		frame(480)
		if edit.Start != 5 || edit.End != 5 {
			t.Fatalf("multiline=%t: end %+v", multi, edit)
		}
		router.Queue(key.Event{Name: key.NameLeftArrow, Modifiers: key.ModCommand | key.ModShift, State: key.Press})
		frame(812)
		frame(812)
		if edit.Start != 0 || edit.End != 5 || a.draft != "开头🙂结尾" {
			t.Fatalf("multiline=%t: selection %+v", multi, edit)
		}
	}
}

func TestTeamChannelReplyKeepsDraftAcrossKeyboardResize(t *testing.T) {
	a := teamTestClient(t)
	a.mode, a.team.view = "team", "channel"
	a.team.snapshot.State.Jobs[0].Enabled = true
	a.team.chatReplyTo = "ts_1"
	a.team.chatDraft = "补充本次验收要求"
	router, frame := focusTouchInput(t, "team-channel-reply", "团队指令", a)
	var top float32
	for i, h := range []int{812, 580, 420, 340, 340, 480, 812} {
		if st := frame(h); st == input.TextInputClose || a.team.chatDraft != "补充本次验收要求" || a.team.chatReplyTo != "ts_1" {
			t.Fatalf("lost focus, draft or task at %d", h)
		}
		pos, ok := findSemanticTextboxCenter(router, "团队指令")
		if i == 0 {
			top = pos.Y
		}
		if !ok || pos.Y != top {
			t.Fatalf("reply editor moved during keyboard resize at height %d: %v, want %v", h, pos.Y, top)
		}
	}
}

func TestTeamTopicKeyboardResize(t *testing.T) {
	checkTeamTopicKeyboard(t, topicChatClient(t))
}
func TestHubTopicKeyboardResize(t *testing.T) {
	checkTeamTopicKeyboard(t, hubTopicClient(t))
}
func checkTeamTopicKeyboard(t *testing.T, a *client) {
	t.Helper()
	router, frame := focusTouchInput(t, "team-topic", "团队指令", a)
	var top float32
	for i, h := range []int{812, 580, 420, 340, 340, 480, 812} {
		if st := frame(h); st == input.TextInputClose || a.team.chatDraft != "继续核对这个工作主题的项目进度" || a.team.draftTopic != "ci" {
			t.Fatalf("lost focus, draft or task at %d", h)
		}
		pos, ok := findSemanticTextboxCenter(router, "团队指令")
		if i == 0 {
			top = pos.Y
		}
		if !ok || pos.Y != top {
			t.Fatalf("reply editor moved during keyboard resize at height %d: %v, want %v", h, pos.Y, top)
		}
	}
}

func TestHubConsoleKeyboardResize(t *testing.T) {
	testHubEditorResize(t, consoleSearchClient(t), "搜索内容")
}

func TestHubLoopKeyboardResize(t *testing.T) {
	testHubEditorResize(t, loopConsoleClient(t), "新建目标 Loop")
}

func testHubEditorResize(t *testing.T, a *client, label string) {
	t.Helper()
	router, frame := focusTouchInput(t, "team-console", label, a)
	var y float32
	for i, h := range []int{812, 580, 420, 340, 340, 480, 812} {
		st := frame(h)
		pos, ok := findSemanticTextboxCenter(router, label)
		if i == 0 {
			y = pos.Y
		}
		if !ok || st == input.TextInputClose || pos.Y != y {
			t.Fatalf("editor shifted or lost focus at height %d: %v want %v", h, pos.Y, y)
		}
	}
}
