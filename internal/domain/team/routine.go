package team

import (
	"errors"
	"time"
)

// Empty means elapsed time. Calendar presets use the scheduler's local clock.
const (
	DailyMorning   = "daily 09:00"
	WeekdayMorning = "weekdays 09:00"
	MondayMorning  = "weekly MON 09:00"
)

func ValidateCadence(minutes int, calendar string) error {
	switch calendar {
	case "":
		if minutes >= 5 && minutes <= 525600 {
			return nil
		}
	case DailyMorning, WeekdayMorning:
		if minutes == 1440 {
			return nil
		}
	case MondayMorning:
		if minutes == 10080 {
			return nil
		}
	}
	return errors.New("请选择有效的日历计划或 5 分钟到 365 天之间的间隔")
}

// NextScheduledTime advances by local dates, so 09:00 stays 09:00 across DST.
func (j Job) NextScheduledTime(after time.Time) time.Time {
	if j.Calendar == "" {
		return after.UTC().Add(time.Duration(j.IntervalMinutes) * time.Minute)
	}
	local := after.Local()
	next := time.Date(local.Year(), local.Month(), local.Day(), 9, 0, 0, 0, local.Location())
	for !next.After(local) || j.Calendar == MondayMorning && next.Weekday() != time.Monday || j.Calendar == WeekdayMorning && (next.Weekday() == time.Saturday || next.Weekday() == time.Sunday) {
		next = next.AddDate(0, 0, 1)
	}
	return next.UTC()
}
