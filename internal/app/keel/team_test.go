package keeldesktop

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/ui/window/windowtest"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/window"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/domain/workspaces"
	"github.com/openmodu/onecatch/internal/testutil/teamtest"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestTeamModeSwitchPreservesWorkbenchDraft(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.page = ""
	a.prompt = "不要丢失的工作台草稿"
	a.ui.Preferences.Collapsed = false
	root := el.Root(a)
	router, frame, click := alignmentRouter(root, 1100, 800, 1)
	node, ok := alignmentButton(router.AppendSemantics(nil), "自主团队")
	if !ok {
		t.Fatal("mode switch missing")
	}
	if node.Bounds.Max.X > int(a.ui.Preferences.SidebarWidth) {
		t.Fatal("mode switch is not in sidebar")
	}
	click(node.Bounds)
	frame()
	if !a.teamHome() || a.team.view != "channel" {
		t.Fatalf("team mode did not open channel home: home=%v view=%q", a.teamHome(), a.team.view)
	}
	a.team.chatDraft = "频道草稿"
	node, ok = alignmentButton(router.AppendSemantics(nil), "团队操作")
	if !ok {
		t.Fatal("missing team menu")
	}
	click(node.Bounds)
	frame()
	node, ok = alignmentButton(router.AppendSemantics(nil), "新建目标")
	if !ok {
		t.Fatal("team home missing new goal button")
	}
	click(node.Bounds)
	frame()
	if !a.team.form || a.team.view != "tasks" {
		t.Fatalf("goal form did not open in tasks view: form=%v view=%q", a.team.form, a.team.view)
	}
	a.team.title = "团队草稿"
	node, ok = alignmentButton(router.AppendSemantics(nil), "工作台")
	if !ok {
		t.Fatal("workbench switch missing")
	}
	click(node.Bounds)
	frame()
	if a.teamHome() || a.prompt != "不要丢失的工作台草稿" || a.team.title != "团队草稿" || a.team.chatDraft != "频道草稿" {
		t.Fatal("switch lost draft")
	}
	prefs, err := loadUIPreferences(a.backend.service.DataRoot())
	if err != nil || prefs.Mode != "workbench" {
		t.Fatalf("mode not saved: %+v %v", prefs, err)
	}
}

func TestTeamHomeControlsFitNarrowWindow(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.ui.Preferences.Collapsed = true
	for _, width := range []int{480, 1100} {
		router, frame, click := alignmentRouter(el.Root(a), width, 800, 1)
		a.team.menu.SetValue(false)
		frame()
		more, ok := alignmentButton(router.AppendSemantics(nil), "团队操作")
		if !ok {
			t.Fatal("missing team menu")
		}
		click(more.Bounds)
		frame()
		for _, name := range []string{"新建目标", "目标 Loop", "暂停调度"} {
			n, ok := alignmentButton(router.AppendSemantics(nil), name)
			if !ok || n.Bounds.Min.X < 0 || n.Bounds.Max.X > width {
				t.Fatalf("width %d: %s offscreen %v", width, name, n.Bounds)
			}
		}
	}
}

