package desktop

import (
	"context"
	"testing"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type stoppingTeamEngine struct {
	started  chan agentrun.Request
	stopping chan string
	release  chan struct{}
}

func (e *stoppingTeamEngine) Run(ctx context.Context, req agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
	sink(agentrun.Event{Kind: agentrun.KindStarted, Text: "thread-" + req.RunID})
	e.started <- req
	select {
	case <-ctx.Done():
		e.stopping <- req.RunID
		<-e.release
	case <-e.release:
	}
	// A late success must not overwrite an accepted cancellation.
	return agentrun.Result{Succeeded: true, FinalMessage: "late result"}, nil
}

func TestTeamCancelFromPhone(t *testing.T) {
	for _, daemon := range []bool{false, true} {
		name := "desktop"
		if daemon {
			name = "daemon"
		}
		t.Run(name, func(t *testing.T) {
			a, _ := newStorageTestApp(t)
			ctx := t.Context()
			if err := a.InitializeSettings(ctx); err != nil {
				t.Fatal(err)
			}
			w, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			engine := &stoppingTeamEngine{make(chan agentrun.Request, 4), make(chan string, 4), make(chan struct{})}
			a.teamQueue = teamrun.New(a.rootCtx, a.DataRoot(), engine, nil)
			release := engine.release
			defer func() {
				if release != nil {
					close(release)
				}
			}()
			host := &hostedTeam{app: a}
			for _, title := range []string{"first", "second"} {
				_, err := a.CreateTeamGoal(ctx, domain.Job{Title: title, Prompt: "check", WorkspaceID: w.ID, WorkflowID: "single_agent", Harness: "codex", Sandbox: "read-only"})
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := a.team.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			start := func() agentrun.Request {
				t.Helper()
				select {
				case req := <-engine.started:
					return req
				case <-time.After(3 * time.Second):
					t.Fatal("missing team execution")
					return agentrun.Request{}
				}
			}
			first, other := start(), start()
			s := waitTeamSession(t, a, first.RunID, "running")
			if err := a.SubmitTeamMessage(ctx, s.ID, "queued"); err != nil {
				t.Fatal(err)
			}
			if daemon {
				// Serve replies from the queue that owns the agent, and use a
				// second queue on the shared store to represent the paired host.
				stop, err := a.ServeTeamReplies(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer stop()
				phone := &Service{store: a.store, teamQueue: teamrun.New(a.rootCtx, a.DataRoot(), nil, nil), runtimes: a.runtimes}
				defer phone.teamQueue.Close()
				phone.initTeam()
				host = &hostedTeam{app: phone}
			}
			input := worker.TeamJobActionInput{Action: "cancel", TaskID: s.ID, Attempt: &s.Attempt}
			if err := host.JobAction(ctx, s.JobID, worker.TeamJobActionInput{Action: "cancel", TaskID: other.RunID}); err == nil {
				t.Fatal("accepted a stale session")
			}
			if err := host.JobAction(ctx, s.JobID, input); err != nil {
				t.Fatal(err)
			}
			select {
			case id := <-engine.stopping:
				if id != s.ID {
					t.Fatal("stopped unrelated team task")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("execution context was not cancelled")
			}
			waitTeamSession(t, a, s.ID, "cancelling")
			if err := host.JobAction(ctx, s.JobID, worker.TeamJobActionInput{Action: "cancel"}); err != nil {
				t.Fatal(err)
			}
			if err := a.SubmitTeamMessage(ctx, s.ID, "racing"); err == nil {
				t.Fatal("accepted a message while stopping")
			}
			if err := a.tickTeam(ctx); err != nil {
				t.Fatal(err)
			}
			waitTeamSession(t, a, other.RunID, "running")
			close(release)
			release = nil
			ended := waitTeamSession(t, a, s.ID, "cancelled")
			if ended.AgentSession != "thread-"+s.ID || len(ended.Pending) != 0 || ended.Attempt != 1 || len(ended.Reports) != 0 {
				t.Fatalf("lost session or replayed work: %+v", ended)
			}
			waitTeamSession(t, a, other.RunID, "completed")
			if err := a.tickTeam(ctx); err != nil {
				t.Fatal(err)
			}
			state, err := a.TeamSnapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, j := range state.Jobs {
				if j.ID == s.JobID && j.Status != "cancelled" {
					t.Fatalf("scheduler reverted status to %s", j.Status)
				}
			}
			if err := a.SubmitTeamMessage(ctx, s.ID, "resume explicitly"); err != nil {
				t.Fatal(err)
			}
			resumed := start()
			if resumed.ResumeSessionID != ended.AgentSession || resumed.RunID != s.ID || resumed.StepRunID == first.StepRunID {
				t.Fatal("lost native session on resume")
			}
			waitTeamSession(t, a, s.ID, "completed")
		})
	}
}
