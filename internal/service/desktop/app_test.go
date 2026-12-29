package desktop

import (
	"context"
	"encoding/base64"
	"encoding/json"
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
	"github.com/openmodu/onecatch/internal/platform/sshcredentials"
	"github.com/openmodu/onecatch/internal/repo/git"
	localstore "github.com/openmodu/onecatch/internal/repo/localstore"
	"github.com/openmodu/onecatch/internal/repo/workspacelock"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	workflowuc "github.com/openmodu/onecatch/internal/usecase/workflows"
)

func runtimeEvent(t *testing.T, seq int64, event agentrun.Event) domainworkflows.RuntimeEvent {
	t.Helper()
	payload, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	return domainworkflows.RuntimeEvent{Seq: seq, At: event.At, Payload: payload}
}

func TestValidateResumeHarnessLocksDirectAgentConversation(t *testing.T) {
	definition := domainworkflows.Definition{Steps: []domainworkflows.Step{{Runtime: "codex"}}}
	task := domaintasks.Task{WorkflowID: directAgentWorkflowID, Harness: "codex"}
	if err := validateResumeHarness(task, definition, "codex"); err != nil {
		t.Fatalf("same Agent was rejected: %v", err)
	}
	if err := validateResumeHarness(task, definition, "claude"); errorCode(err) != "runtime_locked" {
		t.Fatalf("changed Agent error = %v", err)
	}
	task.WorkflowID = "review_loop"
	if err := validateResumeHarness(task, definition, "claude"); err != nil {
		t.Fatalf("workflow runtime override was rejected: %v", err)
	}
}

func TestFoldRuntimeEventViewsCollapsesDurableStream(t *testing.T) {
	at := time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC)
	base := agentrun.Event{Kind: agentrun.KindMessage, StreamID: "message-1", At: at}
	start := base
	start.Phase = agentrun.StreamStart
	first := base
	first.Phase, first.Revision, first.Text = agentrun.StreamDelta, 1, "hel"
	second := base
	second.Phase, second.Revision, second.Text = agentrun.StreamDelta, 2, "lo"
	end := base
	end.Phase, end.Revision, end.Text = agentrun.StreamEnd, 3, "hello!"
	atomic := agentrun.Event{Kind: agentrun.KindUsage, At: at}

	views, _ := foldRuntimeEventViews("step-1", []domainworkflows.RuntimeEvent{
		runtimeEvent(t, 1, start), runtimeEvent(t, 2, first), runtimeEvent(t, 3, second), runtimeEvent(t, 4, end), runtimeEvent(t, 5, atomic),
	}, false)
	if len(views) != 2 {
		t.Fatalf("views = %+v", views)
	}
	if views[0].Seq != 1 || views[0].Text != "hello!" || views[0].Revision != 3 || views[0].Streaming {
		t.Fatalf("stream view = %+v", views[0])
	}
	if views[1].Kind != string(agentrun.KindUsage) || views[1].Seq != 5 {
		t.Fatalf("atomic view = %+v", views[1])
	}
}

func TestFoldRuntimeEventViewsKeepsContextCompactionDetails(t *testing.T) {
	at := time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC)
	details := `{"beforeTokens":180000,"afterTokens":32000,"contextWindow":200000}`
	views, _ := foldRuntimeEventViews("step-1", []domainworkflows.RuntimeEvent{
		runtimeEvent(t, 1, agentrun.Event{Kind: agentrun.KindContextCompaction, Text: details, At: at}),
	}, false)
	if len(views) != 1 || views[0].Kind != string(agentrun.KindContextCompaction) || views[0].Text != details {
		t.Fatalf("views = %+v", views)
	}
}

func TestEnrichStepRunUsageRecoversHistoricalProviderDetails(t *testing.T) {
	tests := []struct {
		name string
		step domainworkflows.StepRun
		raw  string
		want agentrun.Usage
		kind agentrun.EventKind
	}{
		{
			name: "Codex cached and reasoning subsets",
			step: domainworkflows.StepRun{InputTokens: 1200, OutputTokens: 42},
			raw:  `{"type":"turn.completed","usage":{"input_tokens":1200,"cached_input_tokens":900,"output_tokens":42,"reasoning_output_tokens":12}}`,
			want: agentrun.Usage{InputTokens: 1200, CachedInputTokens: 900, OutputTokens: 42, ReasoningOutputTokens: 12},
			kind: agentrun.KindUsage,
		},
		{
			name: "Claude input total includes cache creation and reads",
			step: domainworkflows.StepRun{InputTokens: 7, OutputTokens: 9},
			raw:  `{"type":"result","usage":{"input_tokens":7,"cache_creation_input_tokens":13,"cache_read_input_tokens":80,"output_tokens":9}}`,
			want: agentrun.Usage{InputTokens: 100, CachedInputTokens: 80, CacheCreationInputTokens: 13, OutputTokens: 9},
			kind: agentrun.KindResult,
		},
		{
			name: "Grok ACP prompt response",
			step: domainworkflows.StepRun{},
			raw:  `{"jsonrpc":"2.0","id":3,"result":{"stopReason":"end_turn","_meta":{"usage":{"inputTokens":17965,"outputTokens":51,"cachedReadTokens":5888,"cacheCreationTokens":128,"reasoningTokens":38}}}}`,
			want: agentrun.Usage{InputTokens: 17965, CachedInputTokens: 5888, CacheCreationInputTokens: 128, OutputTokens: 51, ReasoningOutputTokens: 38},
			kind: agentrun.KindResult,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			at := time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC)
			items := []domainworkflows.RuntimeEvent{runtimeEvent(t, 1, agentrun.Event{Kind: test.kind, Raw: test.raw, At: at})}
			_, usage := foldRuntimeEventViews("step-1", items, true)
			applyUsageBackfill(&test.step, usage)
			if test.step.InputTokens != test.want.InputTokens || test.step.CachedInputTokens != test.want.CachedInputTokens || test.step.CacheCreationInputTokens != test.want.CacheCreationInputTokens || test.step.OutputTokens != test.want.OutputTokens || test.step.ReasoningOutputTokens != test.want.ReasoningOutputTokens {
				t.Fatalf("step = %+v, want usage %+v", test.step, test.want)
			}
		})
	}
}

func TestFoldRuntimeEventViewsReadsStructuredLiveUsage(t *testing.T) {
	at := time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC)
	want := agentrun.Usage{InputTokens: 120, CachedInputTokens: 90, OutputTokens: 12, ReasoningOutputTokens: 4}
	_, got := foldRuntimeEventViews("step-1", []domainworkflows.RuntimeEvent{
		runtimeEvent(t, 1, agentrun.Event{Kind: agentrun.KindUsage, Usage: &want, At: at}),
	}, true)
	if got != want {
		t.Fatalf("usage = %+v, want %+v", got, want)
	}
}

