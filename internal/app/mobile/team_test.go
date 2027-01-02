package mobile

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/teamlog"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func teamTestClient(t *testing.T) *client {
	t.Helper()
	now := time.Now()
	a := &client{
		page:      inbox,
		prefsPath: filepath.Join(t.TempDir(), mobilePrefsFilename),
		device:    worker.Info{ID: "mac", Name: "MacBook Pro", BaseURL: "https://192.168.1.10:9232"},
		devices:   []worker.Info{{ID: "mac", Name: "MacBook Pro", BaseURL: "https://192.168.1.10:9232"}},
		host: mobile.HostSnapshot{
			TeamSupported: true,
			Projects:      []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}},
			Runtimes:      map[string]bool{"codex": true},
			Runs: []mobile.RunView{
				{ID: "r1", ConversationID: "c1", WorkspaceID: "p1", Title: "工作台会话 A", Status: "succeeded", Runtime: "codex", UpdatedAt: now},
			},
		},
		team: mobileTeamState{
			view:   "channel",
			loaded: true,
			snapshot: worker.TeamSnapshot{
				PendingCount: 1,
				State: domain.State{
					Version: 5, Engine: "hub", Connected: true,
					Members: []domain.Member{
						{ID: "lead", Name: "协调员", Enabled: true, Harness: "codex"},
						{ID: "engineer", Name: "工程师", Enabled: true, Harness: "codex"},
						{ID: "reviewer", Name: "审查员", Enabled: true, Harness: "claude"},
					},
					Channels: []domain.Channel{{
						Slug: "mobile-team",
						Name: "移动端自主团队",
						Goal: "打通移动端自主团队交互",
					}},
					Jobs: []domain.Job{
						{ID: "j1", TaskID: "ts_1", WorkspaceID: "p1", Title: "修复构建脚本", Prompt: "检查并修复 CI 构建失败", Status: "running", Harness: "codex", Summary: "已定位到环境变量缺失", LastActivityAt: now},
					},
					Decisions: []domain.Decision{{
						ID: "d1", Kind: "hub",
						JobID:          "j1",
						Question:       "是否立即发布移动端预览包？",
						Options:        []string{"立即发布", "等明天再发"},
						Recommendation: "立即发布",
						CreatedAt:      now,
					}},
					Feed: []domain.FeedItem{
						{ID: "f1", Kind: "owner", From: "我", Text: "检查一下今天移动端构建状态", Channels: []string{"mobile-team"}, At: now.Add(-2 * time.Minute)},
						{ID: "f2", Kind: "brain", From: "协调员", Text: "已派工程师排查，结果如下。", Brief: &domain.BriefTag{Tag: "flag", Reason: "milestone", Why: "关键里程碑", Agent: "lead"}, Channels: []string{"mobile-team"}, JobID: "j1", At: now.Add(-time.Minute)},
					},
				},
			},
		},
	}
	return a
}

