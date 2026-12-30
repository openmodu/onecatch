package mobile

import (
	"cmp"
	"fmt"
	"image/color"
	"math"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	accessui "github.com/openmodu/onecatch/internal/app/access"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/app/tasklabels"
	access "github.com/openmodu/onecatch/internal/domain/sandbox"
	"github.com/openmodu/onecatch/internal/domain/tasks"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
)

func note(s string) el.Element {
	return el.Text(s).TextSize(captionSize).TextColor(ui.muted).LineHeight(1.38)
}

func rule() el.Element { return el.Div().H(el.Dp(1)).NoShrink().Bg(ui.seam) }

func row() *el.DivEl { return el.Div().Row().Items(el.Center).Gap(10) }

func body(id string) *el.DivEl {
	return el.Div().ID(id).Grow().H(el.Dp(0)).ScrollY().Px(16).Py(12).Gap(14)
}

func card() *el.DivEl {
	return el.Div().Rounded(16).Bg(ui.surface).Border(1, ui.seam).P(16).Gap(14)
}

func sectionLabel(s string) el.Element {
	return el.Text(s).TextSize(captionSize).Medium().TextColor(ui.muted)
}

func primaryButton(label string, fn func(), muted bool) *el.DivEl {
	return primaryButtonText(label, fn, muted, el.Text(label).Bold().TextSize(bodySize).MaxLines(1))
}

func primaryButtonText(label string, fn func(), muted bool, text *el.TextEl) *el.DivEl {
	bg, fg := ui.accent, ui.onAccent
	hoverBg := ui.accentHover
	b := row().Name(label).MinH(el.Dp(46)).Px(18).Rounded(13).Justify(el.Center)
	if muted {
		bg, fg = ui.subtle, ui.muted
		hoverBg = ui.subtleHover
		b.Border(1, ui.seam)
	}
	return b.Bg(bg).
		Active(func(s *el.Style) { s.Bg(hoverBg) }).
		OnClick(fn).
		Child(text.TextColor(fg))
}

func secondaryButton(label string, fn func()) *el.DivEl {
	return row().Name(label).MinH(el.Dp(44)).Px(16).Rounded(12).Justify(el.Center).
		Bg(ui.surface).Border(1, ui.border).
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(fn).
		Child(el.Text(label).TextColor(ui.ink).Medium().TextSize(subSize).MaxLines(1))
}

func softButton(cx *el.Context, iconName, label string, fn func()) *el.DivEl {
	b := row().Name(label).Gap(8).MinH(el.Dp(44)).Px(16).Rounded(12).Justify(el.Center).
		Bg(ui.accentSoft).Border(1, ui.accentBorder).
		Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
		OnClick(fn)
	if iconName != "" && iconName == "loader-circle" {
		b.Child(syncIcon(cx, iconName, true))
	}
	b.Child(el.Text(label).TextColor(ui.accentInk).Bold().TextSize(subSize))
	return b
}

func modalCloseButton(cx *el.Context, fn func()) el.Element {
	if width, _ := cx.ViewportSize(); sidebarWidth(width) > 0 {
		return el.Div().Name("关闭").Size(el.Dp(44)).Rounded(22).Center().NoShrink().
			Active(func(s *el.Style) { s.Bg(ui.subtle) }).OnClick(fn).
			Child(tabletIcon(cx, "x", 17, ui.muted))
	}
	return row().W(el.Dp(38)).H(el.Dp(38)).NoShrink().Rounded(19).Justify(el.Center).
		Name("关闭").
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(fn).
		Child(assets.Lucide(cx, "x", 18, ui.muted))
}

func dangerButton(label string, fn func()) *el.DivEl {
	return row().Name(label).MinH(el.Dp(40)).Px(14).Rounded(11).Justify(el.Center).
		Bg(ui.danger).
		Active(func(s *el.Style) { s.Bg(ui.dangerHover) }).
		OnClick(fn).
		Child(el.Text(label).TextColor(ui.onAccent).Bold().TextSize(subSize).MaxLines(1))
}

func subtleIconButton(cx *el.Context, name, label string, fn func()) el.Element {
	return row().W(el.Dp(38)).H(el.Dp(38)).NoShrink().Rounded(19).Justify(el.Center).
		Bg(ui.surface).Border(1, ui.seam).Name(label).
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(fn).
		Child(assets.Lucide(cx, name, 17, ui.ink))
}

// spinningIconButton keeps the exact 38×38dp circular footprint while spinning
// its icon smoothly only during active sync, stopping with zero idle redraws
// as soon as spinning becomes false.
func spinningIconButton(cx *el.Context, name, label string, spinning bool, fn func()) el.Element {
	iconWrap := syncIcon(cx, name, spinning)
	btn := row().W(el.Dp(38)).H(el.Dp(38)).NoShrink().Rounded(19).Justify(el.Center).
		Bg(ui.surface).Border(1, ui.seam).Name(label).Child(iconWrap)
	if !spinning && fn != nil {
		btn.Active(func(s *el.Style) { s.Bg(ui.subtle) }).OnClick(fn)
	}
	return btn
}

func syncIcon(cx *el.Context, name string, spinning bool) el.Element {
	iconClr := ui.ink
	if spinning {
		iconClr = ui.accentInk
	}
	return el.Div().Center().Decorate(func(gtx core.C, draw func()) {
		if !spinning {
			draw()
			return
		}
		if gtx.Enabled() {
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(16 * time.Millisecond)})
		}
		size := gtx.Constraints.Max
		center := f32.Pt(float32(size.X)*0.5, float32(size.Y)*0.5)
		angle := float32(math.Mod(float64(gtx.Now.UnixNano())/1e9*2*math.Pi*1.15, 2*math.Pi))
		t := op.Affine(f32.Affine2D{}.Rotate(center, angle)).Push(gtx.Ops)
		draw()
		t.Pop()
	}).Child(assets.Lucide(cx, name, 17, iconClr))
}

func (a *client) attachPasteReader(inp *el.InputEl, readOnly bool) *el.InputEl {
	if inp != nil && !readOnly {
		if reader := platformClipboardReader(a.win); reader != nil {
			inp.PasteReader(reader)
		}
	}
	return inp
}

func (a *client) styledInput(cx *el.Context, id, name, placeholder string, bind *string, readOnly bool) *el.InputEl {
	return a.styledInputSize(cx, id, name, placeholder, bind, readOnly, bodySize)
}

func (a *client) styledInputSize(cx *el.Context, id, name, placeholder string, bind *string, readOnly bool, size float32) *el.InputEl {
	inp := el.Input().
		ID(id).Name(name).Bind(bind).ReadOnly(readOnly).Placeholder(placeholder).
		TextSize(size).TextColor(ui.ink).
		H(el.Dp(48)).Px(14).Rounded(12).Bg(ui.canvas).Border(1, ui.border).
		FocusStyle(func(s *el.Style) { s.BorderColor(ui.accent).Bg(ui.surface) })
	return a.attachPasteReader(inp, readOnly)
}

func (a *client) errorBanner(cx *el.Context) el.Element {
	return a.errorBannerText(cx, a.problem, func() { a.problem = "" })
}

func (a *client) errorBannerText(cx *el.Context, msg string, dismiss func()) el.Element {
	return row().Gap(10).Px(14).Py(11).Rounded(13).Bg(ui.dangerSoft).Border(1, ui.dangerBorder).NoShrink().Child(
		assets.Lucide(cx, "triangle-alert", 16, ui.danger),
		el.Text(msg).Grow().TextSize(captionSize).TextColor(ui.danger).LineHeight(1.35),
		row().W(el.Dp(32)).H(el.Dp(32)).NoShrink().Rounded(16).Justify(el.Center).Name("关闭提示").
			Active(func(s *el.Style) { s.Bg(ui.dangerBorder) }).
			OnClick(dismiss).
			Child(assets.Lucide(cx, "x", 14, ui.danger)),
	)
}

