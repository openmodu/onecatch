package mobile

import (
	"cmp"
	"fmt"
	"image/color"
	"slices"
	"strings"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	accessui "github.com/openmodu/onecatch/internal/app/access"
	"github.com/openmodu/onecatch/internal/app/inputnav"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/worker"
)

func teamStatusMeta(status string) (string, color.NRGBA) {
	label, fg, _ := statusMeta(status)
	if label == status || status == "cancelled" {
		label = teamJobStatusLabel(status)
	}
	return label, fg
}

func liquidGlassTrack(surface *el.DivEl) *el.DivEl {
	if ui.dark {
		tint := color.NRGBA{R: 118, G: 118, B: 128, A: 58}
		return surface.Glass().GlassTint(tint).GlassClarity(0.20).GlassSpecular(-0.35, -0.9)
	}
	tint := color.NRGBA{R: 118, G: 118, B: 128, A: 26}
	rim := color.NRGBA{R: 15, G: 23, B: 42, A: 14}
	return surface.Glass().GlassTint(tint).GlassClarity(0.18).GlassSpecular(-0.35, -0.9).Border(1, rim)
}

func liquidGlassThumb(surface *el.DivEl) *el.DivEl {
	if ui.dark {
		tint := color.NRGBA{R: 78, G: 78, B: 86, A: 186}
		return surface.Glass().GlassTint(tint).GlassClarity(0.32).GlassSpecular(-0.4, -0.9).
			Active(func(s *el.Style) { s.GlassBoost(0.45) })
	}
	tint := color.NRGBA{R: 255, G: 255, B: 255, A: 214}
	rim := color.NRGBA{R: 15, G: 23, B: 42, A: 14}
	return surface.Glass().GlassTint(tint).GlassClarity(0.28).GlassSpecular(-0.4, -0.9).
		Border(1, rim).Shadow(theme.ElevationSm).
		Active(func(s *el.Style) { s.GlassBoost(0.40) })
}

func accentGlass(surface *el.DivEl) *el.DivEl {
	tint := ui.accentSoft
	if ui.dark {
		tint.A = 178
		return surface.Glass().GlassTint(tint).GlassClarity(0.30).GlassSpecular(-0.4, -0.9).
			Active(func(s *el.Style) { s.GlassBoost(0.35) })
	}
	tint.A = 140
	rim := color.NRGBA{R: 15, G: 118, B: 110, A: 34}
	return surface.Glass().GlassTint(tint).GlassClarity(0.24).GlassSpecular(-0.4, -0.9).
		Border(1, rim).
		Active(func(s *el.Style) { s.GlassBoost(0.30) })
}

func warningGlass(surface *el.DivEl) *el.DivEl {
	tint := ui.warningSoft
	if ui.dark {
		tint.A = 188
		return surface.Glass().GlassTint(tint).GlassClarity(0.28).GlassSpecular(-0.4, -0.9).
			Active(func(s *el.Style) { s.GlassBoost(0.35) })
	}
	tint.A = 165
	rim := ui.warningBorder
	rim.A = 96
	return surface.Glass().GlassTint(tint).GlassClarity(0.24).GlassSpecular(-0.4, -0.9).
		Border(1, rim).Shadow(theme.ElevationSm).
		Active(func(s *el.Style) { s.GlassBoost(0.30) })
}

// popoverGlass gives floating dropdown popovers clean frosted backdrop blur
// without the convex fisheye magnification bezel that GlassRegular applies to
// large containers.
func popoverGlass(surface *el.DivEl) *el.DivEl {
	if ui.dark {
		tint := ui.surface
		tint.A = 218
		rim := color.NRGBA{R: 255, G: 255, B: 255, A: 34}
		return surface.GlassStyle(el.GlassBackdropBlur).GlassTint(tint).
			Border(1, rim).Shadow(theme.ElevationLg)
	}
	tint := color.NRGBA{R: 255, G: 255, B: 255, A: 184}
	rim := color.NRGBA{R: 15, G: 23, B: 42, A: 20}
	return surface.GlassStyle(el.GlassBackdropBlur).GlassTint(tint).
		Border(1, rim).Shadow(theme.ElevationMd)
}

func glassHairline() el.Element {
	c := color.NRGBA{R: 120, G: 120, B: 128, A: 36}
	if ui.dark {
		c = color.NRGBA{R: 255, G: 255, B: 255, A: 26}
	}
	return el.Div().WFull().H(el.Dp(1)).NoShrink().Bg(c)
}

func (a *client) teamGlassCircle(cx *el.Context, wide bool, iconName, label string, click func()) *el.DivEl {
	iconEl := assets.Lucide(cx, iconName, 19, ui.ink)
	if wide {
		iconEl = tabletIcon(cx, iconName, 21, ui.ink)
	}
	btn := conversationGlass(el.Div().Size(el.Dp(44)).Rounded(22).NoShrink().Center()).Name(label).Child(iconEl)
	if click != nil {
		btn.OnClick(click)
	}
	return btn
}

func (a *client) teamGlassSidebarToggle(cx *el.Context) el.Element {
	width, _ := a.usableSize(cx)
	iconName, label := "panel-left-open", "展开会话列表"
	if a.sidebarVisible(width) {
		iconName, label = "panel-left-close", "收起会话列表"
	}
	return a.teamGlassCircle(cx, true, iconName, label, func() {
		if a.isOverlaySidebar(width) {
			cx.Focus("")
		}
		a.toggleSidebar(width)
	})
}

// tabletModeSwitcher sits above the list in the split-view sidebar.
func (a *client) tabletModeSwitcher(cx *el.Context) el.Element {
	pending := a.teamPendingCount()
	const outerRadius, innerRadius = 22, 19
	const segH, iconSize = 38, 16
	const pad, gap = float32(3), float32(2)

	target := float32(0)
	if a.inTeamMode() {
		target = 1
	}
	if !a.modeSlideInit {
		a.modeSlide.Set(target)
		a.modeSlideInit = true
	}
	slide := a.modeSlide.Sample(cx, target, el.Spring(420, 32))

	thumbW := float32(0)
	if a.modeTrackW > 20 {
		thumbW = (a.modeTrackW - gap) / 2
	} else if sw := sidebarWidth(a.usableWidth(cx)); sw > 40 {
		thumbW = (sw - 24 - 2*pad - gap) / 2
	}

	pressTint := color.NRGBA{R: 0, G: 0, B: 0, A: 14}
	if ui.dark {
		pressTint = color.NRGBA{R: 255, G: 255, B: 255, A: 18}
	}

	segment := func(id, label, icon string, selected bool, badge int, fn func()) el.Element {
		fg := ui.muted
		iconFg := ui.muted
		if selected {
			fg = ui.ink
			iconFg = ui.accentInk
		}
		glyph := tabletIcon(cx, icon, iconSize, iconFg)
		seg := row().ID("mode-"+id).Name(label).Selected(selected).
			Grow().W(el.Dp(0)).MinH(el.Dp(segH)).Px(10).Rounded(innerRadius).Justify(el.Center).Gap(6).
			OnClick(fn).
			Child(
				glyph,
				el.Text(label).TextSize(subSize).Weight(func() font.Weight {
					if selected {
						return font.SemiBold
					}
					return font.Medium
				}()).MaxLines(1).TextColor(fg),
			)
		if thumbW <= 0 && selected {
			liquidGlassThumb(seg)
		} else if !selected {
			seg.Active(func(s *el.Style) { s.Bg(pressTint) })
		}
		if badge > 0 {
			badgeText := fmt.Sprint(badge)
			if badge > 99 {
				badgeText = "99+"
			}
			seg.Child(
				el.Div().Px(6).Py(1).Rounded(10).Bg(ui.warningSoft).Border(1, ui.warningBorder).NoShrink().Child(
					el.Text(badgeText).TextSize(microSize).Bold().TextColor(ui.warning),
				),
			)
		}
		return seg
	}

	segmentsRow := row().WFull().Gap(gap).Child(
		segment("workbench", "工作台", "monitor", !a.inTeamMode(), 0, func() { a.switchMode("") }),
		segment("team", "自主团队", "users-round", a.inTeamMode(), pending, func() { a.switchMode("team") }),
	)

	bar := liquidGlassTrack(el.Div().ID("mobile-mode-switcher").WFull().P(pad).Rounded(outerRadius).NoShrink())
	if thumbW > 0 {
		thumb := liquidGlassThumb(
			el.Div().Absolute().Left(pad).Top(pad).Bottom(pad).W(el.Dp(thumbW)).Rounded(innerRadius).
				Translate(slide*(thumbW+gap), 0),
		)
		bar.Child(thumb)
	}
	bar.Child(segmentsRow)
	return bar.Decorate(func(gtx core.C, draw func()) {
		draw()
		if !gtx.Enabled() {
			return
		}
		if w, _ := cx.LayoutSize(segmentsRow); w > 0 {
			a.modeTrackW = w
		}
	})
}

func (a *client) teamSidebarLayer(cx *el.Context, parent *el.DivEl) {
	side := sidebarWidth(a.usableWidth(cx))
	panel := el.Div().ID("team-sidebar-page").Absolute().Left(0).Top(0).Bottom(0).W(el.Dp(side)).Bg(ui.subtle)
	a.renderTeamSidebar(cx, panel)
	parent.Child(panel)
}

func (a *client) usableWidth(cx *el.Context) float32 {
	w, _ := a.usableSize(cx)
	return w
}

func (a *client) renderTeamSidebar(cx *el.Context, root *el.DivEl) {
	root.Child(el.Div().Px(12).Pt(10).Pb(4).NoShrink().Bg(ui.subtle).Child(a.tabletModeSwitcher(cx)))

	statusDot := ui.success
	statusText := "调度中"
	if a.team.snapshot.State.Paused {
		statusDot = ui.muted
		statusText = "已暂停"
	} else if a.team.err != "" {
		statusDot = ui.warning
		statusText = "同步异常"
	}
	header := row().Gap(6).Pl(16).Pr(12).MinH(el.Dp(46)).NoShrink().Bg(ui.subtle).Child(
		el.Div().W(el.Dp(7)).H(el.Dp(7)).NoShrink().Rounded(4).Bg(statusDot),
		el.Text(statusText).TextSize(captionSize).Medium().TextColor(ui.muted).Grow().W(el.Dp(0)).MaxLines(1),
		conversationGlass(el.Div().Size(el.Dp(36)).Rounded(18).NoShrink().Center()).
			Name("团队操作").OnClick(func() { a.team.picker = teamPickerActions }).
			Child(tabletIcon(cx, "ellipsis", 18, ui.ink)),
	)
	root.Child(header)

	navWrap := el.Div().Grow().H(el.Dp(0))
	navID := "mobile-team-sidebar-nav"
	navOff, navView, navContent := cx.ScrollState(navID)
	navLimit := navContent - navView
	nav := el.Div().ID(navID).Grow().H(el.Dp(0)).ScrollY().Px(10).Pb(14).Gap(4)
	navAtEnd := navOff > 0 && navLimit > 0 && navOff >= navLimit-0.5 && !a.hasSheetOrPreview() && !el.ReducedMotion()
	navWrap.Decorate(a.teamPull.watch(navOff <= 0 && !a.team.syncing && !a.hasSheetOrPreview(), navAtEnd, func() {
		a.refreshTeam(true)
	}))
	if !el.ReducedMotion() {
		shift, moving := a.teamPull.endShift(cx.Now(), navOff, navLimit)
		if shift > 0 {
			nav.Translate(0, -shift)
		}
		if moving {
			cx.Animating()
		}
	}
	activeView := cmp.Or(a.team.view, "channel")

	navItem := func(id, label, icon string, badge int, selected bool, onClick func()) {
		fg := ui.ink
		iconFg := ui.muted
		if selected {
			fg = ui.accentInk
			iconFg = ui.accentInk
		}
		r := row().ID("team-side-"+id).Name(label).Gap(10).MinH(el.Dp(42)).Px(12).Rounded(14).
			OnClick(onClick).
			Child(
				tabletIcon(cx, icon, 17, iconFg),
				el.Text(label).TextSize(subSize).Weight(func() font.Weight {
					if selected {
						return font.SemiBold
					}
					return font.Medium
				}()).TextColor(fg).MaxLines(1).Grow().W(el.Dp(0)),
			)
		if selected {
			accentGlass(r)
		} else {
			r.Bg(transparent()).Active(func(s *el.Style) { s.Bg(ui.subtleHover) })
		}
		if badge > 0 {
			r.Child(el.Div().Px(6).Py(1).Rounded(9).Bg(ui.warningSoft).Border(1, ui.warningBorder).Child(
				el.Text(fmt.Sprint(badge)).TextSize(microSize).Bold().TextColor(ui.warning),
			))
		}
		nav.Child(r)
	}

	pendingN := a.teamPendingCount()
	briefingN := a.teamBriefingCount()
	navItem("channel", "主会话", "message-square", 0, activeView == "channel", func() { a.openTeamView("channel") })
	navItem("pending", "待你决定", "shield-alert", pendingN, activeView == "pending", func() { a.openTeamView("pending") })
	navItem("briefing", "简报", "file-text", briefingN, activeView == "briefing", func() { a.openTeamView("briefing") })
	navItem("activity", "任务与频道", "list-tree", 0, activeView == "activity", func() { a.openTeamView("activity") })

	running, queued, recent := a.teamJobBuckets()
	jobSection := func(title string, jobs []domain.Job, dotColor color.NRGBA) {
		if len(jobs) == 0 {
			return
		}
		nav.Child(row().Px(10).Pt(10).Pb(2).Child(
			sectionLabel(title),
			el.Div().Grow(),
			el.Text(fmt.Sprint(len(jobs))).TextSize(microSize).TextColor(ui.faint),
		))
		for _, j := range jobs {
			j := j
			sel := (activeView == "job" || activeView == "session") && a.team.jobID == j.ID
			c := dotColor
			if j.Status == "failed" || j.Status == "input" {
				c = ui.warning
			}
			jobRow := row().Name(j.Title).Gap(8).MinH(el.Dp(40)).Px(10).Rounded(12).
				OnClick(func() { a.openTeamJob(j.ID) }).
				Child(
					assets.TeamAvatar(cx, a.teamMemberForJob(j), 22),
					el.Text(j.Title).TextSize(captionSize).TextColor(ui.ink).MaxLines(1).Grow().W(el.Dp(0)),
					el.Div().Size(el.Dp(6)).NoShrink().Rounded(3).Bg(c),
					el.Text(teamJobAge(j)).TextSize(microSize).TextColor(ui.faint).NoShrink(),
				)
			if sel {
				accentGlass(jobRow)
			} else {
				jobRow.Bg(transparent()).Active(func(s *el.Style) { s.Bg(ui.subtleHover) })
			}
			nav.Child(jobRow)
		}
	}
	jobSection("进行中", running, ui.success)
	jobSection("排队", queued, ui.warning)
	jobSection("最近", recent[:min(5, len(recent))], ui.muted)

	var activeChannels []domain.Channel
	for _, ch := range a.team.snapshot.State.Channels {
		if !ch.Archived {
			activeChannels = append(activeChannels, ch)
		}
	}
	if len(activeChannels) > 0 {
		nav.Child(el.Div().Px(10).Pt(10).Pb(2).Child(sectionLabel("工作主题")))
		for _, ch := range activeChannels {
			ch := ch
			unread := a.teamChannelUnreadCount(ch.Slug)
			navItem("topic-"+ch.Slug, "# "+ch.Name, "blocks", unread, activeView == "topic" && a.team.topicSlug == ch.Slug, func() {
				a.openTeamTopic(ch.Slug)
			})
		}
	}

	navWrap.Child(a.teamPull.indicator(cx, a.team.syncing, a.team.err != ""), nav)
	root.Child(navWrap)
	root.Child(a.sharedTabletSidebarFooter(cx))
}

