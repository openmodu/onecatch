package mobile

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/domain/harnesses"
)

func effortDisplayLabel(value string) string {
	labels := map[string]string{
		"none":    "无",
		"off":     "关闭",
		"minimal": "最小",
		"low":     "轻度",
		"medium":  "中等",
		"high":    "高",
		"xhigh":   "极高",
		"max":     "最大",
		"ultra":   "Ultra（多 Agent）",
	}
	if v := labels[strings.ToLower(strings.TrimSpace(value))]; v != "" {
		return v
	}
	if strings.TrimSpace(value) == "" {
		return "跟随默认"
	}
	return value
}

func effortDescription(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "off", "none":
		return "关闭深度思考，响应最快"
	case "minimal":
		return "极简推理，适合轻量问答"
	case "low":
		return "轻度思考，兼顾速度与准确度"
	case "medium":
		return "均衡思考深度，日常开发推荐"
	case "high":
		return "深度推理，适合复杂排查与架构修改"
	case "xhigh":
		return "超高强度推理，处理高难度问题"
	case "max":
		return "最大思考预算，全面严谨分析"
	case "ultra":
		return "多 Agent 协同深度推理"
	default:
		return "使用电脑端默认推理强度"
	}
}

func (a *client) availableComposeEfforts() []string {
	if a.model != "" {
		for _, m := range a.composeOpts.Models {
			if m.Model == a.model && len(m.Efforts) > 0 {
				return m.Efforts
			}
		}
	}
	if len(a.composeOpts.Efforts) > 0 {
		return a.composeOpts.Efforts
	}
	if cap, ok := harnesses.Find(a.harness); ok {
		return cap.Efforts
	}
	return nil
}

func (a *client) composeModelDisplay() string {
	if strings.TrimSpace(a.model) != "" {
		for _, m := range a.composeOpts.Models {
			if m.Model == a.model {
				return cmp.Or(m.DisplayName, m.Model)
			}
		}
		return a.model
	}
	if a.composeOpts.DefaultModel != "" {
		for _, m := range a.composeOpts.Models {
			if m.Model == a.composeOpts.DefaultModel {
				return cmp.Or(m.DisplayName, m.Model) + "（默认）"
			}
		}
		return a.composeOpts.DefaultModel + "（默认）"
	}
	return "默认模型"
}

func (a *client) composeEffortDisplay() string {
	if strings.TrimSpace(a.reasoningEffort) != "" {
		return effortDisplayLabel(a.reasoningEffort)
	}
	if a.composeOpts.DefaultEffort != "" {
		return effortDisplayLabel(a.composeOpts.DefaultEffort) + "（默认）"
	}
	return "默认"
}

func (a *client) composeWorktreeDisplay() string {
	switch a.worktreeMode {
	case "new":
		if a.composeOpts.CurrentBranch != "" {
			return "新建 Worktree（基于 " + a.composeOpts.CurrentBranch + "）"
		}
		return "新建 Worktree"
	case "project":
		if a.worktreeBranch != "" {
			return "项目目录 · " + a.worktreeBranch
		}
		if a.composeOpts.CurrentBranch != "" {
			return "项目目录 · " + a.composeOpts.CurrentBranch
		}
		return "项目目录"
	case "existing":
		for _, wt := range a.composeOpts.Worktrees {
			if wt.ContextID == a.worktreeID {
				name := wt.Branch
				if name == "" {
					name = filepath.Base(wt.Root)
				}
				if wt.Main {
					return name + " · 主目录"
				}
				return "Worktree · " + name
			}
		}
		return "已有 Worktree"
	default:
		if a.worktreeBranch != "" {
			return "分支 · " + a.worktreeBranch
		}
		if a.composeOpts.AutoWorktree && !a.projectReadOnly() {
			return "跟随项目（新建 Worktree）"
		}
		if a.composeOpts.CurrentBranch != "" {
			return "跟随项目（" + a.composeOpts.CurrentBranch + "）"
		}
		return "跟随项目设置"
	}
}

func (a *client) selectComposeProject(id string) {
	if a.project == id {
		a.composePicker = composePickerNone
		return
	}
	a.project = id
	a.worktreeMode = ""
	a.worktreeID = ""
	a.worktreeBranch = ""
	a.composePicker = composePickerNone
	a.loadComposeOptions()
}

