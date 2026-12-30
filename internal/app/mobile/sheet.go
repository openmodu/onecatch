package mobile

import (
	"image/color"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
)

var (
	sheetEnterAnim = el.Tween(240*time.Millisecond, el.CubicBezier(.22, 1, .36, 1))
	menuEnterAnim  = el.Tween(170*time.Millisecond, el.CubicBezier(.2, .9, .3, 1))
)

type sheetMotion struct {
	key               string
	subKey            string
	start             float32
	dragging, closing bool
	y                 el.AnimatedFloat
	enter             el.AnimatedFloat
	subEnter          el.AnimatedFloat
}

func (m *sheetMotion) drag(e el.DragEvent) {
	if m.closing {
		return
	}
	switch e.Kind {
	case el.DragStart:
		m.dragging = true
		m.start = e.Y - m.y.Get()
	case el.DragMove, el.DragEnd:
		if !m.dragging {
			return
		}
		if !e.Canceled {
			m.y.Set(max(0, e.Y-m.start))
		}
		if e.Kind == el.DragEnd {
			m.dragging = false
			m.closing = !e.Canceled && m.y.Get() >= 56
		}
	}
}

func (a *client) sampleOverlayEnter(cx *el.Context, key string, anim el.Animation) float32 {
	m := &a.sheet
	if m.key != key {
		*m = sheetMotion{key: key}
		if a.win != nil {
			m.enter.Set(0)
		} else {
			m.enter.Set(1)
		}
	}
	return m.enter.Sample(cx, 1, anim)
}

func (a *client) sampleSubmenuEnter(cx *el.Context, subKey string) float32 {
	m := &a.sheet
	if subKey == "" {
		m.subKey = ""
		m.subEnter.Set(0)
		return 0
	}
	if m.subKey != subKey {
		m.subKey = subKey
		if a.win != nil {
			m.subEnter.Set(0)
		} else {
			m.subEnter.Set(1)
		}
	}
	return m.subEnter.Sample(cx, 1, menuEnterAnim)
}

type pullDownMenuItem struct {
	label       string
	sub         string
	icon        string
	fg          color.NRGBA
	disabled    bool
	destructive bool
	checked     bool
	chevron     bool
	active      bool
	onClick     func()
}

type cascadingSubmenu struct {
	key          string
	anchorIndex  int
	items        []pullDownMenuItem
	showSubtitles bool
}

// topRightMenuPopover presents an Apple UIMenu-style floating pull-down menu
// anchored directly beneath the top-right ellipsis button on both phone and iPad.
func (a *client) topRightMenuPopover(cx *el.Context, key string, items []pullDownMenuItem, closeMenu func()) el.Element {
	return a.topRightCascadingMenu(cx, key, items, nil, closeMenu)
}