func (a *client) sharedTabletSidebarFooter(cx *el.Context) el.Element {
	dot := ui.success
	if a.problem != "" || a.pollFailures > 0 || a.team.err != "" {
		dot = ui.warning
	} else if a.team.syncing {
		dot = ui.accent
	}
	return a.tabletSidebarFooter(cx, dot)
}

func (a *client) renderTeamPhone(cx *el.Context, stage *el.DivEl) {
	container := el.Div().ID("team-phone-page").Absolute().Left(0).Right(0).Top(0).Bottom(0).Bg(ui.canvas)
	a.renderTeamDetail(cx, container, false)
	stage.Child(container)
}

type teamPhoneKeyboard struct {
	width, height float32
	resized       bool
	hideTabs      bool
}

// Android can dismiss its keyboard without blurring the editor. Hide the tabs
// on focus, then restore them when the viewport returns to its original size.
// The chrome is built first; share its decision with the list and the dock.
func (a *client) hidePhoneTabs(cx *el.Context, tab phoneTab) bool {
	if tab != phoneTeam {
		return false
	}
	editing := cx.Focused("team-chat-input")
	if !editing && len(a.team.decisionDrafts) > 0 && (cx.FocusWithin("team-pending-list") || cx.FocusWithin("team-channel-feed")) {
		for id := range a.team.decisionDrafts {
			if cx.Focused("decision-draft-" + id) {
				editing = true
				break
			}
		}
	}
	w, h := a.usableSize(cx)
	kb := &a.team.phoneKeyboard
	if !editing || kb.width != w {
		*kb = teamPhoneKeyboard{width: w, height: h}
	}
	if h < kb.height {
		kb.resized = true
	}
	kb.hideTabs = editing && (!kb.resized || h < kb.height)
	return kb.hideTabs
}

func (a *client) teamPhoneChrome(cx *el.Context, view string) (el.Element, float32) {
	id := "team-" + view + "-list"
	height := float32(phoneHeaderHeight + phoneTeamTabsHeight)
	extra := []el.Element{a.renderTeamPhoneTabs(cx, view)}
	if a.team.err != "" && !a.team.unsupported {
		_, h := cx.LastSize("team-phone-error")
		height += max(60, h)
		extra = append(extra, el.Div().ID("team-phone-error").Px(16).Pb(6).NoShrink().Child(
			a.errorBannerText(cx, a.team.err, func() { a.team.err = "" }),
		))
	}
	if view == "channel" {
		id = "team-channel-feed"
		if count := a.teamPendingCount(); count > 0 && !a.team.unsupported {
			height += 48
			extra = append(extra, el.Div().Px(16).H(el.Dp(48)).NoShrink().Child(a.teamPendingBanner(cx, false, count)))
		}
	}
	return a.phoneChrome(cx, phoneTeam, id, height, extra...), height
}

func (a *client) renderTeamPhoneTabs(cx *el.Context, active string) el.Element {
	pending := a.teamPendingCount()
	briefing := a.teamBriefingCount()

	tab := func(id, label string, count int) el.Element {
		sel := active == id
		fg := ui.muted
		if sel {
			fg = ui.accentInk
		}
		pill := row().ID("team-tab-" + id).Name(label).Gap(4).MinH(el.Dp(32)).Px(11).Rounded(16).NoShrink().
			OnClick(func() { a.openTeamView(id) }).
			Child(el.Text(label).TextSize(captionSize).Weight(func() font.Weight {
				if sel {
					return font.SemiBold
				}
				return font.Medium
			}()).TextColor(fg))
		if sel {
			accentGlass(pill)
		} else {
			conversationGlass(pill)
		}
		if count > 0 {
			pill.Child(el.Text(fmt.Sprint(count)).TextSize(microSize).Bold().TextColor(func() color.NRGBA {
				if id == "pending" {
					return ui.warning
				}
				return ui.accentInk
			}()))
		}
		return pill
	}

	moreBtn := conversationGlass(el.Div().Size(el.Dp(34)).Rounded(17).NoShrink().Center()).
		Name("团队操作").OnClick(func() { a.team.picker = teamPickerActions }).
		Child(assets.Lucide(cx, "ellipsis", 17, ui.ink))

	return row().Gap(6).Px(12).H(el.Dp(phoneTeamTabsHeight)).NoShrink().Bg(ui.canvas).Child(
		tab("channel", "主会话", 0),
		tab("pending", "待决定", pending),
		tab("briefing", "简报", briefing),
		tab("activity", "动态", 0),
		el.Div().Grow(),
		moreBtn,
	)
}

func (a *client) teamDetailSubtitle(view string) (dot color.NRGBA, status, meta string) {
	switch view {
	case "pending":
		n := a.teamPendingCount()
		if n > 0 {
			return ui.warning, fmt.Sprintf("%d 项待处理", n), "· 审批 / 决策 / 提案"
		}
		return ui.success, "已全部处理", "· 暂无待决事项"
	case "briefing":
		n := 0
		for _, item := range a.team.snapshot.State.Feed {
			if item.Brief != nil {
				n++
			}
		}
		if n > 0 {
			return ui.accentInk, fmt.Sprintf("%d 条重点", n), "· 风险 / 里程碑 / 阻塞"
		}
		return ui.muted, "暂无简报", "· 重点结论自动汇总"
	case "activity":
		running, queued, _ := a.teamJobBuckets()
		chCount := 0
		for _, ch := range a.team.snapshot.State.Channels {
			if !ch.Archived {
				chCount++
			}
		}
		if len(running) > 0 {
			return ui.success, fmt.Sprintf("%d 个进行中", len(running)), fmt.Sprintf("· %d 个排队 · %d 个主题频道", len(queued), chCount)
		}
		return ui.muted, "调度就绪", fmt.Sprintf("· %d 个排队 · %d 个主题频道", len(queued), chCount)
	case "topic":
		for _, ch := range a.team.snapshot.State.Channels {
			if ch.Slug == a.team.topicSlug {
				return ui.accentInk, "工作主题", "· " + cmp.Or(strings.TrimSpace(ch.Goal), "主题归档频道")
			}
		}
		return ui.accentInk, "工作主题", "· 主题归档频道"
	case "job":
		if j, ok := a.findTeamJob(a.team.jobID); ok {
			stLabel, stFg := teamStatusMeta(j.Status)
			parts := []string{a.teamMemberForJob(j), a.projectName(j.WorkspaceID)}
			if j.Harness != "" {
				parts = append(parts, agentName(j.Harness))
			}
			return stFg, stLabel, "· " + strings.Join(parts, " · ")
		}
		return ui.muted, "任务详情", ""
	default:
		if a.team.unsupported {
			return ui.warning, "接口未开启", "· 需升级电脑端 OneCatch"
		}
		enabled := 0
		for _, m := range a.teamMembers() {
			if m.Enabled {
				enabled++
			}
		}
		suffix := "· 自主团队协作频道"
		if enabled > 0 {
			suffix = fmt.Sprintf("· %d 位成员在线协作", enabled)
		}
		if a.team.snapshot.State.Paused {
			return ui.muted, "已暂停", suffix
		}
		if a.team.err != "" {
			return ui.warning, "同步异常", suffix
		}
		return ui.success, "调度中", suffix
	}
}

func (a *client) teamDetailActiveActivity(view string) (agentActivity, bool) {
	switch view {
	case "job":
		if j, ok := a.findTeamJob(a.team.jobID); ok {
			var msgs []message
			if a.team.session.jobID == j.ID {
				msgs = a.team.session.messages
			}
			return conversationActiveActivity(j.Status, "", msgs)
		}
	case "channel", "":
		if a.team.chatting {
			return agentActivity{icon: "brain-circuit", label: "思考中"}, true
		}
	}
	return agentActivity{}, false
}

func (a *client) teamDetailHeader(cx *el.Context, view string, wide bool) *el.DivEl {
	titleText := a.teamViewTitle(view)
	dot, status, metaSuffix := a.teamDetailSubtitle(view)
	liveAct, liveActive := a.teamDetailActiveActivity(view)
	if liveAct.label != "" {
		status = liveAct.label
	}

	if wide {
		left := row().Gap(8).NoShrink().Child(a.teamGlassSidebarToggle(cx))
		if view == "job" || view == "topic" {
			left.Child(a.teamGlassCircle(cx, true, "chevron-left", "返回", a.teamBack))
		}
		meta := row().Gap(5).Child(
			el.Div().W(el.Dp(6)).H(el.Dp(6)).NoShrink().Rounded(3).Bg(dot),
			el.Text(status).Medium().TextSize(microSize).TextColor(dot).NoShrink(),
			el.Text(metaSuffix).MaxLines(1).TextSize(microSize).TextColor(ui.muted).Grow().W(el.Dp(0)),
		)
		textCol := el.Div().Grow().W(el.Dp(0)).Gap(1).Justify(el.Center).Child(
			el.Text(titleText).Weight(font.SemiBold).MaxLines(1).TextSize(subSize+1).TextColor(ui.ink),
			meta,
		)
		titlePill := conversationGlass(row().Grow().W(el.Dp(0)).H(el.Dp(44)).Gap(9).Rounded(22).Px(15))
		if view == "job" {
			if j, ok := a.findTeamJob(a.team.jobID); ok {
				titlePill.Pl(9).Child(assets.TeamAvatar(cx, a.teamMemberForJob(j), 26))
			}
		}
		titlePill.Child(textCol)
		if liveActive {
			titlePill.Pr(8).Child(titleActivityGlyph(cx, liveAct))
		}

		right := row().Gap(8).NoShrink()
		if view == "job" {
			if j, ok := a.findTeamJob(a.team.jobID); ok && j.TaskID != "" {
				right.Child(a.teamGlassCircle(cx, true, "message-square", "查看执行日志", func() { a.openTeamSession(j) }))
			}
		} else {
			right.Child(a.teamGlassCircle(cx, true, "sparkles", "幕僚长巡检", a.triggerTeamBriefing))
		}
		right.Child(a.teamGlassCircle(cx, true, "ellipsis", "团队操作", func() { a.team.picker = teamPickerActions }))
		return row().Gap(8).Px(14).H(el.Dp(tabletHeaderHeight)).NoShrink().Child(left, titlePill, right)
	}

	if view != "job" && view != "topic" {
		return nil
	}
	meta := row().Gap(5).Child(
		el.Div().W(el.Dp(6)).H(el.Dp(6)).NoShrink().Rounded(3).Bg(dot),
		el.Text(status).Medium().TextSize(microSize).TextColor(dot).NoShrink(),
		el.Text(metaSuffix).MaxLines(1).TextSize(microSize).TextColor(ui.muted).Grow().W(el.Dp(0)),
	)
	textCol := el.Div().Grow().W(el.Dp(0)).Gap(1).Justify(el.Center).Child(
		el.Text(titleText).Medium().MaxLines(1).TextSize(subSize+1).TextColor(ui.ink),
		meta,
	)
	titlePill := conversationGlass(row().Grow().W(el.Dp(0)).H(el.Dp(44)).Gap(8).Rounded(22).Px(14))
	if view == "job" {
		if j, ok := a.findTeamJob(a.team.jobID); ok {
			titlePill.Pl(9).Child(assets.TeamAvatar(cx, a.teamMemberForJob(j), 26))
		}
	}
	titlePill.Child(textCol)
	if liveActive {
		titlePill.Pr(8).Child(titleActivityGlyph(cx, liveAct))
	}

	bar := row().Gap(8).Px(12).H(el.Dp(conversationHeaderHeight)).NoShrink().Child(
		a.teamGlassCircle(cx, false, "chevron-left", "返回", a.teamBack),
		titlePill,
	)
	if view == "job" {
		if j, ok := a.findTeamJob(a.team.jobID); ok && j.TaskID != "" {
			bar.Child(a.teamGlassCircle(cx, false, "message-square", "查看执行日志", func() { a.openTeamSession(j) }))
		}
	}
	return bar
}

