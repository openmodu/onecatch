package team

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"
)

const ChannelIdleAfter = 7 * 24 * time.Hour

// Channel is a Noop-style work topic view (e.g. "team-mode", "ci-stability"),
// not a 1:1 repository mapping. A task can belong to 0–3 active channels.
type Channel struct {
	Slug           string    `json:"slug"`
	Name           string    `json:"name"`
	Goal           string    `json:"goal,omitempty"`
	Archived       bool      `json:"archived,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	ArchivedAt     time.Time `json:"archivedAt,omitempty"`
	LastActivityAt time.Time `json:"lastActivityAt,omitempty"`
}

func (c Channel) Idle(now time.Time) bool {
	if c.Archived {
		return false
	}
	ref := c.LastActivityAt
	if ref.IsZero() {
		ref = c.CreatedAt
	}
	return !ref.IsZero() && now.Sub(ref) >= ChannelIdleAfter
}

// ChannelPick accepts either a bare channel slug/name string or an object
// {"name":"...","goal":"..."} from agent/brain JSON output.
type ChannelPick struct {
	Name string `json:"name"`
	Goal string `json:"goal,omitempty"`
}

func (p *ChannelPick) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err == nil {
		p.Name = strings.TrimSpace(raw)
		p.Goal = ""
		return nil
	}
	type alias ChannelPick
	var obj alias
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	p.Name = strings.TrimSpace(obj.Name)
	p.Goal = strings.TrimSpace(obj.Goal)
	return nil
}

// SlugifyChannel creates a stable URL/filename-safe slug for a topic channel.
func SlugifyChannel(name string) string {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		return ""
	}
	var b strings.Builder
	lastDash := false
	for _, r := range name {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastDash = false
		case !lastDash && b.Len() > 0:
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}
