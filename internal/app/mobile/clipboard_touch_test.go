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
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/theme"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/teamlog"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestAndroidReplyDockLongPressPasteAcrossKeyboardAndExpansion(t *testing.T) {
	a := &client{
		page:   conversation,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		run:    mobile.RunView{ID: "r1", Title: "Test", Status: "succeeded", Runtime: "codex", WorkspaceID: "p1", Prompt: "hi"},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	assertDockPressAcrossKeyboard(t, a, "追加指令", &a.draft)
}

func TestPhoneTeamDockLongPressAcrossKeyboard(t *testing.T) {
	a := teamTestClient(t)
	a.mode = "team"
	assertDockPressAcrossKeyboard(t, a, "团队指令", &a.team.chatDraft)
}

func assertDockPressAcrossKeyboard(t *testing.T, a *client, label string, draft *string) {
	t.Helper()
	locale.Apply(locale.Chinese())
	prev := theme.ReducedMotion
	defer func() { theme.ReducedMotion = prev }()
	theme.ReducedMotion = false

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
	pos, ok := findSemanticTextboxCenter(&router, label)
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
	if *draft != "从剪贴板粘贴的消息" {
		t.Fatalf("draft = %q, want %q", *draft, "从剪贴板粘贴的消息")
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
			Queued:      []worker.QueuedInstruction{{ID: "q1", Text: "后续任务\t保留制表符"}},
			Result:      &agentrun.Result{FinalMessage: "助手回复 **Markdown** 复制测试"},
		},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	checkMessageLongPressCopy(t, a)
}

func TestTeamSentMessageCopy(t *testing.T) {
	locale.Apply(locale.Chinese())
	a := teamTestClient(t)
	a.mode = "team"
	a.openTeamJob("j1")
	s := &a.team.session
	s.session = teamlog.Session{ID: s.taskID, Status: "running", Attempt: 1}
	s.records = []teamlog.Record{
		{Turn: 1, Owner: true, Event: agentrun.Event{Kind: agentrun.KindMessage, Text: "用户消息测试复制功能"}},
		{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindMessage, Text: "助手回复 **Markdown** 复制测试"}},
	}
	a.syncTeamSessionMessages(true)
	checkMessageLongPressCopy(t, a)
}

func checkMessageLongPressCopy(t *testing.T, a *client) {
	t.Helper()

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
	if !a.inTeamMode() {
		tap := func(label string) {
			t.Helper()
			frame()
			pos, ok := findLabel(func(s string) bool { return strings.Contains(s, label) })
			if !ok {
				t.Fatalf("missing %q", label)
			}
			router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 7, Position: pos})
			frame()
			router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 7, Position: pos})
			frame()
			frame()
		}
		tap("后续任务")
		tap("复制待发送消息")
		if _, data, copied := router.WriteClipboard(); !copied || string(data) != "后续任务\t保留制表符" {
			t.Fatalf("pending copy wrote %q", data)
		}
	}
}

func TestRenameAlertCaretAndLongPressScrubAcrossKeyboard(t *testing.T) {
	locale.Apply(locale.Chinese())
	a := &client{
		page:   conversation,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		run: mobile.RunView{
			ID: "r1", ConversationID: "c1", WorkspaceID: "p1",
			Title: "修复切换项目后对话丢失的问题", Status: "succeeded", Runtime: "codex",
		},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	a.openRunMenu(a.run, true)
	a.runMenu.mode = runMenuRename
	a.runMenu.titleDraft = a.run.Title
	a.runMenu.renameFocusPending = true

	root := el.Root(a)
	root.RetainFrames()
	var router input.Router
	var ops op.Ops
	now := time.Unix(5000, 0)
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
	frame(812)
	if a.runMenu.renameFocusPending {
		t.Fatal("rename input did not acquire focus and place caret")
	}
	pos, ok := findSemanticTextboxCenter(&router, "会话标题")
	if !ok {
		t.Fatal("rename textbox not found")
	}

	// Hold finger on rename input while Android opens the soft keyboard (812 -> 460):
	// input must stay stationary so long-press and caret scrubbing never cancel.
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: pos})
	for _, h := range []int{812, 720, 600, 520, 460, 460} {
		now = now.Add(40 * time.Millisecond)
		if st := frame(h); st == input.TextInputClose {
			t.Fatalf("keyboard closed during hold at height %d", h)
		}
		if p, ok := findSemanticTextboxCenter(&router, "会话标题"); !ok || p != pos {
			t.Fatalf("rename input moved under finger at height %d: %v -> %v", h, pos, p)
		}
	}
	now = now.Add(300 * time.Millisecond)
	frame(460)
	if !root.HasTouchOverlay() {
		t.Fatal("long-press on rename input did not activate caret magnifier overlay")
	}

	// Scrub caret horizontally to the left while holding.
	dragPos := f32.Pt(pos.X-64, pos.Y)
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Touch, PointerID: 1, Position: dragPos})
	now = now.Add(32 * time.Millisecond)
	frame(460)
	if !root.HasTouchOverlay() {
		t.Fatal("caret magnifier overlay disappeared during horizontal scrub")
	}
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: dragPos})
	frame(460)

	// Stationary long-press + release opens selection/clipboard pill (全选 / 粘贴).
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 2, Position: pos})
	frame(460)
	now = now.Add(520 * time.Millisecond)
	frame(460)
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 2, Position: pos})
	frame(460)
	frame(460)
	if _, ok := findSemanticTextboxCenter(&router, "全选"); !ok {
		t.Fatal("expected 全选 pill after stationary long-press on rename input")
	}
	if _, ok := findSemanticTextboxCenter(&router, "粘贴"); !ok {
		t.Fatal("expected 粘贴 pill after stationary long-press on rename input")
	}
}

