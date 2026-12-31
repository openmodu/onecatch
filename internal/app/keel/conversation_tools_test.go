package keeldesktop

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestToolCodePresentationAndHighlight(t *testing.T) {
	e := &entry{kind: agentrun.KindToolUse, text: `Bash {"command":"git status --short","description":"检查工作区修改","timeout":1000}`}
	title, body, _ := toolDisplay(e)
	if title != "执行命令 · 检查工作区修改" {
		t.Fatal(title)
	}
	sections := toolCodeSections(e, "命令", body)
	if len(sections) != 2 || sections[0].text != "git status --short" || sections[0].language != "bash" || !strings.Contains(sections[1].text, "1000") {
		t.Fatalf("command or options lost: %+v", sections)
	}
	tokens, ok := core.CurrentHighlighter().Highlight(`echo "hello"`, core.HighlightOptions{Language: "bash", Style: "github"})
	if !ok || len(tokens) < 2 {
		t.Fatal("syntax highlighter not installed")
	}
	read := &entry{kind: agentrun.KindToolUse, text: `Read {"file_path":"/repo/main.go"}`}
	if toolResultLanguage(read, "package main") != "go" || toolResultLanguage(read, `{"ok":true}`) != "json" {
		t.Fatal("result language not recognized")
	}
}

func TestToolCodeDragAndButtonCopy(t *testing.T) {
	a := conversationFixture(t)
	e := &entry{key: "code-copy", kind: agentrun.KindToolUse, text: `Bash {"command":"echo hello_world","description":"输出测试文本"}`, details: []*entry{{text: "hello_world"}}}
	a.toggleConversation(e.key, false)
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return el.Div().WFull().HFull().P(20).Child(a.processItem(cx, e, false, false))
	}))
	router, frame, click := alignmentRouter(root, 700, 600, 1)
	node, ok := alignmentNode(router.AppendSemantics(nil), "echo hello_world", false)
	if !ok {
		t.Fatal("missing highlighted command")
	}
	start := f32.Pt(float32(node.Bounds.Min.X+1), float32(node.Bounds.Min.Y+node.Bounds.Dy()/2))
	end := f32.Pt(float32(node.Bounds.Max.X-1), start.Y)
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: start})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: end})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: end})
	frame()
	frame()
	selectionKey(router, frame, "C")
	_, data, copied := router.WriteClipboard()
	if !copied || !strings.Contains(string(data), "hello_world") {
		t.Fatalf("drag selection did not copy command: %q", data)
	}
	var buttons []image.Rectangle
	seen := map[image.Rectangle]bool{}
	var collect func([]input.SemanticNode)
	collect = func(nodes []input.SemanticNode) {
		for _, node := range nodes {
			if node.Desc.Label == locale.Current().Copy && node.Desc.Gestures&input.ClickGesture != 0 && !seen[node.Desc.Bounds] {
				seen[node.Desc.Bounds] = true
				buttons = append(buttons, node.Desc.Bounds)
			}
			collect(node.Children)
		}
	}
	collect(router.AppendSemantics(nil))
	if len(buttons) != 2 {
		t.Fatalf("expected command/result copy buttons, got %d", len(buttons))
	}
	for i, button := range buttons {
		click(button)
		_, data, copied := router.WriteClipboard()
		want := []string{"echo hello_world", "hello_world"}[i]
		if !copied || strings.TrimSuffix(string(data), "\n") != want {
			t.Fatalf("button %d copied %q", i, data)
		}
	}
}

func TestRenderToolCodeCard(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("set ONECATCH_KEEL_PREVIEWS")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	a := conversationFixture(t)
	e := &entry{key: "code-preview", kind: agentrun.KindToolUse, text: `Bash {"command":"git status --short\ngo test ./internal/app/keel -run TestTool -count=1","description":"检查修改并验证工具面板","timeout":120000}`, details: []*entry{{text: " M internal/app/keel/conversation.go\n?? internal/app/keel/conversation_tools.go\nok  github.com/openmodu/onecatch/internal/app/keel  2.134s"}}}
	a.toggleConversation(e.key, false)
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return el.Div().WFull().HFull().P(24).Bg(theme.Surface).Child(a.processItem(cx, e, false, false))
	}))
	if err := window.Screenshot(screenshotRoot{core.Func(root.Layout)}, 900, 650, filepath.Join(dir, "tool-code-card.png")); err != nil {
		t.Fatal(err)
	}
}

