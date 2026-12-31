package keeldesktop

import (
	"encoding/json"
	"image"
	"image/color"
	"runtime"
	"strings"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/system"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/markdown"
	"github.com/dyike/keel/ui/theme"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	domaintasks "github.com/openmodu/onecatch/internal/domain/tasks"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

var (
	sidebarColor    = theme.RGB(0xf3f3f0)
	seamColor       = theme.RGB(0xe2e2dd)
	cardBorderColor = theme.RGB(0xdfdfd9)
)

func accessWarningColor() color.NRGBA {
	if theme.Text.R > 128 {
		return theme.RGB(0xf87171)
	}
	return theme.RGB(0xc53030)
}

func accentPalette(dark bool, accent string) (primary, hover, info, onColor color.NRGBA) {
	if dark {
		onColor = theme.RGB(0xf4f7f7)
		switch accent {
		case "ocean":
			return theme.RGB(0x3b82a6), theme.RGB(0x4b94b8), theme.RGB(0x7cc0e2), onColor
		case "violet":
			return theme.RGB(0x7c68b8), theme.RGB(0x8e7bc8), theme.RGB(0xb3a1e6), onColor
		case "amber":
			return theme.RGB(0xb88635), theme.RGB(0xc99746), theme.RGB(0xe2b970), onColor
		default: // forest: calm desaturated slate-teal, never neon
			return theme.RGB(0x367d79), theme.RGB(0x448f8b), theme.RGB(0x7bc2be), onColor
		}
	}
	onColor = theme.RGB(0xffffff)
	switch accent {
	case "ocean":
		return theme.RGB(0x0f5f8a), theme.RGB(0x0c4e72), theme.RGB(0x0f5f8a), onColor
	case "violet":
		return theme.RGB(0x5b3ca6), theme.RGB(0x4b308c), theme.RGB(0x5b3ca6), onColor
	case "amber":
		return theme.RGB(0x8c4d0f), theme.RGB(0x733e0b), theme.RGB(0x8c4d0f), onColor
	default: // forest
		return theme.RGB(0x1f6362), theme.RGB(0x18504f), theme.RGB(0x1f6362), onColor
	}
}

// cardRing draws a crisp 1dp border around a rounded surface and clips its
// inner children cleanly to the inner radius so headers/footers never bleed.
func cardRing(stroke color.NRGBA, radius float32, inner *el.DivEl) *el.DivEl {
	innerRadius := max(float32(0), radius-1)
	clipped := inner.WFull().Rounded(innerRadius).Decorate(func(gtx core.C, draw func()) {
		r := gtx.Dp(unit.Dp(innerRadius))
		defer clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Max}, r).Push(gtx.Ops).Pop()
		draw()
	})
	return el.Div().WFull().P(1).Rounded(radius).Bg(stroke).Child(clipped)
}

func applyPalette(dark bool) { applyAppPalette(dark, "forest") }

func applyAppPalette(dark bool, accent string) {
	p := theme.Light()
	markdown.SelectionBg = theme.RGB(0xb4d5fe)
	if dark {
		p = theme.Dark()
		markdown.SelectionBg = theme.RGB(0x254b62)
		p.Bg = theme.RGB(0x15171a)
		sidebarColor = theme.RGB(0x1b1e23)
		p.Surface = theme.RGB(0x21252c)
		p.Subtle = theme.RGB(0x282d36)
		p.SubtleHover = theme.RGB(0x323844)
		seamColor = theme.RGB(0x2e3440)
		cardBorderColor = theme.RGB(0x343b48)
		p.Text = theme.RGB(0xedeff4)
		p.Muted = theme.RGB(0x9ca4b4)
		p.Success = theme.RGB(0x4ade80)
		p.Warning = theme.RGB(0xfbbf24)
		p.Danger = theme.RGB(0xc53030)
		p.DangerHover = theme.RGB(0xdc2626)
		p.DangerText = theme.RGB(0xf87171)
	} else {
		p.Bg = theme.RGB(0xfcfcfb)
		sidebarColor = theme.RGB(0xf3f3f0)
		p.Surface = theme.RGB(0xffffff)
		p.Subtle = theme.RGB(0xf0f0ec)
		p.SubtleHover = theme.RGB(0xe7e7e2)
		seamColor = theme.RGB(0xe2e2dd)
		cardBorderColor = theme.RGB(0xdfdfd9)
		p.Text = theme.RGB(0x18181b)
		p.Muted = theme.RGB(0x6e6d69)
		p.Success = theme.RGB(0x15803d)
		p.Warning = theme.RGB(0xb45309)
		p.Danger = theme.RGB(0xc53030)
		p.DangerHover = theme.RGB(0xa82424)
		p.DangerText = theme.RGB(0xb91c1c)
	}
	p.Primary, p.PrimaryHover, p.Info, p.OnColor = accentPalette(dark, accent)
	p.PrimaryText = p.Info
	p.Frameless = true
	p.Highlight = p.SubtleHover
	p.CodeBg = p.Subtle
	// Keep Keel controls frameless; cards and inputs draw explicit 1dp hairlines
	// via cardRing so borders stay crisp without boxing Ghost buttons.
	p.Border = color.NRGBA{}
	// Gio composites its scrim in linear light; this matches the source's
	// half-black CSS overlay after conversion to display pixels.
	p.Scrim = color.NRGBA{A: 0xc8}
	theme.Apply(p)
	theme.Material.Face = platformUIFace(runtime.GOOS)
}

func button(label string, action func(), variant kit.ButtonVariant) *kit.ButtonView {
	return kit.Button(uiText(label), action).Variant(variant).Appearance(func(p kit.ButtonAppearance) kit.ButtonAppearance {
		p.Focus = color.NRGBA{}
		return p
	})
}