func TestPhoneBottomTabsAndTeamViews(t *testing.T) {
	a := teamTestClient(t)
	a.draft = "工作台草稿保留"
	w := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})

	// The workbench opens with the device switcher above the list and navigation below it.
	w.Want("工作台")
	w.Want("自主团队")
	w.Want("工作台会话 A")
	w.Want("切换电脑")

	// Verify switcher fits cleanly on narrow 320dp phones too.
	w.Resize(320, 740)
	wb, tm := w.Find("工作台"), w.Find("自主团队")
	if wb.X+wb.Width > tm.X {
		t.Fatalf("mode switcher segments overlap at 320dp: wb=%+v tm=%+v", wb, tm)
	}
	w.Resize(390, 820)

	// Switch to Autonomous Team: completely new UI, workbench list hidden.
	w.Click("自主团队")
	if !a.inTeamMode() {
		t.Fatal("expected team mode after tapping 自主团队")
	}
	if a.prefs.Mode != "team" {
		t.Fatalf("expected persisted mode=team, got %q", a.prefs.Mode)
	}
	w.WantNot("工作台会话 A")
	w.Want("主会话")
	w.Want("待决定")
	w.Want("简报")
	w.Want("动态")
	w.Want("去处理待决定")

	// Type a team chat draft, then switch back to Workbench and verify draft isolation.
	w.Click("团队指令")
	w.Type("帮我巡检一下 PR")
	w.Resize(390, 440)
	w.WantNot("工作台")
	w.Resize(390, 820)
	w.Click("工作台")
	if a.inTeamMode() {
		t.Fatal("expected workbench mode after tapping 工作台")
	}
	w.Want("工作台会话 A")
	if a.draft != "工作台草稿保留" || a.team.chatDraft != "帮我巡检一下 PR" {
		t.Fatalf("drafts not isolated: workbench=%q team=%q", a.draft, a.team.chatDraft)
	}

	// Switch back to Team and walk through Pending -> Briefing -> Activity -> Job detail.
	w.Click("自主团队")
	w.Click("待决定")
	w.WantNot("允许一次")
	w.Want("是否立即发布移动端预览包？")

	w.WantNot("同时临时解锁本次硬门控")
	w.Want("› 立即发布")
	w.Click("简报")
	w.Want("有帮助")
	w.Want("不重要")

	w.Click("动态")
	w.Want("# 移动端自主团队")
	w.Want("修复构建脚本")
	w.Click("修复构建脚本")
	// Job with an existing session opens the full conversation in one tap.
	if a.team.view != "session" {
		t.Fatalf("expected direct session view, got %q", a.team.view)
	}
	w.Want("任务追加指令")
	// Tapping the session header title opens session details; ellipsis opens actions.
	w.Click("会话详情")
	w.Want("执行成员")
	w.Click("关闭")
	w.Click("会话操作")
	w.Click("查看任务概览")
	w.Want("查看执行日志")
	w.Click("返回")
	w.Want("幕僚长巡检")
}

func TestTabletTeamSwitchWithColdSymbols(t *testing.T) {
	a := teamTestClient(t)
	a.page, a.run, a.draft = conversation, a.host.Runs[0], "保留草稿"
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	// The first render of a team topic loads the native number symbol on iOS.
	// A warm cache from another test would skip that path.
	previous := symbols
	symbols = make(map[symbolKey]*kit.ImageView)
	t.Cleanup(func() { symbols = previous })
	w := windowtest.New(t, window.Options{Width: 744, Height: 1133, Content: &mobileRoot{a, el.Root(a)}})
	w.Click("展开会话列表")
	w.Click("自主团队")
	w.Want("# 移动端自主团队")
	w.Click("关闭会话列表")
	w.Want("团队指令")
	w.Resize(1133, 744)
	w.Click("展开会话列表")
	w.Click("工作台")
	w.Click("关闭会话列表")
	w.Want("追加指令")
	if a.draft != "保留草稿" || a.run.ID != "r1" {
		t.Fatal("switching back lost the conversation or draft")
	}
}

func TestTabletModeSwitcherAndTeamSplitView(t *testing.T) {
	a := teamTestClient(t)
	w := windowtest.New(t, window.Options{Width: 1200, Height: 800, Content: el.Root(a)})

	w.Click("展开会话列表")
	w.Want("工作台")
	w.Want("自主团队")
	w.Want("工作台会话 A")

	// Switch to Team: sidebar transforms into Team navigation, detail shows Team Main Channel.
	w.Click("自主团队")
	w.WantNot("工作台会话 A")
	w.Want("主会话")
	w.Want("待你决定")
	w.Want("简报")
	w.Want("# 移动端自主团队")
	w.Want("修复构建脚本")
	w.Click("关闭会话列表")
	w.Want("团队指令")

	w.Click("展开会话列表")
	w.Click("待你决定")
	w.WantNot("允许一次")
	w.Want("是否立即发布移动端预览包？")

	// Portrait iPad (744dp) uses overlay drawer for Team sidebar too, and
	// switching between Workbench and Team keeps the drawer open for browsing.
	w.Resize(744, 900)
	w.Click("展开会话列表")
	w.Want("任务与频道")
	w.Click("工作台")
	if !a.overlayDrawerOpen || a.inTeamMode() {
		t.Fatalf("expected drawer to remain open after switching to workbench: open=%v team=%v", a.overlayDrawerOpen, a.inTeamMode())
	}
	w.Want("工作台会话 A")
	w.Click("自主团队")
	if !a.overlayDrawerOpen || !a.inTeamMode() {
		t.Fatalf("expected drawer to remain open after switching to team: open=%v team=%v", a.overlayDrawerOpen, a.inTeamMode())
	}
	w.Want("任务与频道")
	w.Click("关闭会话列表")

	// Unsupported host shows graceful fallback card.
	a.team.unsupported = true
	w.Resize(1200, 800)
	w.Want("电脑端暂未开启自主团队接口")
	w.Click("回到工作台")
	if a.inTeamMode() {
		t.Fatal("expected 回到工作台 to return to workbench mode")
	}
	w.Click("展开会话列表")
	w.Want("工作台会话 A")
}

