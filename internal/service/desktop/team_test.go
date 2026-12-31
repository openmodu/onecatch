package desktop

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/openmodu/onecatch/internal/domain/tasks"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	workflows "github.com/openmodu/onecatch/internal/domain/workflows"
)

func TestLegacyTeamDecisionDoesNotBlockWorkbenchQueue(t *testing.T) {
	a, run, _, _ := runWorkflowFixture(t, false)
	ctx := context.Background()
	run.PauseReason = workflows.PauseReasonAskHuman
	if _, err := a.store.Repos.Workflows.UpdateRun(ctx, run, run.Revision); err != nil {
		t.Fatal(err)
	}
	parent, err := a.store.Repos.Tasks.GetTask(ctx, run.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	parent.WorkflowID = "team_goal"
	parent.ExecutionMode = tasks.ExecutionQueued
	parent.Queue = &tasks.QueueInfo{State: tasks.QueueActive, Authorized: true}
	if err := a.store.Repos.Tasks.SaveTask(ctx, parent); err != nil {
		t.Fatal(err)
	}
	if err := a.EnsureBuiltinDefinitions(ctx); err != nil {
		t.Fatal(err)
	}
	child, err := a.CreateTask(ctx, CreateTaskInput{Title: "ordinary", Prompt: "check", WorkspaceID: parent.WorkspaceID, WorkflowID: "single_agent", Harness: "codex", Sandbox: "read-only"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.EnqueueTask(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
	got, err := a.store.Repos.Tasks.GetTask(ctx, child.ID)
	if err != nil || got.Status == tasks.StatusQueued {
		t.Fatalf("legacy team decision blocked workbench: %v %v", got.Status, err)
	}
}

func TestWorkbenchTasksExcludeTeamAndHistoricalRepairs(t *testing.T) {
	legacy := legacyTeamTasks([]domain.Job{{TaskID: "current", RepairTaskID: "repair", History: []domain.Execution{{TaskID: "past"}}}})
	items := []tasks.Task{
		{ID: "current", WorkflowID: "single_agent"},
		{ID: "repair", WorkflowID: "single_agent"},
		{ID: "past", WorkflowID: "custom"},
		{ID: "dynamic", WorkflowID: "team-goal-job"},
		{ID: "ordinary", WorkflowID: "single_agent"},
		{ID: "custom", WorkflowID: "custom"},
	}
	got := workbenchTasks(items, legacy)
	if len(got) != 2 || got[0].ID != "ordinary" || got[1].ID != "custom" {
		t.Fatalf("workbench tasks: %+v", got)
	}
}

func TestWorkbenchDoesNotSeedTeamPolicies(t *testing.T) {
	svc, _ := newStorageTestApp(t)
	ctx := context.Background()
	if err := svc.InitializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	// Simulate an upgraded data directory that already has .builtins-v2 but predates team workflows.
	if err := os.MkdirAll(svc.store.Data.Paths.Workflows, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svc.store.Data.Paths.Workflows, ".builtins-v2"), []byte("seeded\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureBuiltinDefinitions(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"team_lead", "team_chief_of_staff", "team_goal", "team_judge"} {
		if _, err := svc.store.Repos.Workflows.GetDefinition(ctx, id); err == nil {
			t.Fatalf("unexpected team workflow %s after upgrade: %v", id, err)
		}
	}
}