func (a *client) teamDetailTopInset(view string, wide bool) float32 {
	if wide {
		return tabletHeaderHeight + 6
	}
	if view == "job" || view == "topic" {
		return conversationHeaderHeight + 4
	}
	return 10
}

func (a *client) renderTeamDetail(cx *el.Context, root *el.DivEl, wide bool) {
	view := cmp.Or(a.team.view, "channel")

	// Session log owns its own native floating-glass header matching workbench conversation.go.
	if view == "session" && !a.team.unsupported {
		a.renderTeamSessionLog(cx, root, wide)
		return
	}

	header := a.teamDetailHeader(cx, view, wide)
	floating := header != nil
	topInset := a.teamDetailTopInset(view, wide)

	var phoneBar el.Element
	bodyArea := root
	if floating {
		bodyArea = el.Div().Grow().H(el.Dp(0))
	} else {
		var height float32
		phoneBar, height = a.teamPhoneChrome(cx, view)
		topInset += height
	}

	if a.team.unsupported {
		a.renderTeamUnsupported(cx, bodyArea, wide, topInset)
		if floating {
			bodyArea.Child(header.Absolute().Top(0).Left(0).Right(0))
			root.Child(bodyArea)
		} else {
			root.Child(phoneBar)
		}
		return
	}

	var dock el.Element
	switch view {
	case "pending":
		a.renderTeamPending(cx, bodyArea, wide, topInset)
	case "briefing":
		a.renderTeamBriefing(cx, bodyArea, wide, topInset)
	case "activity":
		a.renderTeamActivity(cx, bodyArea, wide, topInset)
	case "topic":
		a.renderTeamTopic(cx, bodyArea, wide, topInset)
	case "job":
		dock = a.renderTeamJobDetail(cx, bodyArea, wide, topInset)
	case "session":
		a.renderTeamSessionLog(cx, root, wide)
		return
	default:
		dock = a.renderTeamChannel(cx, bodyArea, wide, topInset)
	}

	if floating {
		if a.team.err != "" {
			padX := float32(16)
			if wide {
				padX = a.detailInsetX(cx, conversationReadingMaxW, 20)
			}
			bodyArea.Child(
				el.Div().Absolute().Top(topInset - 2).Left(padX).Right(padX).Child(
					a.errorBannerText(cx, a.team.err, func() { a.team.err = "" }),
				),
			)
		}
		// Append the floating Liquid Glass header last so Metal GlassOp
		// captures and refracts the scrollable content underneath it.
		bodyArea.Child(header.Absolute().Top(0).Left(0).Right(0))
		root.Child(bodyArea)
	} else {
		// Paint the editor above the floating toolbar on short IME viewports.
		root.Child(phoneBar)
	}
	if dock != nil {
		root.Child(dock)
		if !wide && view == "channel" && !a.team.phoneKeyboard.hideTabs {
			root.Child(el.Div().H(el.Dp(phoneTabInset)).NoShrink())
		}
	}
}

func (a *client) teamViewTitle(view string) string {
	switch view {
	case "pending":
		return "待你决定"
	case "briefing":
		return "团队简报"
	case "activity":
		return "任务与频道"
	case "topic":
		for _, ch := range a.team.snapshot.State.Channels {
			if ch.Slug == a.team.topicSlug {
				return "# " + ch.Name
			}
		}
		return "# " + a.team.topicSlug
	case "job":
		if j, ok := a.findTeamJob(a.team.jobID); ok {
			return j.Title
		}
		return "任务详情"
	case "session":
		return cmp.Or(a.team.session.jobTitle, "执行日志")
	default:
		return "自主团队 · 主会话"
	}
}

func (a *client) findTeamJob(id string) (domain.Job, bool) {
	for _, j := range a.team.snapshot.State.Jobs {
		if j.ID == id {
			return a.teamJobForDisplay(j), true
		}
	}
	return domain.Job{}, false
}

func (a *client) findTeamDecision(id string) (domain.Decision, bool) {
	for _, d := range a.team.snapshot.State.Decisions {
		if d.ID == id {
			return d, true
		}
	}
	return domain.Decision{}, false
}

func (a *client) renderTeamUnsupported(cx *el.Context, root *el.DivEl, wide bool, topInset float32) {
	padX := float32(20)
	if wide {
		padX = a.detailInsetX(cx, 520, 24)
	}
	root.Child(el.Div().Grow().Center().Px(padX).Pt(topInset).Gap(12).Child(
		el.Div().W(el.Dp(52)).H(el.Dp(52)).Rounded(16).Bg(ui.accentSoft).Border(1, ui.accentBorder).Center().Child(
			assets.Lucide(cx, "users-round", 24, ui.accentInk),
		),
		el.Text("电脑端暂未开启自主团队接口").Bold().TextSize(18).TextColor(ui.ink),
		el.Text("当前配对的电脑端版本较旧，尚未提供移动端自主团队同步。更新电脑端 OneCatch 后刷新即可使用。").
			TextSize(subSize).TextColor(ui.muted).TextAlign(el.Center).LineHeight(1.5).MaxW(el.Dp(400)),
		row().Pt(4).Gap(10).Child(
			softButton(cx, "refresh-cw", "重新检测", func() { a.refreshTeam(true) }),
			secondaryButton("回到工作台", func() { a.switchMode("") }),
		),
	))
}

func (a *client) teamPendingBanner(cx *el.Context, wide bool, pending int) el.Element {
	shieldIcon := assets.Lucide(cx, "shield-alert", 16, ui.warning)
	chevIcon := assets.Lucide(cx, "chevron-right", 15, ui.warning)
	if wide {
		shieldIcon = tabletIcon(cx, "shield-alert", 17, ui.warning)
		chevIcon = tabletIcon(cx, "chevron-right", 15, ui.warning)
	}
	return warningGlass(row().Name("去处理待决定").Gap(8).Px(14).Py(10).Rounded(18)).
		OnClick(func() { a.openTeamView("pending") }).
		Child(
			shieldIcon,
			el.Text(fmt.Sprintf("有 %d 项待你决定（审批 / 决策）", pending)).TextSize(subSize).Medium().TextColor(ui.warning).Grow().W(el.Dp(0)),
			chevIcon,
		)
}

func (a *client) renderTeamChannel(cx *el.Context, root *el.DivEl, wide bool, topInset float32) el.Element {
	padX := float32(16)
	if wide {
		padX = a.detailInsetX(cx, conversationReadingMaxW, 20)
	}

	pending := a.teamPendingCount()
	listTop := topInset
	if wide && pending > 0 {
		listTop += 50
	}
	list := el.Div().ID("team-channel-feed").Grow().H(el.Dp(0)).ScrollY().StickToBottom().ScrollToEndOn(a.team.scrollVersion).Px(padX).Pt(listTop).Pb(10).Gap(14)
	var overlap float32
	if !wide {
		a.phoneNav.restore(cx, list, "team-channel-feed")
		if !a.team.phoneKeyboard.hideTabs {
			// Let the feed pass behind the glass while keeping the last
			// message above both controls at the end of the scroll range.
			_, dockHeight := cx.LastSize("team-chat-dock")
			overlap = phoneTabInset + dockHeight
			list.Mb(-overlap).Pb(10 + overlap)
		}
	}
	feed := a.team.snapshot.State.Feed
	showOptimisticOwner := a.team.chatting && strings.TrimSpace(a.team.pendingChatText) != "" &&
		(len(feed) == 0 || feed[len(feed)-1].Kind != "owner" || strings.TrimSpace(feed[len(feed)-1].Text) != strings.TrimSpace(a.team.pendingChatText))
	if len(feed) == 0 && !showOptimisticOwner && a.team.syncing && !a.team.loaded {
		list.Child(row().Gap(8).Py(28).Justify(el.Center).Child(
			syncIcon(cx, "loader-circle", true),
			note("正在同步自主团队…"),
		))
	} else if len(feed) == 0 && !showOptimisticOwner {
		roster := row().Gap(12).Justify(el.Center)
		for _, m := range a.teamMembers() {
			if !m.Enabled {
				continue
			}
			roster.Child(el.Div().Items(el.Center).Gap(4).Child(
				assets.TeamAvatar(cx, m.Name, 36),
				el.Text(m.Name).TextSize(microSize).Medium().TextColor(ui.muted).MaxLines(1),
			))
		}
		list.Child(el.Div().Mt(24).P(22).Rounded(16).Bg(ui.surface).Border(1, ui.seam).Items(el.Center).Gap(12).Child(
			roster,
			el.Text("自主团队已就绪").Bold().TextSize(navTitleSize).TextColor(ui.ink),
			el.Text("直接在下方说话即可交代目标、询问进展或触发巡检。中间执行噪声不会刷屏，只呈现结果与待决策事项。").
				TextSize(subSize).TextColor(ui.muted).TextAlign(el.Center).LineHeight(1.5),
			row().Pt(2).Gap(8).Child(
				softButton(cx, "", "发起幕僚长巡检", a.triggerTeamBriefing),
			),
		))
	} else {
		for idx, item := range feed {
			read := teamFeedOwnerRead(feed, idx) || (a.team.chatting && item.Kind == "owner")
			list.Child(a.renderTeamFeedItem(cx, item, read))
		}
		if showOptimisticOwner {
			list.Child(a.renderTeamFeedItem(cx, domain.FeedItem{
				ID:   "pending-owner",
				Kind: "owner",
				From: "我",
				Text: a.team.pendingChatText,
				At:   a.team.pendingChatAt,
			}, a.team.chatting))
		}
	}
	if a.team.chatting {
		var thinkingGlyph el.Element
		if wide {
			// Wide layout already animates the orbital indicator inside the top title pill.
			thinkingGlyph = el.Div().Size(el.Dp(20)).Rounded(10).Bg(ui.accentSoft).NoShrink().Center().
				Child(assets.Lucide(cx, "brain-circuit", 11, ui.accentInk))
		} else {
			thinkingGlyph = agentActivityGlyph(cx, "brain-circuit", "思考中", true)
		}
		list.Child(row().Gap(10).Px(2).Py(4).Child(
			assets.TeamAvatar(cx, "团队助手", 28),
			row().Gap(8).Px(12).Py(8).Rounded(14).Bg(ui.surface).Border(1, ui.seam).Child(
				thinkingGlyph,
				el.Text("正在思考并安排任务…").TextSize(subSize).TextColor(ui.muted),
			),
		))
	}
	root.Child(list)
	if overlap > 0 {
		from, to := ui.canvas, ui.canvas
		from.A, to.A = 0, 232
		root.Child(el.Div().Absolute().Bottom(0).Left(0).Right(0).H(el.Dp(overlap + 32)).
			BgGradient(theme.Gradient{Angle: 90, From: from, To: to}))
	}
	if wide && pending > 0 {
		pendingTop := topInset
		if a.team.err != "" {
			pendingTop += 52
		}
		root.Child(el.Div().Absolute().Top(pendingTop).Left(padX).Right(padX).Child(a.teamPendingBanner(cx, true, pending)))
	}
	return a.renderTeamChatDock(cx, wide, padX)
}

// teamFeedOwnerRead reports whether an owner feed message has already been
// followed by any team reply in the visible feed slice.
func teamFeedOwnerRead(items []domain.FeedItem, idx int) bool {
	if idx < 0 || idx >= len(items) || items[idx].Kind != "owner" || items[idx].ID == "pending-owner" {
		return false
	}
	for j := idx + 1; j < len(items); j++ {
		if items[j].Kind != "owner" {
			return true
		}
	}
	return false
}