func TestTeamChannelDecisionDisclosureAndSettingsTabs(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.ui.Preferences.Collapsed = false
	a.team.view = "channel"
	a.team.snapshot = domain.State{
		Version: 1,
		Members: domain.DefaultMembers(),
		Channels: []domain.Channel{
			{Slug: "release-quality", Name: "发布质量", Goal: "保障每次发版前的测试与并发安全"},
		},
		Decisions: []domain.Decision{{
			ID:             "decision_1",
			Question:       "是否保留旧版配置兼容？",
			Options:        []string{"A：保留一个版本", "B：直接删除"},
			Recommendation: "A：保留一个版本",
		}},
		Feed: []domain.FeedItem{
			{ID: "d1", Kind: "decision", DecisionID: "decision_1"},
			{ID: "f1", Kind: "owner", From: "owner", Text: "帮我检查一下发布前事项", Read: true, At: time.Now()},
			{ID: "f2", Kind: "brain", From: "团队助手", Text: "已开始整理发布清单。", Actions: []string{"已创建目标：发布检查"}, At: time.Now()},
			{ID: "f3", Kind: "result", From: "审查员", Text: "已完成：并发回归检查", Channels: []string{"release-quality"}, Brief: &domain.BriefTag{Tag: "flag", Reason: "risk", Why: "发现一处锁竞争", Agent: "reviewer"}, At: time.Now()},
		},
	}

	router, frame, click := alignmentRouter(el.Root(a), 1100, 850, 1)
	reminder, ok := alignmentButton(router.AppendSemantics(nil), "1 项待你决定")
	if !ok {
		t.Fatal("missing channel decision reminder")
	}
	if _, ok := alignmentButton(router.AppendSemantics(nil), "A：保留一个版本"); ok {
		t.Fatal("collapsed reminder exposed a decision action")
	}
	click(reminder.Bounds)
	frame()
	if _, ok := alignmentButton(router.AppendSemantics(nil), "A：保留一个版本"); !ok {
		t.Fatal("inline one-tap decision option missing from team channel")
	}
	if _, ok := findReviewNode(router.AppendSemantics(nil), "同时临时解锁本次硬门控（合并/推送/发布）"); ok {
		t.Fatal("Team Hub decision offers local gate override")
	}
	click(reminder.Bounds)
	frame()
	if _, ok := alignmentButton(router.AppendSemantics(nil), "A：保留一个版本"); ok {
		t.Fatal("decision card still visible after collapsing")
	}
	if _, ok := alignmentButton(router.AppendSemantics(nil), "简报 (2)"); !ok {
		t.Fatal("briefing sidebar item with unread count missing")
	}
	topicBtn, ok := alignmentButton(router.AppendSemantics(nil), "# 发布质量 (1)")
	if !ok {
		t.Fatal("topic channel sidebar item missing")
	}
	click(topicBtn.Bounds)
	frame()
	if a.team.view != "topic" || a.team.topicSlug != "release-quality" {
		t.Fatalf("topic channel view did not open: view=%q slug=%q", a.team.view, a.team.topicSlug)
	}
	briefBtn, ok := alignmentButton(router.AppendSemantics(nil), "简报 (2)")
	if !ok {
		t.Fatal("briefing sidebar item missing")
	}
	click(briefBtn.Bounds)
	frame()
	if a.team.view != "briefing" {
		t.Fatalf("briefing view did not open: %q", a.team.view)
	}
	if _, ok := alignmentButton(router.AppendSemantics(nil), "不重要"); !ok {
		t.Fatal("briefing noise feedback button missing")
	}
	if _, ok := alignmentButton(router.AppendSemantics(nil), "团队设置"); ok {
		t.Fatal("duplicate team settings sidebar entry should be removed")
	}
	for _, sec := range settingsSections {
		if sec.ID == "team-activity" || sec.ID == "team-memory" {
			t.Fatalf("duplicate settings section %q", sec.ID)
		}
	}
	a.selectTeamPage("settings")
	frame()
	if a.settingsPanel == nil || a.settingsPanel.section != "team-members" {
		t.Fatalf("team settings should open global settings modal: panel=%v", a.settingsPanel)
	}
	for _, sec := range []struct{ id, title string }{
		{"team-members", "成员"},
		{"team-policy", "自主与调度"},
	} {
		a.openSettingsSection(sec.id)
		frame()
		if a.settingsPanel.section != sec.id {
			t.Fatalf("section %s did not activate: %s", sec.title, a.settingsPanel.section)
		}
	}
	a.closeSettings()
	if a.team.member.Value() != "lead" {
		t.Fatal("Team Hub default member missing")
	}
}

