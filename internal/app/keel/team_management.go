package keeldesktop

import (
	"context"
	"crypto/rand"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

type teamManagement struct {
	accountDir    string
	channelDraft  string
	section       string
	member        domain.Member
	memberOpen    bool
	memberHarness *kit.SelectView
	memory        domain.Memory
	memoryOpen    bool
	policy        *kit.SelectView
	concurrency   string
	answers       map[string]string
	editing       string
}

func (a *app) teamManagementPage(cx *el.Context) el.Element {
	m := &a.team.manage
	titles := map[string]string{"channel": "项目频道", "weekly": "团队周报", "members": "团队成员", "memory": "长期记忆", "decisions": "决策收件箱", "activity": "活动与审计", "policy": "自主等级与调度"}
	root := el.Div().ID("team-management").Grow().H(el.Dp(0)).ScrollY().P(24).Gap(16).Child(el.Text(titles[m.section]).TextSize(20).Medium())
	if a.team.err != "" {
		root.Child(el.Text(a.team.err).TextColor(accessWarningColor()).TextSize(13))
	}
	if a.team.loadErr != "" {
		root.Child(el.Text(a.team.loadErr).TextColor(accessWarningColor()).TextSize(13))
	}
	switch m.section {
	case "channel":
		root.Child(a.team.workspace.Render(cx), a.team.access.Render(cx), el.TextArea().Name("频道目标").Bind(&m.channelDraft).AutoGrow(2, 6).Placeholder("交代一个目标给团队").WFull(), button("发送目标", func() {
			prompt := strings.TrimSpace(m.channelDraft)
			title := []rune(prompt)
			if len(title) > 80 {
				title = title[:80]
			}
			job := domain.Job{WorkspaceID: a.team.workspace.Value(), WorkflowID: "team_goal", Sandbox: a.team.access.Value(), Title: string(title), Prompt: prompt}
			a.teamAction(func(ctx context.Context) error { _, err := a.backend.service.CreateTeamGoal(ctx, job); return err }, func() {
				if m.channelDraft == prompt {
					m.channelDraft = ""
				}
			})
		}, kit.ButtonPrimary).Loading(a.team.busy).Render(cx))
		root.Child(button("只发留言", func() {
			id, text := a.team.workspace.Value(), m.channelDraft
			a.teamAction(func(ctx context.Context) error { return a.backend.service.PostTeamMessage(ctx, id, text) }, func() {
				if m.channelDraft == text {
					m.channelDraft = ""
				}
			})
		}, kit.ButtonGhost).Loading(a.team.busy).Render(cx))
		for i := len(a.team.snapshot.Posts) - 1; i >= 0; i-- {
			post := a.team.snapshot.Posts[i]
			if post.WorkspaceID == a.team.workspace.Value() {
				root.Child(el.Text(post.At.Local().Format("01-02 15:04") + " · " + post.Text).TextSize(13))
			}
		}
		for _, j := range a.team.snapshot.Jobs {
			if j.WorkspaceID != a.team.workspace.Value() {
				continue
			}
			card := el.Div().Gap(6).P(12).Bg(theme.Subtle).Rounded(8).Child(el.Text(j.Title+" · "+teamStatus(j)).Medium(), el.Text(j.Prompt).TextSize(13))
			if j.Summary != "" {
				card.Child(el.Text(j.Summary).TextSize(13))
			}
			if j.TaskID != "" {
				card.Child(button("打开对话", func() { a.openTeamTask(j.TaskID) }, kit.ButtonGhost).Render(cx))
			}
			root.Child(card)
		}
	case "weekly":
		now := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1)
		for week, label := range []string{"最近七天", "前七天"} {
			end := now.AddDate(0, 0, -7*week)
			start := end.AddDate(0, 0, -7)
			counts := map[string]int{}
			if a.team.snapshot.Daily != nil {
				for k := 0; k < 7; k++ {
					for kind, n := range a.team.snapshot.Daily[start.AddDate(0, 0, k).Format("2006-01-02")] {
						counts[kind] += n
					}
				}
			} else {
				for _, event := range a.team.snapshot.Audit {
					if !event.At.Before(start) && event.At.Before(end) {
						counts[event.Kind]++
					}
				}
			}
			root.Child(el.Text(label).Medium(), el.Text(fmt.Sprintf("派发 %d 次 · 完成 %d 次 · 失败 %d 次 · 回答决定 %d 次", counts["task.dispatched"], counts["task.completed"], counts["task.failed"], counts["decision.answered"])).TextSize(14))
		}
		root.Child(el.Text("按 UTC 自然日统计派发与结果。").TextSize(12).TextColor(theme.Muted), button("配置每周项目巡检", func() {
			a.selectTeamPage("new")
			a.team.title = "每周项目巡检"
			a.team.prompt = "检查本项目近期变更、测试状态和待处理风险，给出有证据的周报。"
			a.team.workflow.SetValue("team_goal")
			a.team.access.SetValue("read-only")
			a.team.frequency.SetValue("10080")
		}, kit.ButtonGhost).Render(cx))
	case "members":
		root.Child(el.Text("成员的职责、Harness 和模型会注入新任务。正在运行的会话保留原配置。").TextSize(13).TextColor(theme.Muted), button("添加成员", func() { a.editTeamMember(domain.Member{Enabled: true, Harness: "codex"}) }, kit.ButtonPrimary).Render(cx))
		if m.memberOpen {
			root.Child(el.Div().P(16).Rounded(10).Bg(theme.Subtle).Gap(12).Child(field("team-member-name", "成员名称", &m.member.Name).WFull(), m.memberHarness.Render(cx), field("team-member-model", "模型（留空使用默认）", &m.member.Model).WFull(), el.TextArea().ID("team-member-profile").Name("成员职责").Bind(&m.member.Profile).AutoGrow(3, 8).WFull().Bg(theme.Surface).P(10), el.Div().Row().Gap(8).Child(button("保存成员", func() {
				if m.member.ID == "" {
					m.member.ID = "member_" + rand.Text()
				}
				member := m.member
				member.Harness = m.memberHarness.Value()
				a.teamAction(func(ctx context.Context) error { return a.backend.service.SaveTeamMember(ctx, member) })
			}, kit.ButtonPrimary).Loading(a.team.busy).Render(cx), button("关闭编辑", func() { m.memberOpen = false }, kit.ButtonGhost).Render(cx))))
		}
		for _, member := range a.team.snapshot.Members {
			state := "已启用"
			if !member.Enabled {
				state = "已停用"
			}
			toggle := "停用"
			if !member.Enabled {
				toggle = "启用"
			}
			root.Child(el.Div().P(18).Rounded(10).Bg(theme.Subtle).Gap(10).Child(el.Text(member.Name+" · "+member.Harness+" · "+state).TextSize(16).Medium(), el.Text(member.Profile).TextSize(13), el.Div().Row().Gap(8).Child(button("编辑", func() { a.editTeamMember(member) }, kit.ButtonGhost).Render(cx), button(toggle, func() {
				member.Enabled = !member.Enabled
				a.teamAction(func(ctx context.Context) error { return a.backend.service.SaveTeamMember(ctx, member) })
			}, kit.ButtonGhost).Loading(a.team.busy).Render(cx))))
		}
	case "memory":
		root.Child(a.team.workspace.Render(cx), button("同步偏好到项目 AGENTS.md 和 CLAUDE.md", func() {
			id := a.team.workspace.Value()
			a.teamAction(func(ctx context.Context) error { return a.backend.service.SyncTeamRules(ctx, id) })
		}, kit.ButtonGhost).Loading(a.team.busy).Render(cx))
		root.Child(el.Text("只有已确认的记忆会注入任务。Agent 提出的经验先进入待确认；修改和删除保留在审计记录中。").TextSize(13).TextColor(theme.Muted), button("添加记忆", func() { m.memory = domain.Memory{}; m.memoryOpen = true }, kit.ButtonPrimary).Render(cx))
		if m.memoryOpen {
			root.Child(el.Div().P(16).Rounded(10).Bg(theme.Subtle).Gap(10).Child(el.TextArea().ID("team-memory-text").Name("记忆内容").Bind(&m.memory.Text).AutoGrow(3, 8).WFull().Bg(theme.Surface).P(10), el.Text("手动新增记忆默认适用于所有项目；编辑保留原有项目和成员范围。").TextSize(12).TextColor(theme.Muted), button("保存记忆", func() {
				if m.memory.ID == "" {
					m.memory.ID = "memory_" + rand.Text()
				}
				memory := m.memory
				a.teamAction(func(ctx context.Context) error { return a.backend.service.SaveTeamMemory(ctx, memory) })
			}, kit.ButtonPrimary).Loading(a.team.busy).Render(cx), button("关闭编辑", func() { m.memoryOpen = false }, kit.ButtonGhost).Render(cx)))
		}
		for _, memory := range a.team.snapshot.Memories {
			state := "待确认"
			if memory.Approved {
				state = "已确认"
			}
			scope := "全局"
			if memory.WorkspaceID != "" {
				scope = memory.WorkspaceID
			}
			if memory.MemberID != "" {
				scope += " · " + memory.MemberID
			}
			card := el.Div().P(16).Rounded(10).Bg(theme.Subtle).Gap(10).Child(el.Text(state+" · "+scope).TextSize(12).TextColor(theme.Muted), el.Text(memory.Text).TextSize(14))
			actions := el.Div().Row().Gap(8)
			if !memory.Approved {
				actions.Child(button("确认记忆", func() {
					a.teamAction(func(ctx context.Context) error { return a.backend.service.TeamMemoryAction(ctx, memory.ID, "approve") })
				}, kit.ButtonPrimary).Loading(a.team.busy).Render(cx))
			}
			actions.Child(button("编辑", func() { m.memory = memory; m.memoryOpen = true }, kit.ButtonGhost).Render(cx), button("删除", func() {
				a.teamAction(func(ctx context.Context) error { return a.backend.service.TeamMemoryAction(ctx, memory.ID, "delete") })
			}, kit.ButtonGhost).Loading(a.team.busy).Render(cx))
			root.Child(card.Child(actions))
		}
	case "decisions":
		if m.answers == nil {
			m.answers = map[string]string{}
		}
		root.Child(el.Text("回答发送到原任务的暂停轮次。工具权限审批仍在对话中处理，历史决定不会替代授权。").TextSize(13).TextColor(theme.Muted))
		for i := len(a.team.snapshot.Decisions) - 1; i >= 0; i-- {
			d := a.team.snapshot.Decisions[i]
			card := el.Div().P(18).Rounded(10).Bg(theme.Subtle).Gap(10).Child(el.Text(d.Question).TextSize(16).Medium())
			if !d.RemindedAt.IsZero() && !d.Applied && !d.Closed {
				card.Child(el.Text("等待你的决定 · " + d.RemindedAt.Local().Format("01-02 15:04")).TextSize(12).TextColor(theme.Muted))
			}
			if d.ShadowAnswer != "" {
				card.Child(el.Text("影子裁决：" + d.ShadowAnswer + " · " + d.ShadowReason).TextSize(13).TextColor(theme.Muted))
			}
			if d.Recommendation != "" {
				card.Child(el.Text("建议：" + d.Recommendation).TextSize(13).TextColor(theme.Muted))
			}
			if d.Applied || d.Closed {
				answer := d.Answer
				if answer == "" {
					answer = "原问题已结束"
				}
				card.Child(el.Text(answer).TextSize(13))
				if d.Applied && !d.Automatic {
					label := "授权自主模式复用此决定"
					if d.Repeat {
						label = "撤销复用授权"
					}
					card.Child(button(label, func() {
						a.teamAction(func(ctx context.Context) error { return a.backend.service.RepeatTeamDecision(ctx, d.ID, !d.Repeat) })
					}, kit.ButtonGhost).Render(cx))
				}
				if d.Automatic {
					card.Child(el.Text("已按历史授权回答").TextSize(12))
				}
				root.Child(card)
				continue
			}
			for _, option := range d.Options {
				card.Child(button(option, func() { m.answers[d.ID] = option }, kit.ButtonGhost).Selected(m.answers[d.ID] == option).Render(cx))
			}
			card.Child(el.Input().ID("team-decision/" + d.ID).Name("你的决定").Value(m.answers[d.ID]).OnChange(func(value string) { m.answers[d.ID] = value }).Placeholder("选择选项或输入自己的决定").WFull().Bg(theme.Surface).P(10))
			if d.Error != "" {
				card.Child(el.Text(d.Error).TextSize(12).TextColor(accessWarningColor()))
			}
			card.Child(el.Div().Row().Gap(8).Child(button("提交并继续", func() {
				answer := m.answers[d.ID]
				a.teamAction(func(ctx context.Context) error { return a.backend.service.AnswerTeamDecision(ctx, d.ID, answer) })
			}, kit.ButtonPrimary).Loading(a.team.busy).Render(cx), button("查看对话", func() { a.openTeamTask(d.TaskID) }, kit.ButtonGhost).Render(cx)))
			root.Child(card)
		}
		if len(a.team.snapshot.Decisions) == 0 {
			root.Child(el.Text("暂无任务级决定；运行中的提问与审批会显示在待处理列表。").TextSize(13).TextColor(theme.Muted))
		}
	case "activity":
		for i := len(a.team.snapshot.Audit) - 1; i >= 0; i-- {
			e := a.team.snapshot.Audit[i]
			root.Child(el.Div().P(14).Rounded(8).Bg(theme.Subtle).Gap(6).Child(el.Text(e.At.Local().Format("01-02 15:04")+" · "+e.Kind).TextSize(12).TextColor(theme.Muted), el.Text(e.Text).TextSize(13)))
		}
	case "policy":
		repair := !a.team.snapshot.AutoRepair
		repairLabel := "启用失败后自动诊修"
		if !repair {
			repairLabel = "停用失败后自动诊修"
		}
		root.Child(button(repairLabel, func() {
			a.teamAction(func(ctx context.Context) error { return a.backend.service.SetTeamAutoRepair(ctx, repair) })
		}, kit.ButtonGhost).Loading(a.team.busy).Render(cx))
		root.Child(field("team-account-dir", "已登录账号的本地配置目录", &m.accountDir).WFull())
		accounts := el.Div().Row().Wrap().Gap(8)
		for _, harness := range []string{"codex", "claude"} {
			accounts.Child(button("添加 "+harness+" 账号目录", func() {
				dir := m.accountDir
				a.teamAction(func(ctx context.Context) error { return a.backend.service.AddTeamAccount(ctx, harness, dir) }, func() { m.accountDir = "" })
			}, kit.ButtonGhost).Loading(a.team.busy).Render(cx))
		}
		root.Child(accounts)
		judgeLabel := "启用影子裁决"
		if a.team.snapshot.JudgeEnabled {
			judgeLabel = "停用影子裁决"
		}
		scored, agreed := 0, 0
		for _, d := range a.team.snapshot.Decisions {
			if !d.Automatic && d.ShadowAgreed != nil {
				scored++
				if *d.ShadowAgreed {
					agreed++
				}
			}
		}
		if a.team.snapshot.Autonomy != "autonomous" && scored >= 10 && agreed*10 >= scored*9 {
			root.Child(el.Text("最近记录中至少 10 项人工决定与影子建议的匹配率达到 90%，可在下方选择自主等级并保存。").TextSize(13))
		}
		root.Child(el.Text(fmt.Sprintf("影子裁决会额外运行一个只读 Agent，参考历史决定给出建议；自主模式下，仅当同一目标的问题、选项和建议与已授权答案完全一致时自动回答。已比较 %d 次，其中 %d 次一致。", scored, agreed)).TextSize(13).TextColor(theme.Muted), button(judgeLabel, func() {
			enabled := !a.team.snapshot.JudgeEnabled
			a.teamAction(func(ctx context.Context) error { return a.backend.service.SetTeamJudge(ctx, enabled) })
		}, kit.ButtonGhost).Loading(a.team.busy).Render(cx))

		if m.policy == nil {
			m.policy = teamSelect(a.team.snapshot.Autonomy, kit.SelectOption{Value: "onboarding", Label: "谨慎：所有自主提案先确认"}, kit.SelectOption{Value: "assisted", Label: "辅助：只读子任务自动执行"}, kit.SelectOption{Value: "autonomous", Label: "自主：目标范围内子任务自动执行"})
			m.concurrency = strconv.Itoa(a.team.snapshot.MaxActive)
			if m.concurrency == "0" {
				m.concurrency = "2"
			}
		}
		root.Child(el.Text("自主等级只控制 Agent 提出的后续任务；不会修改沙箱、提升工具权限。").TextSize(13).TextColor(theme.Muted), m.policy.Render(cx), field("team-max-active", "同时派发的任务数（1–16）", &m.concurrency).W(el.Dp(300)), button("保存调度策略", func() {
			n, err := strconv.Atoi(strings.TrimSpace(m.concurrency))
			if err != nil {
				a.team.err = "请输入 1–16 的整数"
				return
			}
			level := m.policy.Value()
			a.teamAction(func(ctx context.Context) error { return a.backend.service.ConfigureTeam(ctx, level, n) })
		}, kit.ButtonPrimary).Loading(a.team.busy).Render(cx), el.Text(fmt.Sprintf("当前已记录 %d 条决定、%d 条记忆、%d 条审计事件。", len(a.team.snapshot.Decisions), len(a.team.snapshot.Memories), len(a.team.snapshot.Audit))).TextSize(13))
	}
	return root
}
func (a *app) editTeamMember(m domain.Member) {
	a.team.manage.member = m
	a.team.manage.memberOpen = true
	options := []kit.SelectOption{}
	for _, r := range a.runtimes {
		options = append(options, kit.SelectOption{Value: r.ID, Label: r.Name})
	}
	a.team.manage.memberHarness = teamSelect(m.Harness, options...)
}