// navBar shares ui.canvas with Android/iOS status-bar safe insets so there is
// never a stark color seam between the system bar and the app header.
func (a *client) navBar(cx *el.Context, title string, back, refresh func(), trailing el.Element) el.Element {
	h := row().Gap(10).Px(16).Pt(10).Pb(8).NoShrink().Bg(ui.canvas)
	if back != nil {
		h.Child(subtleIconButton(cx, "chevron-left", "返回", back))
	}
	h.Child(el.Text(title).Grow().W(el.Dp(0)).MaxLines(1).TextSize(navTitleSize + 1).Bold().TextColor(ui.ink))
	if trailing != nil {
		h.Child(trailing)
	}
	if refresh != nil {
		h.Child(spinningIconButton(cx, "refresh-cw", "刷新", a.busy, refresh))
	} else if a.busy {
		h.Child(spinningIconButton(cx, "loader-circle", "同步中", true, nil))
	}
	return h
}

func (a *client) Render(cx *el.Context) el.Element {
	if !a.runMenu.open && !a.queuedEdit.open && !a.confirmStop && a.confirmRecallID == "" && a.composePicker == composePickerNone && !a.team.hasOverlay() {
		a.sheet = sheetMotion{}
	}
	root := el.Div().WFull().HFull().Bg(ui.canvas).TextColor(ui.ink).TextSize(bodySize)
	safe := a.safeInsets()
	width, _ := a.usableSize(cx)
	if a.usesWorkspaceShell(width) || a.page == inbox || a.page == conversation || (a.inTeamMode() && a.page != pairing && a.page != usage) {
		a.renderWorkspace(cx, root)
	} else {
		limit := float32(720)
		if a.page == pairing && width >= pairSplitWidth {
			limit = 960
		}
		page := el.Div().Grow().Mx(max(0, (width-limit)/2))
		switch a.page {
		case pairing:
			a.renderPair(cx, page)
		case compose:
			a.renderCompose(cx, page)
		case usage:
			a.renderUsage(cx, page)
		}
		stage := el.Div().Absolute().Top(safe.Top).Bottom(safe.Bottom).Left(safe.Left).Right(safe.Right).Child(page)
		root.Child(stage)
	}
	if a.composePicker != composePickerNone {
		root.Child(a.renderComposePickerSheet(cx))
	}
	if a.runMenu.open {
		root.Child(a.renderRunMenu(cx))
	}
	if a.confirmStop && a.run.Status == "running" {
		root.Child(a.centerAlertDialog(
			cx,
			"confirm-stop",
			"中断当前任务？",
			"当前运行轮次将停止，已生成的回复与记录会保留。",
			nil,
			alertAction{label: "取消", onClick: func() { a.confirmStop = false }},
			alertAction{label: "确认中断", bold: true, destructive: true, disabled: a.busy, onClick: func() { a.control("", "") }},
			func() { a.confirmStop = false },
		))
	}
	if a.queuedEdit.open {
		root.Child(a.renderQueuedEditSheet(cx))
	}
	if a.confirmRecallID != "" {
		recallID := a.confirmRecallID
		msg := "撤回后该条待发送消息将不会发给 Agent。"
		if preview := strings.TrimSpace(a.confirmRecallText); preview != "" {
			if rs := []rune(preview); len(rs) > 36 {
				preview = string(rs[:36]) + "…"
			}
			msg = "「" + preview + "」将从待发送队列中移除。"
		}
		clearRecall := func() {
			a.confirmRecallID = ""
			a.confirmRecallText, a.confirmRecallTaskID = "", ""
		}
		root.Child(a.centerAlertDialog(
			cx,
			"confirm-recall",
			"撤回这条消息？",
			msg,
			nil,
			alertAction{label: "取消", onClick: clearRecall},
			alertAction{label: "撤回", bold: true, destructive: true, disabled: a.queuedBusy(), onClick: func() { a.recallQueuedByID(recallID) }},
			clearRecall,
		))
	}
	if teamOverlay := a.renderTeamOverlay(cx); teamOverlay != nil {
		root.Child(teamOverlay)
	}
	if a.hostMenuOpen {
		if pop := a.renderHostSwitcherPopover(cx); pop != nil {
			root.Child(pop)
		}
	}
	if a.imagePreview.open {
		if ov := a.renderImagePreviewOverlay(cx); ov != nil {
			root.Child(ov)
		}
	}
	if a.toast != "" {
		root.Child(
			el.Div().Absolute().Left(0).Right(0).Bottom(84).Items(el.Center).Child(
				row().Gap(6).Px(14).Py(9).Rounded(20).Bg(ui.ink).Shadow(theme.ElevationMd).Child(
					assets.Lucide(cx, "check", 14, ui.canvas),
					el.Text(a.toast).TextSize(subSize).Medium().TextColor(ui.canvas),
				),
			),
		)
	}
	return root
}

func (a *client) runContextCard(cx *el.Context, r mobile.RunView) el.Element {
	branch := strings.TrimSpace(r.Branch)
	wtPath := ""
	isWorktree := false
	if r.Worktree != nil {
		if branch == "" {
			branch = strings.TrimSpace(r.Worktree.Branch)
		}
		if !r.Worktree.Main {
			isWorktree = true
			wtPath = cmp.Or(strings.TrimSpace(r.Worktree.Path), strings.TrimSpace(r.Worktree.Root))
		}
	}
	if branch == "" && !isWorktree {
		return nil
	}
	infoRow := func(iconName, label, value, copyVal string, accent bool) el.Element {
		iconClr := ui.muted
		valClr := ui.ink
		if accent {
			iconClr = ui.accentInk
		}
		rEl := row().Gap(8).Px(12).Py(9).Child(
			assets.Lucide(cx, iconName, 14, iconClr),
			el.Text(label).TextSize(microSize).TextColor(ui.muted).NoShrink(),
			el.Text(value).Mono().TextSize(microSize).TextColor(valClr).MaxLines(1).Grow().W(el.Dp(0)),
		)
		if copyVal != "" {
			cv, lb := copyVal, label
			rEl.Child(assets.Lucide(cx, "copy", 13, ui.faint))
			rEl.Active(func(s *el.Style) { s.Bg(ui.subtle) }).OnClick(func() {
				el.WriteClipboard(cv)
				a.showToast("已复制" + lb)
			})
		}
		return rEl
	}
	infoCard := el.Div().Rounded(12).Bg(ui.canvas).Border(1, ui.seam)
	first := true
	if branch != "" {
		infoCard.Child(infoRow("compose-branch", "分支", branch, branch, isWorktree))
		first = false
	}
	if isWorktree {
		if !first {
			infoCard.Child(rule())
		}
		infoCard.Child(infoRow("compose-worktree", "Worktree", cmp.Or(shortenPathForMobile(wtPath), "独立工作区"), wtPath, false))
	}
	return infoCard
}

