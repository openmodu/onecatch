package mobile

import (
	"cmp"
	"fmt"
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	accessui "github.com/openmodu/onecatch/internal/app/access"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/domain/harnesses"
	access "github.com/openmodu/onecatch/internal/domain/sandbox"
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

func effortSegmentLabel(value string) string {
	labels := map[string]string{
		"":        "默认",
		"none":    "无",
		"off":     "关",
		"minimal": "极简",
		"low":     "轻",
		"medium":  "中",
		"high":    "高",
		"xhigh":   "极高",
		"max":     "最大",
		"ultra":   "Ultra",
	}
	if v, ok := labels[strings.ToLower(strings.TrimSpace(value))]; ok {
		return v
	}
	return effortDisplayLabel(value)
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

func composeSandboxShortLabel(value string) string {
	switch value {
	case "read-only":
		return "只读"
	case "full":
		return "完全访问"
	default:
		return "工作区"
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

func (a *client) composeModelShortDisplay() string {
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
				return cmp.Or(m.DisplayName, m.Model)
			}
		}
		return a.composeOpts.DefaultModel
	}
	return ""
}

func (a *client) composeModelDisplay() string {
	if strings.TrimSpace(a.model) != "" {
		return a.composeModelShortDisplay()
	}
	if name := a.composeModelShortDisplay(); name != "" {
		return name + "（默认）"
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

func (a *client) composeRuntimeSummary() string {
	parts := []string{cmp.Or(agentName(a.harness), "选择 Agent")}
	if m := a.composeModelShortDisplay(); m != "" {
		parts = append(parts, m)
	}
	if len(a.availableComposeEfforts()) > 0 {
		eff := cmp.Or(strings.TrimSpace(a.reasoningEffort), strings.TrimSpace(a.composeOpts.DefaultEffort))
		if eff != "" {
			parts = append(parts, effortSegmentLabel(eff))
		}
	}
	return strings.Join(parts, " · ")
}

func (a *client) composeWorktreePillLabel(includeBranch bool) string {
	branch := strings.TrimSpace(a.composeOpts.CurrentBranch)
	switch a.worktreeMode {
	case "new":
		if includeBranch && branch != "" {
			return branch + " · 新建 Worktree"
		}
		return "新建 Worktree"
	case "project":
		b := cmp.Or(strings.TrimSpace(a.worktreeBranch), branch)
		if b != "" {
			if includeBranch {
				return b + " · 项目目录"
			}
			return b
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
				return name + " · Worktree"
			}
		}
		return "已有 Worktree"
	default:
		if b := strings.TrimSpace(a.worktreeBranch); b != "" {
			return b
		}
		if a.composeOpts.AutoWorktree && !a.composeReadOnly() {
			if includeBranch && branch != "" {
				return branch + " · 自动 Worktree"
			}
			return "自动 Worktree"
		}
		if branch != "" {
			if includeBranch {
				return branch + " · 项目目录"
			}
			return "项目目录"
		}
		if includeBranch {
			return "跟随项目设置"
		}
		return "项目目录"
	}
}

func (a *client) composeWorktreeDisplay() string {
	return a.composeWorktreePillLabel(true)
}

// composeWorktreeVisual maps the effective execution workspace mode to a
// distinct icon and accent state so switching between project directory,
// isolated worktree, and explicit git branch gives immediate visual feedback.
func (a *client) composeWorktreeVisual() (icon string, accent bool) {
	switch a.worktreeMode {
	case "new":
		return "compose-worktree", true
	case "project":
		if strings.TrimSpace(a.worktreeBranch) != "" {
			return "compose-branch", true
		}
		return "compose-dir", false
	case "existing":
		for _, wt := range a.composeOpts.Worktrees {
			if wt.ContextID == a.worktreeID {
				if wt.Main {
					return "compose-dir", false
				}
				return "compose-worktree", true
			}
		}
		return "compose-worktree", true
	default:
		if strings.TrimSpace(a.worktreeBranch) != "" {
			return "compose-branch", true
		}
		if a.composeOpts.AutoWorktree && !a.composeReadOnly() {
			return "compose-worktree", true
		}
		return "compose-dir", false
	}
}

func (a *client) composeIsCustomModel() bool {
	if strings.TrimSpace(a.model) == "" {
		return false
	}
	for _, m := range a.composeOpts.Models {
		if m.Model == a.model {
			return false
		}
	}
	return true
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
	a.applyComposeAgent(name, true)
}

func (a *client) applyComposeAgent(name string, closePicker bool) {
	if a.harness == name {
		if closePicker {
			a.composePicker = composePickerNone
		}
		return
	}
	a.harness = name
	a.model = ""
	a.reasoningEffort = ""
	a.customModelDraft = ""
	a.customModelOpen = false
	if closePicker {
		a.composePicker = composePickerNone
	}
	if name != "" && a.prefs.LastHarness != name {
		a.prefs.LastHarness = name
		a.savePrefs()
	}
	a.loadComposeOptions()
}

func (a *client) openComposeRuntime() {
	if a.busy {
		return
	}
	a.customModelDraft = a.model
	a.customModelOpen = a.composeIsCustomModel()
	a.composePicker = composePickerRuntime
}

func (a *client) openComposeWorktree() {
	if a.busy {
		return
	}
	a.composePicker = composePickerWorktree
}

func (a *client) composeHeaderIcon(cx *el.Context, wide bool, name string, size float32, tint color.NRGBA) el.Element {
	if wide {
		return tabletIcon(cx, name, size, tint)
	}
	return assets.Lucide(cx, name, size, tint)
}

func (a *client) renderCompose(cx *el.Context, root *el.DivEl) {
	vw, _ := a.usableSize(cx)
	wide := a.usesWorkspaceShell(vw)
	if wide {
		a.renderTabletCompose(cx, root)
		return
	}
	a.renderPhoneCompose(cx, root, vw)
}

func (a *client) renderTabletCompose(cx *el.Context, root *el.DivEl) {
	paneW := a.detailPaneWidth(cx)
	wtIcon, wtAccent := a.composeWorktreeVisual()
	wtIconClr, wtTextClr := ui.muted, ui.ink
	if wtAccent {
		wtIconClr, wtTextClr = ui.accentInk, ui.accentInk
	}

	projMaxW := max(float32(96), min(float32(200), paneW*0.26))
	wtMaxW := max(float32(120), min(float32(280), paneW*0.36))

	projectPill := row().Name("选择项目").Gap(6).H(el.Dp(34)).Px(9).Rounded(10).NoShrink().
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(func() {
			if !a.busy {
				cx.Focus("")
				a.composePicker = composePickerProject
			}
		}).
		Child(
			assets.Lucide(cx, "folder", 15, ui.muted),
			el.Text(a.projectName(a.project)).TextSize(subSize).Medium().TextColor(ui.ink).MaxLines(1).MaxW(el.Dp(projMaxW)),
			assets.Lucide(cx, "chevron-down", 12, ui.faint),
		)

	contextBar := row().Gap(4).Grow().W(el.Dp(0)).Child(projectPill)
	if a.harness != "" {
		worktreePill := row().Name("选择 Worktree 与分支").Gap(6).H(el.Dp(34)).Px(9).Rounded(10).
			Active(func(s *el.Style) { s.Bg(ui.subtle) }).
			OnClick(func() {
				if !a.busy {
					cx.Focus("")
					a.openComposeWorktree()
				}
			}).
			Child(
				assets.Lucide(cx, wtIcon, 15, wtIconClr),
				el.Text(a.composeWorktreePillLabel(true)).TextSize(subSize).Medium().TextColor(wtTextClr).MaxLines(1).MaxW(el.Dp(wtMaxW)),
				assets.Lucide(cx, "chevron-down", 12, ui.faint),
			)
		contextBar.Child(
			el.Text("/").TextSize(subSize).TextColor(ui.faint).Px(2).NoShrink(),
			worktreePill,
		)
	}

	root.Child(
		tabletDetailHeader(a.sidebarToggleButton(cx), contextBar, nil),
		rule(),
	)

	form := body("new").Px(a.detailInsetX(cx, composeReadingMaxW, 24)).Pt(24).Pb(28).Gap(14)
	errSlot := el.Div().Hidden(a.problem == "")
	if a.problem != "" {
		errSlot.Child(a.errorBanner(cx))
	}
	form.Child(errSlot)

	if a.harness == "" {
		form.Child(card().Gap(8).Child(
			el.Text("没有可用的 Agent").Bold().TextSize(taskTitleSize).TextColor(ui.ink),
			note("请先在电脑端配置并启用至少一个 Agent，然后返回刷新。"),
		))
		root.Child(form)
		return
	}

	form.Child(a.tabletTaskInput(cx))
	root.Child(form)
}

// Focused multi-line composer card with embedded controls on iPad / tablet.
func (a *client) tabletTaskInput(cx *el.Context) el.Element {
	paneW := a.detailPaneWidth(cx)
	cardW := min(composeReadingMaxW, max(float32(360), paneW-48))

	input := a.attachPasteReader(el.TextArea().
		ID("task").Name("任务内容").Bind(&a.draft).ReadOnly(a.busy).
		Placeholder("描述想让 Agent 完成的任务，例如排查 bug、补充测试或修改代码…").
		AutoGrow(4, 12).
		TextSize(bodySize).TextColor(ui.ink).
		MinH(el.Dp(116)).Px(18).Pt(16).Pb(8).
		Bg(transparent()).Border(0, transparent()).
		FocusStyle(func(s *el.Style) { s.Bg(transparent()).BorderColor(transparent()) }).
		WFull().NoShrink(), a.busy)

	imgStripSlot := el.Div().Px(16).Pb(8).Hidden(len(a.pendingImages) == 0)
	if strip := a.renderPendingImagesStrip(cx); strip != nil {
		imgStripSlot.Child(strip)
	}

	attachFg, attachBg := ui.muted, transparent()
	if len(a.pendingImages) > 0 {
		attachFg, attachBg = ui.accentInk, ui.accentSoft
	}
	attach := row().Name("添加图片").Gap(4).MinW(el.Dp(44)).H(el.Dp(44)).Px(10).Rounded(22).
		Bg(attachBg).Justify(el.Center).NoShrink().
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		Child(tabletIcon(cx, "paperclip", 19, attachFg))
	if len(a.pendingImages) > 0 {
		attach.Child(el.Text(fmt.Sprintf("%d", len(a.pendingImages))).TextSize(microSize).Bold().TextColor(attachFg))
	}
	a.attachReliableTap(cx, "compose-attach", attach, a.busy, a.pickImages)

	permission := a.effectiveComposeSandbox()
	accessIcon, accessClr, accessBg := sandboxVisual(permission)
	permBg, permBorder, permTextClr := transparent(), ui.seam, ui.ink
	if accessBg != transparent() {
		permBg, permBorder, permTextClr = accessBg, ui.warningBorder, accessClr
	}
	permPill := row().Name("选择会话权限").Gap(5).H(el.Dp(36)).Px(12).Rounded(18).Bg(permBg).Border(1, permBorder).NoShrink().
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(func() {
			if !a.busy {
				cx.Focus("")
				a.openComposeAccess()
			}
		}).
		Child(
			assets.Lucide(cx, accessIcon, 14, accessClr),
			el.Text(composeSandboxShortLabel(permission)).TextSize(subSize).Medium().TextColor(permTextClr).MaxLines(1),
			assets.Lucide(cx, "chevron-down", 12, ui.faint),
		)

	runtimeTextMaxW := max(float32(96), cardW-296)
	runtimePill := row().Name("选择运行配置").Gap(6).H(el.Dp(36)).Px(12).Rounded(18).Bg(ui.subtle).
		Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
		OnClick(func() {
			if !a.busy {
				cx.Focus("")
				a.openComposeRuntime()
			}
		}).
		Child(
			runtimeMark(cx, a.harness, 15),
			el.Text(a.composeRuntimeSummary()).TextSize(subSize).Medium().TextColor(ui.ink).MaxLines(1).MaxW(el.Dp(runtimeTextMaxW)),
			assets.Lucide(cx, "chevron-down", 12, ui.faint),
		)

	ready := a.hasDraft() && !a.busy
	submit := el.Div().Name("开始任务").Size(el.Dp(44)).Rounded(22).Center().NoShrink().Bg(ui.subtle)
	fg := ui.faint
	if ready {
		fg = ui.onAccent
		submit.Bg(ui.accent).Active(func(s *el.Style) { s.Bg(ui.accentHover) })
	}
	submit.Child(tabletIcon(cx, "arrow-up", 20, fg))
	a.attachReliableTap(cx, "compose-submit", submit, !ready, a.send)

	toolbar := row().Gap(8).Px(10).Pt(4).Pb(10).Child(
		row().Gap(8).Grow().W(el.Dp(0)).Child(attach, permPill, runtimePill),
		submit,
	)

	return el.Div().ID("compose-prompt").Rounded(20).Bg(ui.surface).Border(1, ui.border).Shadow(theme.ElevationSm).Child(
		input,
		imgStripSlot,
		toolbar,
	)
}

func (a *client) renderPhoneCompose(cx *el.Context, root *el.DivEl, vw float32) {
	backBtn := row().W(el.Dp(38)).H(el.Dp(38)).NoShrink().Rounded(19).Justify(el.Center).
		Name("返回").
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(func() {
			if !a.busy {
				a.finishBack()
			}
		}).
		Child(assets.Lucide(cx, "chevron-left", 20, ui.ink))

	subParts := make([]string, 0, 2)
	if name := strings.TrimSpace(a.device.Name); name != "" {
		subParts = append(subParts, name)
	}
	if br := cmp.Or(strings.TrimSpace(a.worktreeBranch), strings.TrimSpace(a.composeOpts.CurrentBranch)); br != "" {
		subParts = append(subParts, br)
	}
	titleCol := el.Div().Name("选择项目").Px(10).Py(3).Rounded(10).Items(el.Center).Gap(1).
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(func() {
			if !a.busy {
				cx.Focus("")
				a.composePicker = composePickerProject
			}
		}).
		Child(
			row().Gap(4).Justify(el.Center).Child(
				el.Text(a.projectName(a.project)).Bold().TextSize(navTitleSize).TextColor(ui.ink).MaxLines(1),
				assets.Lucide(cx, "chevron-down", 13, ui.muted),
			),
		)
	if len(subParts) > 0 {
		titleCol.Child(el.Text(strings.Join(subParts, " · ")).TextSize(microSize).TextColor(ui.muted).MaxLines(1))
	}

	// Keep the phone header clean and symmetrical; execution mode lives in a
	// single unmistakable pill inside the keyboard-docked toolbar below.
	header := row().Gap(6).Px(12).Pt(8).Pb(8).NoShrink().Bg(ui.canvas).Child(
		backBtn,
		el.Div().Grow().W(el.Dp(0)).Items(el.Center).Child(titleCol),
		el.Div().W(el.Dp(38)).H(el.Dp(38)).NoShrink(),
	)
	root.Child(header)

	form := body("new").Px(10).Pt(6).Pb(12).Gap(10)
	errSlot := el.Div().Px(8).Hidden(a.problem == "")
	if a.problem != "" {
		errSlot.Child(a.errorBanner(cx))
	}
	form.Child(errSlot)

	if a.harness == "" {
		form.Child(el.Div().Px(8).Child(card().Gap(8).Child(
			el.Text("没有可用的 Agent").Bold().TextSize(taskTitleSize).TextColor(ui.ink),
			note("请先在电脑端配置并启用至少一个 Agent，然后返回刷新。"),
		)))
		root.Child(form)
		return
	}

	// Keep the borderless editor anchored at a stable top offset and fixed base
	// height inside the scroll view so keyboard resizing never shifts text under
	// a held finger during long-press paste / selection. Keep at least 8dp of
	// horizontal padding so Keel's empty-field caret (-2dp before hint) is never clipped.
	taskInput := a.attachPasteReader(el.TextArea().
		ID("task").Name("任务内容").Bind(&a.draft).ReadOnly(a.busy).
		Placeholder("描述想让 Agent 完成的任务，例如排查 bug、补充测试或修改代码…").
		AutoGrow(6, 20).
		TextSize(bodySize).TextColor(ui.ink).
		MinH(el.Dp(180)).Px(10).Py(8).
		Bg(transparent()).Border(0, transparent()).
		FocusStyle(func(s *el.Style) { s.Bg(transparent()).BorderColor(transparent()) }).
		WFull().NoShrink(), a.busy)

	imgStripSlot := el.Div().Px(8).Pt(4).Hidden(len(a.pendingImages) == 0)
	if strip := a.renderPendingImagesStrip(cx); strip != nil {
		imgStripSlot.Child(strip)
	}

	form.Child(taskInput, imgStripSlot)
	root.Child(form)

	// Keyboard-docked compact parameter bar + circular send button.
	attachFg, attachBg := ui.muted, transparent()
	if len(a.pendingImages) > 0 {
		attachFg, attachBg = ui.accentInk, ui.accentSoft
	}
	attachBtn := row().Name("添加图片").Gap(4).MinW(el.Dp(34)).H(el.Dp(34)).Px(8).Rounded(17).
		Bg(attachBg).Justify(el.Center).NoShrink().
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		Child(assets.Lucide(cx, "paperclip", 16, attachFg))
	if len(a.pendingImages) > 0 {
		attachBtn.Child(el.Text(fmt.Sprintf("%d", len(a.pendingImages))).TextSize(microSize).Bold().TextColor(attachFg))
	}
	a.attachReliableTap(cx, "compose-attach", attachBtn, a.busy, a.pickImages)

	runtimeTextMaxW := max(float32(96), vw-166)
	runtimePill := row().Name("选择运行配置").Gap(6).H(el.Dp(34)).Px(11).Rounded(17).Bg(ui.subtle).
		Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
		OnClick(func() {
			if !a.busy {
				cx.Focus("")
				a.openComposeRuntime()
			}
		}).
		Child(
			runtimeMark(cx, a.harness, 14),
			el.Text(a.composeRuntimeSummary()).TextSize(captionSize+1).Medium().TextColor(ui.ink).MaxLines(1).MaxW(el.Dp(runtimeTextMaxW)),
			assets.Lucide(cx, "chevron-down", 12, ui.faint),
		)

	permission := a.effectiveComposeSandbox()
	accessIcon, accessClr, accessBg := sandboxVisual(permission)
	permBg, permBorder, permTextClr := transparent(), ui.seam, ui.muted
	if accessBg != transparent() {
		permBg, permBorder, permTextClr = accessBg, ui.warningBorder, accessClr
	}
	permPill := row().Name("选择会话权限").Gap(5).H(el.Dp(30)).Px(10).Rounded(15).Bg(permBg).Border(1, permBorder).NoShrink().
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(func() {
			if !a.busy {
				cx.Focus("")
				a.openComposeAccess()
			}
		}).
		Child(
			assets.Lucide(cx, accessIcon, 13, accessClr),
			el.Text(composeSandboxShortLabel(permission)).TextSize(captionSize).Medium().TextColor(permTextClr).MaxLines(1),
		)

	wtIcon, wtAccent := a.composeWorktreeVisual()
	wtPillClr, wtPillTextClr, wtPillBg, wtPillBorder := ui.muted, ui.muted, transparent(), ui.seam
	if wtAccent {
		wtPillClr, wtPillTextClr, wtPillBg, wtPillBorder = ui.accentInk, ui.accentInk, ui.accentSoft, ui.accentBorder
	}
	wtTextMaxW := max(float32(72), vw-204)
	wtPill := row().Name("选择 Worktree 与分支").Gap(5).H(el.Dp(30)).Px(10).Rounded(15).Bg(wtPillBg).Border(1, wtPillBorder).
		Active(func(s *el.Style) { s.Bg(ui.subtle) }).
		OnClick(func() {
			if !a.busy {
				cx.Focus("")
				a.openComposeWorktree()
			}
		}).
		Child(
			assets.Lucide(cx, wtIcon, 13, wtPillClr),
			el.Text(a.composeWorktreePillLabel(false)).TextSize(captionSize).Medium().TextColor(wtPillTextClr).MaxLines(1).MaxW(el.Dp(wtTextMaxW)),
		)

	ready := a.hasDraft() && !a.busy
	submitBtn := el.Div().Name("开始任务").Size(el.Dp(38)).Rounded(19).Center().NoShrink().Bg(ui.subtle)
	sendFg := ui.faint
	if ready {
		sendFg = ui.onAccent
		submitBtn.Bg(ui.accent).Active(func(s *el.Style) { s.Bg(ui.accentHover) })
	}
	submitBtn.Child(assets.Lucide(cx, "arrow-up", 19, sendFg))
	a.attachReliableTap(cx, "compose-submit", submitBtn, a.busy, a.send)

	dock := el.Div().NoShrink().Bg(ui.surface).Child(
		rule(),
		row().Gap(8).Items(el.End).Px(12).Pt(8).Pb(10).Child(
			el.Div().Grow().W(el.Dp(0)).Gap(6).Child(
				row().Gap(6).Child(attachBtn, runtimePill),
				row().Gap(6).Child(permPill, wtPill),
			),
			submitBtn,
		),
	)
	root.Child(dock)
}

func (a *client) renderComposeRuntimeContent(cx *el.Context, wide bool, listMaxH float32) *el.DivEl {
	body := el.Div().Gap(10)
	if !wide {
		doneBtn := row().Name("关闭").H(el.Dp(32)).Px(12).Rounded(16).Bg(ui.subtle).Justify(el.Center).
			Active(func(s *el.Style) { s.Bg(ui.subtleHover) }).
			OnClick(func() { a.composePicker = composePickerNone }).
			Child(el.Text("完成").TextSize(captionSize+1).Medium().TextColor(ui.ink))
		body.Child(row().Child(
			el.Text("运行配置").Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow(),
			doneBtn,
		))
	}

	segActiveBg := ui.surface
	if ui.dark && !platformIsPad() {
		segActiveBg = ui.subtleHover
	}

	// 1. Agent segmented switcher (stays open so Model + Effort can be adjusted in one flow).
	runtimes := a.runtimes()
	if len(runtimes) > 0 {
		useScroll := len(runtimes) > 4
		track := row().Gap(3).P(3).Rounded(12).Bg(ui.subtle)
		if useScroll {
			track.ScrollX().Scrollbars(el.ScrollbarHidden)
		}
		for _, name := range runtimes {
			name := name
			selected := a.harness == name
			fg := ui.muted
			seg := row().Name(name).Gap(5).H(el.Dp(34)).Px(10).Rounded(9).Justify(el.Center)
			if !useScroll {
				seg.Grow().W(el.Dp(0))
			} else {
				seg.NoShrink()
			}
			if selected {
				fg = ui.ink
				seg.Bg(segActiveBg).Shadow(theme.ElevationSm)
				if ui.dark {
					seg.Border(1, ui.border)
				}
			} else {
				seg.Active(func(s *el.Style) { s.Bg(ui.subtleHover) })
			}
			seg.OnClick(func() { a.applyComposeAgent(name, false) }).Child(
				runtimeMark(cx, name, 14),
				el.Text(agentName(name)).TextSize(captionSize+1).Medium().TextColor(fg).MaxLines(1),
			)
			track.Child(seg)
		}
		body.Child(track)
	}

	body.Child(rule())

	// 2. Compact model list + optional custom model ID input.
	modelList := el.Div().ScrollY().MaxH(el.Dp(listMaxH)).Gap(2)
	if wide {
		modelList.Pr(6)
	}
	modelRow := func(name, titleText, subText string, selected bool, fn func()) el.Element {
		bg := transparent()
		titleClr := ui.ink
		if selected {
			bg = ui.accentSoft
			titleClr = ui.accentInk
		}
		col := el.Div().Grow().W(el.Dp(0)).Gap(1).Child(
			el.Text(titleText).TextSize(subSize).Medium().TextColor(titleClr).MaxLines(1),
		)
		if subText != "" {
			col.Child(el.Text(subText).TextSize(microSize).TextColor(ui.muted).MaxLines(1))
		}
		r := row().Name(name).Gap(8).MinH(el.Dp(40)).Px(10).Py(6).Rounded(10).Bg(bg).
			Active(func(s *el.Style) { s.Bg(ui.subtle) }).
			OnClick(fn).
			Child(col)
		if selected {
			r.Child(assets.Lucide(cx, "check", 15, ui.accentInk))
		}
		return r
	}

	defSub := ""
	if a.composeOpts.DefaultModel != "" {
		defSub = a.composeOpts.DefaultModel
	}
	modelList.Child(modelRow("默认模型", "默认模型", defSub, a.model == "", func() {
		a.model = ""
		a.customModelDraft = ""
		a.customModelOpen = false
		if a.reasoningEffort != "" && !slices.Contains(a.availableComposeEfforts(), a.reasoningEffort) {
			a.reasoningEffort = ""
		}
	}))
	for _, m := range a.composeOpts.Models {
		m := m
		label := cmp.Or(m.DisplayName, m.Model)
		sub := m.Description
		if sub == "" && label != m.Model {
			sub = m.Model
		}
		modelList.Child(modelRow(label, label, sub, a.model == m.Model, func() {
			a.model = m.Model
			a.customModelDraft = m.Model
			a.customModelOpen = false
			if a.reasoningEffort != "" && !slices.Contains(a.availableComposeEfforts(), a.reasoningEffort) {
				a.reasoningEffort = m.DefaultEffort
			}
		}))
	}
	body.Child(modelList)

	if a.customModelOpen || a.composeIsCustomModel() {
		if a.customModelFocusPending {
			cx.Focus("custom-model")
			if _, ok := cx.InputSelection("custom-model"); ok {
				end := utf8.RuneCountInString(a.customModelDraft)
				cx.SelectInput("custom-model", end, end)
				a.customModelFocusPending = false
			}
		}
		applyCustom := func() {
			a.model = strings.TrimSpace(a.customModelDraft)
			a.customModelOpen = a.composeIsCustomModel()
		}
		customBtn := primaryButton("使用", nil, false).MinH(el.Dp(42)).Px(12)
		a.attachReliableTap(cx, "compose-custom-model", customBtn, false, applyCustom)
		body.Child(el.Div().Gap(5).Child(
			sectionLabel("自定义模型 ID（可选）"),
			row().Gap(8).Child(
				a.styledInputSize(cx, "custom-model", "自定义模型", "例如 gpt-5.4 / claude-sonnet-4-6", &a.customModelDraft, false, subSize).
					Mono().H(el.Dp(42)).Grow().W(el.Dp(0)).OnSubmit(func(string) { applyCustom() }),
				customBtn,
			),
		))
	} else {
		body.Child(row().Name("自定义模型 ID").Gap(6).H(el.Dp(34)).Px(10).Rounded(9).
			Active(func(s *el.Style) { s.Bg(ui.subtle) }).
			OnClick(func() {
				a.customModelDraft = a.model
				a.customModelOpen = true
				a.customModelFocusPending = true
			}).
			Child(
				assets.Lucide(cx, "plus", 14, ui.muted),
				el.Text("自定义模型 ID…").TextSize(captionSize+1).TextColor(ui.muted),
			))
	}

	// 3. Thinking effort segmented bar.
	efforts := a.availableComposeEfforts()
	if len(efforts) > 0 {
		body.Child(rule())
		activeEffort := cmp.Or(strings.TrimSpace(a.reasoningEffort), strings.TrimSpace(a.composeOpts.DefaultEffort))
		desc := effortDescription(a.reasoningEffort)
		if a.reasoningEffort == "" && activeEffort != "" {
			desc = "默认 · " + effortDisplayLabel(activeEffort)
		}
		body.Child(row().Gap(8).Px(2).Child(
			el.Text("思考等级").TextSize(microSize).Medium().TextColor(ui.muted).NoShrink(),
			el.Div().Grow().W(el.Dp(0)).Items(el.End).Child(
				el.Text(desc).TextSize(microSize).TextColor(ui.muted).MaxLines(1),
			),
		))
		levels := make([]string, 0, len(efforts)+1)
		levels = append(levels, "")
		levels = append(levels, efforts...)
		useScroll := len(levels) > 6
		track := row().Gap(2).P(3).Rounded(10).Bg(ui.subtle)
		if useScroll {
			track.ScrollX().Scrollbars(el.ScrollbarHidden)
		}
		for _, lvl := range levels {
			lvl := lvl
			selected := a.reasoningEffort == lvl
			fg := ui.muted
			seg := row().Name(effortDisplayLabel(lvl)).H(el.Dp(32)).Px(8).Rounded(8).Justify(el.Center)
			if !useScroll {
				seg.Grow().W(el.Dp(0))
			} else {
				seg.NoShrink()
			}
			if selected {
				fg = ui.ink
				seg.Bg(segActiveBg).Shadow(theme.ElevationSm)
				if ui.dark {
					seg.Border(1, ui.border)
				}
			} else {
				seg.Active(func(s *el.Style) { s.Bg(ui.subtleHover) })
			}
			seg.OnClick(func() { a.reasoningEffort = lvl }).Child(
				el.Text(effortSegmentLabel(lvl)).TextSize(captionSize).Medium().TextColor(fg).MaxLines(1),
			)
			track.Child(seg)
		}
		body.Child(track)
	}

	return body
}

func (a *client) renderTabletRuntimePopover(cx *el.Context) el.Element {
	safe := a.safeInsets()
	width, height := a.usableSize(cx)
	enter := a.sampleOverlayEnter(cx, "compose-runtime", menuEnterAnim)
	dismiss := func() {
		if !a.busy {
			a.composePicker = composePickerNone
		}
	}

	scrim := color.NRGBA{A: 24}
	if ui.dark {
		scrim.A = 64
	}
	scrim.A = uint8(float32(scrim.A) * enter)
	dockedSide := a.activeSidebarWidth(width)
	paneW := max(float32(340), width-dockedSide)
	popW := min(float32(420), max(float32(320), paneW-48))
	listMaxH := float32(210)
	if height > 0 {
		listMaxH = min(220, max(110, height*0.30))
	}

	content := a.renderComposeRuntimeContent(cx, true, listMaxH).Px(14).Py(14)
	popover := el.Div().W(el.Dp(popW)).NoShrink().Rounded(20).Bg(ui.surface).Border(1, ui.seam).
		Shadow(theme.ElevationLg).Opacity(enter).Translate(0, -8*(1-enter)).Child(content)
	if height > 0 {
		popover.MaxH(el.Dp(max(220, height-36)))
	}

	// Anchor neatly right under the composer card with an 8dp gap on standard
	// tablet heights; vertically center when viewport height is tight.
	var topGutter *el.DivEl
	if height >= 580 {
		topGutter = el.Div().H(el.Dp(274)).WFull().NoShrink().Name("关闭运行配置").OnClick(dismiss)
	} else {
		topGutter = el.Div().Grow().WFull().Name("关闭运行配置").OnClick(dismiss)
	}
	botGutter := el.Div().Grow().WFull().OnClick(dismiss)
	leftGutter := el.Div().Grow().W(el.Dp(0)).OnClick(dismiss)
	rightGutter := el.Div().Grow().W(el.Dp(0)).OnClick(dismiss)
	midRow := el.Div().Row().WFull().Items(el.Stretch).Child(leftGutter, popover, rightGutter)
	stage := el.Div().Absolute().Top(safe.Top).Bottom(safe.Bottom).Left(safe.Left+dockedSide).Right(safe.Right).
		Child(topGutter, midRow, botGutter)
	overlay := el.Div().Absolute().Top(0).Bottom(0).Left(0).Right(0).Bg(scrim)
	if dockedSide > 0 {
		overlay.Child(el.Div().Absolute().Top(0).Bottom(0).Left(0).W(el.Dp(safe.Left + dockedSide)).OnClick(dismiss))
	}
	return overlay.Child(stage)
}

func (a *client) renderComposePickerSheet(cx *el.Context) el.Element {
	vw, vh := a.usableSize(cx)
	if a.composePicker == composePickerRuntime {
		if sidebarWidth(vw) > 0 {
			return a.renderTabletRuntimePopover(cx)
		}
		listMaxH := float32(220)
		if vh > 0 {
			listMaxH = min(240, max(120, vh*0.34))
		}
		sheet := a.renderComposeRuntimeContent(cx, false, listMaxH).Px(16).Pb(18)
		return a.bottomSheet(cx, "picker", sheet, func() { a.composePicker = composePickerNone })
	}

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

	listMaxH := float32(360)
	if vh > 0 {
		listMaxH = min(380, max(180, vh*0.52))
	}
	scrollList := el.Div().ScrollY().MaxH(el.Dp(listMaxH)).Pr(10).Gap(4)
	if sidebarWidth(vw) > 0 {
		scrollList.Scrollbars(el.ScrollbarAlways)
	}

	renderSandboxOptions := func(current string, remote, running bool, onSelect func(string)) {
		sheet.Child(row().Child(el.Text("会话权限").Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow(),
			modalCloseButton(cx, func() { a.composePicker = composePickerNone })))
		if running {
			scrollList.Child(note("当前轮次正在运行，请等待完成或中断后再切换。"))
		}
		for _, item := range accessui.Options() {
			blocked := !access.Allowed(item.Value, remote)
			disabled := running || blocked
			desc := item.Description
			if blocked {
				desc = accessui.RemoteFullUnavailable
			}
			iconColor := ui.muted
			if item.Value == "full" && !disabled {
				iconColor = ui.warning
			}
			scrollList.Child(optionRow(item.Label, item.Label, desc, assets.Lucide(cx, item.Icon, 14, iconColor), current == item.Value, disabled, func() {
				onSelect(item.Value)
			}))
		}
		sheet.Child(scrollList)
	}

	switch a.composePicker {
	case composePickerAccess:
		renderSandboxOptions(a.effectiveComposeSandbox(), a.isRemoteProject(a.project), false, a.setComposeSandbox)
	case composePickerRunAccess:
		r := a.accessRun
		renderSandboxOptions(accessui.For(r.Sandbox).Value, a.remoteRun(r), r.Status == "running", a.setRunAccess)
	case composePickerProject:
		sheet.Child(
			row().Child(
				el.Text("选择项目").Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow(),
				modalCloseButton(cx, func() { a.composePicker = composePickerNone }),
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
				modalCloseButton(cx, func() { a.composePicker = composePickerNone }),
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
				modalCloseButton(cx, func() { a.composePicker = composePickerNone }),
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
				modalCloseButton(cx, func() { a.composePicker = composePickerNone }),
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
				modalCloseButton(cx, func() { a.composePicker = composePickerNone }),
			),
		)
		defDesc := "在项目的当前工作目录中执行"
		defIcon, defIconClr := "compose-dir", ui.muted
		if a.composeOpts.AutoWorktree && !a.composeReadOnly() {
			defDesc = "每个新任务自动创建独立 Worktree"
			defIcon, defIconClr = "compose-worktree", ui.accentInk
		}
		scrollList.Child(
			optionRow("跟随项目设置", "跟随项目设置", defDesc,
				assets.Lucide(cx, defIcon, 15, defIconClr),
				a.worktreeMode == "" && a.worktreeBranch == "", false, func() {
					a.worktreeMode, a.worktreeID, a.worktreeBranch = "", "", ""
					a.composePicker = composePickerNone
				}),
			optionRow("新建 Worktree", "新建 Worktree", "从当前分支创建独立工作目录，互不干扰",
				assets.Lucide(cx, "compose-worktree", 15, ui.accentInk),
				a.worktreeMode == "new", a.composeReadOnly(), func() {
					a.worktreeMode, a.worktreeID, a.worktreeBranch = "new", "", ""
					a.composePicker = composePickerNone
				}),
			optionRow("项目目录", "项目目录", "在项目主目录中执行任务",
				assets.Lucide(cx, "compose-dir", 15, ui.muted),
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
				wtItemIcon, wtItemClr := "compose-worktree", ui.accentInk
				if wt.Main {
					lbl += " · 主目录"
					wtItemIcon, wtItemClr = "compose-dir", ui.muted
				}
				selected := a.worktreeMode == "existing" && a.worktreeID == wt.ContextID
				scrollList.Child(optionRow("wt-"+wt.ContextID, lbl, shortenPathForMobile(wt.Path),
					assets.Lucide(cx, wtItemIcon, 15, wtItemClr), selected, wt.Unavailable, func() {
						a.worktreeMode = "existing"
						a.worktreeID = wt.ContextID
						a.worktreeBranch = ""
						a.composePicker = composePickerNone
					}))
			}
		}
		if len(a.composeOpts.Branches) > 0 && !a.composeReadOnly() {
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
					assets.Lucide(cx, "compose-branch", 15, ui.accentInk), selected, false, func() {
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
