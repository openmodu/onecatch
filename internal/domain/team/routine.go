package team

import (
	"errors"
	"strings"
	"time"
)

const (
	RoutineWorkspace    = "noop:team"
	WorkflowCoachSource = "routine:workflow-coach"

	DailyMorning   = "daily 09:00"
	WeekdayMorning = "weekdays 09:00"
	MondayMorning  = "weekly MON 09:00"
)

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

func ValidateCadence(minutes int, calendar string) error {
	if calendar == "" && minutes >= 5 && minutes <= 525600 || minutes > 0 && CalendarMinutes(calendar) == minutes {
		return nil
	}
	return errors.New("请选择有效的日历计划或 5 分钟到 365 天之间的间隔")
}

// Use local dates, skipping a nonexistent clock time during a DST transition.
func (j Job) NextScheduledTime(after time.Time) time.Time {
	if CalendarMinutes(j.Calendar) == 0 {
		return after.UTC().Add(time.Duration(j.IntervalMinutes) * time.Minute)
	}
	period, clock, _ := splitCalendar(j.Calendar)
	at, _ := time.Parse("15:04", clock)
	local := after.Local()
	for d := 0; ; d++ {
		next := time.Date(local.Year(), local.Month(), local.Day()+d, at.Hour(), at.Minute(), 0, 0, local.Location())
		if !next.After(local) || next.Format("15:04") != clock {
			continue
		}
		if period == "weekdays" && (next.Weekday() == time.Saturday || next.Weekday() == time.Sunday) {
			continue
		}
		if strings.HasPrefix(period, "weekly ") && period != "weekly "+strings.ToUpper(next.Format("Mon")) {
			continue
		}
		return next.UTC()
	}
}