func (a *client) renderRunMenu(cx *el.Context) el.Element {
	vw, vh := a.usableSize(cx)
	wideModal := sidebarWidth(vw) > 0
	sheet := el.Div().Px(18).Pb(20).Gap(14)
	if vh > 0 && (a.runMenu.mode == runMenuStatus || a.runMenu.mode == runMenuActions) {
		maxH := max(float32(120), vh-66)
		if wideModal {
			maxH = max(float32(160), vh-72)
			sheet.Scrollbars(el.ScrollbarAlways)
		}
		sheet.MaxH(el.Dp(maxH)).ScrollY()
	}
	r := a.runMenu.run
	switch a.runMenu.mode {
	case runMenuStatus:
		if wideModal {
			sheet.Child(a.sessionStatusDetails(cx, a.closeRunMenu))
			return a.topInspectorPopover(cx, "run-status", sheet, a.closeRunMenu)
		}
		sheet.Child(a.sessionStatusDetails(cx, nil), secondaryButton("关闭", a.closeRunMenu))
	case runMenuActions, runMenuAccess:
		if a.runMenu.fromDetail {
			accessOpen := a.runMenu.mode == runMenuAccess
			accessIcon, accessFg, _ := sandboxVisual(r.Sandbox)
			items := []pullDownMenuItem{
				{
					label: "编辑标题",
					icon:  "square-pen",
					onClick: func() {
						a.runMenu.mode = runMenuRename
						a.runMenu.titleDraft = title(r)
						a.runMenu.renameFocusPending = true
					},
				},
				{
					label:    "会话权限",
					sub:      runSandboxLabel(r.Sandbox),
					icon:     accessIcon,
					fg:       accessFg,
					chevron:  true,
					active:   accessOpen,
					disabled: a.busy || r.Status == "running" || r.Status == "cancelled",
					onClick: func() {
						if accessOpen {
							a.runMenu.mode = runMenuActions
						} else {
							a.runMenu.mode = runMenuAccess
						}
					},
				},
				{
					label:    "刷新会话",
					icon:     "refresh-cw",
					disabled: a.busy,
					onClick: func() {
						a.closeRunMenu()
						a.read(false)
					},
				},
			}
			if a.run.Status == "running" {
				items = append(items, pullDownMenuItem{
					label:       "中断任务",
					icon:        "square",
					destructive: true,
					disabled:    a.busy,
					onClick: func() {
						a.closeRunMenu()
						a.confirmStop = true
					},
				})
			}
			deleteSub := ""
			deleteDisabled := false
			if r.Status == "running" {
				deleteSub = "运行中需先中断"
				deleteDisabled = true
			}
			items = append(items, pullDownMenuItem{
				label:       "删除会话",
				sub:         deleteSub,
				icon:        "trash-2",
				destructive: true,
				disabled:    deleteDisabled,
				onClick: func() {
					a.runMenu.mode = runMenuConfirmDelete
				},
			})

			var sub *cascadingSubmenu
			if accessOpen {
				current := accessui.For(r.Sandbox).Value
				remote := a.remoteRun(r)
				running := r.Status == "running"
				subItems := make([]pullDownMenuItem, 0, 3)
				for _, opt := range accessui.Options() {
					opt := opt
					blocked := !access.Allowed(opt.Value, remote)
					disabled := running || blocked || a.busy
					desc := opt.Description
					if blocked {
						desc = accessui.RemoteFullUnavailable
					}
					fg := ui.ink
					if opt.Value == "full" && !disabled {
						fg = ui.warning
					}
					subItems = append(subItems, pullDownMenuItem{
						label:    opt.Label,
						sub:      desc,
						icon:     opt.Icon,
						fg:       fg,
						checked:  current == opt.Value,
						disabled: disabled,
						onClick: func() {
							a.accessRun = r
							a.runMenu.mode = runMenuActions
							a.setRunAccess(opt.Value)
						},
					})
				}
				sub = &cascadingSubmenu{
					key:           "run-access",
					anchorIndex:   1,
					items:         subItems,
					showSubtitles: wideModal,
				}
			}
			return a.topRightCascadingMenu(cx, "run-actions-menu", items, sub, a.closeRunMenu)
		}
		subParts := []string{a.projectName(r.WorkspaceID), agentName(string(r.Runtime))}
		if m := strings.TrimSpace(r.Model); m != "" {
			subParts = append(subParts, m)
		}
		if e := strings.TrimSpace(r.ReasoningEffort); e != "" {
			subParts = append(subParts, "思考 · "+effortDisplayLabel(e))
		}
		headerCol := el.Div().Gap(4).Pb(2).Child(
			el.Text(title(r)).Bold().TextSize(taskTitleSize).MaxLines(2).TextColor(ui.ink),
			el.Text(strings.Join(subParts, " · ")).TextSize(captionSize).TextColor(ui.muted),
		)
		if wideModal {
			sheet.Child(row().Gap(8).Items(el.Start).Child(headerCol.Grow().W(el.Dp(0)), modalCloseButton(cx, a.closeRunMenu)))
		} else {
			sheet.Child(headerCol)
		}

		// When opened from the sidebar list (not inside the conversation), keep
		// copyable branch/worktree context accessible; inside a conversation,
		// tapping the header title pill directly opens session details/status.
		if ctxCard := a.runContextCard(cx, r); ctxCard != nil {
			sheet.Child(ctxCard)
		}
		sheet.Child(rule())
		menuRow := func(iconName, label string, fg color.NRGBA, sub string, disabled bool, fn func()) el.Element {
			item := row().Name(label).Gap(12).MinH(el.Dp(48)).Px(12).Rounded(12).
				Child(
					assets.Lucide(cx, iconName, 18, fg),
					el.Div().Grow().Gap(2).Child(el.Text(label).Medium().TextSize(bodySize).TextColor(fg)),
				)
			if sub != "" {
				item.Child(el.Text(sub).TextSize(microSize).TextColor(ui.faint))
			}
			if !disabled {
				item.Active(func(s *el.Style) { s.Bg(ui.subtle) }).OnClick(fn)
			}
			return item
		}
		actions := el.Div().Gap(4)
		actions.Child(menuRow("square-pen", "编辑标题", ui.ink, "", false, func() {
			a.runMenu.mode = runMenuRename
			a.runMenu.titleDraft = title(r)
			a.runMenu.renameFocusPending = true
		}))
		accessIcon, accessFg, _ := sandboxVisual(r.Sandbox)
		actions.Child(menuRow(accessIcon, "会话权限", accessFg, runSandboxLabel(r.Sandbox), a.busy || r.Status == "running" || r.Status == "cancelled", func() {
			a.closeRunMenu()
			a.openRunAccess(r)
		}))
		deleteFg := ui.danger
		deleteSub := ""
		deleteDisabled := false
		if r.Status == "running" {
			deleteFg = ui.faint
			deleteSub = "运行中需先中断"
			deleteDisabled = true
		}
		actions.Child(menuRow("trash-2", "删除会话", deleteFg, deleteSub, deleteDisabled, func() {
			a.runMenu.mode = runMenuConfirmDelete
		}))
		sheet.Child(actions, secondaryButton("取消", a.closeRunMenu))

	case runMenuRename:
		if a.runMenu.renameFocusPending {
			cx.Focus("rename-title")
			if _, ok := cx.InputSelection("rename-title"); ok {
				end := utf8.RuneCountInString(a.runMenu.titleDraft)
				cx.SelectInput("rename-title", end, end)
				a.runMenu.renameFocusPending = false
			}
		}
		cancelRename := func() {
			if a.runMenu.fromDetail {
				a.closeRunMenu()
			} else {
				a.runMenu.mode = runMenuActions
			}
		}
		// Wrap up to 3 lines so long titles and the blinking caret stay fully
		// visible and touch long-press / caret scrubbing works on every rune.
		inputEl := a.attachPasteReader(el.TextArea().
			ID("rename-title").Name("会话标题").Bind(&a.runMenu.titleDraft).ReadOnly(a.busy).
			Placeholder("输入新的会话标题").AutoGrow(1, 3).
			TextSize(subSize+1).TextColor(ui.ink).
			MinH(el.Dp(44)).Px(12).Py(10).Rounded(11).Bg(ui.canvas).Border(1, ui.border).
			FocusStyle(func(s *el.Style) { s.BorderColor(ui.accent).Bg(ui.surface) }).
			CaptureKeys(string(key.NameReturn), string(key.NameEnter)).
			OnKey(func(e el.KeyEvent) bool {
				if e.Name == string(key.NameReturn) || e.Name == string(key.NameEnter) {
					a.renameConversation()
					return true
				}
				return false
			}).
			WFull().NoShrink(), a.busy)
		saveDisabled := a.busy || strings.TrimSpace(a.runMenu.titleDraft) == ""
		return a.centerAlertDialog(
			cx,
			"run-rename",
			"编辑会话标题",
			"",
			inputEl,
			alertAction{label: "取消", onClick: cancelRename},
			alertAction{label: "保存", bold: true, accent: true, disabled: saveDisabled, reliableKey: "rename-save", onClick: a.renameConversation},
			cancelRename,
		)

	case runMenuConfirmDelete:
		cancelDelete := func() {
			if a.runMenu.fromDetail {
				a.closeRunMenu()
			} else {
				a.runMenu.mode = runMenuActions
			}
		}
		msg := "「" + title(r) + "」及其历史记录将从电脑端和手机端移除，无法恢复。"
		return a.centerAlertDialog(
			cx,
			"run-delete",
			"删除这个会话？",
			msg,
			nil,
			alertAction{label: "取消", onClick: cancelDelete},
			alertAction{label: "确认删除", bold: true, destructive: true, disabled: a.busy, onClick: a.deleteConversation},
			cancelDelete,
		)
	}

	return a.bottomSheet(cx, "run", sheet, a.closeRunMenu)
}

