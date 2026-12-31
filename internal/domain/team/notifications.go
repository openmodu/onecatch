package team

import (
	"encoding/json"
	"strings"
	"time"
)

// Team Hub also accepts a time range written by hand in settings.json.
func (q *QuietHours) UnmarshalJSON(data []byte) error {
	type hours QuietHours
	var h hours
	if err := json.Unmarshal(data, &h); err != nil {
		var v string
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		start, end, _ := strings.Cut(v, "-")
		h.Start, h.End = strings.TrimSpace(start), strings.TrimSpace(end)
	}
	*q = QuietHours(h)
	return nil
}
func (n NotificationOptions) quiet(at time.Time) bool {
	if n.Quiet == nil {
		return false
	}
	loc, err := time.LoadLocation(n.TZ)
	if err != nil {
		loc = time.Local
	}
	a, err := time.Parse("15:04", n.Quiet.Start)
	if err != nil {
		return false
	}
	b, err := time.Parse("15:04", n.Quiet.End)
	if err != nil {
		return false
	}
	minutes := func(t time.Time) int { return t.Hour()*60 + t.Minute() }
	start, end, now := minutes(a), minutes(b), minutes(at.In(loc))
	if start > end {
		return now >= start || now < end
	}
	return now >= start && now < end
}

// Notify only for changes since the last connected snapshot. A new install,
// recovery or replay of existing history is silent. Keep private text off
// the lock screen and collapse a burst into one alert.
func (s State) NoticeSince(previous State, now time.Time) string {
	if !s.Connected || !previous.Connected || len(s.Feed) == 0 {
		return ""
	}
	seen := make(map[string]bool, len(previous.Feed))
	var latest time.Time
	for _, ev := range previous.Feed {
		seen[ev.ID] = true
		if ev.EventKind != "" && ev.At.After(latest) {
			latest = ev.At
		}
	}
	for i := len(s.Feed) - 1; i >= 0; i-- {
		ev := s.Feed[i]
		if ev.At.Before(latest) {
			break
		}
		if ev.Read || ev.ID == "" || seen[ev.ID] {
			continue
		}
		k := ev.EventKind
		if k == "notice" {
			if ev.From == "hub" || strings.HasPrefix(ev.From, "hub@") {
				continue
			}
			k = "result"
		}
		title := map[string]string{"decision": "需要你拍板", "menu": "可以选择下一步", "proposals": "有新的提案", "login": "登录提醒", "result": "有新的执行结果"}[k]
		if title == "" {
			continue
		}
		if on, ok := s.Notify.Kinds[k]; ok && !on {
			continue
		}
		if k != "login" && !(k == "decision" && ev.Priority == "urgent") && s.Notify.quiet(now) {
			continue
		}
		return title
	}
	return ""
}