func (a *client) renderTeamFeedItem(cx *el.Context, item domain.FeedItem, read bool) el.Element {
	if item.Kind == "owner" {
		bubble := el.Div().MaxW(el.Dp(520)).Px(16).Py(11).
			RoundedCorners(18, 6, 18, 18).
			Bg(ui.bubbleBg).Border(1, ui.bubbleBorder).Shadow(theme.ElevationSm).Child(
			el.Text(item.Text).Selectable().SelectionColors(ui.bubbleSelBg, ui.bubbleHandle).
				TextSize(bodySize).TextColor(ui.bubbleInk).LineHeight(1.48),
		)
		// Feishu-style circular read/unread receipt anchored to bottom-left of the bubble.
		receipt := msgReceiptIndicator(cx, read)
		bubbleRow := el.Div().Row().Items(el.End).Justify(el.End).Gap(6).Child(receipt, bubble)
		return el.Div().WFull().Pl(40).Items(el.End).Gap(4).Child(
			bubbleRow,
			el.Text(item.At.Local().Format("15:04")).TextSize(microSize).TextColor(ui.faint),
		)
	}

	if item.DecisionID != "" {
		if d, ok := a.findTeamDecision(item.DecisionID); ok && !d.Applied && !d.Closed {
			return a.renderTeamDecisionCard(cx, d)
		}
	}

	sender := cmp.Or(a.team.snapshot.State.FeedSender(item), "团队助手")
	header := row().Gap(8).Child(
		assets.TeamAvatar(cx, sender, 28),
		el.Text(sender).Weight(font.SemiBold).TextSize(subSize).TextColor(ui.ink),
		el.Div().Grow(),
		el.Text(item.At.Local().Format("01/02 15:04")).TextSize(microSize).TextColor(ui.faint),
	)
	box := el.Div().WFull().Px(2).Py(4).Gap(8).Child(header)
	if displayText := formatTeamFeedDisplayText(item.Text); displayText != "" {
		doc := a.teamMarkdownDoc("feed/"+item.ID, displayText)
		box.Child(el.Div().WFull().Child(a.renderMarkdownSelectable(cx, "team-feed-"+item.ID, doc, 12)))
	}
	if len(item.Actions) > 0 {
		actionsCol := el.Div().Gap(4).Px(12).Py(9).Rounded(12).Bg(ui.surface).Border(1, ui.seam)
		for _, act := range item.Actions {
			actionsCol.Child(row().Gap(6).Child(
				assets.Lucide(cx, "check", 13, ui.success),
				el.Text(act).TextSize(captionSize).TextColor(ui.muted).Grow().W(el.Dp(0)),
			))
		}
		box.Child(actionsCol)
	}
	if item.JobID != "" {
		jobID := item.JobID
		box.Child(row().Pt(2).Child(
			conversationGlass(row().Name("查看任务").Gap(5).Px(12).Py(7).Rounded(16)).
				OnClick(func() { a.openTeamJob(jobID) }).
				Child(
					el.Text("查看对话").TextSize(captionSize).Medium().TextColor(ui.accentInk),
					assets.Lucide(cx, "chevron-right", 13, ui.accentInk),
				),
		))
	}
	return box
}

// teamSendButton matches workbench reply_dock.go & tabletTaskInput: 36dp circle
// on phones, 44dp circle on iPad, with touch-safe attachTap so tapping while the
// keyboard is focused never gets swallowed by input blur.
func (a *client) teamSendButton(cx *el.Context, tapKey, inputID, label string, wide, busy, enabled bool, onSend func()) el.Element {
	size, icon, glyphSize := float32(36), assets.Lucide, float32(18)
	if wide {
		size, icon, glyphSize = 44, tabletIcon, 21
	}
	btn := el.Div().Name(label).Size(el.Dp(size)).NoShrink().Rounded(size / 2).Center()
	if busy {
		btn.Bg(ui.subtle).Child(syncIcon(cx, "loader-circle", true))
		return btn
	}
	fg := ui.faint
	if enabled {
		fg = ui.onAccent
		btn.Bg(ui.accent).Active(func(s *el.Style) { s.Bg(ui.accentHover) })
	} else {
		btn.Bg(ui.subtle)
	}
	btn.Child(icon(cx, "arrow-up", glyphSize, fg))
	a.attachTap(cx, tapKey, btn, !enabled, onSend, inputID)
	return btn
}

func (a *client) renderTeamChatDock(cx *el.Context, wide bool, padX float32) el.Element {
	wsLabel := "全部项目"
	if a.team.chatWorkspaceID != "" {
		wsLabel = a.projectName(a.team.chatWorkspaceID)
	}
	sandbox := cmp.Or(a.team.chatSandbox, "workspace-write")
	hint := wsLabel + " · " + runSandboxLabel(sandbox)
	dock := a.renderReplyDock(cx, replyDockConfig{
		id:          "team-chat-input",
		key:         "team-chat",
		editorLabel: "团队指令",
		hint:        hint,
		draft:       &a.team.chatDraft,
		growth:      &a.team.chatGrowth,
		sandbox:     sandbox,
		accessLabel: "选择团队权限",
		busy:        a.team.chatting || a.team.busy,
		wide:        wide,
		padX:        padX,
		leftIcon:    "folder",
		leftLabel:   "选择团队项目",
		leftActive:  a.team.chatWorkspaceID != "",
		onLeft: func() {
			cx.Focus("")
			a.team.picker = teamPickerWorkspace
		},
		onAccess: func() {
			a.team.picker = teamPickerSandbox
		},
		onSend:    a.sendTeamChat,
		sendLabel: "发送团队消息",
	})
	if !wide {
		dock.ID("team-chat-dock")
		if a.team.phoneKeyboard.hideTabs {
			dock.Pb(8)
		} else {
			dock.Bg(transparent()).Decorate(a.phoneNav.blockThrough)
		}
	}
	return dock
}

// The channel has a separate composer. The other team tabs scroll behind
// the bottom bar and need space to reveal their final action.
func (a *client) teamTabList(cx *el.Context, id string, wide bool, topInset, gap float32) *el.DivEl {
	list := el.Div().ID(id).Grow().H(el.Dp(0)).ScrollY().Pt(topInset).Gap(gap)
	if wide {
		return list.Px(a.detailInsetX(cx, conversationReadingMaxW, 20)).Pb(14)
	}
	a.phoneNav.restore(cx, list, id)
	if a.team.phoneKeyboard.hideTabs {
		return list.Px(16).Pb(16)
	}
	return list.Px(16).Pb(phoneTabInset + 16)
}

func (a *client) renderTeamPending(cx *el.Context, root *el.DivEl, wide bool, topInset float32) {
	list := a.teamTabList(cx, "team-pending-list", wide, topInset, 12)

	count := 0
	for _, p := range a.team.snapshot.LivePermissions {
		count++
		list.Child(a.renderTeamPermissionCard(cx, p))
	}
	for _, d := range a.team.snapshot.State.Decisions {
		if d.Applied || d.Closed {
			continue
		}
		count++
		list.Child(a.renderTeamDecisionCard(cx, d))
	}
	for _, j := range a.team.snapshot.State.Jobs {
		if j.Status != "proposed" {
			continue
		}
		count++
		list.Child(a.renderTeamProposalCard(cx, j))
	}

	if count == 0 {
		list.Child(el.Div().Mt(28).P(24).Rounded(16).Bg(ui.surface).Border(1, ui.seam).Items(el.Center).Gap(10).Child(
			el.Div().W(el.Dp(46)).H(el.Dp(46)).Rounded(14).Bg(ui.successSoft).Center().Child(
				assets.Lucide(cx, "check", 22, ui.success),
			),
			el.Text("暂无待你决定的事项").Bold().TextSize(navTitleSize).TextColor(ui.ink),
			el.Text("当团队需要工具审批、人工拍板或幕僚长给出候选菜单时，会第一时间出现在这里。").
				TextSize(subSize).TextColor(ui.muted).TextAlign(el.Center).LineHeight(1.5),
		))
	}
	root.Child(list)
}

func (a *client) renderTeamPermissionCard(cx *el.Context, p worker.TeamLivePermission) el.Element {
	memberName := a.teamMemberForPerm(p)
	c := el.Div().Rounded(16).Bg(ui.warningSoft).Border(1, ui.warningBorder).P(14).Gap(10).Child(
		row().Gap(8).Child(
			assets.TeamAvatar(cx, memberName, 26),
			el.Div().Grow().W(el.Dp(0)).Gap(1).Child(
				el.Text(memberName+" · 实时工具审批").Bold().TextSize(captionSize).TextColor(ui.warning).MaxLines(1),
				el.Text(cmp.Or(p.JobTitle, p.ToolName)).TextSize(microSize).TextColor(ui.muted).MaxLines(1),
			),
		),
		el.Text(cmp.Or(p.Title, p.ToolName)).Bold().TextSize(taskTitleSize).TextColor(ui.ink),
	)
	if strings.TrimSpace(p.Detail) != "" {
		c.Child(el.Div().P(10).Rounded(10).Bg(ui.surface).Border(1, ui.seam).Child(
			el.Text(p.Detail).Mono().TextSize(captionSize).TextColor(ui.ink).LineHeight(1.4),
		))
	}
	denyBtn := secondaryButton("拒绝", nil).Grow().W(el.Dp(0))
	a.attachReliableTap(cx, "team-perm-deny-"+p.RequestID, denyBtn, a.team.busy, func() { a.respondTeamPerm(p.RunID, p.RequestID, "deny") })
	allowBtn := primaryButton("允许一次", nil, a.team.busy).MinH(el.Dp(44)).Grow().W(el.Dp(0))
	a.attachReliableTap(cx, "team-perm-allow-"+p.RequestID, allowBtn, a.team.busy, func() { a.respondTeamPerm(p.RunID, p.RequestID, "allow_once") })
	c.Child(row().Gap(10).Pt(2).Child(denyBtn, allowBtn))
	return c
}

func (a *client) renderTeamDecisionCard(cx *el.Context, d domain.Decision) el.Element {
	if a.team.unlockGates == nil {
		a.team.unlockGates = make(map[string]bool)
	}
	tag := "待你拍板"
	if d.Kind == "menu" {
		tag = "幕僚长候选菜单"
	}
	memberName := a.teamMemberForDecision(d)
	c := el.Div().Rounded(16).Bg(ui.surface).Border(1, ui.warningBorder).P(14).Gap(10).Child(
		row().Gap(8).Child(
			assets.TeamAvatar(cx, memberName, 28),
			el.Text(memberName).Weight(font.SemiBold).TextSize(subSize).TextColor(ui.ink),
			el.Div().Px(8).Py(2).Rounded(6).Bg(ui.warningSoft).Child(
				el.Text(tag).TextSize(microSize).Bold().TextColor(ui.warning),
			),
			el.Div().Grow(),
			el.Text(d.CreatedAt.Local().Format("01/02 15:04")).TextSize(microSize).TextColor(ui.faint),
		),
		el.Text(d.Question).Bold().TextSize(taskTitleSize).TextColor(ui.ink).LineHeight(1.4),
	)
	if strings.TrimSpace(d.Recommendation) != "" {
		c.Child(row().Gap(6).Px(10).Py(7).Rounded(10).Bg(ui.accentSoft).Child(
			assets.Lucide(cx, "sparkles", 14, ui.accentInk),
			el.Text("建议："+d.Recommendation).TextSize(captionSize).Medium().TextColor(ui.accentInk).Grow().W(el.Dp(0)).LineHeight(1.4),
		))
	}
	if strings.TrimSpace(d.ShadowAnswer) != "" {
		shadow := "影子裁决：" + d.ShadowAnswer
		if strings.TrimSpace(d.ShadowReason) != "" {
			shadow += "（" + d.ShadowReason + "）"
		}
		c.Child(el.Text(shadow).TextSize(captionSize).TextColor(ui.muted).LineHeight(1.4))
	}

	if len(d.Options) > 0 {
		opts := el.Div().Gap(8)
		for i, opt := range d.Options {
			opt := opt
			letter := string(rune('A' + i))
			isRec := strings.EqualFold(strings.TrimSpace(d.Recommendation), strings.TrimSpace(opt))
			bg, border, fg := ui.canvas, ui.border, ui.ink
			if isRec {
				bg, border, fg = ui.accentSoft, ui.accentBorder, ui.accentInk
			}
			opts.Child(row().Name(letter+" "+opt).Gap(10).MinH(el.Dp(42)).Px(12).Py(8).Rounded(12).
				Bg(bg).Border(1, border).
				Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
				OnClick(func() {
					if !a.team.busy {
						a.requestAnswerDecision(d, opt)
					}
				}).
				Child(
					el.Div().W(el.Dp(24)).H(el.Dp(24)).NoShrink().Rounded(12).Center().Bg(ui.surface).Border(1, border).Child(
						el.Text(letter).TextSize(captionSize).Bold().TextColor(fg),
					),
					el.Text(opt).TextSize(subSize).Medium().TextColor(fg).Grow().W(el.Dp(0)).LineHeight(1.35),
				))
		}
		c.Child(opts)
	}

	// Optional hard-gate temporary unlock toggle (requires 2-step confirmation on submit).
	if d.Kind != "menu" {
		unlocked := a.team.unlockGates[d.ID]
		checkBg, checkBorder := ui.surface, ui.border
		if unlocked {
			checkBg, checkBorder = ui.danger, ui.danger
		}
		toggle := row().Name("同时临时解锁本次硬门控").Gap(8).Py(4).
			OnClick(func() { a.team.unlockGates[d.ID] = !unlocked }).
			Child(
				el.Div().Size(el.Dp(18)).NoShrink().Rounded(5).Bg(checkBg).Border(1, checkBorder).Center().Child(func() el.Element {
					if unlocked {
						return assets.Lucide(cx, "check", 12, ui.onAccent)
					}
					return el.Div()
				}()),
				el.Text("同时临时解锁本次硬门控（需二次确认）").TextSize(captionSize).TextColor(func() color.NRGBA {
					if unlocked {
						return ui.danger
					}
					return ui.muted
				}()),
			)
		c.Child(toggle)
	}

	draftPtr := a.teamDraftPtr(&a.team.decisionDrafts, d.ID)
	inputID := "decision-draft-" + d.ID
	inp := a.attachPasteReader(inputnav.TextArea(cx, inputID).Name("自定义回复 "+d.ID).Bind(draftPtr).
		Placeholder("输入自定义答复…").ReadOnly(a.team.busy).AutoGrow(1, 3).
		WFull().MinH(el.Dp(36)).Px(10).Py(8).TextSize(subSize).TextColor(ui.ink).
		Bg(transparent()).Border(0, transparent()).
		FocusStyle(func(s *el.Style) { s.Bg(transparent()).BorderColor(transparent()) }).
		CaptureKeys(string(key.NameReturn), string(key.NameEnter)).
		OnKey(func(e el.KeyEvent) bool {
			if e.Name == string(key.NameReturn) || e.Name == string(key.NameEnter) {
				a.requestAnswerDecision(d, strings.TrimSpace(*draftPtr))
				return true
			}
			return false
		}).NoShrink(), a.team.busy)
	canSubmit := !a.team.busy && strings.TrimSpace(*draftPtr) != ""
	submitBtn := a.teamSendButton(cx, "decision-send-"+d.ID, inputID, "提交", false, a.team.busy, canSubmit, func() {
		a.requestAnswerDecision(d, *draftPtr)
	})
	c.Child(row().Gap(6).P(4).Rounded(22).Bg(ui.canvas).Border(1, ui.border).Child(
		el.Div().Grow().W(el.Dp(0)).Child(inp),
		submitBtn,
	))
	return c
}