func (a *client) renderQueuedEditSheet(cx *el.Context) el.Element {
	ready := strings.TrimSpace(a.queuedEdit.draft) != "" && !a.queuedBusy()
	removeBtn := row().Name("撤回消息").W(el.Dp(44)).H(el.Dp(44)).NoShrink().Rounded(12).Justify(el.Center).
		Bg(ui.dangerSoft).Border(1, ui.dangerBorder).
		Active(func(s *el.Style) { s.Bg(ui.dangerBorder) }).
		OnClick(a.removeQueuedEdit).
		Child(assets.Lucide(cx, "rotate-ccw", 17, ui.danger))

	vw, vh := a.usableSize(cx)
	compactH := vh > 0 && vh < 520
	textAreaH := float32(120)
	if compactH {
		textAreaH = 88
	}

	saveQueuedBtn := primaryButton("保存修改", nil, !ready).MinH(el.Dp(44)).Grow().W(el.Dp(0))
	a.attachReliableTap(cx, "queued-save", saveQueuedBtn, !ready, a.saveQueuedEdit)
	queuedID := "edit-queued-" + a.queuedEdit.id
	if a.queuedEdit.focusPending {
		cx.Focus(queuedID)
		if _, ok := cx.InputSelection(queuedID); ok {
			end := utf8.RuneCountInString(a.queuedEdit.draft)
			cx.SelectInput(queuedID, end, end)
			a.queuedEdit.focusPending = false
		}
	}
	queuedArea := a.attachPasteReader(el.TextArea().
		ID(queuedID).Name("待发送消息内容").
		Bind(&a.queuedEdit.draft).ReadOnly(a.queuedBusy()).
		Placeholder("输入要发送给 Agent 的追加指令…").
		TextSize(bodySize).TextColor(ui.ink).
		H(el.Dp(textAreaH)).P(12).Rounded(12).Bg(ui.canvas).Border(1, ui.border).
		FocusStyle(func(s *el.Style) { s.BorderColor(ui.accent).Bg(ui.surface) }), a.queuedBusy())
	queuedHdr := row().Gap(8).Child(
		el.Text("编辑待发送消息").Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow(),
	)
	if sidebarWidth(vw) > 0 {
		queuedHdr.Child(modalCloseButton(cx, a.closeQueuedEdit))
	}
	sheet := el.Div().Px(18).Pb(16).Gap(12).Child(
		queuedHdr,
		queuedArea,
		row().Gap(8).Child(
			removeBtn,
			secondaryButton("取消", a.closeQueuedEdit).MinH(el.Dp(44)).Px(14),
			saveQueuedBtn,
		),
	)
	if a.queuedEdit.teamTaskID != "" && a.team.session.actionErr != "" {
		sheet.Child(el.Text(a.team.session.actionErr).TextSize(captionSize).TextColor(ui.danger).LineHeight(1.3))
	}
	return a.bottomSheet(cx, "queued", sheet, a.closeQueuedEdit)
}

const pairSplitWidth = 860

func (a *client) renderPair(cx *el.Context, root *el.DivEl) {
	width, vh := a.usableSize(cx)
	inWorkspace := a.usesWorkspaceShell(width)
	paneW := width
	if inWorkspace {
		paneW = a.detailPaneWidth(cx)
	}
	split := (!inWorkspace && width >= pairSplitWidth) || (inWorkspace && paneW >= 640)
	vhInt := int(vh)
	editingPair := cx.FocusWithin("pair-manual")
	// Keep manual pairing inputs visible when the soft keyboard shrinks the
	// viewport; otherwise ScrollY culling hides the editor and Gio closes IME.
	compactIME := !split && editingPair && vh > 0 && vh < 560
	if editingPair && (!a.pairInputFocused || (vhInt > 0 && vhInt < a.lastViewportH)) {
		a.pairScrollSeq++
	}
	a.pairInputFocused = editingPair
	a.lastViewportH = vhInt

	if inWorkspace {
		statusRefresh := row().Name("刷新连接状态").Gap(6).H(el.Dp(38)).Px(12).Rounded(10).NoShrink().
			Bg(ui.subtle).
			Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
			OnClick(a.checkDevices).
			Child(
				assets.Lucide(cx, "refresh-cw", 15, ui.ink),
				el.Text("刷新状态").TextSize(captionSize+1).Medium().TextColor(ui.ink),
			)
		root.Child(tabletDetailHeader(
			a.sidebarToggleButton(cx),
			el.Div().Grow().W(el.Dp(0)).Gap(1).Child(
				el.Text("电脑连接").Bold().TextSize(navTitleSize).TextColor(ui.ink).MaxLines(1),
				el.Text("管理已配对的桌面端或添加新设备").TextSize(microSize).TextColor(ui.muted).MaxLines(1),
			),
			statusRefresh,
		))
	} else if a.device.ID != "" {
		root.Child(a.navBar(cx, "电脑连接", func() {
			if !a.busy {
				a.finishBack()
			}
		}, nil, subtleIconButton(cx, "sun-moon", "切换深浅外观", a.toggleTheme)))
	}
	panel := body("pair").Gap(16)
	// Keep the manual form independent of discovery results and keyboard height.
	left := panel
	if inWorkspace {
		padX := a.detailInsetX(cx, devicesReadingMaxW, 24)
		if split {
			panel = el.Div().Grow().H(el.Dp(0)).Px(padX).Pt(20).Gap(18)
			left = el.Div().ID("pair-devices").W(el.Dp(0)).Grow().HFull().ScrollY().Gap(16).Pb(24)
		} else {
			panel = body("pair").Px(padX).Pt(18).Pb(28).Gap(16)
			left = panel
		}
	} else if split {
		topPad := max(float32(20), min(float32(96), (vh-560)/2))
		panel = el.Div().Grow().H(el.Dp(0)).Px(28).Pt(topPad).Gap(22)
		left = el.Div().ID("pair-devices").W(el.Dp(0)).Grow().HFull().ScrollY().Gap(18).Pb(24)
	}
	if !split && a.pairScrollSeq > 0 {
		panel.ScrollToEndOn(a.pairScrollSeq)
	}
	if split && a.device.ID == "" {
		panel.Child(row().Gap(16).Hidden(editingPair && vh < 460).Child(brandBadge(cx, 54),
			el.Div().Grow().W(el.Dp(0)).Gap(5).Child(
				el.Text("连接到你的电脑").Bold().TextSize(26).TextColor(ui.ink),
				el.Text("在电脑端打开 OneCatch 的「设置 → 手机连接」，生成一次性配对码。").TextSize(subSize).TextColor(ui.muted)),
			subtleIconButton(cx, "sun-moon", "切换深浅外观", a.toggleTheme)))
	} else if a.device.ID == "" {
		panel.Pt(20)
		hero := el.Div().Gap(14).Pb(2).Hidden(compactIME).Child(
			row().Gap(12).Child(
				brandBadge(cx, 38),
				el.Div().Grow().Gap(2).Child(
					el.Text("OneCatch").Bold().TextSize(brandSize).TextColor(ui.ink),
					el.Text("桌面 Agent 移动伴侣").TextSize(captionSize).TextColor(ui.muted),
				),
				subtleIconButton(cx, "sun-moon", "切换深浅外观", a.toggleTheme),
			),
			el.Div().Pt(4).Gap(6).Child(
				el.Text("连接到你的电脑").Bold().TextSize(headingSize).TextColor(ui.ink),
				note("让手机和电脑处于同一 Wi-Fi，在电脑端「设置 → 手机连接」中开启并获取配对码。"),
			),
		)
		panel.Child(hero)
	}
	errSlot := el.Div().Hidden(a.problem == "")
	if a.problem != "" {
		errSlot.Child(a.errorBanner(cx))
	}
	panel.Child(errSlot)

	if len(a.devices) > 0 {
		deviceCard := card().P(0).Gap(0)
		for i, d := range a.devices {
			d := d
			if i > 0 {
				deviceCard.Child(rule())
			}
			active := d.ID == a.device.ID
			iconBg, iconFg := ui.subtle, ui.muted
			if active {
				iconBg, iconFg = ui.accentSoft, ui.accentInk
			}
			address := row().Gap(6).Child(
				el.Text(strings.TrimPrefix(d.BaseURL, "https://")).Mono().TextSize(captionSize).MaxLines(1).TextColor(ui.muted).Grow().W(el.Dp(0)),
			)
			if active {
				address.Child(el.Text("当前选中").NoShrink().TextSize(microSize).Medium().TextColor(ui.accentInk))
			}
			item := row().Gap(10).Px(12).Py(13).
				Active(func(s *el.Style) { s.Bg(ui.subtle) }).
				OnClick(func() {
					if !a.busy {
						a.selectHost(d)
					}
				}).
				Child(
					el.Div().W(el.Dp(36)).H(el.Dp(36)).NoShrink().Rounded(10).Center().Bg(iconBg).Child(
						assets.Lucide(cx, "monitor", 18, iconFg),
					),
					el.Div().Grow().W(el.Dp(0)).Gap(3).Child(
						row().Gap(6).Child(
							el.Text(d.Name).Bold().TextSize(taskTitleSize).MaxLines(1).TextColor(ui.ink).Grow().W(el.Dp(0)),
							a.deviceStatuses[d.ID].badge(),
						),
						address,
					),
				)
			deviceCard.Child(item)
		}
		header := row().Child(sectionLabel("已配对电脑"), el.Div().Grow())
		if !inWorkspace {
			header.Child(subtleIconButton(cx, "refresh-cw", "刷新连接状态", a.checkDevices))
		}
		left.Child(el.Div().Gap(8).Hidden(compactIME).Child(header, deviceCard))
	}

	// Add / pair new desktop section (keep stable sibling structure via Hidden
	// so focused inputs keep their Keel state keys when IME shrinks the viewport).
	addSection := el.Div().ID("pair-add").Gap(12)
	if !split && len(a.devices) > 0 {
		addSection.Child(el.Div().Hidden(compactIME).Child(sectionLabel("添加新电脑")))
	}

	discoverCard := card().Gap(12).Hidden(compactIME)
	discoverCard.Child(
		el.Div().Gap(3).Child(
			el.Text("局域网发现").Bold().TextSize(taskTitleSize).TextColor(ui.ink),
			note("自动扫描同一 Wi-Fi 下的 OneCatch 电脑"),
		),
	)
	searchLabel := "查找附近的电脑"
	searchIcon := "search"
	if a.searching {
		searchLabel = "正在查找…"
		searchIcon = "loader-circle"
	}
	discoverCard.Child(softButton(cx, searchIcon, searchLabel, a.discover))
	if len(a.nearby) > 0 {
		foundList := el.Div().Rounded(12).Bg(ui.canvas).Border(1, ui.seam)
		for i, candidate := range a.nearby {
			if len(candidate.Addresses) == 0 {
				continue
			}
			addr := candidate.Addresses[0]
			if i > 0 {
				foundList.Child(rule())
			}
			foundList.Child(
				row().Gap(10).Px(12).MinH(el.Dp(52)).
					Active(func(s *el.Style) { s.Bg(ui.subtle) }).
					OnClick(func() {
						if !a.busy {
							a.address = addr
							a.nearby = nil
							a.problem = ""
						}
					}).
					Child(
						assets.Lucide(cx, "monitor", 17, ui.accentInk),
						el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
							el.Text(candidate.Name).MaxLines(1).Medium().TextSize(subSize).TextColor(ui.ink),
							el.Text(addr).Mono().MaxLines(1).TextSize(captionSize).TextColor(ui.muted),
						),
						el.Div().Px(10).Py(4).Rounded(8).Bg(ui.accentSoft).Child(
							el.Text("填入").TextSize(captionSize).Medium().TextColor(ui.accentInk),
						),
					),
			)
		}
		discoverCard.Child(foundList)
	}
	if split {
		discoverCard.P(20).Gap(16)
		if len(a.devices) == 0 {
			discoverCard.Child(rule(), row().Gap(10).Child(assets.Lucide(cx, "monitor", 18, ui.muted),
				el.Text("找不到电脑？请确认两台设备连接同一 Wi-Fi，或在右侧手动输入地址。").Grow().W(el.Dp(0)).TextSize(subSize).TextColor(ui.muted).LineHeight(1.5)))
		}
		left.Child(discoverCard)
		addSection.Grow().W(el.Dp(0)).HFull().ScrollY().Pb(20)
	} else {
		addSection.Child(discoverCard)
	}

	codeInput := a.styledInput(cx, "code", "一次性配对码", "输入 8 位配对码", &a.code, a.busy).OnSubmit(func(string) { a.pair() })
	if strings.TrimSpace(a.code) != "" {
		codeInput.Mono()
	}
	pairCard := card().ID("pair-manual").Gap(14).Child(
		el.Text("手动配对").Bold().TextSize(taskTitleSize).TextColor(ui.ink),
		el.Div().Gap(6).Child(
			el.Text("电脑地址").TextSize(subSize).Medium().TextColor(ui.muted),
			a.styledInput(cx, "address", "电脑地址", "192.168.1.10:9232", &a.address, a.busy).Mono(),
		),
		el.Div().Gap(6).Child(
			el.Text("一次性配对码").TextSize(subSize).Medium().TextColor(ui.muted),
			codeInput,
		),
	)
	label := "配对并连接"
	if a.busy && !a.searching {
		label = "正在连接…"
	}
	pairBtn := primaryButton(label, nil, a.busy)
	a.attachReliableTap(cx, "pair-submit", pairBtn, a.busy, a.pair)
	pairCard.Child(
		pairBtn,
		row().Gap(7).Pt(2).Child(
			assets.Lucide(cx, "shield-check", 15, ui.success),
			el.Text("请核对电脑地址 · 配对码 10 分钟内有效").Grow().TextSize(captionSize).TextColor(ui.muted),
		),
	)
	addSection.Child(pairCard)
	if split {
		pairCard.P(20).Gap(16)
		if vh < 460 {
			pairCard.P(14).Gap(10)
			if editingPair && a.pairScrollSeq > 0 {
				addSection.ScrollToEndOn(a.pairScrollSeq)
			}
		}
		panel.Child(el.Div().Row().Grow().H(el.Dp(0)).Gap(20).Child(left, addSection))
	} else {
		panel.Child(addSection, el.Div().H(el.Dp(12)))
	}
	root.Child(panel)
}