// topRightCascadingMenu renders the top-right pull-down menu and, when sub is
// non-nil, flies out a cascading tree submenu card directly to the LEFT of the
// anchored parent row. Selecting a submenu option applies and dismisses both.
func (a *client) topRightCascadingMenu(cx *el.Context, key string, items []pullDownMenuItem, sub *cascadingSubmenu, closeMenu func()) el.Element {
	safe := a.safeInsets()
	width, height := a.usableSize(cx)
	wide := sidebarWidth(width) > 0
	enter := a.sampleOverlayEnter(cx, key, menuEnterAnim)

	subKey := ""
	if sub != nil {
		subKey = sub.key
	}
	subEnter := a.sampleSubmenuEnter(cx, subKey)

	dismiss := func() {
		if !a.busy && !a.team.busy {
			closeMenu()
		}
	}

	scrim := color.NRGBA{A: 20}
	if ui.dark {
		scrim.A = 56
	}
	scrim.A = uint8(float32(scrim.A) * enter)

	topOffset := float32(conversationHeaderHeight - 6)
	rightInset := float32(12)
	menuW := float32(168)
	subW := float32(168)
	gapW := float32(6)
	if wide {
		topOffset = tabletHeaderHeight - 6
		rightInset = 14
		menuW = 188
		subW = 216
		gapW = 8
	}
	if width > 0 {
		if sub != nil {
			avail := max(float32(280), width-rightInset-10-gapW)
			if menuW+subW > avail {
				menuW = min(menuW, avail*0.48)
				subW = max(float32(138), avail-menuW)
			}
		} else {
			menuW = min(menuW, max(float32(156), width-24))
		}
	}

	menuTint := ui.surface
	menuTint.A = 238
	if ui.dark {
		menuTint.A = 242
	}
	glassCard := func(w float32, child el.Element) *el.DivEl {
		c := el.Div().W(el.Dp(w)).NoShrink().Rounded(16).
			Bg(ui.surface).Border(1, ui.seam).Shadow(theme.ElevationLg).
			Glass().GlassTint(menuTint).GlassClarity(0.70).GlassSpecular(-0.35, -0.9).
			Child(child)
		if height > 0 {
			c.MaxH(el.Dp(max(150, height-topOffset-18)))
		}
		return c
	}

	buildPrimary := func() el.Element {
		list := el.Div().Py(3)
		if height > 0 {
			list.ScrollY()
		}
		prevDestructive := false
		for i, it := range items {
			it := it
			if i > 0 {
				if it.destructive && !prevDestructive {
					list.Child(el.Div().H(el.Dp(4)).Bg(ui.subtle).My(1))
				} else {
					list.Child(el.Div().Px(12).Child(rule()))
				}
			}
			prevDestructive = it.destructive

			fg := it.fg
			if fg == (color.NRGBA{}) {
				fg = ui.ink
			}
			if it.active && !it.disabled {
				fg = ui.accentInk
			}
			if it.destructive && !it.disabled {
				fg = ui.danger
			}
			if it.disabled {
				fg = ui.faint
			}
			labelCol := el.Div().Grow().W(el.Dp(0)).Gap(1).Child(
				el.Text(it.label).Medium().TextSize(subSize+1).TextColor(fg).MaxLines(1),
			)
			if it.sub != "" {
				labelCol.Child(el.Text(it.sub).TextSize(microSize).TextColor(ui.muted).MaxLines(1))
			}
			rowEl := row().Name(it.label).Gap(8).MinH(el.Dp(40)).Px(12).Py(6)
			if it.active {
				rowEl.Bg(ui.accentSoft).Rounded(10).Mx(4).Px(8)
			}
			rowEl.Child(labelCol)
			if it.icon != "" {
				rowEl.Child(assets.Lucide(cx, it.icon, 15, fg))
			}
			if !it.disabled && it.onClick != nil {
				rowEl.Active(func(s *el.Style) { s.Bg(ui.subtle) }).OnClick(it.onClick)
			}
			list.Child(rowEl)
		}
		return glassCard(menuW, list).Opacity(enter).Translate(0, -10*(1-enter))
	}

	primaryCard := buildPrimary()

	var subColumn el.Element
	if sub != nil && len(sub.items) > 0 {
		subList := el.Div().Py(3)
		if height > 0 {
			subList.ScrollY()
		}
		for i, it := range sub.items {
			it := it
			if i > 0 {
				subList.Child(el.Div().Px(11).Child(rule()))
			}
			fg := it.fg
			if fg == (color.NRGBA{}) {
				fg = ui.ink
			}
			if it.checked && !it.disabled {
				fg = ui.accentInk
			}
			if it.disabled {
				fg = ui.faint
			}
			labelCol := el.Div().Grow().W(el.Dp(0)).Gap(1).Child(
				el.Text(it.label).Medium().TextSize(subSize).TextColor(fg).MaxLines(1),
			)
			if sub.showSubtitles && it.sub != "" {
				labelCol.Child(el.Text(it.sub).TextSize(microSize).TextColor(ui.muted).MaxLines(2))
			}
			checkSlot := el.Div().W(el.Dp(14)).H(el.Dp(14)).NoShrink().Center()
			if it.checked {
				checkSlot.Child(assets.Lucide(cx, "check", 13, ui.accentInk))
			}
			rowEl := row().Name(it.label).Gap(7).MinH(el.Dp(38)).Px(10).Py(6).Child(checkSlot, labelCol)
			if it.icon != "" {
				rowEl.Child(assets.Lucide(cx, it.icon, 14, fg))
			}
			if !it.disabled && it.onClick != nil {
				rowEl.Active(func(s *el.Style) { s.Bg(ui.subtle) }).OnClick(it.onClick)
			}
			subList.Child(rowEl)
		}
		subCard := glassCard(subW, subList).Opacity(subEnter).Translate(12*(1-subEnter), 0)
		// Align the flyout vertically with its parent row in the primary menu.
		alignTop := float32(max(0, sub.anchorIndex)) * 41
		subColumn = el.Div().NoShrink().Child(
			el.Div().H(el.Dp(alignTop)).NoShrink().OnClick(dismiss),
			subCard,
			el.Div().Grow().OnClick(dismiss),
		)
	}

	topGutter := el.Div().H(el.Dp(topOffset)).WFull().NoShrink().Name("关闭菜单").OnClick(dismiss)
	leftGutter := el.Div().Grow().W(el.Dp(0)).OnClick(dismiss)
	rightGutter := el.Div().W(el.Dp(rightInset)).NoShrink().OnClick(dismiss)
	midRow := el.Div().Row().WFull().Items(el.Start).Child(leftGutter)
	if subColumn != nil {
		midRow.Child(subColumn, el.Div().W(el.Dp(gapW)).NoShrink().OnClick(dismiss))
	}
	midRow.Child(primaryCard, rightGutter)
	botGutter := el.Div().Grow().WFull().OnClick(dismiss)
	stage := el.Div().Absolute().Top(safe.Top).Bottom(safe.Bottom).Left(safe.Left).Right(safe.Right).
		Child(topGutter, midRow, botGutter)
	return el.Div().Absolute().Top(0).Bottom(0).Left(0).Right(0).Bg(scrim).Child(stage)
}