func (a *client) renderTeamProposalCard(cx *el.Context, j domain.Job) el.Element {
	ignoreBtn := secondaryButton("忽略", nil).Grow().W(el.Dp(0))
	a.attachReliableTap(cx, "team-prop-cancel-"+j.ID, ignoreBtn, a.team.busy, func() { a.teamJobAction(j.ID, "reject", "已忽略提案") })
	approveBtn := primaryButton("批准执行", nil, a.team.busy).MinH(el.Dp(44)).Grow().W(el.Dp(0))
	a.attachReliableTap(cx, "team-prop-approve-"+j.ID, approveBtn, a.team.busy, func() { a.teamJobAction(j.ID, "approve", "已批准执行") })
	memberName := a.teamMemberForJob(j)
	return card().P(14).Gap(10).Child(
		row().Gap(8).Child(
			assets.TeamAvatar(cx, memberName, 26),
			el.Text(memberName).Weight(font.SemiBold).TextSize(subSize).TextColor(ui.ink),
			el.Div().Px(8).Py(2).Rounded(6).Bg(ui.accentSoft).Child(
				el.Text("待批准提案").TextSize(microSize).Bold().TextColor(ui.accentInk),
			),
			el.Div().Grow(),
			el.Text(a.projectName(j.WorkspaceID)).TextSize(captionSize).TextColor(ui.muted),
		),
		el.Text(j.Title).Bold().TextSize(taskTitleSize).TextColor(ui.ink),
		el.Text(j.Prompt).TextSize(subSize).TextColor(ui.muted).MaxLines(4).LineHeight(1.45),
		row().Gap(10).Pt(2).Child(ignoreBtn, approveBtn),
	)
}

func (a *client) renderTeamBriefing(cx *el.Context, root *el.DivEl, wide bool, topInset float32) {
	list := a.teamTabList(cx, "team-briefing-list", wide, topInset, 12)

	var items []domain.FeedItem
	for i := len(a.team.snapshot.State.Feed) - 1; i >= 0; i-- {
		if a.team.snapshot.State.Feed[i].Brief != nil {
			items = append(items, a.team.snapshot.State.Feed[i])
		}
	}
	if len(items) > 0 {
		list.Child(row().Child(
			sectionLabel(fmt.Sprintf("共 %d 条重点简报", len(items))),
			el.Div().Grow(),
			el.Div().Name("全部已读").Px(10).Py(5).Rounded(8).Bg(ui.subtle).
				Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
				OnClick(func() { a.markTeamRead("") }).
				Child(el.Text("全部已读").TextSize(captionSize).Medium().TextColor(ui.accentInk)),
		))
		for _, item := range items {
			item := item
			b := item.Brief
			tagLabel := "重点"
			switch b.Tag {
			case "asked":
				tagLabel = "你交代的"
			case "decide":
				tagLabel = "待决定"
			case "flag":
				switch b.Reason {
				case "risk":
					tagLabel = "风险提醒"
				case "milestone":
					tagLabel = "里程碑"
				case "blocker":
					tagLabel = "阻塞"
				}
			}
			sender := cmp.Or(a.team.snapshot.State.FeedSender(item), b.Agent, "团队助手")
			c := card().P(14).Gap(8).Child(
				row().Gap(8).Child(
					assets.TeamAvatar(cx, sender, 26),
					el.Text(sender).Weight(font.SemiBold).TextSize(subSize).TextColor(ui.ink),
					el.Div().Px(7).Py(2).Rounded(6).Bg(ui.accentSoft).Child(
						el.Text(tagLabel).TextSize(microSize).Bold().TextColor(ui.accentInk),
					),
					el.Div().Grow(),
					el.Text(item.At.Local().Format("01/02 15:04")).TextSize(microSize).TextColor(ui.faint),
				),
			)
			if strings.TrimSpace(b.Why) != "" {
				c.Child(el.Text("标注原因：" + b.Why).TextSize(captionSize).Medium().TextColor(ui.warning).LineHeight(1.4))
			}
			if displayText := formatTeamFeedDisplayText(item.Text); displayText != "" {
				doc := a.teamMarkdownDoc("brief/"+item.ID, displayText)
				c.Child(el.Div().WFull().Child(a.renderMarkdownSelectable(cx, "team-brief-"+item.ID, doc, 10)))
			}
			actions := row().Gap(8).Pt(2)
			if item.JobID != "" {
				jobID := item.JobID
				actions.Child(el.Div().Name("查看任务").Px(10).Py(5).Rounded(8).Bg(ui.subtle).
					Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
					OnClick(func() { a.openTeamJob(jobID) }).
					Child(el.Text("查看对话").TextSize(captionSize).Medium().TextColor(ui.ink)))
			}
			if b.Tag == "flag" {
				actions.Child(el.Div().Grow())
				usefulSel := b.Feedback == "useful"
				noiseSel := b.Feedback == "noise"
				fbBtn := func(label string, sel bool, useful bool) el.Element {
					bg, fg := ui.subtle, ui.muted
					if sel {
						bg, fg = ui.accentSoft, ui.accentInk
					}
					return el.Div().Name(label).Px(10).Py(5).Rounded(8).Bg(bg).
						Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
						OnClick(func() { a.sendBriefingFeedback(item.ID, useful) }).
						Child(el.Text(label).TextSize(captionSize).Medium().TextColor(fg))
				}
				actions.Child(fbBtn("有帮助", usefulSel, true), fbBtn("不重要", noiseSel, false))
			}
			c.Child(actions)
			list.Child(c)
		}
	} else {
		list.Child(el.Div().Mt(28).P(24).Rounded(16).Bg(ui.surface).Border(1, ui.seam).Items(el.Center).Gap(10).Child(
			el.Div().W(el.Dp(46)).H(el.Dp(46)).Rounded(14).Bg(ui.accentSoft).Center().Child(
				assets.Lucide(cx, "file-text", 22, ui.accentInk),
			),
			el.Text("还没有重点简报").Bold().TextSize(navTitleSize).TextColor(ui.ink),
			el.Text("在「主会话」交代目标，或成员标记风险/里程碑/阻塞后，重要结论会自动汇总到这里。").
				TextSize(subSize).TextColor(ui.muted).TextAlign(el.Center).LineHeight(1.5),
		))
	}
	root.Child(list)
}

func (a *client) renderTeamActivity(cx *el.Context, root *el.DivEl, wide bool, topInset float32) {
	list := a.teamTabList(cx, "team-activity-list", wide, topInset, 14)

	paused := a.team.snapshot.State.Paused
	pauseLabel := "暂停调度"
	if paused {
		pauseLabel = "恢复调度"
	}
	list.Child(card().P(12).Gap(10).Child(
		row().Gap(8).Child(
			el.Div().Size(el.Dp(8)).NoShrink().Rounded(4).Bg(func() color.NRGBA {
				if paused {
					return ui.muted
				}
				return ui.success
			}()),
			el.Text(func() string {
				if paused {
					return "自主团队调度已暂停"
				}
				return "自主团队调度运行中"
			}()).Bold().TextSize(subSize).TextColor(ui.ink).Grow().W(el.Dp(0)),
		),
		row().Gap(8).Child(
			softButton(cx, "", "幕僚长巡检", a.triggerTeamBriefing).Grow().W(el.Dp(0)),
			secondaryButton(pauseLabel, a.toggleTeamPause).Grow().W(el.Dp(0)),
		),
	))

	// Team role roster with portraits, agent binding, and live busy/idle indicator.
	var enabledMembers []domain.Member
	for _, m := range a.teamMembers() {
		if m.Enabled {
			enabledMembers = append(enabledMembers, m)
		}
	}
	if len(enabledMembers) > 0 {
		rosterCard := card().P(0).Gap(0)
		for i, m := range enabledMembers {
			if i > 0 {
				rosterCard.Child(rule())
			}
			busy := a.teamMemberBusy(m.ID)
			stateLabel, stateClr := "空闲", ui.muted
			if busy {
				stateLabel, stateClr = "推进中", ui.success
			}
			meta := agentName(m.Harness)
			if strings.TrimSpace(m.Model) != "" {
				meta += " · " + strings.TrimSpace(m.Model)
			}
			rosterCard.Child(row().Gap(11).Px(14).Py(11).Child(
				assets.TeamAvatar(cx, m.Name, 34),
				el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
					row().Gap(6).Child(
						el.Text(m.Name).Weight(font.SemiBold).TextSize(subSize).TextColor(ui.ink).MaxLines(1),
						el.Text(meta).TextSize(microSize).TextColor(ui.faint).MaxLines(1),
					),
					el.Text(m.Profile).TextSize(captionSize).TextColor(ui.muted).MaxLines(1),
				),
				row().Gap(5).NoShrink().Child(
					el.Div().Size(el.Dp(6)).Rounded(3).Bg(stateClr),
					el.Text(stateLabel).TextSize(microSize).Medium().TextColor(stateClr),
				),
			))
		}
		list.Child(el.Div().Gap(8).Child(sectionLabel(fmt.Sprintf("团队角色 (%d)", len(enabledMembers))), rosterCard))
	}

	var activeChannels []domain.Channel
	for _, ch := range a.team.snapshot.State.Channels {
		if !ch.Archived {
			activeChannels = append(activeChannels, ch)
		}
	}
	if len(activeChannels) > 0 {
		chCard := card().P(0).Gap(0)
		for i, ch := range activeChannels {
			ch := ch
			if i > 0 {
				chCard.Child(rule())
			}
			unread := a.teamChannelUnreadCount(ch.Slug)
			r := row().Name("# "+ch.Name).Gap(10).Px(14).Py(12).
				Active(func(s *el.Style) { s.Bg(ui.subtle) }).
				OnClick(func() { a.openTeamTopic(ch.Slug) }).
				Child(
					assets.Lucide(cx, "blocks", 16, ui.accentInk),
					el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
						el.Text("# "+ch.Name).Medium().TextSize(subSize).TextColor(ui.ink).MaxLines(1),
						el.Text(cmp.Or(ch.Goal, "工作主题频道")).TextSize(captionSize).TextColor(ui.muted).MaxLines(1),
					),
				)
			if unread > 0 {
				r.Child(el.Div().Px(7).Py(2).Rounded(10).Bg(ui.accentSoft).Child(
					el.Text(fmt.Sprint(unread)).TextSize(microSize).Bold().TextColor(ui.accentInk),
				))
			}
			r.Child(assets.Lucide(cx, "chevron-right", 15, ui.faint))
			chCard.Child(r)
		}
		list.Child(el.Div().Gap(8).Child(sectionLabel("工作主题频道"), chCard))
	}

	running, queued, recent := a.teamJobBuckets()
	renderBucket := func(title string, jobs []domain.Job) {
		if len(jobs) == 0 {
			return
		}
		panel := card().P(0).Gap(0)
		for i, j := range jobs {
			j := j
			if i > 0 {
				panel.Child(rule())
			}
			memberName := a.teamMemberForJob(j)
			panel.Child(row().Name(j.Title).Gap(10).Px(14).Py(12).
				Active(func(s *el.Style) { s.Bg(ui.subtle) }).
				OnClick(func() { a.openTeamJob(j.ID) }).
				Child(
					assets.TeamAvatar(cx, memberName, 30),
					el.Div().Grow().W(el.Dp(0)).Gap(3).Child(
						el.Text(j.Title).Medium().TextSize(subSize).TextColor(ui.ink).MaxLines(1),
						el.Text(memberName+" · "+a.projectName(j.WorkspaceID)+" · "+teamJobStatusLabel(j.Status)+" · "+teamJobAge(j)).
							TextSize(captionSize).TextColor(ui.muted).MaxLines(1),
					),
					assets.Lucide(cx, "chevron-right", 15, ui.faint),
				))
		}
		list.Child(el.Div().Gap(8).Child(sectionLabel(fmt.Sprintf("%s (%d)", title, len(jobs))), panel))
	}
	renderBucket("进行中", running)
	renderBucket("排队与等待", queued)
	renderBucket("最近完成", recent)

	if len(running) == 0 && len(queued) == 0 && len(recent) == 0 && len(activeChannels) == 0 {
		list.Child(el.Div().P(20).Rounded(16).Bg(ui.surface).Border(1, ui.seam).Items(el.Center).Gap(6).Child(
			el.Text("暂无进行中或历史团队任务").Medium().TextSize(subSize).TextColor(ui.muted),
			note("在「主会话」发出任务后，这里会实时展示各项目执行状态。"),
		))
	}
	root.Child(list)
}