func title(r mobile.RunView) string {
	return strings.TrimSpace(cmp.Or(r.Title, r.Prompt, "未命名任务"))
}

func statusMeta(s string) (label string, fg color.NRGBA, glyph string) {
	switch s {
	case "running":
		return "运行中", ui.accentInk, "session-running"
	case "succeeded", "completed":
		return "已完成", ui.success, "session-done"
	case "failed":
		return "失败", ui.danger, "session-failed"
	case "cancelled", "interrupted":
		return "已中断", ui.muted, "session-stopped"
	case "paused":
		return "已暂停", ui.warning, "session-paused"
	case "queued", "pending":
		return "排队中", ui.muted, "clock"
	case "ready":
		return "待运行", ui.muted, "clock"
	}
	return cmp.Or(s, "未知状态"), ui.muted, "ellipsis"
}

func sessionLocation(r mobile.RunView) (string, string) {
	switch {
	case r.Worktree != nil && r.Worktree.Unavailable:
		return "git-fork", "已清理"
	case r.Worktree == nil || r.Worktree.Main:
		return "folder", "项目目录"
	default:
		return "git-fork", "Worktree"
	}
}

func sessionCategory(r mobile.RunView) string {
	return tasklabels.Resolve(tasks.Task{Category: r.Category, Title: r.Title, Prompt: r.Prompt, Worktree: r.Worktree})
}

