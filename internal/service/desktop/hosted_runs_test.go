package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openmodu/onecatch/internal/domain/harnesses"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/service/desktop/runstate"
	"github.com/openmodu/onecatch/internal/service/desktop/runstream"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"github.com/openmodu/onecatch/pkg/localfile"
)

func TestHostedRunsShareDesktopExecutionAndSurvivePhoneDisconnect(t *testing.T) {
	ctx := context.Background()
	engine := &fifoEngine{started: make(chan agentrun.Request, 4), release: make(chan struct{}, 4)}
	app, _ := newLocalTestApp(t, engine)
	hub := newRecordingRunStateHub(app)
	defer hub.Close()
	// Runtime availability uses an installed, inert executable; execution below
	// is driven by fifoEngine, never by a real model or account.
	binary, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	app.runtimes.engine = agentrun.NewEngine(agentrun.Config{ModuIntegration: "cli", Binaries: map[string]string{"modu": binary}})
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	options := app.hostWorkerOptions(t.TempDir())
	server := worker.NewServer("test-host", "Desktop", "secret", nil, app.runtimes, 1)
	server.SetSharedRuns(options.SharedRuns)
	sharedWorkspaces, err := options.SharedWorkspaces(ctx)
	if err != nil {
		t.Fatal(err)
	}
	server.SetSharedWorkspaces(sharedWorkspaces)
	server.EnablePairing("PAIR1234", time.Now().Add(time.Minute), false)
	httpServer := httptest.NewTLSServer(server.Handler())
	defer httpServer.Close()
	root := t.TempDir()
	phone, err := mobile.NewService(root)
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	if _, err := phone.PairWorker(ctx, httpServer.URL, "PAIR1234"); err != nil {
		t.Fatal(err)
	}
	// Existing desktop tasks must be visible on a phone that did not create them.
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: directAgentWorkflowID, Title: "desktop task", Prompt: "desktop prompt", Harness: "modu", Sandbox: "workspace-write"})
	if err != nil {
		t.Fatal(err)
	}
	desktopRun, err := app.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	awaitHostedRequest(t, engine)
	views := phone.ListRuns()
	if len(views) != 1 || views[0].ID != desktopRun.ID || views[0].ConversationID != task.ID || !views[0].Shared {
		t.Fatalf("desktop history = %+v", views)
	}
	// A category-only edit must invalidate the phone's cached list entry.
	if _, err := app.UpdateTaskDetails(ctx, task.ID, task.Title, "research"); err != nil {
		t.Fatal(err)
	}
	updated, err := phone.RefreshHost(ctx, "test-host")
	if err != nil || len(updated.Runs) != 1 || updated.Runs[0].Category != "research" {
		t.Fatalf("category refresh = %+v, %v", updated.Runs, err)
	}
	// The first snapshot covers the subscription race. The final state
	// must arrive by notification, before the heartbeat reconciliation.
	watchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var statuses []string
	err = phone.WatchRun(watchCtx, "test-host", desktopRun.ID, func(v mobile.RunView) {
		statuses = append(statuses, v.Status)
		if len(statuses) == 1 {
			engine.release <- struct{}{}
		}
	})
	if err != nil || len(statuses) < 2 || statuses[0] != "running" || statuses[len(statuses)-1] != "succeeded" {
		t.Fatalf("live desktop run: %v %v", statuses, err)
	}
	awaitHostedStatus(t, phone, desktopRun.ID, "succeeded")

	// A phone can opt into read-only on an otherwise writable project.
	limited, err := phone.StartRun(ctx, mobile.StartRunInput{WorkerID: "test-host", WorkspaceID: workspace.ID, Runtime: "modu", Prompt: "inspect only", Sandbox: "read-only"})
	if err != nil {
		t.Fatal(err)
	}
	if req := awaitHostedRequest(t, engine); req.Sandbox != agentrun.SandboxReadOnly {
		t.Fatalf("requested read-only got %s", req.Sandbox)
	}
	engine.release <- struct{}{}
	awaitHostedStatus(t, phone, limited.ID, "succeeded")
	if err := app.DeleteTask(ctx, limited.ConversationID); err != nil {
		t.Fatal(err)
	}

	// The workspace is not a clean Git clone. Shared tasks must use the desktop
	// default access, and Modu must receive the coding (bash-enabled) sandbox.
	started, err := phone.StartRun(ctx, mobile.StartRunInput{WorkerID: "test-host", WorkspaceID: workspace.ID, Runtime: "modu", Prompt: "run pwd"})
	if err != nil {
		t.Fatal(err)
	}
	request := awaitHostedRequest(t, engine)
	if request.Sandbox != agentrun.SandboxWorkspaceWrite || request.Runtime != agentrun.RuntimeModu {
		t.Fatalf("request = %+v", request)
	}
	detail, err := app.GetRunDetail(ctx, started.ID)
	if err != nil || detail.Task.ID != started.ConversationID || detail.Task.Prompt != "run pwd" {
		t.Fatalf("same desktop run = %+v, %v", detail, err)
	}
	question := agentrun.UserInputRequest{ID: "codex-message-input/thread/turn/item", Questions: []agentrun.UserInputQuestion{{ID: "scope", Question: "Scope?"}}}
	pending := app.runtimes.registerUserInput(ctx, started.ID, "step", question)
	answer := agentrun.UserInputResponse{Answers: map[string]string{"scope": "phone"}}
	if err := phone.RespondUserInput(ctx, started.ID, question.ID, agentrun.UserInputResponse{}); err == nil {
		t.Fatal("accepted missing answer")
	}
	if err := phone.RespondUserInput(ctx, started.ID, question.ID, answer); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-pending.response:
		if got.Answers["scope"] != "phone" {
			t.Fatal(got)
		}
	default:
		t.Fatal("answer not delivered")
	}
	if err := phone.RespondUserInput(ctx, started.ID, question.ID, answer); err == nil {
		t.Fatal("accepted duplicate answer")
	}
	phone.Close()
	restarted, err := mobile.NewService(root)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	view, err := restarted.GetRun(started.ID)
	if err != nil || view.Status != "running" {
		t.Fatalf("after phone restart = %+v, %v", view, err)
	}
	engine.release <- struct{}{}
	awaitHostedStatus(t, restarted, started.ID, "succeeded")

	resumed, err := restarted.StartRun(ctx, mobile.StartRunInput{WorkerID: "test-host", WorkspaceID: workspace.ID, ConversationID: started.ConversationID, Runtime: "modu", Prompt: "continue here"})
	if err != nil || resumed.ID != started.ID {
		t.Fatalf("resume = %+v, %v", resumed, err)
	}
	request = awaitHostedRequest(t, engine)
	if request.ResumeSessionID != "session_fifo" {
		t.Fatalf("session = %q", request.ResumeSessionID)
	}
	// The open desktop consumes run-state pushes without reloading history.
	// Keep the engine blocked so a completion refresh cannot mask a missing push.
	deadline := time.Now().Add(2 * time.Second)
	for {
		visible := false
		for _, v := range hub.snapshot() {
			if v.RunID != resumed.ID || !v.Active {
				continue
			}
			for _, msg := range v.Instructions {
				if msg.Content == "continue here" && (msg.Status == domainworkflows.InstructionReady || msg.Status == domainworkflows.InstructionApplied) {
					visible = true
				}
			}
		}
		if visible {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("phone continuation missing from live desktop state")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := restarted.InterruptRun(ctx, resumed.ID); err != nil {
		t.Fatal(err)
	}
	awaitHostedStatus(t, restarted, resumed.ID, "paused")
	transcript, err := restarted.GetRun(resumed.ID)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, event := range transcript.Events {
		if event.Kind == "user_message" && event.Text == "continue here" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("want one shared follow-up: %+v", transcript.Events)
	}

	// Auth applies equally to history and execution.
	response, err := httpServer.Client().Get(httpServer.URL + "/v1/shared-runs")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated history status = %d", response.StatusCode)
	}
	// Deleting on desktop removes the corresponding phone cache after a sync.
	if err := app.DeleteTask(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	for _, view := range restarted.ListRuns() {
		if view.ID == desktopRun.ID {
			t.Fatal("deleted desktop task remained in mobile history")
		}
	}
	httpServer.Close()
	if views := restarted.ListRuns(); len(views) != 1 || views[0].ID != started.ID {
		t.Fatalf("offline cache = %+v", views)
	}
}

func awaitHostedRequest(t *testing.T, engine *fifoEngine) agentrun.Request {
	t.Helper()
	select {
	case request := <-engine.started:
		return request
	case <-time.After(5 * time.Second):
		t.Fatal("execution did not start")
	}
	return agentrun.Request{}
}
func awaitHostedStatus(t *testing.T, phone *mobile.Service, id, status string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		view, err := phone.GetRun(id)
		if err != nil {
			t.Fatal(err)
		}
		if view.Status == status {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	view, _ := phone.GetRun(id)
	t.Fatalf("wanted %s, got %+v", status, view)
}

func TestHostedRunsImportLegacyHistoryOnce(t *testing.T) {
	ctx := context.Background()
	app, store := newLocalTestApp(t, completingEngine{})
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	host := &hostedRuns{app: app}
	at := time.Now().UTC().Add(-time.Hour)
	input := worker.SharedRun{ID: "mobile_old1", ConversationID: "mobile_old1", WorkspaceID: workspace.ID,
		Runtime: agentrun.RuntimeModu, Sandbox: "read-only", Prompt: "old phone prompt", Status: "succeeded", StartedAt: at, FinishedAt: &at,
		Events: []agentrun.Event{{Kind: agentrun.KindToolUse, StreamID: "call", Text: "bash pwd", At: at}, {Kind: agentrun.KindToolResult, StreamID: "call", Phase: agentrun.StreamEnd, Text: "/workspace", At: at}},
		Result: &agentrun.Result{FinalMessage: "old answer", SessionID: "old-session", Succeeded: true}}
	for i := 0; i < 2; i++ {
		imported, err := host.Import(ctx, input)
		if err != nil || imported.ID != input.ID || imported.Sandbox != input.Sandbox || len(imported.Events) != 2 || imported.Events[0].Phase != "" || imported.Events[0].Kind != agentrun.KindToolUse {
			t.Fatalf("import = %+v, %v", imported, err)
		}
	}
	detail, err := app.GetRunDetail(ctx, input.ID)
	if err != nil || len(detail.StepRuns) != 1 || detail.Task.Prompt != input.Prompt || detail.StepRuns[0].SessionIDAfter != "old-session" {
		t.Fatalf("desktop import = %+v, %v", detail, err)
	}
	second := input
	second.ID, second.Prompt = "mobile_old2", "second phone prompt"
	second.Sandbox = "workspace-write"
	second.StartedAt = at.Add(time.Minute)
	imported, err := host.Import(ctx, second)
	if err != nil || imported.ConversationID != input.ConversationID || imported.Prompt != second.Prompt || imported.Sandbox != input.Sandbox {
		t.Fatalf("follow-up import = %+v, %v", imported, err)
	}
	unknown := input
	unknown.ID, unknown.ConversationID = "mobile_unknown", "mobile_unknown"
	unknown.Sandbox = "unknown"
	imported, err = host.Import(ctx, unknown)
	if err != nil || imported.Sandbox != "read-only" {
		t.Fatalf("unknown legacy permission became %q, %v", imported.Sandbox, err)
	}
	// Historical tasks outside the published workspace set must stay private.
	workspace.Hidden = true
	if err := store.Repos.Tasks.SaveWorkspace(ctx, workspace); err != nil {
		t.Fatal(err)
	}
	page, err := host.List(ctx, "")
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("hidden history = %+v, %v", page, err)
	}
	if _, err := host.Get(ctx, input.ID, worker.TranscriptWindow{}); err == nil {
		t.Fatal("hidden run was exposed")
	}
	if _, err := host.Import(ctx, input); err == nil {
		t.Fatal("hidden run was imported")
	}
}

func TestHostedRunsMigratePhoneCacheAndPaginate(t *testing.T) {
	ctx := context.Background()
	app, store := newLocalTestApp(t, completingEngine{})
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	server := worker.NewServer("test-host", "Desktop", "secret", nil, app.runtimes, 1)
	server.SetSharedRuns(&hostedRuns{app: app})
	mappings, err := app.hostedWorkspaces(ctx)
	if err != nil {
		t.Fatal(err)
	}
	server.SetSharedWorkspaces(mappings)
	server.EnablePairing("PAIR1234", time.Now().Add(time.Minute), true)
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	root := t.TempDir()
	at := time.Now().UTC()
	legacy := mobile.RunView{ID: "mobile_cached", ConversationID: "mobile_cached", WorkerID: "test-host", WorkspaceID: workspace.ID,
		Runtime: agentrun.RuntimeModu, Prompt: "phone-only prompt", Status: "failed", Error: "Tool not found: bash", StartedAt: at,
		Events: []agentrun.Event{{Kind: agentrun.KindError, Text: "Tool not found: bash", At: at}}}
	if err := localfile.WriteJSONAtomic(filepath.Join(root, "runs.json"), []mobile.RunView{legacy}); err != nil {
		t.Fatal(err)
	}
	phone, err := mobile.NewService(root)
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	if _, err := phone.PairWorker(ctx, httpServer.URL, "PAIR1234"); err != nil {
		t.Fatal(err)
	}
	views := phone.ListRuns()
	if len(views) != 1 || !views[0].Shared || views[0].ID != legacy.ID {
		t.Fatalf("migrated cache = %+v", views)
	}
	detail, err := app.GetRunDetail(ctx, legacy.ID)
	if err != nil || detail.Run.Status != "paused" || detail.Workflow.Steps[0].Sandbox != "read-only" || detail.Task.Sandbox != "read-only" {
		t.Fatalf("migrated desktop record = %+v, %v", detail, err)
	}
	// Reconnects do not create another copy, and subsequent pages are retained.
	for i := 0; i < 105; i++ {
		run := detail.Run
		run.ID = fmt.Sprintf("run_history_%d", i)
		run.StartedAt = at.Add(time.Duration(i+1) * time.Second)
		if err := store.Repos.Workflows.SaveRun(ctx, run, detail.Workflow); err != nil {
			t.Fatal(err)
		}
	}
	if views := phone.ListRuns(); len(views) != 106 {
		t.Fatalf("paged run count = %d", len(views))
	}
	if views := phone.ListRuns(); len(views) != 106 {
		t.Fatalf("reconnect run count = %d", len(views))
	}
}

func TestHostedTranscriptArrivesNewestPageFirst(t *testing.T) {
	ctx := context.Background()
	app, store := newLocalTestApp(t, completingEngine{})
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	server := worker.NewServer("test-host", "Desktop", "secret", nil, app.runtimes, 1)
	server.SetSharedRuns(&hostedRuns{app: app})
	mappings, err := app.hostedWorkspaces(ctx)
	if err != nil {
		t.Fatal(err)
	}
	server.SetSharedWorkspaces(mappings)
	server.EnablePairing("PAIR1234", time.Now().Add(time.Minute), true)
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	phone, err := mobile.NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	if _, err := phone.PairWorker(ctx, httpServer.URL, "PAIR1234"); err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: directAgentWorkflowID, Title: "long task", Prompt: "long prompt", Harness: "modu", Sandbox: "workspace-write"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if views := phone.ListRuns(); len(views) != 1 {
		t.Fatalf("phone history = %+v", views)
	}
	awaitHostedStatus(t, phone, run.ID, "succeeded")
	detail, err := app.GetRunDetail(ctx, run.ID)
	if err != nil || len(detail.StepRuns) == 0 {
		t.Fatalf("run detail = %+v, %v", detail, err)
	}
	// A long session: opening it must not ship the whole history at once.
	const total = 450
	at := time.Now().UTC()
	for i := range total {
		payload := fmt.Sprintf(`{"kind":"message","text":"entry-%d","at":%q}`, i, at.Add(time.Duration(i)*time.Millisecond).Format(time.RFC3339Nano))
		if _, err := store.Repos.Workflows.AppendRuntimeEvent(ctx, run.ID, detail.StepRuns[0].ID, json.RawMessage(payload)); err != nil {
			t.Fatal(err)
		}
	}
	view, err := phone.GetRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.EventsTotal < total || len(view.Events) != 200 || view.EventsOffset != view.EventsTotal-200 {
		t.Fatalf("first page = %d events at %d of %d", len(view.Events), view.EventsOffset, view.EventsTotal)
	}
	if last := view.Events[len(view.Events)-1]; last.Text != fmt.Sprintf("entry-%d", total-1) {
		t.Fatalf("first page ends at %q, want the newest entry", last.Text)
	}
	// Paging back grows one page at a time and joins without a gap.
	for {
		offset := view.EventsOffset
		if view, err = phone.LoadEarlierRun(run.ID); err != nil {
			t.Fatal(err)
		}
		if view.EventsOffset+len(view.Events) != view.EventsTotal {
			t.Fatalf("page %d..%d does not reach the newest entry of %d", view.EventsOffset, view.EventsOffset+len(view.Events), view.EventsTotal)
		}
		if view.EventsOffset == 0 {
			break
		}
		if view.EventsOffset != offset-200 {
			t.Fatalf("earlier page starts at %d, want %d", view.EventsOffset, offset-200)
		}
	}
	if len(view.Events) != view.EventsTotal {
		t.Fatalf("full transcript = %d entries, want %d", len(view.Events), view.EventsTotal)
	}
	for index, event := range view.Events[view.EventsTotal-total:] {
		if want := fmt.Sprintf("entry-%d", index); event.Text != want {
			t.Fatalf("entry %d = %q, want %q", index, event.Text, want)
		}
	}
	// Reaching the start is idempotent, and a refresh keeps the loaded history.
	if again, err := phone.LoadEarlierRun(run.ID); err != nil || len(again.Events) != len(view.Events) {
		t.Fatalf("re-reading the first page = %d entries, %v", len(again.Events), err)
	}
	refreshed, err := phone.GetRun(run.ID)
	if err != nil || len(refreshed.Events) != len(view.Events) {
		t.Fatalf("refresh = %d entries, want %d (%v)", len(refreshed.Events), len(view.Events), err)
	}
}

func TestPhoneReadsTheHostsUsageBoard(t *testing.T) {
	ctx := context.Background()
	app, _ := newLocalTestApp(t, completingEngine{})
	runner := &cachedUsageRunner{}
	app.runtimes.mu.Lock()
	app.runtimes.engine = agentrun.NewEngineWithRunners(runner)
	app.runtimes.mu.Unlock()
	if _, err := app.GetAccountUsage(ctx, "codex"); err != nil {
		t.Fatal(err)
	}
	server := worker.NewServer("test-host", "Desktop", "secret", nil, app.runtimes, 1)
	server.SetSharedRuns(&hostedRuns{app: app})
	server.EnablePairing("PAIR1234", time.Now().Add(time.Minute), true)
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	root := t.TempDir()
	phone, err := mobile.NewService(root)
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	if _, err := phone.PairWorker(ctx, httpServer.URL, "PAIR1234"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		refresh bool
		want    int
	}{{false, 1}, {true, 2}, {false, 2}} {
		usage, err := phone.AccountUsage("test-host", tc.refresh)
		if err != nil || len(usage) != 1 || usage[0].Runtime != agentrun.RuntimeCodex ||
			usage[0].DailyUsage[0].Tokens != int64(tc.want) || runner.callCount() != tc.want {
			t.Fatalf("refresh=%v: calls=%d, usage=%+v, err=%v", tc.refresh, runner.callCount(), usage, err)
		}
	}
	// The next app launch can show the forced result even before reconnecting.
	httpServer.Close()
	restarted, err := mobile.NewService(root)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if _, err := restarted.AccountUsage("test-host", true); err == nil {
		t.Fatal("refresh unexpectedly succeeded offline")
	}
	cached := restarted.CachedAccountUsage("test-host")
	if len(cached) != 1 || cached[0].DailyUsage[0].Tokens != 2 || len(restarted.CachedAccountUsage("other")) > 0 {
		t.Fatalf("wrong cached board after restart: %+v", cached)
	}
	if err := restarted.DeleteWorker(ctx, "test-host"); err != nil {
		t.Fatal(err)
	}
	if len(restarted.CachedAccountUsage("test-host")) != 0 {
		t.Fatal("unpairing retained account data")
	}
}

// An older desktop has no usage route at all. That has to read as an old
// worker, not as a network failure, or the reader goes looking at their Wi-Fi.
func TestUsageOnAWorkerWithoutTheRouteSaysItIsUnsupported(t *testing.T) {
	ctx := context.Background()
	app, _ := newLocalTestApp(t, completingEngine{})
	server := worker.NewServer("test-host", "Desktop", "secret", nil, app.runtimes, 1)
	// No SetSharedRuns: this stands in for a worker that predates the route.
	server.EnablePairing("PAIR1234", time.Now().Add(time.Minute), true)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/usage" {
			http.NotFound(w, r)
			return
		}
		server.Handler().ServeHTTP(w, r)
	}))
	defer httpServer.Close()
	phone, err := mobile.NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	if _, err := phone.PairWorker(ctx, httpServer.URL, "PAIR1234"); err != nil {
		t.Fatal(err)
	}
	_, err = phone.AccountUsage("test-host", false)
	var remote worker.RemoteError
	if !errors.As(err, &remote) || remote.Code != "worker_unsupported" {
		t.Fatalf("usage error = %v", err)
	}
}

