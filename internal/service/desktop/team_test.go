package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openmodu/onecatch/internal/domain/tasks"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	workflows "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestTeamGoalUsesIndependentQueueAndSurvivesServiceReopen(t *testing.T) {
	a := newTeamTestApp(t)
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
	session := waitTeamSession(t, a, taskID, "completed")
	if session.JobID != j.ID || session.AgentSession == "" {
		t.Fatal("session identity lost")
	}
	if tasks, err := a.ListTasks(ctx, workspace.ID); err != nil || len(tasks) != 0 {
		t.Fatalf("team created workbench task: %+v %v", tasks, err)
	}
	if queued, err := a.QueueSnapshot(ctx, workspace.ID); err != nil || len(queued) != 0 {
		t.Fatal("workbench queue polluted")
	}
	if _, err := a.GetRunDetail(ctx, session.ID); err == nil {
		t.Fatal("team run visible to workbench")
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
func TestTeamRejectsInvalidAccessAndLoopingWorkflow(t *testing.T) {
	a, _ := newStorageTestApp(t)
	ctx := context.Background()
	_ = a.InitializeSettings(ctx)
	_ = a.EnsureBuiltinDefinitions(ctx)
	w, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	j := domain.Job{Title: "goal", Prompt: "work", WorkspaceID: w.ID, WorkflowID: "single_agent", Sandbox: "unknown"}
	if _, err := a.CreateTeamGoal(ctx, j); err == nil {
		t.Fatal("invalid access accepted")
	}
	j.Sandbox = "full"
	if created, err := a.CreateTeamGoal(ctx, j); err != nil || created.Sandbox != "full" {
		t.Fatalf("full access goal: %+v, %v", created, err)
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

func waitTeamSession(t *testing.T, a *Service, id, status string) teamrun.Session {
	t.Helper()
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
		s, err := a.teamQueue.Read(id)
		if err != nil {
			t.Fatal(err)
		}
		if s.Status == status {
			return s
		}
		time.Sleep(5 * time.Millisecond)
	}
	s, _ := a.teamQueue.Read(id)
	t.Fatalf("team session status=%s, want %s: %s", s.Status, status, s.Summary)
	return s
}

type waitEngine struct{}

func (waitEngine) Run(_ context.Context, req agentrun.Request, _ agentrun.Sink) (agentrun.Result, error) {
	if strings.HasSuffix(req.StepRunID, "-2") {
		return agentrun.Result{Succeeded: true, FinalMessage: `{"verdict":"pass","summary":"ok"}`}, nil
	}
	return agentrun.Result{Succeeded: true, FinalMessage: `{"verdict":"wait","summary":"CI","wait":{"kind":"github-actions","url":"https://github.com/openmodu/onecatch/actions/runs/123"}}`}, nil
}
func TestTeamCIWaitResumesOnlyAfterCompletion(t *testing.T) {
	a, _ := newStorageTestApp(t)
	ctx := context.Background()
	a.teamQueue = teamrun.New(a.rootCtx, a.DataRoot(), waitEngine{}, nil)
	id, err := a.teamQueue.Prepare(domain.Job{ID: "ci", Title: "CI", Prompt: "check", WorkspaceID: "repo", WorkflowID: "team_lead", Sandbox: "read-only"}, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.teamQueue.Enqueue(ctx, id, "", false); err != nil {
		t.Fatal(err)
	}
	waitTeamSession(t, a, id, "waiting")
	status := "in_progress"
	checks := 0
	e := teamExecutor{app: a, check: func(ctx context.Context, endpoint string) (string, error) {
		checks++
		if endpoint != "repos/openmodu/onecatch/actions/runs/123" {
			t.Errorf("wrong endpoint %q", endpoint)
		}
		return status, nil
	}}
	resumed, err := e.PollWait(ctx, id)
	if err != nil || resumed {
		t.Fatalf("pending resumed: %v %v", resumed, err)
	}
	status = "completed"
	resumed, err = e.PollWait(ctx, id)
	if err != nil || !resumed {
		t.Fatalf("completed not resumed: %v %v", resumed, err)
	}
	if checks != 2 {
		t.Fatalf("checks=%d", checks)
	}
	// Calling again cannot submit a second resume to the same active run.
	resumed, err = e.PollWait(ctx, id)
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
			if _, err := a.EnqueueTask(ctx, child.ID); err != nil {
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
	// Legacy approved project lessons with a MemberID should still sync.
	if err := a.SaveTeamMemory(ctx, domain.Memory{Category: domain.MemoryLessons, Text: "Use make_latest=false when backfilling historical releases", WorkspaceID: w.ID, MemberID: "lead"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := a.SyncTeamRules(ctx, w.ID); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil || !strings.HasPrefix(string(b), "Original instructions\n") ||
		strings.Count(string(b), "Run the targeted tests") != 1 ||
		strings.Count(string(b), "Use make_latest=false when backfilling historical releases") != 1 {
		t.Fatalf("bad managed section %q %v", b, err)
	}
	// Must not create an untracked CLAUDE.md when the repo only has AGENTS.md.
	if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatalf("expected CLAUDE.md not to be created when absent, got err=%v", err)
	}
	// When CLAUDE.md already exists, SyncTeamRules updates it too.
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("Claude rules\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := a.SyncTeamRules(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	cb, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
	if err != nil || !strings.HasPrefix(string(cb), "Claude rules\n") || !strings.Contains(string(cb), "Run the targeted tests") {
		t.Fatalf("bad CLAUDE.md managed section %q %v", cb, err)
	}
}
func TestWorkbenchTasksExcludeTeamAndHistoricalRepairs(t *testing.T) {
	legacy := legacyTeamTasks(domain.State{Jobs: []domain.Job{{TaskID: "current", RepairTaskID: "repair", History: []domain.Execution{{TaskID: "past"}}}}})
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

func TestTeamAndWorkbenchRunConcurrentlyInSameProject(t *testing.T) {
	ctx := context.Background()
	work := &fifoEngine{started: make(chan agentrun.Request, 2), release: make(chan struct{})}
	agents := &fifoEngine{started: make(chan agentrun.Request, 2), release: make(chan struct{})}
	a, _ := newLocalTestApp(t, work)
	a.teamQueue = teamrun.New(a.rootCtx, a.DataRoot(), agents, nil)
	if err := a.InitializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	w, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	create := func(title string) tasks.Task {
		t.Helper()
		task, err := a.CreateTask(ctx, CreateTaskInput{Title: title, Prompt: title, WorkspaceID: w.ID, WorkflowID: "single_agent", Harness: "codex", Sandbox: "read-only"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = a.EnqueueTask(ctx, task.ID); err != nil {
			t.Fatal(err)
		}
		return task
	}
	started := func(engine *fifoEngine) agentrun.Request {
		t.Helper()
		select {
		case r := <-engine.started:
			return r
		case <-time.After(4 * time.Second):
			t.Fatal("agent did not start")
			return agentrun.Request{}
		}
	}
	first := create("first")
	workReq := started(work)
	second := create("second")
	e := teamExecutor{app: a}
	job := domain.Job{ID: "team_test", Title: "team", Prompt: "team", WorkspaceID: w.ID, WorkflowID: "single_agent", Harness: "codex", Sandbox: "read-only"}
	id, err := e.Prepare(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Dispatch(ctx, id); err != nil {
		t.Fatal(err)
	}
	teamReq := started(agents)
	if !teamReq.TeamProfile || workReq.TeamProfile || teamReq.RunID == workReq.RunID || teamReq.Workspace != workReq.Workspace {
		t.Fatal("incorrect agent routing")
	}
	if items, err := a.ListTasks(ctx, w.ID); err != nil || len(items) != 2 {
		t.Fatalf("workbench tasks=%v err=%v", items, err)
	}
	if items, err := a.QueueSnapshot(ctx, w.ID); err != nil || len(items) != 2 || items[0].ID != first.ID || items[1].ID != second.ID {
		t.Fatalf("workbench queue changed: %+v %v", items, err)
	}
	close(work.release)
	next := started(work)
	if next.TeamProfile || next.RunID == teamReq.RunID {
		t.Fatal("workbench failed to advance independently")
	}
	close(agents.release)
	waitTeamSession(t, a, id, "completed")
	if err = a.SubmitTeamMessage(ctx, id, "continue"); err != nil {
		t.Fatal(err)
	}
	resumed := started(agents)
	if resumed.ResumeSessionID != "session_fifo" || resumed.RunID != id || resumed.StepRunID == teamReq.StepRunID {
		t.Fatal("wrong team continuation")
	}
	waitTeamSession(t, a, id, "completed")
	if err = a.SubmitTeamMessage(ctx, first.ID, "wrong target"); err == nil {
		t.Fatal("workbench task accepted by team")
	}
	if _, err = a.EnqueueTask(ctx, id); err == nil {
		t.Fatal("team session accepted by workbench")
	}
}

func TestTeamInputIDsDoNotCollideWithWorkbench(t *testing.T) {
	a, _ := newStorageTestApp(t)
	r := a.runtimes
	request := agentrun.UserInputRequest{ID: "same"}
	work := r.registerUserInput(context.Background(), "run_1", "a", request)
	team := r.registerUserInput(context.Background(), "ts_1", "b", request)
	if team == work {
		t.Fatal("same provider request overwrote another conversation")
	}
	if err := r.ResolveUserInput("ts_1", "same", agentrun.UserInputResponse{Cancelled: true}); err != nil {
		t.Fatal(err)
	}
	if work.answered || !team.answered {
		t.Fatal("answer crossed conversations")
	}
}

func newTeamTestApp(t *testing.T) *Service {
	t.Helper()
	a, _ := newStorageTestApp(t)
	a.teamQueue = teamrun.New(a.rootCtx, a.DataRoot(), &verdictEngine{}, nil)
	return a
}

type teamDecisionRunner struct{ requests chan agentrun.Request }

func (teamDecisionRunner) Runtime() agentrun.Runtime { return agentrun.RuntimeCodex }
func (teamDecisionRunner) Available() bool           { return true }
func (teamDecisionRunner) SupportsInteractivePermissions(s agentrun.Sandbox) bool {
	return (&agentrun.CodexRunner{}).SupportsInteractivePermissions(s)
}
func (r teamDecisionRunner) Run(_ context.Context, req agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
	r.requests <- req
	msg := `{"verdict":"ask_human","summary":"继续吗？","team":{"options":["继续","暂停"]}}`
	if req.ResumeSessionID != "" {
		msg = `{"verdict":"pass","summary":"已核对"}`
	}
	sink(agentrun.Event{Kind: agentrun.KindMessage, Text: msg})
	return agentrun.Result{Succeeded: true, SessionID: "team-only", FinalMessage: msg}, nil
}

func TestTeamDecisionRoundTripWithoutWorkbenchDefinitions(t *testing.T) {
	a, _ := newStorageTestApp(t)
	ctx := context.Background()
	if err := a.InitializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	runner := teamDecisionRunner{requests: make(chan agentrun.Request, 4)}
	a.runtimes.mu.Lock()
	a.runtimes.engine = agentrun.NewEngineWithRunners(runner)
	a.runtimes.mu.Unlock()
	w, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.CreateTeamGoal(ctx, domain.Job{Title: "check", Prompt: "check", WorkflowID: "team_lead", Harness: "codex", WorkspaceID: w.ID, Sandbox: "read-only"}); err != nil {
		t.Fatal(err)
	}
	if err = a.tickTeam(ctx); err != nil {
		t.Fatal(err)
	}
	state, err := a.TeamSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := state.Jobs[0].TaskID
	waitTeamSession(t, a, id, "paused")
	if err = a.tickTeam(ctx); err != nil {
		t.Fatal(err)
	}
	state, err = a.TeamSnapshot(ctx)
	if err != nil || len(state.Decisions) != 1 {
		t.Fatalf("missing decision %+v %v", state, err)
	}
	if err = a.SetTeamSandbox(ctx, state.Jobs[0].ID, id, "full"); err != nil {
		t.Fatal(err)
	}
	if err = a.AnswerTeamDecision(ctx, state.Decisions[0].ID, "继续"); err != nil {
		t.Fatal(err)
	}
	waitTeamSession(t, a, id, "completed")
	first, next := <-runner.requests, <-runner.requests
	if !first.TeamProfile || first.Sandbox != agentrun.SandboxReadOnly || first.PermissionHandler == nil || next.Sandbox != agentrun.SandboxFull || next.PermissionHandler != nil || next.ResumeSessionID != "team-only" || first.RunID != next.RunID {
		t.Fatal("wrong team context")
	}
	if defs, err := a.store.Repos.Workflows.ListDefinitions(ctx); err != nil || len(defs) > 0 {
		t.Fatalf("created workbench workflows: %v, %v", defs, err)
	}
	if items, err := a.store.Repos.Tasks.ListTasks(ctx, ""); err != nil || len(items) > 0 {
		t.Fatalf("created workbench tasks: %v, %v", items, err)
	}
}

func TestTeamMemberModelAtDispatch(t *testing.T) {
	a := newTeamTestApp(t)
	ctx := t.Context()
	if err := a.InitializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	w, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.CreateTeamGoal(ctx, domain.Job{Title: "check", Prompt: "inspect", MemberID: "engineer", WorkspaceID: w.ID, WorkflowID: "team_goal", Sandbox: "read-only"})
	if err != nil {
		t.Fatal(err)
	}
	st, err := a.TeamSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, old := range st.Members {
		if old.ID != "engineer" {
			continue
		}
		m := old
		m.Harness = "trae"
		m.Model = "dispatch-model"
		if err := a.SaveTeamMemberIf(ctx, m, old); err != nil {
			t.Fatal(err)
		}
		if err := a.SaveTeamMemberIf(ctx, old, old); err == nil {
			t.Fatal("stale member change overwrote newer settings")
		}
	}
	if err := a.team.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	st, err = a.TeamSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	session := waitTeamSession(t, a, st.Jobs[0].TaskID, "completed")
	if session.Model != "dispatch-model" || session.Harness != "trae" {
		t.Fatalf("got %s %s", session.Harness, session.Model)
	}
}

type liveTeamApprovalRunner struct {
	teamDecisionRunner
	done chan error
}

func (r liveTeamApprovalRunner) Run(ctx context.Context, req agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
	r.requests <- req
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if req.PermissionHandler == nil {
		err := fmt.Errorf("no interactive handler for %s", req.Sandbox)
		r.done <- err
		return agentrun.Result{}, err
	}
	for _, id := range []string{"pending", "next"} {
		decision, err := req.PermissionHandler(ctx, agentrun.PermissionRequest{ID: id, ToolName: "shell"})
		if err != nil || decision.Behavior != "allow" || decision.DecisionClassification != "user_temporary" {
			err = fmt.Errorf("request %s: decision=%+v err=%v", id, decision, err)
			r.done <- err
			return agentrun.Result{}, err
		}
	}
	r.done <- nil
	return agentrun.Result{Succeeded: true, FinalMessage: `{"verdict":"pass","summary":"ok"}`}, nil
}

func TestTeamGrantFullDuringApproval(t *testing.T) {
	for _, name := range []string{"desktop", "daemon"} {
		t.Run(name, func(t *testing.T) {
			a, _ := newStorageTestApp(t)
			ctx := t.Context()
			if err := a.InitializeSettings(ctx); err != nil {
				t.Fatal(err)
			}
			runner := liveTeamApprovalRunner{teamDecisionRunner{make(chan agentrun.Request, 1)}, make(chan error, 1)}
			a.runtimes.mu.Lock()
			a.runtimes.engine = agentrun.NewEngineWithRunners(runner)
			a.runtimes.mu.Unlock()
			w, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			job, err := a.CreateTeamGoal(ctx, domain.Job{Title: "access", Prompt: "check", WorkspaceID: w.ID, WorkflowID: "single_agent", Harness: "codex", Sandbox: "workspace-write"})
			if err != nil {
				t.Fatal(err)
			}
			if err = a.tickTeam(ctx); err != nil {
				t.Fatal(err)
			}
			var req agentrun.Request
			select {
			case req = <-runner.requests:
			case <-time.After(3 * time.Second):
				t.Fatal("missing turn")
			}
			for deadline := time.Now().Add(2 * time.Second); !a.runtimes.teamNeedsInput(req.RunID); {
				if time.Now().After(deadline) {
					t.Fatal("missing initial approval")
				}
				time.Sleep(time.Millisecond)
			}
			host := &hostedTeam{app: a}
			if name == "daemon" {
				stop, err := a.ServeTeamReplies(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer stop()
				phone := &Service{store: a.store, teamQueue: teamrun.New(a.rootCtx, a.DataRoot(), nil, nil)}
				defer phone.teamQueue.Close()
				phone.initTeam()
				host = &hostedTeam{app: phone}
			}
			if err = host.SetJobSandbox(ctx, "wrong", req.RunID, "full"); err == nil {
				t.Fatal("accepted mismatched job")
			}
			if err = host.SetJobSandbox(ctx, job.ID, req.RunID, "full"); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-runner.done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("tool approval still blocked")
			}
			s := waitTeamSession(t, a, req.RunID, "completed")
			if s.Attempt != 1 || s.Sandbox != "full" || a.runtimes.teamNeedsInput(req.RunID) {
				t.Fatalf("bad final state: %+v", s)
			}
		})
	}
}