func TestToolMetadataColumnsStayAligned(t *testing.T) {
	for _, width := range []int{440, 920} {
		a := conversationFixture(t)
		at := time.Date(2026, 10, 13, 13, 1, 0, 0, time.Local)
		rows := []*entry{
			{key: "timed-short", kind: agentrun.KindToolUse, text: "go test ./...", at: at, settled: true, details: []*entry{{at: at.Add(100 * time.Millisecond)}}},
			{key: "untimed", kind: agentrun.KindToolUse, text: "Read"},
			{key: "timed-long", kind: agentrun.KindToolUse, text: "go test -race ./internal/service/desktop/...", at: at.Add(time.Minute), settled: true, details: []*entry{{at: at.Add(time.Minute + 41*time.Second)}}},
		}
		root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
			box := el.Div().WFull().HFull()
			for _, row := range rows {
				box.Child(a.processItem(cx, row, false, false))
			}
			return box
		}))
		router, frame, _ := alignmentRouter(root, width, 180, 1)
		frame()
		nodes := router.AppendSemantics(nil)
		shortTime, ok1 := alignmentNode(nodes, "13:01", false)
		longTime, ok2 := alignmentNode(nodes, "13:02", false)
		shortDuration, ok3 := alignmentNode(nodes, "100ms", false)
		longDuration, ok4 := alignmentNode(nodes, "41s", false)
		if !ok1 || !ok2 || !ok3 || !ok4 {
			t.Fatal("missing tool metadata")
		}
		if shortTime.Bounds.Max.X != longTime.Bounds.Max.X || shortDuration.Bounds.Max.X != longDuration.Bounds.Max.X {
			t.Fatalf("metadata shifts at width %d: %v %v %v %v", width, shortTime.Bounds, longTime.Bounds, shortDuration.Bounds, longDuration.Bounds)
		}
	}
}

func TestRenderWorkflowSectionAndToolColumns(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("optional preview")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	a := conversationFixture(t)
	at := time.Date(2026, 10, 13, 13, 1, 0, 0, time.Local)
	a.detail = timelineDetail(at)
	heading := &entry{step: "a"}
	queue := &entry{key: "queue", text: `{"state":"ready"}`, at: at, queueUpdatedAt: at.Add(125 * time.Second)}
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		box := el.Div().WFull().HFull().P(24).Bg(theme.Surface).Child(a.workflowNodeHeading(cx, heading, false), a.queueStatus(cx, queue), el.Text("先检查模块状态，再继续迁移并验证。").TextSize(14).Py(20))
		for i, d := range []time.Duration{100 * time.Millisecond, 41 * time.Second, 0, 931 * time.Millisecond} {
			row := &entry{key: fmt.Sprintf("preview-%d", i), kind: agentrun.KindToolUse, text: "执行命令 · 检查模块依赖及当前工作区修改", at: at.Add(time.Duration(i) * time.Minute), settled: true}
			if d != 0 {
				row.details = []*entry{{at: row.at.Add(d)}}
			} else {
				row.at = time.Time{}
			}
			box.Child(a.processItem(cx, row, false, false))
		}
		return box
	}))
	if err := window.Screenshot(screenshotRoot{core.Func(root.Layout)}, 920, 430, filepath.Join(dir, "workflow-section.png")); err != nil {
		t.Fatal(err)
	}
}

func TestToolCodeWrapsByDefaultAndCopiesOriginal(t *testing.T) {
	a := conversationFixture(t)
	command := strings.Repeat("echo long_command_argument; ", 20)
	e := &entry{key: "wrapped-tool", kind: agentrun.KindToolUse, text: "Bash {" + `"command":` + strconv.Quote(command) + "}"}
	a.toggleConversation(e.key, false)
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return el.Div().WFull().HFull().P(20).Child(a.processItem(cx, e, false, false))
	}))
	router, frame, click := alignmentRouter(root, 440, 650, 1)
	frame()
	nodes := router.AppendSemantics(nil)
	wrap, ok := alignmentNode(nodes, locale.Current().NoWrapLines, true)
	if !ok {
		t.Fatal("tool code did not default to wrapping")
	}
	code, ok := alignmentNode(nodes, command, false)
	if !ok || code.Bounds.Dy() < 40 {
		t.Fatalf("long command did not reflow: %v", code.Bounds)
	}
	copy, ok := alignmentNode(nodes, locale.Current().Copy, true)
	if !ok {
		t.Fatal("copy action missing")
	}
	click(copy.Bounds)
	_, data, copied := router.WriteClipboard()
	if !copied || strings.TrimSuffix(string(data), "\n") != command {
		t.Fatalf("wrapped copy changed original: %q", data)
	}
	click(wrap.Bounds)
	frame()
	if _, ok := alignmentNode(router.AppendSemantics(nil), locale.Current().WrapLines, true); !ok {
		t.Fatal("user cannot turn wrap off")
	}
}

