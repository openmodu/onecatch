package keeldesktop

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/window"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/domain/workspaces"
	desktopservice "github.com/openmodu/onecatch/internal/service/desktop"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"os/exec"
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
		for _, name := range []string{"新建目标", "暂停调度"} {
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
		Audit: []domain.Audit{
			{At: time.Now(), Kind: "task.dispatched", Ref: "job_1", Text: "发布前并发回归检查"},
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
	if _, ok := findReviewNode(router.AppendSemantics(nil), "同时临时解锁本次硬门控（合并/推送/发布）"); !ok {
		t.Fatal("gate override toggle missing on decision card")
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
	activityBtn, ok := alignmentButton(router.AppendSemantics(nil), "周报与审计")
	if !ok {
		t.Fatal("activity sidebar item missing")
	}
	click(activityBtn.Bounds)
	frame()
	if a.team.view != "activity" || a.teamHeaderTitle() != "周报与审计" || a.settingsPanel != nil {
		t.Fatalf("activity view should open directly in team mode: view=%q title=%q settings=%v", a.team.view, a.teamHeaderTitle(), a.settingsPanel)
	}
	if _, ok := findReviewNode(router.AppendSemantics(nil), "发布前并发回归检查"); !ok {
		t.Fatal("audit log entry missing from team activity page")
	}

	memory, ok := alignmentButton(router.AppendSemantics(nil), "记忆")
	if !ok {
		t.Fatal("missing team memory sidebar item")
	}
	click(memory.Bounds)
	frame()
	if a.team.view != "memory" || a.settingsPanel != nil {
		t.Fatal("memory should open directly in the team workspace")
	}
	for _, action := range []string{"添加记忆", "同步偏好到 AGENTS.md / CLAUDE.md"} {
		if _, ok := alignmentButton(router.AppendSemantics(nil), action); !ok {
			t.Fatalf("missing memory action %q", action)
		}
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
	if teamMemberValue(a.team.member.Value()) != "" {
		t.Fatal("default member submitted as member ID")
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
	a.team.livePerms = []desktopservice.TeamLivePermission{{
		RunID:     "run1",
		TaskID:    "task1",
		JobID:     "daily",
		JobTitle:  "快速检查 Git 状态与构建隐患",
		RequestID: "perm1",
		ToolName:  "bash",
		Title:     `/usr/bin/bash -lc "go test ./internal/usecase/team/..."`,
		Detail:    "沙箱阻止了 Go 构建缓存目录访问，需要在沙箱外执行只读测试命令。",
	}}
	a.team.snapshot = domain.State{
		Version: 1,
		Members: domain.DefaultMembers(),
		Channels: []domain.Channel{
			{Slug: "release-quality", Name: "发布质量", Goal: "保障每次发版前的测试与并发安全"},
		},
		Memories: []domain.Memory{
			{ID: "memory", Category: domain.MemoryPrinciples, Text: "先复现错误，再用针对性测试验证修复。", Approved: true},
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
	a.team.livePerms = nil
	a.team.snapshot.Decisions = nil
	a.team.snapshot.Jobs[0].RunID = "run1"
	a.team.snapshot.Jobs[0].MemberID = "engineer"
	a.team.snapshot.Jobs[0].LastActivityAt = time.Now().Add(-5 * time.Minute)
	a.team.snapshot.Jobs = append(a.team.snapshot.Jobs, domain.Job{ID: "queue", Title: "复核合并请求", Status: "queued", Enabled: true})
	a.team.jobID = "daily"
	for _, view := range []string{"channel", "job", "memory", "activity"} {
		a.team.view = view
		if err := window.Screenshot(el.Root(a), 1000, 695, filepath.Join(dir, "desktop-"+view+".png")); err != nil {
			t.Fatal(err)
		}
	}
	a.team.snapshot.Jobs = append(a.team.snapshot.Jobs, domain.Job{ID: "monday", Title: "每周项目巡检", Prompt: "检查近期变更、测试状态和待处理风险，给出有证据的简报。", MemberID: "reviewer", WorkspaceID: "OneCatch", Calendar: domain.MondayMorning, IntervalMinutes: 10080, Enabled: true, Status: "scheduled", NextRun: (domain.Job{Calendar: domain.MondayMorning}).NextScheduledTime(time.Now())}, domain.Job{ID: "triage", Title: "整理待办", Prompt: "归纳本周待处理事项。", MemberID: "lead", WorkspaceID: "OneCatch", IntervalMinutes: 120, Status: "completed"})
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

func TestTeamJobManagementDisclosure(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.team.view = "tasks"
	a.team.snapshot.Jobs = []domain.Job{{ID: "daily", Title: "每日检查", Status: "completed", Enabled: true, IntervalMinutes: 1440, TaskID: "ts_a"}}
	router, frame, click := alignmentRouter(el.Root(a), 480, 740, 1)
	check := func(expanded bool) {
		t.Helper()
		for _, name := range []string{"编辑目标", "再运行一次", "停用", "移除目标"} {
			if _, ok := alignmentButton(router.AppendSemantics(nil), name); ok != expanded {
				t.Fatalf("%s visible=%v with expanded=%v", name, ok, expanded)
			}
		}
	}
	check(false)
	for _, name := range []string{"更多", "收起"} {
		if _, ok := alignmentButton(router.AppendSemantics(nil), "查看对话"); !ok {
			t.Fatal("missing primary conversation action")
		}
		toggle, ok := alignmentButton(router.AppendSemantics(nil), name)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		click(toggle.Bounds)
		frame()
		check(name == "更多")
	}
}

func TestTeamBucketsSeparateQueueAndRecent(t *testing.T) {
	now := time.Now()
	jobs := []domain.Job{{ID: "run", Status: "running"}, {ID: "judge", Status: "running", JudgeDecisionID: "d"}, {ID: "waiting", Status: "waiting"}, {ID: "proposal", Status: "proposed"}}
	for i := 0; i < 8; i++ {
		jobs = append(jobs, domain.Job{ID: fmt.Sprint(i), Status: "completed", CreatedAt: now.Add(time.Duration(i) * time.Hour)})
	}
	running, queued, recent := teamBuckets(jobs)
	if len(running) != 1 || running[0].ID != "run" || len(queued) != 1 || queued[0].ID != "waiting" || len(recent) != 6 || recent[0].ID != "7" || recent[5].ID != "2" {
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

func TestTeamFullConversationWithoutWorkbenchCache(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.team.view = "tasks"
	a.team.filter = "completed"
	a.taskID, a.prompt = "workbench", "工作台草稿"
	a.workflow.SetValue("parallel_review")
	transcript := a.transcript
	service := a.backend.service
	w, err := service.AddWorkspace(a.ctx, desktopservice.AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	queue := teamrun.New(a.ctx, service.DataRoot(), testEngine{}, nil)
	defer queue.Close()
	id, err := queue.Prepare(domain.Job{ID: "job", WorkspaceID: w.ID, Title: "Team", Prompt: "Say hello", WorkflowID: "single_agent", Harness: "codex", Sandbox: "read-only"}, w.Path, false)
	if err != nil {
		t.Fatal(err)
	}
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
	if a.team.log.status != "ready" || c.runID != id {
		t.Fatal("team session not available before dispatch")
	}
	if err = queue.Enqueue(a.ctx, id, "", false); err != nil {
		t.Fatal(err)
	}
	queue.Close()
	a.pollTeamConversation()
	drain()
	if a.team.log.status != "completed" || c.transcript == transcript || len(c.entries) < 2 {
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
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("requires Bun")
	}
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
	a.workspaces = []workspaces.Workspace{{ID: "app", Name: "App", Path: t.TempDir()}, {ID: "hidden", Hidden: true, Path: t.TempDir()}, {ID: "remote", Path: "/home", RemoteFS: &workspaces.RemoteFS{}}}
	a.team.workspace.SetEntries(kit.SelectOption{Value: "app", Label: "App"})
	a.team.workspace.SetValue("app")
	choose("添加例行任务")
	if a.team.routineDraft == nil || a.team.routineDraft.every() != domain.DailyMorning {
		t.Fatal("missing routine form")
	}
	d := a.team.routineDraft
	if d.project.Value() != domain.RoutineWorkspace || len(d.project.Entries()) != 2 {
		t.Fatal("must default to team, list local projects only")
	}
	d.project.SetValue("app")
	frame()
	if d.project.Value() != "app" {
		t.Fatal("lost project selection")
	}
	d.clock = "17:30"
	d.period.SetValue("weekly FRI")
	if d.every() != "weekly FRI 17:30" {
		t.Fatal(d.every())
	}
	d.period.SetValue("15m")
	if d.usesClock() || d.every() != "15m" {
		t.Fatal(d.every())
	}
	frame()
	choose("取消")
	if a.team.routineDraft != nil {
		t.Fatal("cancel did not discard draft")
	}
	c := a.team.routines["focus-check"]
	if c == nil || c.enabled.Value() || c.every.Value() != "weekly MON 09:30" || len(c.every.Entries()) != 7 {
		t.Fatal("wrong default")
	}
	if len(routineIntervals("2h")) != 6 {
		t.Fatal("duplicate interval")
	}
	choose("返回主会话")
	if a.team.view != "channel" || a.settingsPanel != nil {
		t.Fatal("did not return to team channel")
	}
}

func TestRoutineRefreshAfterConfiguration(t *testing.T) {
	j := domain.Job{ID: "coach", Source: domain.WorkflowCoachSource, WorkspaceID: domain.RoutineWorkspace, Status: "running"}
	before := []domain.Job{j}
	j.Status = "completed"
	after := []domain.Job{j}
	if !routineConfigFinished(before, after) || routineConfigFinished(after, after) {
		t.Fatal("expected exactly one refresh")
	}
	j.Source = "routine:daily-report"
	if routineConfigFinished(nil, []domain.Job{j}) {
		t.Fatal("unrelated routine triggered reload")
	}
}

func TestRoutineHarnessModelSelection(t *testing.T) {
	a := teamTestApp(t)
	a.runtimes = []desktopservice.RuntimeInfo{{ID: "codex", Name: "Codex", Enabled: true, Available: true}, {ID: "dsh", Name: "DSH", Enabled: true, Available: true}}
	a.team.snapshot.Members = []domain.Member{{ID: "lead", Enabled: true, Harness: "codex"}}
	a.openRoutineDraft()
	d := a.team.routineDraft
	if input := d.input(); input.Harness != "codex" || input.Model != "" || input.WorkspaceID != "" {
		t.Fatalf("defaults: %+v", input)
	}
	d.setModels(agentrun.HarnessConfiguration{Models: []agentrun.HarnessModel{{Model: "first"}}}, "", nil)
	d.model.SetValue("first")
	if d.input().Model != "first" {
		t.Fatal("selected model missing")
	}
	old := d.model
	d.harness.SetValue("dsh")
	a.loadRoutineModels(d)
	if d.model == old || d.input().Model != "" || len(d.model.Entries()) != 1 {
		t.Fatal("stale model after switching")
	}
	const model = `["provider","model"]`
	d.setModels(agentrun.HarnessConfiguration{Models: []agentrun.HarnessModel{{Model: model, DisplayName: "Model"}}}, model, nil)
	d.model.SetValue(model)
	if input := d.input(); input.Model != model || input.Harness != "dsh" {
		t.Fatalf("wrong harness/model pair: %+v", input)
	}
	d.model.SetValue(routineDefaultModel)
	if d.input().Model != "" {
		t.Fatal("sent a UI sentinel to the runtime")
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
	q := teamrun.New(a.ctx, a.backend.service.DataRoot(), nil, func(int) int { return 0 })
	defer q.Close()
	id, err := q.Prepare(domain.Job{ID: "job", WorkspaceID: "project", Title: "Team", Prompt: "初始任务", WorkflowID: "single_agent", Harness: "codex", Sandbox: "read-only"}, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Enqueue(a.ctx, id, "", false); err != nil {
		t.Fatal(err)
	}
	if err := q.EnqueueWithAttachments(a.ctx, id, "追加测试", nil, false); err != nil {
		t.Fatal(err)
	}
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
	router, frame, click := alignmentRouter(el.Root(a), 1100, 900, 1)
	press := func(label string) {
		t.Helper()
		frame()
		button, ok := alignmentButton(router.AppendSemantics(nil), label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		click(button.Bounds)
		frame()
	}
	press("复制待发送消息")
	if _, data, ok := router.WriteClipboard(); !ok || string(data) != "追加测试" {
		t.Fatalf("unexpected clipboard %q", data)
	}
	press("编辑后续消息")
	if c.instructionEdit.Content != "追加测试" {
		t.Fatal("wrong editor")
	}
	c.instructionEdit.Content = "更新后的指令"
	press("保存修改")
	drain()
	drain()
	if got := c.team.pending.items; len(got) != 1 || got[0].Content != "更新后的指令" {
		t.Fatalf("pending update = %+v", got)
	}
	press("删除后续消息")
	drain()
	drain()
	s, err := q.Read(id)
	if err != nil || len(s.Pending) != 1 || s.Pending[0].Instruction != "初始任务" || len(c.team.pending.items) != 0 || a.team.threads[id].draft != "独立草稿" || a.runID != "workbench" || a.prompt != "工作台草稿" {
		t.Fatalf("wrong recall state: %+v %v", s, err)
	}
}

func TestTeamComposerFullAccess(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.team.view = "channel"
	router, frame, click := alignmentRouter(el.Root(a), 1100, 800, 1)
	for _, name := range []string{"工作区访问", "完全访问"} {
		node, ok := alignmentButton(router.AppendSemantics(nil), name)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		click(node.Bounds)
		frame()
	}
	a.team.access.SetValue("read-only") // Editing a goal must not change chat permissions.
	if got := a.team.chatSandbox; got != "full" {
		t.Fatalf("got %q", got)
	}
}

func TestTeamInlineToolApproval(t *testing.T) {
	a := teamTestApp(t)
	a.taskID, a.runID = "ts_test", "ts_test"
	a.team.activeStep = "ts_test-2"
	e := &entry{step: "ts_test-2", kind: agentrun.KindPermissionRequest, permission: &agentrun.PermissionRequest{ID: "request", ToolName: "shell"}}
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return a.requestMessage(cx, e) }))
	router, frame, _ := alignmentRouter(root, 680, 420, 1)
	for _, label := range []string{"允许一次", "拒绝"} {
		if _, ok := findSkillControl(router.AppendSemantics(nil), label); !ok {
			t.Fatalf("missing %s", label)
		}
	}
	e.step = "ts_test-1"
	frame()
	if _, ok := findSkillControl(router.AppendSemantics(nil), "允许一次"); ok {
		t.Fatal("stale permission is actionable")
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
	choose("全局")
	for _, label := range []string{"Hidden", "Remote"} {
		if _, ok := alignmentButton(router.AppendSemantics(nil), label); ok {
			t.Fatalf("ineligible project %s", label)
		}
	}
	choose("Beta")
	a.syncTeamPickers()
	if a.team.chatWorkspaceID != "b" || a.team.workspace.Value() != "a" {
		t.Fatal("chat and goal pickers must be independent")
	}
	choose("Beta")
	choose("全局 · 跨项目管理")
	a.team.workspace.SetValue("b")
	a.syncTeamPickers()
	if a.team.chatWorkspaceID != "" || a.team.workspace.Value() != "b" {
		t.Fatal("goal edit or sync overrode global chat")
	}
	choose("团队操作")
	if _, ok := alignmentButton(router.AppendSemantics(nil), "巡检全部本地项目"); !ok {
		t.Fatal("global inspection action missing")
	}
}

func TestTeamDeliverySettingsAreProjectScoped(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.workspaces = []workspaces.Workspace{{ID: "a", Name: "Alpha"}, {ID: "b", Name: "Beta"}}
	a.team.snapshot.DeliveryPolicies = map[string]domain.DeliveryPolicy{"a": {AutoPR: true}, "b": {Proactive: true}}
	a.team.chatWorkspaceID = "b"
	a.team.snapshot.DeliveryDefaults = domain.DeliveryPolicy{Proactive: true, AutoPR: true}
	router, frame, _ := alignmentRouter(el.Root(el.ViewFunc(a.teamDeliverySettings)), 620, 600, 1)
	m := &a.team.manage
	if m.deliveryProject.Value() != deliveryScopeGlobal || !m.proactiveSw.Value() || !m.autoPRSw.Value() {
		t.Fatal("expected global defaults regardless of the active chat project")
	}
	m.deliveryProject.SetValue("b")
	frame()
	if _, ok := alignmentButton(router.AppendSemantics(nil), "恢复跟随全局"); !ok || !m.proactiveSw.Value() || m.autoPRSw.Value() {
		t.Fatal("expected project exception and reset action")
	}
	delete(a.team.snapshot.DeliveryPolicies, "b")
	frame()
	if _, ok := alignmentButton(router.AppendSemantics(nil), "恢复跟随全局"); ok || !m.autoPRSw.Value() {
		t.Fatal("project did not resume following global settings")
	}
	m.deliveryProject.SetValue("a")
	frame()
	if m.proactiveSw.Value() || !m.autoPRSw.Value() || a.team.chatWorkspaceID != "b" {
		t.Fatal("mixed delivery settings or changed chat target")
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
