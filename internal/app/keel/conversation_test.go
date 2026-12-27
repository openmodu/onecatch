package keeldesktop

import (
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	tasks "github.com/openmodu/onecatch/internal/domain/tasks"
	workflows "github.com/openmodu/onecatch/internal/domain/workflows"
	workspaces "github.com/openmodu/onecatch/internal/domain/workspaces"
	desktop "github.com/openmodu/onecatch/internal/service/desktop"
	"github.com/openmodu/onecatch/internal/service/desktop/runstream"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConversationParallelToolResultsRemainDistinct(t *testing.T) {
	tx := newTranscript()
	at := time.Now()
	for i, v := range []struct {
		step, id string
		kind     agentrun.EventKind
		text     string
		failed   bool
	}{
		{"first", "a", agentrun.KindToolUse, "read a", false}, {"first", "b", agentrun.KindToolUse, "read b", false},
		{"first", "a", agentrun.KindToolResult, "a result", false}, {"first", "b", agentrun.KindToolResult, "", true},
		{"second", "a", agentrun.KindToolUse, "other step", false}, {"second", "a", agentrun.KindToolResult, "other result", false},
	} {
		tx.frame(runstream.Frame{StepRunID: v.step, Seq: int64(i + 1), Event: agentrun.Event{Kind: v.kind, StreamID: v.id, Text: v.text, Failed: v.failed, Revision: 1, At: at.Add(time.Duration(i) * time.Second)}})
	}
	rows := buildConversationEntries(tx.visible())
	if len(rows) != 2 || len(rows[0].process) != 2 || len(rows[1].process) != 1 {
		t.Fatalf("process grouping: %+v", rows)
	}
	a, b, other := rows[0].process[0], rows[0].process[1], rows[1].process[0]
	if a.text != "read a" || a.details[0].text != "a result" || a.failed || !a.settled {
		t.Fatalf("call a: %+v", a)
	}
	if !b.failed || !b.settled || b.details[0].text != "" {
		t.Fatalf("silent failed call: %+v", b)
	}
	if other.details[0].text != "other result" {
		t.Fatalf("cross-step call: %+v", other)
	}
}

func conversationFixture(t *testing.T) *app {
	a, _ := skillTestApp(t)
	a.page = ""
	a.workflow.SetValue("single_agent")
	a.runtime.SetValue("pi")
	a.workspaces = []workspaces.Workspace{{ID: "modu", Name: "modu", Path: "~/Code/modu", DefaultSandbox: "full"}, {ID: "onecatch", Name: "Onecatch", Path: "~/Code/onecatch"}, {ID: "app", Name: "onecatch_app", Path: "~/Code/onecatch_app"}, {ID: "h5000", Name: "H5000M", Path: "~/Code/remote", RemoteFS: &workspaces.RemoteFS{}}}
	a.workspaceID = "modu"
	a.captionGit = &workspaces.GitSnapshot{IsRepo: true, Branch: "main"}
	a.runtimes = []desktop.RuntimeInfo{{ID: "pi", Name: "Pi", Available: true, Enabled: true}}
	at := time.Date(2026, 10, 9, 7, 57, 0, 0, time.Local)
	a.tasks["modu"] = []tasks.Task{{ID: "hello", Title: "Say hello", Prompt: "今天是什么日子", WorkspaceID: "modu", WorkflowID: "single_agent", Harness: "pi", Sandbox: "full", Status: "completed", CreatedAt: at}, {ID: "weather", Title: "查询北京未来7天天气", Harness: "grok", Status: "completed"}, {ID: "greeting", Title: "Respond to hello greeting", Harness: "grok", Status: "completed"}}
	a.task = &a.tasks["modu"][0]
	a.taskID = a.task.ID
	a.ui.Expanded["modu"] = true
	a.runID = "preview"
	a.detail = &desktop.RunDetail{Task: *a.task, Run: workflows.Run{ID: "preview", Status: workflows.RunCompleted}, Workspace: a.workspaces[0]}
	items := []entry{
		{key: "prompt", user: true, text: "今天是什么日子", at: at},
		{key: "tool", step: "one", stream: "date", seq: 1, kind: agentrun.KindToolUse, text: "date +%F", at: at.Add(time.Second)},
		{key: "result", step: "one", stream: "date", seq: 2, kind: agentrun.KindToolResult, text: "2026-09-10", at: at.Add(2 * time.Second)},
		{key: "answer", step: "one", kind: agentrun.KindMessage, text: "今天是 **2026 年 9 月 10 日，星期四**（根据系统时间）。\n\n另外，9 月 10 日也是中国的**教师节** 👩🏫。\n\n> ⚠️ 不过我注意到一个问题：刚才查天气时，数据源返回的「今天」是 9 月 2 日，而系统时间是 9 月 10 日，两者对不上。可能是天气接口的数据延迟或缓存问题，之前给你的预报日期可能不准确，需要的话我可以重新核实。", at: at.Add(3 * time.Second)},
		{key: "followup", user: true, text: "hello", at: at.Add(4 * time.Second)},
		{key: "reply", step: "two", kind: agentrun.KindMessage, text: "你好！我在。需要我做什么？", at: at.Add(5 * time.Second)},
	}
	for i := range items {
		e := items[i]
		a.transcript.items[e.key] = &e
	}
	a.syncMessages()
	return a
}

func TestConversationNativeDisclosure(t *testing.T) {
	a := conversationFixture(t)
	root := el.Root(a)
	var router input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		root.Layout(layout.Context{Ops: &ops, Now: time.Now(), Source: router.Source(), Constraints: layout.Exact(image.Pt(1288, 804)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
		router.Frame(&ops)
	}
	frame()
	frame()
	box, ok := findSkillControl(router.AppendSemantics(nil), "运行了 1 个工具")
	if !ok {
		t.Fatal("missing collapsed process")
	}
	click := func(b image.Rectangle) {
		p := f32.Pt(float32(b.Min.X+b.Dx()/2), float32(b.Min.Y+b.Dy()/2))
		router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: p})
		frame()
		router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p})
		frame()
		frame()
	}
	click(box)
	tool, ok := findSkillControl(router.AppendSemantics(nil), "执行命令 · date +%F")
	if !ok {
		t.Fatal("process did not expose tool")
	}
	click(tool)
	if !a.conversation.open["tool"] {
		t.Fatal("tool did not expand")
	}
	// Expanding the tool can scroll its group header behind the fixed title bar.
	// Scroll back before testing a second click on the visible disclosure.
	router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(800, 200), Scroll: f32.Pt(0, -400)})
	frame()
	frame()
	box, ok = findSkillControl(router.AppendSemantics(nil), "运行了 1 个工具")
	if !ok {
		t.Fatal("expanded process header missing")
	}
	click(box)
	if a.conversation.open["process/tool"] {
		t.Fatal("process did not collapse")
	}
	a.syncMessages()
	if a.conversationOpen("process/tool", false) {
		t.Fatal("stream refresh discarded explicit collapse")
	}
}

