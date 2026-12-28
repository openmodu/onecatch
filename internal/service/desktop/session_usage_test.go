package desktop

import (
	"testing"

	"github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestSessionUsageCodexThreadTotals(t *testing.T) {
	d := RunDetail{StepRuns: []workflows.StepRun{
		{Runtime: "codex", SessionIDAfter: "thread", InputTokens: 44201810, CachedInputTokens: 43503899, OutputTokens: 88114, ReasoningOutputTokens: 400},
		{Runtime: "codex", SessionIDBefore: "thread", SessionIDAfter: "thread", InputTokens: 44755341, CachedInputTokens: 44055795, OutputTokens: 88562, ReasoningOutputTokens: 500},
		{Runtime: "codex", SessionIDBefore: "thread"},
	}}
	want := agentrun.Usage{InputTokens: 44755341, CachedInputTokens: 44055795, OutputTokens: 88562, ReasoningOutputTokens: 500}
	if got, _ := d.SessionUsage(); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestSessionUsageMixedThreads(t *testing.T) {
	d := RunDetail{StepRuns: []workflows.StepRun{
		{Runtime: "codex", SessionIDAfter: "a", InputTokens: 100, OutputTokens: 8, CachedInputTokens: 60},
		{Runtime: "codex", SessionIDBefore: "a", SessionIDAfter: "b", InputTokens: 40, OutputTokens: 4},
		{Runtime: "codex", SessionIDBefore: "a", InputTokens: 120, OutputTokens: 12, CachedInputTokens: 70},
		{Runtime: "codex", SessionIDAfter: "a", InputTokens: 120, OutputTokens: 12, CachedInputTokens: 70},
		{Runtime: "trae", SessionIDAfter: "a", InputTokens: 50},
		{Runtime: "codex", InputTokens: 5},
		{Runtime: "codex", InputTokens: 6},
		{Runtime: "claude", SessionIDAfter: "a", InputTokens: 10, CacheCreationInputTokens: 3},
		{Runtime: "claude", SessionIDAfter: "a", InputTokens: 20, CacheCreationInputTokens: 4},
	}}
	want := agentrun.Usage{InputTokens: 251, OutputTokens: 16, CachedInputTokens: 70, CacheCreationInputTokens: 7}
	if got, _ := d.SessionUsage(); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestSessionUsageHarnessAccounting(t *testing.T) {
	for _, runtime := range []string{"codex", "trae", "claude", "modu", "pi", "dsh", "agy", "grok"} {
		t.Run(runtime, func(t *testing.T) {
			d := RunDetail{StepRuns: []workflows.StepRun{
				{Runtime: runtime, SessionIDAfter: "shared", InputTokens: 100, CachedInputTokens: 60, CacheCreationInputTokens: 10, OutputTokens: 12},
				{Runtime: runtime, SessionIDBefore: "shared", InputTokens: 150, CachedInputTokens: 90, CacheCreationInputTokens: 12, OutputTokens: 20},
			}}
			want := agentrun.Usage{InputTokens: 250, CachedInputTokens: 150, CacheCreationInputTokens: 22, OutputTokens: 32}
			if runtime == "codex" || runtime == "trae" {
				want = agentrun.Usage{InputTokens: 150, CachedInputTokens: 90, CacheCreationInputTokens: 12, OutputTokens: 20}
			}
			if got, _ := d.SessionUsage(); got != want {
				t.Fatalf("got %+v want %+v", got, want)
			}
		})
	}
}