func TestRenderTeamPreview(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("set ONECATCH_KEEL_PREVIEWS")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Collapsed = false
	if err := window.Screenshot(el.Root(a), 1000, 695, filepath.Join(dir, "mode-switch.png")); err != nil {
		t.Fatal(err)
	}
	originalWidth := a.ui.Preferences.SidebarWidth
	for _, mode := range []string{"workbench", "team"} {
		a.ui.Preferences.Mode = mode
		for _, sidebar := range []int{180, 210, 245} {
			a.ui.Preferences.SidebarWidth = float32(sidebar)
			if err := window.Screenshot(el.Root(a), 1024, 700, filepath.Join(dir, fmt.Sprintf("%s-%d.png", mode, sidebar))); err != nil {
				t.Fatal(err)
			}
		}
	}
	a.ui.Preferences.SidebarWidth = originalWidth
	a.ui.Preferences.Mode = "team"
	a.ui.Preferences.Collapsed = false
	a.team.view = "channel"
	a.team.snapshot = domain.State{Version: 1, Members: domain.DefaultMembers()}
	if err := window.Screenshot(el.Root(a), 1100, 820, filepath.Join(dir, "team-empty.png")); err != nil {
		t.Fatal(err)
	}
	a.team.snapshot = domain.State{
		Version: 1,
		Members: domain.DefaultMembers(),
		Channels: []domain.Channel{
			{Slug: "release-quality", Name: "发布质量", Goal: "保障每次发版前的测试与并发安全"},
		},
		Decisions: []domain.Decision{
			{ID: "decision", Question: "是否保留旧版配置格式的兼容读取？", Options: []string{"A：保留一个版本", "B：直接迁移"}, Recommendation: "A：保留一个版本"},
		},
		Feed: []domain.FeedItem{
			{ID: "f1", Kind: "owner", From: "owner", Text: "帮我检查一下发布前的回归风险", Read: true, At: time.Now().Add(-20 * time.Minute)},
			{ID: "f2", Kind: "brain", From: "团队助手", Text: "已安排协调员检查任务队列并发安全并整理发布说明。", Actions: []string{"已创建目标：检查任务队列并发安全"}, At: time.Now().Add(-19 * time.Minute)},
			{ID: "f3", Kind: "result", From: "协调员", WorkspaceID: "OneCatch", TaskID: "task3", Channels: []string{"release-quality"}, Brief: &domain.BriefTag{Tag: "flag", Reason: "milestone", Why: "发布前关键回归验证已完成"}, Text: "已完成：检查任务队列并发安全\n完成 4 项修复，相关回归测试通过；没有发现阻塞性构建隐患。", At: time.Now().Add(-5 * time.Minute)},
		},
		Jobs: []domain.Job{
			{ID: "daily", Title: "每天检查项目 CI 与回归风险", Prompt: "检查近期失败的构建，定位原因并给出修复建议。", WorkspaceID: "OneCatch", Status: "running", Summary: "正在检查最新提交与测试日志。", IntervalMinutes: 1440, Enabled: true, Runs: 3, TaskID: "task1"},
			{ID: "review", Title: "检查任务队列的并发安全", Prompt: "复核重复派发、重启恢复和取消时的状态。", WorkspaceID: "OneCatch", Status: "completed", Summary: "完成 4 项修复，相关回归测试通过。详细证据已保留在对话中。", Enabled: true, Runs: 1, TaskID: "task3", NextRun: time.Now()},
		},
	}
	for _, width := range []int{1100, 480} {
		if err := window.Screenshot(el.Root(a), width, 960, filepath.Join(dir, fmt.Sprintf("team-channel-%d.png", width))); err != nil {
			t.Fatal(err)
		}
	}
	a.team.pendingExpanded = true
	if err := window.Screenshot(el.Root(a), 480, 740, filepath.Join(dir, "team-requests-480.png")); err != nil {
		t.Fatal(err)
	}
	a.team.pendingExpanded = false
	a.team.snapshot.Decisions = nil
	a.team.snapshot.Jobs[0].RunID = "run1"
	a.team.snapshot.Jobs[0].MemberID = "engineer"
	a.team.snapshot.Jobs[0].LastActivityAt = time.Now().Add(-5 * time.Minute)
	a.team.snapshot.Jobs = append(a.team.snapshot.Jobs, domain.Job{ID: "queue", Title: "复核合并请求", Status: "queued", Enabled: true})
	a.team.jobID = "daily"
	for _, view := range []string{"channel", "job", "pending", "briefing"} {
		a.team.view = view
		if err := window.Screenshot(el.Root(a), 1000, 695, filepath.Join(dir, "desktop-"+view+".png")); err != nil {
			t.Fatal(err)
		}
	}
	loadTestRoutines(t, a)
	a.team.view = "routine"
	a.team.routineLoading = false
	for _, width := range []int{1100, 480} {
		if err := window.Screenshot(el.Root(a), width, 800, filepath.Join(dir, fmt.Sprintf("routines-%d.png", width))); err != nil {
			t.Fatal(err)
		}
	}
	a.team.view = "tasks"
	if err := window.Screenshot(el.Root(a), 1100, 900, filepath.Join(dir, "team-tasks.png")); err != nil {
		t.Fatal(err)
	}
	a.team.form = true
	if err := window.Screenshot(el.Root(a), 1100, 900, filepath.Join(dir, "team-form.png")); err != nil {
		t.Fatal(err)
	}
	a.team.form = false
	a.team.view = "channel"
	for _, sec := range []string{"team-members", "team-policy"} {
		a.openSettingsSection(sec)
		if err := window.Screenshot(el.Root(a), 1200, 860, filepath.Join(dir, sec+".png")); err != nil {
			t.Fatal(err)
		}
	}
	a.closeSettings()
	applyPalette(true)
	defer applyPalette(false)
	a.team.view = "channel"
	if err := window.Screenshot(el.Root(a), 1100, 960, filepath.Join(dir, "team-channel-dark.png")); err != nil {
		t.Fatal(err)
	}
	a.openSettingsSection("team-members")
	if err := window.Screenshot(el.Root(a), 1200, 860, filepath.Join(dir, "team-members-dark.png")); err != nil {
		t.Fatal(err)
	}
	a.openSettingsSection("team-policy")
	if err := window.Screenshot(el.Root(a), 1200, 860, filepath.Join(dir, "team-policy-dark.png")); err != nil {
		t.Fatal(err)
	}
	a.closeSettings()
}

