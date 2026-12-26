package desktop

import (
	domain "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"testing"
	"time"
)

func TestDshBackfillOnlyMatchingTurnOnce(t *testing.T) {
	s := domain.StepRun{Runtime: "dsh", SessionIDAfter: "s", StartedAt: time.UnixMilli(100), FinishedAt: time.UnixMilli(150)}
	cache := dshHistoryCache{"s": {
		{Start: time.UnixMilli(60), End: time.UnixMilli(90), Usage: agentrun.Usage{OutputTokens: 900}},
		{Start: s.StartedAt, End: s.FinishedAt, Usage: agentrun.Usage{OutputTokens: 6}, Events: []agentrun.Event{
			{Kind: agentrun.KindReasoning, Text: "thought", At: time.UnixMilli(105)},
			{Kind: agentrun.KindFileChange, Text: "file.go", At: time.UnixMilli(110)},
		}},
	}}
	v := cache.restore(&s, []RuntimeEventView{{Kind: "reasoning", Text: "existing", At: s.StartedAt.Format(time.RFC3339Nano)}})
	v = cache.restore(&s, v)
	if len(v) != 2 || v[0].Text != "existing" || v[1].Text != "file.go" || s.OutputTokens != 6 {
		t.Fatal(v, s.OutputTokens)
	}
}