// Picker entries share a leading icon column and fill the clickable row.
// Ordinary action buttons keep Keel's centered label layout.
func listOption(cx *el.Context, id, label string, mark el.Element, callback func(), selected, disabled bool) el.Element {
	v := button(label, callback, kit.ButtonGhost).ID(id).Name(label).Selected(selected).Compact(true).Size(32).
		Content(el.ViewFunc(func(cx *el.Context) el.Element {
			icon := el.Div().ID(id + "/icon").Role("image").Name(label + "图标").Size(el.Dp(16)).NoShrink().Center().Child(mark)
			fg := theme.Text
			if disabled {
				fg = theme.Muted
				icon.Opacity(.35)
			}
			return el.Div().WFull().Row().Items(el.Center).Gap(8).Child(icon, el.Text(label).TextSize(13).Weight(font.Normal).TextColor(fg).MaxLines(1).Grow().W(el.Dp(0)))
		}))
	v.SetDisabled(disabled)
	return v.Render(cx).(*el.DivEl).WFull().Px(8).Justify(el.Start).FocusStyle(neutralFocus)
}

// Keel's default keyboard focus adds a stroke even when the base border is
// transparent. Match the original frameless controls with a visible fill.
func neutralFocus(s *el.Style)      { s.BorderColor(color.NRGBA{}).Bg(theme.Highlight) }
func neutralInputFocus(s *el.Style) { s.BorderColor(color.NRGBA{}).Bg(theme.SubtleHover) }

func iconButton(label string, action func(), variant kit.ButtonVariant, name kit.IconName) *kit.ButtonView {
	return button(label, action, variant).Icon(name).Content(el.ViewFunc(func(cx *el.Context) el.Element {
		fg := theme.Text
		if variant == kit.ButtonPrimary {
			fg = theme.OnColor
		}
		row := el.Div().Row().Items(el.Center).Gap(6).Child(uiassets.Outline(cx, name, 16, fg))
		if label != "" {
			row.Child(el.Text(label).TextSize(12).MaxLines(1))
		}
		return row
	}))
}

func action(cx *el.Context, id, label string, icon kit.IconName, callback func()) el.Element {
	return iconButton(label, callback, kit.ButtonGhost, icon).ID(id).Name(label).Size(28).Compact(true).Render(cx)
}

func dragArea(cx *el.Context, d *el.DivEl) *el.DivEl {
	if runtime.GOOS != "darwin" && !usesDesktopHeader(runtime.GOOS) {
		return d
	}
	if usesDesktopHeader(runtime.GOOS) {
		return windowMoveArea(d)
	}
	return macTitleArea(cx, d, true)
}

func macTitleArea(cx *el.Context, d *el.DivEl, move bool) *el.DivEl {
	return d.Decorate(func(gtx core.C, draw func()) {
		if w := core.CurrentWindow(); w != nil {
			origin, visible := cx.PaintGeometry()
			rect := image.Rectangle{Min: origin, Max: origin.Add(gtx.Constraints.Max)}.Intersect(visible)
			scale := gtx.Metric.PxPerDp
			if scale <= 0 {
				scale = 1
			}
			w.TitleBarArea(float32(rect.Min.X)/scale, float32(rect.Min.Y)/scale, float32(rect.Dx())/scale, float32(rect.Dy())/scale)
			if move {
				area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
				system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
				area.Pop()
			}
		}
		draw()
	})
}

func (a *app) Render(cx *el.Context) el.Element {
	root := el.Div().Row().WFull().HFull().Bg(theme.Bg).TextSize(14)
	peekTrigger := a.sidebarPeek(cx)
	if a.settingsPanel != nil {
		root.Child(el.Div().ID("settings-modal").Absolute().Size(el.Dp(0)))
		a.settingsOverlay(cx)
	}
	if a.ui.SearchPalette != nil {
		root.Child(a.renderSearchPalette(cx))
	}
	root.Child(a.team.media.Render(cx), a.conversationImagePreview(cx), a.projectDialog.Render(cx), a.ui.Customize.Render(cx), a.confirmation.Render(cx), a.ui.TaskDialog.Render(cx))
	if a.page == "skills" {
		if a.skills.Create == nil {
			a.initSkillWorkspace()
		}
		root.Child(a.skills.Create.Render(cx), a.skills.Confirm.Render(cx))
	}
	if !a.sidebarCollapsed(cx) {
		root.Child(a.sidebar(cx), a.sidebarSeam(cx))
	}
	if a.teamHome() || !((a.workbench.Visible && a.workbench.Maximized || a.terminal.Open && a.terminal.Maximized) && a.page == "" || a.page == "skills" && a.skills.Visible && a.skills.Maximized) {
		center := el.Div().Grow().W(el.Dp(0)).HFull().Decorate(func(gtx core.C, draw func()) {
			defer clip.Rect(image.Rectangle{Max: gtx.Constraints.Max}).Push(gtx.Ops).Pop()
			draw()
		})
		if !usesDesktopHeader(runtime.GOOS) {
			center.Child(a.header(cx))
		}
		if a.teamHome() || a.page != "" && a.page != "skills" || !a.terminal.Open || !a.terminal.Maximized {
			center.Child(a.content(cx))
		}
		if !a.teamHome() && a.page == "skills" && a.terminal.Open {
			center.Child(a.terminalDock(cx))
		}
		root.Child(center)
	}
	if !a.teamHome() && a.page == "" {
		if a.terminal.Open {
			root.Child(a.inspectorSeam(cx), a.sidePanelCard(cx, a.terminalDock(cx)))
		} else if a.workbench.Visible {
			root.Child(a.inspectorSeam(cx), a.sidePanelCard(cx, a.inspector(cx)))
		}
	}
	root.Child(peekTrigger)
	if usesDesktopHeader(runtime.GOOS) {
		return el.Div().WFull().HFull().Bg(theme.Bg).Child(a.header(cx), root.Grow().H(el.Dp(0)))
	}
	return root
}

func (a *app) header(cx *el.Context) el.Element {
	return a.headerForPlatform(cx, runtime.GOOS)
}

