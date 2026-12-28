package desktop

import "github.com/openmodu/onecatch/internal/usecase/agentrun"

// SessionUsage aggregates the token counts shown by desktop and mobile.
// One direct task can contain older, unrelated Dsh session IDs. Match
// the session offered by the resume control, keeping workflow totals intact.
func (d *RunDetail) SessionUsage() (usage agentrun.Usage, session string) {
	if d.Run.WorkflowID == "single_agent" {
		for _, step := range d.StepRuns {
			if step.Runtime != "dsh" {
				session = ""
				break
			}
			if step.SessionIDAfter != "" {
				session = step.SessionIDAfter
			} else if step.SessionIDBefore != "" {
				session = step.SessionIDBefore
			}
		}
	}
	// Codex and TRAE report cumulative counters across resumed turns. Keep one
	// high-water mark per thread, including when the newest step has no
	// usage yet. Anonymous steps cannot safely be grouped.
	type threadKey struct{ runtime, id string }
	threads := make(map[threadKey]agentrun.Usage)
	for _, step := range d.StepRuns {
		id := step.SessionIDAfter
		if id == "" {
			id = step.SessionIDBefore
		}
		if session != "" && id != session {
			continue
		}
		u := agentrun.Usage{
			InputTokens:              agentrun.NormalizedInputTokens(step.InputTokens, step.CachedInputTokens, step.CacheCreationInputTokens),
			OutputTokens:             step.OutputTokens,
			CachedInputTokens:        step.CachedInputTokens,
			CacheCreationInputTokens: step.CacheCreationInputTokens,
			ReasoningOutputTokens:    step.ReasoningOutputTokens,
		}
		if id != "" && (step.Runtime == string(agentrun.RuntimeCodex) || step.Runtime == string(agentrun.RuntimeTrae)) {
			key := threadKey{step.Runtime, id}
			prev := threads[key]
			u.InputTokens = max(prev.InputTokens, u.InputTokens)
			u.OutputTokens = max(prev.OutputTokens, u.OutputTokens)
			u.CachedInputTokens = max(prev.CachedInputTokens, u.CachedInputTokens)
			u.CacheCreationInputTokens = max(prev.CacheCreationInputTokens, u.CacheCreationInputTokens)
			u.ReasoningOutputTokens = max(prev.ReasoningOutputTokens, u.ReasoningOutputTokens)
			threads[key] = u
			continue
		}
		addUsage(&usage, u)
	}
	for _, u := range threads {
		addUsage(&usage, u)
	}
	return
}

func addUsage(total *agentrun.Usage, u agentrun.Usage) {
	total.InputTokens += u.InputTokens
	total.OutputTokens += u.OutputTokens
	total.CachedInputTokens += u.CachedInputTokens
	total.CacheCreationInputTokens += u.CacheCreationInputTokens
	total.ReasoningOutputTokens += u.ReasoningOutputTokens
}