func (a *client) renderTeamTopic(cx *el.Context, root *el.DivEl, wide bool, topInset float32) {
	padX := float32(16)
	if wide {
		padX = a.detailInsetX(cx, conversationReadingMaxW, 20)
	}
	slug := a.team.topicSlug
	list := el.Div().ID("team-topic-" + slug).Grow().H(el.Dp(0)).ScrollY().Px(padX).Pt(topInset).Pb(14).Gap(12)

	var matched []domain.FeedItem
	for _, item := range a.team.snapshot.State.Feed {
		if slices.Contains(item.Channels, slug) {
			matched = append(matched, item)
		}
	}
	if len(matched) == 0 {
		list.Child(card().Items(el.Center).Gap(6).Child(
			el.Text("此主题暂无消息").Medium().TextSize(subSize).TextColor(ui.muted),
			note("在主会话交代相关工作时，主脑与成员会自动归类到此主题。"),
		))
	} else {
		list.Child(row().Child(
			sectionLabel(fmt.Sprintf("%d 条记录", len(matched))),
			el.Div().Grow(),
			el.Div().Name("标记已读").Px(10).Py(5).Rounded(8).Bg(ui.subtle).
				OnClick(func() { a.markTeamRead(slug) }).
				Child(el.Text("标记已读").TextSize(captionSize).Medium().TextColor(ui.accentInk)),
		))
		for idx, item := range matched {
			list.Child(a.renderTeamFeedItem(cx, item, teamFeedOwnerRead(matched, idx)))
		}
	}
	root.Child(list)
}

func (a *client) renderTeamJobDetail(cx *el.Context, root *el.DivEl, wide bool, topInset float32) el.Element {
	padX := float32(16)
	if wide {
		padX = a.detailInsetX(cx, conversationReadingMaxW, 20)
	}
	job, ok := a.findTeamJob(a.team.jobID)
	if !ok {
		root.Child(el.Div().Grow().Center().Px(padX).Pt(topInset).Child(note("未找到该团队任务")))
		return nil
	}

	statusLabel, statusFg := teamStatusMeta(job.Status)
	list := el.Div().ID("team-job-" + job.ID).Grow().H(el.Dp(0)).ScrollY().Px(padX).Pt(topInset + 4).Pb(16).Gap(16)

	// Clean header metadata & status with role portrait.
	memberName := a.teamMemberForJob(job)
	metaParts := []string{memberName, a.projectName(job.WorkspaceID)}
	if job.Harness != "" {
		metaParts = append(metaParts, agentName(job.Harness))
	}
	if age := teamJobAge(job); age != "" {
		metaParts = append(metaParts, age)
	}
	list.Child(row().Gap(12).Items(el.Start).Child(
		assets.TeamAvatar(cx, memberName, 40),
		el.Div().Grow().W(el.Dp(0)).Gap(6).Child(
			row().Gap(8).Child(
				row().Gap(5).Px(9).Py(3).Rounded(8).Bg(ui.surface).Border(1, ui.seam).NoShrink().Child(
					el.Div().W(el.Dp(6)).H(el.Dp(6)).Rounded(3).Bg(statusFg),
					el.Text(statusLabel).Medium().TextSize(captionSize).TextColor(statusFg),
				),
				el.Text(strings.Join(metaParts, " · ")).TextSize(captionSize).TextColor(ui.muted).MaxLines(1).Grow().W(el.Dp(0)),
			),
			el.Text(job.Title).Bold().TextSize(19).TextColor(ui.ink).LineHeight(1.32),
		),
	))

	// Primary and contextual actions: never cram 3 buttons onto one narrow phone
	// row where labels wrap awkwardly. Put the primary CTA on its own clean row
	// when multiple secondary actions are present.
	var secondaryBtns []el.Element
	switch {
	case job.Status == "failed" || job.Status == "cancelled" || job.Status == "completed":
		rerunBtn := secondaryButton("重新执行", nil).Grow().W(el.Dp(0))
		a.attachReliableTap(cx, "team-job-rerun-"+job.ID, rerunBtn, a.team.busy, func() { a.teamJobAction(job.ID, "run", "已重新排队执行") })
		secondaryBtns = append(secondaryBtns, rerunBtn)
		if job.Status == "failed" {
			repairBtn := secondaryButton("诊修", nil).Grow().W(el.Dp(0))
			a.attachReliableTap(cx, "team-job-repair-"+job.ID, repairBtn, a.team.busy, func() { a.teamJobAction(job.ID, "repair", "已启动项目诊修") })
			secondaryBtns = append(secondaryBtns, repairBtn)
		}
	case domain.CanCancel(job.Status):
		cancelBtn := dangerButton("取消任务", nil).MinH(el.Dp(44)).Grow().W(el.Dp(0))
		a.attachReliableTap(cx, "team-job-cancel-"+job.ID, cancelBtn, a.team.busy, func() { a.teamJobAction(job.ID, "cancel", "已提交取消请求") })
		secondaryBtns = append(secondaryBtns, cancelBtn)
	}
	if job.TaskID != "" {
		openBtn := primaryButton("查看执行日志", nil, false).MinH(el.Dp(44)).Px(14)
		a.attachReliableTap(cx, "team-job-log-"+job.ID, openBtn, false, func() { a.openTeamSession(job) })
		if !wide && len(secondaryBtns) >= 2 {
			list.Child(el.Div().Gap(10).Child(
				openBtn.WFull(),
				row().Gap(10).Child(secondaryBtns...),
			))
		} else {
			btns := row().Gap(10).Child(openBtn.Grow().W(el.Dp(0)))
			btns.Child(secondaryBtns...)
			list.Child(btns)
		}
	} else if len(secondaryBtns) > 0 {
		list.Child(row().Gap(10).Child(secondaryBtns...))
	}

	// Goal prompt card.
	list.Child(el.Div().Gap(6).Child(
		sectionLabel("目标说明"),
		card().P(14).Gap(0).Child(
			el.Text(job.Prompt).Selectable().TextSize(bodySize).TextColor(ui.ink).LineHeight(1.48),
		),
	))

	if strings.TrimSpace(job.Error) != "" {
		list.Child(el.Div().P(14).Rounded(14).Bg(ui.dangerSoft).Border(1, ui.dangerBorder).Gap(6).Child(
			row().Gap(6).Child(
				assets.Lucide(cx, "triangle-alert", 15, ui.danger),
				el.Text("执行异常").Bold().TextSize(subSize).TextColor(ui.danger),
			),
			el.Text(job.Error).Selectable().TextSize(captionSize).TextColor(ui.ink).LineHeight(1.45),
		))
	}

	if summary := formatTeamFeedDisplayText(job.Summary); summary != "" {
		doc := a.teamMarkdownDoc("job-sum/"+job.ID, summary)
		list.Child(el.Div().Gap(6).Child(
			sectionLabel("最新进展"),
			el.Div().WFull().Px(2).Child(a.renderMarkdownSelectable(cx, "team-job-sum-"+job.ID, doc, 12)),
		))
	}
	root.Child(list)

	if job.TaskID != "" {
		return a.renderTeamJobFollowUpBar(cx, job, wide, padX)
	}
	return nil
}

func (a *client) renderTeamJobImagesStrip(cx *el.Context, jobID string) el.Element {
	imgs := a.team.jobPendingImages[jobID]
	if len(imgs) == 0 {
		return nil
	}
	strip := row().Wrap().Gap(8)
	width, _ := a.usableSize(cx)
	target := float32(20)
	if a.usesWorkspaceShell(width) {
		target = 44
	}
	for i := range imgs {
		idx := i
		item := imgs[i]
		strip.Child(a.renderPendingMediaTile(cx, item, target, func() { a.removeTeamJobImage(jobID, idx) }))
	}
	return strip
}

func (a *client) teamJobReplyHint(job domain.Job) string {
	model := strings.TrimSpace(job.Model)
	if a.team.view == "session" && a.team.session.taskID == job.TaskID && strings.TrimSpace(a.team.session.session.Model) != "" {
		model = strings.TrimSpace(a.team.session.session.Model)
	}
	if model != "" {
		return model
	}
	if h := cmp.Or(strings.TrimSpace(a.team.session.session.Harness), strings.TrimSpace(job.Harness)); h != "" {
		return agentName(h) + " · 默认模型"
	}
	return "默认模型"
}

func (a *client) renderTeamJobFollowUpBar(cx *el.Context, job domain.Job, wide bool, padX float32) el.Element {
	draftPtr := a.teamDraftPtr(&a.team.jobFollowDrafts, job.ID)
	pendingImgs := a.team.jobPendingImages[job.ID]
	status := job.Status
	if a.team.view == "session" && a.team.session.taskID == job.TaskID && a.team.session.session.Status != "" {
		status = a.team.session.session.Status
	}
	var onAccess func()
	if !a.teamJobSandboxFixed(job) {
		onAccess = func() { a.openTeamJobSandboxPicker(job) }
	}
	send := func() { a.sendTeamJobFollowUp(job) }
	if status == "cancelling" {
		// Keep the draft editable while the old turn releases its lease.
		send = nil
	}
	return a.renderReplyDock(cx, replyDockConfig{
		id:          "team-job-follow-" + job.ID,
		key:         "team-job-" + job.ID,
		editorLabel: "任务追加指令",
		hint:        a.teamJobReplyHint(job),
		draft:       draftPtr,
		hasImages:   len(pendingImgs) > 0,
		renderStrip: func(cx *el.Context) el.Element { return a.renderTeamJobImagesStrip(cx, job.ID) },
		growth:      &a.team.followGrowth,
		sandbox:     a.effectiveTeamJobSandbox(job),
		accessLabel: "会话权限",
		running:     status == "running",
		busy:        a.team.busy,
		wide:        wide,
		padX:        padX,
		leftIcon:    "paperclip",
		leftLabel:   "添加图片",
		leftActive:  len(pendingImgs) > 0,
		onLeft:      func() { a.pickTeamJobImages(job.ID) },
		onAccess:    onAccess,
		onSend:      send,
		onStop:      func() { a.teamJobAction(job.ID, "cancel", "已提交取消请求") },
	})
}

func teamPolicyLabel(policy string) string {
	switch strings.TrimSpace(policy) {
	case "team_worker":
		return "自主执行"
	case "single_agent":
		return "单 Agent"
	case "team_judge":
		return "团队裁决"
	case "team_briefing":
		return "幕僚长巡检"
	default:
		return strings.TrimSpace(policy)
	}
}