type completingEngine struct{}

func (completingEngine) Available(agentrun.Runtime) bool { return true }
func (completingEngine) Run(context.Context, agentrun.Request, agentrun.Sink) (agentrun.Result, error) {
	return agentrun.Result{Succeeded: true, SessionID: "session_1", FinalMessage: `{"signal":"completed","content":"done"}`}, nil
}

type fifoEngine struct {
	started chan agentrun.Request
	release chan struct{}
}

func (e *fifoEngine) Available(agentrun.Runtime) bool { return true }
func (e *fifoEngine) Run(ctx context.Context, request agentrun.Request, _ agentrun.Sink) (agentrun.Result, error) {
	e.started <- request
	select {
	case <-ctx.Done():
		return agentrun.Result{}, ctx.Err()
	case <-e.release:
		return agentrun.Result{Succeeded: true, SessionID: "session_fifo", FinalMessage: `{"signal":"completed","content":"done"}`}, nil
	}
}

func newLocalTestApp(t *testing.T, engine workflowuc.Engine) (*Service, *localstore.Store) {
	t.Helper()
	root := t.TempDir()
	store, err := localstore.OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	runtimes, err := NewRuntimeRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	git := gitrepo.New("")
	orchestrator := workflowuc.NewUsecase(store.Repos.Tasks, store.Repos.Workflows, engine, workspacelock.New(store.Data.Paths.Locks), git)
	app := NewService(store, orchestrator, runtimes, git)
	t.Cleanup(func() { _ = app.Close() })
	if err := app.EnsureBuiltinDefinitions(context.Background()); err != nil {
		t.Fatal(err)
	}
	return app, store
}

type recordingCredentialStore struct {
	values  map[string]string
	deleted []string
}

func (s *recordingCredentialStore) Set(id, password string) error {
	if s.values == nil {
		s.values = map[string]string{}
	}
	s.values[id] = password
	return nil
}

func (s *recordingCredentialStore) Delete(id string) error {
	delete(s.values, id)
	s.deleted = append(s.deleted, id)
	return nil
}