func teamTestApp(t *testing.T) *app {
	t.Helper()
	a := dagTestApp(t)
	a.team.snapshot.Connected = true
	a.team.snapshot.Members = []domain.Member{{ID: "lead", Name: "Lead", Enabled: true}}
	icon, err := png.Decode(bytes.NewReader(appIcon))
	if err != nil {
		t.Fatal(err)
	}
	a.logo = kit.Image(icon, "OneCatch").Size(22, 22).Rounded(5)
	return a
}

func TestTeamSidebarJobNavigationPreservesDrafts(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.ui.Preferences.Collapsed = false
	a.prompt = "工作台草稿"
	a.team.chatDraft = "频道草稿"
	a.team.snapshot.Jobs = []domain.Job{
		{ID: "a", Title: "检查测试", Status: "running", RunID: "ts_a", Enabled: true},
		{ID: "b", Title: "核对文档", Status: "completed", RunID: "ts_b", Enabled: true},
		{ID: "c", Title: "等待派发", Status: "queued", Enabled: true},
	}
	a.team.snapshot.Decisions = []domain.Decision{{ID: "d", Question: "是否继续？", Options: []string{"确认继续", "停止"}}}
	router, frame, click := alignmentRouter(el.Root(a), 1100, 900, 1)
	choose := func(label string) {
		t.Helper()
		node, ok := alignmentButton(router.AppendSemantics(nil), label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		click(node.Bounds)
		frame()
	}
	choose("排队")
	if _, ok := alignmentButton(router.AppendSemantics(nil), "等待派发"); ok {
		t.Fatal("queue did not collapse")
	}
	choose("排队")
	choose("检查测试")
	if a.team.view != "channel" || a.team.detail == nil || a.team.detail.taskID != "ts_a" || a.team.jobID != "a" || a.team.threads["ts_a"] == nil {
		t.Fatal("job did not open conversation directly")
	}
	a.team.threads["ts_a"].draft = "追问 A"
	choose("核对文档")
	if a.team.detail == nil || a.team.detail.taskID != "ts_b" || a.team.threads["ts_b"] == nil || a.team.threads["ts_b"].draft != "" {
		t.Fatal("follow-up leaked between runs")
	}
	choose("返回上一页")
	if a.team.detail != nil || a.team.view != "channel" {
		t.Fatal("return from sidebar task should go directly to the channel")
	}
	choose("是否继续？")
	if a.team.view != "pending" {
		t.Fatal("pending decision not opened")
	}
	if _, ok := alignmentButton(router.AppendSemantics(nil), "确认继续"); !ok {
		t.Fatal("decision action missing")
	}
	choose("返回主会话")
	if a.team.view != "channel" || a.prompt != "工作台草稿" || a.team.chatDraft != "频道草稿" || a.team.threads["ts_a"].draft != "追问 A" {
		t.Fatal("drafts changed across navigation")
	}
}

func TestTeamJobWithoutSessionGoesBackToFilteredList(t *testing.T) {
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.team.loading = true
	a.team.view, a.team.filter = "tasks", "active"
	job := domain.Job{ID: "queued", Title: "等待派发", Status: "queued", Enabled: true}
	a.team.snapshot.Jobs = []domain.Job{job}
	a.openTeamJob(job)
	if a.team.view != "job" || a.team.jobID != job.ID || a.team.detail != nil {
		t.Fatal("job without a conversation needs a stand-alone overview")
	}
	a.backFromTeamJob()
	if a.team.view != "tasks" || a.team.filter != "active" || a.team.detail != nil {
		t.Fatal("lost original list or filter on return")
	}
}

func TestTeamJobUsesHubActions(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.team.view = "tasks"
	a.team.snapshot.Jobs = []domain.Job{{ID: "T-0001", TaskID: "T-0001", Title: "检查", Status: "running", Enabled: true}}
	router, _, _ := alignmentRouter(el.Root(a), 480, 740, 1)
	for _, name := range []string{"编辑目标", "再运行一次", "停用", "移除目标"} {
		if _, ok := alignmentButton(router.AppendSemantics(nil), name); ok {
			t.Fatalf("legacy task action %s", name)
		}
	}
	for _, name := range []string{"查看对话", "取消任务"} {
		if _, ok := alignmentButton(router.AppendSemantics(nil), name); !ok {
			t.Fatalf("missing %s", name)
		}
	}
}

func TestTeamBucketsSeparateQueueAndRecent(t *testing.T) {
	now := time.Now()
	jobs := []domain.Job{{ID: "run", Status: "running"}, {ID: "judge", Status: "running", JudgeDecisionID: "d"}, {ID: "waiting", Status: "waiting"}, {ID: "offline", Status: "blocked"}, {ID: "proposal", Status: "proposed"}}
	for i := 0; i < 8; i++ {
		jobs = append(jobs, domain.Job{ID: fmt.Sprint(i), Status: "completed", CreatedAt: now.Add(time.Duration(i) * time.Hour)})
	}
	running, queued, recent := teamBuckets(jobs)
	if len(running) != 1 || running[0].ID != "run" || len(queued) != 2 || queued[0].ID != "waiting" || queued[1].ID != "offline" || teamStatus(queued[1]) != "等待设备" || len(recent) != 6 || recent[0].ID != "7" || recent[5].ID != "2" {
		t.Fatal("unexpected task grouping, visibility or ordering")
	}
}

func TestTeamModeSwitchKeepsGeometry(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Collapsed = false
	for _, width := range []float32{180, 210, 245} {
		a.ui.Preferences.SidebarWidth = width
		a.ui.Preferences.Mode = "workbench"
		router, frame, click := alignmentRouter(el.Root(a), 1100, 800, 1)
		left, ok := alignmentButton(router.AppendSemantics(nil), "工作台")
		right, ok2 := alignmentButton(router.AppendSemantics(nil), "自主团队")
		if !ok || !ok2 || left.Bounds.Dx() < 70 || right.Bounds.Dx() < 70 || left.Bounds.Max.X > right.Bounds.Min.X || right.Bounds.Max.X > int(width) {
			t.Fatalf("mode geometry %v: %v %v", width, left.Bounds, right.Bounds)
		}
		click(right.Bounds)
		frame()
		next, ok := alignmentButton(router.AppendSemantics(nil), "自主团队")
		if !ok || next.Bounds != right.Bounds {
			t.Fatalf("mode switch shifted at %v: %v -> %v", width, right.Bounds, next.Bounds)
		}
	}
}

// Simulate files left by an older installation. There is no executable
// queue in the fixture or in the desktop service.
func archivedConversation(t *testing.T, root string) (string, string) {
	t.Helper()
	id := "ts_archive"
	dir := filepath.Join(root, "team", "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(dir, id)
	original := `{"ID":"ts_archive","JobID":"job","Title":"Team","Status":"queued","Pending":[{"Instruction":"初始任务"},{"Instruction":"追加测试"}]}`
	if err := os.WriteFile(base+".json", []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	log := `{"Turn":1,"Owner":true,"Event":{"kind":"message","text":"Hello"}}
{"Turn":1,"Event":{"kind":"message","text":"Done"}}
`
	if err := os.WriteFile(base+".jsonl", []byte(log), 0600); err != nil {
		t.Fatal(err)
	}
	return id, original
}

func TestTeamFullConversationWithoutWorkbenchCache(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.team.view = "tasks"
	a.team.filter = "completed"
	a.taskID, a.prompt = "workbench", "工作台草稿"
	a.workflow.SetValue("parallel_review")
	transcript := a.transcript
	id, _ := archivedConversation(t, a.backend.service.DataRoot())
	updates := make(chan func(), 100)
	a.postUpdate = func(f func()) { updates <- f }
	a.openTeamTask(id)
	c := a.team.detail
	drain := func() {
		t.Helper()
		select {
		case f := <-updates:
			f()
		case <-time.After(5 * time.Second):
			t.Fatal("team conversation timed out")
		}
		if a.team.log.err != "" {
			t.Fatal(a.team.log.err)
		}
	}
	drain()
	if a.team.log.status != "archived" || c.runID != id {
		t.Fatal("old session is not read-only")
	}
	if a.team.log.status != "archived" || c.transcript == transcript || len(c.entries) < 2 {
		t.Fatalf("team run not isolated: %+v", a.team.log)
	}
	router, frame, click := alignmentRouter(el.Root(a), 1100, 900, 1)
	back, ok := alignmentButton(router.AppendSemantics(nil), "返回上一页")
	if !ok {
		t.Fatal("team navigation unavailable")
	}
	click(back.Bounds)
	frame()
	if !c.closed || a.team.detail != nil || a.team.view != "tasks" || a.team.filter != "completed" || a.taskID != "workbench" || a.prompt != "工作台草稿" || a.workflow.Value() != "parallel_review" || a.transcript != transcript {
		t.Fatal("team conversation changed workbench or failed to close")
	}
}

func loadTestRoutines(t *testing.T, a *app) {
	t.Helper()
	teamtest.Start(t, a.backend.service.DataRoot())
	var err error
	a.team.routineList, err = a.backend.service.TeamRoutines(a.ctx)
	if err != nil {
		t.Fatal(err)
	}
	a.team.routineLoading = true
}
func TestTeamRoutineControls(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	loadTestRoutines(t, a)
	a.ui.Preferences.Collapsed = false
	router, frame, click := alignmentRouter(el.Root(a), 1100, 900, 1)
	choose := func(label string) {
		t.Helper()
		node, ok := alignmentButton(router.AppendSemantics(nil), label)
		if !ok {
			t.Fatal("missing " + label)
		}
		click(node.Bounds)
		frame()
	}
	choose("例行任务")
	a.team.routineLoading = false
	frame()
	if a.team.view != "routine" || a.teamHeaderTitle() != "例行任务" || a.settingsPanel != nil {
		t.Fatal("routines must open directly in team mode")
	}
	if _, ok := alignmentButton(router.AppendSemantics(nil), "添加例行任务"); ok {
		t.Fatal("old routine editor visible")
	}
	if _, ok := findReviewNodeContaining(router.AppendSemantics(nil), "网页"); ok {
		t.Fatal("routine controls should stay in the native client")
	}
	c := a.team.routines["focus-check"]
	if c == nil || c.enabled.Value() || c.every.Value() != "weekly MON 09:30" || len(c.every.Entries()) != len(routineIntervals(""))+1 {
		t.Fatal("wrong default")
	}
	if len(routineIntervals("2h")) != len(routineIntervals("")) || len(routineIntervals("3h")) != len(routineIntervals("")) || len(routineIntervals("hourly")) != len(routineIntervals("")) {
		t.Fatal("duplicate interval")
	}
	choose("返回主会话")
	if a.team.view != "channel" || a.settingsPanel != nil {
		t.Fatal("did not return to team channel")
	}
}

func TestTeamCancelControlForActiveConversation(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.ui.Preferences.Collapsed = true
	j := domain.Job{ID: "team_1", TaskID: "ts_test", Title: "检查", Status: "running", Harness: "codex"}
	a.team.snapshot.Jobs = []domain.Job{j}
	a.team.jobID, a.team.view = j.ID, "job"
	router, _, _ := alignmentRouter(el.Root(a), 1000, 800, 1)
	if _, ok := alignmentButton(router.AppendSemantics(nil), "取消任务"); !ok {
		t.Fatal("missing job cancel control")
	}
	c := newConversation(a.ctx, a.backend)
	c.taskID, c.runID = j.TaskID, j.TaskID
	a.team.detail = c
	defer a.closeTeamTask()
	a.team.log = teamLog{jobID: j.ID, title: j.Title, status: "running", attempt: 1}
	router, frame, _ := alignmentRouter(el.Root(a), 1000, 800, 1)
	if _, ok := alignmentButton(router.AppendSemantics(nil), "取消任务"); !ok {
		t.Fatal("missing conversation cancel control")
	}
	a.team.log.status = "cancelling"
	frame()
	if _, ok := alignmentButton(router.AppendSemantics(nil), "取消任务"); ok {
		t.Fatal("cancel control remained active while stopping")
	}
}

func TestTeamPendingConversationControls(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode, a.team.view = "team", "job"
	a.runID, a.prompt = "workbench", "工作台草稿"
	id, original := archivedConversation(t, a.backend.service.DataRoot())
	updates := make(chan func(), 10)
	a.postUpdate = func(f func()) { updates <- f }
	a.openTeamTask(id)
	defer a.closeTeamTask()
	c := a.team.detail
	drain := func() {
		t.Helper()
		select {
		case f := <-updates:
			f()
		case <-time.After(3 * time.Second):
			t.Fatal("missing queued team update")
		}
		if c.errorText != "" || a.team.log.err != "" {
			t.Fatal(c.errorText, a.team.log.err)
		}
	}
	drain()
	a.team.threads[id].draft = "独立草稿"
	router, _, _ := alignmentRouter(el.Root(a), 1100, 900, 1)
	for _, name := range []string{"复制待发送消息", "编辑后续消息", "删除后续消息", "发送"} {
		if _, ok := alignmentButton(router.AppendSemantics(nil), name); ok {
			t.Fatalf("archived queue exposed %s", name)
		}
	}
	if err := a.backend.service.SubmitTeamMessage(a.ctx, id, "不可提交"); err == nil {
		t.Fatal("old task accepted a message")
	}
	session, err := os.ReadFile(filepath.Join(a.backend.service.DataRoot(), "team", "sessions", id+".json"))
	if err != nil || string(session) != original || a.team.threads[id].draft != "独立草稿" || a.runID != "workbench" || a.prompt != "工作台草稿" {
		t.Fatalf("archive changed pending turns or workbench draft %+v %v", session, err)
	}
}

func TestTeamComposerUsesTeamPermissions(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.team.view = "channel"
	router, _, _ := alignmentRouter(el.Root(a), 1100, 800, 1)
	for _, name := range []string{"工作区访问", "完全访问", "全局"} {
		if _, ok := alignmentButton(router.AppendSemantics(nil), name); ok {
			t.Fatalf("obsolete workbench control %s", name)
		}
	}
}

func TestArchivedTeamToolPromptIsReadOnly(t *testing.T) {
	a := teamTestApp(t)
	a.taskID, a.runID = "ts_test", "ts_test"
	a.team.activeStep = "ts_test-2"
	e := &entry{step: "ts_test-2", kind: agentrun.KindPermissionRequest, permission: &agentrun.PermissionRequest{ID: "request", ToolName: "shell"}}
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return a.requestMessage(cx, e) }))
	router, _, _ := alignmentRouter(root, 680, 420, 1)
	for _, label := range []string{"允许一次", "拒绝"} {
		if _, ok := findSkillControl(router.AppendSemantics(nil), label); ok {
			t.Fatalf("historical prompt exposes %s", label)
		}
	}
}