func (a *client) selectComposeAgent(name string) {
	if a.harness == name {
		a.composePicker = composePickerNone
		return
	}
	a.harness = name
	a.model = ""
	a.reasoningEffort = ""
	a.composePicker = composePickerNone
	if name != "" && a.prefs.LastHarness != name {
		a.prefs.LastHarness = name
		a.savePrefs()
	}
	a.loadComposeOptions()
}

func composeDropdownRow(cx *el.Context, name, label, value string, leading el.Element, fn func()) el.Element {
	return row().Name(name).Gap(10).MinH(el.Dp(50)).Px(14).Py(10).
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(fn).
		Child(
			el.Div().W(el.Dp(26)).H(el.Dp(26)).NoShrink().Rounded(8).Bg(ui.subtle).Center().Child(leading),
			el.Text(label).TextSize(subSize).Medium().TextColor(ui.muted).NoShrink(),
			el.Div().Grow().W(el.Dp(0)).Items(el.End).Child(
				el.Text(value).TextSize(subSize).Medium().TextColor(ui.ink).MaxLines(1),
			),
			assets.Lucide(cx, "chevron-down", 15, ui.faint),
		)
}

func composeInlinePill(cx *el.Context, name, value string, leading el.Element, accent bool, fn func()) *el.DivEl {
	bg, border, fg := ui.canvas, ui.seam, ui.ink
	if accent {
		bg, border, fg = ui.accentSoft, ui.accentBorder, ui.accentInk
	}
	pill := row().Name(name).Gap(6).H(el.Dp(32)).Px(10).Rounded(9).NoShrink().
		Bg(bg).Border(1, border).
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(fn)
	if leading != nil {
		pill.Child(leading)
	}
	pill.Child(
		el.Text(value).TextSize(captionSize).Medium().TextColor(fg).MaxLines(1).MaxW(el.Dp(180)),
		assets.Lucide(cx, "chevron-down", 12, ui.faint),
	)
	return pill
}

