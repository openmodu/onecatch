package team

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

// Attention is an optional agent-raised flag explaining why a finished run
// deserves the owner's Briefing slot.
type Attention struct {
	Reason string `json:"reason"` // risk, milestone, blocker
	Why    string `json:"why"`
}

// UnmarshalJSON accepts the structured object {"reason","why"} as well as a
// bare string, a list of strings, or a list of objects that LLMs sometimes
// emit for team.attention. Unrecognized or empty values degrade to a zero
// Attention instead of failing the entire report.
func (a *Attention) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*a = Attention{}
		return nil
	}
	var raw string
	if err := json.Unmarshal(trimmed, &raw); err == nil {
		raw = strings.TrimSpace(raw)
		if raw != "" {
			*a = Attention{Reason: "risk", Why: raw}
		} else {
			*a = Attention{}
		}
		return nil
	}
	var list []string
	if err := json.Unmarshal(trimmed, &list); err == nil {
		var parts []string
		for _, item := range list {
			if s := strings.TrimSpace(item); s != "" {
				parts = append(parts, s)
			}
		}
		if len(parts) > 0 {
			*a = Attention{Reason: "risk", Why: strings.Join(parts, "；")}
		} else {
			*a = Attention{}
		}
		return nil
	}
	type attentionAlias struct {
		Reason  string `json:"reason"`
		Level   string `json:"level"`
		Kind    string `json:"kind"`
		Why     string `json:"why"`
		Summary string `json:"summary"`
		Text    string `json:"text"`
		Message string `json:"message"`
		Title   string `json:"title"`
	}
	normalize := func(obj attentionAlias) Attention {
		why := strings.TrimSpace(obj.Why)
		for _, fallback := range []string{obj.Summary, obj.Text, obj.Message, obj.Title} {
			if why != "" {
				break
			}
			why = strings.TrimSpace(fallback)
		}
		reason := strings.TrimSpace(strings.ToLower(obj.Reason))
		for _, fallback := range []string{obj.Kind, obj.Level} {
			if reason != "" {
				break
			}
			reason = strings.TrimSpace(strings.ToLower(fallback))
		}
		if why != "" && !slices.Contains([]string{"risk", "milestone", "blocker"}, reason) {
			reason = "risk"
		}
		return Attention{Reason: reason, Why: why}
	}
	var single attentionAlias
	if err := json.Unmarshal(trimmed, &single); err == nil {
		*a = normalize(single)
		return nil
	}
	var items []attentionAlias
	if err := json.Unmarshal(trimmed, &items); err == nil {
		var whys []string
		reason := ""
		for _, item := range items {
			n := normalize(item)
			if n.Why != "" {
				whys = append(whys, n.Why)
			}
			if reason == "" && n.Reason != "" {
				reason = n.Reason
			}
		}
		if len(whys) > 0 {
			if reason == "" {
				reason = "risk"
			}
			*a = Attention{Reason: reason, Why: strings.Join(whys, "；")}
		} else {
			*a = Attention{}
		}
		return nil
	}
	*a = Attention{}
	return nil
}

func ValidAttention(a *Attention) *Attention {
	if a == nil {
		return nil
	}
	reason := strings.TrimSpace(strings.ToLower(a.Reason))
	if !slices.Contains([]string{"risk", "milestone", "blocker"}, reason) {
		return nil
	}
	why := strings.TrimSpace(a.Why)
	if why == "" {
		return nil
	}
	runes := []rune(why)
	if len(runes) > 200 {
		why = string(runes[:200])
	}
	return &Attention{Reason: reason, Why: why}
}

// BriefTag marks why a FeedItem appears in the Briefing view.
type BriefTag struct {
	Tag      string `json:"tag"` // asked, decide, flag
	Reason   string `json:"reason,omitempty"`
	Why      string `json:"why,omitempty"`
	Agent    string `json:"agent,omitempty"`
	Feedback string `json:"feedback,omitempty"` // "", "useful", "noise"
}