func (a *app) headerForPlatform(cx *el.Context, platform string) el.Element {
	title := "新建任务"
	if a.page != "" {
		for _, item := range sidebarItems {
			if item.ID == a.page {
				title = item.Label
			}
		}
	} else if a.task != nil {
		title = a.task.Title
	}
	if a.page == "skills" {
		title = "Skills 管理"
	}
	var leadingIcon el.Element = uiassets.Lucide(cx, "folder", 16, theme.Muted)
	switch a.page {
	case "skills":
		leadingIcon = uiassets.Lucide(cx, "sparkles", 16, theme.Primary)
	case "usage":
		leadingIcon = uiassets.Lucide(cx, "chart-no-axes-column", 16, theme.Info)
	}
	if a.teamHome() {
		title = a.teamHeaderTitle()
		leadingIcon = nil
	}
	left := el.Div().Row().Items(el.Center).Gap(8).Grow().HFull().Child(leadingIcon)
	if !a.teamHome() && a.page == "" {
		if ws := a.workspaceForID(a.workspaceID); ws.Name != "" {
			left.Child(
				el.Text(ws.Name).TextSize(13).TextColor(theme.Muted).MaxLines(1),
				el.Text("/").TextSize(12).TextColor(seamColor).MaxLines(1),
			)
		}
	}
	teamCaption := a.teamHome() && platform == "darwin"
	// AppKit starts a window move on mouse down, even on a simple click.
	// Keep double-click zoom over the title, but only drag from empty space.
	if teamCaption {
		left = macTitleArea(cx, left, false)
	} else if usesDesktopHeader(platform) {
		left = windowMoveArea(left)
	} else {
		left = dragArea(cx, left)
	}
	if a.teamHome() {
		left.W(el.Dp(0)).Child(a.teamHeader(cx, title))
		if teamCaption {
			left.Gap(0).Child(windowMoveArea(el.Div().Grow().HFull()))
		}
	} else {
		left.Child(el.Text(title).MaxLines(1).Medium().TextSize(13))
	}
	if !a.teamHome() && a.task != nil && a.page == "" {
		status := string(a.task.Status)
		if a.detail != nil && a.detail.Run.Status != "" {
			status = string(a.detail.Run.Status)
		}
		if status != "" {
			bg, fg := theme.Subtle, theme.Muted
			switch status {
			case "running":
				bg, fg = teamTintedBg(theme.Success, 26), theme.Success
			case "paused", "queued":
				bg, fg = teamTintedBg(theme.Warning, 26), theme.Warning
			case "failed":
				bg, fg = teamTintedBg(accessWarningColor(), 26), accessWarningColor()
			}
			left.Child(el.Div().NoShrink().Row().Items(el.Center).Gap(5).Px(7).Py(2).Rounded(10).Bg(bg).Child(
				el.Div().NoShrink().Size(el.Dp(6)).Rounded(3).Bg(fg),
				el.Text(runStatus(status)).TextSize(11).Medium().TextColor(fg).MaxLines(1),
			))
		}
	}
	if !a.teamHome() {
		left.Child(el.Div().Grow().W(el.Dp(0)))
	}
	bar := el.Div().Row().Items(el.Center).H(el.Dp(mainTitleBarHeight)).Px(18).Gap(4)
	if !usesDesktopHeader(platform) && a.sidebarCollapsed(cx) {
		if platform == "darwin" {
			bar.Pl(macSidebarToggleLeft)
		}
		bar.Child(a.sidebarSearch(cx, platform, false))
		bar.Child(iconAction(cx, "show-sidebar", "展开侧栏", "panel-left", a.toggleSidebar, false))
	}
	if usesDesktopHeader(platform) {
		bar.Px(0).Gap(0).NoShrink()
		leading := el.Div().ID("windows-sidebar-header").Row().Items(el.Center).HFull().Px(18).Gap(4).NoShrink()
		id, label := "hide-sidebar", "收起侧栏"
		collapsed := a.sidebarCollapsed(cx)
		if collapsed {
			id, label = "show-sidebar", "展开侧栏"
			leading.Pr(0)
		} else {
			leading.W(el.Dp(a.sidebarWidth(cx))).Bg(sidebarColor)
		}
		leading.Child(a.windowsApplicationMenu(cx))
		leading.Child(a.sidebarSearch(cx, platform, false))
		if !collapsed {
			leading.Child(windowMoveArea(el.Div().Grow().HFull()))
		}
		leading.Child(iconAction(cx, id, label, "panel-left", a.toggleSidebar, false))
		bar.Child(leading)
		if !collapsed {
			bar.Child(el.Div().ID("windows-sidebar-header-seam").W(el.Dp(1)).HFull().Bg(seamColor).NoShrink())
		}
		left.Pl(18)
	}
	if a.teamHome() && a.sidebarCollapsed(cx) && !usesDesktopHeader(platform) {
		bar.Child(el.Div().NoShrink().W(el.Dp(6)))
	}
	if a.teamHome() && (a.team.detail != nil || a.team.view == "job") {
		bar.Child(iconAction(cx, "team-conversation-back", "返回上一页", "chevron-left", a.backFromTeamJob, false))
	}
	bar.Child(left)
	if teamCaption {
		// Reserve a handle even when a long title consumes the flexible space.
		bar.Child(windowMoveArea(el.Div().W(el.Dp(24)).NoShrink().HFull()))
	}
	if a.teamHome() {
		bar.Child(a.teamToolbar(cx))
	}
	headerPill := func(id, name, iconName, text string, badge int, active bool, cb func()) el.Element {
		fg, bg := theme.Muted, color.NRGBA{}
		if active {
			fg, bg = theme.Text, theme.Subtle
		}
		row := el.Div().Row().Items(el.Center).Gap(5).Child(
			uiassets.Lucide(cx, iconName, 14, fg),
			el.Text(text).TextSize(12).TextColor(fg).MaxLines(1),
		)
		if badge > 0 {
			row.Child(el.Div().Px(5).Py(1).Rounded(7).Bg(theme.Subtle).Child(
				el.Text(formatNumber(int64(badge))).TextSize(10.5).Medium().TextColor(theme.Info).MaxLines(1),
			))
		}
		return el.Div().ID(id).Role("button").Name(name).Selected(active).Focusable(true).CursorPointer().
			H(el.Dp(28)).Px(8).Rounded(7).Bg(bg).Center().OnClick(cb).
			Hover(func(s *el.Style) { s.Bg(theme.SubtleHover) }).FocusStyle(neutralFocus).Child(row)
	}
	actions := el.Div().Row().Items(el.Center).Gap(6).NoShrink()
	hasActions := false
	if !a.teamHome() && (a.page == "" || a.page == "skills") {
		actions.Child(headerPill("toggle-terminal", "Terminal", "terminal", "终端", 0, a.terminal.Open, a.toggleTerminal))
		hasActions = true
	}
	if !a.teamHome() && a.page == "" {
		changedCount := 0
		if a.captionGit != nil {
			changedCount = len(a.captionGit.Files)
		}
		actions.Child(
			headerPill("show-changes", "Changes", "square-diff", "改动", changedCount, a.workbench.Visible && a.workbench.Tab == "review", func() { a.toggleInspector("review") }),
			headerPill("show-files", "Files", "folder", "文件", 0, a.workbench.Visible && a.workbench.Tab == "files", func() { a.toggleInspector("files") }),
			a.headerMore(cx),
		)
		hasActions = true
	}
	if hasActions {
		if usesDesktopHeader(platform) {
			actions.Pr(8)
		}
		bar.Child(actions)
	}
	if usesDesktopHeader(platform) {
		bar.H(el.Dp(44)).Pr(0).Child(desktopWindowButtons(cx))
		return bar
	}
	if !a.teamHome() && a.page == "" && a.task != nil {
		return el.Div().NoShrink().WFull().Child(bar, el.Div().H(el.Dp(1)).WFull().Bg(seamColor))
	}
	return bar
}

