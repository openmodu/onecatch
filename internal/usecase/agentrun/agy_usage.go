package agentrun

import "encoding/json"

type agyCounters struct {
	InputTokens       int
	OutputTokens      int
	CachedReadTokens  int
	CachedWriteTokens int
	ThoughtTokens     int
	TotalTokens       int
}

// AgyUsageFromRaw reads a cumulative turn snapshot from a live or saved ACP frame.
func AgyUsageFromRaw(raw string) (Usage, bool) {
	var frame struct {
		Result struct {
			Usage agyCounters
		}
		Params struct {
			Update struct {
				Meta struct {
					Antigravity struct {
						TurnUsage agyCounters
					}
				} `json:"_meta"`
			}
		}
	}
	if json.Unmarshal([]byte(raw), &frame) != nil {
		return Usage{}, false
	}
	u := frame.Result.Usage
	if u == (agyCounters{}) {
		u = frame.Params.Update.Meta.Antigravity.TurnUsage
	}
	// Agy reports cache reads separately from fresh input. Thought tokens
	// are already part of output. Prefer its reported total when available.
	input := u.InputTokens + u.CachedReadTokens + u.CachedWriteTokens
	if u.TotalTokens > 0 && u.TotalTokens >= u.OutputTokens {
		input = u.TotalTokens - u.OutputTokens
	}
	usage := Usage{
		InputTokens: input, OutputTokens: u.OutputTokens,
		CachedInputTokens: u.CachedReadTokens, CacheCreationInputTokens: u.CachedWriteTokens,
		ReasoningOutputTokens: u.ThoughtTokens,
	}
	return usage, usage != (Usage{})
}
