package workflows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	domaintasks "github.com/openmodu/onecatch/internal/domain/tasks"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	domainworkspaces "github.com/openmodu/onecatch/internal/domain/workspaces"
	localstore "github.com/openmodu/onecatch/internal/repo/localstore"
	"github.com/openmodu/onecatch/internal/repo/workspacelock"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"github.com/openmodu/onecatch/internal/usecase/agentrun/seam"
)

type engineScript struct {
	runtime agentrun.Runtime
	events  []agentrun.Event
	result  agentrun.Result
	err     error
}

type scriptedEngine struct {
	onCall    func(index int)
	scripts   []engineScript
	calls     []agentrun.Request
	available map[agentrun.Runtime]bool
}

func (e *scriptedEngine) Available(runtime agentrun.Runtime) bool {
	return e.available[runtime]
}

func (e *scriptedEngine) Run(_ context.Context, request agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
	e.calls = append(e.calls, request)
	if e.onCall != nil {
		e.onCall(len(e.calls) - 1)
	}
	if len(e.scripts) == 0 {
		return agentrun.Result{}, errors.New("unexpected engine call")
	}
	script := e.scripts[0]
	e.scripts = e.scripts[1:]
	if script.runtime != "" && script.runtime != request.Runtime {
		return agentrun.Result{}, fmt.Errorf("runtime = %s, want %s", request.Runtime, script.runtime)
	}
	for _, ev := range script.events {
		sink(ev)
	}
	sink(agentrun.Event{Kind: agentrun.KindMessage, Text: "streamed", At: time.Now()})
	return script.result, script.err
}

type fixedGitInspector struct {
	mu    sync.Mutex
	calls int
}

type blockingEngine struct {
	started chan struct{}
	release chan struct{}
}

func (e *blockingEngine) Available(agentrun.Runtime) bool { return true }
func (e *blockingEngine) Run(ctx context.Context, _ agentrun.Request, _ agentrun.Sink) (agentrun.Result, error) {
	close(e.started)
	select {
	case <-ctx.Done():
		return agentrun.Result{}, ctx.Err()
	case <-e.release:
		return success("done", "session"), nil
	}
}

func (g *fixedGitInspector) Inspect(context.Context, string) (domainworkspaces.GitSnapshot, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls++
	return domainworkspaces.GitSnapshot{IsRepo: true, Head: "abc", Status: " M main.go", DiffStat: "main.go | 1 +"}, nil
}

func TestExecuteTaskRunsReviewLoopAndResumesEachStepSession(t *testing.T) {
	definition := reviewLoop()
	engine := &scriptedEngine{
		available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true, agentrun.RuntimeClaude: true},
		scripts: []engineScript{
			{runtime: agentrun.RuntimeCodex, result: success(`{"verdict":"pass","summary":"implemented"}`, "impl-1")},
			{runtime: agentrun.RuntimeClaude, result: success(`{"verdict":"rework","summary":"add tests"}`, "review-1")},
			{runtime: agentrun.RuntimeCodex, result: success(`{"verdict":"pass","summary":"tests added"}`, "impl-2")},
			{runtime: agentrun.RuntimeClaude, result: success(`{"verdict":"pass","summary":"looks good"}`, "review-2")},
		},
	}
	usecase, store, task := setupUsecase(t, definition, engine)

	run, err := usecase.ExecuteTask(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != domainworkflows.RunCompleted || run.ReworkRounds["review>implement"] != 1 {
		t.Fatalf("run = %+v", run)
	}
	if len(engine.calls) != 4 {
		t.Fatalf("engine calls = %d", len(engine.calls))
	}
	wantRuntimes := []agentrun.Runtime{agentrun.RuntimeCodex, agentrun.RuntimeClaude, agentrun.RuntimeCodex, agentrun.RuntimeClaude}
	for i, runtime := range wantRuntimes {
		if engine.calls[i].Runtime != runtime {
			t.Fatalf("call %d runtime = %s, want %s", i, engine.calls[i].Runtime, runtime)
		}
	}
	if !strings.Contains(engine.calls[2].Prompt, "Rework feedback from `review` (Review)") || !strings.Contains(engine.calls[2].Prompt, "add tests") || strings.Contains(engine.calls[2].Prompt, "## Task") {
		t.Fatalf("rework turn must carry only the feedback into the resumed session:\n%s", engine.calls[2].Prompt)
	}
	if engine.calls[2].ResumeSessionID != "impl-1" || engine.calls[3].ResumeSessionID != "review-1" {
		t.Fatalf("resume sessions = %q, %q", engine.calls[2].ResumeSessionID, engine.calls[3].ResumeSessionID)
	}
	if engine.calls[0].Sandbox != agentrun.SandboxFull {
		t.Fatalf("sandbox = %s, want full", engine.calls[0].Sandbox)
	}
	if !strings.Contains(engine.calls[1].Prompt, `"verdict":"rework"`) || !strings.Contains(engine.calls[1].Prompt, "implemented") {
		t.Fatalf("prompts did not include outcome contract/handoff:\n%s\n---\n%s", engine.calls[0].Prompt, engine.calls[1].Prompt)
	}
	storedTask, err := store.Repos.Tasks.GetTask(context.Background(), task.ID)
	if err != nil || storedTask.Status != domaintasks.StatusCompleted {
		t.Fatalf("stored task = %+v, %v", storedTask, err)
	}
	stepRuns, err := store.Repos.Workflows.ListStepRuns(context.Background(), run.ID)
	if err != nil || len(stepRuns) != 4 {
		t.Fatalf("step runs = %+v, %v", stepRuns, err)
	}
	for _, stepRun := range stepRuns {
		events, err := store.Repos.Workflows.ListRuntimeEvents(context.Background(), run.ID, stepRun.ID, 0, 10)
		if err != nil || len(events) != 1 {
			t.Fatalf("runtime events for %s = %+v, %v", stepRun.ID, events, err)
		}
	}
	locks, err := filepath.Glob(filepath.Join(store.Data.Paths.Locks, "*.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if len(locks) != 0 {
		t.Fatalf("workspace lock was not released: %v", locks)
	}
	summary, err := os.ReadFile(filepath.Join(store.Data.Paths.Runs, run.ID, "SUMMARY.md"))
	if err != nil || !strings.Contains(string(summary), "looks good") {
		t.Fatalf("summary = %q, %v", summary, err)
	}
}

func TestDirectAgentUsesPlainPromptsAndNaturalReplies(t *testing.T) {
	definition := domainworkflows.Definition{
		ID: "single_agent", Name: "Single Agent",
		Policy: domainworkflows.Policy{MaxConsecutiveFailures: 3, StepTimeoutSeconds: 10},
		Steps: []domainworkflows.Step{{
			ID: "execute", Name: "Execute", Runtime: "codex",
		}},
	}
	engine := &scriptedEngine{
		available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true},
		scripts: []engineScript{
			{runtime: agentrun.RuntimeCodex, result: success("Committed the changes.", "session-1")},
			{runtime: agentrun.RuntimeCodex, result: success("Pushed the commit.", "session-2")},
		},
	}
	usecase, store, task := setupUsecase(t, definition, engine)

	completed, err := usecase.ExecuteTask(context.Background(), task.ID)
	if err != nil || completed.Status != domainworkflows.RunCompleted {
		t.Fatalf("completed run = %+v, %v", completed, err)
	}
	if got := engine.calls[0].Prompt; got != task.Prompt {
		t.Fatalf("direct Agent prompt = %q, want %q", got, task.Prompt)
	}
	if strings.Contains(engine.calls[0].Prompt, "workflow step") || strings.Contains(engine.calls[0].Prompt, "Allowed outcomes") {
		t.Fatalf("direct Agent received workflow protocol: %s", engine.calls[0].Prompt)
	}
	stepRuns, err := store.Repos.Workflows.ListStepRuns(context.Background(), completed.ID)
	if err != nil || len(stepRuns) != 1 || stepRuns[0].Verdict != "pass" || stepRuns[0].Summary != "Committed the changes." {
		t.Fatalf("direct Agent step runs = %+v, %v", stepRuns, err)
	}

	continued, err := usecase.ResumeRun(context.Background(), completed.ID, "Push the commit.")
	if err != nil || continued.Status != domainworkflows.RunCompleted {
		t.Fatalf("continued run = %+v, %v", continued, err)
	}
	if got := engine.calls[1].Prompt; got != "Push the commit." {
		t.Fatalf("continued direct Agent prompt = %q", got)
	}
	if engine.calls[1].ResumeSessionID != "session-1" {
		t.Fatalf("continued session = %q", engine.calls[1].ResumeSessionID)
	}
}