func (a *client) teamSessionHeader(cx *el.Context, wide bool) el.Element {
	s := &a.team.session
	titleText := cmp.Or(strings.TrimSpace(s.session.Title), strings.TrimSpace(s.jobTitle), "完整对话")
	statusRaw := cmp.Or(s.session.Status, "running")
	memberName := "团队助手"
	if job, ok := a.findTeamJob(cmp.Or(s.jobID, a.team.jobID)); ok {
		memberName = a.teamMemberForJob(job)
		if s.session.Status == "" {
			statusRaw = job.Status
		}
	}
	statusText, fg := teamStatusMeta(statusRaw)
	liveAct, liveActive := conversationActiveActivity(statusRaw, "", s.messages)
	if liveAct.label != "" {
		statusText = liveAct.label
	}
	metaParts := []string{memberName}
	if s.session.Harness != "" {
		metaParts = append(metaParts, agentName(s.session.Harness))
	}
	if s.session.WorkspaceID != "" {
		metaParts = append(metaParts, a.projectName(s.session.WorkspaceID))
	}
	branch := strings.TrimSpace(s.session.Branch)
	metaSuffix := "· " + strings.Join(metaParts, " · ")

	openStatus := func() {
		if !a.team.busy {
			a.team.picker = teamPickerSessionStatus
		}
	}
	openActions := func() {
		if !a.team.busy {
			a.team.picker = teamPickerSessionActions
		}
	}

	if wide {
		dw := a.detailPaneWidth(cx)
		wideSuffix := metaSuffix
		if branch != "" && dw >= 580 {
			wideSuffix += " · " + branch
		}
		meta := row().Gap(5).Child(
			el.Div().W(el.Dp(6)).H(el.Dp(6)).NoShrink().Rounded(3).Bg(fg),
			el.Text(statusText).Medium().TextSize(microSize).TextColor(fg).NoShrink(),
			el.Text(wideSuffix).MaxLines(1).TextSize(microSize).TextColor(ui.muted).Grow().W(el.Dp(0)),
		)
		titleCol := conversationGlass(row().Name("会话详情").Grow().W(el.Dp(0)).H(el.Dp(44)).Gap(9).Rounded(22).Pl(9).Pr(15)).
			OnClick(openStatus).Child(
			assets.TeamAvatar(cx, memberName, 26),
			el.Div().Grow().W(el.Dp(0)).Gap(1).Justify(el.Center).Child(
				el.Text(titleText).Weight(font.SemiBold).MaxLines(1).TextSize(subSize+1).TextColor(ui.ink),
				meta,
			),
		)
		if liveActive {
			titleCol.Pr(8).Child(titleActivityGlyph(cx, liveAct))
		}
		left := row().Gap(8).NoShrink().Child(
			a.teamGlassSidebarToggle(cx),
			a.teamGlassCircle(cx, true, "chevron-left", "返回", a.teamBack),
		)
		right := row().Gap(8).NoShrink()
		if usage := usageFromAgentRun(s.session.Usage); usage.total > 0 {
			chip := conversationGlass(row().Name("查看会话状态").Gap(5).H(el.Dp(44)).Px(14).Rounded(22).NoShrink()).
				OnClick(openStatus).
				Child(
					assets.Lucide(cx, "chart-no-axes-column", 13, ui.accentInk),
					el.Text(formatCompactTokens(usage.total)).Medium().TextSize(captionSize).TextColor(ui.ink),
				)
			if usage.InputTokens > 0 && dw >= 520 {
				chip.Child(
					el.Text("·").TextSize(captionSize).TextColor(ui.faint),
					el.Text(usage.hitRate).Medium().TextSize(captionSize).TextColor(ui.accentInk),
				)
			}
			right.Child(chip)
		}
		right.Child(a.teamGlassCircle(cx, true, "ellipsis", "会话操作", openActions))
		return row().Gap(8).Px(14).H(el.Dp(tabletHeaderHeight)).NoShrink().Child(left, titleCol, right)
	}

	// Mobile phone floating frosted-glass capsule header aligned with conversation.go.
	circle := func(label string) *el.DivEl {
		return conversationGlass(el.Div().W(el.Dp(44)).H(el.Dp(44)).Rounded(22).NoShrink().Center()).Name(label)
	}
	meta := row().Gap(5).Child(
		el.Div().W(el.Dp(6)).H(el.Dp(6)).NoShrink().Rounded(3).Bg(fg),
		el.Text(statusText).Medium().TextSize(microSize).TextColor(fg).NoShrink(),
		el.Text(metaSuffix).Grow().W(el.Dp(0)).MaxLines(1).TextSize(microSize).TextColor(ui.muted),
	)
	titleCol := conversationGlass(row().Name("会话详情").Grow().W(el.Dp(0)).H(el.Dp(44)).Gap(8).Rounded(22).Pl(9).Pr(14)).
		OnClick(openStatus).Child(
		assets.TeamAvatar(cx, memberName, 26),
		el.Div().Grow().W(el.Dp(0)).Gap(1).Justify(el.Center).Child(
			el.Text(titleText).Medium().MaxLines(1).TextSize(subSize+1).TextColor(ui.ink),
			meta,
		),
	)
	if liveActive {
		titleCol.Pr(8).Child(titleActivityGlyph(cx, liveAct))
	}
	backBtn := circle("返回").OnClick(a.teamBack).Child(assets.Lucide(cx, "chevron-left", 19, ui.ink))
	rightBtn := circle("会话操作").OnClick(openActions).Child(assets.Lucide(cx, "ellipsis", 19, ui.ink))
	return row().Gap(8).Px(12).H(el.Dp(conversationHeaderHeight)).NoShrink().Child(backBtn, titleCol, rightBtn)
}

func (a *client) renderTeamSessionLog(cx *el.Context, root *el.DivEl, wide bool) {
	padX := float32(16)
	topClear := float32(conversationHeaderHeight)
	if wide {
		padX = a.detailInsetX(cx, conversationReadingMaxW, 20)
		topClear = tabletHeaderHeight
	}
	s := &a.team.session
	if len(s.records) > 0 && len(s.messages) == 0 {
		a.syncTeamSessionMessages(false)
	}

	bar := a.teamSessionHeader(cx, wide)
	attachHeader := func(area *el.DivEl) {
		if barDiv, ok := bar.(*el.DivEl); ok {
			area.Child(barDiv.Absolute().Top(0).Left(0).Right(0))
		}
	}

	if s.loading && len(s.messages) == 0 {
		area := el.Div().Grow().H(el.Dp(0)).Child(
			el.Div().WFull().HFull().Pt(topClear).Items(el.Center).Justify(el.Center).Gap(10).Child(
				el.Div().W(el.Dp(44)).H(el.Dp(44)).Rounded(14).Bg(ui.surface).Border(1, ui.seam).Center().Child(
					syncIcon(cx, "loader-circle", true),
				),
				note("正在读取团队对话…"),
			),
		)
		attachHeader(area)
		root.Child(area)
		return
	}

	if len(s.messages) == 0 {
		empty := el.Div().WFull().HFull().Pt(topClear).Items(el.Center).Justify(el.Center).Px(padX).Gap(10)
		if s.err != "" {
			empty.Child(a.errorBannerText(cx, s.err, func() { s.err = "" }))
		}
		hint := "开始执行后对话记录会自动显示在这里。"
		if s.session.Status == "ready" || s.session.Status == "queued" {
			hint = "等待团队调度，开始执行后会自动显示完整对话。"
		}
		empty.Child(
			el.Div().W(el.Dp(46)).H(el.Dp(46)).Rounded(14).Bg(ui.accentSoft).Center().Child(
				assets.Lucide(cx, "message-square", 20, ui.accentInk),
			),
			el.Text("暂无执行记录").Medium().TextSize(taskTitleSize).TextColor(ui.ink),
			el.Text(hint).TextSize(captionSize).TextColor(ui.muted).TextAlign(el.Center).LineHeight(1.45),
		)
		area := el.Div().Grow().H(el.Dp(0)).Child(empty)
		attachHeader(area)
		root.Child(area)
	} else {
		scrollArea := el.Div().Grow().H(el.Dp(0)).Child(el.Div().WFull().HFull().Child(s.scroll.Render(cx)))
		if !wide {
			if usage := usageFromAgentRun(s.session.Usage); usage.total > 0 {
				tint := ui.surface
				tint.A = 116
				if ui.dark {
					tint.A = 158
				}
				pill := row().Name("查看会话状态").Px(11).Gap(5).MinH(el.Dp(32)).Rounded(16).
					Glass().GlassClarity(0.55).GlassTint(tint).GlassSpecular(-0.4, -0.9).
					Active(func(style *el.Style) { style.GlassBoost(0.35) }).
					OnClick(func() { a.team.picker = teamPickerSessionStatus }).
					Child(
						assets.Lucide(cx, "chart-no-axes-column", 14, ui.accentInk),
						el.Text("Token").TextSize(captionSize).TextColor(ui.muted),
						el.Text(formatCompactTokens(usage.total)).Medium().TextSize(captionSize).TextColor(ui.ink),
					)
				if usage.InputTokens > 0 {
					pill.Child(
						el.Div().W(el.Dp(1)).H(el.Dp(12)).Mx(3).Bg(ui.border),
						el.Text("缓存命中率").TextSize(captionSize).TextColor(ui.muted),
						el.Text(usage.hitRate).Medium().TextSize(captionSize).TextColor(ui.accentInk),
					)
				}
				scrollArea.Child(el.Div().Absolute().Left(0).Right(0).Bottom(3).Items(el.Center).Child(
					pill.Child(assets.Lucide(cx, "chevron-right", 13, ui.faint)),
				))
			}
		}
		attachHeader(scrollArea)
		root.Child(scrollArea)
	}

	// Keep a stable sibling slot before the follow-up dock so hiding notices on
	// focus never shifts Keel's state key on the focused reply TextArea.
	job, hasJob := a.findTeamJob(cmp.Or(s.jobID, a.team.jobID))
	followFocused := hasJob && cx.Focused("team-job-follow-"+job.ID)
	showErr := (s.actionErr != "" || s.err != "" && len(s.messages) > 0) && !followFocused
	showFailed := s.session.Status == "failed" && strings.TrimSpace(s.session.Summary) != "" && !followFocused
	noticeSlot := el.Div().NoShrink().Hidden(!showErr && !showFailed)
	if showErr || showFailed {
		noticeSlot.Px(padX).Pt(4).Gap(4)
		if showErr {
			noticeSlot.Child(a.errorBannerText(cx, cmp.Or(s.actionErr, s.err), func() { s.actionErr, s.err = "", "" }))
		}
		if showFailed {
			displaySummary := formatTeamFeedDisplayText(s.session.Summary)
			summaryLine := firstLineText(displaySummary)
			if summaryLine == "" {
				summaryLine = strings.TrimSpace(displaySummary)
			}
			noticeSlot.Child(
				row().Gap(8).Px(12).Py(9).Rounded(12).Bg(ui.dangerSoft).Border(1, ui.dangerBorder).Child(
					assets.Lucide(cx, "triangle-alert", 15, ui.danger),
					el.Text(summaryLine).TextSize(captionSize).TextColor(ui.danger).MaxLines(2).Grow().W(el.Dp(0)).LineHeight(1.38),
				),
			)
		}
	}
	root.Child(noticeSlot)
	if hasJob && job.TaskID != "" {
		root.Child(a.renderTeamJobFollowUpBar(cx, job, wide, padX))
	}
}