func TestTeamGlobalChatPickerIndependentOfGoal(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.ui.Preferences.Collapsed = true
	a.workspaces = []workspaces.Workspace{
		{ID: "a", Name: "Alpha"}, {ID: "b", Name: "Beta"},
		{ID: "secret", Name: "Hidden", Hidden: true}, {ID: "remote", Name: "Remote", RemoteFS: &workspaces.RemoteFS{}},
	}
	a.syncTeamPickers()
	router, frame, click := alignmentRouter(el.Root(a), 480, 800, 1)
	choose := func(label string) {
		t.Helper()
		btn, ok := alignmentButton(router.AppendSemantics(nil), label)
		if !ok || btn.Bounds.Min.X < 0 || btn.Bounds.Max.X > 480 {
			t.Fatalf("missing or clipped %q: %v", label, btn.Bounds)
		}
		click(btn.Bounds)
		frame()
	}
	for _, label := range []string{"全局", "Alpha", "Beta", "Hidden", "Remote"} {
		if _, ok := alignmentButton(router.AppendSemantics(nil), label); ok {
			t.Fatalf("workbench selector on Team Hub composer %s", label)
		}
	}
	choose("团队操作")
	if _, ok := alignmentButton(router.AppendSemantics(nil), "巡检全部本地项目"); ok {
		t.Fatal("old scheduler action visible")
	}
	choose("新建目标")
	if len(a.team.workspace.Entries()) != 3 {
		t.Fatal("goal must offer only local projects and the team")
	}
	a.team.workspace.SetValue("b")
	a.syncTeamPickers()
	if a.team.workspace.Value() != "b" {
		t.Fatal("goal changed main chat")
	}
}