func (a *client) renderCompose(cx *el.Context, root *el.DivEl) {
	vw, vh := a.usableSize(cx)
	wide := a.usesWorkspaceShell(vw)
	editingPrompt := cx.FocusWithin("compose-prompt")
	// Collapse the settings card into a compact 1-line summary bar while typing
	// with the soft keyboard open so the prompt TextArea stays comfortable and never blurs.
	compactIME := editingPrompt && vh > 0 && vh < 560

	hostPill := row().Gap(5).Px(10).H(el.Dp(32)).Rounded(16).Bg(ui.surface).Border(1, ui.seam).NoShrink().Child(
		el.Div().W(el.Dp(6)).H(el.Dp(6)).Rounded(3).Bg(ui.success),
		el.Text(a.device.Name).TextSize(captionSize).Medium().TextColor(ui.muted).MaxLines(1),
	)

	if wide {
		a.renderTabletCompose(cx, root, vh, editingPrompt)
		return
	}

	root.Child(a.navBar(cx, "新建任务", func() {
		if !a.busy {
			a.finishBack()
		}
	}, nil, hostPill))

	form := body("new").Pt(4).Gap(12)
	errSlot := el.Div().Hidden(a.problem == "")
	if a.problem != "" {
		errSlot.Child(a.errorBanner(cx))
	}
	form.Child(errSlot)

	efforts := a.availableComposeEfforts()
	hasEfforts := len(efforts) > 0

	// Compact 1-line summary bar when IME shrinks the viewport.
	summaryMeta := a.projectName(a.project) + " · " + agentName(a.harness)
	if a.reasoningEffort != "" {
		summaryMeta += " · " + effortDisplayLabel(a.reasoningEffort)
	}
	summaryBar := row().Gap(8).Px(14).Py(10).Rounded(14).Bg(ui.surface).Border(1, ui.seam).Hidden(!compactIME).Child(
		runtimeMark(cx, a.harness, 16),
		el.Text(summaryMeta).TextSize(subSize).Medium().TextColor(ui.ink).MaxLines(1).Grow().W(el.Dp(0)),
		el.Text(a.composeWorktreeDisplay()).TextSize(microSize).TextColor(ui.muted).MaxLines(1),
	)

	// Main structured dropdown configuration card.
	configCard := el.Div().Rounded(16).Bg(ui.surface).Border(1, ui.seam).Hidden(compactIME)
	configCard.Child(
		composeDropdownRow(cx, "选择项目", "项目", a.projectName(a.project),
			assets.Lucide(cx, "folder", 14, ui.accentInk),
			func() {
				if !a.busy {
					a.composePicker = composePickerProject
				}
			},
		),
		rule(),
		composeDropdownRow(cx, "设置项目权限", "项目权限", a.accessDisplay(a.project),
			assets.Lucide(cx, "settings-2", 14, ui.accentInk),
			func() { a.openProjectAccess(a.project) }),
		rule(),
		composeDropdownRow(cx, "选择 Agent", "Agent", cmp.Or(agentName(a.harness), "请选择"),
			runtimeMark(cx, a.harness, 15),
			func() {
				if !a.busy {
					a.composePicker = composePickerAgent
				}
			},
		),
	)
	if a.harness != "" {
		configCard.Child(
			rule(),
			composeDropdownRow(cx, "选择模型", "模型", a.composeModelDisplay(),
				assets.Lucide(cx, "sparkles", 14, ui.muted),
				func() {
					if !a.busy {
						a.customModelDraft = a.model
						a.composePicker = composePickerModel
					}
				},
			),
		)
		if hasEfforts {
			configCard.Child(
				rule(),
				composeDropdownRow(cx, "选择思考等级", "思考等级", a.composeEffortDisplay(),
					assets.Lucide(cx, "brain-circuit", 14, ui.muted),
					func() {
						if !a.busy {
							a.composePicker = composePickerEffort
						}
					},
				),
			)
		}
		configCard.Child(
			rule(),
			composeDropdownRow(cx, "选择 Worktree 与分支", "Worktree", a.composeWorktreeDisplay(),
				assets.Lucide(cx, "git-fork", 14, ui.muted),
				func() {
					if !a.busy {
						a.composePicker = composePickerWorktree
					}
				},
			),
		)
	}
	form.Child(summaryBar, configCard)

	if a.harness == "" {
		form.Child(card().Gap(8).Child(
			el.Text("没有可用的 Agent").Bold().TextSize(taskTitleSize).TextColor(ui.ink),
			note("请先在电脑端配置并启用至少一个 Agent，然后返回刷新。"),
		))
		root.Child(form)
		return
	}

	areaHeight := float32(172)
	if compactIME {
		areaHeight = 132
	}
	attachLabel := "添加图片"
	if len(a.pendingImages) > 0 {
		attachLabel = fmt.Sprintf("图片 %d/%d", len(a.pendingImages), maxPendingImages)
	}
	attachBtn := row().Name("添加图片").Gap(5).Px(9).H(el.Dp(28)).Rounded(14).
		Bg(ui.subtle).Border(1, ui.seam).
		Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
		Child(
			assets.Lucide(cx, "paperclip", 13, ui.accentInk),
			el.Text(attachLabel).TextSize(microSize).Medium().TextColor(ui.accentInk),
		)
	a.attachReliableTap(cx, "compose-attach", attachBtn, a.busy, a.pickImages)
	imgStripSlot := el.Div().Pt(4).Hidden(len(a.pendingImages) == 0)
	if strip := a.renderPendingImagesStrip(cx); strip != nil {
		imgStripSlot.Child(strip)
	}
	taskInput := el.TextArea().
		ID("task").Name("任务内容").Bind(&a.draft).ReadOnly(a.busy).
		Placeholder("描述想让 Agent 完成的任务，例如排查 bug、补充测试或修改代码…").
		TextSize(bodySize).TextColor(ui.ink).
		H(el.Dp(areaHeight)).P(12).Rounded(12).Bg(ui.canvas).Border(1, ui.border).
		FocusStyle(func(s *el.Style) { s.BorderColor(ui.accent).Bg(ui.surface) })
	a.attachInputTouch(cx, taskInput, inputTouchConfig{
		id:         "task",
		multiline:  true,
		readOnly:   a.busy,
		padLeftDp:  12,
		padRightDp: 12,
		padTopDp:   12,
		fontSizeSp: bodySize,
	})
	promptCard := card().ID("compose-prompt").Gap(10).Child(
		row().Gap(6).Child(
			sectionLabel("任务内容"),
			el.Div().Grow(),
			attachBtn,
		),
		taskInput,
		imgStripSlot,
	)
	form.Child(promptCard)
	root.Child(form)

	ready := (strings.TrimSpace(a.draft) != "" || len(a.pendingImages) > 0) && !a.busy
	submitLabel := "开始任务"
	if a.busy {
		submitLabel = "正在启动…"
	}
	submitBtn := primaryButton(submitLabel, nil, !ready)
	a.attachReliableTap(cx, "compose-submit", submitBtn, a.busy, a.send)
	footer := el.Div().NoShrink().Bg(ui.canvas).Px(16).Pt(6).Pb(14).Child(submitBtn)
	root.Child(footer)
}

