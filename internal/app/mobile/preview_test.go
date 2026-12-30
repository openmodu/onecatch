package mobile

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/window"
	"github.com/openmodu/onecatch/internal/domain/workspaces"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestPreview(t *testing.T) {
	dir := os.Getenv("ONECATCH_PREVIEW")
	if dir == "" {
		t.Skip("set ONECATCH_PREVIEW to render mobile screens")
	}
	locale.Apply(locale.Chinese())
	applyTheme(false)
	a := &client{}
	shot := func(page screen, name string) {
		a.page = page
		if err := window.Screenshot(el.Root(a), 390, 812, filepath.Join(dir, name+".png")); err != nil {
			t.Fatal(err)
		}
	}
	wide := func(name string, w, h int) {
		if err := window.Screenshot(el.Root(a), w, h, filepath.Join(dir, name+".png")); err != nil {
			t.Fatal(err)
		}
	}
	shot(pairing, "pair")
	wide("pair_pad", 1133, 699)
	wide("pair_portrait", 744, 1080)
	a.device = worker.Info{ID: "mac", Name: "MacBook Pro", BaseURL: "https://192.168.1.10:9232"}
	a.devices = []worker.Info{a.device,
		{ID: "pc", Name: "办公室电脑", BaseURL: "https://192.168.1.11:9232"},
		{ID: "linux", Name: "Linux", BaseURL: "https://192.168.1.12:9232"},
	}
	a.deviceStatuses = map[string]deviceStatus{"mac": {label: "在线", latency: 12}, "pc": {label: "不可达"}, "linux": {label: "需授权"}}
	shot(pairing, "devices")
	wide("devices_pad", 1133, 699)
	wide("devices_narrow", 320, 680)
	a.devices = a.devices[:1]
	a.host = mobile.HostSnapshot{
		Projects: []worker.WorkspaceMapping{
			{ID: "onecatch", Name: "OneCatch"},
			{ID: "keel", Name: "Keel"},
		},
		Runtimes: map[string]bool{"codex": true, "claude": true, "agy": true},
	}
	for i, title := range []string{"修复切换项目后对话丢失的问题", "为 Markdown 渲染添加回归测试", "更新桌面端的安装说明", "检查工作区的未提交变更"} {
		a.host.Runs = append(a.host.Runs, mobile.RunView{
			Title:       title,
			WorkspaceID: []string{"onecatch", "keel"}[i%2],
			Runtime:     []agentrun.Runtime{"codex", "claude", "agy", "claude"}[i],
			Status:      []string{"running", "succeeded", "succeeded", "failed"}[i],
			StartedAt:   time.Date(2026, 12, 27, 15-i, 28, 0, 0, time.Local),
		})
	}
	a.host.Runs[0].ID = "sample-session"
	a.host.Runs[0].Worktree = &workspaces.Worktree{Branch: "fix/project-switch"}
	a.host.Runs[1].Worktree = &workspaces.Worktree{Branch: "test/markdown"}
	a.host.Runs[1].Category = "test"
	shot(inbox, "tasks")
	a.openComposeAccess()
	wide("session_access", 320, 680)
	a.composePicker = composePickerNone
	wide("pad_inbox", 1200, 800)
	if err := window.Screenshot(el.Root(a), 320, 680, filepath.Join(dir, "tasks_narrow.png")); err != nil {
		t.Fatal(err)
	}
	a.openCompose("onecatch")
	a.harness = "codex"
	a.model = "gpt-5.4"
	a.reasoningEffort = "high"
	a.worktreeMode = "new"
	a.composeOpts = worker.ComposeOptions{
		Runtime:       "codex",
		DefaultModel:  "gpt-5.4",
		DefaultEffort: "medium",
		Models: []agentrun.HarnessModel{
			{Model: "gpt-5.4", DisplayName: "GPT-5.4", Description: "旗舰编程与推理模型", Efforts: []string{"low", "medium", "high", "xhigh", "max"}},
			{Model: "gpt-5.4-mini", DisplayName: "GPT-5.4 Mini", Description: "高速轻量模型", Efforts: []string{"low", "medium", "high"}},
		},
		Efforts:       []string{"low", "medium", "high", "xhigh", "max"},
		IsGitRepo:     true,
		CurrentBranch: "main",
		Worktrees: []workspaces.Worktree{
			{ContextID: "wt1", Branch: "main", Path: "/Users/demo/onecatch", Root: "/Users/demo/onecatch", Main: true},
			{ContextID: "wt2", Branch: "onecatch/mobile-redesign", Path: "/Users/demo/.onecatch/worktrees/onecatch/task_1", Root: "/Users/demo/.onecatch/worktrees/onecatch/task_1"},
		},
		Branches: []workspaces.GitBranch{
			{Name: "main", Current: true},
			{Name: "feat/mobile-ui"},
		},
	}
	shot(compose, "compose")
	wide("pad_compose", 1200, 800)
	wide("pad_compose_portrait", 744, 1080)
	a.openComposeRuntime()
	shot(compose, "compose_runtime")
	a.composePicker = composePickerAgent
	wide("pad_compose_agent", 1200, 800)
	a.openComposeModel()
	wide("pad_compose_model", 1200, 800)
	a.composePicker = composePickerWorktree
	shot(compose, "compose_picker")
	wide("pad_picker", 1100, 740)
	a.composePicker = composePickerNone
	applyTheme(true)
	a.dark = true
	shot(compose, "compose_dark")
	wide("pad_compose_dark", 1200, 800)
	a.openComposeModel()
	wide("pad_compose_model_dark", 1200, 800)
	a.composePicker = composePickerNone
	applyTheme(false)
	a.dark = false
	a.scroll = kit.MessageScroller(nil, 96, a.row)
	a.run = a.host.Runs[0]
	a.run.Status = "running"
	a.run.Events = []agentrun.Event{{Kind: agentrun.KindUserInputRequest, UserInput: &agentrun.UserInputRequest{
		ID: "sample", Questions: []agentrun.UserInputQuestion{{ID: "scope", Question: "这次代码检查需要覆盖哪些文件？", Options: []agentrun.UserInputOption{
			{Label: "只检查本次修改的文件"},
			{Label: "检查整个工作区的文件"},
		}}},
	}}}
	a.setMessages()
	shot(conversation, "chat_question")
	applyTheme(true)
	a.dark = true
	for _, m := range a.messages {
		if m.question != nil {
			m.question.fields[0].selected = m.question.request.Questions[0].Options[0].Label
		}
	}
	wide("chat_question_dark", 320, 680)
	applyTheme(false)
	a.dark = false
	a.run.Status = "succeeded"
	a.run.Result = &agentrun.Result{Usage: agentrun.Usage{
		InputTokens: 12000, CachedInputTokens: 9000, CacheCreationInputTokens: 1000, OutputTokens: 1800, ReasoningOutputTokens: 600,
	}}
	a.run.Model = "gpt-5.4"
	a.run.ReasoningEffort = "high"
	a.run.Branch = "onecatch/mobile-redesign"
	a.run.Worktree = &workspaces.Worktree{Branch: "onecatch/mobile-redesign", Path: "/Users/demo/.onecatch/worktrees/onecatch/task_1", Root: "/Users/demo/.onecatch/worktrees/onecatch/task_1"}
	a.run.Prompt = "切换到另一个项目再切回来，对话就消失了。请帮我找一下原因。"
	t0 := time.Date(2026, 12, 27, 15, 28, 0, 0, time.Local)
	a.run.Events = []agentrun.Event{
		{Kind: agentrun.KindToolUse, StreamID: "t0", At: t0, Text: `Read {"file_path":"/Users/demo/onecatch/internal/app/keel/conversation.go"}`},
		{Kind: agentrun.KindToolResult, StreamID: "t0", At: t0.Add(time.Second), Text: "func (a *app) selectProject(id string) {\n\ta.saveConversationState()\n}"},
		{Kind: agentrun.KindToolUse, StreamID: "t1", At: t0.Add(2 * time.Second), Text: `Bash {"command":"go test ./internal/app/keel -run TestSwitchProject","description":"运行项目切换回归测试"}`},
		{Kind: agentrun.KindToolResult, StreamID: "t1", At: t0.Add(4 * time.Second), Text: "ok  \tgithub.com/openmodu/onecatch/internal/app/keel\t0.412s"},
		{Kind: agentrun.KindMessage, At: t0.Add(5 * time.Second), Text: "### 排查结果\n\n我检查了 **conversation.go** 和 [sidebar.go](file:///tmp/sidebar.go)，问题出在切换项目时提前清空了 `a.messages`：\n\n- 切出项目前未保留当前 `conversationID`\n- 刷新列表回来后命中了空快照\n\n```go\nif prev := a.activeConversation(); prev != nil {\n    a.cache[prev.ID] = prev\n}\n```"},
	}
	a.run.Queued = []worker.QueuedInstruction{{ID: "q1", CanSteer: true, Text: "完成后顺便检查一下暗色模式的对比度"}}
	a.setMessages()
	shot(conversation, "chat")
	a.queuedMenuID = "q1"
	shot(conversation, "chat_queued_menu")
	a.queuedMenuID = ""
	a.draft = "继续检查其他项目的切换逻辑。"
	a.replyGrowth = replyGrowth{}
	shot(conversation, "chat_draft")
	a.draft = ""
	a.replyGrowth = replyGrowth{}
	a.problem = "发送失败，请检查电脑上的 Agent 是否可用，再试一次。"
	wide("chat_error", 320, 440)
	a.problem = ""
	a.openRunMenu(a.run, true)
	shot(conversation, "chat_menu")
	wide("pad_chat_menu", 1200, 800)
	a.runMenu.mode = runMenuAccess
	shot(conversation, "chat_menu_access")
	wide("pad_chat_menu_access", 1200, 800)
	a.runMenu.mode = runMenuRename
	a.runMenu.titleDraft = title(a.run)
	shot(conversation, "chat_alert_rename")
	a.runMenu.mode = runMenuConfirmDelete
	shot(conversation, "chat_alert_delete")
	a.runMenu.mode = runMenuStatus
	wide("session_status", 320, 680)
	wide("session_status_ime", 390, 420)
	wide("pad_modal_status", 1200, 800)
	a.closeRunMenu()
	wide("fold", 680, 820)
	wide("portrait", 800, 1200)
	wide("pad", 1200, 800)
	savedDevices := a.devices
	a.devices = []worker.Info{
		a.device,
		{ID: "pc", Name: "办公室电脑", BaseURL: "https://192.168.1.11:9232"},
		{ID: "linux", Name: "Linux 构建机", BaseURL: "https://192.168.1.12:9232"},
	}
	a.hostMenuOpen = true
	wide("pad_host_switcher", 1200, 800)
	a.page = inbox
	wide("phone_host_switcher", 390, 820)
	a.page = conversation
	a.hostMenuOpen = false
	a.devices = savedDevices
	wide("mini", 1133, 699)
	wide("mini_portrait", 744, 1080)
	wide("cover", 320, 780)
	a.openQueuedEdit("q1", a.run.Queued[0].Text)
	shot(conversation, "chat_queued_edit")
	a.closeQueuedEdit()
	a.expanded = map[string]bool{"tools-0": true}
	a.toolRowOpen = nil
	a.setMessages()
	shot(conversation, "chat_tools")
	a.toolRowOpen = map[string]bool{"2": true}
	shot(conversation, "chat_tools_open")
	a.expanded = nil
	a.toolRowOpen = nil
	a.setMessages()
	a.openRunMenu(a.host.Runs[1], false)
	shot(inbox, "tasks_menu")
	a.closeRunMenu()
	shot(pairing, "pair_connected")

	applyTheme(true)
	a.dark = true
	shot(inbox, "tasks_dark")
	shot(conversation, "chat_dark")
	a.queuedMenuID = "q1"
	shot(conversation, "chat_queued_menu_dark")
	a.queuedMenuID = ""
	a.stale, a.problem = true, reconnectNotice
	wide("chat_reconnecting", 360, 680)
	a.stale, a.problem = false, ""
	wide("pad_dark", 1200, 800)
	// Show message content through the floating status bar while reading history.
	a.scroll.SetFollow(false)
	a.scroll.ScrollToMessage("prompt")
	wide("chat_glass", 360, 490)
	a.scroll.SetFollow(true)
	a.scroll.ScrollToEnd()

	// Render live AGY steps dock in both dark and light mode.
	a.run.Status = "running"
	a.run.Runtime = "agy"
	a.run.Events = append(a.run.Events,
		agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "st1", At: t0.Add(6 * time.Second), Text: `Tool {"description":"Run update_steps","steps":[{"title":"统一气泡对比度与品牌色","status":"done"},{"title":"修复 AGY 执行步骤实时卡片","status":"in_progress"},{"title":"编译 APK 并在 Pixel 8 真机核验","status":"pending"}]}`},
		agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "st1", At: t0.Add(7 * time.Second), Text: "OK"},
	)
	a.setMessages()
	shot(conversation, "chat_agy_steps_dark")
	applyTheme(false)
	a.dark = false
	shot(conversation, "chat_agy_steps")

	// Render the mobile Usage screen in both light and dark modes with realistic
	// multi-provider rate limits, daily series, and token breakdowns.
	now := time.Now()
	var codexDays, claudeDays []agentrun.AccountDailyUsage
	pattern := []int64{420_000, 1_850_000, 0, 2_400_000, 3_650_000, 1_120_000, 4_820_000, 2_100_000, 950_000, 3_900_000, 5_400_000, 2_760_000, 4_120_000, 1_980_000}
	for i := 0; i < 90; i++ {
		d := now.AddDate(0, 0, -(89 - i)).Format("2006-01-02")
		v := pattern[i%len(pattern)]
		if i%11 == 0 {
			v = 0
		}
		if v > 0 {
			codexDays = append(codexDays, agentrun.AccountDailyUsage{
				StartDate: d,
				Tokens:    v,
				Breakdown: &agentrun.AccountTokenBreakdown{
					Input:     v * 52 / 100,
					Output:    v * 18 / 100,
					CacheRead: v * 30 / 100,
				},
			})
			if i%2 == 0 {
				claudeDays = append(claudeDays, agentrun.AccountDailyUsage{
					StartDate: d,
					Tokens:    v * 45 / 100,
				})
			}
		}
	}
	lifeCodex := int64(184_200_000)
	lifeClaude := int64(68_900_000)
	a.usageItems = []agentrun.AccountUsage{
		{
			Runtime:   "codex",
			Scope:     agentrun.AccountUsageScopeAccount,
			Source:    "Codex App Server",
			FetchedAt: now,
			RateLimits: []agentrun.AccountRateLimit{{
				ID:        "codex",
				PlanType:  "Pro",
				Primary:   &agentrun.AccountRateLimitWindow{UsedPercent: 38, WindowDurationMins: 300, ResetsAt: now.Add(2*time.Hour + 24*time.Minute).Unix()},
				Secondary: &agentrun.AccountRateLimitWindow{UsedPercent: 78, WindowDurationMins: 10080, ResetsAt: now.Add(2*24*time.Hour + 6*time.Hour).Unix()},
			}},
			DailyUsage: codexDays,
			Summary:    agentrun.AccountUsageSummary{LifetimeTokens: &lifeCodex},
		},
		{
			Runtime:   "claude",
			Scope:     agentrun.AccountUsageScopeMixed,
			Source:    "Claude Code",
			FetchedAt: now,
			RateLimits: []agentrun.AccountRateLimit{{
				ID:        "claude",
				PlanType:  "Max",
				Primary:   &agentrun.AccountRateLimitWindow{UsedPercent: 92, WindowDurationMins: 300, ResetsAt: now.Add(48 * time.Minute).Unix()},
				Secondary: &agentrun.AccountRateLimitWindow{UsedPercent: 46, WindowDurationMins: 10080, ResetsAt: now.Add(4 * 24 * time.Hour).Unix()},
			}},
			DailyUsage: claudeDays,
			Summary:    agentrun.AccountUsageSummary{LifetimeTokens: &lifeClaude},
		},
	}
	a.usageLoadedFor = a.device.ID
	a.usageRangeDays = 14
	a.usageFilter = ""
	a.usageSelectedDay = ""
	applyTheme(false)
	a.dark = false
	shot(usage, "usage")
	wide("pad_usage", 1200, 960)
	wide("pad_usage_portrait", 744, 1180)
	if err := window.Screenshot(el.Root(a), 390, 1360, filepath.Join(dir, "usage_full.png")); err != nil {
		t.Fatal(err)
	}
	applyTheme(true)
	a.dark = true
	shot(usage, "usage_dark")
	wide("pad_usage_dark", 1200, 960)
	if err := window.Screenshot(el.Root(a), 390, 1360, filepath.Join(dir, "usage_full_dark.png")); err != nil {
		t.Fatal(err)
	}
}
