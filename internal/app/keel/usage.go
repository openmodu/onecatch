package keeldesktop

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func (a *app) usagePage(cx *el.Context) el.Element {
	now := time.Now()
	width, _ := cx.ViewportSize()
	if !a.sidebarCollapsed(cx) {
		width -= a.sidebarWidth(cx) + 1
	}
	padding := float32(28)
	if width < 700 {
		padding = 16
	}
	scroll := el.Div().ID("usage-page").Grow().H(el.Dp(0)).ScrollY().P(padding).Items(el.Center)
	root := el.Div().WFull().MaxW(el.Dp(960)).Gap(20)
	refresh := iconButton("刷新", func() { a.loadUsage(true) }, kit.ButtonGhost, kit.IconRetry).Loading(a.library.UsageLoading)
	filters := teamSegmentedBar()
	filters.Child(teamSegmentedTab(cx, "usage-filter/all", "全部", a.library.UsageFilter == "", func() { a.library.UsageFilter = "" }))
	for _, usage := range a.library.Usage {
		id := string(usage.Runtime)
		filters.Child(teamSegmentedTab(cx, "usage-filter/"+id, usageProviderName(id), a.library.UsageFilter == id, func() { a.library.UsageFilter = id }))
	}
	root.Child(el.Div().Row().Items(el.Center).Gap(12).Child(filters, el.Div().Grow(), refresh.Render(cx)))
	aggregate := summarizeUsage(a.library.Usage, a.library.UsageFilter, now)
	metrics := el.Div().Row().Wrap().Gap(12)
	for _, m := range []struct {
		label     string
		value     int64
		available bool
	}{
		{"累计 Token", aggregate.Lifetime, aggregate.Available[0]}, {"单日峰值", aggregate.Peak, aggregate.Available[1]},
		{"连续活跃天数", aggregate.Current, aggregate.Available[2]}, {"最长连续天数", aggregate.Longest, aggregate.Available[3]},
	} {
		value := "—"
		if m.available {
			value = formatNumber(m.value)
		}
		card := el.Div().P(16).Bg(theme.Surface).Gap(6).Child(
			el.Text(m.label).TextSize(12).TextColor(theme.Muted),
			el.Text(value).TextSize(22).Medium().MaxLines(1),
		)
		metrics.Child(el.Div().Grow().MinW(el.Dp(150)).P(1).Rounded(12).Bg(cardBorderColor).Child(card.WFull().Rounded(11)))
	}
	root.Child(metrics)
	if len(aggregate.Daily) > 0 {
		root.Child(a.usageHeatmap(cx, aggregate.Daily, now))
	}
	for _, usage := range a.library.Usage {
		id := string(usage.Runtime)
		if a.library.UsageFilter != "" && a.library.UsageFilter != id {
			continue
		}
		section := el.Div().Gap(14)
		heading := el.Div().Row().Wrap().Items(el.Center).Gap(8).Child(runtimeMark(cx, id, 18), el.Text(usageProviderName(id)).TextSize(16).Medium())
		scope := usage.DailyUsageScope
		if scope == "" {
			scope = usage.Scope
		}
		scopeLabel := "用量范围未知"
		switch scope {
		case agentrun.AccountUsageScopeAccount:
			scopeLabel = "账户活动"
		case agentrun.AccountUsageScopeDevice:
			scopeLabel = "本机活动"
		case agentrun.AccountUsageScopeMixed:
			scopeLabel = "账户与本机活动"
		}
		heading.Child(el.Text(scopeLabel).TextSize(11).TextColor(theme.Muted))
		section.Child(heading)
		for _, limit := range usage.RateLimits {
			name := limit.Name
			if name == "" {
				name = limit.ID
			}
			title := name
			if limit.PlanType != "" {
				title += " · " + limit.PlanType
			}
			card := el.Div().P(16).Bg(theme.Surface).Gap(12)
			if title != "" {
				card.Child(el.Text(title).TextSize(12).Medium().TextColor(theme.Muted))
			}
			windows := el.Div().Row().Wrap().Gap(20)
			for _, w := range []*agentrun.AccountRateLimitWindow{limit.Primary, limit.Secondary} {
				if w == nil {
					continue
				}
				percent := max(0, min(100, w.UsedPercent))
				barColor := theme.Primary
				labelColor := theme.PrimaryText
				if percent >= 90 {
					barColor = accessWarningColor()
					labelColor = barColor
				} else if percent >= 75 {
					barColor = theme.Warning
					labelColor = barColor
				}
				// Native clean progress bar avoids kit.Progress duplicating the percentage text.
				track := el.Div().WFull().H(el.Dp(6)).Rounded(3).Bg(theme.Subtle).Row().Child(
					el.Div().W(el.Frac(float32(percent) / 100)).HFull().Rounded(3).Bg(barColor),
				)
				reset := "重置时间未知"
				if w.ResetsAt > 0 {
					reset = "重置于 " + time.Unix(w.ResetsAt, 0).Local().Format("01-02 15:04")
				} else if percent == 0 {
					reset = "满额可用"
				}
				windows.Child(el.Div().Grow().MinW(el.Dp(220)).Gap(8).Child(
					el.Div().Row().Items(el.Center).Child(
						el.Text(usageWindowLabel(w.WindowDurationMins)).Grow().TextSize(13),
						el.Text(fmt.Sprintf("已用 %d%%", percent)).TextSize(13).Medium().TextColor(labelColor),
					),
					track,
					el.Text(reset).TextSize(11).TextColor(theme.Muted),
				))
			}
			card.Child(windows)
			if limit.QuotaRemaining != nil {
				card.Child(el.Text(fmt.Sprintf("剩余额度：%d", *limit.QuotaRemaining)).TextSize(12).TextColor(theme.Muted))
			}
			section.Child(cardRing(cardBorderColor, 12, card))
		}
		if len(usage.RateLimits) == 0 {
			section.Child(el.Text("此来源未提供账户限额").TextSize(12).TextColor(theme.Muted))
		}
		note := usage.Source
		if !usage.FetchedAt.IsZero() {
			note += " · 更新于 " + usage.FetchedAt.Local().Format("01-02 15:04 MST -07:00")
		}
		if note != "" {
			section.Child(el.Text(strings.TrimPrefix(note, " · ")).TextSize(11).TextColor(theme.Muted))
		}
		if usage.Warning != "" {
			section.Child(kit.Alert(usage.Warning).Size(kit.AlertSizeSmall).Tone(kit.ToneWarning).Render(cx))
		}
		root.Child(section)
	}
	errors := make([]string, 0, len(a.library.UsageErrors))
	for id := range a.library.UsageErrors {
		if a.library.UsageFilter != "" && a.library.UsageFilter != id {
			continue
		}
		errors = append(errors, id)
	}
	sort.Strings(errors)
	for _, id := range errors {
		root.Child(kit.Alert(usageProviderName(id) + "：" + a.library.UsageErrors[id]).Size(kit.AlertSizeSmall).Tone(kit.ToneDanger).Render(cx))
	}
	if len(a.library.Usage) == 0 {
		message := "暂无用量数据，请配置并登录支持用量查询的 Agent。"
		if a.library.UsageLoading {
			message = "正在加载用量…"
		}
		root.Child(el.Div().Py(32).Child(el.Text(message).TextSize(13).TextColor(theme.Muted)))
	}
	if len(aggregate.Daily) > 0 {
		key := fmt.Sprintf("%d/%s/%s", a.library.UsageVersion, a.library.UsageFilter, now.Format("2006-01-02"))
		if a.library.UsageChart == nil || a.library.UsageChartKey != key {
			labels := make([]string, 30)
			values := make([]float64, 30)
			for i := range labels {
				day := now.AddDate(0, 0, i-29).Format("2006-01-02")
				labels[i] = day[5:]
				values[i] = float64(aggregate.Daily[day])
			}
			a.library.UsageChart = kit.BarChart(labels, kit.Series{Name: "Token", Values: values}).Controls(false).Height(220).Format(usageAxisNumber).TooltipContent(func(_ *el.Context, point kit.ChartTooltip) el.Element {
				return el.Div().Gap(4).Child(el.Text(point.Label).TextSize(12), el.Text(formatNumber(int64(point.Values[0].Value))+" Token").TextSize(13).Medium())
			})
			a.library.UsageChartKey = key
		}
		a.library.UsageChart.SeriesStyle(0, kit.ChartSeriesStyle{Stroke: &theme.Primary, Fill: &theme.Primary})
		root.Child(cardRing(cardBorderColor, 12, el.Div().Bg(theme.Surface).P(16).Gap(12).Child(el.Text("近 30 天 Token 趋势").TextSize(14).Medium(), a.library.UsageChart.Render(cx))))
	}
	return scroll.Child(root)
}