func (a *client) inboxRow(cx *el.Context, r mobile.RunView, now time.Time) el.Element {
	icon, location := sessionLocation(r)
	locationColor := ui.muted
	if r.Worktree != nil && !r.Worktree.Main && !r.Worktree.Unavailable {
		locationColor = ui.accentInk
	}
	categoryID := sessionCategory(r)
	category := tasklabels.Label(categoryID)
	selected := a.page == conversation && !a.detailSlide.active && conversationKey(r) != "" && conversationKey(r) == conversationKey(a.run)
	if selected && !a.opening {
		r.Status = a.run.Status
		r.UpdatedAt = runActivity(a.run)
	}
	status, fg, glyph := statusMeta(r.Status)
	width := a.inboxWidth(cx)
	windowW, _ := a.usableSize(cx)
	wide := a.usesWorkspaceShell(windowW)
	stamp := formatActivityStamp(runActivity(r), now)
	if wide {
		if date, clock, ok := strings.Cut(stamp, " "); ok {
			if date == "今天" {
				stamp = clock
			} else if width < 290 {
				stamp = date
			}
		}
	} else if width < 360 {
		if date, clock, ok := strings.Cut(stamp, " "); ok {
			if date == "今天" {
				stamp = clock
			} else {
				stamp = date
			}
		}
	}
	label := strings.Join([]string{title(r), agentName(string(r.Runtime)), category, location, status}, " · ")

	// Align the mark and status with the two lines of text. The row's
	// accessible name retains the full state even when only the glyph is shown.
	box, mark, size, bg := float32(28), float32(17), float32(16), ui.subtle
	if wide {
		box, mark, size = 26, 19, 15
		if !selected {
			bg = ui.surface
		}
	}
	agent := el.Div().W(el.Dp(box+2)).NoShrink().Items(el.Center).Gap(2).Child(
		el.Div().Size(el.Dp(box)).NoShrink().Rounded(8).Bg(bg).Center().Child(runtimeMark(cx, string(r.Runtime), mark)),
		el.Div().Size(el.Dp(size)).NoShrink().Role("status").Name(status).Center().Child(assets.Lucide(cx, glyph, size, fg)),
	)

	if wide {
		// Keep the state and agent aligned with the two text baselines. A
		// standard project directory is already identified by its section.
		subtitle := category
		if categoryID == "other" {
			subtitle = agentName(string(r.Runtime))
		}
		if r.Worktree != nil && (!r.Worktree.Main || r.Worktree.Unavailable) {
			subtitle += " · " + location
		}
		meta := row().Gap(6).Child(
			el.Text(subtitle).TextSize(captionSize).TextColor(locationColor).MaxLines(1).Grow().W(el.Dp(0)),
		)
		if stamp != "" {
			meta.Child(el.Text(stamp).TextSize(captionSize).TextColor(ui.muted).MaxLines(1).NoShrink())
		}
		weight := font.Normal
		if selected {
			weight = font.SemiBold
		}
		main := row().Grow().W(el.Dp(0)).MinH(el.Dp(52)).Gap(10).Name(label).
			OnClick(func() { a.selectSession(r) }).Child(
			agent,
			el.Div().Grow().W(el.Dp(0)).Gap(3).Child(
				el.Text(title(r)).Weight(weight).MaxLines(1).TextSize(bodySize).TextColor(ui.ink),
				meta,
			),
		)
		more := el.Div().Name("更多操作 " + title(r)).Size(el.Dp(44)).NoShrink().Rounded(22).Center().
			Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
			OnClick(func() { a.openRunMenu(r, false) }).
			Child(tabletIcon(cx, "ellipsis", 18, ui.muted))
		item := row().Gap(1).Pl(12).Pr(2).Py(5).Rounded(15).
			Active(func(s *el.Style) { s.Bg(ui.subtleHover) })
		if selected {
			item.Bg(ui.accentSoft)
		}
		return item.Child(main, more)
	}

	gap := float32(9)
	if width < 360 {
		gap = 6
	}
	meta := row().Gap(gap).Child(
		el.Div().Px(5).Py(1).Rounded(4).Bg(ui.subtle).NoShrink().Child(
			el.Text(category).Medium().TextSize(microSize).TextColor(ui.muted)),
		row().Gap(4).NoShrink().Child(assets.Lucide(cx, icon, 12, locationColor), el.Text(location).TextSize(microSize).TextColor(locationColor)),
	)
	main := row().Grow().W(el.Dp(0)).Gap(10).Name(label).OnClick(func() { a.selectSession(r) }).Child(
		agent,
		el.Div().Grow().W(el.Dp(0)).Gap(5).Child(
			el.Text(title(r)).Medium().MaxLines(1).TextSize(taskTitleSize).TextColor(ui.ink),
			meta,
		),
	)
	more := el.Div().Name("更多操作 "+title(r)).NoShrink().Items(el.End).Gap(3).MinW(el.Dp(36)).MinH(el.Dp(44)).Justify(el.Center).Rounded(8).
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).OnClick(func() { a.openRunMenu(r, false) }).
		Child(assets.Lucide(cx, "ellipsis", 17, ui.muted), el.Text(stamp).TextSize(microSize).TextColor(ui.faint))
	item := row().Gap(6).Px(12).Py(8).Active(func(s *el.Style) { s.Bg(ui.subtle) })
	return item.Child(main, more)
}

func (a *client) projectName(id string) string {
	for _, p := range a.host.Projects {
		if p.ID != id {
			continue
		}
		if name := strings.TrimSpace(p.Name); name != "" && name != id {
			return name
		}
		if base := path.Base(strings.ReplaceAll(p.Path, "\\", "/")); base != "." && base != "/" && base != id {
			return base
		}
		// Older workers may expose a manually named mapping with only an ID.
		if p.Name == "" && len(id) <= 24 && !strings.ContainsAny(id, "0123456789-_/") && id != "" {
			return id
		}
	}
	if id == "" {
		return "其他项目"
	}
	return cmp.Or(a.prefs.ProjectNames[a.device.ID][id], "未命名项目")
}

func runActivity(r mobile.RunView) time.Time {
	best := r.StartedAt
	if r.UpdatedAt.After(best) {
		best = r.UpdatedAt
	}
	if r.FinishedAt != nil && r.FinishedAt.After(best) {
		best = *r.FinishedAt
	}
	for _, e := range r.Events {
		if e.At.After(best) {
			best = e.At
		}
	}
	for _, q := range r.Queued {
		if q.CreatedAt.After(best) {
			best = q.CreatedAt
		}
	}
	return best
}

func formatActivityStamp(at, now time.Time) string {
	if at.IsZero() {
		return ""
	}
	local := at.Local()
	nowLocal := now.Local()
	ly, lm, ld := local.Date()
	ny, nm, nd := nowLocal.Date()
	if ly == ny && lm == nm && ld == nd {
		return "今天 " + local.Format("15:04")
	}
	yesterday := nowLocal.AddDate(0, 0, -1)
	yy, ym, yd := yesterday.Date()
	if ly == yy && lm == ym && ld == yd {
		return "昨天 " + local.Format("15:04")
	}
	if ly == ny {
		return local.Format("01/02 15:04")
	}
	return local.Format("2006/01/02")
}

func compareRunActivityDesc(a, b mobile.RunView) int {
	if c := runActivity(b).Compare(runActivity(a)); c != 0 {
		return c
	}
	return b.StartedAt.Compare(a.StartedAt)
}

type projectGroup struct {
	id     string
	name   string
	latest time.Time
	runs   []mobile.RunView
}

// projectGroups mirrors desktop sidebar ordering: sessions inside each project
// sort by most recent activity, and projects sort by their latest session.
func (a *client) projectGroups() []projectGroup {
	byID := map[string]*projectGroup{}
	var order []string
	for _, p := range a.host.Projects {
		if _, exists := byID[p.ID]; exists {
			continue
		}
		byID[p.ID] = &projectGroup{id: p.ID, name: a.projectName(p.ID)}
		order = append(order, p.ID)
	}
	for _, r := range a.host.Runs {
		g := byID[r.WorkspaceID]
		if g == nil {
			g = &projectGroup{id: r.WorkspaceID, name: a.projectName(r.WorkspaceID)}
			byID[r.WorkspaceID] = g
			order = append(order, r.WorkspaceID)
		}
		g.runs = append(g.runs, r)
		if at := runActivity(r); at.After(g.latest) {
			g.latest = at
		}
	}
	groups := make([]projectGroup, 0, len(order))
	for _, id := range order {
		g := byID[id]
		if len(g.runs) == 0 {
			continue
		}
		slices.SortStableFunc(g.runs, compareRunActivityDesc)
		groups = append(groups, *g)
	}
	slices.SortStableFunc(groups, func(a, b projectGroup) int {
		return b.latest.Compare(a.latest)
	})
	return groups
}

func (a *client) orderedProjects() []worker.WorkspaceMapping {
	if len(a.host.Projects) == 0 {
		return nil
	}
	activity := map[string]time.Time{}
	for _, r := range a.host.Runs {
		if at := runActivity(r); at.After(activity[r.WorkspaceID]) {
			activity[r.WorkspaceID] = at
		}
	}
	projects := slices.Clone(a.host.Projects)
	slices.SortStableFunc(projects, func(left, right worker.WorkspaceMapping) int {
		return activity[right.ID].Compare(activity[left.ID])
	})
	return projects
}

const projectPageSize = 10

