package desktop

import (
	"context"
	"slices"

	"github.com/openmodu/onecatch/internal/domain/tasks"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	repoteam "github.com/openmodu/onecatch/internal/repo/team"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	teamuc "github.com/openmodu/onecatch/internal/usecase/team"
)

// Older builds also used ordinary workflows for team jobs and repairs.
func legacyTeamTasks(state domain.State) map[string]teamuc.Observation {
	ids := make(map[string]teamuc.Observation)
	for _, j := range state.Jobs {
		for _, h := range j.History {
			if h.TaskID != "" && !teamrun.IsSession(h.TaskID) {
				ids[h.TaskID] = teamuc.Observation{Status: "attention"}
			}
		}
		if j.RepairTaskID != "" && !teamrun.IsSession(j.RepairTaskID) {
			ids[j.RepairTaskID] = teamuc.Observation{Status: "attention"}
		}
		if j.TaskID == "" || teamrun.IsSession(j.TaskID) {
			continue
		}
		o := teamuc.Observation{Status: j.Status, RunID: j.RunID, Summary: j.Summary}
		if domain.Busy(o.Status) || o.Status == "failed" {
			o.Status = "attention"
			o.Summary = "旧版团队会话已归档。请核对原执行结果后再决定是否重新运行。"
		}
		ids[j.TaskID] = o
	}
	return ids
}

func (a *Service) archivedTask(task tasks.Task) bool {
	_, ok := a.legacyTeamTasks[task.ID]
	return ok || domain.IsTeamWorkflow(task.WorkflowID)
}

func workbenchTasks(items []tasks.Task, legacy map[string]teamuc.Observation) []tasks.Task {
	return slices.DeleteFunc(items, func(t tasks.Task) bool {
		_, archived := legacy[t.ID]
		return domain.IsTeamWorkflow(t.WorkflowID) || archived
	})
}

// Only pre-upgrade data can contain team tasks in the workbench store.
func (a *Service) indexLegacyTeamTasks() {
	state, err := repoteam.New(a.DataRoot()).Load()
	if err == nil {
		a.legacyTeamTasks = legacyTeamTasks(state)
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