func usageProviderName(id string) string {
	switch id {
	case "codex":
		return "Codex"
	case "claude":
		return "Claude Code"
	case "modu":
		return "Modu Code"
	case "pi":
		return "Pi"
	case "grok":
		return "Grok"
	case "trae":
		return "TRAE"
	case "agy":
		return "Antigravity CLI"
	case "dsh":
		return "DeepSeek Harness"
	}
	return id
}

func usageWindowLabel(minutes int64) string {
	if minutes <= 0 {
		return "用量窗口"
	}
	if minutes%1440 == 0 {
		return fmt.Sprintf("%d 天限额", minutes/1440)
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("%d 小时限额", minutes/60)
	}
	return fmt.Sprintf("%d 分钟限额", minutes)
}

func formatNumber(value int64) string {
	raw := fmt.Sprint(value)
	var groups []string
	for len(raw) > 3 {
		groups = append([]string{raw[len(raw)-3:]}, groups...)
		raw = raw[:len(raw)-3]
	}
	return strings.Join(append([]string{raw}, groups...), ",")
}
func (a *app) usageHeatmap(cx *el.Context, daily map[string]int64, now time.Time) el.Element {
	id := "usage-activity/" + a.library.UsageFilter
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	// Keep the same history when the sidebar or window changes width.
	const weeks = 53
	const cellSize = float32(14)
	start := end.AddDate(0, 0, -(weeks-1)*7-int(end.Weekday()))
	var visible []int64
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		if value := daily[day.Format("2006-01-02")]; value > 0 {
			visible = append(visible, value)
		}
	}
	sort.Slice(visible, func(i, j int) bool { return visible[i] < visible[j] })
	step := cellSize + 4
	totalGridW := float32(weeks)*cellSize + float32(max(0, weeks-1))*4
	monthRow := el.Div().ID(id + "/months").W(el.Dp(totalGridW)).H(el.Dp(16)).NoShrink()
	columns := el.Div().Row().Gap(4).NoShrink()
	lastMonth := ""
	lastLabelX := float32(-100)
	for week := 0; week < weeks; week++ {
		column := el.Div().Gap(4).NoShrink()
		weekStart := start.AddDate(0, 0, week*7)
		if m := weekStart.Format("1月"); m != lastMonth && !weekStart.After(end) {
			x := float32(week) * step
			// Avoid overlapping adjacent month labels on very narrow widths while
			// keeping each visible month anchored directly above its starting week.
			if x-lastLabelX >= 32 {
				monthRow.Child(el.Div().Absolute().Left(x).Top(0).Child(
					el.Text(m).TextSize(10.5).TextColor(theme.Muted).MaxLines(1),
				))
				lastLabelX = x
			}
			lastMonth = m
		}
		for weekday := 0; weekday < 7; weekday++ {
			date := start.AddDate(0, 0, week*7+weekday)
			tokens := daily[date.Format("2006-01-02")]
			level := 0
			if tokens > 0 && len(visible) > 0 {
				level = usageHeatLevel(tokens, visible)
			}
			fg := theme.Subtle
			if level > 0 {
				fg = theme.Primary
				fg.A = uint8(60 + level*48)
			}
			if date.After(end) {
				fg.A = 0
			}
			column.Child(el.Div().Size(el.Dp(cellSize)).NoShrink().Rounded(3).Bg(fg).Role("gridcell").Name(date.Format("2006-01-02") + " · " + formatNumber(tokens) + " Token"))
		}
		columns.Child(column)
	}
	grid := el.Div().ID(id).ScrollX().Scrollbars(el.ScrollbarHidden).Child(
		el.Div().Gap(6).NoShrink().Child(monthRow, columns),
	)
	plot := el.Div().Gap(6).Child(grid)
	offset, view, total := cx.ScrollStateX(id)
	if view == 0 {
		a.library.UsageHeatmapReady = ""
	} else if a.library.UsageHeatmapReady != id {
		offset = max(0, total-view)
		cx.ScrollToX(id, offset)
		a.library.UsageHeatmapReady = id
	}
	if view > 0 && total > view {
		// Keep the full hit area below the cells. Use measured dimensions so
		// rounding at fractional display scales cannot shift the endpoints.
		thumbWidth := view * view / total
		left := offset * view / total
		thumb := el.Div().Absolute().Left(left).Top(8).W(el.Dp(thumbWidth)).H(el.Dp(8)).Rounded(4).Bg(theme.Muted)
		travel := el.ScrollRange{Min: -offset, Max: total - view - offset}
		track := el.Div().ID(id+"/track").Role("scrollbar").Name("横向滚动热力图").WFull().H(el.Dp(24)).CursorPointer().
			OnScroll(travel, travel, func(e el.ScrollEvent) {
				offset = min(total-view, max(0, offset+e.X+e.Y))
				cx.ScrollToX(id, offset)
			}).
			OnDrag(func(e el.DragEvent) {
				switch e.Kind {
				case el.DragStart:
					a.library.UsageHeatmapGrab = e.X - left
					if e.X >= left && e.X <= left+thumbWidth {
						return
					}
					a.library.UsageHeatmapGrab = thumbWidth / 2
				case el.DragMove:
				default:
					return
				}
				x := (e.X - a.library.UsageHeatmapGrab) * total / view
				cx.ScrollToX(id, min(total-view, max(0, x)))
			}).Child(
			el.Div().Absolute().Left(0).Right(0).Top(8).H(el.Dp(8)).Rounded(4).Bg(theme.Subtle),
			thumb,
		)
		plot.Child(track)
	}
	legend := el.Div().Row().Items(el.Center).Gap(4).Child(el.Text("少").TextSize(10.5).TextColor(theme.Muted))
	for level := 0; level <= 4; level++ {
		c := theme.Subtle
		if level > 0 {
			c = theme.Primary
			c.A = uint8(60 + level*48)
		}
		legend.Child(el.Div().Size(el.Dp(10)).Rounded(2).Bg(c))
	}
	legend.Child(el.Text("多").TextSize(10.5).TextColor(theme.Muted))
	footer := el.Div().Row().Items(el.Center).Child(
		el.Div().Grow(),
		legend,
	)
	card := el.Div().Bg(theme.Surface).P(16).Gap(12).Child(
		el.Div().Row().Items(el.Center).Child(
			el.Text("活跃热力图").TextSize(14).Medium().Grow(),
			el.Text(fmt.Sprintf("近 %d 周 · 每日 Token", weeks)).TextSize(11.5).TextColor(theme.Muted),
		),
		plot,
		footer,
	)
	return cardRing(cardBorderColor, 12, card)
}

func usageAxisNumber(value float64) string {
	switch {
	case value >= 1e9:
		return fmt.Sprintf("%.1fB", value/1e9)
	case value >= 1e6:
		return fmt.Sprintf("%.0fM", value/1e6)
	case value >= 1e3:
		return fmt.Sprintf("%.0fK", value/1e3)
	default:
		return fmt.Sprintf("%.0f", value)
	}
}