func (a *client) renderTeamOverlay(cx *el.Context) el.Element {
	if a.team.picker == teamPickerNone {
		return nil
	}
	closeSheet := func() {
		a.team.picker = teamPickerNone
		a.team.gateConfirm = teamGateConfirm{}
	}
	vw, _ := a.usableSize(cx)
	wideModal := sidebarWidth(vw) > 0
	sheetHeader := func(title string) el.Element {
		hdr := row().Gap(8).Child(el.Text(title).Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow())
		if wideModal {
			hdr.Child(modalCloseButton(cx, closeSheet))
		}
		return hdr
	}
	pickerRow := func(name, titleText, subText string, icon el.Element, selected bool, fn func()) el.Element {
		bg := ui.surface
		titleClr := ui.ink
		if selected {
			bg = ui.accentSoft
			titleClr = ui.accentInk
		}
		r := row().Name(name).Gap(10).MinH(el.Dp(48)).Px(12).Py(9).Rounded(12).Bg(bg).
			Active(func(s *el.Style) { s.Bg(ui.subtle) }).
			OnClick(fn)
		if icon != nil {
			r.Child(el.Div().W(el.Dp(26)).H(el.Dp(26)).NoShrink().Rounded(8).Bg(ui.subtle).Center().Child(icon))
		}
		col := el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
			el.Text(titleText).TextSize(subSize).Medium().TextColor(titleClr).MaxLines(1),
		)
		if subText != "" {
			col.Child(el.Text(subText).TextSize(microSize).TextColor(ui.muted).MaxLines(2))
		}
		r.Child(col)
		if selected {
			r.Child(assets.Lucide(cx, "check", 16, ui.accentInk))
		}
		return r
	}

	sheet := el.Div().Px(16).Pb(18).Gap(12)
	switch a.team.picker {
	case teamPickerWorkspace:
		sheet.Child(sheetHeader("选择关联项目"))
		list := el.Div().Gap(4)
		list.Child(pickerRow("全部项目（团队级）", "全部项目（团队级）", "跨项目统筹协调", assets.Lucide(cx, "users-round", 14, ui.accentInk), a.team.chatWorkspaceID == "", func() {
			a.team.chatWorkspaceID = ""
			closeSheet()
		}))
		for _, p := range a.orderedProjects() {
			id := p.ID
			name := a.projectName(id)
			list.Child(pickerRow(name, name, "", assets.Lucide(cx, "folder", 14, ui.accentInk), a.team.chatWorkspaceID == id, func() {
				a.team.chatWorkspaceID = id
				closeSheet()
			}))
		}
		sheet.Child(list)
		if !wideModal {
			sheet.Child(secondaryButton("取消", closeSheet))
		}
		return a.bottomSheet(cx, "team-ws", sheet, closeSheet)

	case teamPickerSandbox:
		sheet.Child(sheetHeader("选择默认执行权限"))
		cur := cmp.Or(a.team.chatSandbox, "workspace-write")
		list := el.Div().Gap(4)
		for _, item := range accessui.Options() {
			item := item
			iconName, iconFg, _ := sandboxVisual(item.Value)
			if iconFg == ui.muted {
				iconFg = ui.accentInk
			}
			label := item.Label
			list.Child(pickerRow(label, label, item.Description, assets.Lucide(cx, iconName, 14, iconFg), cur == item.Value, func() {
				a.team.chatSandbox = item.Value
				closeSheet()
			}))
		}
		sheet.Child(list)
		if !wideModal {
			sheet.Child(secondaryButton("取消", closeSheet))
		}
		return a.bottomSheet(cx, "team-sandbox", sheet, closeSheet)

	case teamPickerJobSandbox:
		target := a.team.sandboxTargetJob
		cur := a.effectiveTeamJobSandbox(target)
		sheet.Child(sheetHeader("任务权限"))
		list := el.Div().Gap(4)
		for _, item := range accessui.Options() {
			item := item
			iconName, iconFg, _ := sandboxVisual(item.Value)
			if iconFg == ui.muted {
				iconFg = ui.accentInk
			}
			label := item.Label
			list.Child(pickerRow(label, label, item.Description, assets.Lucide(cx, iconName, 14, iconFg), cur == item.Value, func() {
				a.setTeamJobSandbox(target, item.Value)
			}))
		}
		sheet.Child(list)
		if !wideModal {
			sheet.Child(secondaryButton("取消", closeSheet))
		}
		return a.bottomSheet(cx, "team-job-sandbox", sheet, closeSheet)

	case teamPickerActions:
		paused := a.team.snapshot.State.Paused
		pauseLabel := "暂停团队调度"
		if paused {
			pauseLabel = "恢复团队调度"
		}
		items := []pullDownMenuItem{
			{label: "发起幕僚长巡检", icon: "sparkles", onClick: func() { closeSheet(); a.triggerTeamBriefing() }},
			{label: "全部标记已读", icon: "check", onClick: func() { closeSheet(); a.markTeamRead("") }},
			{label: pauseLabel, icon: "clock", onClick: func() { closeSheet(); a.toggleTeamPause() }},
			{label: "刷新自主团队", icon: "refresh-cw", onClick: func() { closeSheet(); a.refreshTeam(true) }},
		}
		return a.topRightMenuPopover(cx, "team-actions", items, closeSheet)

	case teamPickerSessionStatus:
		s := &a.team.session
		sess := s.session
		job, hasJob := a.findTeamJob(cmp.Or(s.jobID, a.team.jobID))
		titleText := cmp.Or(strings.TrimSpace(sess.Title), strings.TrimSpace(s.jobTitle), "完整对话")
		statusRaw := cmp.Or(sess.Status, "running")
		memberName := "团队助手"
		if hasJob {
			memberName = a.teamMemberForJob(job)
			if sess.Status == "" {
				statusRaw = job.Status
			}
		}
		statusLabel, statusFg := teamStatusMeta(statusRaw)
		hdr := row().Gap(8).Child(
			el.Text("会话详情").Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow(),
			row().Gap(5).NoShrink().Child(
				el.Div().W(el.Dp(6)).H(el.Dp(6)).Rounded(3).Bg(statusFg),
				el.Text(statusLabel).Medium().TextSize(subSize).TextColor(statusFg),
			),
		)
		if wideModal {
			hdr.Child(modalCloseButton(cx, closeSheet))
		}
		metric := func(label, value string) el.Element {
			return row().Gap(10).Child(
				el.Text(label).TextSize(subSize).TextColor(ui.muted).NoShrink(),
				el.Div().Grow().W(el.Dp(0)).Items(el.End).Child(
					el.Text(value).Medium().TextSize(subSize).TextColor(ui.ink).MaxLines(1),
				),
			)
		}
		metaCard := el.Div().Rounded(12).Bg(ui.canvas).Border(1, ui.seam).P(14).Gap(9).Child(
			el.Text(titleText).Bold().TextSize(subSize+1).TextColor(ui.ink).MaxLines(2),
			rule(),
			metric("执行成员", memberName),
		)
		if wsID := cmp.Or(sess.WorkspaceID, job.WorkspaceID); wsID != "" {
			metaCard.Child(metric("项目", a.projectName(wsID)))
		}
		if harness := cmp.Or(sess.Harness, job.Harness); harness != "" {
			metaCard.Child(metric("Agent", agentName(harness)))
		}
		if model := cmp.Or(strings.TrimSpace(sess.Model), strings.TrimSpace(job.Model)); model != "" {
			metaCard.Child(metric("模型", model))
		}
		if sb := cmp.Or(sess.Sandbox, job.Sandbox); sb != "" {
			metaCard.Child(metric("会话权限", runSandboxLabel(sb)))
		}
		if sess.Attempt > 0 {
			metaCard.Child(metric("执行轮次", fmt.Sprintf("第 %d 轮", sess.Attempt)))
		}
		if p := teamPolicyLabel(sess.Policy); p != "" {
			metaCard.Child(metric("执行策略", p))
		}

		body := el.Div().Gap(12).Child(hdr, metaCard)
		if br := strings.TrimSpace(sess.Branch); br != "" {
			copyBranch := br
			body.Child(el.Div().Rounded(12).Bg(ui.canvas).Border(1, ui.seam).Child(
				row().Gap(8).Px(12).Py(9).
					Active(func(s *el.Style) { s.Bg(ui.subtle) }).
					OnClick(func() {
						el.WriteClipboard(copyBranch)
						a.showToast("已复制分支")
					}).
					Child(
						assets.Lucide(cx, "compose-branch", 14, ui.accentInk),
						el.Text("分支").TextSize(microSize).TextColor(ui.muted).NoShrink(),
						el.Text(br).Mono().TextSize(microSize).TextColor(ui.ink).MaxLines(1).Grow().W(el.Dp(0)),
						assets.Lucide(cx, "copy", 13, ui.faint),
					),
			))
		}
		if summary := strings.TrimSpace(formatTeamFeedDisplayText(sess.Summary)); summary != "" {
			body.Child(el.Div().Rounded(12).Bg(ui.canvas).Border(1, ui.seam).P(12).Gap(4).Child(
				el.Text("最新摘要").TextSize(microSize).Medium().TextColor(ui.muted),
				el.Text(summary).TextSize(captionSize).TextColor(ui.ink).LineHeight(1.42).MaxLines(4),
			))
		}
		usage := usageFromAgentRun(sess.Usage)
		if usage.total > 0 {
			number := func(n int) string { return formatFullNumber(int64(n)) }
			body.Child(el.Div().Rounded(12).Bg(ui.canvas).Border(1, ui.seam).P(14).Gap(9).Child(
				metric("累计 Token", formatFullNumber(usage.total)),
				metric("输入 Token", number(usage.InputTokens)),
				metric("输出 Token", number(usage.OutputTokens)),
				rule(),
				metric("缓存命中率", usage.hitRate),
				metric("缓存读取 / 写入", number(usage.CachedInputTokens)+" / "+number(usage.CacheCreationInputTokens)),
				metric("推理输出", number(usage.ReasoningOutputTokens)),
			))
		} else {
			body.Child(note("当前会话暂无 Token 用量数据。"))
		}

		_, vh := a.usableSize(cx)
		if vh > 0 {
			maxH := max(float32(140), vh-72)
			sheet.MaxH(el.Dp(maxH)).ScrollY()
			if wideModal {
				sheet.Scrollbars(el.ScrollbarAlways)
			}
		}
		sheet.Child(body)
		if wideModal {
			return a.topInspectorPopover(cx, "team-session-status", sheet, closeSheet)
		}
		sheet.Child(secondaryButton("关闭", closeSheet))
		return a.bottomSheet(cx, "team-session-status", sheet, closeSheet)

	case teamPickerSessionActions, teamPickerSessionSandbox:
		s := &a.team.session
		sess := s.session
		job, hasJob := a.findTeamJob(cmp.Or(s.jobID, a.team.jobID))
		statusRaw := cmp.Or(sess.Status, job.Status)
		canChangeAccess := hasJob && !a.teamJobSandboxFixed(job)
		accessOpen := canChangeAccess && a.team.picker == teamPickerSessionSandbox
		items := []pullDownMenuItem{}
		if hasJob {
			items = append(items, pullDownMenuItem{
				label: "查看任务概览",
				icon:  "file-text",
				onClick: func() {
					closeSheet()
					a.team.jobID = job.ID
					a.openTeamView("job")
				},
			})
		}
		if canChangeAccess {
			sb := a.effectiveTeamJobSandbox(job)
			accessIcon, accessFg, _ := sandboxVisual(sb)
			items = append(items, pullDownMenuItem{
				label:    "会话权限",
				sub:      runSandboxLabel(sb),
				icon:     accessIcon,
				fg:       accessFg,
				chevron:  true,
				active:   accessOpen,
				disabled: a.team.busy || statusRaw == "cancelling",
				onClick: func() {
					if accessOpen {
						a.team.picker = teamPickerSessionActions
					} else {
						a.team.sandboxTargetJob = job
						a.team.picker = teamPickerSessionSandbox
					}
				},
			})
		}
		items = append(items, pullDownMenuItem{
			label:    "刷新对话",
			icon:     "refresh-cw",
			disabled: s.loading,
			onClick: func() {
				closeSheet()
				a.loadTeamSession()
			},
		})
		if hasJob {
			if domain.CanCancel(statusRaw) {
				items = append(items, pullDownMenuItem{
					label:       "取消任务",
					icon:        "square",
					destructive: true,
					disabled:    a.team.busy,
					onClick: func() {
						closeSheet()
						a.teamJobAction(job.ID, "cancel", "已提交取消请求")
					},
				})
			} else if statusRaw == "failed" || statusRaw == "cancelled" {
				items = append(items, pullDownMenuItem{
					label:    "重新执行",
					icon:     "refresh-cw",
					fg:       ui.accentInk,
					disabled: a.team.busy,
					onClick: func() {
						closeSheet()
						a.teamJobAction(job.ID, "run", "已重新排队执行")
					},
				})
			}
		}

		var sub *cascadingSubmenu
		if accessOpen {
			target := a.team.sandboxTargetJob
			if target.ID == "" {
				target = job
			}
			cur := a.effectiveTeamJobSandbox(target)
			subItems := make([]pullDownMenuItem, 0, 3)
			for _, item := range accessui.Options() {
				item := item
				iconName, iconFg, _ := sandboxVisual(item.Value)
				subItems = append(subItems, pullDownMenuItem{
					label:    item.Label,
					sub:      item.Description,
					icon:     iconName,
					fg:       iconFg,
					checked:  cur == item.Value,
					disabled: a.team.busy,
					onClick: func() {
						a.setTeamJobSandbox(target, item.Value)
					},
				})
			}
			sub = &cascadingSubmenu{
				key:           "team-session-sandbox",
				anchorIndex:   1,
				items:         subItems,
				showSubtitles: wideModal,
			}
		}
		return a.topRightCascadingMenu(cx, "team-session-actions", items, sub, closeSheet)

	case teamPickerUnlockGate:
		gc := a.team.gateConfirm
		preview := el.Div().P(10).Rounded(11).Bg(ui.canvas).Border(1, ui.seam).Child(
			el.Text("将提交答复：" + gc.answer).TextSize(captionSize).Medium().TextColor(ui.ink).MaxLines(2),
		)
		return a.centerAlertDialog(
			cx,
			"team-unlock-gate",
			"确认临时解锁本次硬门控？",
			"仅对紧接的一个 Agent 轮次放开常规门控，永久禁令与自定义禁令仍保持锁定。",
			preview,
			alertAction{label: "取消", onClick: closeSheet},
			alertAction{
				label:       "确认解锁并提交",
				bold:        true,
				destructive: true,
				disabled:    a.team.busy,
				reliableKey: "team-gate-confirm",
				onClick: func() {
					a.submitAnswerDecision(gc.decisionID, gc.answer, true)
				},
			},
			closeSheet,
		)
	}
	return nil
}
