package mobile

import (
	"image/color"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/service/mobile"
)

const (
	tabletHeaderHeight      float32 = 64
	overlaySidebarMaxWidth  float32 = 900
	conversationReadingMaxW float32 = 760
	composeReadingMaxW      float32 = 740
	usageReadingMaxW        float32 = 960
	devicesReadingMaxW      float32 = 920
)

func (a *client) safeInsets() window.SafeInsets {
	if a.win == nil {
		return window.SafeInsets{}
	}
	return a.win.SafeInsets()
}

// usableSize returns the viewport size excluding platform safe-area / keyboard insets.
func (a *client) usableSize(cx *el.Context) (float32, float32) {
	w, h := cx.ViewportSize()
	safe := a.safeInsets()
	return max(0, w-safe.Left-safe.Right), max(0, h-safe.Top-safe.Bottom)
}

// Reserve generous width for the active detail pane across iPad Mini portrait,
// Split View, and 13" iPad landscape. Portrait / narrow split widths (680-899dp)
// present the sidebar as a native iPadOS overlay drawer so the detail pane keeps
// full width instead of getting crushed into a narrow column.
func sidebarWidth(width float32) float32 {
	if width < 680 {
		return 0
	}
	if width < overlaySidebarMaxWidth {
		return min(348, max(310, width*0.43))
	}
	return min(360, max(304, width*0.275))
}

func (a *client) isOverlaySidebar(width float32) bool {
	return width >= 680 && width < overlaySidebarMaxWidth
}

func (a *client) usesWorkspaceShell(width float32) bool {
	return sidebarWidth(width) > 0 && !(a.page == pairing && a.device.ID == "")
}

func (a *client) sidebarVisible(width float32) bool {
	if !a.usesWorkspaceShell(width) {
		return false
	}
	if a.isOverlaySidebar(width) {
		return a.overlayDrawerOpen
	}
	return !a.hideSidebar
}

func (a *client) toggleSidebar(width float32) {
	if a.isOverlaySidebar(width) {
		a.overlayDrawerOpen = !a.overlayDrawerOpen
		return
	}
	a.hideSidebar = !a.hideSidebar
}

func (a *client) activeSidebarWidth(width float32) float32 {
	if !a.usesWorkspaceShell(width) || a.isOverlaySidebar(width) || a.hideSidebar {
		return 0
	}
	return sidebarWidth(width)
}

func (a *client) detailPaneWidth(cx *el.Context) float32 {
	w, _ := a.usableSize(cx)
	return max(0, w-a.activeSidebarWidth(w))
}

func (a *client) detailInsetX(cx *el.Context, maxContentW, minPad float32) float32 {
	dw := a.detailPaneWidth(cx)
	if dw <= 0 {
		return minPad
	}
	return max(minPad, (dw-maxContentW)/2)
}

func (a *client) inboxWidth(cx *el.Context) float32 {
	w, _ := a.usableSize(cx)
	if side := sidebarWidth(w); side > 0 {
		return side
	}
	return w
}

func toolbarIconButton(cx *el.Context, name, label string, active bool, fn func()) el.Element {
	bg, fg := transparent(), ui.ink
	if active {
		bg, fg = ui.accentSoft, ui.accentInk
	}
	b := el.Div().Size(el.Dp(44)).NoShrink().Rounded(22).Center().
		Bg(bg).Name(label).Child(tabletIcon(cx, name, 24, fg))
	if name == "panel-left-open" || name == "panel-left-close" || name == "ellipsis" {
		b.Bg(ui.surface).Border(1, ui.seam).Shadow(theme.ElevationSm)
	}
	if fn != nil {
		b.Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).OnClick(fn)
	}
	return b
}

func toolbarSpinButton(cx *el.Context, name, label string, spinning bool, fn func()) el.Element {
	if !spinning {
		return toolbarIconButton(cx, name, label, false, fn)
	}
	return el.Div().Size(el.Dp(44)).NoShrink().Center().Name(label).Child(syncIcon(cx, name, true))
}

func (a *client) sidebarToggleButton(cx *el.Context) el.Element {
	width, _ := a.usableSize(cx)
	icon, label := "panel-left-open", "展开会话列表"
	if a.sidebarVisible(width) {
		icon, label = "panel-left-close", "收起会话列表"
	}
	return toolbarIconButton(cx, icon, label, false, func() {
		if a.isOverlaySidebar(width) {
			cx.Focus("")
		}
		a.toggleSidebar(width)
	})
}

func tabletDetailHeader(left, center, right el.Element) el.Element {
	bar := row().Gap(8).Px(14).MinH(el.Dp(tabletHeaderHeight)).NoShrink().Bg(ui.canvas)
	if left != nil {
		bar.Child(left)
	}
	if center != nil {
		bar.Child(center)
	} else {
		bar.Child(el.Div().Grow())
	}
	if right != nil {
		bar.Child(right)
	}
	return bar
}