const (
	conversationMaxWidth  = 860
	conversationGutter    = 24
	conversationScrollbar = 14
)

func (a *app) content(cx *el.Context) el.Element {
	if a.teamHome() {
		return a.teamPage(cx)
	}
	switch a.page {
	case "skills":
		return a.skillsPage(cx)
	case "usage":
		return a.usagePage(cx)
	}
	if a.task == nil {
		if len(a.workspaces) == 0 {
			onboarding := cardRing(cardBorderColor, 16, el.Div().Bg(theme.Surface).P(28).Items(el.Center).Gap(14).Child(
				el.Div().Size(el.Dp(44)).Rounded(12).Bg(mixColor(theme.Primary, theme.Surface, 0.12)).Center().Child(uiassets.Lucide(cx, "folder", 22, theme.Primary)),
				el.Div().Items(el.Center).Gap(6).Child(
					el.Text(uiText("先添加一个本地或远端项目")).TextSize(18).Bold(),
					el.Text(uiText("OneCatch 会在原目录运行 Agent，不会复制或上传你的代码仓库。")).TextSize(13).TextColor(theme.Muted),
				),
				el.Div().Row().Items(el.Center).Gap(10).Pt(4).Child(
					button("添加第一个项目", a.newProject, kit.ButtonPrimary).ID("empty-add-project").Size(34).Render(cx),
					button("配置 Agent Harness", func() { a.openSettingsSection("harness") }, kit.ButtonSecondary).ID("empty-open-harness").Size(34).Render(cx),
				),
			))
			return el.Div().Grow().Center().Px(24).Pb(46).Child(el.Div().WFull().MaxW(el.Dp(560)).Gap(16).Child(onboarding, a.errorBanner(cx)))
		}
		return el.Div().Grow().Center().Px(conversationGutter).Pb(46).Child(el.Div().WFull().MaxW(el.Dp(conversationMaxWidth)).Gap(20).Child(
			el.Div().WFull().Items(el.Center).Gap(8).Child(el.Text(uiText("你想推进什么？")).TextSize(28).Bold(), el.Text(uiText("描述目标和约束，任务标题会由 AI 自动生成。")).TextSize(13).TextColor(theme.Muted)),
			a.composer(cx), a.errorBanner(cx),
		))
	}
	column := el.Div().Grow().H(el.Dp(0))
	// Only when nothing is on screen yet: above a shown conversation the
	// notice pushed every message down while a run reloaded.
	if a.loading && len(a.entries) == 0 {
		column.Child(el.Div().Px(32).Py(8).Child(el.Text("正在读取对话…").TextColor(theme.Muted).TextSize(12)))
	}

	// Keep the conversation scroller full-height down to the bottom edge so the
	// scrollbar track is never clipped or shifted when the composer grows.
	// Count the exposed scrollbar track as part of the right gutter so the column stays centered.
	composerDock := el.Div().ID("composer-dock").Absolute().Left(0).Right(conversationScrollbar).Bottom(0).
		Bg(theme.Bg).Center().Pl(conversationGutter).Pr(conversationGutter - conversationScrollbar).Pt(10).Pb(14).
		Decorate(func(gtx core.C, draw func()) {
			if gtx.Enabled() {
				scale := gtx.Metric.PxPerDp
				if scale <= 0 {
					scale = 1
				}
				if h := float32(gtx.Constraints.Max.Y) / scale; h > 0 {
					a.composerHeight = h
				}
			}
			draw()
		}).
		Child(el.Div().WFull().MaxW(el.Dp(conversationMaxWidth)).Gap(10).Child(a.errorBanner(cx), a.composerContext(cx), a.liveStepsDock(cx), a.composer(cx)))
	column.Child(a.conversationScroll(cx), composerDock)
	return column
}

