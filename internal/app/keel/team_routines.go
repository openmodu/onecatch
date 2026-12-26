package keeldesktop

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

type routineControls struct {
	every   *kit.SelectView
	enabled *filledToggle
}

func cadenceValue(j domain.Job) string {
	if j.Calendar != "" {
		return j.Calendar
	}
	return strconv.Itoa(j.IntervalMinutes)
}
func parseCadence(value string) (int, string) {
	switch value {
	case domain.DailyMorning, domain.WeekdayMorning:
		return 1440, value
	case domain.MondayMorning:
		return 10080, value
	}
	n, _ := strconv.Atoi(value)
	return n, ""
}
func cadenceLabel(j domain.Job) string {
	switch j.Calendar {
	case domain.DailyMorning:
		return "每天 09:00"
	case domain.WeekdayMorning:
		return "工作日 09:00"
	case domain.MondayMorning:
		return "每周一 09:00"
	}
	return teamCadenceLabel(j.IntervalMinutes)
}

func cadenceOptions(current int, once bool) []kit.SelectOption {
	var entries []kit.SelectOption
	add := func(j domain.Job) {
		entries = append(entries, kit.SelectOption{Value: cadenceValue(j), Label: cadenceLabel(j)})
	}
	if once {
		add(domain.Job{})
	}
	for _, n := range []int{15, 30, 60, 120, 360, 1440, 10080} {
		add(domain.Job{IntervalMinutes: n})
		if current == n {
			current = 0
		}
	}
	if current > 0 {
		add(domain.Job{IntervalMinutes: current})
	}
	for _, calendar := range []string{domain.DailyMorning, domain.WeekdayMorning, domain.MondayMorning} {
		add(domain.Job{Calendar: calendar})
	}
	return entries
}

func (a *app) routineSettingsGroups() []kit.SettingGroup {
	return []kit.SettingGroup{{Title: "例行任务", Items: []kit.SettingItem{{Label: "例行任务", Content: el.ViewFunc(a.routineSettings)}}}}
}

func (a *app) routineSettings(cx *el.Context) el.Element {
	s := &a.team
	root := el.Div().WFull().Gap(12)
	if banner := a.teamSettingsErrorBanner(); banner != nil {
		root.Child(banner)
	}
	if s.snapshot.Paused {
		root.Child(el.Text("调度已暂停。恢复后才会派发任务。").TextColor(accessWarningColor()).TextSize(13))
	}
	root.Child(el.Text("按本机时间定时生成任务。关闭开关不会中断已经派发的任务。").TextSize(13).TextColor(theme.Muted).LineHeight(1.5))
	start := func(sample bool) {
		a.syncTeamPickers()
		s.beginRoutine(sample)
	}
	if s.routineForm {
		root.Child(a.teamForm(cx))
	} else {
		root.Child(el.Div().Row().Wrap().Gap(8).Child(teamActionBtn("新建例行任务", func() { start(false) }, true).Render(cx), teamActionBtn("添加每周项目巡检", func() { start(true) }, false).Render(cx)))
	}
	next := make(map[string]*routineControls)
	for _, j := range s.snapshot.Jobs {
		if j.IntervalMinutes <= 0 || j.JudgeDecisionID != "" || j.Status == "proposed" || j.Status == "rejected" {
			continue
		}
		c := s.routines[j.ID]
		if c == nil {
			id := j.ID
			c = &routineControls{every: teamSelect(cadenceValue(j), cadenceOptions(j.IntervalMinutes, false)...), enabled: newFilledToggle(j.Title, j.Enabled, false)}
			c.enabled.hideLabel = true
			c.enabled.onChange = func(on bool) {
				op := "disable"
				if on {
					op = "enable"
				}
				a.teamAction(func(ctx context.Context) error { return a.backend.service.TeamGoalAction(ctx, id, op) })
			}
			c.every.OnChange(func(value string) {
				minutes, calendar := parseCadence(value)
				a.teamAction(func(ctx context.Context) error {
					return a.backend.service.SetTeamRoutineCadence(ctx, id, minutes, calendar)
				})
			})
		}
		next[j.ID] = c
		if !s.busy && c.every.Value() != cadenceValue(j) {
			c.every.SetEntries(cadenceOptions(j.IntervalMinutes, false)...)
			c.every.SetValue(cadenceValue(j))
		}
		c.enabled.label = j.Title
		c.enabled.SetValue(j.Enabled)
		c.enabled.SetDisabled(s.busy)
		c.every.SetDisabled(s.busy)
		root.Child(el.Div().H(el.Dp(1)).Bg(seamColor), a.routineRow(cx, j, c))
	}
	s.routines = next
	if len(next) == 0 && !s.routineForm {
		root.Child(el.Text("还没有例行任务。可以从每周巡检开始，确认项目和权限后再保存。").TextColor(theme.Muted).TextSize(13).LineHeight(1.5))
	}
	return root
}

