package teamlog

import (
	"encoding/json"
	"strings"

	"github.com/openmodu/onecatch/internal/domain/githubwait"
	"github.com/openmodu/onecatch/internal/domain/team"
)

// ParsedOutcome holds a parsed autonomous-team structured verdict alongside
// any prose emitted outside the JSON payload and the matched raw JSON object.
type ParsedOutcome struct {
	Verdict string                    `json:"verdict"`
	Summary string                    `json:"summary"`
	Team    team.Report               `json:"team"`
	Wait    *githubwait.WaitCondition `json:"wait"`
	Prose   string                    `json:"-"`
	JSON    string                    `json:"-"`
}

// ParseOutcome extracts the structured team verdict JSON whether the agent
// emitted pure JSON, wrapped it in a fenced code block, or included brief
// prose before/after the JSON block.
func ParseOutcome(raw string) (ParsedOutcome, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedOutcome{}, false
	}
	type candidateSpan struct {
		text  string
		prose string
	}
	candidates := []candidateSpan{{text: trimmed}}
	// Collect all fenced code blocks (preferring the last one when multiple exist).
	var fenced []candidateSpan
	rest := trimmed
	offset := 0
	for {
		start := strings.Index(rest, "```")
		if start < 0 {
			break
		}
		absStart := offset + start
		after := rest[start+3:]
		nlSkip := 0
		if nl := strings.IndexByte(after, '\n'); nl >= 0 {
			nlSkip = nl + 1
			after = after[nlSkip:]
		}
		end := strings.Index(after, "```")
		if end < 0 {
			break
		}
		absEnd := absStart + 3 + nlSkip + end + 3
		if block := strings.TrimSpace(after[:end]); block != "" {
			before := strings.TrimSpace(trimmed[:absStart])
			tail := strings.TrimSpace(trimmed[absEnd:])
			prose := before
			if tail != "" {
				if prose != "" {
					prose += "\n\n" + tail
				} else {
					prose = tail
				}
			}
			fenced = append(fenced, candidateSpan{text: block, prose: prose})
		}
		rest = after[end+3:]
		offset = absEnd
	}
	for i := len(fenced) - 1; i >= 0; i-- {
		candidates = append(candidates, fenced[i])
	}
	if start, end := strings.IndexByte(trimmed, '{'), strings.LastIndexByte(trimmed, '}'); start >= 0 && end > start {
		before := strings.TrimSpace(trimmed[:start])
		tail := strings.TrimSpace(trimmed[end+1:])
		prose := before
		if tail != "" {
			if prose != "" {
				prose += "\n\n" + tail
			} else {
				prose = tail
			}
		}
		candidates = append(candidates, candidateSpan{
			text:  strings.TrimSpace(trimmed[start : end+1]),
			prose: prose,
		})
	}
	for _, cand := range candidates {
		if out, ok := decodeSessionOutcome(cand.text); ok {
			out.Prose = cand.prose
			out.JSON = cand.text
			return out, true
		}
	}
	return ParsedOutcome{}, false
}

func decodeSessionOutcome(candidate string) (ParsedOutcome, bool) {
	var out ParsedOutcome
	if err := json.Unmarshal([]byte(candidate), &out); err == nil && strings.TrimSpace(out.Verdict) != "" {
		out.Verdict = strings.TrimSpace(out.Verdict)
		return out, true
	}
	// Fallback: tolerate type drift in optional team.* subfields so a valid
	// verdict and summary are never discarded because an optional field (such
	// as lessons, options, or channels) used a string instead of an array.
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(candidate), &top); err != nil {
		return ParsedOutcome{}, false
	}
	var verdict string
	if raw, ok := top["verdict"]; ok {
		_ = json.Unmarshal(raw, &verdict)
	}
	verdict = strings.TrimSpace(verdict)
	if verdict == "" {
		return ParsedOutcome{}, false
	}
	out = ParsedOutcome{Verdict: verdict}
	if raw, ok := top["summary"]; ok {
		_ = json.Unmarshal(raw, &out.Summary)
	}
	if raw, ok := top["wait"]; ok && len(raw) > 0 && string(raw) != "null" {
		var w githubwait.WaitCondition
		if err := json.Unmarshal(raw, &w); err == nil {
			out.Wait = &w
		}
	}
	if rawTeam, ok := top["team"]; ok && len(rawTeam) > 0 {
		var tm map[string]json.RawMessage
		if err := json.Unmarshal(rawTeam, &tm); err == nil {
			_ = json.Unmarshal(tm["review"], &out.Team.Review)
			_ = json.Unmarshal(tm["changed"], &out.Team.Changed)
			if v, ok := tm["reason"]; ok {
				_ = json.Unmarshal(v, &out.Team.Reason)
			}
			if v, ok := tm["recommendation"]; ok {
				_ = json.Unmarshal(v, &out.Team.Recommendation)
			}
			if v, ok := tm["followups"]; ok {
				_ = json.Unmarshal(v, &out.Team.FollowUps)
			}
			if v, ok := tm["lessons"]; ok {
				out.Team.Lessons = decodeStringOrSlice(v)
			}
			if v, ok := tm["options"]; ok {
				out.Team.Options = decodeStringOrSlice(v)
			}
			if v, ok := tm["channels"]; ok {
				_ = json.Unmarshal(v, &out.Team.Channels)
			}
			if v, ok := tm["attention"]; ok {
				var att team.Attention
				if err := json.Unmarshal(v, &att); err == nil && (att.Reason != "" || att.Why != "") {
					out.Team.Attention = &att
				}
			}
		}
	}
	return out, true
}

func decodeStringOrSlice(raw json.RawMessage) []string {
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		return list
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		if s := strings.TrimSpace(single); s != "" {
			return []string{s}
		}
	}
	return nil
}

// Only the team queue understands these waits. Never interpret a model
// supplied condition as a command or an arbitrary URL to poll.
