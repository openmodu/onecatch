package keeldesktop

import (
	"context"
	"fmt"
	"reflect"

	"strconv"
	"strings"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

type teamState struct {
	nav                                             *kit.SidebarView
	manage                                          teamManagement
	member                                          *kit.SelectView
	loadErr                                         string
	snapshot                                        domain.State
	err                                             string
	loading, busy, detail, form                     bool
	title, prompt, filter                           string
	workspace, workflow, harness, access, frequency *kit.SelectView
}

func teamSelect(value string, options ...kit.SelectOption) *kit.SelectView {
	v := kit.Select("")
	v.SetEntries(options...)
	v.SetValue(value)
	return v
}
func (a *app) initTeamUI() {
	a.team.member = teamSelect("workflow-default")
	a.team.workspace = kit.Select("").Hint("选择项目").MenuWidth(280)
	a.team.workflow = teamSelect("team_goal").Hint("执行工作流").MenuWidth(260)
	a.team.harness = kit.Select("").Hint("选择 Agent").MenuWidth(220)
	a.team.access = teamSelect("workspace-write", kit.SelectOption{Value: "read-only", Label: "只读观察"}, kit.SelectOption{Value: "workspace-write", Label: "工作区读写"})
	a.team.frequency = teamSelect("0", kit.SelectOption{Value: "0", Label: "执行一次"}, kit.SelectOption{Value: "60", Label: "每小时"}, kit.SelectOption{Value: "360", Label: "每 6 小时"}, kit.SelectOption{Value: "1440", Label: "每天"}, kit.SelectOption{Value: "10080", Label: "每周"})
	a.loadTeam()
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-ticker.C:
				core.UpdateIf(func() bool {
					if !a.closed && a.ui.Preferences.Mode == "team" {
						a.loadTeam()
					}
					return false
				})
			}
		}
	}()
}
func (a *app) teamHome() bool { return a.ui.Preferences.Mode == "team" && !a.team.detail }
func (a *app) switchMode(mode string) {
	a.ui.Preferences.Mode = mode
	if mode == "team" {
		a.team.detail = false
		a.team.manage.section = ""
		a.loadTeam()
	}
	a.saveUIPreferences()
}
func (a *app) modeSwitcher(cx *el.Context) el.Element {
	return el.Div().ID("mode-switcher").Row().Items(el.Center).Gap(2).P(3).Rounded(8).Bg(theme.Subtle).NoShrink().Child(
		button("工作台", func() { a.switchMode("workbench") }, kit.ButtonGhost).ID("mode-workbench").Selected(a.ui.Preferences.Mode != "team").Compact(true).Size(28).Render(cx),
		button("自主团队", func() { a.switchMode("team") }, kit.ButtonGhost).ID("mode-team").Selected(a.ui.Preferences.Mode == "team").Compact(true).Size(28).Render(cx),
	)
}
func (a *app) loadTeam() {
	if a.closed || a.team.loading {
		return
	}
	a.team.loading = true
	go func() {
		snapshot, err := a.backend.service.TeamSnapshot(a.ctx)
		message := ""
		if err != nil {
			message = err.Error()
		}
		core.UpdateIf(func() bool {
			a.team.loading = false
			if a.closed {
				return false
			}
			changed := !reflect.DeepEqual(a.team.snapshot, snapshot) || a.team.loadErr != message
			a.team.snapshot = snapshot
			a.team.loadErr = message
			return changed && a.teamHome()
		})
	}()
}
func (a *app) teamAction(action func(context.Context) error, onSuccess ...func()) {
	if a.team.busy {
		return
	}
	a.team.busy = true
	go func() {
		err := action(a.ctx)
		core.Update(func() {
			if a.closed {
				return
			}
			a.team.busy = false
			if err != nil {
				a.team.err = err.Error()
			} else {
				a.team.err = ""
				for _, done := range onSuccess {
					done()
				}
			}
			a.loadTeam()
			a.refresh()
		})
	}()
}
func (a *app) syncTeamPickers() {
	members := []kit.SelectOption{{Value: "workflow-default", Label: "使用工作流配置"}}
	for _, m := range a.team.snapshot.Members {
		if m.Enabled {
			members = append(members, kit.SelectOption{Value: m.ID, Label: m.Name})
		}
	}
	a.team.member.SetEntries(members...)
	ws := []kit.SelectOption{}
	for _, w := range a.workspaces {
		ws = append(ws, kit.SelectOption{Value: w.ID, Label: w.Name})
	}
	a.team.workspace.SetEntries(ws...)
	if a.team.workspace.Value() == "" && len(ws) > 0 {
		a.team.workspace.SetValue(a.workspaceID)
		if a.team.workspace.Value() == "" {
			a.team.workspace.SetValue(ws[0].Value)
		}
	}
	flows := []kit.SelectOption{}
	for _, d := range a.definitions {
		if !d.LoopEnabled && d.ID != "team_judge" && !strings.HasPrefix(d.ID, "team-goal-") {
			flows = append(flows, kit.SelectOption{Value: d.ID, Label: d.Name})
		}
	}
	a.team.workflow.SetEntries(flows...)
	agents := []kit.SelectOption{}
	for _, r := range a.runtimes {
		agents = append(agents, kit.SelectOption{Value: r.ID, Label: r.Name, Disabled: !r.Enabled || !r.Available})
		if a.team.harness.Value() == "" && r.Enabled && r.Available {
			a.team.harness.SetValue(r.ID)
		}
	}
	a.team.harness.SetEntries(agents...)
}
func (a *app) createTeamGoal() {
	if a.team.busy {
		return
	}
	interval, _ := strconv.Atoi(a.team.frequency.Value())
	j := domain.Job{ID: a.team.manage.editing, MemberID: teamMemberValue(a.team.member.Value()), Title: a.team.title, Prompt: a.team.prompt, WorkspaceID: a.team.workspace.Value(), WorkflowID: a.team.workflow.Value(), Harness: a.team.harness.Value(), Sandbox: a.team.access.Value(), IntervalMinutes: interval}
	a.team.busy = true
	go func() {
		var err error
		if j.ID != "" {
			err = a.backend.service.EditTeamGoal(a.ctx, j)
		} else {
			_, err = a.backend.service.CreateTeamGoal(a.ctx, j)
		}
		core.Update(func() {
			if a.closed {
				return
			}
			a.team.busy = false
			if err != nil {
				a.team.err = err.Error()
				return
			}
			a.team.err = ""
			a.team.manage.editing = ""
			a.team.title = ""
			a.team.prompt = ""
			a.team.form = false
			a.loadTeam()
		})
	}()
}
func (a *app) openTeamTask(taskID string) {
	for _, items := range a.tasks {
		for _, task := range items {
			if task.ID == taskID {
				a.team.detail = true
				a.openTask(task)
				return
			}
		}
	}
	a.team.err = "任务列表尚未更新，请刷新后重试。"
	a.refresh()
}
func teamNeedsAttention(j domain.Job) bool {
	return j.Status == "proposed" || j.Error != "" || j.Status == "input" || j.Status == "paused" || j.Status == "failed" || j.Status == "attention"
}
func teamStatus(j domain.Job) string {
	if !j.Enabled && !domain.Busy(j.Status) {
		return "已停用"
	}
	switch j.Status {
	case "proposed":
		return "等待批准"
	case "rejected":
		return "已拒绝"
	case "delegated":
		return "等待子任务"
	case "waiting":
		return "等待 CI"
	case "scheduled":
		return "待执行"
	case "dispatching":
		return "正在派发"
	case "attention":
		return "需要处理"
	case "input":
		return "等待回答"
	case "paused":
		return "等待介入"
	case "completed":
		return "已完成"
	case "queued":
		return "排队中"
	case "ready":
		return "准备就绪"
	case "running":
		return "执行中"
	case "failed":
		return "执行失败"
	case "cancelled":
		return "已取消"
	}
	return j.Status
}
func (a *app) teamPage(cx *el.Context) el.Element {
	if a.team.manage.section != "" {
		return a.teamManagementPage(cx)
	}
	s := &a.team
	root := el.Div().ID("team-page").Grow().H(el.Dp(0)).ScrollY().P(24).Gap(16)
	heading := el.Div().Row().Wrap().Items(el.Center).Gap(12).Child(el.Text(map[string]string{"": "团队总览", "attention": "待处理", "routine": "例行任务", "completed": "结果"}[s.filter]).TextSize(20).Medium().Grow())
	pauseLabel := "暂停调度"
	if s.snapshot.Paused {
		pauseLabel = "恢复调度"
	}
	heading.Child(button(pauseLabel, func() {
		paused := !s.snapshot.Paused
		a.teamAction(func(ctx context.Context) error { return a.backend.service.PauseTeam(ctx, paused) })
	}, kit.ButtonGhost).ID("team-pause").Loading(s.busy).Render(cx), button("新建目标", func() { s.manage.editing = ""; a.syncTeamPickers(); s.form = !s.form }, kit.ButtonPrimary).ID("team-new").Render(cx))
	root.Child(heading)
	note := "本机调度已开启 · 切换模式不影响执行"
	if s.snapshot.Paused {
		note = "调度已暂停 · 已派发的任务继续执行"
	}
	root.Child(el.Text(note).TextSize(12).TextColor(theme.Muted), el.Text("桌面或本机调度服务运行时执行例行工作，错过多个周期只补一轮。").TextSize(12).TextColor(theme.Muted))
	active, attention, done := 0, 0, 0
	for _, j := range s.snapshot.Jobs {
		if j.Status == "delegated" || j.Status == "running" || j.Status == "queued" || j.Status == "waiting" {
			active++
		}
		if teamNeedsAttention(j) {
			attention++
		}
		if j.Status == "completed" {
			done++
		}
	}
	metrics := el.Div().Row().Wrap().Gap(12)
	for _, m := range []struct {
		label string
		n     int
	}{{"目标与例行任务", len(s.snapshot.Jobs)}, {"正在推进", active}, {"需要你处理", attention}, {"最近已完成", done}} {
		metrics.Child(el.Div().Row().Items(el.Center).Gap(6).Child(el.Text(m.label).TextSize(12).TextColor(theme.Muted), el.Text(strconv.Itoa(m.n)).TextSize(14).Medium()))
	}
	root.Child(metrics)
	if s.loadErr != "" {
		root.Child(el.Text(s.loadErr).TextSize(13).TextColor(accessWarningColor()))
	}
	if s.err != "" {
		root.Child(el.Div().ID("team-error").P(12).Rounded(8).Bg(theme.Subtle).Child(el.Text(s.err).TextColor(accessWarningColor()).TextSize(13)))
	}
	if s.form {
		root.Child(a.teamForm(cx))
	}
	count := 0
	for _, j := range s.snapshot.Jobs {
		if s.filter == "attention" && !teamNeedsAttention(j) || s.filter == "routine" && j.IntervalMinutes == 0 || s.filter == "completed" && j.Status != "completed" {
			continue
		}
		count++
		root.Child(a.teamJobCard(cx, j))
	}
	if count == 0 {
		root.Child(el.Div().P(36).Rounded(12).Bg(theme.Subtle).Gap(10).Child(el.Text("这里还没有任务").TextSize(18).Medium(), el.Text("创建一个目标立即开始，或设置每天、每周自动执行的例行工作。").TextSize(13).TextColor(theme.Muted)))
	}
	return root
}
func (a *app) teamForm(cx *el.Context) el.Element {
	s := &a.team
	form := el.Div().ID("team-form").P(20).Rounded(12).Bg(theme.Subtle).Gap(14)
	heading, saveLabel := "新建目标 / 例行任务", "保存并启用"
	if s.manage.editing != "" {
		heading, saveLabel = "编辑目标 / 例行任务", "保存修改"
	}
	form.Child(el.Text(heading).TextSize(17).Medium(), field("team-title", "目标名称", &s.title).WFull().Bg(theme.Surface).ReadOnly(s.busy), el.TextArea().ID("team-prompt").Name("团队任务说明").ReadOnly(s.busy).Bind(&s.prompt).Placeholder("希望达成什么？有哪些约束和验收标准？").AutoGrow(3, 8).WFull().TextSize(14).Bg(theme.Surface).Rounded(8).P(12))
	row := el.Div().Row().Wrap().Gap(12)
	for _, p := range []struct {
		label      string
		selectView *kit.SelectView
	}{{"项目", s.workspace}, {"负责人", s.member}, {"工作流", s.workflow}, {"Agent（单 Agent 工作流）", s.harness}, {"权限", s.access}, {"频率", s.frequency}} {
		p.selectView.SetDisabled(s.busy || p.selectView == s.harness && s.workflow.Value() != "single_agent")
		row.Child(el.Div().W(el.Dp(220)).Gap(5).Child(el.Text(p.label).TextSize(12).TextColor(theme.Muted), p.selectView.Render(cx)))
	}
	form.Child(row, el.Text("默认团队工作流使用所选成员的配置；自定义工作流保留节点配置。失败或等待介入时，不会自动创建下一轮。").TextSize(12).TextColor(theme.Muted), el.Div().Row().Gap(8).Child(button(saveLabel, a.createTeamGoal, kit.ButtonPrimary).ID("team-create").Loading(s.busy).Render(cx), button("取消", func() { s.form = false }, kit.ButtonGhost).Loading(s.busy).Render(cx)))
	return form
}
func (a *app) teamJobCard(cx *el.Context, j domain.Job) el.Element {
	card := el.Div().ID("team-job/" + j.ID).P(20).Rounded(12).Bg(theme.Surface).Gap(10)
	statusColor := theme.Muted
	if teamNeedsAttention(j) {
		statusColor = accessWarningColor()
	}
	card.Child(el.Div().Row().Gap(12).Child(el.Text(j.Title).Grow().W(el.Dp(0)).TextSize(16).Medium(), el.Text(teamStatus(j)).TextSize(12).TextColor(statusColor)))
	project := j.WorkspaceID
	for _, w := range a.workspaces {
		if w.ID == j.WorkspaceID {
			project = w.Name
			break
		}
	}
	cadence := "执行一次"
	if j.IntervalMinutes > 0 {
		cadence = fmt.Sprintf("每 %d 分钟", j.IntervalMinutes)
	}
	card.Child(el.Text(fmt.Sprintf("%s · %s · 已派发 %d 轮", project, cadence, j.Runs)).TextSize(12).TextColor(theme.Muted), el.Text(j.Prompt).MaxLines(3).TextSize(13))
	if j.Summary != "" {
		card.Child(el.Text(j.Summary).MaxLines(5).TextSize(13).TextColor(theme.Muted))
	}
	if j.Error != "" {
		card.Child(el.Text(j.Error).TextSize(12).TextColor(accessWarningColor()))
	}
	if j.Enabled && (j.Status == "scheduled" || j.Status == "completed" && j.IntervalMinutes > 0) {
		card.Child(el.Text("下次执行：" + j.NextRun.Local().Format("01-02 15:04")).TextSize(12).TextColor(theme.Muted))
	}
	controls := el.Div().Row().Wrap().Gap(8)
	if j.TaskID != "" {
		label := "查看对话"
		if teamNeedsAttention(j) {
			label = "处理 / 继续"
		}
		controls.Child(button(label, func() { a.openTeamTask(j.TaskID) }, kit.ButtonGhost).Render(cx))
	}
	if j.ParentID != "" {
		card.Child(el.Text("子任务 · " + j.ParentID).TextSize(12).TextColor(theme.Muted))
	}
	action := func(name string) {
		a.teamAction(func(ctx context.Context) error { return a.backend.service.TeamGoalAction(ctx, j.ID, name) })
	}
	if j.RepairTaskID != "" {
		controls.Child(button("查看诊修任务", func() { a.openTeamTask(j.RepairTaskID) }, kit.ButtonGhost).Render(cx))
	} else if j.Status == "failed" || j.Status == "attention" {
		controls.Child(button("诊断并修复", func() {
			a.teamAction(func(ctx context.Context) error { return a.backend.service.RepairTeamGoal(ctx, j.ID) })
		}, kit.ButtonGhost).Loading(a.team.busy).Render(cx))
	}
	if j.Status == "proposed" {
		controls.Child(button("批准执行", func() { action("approve") }, kit.ButtonPrimary).Loading(a.team.busy).Render(cx), button("拒绝提案", func() { action("reject") }, kit.ButtonGhost).Loading(a.team.busy).Render(cx))
	}
	if !domain.Busy(j.Status) {
		controls.Child(button("编辑目标", func() {
			a.syncTeamPickers()
			a.team.manage.editing = j.ID
			a.team.title = j.Title
			a.team.prompt = j.Prompt
			a.team.workspace.SetValue(j.WorkspaceID)
			a.team.workflow.SetValue(j.WorkflowID)
			a.team.harness.SetValue(j.Harness)
			value := j.MemberID
			if value == "" {
				value = "workflow-default"
			}
			a.team.member.SetValue(value)
			a.team.access.SetValue(j.Sandbox)
			a.team.frequency.SetValue(strconv.Itoa(j.IntervalMinutes))
			a.team.form = true
		}, kit.ButtonGhost).Render(cx))
	}
	if !domain.Busy(j.Status) && j.Status != "failed" && j.Status != "proposed" {
		controls.Child(button("再运行一次", func() { action("run") }, kit.ButtonGhost).Loading(a.team.busy).Render(cx))
	}
	if j.IntervalMinutes > 0 || j.Status == "scheduled" || j.Status == "waiting" {
		label, op := "停用", "disable"
		if !j.Enabled {
			label, op = "启用", "enable"
		}
		controls.Child(button(label, func() { action(op) }, kit.ButtonGhost).Loading(a.team.busy).Render(cx))
	}
	// Deleting a goal removes scheduling only; task history remains in Workbench.
	if !domain.Busy(j.Status) {
		controls.Child(button("移除目标", func() { action("delete") }, kit.ButtonGhost).Loading(a.team.busy).Render(cx))
	}
	card.Child(controls)
	if len(j.History) > 1 {
		history := el.Div().Row().Wrap().Gap(6).Child(el.Text("最近运行").TextSize(12).TextColor(theme.Muted))
		for i, h := range j.History {
			if i >= 5 {
				break
			}
			history.Child(button(h.StartedAt.Local().Format("01-02 15:04"), func() { a.openTeamTask(h.TaskID) }, kit.ButtonGhost).Compact(true).Render(cx))
		}
		card.Child(history)
	}
	return card
}

