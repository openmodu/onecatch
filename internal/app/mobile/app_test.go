package mobile

import (
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"
	"github.com/openmodu/onecatch/internal/domain/workspaces"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestEndpoint(t *testing.T) {
	for raw, want := range map[string]string{" 192.168.0.7 ": "https://192.168.0.7:9232", "https://host:1234/": "https://host:1234", "[::1]": "https://[::1]:9232"} {
		if got, err := endpoint(raw); err != nil || got != want {
			t.Errorf("%q gave %q %v", raw, got, err)
		}
	}
	for _, raw := range []string{"", "http://host", "https://a:b@host", "host:9232/path", "host?token=secret"} {
		if _, err := endpoint(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestTranscriptWindowAndApproval(t *testing.T) {
	p := &agentrun.PermissionRequest{ID: "one", Title: "run tests"}
	r := mobile.RunView{Status: "running", Prompt: "prompt", EventsOffset: 3, Events: []agentrun.Event{{Kind: agentrun.KindPermissionRequest, Permission: p}}}
	rows := transcript(r)
	if len(rows) != 2 || rows[0].key != "earlier" || rows[1].permission != "one" {
		t.Fatal(rows)
	}
	r.EventsOffset = 0
	r.Events = append(r.Events, agentrun.Event{Kind: agentrun.KindPermissionResolved, Permission: p}, agentrun.Event{Kind: agentrun.KindMessage, Text: "done"})
	r.Result = &agentrun.Result{FinalMessage: "done"}
	rows = transcript(r)
	if len(rows) != 2 || rows[0].body != "prompt" || rows[1].body != "done" {
		t.Fatal(rows)
	}
	// A later turn may reuse the same permission ID (e.g. ACP's "agy-1").
	// Earlier resolutions must not suppress the new pending card.
	p2 := &agentrun.PermissionRequest{ID: "one", Title: "second turn check"}
	r.Events = append(r.Events, agentrun.Event{Kind: agentrun.KindPermissionRequest, Permission: p2})
	rows = transcript(r)
	if len(rows) != 3 || rows[2].permission != "one" || rows[2].permTitle != "second turn check" {
		t.Fatalf("later turn permission hidden by earlier resolution: %+v", rows)
	}
	r.Events = append(r.Events, agentrun.Event{Kind: agentrun.KindPermissionResolved, Permission: p2})
	rows = transcript(r)
	if len(rows) != 2 {
		t.Fatalf("second turn permission not cleared after resolution: %+v", rows)
	}
}

func TestNarrowScreenNavigation(t *testing.T) {
	a := &client{page: inbox, device: worker.Info{Name: "Desktop"}, host: mobile.HostSnapshot{
		Projects: []worker.WorkspaceMapping{{ID: "first"}, {ID: "second"}},
		Runtimes: map[string]bool{"codex": true, "claude": true, "pi": false},
	}}
	ui := windowtest.New(t, window.Options{Width: 340, Height: 680, Content: el.Root(a)})
	ui.Click("新建任务")
	ui.Click("选择项目")
	ui.Click("second")
	ui.Click("选择运行配置")
	ui.WantNot("pi")
	ui.Click("codex")
	ui.Click("高")
	ui.Click("关闭")
	ui.Click("选择 Worktree 与分支")
	ui.Click("新建 Worktree")
	if a.harness != "codex" || a.project != "second" || a.reasoningEffort != "high" || a.worktreeMode != "new" {
		t.Fatalf("selection project=%s harness=%s effort=%s wt=%s", a.project, a.harness, a.reasoningEffort, a.worktreeMode)
	}
	ui.Click("开始任务")
	ui.Want("请填写任务内容")
	ui.Click("返回")
	ui.Click("切换电脑")
	ui.Click("配对并连接")
	ui.Want("请输入电脑上的 HTTPS 地址和端口")
}

func TestConversationToolDisclosure(t *testing.T) {
	a := &client{page: conversation, expanded: map[string]bool{}, run: mobile.RunView{
		ID: "run", Title: "检查构建", Status: "succeeded", Runtime: "codex", Prompt: "检查一下", Events: []agentrun.Event{
			{Kind: agentrun.KindToolUse, Text: "go test"},
			{Kind: agentrun.KindToolResult, Text: "large output"},
			{Kind: agentrun.KindMessage, Text: "**测试通过**"},
		}}}
	a.scroll = kit.MessageScroller(nil, 88, a.row)
	a.setMessages()
	root := &mobileRoot{a, el.Root(a)}
	if !root.FillsWindow() {
		t.Fatal("mobile content must occupy the viewport")
	}
	ui := windowtest.New(t, window.Options{Width: 360, Height: 730, Content: root})
	ui.WantNot("large output")
	ui.Click("运行了 1 个工具")
	ui.WantNot("large output")
	ui.Click("执行命令 · go test")
	ui.Want("large output")
	doc := a.messages[len(a.messages)-1].doc
	if doc == nil {
		t.Fatal("assistant document missing")
	}
	a.run.Events[2].Text += "，继续检查"
	a.setMessages()
	ui.Want("large output")
	if got := a.messages[len(a.messages)-1].doc; got != doc || got.Source() != a.run.Events[2].Text {
		t.Fatal("refresh replaced or lost current reply")
	}
	ui.Click("运行了 1 个工具")
	ui.WantNot("large output")
}

func TestDesktopArtifactsAndApprovalStaySeparate(t *testing.T) {
	r := mobile.RunView{Status: "running", Events: []agentrun.Event{
		{Kind: agentrun.KindToolUse, Text: "screenshot"},
		{Kind: agentrun.KindMessage, Text: "![查看的图片](file:///tmp/demo.png)"},
		{Kind: agentrun.KindPermissionRequest, Permission: &agentrun.PermissionRequest{ID: "request", Title: "check"}},
		{Kind: agentrun.KindMessage, Text: "有结果了"},
	}}
	rows := transcript(r)
	if len(rows) != 4 || len(rows[0].tools) != 1 || !rows[1].assistant || rows[2].permission != "request" || !rows[3].assistant {
		t.Fatalf("unexpected group: %+v", rows)
	}
}

func TestCleanDisplayTextAndTouchWordBounds(t *testing.T) {
	got := cleanDisplayText("\x1b[32mPASS\x1b[0m\tpkg/foo\r\n✅\ufe0f ok")
	if got != "PASS  pkg/foo\n✅ ok" {
		t.Fatalf("cleanDisplayText = %q", got)
	}
	rs := []rune("hello world 你好世界")
	lo, hi := el.TouchWordBounds(rs, 7)
	if string(rs[lo:hi]) != "world" {
		t.Fatalf("TouchWordBounds(7) = %q, want world", string(rs[lo:hi]))
	}
}

func TestMarkdownInPlaceSelectionCopiesRenderedText(t *testing.T) {
	md := "## 修复结果\n\n检查了 **view.go** 和 [conversation.go](file:///tmp/conversation.go)，没有问题。\n\n- 状态栏同步\n- 工具折叠"
	a := &client{
		page:     conversation,
		expanded: map[string]bool{},
		run: mobile.RunView{
			ID: "run", Title: "选区测试", Status: "succeeded", Runtime: "codex",
			Events: []agentrun.Event{{Kind: agentrun.KindMessage, Text: md}},
		},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	ui := windowtest.New(t, window.Options{Width: 360, Height: 740, Content: &mobileRoot{a, el.Root(a)}})
	ui.Want("修复结果")
	doc := a.messages[0].doc
	if doc == nil {
		t.Fatal("expected markdown doc")
	}
	got := doc.RenderedText()
	for _, rawMarker := range []string{"## ", "**", "](file://"} {
		if strings.Contains(got, rawMarker) {
			t.Fatalf("rendered text leaked raw markdown %q in %q", rawMarker, got)
		}
	}
	if !strings.Contains(got, "view.go") || !strings.Contains(got, "conversation.go") {
		t.Fatalf("expected rendered text content, got %q", got)
	}
}

func TestMobileToolDisplayAndStepChecklist(t *testing.T) {
	r := mobile.RunView{
		Status: "succeeded",
		Events: []agentrun.Event{
			{Kind: agentrun.KindToolUse, StreamID: "s0", Text: `update_steps {"steps":[{"title":"检查样式","status":"done"},{"title":"真机验证","status":"in_progress"}]}`},
			{Kind: agentrun.KindToolResult, StreamID: "s0", Text: "OK"},
			{Kind: agentrun.KindToolUse, StreamID: "s1", Text: `Bash {"command":"go test ./internal/app/mobile","description":"运行移动端测试"}`},
			{Kind: agentrun.KindToolResult, StreamID: "s1", Text: "PASS"},
			{Kind: agentrun.KindToolUse, StreamID: "s2", Text: `Read {"file_path":"/home/user/workspace/project/internal/app/mobile/view.go"}`},
			{Kind: agentrun.KindToolResult, StreamID: "s2", Text: "package mobile"},
		},
	}
	rows := transcript(r)
	if len(rows) != 1 || len(rows[0].steps) != 2 || len(rows[0].tools) != 2 {
		t.Fatalf("unexpected transcript rows: %+v", rows)
	}
	t0, _, icon0 := mobileToolDisplay(rows[0].tools[0])
	if t0 != "执行命令 · 运行移动端测试" || icon0 != "square-terminal" {
		t.Fatalf("bash toolDisplay = %q %q", t0, icon0)
	}
	if len(rows[0].tools[0].details) != 1 || rows[0].tools[0].details[0].text != "PASS" {
		t.Fatalf("bash tool result not paired: %+v", rows[0].tools[0].details)
	}
	t1, _, icon1 := mobileToolDisplay(rows[0].tools[1])
	if t1 != "读取文件 · …/app/mobile/view.go" || icon1 != "book-open" {
		t.Fatalf("read toolDisplay = %q %q", t1, icon1)
	}
}

func TestAgyLiveStepsDockAndDeduplication(t *testing.T) {
	a := &client{
		page:     conversation,
		expanded: map[string]bool{},
		run: mobile.RunView{
			ID: "agy-run", Title: "AGY 排查", Status: "running", Runtime: "agy", Prompt: "排查移动端问题",
			Events: []agentrun.Event{
				{Kind: agentrun.KindToolUse, Text: `Tool {"description":"Run update_steps","steps":[{"title":"检查日志","status":"in_progress"},{"title":"验证修复","status":"pending"}]}`},
				{Kind: agentrun.KindToolResult, Text: "OK"},
				{Kind: agentrun.KindMessage, Text: "我先检查一下日志。"},
				{Kind: agentrun.KindToolUse, Text: `Tool {"description":"Run update_steps","steps":[{"title":"检查日志","status":"done"},{"title":"验证修复","status":"in_progress"}]}`},
				{Kind: agentrun.KindToolResult, Text: "OK"},
				{Kind: agentrun.KindToolUse, StreamID: "c1", Text: `Read {"file_path":"internal/app/mobile/conversation.go"}`},
				{Kind: agentrun.KindToolResult, StreamID: "c1", Text: "package mobile"},
			},
			Queued: []worker.QueuedInstruction{{ID: "q1", Text: "顺便看下暗色模式"}},
		},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	stepsGroups := 0
	for _, m := range a.messages {
		if len(m.steps) > 0 {
			stepsGroups++
		}
		for _, tool := range m.tools {
			if tool.kind == agentrun.KindToolResult && tool.body == "OK" {
				t.Fatalf("update_steps OK result leaked into tools: %+v", tool)
			}
		}
	}
	if stepsGroups != 1 {
		t.Fatalf("expected 1 deduplicated step checklist in turn, got %d", stepsGroups)
	}

	ui := windowtest.New(t, window.Options{Width: 390, Height: 812, Content: &mobileRoot{a, el.Root(a)}})
	ui.Want("执行步骤 1/2 · 验证修复")
	ui.Want("检查日志")
	ui.Want("验证修复")
	ui.Click("执行步骤 1/2 · 验证修复")
	ui.WantNot("检查日志")
	ui.Click("执行步骤 1/2 · 验证修复")
	ui.Want("检查日志")

	a.run.Status = "succeeded"
	a.run.Model = "gpt-5.4"
	a.run.ReasoningEffort = "high"
	a.run.Branch = "onecatch/task_agy"
	a.run.Worktree = &workspaces.Worktree{Branch: "onecatch/task_agy", Path: "/tmp/wt/task_agy", Root: "/tmp/wt/task_agy"}
	a.setMessages()
	ui.WantNot("执行步骤 1/2 · 验证修复")
	// Settled steps are available inside the collapsed working group.
	ui.WantNot("onecatch/task_agy")
	ui.Click("会话详情")
	ui.Want("onecatch/task_agy")
	ui.Want("Worktree")
	ui.Click("关闭")
	ui.WantNot("检查日志")
	ui.Click("工作过程 · 运行了 1 个工具")
	ui.Want("检查日志")
	ui.Click("执行步骤 1/2")
	ui.WantNot("检查日志")
	ui.Click("执行步骤 1/2")
	ui.Want("检查日志")
}

func TestRunMenuRenameAndDeleteFlow(t *testing.T) {
	a := &client{
		page:   inbox,
		device: worker.Info{Name: "Desktop"},
		host: mobile.HostSnapshot{
			Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}},
			Runs: []mobile.RunView{
				{ID: "r1", ConversationID: "c1", WorkspaceID: "p1", Title: "旧标题", Status: "succeeded", Runtime: "codex"},
			},
		},
	}
	ui := windowtest.New(t, window.Options{Width: 360, Height: 740, Content: el.Root(a)})
	ui.Click("更多操作 旧标题")
	ui.Want("编辑标题")
	ui.Want("删除会话")
	ui.Click("编辑标题")
	ui.Want("编辑会话标题")
	ui.Click("取消")
	ui.Click("删除会话")
	ui.Want("确认删除")
}

func TestQueuedMessageEditSheetFlow(t *testing.T) {
	a := &client{
		page: conversation,
		run: mobile.RunView{
			ID: "r1", Title: "排查问题", Status: "running", Runtime: "codex",
			Prompt: "先看看日志", CanSteer: true,
			Queued: []worker.QueuedInstruction{{ID: "q1", CanSteer: true, Text: "顺便跑一下回归测试"}},
		},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	ui := windowtest.New(t, window.Options{Width: 360, Height: 740, Content: el.Root(a)})
	ui.Want("顺便跑一下回归测试")
	// Clean Feishu unread bubble: no permanent "待发送" label or action strip cluttering the stream.
	ui.WantNot("待发送")
	ui.WantNot("插队发送")
	ui.WantNot("编辑待发送消息")
	ui.Click("中断")
	ui.Want("中断当前任务？")
	ui.Click("取消")
	ui.Click("会话操作")
	ui.Click("中断任务")
	ui.Want("中断当前任务？")
	ui.Click("取消")

	// Tapping the unread bubble reveals the Feishu floating action capsule above it.
	ui.Click("顺便跑一下回归测试")
	if a.queuedMenuID != "q1" {
		t.Fatalf("queuedMenuID = %q, want q1", a.queuedMenuID)
	}
	ui.Want("插队发送")
	ui.Want("编辑待发送消息")
	ui.Want("复制待发送消息")
	ui.Want("撤回待发送消息")
	ui.Click("编辑待发送消息")
	if a.queuedMenuID != "" {
		t.Fatal("queuedMenuID should close when opening edit sheet")
	}
	ui.Want("编辑待发送消息")
	ui.Want("保存修改")
	ui.Want("撤回消息")
	if a.queuedEdit.id != "q1" || a.queuedEdit.draft != "顺便跑一下回归测试" {
		t.Fatalf("queuedEdit = %+v", a.queuedEdit)
	}
	ui.Click("取消")
	if a.queuedEdit.open {
		t.Fatal("queuedEdit should close on cancel")
	}
	// Tapping unread bubble -> 撤回 opens native confirmation alert.
	ui.Click("顺便跑一下回归测试")
	ui.Click("撤回待发送消息")
	ui.Want("撤回这条消息？")
	ui.Click("取消")
	if a.confirmRecallID != "" {
		t.Fatal("confirmRecallID should clear on cancel")
	}
}

func TestFeishuMessageReadUnreadReceipts(t *testing.T) {
	a := &client{
		page: conversation,
		run: mobile.RunView{
			ID: "r-read", Title: "已读未读测试", Status: "queued", Runtime: "codex",
			Prompt: "先帮我查一下日志",
			Queued: []worker.QueuedInstruction{{ID: "q1", CanSteer: true, Text: "查完顺便跑测试"}},
		},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	if len(a.messages) != 2 || a.messages[0].read || a.messages[1].read {
		t.Fatalf("expected both queued prompt and queued follow-up unread: %+v", a.messages)
	}
	sigUnread := messageSignature(a.messages[0])
	ui := windowtest.New(t, window.Options{Width: 390, Height: 812, Content: el.Root(a)})
	ui.Want("未读")
	ui.WantNot("已读")

	// Once the run enters running (header already shows "思考中"), the active
	// user bubble immediately flips to 已读 even before the first reasoning/tool
	// event arrives, while the queued follow-up bubble stays 未读.
	a.run.Status = "running"
	a.setMessages()
	if !a.messages[0].read {
		t.Fatalf("expected active user prompt marked read once agent starts thinking: %+v", a.messages[0])
	}
	if a.messages[len(a.messages)-1].read {
		t.Fatalf("queued message must remain unread: %+v", a.messages[len(a.messages)-1])
	}
	if messageSignature(a.messages[0]) == sigUnread {
		t.Fatal("messageSignature did not invalidate on unread -> read transition")
	}
	ui.Want("已读")
	ui.Want("未读")
	readBadge, promptText := ui.Find("已读"), ui.Find("先帮我查一下日志")
	if readBadge.X+readBadge.Width > promptText.X {
		t.Fatalf("read receipt should sit to the left of user bubble: badge=%+v text=%+v", readBadge, promptText)
	}
}

func TestProjectAndSessionActivityOrdering(t *testing.T) {
	t0 := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	a := &client{
		host: mobile.HostSnapshot{
			Projects: []worker.WorkspaceMapping{
				{ID: "alpha", Name: "Alpha"},
				{ID: "beta", Name: "Beta"},
			},
			Runs: []mobile.RunView{
				{ID: "a1", WorkspaceID: "alpha", StartedAt: t0.Add(2 * time.Hour), UpdatedAt: t0.Add(2 * time.Hour)},
				{ID: "b1", WorkspaceID: "beta", StartedAt: t0.Add(1 * time.Hour), UpdatedAt: t0.Add(4 * time.Hour)},
				{ID: "b2", WorkspaceID: "beta", StartedAt: t0.Add(3 * time.Hour), UpdatedAt: t0.Add(3 * time.Hour)},
			},
		},
	}
	groups := a.projectGroups()
	if len(groups) != 2 || groups[0].id != "beta" || groups[1].id != "alpha" {
		t.Fatalf("groups order = %+v", groups)
	}
	if len(groups[0].runs) != 2 || groups[0].runs[0].ID != "b1" || groups[0].runs[1].ID != "b2" {
		t.Fatalf("beta runs order = %+v", groups[0].runs)
	}
	ordered := a.orderedProjects()
	if len(ordered) != 2 || ordered[0].ID != "beta" || ordered[1].ID != "alpha" {
		t.Fatalf("orderedProjects = %+v", ordered)
	}
}

func TestRunActivityUsesLatestTimestampAndFormatsHumanStamp(t *testing.T) {
	base := time.Date(2026, 12, 27, 21, 0, 0, 0, time.Local)
	fin := base.Add(30 * time.Minute)
	evAt := base.Add(45 * time.Minute)
	qAt := base.Add(65 * time.Minute)
	r := mobile.RunView{
		StartedAt:  base,
		UpdatedAt:  base.Add(10 * time.Minute),
		FinishedAt: &fin,
		Events:     []agentrun.Event{{Kind: agentrun.KindMessage, Text: "done", At: evAt}},
		Queued:     []worker.QueuedInstruction{{ID: "q1", Text: "next", CreatedAt: qAt}},
	}
	if got := runActivity(r); !got.Equal(qAt) {
		t.Fatalf("runActivity = %v, want %v", got, qAt)
	}
	now := time.Date(2026, 12, 27, 23, 20, 0, 0, time.Local)
	if got := formatActivityStamp(qAt, now); got != "今天 22:05" {
		t.Fatalf("today stamp = %q, want %q", got, "今天 22:05")
	}
	if got := formatActivityStamp(now.AddDate(0, 0, -1), now); got != "昨天 23:20" {
		t.Fatalf("yesterday stamp = %q, want %q", got, "昨天 23:20")
	}
	if got := formatActivityStamp(time.Date(2026, 12, 20, 9, 5, 0, 0, time.Local), now); got != "12/20 09:05" {
		t.Fatalf("same-year stamp = %q, want %q", got, "12/20 09:05")
	}
}

func TestStepChecklistProgressUpdatesLiveAndSettlesPerStepScope(t *testing.T) {
	a := &client{
		page:   conversation,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		run: mobile.RunView{
			ID: "r-steps", Title: "Steps", Status: "running", Runtime: "agy", WorkspaceID: "p1",
			Prompt: "fix steps",
			Events: []agentrun.Event{
				{Kind: agentrun.KindToolUse, StreamID: "step1:t1", Text: `Tool {"description":"Run update_steps","steps":[{"status":"in_progress","title":"One"},{"status":"pending","title":"Two"}]}`},
			},
		},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	key, items := a.activeRunSteps()
	done, total, current, _ := stepChecklistProgress(items)
	if key == "" || done != 0 || total != 2 || current != "One" {
		t.Fatalf("initial live steps = key=%q %d/%d current=%q", key, done, total, current)
	}

	// Update steps in-place to 2/2 done within the same turn.
	a.run.Events = append(a.run.Events,
		agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "step1:t2", Text: `Tool {"description":"Run update_steps","steps":[{"status":"done","title":"One"},{"status":"done","title":"Two"}]}`},
	)
	a.setMessages()
	_, items = a.activeRunSteps()
	done, total, current, _ = stepChecklistProgress(items)
	if done != 2 || total != 2 || current != "" {
		t.Fatalf("updated live steps = %d/%d current=%q, want 2/2", done, total, current)
	}

	// Once the final assistant reply arrives, live dock releases and settled card remains inline.
	a.run.Events = append(a.run.Events,
		agentrun.Event{Kind: agentrun.KindMessage, StreamID: "step1:m1", Text: "全部完成了"},
	)
	a.setMessages()
	if dockKey, dockItems := a.activeRunSteps(); dockKey != "" || len(dockItems) != 0 {
		t.Fatalf("expected live dock cleared after final reply, got %q (%d)", dockKey, len(dockItems))
	}

	// A subsequent step scope (step2) must not wipe out step1's completed checklist.
	a.run.Events = append(a.run.Events,
		agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "step2:t1", Text: `Tool {"description":"Run update_steps","steps":[{"status":"in_progress","title":"Next"}]}`},
	)
	a.setMessages()
	stepCards := 0
	for _, m := range a.messages {
		if len(m.steps) > 0 {
			stepCards++
		}
	}
	if stepCards != 2 {
		t.Fatalf("expected both step1 and step2 checklists preserved, got %d", stepCards)
	}
}

func TestMobilePrefsPersistAndRestore(t *testing.T) {
	dir := t.TempDir()
	a := &client{
		prefsPath:         mobilePrefsPath(dir),
		dark:              false,
		collapsedProjects: map[string]bool{"proj-a": true},
	}
	a.toggleTheme()
	a.prefs.LastDeviceID = "mac-2"
	a.prefs.LastHarness = "claude"
	a.savePrefs()

	loaded := loadMobilePrefs(dir)
	if loaded.Theme != "dark" || !resolveDarkTheme(loaded.Theme, false) {
		t.Fatalf("restored theme = %q, want dark", loaded.Theme)
	}
	if loaded.LastDeviceID != "mac-2" || loaded.LastHarness != "claude" {
		t.Fatalf("restored prefs = %+v", loaded)
	}
	if !loaded.CollapsedProjects["proj-a"] {
		t.Fatalf("restored collapsedProjects = %+v", loaded.CollapsedProjects)
	}
	if resolveDarkTheme("light", true) {
		t.Fatal("explicit light preference must override dark system appearance")
	}
	if !resolveDarkTheme("", true) || resolveDarkTheme("", false) {
		t.Fatal("empty preference must follow system appearance")
	}
}

func TestWorkingProcessFollowsLiveTurn(t *testing.T) {
	a := &client{page: conversation, run: mobile.RunView{ID: "run", Status: "running", Runtime: "codex",
		Events: []agentrun.Event{{Kind: agentrun.KindReasoning, Text: "检查构建环境"}},
		Queued: []worker.QueuedInstruction{{ID: "q", Text: "下一条"}}}}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	ui := windowtest.New(t, window.Options{Width: 360, Height: 740, Content: el.Root(a)})
	ui.Want("检查构建环境")
	ui.Click("思考中…")
	a.run.Result = &agentrun.Result{FinalMessage: "上一轮摘要"}
	a.run.Events[0].Text = "检查构建环境和依赖"
	a.setMessages()
	ui.WantNot("检查构建环境和依赖")
	ui.Click("思考中…")
	ui.Want("检查构建环境和依赖")
	a.run.Result = nil
	a.run.Events = append(a.run.Events, agentrun.Event{Kind: agentrun.KindMessage, Text: "检查完成"})
	a.setMessages()
	ui.Want("检查完成")
	ui.WantNot("检查构建环境和依赖")
	ui.Click("思考过程")
	ui.Want("检查构建环境和依赖")
	a.run.Events = append(a.run.Events, agentrun.Event{Kind: agentrun.KindToolUse, Text: "go test"}, agentrun.Event{Kind: agentrun.KindToolResult, Text: "测试输出"})
	a.setMessages()
	ui.Want("执行命令 · go test")
	ui.WantNot("测试输出")
	ui.Click("执行命令 · go test")
	ui.Want("测试输出")
	a.run.Status = "succeeded"
	a.setMessages()
	ui.WantNot("测试输出")
	ui.Want("检查构建环境和依赖")
}

func TestReplyPlaceholder(t *testing.T) {
	for _, tc := range []struct{ model, effort, want string }{
		{"gpt-5.4", "high", "gpt-5.4 · 高"},
		{" gpt-5.4-mini ", " xhigh ", "gpt-5.4-mini · 极高"},
		{"opus", "ultra", "opus · Ultra"},
		{"", "medium", "默认模型 · 中等"},
		{"", "", "默认模型"},
		{"gpt-5.4", "", "gpt-5.4 · 默认"},
	} {
		if got := replyPlaceholder(mobile.RunView{Model: tc.model, ReasoningEffort: tc.effort}); got != tc.want {
			t.Errorf("placeholder = %q, want %q", got, tc.want)
		}
	}
}

func TestReplyHintInheritsDesktopConfiguration(t *testing.T) {
	a := &client{replyProfile: &replyProfile{model: "gpt-6.3-astra", effort: "medium"}}
	if got := a.replyHint(); got != "gpt-6.3-astra · 中等" {
		t.Fatal(got)
	}
	if a.run.Model != "" || a.run.ReasoningEffort != "" {
		t.Fatal("hint changed run configuration")
	}
	a.run.Model = "custom"
	if got := a.replyHint(); got != "custom · 中等" {
		t.Fatal(got)
	}
	a.run.ReasoningEffort = "high"
	if got := a.replyHint(); got != "custom · 高" {
		t.Fatal(got)
	}
	a.navigate(inbox)
	if a.replyProfile != nil {
		t.Fatal("defaults leaked across conversations")
	}
}

func TestInboxSessionMetadata(t *testing.T) {
	a := &client{page: inbox, device: worker.Info{Name: "Desktop"}, host: mobile.HostSnapshot{Runs: []mobile.RunView{
		{ID: "one", Title: "修复登录", Category: "test", Status: "running", Runtime: "codex", Worktree: &workspaces.Worktree{Branch: "fix/login"}},
		{ID: "two", Title: "更新文档", Status: "succeeded", Runtime: "claude", Worktree: &workspaces.Worktree{Main: true}},
		{ID: "three", Title: "旧任务", Status: "paused", Runtime: "agy", Worktree: &workspaces.Worktree{Unavailable: true}},
	}}}
	ui := windowtest.New(t, window.Options{Width: 320, Height: 680, Content: el.Root(a)})
	ui.Want("修复登录 · Codex · 测试 · Worktree · 运行中")
	ui.Want("更新文档 · Claude · 文档 · 项目目录 · 已完成")
	ui.Want("旧任务 · Antigravity · 其他 · 已清理 · 已暂停")
	ui.Click("更多操作 修复登录")
	ui.Want("编辑标题")
}

func TestOfflineProjectNames(t *testing.T) {
	root := t.TempDir()
	id := "ws-6d17c98b"
	a := &client{device: worker.Info{ID: "home"}, prefsPath: mobilePrefsPath(root)}
	a.host.Projects = []worker.WorkspaceMapping{{ID: id, Name: "OneCatch"}}
	a.rememberProjectNames()
	offline := &client{device: a.device, prefs: loadMobilePrefs(root)}
	offline.host.Runs = []mobile.RunView{{WorkspaceID: id}}
	if got := offline.projectGroups()[0].name; got != "OneCatch" {
		t.Fatalf("cached label: %q", got)
	}
	offline.device.ID = "other"
	offline.host.Projects = []worker.WorkspaceMapping{{ID: id, Name: id}}
	if got := offline.projectGroups()[0].name; got != "未命名项目" {
		t.Fatalf("unexpected ID or cross-host label: %q", got)
	}
}

func TestDescribeActionErrorSurfacesPolicyRejectionsWithoutMarkingStale(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		wantMsg   string
		wantStale bool
	}{
		{
			name:      "remote FS full sandbox blocked",
			err:       worker.RemoteError{Code: "shared_run_failed", Message: "remote_fs_full_sandbox_unsupported: remote FS workspaces do not support full access"},
			wantMsg:   "远端执行暂不支持完全访问",
			wantStale: false,
		},
		{
			name:      "remote worker full sandbox blocked",
			err:       worker.RemoteError{Code: "shared_run_failed", Message: "worker_full_sandbox_unsupported: remote workers do not support full access"},
			wantMsg:   "远端执行暂不支持完全访问",
			wantStale: false,
		},
		{
			name:      "read-only worktree blocked",
			err:       worker.RemoteError{Code: "shared_run_failed", Message: "phone_read_only: read-only tasks cannot create a worktree"},
			wantMsg:   "只读访问无法新建 Worktree",
			wantStale: false,
		},
		{
			name:      "old host without sandbox support",
			err:       worker.RemoteError{Code: "phone_sandbox_unsupported", Message: "host does not support per-session permissions"},
			wantMsg:   "电脑端暂不支持自定义会话权限，请更新电脑端后重试",
			wantStale: false,
		},
		{
			name:      "network failure marks stale",
			err:       worker.RemoteError{Code: "worker_unavailable", Message: "dial tcp timeout"},
			wantMsg:   "fallback",
			wantStale: true,
		},
	}
	for _, tc := range cases {
		msg, stale := describeActionError(tc.err, "fallback")
		if msg != tc.wantMsg || stale != tc.wantStale {
			t.Errorf("%s: got (%q, %v), want (%q, %v)", tc.name, msg, stale, tc.wantMsg, tc.wantStale)
		}
	}
}

func TestConversationAccessPickerShowsThreeChoices(t *testing.T) {
	a := &client{
		page:     conversation,
		expanded: map[string]bool{},
		host: mobile.HostSnapshot{
			DefaultSandbox: "workspace-write",
			Projects:       []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}},
		},
		run: mobile.RunView{
			ID: "r1", ConversationID: "c1", WorkspaceID: "p1", Title: "iPad UI",
			Status: "succeeded", Runtime: "agy", Sandbox: "full",
		},
	}
	a.scroll = kit.MessageScroller(nil, 88, a.row)
	a.setMessages()
	ui := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
	field, clip := ui.Find("追加指令"), ui.Find("添加图片")
	if clip.X < field.X || clip.X+clip.Width > field.X+field.Width {
		t.Fatal("paperclip must be inside the idle reply field")
	}
	ui.WantNot("会话权限")
	ui.WantNot("发送")
	ui.Click("追加指令")
	ui.Click("会话权限")
	ui.Want("只读访问")
	ui.Want("工作区访问")
	ui.Want("完全访问")
}

func TestMobileLiveAgyText(t *testing.T) {
	a := &client{page: conversation, run: mobile.RunView{ID: "run", Status: "running", Runtime: "agy",
		Result: &agentrun.Result{FinalMessage: "上一轮摘要"},
		Events: []agentrun.Event{{Kind: agentrun.KindReasoning, StreamID: "step:agy-reasoning-1", Phase: agentrun.StreamSnapshot, Text: "正在分析"}}}}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	ui := windowtest.New(t, window.Options{Width: 360, Height: 740, Content: el.Root(a)})
	ui.Want("正在分析")
	before := messageSignature(a.messages[0])
	a.run.Events[0].Text += "依赖"
	a.setMessages()
	if messageSignature(a.messages[0]) == before {
		t.Error("growing reasoning retained its cached row measurement")
	}
	ui.Want("正在分析依赖")
	a.run.Events[0].Phase = agentrun.StreamEnd
	a.run.Events = append(a.run.Events, agentrun.Event{Kind: agentrun.KindMessage, StreamID: "step:agy-message-1", Phase: agentrun.StreamSnapshot, Text: "找到"})
	a.setMessages()
	ui.Want("找到")
	ui.WantNot("上一轮摘要")
	doc := a.messages[1].doc
	a.run.Events[1].Text += "原因"
	a.setMessages()
	ui.Want("找到原因")
	if doc == nil || a.messages[1].doc != doc || doc.Source() != "找到原因" {
		t.Fatal("live answer did not append in place")
	}
	a.run.Status = "succeeded"
	a.run.Events[1].Text += "\n" // ACP preserves whitespace, the workflow summary trims it.
	a.run.Events[1].Phase = agentrun.StreamEnd
	a.run.Result.FinalMessage = "找到原因"
	a.setMessages()
	if len(a.messages) != 2 || a.messages[1].doc != doc {
		t.Fatal("completed answer duplicated or replaced")
	}
}