func (a *client) renderWorkspace(cx *el.Context, root *el.DivEl) {
	safe := a.safeInsets()
	width, _ := a.usableSize(cx)
	wide := a.usesWorkspaceShell(width)
	side := sidebarWidth(width)
	if !wide || !a.isOverlaySidebar(width) {
		a.overlayDrawerOpen = false
		a.drawer = sidebarMotion{}
	}
	if wide && a.detailSlide.active {
		if a.detailSlide.back {
			a.finishBack()
		}
		a.detailSlide = detailSlide{}
	}
	position := a.slidePosition(cx)

	// Narrow phone stack (unchanged slide navigation for inbox <-> conversation).
	if !wide {
		stage := el.Div().Absolute().Top(safe.Top).Bottom(safe.Bottom).Left(safe.Left).Right(safe.Right).Bg(ui.canvas).
			Inert(a.hasSheetOrPreview())
		if a.page == usage {
			a.renderUsage(cx, stage)
			root.Child(stage)
			return
		}
		if a.inTeamMode() {
			a.renderTeamPhone(cx, stage)
			root.Child(stage)
			return
		}
		if a.page == inbox || a.detailSlide.active {
			shift := float32(0)
			if a.detailSlide.active {
				shift = position
			}
			a.inboxLayer(cx, stage, shift)
		}
		if a.page != inbox {
			detail := el.Div().ID("conversation-page").Absolute().Left(0).Right(0).Top(0).Bottom(0).Bg(ui.canvas).
				Translate(width*(1-position), 0).Inert(a.detailSlide.back)
			a.renderConversation(cx, detail)
			stage.Child(detail)
		}
		root.Child(stage)
		return
	}

	// Unified iPad / tablet Split-View workspace:
	// - Landscape / wide (>= 900dp): persistent docked sidebar + detail pane.
	// - Portrait / narrow split (680-899dp): full-width detail pane with an
	//   elevated overlay drawer triggered by the sidebar button.
	overlay := a.isOverlaySidebar(width)
	dockedSide := a.activeSidebarWidth(width)
	if !overlay && dockedSide > 0 {
		root.Child(
			el.Div().Absolute().Left(0).Top(0).Bottom(0).W(el.Dp(safe.Left+dockedSide)).Bg(ui.subtle),
			el.Div().Absolute().Left(safe.Left+dockedSide-1).Top(0).Bottom(0).W(el.Dp(1)).Bg(ui.seam),
		)
	}

	// A tap on a non-interactive sheet label must never activate a row behind it.
	// Use Inert (not Disabled) so modal backdrops block input without overriding
	// descendant text colors such as white ink on dark user message bubbles.
	stage := el.Div().Absolute().Top(safe.Top).Bottom(safe.Bottom).Left(safe.Left).Right(safe.Right).
		Inert(a.hasSheetOrPreview())
	if !overlay && dockedSide > 0 {
		if a.inTeamMode() {
			a.teamSidebarLayer(cx, stage)
		} else {
			a.inboxLayer(cx, stage, 0)
		}
	}

	detail := el.Div().Absolute().Left(dockedSide).Right(0).Top(0).Bottom(0).Bg(ui.canvas)
	switch {
	case a.page == usage:
		a.renderUsage(cx, detail)
	case a.page == pairing:
		a.renderPair(cx, detail)
	case a.inTeamMode():
		detail.ID("team-detail-page")
		a.renderTeamDetail(cx, detail, true)
	case a.page == inbox:
		if projects := a.orderedProjects(); len(projects) > 0 {
			if a.project == "" || !a.hasProject(a.project) || a.harness == "" {
				a.ensureDefaultCompose()
			}
			a.renderCompose(cx, detail)
		} else {
			a.renderTabletEmptyWorkspace(cx, detail)
		}
	case a.page == conversation:
		detail.ID("conversation-page")
		a.renderConversation(cx, detail)
	case a.page == compose:
		a.renderCompose(cx, detail)
	}
	stage.Child(detail)
	root.Child(stage)

	if !overlay {
		return
	}
	progress := a.sidebarProgress(cx)
	if progress > 0 || a.overlayDrawerOpen {
		scrim := color.NRGBA{A: 64}
		if ui.dark {
			scrim.A = 112
		}
		scrim.A = uint8(float32(scrim.A) * progress)
		panelWidth := safe.Left + side
		layer := el.Div().Absolute().Top(0).Bottom(0).Left(0).Right(0).Bg(scrim).Inert(a.hasSheetOrPreview())
		dismiss := el.Div().Absolute().Top(0).Bottom(0).Left(panelWidth * progress).Right(0).
			Name("关闭会话列表").OnClick(func() { a.overlayDrawerOpen = false })
		panel := el.Div().Absolute().Top(0).Bottom(0).Left(0).W(el.Dp(panelWidth)).
			Translate(panelWidth*(progress-1), 0).Bg(ui.subtle).Shadow(theme.ElevationLg).
			RoundedCorners(0, 24, 24, 0).Child(
			el.Div().Absolute().Top(safe.Top).Bottom(safe.Bottom).Left(safe.Left).Right(0).Child(
				a.renderOverlaySidebarContent(cx),
			),
		)
		layer.Child(dismiss, panel)
		root.Child(layer)
	}
	if !a.hasSheetOrPreview() {
		hitWidth := safe.Left + 18
		if a.overlayDrawerOpen {
			hitWidth = safe.Left + side
		}
		root.Child(el.Div().ID("sidebar-pan").Absolute().Top(safe.Top).Bottom(safe.Bottom).Left(0).
			W(el.Dp(hitWidth)).Decorate(a.sidebarPan(side + safe.Left)))
	}
}