func (a *client) renderInbox(cx *el.Context, root *el.DivEl) {
	width := a.inboxWidth(cx)
	windowWidth, _ := a.usableSize(cx)
	wide := a.usesWorkspaceShell(windowWidth)
	foreground := a.page == inbox || wide
	busy := a.page == inbox && (a.busy || a.syncing && a.pollFailures == 0)
	if wide {
		busy = a.sidebarSyncing || (a.page == inbox && (a.busy || a.syncing && a.pollFailures == 0))
	}
	refreshFn := a.refresh
	if wide {
		refreshFn = a.refreshSidebar
	}
	// On phone, inbox owns a.problem. On iPad split view, only show sidebar
	// refresh errors in the sidebar; compose/empty-workspace panes show a.problem
	// in the detail area so the same error is never duplicated side-by-side.
	sidebarErr := ""
	dismissSidebarErr := func() { a.sidebarProblem = "" }
	if !wide {
		if a.page == inbox && a.problem != "" {
			sidebarErr = a.problem
			dismissSidebarErr = func() { a.problem = "" }
		}
	} else if a.sidebarProblem != "" {
		sidebarErr = a.sidebarProblem
	}
	problem := sidebarErr != ""
	if wide {
		root.Child(el.Div().Px(12).Pt(10).Pb(4).NoShrink().Bg(ui.subtle).Child(a.modeSwitcher(cx, true)))
		sidebarTitle := row().Grow().W(el.Dp(0)).MinH(el.Dp(40)).Rounded(12).Px(8).Child(
			el.Text("工作台").TextSize(20).Bold().TextColor(ui.ink).MaxLines(1),
		)
		if a.page != inbox {
			sidebarTitle.Name("回到工作区").
				Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
				OnClick(func() {
					if !a.busy {
						a.navigate(inbox)
					}
				})
		}
		topBar := row().Gap(2).Pl(14).Pr(12).MinH(el.Dp(48)).NoShrink().Bg(ui.subtle).Child(
			sidebarTitle,
		)
		if projects := a.orderedProjects(); len(projects) > 0 {
			topBar.Child(toolbarIconButton(cx, "square-pen", "新建任务", a.page == compose || a.page == inbox, func() {
				if !a.busy {
					a.openOrFocusCompose("")
				}
			}))
		}
		root.Child(topBar)
	} else {
		dot := ui.success
		if problem || busy || a.pollFailures > 0 {
			dot = ui.muted
		}
		root.Child(a.phoneTopChrome(cx, dot, busy && !a.inboxPull.motion.refreshing, a.refresh))
	}

	contentWrap := el.Div().Grow().H(el.Dp(0))
	listID := "tasks-" + a.device.ID
	offset, viewport, content := cx.ScrollState(listID)
	limit := content - viewport
	bottom := float32(110)
	if wide {
		bottom = 20
	}
	list := body(listID).Pt(4).Pb(bottom).Gap(16)
	if wide {
		list.Px(10).Pt(2).Gap(14)
	}
	if !foreground || (viewport == 0 && a.inboxOffset > 0) {
		list.ScrollOffset(0, a.inboxOffset)
	} else {
		a.inboxOffset = offset
	}
	if foreground {
		atEnd := offset > 0 && limit > 0 && offset >= limit-0.5 && !a.runMenu.open && !el.ReducedMotion()
		contentWrap.Decorate(a.inboxPull.watch(offset <= 0 && !busy && !a.runMenu.open, atEnd, refreshFn))
		if !el.ReducedMotion() {
			shift, moving := a.inboxPull.endShift(cx.Now(), offset, limit)
			if shift > 0 {
				list.Translate(0, -shift)
			}
			if moving {
				cx.Animating()
			}
		}
	}
	if problem {
		list.Child(a.errorBannerText(cx, sidebarErr, dismissSidebarErr))
	}
	groups := a.projectGroups()
	if len(groups) == 0 && !busy && !problem {
		if wide {
			titleMsg := "暂无会话"
			msg := "发起第一个任务后会显示在这里"
			if a.problem != "" || a.pollFailures > 0 {
				titleMsg = "连接中断"
				msg = cmp.Or(a.problem, reconnectNotice)
			} else if len(a.host.Projects) == 0 {
				msg = "暂无共享项目"
			}
			list.Child(
				el.Div().Mt(28).Px(12).Items(el.Center).Gap(6).Child(
					el.Text(titleMsg).Medium().TextSize(subSize).TextColor(ui.muted),
					el.Text(msg).TextSize(captionSize).TextColor(ui.faint).TextAlign(el.Center).LineHeight(1.45),
				),
			)
		} else {
			hint := "点击「新建任务」，让电脑上的 Agent 开始工作。"
			if len(a.host.Projects) == 0 {
				hint = "请先在电脑端共享项目，然后点击右上角刷新。"
			}
			list.Child(
				el.Div().Mt(36).P(24).Rounded(16).Bg(ui.surface).Border(1, ui.seam).Items(el.Center).Gap(10).Child(
					el.Div().W(el.Dp(48)).H(el.Dp(48)).Rounded(14).Bg(ui.accentSoft).Center().Child(
						assets.Lucide(cx, "message-square", 22, ui.accentInk),
					),
					el.Text("还没有任务").Bold().TextSize(navTitleSize).TextColor(ui.ink),
					el.Text(hint).TextSize(subSize).TextColor(ui.muted).TextAlign(el.Center).LineHeight(1.45),
				),
			)
		}
	}
	now := time.Now()
	for _, g := range groups {
		g := g
		collapsed := a.collapsedProjects[g.id]
		chevron := "chevron-down"
		action := "收起"
		if collapsed {
			chevron = "chevron-right"
			action = "展开"
		}
		section := el.Div().Gap(2)
		if !wide {
			section.Gap(8)
		}
		toggle := func() {
			if a.collapsedProjects == nil {
				a.collapsedProjects = map[string]bool{}
			}
			a.collapsedProjects[g.id] = !a.collapsedProjects[g.id]
			delete(a.projectLimits, g.id)
			a.savePrefs()
		}
		var header *el.DivEl
		if wide {
			header = row().Name(action+" "+g.name).Gap(7).MinH(el.Dp(44)).Pl(12).Pr(4).Rounded(12).
				Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).OnClick(toggle).
				Child(
					tabletIcon(cx, "folder", 21, ui.accentInk),
					el.Text(g.name).TextSize(subSize).Weight(font.SemiBold).TextColor(ui.muted).MaxLines(1).Grow().W(el.Dp(0)),
					el.Text(fmt.Sprint(len(g.runs))).TextSize(captionSize).TextColor(ui.muted).NoShrink(),
					tabletIcon(cx, chevron, 12, ui.muted),
				)
		} else {
			header = row().Name(action+" "+g.name).Gap(7).Px(4).Py(4).Rounded(10).
				Active(func(s *el.Style) { s.Bg(ui.subtle) }).
				OnClick(toggle).
				Child(
					assets.Lucide(cx, "folder", 14, ui.muted),
					el.Text(g.name).MaxW(el.Dp(max(72, width-180))).TextSize(subSize).Bold().TextColor(ui.ink).MaxLines(1),
					el.Div().Px(7).Py(1).Rounded(8).Bg(ui.subtle).Child(
						el.Text(fmt.Sprintf("%d", len(g.runs))).TextSize(microSize).Medium().TextColor(ui.muted),
					),
					el.Div().Grow(),
					assets.Lucide(cx, chevron, 15, ui.faint),
				)
		}
		if a.hasProject(g.id) && wide {
			addBtn := el.Div().Size(el.Dp(44)).NoShrink().Rounded(22).Center().
				Name("在 "+g.name+" 新建任务").
				Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
				OnClick(func() {
					if !a.busy {
						a.openOrFocusCompose(g.id)
					}
				}).
				Child(tabletIcon(cx, "plus", 15, ui.muted))
			section.Child(row().Gap(2).Child(
				header.Grow().W(el.Dp(0)),
				addBtn,
			))
		} else {
			section.Child(header)
		}
		if !collapsed {
			panel := el.Div().Rounded(14).Bg(ui.surface).Border(1, ui.seam)
			if wide {
				panel = el.Div().Gap(2)
			}
			limit := min(len(g.runs), max(projectPageSize, a.projectLimits[g.id]))
			for i, r := range g.runs[:limit] {
				if i > 0 && !wide {
					panel.Child(el.Div().Pl(52).Pr(12).Child(rule()))
				}
				panel.Child(a.inboxRow(cx, r, now))
			}
			if limit < len(g.runs) {
				id := g.id
				panel.Child(rule(), row().H(el.Dp(38)).Gap(4).Justify(el.Center).Name("查看更多 "+g.name).
					OnClick(func() {
						if a.projectLimits == nil {
							a.projectLimits = make(map[string]int)
						}
						a.projectLimits[id] = limit + projectPageSize
					}).Child(el.Text("查看更多").TextSize(captionSize).TextColor(ui.muted), assets.Lucide(cx, "chevron-down", 13, ui.muted)))
			}
			section.Child(panel)
		}
		list.Child(section)
	}
	if len(groups) > 0 && limit > 0 {
		last := groups[len(groups)-1]
		if !a.collapsedProjects[last.id] && len(last.runs) <= max(projectPageSize, a.projectLimits[last.id]) {
			list.Pb(max(8, bottom-32)).Child(row().H(el.Dp(16)).NoShrink().Justify(el.Center).Gap(8).Child(
				el.Div().W(el.Dp(22)).H(el.Dp(1)).Bg(ui.seam),
				el.Text("已到底").TextSize(microSize).TextColor(ui.faint),
				el.Div().W(el.Dp(22)).H(el.Dp(1)).Bg(ui.seam)))
		}
	}
	contentWrap.Child(a.inboxPull.indicator(cx, busy, a.problem != ""), list)

	if projects := a.orderedProjects(); len(projects) > 0 && !wide {
		fab := row().Name("新建任务").W(el.Dp(54)).H(el.Dp(54)).Rounded(27).Justify(el.Center).
			Bg(ui.accent).Shadow(theme.ElevationMd).
			Active(func(s *el.Style) { s.Bg(ui.accentHover) }).
			OnClick(func() {
				a.openCompose(projects[0].ID)
			}).
			Child(assets.Lucide(cx, "plus", 22, ui.onAccent))
		contentWrap.Child(el.Div().Absolute().Right(18).Bottom(20).Child(fab))
	}
	root.Child(contentWrap)
	if wide {
		dot := ui.success
		if a.problem != "" || a.pollFailures > 0 {
			dot = ui.warning
		} else if busy {
			dot = ui.accent
		}
		root.Child(a.tabletSidebarFooter(cx, dot))
	}
}