func TestRenderConversationReference(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("set ONECATCH_KEEL_PREVIEWS")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	locale.Apply(locale.Chinese())
	applyPalette(false)
	a := conversationFixture(t)
	for _, v := range []struct {
		name string
		w, h int
	}{{"conversation-reference", 1288, 804}, {"conversation-reference-narrow", 860, 600}} {
		if err := window.Screenshot(el.Root(a), v.w, v.h, filepath.Join(dir, v.name+".png")); err != nil {
			t.Fatal(err)
		}
	}
	a.conversation.open = map[string]bool{"process/tool": true, "tool": true}
	a.conversation.overridden = map[string]bool{"process/tool": true, "tool": true}
	if err := window.Screenshot(el.Root(a), 1288, 804, filepath.Join(dir, "conversation-tools-open.png")); err != nil {
		t.Fatal(err)
	}
	a.dark = true
	applyPalette(true)
	if err := window.Screenshot(el.Root(a), 1288, 804, filepath.Join(dir, "conversation-reference-dark.png")); err != nil {
		t.Fatal(err)
	}
	applyPalette(false)
}

func TestConversationCopyReadsLatestAndClearsFeedback(t *testing.T) {
	a := conversationFixture(t)
	e := a.transcript.items["reply"]
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return el.Div().WFull().HFull().Child(el.Div().ID("message/" + e.key).H(el.Dp(40)).WFull().Child(a.messageActions(cx, e, false)))
	}))
	var router input.Router
	var ops op.Ops
	now := time.Now()
	frame := func() {
		ops.Reset()
		root.Layout(layout.Context{Ops: &ops, Now: now, Source: router.Source(), Constraints: layout.Exact(image.Pt(400, 120)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
		router.Frame(&ops)
	}
	frame()
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(20, 20)})
	frame()
	frame()
	// The CopyButton instance is retained while the streamed document changes.
	a.docs[e.key] = newConversationDocument("更新后的回复 👩🏫")
	box, ok := findSkillControl(router.AppendSemantics(nil), "复制消息")
	if !ok {
		t.Fatal("copy action missing")
	}
	p := f32.Pt(float32(box.Min.X+box.Dx()/2), float32(box.Min.Y+box.Dy()/2))
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: p})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: p})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p})
	frame()
	if _, data, ok := router.WriteClipboard(); !ok || string(data) != "更新后的回复 👩🏫" {
		t.Fatalf("copy did not read latest Unicode document: %q, %v copied=%v", data, ok, a.conversation.copyButtons[e.key].Copied())
	}
	if !a.conversation.copyButtons[e.key].Copied() {
		t.Fatal("copy feedback did not start")
	}
	now = now.Add(2 * time.Second)
	frame()
	frame()
	if a.conversation.copyButtons[e.key].Copied() {
		t.Fatal("custom styling broke the native CopyButton feedback timer")
	}
}