func TestTeamLegacyDelegateSender(t *testing.T) {
	applyPalette(true)
	defer applyPalette(false)
	a := teamTestApp(t)
	a.team.view = "channel"
	job := domain.Job{ID: "child", TaskID: "ts_child", Source: "delegate", Title: "检查变更"}
	a.team.snapshot = domain.State{Members: domain.DefaultMembers(), Jobs: []domain.Job{job}}
	item := domain.FeedItem{ID: "old", Kind: "result", JobID: job.ID, TaskID: job.TaskID, From: "团队", Text: "已完成检查"}
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return a.teamFeedRow(cx, item) }))
	router, frame, _ := alignmentRouter(root, 760, 360, 1)
	for _, want := range []string{domain.UnassignedMember, "工程师"} {
		frame()
		if _, ok := findReviewNode(router.AppendSemantics(nil), want); !ok || a.teamJobMember(a.team.snapshot.Jobs[0]) != want {
			t.Fatalf("expected consistent result and sidebar sender %q", want)
		}
		a.team.snapshot.Jobs[0].MemberID = "engineer"
	}
}

func TestTeamChannelTargetsOriginalTask(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.team.loading = true
	a.team.view = "channel"
	a.team.chatDraft = "保留已有补充"
	a.team.snapshot.Jobs = []domain.Job{{ID: "j1", Title: "检查登录", TaskID: "ts_a", Enabled: true, Status: "completed"}}
	a.team.snapshot.Feed = []domain.FeedItem{{ID: "done", JobID: "j1", Kind: "result", TaskID: "ts_a", Text: "检查完毕", At: time.Now()}}
	router, frame, click := alignmentRouter(el.Root(a), 920, 720, 1)
	for _, label := range []string{"在此追加", "取消追加"} {
		b, ok := alignmentButton(router.AppendSemantics(nil), label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		click(b.Bounds)
		frame()
		if (a.team.chatReplyTo == "ts_a") != (label == "在此追加") || a.team.chatDraft != "保留已有补充" {
			t.Fatalf("draft or target changed: %q %q", a.team.chatReplyTo, a.team.chatDraft)
		}
	}
	a.team.snapshot.Jobs[0].TaskID = "ts_b"
	frame()
	if _, ok := alignmentButton(router.AppendSemantics(nil), "在此追加"); ok {
		t.Fatal("reply offered for stale target")
	}
}

func TestHubMainChannelShowsDecision(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.ui.Preferences.Collapsed = false
	a.team.view = "channel"
	a.team.pendingExpanded = true
	a.team.snapshot = domain.State{Version: 1, Engine: "hub", Connected: true,
		Assistant: []string{"agy", "pi"},
		Decisions: []domain.Decision{{ID: "hub-D-0001", Kind: "hub", Question: "自主团队 · D-0001 · 是否继续？", Options: []string{"A", "B"}}},
		Feed:      []domain.FeedItem{{ID: "hub/q", Kind: "decision", DecisionID: "hub-D-0001", At: time.Now()}},
	}
	router, _, _ := alignmentRouter(el.Root(a), 1100, 850, 1)
	nodes := router.AppendSemantics(nil)
	for _, label := range []string{"A", "服务设置", "团队操作", "个人助手 · AGY"} {
		if _, ok := alignmentButton(nodes, label); !ok {
			t.Fatalf("missing %s", label)
		}
	}
	for _, label := range []string{"进入团队服务", "# 团队服务", "归档主题"} {
		if _, ok := alignmentButton(nodes, label); ok {
			t.Fatalf("stale action %s", label)
		}
	}
	if _, ok := findReviewNodeContaining(nodes, "网页"); ok {
		t.Fatal("unexpected browser action in toolbar")
	}
}

func TestHubServiceSettingsStayNative(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.team.snapshot.Connected = true
	router, _, _ := alignmentRouter(el.Root(el.ViewFunc(a.teamServiceSettings)), 680, 500, 1)
	nodes := router.AppendSemantics(nil)
	if _, ok := alignmentButton(nodes, "团队管理"); !ok {
		t.Fatal("missing native settings")
	}
	for _, label := range []string{"网页", "令牌"} {
		if _, ok := findReviewNodeContaining(nodes, label); ok {
			t.Fatal("unexpected service settings action", label)
		}
	}
}

func TestHubFirstLaunch(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.team.view = "channel"
	a.team.snapshot = domain.State{Version: 1, Engine: "hub"}
	router, _, _ := alignmentRouter(el.Root(a), 1100, 850, 1)
	if _, ok := alignmentButton(router.AppendSemantics(nil), "安装并启动团队服务"); !ok {
		t.Fatal("no setup action")
	}
}

func TestHubDesktopConsoleAndTaskControls(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.ui.Preferences.Collapsed = false
	a.team.snapshot.Engine = "hub"
	a.team.chatDraft = "保留原草稿"
	a.selectTeamPage("console")
	if dir := os.Getenv("ONECATCH_KEEL_PREVIEWS"); dir != "" {
		if err := window.Screenshot(el.Root(a), 1090, 780, filepath.Join(dir, "console-desktop.png")); err != nil {
			t.Fatal(err)
		}
	}
	w := windowtest.New(t, window.Options{Width: 1090, Height: 780, Content: el.Root(a)})
	w.Want("团队主机")
	w.Want("个人助手与成员")
	w.Click("返回主会话")
	if a.team.view != "channel" || a.team.chatDraft != "保留原草稿" {
		t.Fatal("lost main conversation")
	}
	j := domain.Job{ID: "T-0001", TaskID: "T-0001", Title: "排查构建", Runs: 2, Status: "running", Activity: &domain.Activity{Step: "检查构建脚本", Steps: 4, Plan: []domain.PlanItem{{State: "active", Text: "核对运行环境"}}}, Steps: []domain.TaskStep{{Time: "11:42", Text: "开始执行"}}}
	a.team.snapshot.Jobs = []domain.Job{j}
	c := newConversation(a.ctx, a.backend)
	c.taskID, c.runID = j.ID, j.ID
	a.team.detail = c
	defer a.closeTeamTask()
	a.team.log = teamLog{jobID: j.ID, title: j.Title, status: j.Status, attempt: j.Runs}
	w.Render()
	w.Want("检查构建脚本")
	w.Click("计划和步骤")
	w.Want("核对运行环境")
	w.Want("开始执行")
	w.Click("标记完成")
	w.Want("将 T-0001 标记完成")
	if a.team.busy {
		t.Fatal("mutation before confirmation")
	}
}