func TestTaskCompletionPreservesTitleUpdatedDuringRun(t *testing.T) {
	definition := domainworkflows.Definition{
		ID: "single_agent", Name: "Single Agent",
		Policy: domainworkflows.Policy{MaxConsecutiveFailures: 3, StepTimeoutSeconds: 10},
		Steps: []domainworkflows.Step{{
			ID: "execute", Name: "Execute", Runtime: "codex",
		}},
	}
	engine := &blockingEngine{started: make(chan struct{}), release: make(chan struct{})}
	usecase, store, task := setupUsecase(t, definition, engine)
	run, err := usecase.StartTask(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, executeErr := usecase.ExecuteRun(context.Background(), run.ID)
		done <- executeErr
	}()
	select {
	case <-engine.started:
	case <-time.After(time.Second):
		t.Fatal("run did not reach the Agent")
	}
	if updated, updateErr := store.Repos.Tasks.UpdateTaskTitle(context.Background(), task.ID, task.Title, "异步生成的标题", time.Now().UTC()); updateErr != nil || !updated {
		t.Fatalf("UpdateTaskTitle() = %t, %v", updated, updateErr)
	}
	close(engine.release)
	select {
	case executeErr := <-done:
		if executeErr != nil {
			t.Fatal(executeErr)
		}
	case <-time.After(time.Second):
		t.Fatal("run did not complete")
	}
	stored, err := store.Repos.Tasks.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Title != "异步生成的标题" || stored.Status != domaintasks.StatusCompleted {
		t.Fatalf("completed task = %+v", stored)
	}
}

func TestResumeRunUsesSnapshotSessionAndHumanInstruction(t *testing.T) {
	definition := oneStepPauseWorkflow()
	engine := &scriptedEngine{
		available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true},
		scripts: []engineScript{
			{runtime: agentrun.RuntimeCodex, result: success(`{"verdict":"ask_human","summary":"please decide"}`, "session-1")},
			{runtime: agentrun.RuntimeCodex, result: success(`{"verdict":"pass","summary":"done"}`, "session-2")},
		},
	}
	usecase, store, task := setupUsecase(t, definition, engine)
	paused, err := usecase.ExecuteTask(context.Background(), task.ID)
	if err != nil || paused.Status != domainworkflows.RunPaused {
		t.Fatalf("paused run = %+v, %v", paused, err)
	}
	root := store.Data.Paths.Root
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := localstore.OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	resumedUsecase := NewUsecase(reopened.Repos.Tasks, reopened.Repos.Workflows, engine, workspacelock.New(reopened.Data.Paths.Locks), &fixedGitInspector{})
	resumeNow := time.Date(2026, 7, 10, 16, 0, 0, 0, time.UTC)
	resumedUsecase.now = func() time.Time {
		resumeNow = resumeNow.Add(time.Second)
		return resumeNow
	}
	resumedUsecase.newID = func(prefix string) string { return prefix + "_resumed" }
	completed, err := resumedUsecase.ResumeRun(context.Background(), paused.ID, "继续并确认当前结果")
	if err != nil || completed.Status != domainworkflows.RunCompleted {
		t.Fatalf("resumed run = %+v, %v", completed, err)
	}
	if engine.calls[1].ResumeSessionID != "session-1" || !strings.Contains(engine.calls[1].Prompt, "继续并确认当前结果") {
		t.Fatalf("resume request = %+v", engine.calls[1])
	}
	events, err := reopened.Repos.Workflows.ListEvents(context.Background(), completed.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	foundInstruction := false
	for _, event := range events {
		if event.Type == "run.resumed" && strings.Contains(string(event.Payload), `"instruction":"继续并确认当前结果"`) {
			foundInstruction = true
		}
	}
	if !foundInstruction {
		t.Fatalf("run.resumed event did not persist the human instruction: %+v", events)
	}
	stepRuns, err := reopened.Repos.Workflows.ListStepRuns(context.Background(), completed.ID)
	if err != nil || len(stepRuns) != 2 || stepRuns[1].Attempt != 2 {
		t.Fatalf("step runs = %+v, %v", stepRuns, err)
	}
}

func TestResumeCompletedRunContinuesExistingAgentSession(t *testing.T) {
	definition := oneStepPauseWorkflow()
	engine := &scriptedEngine{
		available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true},
		scripts: []engineScript{
			{runtime: agentrun.RuntimeCodex, result: success(`{"verdict":"pass","summary":"first turn done"}`, "session-1")},
			{runtime: agentrun.RuntimeCodex, result: success(`{"verdict":"pass","summary":"follow-up done"}`, "session-2")},
		},
	}
	usecase, store, task := setupUsecase(t, definition, engine)
	completed, err := usecase.ExecuteTask(context.Background(), task.ID)
	if err != nil || completed.Status != domainworkflows.RunCompleted {
		t.Fatalf("completed run = %+v, %v", completed, err)
	}

	continued, err := usecase.ResumeRun(context.Background(), completed.ID, "继续检查剩余问题")
	if err != nil || continued.Status != domainworkflows.RunCompleted {
		t.Fatalf("continued run = %+v, %v", continued, err)
	}
	if len(engine.calls) != 2 || engine.calls[1].ResumeSessionID != "session-1" || !strings.Contains(engine.calls[1].Prompt, "继续检查剩余问题") {
		t.Fatalf("continuation request = %+v", engine.calls)
	}
	stepRuns, err := store.Repos.Workflows.ListStepRuns(context.Background(), completed.ID)
	if err != nil || len(stepRuns) != 2 || stepRuns[1].Attempt != 2 {
		t.Fatalf("step runs = %+v, %v", stepRuns, err)
	}
	events, err := store.Repos.Workflows.ListEvents(context.Background(), completed.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	foundResume := false
	for _, event := range events {
		if event.Type == "run.resumed" && strings.Contains(string(event.Payload), "继续检查剩余问题") {
			foundResume = true
		}
	}
	if !foundResume {
		t.Fatalf("missing completed-run resume event: %+v", events)
	}
	storedTask, err := store.Repos.Tasks.GetTask(context.Background(), task.ID)
	if err != nil || storedTask.Status != domaintasks.StatusCompleted {
		t.Fatalf("stored task = %+v, %v", storedTask, err)
	}
}

func TestResumeCompletedRunAppliesRuntimeProfileAndStartsFreshAgentSession(t *testing.T) {
	definition := oneStepPauseWorkflow()
	definition.Steps[0].ReasoningEffort = "low"
	engine := &scriptedEngine{
		available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true, agentrun.RuntimeClaude: true},
		scripts: []engineScript{
			{runtime: agentrun.RuntimeCodex, result: success(`{"verdict":"pass","summary":"first turn done"}`, "codex-session")},
			{runtime: agentrun.RuntimeClaude, result: success(`{"verdict":"pass","summary":"follow-up done"}`, "claude-session")},
		},
	}
	usecase, store, task := setupUsecase(t, definition, engine)
	completed, err := usecase.ExecuteTask(context.Background(), task.ID)
	if err != nil || completed.Status != domainworkflows.RunCompleted {
		t.Fatalf("completed run = %+v, %v", completed, err)
	}

	continued, err := usecase.ResumeRunWithProfile(context.Background(), completed.ID, "用 Claude 继续", ResumeProfile{
		StepID:  "implement",
		Harness: "claude",
		Model:   "opus",
		RuntimeSettings: domainworkflows.ResolvedRuntimeSettings{
			ReasoningEffort: "high",
		},
	})
	if err != nil || continued.Status != domainworkflows.RunCompleted {
		t.Fatalf("continued run = %+v, %v", continued, err)
	}
	if len(engine.calls) != 2 {
		t.Fatalf("engine calls = %+v", engine.calls)
	}
	request := engine.calls[1]
	if request.Runtime != agentrun.RuntimeClaude || request.Model != "opus" || request.ReasoningEffort != "high" {
		t.Fatalf("configured continuation request = %+v", request)
	}
	if request.ResumeSessionID != "" {
		t.Fatalf("changed runtime must not reuse the Codex session, got %q", request.ResumeSessionID)
	}
	storedDefinition, err := store.Repos.Workflows.GetRunDefinition(context.Background(), continued.ID)
	if err != nil || storedDefinition.Steps[0].Runtime != "claude" || storedDefinition.Steps[0].Model != "opus" || storedDefinition.Steps[0].ReasoningEffort != "high" {
		t.Fatalf("stored run profile = %+v, %v", storedDefinition.Steps[0], err)
	}
	storedRun, err := store.Repos.Workflows.GetRun(context.Background(), continued.ID)
	if err != nil || storedRun.RuntimeSettings["claude"].ReasoningEffort != "high" || storedRun.Sessions["implement"] != "claude-session" {
		t.Fatalf("stored configured run = %+v, %v", storedRun, err)
	}
}