type alertAction struct {
	label       string
	bold        bool
	accent      bool
	destructive bool
	disabled    bool
	reliableKey string
	onClick     func()
}

// centerAlertDialog presents a compact native UIAlertController-style centered
// card for short text inputs (rename) and destructive confirmations (delete / stop).
func (a *client) centerAlertDialog(cx *el.Context, key, titleText, message string, content el.Element, left, right alertAction, dismiss func()) el.Element {
	safe := a.safeInsets()
	width, height := a.usableSize(cx)
	enter := a.sampleOverlayEnter(cx, key, menuEnterAnim)

	onDismiss := func() {
		if !a.busy && !a.team.busy && dismiss != nil {
			dismiss()
		}
	}

	scrim := color.NRGBA{A: 72}
	if ui.dark {
		scrim.A = 128
	}
	scrim.A = uint8(float32(scrim.A) * enter)

	dockedSide := a.activeSidebarWidth(width)
	paneW := max(float32(280), width-dockedSide)
	alertW := min(float32(304), max(float32(268), paneW-48))

	topSection := el.Div().Px(18).Pt(18).Pb(16).Gap(8).Items(el.Center).Child(
		el.Text(titleText).Bold().TextSize(navTitleSize).TextColor(ui.ink).TextAlign(el.Center),
	)
	if message != "" {
		topSection.Child(
			el.Text(message).TextSize(captionSize).TextColor(ui.muted).TextAlign(el.Center).LineHeight(1.42),
		)
	}
	if content != nil {
		topSection.Child(el.Div().WFull().Pt(4).Child(content))
	}

	buildBtn := func(act alertAction) el.Element {
		fg := ui.ink
		if act.accent {
			fg = ui.accentInk
		}
		if act.destructive {
			fg = ui.danger
		}
		if act.disabled {
			fg = ui.faint
		}
		txt := el.Text(act.label).TextSize(bodySize).TextColor(fg).MaxLines(1)
		if act.bold {
			txt.Bold()
		} else {
			txt.Medium()
		}
		btn := row().Name(act.label).Grow().W(el.Dp(0)).MinH(el.Dp(46)).Px(12).Justify(el.Center).Child(txt)
		if !act.disabled {
			btn.Active(func(s *el.Style) { s.Bg(ui.subtle) })
		}
		if act.reliableKey != "" {
			a.attachReliableTap(cx, act.reliableKey, btn, act.disabled, act.onClick)
		} else if !act.disabled && act.onClick != nil {
			btn.OnClick(act.onClick)
		}
		return btn
	}

	actionsRow := el.Div().Row().WFull().Items(el.Stretch).Child(
		buildBtn(left),
		el.Div().W(el.Dp(1)).Bg(ui.seam).NoShrink(),
		buildBtn(right),
	)

	alertTint := ui.surface
	alertTint.A = 242
	if ui.dark {
		alertTint.A = 246
	}
	dialog := el.Div().W(el.Dp(alertW)).NoShrink().Rounded(22).
		Bg(ui.surface).Border(1, ui.seam).Shadow(theme.ElevationLg).
		Glass().GlassTint(alertTint).GlassClarity(0.72).GlassSpecular(-0.35, -0.9).
		Opacity(enter).Translate(0, 8*(1-enter)).
		Child(topSection, rule(), actionsRow)
	if height > 0 {
		dialog.MaxH(el.Dp(max(180, height-28)))
	}

	// When the alert hosts a text input (such as renaming a conversation), anchor
	// it at a fixed top offset instead of Grow() vertical centering so raising
	// the soft keyboard never shifts the input under a held finger during
	// long-press selection or caret scrubbing.
	var topGutter *el.DivEl
	if content != nil {
		topPad := float32(116)
		if sidebarWidth(width) > 0 {
			topPad = 148
		}
		if height > 0 && height < 360 {
			topPad = 24
		}
		topGutter = el.Div().H(el.Dp(topPad)).WFull().NoShrink().Name("关闭弹窗").OnClick(onDismiss)
	} else {
		topGutter = el.Div().Grow().WFull().Name("关闭弹窗").OnClick(onDismiss)
	}
	botGutter := el.Div().Grow().WFull().OnClick(onDismiss)
	leftGutter := el.Div().Grow().W(el.Dp(0)).OnClick(onDismiss)
	rightGutter := el.Div().Grow().W(el.Dp(0)).OnClick(onDismiss)
	midRow := el.Div().Row().WFull().Items(el.Stretch).Child(leftGutter, dialog, rightGutter)
	stage := el.Div().Absolute().Top(safe.Top).Bottom(safe.Bottom).Left(safe.Left+dockedSide).Right(safe.Right).
		Child(topGutter, midRow, botGutter)
	overlay := el.Div().Absolute().Top(0).Bottom(0).Left(0).Right(0).Bg(scrim)
	if dockedSide > 0 {
		overlay.Child(el.Div().Absolute().Top(0).Bottom(0).Left(0).W(el.Dp(safe.Left + dockedSide)).OnClick(onDismiss))
	}
	return overlay.Child(stage)
}

