package mobile

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type testDesktop struct{ worker.SharedRuns }

func (testDesktop) List(context.Context, string) (worker.SharedRunPage, error) {
	return worker.SharedRunPage{Items: []RunView{{ID: "run", WorkspaceID: "project", Status: "running"}}}, nil
}
func (testDesktop) Get(_ context.Context, id string, w worker.TranscriptWindow) (RunView, error) {
	return RunView{ID: id, WorkspaceID: "project", Status: "running", Events: []agentrun.Event{{Kind: agentrun.KindMessage, Text: "hello"}}}, nil
}
func (testDesktop) Start(_ context.Context, in worker.SharedRunInput) (RunView, error) {
	return RunView{ID: "new", WorkspaceID: in.WorkspaceID, Prompt: in.Prompt, Status: "running"}, nil
}
func (testDesktop) Queue(_ context.Context, id, prompt string) ([]worker.QueuedInstruction, error) {
	return []worker.QueuedInstruction{{ID: id, Text: prompt}}, nil
}
func (testDesktop) EditQueued(_ context.Context, _, instructionID, prompt string) ([]worker.QueuedInstruction, error) {
	return []worker.QueuedInstruction{{ID: instructionID, Text: prompt}}, nil
}
func (testDesktop) Dequeue(_ context.Context, _, _ string) ([]worker.QueuedInstruction, error) {
	return []worker.QueuedInstruction{}, nil
}
func (testDesktop) RespondUserInput(_ context.Context, id, request string, response agentrun.UserInputResponse) error {
	return nil
}

func (testDesktop) RespondPermission(_ context.Context, id, request, decision string) error {
	if id != "run" || request != "req" || decision != "deny" {
		return fmt.Errorf("wrong decision: %s %s %s", id, request, decision)
	}
	return nil
}
func (testDesktop) Interrupt(_ context.Context, id string) error {
	if id != "run" {
		return fmt.Errorf("wrong run: %s", id)
	}
	return nil
}