func TestLegacyTraeOutputAttachesToCallInsteadOfBecomingCommand(t *testing.T) {
	at := time.Now()
	entries := buildConversationEntries([]*entry{
		{key: "read", step: "a", kind: agentrun.KindToolUse, text: "Read", at: at},
		{key: "read-result", step: "a", kind: agentrun.KindToolResult, stream: "trae-tool_result-call_a", text: "65 func example()", at: at.Add(time.Second)},
		{key: "other", step: "b", kind: agentrun.KindToolUse, stream: "modern", text: "pwd", at: at},
		{key: "unmatched", step: "b", kind: agentrun.KindToolResult, stream: "different", text: "other output", at: at},
	})
	if len(entries[0].process) != 1 || len(entries[0].process[0].details) != 1 || !entries[0].process[0].settled {
		t.Fatal("legacy output should settle its own call")
	}
	if len(entries[1].process) != 2 || len(entries[1].process[0].details) != 0 {
		t.Fatal("mismatched modern IDs must not pair")
	}
	title, body, _ := toolDisplay(&entry{kind: agentrun.KindToolUse, text: `Read {"file_path":"/repo/a.go","offset":65,"limit":10}`})
	if !strings.Contains(title, "读取文件") || !strings.Contains(title, "/repo/a.go") || !strings.Contains(body, `"offset": 65`) {
		t.Fatalf("unreadable tool display: %q, %q", title, body)
	}
	title, _, _ = toolDisplay(&entry{kind: agentrun.KindToolResult, text: "65 func example()"})
	if title != "工具结果 · 未找到对应调用" {
		t.Fatalf("orphan result presented as command: %q", title)
	}
}

func TestLegacyParallelToolsDoNotGuessResultOwnership(t *testing.T) {
	rows := buildConversationEntries([]*entry{
		{key: "a", step: "s", kind: agentrun.KindToolUse, text: "read a"},
		{key: "b", step: "s", kind: agentrun.KindToolUse, text: "read b"},
		{key: "ra", step: "s", kind: agentrun.KindToolResult, stream: "legacy-result-a", text: "a content"},
		{key: "rb", step: "s", kind: agentrun.KindToolResult, stream: "legacy-result-b", text: "b content"},
		{key: "c", step: "s", kind: agentrun.KindToolUse, text: "read c"},
		{key: "rc", step: "s", kind: agentrun.KindToolResult, stream: "legacy-result-c", text: "c content"},
	})
	items := rows[0].process
	if len(items) != 5 || len(items[0].details) != 0 || len(items[1].details) != 0 || len(items[4].details) != 1 {
		t.Fatalf("ambiguous legacy output assigned to wrong command: %+v", items)
	}
	if items[4].details[0].text != "c content" {
		t.Fatal("later sequential call lost its result")
	}
}

