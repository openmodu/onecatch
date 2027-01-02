package mobile

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/service/mobile"
)

const (
	tabletHeaderHeight float32 = 64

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

// Keep the tablet drawer readable in Split View and near a third of a wide screen.
func sidebarWidth(width float32) float32 {
	if width < 680 {
		return 0
	}
	return min(360, max(310, width*0.4))
}

func (a *client) usesWorkspaceShell(width float32) bool {
	return sidebarWidth(width) > 0 && !(a.page == pairing && a.device.ID == "")
}

func (a *client) openSidebar(cx *el.Context) {
	cx.Focus("")
	a.overlayDrawerOpen = true
}

func (a *client) detailPaneWidth(cx *el.Context) float32 {
	return a.usableWidth(cx)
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
	return toolbarIconButton(cx, "panel-left-open", "展开会话列表", false, func() { a.openSidebar(cx) })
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
	if !wide || (a.drawer.width != 0 && a.drawer.width != width) {
		a.overlayDrawerOpen = false
		a.drawer = sidebarMotion{}
	}
	a.drawer.width = width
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

	// The sidebar stays still behind a full-width page. Translate the whole
	// page, including the header and reply dock, without reflowing its contents.
	progress := a.sidebarProgress(cx)
	visible := progress > 0 || a.overlayDrawerOpen
	blocked := a.hasSheetOrPreview()
	panelWidth := safe.Left + side
	if visible {
		root.Bg(ui.subtle)
		panel := el.Div().Absolute().Top(0).Bottom(0).Left(0).W(el.Dp(panelWidth)).Bg(ui.subtle).
			Inert(blocked || !a.overlayDrawerOpen || a.drawer.dragging).
			Child(el.Div().Absolute().Top(safe.Top).Bottom(safe.Bottom).Left(safe.Left).Right(0).Child(a.renderOverlaySidebarContent(cx)))
		root.Child(panel)
	}
	radius := 28 * progress
	stage := el.Div().ID("tablet-stage").Absolute().Top(0).Bottom(0).Left(0).Right(0).
		Translate(panelWidth*progress, 0).Bg(ui.canvas).RoundedCorners(radius, 0, 0, radius).Inert(blocked)
	detail := el.Div().Absolute().Left(safe.Left).Right(safe.Right).Top(safe.Top).Bottom(safe.Bottom).Inert(visible)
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
	body := el.Div().Absolute().Top(0).Bottom(0).Left(0).Right(0).Child(detail)
	stage.Child(body)
	if visible {
		// Center the shadow on the page so it turns with both corners.
		stage.Shadow(theme.Elevation{Blur: 18})
		if radius > 0 {
			body.Decorate(clipSidebarPage(radius))
		}
		scrim := ui.canvas
		scrim.A = uint8(140 * progress)
		stage.Child(el.Div().Absolute().Top(0).Bottom(0).Left(0).Right(0).RoundedCorners(radius, 0, 0, radius).Bg(scrim).
			Name("关闭会话列表").OnClick(func() { a.overlayDrawerOpen = false }))
	}
	root.Child(stage)
	if !blocked {
		hitWidth := safe.Left + 18
		if visible {
			hitWidth = width + safe.Left + safe.Right
		}
		root.Child(el.Div().ID("sidebar-pan").Absolute().Top(safe.Top).Bottom(safe.Bottom).Left(0).
			W(el.Dp(hitWidth)).Decorate(a.sidebarPan(panelWidth)))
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