func (a *app) composer(cx *el.Context) el.Element {
	if a.promptDocument.Content().Text() != a.prompt {
		_ = a.promptDocument.SetText(a.prompt)
	}
	if a.composerFocusPending && !a.attachments.FocusPrompt {
		// Focus is applied after paint, including the editor's first frame.
		// Consume once so later redraws preserve other fields and IME input.
		cx.Focus("prompt")
		a.composerFocusPending = false
	}
	if a.attachments.FocusPrompt {
		// Wait only for editor creation. Repeated queued selections overwrite
		// IME edits later in the same frame and cancel native composition.
		if _, ok := cx.InputSelection("prompt"); ok {
			if !cx.FocusWithin("prompt") {
				end := len(a.promptDocument.Content().Text())
				_ = a.promptDocument.Select(el.InputRange{Start: end, End: end})
				cx.Focus("prompt")
			}
			a.attachments.FocusPrompt = false
			a.composerFocusPending = false
		}
	}
	a.composerSkills(cx)
	a.composerMentions(cx)
	hint := "输入消息…"
	if a.task == nil && !a.remoteConversation() {
		hint = "输入消息，或用 @ 选择工作流…"
	} else if _, ok := a.mentionWorkflow(); ok {
		hint = "输入消息，或用 @ 指定接收消息的步骤…"
	}
	rows := 2
	if a.task == nil {
		rows = 3
	}
	input := messageInput(cx, "prompt", "任务指令", hint, rows, 10, a.send, func(e el.KeyEvent) bool {
		return a.composerSkillKey(cx, e) || a.composerMentionKey(cx, e)
	}).PasteReader(a.readClipboard).OnPaste(a.pasteTaskAttachments).OnPasteError(a.fail).Document(&a.promptDocument).OnChange(func(text string) { a.prompt = text }).Scrollbars(el.ScrollbarAlways).WFull()
	if a.skillPicker.open || a.mentionPicker.open {
		input.CaptureKeys(string(key.NameReturn), string(key.NameEnter), string(key.NameTab), string(key.NameEscape), string(key.NameUpArrow), string(key.NameDownArrow))
	}
	if a.detail != nil && a.detail.Run.Status != domainworkflows.RunRunning && a.detail.Run.Status != domainworkflows.RunPaused && a.detail.Run.Status != domainworkflows.RunCompleted {
		input.ReadOnly(true).Placeholder("此执行已结束")
	}
	if a.task != nil && a.runID == "" {
		input.ReadOnly(true).Placeholder("点击开始执行，运行上面的任务。").AutoGrow(1, 1)
		if a.task.Status == domaintasks.StatusQueued {
			input.Placeholder("排队等待执行…")
		}
	}
	controls := el.Div().Row().Items(el.Center).Gap(8).NoShrink()
	if a.task == nil && !a.remoteConversation() {
		controls.Child(a.ui.Add.Render(cx))
	}
	if a.task != nil && a.runID != "" && !a.remoteConversation() {
		attachment := iconAction(cx, "attach-files", "添加附件", "paperclip", a.chooseAttachments, false)
		controls.Child(attachment)
	}
	width := a.conversationColumnWidth(cx)
	if a.task == nil || width >= 480 {
		controls.Child(a.executorPicker(cx))
	}
	if a.task != nil {
		a.syncConversationSandbox()
	}
	controls.Child(el.Div().W(el.Dp(148)).Child(a.sandbox.Render(cx)))
	if gauge := a.contextGauge(cx); gauge != nil && width >= 660 {
		controls.Child(gauge)
	}
	leftControls := controls
	controls = el.Div().Row().Items(el.Center).Gap(8)
	left := el.Div().Grow().W(el.Dp(0))
	if a.task == nil || width < 620 {
		// Keep the session permission reachable in narrow windows.
		left.ScrollX().Scrollbars(el.ScrollbarHidden)
	}
	controls.Child(left.Child(leftControls))
	if !a.remoteConversation() && a.workflow.Value() == "single_agent" {
		controls.Child(a.runtimeProfilePicker(cx))
	}
	sendLabel := "发送"
	if a.detail != nil {
		if a.detail.Run.Status == domainworkflows.RunPaused {
			sendLabel = "恢复运行"
		} else if a.detail.Run.Status == domainworkflows.RunRunning {
			sendLabel = "加入后续消息"
		}
	}
	if a.task != nil && a.runID == "" {
		sendLabel = "开始执行"
	}
	if a.library.Queue && a.task == nil {
		sendLabel = "加入队列"
	}
	canResumeEmpty := a.canResumeEmpty()
	sendDisabled := a.instructionBusy() || a.loading || a.task != nil && a.task.Status == domaintasks.StatusQueued && a.runID == "" || (a.task == nil || a.runID != "") && !canResumeEmpty && strings.TrimSpace(a.prompt) == "" && len(a.attachments.Items) == 0 || a.attachments.Loading || a.attachments.Picking
	if a.task == nil && !a.conversationWorkerReady() {
		sendDisabled = true
	}
	sendControl := sendButton(cx, "send", sendLabel, a.send, a.busy, sendDisabled)
	if a.detail != nil && a.detail.Active && strings.TrimSpace(a.prompt) == "" && len(a.attachments.Items) == 0 {
		stopBg := teamTintedBg(accessWarningColor(), 28)
		stopFg := accessWarningColor()
		stop := button("停止", a.stop, kit.ButtonGhost).ID("stop").Name("停止当前轮次").Size(30).Compact(true).Loading(a.busy).
			Content(el.ViewFunc(func(cx *el.Context) el.Element {
				return el.Div().Row().Items(el.Center).Gap(5).Child(
					el.Div().Size(el.Dp(8)).Rounded(2).Bg(stopFg),
					el.Text("停止").TextSize(12).Medium().TextColor(stopFg),
				)
			}))
		stop.SetDisabled(a.instructionBusy() || a.loading)
		controls.Child(stop.Render(cx).(*el.DivEl).Bg(stopBg).Rounded(8).Px(10).NoShrink())
	} else if a.detail == nil || a.detail.Run.Status == domainworkflows.RunRunning || a.detail.Run.Status == domainworkflows.RunPaused || a.detail.Run.Status == domainworkflows.RunCompleted {
		controls.Child(sendControl)
	}
	box := messageBox("composer-input")
	if loop := a.composerLoopControl(cx); loop != nil {
		box.Child(loop)
	}
	if len(a.attachments.Items) > 0 || a.attachments.Loading {
		box.Child(a.attachmentStrip(cx))
	}
	// Keep the editor identity stable as loop and attachment rows change.
	box.Child(messageEditor(cx, input).ID("composer-editor").WFull(), controls)
	if a.task == nil && !a.conversationWorkerReady() {
		box.Child(el.Text(uiText("所选 Worker 不可用，或不支持当前 Agent。请选择可用的执行位置。")).TextSize(12).TextColor(theme.Danger))
	}
	cardInner := el.Div().WFull().Bg(theme.Surface).Child(
		box,
		el.Div().H(el.Dp(1)).WFull().Bg(seamColor),
		el.Div().WFull().Bg(theme.Subtle).Px(12).Py(6).Child(a.workspaceCaption(cx)),
	)
	framed := cardRing(cardBorderColor, 16, cardInner).Shadow(theme.ElevationSm)
	return el.Div().WFull().Child(a.pendingInstructionList(cx), framed)
}