func TestPhoneRenamesAndDeletesAHostedConversation(t *testing.T) {
	ctx := context.Background()
	app, _ := newLocalTestApp(t, completingEngine{})
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	server := worker.NewServer("test-host", "Desktop", "secret", nil, app.runtimes, 1)
	server.SetSharedRuns(&hostedRuns{app: app})
	mappings, err := app.hostedWorkspaces(ctx)
	if err != nil {
		t.Fatal(err)
	}
	server.SetSharedWorkspaces(mappings)
	server.EnablePairing("PAIR1234", time.Now().Add(time.Minute), true)
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	phone, err := mobile.NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	if _, err := phone.PairWorker(ctx, httpServer.URL, "PAIR1234"); err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: directAgentWorkflowID, Title: "desktop title", Prompt: "a prompt", Harness: "modu", Sandbox: "workspace-write"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if views := phone.ListRuns(); len(views) != 1 {
		t.Fatalf("phone history = %+v", views)
	}
	awaitHostedStatus(t, phone, run.ID, "succeeded")

	// Renaming from the phone is the host's record that changes, not a label
	// the phone keeps to itself.
	if err := phone.RenameConversation(ctx, task.ID, "renamed on the phone"); err != nil {
		t.Fatal(err)
	}
	renamed, err := app.store.Repos.Tasks.GetTask(ctx, task.ID)
	if err != nil || renamed.Title != "renamed on the phone" {
		t.Fatalf("desktop task title = %q, %v", renamed.Title, err)
	}
	if views := phone.ListRuns(); len(views) != 1 || views[0].Title != "renamed on the phone" {
		t.Fatalf("phone title = %+v", views)
	}
	if err := phone.RenameConversation(ctx, task.ID, "   "); err == nil {
		t.Fatal("an empty title must be refused")
	}

	// Deleting takes the conversation off both sides.
	if err := phone.DeleteConversation(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	remaining, err := app.ListTasks(ctx, workspace.ID)
	if err != nil || len(remaining) != 0 {
		t.Fatalf("desktop tasks after the phone deleted one = %+v, %v", remaining, err)
	}
	if views := phone.ListRuns(); len(views) != 0 {
		t.Fatalf("phone still lists %+v", views)
	}
	if err := phone.DeleteConversation(ctx, task.ID); err == nil {
		t.Fatal("deleting a conversation that is gone must say so")
	}
}

// The phone used to have nowhere to put a message typed while the agent was
// working: the send button was simply dead until the turn ended. The queue is
// the host's, so a phone that goes back in a pocket still has its message
// delivered.
func TestPhoneQueuesAFollowUpWhileTheTurnRuns(t *testing.T) {
	ctx := context.Background()
	engine := &fifoEngine{started: make(chan agentrun.Request, 4), release: make(chan struct{}, 4)}
	app, _ := newLocalTestApp(t, engine)
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	server := worker.NewServer("test-host", "Desktop", "secret", nil, app.runtimes, 1)
	server.SetSharedRuns(&hostedRuns{app: app})
	mappings, err := app.hostedWorkspaces(ctx)
	if err != nil {
		t.Fatal(err)
	}
	server.SetSharedWorkspaces(mappings)
	server.EnablePairing("PAIR1234", time.Now().Add(time.Minute), true)
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	phone, err := mobile.NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	if _, err := phone.PairWorker(ctx, httpServer.URL, "PAIR1234"); err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: directAgentWorkflowID, Title: "queue me", Prompt: "first", Harness: "modu", Sandbox: "workspace-write"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	awaitHostedRequest(t, engine)
	if views := phone.RefreshRuns(); len(views) != 1 {
		t.Fatalf("phone history = %+v", views)
	}

	queued, err := phone.QueueFollowUp(run.ID, "and then this")
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 1 || queued[0].Text != "and then this" || queued[0].ID == "" {
		t.Fatalf("queue = %+v", queued)
	}
	// The reader must see it without asking again, and after a poll as well.
	view, err := phone.GetRun(run.ID)
	if err != nil || !view.CanSteer || len(view.Queued) != 1 || view.Queued[0].Text != "and then this" {
		t.Fatalf("run view queue = %+v, %v", view.Queued, err)
	}
	for _, event := range view.Events {
		if event.Kind == "user_message" && event.Text == "and then this" {
			t.Fatal("pending follow-up appeared in the transcript before the agent received it")
		}
	}
	for _, summary := range phone.ListRuns() {
		if summary.ID == run.ID && len(summary.Queued) != 1 {
			t.Fatalf("summary dropped the queue: %+v", summary)
		}
	}

	// A message can be taken back while the agent has not reached it.
	second, err := phone.QueueFollowUp(run.ID, "on second thought")
	if err != nil || len(second) != 2 {
		t.Fatalf("second queue = %+v, %v", second, err)
	}
	left, err := phone.DequeueFollowUp(run.ID, second[1].ID)
	if err != nil || len(left) != 1 || left[0].Text != "and then this" {
		t.Fatalf("after withdrawing = %+v, %v", left, err)
	}

	// A direct steer interrupts without first joining the follow-up queue.
	if _, err := phone.SteerRun(ctx, run.ID, "direct steer"); err != nil {
		t.Fatal(err)
	}
	if got := awaitHostedRequest(t, engine); got.Prompt != "first\n\ndirect steer" {
		t.Fatalf("direct steer prompt: %q", got.Prompt)
	}

	// Promote a queued item while the new turn is still blocked.
	second, err = phone.QueueFollowUp(run.ID, "change direction")
	if err != nil || len(second) != 2 || !second[1].CanSteer {
		t.Fatalf("steer queue: %+v %v", second, err)
	}
	id := second[1].ID
	if _, err := phone.SteerFollowUp(ctx, run.ID, id); err != nil {
		t.Fatal(err)
	}
	if got := awaitHostedRequest(t, engine); got.Prompt != "first\n\ndirect steer\n\n---\n\nchange direction" {
		t.Fatalf("steered prompt: %q", got.Prompt)
	}
	if _, err := phone.SteerFollowUp(ctx, run.ID, id); err == nil {
		t.Fatal("duplicate steer succeeded")
	}
	// When the turn ends the host hands the queued message to the agent.
	engine.release <- struct{}{}
	next := awaitHostedRequest(t, engine)
	if next.Prompt != "and then this" {
		t.Fatalf("agent received %q", next.Prompt)
	}
	engine.release <- struct{}{}
	awaitHostedStatus(t, phone, run.ID, "succeeded")
	if _, err := phone.QueueFollowUp(run.ID, "   "); err == nil {
		t.Fatal("an empty queued message must be refused")
	}
}

func TestHostedRunsImageUploadStartAndQueue(t *testing.T) {
	ctx := context.Background()
	engine := &fifoEngine{started: make(chan agentrun.Request, 4), release: make(chan struct{}, 4)}
	app, _ := newLocalTestApp(t, engine)
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	server := worker.NewServer("test-host", "Desktop", "secret", nil, app.runtimes, 1)
	server.SetSharedRuns(&hostedRuns{app: app})
	mappings, err := app.hostedWorkspaces(ctx)
	if err != nil {
		t.Fatal(err)
	}
	server.SetSharedWorkspaces(mappings)
	server.EnablePairing("PAIR1234", time.Now().Add(time.Minute), true)
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	phone, err := mobile.NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	info, err := phone.PairWorker(ctx, httpServer.URL, "PAIR1234")
	if err != nil {
		t.Fatal(err)
	}

	// Minimal valid 1x1 PNG.
	tinyPNG := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
		0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
		0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
		0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
		0x42, 0x60, 0x82,
	}

	started, err := phone.StartRun(ctx, mobile.StartRunInput{
		WorkerID:    info.ID,
		WorkspaceID: workspace.ID,
		Runtime:     "modu",
		Images:      []worker.UploadedImage{{Name: "screen.png", MIMEType: "image/png", Data: tinyPNG}},
	})
	if err != nil {
		t.Fatalf("StartRun with image failed: %v", err)
	}
	awaitHostedRequest(t, engine)
	if len(started.Attachments) != 1 {
		t.Fatalf("started attachments = %+v, want 1", started.Attachments)
	}
	gotBytes, mime, err := phone.ReadConversationImage(ctx, started.ID, started.Attachments[0].StoredPath)
	if err != nil || mime != "image/png" || len(gotBytes) != len(tinyPNG) {
		t.Fatalf("ReadConversationImage = len %d mime %q err %v", len(gotBytes), mime, err)
	}

	queued, err := phone.QueueFollowUp(started.ID, "", worker.UploadedImage{Name: "follow.png", MIMEType: "image/png", Data: tinyPNG})
	if err != nil {
		t.Fatalf("QueueFollowUp with image failed: %v", err)
	}
	if len(queued) != 1 || len(queued[0].Attachments) != 1 {
		t.Fatalf("queued with image = %+v", queued)
	}
	engine.release <- struct{}{}
	awaitHostedRequest(t, engine)
	engine.release <- struct{}{}
	awaitHostedStatus(t, phone, started.ID, "succeeded")
}

