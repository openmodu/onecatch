package keeldesktop

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"slices"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamrun"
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

func teamNavButton(cx *el.Context, id, name string, row el.Element, selected bool, height float32, click func()) el.Element {
	btn := button(name, click, kit.ButtonGhost).ID(id).Name(name).Selected(selected).Compact(true).Size(height).
		Content(el.ViewFunc(func(*el.Context) el.Element { return row })).Render(cx).(*el.DivEl).WFull().Px(9).Rounded(10).Justify(el.Start).FocusStyle(neutralFocus)
	if selected {
		btn.Bg(mixColor(theme.Primary, theme.Surface, .10))
	}
	return btn
}

func (a *app) teamSidebar(cx *el.Context, height float32, peek bool) el.Element {
	s := &a.team
	nav := el.Div().ID("team-navigation").Grow().H(el.Dp(0)).ScrollY().Gap(4).Py(10)
	link := func(id, label, icon string, count int) {
		selected := s.detail == nil && (s.view == id || id == "topic/"+s.topicSlug && s.view == "topic")
		fg := theme.Text
		if selected {
			fg = theme.PrimaryText
		}
		row := el.Div().Row().Items(el.Center).WFull().Gap(9).Child(uiassets.Lucide(cx, icon, 16, fg), el.Text(label).TextColor(fg).TextSize(13).MaxLines(1).Grow().W(el.Dp(0)))
		if count > 0 {
			label += fmt.Sprintf(" (%d)", count)
			row.Child(el.Div().NoShrink().MinW(el.Dp(19)).H(el.Dp(19)).Px(5).Center().Rounded(10).Bg(theme.Surface).Border(1, teamTintedBg(theme.Warning, 95)).Child(el.Text(fmt.Sprint(count)).TextSize(11).Medium().TextColor(theme.Warning)))
		}
		nav.Child(teamNavButton(cx, "team-nav/"+id, label, row, selected, 36, func() { a.selectTeamPage(id) }))
	}
	section := func(name string, n int, fold *bool) {
		row := el.Div().Row().WFull().Items(el.Center).Gap(8).Child(el.Text(name).TextSize(12).Medium().TextColor(theme.Muted), el.Div().Grow())
		if n > 0 {
			row.Child(el.Text(fmt.Sprint(n)).TextSize(12).TextColor(theme.Muted))
		}
		header := el.Div().WFull().Pt(8)
		if fold != nil {
			icon := "chevron-down"
			if *fold {
				icon = "chevron-right"
			}
			row.Child(uiassets.Lucide(cx, icon, 14, theme.Muted))
			header.Child(button(name, func() { *fold = !*fold }, kit.ButtonGhost).Compact(true).Size(32).Content(el.ViewFunc(func(*el.Context) el.Element { return row })).Render(cx).(*el.DivEl).WFull().Px(9))
		} else {
			header.Child(row.Px(9).H(el.Dp(32)))
		}
		nav.Child(header)
	}
	link("channel", "主会话", "message-square", 0)
	if requests := a.teamRequests(); len(requests) > 0 {
		section("待你决定", len(requests), nil)
		for _, req := range requests {
			row := el.Div().Row().WFull().Items(el.Center).Gap(8).Child(uiassets.Lucide(cx, "shield-alert", 15, theme.Warning), el.Text(req.title).TextSize(13).MaxLines(1).Grow().W(el.Dp(0)))
			nav.Child(teamNavButton(cx, "team-row/"+req.id, req.title, row, s.detail == nil && s.view == "pending" && s.focusID == req.id, 32, func() { s.focusID = req.id; a.selectTeamPage("pending") }))
		}
	}
	running, queued, recent := teamBuckets(s.snapshot.Jobs)
	jobRow := func(j domain.Job, c color.NRGBA) {
		if teamNeedsAttention(j) {
			c = accessWarningColor()
		}
		selected := s.view == "job" && s.jobID == j.ID
		if s.detail != nil {
			selected = s.detail.taskID == j.TaskID || s.detail.taskID == j.RunID
		}
		member := a.teamJobMember(j)
		fg := theme.Text
		if selected {
			fg = theme.PrimaryText
		}
		who := member
		if project := a.teamWorkspaceName(j.WorkspaceID); project != "" {
			who = project + " · " + member
		}
		meta := el.Div().Row().WFull().Items(el.Center).Gap(5).Child(teamDot(c), el.Text(who+" · "+teamStatus(j)).TextSize(11).TextColor(theme.Muted).MaxLines(1).Grow().W(el.Dp(0)))
		if !teamActivity(j).IsZero() {
			meta.Child(el.Text(teamAge(j)).TextSize(11).TextColor(theme.Muted).MaxLines(1))
		}
		row := el.Div().Row().WFull().Items(el.Center).Gap(8).Child(uiassets.TeamAvatar(cx, member, 26),
			el.Div().Grow().W(el.Dp(0)).Gap(3).Child(el.Text(j.Title).TextSize(13).TextColor(fg).MaxLines(1), meta))
		nav.Child(teamNavButton(cx, "team-row/job/"+j.ID, j.Title, row, selected, 48, func() { a.openTeamJob(j) }))
	}
	if len(running) > 0 {
		section("进行中", len(running), nil)
		for _, j := range running {
			jobRow(j, theme.Success)
		}
	}
	if len(queued) > 0 {
		section("排队", len(queued), &s.hideQueue)
		if !s.hideQueue {
			for _, j := range queued {
				jobRow(j, theme.Warning)
			}
		}
	}
	if len(recent) > 0 {
		section("最近", len(recent), &s.hideRecent)
		if !s.hideRecent {
			for _, j := range recent {
				jobRow(j, theme.Muted)
			}
		}
	}
	section("频道与记录", 0, nil)
	for _, ch := range s.snapshot.Channels {
		if ch.Archived {
			continue
		}
		link("topic/"+ch.Slug, "# "+ch.Name, "blocks", a.teamUnreadCount(ch.Slug))
	}
	link("briefing", "简报", "file-text", a.teamBriefingCount())
	link("tasks", "全部任务", "list-tree", 0)
	link("routine", "例行任务", "play", 0)
	link("memory", "记忆", "book-open", 0)
	link("activity", "周报与审计", "history", 0)

	return el.Div().ID("team-sidebar").W(el.Dp(a.sidebarWidth(cx))).H(el.Dp(height)).NoShrink().Bg(sidebarPanelColor(peek)).P(theme.SpaceLg).Gap(4).Child(
		a.sidebarPanelHeader(cx, peek), nav, a.sidebarFooter(cx))
}

