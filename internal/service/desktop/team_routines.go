package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/nooproutines"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"github.com/openmodu/onecatch/pkg/localfile"
)

const routineWorkspace = domain.RoutineWorkspace

func (a *Service) TeamRoutines(ctx context.Context) ([]nooproutines.Rule, error) {
	result, err := a.routines.Run(ctx, nil)
	return result.Rows, err
}
func (a *Service) PatchTeamRoutine(ctx context.Context, name, every string, on *bool) error {
	return a.routines.Patch(ctx, name, every, on)
}

func routineProgress(j domain.Job) nooproutines.Progress {
	p := nooproutines.Progress{Folder: "inbox"}
	switch j.Status {
	case "completed":
		p.Folder = "done"
	case "proposed", "rejected", "waiting", "failed":
		p.Folder = j.Status
	case "paused", "input", "attention":
		p.Folder = "blocked"
	default:
		if domain.Busy(j.Status) {
			p.Folder = "active"
		}
	}
	if !j.DispatchedAt.IsZero() {
		p.Started = j.DispatchedAt.Format(time.RFC3339)
	}
	if p.Folder == "done" || p.Folder == "failed" {
		p.Finished = j.LastActivityAt.Format(time.RFC3339)
		p.Summary = j.Summary
	}
	return p
}

func (a *Service) generateRoutines(ctx context.Context) error {
	s, err := a.team.Snapshot(ctx)
	if err != nil || s.Paused {
		return err
	}
	progress := map[string]nooproutines.Progress{}
	for id := range s.RetiredRoutineTasks {
		progress[id] = nooproutines.Progress{Folder: "rejected"}
	}
	for _, j := range s.Jobs {
		if j.RoutineTask != "" {
			progress[j.RoutineTask] = routineProgress(j)
		}
	}
	out, err := a.routines.Run(ctx, progress)
	if err != nil {
		return err
	}
	var jobs []domain.Job
	settings, err := a.settings.Get(ctx)
	if err != nil {
		return err
	}
	for _, task := range out.Tasks {
		j := domain.Job{Title: task.Title, Prompt: task.Prompt, WorkspaceID: routineWorkspace, RoutineTask: task.ID, Source: task.Source, CreatedAt: task.Created, NextRun: task.Created, Status: "scheduled", WorkflowID: "single_agent", Enabled: true, Sandbox: "workspace-write"}
		if task.WorkspaceID != "" {
			j.WorkspaceID = task.WorkspaceID
		}
		if task.Proposed {
			j.Status = "proposed"
		}
		if task.Readonly || (task.WorkspaceID != "" && settings.Execution.DefaultSandbox == "read-only") {
			j.Sandbox = "read-only"
		}
		j.RoutineAgent = task.Agent
		j.Model = task.Model
		for _, cli := range task.CLIs {
			if j.Harness == "" {
				j.Harness = cli
			}
			if settings.HarnessEnabled(cli) && a.runtimes.Available(agentrun.Runtime(cli)) {
				j.Harness = cli
				break
			}
		}
		if j.Model == "" {
			j.Model = settings.Runtimes[j.Harness].DefaultModel
		}
		jobs = append(jobs, j)
	}
	var notices []domain.FeedItem
	for _, n := range out.Notices {
		seen := false
		for _, f := range s.Feed {
			if f.ID == n.ID {
				seen = true
				break
			}
		}
		if !seen {
			notices = append(notices, domain.FeedItem{ID: n.ID, Kind: "notice", From: n.From, Text: n.Text, At: n.TS})
		}
	}
	if len(jobs)+len(notices)+len(out.Superseded) == 0 {
		return nil
	}
	return a.team.ImportRoutines(ctx, jobs, out.Superseded, notices)
}

func (a *Service) routineContext(j domain.Job) string {
	agent := j.RoutineAgent
	if !localfile.ValidID(agent) {
		return j.Context
	}
	profile, _ := os.ReadFile(filepath.Join(a.routines.Data(), "agents", agent, "profile.md"))
	return "\n" + string(profile) + "\n" + j.Context
}

func (a *Service) validateRoutineProject(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	w, err := a.store.Repos.Tasks.GetWorkspace(ctx, id)
	if err != nil || w.Hidden || w.RemoteFS != nil || !routineDirectoryExists(w.Path) {
		return errors.New("所选项目不可用，请选择有效的本地项目")
	}
	return nil
}

func (a *Service) CreateTeamRoutine(ctx context.Context, input nooproutines.CreateInput) ([]nooproutines.Rule, error) {
	if err := a.validateRoutineProject(ctx, input.WorkspaceID); err != nil {
		return nil, err
	}
	if input.Harness == "" {
		state, err := a.TeamSnapshot(ctx)
		if err != nil {
			return nil, err
		}
		for _, m := range state.Members {
			if m.ID == "lead" && m.Enabled {
				input.Harness = m.Harness
				break
			}
		}
	}
	settings, err := a.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	if !agentrun.Runtime(input.Harness).Valid() || !settings.HarnessEnabled(input.Harness) {
		return nil, errors.New("请选择已启用的 Harness")
	}
	return a.routines.Create(ctx, input)
}

func routineDirectoryExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// UpdateTeamRoutine uses the effective schedule, including built-ins and local overrides.
func (a *Service) UpdateTeamRoutine(ctx context.Context, name string, p nooproutines.RulePatch) error {
	if p.WorkspaceID != nil {
		if err := a.validateRoutineProject(ctx, *p.WorkspaceID); err != nil {
			return err
		}
	}
	rows, err := a.TeamRoutines(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.Name != name {
			continue
		}
		if p.Harness != "" {
			settings, err := a.settings.Get(ctx)
			if err != nil {
				return err
			}
			if !agentrun.Runtime(p.Harness).Valid() || !settings.HarnessEnabled(p.Harness) {
				return errors.New("请选择已启用的 Harness")
			}
			if p.Harness != row.Harness && p.Model == nil {
				p.Model = new(string)
			}
		}
		return a.routines.Update(ctx, name, p)
	}
	return errors.New("找不到例行任务")
}