func (a *app) routineRow(cx *el.Context, j domain.Job, c *routineControls) el.Element {
	fg := theme.Text
	if !j.Enabled {
		fg = theme.Muted
	}
	owner := "默认负责人"
	for _, member := range a.team.snapshot.Members {
		if member.ID == j.MemberID {
			owner = member.Name
			break
		}
	}
	status := teamStatus(j)
	if j.Enabled && !a.team.snapshot.Paused && (j.Status == "scheduled" || j.Status == "completed") {
		status = "等待派发"
		if j.NextRun.After(time.Now()) {
			status = "下次 " + j.NextRun.Local().Format("01-02 15:04")
		}
	}
	info := el.Div().Gap(5).Child(el.Text(j.Title).TextSize(15).Medium().TextColor(fg), el.Text(strings.TrimSpace(j.Prompt)).TextSize(13).LineHeight(1.45).TextColor(theme.Muted).MaxLines(3), el.Text(owner+" · "+a.teamWorkspaceName(j.WorkspaceID)+" · "+status).TextSize(12).TextColor(theme.Muted))
	controls := el.Div().Row().Items(el.Center).Gap(10).Child(el.Div().W(el.Dp(143)).Child(teamFieldBox(c.every.Render(cx))), c.enabled.Render(cx))
	w, _ := cx.ViewportSize()
	if !a.sidebarCollapsed(cx) {
		w -= a.sidebarWidth(cx)
	}
	row := el.Div().Gap(12)
	if w >= 760 {
		row.Row().Items(el.Center)
		info.Grow().W(el.Dp(0))
	}
	actions := el.Div().Row().Wrap().Gap(6).Child(button("查看详情", func() { a.team.jobID = j.ID; a.selectTeamPage("job") }, kit.ButtonGhost).Compact(true).Size(26).Render(cx))
	if j.Enabled && !a.team.snapshot.Paused && !domain.Busy(j.Status) && j.Status != "failed" {
		actions.Child(teamActionBtn("立即运行", func() {
			a.teamAction(func(ctx context.Context) error { return a.backend.service.TeamGoalAction(ctx, j.ID, "run") })
		}, false).Loading(a.team.busy).Render(cx))
	}
	return el.Div().Gap(6).Child(row.Child(info, controls), actions)
}

// The goal and routine editors reuse controls. Preserve the previous draft and
// its project/access selection when a template is opened from settings.
type teamGoalDraft struct {
	title, prompt, editing, workspace, workflow, harness, member, access, frequency string
}

func (s *teamState) beginRoutine(sample bool) {
	s.previousGoal = teamGoalDraft{s.title, s.prompt, s.manage.editing, s.workspace.Value(), s.workflow.Value(), s.harness.Value(), s.member.Value(), s.access.Value(), s.frequency.Value()}
	s.title, s.prompt, s.manage.editing = "", "", ""
	s.form = false
	s.routineForm = true
	s.frequency.SetEntries(cadenceOptions(0, false)...)
	s.frequency.SetValue("1440")
	s.member.SetValue("workflow-default")
	s.workflow.SetValue("team_lead")
	s.access.SetValue("read-only")
	if sample {
		s.title = "每周项目巡检"
		s.prompt = "检查本项目近期变更、测试状态和待处理风险，给出有证据的简报。"
		s.frequency.SetValue(domain.MondayMorning)
	}
}

func (s *teamState) closeRoutine() {
	if !s.routineForm {
		return
	}
	d := s.previousGoal
	s.title, s.prompt, s.manage.editing = d.title, d.prompt, d.editing
	s.workspace.SetValue(d.workspace)
	s.workflow.SetValue(d.workflow)
	s.harness.SetValue(d.harness)
	s.member.SetValue(d.member)
	s.access.SetValue(d.access)
	n, _ := parseCadence(d.frequency)
	s.frequency.SetEntries(cadenceOptions(n, true)...)
	s.frequency.SetValue(d.frequency)
	s.previousGoal = teamGoalDraft{}
	s.routineForm = false
}
