package keeldesktop

import (
	"context"
	"fmt"
	"image/color"
	"slices"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

func teamDot(c color.NRGBA) el.Element { return el.Div().NoShrink().Size(el.Dp(7)).Rounded(4).Bg(c) }

func teamActivity(j domain.Job) time.Time {
	t := j.LastActivityAt
	if t.IsZero() {
		t = j.DispatchedAt
	}
	if t.IsZero() {
		t = j.CreatedAt
	}
	return t
}
func teamAge(j domain.Job) string {
	t := teamActivity(j)
	if t.IsZero() {
		return teamStatus(j)
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时", int(d.Hours()))
	default:
		return t.Local().Format("01-02")
	}
}

func teamBuckets(jobs []domain.Job) (running, queued, recent []domain.Job) {
	for _, j := range jobs {
		if j.JudgeDecisionID != "" || j.Status == "proposed" {
			continue
		}
		if j.Status == "scheduled" && j.IntervalMinutes > 0 && (!j.Enabled || j.NextRun.After(time.Now())) {
			continue
		}
		switch j.Status {
		case "running", "dispatching":
			running = append(running, j)
		case "ready", "queued", "scheduled", "delegated", "waiting":
			if j.Enabled || domain.Busy(j.Status) {
				queued = append(queued, j)
			} else {
				recent = append(recent, j)
			}
		default:
			recent = append(recent, j)
		}
	}
	slices.SortStableFunc(recent, func(a, b domain.Job) int {
		return teamActivity(b).Compare(teamActivity(a))
	})
	return running, queued, recent[:min(6, len(recent))]
}

func teamSideRow(cx *el.Context, id, label, hint string, c color.NRGBA, selected bool, click func()) el.Element {
	return button(label, click, kit.ButtonGhost).ID("team-row/" + id).Name(label).Compact(true).Size(32).Selected(selected).Content(el.ViewFunc(func(cx *el.Context) el.Element {
		row := el.Div().Row().WFull().Items(el.Center).Gap(8).Child(teamDot(c), el.Text(label).TextSize(13).MaxLines(1).Grow().W(el.Dp(0)))
		if hint != "" {
			row.Child(el.Text(hint).TextSize(11).TextColor(theme.Muted).MaxLines(1))
		}
		return row
	})).Render(cx).(*el.DivEl).WFull().Px(9).Rounded(9).Justify(el.Start)
}

func (a *app) teamSidebar(cx *el.Context, height float32, peek bool) el.Element {
	s := &a.team
	nav := el.Div().ID("team-navigation").Grow().H(el.Dp(0)).ScrollY().Gap(2).Py(6)
	link := func(id, label, icon string) {
		selected := s.detail == nil && (s.view == id || id == "topic/"+s.topicSlug && s.view == "topic")
		nav.Child(listOption(cx, "team-nav/"+id, label, uiassets.Lucide(cx, icon, 16, theme.Text), func() { a.selectTeamPage(id) }, selected, false))
	}
	section := func(name string, n int, fold *bool) {
		row := el.Div().Row().WFull().Items(el.Center).Gap(6).Child(el.Text(name).TextSize(11).Medium().TextColor(theme.Muted), el.Div().Grow())
		if n > 0 {
			row.Child(el.Text(fmt.Sprint(n)).TextSize(11).TextColor(theme.Muted))
		}
		if fold != nil {
			icon := "chevron-down"
			if *fold {
				icon = "chevron-right"
			}
			row.Child(uiassets.Lucide(cx, icon, 12, theme.Muted))
			nav.Child(el.Div().Pt(10).Child(button(name, func() { *fold = !*fold }, kit.ButtonGhost).Compact(true).Size(24).Content(el.ViewFunc(func(*el.Context) el.Element { return row })).Render(cx).(*el.DivEl).WFull().Px(9)))
		} else {
			nav.Child(row.Px(9).Pt(14).Pb(5))
		}
	}
	empty := func(text string) { nav.Child(el.Text(text).TextSize(12).TextColor(theme.Muted).Px(9).Py(4)) }
	link("channel", "主会话", "message-square")
	var pending []el.Element
	add := func(id, title string) {
		pending = append(pending, teamSideRow(cx, id, title, "", accessWarningColor(), s.view == "pending" && s.focusID == id, func() { s.focusID = id; a.selectTeamPage("pending") }))
	}
	for _, p := range s.livePerms {
		add("perm/"+p.RunID+"/"+p.RequestID, "审批 · "+p.JobTitle)
	}
	for _, d := range s.snapshot.Decisions {
		if !d.Applied && !d.Closed {
			add("decision/"+d.ID, d.Question)
		}
	}
	for _, j := range s.snapshot.Jobs {
		if j.Status == "proposed" {
			add("proposal/"+j.ID, j.Title)
		}
	}
	section("待你决定", len(pending), nil)
	if len(pending) == 0 {
		empty("暂无待办")
	} else {
		nav.Child(pending...)
	}
	running, queued, recent := teamBuckets(s.snapshot.Jobs)
	jobRow := func(j domain.Job, hint string, c color.NRGBA) {
		if teamNeedsAttention(j) {
			c = accessWarningColor()
			hint = teamStatus(j)
		}
		selected := (s.view == "job" || s.detail != nil) && s.jobID == j.ID
		nav.Child(teamSideRow(cx, "job/"+j.ID, j.Title, hint, c, selected, func() { a.openTeamJob(j) }))
	}
	section("进行中", len(running), nil)
	if len(running) == 0 {
		empty("当前空闲")
	}
	for _, j := range running {
		jobRow(j, teamAge(j), theme.Success)
	}
	if len(recent) > 0 {
		shown := recent[:min(3, len(recent))]
		section("最近", len(shown), nil)
		for _, j := range shown {
			jobRow(j, teamAge(j), theme.Muted)
		}
	}
	if len(queued) > 0 {
		section("排队", len(queued), &s.hideQueue)
		if !s.hideQueue {
			for _, j := range queued {
				jobRow(j, teamStatus(j), theme.Warning)
			}
		}
	}
	section("频道与记录", 0, nil)
	for _, ch := range s.snapshot.Channels {
		if ch.Archived {
			continue
		}
		label := "# " + ch.Name
		if n := a.teamUnreadCount(ch.Slug); n > 0 {
			label += fmt.Sprintf(" (%d)", n)
		}
		link("topic/"+ch.Slug, label, "blocks")
	}
	label := "简报"
	if n := a.teamBriefingCount(); n > 0 {
		label += fmt.Sprintf(" (%d)", n)
	}
	link("briefing", label, "file-text")
	link("tasks", "全部任务", "list-tree")
	link("routine", "例行任务", "play")
	link("memory", "记忆", "book-open")
	link("activity", "周报与审计", "history")

	return el.Div().ID("team-sidebar").W(el.Dp(a.sidebarWidth(cx))).H(el.Dp(height)).NoShrink().Bg(sidebarPanelColor(peek)).P(theme.SpaceLg).Gap(4).Child(
		a.sidebarPanelHeader(cx, peek), nav, a.sidebarFooter(cx))
}

func (a *app) teamToolbar(cx *el.Context) el.Element {
	s := &a.team
	row := el.Div().Row().Gap(6).Items(el.Center).Pr(12)
	if s.detail != nil {
		row.Child(button("返回上一页", a.closeTeamTask, kit.ButtonGhost).Compact(true).Size(28).Render(cx))
	} else if s.view != "channel" && s.view != "" {
		row.Child(button("返回主会话", func() { a.selectTeamPage("channel") }, kit.ButtonGhost).Compact(true).Size(28).Render(cx))
	}
	status, c := "调度中", theme.Success
	if s.snapshot.Paused {
		status, c = "已暂停", theme.Muted
	}
	if s.loadErr != "" {
		status, c = "同步失败", accessWarningColor()
	}
	row.Child(teamDot(c), el.Text(status).TextSize(12).TextColor(theme.Muted))
	if s.menu == nil {
		s.menu = kit.Popover(el.ViewFunc(func(cx *el.Context) el.Element {
			col := el.Div().Gap(2)
			action := func(id, label, icon string, fn func()) {
				col.Child(listOption(cx, "team-"+id, label, uiassets.Lucide(cx, icon, 15, theme.Text), func() { s.menu.SetValue(false); fn() }, false, s.busy))
			}
			action("new", "新建目标", "plus", func() { a.selectTeamPage("tasks"); s.manage.editing = ""; a.syncTeamPickers(); s.form = true })
			action("routine", "例行任务", "play", func() { a.selectTeamPage("routine") })
			action("project", "添加项目", "folder", a.newProject)
			if s.view == "channel" {
				action("latest", "跳到最新", "arrow-down", func() { s.scrollVersion++ })
			}
			action("read", "全部已读", "check", func() {
				a.teamAction(func(ctx context.Context) error { return a.backend.service.MarkTeamFeedRead(ctx, "") })
			})
			action("briefing", "幕僚长巡检", "sparkles", func() {
				ws := s.workspace.Value()
				a.teamAction(func(ctx context.Context) error { _, err := a.backend.service.RequestTeamBriefing(ctx, ws); return err })
			})
			pause := !s.snapshot.Paused
			label := "暂停调度"
			if !pause {
				label = "恢复调度"
			}
			action("pause", label, "clock", func() {
				a.teamAction(func(ctx context.Context) error { return a.backend.service.PauseTeam(ctx, pause) })
			})
			return col
		})).Width(178).Placement(el.Bottom, el.End)
		s.menu.Trigger(el.ViewFunc(func(cx *el.Context) el.Element {
			return button("团队操作", s.menu.Toggle, kit.ButtonGhost).ID("team-actions").Name("团队操作").Compact(true).Size(28).Content(el.ViewFunc(func(*el.Context) el.Element { return uiassets.Lucide(cx, "ellipsis", 16, theme.Text) })).Render(cx)
		}))
	}
	return row.Child(s.menu.Render(cx))
}