func TestCodexParallelCommandOutputsShowParametersOnTheirCalls(t *testing.T) {
	at := time.Unix(100, 0)
	rows := buildConversationEntries([]*entry{
		{key: "a", step: "impl", kind: agentrun.KindToolUse, stream: "codex-tool-output-a", text: "go test ./...", at: at},
		{key: "b", step: "impl", kind: agentrun.KindToolUse, stream: "codex-tool-output-b", text: `files.Read {"file_path":"/repo/a.go","offset":65}`, at: at},
		{key: "rb", step: "impl", kind: agentrun.KindToolResult, stream: "codex-tool-output-b", text: "65 func example()", at: at.Add(time.Second)},
		{key: "ra", step: "impl", kind: agentrun.KindToolResult, stream: "codex-tool-output-a", text: "test failed", failed: true, at: at.Add(2 * time.Second)},
	})
	if len(rows) != 1 || len(rows[0].process) != 2 {
		t.Fatalf("orphaned Codex results: %+v", rows)
	}
	command, read := rows[0].process[0], rows[0].process[1]
	if len(command.details) != 1 || command.details[0].text != "test failed" || !command.failed || len(read.details) != 1 || read.details[0].text != "65 func example()" || read.failed {
		t.Fatal("parallel results paired to wrong calls")
	}
	_, body, _ := toolDisplay(command)
	sections := toolCodeSections(command, "命令", body)
	if len(sections) != 1 || sections[0].language != "bash" || sections[0].text != "go test ./..." {
		t.Fatal("command parameters not available")
	}
	_, body, _ = toolDisplay(read)
	if !strings.Contains(body, `"offset": 65`) || !strings.Contains(body, "/repo/a.go") {
		t.Fatalf("read parameters missing: %s", body)
	}
}