func TestPairedHostSnapshotAndControls(t *testing.T) {
	ctx := context.Background()
	server := worker.NewServer("desktop", "Desktop", "secret", nil, &mobileTestEngine{}, 1)
	server.SetSharedWorkspaces([]worker.SharedWorkspace{{Mapping: worker.WorkspaceMapping{ID: "project", Path: t.TempDir()}}})
	server.SetSharedRuns(testDesktop{})
	server.EnablePairing("ABCD2345", time.Now().Add(time.Minute), false)
	tls := httptest.NewTLSServer(server.Handler())
	defer tls.Close()
	s, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	paired, err := s.PairWorker(ctx, tls.URL, "ABCD2345")
	if err != nil || paired.ServerCertificateSHA256 == "" {
		t.Fatalf("pair: %v", err)
	}
	s.runs["other"] = &runState{view: RunView{ID: "other", WorkerID: "another", Shared: true}}
	host, err := s.RefreshHost(ctx, paired.ID)
	if err != nil || len(host.Projects) != 1 || len(host.Runs) != 1 || host.Runs[0].ID != "run" || !host.Runtimes["codex"] {
		t.Fatalf("snapshot: %+v %v", host, err)
	}
	run, err := s.GetRun("run")
	if err != nil || len(run.Events) != 1 || run.Events[0].Text != "hello" {
		t.Fatalf("read: %+v %v", run, err)
	}
	queue, err := s.QueueFollowUp("run", "review")
	if err != nil || len(queue) != 1 || queue[0].Text != "review" {
		t.Fatalf("queue: %+v %v", queue, err)
	}
	edited, err := s.EditFollowUp("run", queue[0].ID, "review updated")
	if err != nil || len(edited) != 1 || edited[0].Text != "review updated" {
		t.Fatalf("edit queue: %+v %v", edited, err)
	}
	if err := s.RespondPermission(ctx, PermissionDecisionInput{RunID: "run", RequestID: "req", Decision: "deny"}); err != nil {
		t.Fatal(err)
	}
	if err := s.InterruptRun(ctx, "run"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartRun(ctx, StartRunInput{WorkerID: paired.ID, WorkspaceID: "project", Runtime: "codex", Prompt: "inspect", Sandbox: "read-only"}); err == nil {
		t.Fatal("legacy host silently ignored read-only")
	}
	started, err := s.StartRun(ctx, StartRunInput{WorkerID: paired.ID, WorkspaceID: "project", Runtime: "codex", Prompt: "start"})
	if err != nil || started.ID != "new" || started.Prompt != "start" {
		t.Fatalf("start: %+v %v", started, err)
	}
	tls.Close()
	offline, err := s.RefreshHost(ctx, paired.ID)
	if err == nil || len(offline.Runs) != 2 {
		t.Fatalf("offline: %+v %v", offline, err)
	}
}

func TestEditFollowUpFallsBackOnLegacyHTTP405(t *testing.T) {
	ctx := context.Background()
	server := worker.NewServer("desktop", "Desktop", "secret", nil, &mobileTestEngine{}, 1)
	server.SetSharedWorkspaces([]worker.SharedWorkspace{{Mapping: worker.WorkspaceMapping{ID: "project", Path: t.TempDir()}}})
	server.SetSharedRuns(testDesktop{})
	server.EnablePairing("ABCD2345", time.Now().Add(time.Minute), false)
	base := server.Handler()
	// Older desktop hosts only register DELETE (not PATCH) on /v1/shared-runs/{runID}/queue/{instructionID},
	// so Go's ServeMux answers PATCH with HTTP 405 Method Not Allowed.
	legacy := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		base.ServeHTTP(w, r)
	})
	tls := httptest.NewTLSServer(legacy)
	defer tls.Close()

	s, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	paired, err := s.PairWorker(ctx, tls.URL, "ABCD2345")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RefreshHost(ctx, paired.ID); err != nil {
		t.Fatal(err)
	}
	queue, err := s.QueueFollowUp("run", "old prompt")
	if err != nil || len(queue) != 1 {
		t.Fatalf("queue: %+v %v", queue, err)
	}
	edited, err := s.EditFollowUp("run", queue[0].ID, "new prompt")
	if err != nil || len(edited) != 1 || edited[0].Text != "new prompt" {
		t.Fatalf("EditFollowUp fallback on HTTP 405 failed: %+v %v", edited, err)
	}
}

func TestPairedHostAfterRestart(t *testing.T) {
	ctx := context.Background()
	server := worker.NewServer("desktop", "Desktop", "secret", nil, &mobileTestEngine{}, 1)
	server.SetSharedWorkspaces([]worker.SharedWorkspace{{Mapping: worker.WorkspaceMapping{ID: "project", Path: t.TempDir()}}})
	server.SetSharedRuns(testDesktop{})
	server.EnablePairing("ABCD2345", time.Now().Add(time.Minute), false)
	tls := httptest.NewTLSServer(server.Handler())
	defer tls.Close()
	root := t.TempDir()
	s, err := NewService(root)
	if err != nil {
		t.Fatal(err)
	}
	paired, err := s.PairWorker(ctx, tls.URL, "ABCD2345")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.RefreshHost(ctx, paired.ID); err != nil {
		t.Fatal(err)
	}
	s.Close()
	restarted, err := NewService(root)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	devices, err := restarted.ListWorkers(ctx)
	if err != nil || len(devices) != 1 || devices[0].ID != paired.ID || !devices[0].HasToken {
		t.Fatalf("missing pairing after restart: %v", err)
	}
	cached := restarted.CachedHostRuns(paired.ID)
	if len(cached) != 1 || cached[0].ID != "run" || len(restarted.CachedHostRuns("another")) != 0 {
		t.Fatal("wrong cached runs after restart")
	}
	host, err := restarted.RefreshHost(ctx, paired.ID)
	if err != nil || len(host.Projects) != 1 {
		t.Fatalf("reconnect: %v", err)
	}
}
