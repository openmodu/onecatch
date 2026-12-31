package team

import (
	"encoding/json"
	"testing"
	"time"
)

func TestHubNoticesRespectPreferencesAndRecovery(t *testing.T) {
	var prefs NotificationOptions
	if err := json.Unmarshal([]byte(`{"tz":"Asia/Shanghai","quiet_hours":"22:00-08:00","kinds":{"menu":false}}`), &prefs); err != nil {
		t.Fatal(err)
	}
	midnight := time.Date(2026, time.April, 1, 16, 0, 0, 0, time.UTC)
	day := midnight.Add(8 * time.Hour)
	previous := State{Connected: true, Feed: []FeedItem{{ID: "1", EventKind: "decision", At: midnight}}}
	for _, tc := range []struct {
		kind, priority, from string
		at                   time.Time
		want                 string
	}{
		{"decision", "", "", midnight, ""},
		{"decision", "urgent", "", midnight, "需要你拍板"},
		{"decision", "", "", day, "需要你拍板"},
		{"menu", "", "", day, ""},
		{"login", "", "", midnight, "登录提醒"},
		{"notice", "", "hub@worker", day, ""},
		{"notice", "", "lead", day, "有新的执行结果"},
	} {
		s := State{Connected: true, Notify: prefs, Feed: []FeedItem{{ID: "2", EventKind: tc.kind, At: tc.at, Priority: tc.priority, From: tc.from, Text: "private"}}}
		if got := s.NoticeSince(previous, tc.at); got != tc.want {
			t.Errorf("%s %s at %v: %q", tc.kind, tc.priority, tc.at, got)
		}
		if s.NoticeSince(s, tc.at) != "" || s.NoticeSince(State{}, tc.at) != "" {
			t.Error("replayed a notice")
		}
		s.Feed[0].Read = true
		if s.NoticeSince(previous, tc.at) != "" {
			t.Error("notified for read message")
		}
	}
}