func (a *app) teamSidebar(cx *el.Context, height float32, peek bool) el.Element {
	if a.team.nav == nil {
		a.team.nav = kit.Sidebar().BorderWidth(0).Collapsible(false).SectionTitleWeight(sectionTitleWeight).
			Section("任务", kit.SidebarItem{ID: "channel", Label: "项目频道", Icon: kit.IconInbox}, kit.SidebarItem{ID: "weekly", Label: "团队周报", Icon: kit.IconReceipt}, kit.SidebarItem{ID: "overview", Label: "总览", Icon: kit.IconHome}, kit.SidebarItem{ID: "attention", Label: "待处理", Icon: kit.IconInbox}, kit.SidebarItem{ID: "routine", Label: "例行任务", Icon: kit.IconRetry}, kit.SidebarItem{ID: "completed", Label: "结果", Icon: kit.IconDone}).
			Section("团队管理", kit.SidebarItem{ID: "decisions", Label: "决策收件箱", Icon: kit.IconInbox}, kit.SidebarItem{ID: "members", Label: "团队成员", Icon: kit.IconUser}, kit.SidebarItem{ID: "memory", Label: "长期记忆", Icon: kit.IconArchive}, kit.SidebarItem{ID: "activity", Label: "活动与审计", Icon: kit.IconReceipt}, kit.SidebarItem{ID: "policy", Label: "自主等级与调度", Icon: kit.IconSettings}).
			Section("操作", kit.SidebarItem{ID: "new", Label: "新建目标", Icon: kit.IconPlus}, kit.SidebarItem{ID: "project", Label: "添加项目", Icon: kit.IconFolder}).OnChange(a.selectTeamPage)
	}
	id := a.team.manage.section
	if id == "" {
		id = a.team.filter
	}
	if id == "" {
		id = "overview"
	}
	if a.team.detail {
		id = ""
	}
	nav := a.team.nav
	nav.SetValue(id)
	nav.Width(a.sidebarWidth(cx)).Height(height).Header(el.ViewFunc(func(cx *el.Context) el.Element { return a.sidebarPanelHeader(cx, peek) })).Footer(el.ViewFunc(a.sidebarFooter))
	palette := theme.Current()
	palette.Bg = sidebarPanelColor(peek)
	return cx.Themed(palette, nav)
}

func teamMemberValue(value string) string {
	if value == "workflow-default" {
		return ""
	}
	return value
}

func (a *app) selectTeamPage(id string) {
	a.ui.SidebarPeek = false
	a.ui.SidebarPeekBlocked = true
	a.team.detail = false
	switch id {
	case "project":
		a.newProject()
		return
	case "new":
		a.team.manage.section = ""
		a.team.manage.editing = ""
		a.syncTeamPickers()
		a.team.form = true
	case "overview", "attention", "routine", "completed":
		a.team.manage.section = ""
		a.team.filter = id
		if id == "overview" {
			a.team.filter = ""
		}
	default:
		a.team.manage.section = id
		a.team.manage.policy = nil
	}
	a.loadTeam()
}