func (a *client) renderTabletCompose(cx *el.Context, root *el.DivEl, vh float32, editingPrompt bool) {
	compactIME := editingPrompt && vh > 0 && vh < 500
	projectBtn := composeInlinePill(cx, "选择项目", a.projectName(a.project),
		assets.Lucide(cx, "folder", 14, ui.accentInk), false,
		func() {
			if !a.busy {
				a.composePicker = composePickerProject
			}
		}).Bg(ui.surface)
	accessIconClr := ui.muted
	if a.projectReadOnly() {
		accessIconClr = ui.warning
	}
	accessBtn := composeInlinePill(cx, "设置项目权限", a.accessDisplay(a.project),
		assets.Lucide(cx, "settings-2", 13, accessIconClr), a.projectReadOnly(),
		func() { a.openProjectAccess(a.project) })

	headerCenter := row().Grow().W(el.Dp(0)).Gap(8).Child(projectBtn, accessBtn)
	root.Child(tabletDetailHeader(a.sidebarToggleButton(cx), headerCenter, nil))

	padX := a.detailInsetX(cx, composeReadingMaxW, 24)
	topSpace := max(float32(20), min(float32(120), (vh-460)/2))
	if compactIME {
		topSpace = 14
	}
	form := el.Div().ID("new").Grow().H(el.Dp(0)).ScrollY().Px(padX).Pt(topSpace).Pb(28).Gap(16)

	errSlot := el.Div().Hidden(a.problem == "")
	if a.problem != "" {
		errSlot.Child(a.errorBanner(cx))
	}
	form.Child(errSlot)

	if a.harness == "" {
		form.Child(card().Gap(8).Child(
			el.Text("没有可用的 Agent").Bold().TextSize(taskTitleSize).TextColor(ui.ink),
			note("请先在电脑端配置并启用至少一个 Agent，然后刷新列表。"),
		))
		root.Child(form)
		return
	}

	// Calm desktop-style heading above the centered composer (hidden when keyboard shrinks viewport).
	heroSlot := el.Div().Gap(10).Hidden(compactIME).Child(
		el.Div().Items(el.Center).Gap(8).Pb(4).Child(
			brandBadge(cx, 44),
			el.Text("开始一个新任务").Bold().TextSize(22).TextColor(ui.ink),
		),
	)
	// If any run is currently active, offer a subtle 1-tap pill to jump right to it.
	for _, r := range a.host.Runs {
		if r.Status != "running" {
			continue
		}
		r := r
		heroSlot.Child(
			el.Div().Items(el.Center).Child(
				row().Gap(8).Px(12).Py(7).Rounded(12).Bg(ui.surface).Border(1, ui.seam).
					Name("打开运行中任务 "+title(r)).
					Active(func(s *el.Style) { s.Bg(ui.subtle) }).
					OnClick(func() { a.selectSession(r) }).
					Child(
						el.Div().Size(el.Dp(6)).Rounded(3).Bg(ui.accent),
						el.Text("运行中").TextSize(microSize).Medium().TextColor(ui.accentInk),
						el.Text(title(r)).TextSize(captionSize).Medium().TextColor(ui.ink).MaxLines(1).MaxW(el.Dp(320)),
						assets.Lucide(cx, "chevron-right", 13, ui.faint),
					),
			),
		)
		break
	}
	form.Child(heroSlot)

	// Unified OneCatch-Desktop-style elevated Composer Card (no nested bordered box,
	// compact inline selector pills inside the bottom bar).
	areaHeight := float32(156)
	if compactIME {
		areaHeight = 96
	}
	attachIconColor, attachBg := ui.muted, transparent()
	attachCount := ""
	if len(a.pendingImages) > 0 {
		attachIconColor, attachBg = ui.accentInk, ui.accentSoft
		attachCount = fmt.Sprintf("%d", len(a.pendingImages))
	}
	attachBtn := row().Name("添加图片").Gap(4).H(el.Dp(32)).Px(9).Rounded(9).NoShrink().
		Bg(attachBg).
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		Child(assets.Lucide(cx, "paperclip", 16, attachIconColor))
	if attachCount != "" {
		attachBtn.Child(el.Text(attachCount).TextSize(microSize).Bold().TextColor(attachIconColor))
	}
	a.attachReliableTap(cx, "compose-attach", attachBtn, a.busy, a.pickImages)

	imgStripSlot := el.Div().Px(4).Pt(2).Hidden(len(a.pendingImages) == 0)
	if strip := a.renderPendingImagesStrip(cx); strip != nil {
		imgStripSlot.Child(strip)
	}
	taskInput := el.TextArea().
		ID("task").Name("任务内容").Bind(&a.draft).ReadOnly(a.busy).
		Placeholder("描述想让 Agent 完成的任务，例如排查 bug、补充测试或修改代码…").
		TextSize(bodySize).TextColor(ui.ink).
		H(el.Dp(areaHeight)).Px(8).Py(6).
		Bg(transparent()).Border(0, transparent()).
		FocusStyle(func(s *el.Style) { s.Bg(transparent()).BorderColor(transparent()) })
	a.attachInputTouch(cx, taskInput, inputTouchConfig{
		id:         "task",
		multiline:  true,
		readOnly:   a.busy,
		padLeftDp:  8,
		padRightDp: 8,
		padTopDp:   6,
		fontSizeSp: bodySize,
	})

	ready := (strings.TrimSpace(a.draft) != "" || len(a.pendingImages) > 0) && !a.busy
	submitLabel := "开始任务"
	if a.busy {
		submitLabel = "启动中…"
	}
	submitBg, submitFg := ui.accent, ui.onAccent
	if !ready {
		submitBg, submitFg = ui.subtle, ui.faint
	}
	submitBtn := row().Name("开始任务").Gap(5).H(el.Dp(36)).Px(15).Rounded(10).NoShrink().
		Bg(submitBg).
		Active(func(s *el.Style) { s.Bg(ui.accentHover) }).
		Child(
			assets.Lucide(cx, "arrow-up", 15, submitFg),
			el.Text(submitLabel).Bold().TextSize(captionSize+1).TextColor(submitFg),
		)
	a.attachReliableTap(cx, "compose-submit", submitBtn, a.busy, a.send)

	pills := row().Gap(6).Wrap().Grow().W(el.Dp(0)).Child(
		composeInlinePill(cx, "选择 Agent", cmp.Or(agentName(a.harness), "Agent"),
			runtimeMark(cx, a.harness, 14), false,
			func() {
				if !a.busy {
					a.composePicker = composePickerAgent
				}
			}),
		composeInlinePill(cx, "选择模型", a.composeModelDisplay(),
			assets.Lucide(cx, "sparkles", 13, ui.muted), false,
			func() {
				if !a.busy {
					a.customModelDraft = a.model
					a.composePicker = composePickerModel
				}
			}),
	)
	if len(a.availableComposeEfforts()) > 0 {
		pills.Child(composeInlinePill(cx, "选择思考等级", a.composeEffortDisplay(),
			assets.Lucide(cx, "brain-circuit", 13, ui.muted), false,
			func() {
				if !a.busy {
					a.composePicker = composePickerEffort
				}
			}))
	}
	pills.Child(composeInlinePill(cx, "选择 Worktree 与分支", a.composeWorktreeDisplay(),
		assets.Lucide(cx, "git-fork", 13, ui.muted), false,
		func() {
			if !a.busy {
				a.composePicker = composePickerWorktree
			}
		}))

	composerCard := el.Div().ID("compose-prompt").Rounded(18).Bg(ui.surface).Border(1, ui.border).
		Px(14).Pt(12).Pb(12).Gap(10).Child(
		imgStripSlot,
		taskInput,
		rule(),
		row().Gap(8).Items(el.End).Child(
			pills,
			row().Gap(6).NoShrink().Child(attachBtn, submitBtn),
		),
	)
	form.Child(composerCard)
	root.Child(form)
}