func (a *app) errorBanner(cx *el.Context) el.Element {
	if a.errorText == "" {
		return el.Div().Hidden(true)
	}
	errColor := accessWarningColor()
	errText := a.errorText
	copyBtn := kit.CopyButton(func() string { return errText }).Content(el.ViewFunc(func(cx *el.Context) el.Element {
		return el.Div().Row().Items(el.Center).Gap(4).Px(6).Py(2).Rounded(6).Bg(theme.Surface).Child(
			uiassets.Lucide(cx, "copy", 12, theme.Muted),
			el.Text("复制详情").TextSize(11).TextColor(theme.Text),
		)
	}))
	errBg := mixColor(errColor, theme.Surface, 0.08)
	inner := el.Div().WFull().Bg(errBg).Px(14).Py(10).Gap(6).Child(
		el.Div().Row().Items(el.Center).Gap(8).Child(
			kit.Icon(kit.IconWarning).Color(errColor).Size(15).Render(cx),
			el.Text("操作未完成").TextSize(12.5).Medium().TextColor(errColor).Grow(),
			copyBtn.Render(cx),
			action(cx, "dismiss-error", "", kit.IconClose, func() { a.errorText = "" }),
		),
		el.Text(errText).Mono().TextSize(11.5).TextColor(theme.Text).LineHeight(1.45),
	)
	return cardRing(mixColor(errColor, seamColor, 0.55), 11, inner)
}

func (a *app) conversationBottomInset() float32 {
	h := a.composerHeight
	if h <= 0 {
		h = 156
	}
	return h + 12
}

func (a *app) message(cx *el.Context, index int) el.Element {
	rows := a.displayedConversationRows()
	if index >= len(rows) {
		return el.Div()
	}
	e := rows[index]
	if a.conversation.renderedRows == nil {
		a.conversation.renderedRows = make(map[string]bool)
	}
	a.conversation.renderedRows[e.key] = true
	var row el.Element
	if len(e.columns) > 0 {
		row = a.parallelPages(cx, e)
	} else {
		row = a.messageEntry(cx, e, index)
	}
	if index == 0 && a.hasOmittedHistory() {
		row = el.Div().NoShrink().WFull().Child(a.historyLoaderBanner(cx), row)
	}
	// Keel's MessageScroller already pads each row by 20dp on both sides.
	const inset = conversationGutter - 20
	frame := el.Div().NoShrink().WFull().Px(inset)
	if index == len(rows)-1 && !a.teamSession() {
		frame.Pb(a.conversationBottomInset())
	}
	return frame.Child(row)
}

func (a *app) historyLoaderBanner(cx *el.Context) el.Element {
	var pill el.Element
	if a.historyLoading[a.runID] {
		pill = el.Div().Row().Items(el.Center).Gap(6).Px(14).Py(6).Rounded(999).Bg(theme.Subtle).Border(1, seamColor).
			Child(el.Text("正在加载更早的记录…").TextSize(12).TextColor(theme.Muted))
	} else {
		pill = el.Div().ID("load-earlier-history").Role("button").Name("加载更早的记录").Focusable(true).
			Row().Items(el.Center).Gap(6).Px(14).Py(6).Rounded(999).Bg(theme.Subtle).Border(1, seamColor).
			CursorPointer().Hover(func(s *el.Style) { s.Bg(theme.SubtleHover) }).FocusStyle(neutralFocus).
			OnClick(a.loadFullHistory).
			Child(uiassets.Lucide(cx, "arrow-up", 13, theme.Muted), el.Text("加载更早的记录").TextSize(12).TextColor(theme.Muted))
	}
	return el.Div().NoShrink().WFull().Pt(12).Pb(4).Row().Justify(el.Center).Child(pill)
}