func TestQueuedInstructionsAreClaimedPriorityFirstAtStepBoundary(t *testing.T) {
	definition := oneStepPauseWorkflow()
	engine := &scriptedEngine{
		available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true},
		scripts:   []engineScript{{runtime: agentrun.RuntimeCodex, result: success(`{"verdict":"pass","summary":"done"}`, "session-1")}},
	}
	usecase, store, task := setupUsecase(t, definition, engine)
	run, err := usecase.StartTask(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 7, 10, 15, 30, 0, 0, time.UTC)
	for _, instruction := range []domainworkflows.Instruction{
		{ID: "normal", Content: "run the ordinary check", CreatedAt: base},
		{ID: "priority", Content: "fix the urgent failure", Priority: true, CreatedAt: base.Add(time.Second)},
	} {
		if _, err := store.Repos.Workflows.EnqueueInstruction(context.Background(), run.ID, instruction); err != nil {
			t.Fatal(err)
		}
	}
	completed, err := usecase.ExecuteRun(context.Background(), run.ID)
	if err != nil || completed.Status != domainworkflows.RunCompleted {
		t.Fatalf("ExecuteRun() = %+v, %v", completed, err)
	}
	prompt := engine.calls[0].Prompt
	if priority, normal := strings.Index(prompt, "fix the urgent failure"), strings.Index(prompt, "run the ordinary check"); priority < 0 || normal < 0 || priority > normal {
		t.Fatalf("instruction order in prompt = %q", prompt)
	}
	instructions, err := store.Repos.Workflows.ListInstructions(context.Background(), run.ID)
	if err != nil || len(instructions) != 2 || instructions[0].Status != domainworkflows.InstructionApplied || instructions[1].Status != domainworkflows.InstructionApplied {
		t.Fatalf("ListInstructions() = %+v, %v", instructions, err)
	}
	events, err := store.Repos.Workflows.ListEvents(context.Background(), run.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	foundApplied := false
	for _, event := range events {
		foundApplied = foundApplied || event.Type == "instruction.applied"
	}
	if !foundApplied {
		t.Fatalf("instruction.applied event missing: %+v", events)
	}
}

func TestStepRunPersistsUsageAndDuration(t *testing.T) {
	definition := oneStepPauseWorkflow()
	result := success(`{"verdict":"pass","summary":"done"}`, "session-usage")
	result.Usage = agentrun.Usage{InputTokens: 1234, CachedInputTokens: 900, CacheCreationInputTokens: 40, OutputTokens: 321, ReasoningOutputTokens: 123}
	engine := &scriptedEngine{available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true}, scripts: []engineScript{{result: result}}}
	usecase, store, task := setupUsecase(t, definition, engine)
	run, err := usecase.ExecuteTask(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	stepRuns, err := store.Repos.Workflows.ListStepRuns(context.Background(), run.ID)
	if err != nil || len(stepRuns) != 1 {
		t.Fatalf("ListStepRuns() = %+v, %v", stepRuns, err)
	}
	if stepRuns[0].InputTokens != 1234 || stepRuns[0].CachedInputTokens != 900 || stepRuns[0].CacheCreationInputTokens != 40 || stepRuns[0].OutputTokens != 321 || stepRuns[0].ReasoningOutputTokens != 123 || stepRuns[0].DurationMS <= 0 {
		t.Fatalf("usage and duration = %+v", stepRuns[0])
	}
}

func TestMalformedVerdictIsRecordedAsFailureAndRetried(t *testing.T) {
	definition := oneStepPauseWorkflow()
	engine := &scriptedEngine{
		available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true},
		scripts: []engineScript{
			{runtime: agentrun.RuntimeCodex, result: success(`{"verdict":"invented","summary":"wrong"}`, "session-1")},
			{runtime: agentrun.RuntimeCodex, result: success(`{"verdict":"pass","summary":"done"}`, "session-2")},
		},
	}
	usecase, store, task := setupUsecase(t, definition, engine)
	run, err := usecase.ExecuteTask(context.Background(), task.ID)
	if err != nil || run.Status != domainworkflows.RunCompleted {
		t.Fatalf("run = %+v, %v", run, err)
	}
	stepRuns, err := store.Repos.Workflows.ListStepRuns(context.Background(), run.ID)
	if err != nil || len(stepRuns) != 2 || stepRuns[0].Status != domainworkflows.StepRunFailed || !strings.Contains(stepRuns[0].Error, "verdict must be") {
		t.Fatalf("step runs = %+v, %v", stepRuns, err)
	}
	if engine.calls[1].ResumeSessionID != "session-1" || !strings.Contains(engine.calls[1].Prompt, "did not end with the required verdict") {
		t.Fatalf("retry must resume the session with a reminder: %+v", engine.calls[1])
	}
}

func TestUnavailableRuntimePausesWithoutFallback(t *testing.T) {
	definition := oneStepPauseWorkflow()
	engine := &scriptedEngine{available: map[agentrun.Runtime]bool{}}
	usecase, store, task := setupUsecase(t, definition, engine)
	run, err := usecase.ExecuteTask(context.Background(), task.ID)
	if err != nil || run.Status != domainworkflows.RunPaused || run.PauseReason != PauseReasonRuntimeUnavailable {
		t.Fatalf("run = %+v, %v", run, err)
	}
	if len(engine.calls) != 0 {
		t.Fatalf("unavailable runtime was invoked: %+v", engine.calls)
	}
	storedTask, err := store.Repos.Tasks.GetTask(context.Background(), task.ID)
	if err != nil || storedTask.Status != domaintasks.StatusPaused {
		t.Fatalf("stored task = %+v, %v", storedTask, err)
	}
}