func (a *client) renderComposePickerSheet(cx *el.Context) el.Element {
	sheet := el.Div().Px(16).Pb(18).Gap(12)
	optionRow := func(name, titleText, subText string, icon el.Element, selected, disabled bool, fn func()) el.Element {
		bg := ui.surface
		if selected {
			bg = ui.accentSoft
		}
		titleClr := ui.ink
		if selected {
			titleClr = ui.accentInk
		} else if disabled {
			titleClr = ui.faint
		}
		r := row().Name(name).Gap(10).MinH(el.Dp(48)).Px(12).Py(9).Rounded(12).Bg(bg)
		if icon != nil {
			r.Child(el.Div().W(el.Dp(26)).H(el.Dp(26)).NoShrink().Rounded(8).Bg(ui.subtle).Center().Child(icon))
		}
		col := el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
			el.Text(titleText).TextSize(subSize).Medium().TextColor(titleClr).MaxLines(1),
		)
		if subText != "" {
			col.Child(el.Text(subText).TextSize(microSize).TextColor(ui.muted).MaxLines(1))
		}
		r.Child(col)
		if selected {
			r.Child(assets.Lucide(cx, "check", 16, ui.accentInk))
		}
		if !disabled {
			r.Active(func(s *el.Style) { s.Bg(ui.subtle) }).OnClick(fn)
		}
		return r
	}

	_, vh := cx.ViewportSize()
	listMaxH := float32(360)
	if vh > 0 {
		listMaxH = min(380, max(180, vh*0.52))
	}
	scrollList := el.Div().ScrollY().MaxH(el.Dp(listMaxH)).Gap(4)

	switch a.composePicker {
	case composePickerAccess:
		id := a.accessProject
		limit, choice := a.projectLimit(id), a.projectAccess(id)
		sheet.Child(row().Child(el.Text("项目权限").Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow(),
			subtleIconButton(cx, "x", "关闭", func() { a.composePicker = composePickerNone })))
		scrollList.Child(el.Text(a.projectName(id)).Bold().TextSize(subSize).MaxLines(1),
			note("仅影响本机在此项目中新建的任务。已有会话和电脑端设置不变。"))
		if limit == "" {
			scrollList.Child(note("暂时无法读取权限上限。请检查连接并更新电脑端，再刷新项目列表。"))
		} else {
			scrollList.Child(note("电脑允许的最高权限 · " + accessLabel(limit)))
			for _, item := range []struct{ value, title, desc, icon string }{
				{"", "跟随电脑", "使用电脑允许的最高权限", "settings-2"},
				{"read-only", "只读", "仅查看文件，不允许修改", "lock"},
				{"workspace-write", "项目内可写", "允许修改当前工作区内的文件", "shield-check"},
				{"full", "完全访问", "可访问互联网和电脑上的工作区外文件", "shield-alert"},
			} {
				disabled := item.value != "" && sandboxExceedsLimit(item.value, limit)
				desc := item.desc
				if disabled {
					desc = "电脑端限制最高权限为" + accessLabel(limit)
				}
				iconColor := ui.muted
				if item.value == "full" && !disabled {
					iconColor = ui.warning
				}
				val := item.value
				scrollList.Child(optionRow(item.title, item.title, desc, assets.Lucide(cx, item.icon, 14, iconColor), choice == val, disabled, func() { a.setProjectAccess(id, val) }))
			}
		}
		sheet.Child(scrollList)
	case composePickerRunAccess:
		r := a.accessRun
		limit := a.projectLimit(r.WorkspaceID)
		current := r.Sandbox
		if current == "" {
			current = "workspace-write"
		}
		running := r.Status == "running"
		sheet.Child(row().Child(el.Text("会话权限").Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow(),
			subtleIconButton(cx, "x", "关闭", func() { a.composePicker = composePickerNone })))
		scrollList.Child(el.Text(title(r)).Bold().TextSize(subSize).MaxLines(1),
			note("仅影响当前会话，切换后保留上下文，下一轮立即生效。"))
		if running {
			scrollList.Child(note("当前轮次正在运行，请等待完成或中断后再切换权限。"))
		} else if limit != "" && sandboxExceedsLimit(current, limit) {
			scrollList.Child(note("当前会话权限高于手机上限（" + accessLabel(limit) + "），请在电脑端放开手机权限或切换为下方权限。"))
		} else if limit != "" {
			scrollList.Child(note("当前权限 · " + runSandboxLabel(current) + "（手机上限：" + accessLabel(limit) + "）"))
		}
		for _, item := range []struct{ value, title, desc, icon string }{
			{"read-only", "只读", "仅查看文件，不允许修改", "lock"},
			{"workspace-write", "项目内可写", "允许修改当前工作区内的文件", "shield-check"},
			{"full", "完全访问", "可访问互联网和电脑上的工作区外文件", "shield-alert"},
		} {
			disabled := running || (limit != "" && sandboxExceedsLimit(item.value, limit))
			desc := item.desc
			if !running && limit != "" && sandboxExceedsLimit(item.value, limit) {
				desc = "电脑端限制最高权限为" + accessLabel(limit)
			}
			iconColor := ui.muted
			if item.value == "full" && !disabled {
				iconColor = ui.warning
			}
			val := item.value
			scrollList.Child(optionRow(item.title, item.title, desc, assets.Lucide(cx, item.icon, 14, iconColor), current == val, disabled, func() {
				a.setRunAccess(val)
			}))
		}
		sheet.Child(scrollList)
	case composePickerProject:
		sheet.Child(
			row().Child(
				el.Text("选择项目").Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow(),
				subtleIconButton(cx, "x", "关闭", func() { a.composePicker = composePickerNone }),
			),
		)
		for _, p := range a.orderedProjects() {
			p := p
			label := a.projectName(p.ID)
			selected := a.project == p.ID
			iconFg := ui.muted
			if selected {
				iconFg = ui.accentInk
			}
			scrollList.Child(optionRow(label, label, shortenPathForMobile(p.Path),
				assets.Lucide(cx, "folder", 14, iconFg), selected, false, func() {
					a.selectComposeProject(p.ID)
				}))
		}
		sheet.Child(scrollList)

	case composePickerAgent:
		sheet.Child(
			row().Child(
				el.Text("选择 Agent").Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow(),
				subtleIconButton(cx, "x", "关闭", func() { a.composePicker = composePickerNone }),
			),
		)
		for _, name := range a.runtimes() {
			name := name
			selected := a.harness == name
			desc := ""
			if cap, ok := harnesses.Find(name); ok && len(cap.Efforts) > 0 {
				desc = fmt.Sprintf("支持 %d 档思考等级", len(cap.Efforts))
			}
			scrollList.Child(optionRow(name, agentName(name), desc,
				runtimeMark(cx, name, 15), selected, false, func() {
					a.selectComposeAgent(name)
				}))
		}
		sheet.Child(scrollList)

	case composePickerModel:
		sheet.Child(
			row().Child(
				el.Text("选择模型").Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow(),
				subtleIconButton(cx, "x", "关闭", func() { a.composePicker = composePickerNone }),
			),
		)
		defSub := "使用电脑端为该 Agent 配置的默认模型"
		if a.composeOpts.DefaultModel != "" {
			defSub = "当前默认：" + a.composeOpts.DefaultModel
		}
		scrollList.Child(optionRow("默认模型", "默认模型", defSub,
			assets.Lucide(cx, "sparkles", 14, ui.muted), a.model == "", false, func() {
				a.model = ""
				if a.reasoningEffort != "" && !slices.Contains(a.availableComposeEfforts(), a.reasoningEffort) {
					a.reasoningEffort = ""
				}
				a.composePicker = composePickerNone
			}))
		for _, m := range a.composeOpts.Models {
			m := m
			label := cmp.Or(m.DisplayName, m.Model)
			sub := m.Description
			if sub == "" && label != m.Model {
				sub = m.Model
			}
			scrollList.Child(optionRow(label, label, sub,
				assets.Lucide(cx, "sparkles", 14, ui.muted), a.model == m.Model, false, func() {
					a.model = m.Model
					if a.reasoningEffort != "" && !slices.Contains(a.availableComposeEfforts(), a.reasoningEffort) {
						a.reasoningEffort = m.DefaultEffort
					}
					a.composePicker = composePickerNone
				}))
		}
		sheet.Child(scrollList)
		// Allow typing an explicit model ID when the host didn't return a catalog or user wants a specific tag.
		applyCustom := func() {
			a.model = strings.TrimSpace(a.customModelDraft)
			a.composePicker = composePickerNone
		}
		customBtn := primaryButton("使用", nil, false).MinH(el.Dp(44)).Px(14)
		a.attachReliableTap(cx, "compose-custom-model", customBtn, false, applyCustom)
		sheet.Child(
			rule(),
			el.Div().Gap(6).Child(
				sectionLabel("自定义模型 ID（可选）"),
				row().Gap(8).Child(
					a.styledInput(cx, "custom-model", "自定义模型", "例如 gpt-5.4 / claude-sonnet-4-6", &a.customModelDraft, false).
						Mono().H(el.Dp(44)).Grow().W(el.Dp(0)).OnSubmit(func(string) { applyCustom() }),
					customBtn,
				),
			),
		)

	case composePickerEffort:
		sheet.Child(
			row().Child(
				el.Text("选择思考等级").Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow(),
				subtleIconButton(cx, "x", "关闭", func() { a.composePicker = composePickerNone }),
			),
		)
		defSub := "使用电脑端默认推理强度"
		if a.composeOpts.DefaultEffort != "" {
			defSub = "当前默认：" + effortDisplayLabel(a.composeOpts.DefaultEffort)
		}
		scrollList.Child(optionRow("跟随默认", "跟随默认", defSub,
			assets.Lucide(cx, "brain-circuit", 14, ui.muted), a.reasoningEffort == "", false, func() {
				a.reasoningEffort = ""
				a.composePicker = composePickerNone
			}))
		for _, level := range a.availableComposeEfforts() {
			level := level
			lbl := effortDisplayLabel(level)
			scrollList.Child(optionRow(lbl, lbl, effortDescription(level),
				assets.Lucide(cx, "zap", 14, ui.accentInk), a.reasoningEffort == level, false, func() {
					a.reasoningEffort = level
					a.composePicker = composePickerNone
				}))
		}
		sheet.Child(scrollList)

	case composePickerWorktree:
		sheet.Child(
			row().Child(
				el.Text("Worktree 与分支").Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow(),
				subtleIconButton(cx, "x", "关闭", func() { a.composePicker = composePickerNone }),
			),
		)
		defDesc := "在项目的当前工作目录中执行"
		if a.composeOpts.AutoWorktree && !a.projectReadOnly() {
			defDesc = "每个新任务自动创建独立 Worktree"
		}
		scrollList.Child(
			optionRow("跟随项目设置", "跟随项目设置", defDesc,
				assets.Lucide(cx, "settings-2", 14, ui.muted),
				a.worktreeMode == "" && a.worktreeBranch == "", false, func() {
					a.worktreeMode, a.worktreeID, a.worktreeBranch = "", "", ""
					a.composePicker = composePickerNone
				}),
			optionRow("新建 Worktree", "新建 Worktree", "从当前分支创建独立工作目录，互不干扰",
				assets.Lucide(cx, "git-fork", 14, ui.accentInk),
				a.worktreeMode == "new", a.projectReadOnly(), func() {
					a.worktreeMode, a.worktreeID, a.worktreeBranch = "new", "", ""
					a.composePicker = composePickerNone
				}),
			optionRow("项目目录", "项目目录", "在项目主目录中执行任务",
				assets.Lucide(cx, "folder", 14, ui.muted),
				a.worktreeMode == "project" && a.worktreeBranch == "", false, func() {
					a.worktreeMode, a.worktreeID, a.worktreeBranch = "project", "", ""
					a.composePicker = composePickerNone
				}),
		)
		if len(a.composeOpts.Worktrees) > 0 {
			scrollList.Child(el.Div().Pt(6).Pb(2).Px(4).Child(sectionLabel("已有 Worktree")))
			for _, wt := range a.composeOpts.Worktrees {
				wt := wt
				lbl := wt.Branch
				if lbl == "" {
					lbl = filepath.Base(wt.Root)
				}
				if wt.Main {
					lbl += " · 主目录"
				}
				selected := a.worktreeMode == "existing" && a.worktreeID == wt.ContextID
				scrollList.Child(optionRow("wt-"+wt.ContextID, lbl, shortenPathForMobile(wt.Path),
					assets.Lucide(cx, "git-branch", 14, ui.muted), selected, wt.Unavailable, func() {
						a.worktreeMode = "existing"
						a.worktreeID = wt.ContextID
						a.worktreeBranch = ""
						a.composePicker = composePickerNone
					}))
			}
		}
		if len(a.composeOpts.Branches) > 0 && !a.projectReadOnly() {
			scrollList.Child(el.Div().Pt(6).Pb(2).Px(4).Child(sectionLabel("Git 分支")))
			for _, br := range a.composeOpts.Branches {
				br := br
				if strings.TrimSpace(br.Name) == "" {
					continue
				}
				sub := "在项目目录切换到此分支运行"
				if br.Current {
					sub = "当前检出分支"
				}
				selected := a.worktreeBranch == br.Name && a.worktreeMode == "project"
				scrollList.Child(optionRow("br-"+br.Name, br.Name, sub,
					assets.Lucide(cx, "git-branch", 14, ui.accentInk), selected, false, func() {
						a.worktreeMode = "project"
						a.worktreeID = ""
						a.worktreeBranch = br.Name
						a.composePicker = composePickerNone
					}))
			}
		}
		sheet.Child(scrollList)
	}

	return a.bottomSheet(cx, "picker", sheet, func() { a.composePicker = composePickerNone })
}