func TestDirectAgentWorkflowIsProtectedAndSelfHealing(t *testing.T) {
	app, store := newLocalTestApp(t, completingEngine{})
	ctx := context.Background()
	updated := builtinDefinitions()[0]
	updated.Name = "My Single Agent"
	if _, err := app.UpdateDefinition(ctx, directAgentWorkflowID, updated); errorCode(err) != "workflow_builtin_readonly" {
		t.Fatalf("UpdateDefinition() error = %v", err)
	}
	if err := app.DeleteDefinition(ctx, directAgentWorkflowID); errorCode(err) != "workflow_builtin_readonly" {
		t.Fatalf("DeleteDefinition() error = %v", err)
	}

	// Simulate an older build that allowed the backing record to be deleted
	// after the builtins marker had already been written.
	if err := store.Repos.Workflows.DeleteDefinition(ctx, directAgentWorkflowID); err != nil {
		t.Fatal(err)
	}
	if err := app.EnsureBuiltinDefinitions(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Repos.Workflows.GetDefinition(ctx, directAgentWorkflowID); err != nil {
		t.Fatalf("EnsureBuiltinDefinitions() did not repair direct Agent definition: %v", err)
	}
	if err := store.Repos.Workflows.DeleteDefinition(ctx, directAgentWorkflowID); err != nil {
		t.Fatal(err)
	}
	definition, err := app.GetDefinition(ctx, directAgentWorkflowID)
	if err != nil {
		t.Fatalf("GetDefinition() did not self-heal direct Agent definition: %v", err)
	}
	if definition.ID != directAgentWorkflowID || len(definition.Steps) != 1 {
		t.Fatalf("repaired direct Agent definition = %+v", definition)
	}
}

func TestSearchTasksReturnsMatchesAcrossVisibleWorkspaces(t *testing.T) {
	app, _ := newLocalTestApp(t, completingEngine{})
	ctx := context.Background()
	alpha, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir(), Name: "Alpha Project"})
	if err != nil {
		t.Fatal(err)
	}
	beta, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir(), Name: "Beta Project"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: alpha.ID, WorkflowID: "single_agent", Title: "first task", Prompt: "search the workspace name"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.StartRun(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	second, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: beta.ID, WorkflowID: "single_agent", Title: "second task", Prompt: "find me globally"})
	if err != nil {
		t.Fatal(err)
	}

	all, err := app.SearchTasks(ctx, SearchTasksInput{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if all.Total != 2 || len(all.Items) != 1 {
		t.Fatalf("limited search = %+v", all)
	}
	byTitle, err := app.SearchTasks(ctx, SearchTasksInput{Keyword: "SECOND", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(byTitle.Items) != 1 || byTitle.Items[0].Task.ID != second.ID || byTitle.Items[0].Workspace.ID != beta.ID {
		t.Fatalf("title search = %+v", byTitle)
	}
	byWorkspace, err := app.SearchTasks(ctx, SearchTasksInput{Keyword: "alpha project", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(byWorkspace.Items) != 1 || byWorkspace.Items[0].Task.ID != first.ID || byWorkspace.Items[0].LatestRun == nil {
		t.Fatalf("workspace search = %+v", byWorkspace)
	}
}

func TestUpdateWorkspaceKeepsIdentityAndHistory(t *testing.T) {
	app, _ := newLocalTestApp(t, completingEngine{})
	ctx := context.Background()
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir(), Name: "Before"})
	if err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: directAgentWorkflowID, Prompt: "keep this task"})
	if err != nil {
		t.Fatal(err)
	}

	nextPath := t.TempDir()
	canonicalPath, err := filepath.EvalSymlinks(nextPath)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := app.UpdateWorkspace(ctx, UpdateWorkspaceInput{ID: workspace.ID, Path: nextPath, Name: "After"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != workspace.ID || updated.Name != "After" || updated.Path != canonicalPath {
		t.Fatalf("updated workspace = %+v", updated)
	}
	tasks, err := app.ListTasks(ctx, workspace.ID)
	if err != nil || len(tasks) != 1 || tasks[0].ID != task.ID {
		t.Fatalf("workspace history after update = %+v, %v", tasks, err)
	}
}

func TestDesktopApplicationServiceCreatesAndExecutesRun(t *testing.T) {
	root := t.TempDir()
	store, err := localstore.OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	runtimes, err := NewRuntimeRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	git := gitrepo.New("")
	orchestrator := workflowuc.NewUsecase(store.Repos.Tasks, store.Repos.Workflows, completingEngine{}, workspacelock.New(store.Data.Paths.Locks), git)
	app := NewService(store, orchestrator, runtimes, git)
	defer app.Close()
	ctx := context.Background()

	if err := app.EnsureBuiltinDefinitions(ctx); err != nil {
		t.Fatal(err)
	}
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: "single_agent", Title: "local run", Prompt: "finish it"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if run.ID == "" || run.Status != "running" {
		t.Fatalf("prepared run = %+v", run)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		detail, detailErr := app.GetRunDetail(ctx, run.ID)
		if detailErr != nil {
			t.Fatal(detailErr)
		}
		if !detail.Active {
			if detail.Run.Status != "completed" || len(detail.StepRuns) != 1 || len(detail.Events) == 0 {
				t.Fatalf("completed detail = %+v", detail)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("background run did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}

	interruptedTask, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: "single_agent", Title: "interrupted run", Prompt: "recover me"})
	if err != nil {
		t.Fatal(err)
	}
	interruptedRun, err := orchestrator.StartTask(ctx, interruptedTask.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.RecoverInterruptedRuns(ctx); err != nil {
		t.Fatal(err)
	}
	recovered, err := store.Repos.Workflows.GetRun(ctx, interruptedRun.ID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Status != "paused" || recovered.PauseReason != workflowuc.PauseReasonInterrupted {
		t.Fatalf("recovered run = %+v", recovered)
	}
}

func TestValidateDefinitionReturnsAllIssues(t *testing.T) {
	app := &Service{}
	for _, definition := range builtinDefinitions() {
		if issues := app.ValidateDefinition(definition); len(issues) != 0 {
			t.Fatalf("builtin %s issues = %+v", definition.ID, issues)
		}
	}
	invalid := builtinDefinitions()[0]
	invalid.Edges = []domainworkflows.Edge{{From: "execute", To: "missing"}}
	var issues []domainworkflows.ValidationIssue
	issues = app.ValidateDefinition(invalid)
	if len(issues) == 0 {
		t.Fatal("invalid workflow returned no issues")
	}
}

func TestNormalizeCommitMessageProducesOneConventionalSubject(t *testing.T) {
	tests := map[string]string{
		"```\nFix the workbench.\n```":       "chore: fix the workbench",
		"Add queue support.\nThis is a body": "chore: add queue support",
		"feat(tasks): add queue":             "feat(tasks): add queue",
		"":                                   "chore: update workspace",
	}
	for input, want := range tests {
		if got := normalizeCommitMessage(input); got != want {
			t.Errorf("normalizeCommitMessage(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestWorkspacePreferencesAndRunListStayWorkspaceScoped(t *testing.T) {
	root := t.TempDir()
	store, err := localstore.OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	runtimes, err := NewRuntimeRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	git := gitrepo.New("")
	orchestrator := workflowuc.NewUsecase(store.Repos.Tasks, store.Repos.Workflows, completingEngine{}, workspacelock.New(store.Data.Paths.Locks), git)
	app := NewService(store, orchestrator, runtimes, git)
	defer app.Close()
	ctx := context.Background()
	if err := app.EnsureBuiltinDefinitions(ctx); err != nil {
		t.Fatal(err)
	}
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	other, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := app.SetWorkspacePinned(ctx, workspace.ID, true)
	if err != nil || !pinned.Pinned {
		t.Fatalf("SetWorkspacePinned() = %+v, %v", pinned, err)
	}
	beforeOpen := pinned.LastOpenedAt
	time.Sleep(time.Millisecond)
	opened, err := app.OpenWorkspace(ctx, workspace.ID)
	if err != nil || !opened.LastOpenedAt.After(beforeOpen) {
		t.Fatalf("OpenWorkspace() = %+v, %v", opened, err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: "single_agent", Title: "Searchable task", Prompt: "finish"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := orchestrator.StartTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: other.ID, WorkflowID: "single_agent", Title: "Other task", Prompt: "ignore"}); err != nil {
		t.Fatal(err)
	}
	page, err := app.ListRuns(ctx, ListRunsInput{WorkspaceID: workspace.ID, Keyword: "searchable", Limit: 50})
	if err != nil || len(page.Items) != 1 || page.Items[0].Run.ID != run.ID || page.Items[0].Task.ID != task.ID || page.Total != 1 {
		t.Fatalf("ListRuns() = %+v, %v", page, err)
	}
	if _, err := app.ListRuns(ctx, ListRunsInput{WorkspaceID: workspace.ID, Status: "unknown"}); err == nil {
		t.Fatal("ListRuns() accepted an invalid status")
	}
	if err := app.RemoveWorkspace(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	workspaces, err := app.ListWorkspaces(ctx)
	if err != nil || len(workspaces) != 1 || workspaces[0].ID != workspace.ID {
		t.Fatalf("ListWorkspaces() after remove = %+v, %v", workspaces, err)
	}
	if _, err := app.GetWorkspace(ctx, other.ID); err != nil {
		t.Fatalf("hidden workspace no longer available to history: %v", err)
	}
}

func TestWorkspaceQueueActivatesTasksInFIFOOrder(t *testing.T) {
	ctx := context.Background()
	engine := &fifoEngine{started: make(chan agentrun.Request, 2), release: make(chan struct{}, 2)}
	app, _ := newLocalTestApp(t, engine)
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	create := func(title string) domaintasks.Task {
		task, createErr := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: "single_agent", Title: title, Prompt: "complete " + title})
		if createErr != nil {
			t.Fatal(createErr)
		}
		return task
	}
	first := create("first")
	second := create("second")
	if _, err := app.EnqueueTask(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case request := <-engine.started:
		if !strings.Contains(request.Prompt, "complete first") {
			t.Fatalf("first request prompt = %q", request.Prompt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first queued task did not start")
	}
	if _, err := app.EnqueueTask(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	snapshot, err := app.QueueSnapshot(ctx, workspace.ID)
	if err != nil || len(snapshot) != 2 || snapshot[0].ID != first.ID || snapshot[1].ID != second.ID || snapshot[0].Queue.State != domaintasks.QueueActive || snapshot[1].Queue.State != domaintasks.QueueWaiting {
		t.Fatalf("QueueSnapshot() = %+v, %v", snapshot, err)
	}
	engine.release <- struct{}{}
	select {
	case request := <-engine.started:
		if !strings.Contains(request.Prompt, "complete second") {
			t.Fatalf("second request prompt = %q", request.Prompt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second queued task did not start after first completed")
	}
	storedFirst, err := app.store.Repos.Tasks.GetTask(ctx, first.ID)
	if err != nil || storedFirst.Status != domaintasks.StatusCompleted || storedFirst.Queue.State != domaintasks.QueueSuperseded {
		t.Fatalf("first task after release = %+v, %v", storedFirst, err)
	}
	engine.release <- struct{}{}
	deadline := time.Now().Add(2 * time.Second)
	for {
		snapshot, err = app.QueueSnapshot(ctx, workspace.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("queue did not drain: %+v", snapshot)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestTaskAttachmentsRenameAndSoftDelete(t *testing.T) {
	ctx := context.Background()
	app, _ := newLocalTestApp(t, completingEngine{})
	workspacePath := t.TempDir()
	worktreeGit(t, workspacePath, "init")
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: workspacePath})
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "产品参考 图.png")
	wantContent := []byte("reference image bytes")
	if err := os.WriteFile(source, wantContent, 0o600); err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: "single_agent", Title: "with attachment", Prompt: "inspect it", AttachmentPaths: []string{source}})
	if err != nil {
		t.Fatal(err)
	}
	if len(task.Attachments) != 1 || task.Attachments[0].StoredPath == source || !strings.Contains(task.Attachments[0].StoredPath, filepath.Join(".onecatch", "attachments", task.ID)) {
		t.Fatalf("attachments = %+v", task.Attachments)
	}
	gotContent, err := os.ReadFile(task.Attachments[0].StoredPath)
	if err != nil || string(gotContent) != string(wantContent) {
		t.Fatalf("stored attachment = %q, %v", gotContent, err)
	}
	exclude, err := os.ReadFile(filepath.Join(workspacePath, ".git", "info", "exclude"))
	if err != nil || !strings.Contains(string(exclude), ".onecatch/") {
		t.Fatalf("git exclude = %q, %v", exclude, err)
	}
	renamed, err := app.RenameTask(ctx, task.ID, "renamed task")
	if err != nil || renamed.Title != "renamed task" {
		t.Fatalf("RenameTask() = %+v, %v", renamed, err)
	}
	if err := app.DeleteTask(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	items, err := app.ListTasks(ctx, workspace.ID)
	if err != nil || len(items) != 0 {
		t.Fatalf("ListTasks() after delete = %+v, %v", items, err)
	}
	if _, err := os.Stat(filepath.Dir(task.Attachments[0].StoredPath)); !os.IsNotExist(err) {
		t.Fatalf("attachment directory still exists: %v", err)
	}
}

func TestPastedImageStagingAndPreviewStayInsideManagedDirectories(t *testing.T) {
	ctx := context.Background()
	app, _ := newLocalTestApp(t, completingEngine{})
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	pngData, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	staged, err := app.StagePastedImage(ctx, PastedImageInput{Name: "clipboard", MIMEType: "image/png", DataBase64: base64.StdEncoding.EncodeToString(pngData)})
	if err != nil {
		t.Fatal(err)
	}
	if !isStagedAttachment(staged) || filepath.Ext(staged) != ".png" {
		t.Fatalf("staged path = %q", staged)
	}
	preview, mimeType, err := app.ReadAttachmentPreview(ctx, staged)
	if err != nil || mimeType != "image/png" || !reflect.DeepEqual(preview, pngData) {
		t.Fatalf("staged preview = %q, %q, %v", preview, mimeType, err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: directAgentWorkflowID, Title: "pasted image", Prompt: "inspect it", AttachmentPaths: []string{staged}})
	if err != nil {
		t.Fatal(err)
	}
	if _, mimeType, err = app.ReadAttachmentPreview(ctx, task.Attachments[0].StoredPath); err != nil || mimeType != "image/png" {
		t.Fatalf("persisted preview MIME = %q, %v", mimeType, err)
	}
	outside := filepath.Join(t.TempDir(), "outside.png")
	if err := os.WriteFile(outside, pngData, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := app.ReadAttachmentPreview(ctx, outside); errorCode(err) != "attachment_invalid" {
		t.Fatalf("outside preview error = %v", err)
	}
	if err := app.DiscardStagedAttachment(staged); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Fatalf("staged file still exists: %v", err)
	}
}

func TestAddRemoteFSWorkspacePersistsCanonicalSSHTarget(t *testing.T) {
	ctx := context.Background()
	app, _ := newLocalTestApp(t, completingEngine{})
	app.remoteFSProbe = func(_ context.Context, remote domainworkspaces.RemoteFS) (string, error) {
		if remote.Host != "devbox:2222" || remote.Root != "/srv/project" || !reflect.DeepEqual(remote.SSHOptions, []string{"ProxyJump=bastion"}) {
			t.Fatalf("probe target = %+v", remote)
		}
		return "/data/project", nil
	}
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{
		Name:     "Remote project",
		RemoteFS: &domainworkspaces.RemoteFS{Host: " devbox:2222 ", Root: "/srv/project", SSHOptions: []string{" ProxyJump=bastion "}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if workspace.Path != "/data/project" || workspace.RemoteFS == nil || workspace.RemoteFS.Root != "/data/project" || workspace.RemoteFS.Host != "devbox:2222" {
		t.Fatalf("workspace = %+v", workspace)
	}
	stored, err := app.GetWorkspace(ctx, workspace.ID)
	if err != nil || !reflect.DeepEqual(stored.RemoteFS, workspace.RemoteFS) {
		t.Fatalf("stored workspace = %+v, %v", stored, err)
	}
}

func TestAddRemoteFSWorkspaceStoresPasswordOutsideWorkspace(t *testing.T) {
	ctx := context.Background()
	app, _ := newLocalTestApp(t, completingEngine{})
	credentials := &recordingCredentialStore{}
	app.remoteCredentials = credentials
	app.remoteFSProbe = func(_ context.Context, remote domainworkspaces.RemoteFS) (string, error) {
		if remote.Username != "ityike" || !sshcredentials.ValidID(remote.CredentialID) {
			t.Fatalf("probe target = %+v", remote)
		}
		if credentials.values[remote.CredentialID] != "correct horse battery staple" {
			t.Fatal("probe ran before the password was available in the credential store")
		}
		return "/home/ityike/Work/code", nil
	}
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{
		Name: "Password remote", Password: "correct horse battery staple",
		RemoteFS: &domainworkspaces.RemoteFS{Host: "192.168.5.98", Root: "/home/ityike/Work/code", Username: "ityike"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if workspace.RemoteFS == nil || workspace.RemoteFS.Username != "ityike" || !sshcredentials.ValidID(workspace.RemoteFS.CredentialID) {
		t.Fatalf("workspace = %+v", workspace)
	}
	encoded, err := json.Marshal(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "correct horse battery staple") {
		t.Fatalf("workspace persisted the SSH password: %s", encoded)
	}
}

func TestAddRemoteFSWorkspaceDeletesStagedPasswordWhenProbeFails(t *testing.T) {
	app, _ := newLocalTestApp(t, completingEngine{})
	credentials := &recordingCredentialStore{}
	app.remoteCredentials = credentials
	app.remoteFSProbe = func(_ context.Context, _ domainworkspaces.RemoteFS) (string, error) {
		return "", fmt.Errorf("authentication rejected")
	}
	_, err := app.AddWorkspace(context.Background(), AddWorkspaceInput{
		Password: "temporary secret",
		RemoteFS: &domainworkspaces.RemoteFS{Host: "devbox", Root: "/srv/project", Username: "deploy"},
	})
	if errorCode(err) != "remote_fs_unavailable" {
		t.Fatalf("error = %v", err)
	}
	if len(credentials.values) != 0 || len(credentials.deleted) != 1 {
		t.Fatalf("staged credentials = %v, deleted = %v", credentials.values, credentials.deleted)
	}
}

func TestGetWorkspaceStatusProbesRemoteFSRoot(t *testing.T) {
	ctx := context.Background()
	app, store := newLocalTestApp(t, completingEngine{})
	workspace := domainworkspaces.Workspace{
		ID: "remote-health", Name: "Remote health", Path: "/srv/project",
		RemoteFS: &domainworkspaces.RemoteFS{Host: "devbox", Root: "/srv/project", Username: "deploy"},
	}
	if err := store.Repos.Tasks.SaveWorkspace(ctx, workspace); err != nil {
		t.Fatal(err)
	}
	probeCalls := 0
	app.remoteFSProbe = func(probeCtx context.Context, remote domainworkspaces.RemoteFS) (string, error) {
		probeCalls++
		if _, ok := probeCtx.Deadline(); !ok {
			t.Fatal("remote health probe has no deadline")
		}
		if remote.Host != "devbox" || remote.Root != "/srv/project" || remote.Username != "deploy" {
			t.Fatalf("probe target = %+v", remote)
		}
		return "", fmt.Errorf("device is offline")
	}
	if _, err := app.GetWorkspaceStatus(ctx, workspace.ID); errorCode(err) != "remote_fs_unavailable" {
		t.Fatalf("unhealthy status error = %v", err)
	}
	app.remoteFSProbe = func(context.Context, domainworkspaces.RemoteFS) (string, error) {
		probeCalls++
		return "/srv/project", nil
	}
	status, err := app.GetWorkspaceStatus(ctx, workspace.ID)
	if err != nil || status.Workspace.ID != workspace.ID || probeCalls != 2 {
		t.Fatalf("healthy status = %+v, calls = %d, error = %v", status, probeCalls, err)
	}
}

func TestHarnessSwitchesBlockNewTasksAndRemoteWorkspaces(t *testing.T) {
	ctx := context.Background()
	app, store := newLocalTestApp(t, completingEngine{})
	settings, err := app.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pi := settings.Runtimes["pi"]
	pi.Enabled = false
	settings.Runtimes["pi"] = pi
	for _, id := range []string{"codex", "claude", "modu"} {
		runtime := settings.Runtimes[id]
		runtime.RemoteFSEnabled = false
		settings.Runtimes[id] = runtime
	}
	if _, err := app.UpdateRuntimeSettings(ctx, settings.Runtimes, settings.Revision); err != nil {
		t.Fatal(err)
	}
	local, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: local.ID, WorkflowID: directAgentWorkflowID, Harness: "pi", Prompt: "work"}); errorCode(err) != "runtime_disabled" {
		t.Fatalf("disabled runtime error = %v", err)
	}
	probeCalls := 0
	app.remoteFSProbe = func(context.Context, domainworkspaces.RemoteFS) (string, error) {
		probeCalls++
		return "/srv/project", nil
	}
	if _, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: "/srv/project", RemoteFS: &domainworkspaces.RemoteFS{Host: "devbox", Root: "/srv/project"}}); errorCode(err) != "remote_fs_no_harness" {
		t.Fatalf("remote workspace error = %v", err)
	}
	if probeCalls != 0 {
		t.Fatalf("remote workspace was probed despite having no eligible harness")
	}

	remote := domainworkspaces.Workspace{ID: "remote-disabled-runtime", Name: "Remote", Path: "/srv/project", RemoteFS: &domainworkspaces.RemoteFS{Host: "devbox", Root: "/srv/project"}}
	if err := store.Repos.Tasks.SaveWorkspace(ctx, remote); err != nil {
		t.Fatal(err)
	}
	settings, err = app.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pi = settings.Runtimes["pi"]
	pi.Enabled = true
	settings.Runtimes["pi"] = pi
	if _, err := app.UpdateRuntimeSettings(ctx, settings.Runtimes, settings.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: remote.ID, WorkflowID: directAgentWorkflowID, Harness: "pi", Prompt: "work"}); errorCode(err) != "runtime_remote_fs_disabled" {
		t.Fatalf("unsupported remote runtime error = %v", err)
	}
}

func TestRemoteWorkspaceStoresPastedImagesLocallyWithoutMutatingRemotePath(t *testing.T) {
	ctx := context.Background()
	app, store := newLocalTestApp(t, completingEngine{})
	coincidentalLocalPath := t.TempDir()
	workspace := domainworkspaces.Workspace{
		ID: "remote-project", Name: "Remote", Path: coincidentalLocalPath,
		RemoteFS: &domainworkspaces.RemoteFS{Host: "devbox", Root: coincidentalLocalPath},
	}
	if err := store.Repos.Tasks.SaveWorkspace(ctx, workspace); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "reference.txt")
	if err := os.WriteFile(source, []byte("reference"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: "single_agent", Title: "remote", Prompt: "work", AttachmentPaths: []string{source}}); errorCode(err) != "remote_fs_attachments_unsupported" {
		t.Fatalf("remote attachment error = %v", err)
	}
	pngData, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	staged, err := app.StagePastedImage(ctx, PastedImageInput{Name: "remote.png", MIMEType: "image/png", DataBase64: base64.StdEncoding.EncodeToString(pngData)})
	if err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: "single_agent", Title: "remote", Prompt: "work", AttachmentPaths: []string{staged}})
	if err != nil {
		t.Fatal(err)
	}
	if len(task.Attachments) != 1 || !pathWithin(task.Attachments[0].StoredPath, app.localAttachmentRoot()) || strings.Contains(task.Attachments[0].StoredPath, coincidentalLocalPath) {
		t.Fatalf("remote attachments = %+v", task.Attachments)
	}
	if preview, mimeType, previewErr := app.ReadAttachmentPreview(ctx, task.Attachments[0].StoredPath); previewErr != nil || mimeType != "image/png" || !reflect.DeepEqual(preview, pngData) {
		t.Fatalf("remote attachment preview = %q, %q, %v", preview, mimeType, previewErr)
	}
	if err := app.DiscardStagedAttachment(staged); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(coincidentalLocalPath, ".onecatch", "attachments", task.ID, "keep.txt")
	if err := os.MkdirAll(filepath.Dir(marker), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := app.DeleteTask(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("remote path was mutated locally: %v", err)
	}
	if _, err := os.Stat(task.Attachments[0].StoredPath); !os.IsNotExist(err) {
		t.Fatalf("local attachment still exists after task deletion: %v", err)
	}
}

func TestInterruptAndInsertResumesWithPriorityInstruction(t *testing.T) {
	ctx := context.Background()
	engine := &fifoEngine{started: make(chan agentrun.Request, 2), release: make(chan struct{}, 1)}
	app, _ := newLocalTestApp(t, engine)
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: "single_agent", Title: "insert", Prompt: "start work"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-engine.started:
	case <-time.After(2 * time.Second):
		t.Fatal("initial run did not start")
	}
	ordinary, err := app.EnqueueInstruction(ctx, run.ID, InstructionInput{Content: "ordinary follow-up"})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.RemoveInstruction(ctx, run.ID, ordinary.ID); err != nil {
		t.Fatal(err)
	}
	inserted, err := app.InterruptAndInsert(ctx, run.ID, InstructionInput{Content: "urgent correction"})
	if err != nil || !inserted.Priority {
		t.Fatalf("InterruptAndInsert() = %+v, %v", inserted, err)
	}
	select {
	case request := <-engine.started:
		if !strings.Contains(request.Prompt, "urgent correction") || strings.Contains(request.Prompt, "ordinary follow-up") {
			t.Fatalf("resumed request prompt = %q", request.Prompt)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("interrupted run did not resume")
	}
	engine.release <- struct{}{}
	deadline := time.Now().Add(2 * time.Second)
	for {
		detail, detailErr := app.GetRunDetail(ctx, run.ID)
		if detailErr != nil {
			t.Fatal(detailErr)
		}
		if !detail.Active && detail.Run.Status == "completed" {
			if len(detail.Instructions) != 1 || detail.Instructions[0].ID != inserted.ID || detail.Instructions[0].Status != "applied" {
				t.Fatalf("instructions after completion = %+v", detail.Instructions)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("resumed run did not complete: %+v", detail.Run)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestQueueFollowUpStartsNextTurnAfterActiveTurnCompletes(t *testing.T) {
	ctx := context.Background()
	engine := &fifoEngine{started: make(chan agentrun.Request, 2), release: make(chan struct{}, 2)}
	app, _ := newLocalTestApp(t, engine)
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: directAgentWorkflowID, Title: "follow up", Prompt: "start work"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-engine.started:
	case <-time.After(2 * time.Second):
		t.Fatal("initial run did not start")
	}
	queued, err := app.QueueFollowUp(ctx, run.ID, InstructionInput{Content: "check the finished change"})
	if err != nil || !queued.FollowUp || queued.Priority {
		t.Fatalf("QueueFollowUp() = %+v, %v", queued, err)
	}
	engine.release <- struct{}{}
	select {
	case request := <-engine.started:
		if request.ResumeSessionID != "session_fifo" || !strings.Contains(request.Prompt, "check the finished change") {
			t.Fatalf("follow-up request = %+v", request)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("queued follow-up did not start")
	}
	engine.release <- struct{}{}
	deadline := time.Now().Add(2 * time.Second)
	for {
		detail, detailErr := app.GetRunDetail(ctx, run.ID)
		if detailErr != nil {
			t.Fatal(detailErr)
		}
		if !detail.Active && detail.Run.Status == domainworkflows.RunCompleted {
			if len(detail.Instructions) != 1 || detail.Instructions[0].ID != queued.ID || detail.Instructions[0].Status != domainworkflows.InstructionApplied {
				t.Fatalf("instructions after follow-up = %+v", detail.Instructions)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("follow-up run did not complete: %+v", detail.Run)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSteerInstructionPromotesQueuedFollowUpAndInterrupts(t *testing.T) {
	ctx := context.Background()
	engine := &fifoEngine{started: make(chan agentrun.Request, 2), release: make(chan struct{}, 1)}
	app, _ := newLocalTestApp(t, engine)
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: directAgentWorkflowID, Title: "steer follow-up", Prompt: "start work"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-engine.started:
	case <-time.After(2 * time.Second):
		t.Fatal("initial run did not start")
	}
	queued, err := app.QueueFollowUp(ctx, run.ID, InstructionInput{Content: "change direction now"})
	if err != nil {
		t.Fatal(err)
	}
	steered, err := app.SteerInstruction(ctx, run.ID, queued.ID)
	if err != nil || steered.ID != queued.ID || !steered.Priority || steered.FollowUp {
		t.Fatalf("SteerInstruction() = %+v, %v", steered, err)
	}
	select {
	case request := <-engine.started:
		if !strings.Contains(request.Prompt, "change direction now") {
			t.Fatalf("steered request prompt = %q", request.Prompt)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("steered run did not resume")
	}
	engine.release <- struct{}{}
}

func TestInterruptAndInsertPreservesMessageWhenTurnJustCompleted(t *testing.T) {
	ctx := context.Background()
	app, _ := newLocalTestApp(t, completingEngine{})
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: directAgentWorkflowID, Title: "late steer", Prompt: "start work"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for app.isActive(run.ID) {
		if time.Now().After(deadline) {
			t.Fatal("initial run did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	inserted, err := app.InterruptAndInsert(ctx, run.ID, InstructionInput{Content: "keep this late correction"})
	if err != nil || !inserted.Priority {
		t.Fatalf("InterruptAndInsert() = %+v, %v", inserted, err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		detail, detailErr := app.GetRunDetail(ctx, run.ID)
		if detailErr != nil {
			t.Fatal(detailErr)
		}
		if !detail.Active && detail.Run.Status == domainworkflows.RunCompleted && len(detail.StepRuns) == 2 {
			if len(detail.Instructions) != 1 || detail.Instructions[0].ID != inserted.ID || detail.Instructions[0].Status != domainworkflows.InstructionApplied {
				t.Fatalf("instructions after late steer = %+v", detail.Instructions)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("late steer did not complete: run=%+v steps=%d", detail.Run, len(detail.StepRuns))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A transcript grows without bound and every entry becomes a mounted component
// in the frontend, so opening a run must not hand over the whole history. The
// window has to keep the newest end — that is where the user is looking — and
// say how much it left behind, or the omission is indistinguishable from a run
// that never had those turns.
func TestGetRunDetailWindowsTheTranscriptToItsNewestEnd(t *testing.T) {
	at := time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC)
	items := make([]domainworkflows.RuntimeEvent, 0, runtimeTranscriptWindow+40)
	for index := range runtimeTranscriptWindow + 40 {
		items = append(items, runtimeEvent(t, int64(index+1), agentrun.Event{
			Kind: agentrun.KindMessage,
			Text: fmt.Sprintf("entry-%d", index+1),
			At:   at.Add(time.Duration(index) * time.Second),
		}))
	}
	views, _ := foldRuntimeEventViews("step-1", items, false)
	if len(views) != len(items) {
		t.Fatalf("folded %d views from %d atomic events", len(views), len(items))
	}

	windowed, cutoff := windowRuntimeEvents(views, runtimeTranscriptWindow)
	if len(windowed) != runtimeTranscriptWindow {
		t.Fatalf("window = %d entries, want %d", len(windowed), runtimeTranscriptWindow)
	}
	if last := windowed[len(windowed)-1]; last.Text != fmt.Sprintf("entry-%d", len(items)) {
		t.Fatalf("window ends at %q, want the newest entry", last.Text)
	}
	if first := windowed[0]; first.Text != fmt.Sprintf("entry-%d", len(items)-runtimeTranscriptWindow+1) {
		t.Fatalf("window starts at %q, want the oldest entry still inside it", first.Text)
	}
	wantCutoff := at.Add(39 * time.Second).Format(time.RFC3339Nano)
	if cutoff != wantCutoff {
		t.Fatalf("cutoff = %q, want %q", cutoff, wantCutoff)
	}
}

func TestWindowRuntimeEventsAlignsToStepBoundaryAndReportsCutoff(t *testing.T) {
	at := time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)
	var views []RuntimeEventView
	appendStep := func(stepID string, count int, start time.Time) {
		for i := range count {
			views = append(views, RuntimeEventView{
				StepRunID: stepID,
				Seq:       int64(i + 1),
				Kind:      string(agentrun.KindMessage),
				Text:      fmt.Sprintf("%s-%d", stepID, i+1),
				At:        start.Add(time.Duration(i) * time.Second).Format(time.RFC3339Nano),
			})
		}
	}
	// Mirrors a multi-turn session where len-window lands on the trailing event
	// of step-2: aligning forward keeps step-3 intact (399 <= 400) and reports
	// the end of step-2 so earlier prompts stay hidden until full load.
	appendStep("step-1", 100, at)
	appendStep("step-2", 50, at.Add(10*time.Minute))
	appendStep("step-3", 399, at.Add(20*time.Minute))

	windowed, cutoff := windowRuntimeEvents(views, runtimeTranscriptWindow)
	if len(windowed) != 399 {
		t.Fatalf("windowed = %d entries, want 399 whole step-3 entries", len(windowed))
	}
	if windowed[0].StepRunID != "step-3" || windowed[0].Seq != 1 {
		t.Fatalf("first kept entry = %+v, want step-3 seq 1", windowed[0])
	}
	wantCutoff := at.Add(10*time.Minute + 49*time.Second).Format(time.RFC3339Nano)
	if cutoff != wantCutoff {
		t.Fatalf("cutoff = %q, want %q", cutoff, wantCutoff)
	}

	// Short transcripts are returned untouched with no cutoff.
	short, shortCutoff := windowRuntimeEvents(views[:10], runtimeTranscriptWindow)
	if len(short) != 10 || shortCutoff != "" {
		t.Fatalf("short window = (%d, %q), want (10, \"\")", len(short), shortCutoff)
	}
}

// The usage backfill is a compatibility layer for runs written before the token
// fields existed. A step run that already recorded them must not send the fold
// pass hunting through Raw for something it already knows.
func TestNeedsUsageBackfillOnlyForStepRunsWithoutTokens(t *testing.T) {
	if !needsUsageBackfill(domainworkflows.StepRun{}) {
		t.Fatal("a step run with no recorded tokens must be backfilled")
	}
	for name, stepRun := range map[string]domainworkflows.StepRun{
		"input":     {InputTokens: 1},
		"output":    {OutputTokens: 1},
		"cached":    {CachedInputTokens: 1},
		"creation":  {CacheCreationInputTokens: 1},
		"reasoning": {ReasoningOutputTokens: 1},
	} {
		if needsUsageBackfill(stepRun) {
			t.Errorf("%s: a step run that recorded tokens must not be backfilled", name)
		}
	}
}

type verdictEngine struct {
	mu       sync.Mutex
	requests []agentrun.Request
}

func (*verdictEngine) Available(agentrun.Runtime) bool { return true }
func (e *verdictEngine) Run(_ context.Context, request agentrun.Request, _ agentrun.Sink) (agentrun.Result, error) {
	e.mu.Lock()
	e.requests = append(e.requests, request)
	e.mu.Unlock()
	return agentrun.Result{Succeeded: true, SessionID: "session_" + string(request.Runtime), FinalMessage: `{"verdict":"pass","summary":"ok"}`}, nil
}

// A follow-up typed in a workflow conversation must not carry the composer's
// runtime into the step that ran last: that replaced the step's model and
// discarded its session, losing the step's context.
func TestWorkflowFollowUpKeepsStepModelAndSession(t *testing.T) {
	engine := &verdictEngine{}
	app, _ := newLocalTestApp(t, engine)
	ctx := context.Background()
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: "implement_review", Title: "follow-up", Prompt: "build it"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitInactive := func() RunDetail {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			detail, err := app.GetRunDetail(ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !detail.Active && detail.Run.Status != domainworkflows.RunRunning {
				return detail
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("run did not settle")
		return RunDetail{}
	}
	if detail := waitInactive(); detail.Run.Status != domainworkflows.RunCompleted {
		t.Fatalf("first run = %s", detail.Run.Status)
	}
	if _, err := app.ResumeRunConfigured(ctx, run.ID, ResumeRunInput{Instruction: "再检查一遍", Harness: "claude"}); err != nil {
		t.Fatal(err)
	}
	detail := waitInactive()
	if step := detail.Workflow.Steps[1]; step.Runtime != "claude" || step.Model != "sonnet" {
		t.Fatalf("review step was rewritten by the follow-up: %+v", step)
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	last := engine.requests[len(engine.requests)-1]
	if last.Model != "sonnet" || last.ResumeSessionID != "session_claude" {
		t.Fatalf("follow-up lost the review step's model or session: model=%q session=%q", last.Model, last.ResumeSessionID)
	}
}

func TestProjectWorkflowFileRunsAndExports(t *testing.T) {
	engine := &verdictEngine{}
	app, _ := newLocalTestApp(t, engine)
	ctx := context.Background()
	if err := app.EnsureBuiltinDefinitions(ctx); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: root})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".onecatch", "workflows")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := "name: 实现并检查\nsteps:\n  implement:\n    agent: codex\n  check:\n    run: test -n \"$ONECATCH_RUN_ID\"\n    after: implement\n    rework: implement\n"
	if err := os.WriteFile(filepath.Join(dir, "build_check.yaml"), []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.yaml"), []byte("name: x\nsteps:\n  a:\n    agnet: codex\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	items, err := app.ListProjectWorkflows(ctx, workspace.ID)
	if err != nil || len(items) != 2 {
		t.Fatalf("project workflows = %+v, %v", items, err)
	}
	if items[0].ErrorLine != 4 || items[1].Definition.ID != "repo-build_check" || items[1].File != ".onecatch/workflows/build_check.yaml" {
		t.Fatalf("project workflows = %+v", items)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: "repo-build_check", Title: "file", Prompt: "build it"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var detail RunDetail
	for time.Now().Before(deadline) {
		if detail, err = app.GetRunDetail(ctx, run.ID); err != nil {
			t.Fatal(err)
		}
		if !detail.Active && detail.Run.Status != domainworkflows.RunRunning {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if detail.Run.Status != domainworkflows.RunCompleted || detail.Run.Nodes["check"].Verdict != domainworkflows.VerdictPass {
		t.Fatalf("project workflow run = %+v", detail.Run)
	}
	// Editing the file later must not change the run's snapshot.
	if err := os.WriteFile(filepath.Join(dir, "build_check.yaml"), []byte("name: changed\nsteps:\n  only:\n    agent: codex\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if snapshot, err := app.store.Repos.Workflows.GetRunDefinition(ctx, run.ID); err != nil || len(snapshot.Steps) != 2 {
		t.Fatalf("run snapshot followed the file: %+v, %v", snapshot, err)
	}
	path, err := app.ExportWorkflowToProject(ctx, workspace.ID, "design_to_pr")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(filepath.ToSlash(path), "/.onecatch/workflows/design_to_pr.yaml") {
		t.Fatalf("export path = %s", path)
	}
	items, _ = app.ListProjectWorkflows(ctx, workspace.ID)
	for _, item := range items {
		if item.Definition.ID == "repo-design_to_pr" && item.Error == "" && len(item.Definition.Steps) == 5 {
			if _, err := app.ExportWorkflowToProject(ctx, workspace.ID, "design_to_pr"); err == nil {
				t.Fatal("export overwrote an existing file")
			}
			return
		}
	}
	t.Fatalf("exported workflow did not load: %+v", items)
}

func TestFoldRuntimeEventsKeepsOneQueueSnapshotAndToolPair(t *testing.T) {
	at := time.Now()
	items := []domainworkflows.RuntimeEvent{
		runtimeEvent(t, 1, agentrun.Event{Kind: agentrun.KindQueueStatus, Text: `{"state":"waiting","position":8}`, At: at}),
		runtimeEvent(t, 2, agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "call", Text: "Read", At: at.Add(time.Second)}),
		runtimeEvent(t, 3, agentrun.Event{Kind: agentrun.KindQueueStatus, Text: `{"state":"ready"}`, At: at.Add(2 * time.Second)}),
		runtimeEvent(t, 4, agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "call", Phase: agentrun.StreamEnd, Text: "file content", At: at.Add(3 * time.Second)}),
	}
	views, _ := foldRuntimeEventViews("step", items, false)
	if len(views) != 3 || views[0].Text != `{"state":"ready"}` || views[0].Seq != 1 || views[0].At != at.Format(time.RFC3339Nano) {
		t.Fatalf("queue snapshots inflated/reordered transcript: %+v", views)
	}
	if views[0].QueueUpdatedAt != at.Add(2*time.Second).Format(time.RFC3339Nano) {
		t.Fatalf("lost queue end time: %+v", views[0])
	}
	if views[1].Kind != string(agentrun.KindToolUse) || views[2].Kind != string(agentrun.KindToolResult) || views[1].StreamID != views[2].StreamID {
		t.Fatal("tool call/result collapsed together")
	}
}

func TestRestoreTraeArgumentsUsesKnownCallIdentity(t *testing.T) {
	views := []RuntimeEventView{{Kind: string(agentrun.KindStarted), Text: "thread"}, {Kind: string(agentrun.KindToolUse), StreamID: "trae-tool-read-a", Text: "Read", Revision: 1}, {Kind: string(agentrun.KindToolUse), Text: "Read"}, {Kind: string(agentrun.KindToolUse), StreamID: "trae-tool-read-b", Text: `Read {"file_path":"/existing"}`, Revision: 1}}
	restoreTraeToolArguments(views, map[string]map[string]string{"thread": {"trae-tool-read-a": `Read {"file_path":"/repo/README.md"}`, "trae-tool-read-b": `Read {"file_path":"/wrong"}`}})
	if views[1].Text != `Read {"file_path":"/repo/README.md"}` || views[1].Revision != 2 || views[2].Text != "Read" || views[3].Text != `Read {"file_path":"/existing"}` {
		t.Fatalf("recovery guessed/overwrote parameters: %+v", views)
	}
}

func TestAgyUsageBackfill(t *testing.T) {
	items := []domainworkflows.RuntimeEvent{
		runtimeEvent(t, 1, agentrun.Event{Kind: agentrun.KindUsage, Raw: `{"params":{"update":{"sessionUpdate":"usage_update","used":79539,"size":1048576,"_meta":{"antigravity":{"turnUsage":{"inputTokens":83508,"outputTokens":6322,"cachedReadTokens":382728,"thoughtTokens":4721,"totalTokens":472558}}}}}}`}),
		runtimeEvent(t, 2, agentrun.Event{Kind: agentrun.KindResult, Raw: `{"result":{"stopReason":"end_turn","usage":{"inputTokens":87314,"outputTokens":9217,"cachedReadTokens":459928,"thoughtTokens":6190,"totalTokens":556459}}}`}),
	}
	for i, want := range []agentrun.Usage{
		{InputTokens: 466236, OutputTokens: 6322, CachedInputTokens: 382728, ReasoningOutputTokens: 4721},
		{InputTokens: 547242, OutputTokens: 9217, CachedInputTokens: 459928, ReasoningOutputTokens: 6190},
	} {
		_, got := foldRuntimeEventViewsForRuntime("step", items[:i+1], true, agentrun.RuntimeAgy)
		if got != want {
			t.Fatalf("event %d got %+v, want %+v", i+1, got, want)
		}
	}
}

func TestFoldRuntimeEventViewsKeepsCommandFailure(t *testing.T) {
	views, _ := foldRuntimeEventViews("step", []domainworkflows.RuntimeEvent{
		runtimeEvent(t, 1, agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "test", Phase: agentrun.StreamStart}),
		runtimeEvent(t, 2, agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "test", Phase: agentrun.StreamEnd, Failed: true, CommandFailure: &agentrun.CommandFailure{ExitCode: 2}, Text: "original"}),
	}, false)
	if len(views) != 1 || !views[0].Failed || views[0].CommandFailure == nil || views[0].CommandFailure.ExitCode != 2 || views[0].Text != "original" {
		t.Fatalf("lost command failure: %+v", views)
	}
}