func setupUsecase(t *testing.T, definition domainworkflows.Definition, engine Engine) (*Usecase, *localstore.Store, domaintasks.Task) {
	t.Helper()
	root := filepath.Join(t.TempDir(), ".onecatch")
	store, err := localstore.OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Date(2026, 7, 10, 15, 0, 0, 0, time.UTC)
	workspace := domainworkspaces.Workspace{ID: "ws_1", Name: "Project", Path: t.TempDir(), CreatedAt: now, LastOpenedAt: now}
	if err := store.Repos.Tasks.SaveWorkspace(context.Background(), workspace); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Repos.Workflows.SaveDefinition(context.Background(), definition); err != nil {
		t.Fatal(err)
	}
	task := domaintasks.Task{ID: "task_1", WorkspaceID: workspace.ID, Title: "Task", Prompt: "Implement the requested change", WorkflowID: definition.ID, Status: domaintasks.StatusReady, CreatedAt: now, UpdatedAt: now}
	if err := store.Repos.Tasks.SaveTask(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	git := &fixedGitInspector{}
	usecase := NewUsecase(store.Repos.Tasks, store.Repos.Workflows, engine, workspacelock.New(store.Data.Paths.Locks), git)
	sequence := 0
	var stateMu sync.Mutex
	usecase.newID = func(prefix string) string {
		stateMu.Lock()
		defer stateMu.Unlock()
		sequence++
		return fmt.Sprintf("%s_%d", prefix, sequence)
	}
	usecase.now = func() time.Time {
		stateMu.Lock()
		defer stateMu.Unlock()
		now = now.Add(time.Second)
		return now
	}
	return usecase, store, task
}

type concurrentEngine struct {
	started   chan struct{}
	release   <-chan struct{}
	mu        sync.Mutex
	active    int
	maxActive int
	requests  []agentrun.Request
}

func (e *concurrentEngine) Available(agentrun.Runtime) bool { return true }
func (e *concurrentEngine) Run(ctx context.Context, request agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
	e.mu.Lock()
	e.active++
	if e.active > e.maxActive {
		e.maxActive = e.active
	}
	e.requests = append(e.requests, request)
	e.mu.Unlock()
	if e.started != nil {
		e.started <- struct{}{}
	}
	if e.release != nil {
		select {
		case <-ctx.Done():
			return agentrun.Result{}, ctx.Err()
		case <-e.release:
		}
	} else {
		select {
		case <-ctx.Done():
			return agentrun.Result{}, ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
	}
	e.mu.Lock()
	e.active--
	e.mu.Unlock()
	return success(`{"verdict":"pass","summary":"node complete"}`, "session"), nil
}

func TestExecuteDAGRunsRootsInParallelAndJoins(t *testing.T) {
	definition := domainworkflows.Definition{
		ID: "parallel_review", Name: "Parallel",
		Policy: domainworkflows.Policy{MaxConsecutiveFailures: 3, StepTimeoutSeconds: 10},
		Steps: []domainworkflows.Step{
			{ID: "security", Name: "Security", Runtime: "codex", Sandbox: "read-only", Prompt: "Review"},
			{ID: "tests", Name: "Tests", Runtime: "claude", Sandbox: "read-only", Prompt: "Review"},
			{ID: "synthesis", Name: "Synthesis", Runtime: "codex", Sandbox: "workspace-write", Prompt: "Apply findings"},
		},
		Edges: []domainworkflows.Edge{{From: "security", To: "synthesis"}, {From: "tests", To: "synthesis"}},
	}
	engine := &concurrentEngine{}
	usecase, _, task := setupUsecase(t, definition, engine)
	run, err := usecase.ExecuteTask(context.Background(), task.ID)
	if err != nil || run.Status != domainworkflows.RunCompleted {
		t.Fatalf("DAG run = %+v, %v", run, err)
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.maxActive != 2 || len(engine.requests) != 3 {
		t.Fatalf("max active = %d, requests = %d", engine.maxActive, len(engine.requests))
	}
	if !strings.Contains(engine.requests[2].Prompt, "`security` (Security)\n"+"node complete") || !strings.Contains(engine.requests[2].Prompt, "`tests` (Tests)\n"+"node complete") {
		t.Fatalf("join prompt missing dependency results: %s", engine.requests[2].Prompt)
	}
}

func TestDAGRunSnapshotLimitsConcurrencyWithoutBreakingJoin(t *testing.T) {
	definition := domainworkflows.Definition{ID: "limited_dag", Name: "Limited", Policy: domainworkflows.Policy{MaxConsecutiveFailures: 3, StepTimeoutSeconds: 10}, Steps: []domainworkflows.Step{
		{ID: "one", Name: "One", Runtime: "codex", Sandbox: "read-only", Prompt: "One"},
		{ID: "two", Name: "Two", Runtime: "claude", Sandbox: "read-only", Prompt: "Two"},
		{ID: "join", Name: "Join", Runtime: "codex", Sandbox: "workspace-write", Prompt: "Join"},
	}, Edges: []domainworkflows.Edge{{From: "one", To: "join"}, {From: "two", To: "join"}}}
	engine := &concurrentEngine{}
	usecase, _, task := setupUsecase(t, definition, engine)
	run, err := usecase.StartTaskResolved(context.Background(), task.ID, definition, RunResolution{MaxConcurrency: 1})
	if err != nil {
		t.Fatal(err)
	}
	run, err = usecase.ExecuteRun(context.Background(), run.ID)
	if err != nil || run.Status != domainworkflows.RunCompleted {
		t.Fatalf("run = %+v, %v", run, err)
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.maxActive != 1 || len(engine.requests) != 3 {
		t.Fatalf("max active = %d, requests = %d", engine.maxActive, len(engine.requests))
	}
	if !strings.Contains(engine.requests[2].Prompt, "`one` (One)\nnode complete") || !strings.Contains(engine.requests[2].Prompt, "`two` (Two)\nnode complete") {
		t.Fatalf("join lost dependency results: %s", engine.requests[2].Prompt)
	}
}

type fakeRemoteExecutor struct {
	workerID    string
	workspaceID string
	hasDeadline bool
}

func (e *fakeRemoteExecutor) RunRemote(ctx context.Context, workerID, workspaceID string, _ agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
	e.workerID, e.workspaceID = workerID, workspaceID
	_, e.hasDeadline = ctx.Deadline()
	sink(agentrun.Event{Kind: agentrun.KindMessage, Text: "remote event"})
	return success(`{"verdict":"pass","summary":"remote complete"}`, "remote-session"), nil
}

func TestExecuteDAGDispatchesConfiguredRemoteNode(t *testing.T) {
	definition := domainworkflows.Definition{ID: "remote_dag", Name: "Remote", Policy: domainworkflows.Policy{MaxConsecutiveFailures: 2, StepTimeoutSeconds: 10}, Steps: []domainworkflows.Step{{ID: "review", Name: "Remote review", Runtime: "codex", WorkerID: "mac-mini", Sandbox: "read-only", Prompt: "Review remotely"}}}
	engine := &scriptedEngine{available: map[agentrun.Runtime]bool{}}
	usecase, _, task := setupUsecase(t, definition, engine)
	remote := &fakeRemoteExecutor{}
	usecase.SetRemoteExecutor(remote)
	run, err := usecase.ExecuteTask(context.Background(), task.ID)
	if err != nil || run.Status != domainworkflows.RunCompleted {
		t.Fatalf("remote DAG = %+v, %v", run, err)
	}
	if remote.workerID != "mac-mini" || remote.workspaceID != "ws_1" || !remote.hasDeadline || len(engine.calls) != 0 {
		t.Fatalf("remote dispatch = %+v, local calls = %d", remote, len(engine.calls))
	}
}

func TestExecuteSerialDispatchesConfiguredRemoteStep(t *testing.T) {
	// A serial workflow step with a WorkerID must route to the worker, not pause
	// on local runtime availability — the engine here has no local runtimes.
	definition := domainworkflows.Definition{ID: "remote_serial", Name: "Remote Serial", Policy: domainworkflows.Policy{MaxConsecutiveFailures: 2, StepTimeoutSeconds: 10}, Steps: []domainworkflows.Step{{ID: "review", Name: "Remote review", Runtime: "codex", WorkerID: "mac-mini", Sandbox: "read-only", Prompt: "Review remotely"}}}
	engine := &scriptedEngine{available: map[agentrun.Runtime]bool{}}
	usecase, _, task := setupUsecase(t, definition, engine)
	remote := &fakeRemoteExecutor{}
	usecase.SetRemoteExecutor(remote)
	run, err := usecase.ExecuteTask(context.Background(), task.ID)
	if err != nil || run.Status != domainworkflows.RunCompleted {
		t.Fatalf("remote serial = %+v, %v", run, err)
	}
	if remote.workerID != "mac-mini" || remote.workspaceID != "ws_1" || !remote.hasDeadline || len(engine.calls) != 0 {
		t.Fatalf("remote dispatch = %+v, local calls = %d", remote, len(engine.calls))
	}
}

func TestRemoteFSWorkspaceRoutesLocalAgentToTarget(t *testing.T) {
	definition := domainworkflows.Definition{ID: "remote_fs", Name: "Remote FS", Policy: domainworkflows.Policy{MaxConsecutiveFailures: 2, StepTimeoutSeconds: 10}, Steps: []domainworkflows.Step{{ID: "edit", Name: "Edit", Runtime: "codex", Sandbox: "workspace-write", Prompt: "Edit remotely"}}}
	engine := &scriptedEngine{available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true}, scripts: []engineScript{{runtime: agentrun.RuntimeCodex, result: success(`{"verdict":"pass","summary":"done"}`, "session")}}}
	usecase, store, task := setupUsecase(t, definition, engine)
	workspace, err := store.Repos.Tasks.GetWorkspace(context.Background(), task.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	workspace.Path = "/srv/project"
	workspace.RemoteFS = &domainworkspaces.RemoteFS{Host: "devbox", Root: "/srv/project", Username: "deploy", CredentialID: "sshcred_0123456789abcdef0123456789abcdef", SSHOptions: []string{"ProxyJump=bastion"}}
	if err := store.Repos.Tasks.SaveWorkspace(context.Background(), workspace); err != nil {
		t.Fatal(err)
	}
	run, err := usecase.ExecuteTask(context.Background(), task.ID)
	if err != nil || run.Status != domainworkflows.RunCompleted {
		t.Fatalf("run = %+v, %v", run, err)
	}
	if len(engine.calls) != 1 {
		t.Fatalf("engine calls = %d", len(engine.calls))
	}
	want := &seam.Target{Host: "devbox", Root: "/srv/project", Username: "deploy", CredentialID: "sshcred_0123456789abcdef0123456789abcdef", SSHOptions: []string{"ProxyJump=bastion"}}
	if !reflect.DeepEqual(engine.calls[0].Remote, want) {
		t.Fatalf("remote target = %+v, want %+v", engine.calls[0].Remote, want)
	}
}

func TestReadOnlySessionRestrictsWorkflowSteps(t *testing.T) {
	ctx := t.Context()
	def := domainworkflows.Definition{
		ID: "permission_check", Name: "Permission check",
		Steps: []domainworkflows.Step{
			{ID: "inspect", Name: "Inspect", Runtime: "codex", Sandbox: "full"},
			{ID: "write", Name: "Write", Kind: domainworkflows.StepCommand, Command: "echo changed > marker"},
		},
		Edges: []domainworkflows.Edge{{From: "inspect", To: "write"}},
	}
	engine := &scriptedEngine{
		available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true},
		scripts:   []engineScript{{result: success("inspected", "session")}},
	}
	uc, store, task := setupUsecase(t, def, engine)
	task.Sandbox = "read-only"
	if err := store.Repos.Tasks.SaveTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Repos.Tasks.GetWorkspace(ctx, task.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	run, err := uc.ExecuteTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(engine.calls) != 1 || engine.calls[0].Sandbox != agentrun.SandboxReadOnly {
		t.Errorf("agent did not respect session access")
	}
	if _, err := os.Stat(filepath.Join(ws.Path, "marker")); !os.IsNotExist(err) {
		t.Errorf("command ran in read-only session: %v", err)
	}
	if run.Status != domainworkflows.RunPaused || run.PauseReason != "task_read_only" {
		t.Fatalf("status %s, reason %q", run.Status, run.PauseReason)
	}
}

func TestCommandStepFailureSendsOutputBackToImplementer(t *testing.T) {
	definition := domainworkflows.Definition{
		ID: "build_check", Name: "Build check",
		Policy: domainworkflows.Policy{MaxConsecutiveFailures: 3, StepTimeoutSeconds: 10},
		Steps: []domainworkflows.Step{
			{ID: "implement", Name: "Implement", Runtime: "codex", Sandbox: "workspace-write"},
			{ID: "check", Name: "Check", Kind: domainworkflows.StepCommand, Command: `test -f fixed || { echo "spec failed: missing fixed"; exit 3; }`},
		},
		Edges: []domainworkflows.Edge{
			{From: "implement", To: "check"},
			{From: "check", To: "implement", Kind: domainworkflows.EdgeRework},
		},
	}
	engine := &scriptedEngine{
		available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true},
		scripts: []engineScript{
			{runtime: agentrun.RuntimeCodex, result: success("first try", "impl-1")},
			{runtime: agentrun.RuntimeCodex, result: success("fixed it", "impl-2")},
		},
	}
	usecase, store, task := setupUsecase(t, definition, engine)
	workspace, err := store.Repos.Tasks.GetWorkspace(context.Background(), task.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	engine.onCall = func(index int) {
		if index == 1 {
			_ = os.WriteFile(filepath.Join(workspace.Path, "fixed"), nil, 0o644)
		}
	}
	run, err := usecase.ExecuteTask(context.Background(), task.ID)
	if err != nil || run.Status != domainworkflows.RunCompleted {
		t.Fatalf("run = %+v, %v", run, err)
	}
	if len(engine.calls) != 2 {
		t.Fatalf("engine calls = %d", len(engine.calls))
	}
	retry := engine.calls[1]
	if retry.ResumeSessionID != "impl-1" || !strings.Contains(retry.Prompt, "spec failed: missing fixed") || !strings.Contains(retry.Prompt, "exit code 3") {
		t.Fatalf("command feedback did not reach the implementer's session:\n%s", retry.Prompt)
	}
	if !strings.Contains(run.Nodes["check"].Summary, "passed") {
		t.Fatalf("check summary = %q", run.Nodes["check"].Summary)
	}
	steps, err := store.Repos.Workflows.ListStepRuns(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range steps {
		if step.StepID != "check" || step.Attempt != 1 {
			continue
		}
		events, err := store.Repos.Workflows.ListRuntimeEvents(t.Context(), run.ID, step.ID, 0, 20)
		if err != nil {
			t.Fatal(err)
		}
		var callID string
		for _, item := range events {
			var event agentrun.Event
			if err := json.Unmarshal(item.Payload, &event); err != nil {
				t.Fatal(err)
			}
			if event.Kind == agentrun.KindToolUse {
				callID = event.StreamID
			}
			if event.Kind == agentrun.KindToolResult && event.Failed && callID != "" && event.StreamID == callID && event.CommandFailure != nil && event.CommandFailure.ExitCode == 3 {
				return
			}
		}
	}
	t.Fatal("failed command missing paired exit code")
}

func TestResumeFromStepRerunsItAndDownstreamOnly(t *testing.T) {
	definition := reviewLoop()
	definition.Steps = append([]domainworkflows.Step{{ID: "design", Name: "Design", Runtime: "claude", Sandbox: "read-only"}}, definition.Steps...)
	definition.Edges = append(definition.Edges, domainworkflows.Edge{From: "design", To: "implement"})
	engine := &scriptedEngine{
		available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true, agentrun.RuntimeClaude: true},
		scripts: []engineScript{
			{runtime: agentrun.RuntimeClaude, result: success("design done", "design-1")},
			{runtime: agentrun.RuntimeCodex, result: success("built", "impl-1")},
			{runtime: agentrun.RuntimeClaude, result: success(`{"verdict":"pass","summary":"ok"}`, "review-1")},
			{runtime: agentrun.RuntimeCodex, result: success("renamed", "impl-2")},
			{runtime: agentrun.RuntimeClaude, result: success(`{"verdict":"pass","summary":"ok again"}`, "review-2")},
		},
	}
	usecase, _, task := setupUsecase(t, definition, engine)
	completed, err := usecase.ExecuteTask(context.Background(), task.ID)
	if err != nil || completed.Status != domainworkflows.RunCompleted {
		t.Fatalf("run = %+v, %v", completed, err)
	}
	resumed, err := usecase.ResumeRunWithProfile(context.Background(), completed.ID, "把函数名改成 snake_case", ResumeProfile{FromStepID: "implement"})
	if err != nil || resumed.Status != domainworkflows.RunCompleted {
		t.Fatalf("resumed = %+v, %v", resumed, err)
	}
	if len(engine.calls) != 5 {
		t.Fatalf("design must not rerun; calls = %d", len(engine.calls))
	}
	if engine.calls[3].ResumeSessionID != "impl-1" || !strings.Contains(engine.calls[3].Prompt, "把函数名改成 snake_case") {
		t.Fatalf("resume-from request = %+v", engine.calls[3])
	}
	if engine.calls[4].ResumeSessionID != "review-1" || strings.Contains(engine.calls[4].Prompt, "snake_case") {
		t.Fatalf("downstream review must rerun in its session without the targeted message: %+v", engine.calls[4])
	}
}

func TestInstructionAddressedToStepWaitsForThatStep(t *testing.T) {
	definition := reviewLoop()
	engine := &scriptedEngine{
		available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true, agentrun.RuntimeClaude: true},
		scripts: []engineScript{
			{runtime: agentrun.RuntimeCodex, result: success("built", "impl-1")},
			{runtime: agentrun.RuntimeClaude, result: success(`{"verdict":"pass","summary":"ok"}`, "review-1")},
		},
	}
	usecase, store, task := setupUsecase(t, definition, engine)
	run, err := usecase.StartTask(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Repos.Workflows.EnqueueInstruction(context.Background(), run.ID, domainworkflows.Instruction{ID: "for_review", StepID: "review", Content: "重点看并发安全", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := usecase.ExecuteRun(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(engine.calls[0].Prompt, "重点看并发安全") || !strings.Contains(engine.calls[1].Prompt, "重点看并发安全") {
		t.Fatalf("addressed instruction went to the wrong step:\n%s\n---\n%s", engine.calls[0].Prompt, engine.calls[1].Prompt)
	}
}

func TestMessageToPassedStepReopensItBeforeFinishing(t *testing.T) {
	definition := reviewLoop()
	engine := &scriptedEngine{
		available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true, agentrun.RuntimeClaude: true},
		scripts: []engineScript{
			{runtime: agentrun.RuntimeCodex, result: success("built", "impl-1")},
			{runtime: agentrun.RuntimeClaude, result: success(`{"verdict":"pass","summary":"ok"}`, "review-1")},
			{runtime: agentrun.RuntimeCodex, result: success("renamed", "impl-2")},
			{runtime: agentrun.RuntimeClaude, result: success(`{"verdict":"pass","summary":"ok again"}`, "review-2")},
		},
	}
	usecase, store, task := setupUsecase(t, definition, engine)
	run, err := usecase.StartTask(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	// While review runs, a person addresses the step that already passed.
	engine.onCall = func(index int) {
		if index == 1 {
			if _, err := store.Repos.Workflows.EnqueueInstruction(context.Background(), run.ID, domainworkflows.Instruction{ID: "late", StepID: "implement", Content: "函数名改成 snake_case", CreatedAt: time.Now()}); err != nil {
				t.Error(err)
			}
		}
	}
	completed, err := usecase.ExecuteRun(context.Background(), run.ID)
	if err != nil || completed.Status != domainworkflows.RunCompleted {
		t.Fatalf("run = %+v, %v", completed, err)
	}
	if len(engine.calls) != 4 {
		t.Fatalf("the message must reopen implement and the review after it; calls = %d", len(engine.calls))
	}
	if engine.calls[2].ResumeSessionID != "impl-1" || !strings.Contains(engine.calls[2].Prompt, "snake_case") {
		t.Fatalf("implement did not receive the message in its session: %+v", engine.calls[2])
	}
}

func reviewLoop() domainworkflows.Definition {
	return domainworkflows.Definition{
		ID: "review_loop", Name: "Review Loop",
		Policy: domainworkflows.Policy{MaxConsecutiveFailures: 3, StepTimeoutSeconds: 10},
		Steps: []domainworkflows.Step{
			{ID: "implement", Name: "Implement", Runtime: "codex", Sandbox: "full", Prompt: "Implement and test."},
			{ID: "review", Name: "Review", Runtime: "claude", Sandbox: "read-only", Prompt: "Review current changes."},
		},
		Edges: []domainworkflows.Edge{
			{From: "implement", To: "review"},
			{From: "review", To: "implement", Kind: domainworkflows.EdgeRework},
		},
	}
}

func oneStepPauseWorkflow() domainworkflows.Definition {
	return domainworkflows.Definition{
		ID: "single_loop", Name: "Single",
		Policy: domainworkflows.Policy{MaxConsecutiveFailures: 3, StepTimeoutSeconds: 10},
		Steps: []domainworkflows.Step{{
			ID: "implement", Name: "Implement", Runtime: "codex", Prompt: "Work on the task.",
		}},
	}
}

func success(message, sessionID string) agentrun.Result {
	return agentrun.Result{Succeeded: true, FinalMessage: message, SessionID: sessionID}
}

func TestDAGSixRootsRespectFourConcurrentSteps(t *testing.T) {
	definition := domainworkflows.Definition{ID: "six_roots", Name: "Six roots", Policy: domainworkflows.Policy{MaxConsecutiveFailures: 3, StepTimeoutSeconds: 10}}
	for i := 0; i < 6; i++ {
		id := fmt.Sprintf("root_%d", i)
		definition.Steps = append(definition.Steps, domainworkflows.Step{ID: id, Name: id, Runtime: "codex", Sandbox: "read-only", Prompt: "Review"})
	}
	release := make(chan struct{})
	engine := &concurrentEngine{started: make(chan struct{}, 6), release: release}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	usecase, _, task := setupUsecase(t, definition, engine)
	run, err := usecase.StartTaskResolved(context.Background(), task.ID, definition, RunResolution{MaxConcurrency: 4})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		run, err = usecase.ExecuteRun(ctx, run.ID)
		close(done)
	}()
	for i := 0; i < 4; i++ {
		select {
		case <-engine.started:
		case <-ctx.Done():
			t.Fatal("four steps did not start")
		}
	}
	select {
	case <-engine.started:
		t.Fatal("started a fifth step while four were blocked")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	<-done
	if err != nil || run.Status != domainworkflows.RunCompleted {
		t.Fatalf("run: %+v, %v", run, err)
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.maxActive != 4 || len(engine.requests) != 6 {
		t.Fatalf("peak=%d, requests=%d", engine.maxActive, len(engine.requests))
	}
}

func TestFollowUpWaitsForNextDispatchWhenQueuedBeforeFirstStep(t *testing.T) {
	definition := oneStepPauseWorkflow()
	engine := &scriptedEngine{available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true}, scripts: []engineScript{
		{runtime: agentrun.RuntimeCodex, result: success(`{"verdict":"pass","summary":"initial done"}`, "session-1")},
		{runtime: agentrun.RuntimeCodex, result: success(`{"verdict":"pass","summary":"follow-up done"}`, "session-1")},
	}}
	usecase, store, task := setupUsecase(t, definition, engine)
	ctx := context.Background()
	run, err := usecase.StartTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Repos.Workflows.EnqueueInstruction(ctx, run.ID, domainworkflows.Instruction{ID: "early_follow_up", Content: "wait until the next turn", FollowUp: true}); err != nil {
		t.Fatal(err)
	}
	completed, err := usecase.ExecuteRun(ctx, run.ID)
	if err != nil || completed.Status != domainworkflows.RunCompleted {
		t.Fatalf("initial execution: %+v %v", completed, err)
	}
	if len(engine.calls) != 1 || strings.Contains(engine.calls[0].Prompt, "wait until the next turn") {
		t.Fatalf("initial turn consumed follow-up: %+v", engine.calls)
	}
	items, _ := store.Repos.Workflows.ListInstructions(ctx, run.ID)
	if len(items) != 1 || items[0].Status != domainworkflows.InstructionPending {
		t.Fatalf("initial turn drained queue: %+v", items)
	}
	if _, err := usecase.ResumeRun(ctx, run.ID, ""); err != nil {
		t.Fatal(err)
	}
	if len(engine.calls) != 2 || !strings.Contains(engine.calls[1].Prompt, "wait until the next turn") {
		t.Fatalf("follow-up did not reach next dispatch: %+v", engine.calls)
	}
}

func TestResumeProfileSeparatesExecutionEnvironments(t *testing.T) {
	for name, settings := range map[string]domainworkflows.ResolvedRuntimeSettings{
		"provider":    {Provider: "other"},
		"environment": {EnvironmentAllowlist: []string{"OTHER_VAR"}},
	} {
		t.Run(name, func(t *testing.T) {
			engine := &scriptedEngine{available: map[agentrun.Runtime]bool{agentrun.RuntimeCodex: true}, scripts: []engineScript{
				{result: success("first", "original")},
				{result: success("second", "new")},
			}}
			uc, _, task := setupUsecase(t, oneStepPauseWorkflow(), engine)
			run, err := uc.ExecuteTask(t.Context(), task.ID)
			if err != nil {
				t.Fatal(err)
			}
			_, err = uc.ResumeRunWithProfile(t.Context(), run.ID, "continue", ResumeProfile{Harness: "codex", RuntimeSettings: settings})
			if err != nil || len(engine.calls) != 2 || engine.calls[1].ResumeSessionID != "" {
				t.Fatalf("unexpected reuse across %s change: %v, calls=%+v", name, err, engine.calls)
			}
		})
	}
}

func TestDshChangingOnlyEffortResumesSession(t *testing.T) {
	definition := oneStepPauseWorkflow()
	definition.Steps[0].Runtime = "dsh"
	definition.Steps[0].ReasoningEffort = "off"
	engine := &scriptedEngine{available: map[agentrun.Runtime]bool{agentrun.RuntimeDsh: true}, scripts: []engineScript{
		{runtime: agentrun.RuntimeDsh, result: success(`{"verdict":"pass","summary":"first"}`, "dsh-session")},
		{runtime: agentrun.RuntimeDsh, result: success(`{"verdict":"pass","summary":"second"}`, "dsh-session")},
	}}
	uc, _, task := setupUsecase(t, definition, engine)
	run, err := uc.ExecuteTask(t.Context(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = uc.ResumeRunWithProfile(t.Context(), run.ID, "continue", ResumeProfile{StepID: "implement", Harness: "dsh", RuntimeSettings: domainworkflows.ResolvedRuntimeSettings{ReasoningEffort: "high"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(engine.calls) != 2 || engine.calls[1].ResumeSessionID != "dsh-session" || engine.calls[1].ReasoningEffort != "high" {
		t.Fatalf("requests: %+v", engine.calls)
	}
}

func TestDshDirectFollowUpsKeepSessionAndSendOnlyNewText(t *testing.T) {
	def := domainworkflows.Definition{
		ID: "single_agent", Name: "Single Agent",
		Policy: domainworkflows.Policy{MaxConsecutiveFailures: 3, StepTimeoutSeconds: 10},
		Steps:  []domainworkflows.Step{{ID: "execute", Name: "Execute", Runtime: "dsh"}},
	}
	engine := &scriptedEngine{available: map[agentrun.Runtime]bool{agentrun.RuntimeDsh: true}}
	for range 4 {
		engine.scripts = append(engine.scripts, engineScript{runtime: agentrun.RuntimeDsh, result: success("OK", "same")})
	}
	uc, _, task := setupUsecase(t, def, engine)
	run, err := uc.ExecuteTask(t.Context(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, model := range []string{`["magpie","flash"]`, `["magpie","pro"]`, ""} {
		text := []string{"当前的代码改动有什么呢", "帮我检查", "继续帮我提交"}[i]
		profile := ResumeProfile{Harness: "dsh", StepID: "execute", Model: model, RuntimeSettings: domainworkflows.ResolvedRuntimeSettings{ReasoningEffort: "high"}}
		if _, err := uc.ResumeRunWithProfile(t.Context(), run.ID, text, profile); err != nil {
			t.Fatal(err)
		}
		call := engine.calls[i+1]
		if call.ResumeSessionID != "same" || call.Prompt != text || call.Model != model {
			t.Fatalf("follow-up %d: session=%q prompt=%q model=%q", i, call.ResumeSessionID, call.Prompt, call.Model)
		}
	}
}

func TestDshSeparateQueuedAndFailedTurns(t *testing.T) {
	def := domainworkflows.Definition{
		ID: "single_agent", Name: "Single Agent",
		Policy: domainworkflows.Policy{MaxConsecutiveFailures: 3, StepTimeoutSeconds: 10},
		Steps:  []domainworkflows.Step{{ID: "execute", Name: "Execute", Runtime: "dsh"}},
	}
	engine := &scriptedEngine{available: map[agentrun.Runtime]bool{agentrun.RuntimeDsh: true}}
	for _, result := range []agentrun.Result{success("OK", "s"), success("OK", "s"), {SessionID: "s", FinalMessage: "missing credentials"}, success("OK", "s")} {
		engine.scripts = append(engine.scripts, engineScript{runtime: agentrun.RuntimeDsh, result: result})
	}
	uc, store, task := setupUsecase(t, def, engine)
	run, err := uc.StartTask(t.Context(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{"检查代码", "查看改动"} {
		_, err := store.Repos.Workflows.EnqueueInstruction(t.Context(), run.ID, domainworkflows.Instruction{ID: fmt.Sprint(i), Content: text, CreatedAt: time.Unix(int64(i+1), 0)})
		if err != nil {
			t.Fatal(err)
		}
	}
	paused, err := uc.ExecuteRun(t.Context(), run.ID)
	if err != nil || paused.Status != domainworkflows.RunPaused || len(engine.calls) != 3 {
		t.Fatalf("pause: %v %v calls=%d", paused.Status, err, len(engine.calls))
	}
	completed, err := uc.ResumeRun(t.Context(), run.ID, "继续")
	if err != nil || completed.Status != domainworkflows.RunCompleted || len(engine.calls) != 4 {
		t.Fatalf("resume: %v %v calls=%d", completed.Status, err, len(engine.calls))
	}
	for i, want := range []string{task.Prompt, "检查代码", "查看改动", "继续"} {
		if call := engine.calls[i]; call.Prompt != want || i > 0 && call.ResumeSessionID != "s" {
			t.Fatalf("turn %d: %q session=%s", i, call.Prompt, call.ResumeSessionID)
		}
	}
}

func TestDshFollowUpAfterFailedLaunchDoesNotReplayTask(t *testing.T) {
	def := domainworkflows.Definition{
		ID: "single_agent", Name: "Single Agent",
		Policy: domainworkflows.Policy{MaxConsecutiveFailures: 3, StepTimeoutSeconds: 10},
		Steps:  []domainworkflows.Step{{ID: "execute", Name: "Execute", Runtime: "dsh"}},
	}
	engine := &scriptedEngine{available: map[agentrun.Runtime]bool{agentrun.RuntimeDsh: true}, scripts: []engineScript{
		{runtime: agentrun.RuntimeDsh, err: errors.New("failed before session/new")},
		{runtime: agentrun.RuntimeDsh, result: success("OK", "s")},
	}}
	uc, _, task := setupUsecase(t, def, engine)
	run, err := uc.ExecuteTask(t.Context(), task.ID)
	if err != nil || run.Status != domainworkflows.RunPaused || len(engine.calls) != 1 {
		t.Fatalf("pause: %v %v calls=%d", run.Status, err, len(engine.calls))
	}
	_, err = uc.ResumeRun(t.Context(), run.ID, "只看改动")
	if err != nil || len(engine.calls) != 2 || engine.calls[1].Prompt != "只看改动" {
		t.Fatalf("follow-up: %v calls=%+v", err, engine.calls)
	}
}

func TestCodexTurnAttachments(t *testing.T) {
	step := domainworkflows.Step{ID: "execute", Runtime: "codex"}
	def := domainworkflows.Definition{ID: "single_agent", Steps: []domainworkflows.Step{step}}
	first := filepath.Join(t.TempDir(), "one.png")
	second := filepath.Join(t.TempDir(), "two.JPG")
	task := domaintasks.Task{Prompt: "review", Attachments: []domaintasks.Attachment{{StoredPath: first, Name: "one.png"}, {StoredPath: "spec.txt", Name: "spec.txt"}}}
	run := domainworkflows.Run{}
	prompt, images := composeStepInput(task, def, step, run, nil)
	if !reflect.DeepEqual(images, []string{first}) || strings.Contains(prompt, first) || !strings.Contains(prompt, "spec.txt") {
		t.Fatalf("first %q %v", prompt, images)
	}
	run.Sessions = map[string]string{"execute": "session"}
	run.Nodes = map[string]domainworkflows.NodeState{"execute": {Inbox: []domainworkflows.Message{{From: domainworkflows.MessageFromHuman, Text: "again", Attachments: []string{second, "notes.txt"}}}}}
	prompt, images = composeStepInput(task, def, step, run, nil)
	if !reflect.DeepEqual(images, []string{second}) || prompt != "again\nAttachments:\n- notes.txt" {
		t.Fatalf("resume %q %v", prompt, images)
	}
	step.Runtime = "trae"
	prompt, images = composeStepInput(task, def, step, run, nil)
	if len(images) != 0 || prompt != "again\nAttachments:\n- "+second+"\n- notes.txt" {
		t.Fatalf("fallback %q %v", prompt, images)
	}
}

func TestDshImageQueueMatchesOneTurn(t *testing.T) {
	step := domainworkflows.Step{ID: "execute", Runtime: "dsh"}
	def := domainworkflows.Definition{ID: "single_agent", Steps: []domainworkflows.Step{step}}
	dir := t.TempDir()
	initial, one, two := filepath.Join(dir, "initial.png"), filepath.Join(dir, "one.png"), filepath.Join(dir, "two.png")
	task := domaintasks.Task{Prompt: "start", Attachments: []domaintasks.Attachment{{StoredPath: initial}}}
	node := domainworkflows.NodeState{Attempt: 1, Inbox: []domainworkflows.Message{
		{From: domainworkflows.MessageFromHuman, Text: "first", Attachments: []string{one}},
		{From: domainworkflows.MessageFromHuman, Text: "second", Attachments: []string{two}},
	}}
	for _, want := range []struct{ text, path string }{{"start", initial}, {"first", one}, {"second", two}} {
		run := domainworkflows.Run{Nodes: map[string]domainworkflows.NodeState{"execute": node}}
		prompt, images := composeStepInput(task, def, step, run, nil)
		if prompt != want.text || !reflect.DeepEqual(images, []string{want.path}) {
			t.Fatalf("%q %v, want %+v", prompt, images, want)
		}
		_, node.Inbox = dshTurn(node)
		node.Attempt++
	}
}

func TestAgyInterruptedBeforePromptKeepsInbox(t *testing.T) {
	def := domainworkflows.Definition{
		ID: "single_agent", Name: "Single Agent",
		Policy: domainworkflows.Policy{MaxConsecutiveFailures: 2, StepTimeoutSeconds: 10},
		Steps:  []domainworkflows.Step{{ID: "execute", Name: "Execute", Runtime: "agy"}},
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	engine := &scriptedEngine{
		available: map[agentrun.Runtime]bool{agentrun.RuntimeAgy: true},
		onCall: func(i int) {
			if i == 1 {
				cancel()
			}
		},
		scripts: []engineScript{
			{result: success("OK", "same")},
			{events: []agentrun.Event{{Kind: agentrun.KindStarted, Text: "same"}}, err: context.Canceled},
			{result: success("OK", "same")},
		},
	}
	uc, _, task := setupUsecase(t, def, engine)
	run, err := uc.ExecuteTask(t.Context(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	paused, err := uc.ResumeRun(ctx, run.ID, "pending")
	if err != nil && !errors.Is(err, context.Canceled) || paused.PauseReason != PauseReasonInterrupted {
		t.Fatalf("interruption: %s %v", paused.PauseReason, err)
	}
	if _, err := uc.ResumeRun(t.Context(), run.ID, "correction"); err != nil {
		t.Fatal(err)
	}
	if len(engine.calls) != 3 || engine.calls[2].ResumeSessionID != "same" || engine.calls[2].Prompt != "pending\n\n---\n\ncorrection" {
		t.Fatalf("lost unsent instruction: %+v", engine.calls)
	}
}

func TestRecoverRunRestoresStartedSessionIdempotently(t *testing.T) {
	def := domainworkflows.Definition{
		ID:     "single_agent",
		Name:   "Single Agent",
		Policy: domainworkflows.Policy{MaxConsecutiveFailures: 2, StepTimeoutSeconds: 10},
		Steps:  []domainworkflows.Step{{ID: "execute", Name: "Execute", Runtime: "agy"}},
	}
	engine := &scriptedEngine{
		available: map[agentrun.Runtime]bool{agentrun.RuntimeAgy: true},
		scripts: []engineScript{
			{
				runtime: agentrun.RuntimeAgy,
				events:  []agentrun.Event{{Kind: agentrun.KindStarted, Text: "agy-session-1"}},
				err:     errors.New("transient failure after start"),
			},
			{
				runtime: agentrun.RuntimeAgy,
				result:  success("OK", "agy-session-1"),
			},
		},
	}
	uc, store, task := setupUsecase(t, def, engine)
	run, err := uc.StartTask(t.Context(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	// First execution fails on attempt 1 (even without Result.SessionID),
	// then retries attempt 2 using the session captured from KindStarted.
	completed, err := uc.ExecuteRun(t.Context(), run.ID)
	if err != nil || completed.Status != domainworkflows.RunCompleted {
		t.Fatalf("ExecuteRun = %+v, %v", completed, err)
	}
	if len(engine.calls) != 2 || engine.calls[0].ResumeSessionID != "" || engine.calls[1].ResumeSessionID != "agy-session-1" {
		t.Fatalf("expected retry to reuse started session, calls = %+v", engine.calls)
	}

	// Simulate an abrupt desktop crash after KindStarted saved StepRun.SessionIDAfter
	// but before Run.Sessions was persisted: RecoverRun must restore Run.Sessions.
	run2, err := uc.StartTask(t.Context(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	node := run2.Nodes["execute"]
	node.Status = domainworkflows.NodeRunning
	run2.Nodes["execute"] = node
	run2.Status = domainworkflows.RunRunning
	if _, err := store.Repos.Workflows.UpdateRun(t.Context(), run2, run2.Revision); err != nil {
		t.Fatal(err)
	}
	if err := store.Repos.Workflows.SaveStepRun(t.Context(), domainworkflows.StepRun{
		ID:             "step-crashed",
		RunID:          run2.ID,
		StepID:         "execute",
		Attempt:        1,
		Runtime:        "agy",
		Status:         domainworkflows.StepRunRunning,
		SessionIDAfter: "agy-crashed-session",
		StartedAt:      time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	recovered, err := uc.RecoverRun(t.Context(), run2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Sessions["execute"] != "agy-crashed-session" {
		t.Fatalf("RecoverRun sessions = %+v, want execute=agy-crashed-session", recovered.Sessions)
	}
}

func TestArchivedTeamWorkflowCannotStartOrResume(t *testing.T) {
	ctx := t.Context()
	def := reviewLoop()
	def.ID = "team_goal"
	engine := &scriptedEngine{}
	uc, store, task := setupUsecase(t, def, engine)
	if _, err := uc.StartTask(ctx, task.ID); !errors.Is(err, errArchivedTeam) {
		t.Fatalf("start: %v", err)
	}
	run, err := domainworkflows.NewRun(def, "old", uc.now())
	if err != nil {
		t.Fatal(err)
	}
	run.TaskID = task.ID
	run, err = domainworkflows.Start(def, run, uc.now())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Repos.Workflows.SaveRun(ctx, run, def); err != nil {
		t.Fatal(err)
	}
	before, err := store.Repos.Workflows.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uc.ExecuteRun(ctx, run.ID); !errors.Is(err, errArchivedTeam) {
		t.Fatalf("execute: %v", err)
	}
	if _, err := uc.RecoverRun(ctx, run.ID); err != nil {
		t.Fatalf("recover: %v", err)
	}
	if _, err := uc.ResumeRun(ctx, run.ID, "continue"); !errors.Is(err, errArchivedTeam) {
		t.Fatalf("resume: %v", err)
	}
	after, err := store.Repos.Workflows.GetRun(ctx, run.ID)
	if err != nil || !reflect.DeepEqual(before, after) || len(engine.calls) != 0 {
		t.Fatalf("archive changed: %v, calls %d", err, len(engine.calls))
	}
}