func (a *client) renderOverlaySidebarContent(cx *el.Context) el.Element {
	if a.inTeamMode() {
		panel := el.Div().ID("team-sidebar-page").WFull().HFull()
		a.renderTeamSidebar(cx, panel)
		return panel
	}
	panel := el.Div().ID("inbox-page").WFull().HFull()
	a.renderInbox(cx, panel)
	return panel
}

func (a *client) renderTabletEmptyWorkspace(cx *el.Context, root *el.DivEl) {
	root.Child(tabletDetailHeader(
		a.sidebarToggleButton(cx),
		el.Text("工作区").Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow().W(el.Dp(0)),
		nil,
	))

	// Distinguish connecting / offline reconnect errors from a genuinely empty
	// shared-project list so disconnected iPads don't misdiagnose network drops.
	if (a.syncing || a.busy) && a.problem == "" && a.pollFailures == 0 {
		hostName := a.device.Name
		if hostName == "" {
			hostName = "电脑端"
		}
		root.Child(el.Div().Grow().Center().Px(32).Gap(12).Child(
			spinningIconButton(cx, "loader-circle", "正在连接", true, nil),
			el.Text("正在连接 "+hostName+"…").Bold().TextSize(20).TextColor(ui.ink),
			el.Text("正在同步共享项目与最近会话，请稍候。").
				TextSize(subSize).TextColor(ui.muted).TextAlign(el.Center).LineHeight(1.5).MaxW(el.Dp(420)),
		))
		return
	}

	if a.problem != "" || a.pollFailures > 0 {
		headline := "暂时无法连接到电脑"
		detailText := a.problem
		if detailText == "" {
			detailText = reconnectNotice
		}
		if detailText == accessDeniedNotice {
			headline = "电脑已拒绝连接授权"
		}
		root.Child(el.Div().Grow().Center().Px(32).Gap(12).Child(
			el.Div().W(el.Dp(52)).H(el.Dp(52)).Rounded(16).Bg(ui.dangerSoft).Border(1, ui.dangerBorder).Center().Child(
				assets.Lucide(cx, "triangle-alert", 24, ui.danger),
			),
			el.Text(headline).Bold().TextSize(20).TextColor(ui.ink),
			el.Text(detailText).
				TextSize(subSize).TextColor(ui.muted).TextAlign(el.Center).LineHeight(1.5).MaxW(el.Dp(420)),
			row().Pt(4).Gap(10).Child(
				softButton(cx, "refresh-cw", "立即重连", a.refresh),
				secondaryButton("管理电脑连接", func() {
					if !a.busy {
						a.navigate(pairing)
					}
				}),
			),
		))
		return
	}

	root.Child(el.Div().Grow().Center().Px(32).Gap(12).Child(
		brandBadge(cx, 52),
		el.Text("还没有共享项目").Bold().TextSize(20).TextColor(ui.ink),
		el.Text("请先在电脑端 OneCatch 的「设置 → 手机连接」中共享至少一个项目，然后刷新列表。").
			TextSize(subSize).TextColor(ui.muted).TextAlign(el.Center).LineHeight(1.5).MaxW(el.Dp(420)),
		el.Div().Pt(4).Child(softButton(cx, "refresh-cw", "刷新项目列表", a.refresh)),
	))
}

type replyDraft struct {
	text   string
	images []pendingImage
}

func (a *client) selectSession(r mobile.RunView) {
	a.overlayDrawerOpen = false
	if a.page == conversation {
		if (a.busy && !a.opening) || conversationKey(a.run) == conversationKey(r) {
			return
		}
		a.navigate(inbox)
	}
	a.open(r)
}

func (a *client) saveReplyDraft() {
	key := conversationKey(a.run)
	if key == "" || (a.draft == "" && len(a.pendingImages) == 0) {
		return
	}
	if a.replyDrafts == nil {
		a.replyDrafts = make(map[string]replyDraft)
	}
	a.replyDrafts[key] = replyDraft{a.draft, a.pendingImages}
}

func (a *client) restoreReplyDraft(run mobile.RunView) {
	key := conversationKey(run)
	if saved, ok := a.replyDrafts[key]; ok {
		a.draft, a.pendingImages = saved.text, saved.images
		delete(a.replyDrafts, key)
	}
}

func sheetMargin(cx *el.Context) float32 {
	width, _ := cx.ViewportSize()
	return max(0, (width-560)/2)
}
