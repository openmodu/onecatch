package desktop

import (
	"sort"
	"time"

	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

// Scope the cache to one detail/transcript load. A later turn can extend
// the same file, including while Web owns the session.
type dshHistoryCache map[string][]agentrun.DshTurn

func (cache dshHistoryCache) restore(step *domainworkflows.StepRun, views []RuntimeEventView) []RuntimeEventView {
	id := step.SessionIDAfter
	if step.Runtime != "dsh" || id == "" || step.StartedAt.IsZero() || step.FinishedAt.IsZero() {
		return views
	}
	turns, ok := cache[id]
	if !ok {
		turns = agentrun.ReadDshHistory(id)
		cache[id] = turns
	}
	present := make(map[string]bool)
	for _, v := range views {
		present[v.Kind] = true
	}
	// The same session can also have turns initiated outside OneCatch.
	// Require a complete turn inside this step's wall-clock interval.
	start := step.StartedAt.Truncate(time.Millisecond)
	original := len(views)
	for _, turn := range turns {
		if turn.Start.Before(start) || turn.End.After(step.FinishedAt) {
			continue
		}
		applyUsageBackfill(step, turn.Usage)
		for i, e := range turn.Events {
			if present[string(e.Kind)] {
				continue
			}
			views = append(views, RuntimeEventView{StepRunID: step.ID, Seq: int64(i - len(turn.Events)), Kind: string(e.Kind), At: e.At.Format(time.RFC3339Nano), Text: e.Text, FileChanges: e.FileChanges})
		}
		break
	}
	if len(views) > original {
		sort.SliceStable(views, func(i, j int) bool {
			a, _ := time.Parse(time.RFC3339Nano, views[i].At)
			b, _ := time.Parse(time.RFC3339Nano, views[j].At)
			return a.Before(b)
		})
	}
	return views
}