func TestMobileTeamSessionLogUsesNativeConversationRendering(t *testing.T) {
	now := time.Now()
	a := teamTestClient(t)
	a.mode = "team"
	a.team.view = "session"
	a.team.session = teamSessionState{
		taskID:   "ts_1",
		jobID:    "j1",
		jobTitle: "核查 keel GitHub Releases 与 Tags",
		session: teamlog.Session{
			ID:          "ts_1",
			JobID:       "j1",
			Title:       "核查 keel GitHub Releases 与 Tags",
			WorkspaceID: "p1",
			Branch:      "feat/team-align",
			Harness:     "codex",
			Model:       "gpt-5.4",
			Sandbox:     "workspace-write",
			Policy:      "team_worker",
			Attempt:     2,
			Status:      "running",
			Usage:       agentrun.Usage{InputTokens: 4200, CachedInputTokens: 3150, OutputTokens: 600},
		},
		records: []teamlog.Record{
			{Turn: 1, Owner: true, Event: agentrun.Event{Kind: agentrun.KindMessage, Text: "只读核查 keel 仓库的 GitHub Releases 和远端 Git Tags。", At: now}},
			{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindStarted, Text: "c7209a51-bbd7-45d9-841e-79e07f620702", At: now.Add(time.Second)}},
			{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindMessage, StreamID: "m1", Phase: agentrun.StreamEnd, Text: "我会通过 GitHub API 和 git 只读核查 keel 仓库的 Releases 与 Tags。", At: now.Add(2 * time.Second)}},
			{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "t1", Text: `Tool {"command":"git remote -v; gh auth status 2>&1 | head -20","description":"Inspect repo remotes and gh auth"}`, At: now.Add(3 * time.Second)}},
			{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "t1", Phase: agentrun.StreamEnd, Text: "origin git@github.com:dyike/keel.git (fetch)\ngithub.com Logged in", At: now.Add(4 * time.Second)}},
		},
	}
	a.syncTeamSessionMessages(false)

	w := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
	w.Want("会话详情")
	w.Want("只读核查 keel 仓库的 GitHub Releases 和远端 Git Tags。")
	w.Want("我会通过 GitHub API 和 git 只读核查 keel 仓库的 Releases 与 Tags。")
	w.Want("任务追加指令")
	// All phone header glass controls align at 44dp, and title/ellipsis split details vs actions.
	for _, label := range []string{"返回", "会话详情", "会话操作"} {
		if b := w.Find(label); b.Height != 44 {
			t.Fatalf("phone team session %s height = %d, want 44", label, b.Height)
		}
	}
	w.Click("会话详情")
	w.Want("核查 keel GitHub Releases 与 Tags")
	w.Want("feat/team-align")
	w.Want("累计 Token")
	w.Want("gpt-5.4")
	w.Click("关闭")
	w.Click("会话操作")
	w.Want("查看任务概览")
	w.Want("取消任务")
	w.Want("刷新对话")
	w.WantNot("下拉关闭")
	w.Click("关闭菜单")
	// iPad header glass controls also align at 44dp including token status chip.
	w.Resize(1200, 800)
	for _, label := range []string{"展开会话列表", "返回", "会话详情", "查看会话状态", "会话操作"} {
		if b := w.Find(label); b.Height != 44 {
			t.Fatalf("iPad team session %s height = %d, want 44", label, b.Height)
		}
	}
	w.Resize(390, 820)
	// Internal protocol UUID and raw JSON tool payload must never be dumped as cards.
	w.WantNot("c7209a51-bbd7-45d9-841e-79e07f620702")
	w.WantNot(`Tool {"command":`)
	w.WantNot("Turn 1 · started")

	if dir := os.Getenv("ONECATCH_TEAM_PREVIEW"); dir != "" {
		a.prefs.Theme = "light"
		if err := window.Screenshot(el.Root(a), 390, 820, filepath.Join(dir, "team-session-phone.png")); err != nil {
			t.Fatal(err)
		}
		if err := window.Screenshot(el.Root(a), 1200, 800, filepath.Join(dir, "team-session-tablet.png")); err != nil {
			t.Fatal(err)
		}
		a.prefs.Theme = "dark"
		if err := window.Screenshot(el.Root(a), 1200, 800, filepath.Join(dir, "team-session-tablet-dark.png")); err != nil {
			t.Fatal(err)
		}
		a.prefs.Theme = "light"
		a.team.view = "channel"
		if err := window.Screenshot(el.Root(a), 1200, 800, filepath.Join(dir, "team-channel-tablet.png")); err != nil {
			t.Fatal(err)
		}
		a.prefs.Theme = "dark"
		if err := window.Screenshot(el.Root(a), 1200, 800, filepath.Join(dir, "team-channel-tablet-dark.png")); err != nil {
			t.Fatal(err)
		}
		a.prefs.Theme = "light"
		a.team.view = "pending"
		if err := window.Screenshot(el.Root(a), 1200, 800, filepath.Join(dir, "team-pending-tablet.png")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFormatTeamFeedDisplayTextExtractsTruncatedVerdictJSON(t *testing.T) {
	truncated := "团队返回格式无效：补齐完成，但有一处遗留。\n\n```json\n{\"verdict\":\"pass\",\"summary\":\"已为 v0.6.12-v0.6.15 补建 Release\",\"team\":{\"followups\":[{\"prompt\":\"在 keel 仓库为现有标签 v0.6.12"
	got := formatTeamFeedDisplayText(truncated)
	want := "补齐完成，但有一处遗留。\n\n已为 v0.6.12-v0.6.15 补建 Release"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTeamSessionLongUserMessageExpandToggleDoesNotCrash(t *testing.T) {
	now := time.Now()
	a := teamTestClient(t)
	a.mode = "team"
	a.team.view = "session"
	a.team.snapshot.State.Jobs[0].TaskID = "ts_long"
	a.team.snapshot.State.Jobs[0].Status = "completed"
	a.scroll = nil // Team session uses a.team.session.scroll, never a.scroll.
	longPrompt := "核查 dyike/keel 的全部远端 Tags 与 GitHub Releases，逐版本比对关联标签、提交指向和发布状态。上次任务因返回格式无效而失败，但报告称已补建 v0.6.12 至 v0.6.15，并存在副作用和遗留问题。先核实实际状态，避免重复发布。对仍缺少 Release 的历史版本给出清晰方案，并列出所有差异清单、修复步骤与验证证据。"
	a.team.session = teamSessionState{
		taskID:   "ts_long",
		jobID:    "j1",
		jobTitle: "复核并补齐 Keel GitHub Releases",
		session: teamlog.Session{
			ID:          "ts_long",
			JobID:       "j1",
			Title:       "复核并补齐 Keel GitHub Releases",
			WorkspaceID: "p1",
			Harness:     "codex",
			Status:      "completed",
		},
		records: []teamlog.Record{
			{Turn: 1, Owner: true, Event: agentrun.Event{Kind: agentrun.KindMessage, Text: longPrompt, At: now}},
			{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindMessage, StreamID: "m1", Phase: agentrun.StreamEnd, Text: `{"verdict":"ask_human","summary":"两次独立拉取远端数据，核查结果一致。","team":{"options":["补发 v0.2.2","保持现状"]}}`, At: now.Add(time.Second)}},
		},
	}
	a.syncTeamSessionMessages(false)

	w := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
	w.Want("展开全文")
	w.Want("两次独立拉取远端数据，核查结果一致。")
	w.WantNot(`"verdict"`)

	// Tapping 展开全文 must expand in place using a.team.session.scroll without crashing.
	w.Click("展开全文")
	w.Want("收起")
	w.Click("收起")
	w.Want("展开全文")

	w.Want("添加附件")
	w.WantNot("会话权限")
	w.Click("任务追加指令")
	w.Type("再核查一次")
	w.WantNot("会话权限")
	w.Want("发送")

}

func TestTeamFailedSessionFollowUpInputFocusStaysActive(t *testing.T) {
	now := time.Now()
	a := teamTestClient(t)
	a.mode = "team"
	a.team.view = "session"
	a.team.snapshot.State.Jobs[0].TaskID = "ts_failed"
	a.team.snapshot.State.Jobs[0].Status = "failed"
	a.team.session = teamSessionState{
		taskID:   "ts_failed",
		jobID:    "j1",
		jobTitle: "审查 Keel 最新 3 个正式 Release",
		session: teamlog.Session{
			ID:          "ts_failed",
			JobID:       "j1",
			Title:       "审查 Keel 最新 3 个正式 Release",
			WorkspaceID: "p1",
			Harness:     "dsh",
			Status:      "failed",
			Summary:     `团队返回格式无效：{"verdict":"fail","summary":"已核实 dyike/keel 最新 3 个正式 Release，存在风险。","team":{}}`,
		},
		records: []teamlog.Record{
			{Turn: 1, Owner: true, Event: agentrun.Event{Kind: agentrun.KindMessage, Text: "审查最新 3 个正式 Release", At: now}},
			{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindMessage, StreamID: "m1", Phase: agentrun.StreamEnd, Text: "发现三处风险。", At: now.Add(time.Second)}},
		},
	}
	a.syncTeamSessionMessages(false)

	w := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
	w.Want("已核实 dyike/keel 最新 3 个正式 Release，存在风险。")
	w.WantNot("团队返回格式无效：{")

	// Tapping the follow-up input hides the failure banner via a stable hidden
	// slot so Keel does not shift the TextArea sibling index or drop focus.
	w.Click("任务追加指令")
	w.Type("按刚才发现的风险逐项修一下")
	w.WantNot("会话权限")
	w.Want("发送")
	if got := *a.teamDraftPtr(&a.team.jobFollowDrafts, "j1"); got != "按刚才发现的风险逐项修一下" {
		t.Fatalf("draft = %q, want %q", got, "按刚才发现的风险逐项修一下")
	}
}

func TestTeamFeishuReadUnreadReceipts(t *testing.T) {
	now := time.Now()
	a := teamTestClient(t)
	a.mode = "team"
	a.team.view = "channel"
	// Add a trailing unanswered owner message and an in-flight pending message.
	a.team.snapshot.State.Feed = append(a.team.snapshot.State.Feed, domain.FeedItem{
		ID: "f3", Kind: "owner", From: "我", Text: "顺便检查一下 iPad 布局", At: now,
	})

	w := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
	// First owner message (f1) was answered by f2 -> 已读; trailing f3 -> 未读.
	readNode := w.Find("已读")
	f1Node := w.Find("检查一下今天移动端构建状态")
	if readNode.X+readNode.Width > f1Node.X+8 {
		t.Fatalf("expected team 已读 indicator to the left of owner bubble, read=%+v bubble=%+v", readNode, f1Node)
	}
	w.Want("未读")

	// Team session view: answered owner turn is 已读.
	a.team.view = "session"
	a.team.session = teamSessionState{
		taskID:   "ts_receipt",
		jobID:    "j1",
		jobTitle: "修复构建脚本",
		session: teamlog.Session{
			ID:          "ts_receipt",
			JobID:       "j1",
			Title:       "修复构建脚本",
			WorkspaceID: "p1",
			Harness:     "codex",
			Status:      "running",
		},
		records: []teamlog.Record{
			{Turn: 1, Owner: true, Event: agentrun.Event{Kind: agentrun.KindMessage, Text: "检查并修复 CI 构建失败", At: now.Add(-time.Minute)}},
			{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindReasoning, Text: "正在排查 CI 脚本", At: now.Add(-30 * time.Second)}},
		},
	}
	a.syncTeamSessionMessages(false)
	ws := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
	ws.Want("已读")

}