func TestToolSummaryCopiesWithoutOpening(t *testing.T) {
	a := conversationFixture(t)
	a.detail.Active = false
	command := "printf '你好'\n" + strings.Repeat("echo long; ", 45)
	first := &entry{key: "first", kind: agentrun.KindToolUse, text: "Bash {\"command\":" + strconv.Quote(command) + ",\"description\":\"检查状态\"}", details: []*entry{{text: "not part of command"}}}
	second := &entry{key: "second", kind: agentrun.KindToolUse, text: "git status"}
	group := &entry{key: "group", process: []*entry{first, second}}
	a.toggleConversation(group.key, false)
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return el.Div().WFull().HFull().P(16).Bg(theme.Bg).Child(a.processGroup(cx, group))
	}))
	router, frame, click := alignmentRouter(root, 480, 300, 1)
	copyAndCheck := func(label, want string) {
		t.Helper()
		node, ok := alignmentButton(router.AppendSemantics(nil), label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		click(node.Bounds)
		_, data, ok := router.WriteClipboard()
		if !ok || string(data) != want {
			t.Fatalf("%s: got %q want %q", label, data, want)
		}
		frame()
		if a.conversationOpen(first.key, false) || !a.conversationOpen(group.key, false) {
			t.Fatal("copy toggled disclosure")
		}
	}
	copyAndCheck("复制命令", command)
	for _, removed := range []string{"复制本组命令", "复制本组调用"} {
		if _, ok := alignmentButton(router.AppendSemantics(nil), removed); ok {
			t.Fatalf("removed group copy button %q still rendered", removed)
		}
	}
}

func TestRenderMessageControls(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("set ONECATCH_KEEL_PREVIEWS")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	defer applyPalette(false)
	a := conversationFixture(t)
	a.ui.Preferences.Collapsed = true
	a.transcript = newTranscript()
	at := time.Now()
	for i, line := range []string{"梳理一下这次改动，看看还有哪些测试要跑。", "我先检查工作区和测试记录。", "git status --short --branch", "git diff --check", "go test ./internal/app/keel -run 'TestTeamCrossMessageSelectionAndFullCopy|TestToolSummaryCopiesWithoutOpening' -count=1", "命令已执行。可以复制单条命令，也可以复制整组。"} {
		id := fmt.Sprint(i)
		e := &entry{key: id, text: line, user: i == 0, kind: agentrun.KindMessage, seq: int64(i), at: at.Add(time.Duration(i) * time.Second)}
		if i >= 2 && i <= 4 {
			e.kind = agentrun.KindToolUse
			e.settled = true
		}
		a.transcript.items[id] = e
	}
	a.syncMessages()
	a.toggleConversation("process/2", false)
	for _, dark := range []bool{true, false} {
		applyPalette(dark)
		a.dark = dark
		if err := window.Screenshot(el.Root(a), 930, 680, filepath.Join(dir, fmt.Sprintf("message-controls-dark-%v.png", dark))); err != nil {
			t.Fatal(err)
		}
	}
}

func TestToolCommandFailureVisibleWithoutOutput(t *testing.T) {
	a := conversationFixture(t)
	e := &entry{key: "exit-test", kind: agentrun.KindToolUse, text: "rg missing", failed: true, settled: true, details: []*entry{{kind: agentrun.KindToolResult, failed: true, commandFailure: &agentrun.CommandFailure{ExitCode: 1}}}}
	a.toggleConversation(e.key, false)
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return el.Div().WFull().HFull().Child(a.processItem(cx, e, false, false))
	}))
	router, frame, _ := alignmentRouter(root, 440, 320, 1)
	frame()
	if _, ok := alignmentNode(router.AppendSemantics(nil), "命令退出码 1", false); !ok {
		t.Fatal("silent command missing exit code")
	}
}

func TestProcessToolErrorsAndContextCompaction(t *testing.T) {
	a := conversationFixture(t)
	events := []*entry{
		{key: "call", step: "s", kind: agentrun.KindToolUse, stream: "cmd", text: "go test"},
		{key: "result", step: "s", kind: agentrun.KindToolResult, stream: "cmd", failed: true, text: "FAIL"},
		{key: "compact", step: "s", kind: agentrun.KindContextCompaction, text: `{"afterTokens":43495,"beforeTokens":242835,"contextWindow":258400}`},
		{key: "reply", step: "s", kind: agentrun.KindMessage, text: "修复后测试通过"},
	}
	group := buildConversationEntries(events)[0]
	if s := a.processState(group); s.tools != 1 || s.failed != 1 || s.active {
		t.Fatalf("unexpected process counts: %+v", s)
	}
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return a.processGroup(cx, group)
	}))
	router, frame, click := alignmentRouter(root, 640, 320, 1)
	frame()
	nodes := router.AppendSemantics(nil)
	if _, ok := alignmentNode(nodes, "1 次工具报错", false); !ok {
		t.Error("missing tool-specific error count")
	}
	header, ok := alignmentButton(nodes, "运行了 1 个工具")
	if !ok {
		t.Fatal("missing process header")
	}
	click(header.Bounds)
	frame()
	nodes = router.AppendSemantics(nil)
	for _, title := range []string{"执行命令 · go test", "上下文已压缩 · 242835 → 43495 tokens"} {
		if _, ok := alignmentButton(nodes, title); !ok {
			t.Errorf("missing process item %q", title)
		}
	}
	if _, ok := alignmentNode(nodes, "失败", false); !ok {
		t.Error("expanded tool row lost failure status")
	}
}