func TestPhoneTeamChatKeyboardResize(t *testing.T) {
	a := teamTestClient(t)
	a.mode = "team"
	const draft = "检查移动端构建"
	a.team.chatDraft = draft
	router, frame := focusTouchInput(t, "team-chat-input", "团队指令", a)
	want := draft
	for _, h := range []int{812, 620, 440, 340, 340, 540, 812} {
		if h == 340 && want == draft {
			end := len([]rune(draft))
			router.Queue(key.EditEvent{Range: key.Range{Start: end, End: end}, Text: "状态"})
			want += "状态"
		}
		if state := frame(h); state == input.TextInputClose || a.team.chatDraft != want {
			t.Fatalf("team chat lost focus or text at height %d: state=%v draft=%q", h, state, a.team.chatDraft)
		}
		// The dock follows the bottom edge as the keyboard resizes the viewport.
		if pos, ok := findSemanticTextboxCenter(router, "团队指令"); !ok || pos.Y < 18 || pos.Y > float32(h)-18 {
			t.Fatalf("team chat editor outside viewport at height %d: %v", h, pos)
		}
	}
}

func TestPhoneTeamDecisionKeyboardResize(t *testing.T) {
	a := teamTestClient(t)
	a.mode, a.team.view = "team", "pending"
	a.team.snapshot.State.Decisions = []domain.Decision{{ID: "d1", Question: "是否继续？"}}
	router, frame := focusTouchInput(t, "decision-draft-d1", "自定义回复 d1", a)
	for _, h := range []int{670, 420, 360, 520, 812} {
		if frame(h) == input.TextInputClose {
			t.Fatalf("lost decision input focus at height %d", h)
		}
		if _, visible := findSemanticTextboxCenter(router, "用量"); visible != (h == 812) {
			t.Fatalf("unexpected bottom tab visibility at height %d: %t", h, visible)
		}
	}
}