func TestTeamChatUsesTeamPermissions(t *testing.T) {
	a := teamTestClient(t)
	a.mode, a.team.view = "team", "channel"
	a.team.snapshot.State.Engine, a.team.snapshot.State.Connected = "hub", true
	w := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
	w.Want("使用团队仓库和权限设置")
	w.WantNot("选择团队权限")
	w.WantNot("选择团队项目")
}

func TestTeamUnassignedDelegateDoesNotOccupyLead(t *testing.T) {
	a := teamTestClient(t)
	job := domain.Job{ID: "child", Source: "delegate", Status: "running"}
	a.team.snapshot.State.Jobs = []domain.Job{job}
	if a.teamMemberForJob(job) != domain.UnassignedMember || a.teamMemberBusy("lead") {
		t.Fatal("unassigned delegation attributed to coordinator")
	}
}

func TestTeamSessionUsesTeamPermissions(t *testing.T) {
	a := teamTestClient(t)
	a.mode, a.team.view = "team", "session"
	job := &a.team.snapshot.State.Jobs[0]
	job.TaskID = "T-0012"
	a.team.session = teamSessionState{taskID: job.TaskID, jobID: job.ID, jobTitle: job.Title,
		session: teamlog.Session{ID: job.TaskID, JobID: job.ID, Status: "running"}}
	w := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
	w.Want("任务追加指令")
	w.WantNot("会话权限")
	w.Click("会话操作")
	w.Want("刷新对话")
	w.WantNot("会话权限")
}