// topInspectorPopover presents a light top-anchored floating card below the
// detail header on iPad (used for session details / status) instead of a heavy
// full-screen dimmed dialog.
func (a *client) topInspectorPopover(cx *el.Context, key string, body *el.DivEl, closeSheet func()) el.Element {
	safe := a.safeInsets()
	width, height := a.usableSize(cx)
	enter := a.sampleOverlayEnter(cx, key, menuEnterAnim)
	dismiss := func() {
		if !a.busy && !a.team.busy {
			closeSheet()
		}
	}
	scrim := color.NRGBA{A: 26}
	if ui.dark {
		scrim.A = 68
	}
	scrim.A = uint8(float32(scrim.A) * enter)

	dockedSide := a.activeSidebarWidth(width)
	paneW := max(float32(340), width-dockedSide)
	modalW := min(float32(440), max(float32(320), paneW-48))
	card := el.Div().W(el.Dp(modalW)).NoShrink().Rounded(22).Bg(ui.surface).Border(1, ui.seam).
		Shadow(theme.ElevationLg).Pt(18).Opacity(enter).Translate(0, -8*(1-enter)).Child(body)
	if height > 0 {
		card.MaxH(el.Dp(max(200, height-tabletHeaderHeight-28)))
	}

	var topGutter *el.DivEl
	if height >= 520 {
		topGutter = el.Div().H(el.Dp(tabletHeaderHeight - 2)).WFull().NoShrink().Name("关闭详情").OnClick(dismiss)
	} else {
		topGutter = el.Div().Grow().WFull().Name("关闭详情").OnClick(dismiss)
	}
	botGutter := el.Div().Grow().WFull().OnClick(dismiss)
	leftGutter := el.Div().Grow().W(el.Dp(0)).OnClick(dismiss)
	rightGutter := el.Div().Grow().W(el.Dp(0)).OnClick(dismiss)
	midRow := el.Div().Row().WFull().Items(el.Stretch).Child(leftGutter, card, rightGutter)
	stage := el.Div().Absolute().Top(safe.Top).Bottom(safe.Bottom).Left(safe.Left+dockedSide).Right(safe.Right).
		Child(topGutter, midRow, botGutter)
	overlay := el.Div().Absolute().Top(0).Bottom(0).Left(0).Right(0).Bg(scrim)
	if dockedSide > 0 {
		overlay.Child(el.Div().Absolute().Top(0).Bottom(0).Left(0).W(el.Dp(safe.Left + dockedSide)).OnClick(dismiss))
	}
	return overlay.Child(stage)
}