// TestAllMobileInputsLongPressAndCaretScrub enforces AGENTS.md's team rule:
// every mobile/tablet input must support focus, visible caret (including empty
// placeholder), long-press paste/select-all, and horizontal caret scrubbing.
func TestAllMobileInputsLongPressAndCaretScrub(t *testing.T) {
	locale.Apply(locale.Chinese())
	type tc struct {
		name  string
		label string
		w, h  int
		setup func() *client
	}
	teamReply := func() *client {
		a := teamTestClient(t)
		a.mode, a.team.view = "team", "channel"
		a.team.snapshot.State.Jobs[0].Enabled = true
		a.team.chatReplyTo = a.team.snapshot.State.Jobs[0].TaskID
		a.team.chatDraft = "继续检查同一任务的改动"
		return a
	}
	hubChannel := func() *client {
		a := teamReply()
		a.team.snapshot.State.Engine = "hub"
		a.team.snapshot.State.Connected = true
		a.team.chatReplyTo = ""
		return a
	}
	cases := []tc{
		{name: "loop-phone", label: "新建目标 Loop", w: 390, h: 812, setup: func() *client { return loopConsoleClient(t) }},
		{name: "loop-tablet", label: "新建目标 Loop", w: 1200, h: 800, setup: func() *client { return loopConsoleClient(t) }},
		{name: "hub-console-phone", label: "搜索内容", w: 390, h: 812, setup: func() *client { return consoleSearchClient(t) }},
		{name: "hub-console-tablet", label: "搜索内容", w: 1200, h: 800, setup: func() *client { return consoleSearchClient(t) }},
		{name: "hub-main", label: "团队指令", w: 390, h: 812, setup: hubChannel},
		{name: "hub-topic", label: "团队指令", w: 390, h: 812, setup: func() *client { return hubTopicClient(t) }},
		{name: "hub-tablet", label: "团队指令", w: 1200, h: 800, setup: hubChannel},
		{name: "team-topic", label: "团队指令", w: 390, h: 812, setup: func() *client { return topicChatClient(t) }},
		{name: "team-channel-reply", label: "团队指令", w: 390, h: 812, setup: teamReply},
		{name: "tablet-team-channel-reply", label: "团队指令", w: 1200, h: 800, setup: teamReply},
		{
			name:  "phone-compose-empty",
			label: "任务内容",
			w:     390, h: 812,
			setup: func() *client {
				return &client{
					page: compose, device: worker.Info{ID: "mac", Name: "Mac"},
					project: "p1", harness: "codex",
					host: mobile.HostSnapshot{Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}}},
				}
			},
		},
		{
			name:  "phone-compose-text",
			label: "任务内容",
			w:     390, h: 812,
			setup: func() *client {
				return &client{
					page: compose, device: worker.Info{ID: "mac", Name: "Mac"},
					project: "p1", harness: "codex", draft: "检查新建任务光标与滑动定位",
					host: mobile.HostSnapshot{Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}}},
				}
			},
		},
		{
			name:  "ipad-landscape-reply",
			label: "追加指令",
			w:     1200, h: 800,
			setup: func() *client {
				a := &client{page: conversation, run: mobile.RunView{ID: "r1", Status: "succeeded", Prompt: "hello"}, draft: "在全屏会话中长按并滑动光标"}
				a.scroll = kit.MessageScroller(nil, 92, a.row)
				a.setMessages()
				return a
			},
		},
		{
			name:  "ipad-compose-text",
			label: "任务内容",
			w:     1200, h: 800,
			setup: func() *client {
				return &client{
					page: compose, device: worker.Info{ID: "mac", Name: "Mac"},
					project: "p1", harness: "codex", draft: "iPad 新建任务光标测试",
					host: mobile.HostSnapshot{Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}}},
				}
			},
		},
		{
			name:  "custom-model",
			label: "自定义模型",
			w:     390, h: 812,
			setup: func() *client {
				a := &client{
					page: compose, device: worker.Info{ID: "mac", Name: "Mac"},
					project: "p1", harness: "codex",
					composePicker: composePickerRuntime, customModelOpen: true, customModelDraft: "gpt-5.4",
					host: mobile.HostSnapshot{Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}}},
				}
				return a
			},
		},
		{
			name:  "queued-edit",
			label: "待发送消息内容",
			w:     390, h: 812,
			setup: func() *client {
				a := &client{
					page: conversation, device: worker.Info{ID: "mac", Name: "Mac"},
					run: mobile.RunView{ID: "r1", Status: "running", Runtime: "codex", Prompt: "hi"},
				}
				a.scroll = kit.MessageScroller(nil, 92, a.row)
				a.setMessages()
				a.openQueuedEdit("q1", "追加测试消息")
				return a
			},
		},
		{
			name:  "phone-team-chat-input",
			label: "团队指令",
			w:     390, h: 812,
			setup: func() *client {
				a := teamTestClient(t)
				a.mode = "team"
				a.team.chatDraft = "检查团队指令的光标与滑动定位"
				return a
			},
		},
		{
			name:  "tablet-queued-edit",
			label: "待发送消息内容",
			w:     1200, h: 800,
			setup: func() *client { return workbenchQueuedEditorClient(t) },
		},
		{
			name:  "pair-address",
			label: "电脑地址",
			w:     390, h: 812,
			setup: func() *client {
				return &client{page: pairing, address: "192.168.1.10:9232"}
			},
		},
		{
			name:  "team-session-cancelling",
			label: "任务追加指令",
			w:     390, h: 812,
			setup: func() *client {
				a := teamTestClient(t)
				a.mode = "team"
				a.openTeamJob("j1")
				a.team.session.session.Status = "cancelling"
				*a.teamDraftPtr(&a.team.jobFollowDrafts, "j1") = "保留尚未发送的草稿"
				return a
			},
		},
		{
			name:  "team-session-question",
			label: "执行范围",
			w:     390, h: 812,
			setup: func() *client { return teamQuestionClient(t) },
		},
		{
			name:  "team-decision-reply",
			label: "自定义回复 d1",
			w:     390, h: 812,
			setup: func() *client {
				a := &client{
					page: inbox, mode: "team",
					device: worker.Info{ID: "mac", Name: "Mac"},
					team: mobileTeamState{
						view: "pending", loaded: true,
						snapshot: worker.TeamSnapshot{
							PendingCount: 1,
							State: domain.State{
								Decisions: []domain.Decision{{ID: "d1", Question: "是否继续？", Options: []string{"继续"}}},
							},
						},
					},
				}
				ptr := a.teamDraftPtr(&a.team.decisionDrafts, "d1")
				*ptr = "自定义答复文本"
				return a
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := c.setup()
			root := el.Root(a)
			root.RetainFrames()
			var router input.Router
			var ops op.Ops
			now := time.Unix(6000, 0)
			frame := func() {
				ops.Reset()
				root.Layout(layout.Context{
					Ops:         &ops,
					Source:      router.Source(),
					Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
					Constraints: layout.Exact(image.Pt(c.w, c.h)),
					Now:         now,
				})
				router.Frame(&ops)
			}
			frame()
			frame()
			pos, ok := findSemanticTextboxCenter(&router, c.label)
			if !ok {
				t.Fatalf("missing textbox %q", c.label)
			}
			// 1. Tap to focus.
			router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: pos})
			frame()
			router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: pos})
			frame()
			if st := router.TextInputState(); st != input.TextInputOpen {
				t.Fatalf("tap did not focus/open IME: state=%v", st)
			}
			// Exercise hardware navigation before returning to touch selection.
			frame()
			router.Queue(key.Event{Name: key.NameDownArrow, Modifiers: key.ModCommand, State: key.Press})
			frame()
			frame()
			end := router.EditorState().Selection.Start
			router.Queue(key.Event{Name: key.NameUpArrow, Modifiers: key.ModCommand | key.ModShift, State: key.Press})
			frame()
			frame()
			if sel := router.EditorState().Selection.Range; sel.Start != 0 || sel.End != end {
				t.Fatalf("Command-Shift-Up: got %+v, want 0..%d", sel, end)
			}
			// 2. Stationary long-press -> magnifier active, release -> 粘贴 pill visible.
			// The team dock moves into the bottom bar's place after focus.
			pos, ok = findSemanticTextboxCenter(&router, c.label)
			if !ok {
				t.Fatalf("missing focused textbox %q", c.label)
			}
			router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 2, Position: pos})
			frame()
			now = now.Add(520 * time.Millisecond)
			frame()
			if !root.HasTouchOverlay() {
				t.Fatalf("long-press on %q did not activate touch magnifier", c.label)
			}
			// 3. Drag horizontally while holding -> caret scrub stays active.
			dragPos := f32.Pt(pos.X-36, pos.Y)
			router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Touch, PointerID: 2, Position: dragPos})
			now = now.Add(32 * time.Millisecond)
			frame()
			if !root.HasTouchOverlay() {
				t.Fatalf("caret magnifier disappeared while scrubbing %q", c.label)
			}
			router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 2, Position: dragPos})
			frame()
			// 4. Stationary long-press + release -> 粘贴 pill appears.
			router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 3, Position: pos})
			frame()
			now = now.Add(520 * time.Millisecond)
			frame()
			router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 3, Position: pos})
			frame()
			frame()
			if _, ok := findSemanticTextboxCenter(&router, "粘贴"); !ok {
				t.Fatalf("missing 粘贴 pill after long-pressing %q", c.label)
			}
		})
	}
}

func topicChatClient(t *testing.T) *client {
	a := teamTestClient(t)
	a.mode = "team"
	a.team.snapshot.State.Channels = []domain.Channel{{Slug: "ci", Name: "CI"}}
	a.openTeamTopic("ci")
	a.team.switchChatDraft()
	a.team.chatDraft = "继续核对这个工作主题的项目进度"
	return a
}

func hubTopicClient(t *testing.T) *client {
	a := topicChatClient(t)
	a.team.snapshot.State.Engine = "hub"
	a.team.snapshot.State.Connected = true
	return a
}

func loopConsoleClient(t *testing.T) *client {
	a := teamTestClient(t)
	a.mode = "team"
	a.team.snapshot.State.Engine = "hub"
	a.team.snapshot.State.Connected = true
	a.openTeamConsole("loops")
	a.team.console.NewLoop()
	return a
}

func consoleSearchClient(t *testing.T) *client {
	a := teamTestClient(t)
	a.mode = "team"
	a.team.snapshot.State.Engine = "hub"
	a.team.snapshot.State.Connected = true
	a.openTeamConsole("home")
	a.team.console.Search()
	return a
}