func TestTeamChannelReplyTarget(t *testing.T) {
	a := teamTestClient(t)
	a.mode, a.team.view = "team", "channel"
	a.team.snapshot.State.Jobs[0].Enabled = true
	a.team.snapshot.State.Feed = []domain.FeedItem{{ID: "result", Kind: "result", TaskID: "ts_1", JobID: "j1", Text: "已检查", At: time.Now()}}
	a.team.chatDraft = "继续看下移动端"
	w := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
	w.Click("在此追加")
	if a.team.chatReplyTo != "ts_1" {
		t.Fatal(a.team.chatReplyTo)
	}
	w.Click("取消追加")
	if a.team.chatReplyTo != "" || a.team.chatDraft != "继续看下移动端" {
		t.Fatal("cancel changed draft or kept target")
	}
}

func TestHubPersonalAssistantMenu(t *testing.T) {
	for _, width := range []int{390, 1194} {
		a := teamTestClient(t)
		a.mode, a.team.view = "team", "channel"
		a.team.snapshot.State.Assistant = []string{"agy", "pi"}
		a.team.chatDraft = "请整理行程"
		w := windowtest.New(t, window.Options{Width: width, Height: 820, Content: el.Root(a)})
		w.Click("团队操作")
		w.Click("个人助手 · AGY")
		w.Want("个人助手与成员")
		if a.team.view != "console" || a.team.chatDraft != "请整理行程" {
			t.Fatal("missing assistant page or draft")
		}
		a.team.console.Close()
	}
}

