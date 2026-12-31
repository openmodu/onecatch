package teamrun

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openmodu/onecatch/internal/domain/harnesses"
	"github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type scripted func(agentrun.Request, agentrun.Sink) agentrun.Result

func (f scripted) Run(_ context.Context, req agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
	return f(req, sink), nil
}

func prepare(t *testing.T, q *Queue, title string) string {
	t.Helper()
	id, err := q.Prepare(team.Job{ID: "job", Title: title, Prompt: title, WorkspaceID: "project", WorkflowID: "team_lead", Sandbox: "workspace-write"}, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestQueueRecoveryAndSingleConsumer(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	starts := make(chan string, 4)
	release := make(chan struct{})
	engine := scripted(func(req agentrun.Request, _ agentrun.Sink) agentrun.Result {
		starts <- req.RunID
		<-release
		return agentrun.Result{Succeeded: true, FinalMessage: `{"verdict":"pass","summary":"done"}`}
	})
	paused := New(ctx, root, engine, func(int) int { return 0 })
	first, second := prepare(t, paused, "first"), prepare(t, paused, "second")
	for _, id := range []string{first, second} {
		if err := paused.Enqueue(ctx, id, "", false); err != nil {
			t.Fatal(err)
		}
	}
	paused.Close()
	one := func(int) int { return 1 }
	a, b := New(ctx, root, engine, one), New(ctx, root, engine, one)
	defer a.Close()
	defer b.Close()
	defer close(release)
	for _, want := range []string{first, second} {
		if err := a.Pump(ctx); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-starts:
			if got != want {
				t.Fatalf("got %s want %s", got, want)
			}
		case <-time.After(time.Second):
			t.Fatal("queue stalled")
		}
		if err := b.Pump(ctx); err != nil {
			t.Fatal(err)
		}
		if current, _ := b.Read(want); current.Attempt != 1 || current.Status != "running" {
			t.Fatalf("live lease reclaimed: %+v", current)
		}
		if want == first {
			if s, _ := b.Read(second); s.Status != "queued" {
				t.Fatal("capacity ignored")
			}
		}
		release <- struct{}{}
		a.wg.Wait()
	}
	if len(starts) != 0 {
		t.Fatal("duplicate dispatch")
	}
}

func TestInterruptedSessionNeverReplays(t *testing.T) {
	q := New(context.Background(), t.TempDir(), nil, nil)
	id := prepare(t, q, "interrupted")
	s, _ := q.Read(id)
	s.Status = "running"
	if err := q.save(s); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(q.root+"/pending", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(q.marker(id), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := q.Pump(context.Background()); err != nil {
		t.Fatal(err)
	}
	s, _ = q.Read(id)
	if s.Status != "failed" || len(s.Pending) != 0 {
		t.Fatal("orphaned job not stopped")
	}
}

func TestTeamDecisionsAndLogIsolation(t *testing.T) {
	ctx := context.Background()
	engine := scripted(func(req agentrun.Request, sink agentrun.Sink) agentrun.Result {
		sink(agentrun.Event{Kind: agentrun.KindUserInputResolved, UserInput: &agentrun.UserInputRequest{}, UserInputResponse: &agentrun.UserInputResponse{Answers: map[string]string{"secret": "do-not-store"}}})
		return agentrun.Result{Succeeded: true, SessionID: "own", FinalMessage: `{"verdict":"ask_human","summary":"Proceed?","team":{"options":["yes","no"]}}`}
	})
	q := New(ctx, t.TempDir(), engine, nil)
	id := prepare(t, q, "decision")
	if err := q.Enqueue(ctx, id, "", false); err != nil {
		t.Fatal(err)
	}
	q.Close()
	s, _ := q.Read(id)
	if s.Status != "paused" || len(s.Reports) != 1 || s.Reports[0].RunID != id || len(s.Reports[0].Report.Options) != 2 {
		t.Fatalf("decision lost: %+v", s)
	}
	records, n, err := q.Records(id, 0)
	if err != nil || len(records) != 3 || !records[0].Owner {
		t.Fatalf("records=%+v err=%v", records, err)
	}
	if more, next, err := q.Records(id, n); err != nil || len(more) != 0 || n != next {
		t.Fatal("offset replayed history")
	}
	base, _, err := q.sessionBase(id)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(base + ".jsonl")
	if err != nil || strings.Contains(string(data), "do-not-store") {
		t.Fatal("unsafe input persisted")
	}
}

func TestResumeRoutineAcrossDispatches(t *testing.T) {
	for _, h := range harnesses.Catalog() {
		if h.CanResume {
			t.Run(h.ID, func(t *testing.T) { testResumeRoutineAcrossDispatches(t, h.ID) })
		}
	}
}

func testResumeRoutineAcrossDispatches(t *testing.T, harness string) {
	root := t.TempDir()
	q := New(context.Background(), root, nil, nil)
	defer q.Close()
	j := team.Job{ID: "job1", Title: "rule", Prompt: "check", WorkspaceID: team.RoutineWorkspace, WorkflowID: "single_agent", Sandbox: "read-only", Harness: harness, Model: "initial", RoutineTask: "T-1", Source: "routine:check"}
	id, err := q.Prepare(j, root, false)
	if err != nil {
		t.Fatal(err)
	}
	prev, err := q.Read(id)
	if err != nil {
		t.Fatal(err)
	}
	prev.AgentSession = "native"
	prev.Pending = nil
	prev.Status = "completed"
	if err := q.save(prev); err != nil {
		t.Fatal(err)
	}
	j.ID = "job2"
	j.RoutineTask = "T-2"
	j.PreviousTaskID = id
	check := func(j team.Job, want string) {
		t.Helper()
		next, err := q.Prepare(j, root, false)
		if err != nil {
			t.Fatal(err)
		}
		s, err := q.Read(next)
		if err != nil {
			t.Fatal(err)
		}
		s.Attempt = 1
		req, err := s.request(nil)
		if err != nil || next == id || req.ResumeSessionID != want || req.Model != j.Model {
			t.Fatalf("next=%s resume=%q want=%q model=%q want=%q err=%v", next, req.ResumeSessionID, want, req.Model, j.Model, err)
		}
	}
	check(j, "native")
	j.Model = "other"
	check(j, "native")
	j.Model = ""
	check(j, "native")
	for _, mutate := range []func(*team.Job){
		func(j *team.Job) {
			if harness == "agy" {
				j.Harness = "codex"
			} else {
				j.Harness = "agy"
			}
		},
		func(j *team.Job) { j.Sandbox = "workspace-write" },
		func(j *team.Job) { j.WorkspaceID = "other-project" },
		func(j *team.Job) { j.Source = "routine:other" },
	} {
		other := j
		mutate(&other)
		check(other, "")
	}
}

func TestLegacyFlatTeamSession(t *testing.T) {
	root := t.TempDir()
	q := New(context.Background(), root, nil, nil)
	defer q.Close()
	const id = "ts_OLD"
	dir := filepath.Join(root, "team", "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(`{"ID":"ts_OLD","WorkspaceID":"old-project","AgentSession":"previous"}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := q.Read(id)
	if err != nil || s.AgentSession != "previous" {
		t.Fatalf("%+v %v", s, err)
	}
	if err := q.save(s); err != nil {
		t.Fatal(err)
	}
}

func TestTeamSessionPersistsStartedBeforeTurnEnds(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	var got Session
	var readErr error
	var q *Queue
	q = New(ctx, root, scripted(func(req agentrun.Request, sink agentrun.Sink) agentrun.Result {
		sink(agentrun.Event{Kind: agentrun.KindStarted, Text: "started-only"})
		got, readErr = q.Read(req.RunID)
		return agentrun.Result{FinalMessage: "interrupted"}
	}), nil)
	id := prepare(t, q, "first")
	if err := q.Enqueue(ctx, id, "", false); err != nil {
		t.Fatal(err)
	}
	q.Close()
	if readErr != nil || got.Status != "running" || got.AgentSession != "started-only" {
		t.Errorf("running=%s session=%q err=%v", got.Status, got.AgentSession, readErr)
	}
	var resume string
	reopened := New(ctx, root, scripted(func(req agentrun.Request, _ agentrun.Sink) agentrun.Result {
		resume = req.ResumeSessionID
		return agentrun.Result{Succeeded: true, FinalMessage: `{"verdict":"pass","summary":"done"}`}
	}), nil)
	if err := reopened.Enqueue(ctx, id, "continue", false); err != nil {
		t.Fatal(err)
	}
	reopened.Close()
	if resume != "started-only" {
		t.Fatalf("resume=%q", resume)
	}
}

func TestCancelQueuedAndWaitingTeamSessions(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	q := New(ctx, root, nil, func(int) int { return 0 })
	defer q.Close()
	for _, status := range []string{"ready", "queued", "paused", "waiting", "delegated", "cancelling"} {
		t.Run(status, func(t *testing.T) {
			id := prepare(t, q, status)
			if status != "ready" {
				if err := q.Enqueue(ctx, id, "", false); err != nil {
					t.Fatal(err)
				}
			}
			s, err := q.Read(id)
			if err != nil {
				t.Fatal(err)
			}
			s.Status = status
			s.Reports = []team.ReportEvent{{Key: "old"}}
			if err := q.save(s); err != nil {
				t.Fatal(err)
			}
			if err := q.Cancel(ctx, id, 1); err == nil {
				t.Fatal("accepted a stale turn")
			}
			if err := q.Cancel(ctx, id, 0); err != nil {
				t.Fatal(err)
			}
			// A shutdown during cancellation must not become a failed task
			// eligible for automatic repair on reopening the queue.
			reopened := New(ctx, root, nil, nil)
			defer reopened.Close()
			if err := reopened.Pump(ctx); err != nil {
				t.Fatal(err)
			}
			end, err := reopened.Read(id)
			if err != nil || end.Status != "cancelled" || len(end.Pending) != 0 || len(end.Reports) != 0 || end.Attempt != 0 {
				t.Fatalf("cancelled session: %+v, %v", end, err)
			}
			if _, err := os.Stat(q.marker(id)); !os.IsNotExist(err) {
				t.Fatalf("pending marker remains: %v", err)
			}
		})
	}
}

func TestTeamFullAccessRespectsReadOnlyPolicies(t *testing.T) {
	for _, policy := range Policies() {
		s := Session{Policy: policy.ID, Sandbox: "full", Pending: []Turn{{Instruction: "check"}}}
		req, err := s.request(nil)
		want := agentrun.SandboxFull
		if policy.ReadOnly {
			want = agentrun.SandboxReadOnly
		}
		if err != nil || req.Sandbox != want {
			t.Fatalf("%s: sandbox=%q err=%v", policy.ID, req.Sandbox, err)
		}
	}
}
