package desktop

import (
	"context"
	"errors"
	"github.com/openmodu/onecatch/internal/domain/tasks"
	"github.com/openmodu/onecatch/pkg/localfile"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	workflows "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestTeamGoalUsesRealQueueAndSurvivesServiceReopen(t *testing.T) {
	a, _ := newStorageTestApp(t)
	ctx := context.Background()
	if err := a.InitializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.EnsureBuiltinDefinitions(ctx); err != nil {
		t.Fatal(err)
	}
	workspace, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	j, err := a.CreateTeamGoal(ctx, domain.Job{Title: "Review", Prompt: "Review the project", WorkspaceID: workspace.ID, WorkflowID: "single_agent", Harness: "codex", Sandbox: "read-only"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.team.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	s, err := a.TeamSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.Jobs[0].ID != j.ID || s.Jobs[0].TaskID == "" {
		t.Fatalf("not linked: %+v", s)
	}
	taskID := s.Jobs[0].TaskID
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		task, err := a.store.Repos.Tasks.GetTask(ctx, taskID)
		if err != nil {
			t.Fatal(err)
		}
		if task.Status == "completed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := a.team.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	a.initTeam() // reopen persisted team state, keeping the same workflow store
	s, err = a.TeamSnapshot(ctx)
	if err != nil || s.Jobs[0].Status != "completed" || s.Jobs[0].Runs != 1 {
		t.Fatalf("reopen %+v %v", s, err)
	}
}
func TestTeamRejectsFullAccessAndLoopingWorkflow(t *testing.T) {
	a, _ := newStorageTestApp(t)
	ctx := context.Background()
	_ = a.InitializeSettings(ctx)
	_ = a.EnsureBuiltinDefinitions(ctx)
	w, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	j := domain.Job{Title: "goal", Prompt: "work", WorkspaceID: w.ID, WorkflowID: "single_agent", Sandbox: "full"}
	if _, err := a.CreateTeamGoal(ctx, j); err == nil {
		t.Fatal("full access accepted")
	}
	d := workflows.Normalize(workflows.Definition{ID: "looping", Name: "loop", LoopEnabled: true, Steps: []workflows.Step{{ID: "work", Name: "Work", Runtime: "codex"}}})
	_, err = a.store.Repos.Workflows.SaveDefinition(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	j.Sandbox = "read-only"
	j.WorkflowID = d.ID
	if _, err := a.CreateTeamGoal(ctx, j); err == nil {
		t.Fatal("unbounded loop accepted")
	}
}
func TestTeamInboxIncludesLiveQuestions(t *testing.T) {
	a, _ := newStorageTestApp(t)
	r := a.runtimes
	r.pendingUserInputs["question"] = &pendingUserInput{runID: "run", ctx: context.Background(), request: agentrun.UserInputRequest{}}
	if !r.teamNeedsInput("run") || r.teamNeedsInput("other") {
		t.Fatal("wrong question ownership")
	}
	r.pendingUserInputs["question"].answered = true
	if r.teamNeedsInput("run") {
		t.Fatal("answered question remained pending")
	}
	r.pendingPermissions["approval"] = &pendingPermission{runID: "run"}
	if !r.teamNeedsInput("run") {
		t.Fatal("approval not surfaced")
	}
}

func TestTeamCIWaitResumesOnlyAfterCompletion(t *testing.T) {
	a, run, _, _ := runWorkflowFixture(t, false)
	ctx := context.Background()
	run.PauseReason = "waiting"
	run.LoopEnabled = false
	node := run.Nodes["review"]
	node.Verdict = workflows.VerdictWait
	node.Wait = &workflows.WaitCondition{Kind: "github-actions", URL: "https://github.com/openmodu/onecatch/actions/runs/123"}
	run.Nodes["review"] = node
	var err error
	run, err = a.store.Repos.Workflows.UpdateRun(ctx, run, run.Revision)
	if err != nil {
		t.Fatal(err)
	}
	status := "in_progress"
	checks := 0
	e := teamExecutor{app: a, check: func(ctx context.Context, endpoint string) (string, error) {
		checks++
		if endpoint != "repos/openmodu/onecatch/actions/runs/123" {
			t.Errorf("wrong endpoint %q", endpoint)
		}
		return status, nil
	}}
	resumed, err := e.PollWait(ctx, run.TaskID)
	if err != nil || resumed {
		t.Fatalf("pending resumed: %v %v", resumed, err)
	}
	status = "completed"
	resumed, err = e.PollWait(ctx, run.TaskID)
	if err != nil || !resumed {
		t.Fatalf("completed not resumed: %v %v", resumed, err)
	}
	if checks != 2 {
		t.Fatalf("checks=%d", checks)
	}
	// Calling again cannot submit a second resume to the same active run.
	resumed, err = e.PollWait(ctx, run.TaskID)
	if err != nil || resumed {
		t.Fatalf("duplicate resume: %v %v", resumed, err)
	}
}

func TestTeamSuspendedParentReleasesQueueOnlyWhenAppropriate(t *testing.T) {
	for _, reason := range []string{"delegated", "waiting", "ask_human"} {
		t.Run(reason, func(t *testing.T) {
			a, run, _, _ := runWorkflowFixture(t, false)
			ctx := context.Background()
			run.PauseReason = reason
			if _, err := a.store.Repos.Workflows.UpdateRun(ctx, run, run.Revision); err != nil {
				t.Fatal(err)
			}
			parent, err := a.store.Repos.Tasks.GetTask(ctx, run.TaskID)
			if err != nil {
				t.Fatal(err)
			}
			parent.ExecutionMode = "queued"
			parent.Queue = &tasks.QueueInfo{State: tasks.QueueActive, Authorized: true}
			if err := a.store.Repos.Tasks.SaveTask(ctx, parent); err != nil {
				t.Fatal(err)
			}
			if err := a.EnsureBuiltinDefinitions(ctx); err != nil {
				t.Fatal(err)
			}
			child, err := a.CreateTask(ctx, CreateTaskInput{Title: "child", Prompt: "check", WorkspaceID: parent.WorkspaceID, WorkflowID: "single_agent", Harness: "codex", Sandbox: "read-only"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := a.EnqueueTask(ctx, child.ID, ""); err != nil {
				t.Fatal(err)
			}
			a.reconcileWorkspaceQueue(parent.WorkspaceID)
			got, err := a.store.Repos.Tasks.GetTask(ctx, child.ID)
			if err != nil {
				t.Fatal(err)
			}
			if reason == "ask_human" {
				if got.Status != tasks.StatusQueued {
					t.Fatal("human pause bypassed")
				}
			} else if got.Status == tasks.StatusQueued {
				t.Fatal("parent blocked child")
			}
		})
	}
}

func TestTeamDecisionAllowsOnlyShadowJudgePastQueue(t *testing.T) {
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
	ids := map[string]string{}
	for _, workflow := range []string{"single_agent", "team_judge"} {
		task, err := a.CreateTask(ctx, CreateTaskInput{Title: workflow, Prompt: "check", WorkspaceID: parent.WorkspaceID, WorkflowID: workflow, Harness: "codex", Sandbox: "read-only"})
		if err != nil {
			t.Fatal(err)
		}
		ids[workflow] = task.ID
		if _, err := a.EnqueueTask(ctx, task.ID, ""); err != nil {
			t.Fatal(err)
		}
	}
	a.reconcileWorkspaceQueue(parent.WorkspaceID)
	for workflow, id := range ids {
		task, err := a.store.Repos.Tasks.GetTask(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if workflow == "single_agent" && task.Status != tasks.StatusQueued {
			t.Fatal("ordinary work bypassed human decision")
		}
		if workflow == "team_judge" && task.Status == tasks.StatusQueued {
			t.Fatal("shadow judge blocked by its question")
		}
	}
}
func TestDaemonRoutesPermissionToOwningRegistry(t *testing.T) {
	a, _ := newStorageTestApp(t)
	ctx := context.Background()
	stop, err := a.ServeTeamReplies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	response := make(chan agentrun.PermissionDecision, 1)
	a.runtimes.pendingPermissions["q"] = &pendingPermission{runID: "owned", response: response}
	if err := a.forwardTeamReply("permission", PermissionDecisionInput{RunID: "wrong", RequestID: "q", Decision: "allow_once"}, nil); err == nil {
		t.Fatal("accepted reply to wrong run")
	}
	if err := a.forwardTeamReply("permission", PermissionDecisionInput{RunID: "owned", RequestID: "q", Decision: "allow_once"}, nil); err != nil {
		t.Fatal(err)
	}
	if (<-response).Behavior != "allow" {
		t.Fatal("reply was not delivered")
	}
}

func TestRuleSyncPreservesExistingProjectInstructions(t *testing.T) {
	a, _ := newStorageTestApp(t)
	ctx := context.Background()
	dir := t.TempDir()
	w, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("Original instructions\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveTeamMemory(ctx, domain.Memory{Text: "Run the targeted tests", WorkspaceID: w.ID}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := a.SyncTeamRules(ctx, w.ID); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil || !strings.HasPrefix(string(b), "Original instructions\n") || strings.Count(string(b), "Run the targeted tests") != 1 {
		t.Fatalf("bad managed section %q %v", b, err)
	}
}
func TestTeamBoundAccountSurvivesCooldown(t *testing.T) {
	a, _ := newStorageTestApp(t)
	r := a.runtimes
	dir := t.TempDir()
	binding := filepath.Join(r.dataRoot, "team-account-runs", "run-codex.json")
	if err := localfile.WriteJSONAtomic(binding, dir); err != nil {
		t.Fatal(err)
	}
	req := agentrun.Request{TeamProfile: true, RunID: "run", Runtime: agentrun.RuntimeCodex, ResumeSessionID: "session", Environment: []string{"PATH=/bin", "CODEX_HOME=old"}}
	r.noteTeamAccountFailure(req, errors.New("rate limit exceeded"))
	var until time.Time
	if err := localfile.ReadJSON(r.teamCooldown(req.Runtime, dir), &until); err != nil || !until.After(time.Now()) {
		t.Fatal("cooldown not persisted", err)
	}
	env, err := r.teamEnvironment(context.Background(), req)
	if err != nil || !slices.Equal(env, []string{"PATH=/bin", "CODEX_HOME=" + dir}) {
		t.Fatalf("resumed against wrong account: %v %v", env, err)
	}
}