func TestHubLoopMenu(t *testing.T) {
	for _, width := range []int{390, 1194} {
		a := teamTestClient(t)
		a.mode, a.team.view = "team", "channel"
		a.team.snapshot.State.Jobs = []domain.Job{{ID: "T-0001", TaskID: "T-0001", Title: "Loop · 周报", Status: "paused", Loop: &domain.GoalLoop{Round: 2, Max: 5, Paused: true, Last: "补齐数据来源"}}}
		a.team.chatDraft = "保留原草稿"
		w := windowtest.New(t, window.Options{Width: width, Height: 820, Content: el.Root(a)})
		w.Click("团队操作")
		w.Click("目标 Loop")
		w.Want("新建目标 Loop")
		w.Want("已暂停 · 2/5 轮\n补齐数据来源")
		w.Want("恢复")
		w.Click("停止循环")
		w.Click("返回")
		w.Click("新建目标 Loop")
		w.Want("开始执行")
		if a.team.chatDraft != "保留原草稿" {
			t.Fatal("loop editor replaced chat draft")
		}
		a.team.console.Close()
	}
}

func TestHubPhoneConsoleAndTaskControls(t *testing.T) {
	a := teamTestClient(t)
	a.mode = "team"
	j := domain.Job{ID: "T-0001", TaskID: "T-0001", Title: "排查构建", Runs: 2, Status: "running", Activity: &domain.Activity{Step: "检查构建脚本", Steps: 4, Plan: []domain.PlanItem{{State: "active", Text: "核对运行环境"}}}, Steps: []domain.TaskStep{{Time: "11:42", Text: "开始执行"}}}
	a.team.snapshot.State.Jobs = []domain.Job{j}
	a.team.chatDraft = "保留原草稿"
	w := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
	w.Click("团队操作")
	w.Click("团队管理")
	w.Want("团队主机")
	w.Want("规则与记忆")
	if dir := os.Getenv("ONECATCH_KEEL_PREVIEWS"); dir != "" {
		if err := window.Screenshot(el.Root(a), 390, 820, filepath.Join(dir, "console-phone.png")); err != nil {
			t.Fatal(err)
		}
		if err := window.Screenshot(el.Root(a), 1200, 800, filepath.Join(dir, "console-tablet.png")); err != nil {
			t.Fatal(err)
		}
	}
	w.Click("规则与记忆")
	w.Want("审查记录")
	w.Click("上一级")
	w.Click("返回")
	if a.team.view != "channel" || a.team.chatDraft != "保留原草稿" {
		t.Fatal("lost main conversation")
	}
	a.openTeamSession(j)
	w.Render()
	w.Want("检查构建脚本")
	w.Click("会话详情")
	w.Want("核对运行环境")
	w.Want("开始执行")
	w.Click("关闭")
	w.Click("会话操作")
	w.Click("标记完成")
	w.Want("将 T-0001 标记完成")
	if a.team.finishID != j.ID || a.team.finishAttempt != 2 || a.team.busy {
		t.Fatal("completion was not staged for the displayed attempt")
	}
}