func (a *client) tabletSidebarFooter(cx *el.Context, dot color.NRGBA) el.Element {
	active := a.hostMenuOpen || a.page == pairing
	switcherBg := transparent()
	if active {
		switcherBg = ui.surface
	}
	chevron := "chevron-up"
	if a.hostMenuOpen {
		chevron = "chevron-down"
	}
	switcher := row().Grow().W(el.Dp(0)).Gap(7).MinH(el.Dp(44)).Px(10).Rounded(14).Bg(switcherBg).Name("切换电脑").
		Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).OnClick(a.toggleHostMenu).Child(
		el.Div().Size(el.Dp(8)).NoShrink().Rounded(4).Bg(dot),
		el.Text(cmp.Or(a.device.Name, "电脑连接")).MaxLines(1).Medium().TextSize(bodySize-1).TextColor(ui.ink).Grow().W(el.Dp(0)),
		assets.Lucide(cx, chevron, 13, ui.faint),
	)
	if active {
		switcher.Border(1, ui.seam)
	}
	return el.Div().NoShrink().Child(
		rule(),
		row().NoShrink().Px(10).Py(8).Gap(4).Bg(ui.subtle).Child(
			switcher,
			toolbarIconButton(cx, "chart-no-axes-column", "用量", a.page == usage, func() {
				if !a.busy {
					a.openUsage()
				}
			}),
			toolbarIconButton(cx, "sun-moon", "切换深浅外观", false, a.toggleTheme),
		),
	)
}

func (a *client) renderHostSwitcherPopover(cx *el.Context) el.Element {
	safe := a.safeInsets()
	width, height := a.usableSize(cx)
	if !a.usesWorkspaceShell(width) {
		a.closeHostMenu()
		return nil
	}

	scrim := color.NRGBA{A: 28}
	if ui.dark {
		scrim.A = 64
	}
	side := sidebarWidth(width)
	popW := min(float32(328), max(float32(276), side-20))
	listMaxH := min(float32(300), max(float32(140), height-220))

	header := row().Gap(8).Pl(14).Pr(8).Py(8).Child(
		el.Text("切换电脑").Bold().TextSize(subSize+1).TextColor(ui.ink).Grow(),
		row().W(el.Dp(34)).H(el.Dp(34)).NoShrink().Rounded(17).Justify(el.Center).
			Name("刷新连接状态").
			Active(func(s *el.Style) { s.Bg(ui.subtle) }).
			OnClick(a.checkDevices).
			Child(assets.Lucide(cx, "refresh-cw", 15, ui.muted)),
	)

	list := el.Div().ScrollY().MaxH(el.Dp(listMaxH)).Px(6).Py(6).Gap(2)
	for _, d := range a.devices {
		d := d
		current := d.ID == a.device.ID
		rowBg := transparent()
		iconBg, iconFg := ui.subtle, ui.muted
		if current {
			rowBg = ui.accentSoft
			iconBg, iconFg = ui.surface, ui.accentInk
		}
		nameRow := row().Gap(6).Child(
			el.Text(d.Name).Medium().TextSize(subSize+1).MaxLines(1).TextColor(ui.ink).Grow().W(el.Dp(0)),
		)
		if st, ok := a.deviceStatuses[d.ID]; ok || a.service != nil {
			nameRow.Child(st.badge())
		}
		item := row().Name(d.Name).Gap(10).MinH(el.Dp(52)).Px(10).Py(8).Rounded(12).Bg(rowBg).
			Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
			OnClick(func() {
				if a.busy {
					return
				}
				a.closeHostMenu()
				if d.ID != a.device.ID || a.page == pairing {
					a.selectHost(d)
				}
			}).
			Child(
				el.Div().Size(el.Dp(34)).NoShrink().Rounded(10).Center().Bg(iconBg).Child(
					assets.Lucide(cx, "monitor", 17, iconFg),
				),
				el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
					nameRow,
					el.Text(strings.TrimPrefix(d.BaseURL, "https://")).Mono().TextSize(microSize).MaxLines(1).TextColor(ui.muted),
				),
			)
		if current {
			item.Child(assets.Lucide(cx, "check", 16, ui.accentInk))
		}
		list.Child(item)
	}

	addRow := row().Name("添加新电脑").Gap(10).MinH(el.Dp(46)).Px(10).Py(8).Rounded(12).
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(func() {
			if a.busy {
				return
			}
			a.closeHostMenu()
			a.navigate(pairing)
		}).
		Child(
			el.Div().Size(el.Dp(30)).NoShrink().Rounded(9).Center().Bg(ui.accentSoft).Child(
				assets.Lucide(cx, "plus", 16, ui.accentInk),
			),
			el.Text("添加新电脑").Medium().TextSize(subSize+1).TextColor(ui.accentInk).Grow(),
			assets.Lucide(cx, "chevron-right", 15, ui.faint),
		)

	popover := el.Div().W(el.Dp(popW)).Rounded(18).Bg(ui.surface).Border(1, ui.seam).Shadow(theme.ElevationLg).Child(
		header,
		rule(),
		list,
		rule(),
		el.Div().P(6).Child(addRow),
	)

	// Anchor right above the sidebar's bottom host switcher pill using
	// non-overlapping click-to-dismiss gutters so tapping non-interactive labels
	// inside the popover never falls through to the backdrop.
	topGutter := el.Div().Grow().WFull().Name("关闭切换电脑菜单").OnClick(a.closeHostMenu)
	leftGutter := el.Div().W(el.Dp(10)).NoShrink().OnClick(a.closeHostMenu)
	rightGutter := el.Div().Grow().W(el.Dp(0)).OnClick(a.closeHostMenu)
	midRow := el.Div().Row().WFull().Items(el.Stretch).Child(leftGutter, popover, rightGutter)
	botGutter := el.Div().H(el.Dp(66)).WFull().NoShrink().OnClick(a.closeHostMenu)
	stage := el.Div().Absolute().Top(safe.Top).Bottom(safe.Bottom).Left(safe.Left).Right(safe.Right).
		Child(topGutter, midRow, botGutter)
	return el.Div().Absolute().Top(0).Bottom(0).Left(0).Right(0).Bg(scrim).Child(stage)
}

func (a *client) runtimes() []string {
	var names []string
	for name, enabled := range a.host.Runtimes {
		if enabled {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}
