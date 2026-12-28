package mobile

import (
	"fmt"

	"github.com/dyike/keel/ui/el"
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
	s := sessionUsage{hitRate: "—"}
	if run.Result == nil {
		return s
	}
	s.Usage = run.Result.Usage
	// Older hosts may have sent input excluding cache reads and writes.
	s.InputTokens = agentrun.NormalizedInputTokens(s.InputTokens, s.CachedInputTokens, s.CacheCreationInputTokens)
	s.total = int64(s.InputTokens) + int64(s.OutputTokens)
	if s.InputTokens > 0 {
		s.hitRate = fmt.Sprintf("%.1f%%", 100*float64(s.CachedInputTokens)/float64(s.InputTokens))
	}
	return s
}

func (a *client) sessionStatusBar(cx *el.Context) el.Element {
	s := usageForSession(a.run)
	// Keep the editor at a stable child index when usage arrives mid-typing.
	slot := el.Div().NoShrink().Items(el.Center).Hidden(s.total == 0)
	if s.total == 0 {
		return slot
	}
	pill := row().Name("查看会话状态").Px(10).Gap(5).MinH(el.Dp(30)).Rounded(15).Bg(ui.surface).
		Active(func(style *el.Style) { style.Bg(ui.subtle) }).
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

func (a *client) sessionStatusDetails() el.Element {
	// Read the live run so a push can update an already open sheet.
	s := usageForSession(a.run)
	label, fg, _ := statusMeta(a.run.Status)
	panel := el.Div().Gap(12).Child(row().Child(
		el.Text("会话状态").Bold().TextSize(navTitleSize).Grow(),
		el.Text(label).Medium().TextSize(subSize).TextColor(fg),
	))
	if s.total == 0 {
		return panel.Child(note("当前会话暂无 Token 用量数据。"))
	}
	metric := func(label, value string) el.Element {
		return row().Child(el.Text(label).TextSize(subSize).TextColor(ui.muted).Grow(),
			el.Text(value).Medium().TextSize(subSize).TextColor(ui.ink))
	}
	number := func(n int) string { return formatFullNumber(int64(n)) }
	panel.Child(el.Div().Rounded(12).Bg(ui.canvas).P(14).Gap(9).Child(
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