func (a *app) messageEntry(cx *el.Context, e *entry, index int) el.Element {
	if len(e.stack) > 0 {
		column := el.Div().WFull().NoShrink().Gap(4)
		for _, child := range e.stack {
			column.Child(a.messageEntry(cx, child, -1))
		}
		return column
	}
	rows := a.displayedConversationRows()
	content := el.Div().WFull().NoShrink().MaxW(el.Dp(conversationMaxWidth)).Py(4)
	if index == 0 {
		content.Pt(19)
	}
	if index == len(rows)-1 && !a.teamSession() {
		content.Pb(20)
	}
	if e.stepLabel != "" {
		content.Child(a.workflowNodeHeading(cx, e, false))
	}
	if e.kind == kindTimelineHeader {
		return el.Div().NoShrink().Items(el.Center).Child(content)
	}
	if e.kind == kindTransition {
		content.Child(a.workflowTransitionCard(cx, e))
	} else if e.kind == agentrun.KindQueueStatus {
		content.Child(a.queueStatus(cx, e))
	} else if e.kind == agentrun.KindFileChange {
		content.Child(a.fileChangeCards(cx, e))
	} else if e.isProcessGroup() {
		if index > 0 && rows[index-1].user {
			content.Pt(26)
		}
		content.Child(a.processGroup(cx, e))
	} else if e.user {
		if index > 0 && !rows[index-1].user {
			content.Pt(27)
		}
		width := min(float32(conversationMaxWidth), a.conversationColumnWidth(cx)-2*conversationGutter)
		maxWidth := max(float32(160), width*.72)
		bubble := el.Div().Role("article").Name("用户消息：" + e.text).MaxW(el.Dp(maxWidth)).Px(16).Py(11).Rounded(18).Bg(theme.Subtle)
		if e.recipient != "" {
			bubble.Name("发给 " + e.recipient + "：" + e.text).Gap(8).Child(
				el.Div().Row().Items(el.Center).Gap(6).Child(el.Text("发给").TextSize(10).TextColor(theme.Muted), el.Text("@"+e.recipient).TextSize(12).Medium().TextColor(theme.Info)),
			)
		}
		if e.text != "" {
			if a.teamSession() {
				bubble.Bg(teamBubbleColor).Child(teamBubbleContent(cx, func(cx *el.Context) el.Element {
					return a.userMessageContent(cx, e)
				}))
			} else {
				bubble.Child(a.userMessageContent(cx, e))
			}
		}
		if len(e.teamMedia) > 0 {
			bubble.Gap(10).Child(a.teamMedia(e.teamMedia))
		}
		if len(e.attachments) > 0 {
			bubble.Gap(10).Child(a.conversationAttachments(cx, e.attachments, e.key, false))
		}
		wrapper := el.Div().ID("message/"+e.key).Child(bubble, a.messageActions(cx, e, true))
		content.Items(el.End).Child(wrapper)
	} else if outcome, ok := a.workflowMessageOutcome(e); ok {
		content.Child(a.workflowOutcomeCard(cx, e, outcome))
	} else if teamOutcome, ok := a.teamMessageOutcome(e); ok {
		content.Child(a.teamOutcomeCard(cx, e, teamOutcome))
	} else if e.kind == agentrun.KindMessage || e.kind == agentrun.KindError {
		if index > 0 && rows[index-1].user {
			content.Pt(26)
		}
		if a.conversation.messages == nil {
			a.conversation.messages = map[string]*kit.MessageView{}
		}
		message := a.conversation.messages[e.key]
		if message == nil {
			message = kit.Message("", nil).Avatar(nil)
			a.conversation.messages[e.key] = message
		}
		message.Content(el.ViewFunc(func(cx *el.Context) el.Element { return a.conversationDocument(cx, e, false) }))
		content.Child(el.Div().ID("message/"+e.key).WFull().Px(2).Child(message.Render(cx), a.teamMedia(e.teamMedia), a.messageActions(cx, e, false)))
	} else {
		content.Child(a.requestMessage(cx, e))
	}
	return el.Div().NoShrink().Items(el.Center).Child(content)
}

func (a *app) requestMessage(cx *el.Context, e *entry) el.Element {
	if e.permission != nil {
		warnColor := accessWarningColor()
		inner := el.Div().WFull().Bg(mixColor(warnColor, theme.Surface, 0.04)).P(16).Gap(10)
		head := el.Div().Row().Items(el.Center).Gap(8).Child(
			el.Div().Row().Items(el.Center).Gap(5).Px(8).Py(3).Rounded(8).Bg(mixColor(warnColor, theme.Surface, 0.12)).Child(
				uiassets.Lucide(cx, "shield-alert", 13, warnColor),
				el.Text("需要你的明确授权").TextSize(11).Medium().TextColor(warnColor),
			),
			el.Text(e.permission.ToolName).TextSize(13).Medium(),
		)
		inner.Child(head)
		if e.permission.Description != "" {
			inner.Child(el.Text(e.permission.Description).TextSize(13).LineHeight(1.5))
		}
		cmdText := strings.TrimSpace(e.text)
		if cmdText == "" && len(e.permission.Input) > 0 {
			if rawCmd, ok := e.permission.Input["command"].(string); ok && strings.TrimSpace(rawCmd) != "" {
				cmdText = rawCmd
			}
		}
		if cmdText != "" {
			inner.Child(el.Div().WFull().Rounded(8).Bg(theme.CodeBg).Px(12).Py(9).Child(
				el.Text("$ " + cmdText).Mono().TextSize(12).TextColor(theme.Text).LineHeight(1.5),
			))
		} else if len(e.permission.Input) > 0 {
			data, _ := json.MarshalIndent(e.permission.Input, "", "  ")
			inner.Child(el.Div().WFull().Rounded(8).Bg(theme.CodeBg).Px(12).Py(9).Child(
				el.Text(string(data)).Mono().TextSize(11.5).TextColor(theme.Muted).LineHeight(1.45),
			))
		}
		if a.detail != nil && a.detail.Active {
			deny := button("拒绝", func() { a.respondPermission(e, "deny") }, kit.ButtonSecondary).Size(32).Render(cx)
			allow := button("允许一次", func() { a.respondPermission(e, "allow_once") }, kit.ButtonDanger).Size(32).Render(cx)
			inner.Child(el.Div().Row().Items(el.Center).Gap(8).Pt(2).Child(deny, allow))
		}
		return inner
	}
	if e.question != nil {
		inner := el.Div().WFull().P(16).Gap(10)
		heading := "等待你的回答"
		if e.question.Async {
			heading = "可以补充信息，任务仍在继续"
		}
		inner.Child(el.Div().Row().Items(el.Center).Gap(6).Child(
			uiassets.Lucide(cx, "message-square", 14, theme.Info),
			el.Text(heading).TextSize(12.5).Medium().TextColor(theme.Muted),
		))
		busy := a.pendingResponses[e.question.ID]
		active := a.detail != nil && a.detail.Active
		complete := true
		for _, q := range e.question.Questions {
			question := q
			key := requestKey(e.step, e.question.ID) + "/" + question.ID
			if question.MultiSelect {
				inner.Child(el.Div().WFull().Row().Items(el.Start).Gap(8).Child(
					el.Div().Grow().W(el.Dp(0)).Child(el.Text(question.Question).TextSize(14).Medium().LineHeight(1.5)),
					el.Div().NoShrink().Pt(2).Child(
						el.Text("可多选").TextSize(11).Medium().TextColor(theme.Muted).Px(6).Py(1).Rounded(5).Bg(theme.Subtle),
					),
				))
			} else {
				inner.Child(el.Text(question.Question).TextSize(14).Medium().LineHeight(1.5))
			}
			options := el.Div().WFull().Gap(6)
			for _, option := range question.Options {
				opt := option
				selected := a.answers[key] == opt.Label
				if question.MultiSelect {
					selected = a.multiAnswers[key][opt.Label]
				}
				bg := theme.Subtle
				if selected {
					bg = mixColor(theme.Primary, theme.Surface, 0.14)
				}
				var indicator el.Element
				if question.MultiSelect {
					box := el.Div().Size(el.Dp(14)).Rounded(4).Bg(cardBorderColor).Center().NoShrink()
					if selected {
						box = el.Div().Size(el.Dp(14)).Rounded(4).Bg(theme.Primary).Center().NoShrink().Child(
							uiassets.Lucide(cx, "check", 10, theme.OnColor),
						)
					}
					indicator = box
				} else {
					dot := el.Div().Size(el.Dp(13)).Rounded(7).Bg(cardBorderColor).Center().NoShrink()
					if selected {
						dot = el.Div().Size(el.Dp(13)).Rounded(7).Bg(theme.Primary).Center().NoShrink().Child(
							el.Div().Size(el.Dp(5)).Rounded(3).Bg(theme.OnColor),
						)
					}
					indicator = dot
				}
				body := el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
					el.Text(opt.Label).TextSize(13).Medium().TextColor(theme.Text),
				)
				if opt.Description != "" {
					body.Child(el.Text(opt.Description).TextSize(12).TextColor(theme.Muted).LineHeight(1.4))
				}
				card := el.Div().Role("button").Name(opt.Label).Selected(selected).Focusable(!busy && active).Disabled(busy || !active).
					CursorPointer().Row().Items(el.Start).Gap(10).Px(12).Py(9).Rounded(9).Bg(bg).
					OnClick(func() {
						if question.MultiSelect {
							a.toggleMultiAnswer(key, opt.Label)
						} else {
							a.answers[key] = opt.Label
						}
					}).
					Hover(func(s *el.Style) { s.Bg(theme.SubtleHover) }).FocusStyle(neutralFocus).
					Child(el.Div().Pt(3).Child(indicator), body)
				options.Child(card)
			}
			answer := a.answers[key]
			complete = complete && strings.TrimSpace(a.questionAnswer(key, question)) != ""
			placeholder := "或输入自定义回答…"
			if question.MultiSelect {
				placeholder = "可补充其他回答…"
			}
			input := field(cx, "answer/"+key, placeholder, &answer).ReadOnly(busy || !active).OnChange(func(value string) { a.answers[key] = value }).WFull().MinH(el.Dp(34))
			if question.IsSecret {
				input.Password()
			}
			inner.Child(options, input)
		}
		if active {
			submit := button("提交回答", func() { a.respondQuestion(e, false) }, kit.ButtonPrimary).Size(32)
			submit.SetDisabled(busy || !complete)
			skip := button("跳过", func() { a.respondQuestion(e, true) }, kit.ButtonGhost).Size(32)
			skip.SetDisabled(busy)
			inner.Child(el.Div().Row().Gap(8).Pt(2).Child(submit.Render(cx), skip.Render(cx)))
		}
		return inner
	}
	return el.Div().WFull().P(14)
}

