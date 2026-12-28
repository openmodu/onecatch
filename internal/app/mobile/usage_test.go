package mobile

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func i64ptr(v int64) *int64 { return &v }

func TestSummarizeMobileUsageMergesProvidersAndComputesStreaks(t *testing.T) {
	now := time.Date(2026, 12, 28, 9, 30, 0, 0, time.Local)
	usages := []agentrun.AccountUsage{
		{
			Runtime: "codex",
			DailyUsage: []agentrun.AccountDailyUsage{
				{StartDate: "2026-12-26", Tokens: 1_200_000, Breakdown: &agentrun.AccountTokenBreakdown{Input: 800_000, Output: 200_000, CacheRead: 200_000}},
				{StartDate: "2026-12-27", Tokens: 2_500_000},
				{StartDate: "2026-12-28", Tokens: 900_000},
			},
			Summary: agentrun.AccountUsageSummary{LifetimeTokens: i64ptr(4_600_000)},
		},
		{
			Runtime: "claude",
			DailyUsage: []agentrun.AccountDailyUsage{
				{StartDate: "2026-12-27", Tokens: 1_500_000},
				{StartDate: "2026-12-28", Tokens: 600_000},
			},
			Summary: agentrun.AccountUsageSummary{LifetimeTokens: i64ptr(2_100_000)},
		},
	}

	all := summarizeMobileUsage(usages, "", now)
	if all.Today != 1_500_000 {
		t.Fatalf("all.Today = %d, want 1500000", all.Today)
	}
	if all.Peak != 4_000_000 {
		t.Fatalf("all.Peak = %d, want 4000000", all.Peak)
	}
	if all.Lifetime != 6_700_000 {
		t.Fatalf("all.Lifetime = %d, want 6700000", all.Lifetime)
	}
	if all.Current != 3 || all.Longest != 3 {
		t.Fatalf("streaks = (%d, %d), want (3, 3)", all.Current, all.Longest)
	}

	onlyClaude := summarizeMobileUsage(usages, "claude", now)
	if onlyClaude.Today != 600_000 || onlyClaude.Current != 2 || onlyClaude.Lifetime != 2_100_000 {
		t.Fatalf("onlyClaude = %+v", onlyClaude)
	}
}

func TestUsageFormatters(t *testing.T) {
	if got := formatCompactTokens(1_540_000); got != "1.5M" {
		t.Fatalf("formatCompactTokens(1.54M) = %q", got)
	}
	if got := formatCompactTokens(2_345_000_000); got != "2.35B" {
		t.Fatalf("formatCompactTokens(2.35B) = %q", got)
	}
	if got := formatCompactTokens(84_200); got != "84.2K" {
		t.Fatalf("formatCompactTokens(84.2K) = %q", got)
	}
	if got := usageWindowLabel(300); got != "5 小时限额" {
		t.Fatalf("usageWindowLabel(300) = %q", got)
	}
	if got := usageWindowLabel(10080); got != "7 天限额" {
		t.Fatalf("usageWindowLabel(10080) = %q", got)
	}
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.Local)
	inTwoHours := now.Add(2*time.Hour + 15*time.Minute).Unix()
	if got := formatResetCountdown(inTwoHours, 68, now); got != "2 小时 15 分后重置 · 12:15" {
		t.Fatalf("formatResetCountdown = %q", got)
	}
}

func TestUsagePageRendersQuotaTrendAndEmptyStates(t *testing.T) {
	applyTheme(false)
	now := time.Now()
	a := &client{
		page:   usage,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		usageItems: []agentrun.AccountUsage{
			{
				Runtime:   "codex",
				Scope:     agentrun.AccountUsageScopeAccount,
				Source:    "Codex App Server",
				FetchedAt: now,
				RateLimits: []agentrun.AccountRateLimit{{
					ID:        "codex",
					PlanType:  "Pro",
					Primary:   &agentrun.AccountRateLimitWindow{UsedPercent: 42, WindowDurationMins: 300, ResetsAt: now.Add(2 * time.Hour).Unix()},
					Secondary: &agentrun.AccountRateLimitWindow{UsedPercent: 81, WindowDurationMins: 10080, ResetsAt: now.Add(3 * 24 * time.Hour).Unix()},
				}},
				DailyUsage: []agentrun.AccountDailyUsage{
					{StartDate: now.AddDate(0, 0, -2).Format("2006-01-02"), Tokens: 1_800_000},
					{StartDate: now.AddDate(0, 0, -1).Format("2006-01-02"), Tokens: 3_200_000},
					{StartDate: now.Format("2006-01-02"), Tokens: 1_100_000, Breakdown: &agentrun.AccountTokenBreakdown{Input: 700_000, Output: 250_000, CacheRead: 150_000}},
				},
			},
		},
	}

	root := el.Root(a)
	var router input.Router
	var ops op.Ops
	renderFrame := func() {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(390, 1400)),
		}
		root.Layout(gtx)
		router.Frame(gtx.Ops)
	}

	renderFrame()
	if _, ok := findSemanticTextboxCenter(&router, "近 30 天"); !ok {
		t.Fatal("expected 30-day range toggle on usage page")
	}
	if _, ok := findSemanticTextboxCenter(&router, "刷新用量"); !ok {
		t.Fatal("expected refresh button on usage page")
	}

	// Empty state renders cleanly without panicking.
	a.usageItems = nil
	renderFrame()
	if _, ok := findSemanticTextboxCenter(&router, "重新查询"); !ok {
		t.Fatal("expected retry action in empty usage state")
	}
}
