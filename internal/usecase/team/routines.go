package team

import (
	"context"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"slices"
)

// ImportRoutines commits an outbox batch once, including after a scheduler restart.
func (u *Usecase) ImportRoutines(ctx context.Context, jobs []domain.Job, retired []string, notices []domain.FeedItem) error {
	return u.change(ctx, func(s *domain.State) error {
		seen := map[string]bool{}
		for i := range s.Jobs {
			j := &s.Jobs[i]
			if j.RoutineTask == "" {
				continue
			}
			seen[j.RoutineTask] = true
			if j.Status == "proposed" && slices.Contains(retired, j.RoutineTask) {
				j.Enabled = false
				j.Status = "rejected"
			}
		}
		for _, j := range jobs {
			if seen[j.RoutineTask] || s.RetiredRoutineTasks[j.RoutineTask] {
				continue
			}
			j.ID = stableID("team", "noop/"+j.RoutineTask)
			seen[j.RoutineTask] = true
			s.Jobs = append([]domain.Job{j}, s.Jobs...)
			u.audit(s, "routine.created", j.ID, j.Title)
		}
		for _, item := range notices {
			u.appendFeed(s, item)
		}
		return nil
	})
}