func runStatus(status string) string {
	switch status {
	case "ready":
		return "准备就绪"
	case "running":
		return "正在执行"
	case "completed":
		return "已完成"
	case "paused":
		return "已暂停"
	case "failed":
		return "执行失败"
	case "cancelled":
		return "已取消"
	case "queued":
		return "等待执行"
	default:
		return status
	}
}

func mixColor(foreground, background color.NRGBA, amount float32) color.NRGBA {
	mix := func(a, b uint8) uint8 { return uint8(float32(a)*amount + float32(b)*(1-amount)) }
	return color.NRGBA{R: mix(foreground.R, background.R), G: mix(foreground.G, background.G), B: mix(foreground.B, background.B), A: 255}
}

// conversationScroll is the message list with the Wails client's jump
// control: a round arrow centred 12dp above the composer while the reader is
// scrolled away from the newest message.
func (a *app) conversationScroll(cx *el.Context) el.Element {
	clear(a.conversation.renderedRows)
	area := el.Div().Grow().H(el.Dp(0)).Items(el.Stretch).Child(a.scroller.Render(cx))
	a.conversation.selection.Decorate(cx, area)
	rows := a.displayedConversationRows()
	if a.hasOmittedHistory() && len(rows) == 0 {
		area.Child(el.Div().Absolute().Top(8).Left(0).Right(0).Child(a.historyLoaderBanner(cx)))
	} else if a.historyLoading[a.runID] && (len(rows) == 0 || !a.conversation.renderedRows[rows[0].key]) {
		area.Child(el.Div().Absolute().Top(8).Left(0).Right(0).Row().Justify(el.Center).Child(el.Text("正在加载更早的记录…").TextSize(12).TextColor(theme.Muted).Bg(theme.Surface).Rounded(8).Px(12).Py(6)))
	}
	if (a.detail == nil && !a.teamSession()) || !a.scroller.IsScrolledUp(cx) {
		return area
	}
	jump := el.Div().ID("jump-latest").Role("button").Name("回到最新").Focusable(true).Size(el.Dp(36)).Rounded(18).Center().
		Bg(theme.Surface).Border(1, seamColor).Shadow(theme.ElevationSm).CursorPointer().OnClick(a.scroller.ScrollToEnd).
		Hover(func(s *el.Style) { s.Bg(theme.Subtle) }).FocusStyle(neutralFocus).Child(uiassets.Lucide(cx, "arrow-down", 20, theme.Text))
	bottom := float32(12)
	if !a.teamSession() {
		bottom = a.conversationBottomInset()
	}
	return area.Child(el.Div().Absolute().Left(0).Right(0).Bottom(bottom).Row().Justify(el.Center).Child(jump))
}
