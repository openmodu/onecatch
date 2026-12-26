package team

import (
	"slices"
	"strings"
	"time"
)

// Daily proactive flag allowance per agent (aligned with Noop FLAGS_PER_DAY).
const BriefingFlagsPerDay = 2

// Attention is an optional agent-raised flag explaining why a finished run
// deserves the owner's Briefing slot.
type Attention struct {
	Reason string `json:"reason"` // risk, milestone, blocker
	Why    string `json:"why"`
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

type NoisePenalty struct {
	Count int       `json:"count"`
	Until time.Time `json:"until"`
}

// AttentionBudget tracks per-agent proactive flags over the last 24h and
// owner "not important" penalties that reduce noisy agents' allowance next day.
type AttentionBudget struct {
	Flags map[string][]time.Time  `json:"flags,omitempty"`
	Noise map[string]NoisePenalty `json:"noise,omitempty"`
}

func (b *AttentionBudget) FlagsLeft(agent string, now time.Time) int {
	if b == nil {
		return BriefingFlagsPerDay
	}
	cut := 0
	if p, ok := b.Noise[agent]; ok && p.Until.After(now) {
		cut = p.Count
	}
	used := 0
	for _, ts := range b.Flags[agent] {
		if now.Sub(ts) < 24*time.Hour {
			used++
		}
	}
	return max(0, BriefingFlagsPerDay-cut-used)
}

func (b *AttentionBudget) RecordFlag(agent string, now time.Time) {
	if b.Flags == nil {
		b.Flags = map[string][]time.Time{}
	}
	kept := make([]time.Time, 0, len(b.Flags[agent])+1)
	for _, ts := range b.Flags[agent] {
		if now.Sub(ts) < 24*time.Hour {
			kept = append(kept, ts)
		}
	}
	b.Flags[agent] = append(kept, now.UTC())
}

func (b *AttentionBudget) RecordFeedback(agent string, useful bool, now time.Time) {
	agent = strings.TrimSpace(agent)
	if agent == "" {
		return
	}
	if b.Noise == nil {
		b.Noise = map[string]NoisePenalty{}
	}
	cur := 0
	if p, ok := b.Noise[agent]; ok && p.Until.After(now) {
		cur = p.Count
	}
	next := cur + 1
	if useful {
		next = cur - 1
	}
	next = max(0, min(BriefingFlagsPerDay, next))
	if next == 0 {
		delete(b.Noise, agent)
		return
	}
	// Penalty lasts through the end of the next local day, matching Noop briefFeedback.
	endOfTomorrow := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, 2)
	b.Noise[agent] = NoisePenalty{Count: next, Until: endOfTomorrow.UTC()}
}