func TestHubMobileTaskHistoryReturnsToFilter(t *testing.T) {
	a := teamTestClient(t)
	a.mode = "team"
	a.team.snapshot.State.Jobs = []domain.Job{
		{ID: "T-0001", TaskID: "T-0001", Title: "检查构建", Status: "running"},
		{ID: "T-0002", TaskID: "T-0002", Title: "整理报告", Status: "completed"},
	}
	w := windowtest.New(t, window.Options{Width: 360, Height: 760, Content: el.Root(a)})
	w.Click("团队操作")
	w.Click("团队管理")
	w.Click("任务历史")
	w.Click("执行中")
	w.WantNot("T-0002  整理报告")
	w.Click("T-0001  检查构建")
	if a.team.view != "session" || a.team.session.taskID != "T-0001" {
		t.Fatal("task did not open from the history list")
	}
	a.teamBack()
	w.Render()
	w.Want("✓ 执行中")
	w.Want("T-0001  检查构建")
	w.WantNot("T-0002  整理报告")
	w.Click("上一级")
	w.Want("规则与记忆")
	w.WantNot("团队密钥")
}

func TestHubMobileMixedAttachments(t *testing.T) {
	a := teamTestClient(t)
	a.mode = "team"
	a.team.snapshot.State.Feed = []domain.FeedItem{{ID: "owner", Kind: "owner", Text: "查看附件", Attachments: []string{"/media/clip.mp4", "/media/frame.png"}, At: time.Now()}}
	w := windowtest.New(t, window.Options{Width: 360, Height: 780, Content: el.Root(a)})
	w.Want("视频附件 · 已发送到电脑")
	w.Want("查看附件 frame.png")
	w.WantNot("查看附件 clip.mp4")
	w.Want("添加附件")
}