// Alternating thoughts and tool calls in one step collapse into a single
// working-process timeline above the final reply, while keeping thoughts as
// quiet prose instead of tool-card rows when expanded.
func TestUnifiedWorkingProcessMergesReasoningAndTools(t *testing.T) {
	at := time.Unix(100, 0)
	rows := buildConversationEntries([]*entry{
		{key: "t1", step: "s", kind: agentrun.KindReasoning, text: "**Planning** read the diff first", at: at},
		{key: "a", step: "s", kind: agentrun.KindToolUse, stream: "a", text: "git diff", at: at.Add(2 * time.Second)},
		{key: "ra", step: "s", kind: agentrun.KindToolResult, stream: "a", text: "diff", at: at.Add(5 * time.Second)},
		{key: "b", step: "s", kind: agentrun.KindToolUse, stream: "b", text: "sed -n 1,20p a.go", at: at.Add(6 * time.Second)},
		{key: "rb", step: "s", kind: agentrun.KindToolResult, stream: "b", text: "line 1", at: at.Add(8 * time.Second)},
		{key: "t2", step: "s", kind: agentrun.KindReasoning, text: "**Identifying issues** nil input", at: at.Add(10 * time.Second)},
		{key: "t3", step: "s", kind: agentrun.KindReasoning, text: "**Checking** the provider", at: at.Add(12 * time.Second)},
		{key: "c", step: "s", kind: agentrun.KindToolUse, stream: "c", text: "rg -n foo", at: at.Add(14 * time.Second)},
		{key: "rc", step: "s", kind: agentrun.KindToolResult, stream: "c", text: "foo.go:1", at: at.Add(18 * time.Second)},
		{key: "final", step: "s", kind: agentrun.KindMessage, text: "已定位问题并完成修复。", at: at.Add(20 * time.Second)},
	})
	if len(rows) != 2 {
		t.Fatalf("expected 1 unified working group + 1 final conclusion, got %d rows", len(rows))
	}
	group := rows[0]
	var kinds []string
	for _, p := range group.process {
		kinds = append(kinds, string(p.kind))
	}
	if got := strings.Join(kinds, ","); got != "reasoning,tool_use,tool_use,reasoning,reasoning,tool_use" {
		t.Fatalf("process chronological order: %s", got)
	}
	if rows[1].kind != agentrun.KindMessage {
		t.Fatalf("expected final message second, got %s", rows[1].kind)
	}

	a := conversationFixture(t)
	a.entries = rows
	a.detail.Active = false
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		column := el.Div().WFull().P(20).Bg(theme.Bg)
		column.Child(a.processGroup(cx, group))
		return column
	}))
	var router input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		root.Layout(layout.Context{Ops: &ops, Now: time.Now(), Source: router.Source(), Constraints: layout.Exact(image.Pt(900, 700)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
		router.Frame(&ops)
	}
	frame()
	frame()
	nodes := router.AppendSemantics(nil)
	if _, ok := findSkillControl(nodes, "工作过程 · 运行了 3 个工具"); !ok {
		t.Fatal("missing unified working process header")
	}
	if _, ok := alignmentNode(nodes, "18s", false); !ok {
		t.Fatal("missing working process duration")
	}
	// Collapsed by default once finished: neither thoughts nor tools clutter the view.
	if _, ok := findSkillControl(nodes, "执行命令 · git diff"); ok {
		t.Fatal("finished working process should be collapsed by default")
	}

	// Opening the single working-process disclosure reveals chronological
	// selectable reasoning prose and bordered tool cards, without a group copy button.
	a.toggleConversation(group.key, false)
	frame()
	frame()
	nodes = router.AppendSemantics(nil)
	for _, label := range []string{"执行命令 · git diff", "执行命令 · sed -n 1,20p a.go", "执行命令 · rg -n foo"} {
		if _, ok := findSkillControl(nodes, label); !ok {
			t.Fatalf("missing %q after expanding working process", label)
		}
	}
	for _, removed := range []string{"复制本组命令", "复制本组调用"} {
		if _, ok := findSkillControl(nodes, removed); ok {
			t.Fatalf("group copy control %q should not be shown", removed)
		}
	}
	prose, ok := alignmentNode(nodes, "**Planning** read the diff first", false)
	if !ok {
		t.Fatal("missing reasoning prose in expanded timeline")
	}
	// Drag-selecting reasoning prose and pressing Ctrl/Cmd+C copies the selected text.
	start := f32.Pt(float32(prose.Bounds.Min.X+2), float32(prose.Bounds.Min.Y+prose.Bounds.Dy()/2))
	end := f32.Pt(float32(prose.Bounds.Max.X-2), start.Y)
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: start})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: end})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: end})
	frame()
	selectionKey(&router, frame, "C")
	if _, copied, ok := router.WriteClipboard(); !ok || string(copied) == "" {
		t.Fatalf("reasoning prose selection did not copy: ok=%v got=%q", ok, copied)
	}
	var labels []string
	var walk func([]input.SemanticNode)
	walk = func(nodes []input.SemanticNode) {
		for _, n := range nodes {
			labels = append(labels, n.Desc.Label)
			walk(n.Children)
		}
	}
	walk(nodes)
	for _, label := range labels {
		if strings.HasPrefix(label, "思考过程：") {
			t.Fatalf("thought drawn as a tool card row: %q", label)
		}
	}
	if dir := os.Getenv("ONECATCH_KEEL_PREVIEWS"); dir != "" {
		widget := core.Func(func(gtx core.C) core.D { return root.Layout(gtx) })
		if err := window.ScreenshotAtScale(screenshotRoot{widget}, 900, 700, 2, filepath.Join(dir, "reasoning-groups.png")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLiveWorkingProcessAutoCollapsesOnFinalReply(t *testing.T) {
	a := conversationFixture(t)
	a.detail.Active = true
	at := time.Unix(200, 0)
	group := &entry{
		key: "process/a", step: "s",
		process: []*entry{
			{key: "a", step: "s", kind: agentrun.KindToolUse, text: "ls", at: at, settled: true, failed: true, details: []*entry{{at: at.Add(3 * time.Second)}}},
			{key: "t", step: "s", kind: agentrun.KindReasoning, text: "next", at: at.Add(4 * time.Second), streaming: true},
		},
	}
	a.entries = []*entry{group}
	live := a.processState(group)
	if !live.active || !live.liveThinking || live.tools != 1 || live.thoughts != 1 || live.failed != 1 {
		t.Fatalf("unexpected live summary: %+v", live)
	}
	if got := processHeaderLabel(live); got != "思考中 · 已运行 1 个工具" {
		t.Fatalf("live label = %q", got)
	}
	if live.duration != "" {
		t.Fatalf("running process must not compute ticking duration: %q", live.duration)
	}
	if !a.conversationOpen(group.key, live.active) {
		t.Fatal("live working process should default to open")
	}

	// Once the final reply arrives in the same step, the working group stops
	// being active and collapses automatically unless overridden.
	a.entries = []*entry{group, {key: "final", step: "s", kind: agentrun.KindMessage, text: "完成", at: at.Add(5 * time.Second)}}
	settled := a.processState(group)
	if settled.active {
		t.Fatal("working group stayed active after final reply arrived")
	}
	if settled.duration != "4s" {
		t.Fatalf("settled duration = %q, want 4s", settled.duration)
	}
	if a.conversationOpen(group.key, settled.active) {
		t.Fatal("working group did not auto-collapse on final reply")
	}
}

func TestWorkingProcessAutoCollapsesOnCompletionInScroller(t *testing.T) {
	a := conversationFixture(t)
	a.detail.Active = true
	a.detail.StepRuns = []workflows.StepRun{{ID: "s1", StepID: "s1", Status: workflows.StepRunRunning}}
	a.transcript = newTranscript()
	at := time.Date(2026, 12, 27, 16, 20, 0, 0, time.Local)
	for _, e := range []entry{
		{key: "prompt", user: true, text: "帮我检查托盘问题", at: at},
		{key: "r1", step: "s1", seq: 1, kind: agentrun.KindReasoning, text: "先检查托盘注册与 Wayland 激活代码。", at: at.Add(time.Second)},
		{key: "st1", step: "s1", stream: "st1", seq: 2, kind: agentrun.KindToolUse, text: `Tool {"description":"Run update_steps","steps":[{"status":"in_progress","title":"Inspect tray code"},{"status":"pending","title":"Fix focus"}]}`, at: at.Add(2 * time.Second)},
		{key: "t1", step: "s1", stream: "t1", seq: 3, kind: agentrun.KindToolUse, text: `Bash {"command":"git status"}`, at: at.Add(3 * time.Second)},
		{key: "tr1", step: "s1", stream: "t1", seq: 4, kind: agentrun.KindToolResult, text: "clean", at: at.Add(4 * time.Second)},
	} {
		item := e
		a.transcript.items[item.key] = &item
	}
	a.syncMessages()

	root := el.Root(a)
	router, frame, click := alignmentRouter(root, 1100, 820, 1)
	nodes := router.AppendSemantics(nil)
	if _, ok := findSkillControl(nodes, "执行命令 · git status"); !ok {
		t.Fatal("active working process should be expanded while running")
	}
	if _, ok := alignmentButton(nodes, "执行步骤 0/2 · Inspect tray code"); !ok {
		t.Fatal("live steps dock should be visible while running")
	}

	// Even if the user toggled the running process closed and reopened it to
	// peek, finishing the turn must still auto-collapse it.
	header, ok := findSkillControl(nodes, "处理中 · 1 个工具")
	if !ok {
		t.Fatal("missing active working process header")
	}
	click(header)
	frame()
	header, ok = findSkillControl(router.AppendSemantics(nil), "处理中 · 1 个工具")
	if !ok {
		t.Fatal("missing collapsed active header")
	}
	click(header)
	frame()
	if _, ok := findSkillControl(router.AppendSemantics(nil), "执行命令 · git status"); !ok {
		t.Fatal("reopened active process did not expand")
	}

	// Final reply arrives while the run finishes: both working process and live
	// steps dock must collapse automatically.
	a.transcript.items["final"] = &entry{key: "final", step: "s1", seq: 5, kind: agentrun.KindMessage, text: "已经查清根因并完成修复。", at: at.Add(6 * time.Second)}
	a.detail.Active = false
	a.detail.StepRuns[0].Status = workflows.StepRunSucceeded
	a.syncMessages()
	frame()
	frame()
	nodes = router.AppendSemantics(nil)
	if _, ok := findSkillControl(nodes, "执行命令 · git status"); ok {
		t.Fatal("working process stayed expanded after completion")
	}
	if _, ok := alignmentButton(nodes, "执行步骤 0/2 · Inspect tray code"); ok {
		t.Fatal("live steps dock stayed visible after completion")
	}
	collapsedHeader, ok := findSkillControl(nodes, "工作过程 · 运行了 1 个工具")
	if !ok {
		t.Fatal("missing collapsed completed working process header")
	}

	// Manually expanding after completion stays open across refreshes.
	click(collapsedHeader)
	frame()
	a.syncMessages()
	frame()
	if _, ok := findSkillControl(router.AppendSemantics(nil), "执行命令 · git status"); !ok {
		t.Fatal("manual expand after completion did not persist")
	}
}

func TestRenderUnifiedWorkingProcess(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("set ONECATCH_KEEL_PREVIEWS")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	defer applyPalette(false)
	buildApp := func(dark, expanded bool) *app {
		applyPalette(dark)
		a := conversationFixture(t)
		a.dark = dark
		a.ui.Preferences.Collapsed = true
		a.transcript = newTranscript()
		at := time.Date(2026, 12, 27, 14, 25, 0, 0, time.Local)
		items := []entry{
			{key: "prompt", user: true, text: "帮我提交一下代码", at: at},
			{key: "t1", step: "commit", seq: 1, kind: agentrun.KindReasoning, text: "先检查工作区状态和未提交改动，确认不需要暂存临时文件。", at: at.Add(2 * time.Second)},
			{key: "c1", step: "commit", stream: "c1", seq: 2, kind: agentrun.KindToolUse, text: `Bash {"command":"git status --short --branch","description":"查看工作区变更"}`, at: at.Add(4 * time.Second)},
			{key: "r1", step: "commit", stream: "c1", seq: 3, kind: agentrun.KindToolResult, text: "## main...origin/main [ahead 1]\n M internal/app/keel/conversation.go", at: at.Add(6 * time.Second)},
			{key: "t2", step: "commit", seq: 4, kind: agentrun.KindReasoning, text: "核对 diff 统计与测试结果，准备整理清晰的提交说明。", at: at.Add(10 * time.Second)},
			{key: "c2", step: "commit", stream: "c2", seq: 5, kind: agentrun.KindToolUse, text: `Bash {"command":"git diff --stat","description":"统计代码改动范围"}`, at: at.Add(12 * time.Second)},
			{key: "r2", step: "commit", stream: "c2", seq: 6, kind: agentrun.KindToolResult, text: "73 files changed, 7313 insertions(+), 786 deletions(-)", at: at.Add(15 * time.Second)},
			{key: "c3", step: "commit", stream: "c3", seq: 7, kind: agentrun.KindToolUse, text: `Bash {"command":"go test ./internal/app/keel -count=1","description":"运行界面包回归测试"}`, at: at.Add(16 * time.Second)},
			{key: "r3", step: "commit", stream: "c3", seq: 8, kind: agentrun.KindToolResult, text: "ok  github.com/openmodu/onecatch/internal/app/keel  2.14s", at: at.Add(24 * time.Second)},
			{key: "t3", step: "commit", seq: 9, kind: agentrun.KindReasoning, text: "测试通过，暂存全部改动并提交到本地 main 分支。", at: at.Add(28 * time.Second)},
			{key: "c4", step: "commit", stream: "c4", seq: 10, kind: agentrun.KindToolUse, text: `Bash {"command":"git add -A && git commit -m \"feat: add teamrun and noop routines\"","description":"提交本地改动"}`, at: at.Add(30 * time.Second)},
			{key: "r4", step: "commit", stream: "c4", seq: 11, kind: agentrun.KindToolResult, text: "[main b9c423b] feat: add teamrun and noop routines\n 73 files changed, 7313 insertions(+), 786 deletions(-)", at: at.Add(36 * time.Second)},
			{key: "t4", step: "commit", seq: 12, kind: agentrun.KindReasoning, text: "确认提交号和领先远端的提交数，整理最终回复。", at: at.Add(38 * time.Second)},
			{key: "final", step: "commit", seq: 13, kind: agentrun.KindMessage, text: "已提交到本地 `main`，提交号 `b9c423b`；尚未 push。当前 `main` 比 `origin/main` 领先 2 个提交，其中另一个是 `55b7d7d`。\n\n**提交内容**（73 个文件，+7313/-786）：\n\n- **独立团队执行层**：新增 `internal/service/teamrun`，由它管理持久化队列、会话、事件日志和进程锁，使团队执行不再依赖工作台任务和工作流。\n- **Noop 例行任务**：把固定版本的 Noop 模板和调度脚本嵌入 `internal/service/nooproutines`，在 OneCatch 数据目录中独立运行，不修改 `~/.noop`。", at: at.Add(40 * time.Second)},
		}
		for i := range items {
			e := items[i]
			a.transcript.items[e.key] = &e
		}
		a.syncMessages()
		if expanded {
			for _, row := range a.entries {
				if len(row.process) > 0 {
					a.toggleConversation(row.key, false)
				}
			}
		}
		return a
	}
	locale.Apply(locale.Chinese())
	for _, spec := range []struct {
		name           string
		dark, expanded bool
	}{
		{"working-process-collapsed-light", false, false},
		{"working-process-expanded-light", false, true},
		{"working-process-collapsed-dark", true, false},
		{"working-process-expanded-dark", true, true},
	} {
		a := buildApp(spec.dark, spec.expanded)
		h := 760
		if spec.expanded {
			h = 980
		}
		if err := window.ScreenshotAtScale(el.Root(a), 1100, h, 2, filepath.Join(dir, spec.name+".png")); err != nil {
			t.Fatal(err)
		}
	}
}
