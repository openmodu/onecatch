package desktop

import (
	"context"
	"path/filepath"
	"slices"

	"github.com/openmodu/onecatch/internal/domain/tasks"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamlog"
	"github.com/openmodu/onecatch/pkg/localfile"
)

// Older builds also used ordinary workflows for team jobs and repairs.
func legacyTeamTasks(jobs []domain.Job) map[string]bool {
	ids := make(map[string]bool)
	add := func(id string) {
		if id != "" && !teamlog.IsSession(id) {
			ids[id] = true
		}
	}
	for _, j := range jobs {
		add(j.TaskID)
		add(j.RepairTaskID)
		for _, h := range j.History {
			add(h.TaskID)
		}
	}
	return ids
}

func (a *Service) archivedTask(task tasks.Task) bool {
	return a.legacyTeamTasks[task.ID] || domain.IsTeamWorkflow(task.WorkflowID)
}

func workbenchTasks(items []tasks.Task, legacy map[string]bool) []tasks.Task {
	return slices.DeleteFunc(items, func(t tasks.Task) bool {
		return domain.IsTeamWorkflow(t.WorkflowID) || legacy[t.ID]
	})
}

// Only pre-upgrade data can contain team tasks in the workbench store.
func (a *Service) indexLegacyTeamTasks() {
	var state struct {
		Version int
		Jobs    []domain.Job
	}
	if err := localfile.ReadJSON(filepath.Join(a.DataRoot(), "team.json"), &state); err != nil || state.Version != 1 {
		return
	}
	a.legacyTeamTasks = legacyTeamTasks(state.Jobs)
	a.archivedJobs = nil
	for _, j := range state.Jobs {
		if j.TaskID == "" && len(j.History) == 0 {
			continue
		}
		// Never pass pending prompts, schedules or approvals to the new engine.
		a.archivedJobs = append(a.archivedJobs, domain.Job{
			ID: j.ID, TaskID: j.TaskID, RunID: j.RunID, WorkspaceID: j.WorkspaceID,
			Title: j.Title, Summary: j.Summary, CreatedAt: j.CreatedAt, History: j.History,
			Status: "archived", Source: "archive",
		})
	}
}

// Only explicit archive views read the old workbench files. The scheduler
// never consults a workbench run or replays a historical agent report.
func (a *Service) ArchivedTeamConversation(ctx context.Context, id string) (RunDetail, error) {
	task, err := a.store.Repos.Tasks.GetTask(ctx, id)
	if err != nil {
		return RunDetail{}, err
	}
	if !a.archivedTask(task) || !task.DeletedAt.IsZero() {
		return RunDetail{}, tasks.ErrNotFound
	}
	runs, err := a.ListRunsByTask(ctx, id)
	if err != nil {
		return RunDetail{}, err
	}
	if len(runs) == 0 {
		return RunDetail{Task: task}, nil
	}
	detail, err := a.GetRunDetail(ctx, runs[0].ID)
	detail.Active = false
	return detail, err
}