func (s *teamState) schedulerStatus() (string, color.NRGBA) {
	if s.loadErr != "" {
		return "同步失败", accessWarningColor()
	}
	if s.snapshot.Paused {
		return "已暂停", theme.Muted
	}
	return "调度中", theme.Success
}

func (a *app) teamHeader(cx *el.Context, title string) el.Element {
	s := &a.team
	if s.detail != nil {
		return a.teamConversationHeader(cx, title)
	}
	row := el.Div().Row().Items(el.Center).Gap(10)
	if s.view == "channel" {
		row.Child(uiassets.Lucide(cx, "message-square", 16, theme.PrimaryText))
	}
	row.Child(el.Text(title).MaxLines(1).Medium().TextSize(14))
	if s.view != "channel" {
		return row
	}
	status, fg := s.schedulerStatus()
	row.Child(el.Div().Row().NoShrink().Items(el.Center).Gap(5).Child(
		teamDot(fg), el.Text(status).TextSize(12).Medium().TextColor(theme.Muted).MaxLines(1)))
	if a.teamContentWidth(cx) >= 540 && len(s.snapshot.Members) > 0 {
		members := 0
		for _, m := range s.snapshot.Members {
			if m.Enabled {
				members++
			}
		}
		row.Child(el.Div().W(el.Dp(1)).H(el.Dp(12)).Bg(seamColor),
			el.Text(fmt.Sprintf("%d 位成员已启用", members)).TextSize(12).TextColor(theme.Muted).MaxLines(1))
	}
	return row
}