func TestHostedFollowUpsKeepSessionAndProfile(t *testing.T) {
	for _, h := range harnesses.Catalog() {
		if h.CanResume {
			t.Run(h.ID, func(t *testing.T) { testHostedFollowUps(t, h) })
		}
	}
}

func testHostedFollowUps(t *testing.T, h harnesses.Harness) {
	ctx := t.Context()
	engine := &fifoEngine{started: make(chan agentrun.Request, 1), release: make(chan struct{})}
	app, _ := newLocalTestApp(t, engine)
	defer close(engine.release)
	binary, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	app.runtimes.engine = agentrun.NewEngine(agentrun.Config{ModuIntegration: "cli", Binaries: map[string]string{h.ID: binary}})
	ws, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	host := &hostedRuns{app: app}
	type selection struct{ model, effort, tier string }
	first, next := selection{model: "first-model"}, selection{model: "next-model"}
	if len(h.Efforts) > 0 {
		first.effort, next.effort = "high", "low"
	}
	switch h.ID {
	case "codex":
		first.model = "" // The reported task had only an effort override.
		next.tier = "priority"
	case "agy":
		first.model = "gemini-4-neon"
	case "dsh":
		first.model, next.model = `["magpie","deepseek/deepseek-flash"]`, `["magpie","deepseek/deepseek-pro"]`
	}
	var view worker.SharedRun
	turn := func(prompt string, send, want selection, desktop bool) {
		t.Helper()
		session := "session_fifo"
		if view.ID == "" {
			session = ""
		}
		if desktop {
			_, err = app.SubmitRunMessage(ctx, view.ID, RunMessageInput{Resume: ResumeRunInput{
				Instruction: prompt, Harness: h.ID, Model: send.model, ReasoningEffort: send.effort, ServiceTier: send.tier,
			}})
		} else {
			view, err = host.Start(ctx, worker.SharedRunInput{
				WorkspaceID: ws.ID, ConversationID: view.ConversationID, Runtime: h.ID,
				Prompt: prompt, Model: send.model, ReasoningEffort: send.effort, ServiceTier: send.tier,
			})
		}
		if err != nil {
			t.Fatal(err)
		}
		req := awaitHostedRequest(t, engine)
		got := selection{req.Model, req.ReasoningEffort, req.ServiceTier}
		if req.ResumeSessionID != session || req.Prompt != prompt || got != want {
			t.Errorf("%s: session=%q prompt=%q profile=%+v, want %+v", prompt, req.ResumeSessionID, req.Prompt, got, want)
		}
		if desktop {
			// Queue while the selected profile is in flight. The automatic
			// dispatch must inherit it without another profile submission.
			if _, err := app.QueueFollowUp(ctx, view.ID, InstructionInput{Content: "排队检查"}); err != nil {
				t.Fatal(err)
			}
			engine.release <- struct{}{}
			queued := awaitHostedRequest(t, engine)
			got = selection{queued.Model, queued.ReasoningEffort, queued.ServiceTier}
			if queued.ResumeSessionID != session || queued.Prompt != "排队检查" || got != want {
				t.Errorf("queued: session=%q prompt=%q profile=%+v, want %+v", queued.ResumeSessionID, queued.Prompt, got, want)
			}
		}
		engine.release <- struct{}{}
		deadline := time.Now().Add(5 * time.Second)
		for app.isActive(view.ID) {
			if time.Now().After(deadline) {
				t.Fatal("turn did not finish")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	turn("给我两个方案", first, first, false)
	turn("选方案 A", selection{}, first, false)
	turn("实现它", selection{}, first, false)
	// Change just the model, including a different provider/model pair for Dsh.
	switched := first
	switched.model = next.model
	turn("切换模型", selection{model: next.model}, switched, false)
	turn("切回原模型", first, first, true)
	turn("检查改动", next, next, true)
	turn("继续", selection{}, next, false)
	page, err := host.List(ctx, "")
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("list: %v, count=%d", err, len(page.Items))
	}
	for _, v := range []worker.SharedRun{view, page.Items[0]} {
		if v.Model != next.model || v.ReasoningEffort != next.effort {
			t.Errorf("stale selection: %q %q", v.Model, v.ReasoningEffort)
		}
	}
	if len(h.Efforts) > 0 {
		next.effort = first.effort
		turn("深入分析", selection{effort: next.effort}, next, false)
	}
	turn("恢复默认", selection{}, selection{}, true)
	turn("总结", selection{}, selection{}, false)
}

func TestHostedNewTaskUsesReadOnlyDefault(t *testing.T) {
	ctx := t.Context()
	engine := &fifoEngine{started: make(chan agentrun.Request, 1), release: make(chan struct{})}
	app, _ := newLocalTestApp(t, engine)
	defer close(engine.release)
	binary, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	app.runtimes.engine = agentrun.NewEngine(agentrun.Config{ModuIntegration: "cli", Binaries: map[string]string{"modu": binary}})
	cfg, err := app.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Execution.DefaultSandbox = "read-only"
	if _, err := app.UpdateExecutionSettings(ctx, cfg.Execution, cfg.Revision); err != nil {
		t.Fatal(err)
	}
	ws, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	runs := &hostedRuns{app: app}
	_, err = runs.Start(ctx, worker.SharedRunInput{WorkspaceID: ws.ID, Runtime: "modu", Prompt: "inspect"})
	if err != nil {
		t.Fatal(err)
	}
	if req := awaitHostedRequest(t, engine); req.Sandbox != agentrun.SandboxReadOnly {
		t.Fatalf("sandbox = %s", req.Sandbox)
	}
}

func TestGlobalDefaultSandboxAndPerSessionChoice(t *testing.T) {
	ctx := t.Context()
	app, _ := newLocalTestApp(t, &fifoEngine{})
	runs := &hostedRuns{app: app}
	w, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := app.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Execution.DefaultSandbox = "read-only"
	cfg, err = app.UpdateExecutionSettings(ctx, cfg.Execution, cfg.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if got := runs.DefaultSandbox(ctx); got != "read-only" {
		t.Fatalf("DefaultSandbox = %q, want read-only", got)
	}
	for _, runtime := range []string{"", "modu"} {
		opts, err := runs.ComposeOptions(ctx, w.ID, runtime)
		if err != nil || opts.DefaultSandbox != "read-only" {
			t.Fatalf("phone compose access with runtime %q = %q, %v", runtime, opts.DefaultSandbox, err)
		}
	}
	if _, err := runs.Start(ctx, worker.SharedRunInput{WorkspaceID: w.ID, Runtime: "modu", Prompt: "test", WorktreeMode: "new", Sandbox: "read-only"}); err == nil || !strings.Contains(err.Error(), "task_read_only") {
		t.Fatalf("read-only new worktree = %v", err)
	}
}

func TestHostedRunWatchFiltersAndCoalesces(t *testing.T) {
	states, frames := runstate.NewHub(), runstream.NewHub()
	defer states.Close()
	h := &hostedRuns{app: &Service{runStates: states, runStreams: frames}}
	ch := make(chan struct{}, 1)
	stop := h.WatchRun("target", ch, nil)
	states.MarkDirty("other")
	frames.Publish(runstream.Frame{RunID: "other"})
	if len(ch) != 0 {
		t.Fatal("unrelated activity woke the subscriber")
	}
	for range 10 {
		frames.Publish(runstream.Frame{RunID: "target"})
	}
	select {
	case <-ch:
	default:
		t.Fatal("missing live output notification")
	}
	states.MarkDirty("target")
	select {
	case <-ch:
	default:
		t.Fatal("missing task state notification")
	}
	stop()
	states.MarkDirty("target")
	frames.Publish(runstream.Frame{RunID: "target"})
	if len(ch) != 0 {
		t.Fatal("received updates after unsubscribe")
	}
}

func TestConversationSandboxSwitchingAcrossDesktopAndPhone(t *testing.T) {
	ctx := t.Context()
	engine := &fifoEngine{started: make(chan agentrun.Request, 4), release: make(chan struct{}, 4)}
	app, _ := newLocalTestApp(t, engine)
	binary, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	app.runtimes.engine = agentrun.NewEngine(agentrun.Config{ModuIntegration: "cli", Binaries: map[string]string{"modu": binary}})
	cfg, err := app.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Execution.DefaultSandbox = "read-only"
	cfg, err = app.UpdateExecutionSettings(ctx, cfg.Execution, cfg.Revision)
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	options := app.hostWorkerOptions(t.TempDir())
	server := worker.NewServer("test-host", "Desktop", "secret", nil, app.runtimes, 1)
	server.SetSharedRuns(options.SharedRuns)
	sharedWorkspaces, err := options.SharedWorkspaces(ctx)
	if err != nil {
		t.Fatal(err)
	}
	server.SetSharedWorkspaces(sharedWorkspaces)
	server.EnablePairing("PAIR5678", time.Now().Add(time.Minute), false)
	httpServer := httptest.NewTLSServer(server.Handler())
	defer httpServer.Close()

	phone, err := mobile.NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	if _, err := phone.PairWorker(ctx, httpServer.URL, "PAIR5678"); err != nil {
		t.Fatal(err)
	}

	// A read-only default must not cap a full-access desktop session.
	task, err := app.CreateTask(ctx, CreateTaskInput{
		WorkspaceID: workspace.ID, WorkflowID: directAgentWorkflowID,
		Title: "desktop full", Prompt: "turn 1", Harness: "modu", Sandbox: "full",
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	req1 := awaitHostedRequest(t, engine)
	if req1.Sandbox != agentrun.SandboxFull {
		t.Fatalf("turn 1 sandbox = %q, want full", req1.Sandbox)
	}
	engine.release <- struct{}{}
	hostSnap, err := phone.RefreshHost(ctx, "test-host")
	if err != nil || hostSnap.DefaultSandbox != "read-only" {
		t.Fatalf("refresh host = %+v, %v", hostSnap, err)
	}
	awaitHostedStatus(t, phone, run.ID, "succeeded")

	view, err := phone.GetRun(run.ID)
	if err != nil || view.Sandbox != "full" {
		t.Fatalf("phone view sandbox = %q, err = %v", view.Sandbox, err)
	}
	// Phone switches this conversation to workspace-write, then continues seamlessly.
	if err := phone.SetConversationSandbox(ctx, task.ID, "workspace-write"); err != nil {
		t.Fatalf("phone SetConversationSandbox: %v", err)
	}
	detail, err := app.GetRunDetail(ctx, run.ID)
	if err != nil || SessionSandbox(detail.Task, detail.Workflow) != "workspace-write" {
		t.Fatalf("desktop did not adopt phone permission: %+v, %v", detail.Task, err)
	}
	if _, err := phone.StartRun(ctx, mobile.StartRunInput{
		WorkerID: "test-host", WorkspaceID: workspace.ID, ConversationID: task.ID, Runtime: "modu", Prompt: "turn 2 from phone",
	}); err != nil {
		t.Fatalf("phone continuation after downgrade: %v", err)
	}
	req2 := awaitHostedRequest(t, engine)
	if req2.Sandbox != agentrun.SandboxWorkspaceWrite || req2.ResumeSessionID != "session_fifo" {
		t.Fatalf("turn 2 request = sandbox:%q session:%q, want workspace-write + session_fifo", req2.Sandbox, req2.ResumeSessionID)
	}
	// Switching while actively running must be rejected.
	if _, err := app.UpdateTaskSandbox(ctx, task.ID, "read-only"); err == nil {
		t.Fatal("allowed sandbox switch while run was active")
	}
	engine.release <- struct{}{}
	if _, err := phone.RefreshHost(ctx, "test-host"); err != nil {
		t.Fatal(err)
	}
	awaitHostedStatus(t, phone, run.ID, "succeeded")

	// Desktop can switch the conversation back to full without losing the session.
	updatedTask, err := app.UpdateTaskSandbox(ctx, task.ID, "full")
	if err != nil || updatedTask.Sandbox != "full" {
		t.Fatalf("desktop UpdateTaskSandbox = %+v, %v", updatedTask, err)
	}
	if _, err := app.ResumeRunConfigured(ctx, run.ID, ResumeRunInput{Instruction: "turn 3 desktop full"}); err != nil {
		t.Fatalf("desktop resume after upgrade: %v", err)
	}
	req3 := awaitHostedRequest(t, engine)
	if req3.Sandbox != agentrun.SandboxFull || req3.ResumeSessionID != "session_fifo" {
		t.Fatalf("turn 3 request = sandbox:%q session:%q, want full + session_fifo", req3.Sandbox, req3.ResumeSessionID)
	}
	engine.release <- struct{}{}
	if _, err := phone.RefreshHost(ctx, "test-host"); err != nil {
		t.Fatal(err)
	}
	awaitHostedStatus(t, phone, run.ID, "succeeded")

	// Phone can freely switch between read-only and full on the same session.
	if err := phone.SetConversationSandbox(ctx, task.ID, "read-only"); err != nil {
		t.Fatalf("phone switch to read-only: %v", err)
	}
	if err := phone.SetConversationSandbox(ctx, task.ID, "full"); err != nil {
		t.Fatalf("phone switch to full: %v", err)
	}
	if _, err := phone.StartRun(ctx, mobile.StartRunInput{
		WorkerID: "test-host", WorkspaceID: workspace.ID, ConversationID: task.ID, Runtime: "modu", Prompt: "turn 4 phone full",
	}); err != nil {
		t.Fatalf("phone continuation under full sandbox: %v", err)
	}
	req4 := awaitHostedRequest(t, engine)
	if req4.Sandbox != agentrun.SandboxFull || req4.ResumeSessionID != "session_fifo" {
		t.Fatalf("turn 4 request = sandbox:%q session:%q, want full + session_fifo", req4.Sandbox, req4.ResumeSessionID)
	}
	engine.release <- struct{}{}
	awaitHostedStatus(t, phone, run.ID, "succeeded")

	// A new phone conversation can also override the default without changing
	// the preceding conversation or the next session's starting permission.
	next, err := phone.StartRun(ctx, mobile.StartRunInput{
		WorkerID: "test-host", WorkspaceID: workspace.ID, Runtime: "modu", Prompt: "new phone session", Sandbox: "workspace-write",
	})
	if err != nil {
		t.Fatal(err)
	}
	if req := awaitHostedRequest(t, engine); req.Sandbox != agentrun.SandboxWorkspaceWrite || req.ResumeSessionID != "" {
		t.Fatalf("new phone session: access=%q resume=%q", req.Sandbox, req.ResumeSessionID)
	}
	engine.release <- struct{}{}
	awaitHostedStatus(t, phone, next.ID, "succeeded")
	hostSnap, err = phone.RefreshHost(ctx, "test-host")
	if err != nil || hostSnap.DefaultSandbox != "read-only" {
		t.Fatalf("phone changed the default to %q, %v", hostSnap.DefaultSandbox, err)
	}
	inherited, err := phone.StartRun(ctx, mobile.StartRunInput{
		WorkerID: "test-host", WorkspaceID: workspace.ID, Runtime: "modu", Prompt: "use the default",
	})
	if err != nil {
		t.Fatal(err)
	}
	if req := awaitHostedRequest(t, engine); inherited.Sandbox != "read-only" || req.Sandbox != agentrun.SandboxReadOnly {
		t.Fatalf("next phone session: displayed=%q executed=%q", inherited.Sandbox, req.Sandbox)
	}
	engine.release <- struct{}{}
	awaitHostedStatus(t, phone, inherited.ID, "succeeded")
	previous, err := phone.GetRun(run.ID)
	if err != nil || previous.Sandbox != "full" {
		t.Fatalf("previous session changed to %q, %v", previous.Sandbox, err)
	}
}

func TestPhoneBranchUsesSessionAccess(t *testing.T) {
	ctx := t.Context()
	app, _ := newLocalTestApp(t, completingEngine{})
	root, _ := worktreeFixture(t)
	worktreeGit(t, root, "branch", "other")
	ws, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: root})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := app.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Execution.DefaultSandbox = "read-only"
	if _, err = app.UpdateExecutionSettings(ctx, cfg.Execution, cfg.Revision); err != nil {
		t.Fatal(err)
	}
	host := &hostedRuns{app: app}
	for _, mode := range []string{"", "default", "project"} {
		_, err := host.Start(ctx, worker.SharedRunInput{WorkspaceID: ws.ID, Runtime: "modu", Prompt: "inspect", WorktreeMode: mode, Branch: "other"})
		if errorCode(err) != "task_read_only" {
			t.Fatalf("mode %q: expected read-only branch rejection, got %v", mode, err)
		}
	}
	if got := strings.TrimSpace(runGitTestCommand(t, root, "branch", "--show-current")); got != "main" {
		t.Fatalf("changed branch to %s", got)
	}
	input := CreateTaskInput{WorkspaceID: ws.ID, WorkflowID: directAgentWorkflowID, Harness: "modu", Title: "inspect", Prompt: "inspect", Branch: "main"}
	task, err := app.CreateTask(ctx, input)
	if err != nil || task.Sandbox != "read-only" {
		t.Fatalf("read-only on the current branch: %q, %v", task.Sandbox, err)
	}
	input.Sandbox, input.Branch, input.WorktreeMode = "workspace-write", "other", "new"
	if _, err := app.CreateTask(ctx, input); errorCode(err) != "worktree_invalid" {
		t.Fatalf("conflicting worktree and branch selection: %v", err)
	}
	if got := strings.TrimSpace(runGitTestCommand(t, root, "branch", "--show-current")); got != "main" {
		t.Fatalf("invalid selection changed branch to %s", got)
	}
	input.WorktreeMode = "project"
	task, err = app.CreateTask(ctx, input)
	if err != nil || task.Sandbox != "workspace-write" {
		t.Fatalf("explicit session access: %q, %v", task.Sandbox, err)
	}
	if got := strings.TrimSpace(runGitTestCommand(t, root, "branch", "--show-current")); got != "other" {
		t.Fatalf("branch = %s", got)
	}
}

func TestHostedRunWatchStreamsOnlyProse(t *testing.T) {
	frames := runstream.NewHub()
	h := &hostedRuns{app: &Service{runStreams: frames}}
	changed, text := make(chan struct{}, 1), make(chan agentrun.Event, 1)
	defer h.WatchRun("run", changed, text)()
	for _, kind := range []agentrun.EventKind{agentrun.KindReasoning, agentrun.KindMessage} {
		frame := runstream.Frame{RunID: "run", StepRunID: "step", Event: agentrun.Event{
			Kind: kind, StreamID: "agy-" + string(kind) + "-1", Phase: agentrun.StreamDelta, Revision: 1, Text: "增量", Raw: "provider data"}}
		frames.Publish(frame)
		select {
		case e := <-text:
			if e.Kind != kind || e.StreamID != "step:"+frame.StreamID || e.Revision != 1 || e.Text != "增量" || e.Raw != "" || len(changed) != 0 {
				t.Fatalf("unexpected prose update: %+v", e)
			}
		default:
			t.Fatal("missing live text")
		}
	}
	frames.Publish(runstream.Frame{RunID: "run", Event: agentrun.Event{Kind: agentrun.KindToolResult, Phase: agentrun.StreamDelta, Text: "tool"}})
	if len(changed) != 1 || len(text) != 0 {
		t.Fatal("tool bypassed phone projection")
	}
	<-changed
	text <- agentrun.Event{}
	frames.Publish(runstream.Frame{RunID: "run", Event: agentrun.Event{Kind: agentrun.KindMessage, Phase: agentrun.StreamDelta, Text: "missed"}})
	if len(changed) != 1 {
		t.Fatal("slow subscriber did not request fresh page")
	}
}
