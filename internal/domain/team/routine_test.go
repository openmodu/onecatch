package team

import "testing"

func TestCalendarMinutes(t *testing.T) {
	for schedule, minutes := range map[string]int{
		"daily 09:00": 1440, "weekdays 19:31": 1440, "weekly MON 09:00": 10080, "weekly SUN 12:07": 10080,
		"daily 03:60": 0, "weekly FOO 19:30": 0, "weekdays 9:00": 0, "daily 24:00": 0, "weekly": 0,
	} {
		if got := CalendarMinutes(schedule); got != minutes {
			t.Errorf("%s: got %d, want %d", schedule, got, minutes)
		}
	}
}
