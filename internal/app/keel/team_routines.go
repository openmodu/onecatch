package keeldesktop

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/nooproutines"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type routineControls struct {
	enabled *filledToggle
	current string
	every   *kit.SelectView
}

var routinePeriods = []kit.SelectOption{
	{Value: "daily", Label: "每天"}, {Value: "weekdays", Label: "工作日"},
	{Value: "weekly MON", Label: "每周一"}, {Value: "weekly TUE", Label: "每周二"},
	{Value: "weekly WED", Label: "每周三"}, {Value: "weekly THU", Label: "每周四"},
	{Value: "weekly FRI", Label: "每周五"}, {Value: "weekly SAT", Label: "每周六"}, {Value: "weekly SUN", Label: "每周日"},
}

func cadenceValue(j domain.Job) string {
	if j.Calendar != "" {
		return j.Calendar
	}
	return strconv.Itoa(j.IntervalMinutes)
}
func parseCadence(value string) (int, string) {
	if n := domain.CalendarMinutes(value); n > 0 {
		return n, value
	}
	n, _ := strconv.Atoi(value)
	return n, ""
}
func cadenceLabel(j domain.Job) string {
	for _, p := range routinePeriods {
		if strings.HasPrefix(j.Calendar, p.Value+" ") {
			return p.Label + strings.TrimPrefix(j.Calendar, p.Value)
		}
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

func (a *app) teamRoutinesPage(cx *el.Context) el.Element {
	return el.Div().ID("team-routines").Grow().H(el.Dp(0)).ScrollY().Px(24).Child(
		el.Div().WFull().Items(el.Center).Py(24).Child(a.routineListContent(cx)))
}

func routineIntervals(current string) []kit.SelectOption {
	values := []string{"15m", "30m", "1h", "2h", "6h", "1d"}
	if current != "" && !slices.Contains(values, current) {
		values = append(values, current)
	}
	var options []kit.SelectOption
	for _, v := range values {
		label := v
		if v == "hourly" {
			label = "每小时"
		} else if len(v) > 1 {
			if n, err := strconv.Atoi(v[:len(v)-1]); err == nil {
				unit := map[byte]string{'m': "分钟", 'h': "小时", 'd': "天"}[v[len(v)-1]]
				if unit != "" {
					label = "每 " + strconv.Itoa(n) + " " + unit
					if n == 1 {
						label = "每" + unit
					}
				}
			} else if i := strings.LastIndexByte(v, ' '); i >= 0 {
				for _, p := range routinePeriods {
					if p.Value == v[:i] {
						label = p.Label + v[i:]
					}
				}
			}
		}
		options = append(options, kit.SelectOption{Value: v, Label: label})
	}
	return options
}

// Refresh an open list on a configuration task's terminal transition, without
// spawning Bun on every idle team poll.
func routineConfigFinished(previous, current []domain.Job) bool {
	var old map[string]domain.Job
	for _, j := range current {
		if j.WorkspaceID != domain.RoutineWorkspace || (j.Source != domain.WorkflowCoachSource && j.Source != "owner@chat") || j.Status != "completed" {
			continue
		}
		if old == nil {
			old = make(map[string]domain.Job)
			for _, prior := range previous {
				if prior.WorkspaceID == domain.RoutineWorkspace {
					old[prior.ID] = prior
				}
			}
		}
		if prior := old[j.ID]; prior.Status != j.Status || prior.TaskID != j.TaskID || prior.Summary != j.Summary {
			return true
		}
	}
	return false
}

func (a *app) loadRoutines() {
	s := &a.team
	if s.routineLoading {
		return
	}
	s.routineLoading = true
	go func() {
		rows, err := a.backend.service.TeamRoutines(a.ctx)
		core.UpdateIf(func() bool {
			s.routineLoading = false
			if a.closed {
				return false
			}
			if err != nil {
				s.routineError = err.Error()
			} else {
				s.routineError = ""
				s.routineList = rows
			}
			return a.teamHome() && s.view == "routine" && s.detail == nil
		})
	}()
}

func (a *app) routineListContent(cx *el.Context) el.Element {
	s := &a.team
	root := el.Div().WFull().MaxW(el.Dp(860)).Gap(12)
	if s.routineError != "" {
		root.Child(el.Text(s.routineError).TextColor(accessWarningColor()).TextSize(13))
	}
	if s.routineLoading && len(s.routineList) == 0 {
		return root.Child(el.Text("正在加载例行任务…").TextColor(theme.Muted))
	}
	if banner := a.teamSettingsErrorBanner(); banner != nil {
		root.Child(banner)
	}
	if s.routineDraft == nil {
		root.Child(el.Div().Row().Items(el.Center).Gap(10).Child(
			el.Text("管理运行时间和开关").Grow().TextSize(13).TextColor(theme.Muted),
			teamActionBtn("添加例行任务", a.openRoutineDraft, true).ID("routine-add").Render(cx)))
	} else {
		root.Child(a.routineForm(cx))
	}
	next := map[string]*routineControls{}
	for i, r := range s.routineList {
		if i > 0 {
			root.Child(el.Div().H(el.Dp(1)).Bg(seamColor))
		}
		c := s.routines[r.Name]
		if c == nil {
			c = &routineControls{every: teamSelect(r.Every, routineIntervals(r.Every)...), enabled: newFilledToggle(r.Name, r.Enabled, false)}
			c.enabled.hideLabel = true
			save := func(every string, on *bool) {
				var rows []nooproutines.Rule
				a.teamAction(func(ctx context.Context) error {
					if err := a.backend.service.PatchTeamRoutine(ctx, r.Name, every, on); err != nil {
						return err
					}
					var err error
					rows, err = a.backend.service.TeamRoutines(ctx)
					return err
				}, func() { s.routineList = rows })
			}
			c.enabled.onChange = func(on bool) { save("", &on) }
			c.every.OnChange(func(v string) { save(v, nil) })
		}
		next[r.Name] = c
		busy := s.busy || s.routineLoading
		if !busy {
			if c.every.Value() != r.Every || c.current != r.Every {
				c.current = r.Every
				c.every.SetEntries(routineIntervals(r.Every)...)
				c.every.SetValue(r.Every)
			}
			c.enabled.SetValue(r.Enabled)
		}
		c.enabled.SetDisabled(busy)
		c.every.SetDisabled(busy)
		color := theme.Text
		if !r.Enabled {
			color = theme.Muted
		}
		title := el.Div().Row().Wrap().Gap(8).Items(el.Center).Child(el.Text(r.Name).TextSize(14.5).Medium().TextColor(color))
		if r.Agent != "" {
			title.Child(el.Text(r.Agent).TextSize(12.5).TextColor(theme.Muted))
		}
		scope := "团队级"
		if r.WorkspaceID != "" {
			scope = a.teamWorkspaceName(r.WorkspaceID)
		}
		title.Child(el.Text(scope).TextSize(12.5).TextColor(theme.Muted))
		if r.Harness != "" {
			runtime := r.Harness
			if r.Model != "" {
				runtime += " · " + r.Model
			}
			title.Child(el.Text(runtime).TextSize(12.5).TextColor(theme.Muted))
		}
		info := el.Div().Gap(3).Child(title)
		if r.Desc != "" {
			info.Child(el.Text(r.Desc).TextSize(12.5).LineHeight(1.44).TextColor(theme.Muted))
		}
		controls := el.Div().Row().Gap(10).Items(el.Center).Child(el.Div().Row().Items(el.Center).Gap(4).Px(8).Rounded(8).Border(1, seamColor).Child(el.Text("运行").TextSize(12).TextColor(theme.Muted), el.Div().W(el.Dp(124)).Child(c.every.Render(cx))), c.enabled.Render(cx))
		row := el.Div().Gap(10)
		if w, _ := cx.ViewportSize(); w >= 800 {
			row.Row().Items(el.Center)
			info.Grow().W(el.Dp(0))
		}
		root.Child(row.Child(info, controls))
	}
	s.routines = next
	return root
}

type routineDraft struct {
	name, prompt, clock             string
	period, project, harness, model *kit.SelectView
	modelHint                       string
	cancelModels                    context.CancelFunc
}

func (a *app) openRoutineDraft() {
	opts := slices.Clone(routinePeriods)
	for _, interval := range routineIntervals("") {
		if interval.Value != "1d" { // Daily runs use the local clock above.
			opts = append(opts, interval)
		}
	}
	projects := []kit.SelectOption{{Value: domain.RoutineWorkspace, Label: "团队级（不指定项目）"}}
	for _, w := range a.workspaces {
		if !w.Hidden && w.RemoteFS == nil && w.Path != "" {
			projects = append(projects, kit.SelectOption{Value: w.ID, Label: w.Name})
		}
	}
	var lead string
	for _, m := range a.team.snapshot.Members {
		if m.ID == "lead" && m.Enabled {
			lead = m.Harness
			break
		}
	}
	harnesses := []kit.SelectOption{}
	for _, r := range a.runtimes {
		label := r.Name
		if r.ID == lead {
			label += "（默认）"
		}
		harnesses = append(harnesses, kit.SelectOption{Value: r.ID, Label: label, Disabled: !r.Enabled || !r.Available})
	}
	d := &routineDraft{clock: "09:00", period: teamSelect("daily", opts...), project: teamSelect(domain.RoutineWorkspace, projects...), harness: teamSelect(lead, harnesses...).Hint("团队默认")}
	a.team.routineDraft = d
	d.harness.OnChange(func(string) { a.loadRoutineModels(d) })
	d.project.OnChange(func(string) { a.loadRoutineModels(d) })
	a.loadRoutineModels(d)
}

const routineDefaultModel = "__default"

func (a *app) loadRoutineModels(d *routineDraft) {
	if d.cancelModels != nil {
		d.cancelModels()
	}
	h := d.harness.Value()
	settings := a.settings.Runtimes[h]
	picker := teamSelect(routineDefaultModel, kit.SelectOption{Value: routineDefaultModel, Label: "默认模型"})
	d.model = picker
	d.modelHint = ""
	if h == "" || a.window == nil {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	d.cancelModels = cancel
	d.modelHint = "正在读取可用模型…"
	path := a.workspaceForID(d.project.Value()).Path
	service := a.backend.service
	go func() {
		defer cancel()
		cfg, _, err := inspectRuntimeConfiguration(ctx, service, h, settings, path)
		if ctx.Err() != nil {
			return
		}
		core.UpdateIf(func() bool {
			if a.closed || a.team.routineDraft != d || d.model != picker {
				return false
			}
			d.setModels(cfg, settings.DefaultModel, err)
			return a.teamHome() && a.team.view == "routine"
		})
	}()
}

func (d *routineDraft) setModels(cfg agentrun.HarnessConfiguration, fallback string, err error) {
	label := "默认模型"
	if model := firstProfileValue(fallback, cfg.Model); model != "" {
		for _, m := range cfg.Models {
			if m.Model == model {
				model = firstProfileValue(m.DisplayName, model)
				break
			}
		}
		label += " · " + model
	}
	options := []kit.SelectOption{{Value: routineDefaultModel, Label: label}}
	d.modelHint = ""
	if err != nil {
		d.modelHint = "无法读取模型列表，可使用默认模型。"
	} else {
		for _, m := range cfg.Models {
			if m.Model == "" {
				continue
			}
			options = append(options, kit.SelectOption{Value: m.Model, Label: firstProfileValue(m.DisplayName, m.Model)})
		}
		if len(options) == 1 {
			d.modelHint = "该 Harness 未提供模型列表，将使用默认模型。"
		}
	}
	d.model.SetEntries(options...)
	d.model.SetValue(routineDefaultModel)
}

func (a *app) closeRoutineDraft() {
	if d := a.team.routineDraft; d != nil && d.cancelModels != nil {
		d.cancelModels()
	}
	a.team.routineDraft = nil
}

func (d *routineDraft) usesClock() bool {
	return slices.ContainsFunc(routinePeriods, func(o kit.SelectOption) bool { return o.Value == d.period.Value() })
}

func (d *routineDraft) every() string {
	value := d.period.Value()
	if d.usesClock() {
		return value + " " + strings.TrimSpace(d.clock)
	}
	return value
}

func (d *routineDraft) input() nooproutines.CreateInput {
	name, prompt, every := d.name, d.prompt, d.every()
	project := d.project.Value()
	if project == domain.RoutineWorkspace {
		project = ""
	}
	input := nooproutines.CreateInput{Name: name, Prompt: prompt, Every: every, WorkspaceID: project, Harness: d.harness.Value()}
	if d.model.Value() != routineDefaultModel {
		input.Model = d.model.Value()
	}
	return input
}

func (a *app) createRoutine() {
	s := &a.team
	if s.busy || s.routineLoading || s.routineDraft == nil {
		return
	}
	input := s.routineDraft.input()
	var rows []nooproutines.Rule
	a.teamAction(func(ctx context.Context) error {
		var err error
		rows, err = a.backend.service.CreateTeamRoutine(ctx, input)
		return err
	}, func() {
		// Show the saved rule in place of the form, without reordering the file.
		if i := slices.IndexFunc(rows, func(r nooproutines.Rule) bool { return r.Name == strings.TrimSpace(input.Name) }); i > 0 {
			added := rows[i]
			copy(rows[1:i+1], rows[:i])
			rows[0] = added
		}
		a.closeRoutineDraft()
		s.routineError = ""
		s.routineList = rows
	})
}

func (a *app) routineForm(cx *el.Context) el.Element {
	s := &a.team
	d := s.routineDraft
	d.period.SetDisabled(s.busy)
	d.project.SetDisabled(s.busy)
	d.harness.SetDisabled(s.busy)
	d.model.SetDisabled(s.busy || len(d.model.Entries()) < 2)
	runtime := el.Div().Gap(5)
	pickers := el.Div().Grid(2).Gap(12).Items(el.Stretch)
	for _, field := range []struct {
		label  string
		picker *kit.SelectView
	}{{"Harness", d.harness}, {"模型", d.model}} {
		pickers.Child(el.Div().Gap(5).Items(el.Stretch).Child(el.Text(field.label).TextSize(12).TextColor(theme.Muted), teamFieldBox(field.picker.Render(cx))))
	}
	runtime.Child(pickers)
	if d.modelHint != "" {
		runtime.Child(el.Text(d.modelHint).TextSize(12).TextColor(theme.Muted))
	}
	project := el.Div().Row().Items(el.Center).Gap(8).Child(
		el.Text("执行项目").TextSize(13).TextColor(theme.Muted),
		el.Div().Grow().W(el.Dp(0)).Child(teamFieldBox(d.project.Render(cx))))
	when := el.Div().Row().Wrap().Gap(8).Items(el.Center).Child(
		el.Text("运行时间").TextSize(13).TextColor(theme.Muted),
		el.Div().W(el.Dp(125)).Child(teamFieldBox(d.period.Render(cx))))
	if d.usesClock() {
		when.Child(field(cx, "routine-clock", "HH:MM", &d.clock).W(el.Dp(82)).H(el.Dp(34)).Border(1, seamColor).ReadOnly(s.busy))
	}
	cancel := func() {
		if !s.busy {
			a.closeRoutineDraft()
			s.err = ""
		}
	}
	return teamCard().P(16).Gap(12).Child(
		el.Text("添加例行任务").Medium().TextSize(16),
		field(cx, "routine-name", "任务名称", &d.name).WFull().H(el.Dp(36)).Border(1, seamColor).ReadOnly(s.busy),
		textArea(cx, "routine-prompt", "任务内容", &d.prompt, 3, 7).Placeholder("希望团队做什么？例如，整理昨天的团队日志，列出待跟进事项。").WFull().Border(1, seamColor).ReadOnly(s.busy),
		project, runtime, when,
		el.Div().Row().Wrap().Items(el.Center).Gap(10).Child(
			el.Text("保存后启用，由团队协调员执行。").TextSize(12).TextColor(theme.Muted),
			el.Div().Grow(),
			teamActionBtn("取消", cancel, false).Render(cx),
			teamActionBtn("保存并启用", a.createRoutine, true).ID("routine-save").Loading(s.busy || s.routineLoading).Render(cx)))
}
