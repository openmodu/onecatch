package keeldesktop

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/openmodu/onecatch/internal/service/teamengine"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	domain "github.com/openmodu/onecatch/internal/domain/team"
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

func cadenceLabel(j domain.Job) string {
	for _, p := range routinePeriods {
		if strings.HasPrefix(j.Calendar, p.Value+" ") {
			return p.Label + strings.TrimPrefix(j.Calendar, p.Value)
		}
	}
	return teamCadenceLabel(j.IntervalMinutes)
}
func (a *app) teamRoutinesPage(cx *el.Context) el.Element {
	return el.Div().ID("team-routines").Grow().H(el.Dp(0)).ScrollY().Px(24).Child(
		el.Div().WFull().Items(el.Center).Py(24).Child(a.routineListContent(cx)))
}

func routineIntervals(current string) []kit.SelectOption {
	values := []string{"15m", "30m", "1h", "hourly", "2h", "3h", "6h", "12h", "1d", "daily 09:00", "weekdays 09:00", "weekly MON 09:00"}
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

	root.Child(el.Div().Row().Items(el.Center).Gap(10).Child(el.Text("团队例行任务").Grow().TextSize(13), teamActionBtn("打开本机网页", a.openTeamWeb, false).Render(cx)))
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
				var rows []teamengine.Routine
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
