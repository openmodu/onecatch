package team

import (
	"strings"
	"time"
)

const RoutineWorkspace = "team:routines"

// CalendarMinutes also validates the canonical local-time spelling used on disk.
func CalendarMinutes(calendar string) int {
	period, clock, ok := splitCalendar(calendar)
	if !ok || len(clock) != 5 {
		return 0
	}
	if _, err := time.Parse("15:04", clock); err != nil {
		return 0
	}
	switch period {
	case "daily", "weekdays":
		return 1440
	case "weekly MON", "weekly TUE", "weekly WED", "weekly THU", "weekly FRI", "weekly SAT", "weekly SUN":
		return 10080
	}
	return 0
}

func splitCalendar(calendar string) (string, string, bool) {
	i := strings.LastIndexByte(calendar, ' ')
	if i < 0 {
		return "", "", false
	}
	return calendar[:i], calendar[i+1:], true
}
