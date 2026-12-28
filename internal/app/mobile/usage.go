package mobile

import (
	"fmt"
	"image/color"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type mobileUsageSummary struct {
	Daily     map[string]int64
	Breakdown map[string]agentrun.AccountTokenBreakdown
	Today     int64
	Lifetime  int64
	Peak      int64
	Current   int64
	Longest   int64
	Active    int
	HasDaily  bool
	Available [4]bool // Lifetime, Peak, Current, Longest
}

func summarizeMobileUsage(usages []agentrun.AccountUsage, filter string, now time.Time) mobileUsageSummary {
	out := mobileUsageSummary{
		Daily:     map[string]int64{},
		Breakdown: map[string]agentrun.AccountTokenBreakdown{},
	}
	var individual *agentrun.AccountUsageSummary
	for i := range usages {
		usage := usages[i]
		if filter != "" && string(usage.Runtime) != filter {
			continue
		}
		individual = &usage.Summary
		if v := usage.Summary.LifetimeTokens; v != nil {
			out.Lifetime += max(0, *v)
			out.Available[0] = true
		}
		for _, day := range usage.DailyUsage {
			if _, err := time.Parse("2006-01-02", day.StartDate); err != nil {
				continue
			}
			out.Daily[day.StartDate] += max(0, day.Tokens)
			if day.Breakdown != nil {
				b := out.Breakdown[day.StartDate]
				b.Input += max(0, day.Breakdown.Input)
				b.Output += max(0, day.Breakdown.Output)
				b.CacheRead += max(0, day.Breakdown.CacheRead)
				b.CacheWrite += max(0, day.Breakdown.CacheWrite)
				out.Breakdown[day.StartDate] = b
			}
		}
	}

	todayKey := now.Local().Format("2006-01-02")
	out.Today = out.Daily[todayKey]

	var active []string
	var total int64
	for day, tokens := range out.Daily {
		total += tokens
		out.Peak = max(out.Peak, tokens)
		if tokens > 0 {
			active = append(active, day)
		}
	}
	out.Active = len(active)
	if len(out.Daily) > 0 {
		out.HasDaily = true
		out.Available = [4]bool{true, true, true, true}
		if out.Lifetime == 0 {
			out.Lifetime = total
		}
	}

	sort.Strings(active)
	var previous time.Time
	var streak int64
	for _, day := range active {
		date, _ := time.ParseInLocation("2006-01-02", day, now.Location())
		if !previous.IsZero() && date.Equal(previous.AddDate(0, 0, 1)) {
			streak++
		} else {
			streak = 1
		}
		out.Longest = max(out.Longest, streak)
		previous = date
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if !previous.IsZero() && !previous.Before(today.AddDate(0, 0, -1)) {
		out.Current = streak
	}

	if filter != "" && individual != nil {
		values := []*int64{
			individual.LifetimeTokens,
			individual.PeakDailyTokens,
			individual.CurrentStreakDays,
			individual.LongestStreakDays,
		}
		targets := []*int64{&out.Lifetime, &out.Peak, &out.Current, &out.Longest}
		for i, v := range values {
			if v != nil {
				*targets[i] = max(0, *v)
				out.Available[i] = true
			}
		}
	}
	return out
}

func formatCompactTokens(value int64) string {
	switch {
	case value >= 1_000_000_000:
		return fmt.Sprintf("%.2fB", float64(value)/1e9)
	case value >= 100_000_000:
		return fmt.Sprintf("%.0fM", float64(value)/1e6)
	case value >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(value)/1e6)
	case value >= 100_000:
		return fmt.Sprintf("%.0fK", float64(value)/1e3)
	case value >= 1_000:
		return fmt.Sprintf("%.1fK", float64(value)/1e3)
	default:
		return fmt.Sprintf("%d", value)
	}
}

func formatFullNumber(value int64) string {
	neg := value < 0
	if neg {
		value = -value
	}
	raw := fmt.Sprintf("%d", value)
	var groups []string
	for len(raw) > 3 {
		groups = append([]string{raw[len(raw)-3:]}, groups...)
		raw = raw[:len(raw)-3]
	}
	out := strings.Join(append([]string{raw}, groups...), ",")
	if neg {
		return "-" + out
	}
	return out
}

func usageWindowLabel(minutes int64) string {
	if minutes <= 0 {
		return "当前窗口"
	}
	if minutes%1440 == 0 {
		return fmt.Sprintf("%d 天限额", minutes/1440)
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("%d 小时限额", minutes/60)
	}
	return fmt.Sprintf("%d 分钟限额", minutes)
}

func formatResetCountdown(resetsAt int64, usedPercent int, now time.Time) string {
	if resetsAt <= 0 {
		if usedPercent == 0 {
			return "满额可用"
		}
		return "重置时间未知"
	}
	target := time.Unix(resetsAt, 0).Local()
	diff := target.Sub(now)
	clockStr := target.Format("15:04")
	if target.YearDay() != now.Local().YearDay() || target.Year() != now.Local().Year() {
		clockStr = target.Format("01/02 15:04")
	}
	if diff <= 0 {
		return "即将重置 · " + clockStr
	}
	mins := int(diff.Minutes())
	if mins < 1 {
		return "不到 1 分钟后重置"
	}
	if mins < 60 {
		return fmt.Sprintf("%d 分钟后重置 · %s", mins, clockStr)
	}
	hours := mins / 60
	remMins := mins % 60
	if hours < 24 {
		if remMins == 0 {
			return fmt.Sprintf("%d 小时后重置 · %s", hours, clockStr)
		}
		return fmt.Sprintf("%d 小时 %d 分后重置 · %s", hours, remMins, clockStr)
	}
	days := hours / 24
	remHours := hours % 24
	if remHours == 0 {
		return fmt.Sprintf("%d 天后重置 · %s", days, clockStr)
	}
	return fmt.Sprintf("%d 天 %d 小时后重置 · %s", days, remHours, clockStr)
}

func usageScopeLabel(u agentrun.AccountUsage) string {
	scope := u.DailyUsageScope
	if scope == "" {
		scope = u.Scope
	}
	switch scope {
	case agentrun.AccountUsageScopeAccount:
		return "账户"
	case agentrun.AccountUsageScopeDevice:
		return "本机"
	case agentrun.AccountUsageScopeMixed:
		return "账户与本机"
	default:
		return ""
	}
}

func usageHeatLevel(tokens int64, sorted []int64) int {
	if tokens <= 0 || len(sorted) == 0 {
		return 0
	}
	for i, ratio := range []float64{0.25, 0.5, 0.75, 1} {
		if tokens <= sorted[int(float64(len(sorted)-1)*ratio)] {
			return i + 1
		}
	}
	return 4
}

func usageHeatCellColor(level int) color.NRGBA {
	if level <= 0 {
		return ui.subtle
	}
	c := ui.accent
	if ui.dark {
		alphas := [4]uint8{78, 128, 186, 255}
		c.A = alphas[min(3, level-1)]
		return c
	}
	alphas := [4]uint8{58, 112, 178, 255}
	c.A = alphas[min(3, level-1)]
	return c
}

func quotaBarTone(percent int) (barClr, labelClr color.NRGBA) {
	switch {
	case percent >= 90:
		return ui.danger, ui.danger
	case percent >= 75:
		return ui.warning, ui.warning
	default:
		return ui.accent, ui.accentInk
	}
}

func (a *client) renderUsage(cx *el.Context, root *el.DivEl) {
	now := time.Now()
	if a.usageRangeDays != 30 {
		a.usageRangeDays = 14
	}
	if a.usageFilter != "" {
		found := false
		for _, item := range a.usageItems {
			if string(item.Runtime) == a.usageFilter {
				found = true
				break
			}
		}
		if !found {
			a.usageFilter = ""
		}
	}

	vw, _ := a.usableSize(cx)
	wide := a.usesWorkspaceShell(vw)
	dw := a.detailPaneWidth(cx)

	buildFilterStrip := func() el.Element {
		filterRow := row().Gap(6).NoShrink()
		addChip := func(id, label string, withIcon bool) {
			active := a.usageFilter == id
			bg, border, fg := ui.surface, ui.seam, ui.muted
			if active {
				bg, border, fg = ui.accentSoft, ui.accentBorder, ui.accentInk
			}
			chip := row().Name("筛选 "+label).Gap(6).H(el.Dp(32)).Px(11).Rounded(16).NoShrink().
				Bg(bg).Border(1, border).
				Active(func(s *el.Style) { s.Bg(ui.subtle) }).
				OnClick(func() {
					a.usageFilter = id
					a.usageSelectedDay = ""
				})
			if withIcon {
				chip.Child(runtimeMark(cx, id, 14))
			}
			txt := el.Text(label).TextSize(captionSize).TextColor(fg)
			if active {
				txt.Bold()
			} else {
				txt.Medium()
			}
			chip.Child(txt)
			filterRow.Child(chip)
		}
		addChip("", "全部", false)
		for _, item := range a.usageItems {
			id := string(item.Runtime)
			addChip(id, agentName(id), true)
		}
		return filterRow
	}

	inlineHeaderFilter := wide && len(a.usageItems) > 1 && dw >= 620
	if wide {
		right := row().Gap(8).NoShrink()
		if inlineHeaderFilter {
			right.Child(buildFilterStrip())
		}
		right.Child(toolbarSpinButton(cx, "refresh-cw", "刷新用量", a.usageLoading, func() { a.loadUsage(true) }))
		root.Child(tabletDetailHeader(
			a.sidebarToggleButton(cx),
			el.Div().Grow().W(el.Dp(0)).Gap(1).Child(
				el.Text("用量").TextSize(navTitleSize).Bold().TextColor(ui.ink).MaxLines(1),
				el.Text(a.device.Name).TextSize(microSize).TextColor(ui.muted).MaxLines(1),
			),
			right,
		))
	} else {
		topBar := row().Gap(10).Px(16).Pt(10).Pb(8).NoShrink().Bg(ui.canvas).Child(
			subtleIconButton(cx, "chevron-left", "返回", func() { a.finishBack() }),
			el.Div().Grow().W(el.Dp(0)).Gap(1).Child(
				el.Text("用量").TextSize(navTitleSize+1).Bold().TextColor(ui.ink).MaxLines(1),
				el.Text(a.device.Name).TextSize(microSize).TextColor(ui.muted).MaxLines(1),
			),
			spinningIconButton(cx, "refresh-cw", "刷新用量", a.usageLoading, func() { a.loadUsage(true) }),
		)
		root.Child(topBar)
	}

	panel := body("usage-" + a.device.ID).Pt(4).Pb(36).Gap(14)
	if wide {
		panel.Px(a.detailInsetX(cx, usageReadingMaxW, 24)).Pt(20).Pb(36).Gap(18)
	}

	if a.usageErr != "" {
		panel.Child(
			row().Gap(10).Px(14).Py(11).Rounded(13).Bg(ui.dangerSoft).Border(1, ui.dangerBorder).NoShrink().Child(
				assets.Lucide(cx, "triangle-alert", 16, ui.danger),
				el.Text(a.usageErr).Grow().TextSize(captionSize).TextColor(ui.danger).LineHeight(1.35),
				row().Px(10).Py(5).Rounded(9).Bg(ui.surface).Border(1, ui.dangerBorder).Name("重试加载用量").
					Active(func(s *el.Style) { s.Bg(ui.subtle) }).
					OnClick(func() { a.loadUsage(true) }).
					Child(el.Text("重试").TextSize(microSize).Bold().TextColor(ui.danger)),
			),
		)
	}

	// First-load calm loading state.
	if len(a.usageItems) == 0 && a.usageLoading {
		panel.Child(
			el.Div().Mt(28).P(28).Rounded(16).Bg(ui.surface).Border(1, ui.seam).Items(el.Center).Gap(12).Child(
				spinningIconButton(cx, "loader-circle", "加载中", true, nil),
				el.Text("正在读取电脑端用量…").Bold().TextSize(taskTitleSize).TextColor(ui.ink),
				el.Text("正在向 "+a.device.Name+" 查询各 Agent 限额与近期消耗").
					TextSize(captionSize).TextColor(ui.muted).TextAlign(el.Center).LineHeight(1.45),
			),
		)
		root.Child(panel)
		return
	}

	// Empty state when host returned no supported usage providers.
	if len(a.usageItems) == 0 {
		panel.Child(
			el.Div().Mt(28).P(24).Rounded(16).Bg(ui.surface).Border(1, ui.seam).Items(el.Center).Gap(10).Child(
				el.Div().W(el.Dp(48)).H(el.Dp(48)).Rounded(14).Bg(ui.accentSoft).Center().Child(
					assets.Lucide(cx, "chart-no-axes-column", 22, ui.accentInk),
				),
				el.Text("暂无用量数据").Bold().TextSize(navTitleSize).TextColor(ui.ink),
				el.Text("电脑端当前没有可查询用量的 Agent，请先在桌面端登录 Codex 或 Claude Code 后点击右上角刷新。").
					TextSize(subSize).TextColor(ui.muted).TextAlign(el.Center).LineHeight(1.45),
				el.Div().Pt(4).Child(softButton(cx, "refresh-cw", "重新查询", func() { a.loadUsage(true) })),
			),
		)
		root.Child(panel)
		return
	}

	// 1. Horizontal provider filter strip (only shown when > 1 provider and not already in tablet header).
	if len(a.usageItems) > 1 && !inlineHeaderFilter {
		panel.Child(
			el.Div().ID("usage-filter-strip").ScrollX().Scrollbars(el.ScrollbarHidden).NoShrink().Child(buildFilterStrip()),
		)
	}

	filtered := make([]agentrun.AccountUsage, 0, len(a.usageItems))
	for _, item := range a.usageItems {
		if a.usageFilter != "" && string(item.Runtime) != a.usageFilter {
			continue
		}
		filtered = append(filtered, item)
	}

	// 2. Real-time Rate Limits & Quota Headroom (2-column grid on wide tablet panes).
	var quotaCards []el.Element
	for _, item := range filtered {
		if len(item.RateLimits) > 0 || item.Warning != "" {
			quotaCards = append(quotaCards, a.renderUsageQuotaCard(cx, item, now))
		}
	}
	if len(quotaCards) > 0 {
		quotaSection := el.Div().Gap(10).Child(sectionLabel("实时限额"))
		if wide && dw >= 660 && len(quotaCards) > 1 {
			for i := 0; i < len(quotaCards); i += 2 {
				gridRow := el.Div().Row().Gap(14).Items(el.Stretch)
				gridRow.Child(el.Div().Grow().W(el.Dp(0)).Child(quotaCards[i]))
				if i+1 < len(quotaCards) {
					gridRow.Child(el.Div().Grow().W(el.Dp(0)).Child(quotaCards[i+1]))
				} else {
					gridRow.Child(el.Div().Grow().W(el.Dp(0)))
				}
				quotaSection.Child(gridRow)
			}
		} else {
			for _, c := range quotaCards {
				quotaSection.Child(c)
			}
		}
		panel.Child(quotaSection)
	}

	// 3. Unified Editorial Summary Ledger (no 4-box KPI grid, no nested cards).
	summary := summarizeMobileUsage(a.usageItems, a.usageFilter, now)
	if summary.Available[0] || summary.HasDaily {
		panel.Child(a.renderUsageLedger(cx, summary, now))
	}

	// 4. Interactive Daily Token Trend (14d / 30d toggle + tappable day breakdown).
	if summary.HasDaily {
		panel.Child(a.renderUsageTrendCard(cx, summary, now))
		panel.Child(a.renderUsageHeatmapCard(cx, summary, now))
	}

	// 5. Providers without rate-limit buckets still show their source & freshness footer.
	var sourceNotes []string
	for _, item := range filtered {
		if len(item.RateLimits) > 0 {
			continue
		}
		parts := []string{agentName(string(item.Runtime))}
		if sc := usageScopeLabel(item); sc != "" {
			parts = append(parts, sc+"统计")
		}
		if !item.FetchedAt.IsZero() {
			parts = append(parts, "更新于 "+item.FetchedAt.Local().Format("15:04"))
		}
		sourceNotes = append(sourceNotes, strings.Join(parts, " · "))
	}
	if len(sourceNotes) > 0 {
		panel.Child(
			el.Div().Px(4).Gap(3).Child(
				el.Text(strings.Join(sourceNotes, "\n")).TextSize(microSize).TextColor(ui.faint).LineHeight(1.45),
			),
		)
	}

	root.Child(panel)
}

func (a *client) renderUsageQuotaCard(cx *el.Context, usage agentrun.AccountUsage, now time.Time) el.Element {
	id := string(usage.Runtime)
	cardEl := el.Div().Rounded(16).Bg(ui.surface).Border(1, ui.seam).P(15).Gap(12)

	// Header row: runtime icon + name + plan badge + scope tag.
	hdr := row().Gap(9).Child(
		agentIconBadge(cx, id, 28, 16),
		el.Text(agentName(id)).Bold().TextSize(taskTitleSize).TextColor(ui.ink),
	)
	plan := ""
	for _, l := range usage.RateLimits {
		if p := strings.TrimSpace(l.PlanType); p != "" {
			plan = p
			break
		}
	}
	if plan != "" {
		hdr.Child(
			el.Div().Px(7).Py(2).Rounded(7).Bg(ui.subtle).Child(
				el.Text(plan).TextSize(microSize).Medium().TextColor(ui.muted),
			),
		)
	}
	hdr.Child(el.Div().Grow())
	if sc := usageScopeLabel(usage); sc != "" {
		hdr.Child(el.Text(sc).TextSize(microSize).TextColor(ui.faint))
	}
	cardEl.Child(hdr)

	for li, limit := range usage.RateLimits {
		if li > 0 {
			cardEl.Child(rule())
		}
		if len(usage.RateLimits) > 1 {
			bucketTitle := strings.TrimSpace(limit.Name)
			if bucketTitle == "" {
				bucketTitle = strings.TrimSpace(limit.ID)
			}
			if bucketTitle != "" {
				cardEl.Child(el.Text(bucketTitle).TextSize(captionSize).Medium().TextColor(ui.muted))
			}
		}

		windows := make([]*agentrun.AccountRateLimitWindow, 0, 2)
		if limit.Primary != nil {
			windows = append(windows, limit.Primary)
		}
		if limit.Secondary != nil {
			windows = append(windows, limit.Secondary)
		}
		for wi, w := range windows {
			pct := max(0, min(100, w.UsedPercent))
			rem := max(0, 100-pct)
			barClr, labelClr := quotaBarTone(pct)

			track := el.Div().WFull().H(el.Dp(8)).Rounded(4).Bg(ui.subtle).Row()
			if pct > 0 {
				fill := el.Div().W(el.Frac(float32(pct) / 100)).HFull().Rounded(4).Bg(barClr)
				track.Child(fill)
			}

			winBlock := el.Div().Gap(6).Child(
				row().Gap(8).Child(
					el.Text(usageWindowLabel(w.WindowDurationMins)).TextSize(subSize).Medium().TextColor(ui.ink).Grow(),
					el.Text(fmt.Sprintf("%d%%", pct)).Mono().TextSize(subSize).Bold().TextColor(labelClr),
				),
				track,
				row().Gap(8).Child(
					el.Text(fmt.Sprintf("剩余 %d%%", rem)).TextSize(microSize).TextColor(ui.muted),
					el.Div().Grow(),
					el.Text(formatResetCountdown(w.ResetsAt, pct, now)).TextSize(microSize).TextColor(ui.faint).MaxLines(1),
				),
			)
			if wi > 0 {
				winBlock.Pt(4)
			}
			cardEl.Child(winBlock)
		}

		// Optional native credits / quota remaining line.
		var extraParts []string
		if limit.QuotaRemaining != nil {
			if limit.QuotaLimit != nil && *limit.QuotaLimit > 0 {
				extraParts = append(extraParts, fmt.Sprintf("剩余额度 %s / %s", formatFullNumber(int64(*limit.QuotaRemaining)), formatFullNumber(int64(*limit.QuotaLimit))))
			} else {
				extraParts = append(extraParts, fmt.Sprintf("剩余额度 %s", formatFullNumber(int64(*limit.QuotaRemaining))))
			}
		}
		if limit.Credits != nil && limit.Credits.HasCredits {
			if limit.Credits.Unlimited {
				extraParts = append(extraParts, "无限额度")
			} else if bal := strings.TrimSpace(limit.Credits.Balance); bal != "" {
				extraParts = append(extraParts, "余额 "+bal)
			}
		}
		if len(extraParts) > 0 {
			cardEl.Child(
				row().Gap(6).Pt(2).Child(
					assets.Lucide(cx, "zap", 13, ui.accentInk),
					el.Text(strings.Join(extraParts, " · ")).TextSize(captionSize).Medium().TextColor(ui.muted),
				),
			)
		}
	}

	if usage.Warning != "" {
		cardEl.Child(
			row().Gap(8).Px(10).Py(8).Rounded(10).Bg(ui.warningSoft).Border(1, ui.warningBorder).Child(
				assets.Lucide(cx, "triangle-alert", 14, ui.warning),
				el.Text(usage.Warning).Grow().TextSize(captionSize).TextColor(ui.warning).LineHeight(1.35),
			),
		)
	}

	if !usage.FetchedAt.IsZero() {
		meta := "更新于 " + usage.FetchedAt.Local().Format("01/02 15:04")
		if s := strings.TrimSpace(usage.Source); s != "" {
			meta = s + " · " + meta
		}
		cardEl.Child(el.Text(meta).TextSize(microSize).TextColor(ui.faint).MaxLines(1))
	}

	return cardEl
}

func (a *client) renderUsageLedger(cx *el.Context, s mobileUsageSummary, now time.Time) el.Element {
	ledger := el.Div().Rounded(16).Bg(ui.surface).Border(1, ui.seam)

	// Top focus strip: Today's usage (or Lifetime if today is 0 and no daily series).
	leadLabel := "今日 Token"
	leadVal := formatCompactTokens(s.Today)
	leadSub := now.Local().Format("01月02日")
	if !s.HasDaily && s.Available[0] {
		leadLabel = "累计 Token"
		leadVal = formatCompactTokens(s.Lifetime)
		leadSub = "历史总计"
	} else if s.Today > 0 {
		leadSub = formatFullNumber(s.Today) + " Token"
	} else {
		leadSub = "今日暂无消耗"
	}

	lifetimeText := "—"
	if s.Available[0] {
		lifetimeText = formatCompactTokens(s.Lifetime)
	}
	peakText := "—"
	if s.Available[1] {
		peakText = formatCompactTokens(s.Peak)
	}
	longestVal, longestUnit := "—", ""
	if s.Available[3] {
		longestVal, longestUnit = fmt.Sprintf("%d", s.Longest), "天"
	}

	vw, _ := a.usableSize(cx)
	if a.usesWorkspaceShell(vw) && a.detailPaneWidth(cx) >= 620 {
		// Tablet 4-column horizontal KPI ledger bar.
		vRule := func() el.Element { return el.Div().W(el.Dp(1)).H(el.Dp(48)).NoShrink().Bg(ui.seam) }
		leadCol := el.Div().Grow().W(el.Dp(0)).Px(16).Py(14).Gap(4)
		leadTop := row().Gap(8).Child(el.Text(leadLabel).TextSize(captionSize).Medium().TextColor(ui.muted))
		if s.Available[2] {
			pillBg, pillFg, dotClr := ui.subtle, ui.muted, ui.faint
			if s.Current > 0 {
				pillBg, pillFg, dotClr = ui.accentSoft, ui.accentInk, ui.accent
			}
			leadTop.Child(
				row().Gap(4).Px(7).Py(2).Rounded(8).Bg(pillBg).NoShrink().Child(
					el.Div().W(el.Dp(5)).H(el.Dp(5)).Rounded(3).Bg(dotClr),
					el.Text(fmt.Sprintf("连续 %d 天", s.Current)).TextSize(10).Bold().TextColor(pillFg),
				),
			)
		}
		leadCol.Child(
			leadTop,
			el.Text(leadVal).Mono().TextSize(24).Bold().TextColor(ui.ink).MaxLines(1),
			el.Text(leadSub).TextSize(microSize).TextColor(ui.faint).MaxLines(1),
		)
		statCol := func(label, val, unitStr, sub string) el.Element {
			valRow := row().Gap(3).Items(el.End).Child(
				el.Text(val).Mono().TextSize(20).Bold().TextColor(ui.ink).MaxLines(1),
			)
			if unitStr != "" {
				valRow.Child(el.Text(unitStr).TextSize(captionSize).Medium().TextColor(ui.muted).Pb(2))
			}
			col := el.Div().Grow().W(el.Dp(0)).Px(16).Py(14).Gap(4).Child(
				el.Text(label).TextSize(captionSize).Medium().TextColor(ui.muted).MaxLines(1),
				valRow,
			)
			if sub != "" {
				col.Child(el.Text(sub).TextSize(microSize).TextColor(ui.faint).MaxLines(1))
			}
			return col
		}
		return ledger.Child(
			row().Gap(0).Child(
				leadCol,
				vRule(),
				statCol("累计 Token", lifetimeText, "", "历史总消耗"),
				vRule(),
				statCol("单日峰值", peakText, "", "最高单日"),
				vRule(),
				statCol("最长连续", longestVal, longestUnit, fmt.Sprintf("活跃 %d 天", s.Active)),
			),
		)
	}

	topBlock := row().Gap(12).Px(16).Py(15).Items(el.Center).Child(
		el.Div().Grow().W(el.Dp(0)).Gap(4).Child(
			el.Text(leadLabel).TextSize(captionSize).Medium().TextColor(ui.muted),
			el.Text(leadVal).Mono().TextSize(28).Bold().TextColor(ui.ink).MaxLines(1),
			el.Text(leadSub).TextSize(microSize).TextColor(ui.faint).MaxLines(1),
		),
	)
	if s.Available[2] {
		streakLabel := fmt.Sprintf("连续 %d 天", s.Current)
		pillBg, pillFg, dotClr := ui.subtle, ui.muted, ui.faint
		if s.Current > 0 {
			pillBg, pillFg, dotClr = ui.accentSoft, ui.accentInk, ui.accent
		}
		topBlock.Child(
			row().Gap(6).Px(10).Py(6).Rounded(12).Bg(pillBg).NoShrink().Child(
				el.Div().W(el.Dp(6)).H(el.Dp(6)).Rounded(3).Bg(dotClr),
				el.Text(streakLabel).TextSize(captionSize).Bold().TextColor(pillFg),
			),
		)
	}
	ledger.Child(topBlock, rule())

	// Bottom 3-column hairline-separated ledger strip.
	statCell := func(label, val, unitStr string) el.Element {
		valRow := row().Gap(3).Items(el.End).Child(
			el.Text(val).Mono().TextSize(taskTitleSize + 1).Bold().TextColor(ui.ink).MaxLines(1),
		)
		if unitStr != "" {
			valRow.Child(el.Text(unitStr).TextSize(microSize).Medium().TextColor(ui.muted).Pb(1))
		}
		return el.Div().Grow().W(el.Dp(0)).Px(12).Py(12).Gap(4).Child(
			el.Text(label).TextSize(microSize).TextColor(ui.muted).MaxLines(1),
			valRow,
		)
	}
	vRule := func() el.Element { return el.Div().W(el.Dp(1)).H(el.Dp(36)).NoShrink().Bg(ui.seam) }

	ledger.Child(
		row().Gap(0).Child(
			statCell("累计 Token", lifetimeText, ""),
			vRule(),
			statCell("单日峰值", peakText, ""),
			vRule(),
			statCell("最长连续", longestVal, longestUnit),
		),
	)
	return ledger
}

func (a *client) resolveSelectedUsageDay(s mobileUsageSummary, days []string) string {
	if a.usageSelectedDay != "" {
		if slices.Contains(days, a.usageSelectedDay) {
			return a.usageSelectedDay
		}
		if _, ok := s.Daily[a.usageSelectedDay]; ok {
			return a.usageSelectedDay
		}
	}
	for i := len(days) - 1; i >= 0; i-- {
		if s.Daily[days[i]] > 0 {
			return days[i]
		}
	}
	if len(days) > 0 {
		return days[len(days)-1]
	}
	return ""
}

func (a *client) renderUsageTrendCard(cx *el.Context, s mobileUsageSummary, now time.Time) el.Element {
	n := a.usageRangeDays
	if n != 30 {
		n = 14
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	days := make([]string, n)
	var maxVal int64
	var rangeTotal int64
	for i := 0; i < n; i++ {
		d := today.AddDate(0, 0, -(n-1)+i).Format("2006-01-02")
		days[i] = d
		v := s.Daily[d]
		rangeTotal += v
		if v > maxVal {
			maxVal = v
		}
	}

	selected := a.resolveSelectedUsageDay(s, days)
	selTokens := s.Daily[selected]

	// Segmented 14d / 30d pill (comfortable 30dp tap targets).
	rangeSeg := row().Gap(2).P(2).Rounded(10).Bg(ui.subtle).NoShrink()
	for _, opt := range []int{14, 30} {
		opt := opt
		active := n == opt
		pill := row().Name(fmt.Sprintf("近 %d 天", opt)).Px(10).H(el.Dp(30)).Rounded(8).Justify(el.Center).
			OnClick(func() { a.usageRangeDays = opt })
		fg := ui.muted
		if active {
			pill.Bg(ui.surface)
			fg = ui.ink
		}
		txt := el.Text(fmt.Sprintf("%d天", opt)).TextSize(microSize).TextColor(fg)
		if active {
			txt.Bold()
		} else {
			txt.Medium()
		}
		rangeSeg.Child(pill.Child(txt))
	}

	cardEl := el.Div().Rounded(16).Bg(ui.surface).Border(1, ui.seam).P(15).Gap(12)
	cardEl.Child(
		row().Gap(8).Child(
			el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
				el.Text("每日消耗趋势").Bold().TextSize(taskTitleSize).TextColor(ui.ink),
				el.Text(fmt.Sprintf("近 %d 天共 %s Token", n, formatCompactTokens(rangeTotal))).TextSize(microSize).TextColor(ui.muted),
			),
			rangeSeg,
		),
	)

	// Selected day live readout strip.
	if selected != "" {
		selLabel := selected[5:]
		if selected == today.Format("2006-01-02") {
			selLabel = "今天 · " + selLabel
		}
		readout := el.Div().Rounded(11).Bg(ui.canvas).Border(1, ui.seam).Px(12).Py(9).Gap(6).Child(
			row().Gap(6).Child(
				el.Div().W(el.Dp(7)).H(el.Dp(7)).Rounded(4).Bg(ui.accent),
				el.Text(selLabel).TextSize(captionSize).Medium().TextColor(ui.muted),
				el.Div().Grow(),
				el.Text(formatFullNumber(selTokens)).Mono().TextSize(captionSize).Bold().TextColor(ui.ink),
				el.Text("Token").TextSize(microSize).TextColor(ui.faint),
			),
		)
		if bd, ok := s.Breakdown[selected]; ok && (bd.Input > 0 || bd.Output > 0 || bd.CacheRead > 0) {
			bdRow := row().Gap(12).Wrap()
			addMetric := func(label string, v int64) {
				if v <= 0 {
					return
				}
				bdRow.Child(row().Gap(4).NoShrink().Child(
					el.Text(label).TextSize(microSize).TextColor(ui.faint),
					el.Text(formatCompactTokens(v)).Mono().TextSize(microSize).Medium().TextColor(ui.muted),
				))
			}
			addMetric("输入", bd.Input)
			addMetric("输出", bd.Output)
			addMetric("缓存", bd.CacheRead)
			readout.Child(bdRow)
		}
		cardEl.Child(readout)
	}

	// Custom crisp bar plot (zero clipped axes, every bar tappable).
	plotH := float32(108)
	if vw, _ := a.usableSize(cx); a.usesWorkspaceShell(vw) {
		plotH = 136
	}
	barGap := float32(5)
	barRadius := float32(4)
	if n == 30 {
		barGap = 2
		barRadius = 2
	}
	barsRow := el.Div().Row().WFull().H(el.Dp(plotH)).Gap(barGap).Items(el.End)
	mutedBar := ui.accent
	if ui.dark {
		mutedBar.A = 128
	} else {
		mutedBar.A = 128
	}
	for _, day := range days {
		day := day
		v := s.Daily[day]
		isSel := day == selected
		barH := float32(3)
		clr := ui.subtle
		if v > 0 && maxVal > 0 {
			barH = max(5, float32(v)/float32(maxVal)*(plotH-6))
			if isSel {
				clr = ui.accent
			} else {
				clr = mutedBar
			}
		} else if isSel {
			clr = ui.border
		}
		col := el.Div().Grow().W(el.Dp(0)).HFull().Justify(el.End).Name("查看 " + day).
			OnClick(func() { a.usageSelectedDay = day }).
			Child(
				el.Div().WFull().H(el.Dp(barH)).RoundedCorners(barRadius, barRadius, 1, 1).Bg(clr),
			)
		barsRow.Child(col)
	}

	// Baseline + 3 clean anchor dates (start / midpoint / today).
	midIdx := len(days) / 2
	axisLabels := row().Gap(8).Pt(2).Child(
		el.Text(days[0][5:]).Mono().TextSize(microSize).TextColor(ui.faint),
		el.Div().Grow(),
		el.Text(days[midIdx][5:]).Mono().TextSize(microSize).TextColor(ui.faint),
		el.Div().Grow(),
		el.Text("今天").TextSize(microSize).Medium().TextColor(ui.muted),
	)

	cardEl.Child(
		el.Div().Gap(4).Child(barsRow, rule(), axisLabels),
	)
	return cardEl
}

func (a *client) renderUsageHeatmapCard(cx *el.Context, s mobileUsageSummary, now time.Time) el.Element {
	vw, _ := a.usableSize(cx)
	if vw <= 0 {
		vw = 390
	}
	// Fit exact whole weeks cleanly edge-to-edge inside the card without
	// horizontal scroll fighting vertical page scroll. On iPad, measure against
	// the detail pane width rather than the full viewport width.
	const cell = float32(13)
	const gap = float32(3)
	step := cell + gap
	maxWeeks := 26
	availW := max(180, vw-64)
	if a.usesWorkspaceShell(vw) {
		dw := min(usageReadingMaxW, max(float32(320), a.detailPaneWidth(cx)-48))
		availW = max(180, dw-32)
		maxWeeks = 44
	}
	weeks := int((availW + gap) / step)
	weeks = max(12, min(maxWeeks, weeks))

	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	start := end.AddDate(0, 0, -(weeks-1)*7-int(end.Weekday()))

	var visible []int64
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		if v := s.Daily[day.Format("2006-01-02")]; v > 0 {
			visible = append(visible, v)
		}
	}
	sort.Slice(visible, func(i, j int) bool { return visible[i] < visible[j] })

	totalW := float32(weeks)*cell + float32(max(0, weeks-1))*gap
	monthRow := el.Div().W(el.Dp(totalW)).H(el.Dp(15)).NoShrink()
	cols := el.Div().Row().Gap(gap).NoShrink()
	lastMonth := ""
	lastLabelX := float32(-100)

	for w := 0; w < weeks; w++ {
		col := el.Div().Gap(gap).NoShrink()
		weekStart := start.AddDate(0, 0, w*7)
		if m := weekStart.Format("1月"); m != lastMonth && !weekStart.After(end) {
			x := float32(w) * step
			if x-lastLabelX >= 30 {
				monthRow.Child(el.Div().Absolute().Left(x).Top(0).Child(
					el.Text(m).TextSize(10).TextColor(ui.faint).MaxLines(1),
				))
				lastLabelX = x
			}
			lastMonth = m
		}
		for wd := 0; wd < 7; wd++ {
			date := start.AddDate(0, 0, w*7+wd)
			key := date.Format("2006-01-02")
			tokens := s.Daily[key]
			level := 0
			if tokens > 0 && len(visible) > 0 {
				level = usageHeatLevel(tokens, visible)
			}
			fg := usageHeatCellColor(level)
			if date.After(end) {
				fg = transparent()
			}
			sq := el.Div().W(el.Dp(cell)).H(el.Dp(cell)).NoShrink().Rounded(3).Bg(fg)
			if !date.After(end) {
				k := key
				if a.usageSelectedDay == k {
					sq.Border(1.5, ui.ink)
				}
				sq.Name(k).OnClick(func() { a.usageSelectedDay = k })
			}
			col.Child(sq)
		}
		cols.Child(col)
	}

	legend := row().Gap(4).NoShrink().Child(el.Text("少").TextSize(10).TextColor(ui.faint))
	for level := 0; level <= 4; level++ {
		legend.Child(el.Div().W(el.Dp(10)).H(el.Dp(10)).Rounded(2).Bg(usageHeatCellColor(level)))
	}
	legend.Child(el.Text("多").TextSize(10).TextColor(ui.faint))

	return el.Div().Rounded(16).Bg(ui.surface).Border(1, ui.seam).P(15).Gap(10).Child(
		row().Gap(8).Child(
			el.Text("活跃热力图").Bold().TextSize(taskTitleSize).TextColor(ui.ink).Grow(),
			el.Text(fmt.Sprintf("近 %d 周 · 活跃 %d 天", weeks, len(visible))).TextSize(microSize).TextColor(ui.muted),
		),
		el.Div().Items(el.Center).Child(
			el.Div().Gap(5).NoShrink().Child(monthRow, cols),
		),
		row().Child(el.Div().Grow(), legend),
	)
}