func (a *app) teamToolbar(cx *el.Context) el.Element {
	s := &a.team
	row := el.Div().Row().Gap(6).Items(el.Center).Pr(12)
	if s.detail != nil && teamrun.IsSession(s.detail.taskID) && domain.CanCancel(s.log.status) && s.log.jobID != "" {
		attempt := s.log.attempt
		row.Child(a.teamCancelButton(cx, s.log.jobID, s.detail.taskID, &attempt))
	}
	if s.conversationJob() != nil {
		label := "任务概览"
		if s.overviewOpen {
			label = "收起概览"
		}
		width, _ := cx.ViewportSize()
		toggle := func() { s.overviewOpen = !s.overviewOpen }
		if width < 600 {
			row.Child(iconAction(cx, "team-overview", label, "panel-right", toggle, s.overviewOpen))
		} else {
			row.Child(button(label, toggle, kit.ButtonGhost).ID("team-overview").Selected(s.overviewOpen).Compact(true).Size(30).Render(cx))
		}
	}
	if s.detail == nil && s.view != "channel" && s.view != "" && s.view != "job" {
		row.Child(button("返回主会话", func() { a.selectTeamPage("channel") }, kit.ButtonGhost).Compact(true).Size(28).Render(cx))
	}
	if (s.detail == nil && s.view != "channel") || (s.detail != nil && (s.loadErr != "" || s.snapshot.Paused)) {
		status, c := s.schedulerStatus()
		row.Child(teamDot(c), el.Text(status).TextSize(12).TextColor(theme.Muted))
	}
	if s.menu == nil {
		s.menu = kit.Popover(el.ViewFunc(func(cx *el.Context) el.Element {
			col := el.Div().Gap(2)
			action := func(id, label, icon string, fn func()) {
				col.Child(listOption(cx, "team-"+id, label, uiassets.Lucide(cx, icon, 15, theme.Text), func() { s.menu.SetValue(false); fn() }, false, s.busy))
			}
			action("new", "新建目标", "plus", func() {
				a.selectTeamPage("tasks")
				s.manage.editing = ""
				s.access.SetValue(s.chatSandbox)
				a.syncTeamPickers()
				if a.teamChatProjectAvailable(s.chatWorkspaceID) {
					s.workspace.SetValue(s.chatWorkspaceID)
				}
				s.form = true
			})
			action("routine", "例行任务", "play", func() { a.selectTeamPage("routine") })
			action("project", "添加项目", "folder", a.newProject)
			if s.detail == nil && s.view == "channel" {
				action("latest", "跳到最新", "arrow-down", func() { s.scrollVersion++ })
			}
			action("read", "全部已读", "check", func() {
				a.teamAction(func(ctx context.Context) error { return a.backend.service.MarkTeamFeedRead(ctx, "") })
			})
			briefingID := s.chatWorkspaceID
			if j := s.conversationJob(); j != nil {
				briefingID = j.WorkspaceID
			}
			briefingLabel := "巡检全部本地项目"
			if briefingID != "" {
				briefingLabel = "幕僚长巡检 · " + a.teamWorkspaceName(briefingID)
			}
			action("briefing", briefingLabel, "sparkles", func() {
				a.requestTeamBriefings(briefingID)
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

// Snapshot the visible local projects on the UI thread before dispatching.
func (a *app) requestTeamBriefings(id string) {
	var targets []domain.BrainWorkspace
	for _, w := range a.workspaces {
		if !w.Hidden && w.RemoteFS == nil && (id == "" || w.ID == id) {
			targets = append(targets, domain.BrainWorkspace{ID: w.ID, Name: w.Name})
		}
	}
	if len(targets) == 0 {
		a.team.err = "没有可巡检的本地项目"
		return
	}
	a.teamAction(func(ctx context.Context) error {
		var failures []error
		for _, w := range targets {
			if err := ctx.Err(); err != nil {
				return err
			}
			if _, err := a.backend.service.RequestTeamBriefing(ctx, w.ID); err != nil {
				failures = append(failures, fmt.Errorf("%s：%w", w.Name, err))
			}
		}
		return errors.Join(failures...)
	})
}