func (a *client) bottomSheet(cx *el.Context, key string, body *el.DivEl, closeSheet func()) el.Element {
	safe := a.safeInsets()
	width, height := a.usableSize(cx)
	// Anchor the queued editor above the keyboard. Resizing the viewport
	// must not shift the input during selection or caret scrubbing.
	fixedTop := key == "queued"
	busy := a.busy || fixedTop && a.inTeamMode() && a.team.busy
	dismiss := func() {
		if !busy {
			closeSheet()
		}
	}
	// On iPad / tablet screens, present dialogs as native centered floating
	// sheets over the active detail pane with a gentle fade/rise animation.
	if sidebarWidth(width) > 0 {
		enter := a.sampleOverlayEnter(cx, key, menuEnterAnim)
		scrim := color.NRGBA{A: 72}
		if ui.dark {
			scrim.A = 128
		}
		scrim.A = uint8(float32(scrim.A) * enter)
		dockedSide := a.activeSidebarWidth(width)
		paneW := max(float32(340), width-dockedSide)
		modalW := min(float32(480), max(float32(340), paneW-48))
		dialog := el.Div().W(el.Dp(modalW)).NoShrink().Rounded(22).Bg(ui.surface).Border(1, ui.seam).
			Shadow(theme.ElevationLg).Pt(18).Opacity(enter).Translate(0, 10*(1-enter)).Child(body)
		if height > 0 {
			dialog.MaxH(el.Dp(max(200, height-36)))
		}
		topGutter := el.Div().WFull().OnClick(dismiss)
		if fixedTop {
			topGutter.H(el.Dp(24)).NoShrink()
			dialog.Translate(0, 0)
		} else {
			topGutter.Grow()
		}
		botGutter := el.Div().Grow().WFull().OnClick(dismiss)
		leftGutter := el.Div().Grow().W(el.Dp(0)).OnClick(dismiss)
		rightGutter := el.Div().Grow().W(el.Dp(0)).OnClick(dismiss)
		midRow := el.Div().Row().WFull().Items(el.Stretch).Child(leftGutter, dialog, rightGutter)
		stage := el.Div().Absolute().Top(safe.Top).Bottom(safe.Bottom).Left(safe.Left+dockedSide).Right(safe.Right).
			Child(topGutter, midRow, botGutter)
		overlay := el.Div().Absolute().Top(0).Bottom(0).Left(0).Right(0).Bg(scrim)
		if dockedSide > 0 {
			overlay.Child(el.Div().Absolute().Top(0).Bottom(0).Left(0).W(el.Dp(safe.Left + dockedSide)).OnClick(dismiss))
		}
		return overlay.Child(stage)
	}

	m := &a.sheet
	if m.key != key {
		*m = sheetMotion{key: key}
		if a.win != nil {
			m.enter.Set(0)
		} else {
			m.enter.Set(1)
		}
	}
	enter := m.enter.Sample(cx, 1, sheetEnterAnim)
	offset := m.y.Get()
	if !m.dragging {
		target := float32(0)
		if m.closing {
			target = max(height, offset)
		}
		offset = m.y.Sample(cx, target, el.Tween(170*time.Millisecond, el.EaseOut))
		if m.closing && offset >= target {
			closeSheet()
			*m = sheetMotion{}
			return el.Div().Hidden(true)
		}
	}
	enterSlide := (1 - enter) * min(float32(280), max(float32(160), height*0.36))
	if fixedTop {
		enterSlide = 0
	}
	dragFade := max(0, 1-offset/max(1, height))
	scrim := color.NRGBA{A: 92}
	if ui.dark {
		scrim.A = 144
	}
	scrim.A = uint8(float32(scrim.A) * enter * dragFade)

	// iOS 26-style detached floating rounded sheet card inset cleanly from
	// screen edges with continuous 28dp corner radius and smooth slide-up.
	sideInset := max(float32(8), sheetMargin(cx))
	bottomInset := max(float32(10), safe.Bottom)
	overlay := el.Div().Absolute().Top(0).Bottom(0).Left(0).Right(0).Bg(scrim).Justify(el.End)
	handle := el.Div().H(el.Dp(28)).NoShrink().Center().Child(el.Div().W(el.Dp(36)).H(el.Dp(4)).Rounded(2).Bg(ui.border))
	panel := el.Div().Bg(ui.surface).Rounded(28).Border(1, ui.seam).Shadow(theme.ElevationLg).
		Translate(0, offset+enterSlide).Child(handle, body)
	sensor := el.Div().Absolute().Top(0).Left(0).Right(0).H(el.Dp(40)).Name("下拉关闭").
		OnDrag(func(e el.DragEvent) {
			if !busy || m.dragging {
				m.drag(e)
			}
		}).
		DragAccept(func(dx, dy float32) bool { return dy > 0 && dy > dx && dy > -dx })
	card := el.Div().Mx(sideInset).Mb(bottomInset).Child(panel, sensor)
	if fixedTop {
		return overlay.Justify(el.Start).Child(
			el.Div().H(el.Dp(safe.Top+24)).NoShrink().OnClick(dismiss),
			card.NoShrink(),
			el.Div().Grow().OnClick(dismiss),
		)
	}
	return overlay.Child(el.Div().Grow().OnClick(dismiss), card)
}
