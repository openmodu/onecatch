package team

import (
	"testing"
	"time"
)

func TestRoutineWallClock(t *testing.T) {
	start := time.Date(2026, 12, 25, 19, 30, 0, 0, time.Local)
	for _, tc := range []struct {
		plan              string
		day, hour, minute int
	}{
		{"daily 19:31", 25, 19, 31}, {"daily 19:30", 26, 19, 30}, {"weekdays 19:30", 28, 19, 30}, {"weekly FRI 21:15", 25, 21, 15}, {"weekly SUN 12:07", 27, 12, 7}, {MondayMorning, 28, 9, 0},
	} {
		j := Job{Calendar: tc.plan}
		got := j.NextScheduledTime(start.UTC())
		want := time.Date(2026, 12, tc.day, tc.hour, tc.minute, 0, 0, time.Local)
		if !got.Equal(want) {
			t.Errorf("%s got %v want %v", tc.plan, got, want)
		}
	}
	for _, bad := range []string{"daily 24:00", "daily 10:60", "weekly XXX 12:00", "weekdays 9:00", "daily 10:00 extra"} {
		if CalendarMinutes(bad) != 0 || ValidateCadence(1440, bad) == nil {
			t.Fatal(bad)
		}
	}
}
