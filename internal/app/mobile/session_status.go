package mobile

import (
	"fmt"
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type sessionUsage struct {
	agentrun.Usage
	total   int64
	hitRate string
}

func usageForSession(run mobile.RunView) sessionUsage {
	if run.Result == nil {
		return sessionUsage{hitRate: "—"}
	}
	return usageFromAgentRun(run.Result.Usage)
}

func usageFromAgentRun(u agentrun.Usage) sessionUsage {
	s := sessionUsage{Usage: u, hitRate: "—"}
	// Older hosts may have sent input excluding cache reads and writes.
	s.InputTokens = agentrun.NormalizedInputTokens(s.InputTokens, s.CachedInputTokens, s.CacheCreationInputTokens)
	s.total = int64(s.InputTokens) + int64(s.OutputTokens)
	if s.InputTokens > 0 {
		s.hitRate = fmt.Sprintf("%.1f%%", 100*float64(s.CachedInputTokens)/float64(s.InputTokens))
	}
	return s
}

func (a *client) sessionStatusBar(cx *el.Context, s sessionUsage) el.Element {
	slot := el.Div().Absolute().Left(0).Right(0).Bottom(3).Items(el.Center).Gap(6)
	if a.scroll.IsScrolledUp(cx) {
		latest := kit.Button("回到底部", a.scroll.ScrollToEnd).Icon(kit.IconChevronDown).Variant(kit.ButtonPrimary).Size(28)
		slot.Child(el.Div().WFull().Items(el.End).Pr(16).Child(latest.Render(cx)))
	}
	tint := ui.surface
	tint.A = 116
	if ui.dark {
		tint.A = 158
	}
	pill := row().Name("查看会话状态").Px(11).Gap(5).MinH(el.Dp(32)).Rounded(16).
		Glass().GlassClarity(0.55).GlassTint(tint).GlassSpecular(-0.4, -0.9).
		Active(func(style *el.Style) { style.GlassBoost(0.35) }).
		OnClick(func() {
			a.openRunMenu(a.run, true)
			a.runMenu.mode = runMenuStatus
		}).
		Child(
			assets.Lucide(cx, "chart-no-axes-column", 14, ui.accentInk),
			el.Text("Token").TextSize(captionSize).TextColor(ui.muted),
			el.Text(formatCompactTokens(s.total)).Medium().TextSize(captionSize).TextColor(ui.ink),
		)
	if s.InputTokens > 0 {
		pill.Child(
			el.Div().W(el.Dp(1)).H(el.Dp(12)).Mx(3).Bg(ui.border),
			el.Text("缓存命中率").TextSize(captionSize).TextColor(ui.muted),
			el.Text(s.hitRate).Medium().TextSize(captionSize).TextColor(ui.accentInk),
		)
	}
	return slot.Child(pill.Child(assets.Lucide(cx, "chevron-right", 13, ui.faint)))
}

func (a *client) tabletSessionStatusChip(cx *el.Context, s sessionUsage, compact bool) el.Element {
	chip := conversationGlass(row().Name("查看会话状态").Gap(5).H(el.Dp(44)).Px(14).Rounded(22).NoShrink()).
		OnClick(func() {
			a.openRunMenu(a.run, true)
			a.runMenu.mode = runMenuStatus
		}).
		Child(
			assets.Lucide(cx, "chart-no-axes-column", 13, ui.accentInk),
			el.Text(formatCompactTokens(s.total)).Medium().TextSize(captionSize).TextColor(ui.ink),
		)
	if s.InputTokens > 0 && !compact {
		chip.Child(
			el.Text("·").TextSize(captionSize).TextColor(ui.faint),
			el.Text(s.hitRate).Medium().TextSize(captionSize).TextColor(ui.accentInk),
		)
	}
	return chip
}

func (a *client) sessionStatusDetails(cx *el.Context, onClose func()) el.Element {
	// Read the live run so a push can update an already open sheet.
	r := a.run
	s := usageForSession(r)
	label, fg, _ := statusMeta(r.Status)
	hdr := row().Gap(8).Child(
		el.Text("会话详情").Bold().TextSize(navTitleSize).TextColor(ui.ink).Grow(),
		row().Gap(5).NoShrink().Child(
			el.Div().W(el.Dp(6)).H(el.Dp(6)).Rounded(3).Bg(fg),
			el.Text(label).Medium().TextSize(subSize).TextColor(fg),
		),
	)
	if onClose != nil {
		hdr.Child(modalCloseButton(cx, onClose))
	}
	panel := el.Div().Gap(12).Child(hdr)

	metric := func(label, value string) el.Element {
		return row().Gap(10).Child(
			el.Text(label).TextSize(subSize).TextColor(ui.muted).NoShrink(),
			el.Div().Grow().W(el.Dp(0)).Items(el.End).Child(
				el.Text(value).Medium().TextSize(subSize).TextColor(ui.ink).MaxLines(1),
			),
		)
	}

	// Session metadata summary (project, runtime, model, effort, permission).
	metaCard := el.Div().Rounded(12).Bg(ui.canvas).Border(1, ui.seam).P(14).Gap(9)
	if t := strings.TrimSpace(title(r)); t != "" {
		metaCard.Child(
			el.Text(t).Bold().TextSize(subSize+1).TextColor(ui.ink).MaxLines(2),
			rule(),
		)
	}
	if r.WorkspaceID != "" {
		metaCard.Child(metric("项目", a.projectName(r.WorkspaceID)))
	}
	if r.Runtime != "" {
		metaCard.Child(metric("Agent", agentName(string(r.Runtime))))
	}
	if m := strings.TrimSpace(r.Model); m != "" {
		metaCard.Child(metric("模型", m))
	}
	if e := strings.TrimSpace(r.ReasoningEffort); e != "" {
		metaCard.Child(metric("思考等级", effortDisplayLabel(e)))
	}
	if r.Sandbox != "" {
		metaCard.Child(metric("会话权限", runSandboxLabel(r.Sandbox)))
	}
	panel.Child(metaCard)

	if ctxCard := a.runContextCard(cx, r); ctxCard != nil {
		panel.Child(ctxCard)
	}

	if s.total == 0 {
		return panel.Child(note("当前会话暂无 Token 用量数据。"))
	}
	number := func(n int) string { return formatFullNumber(int64(n)) }
	panel.Child(el.Div().Rounded(12).Bg(ui.canvas).Border(1, ui.seam).P(14).Gap(9).Child(
		metric("累计 Token", formatFullNumber(s.total)),
		metric("输入 Token", number(s.InputTokens)),
		metric("输出 Token", number(s.OutputTokens)),
		rule(),
		metric("缓存命中率", s.hitRate),
		metric("缓存读取 / 写入", number(s.CachedInputTokens)+" / "+number(s.CacheCreationInputTokens)),
		metric("推理输出", number(s.ReasoningOutputTokens)),
	))
	return panel
}
