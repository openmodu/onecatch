package teamrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type dshEngine func(agentrun.Request, agentrun.Sink) (agentrun.Result, error)

func (f dshEngine) Run(_ context.Context, req agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
	return f(req, sink)
}

func dshFixture(t *testing.T, q *Queue) Session {
	t.Helper()
	id := prepare(t, q, "巡检")
	s, err := q.Read(id)
	if err != nil {
		t.Fatal(err)
	}
	s.Harness, s.Policy, s.Sandbox = "dsh", "team_chief_of_staff", "read-only"
	s.AgentSession, s.Status, s.Attempt = "prior", "delegated", 7
	s.Pending = nil
	if err := q.save(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDshResumeAfterLeaseRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	ctx, root := t.Context(), t.TempDir()
	stub := filepath.Join(root, "dsh")
	if err := os.WriteFile(stub, []byte(`#!/bin/sh
while IFS= read -r frame; do
 echo "$frame" >> frames
 case "$frame" in
 *'"method":"initialize"'*) echo '{"id":1,"result":{"protocolVersion":1}}';;
 *'"method":"session/resume"'*)
   if [ -e held ]; then echo '{"id":2,"error":{"data":{"details":"session is already owned by an active write handle"}}}'
   else echo '{"id":2,"result":{"sessionId":"prior"}}'; fi;;
 *'"method":"session/prompt"'*) echo '{"id":3,"result":{"stopReason":"end_turn"}}';;
 *) exit 1;;
 esac
done
`), 0700); err != nil {
		t.Fatal(err)
	}
	runner := agentrun.NewDshRunner(stub)
	engine := dshEngine(func(r agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
		r.Environment = []string{"HOME=" + root}
		result, err := runner.Run(ctx, r, sink)
		if err == nil && result.Succeeded {
			result.FinalMessage = `{"verdict":"pass","summary":"汇总完成"}`
		}
		return result, err
	})
	q := New(ctx, root, engine, nil)
	s := dshFixture(t, q)
	held := filepath.Join(s.Path, "held")
	if err := os.WriteFile(held, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := q.EnqueueSystem(ctx, s.ID, "汇总子任务", false); err != nil {
		t.Fatal(err)
	}
	q.Close()
	s, err := q.Read(s.ID)
	if err != nil || s.Status != "queued" || s.DshResume == nil || s.DshResume.Count != 1 || s.Attempt != 8 || len(s.Pending) != 1 || len(s.WaitingTurns()) != 0 || s.PendingID(0) != "" {
		t.Fatalf("rejection consumed the turn: %+v %v", s, err)
	}
	// A second process can take over. New messages must not bypass backoff.
	q = New(ctx, root, engine, nil)
	defer q.Close()
	if err := q.Enqueue(ctx, s.ID, "下一条", false); err != nil {
		t.Fatal(err)
	}
	q.wg.Wait()
	s, err = q.Read(s.ID)
	if err != nil || s.DshResume == nil || s.DshResume.Count != 1 || len(s.WaitingTurns()) != 1 || s.WaitingTurns()[0].Instruction != "下一条" {
		t.Fatalf("backoff bypassed: %+v %v", s, err)
	}
	if err := os.Remove(held); err != nil {
		t.Fatal(err)
	}
	s.DshResume.Next = time.Now().Add(-time.Second)
	if err := q.save(s); err != nil {
		t.Fatal(err)
	}
	if err := q.Pump(ctx); err != nil {
		t.Fatal(err)
	}
	q.wg.Wait()
	s, err = q.Read(s.ID)
	if err != nil || s.Status != "queued" || s.Summary != "汇总完成" || s.AgentSession != "prior" || s.Attempt != 8 || s.DshResume != nil || len(s.Pending) != 1 || s.Pending[0].Instruction != "下一条" || len(s.History) != 2 {
		t.Fatalf("bad recovery: %+v %v", s, err)
	}
	records, _, err := q.Records(s.ID, 0)
	if err != nil || len(records) != 4 || !records[0].Owner || records[1].Event.Kind != agentrun.KindStarted || records[2].Event.Kind != agentrun.KindResult || records[3].Owner || records[3].Turn != 8 {
		t.Fatalf("duplicated log: %+v %v", records, err)
	}
	raw, err := os.ReadFile(filepath.Join(s.Path, "frames"))
	if err != nil || strings.Count(string(raw), "session/resume") != 2 || strings.Count(string(raw), "session/prompt") != 1 || strings.Contains(string(raw), "session/new") || strings.Count(string(raw), `"sessionId":"prior"`) != 3 {
		t.Fatalf("unexpected ACP delivery: %s %v", raw, err)
	}
}

func TestDshResumeStopsAndRetriesManually(t *testing.T) {
	ctx := t.Context()
	calls := 0
	q := New(ctx, t.TempDir(), dshEngine(func(req agentrun.Request, _ agentrun.Sink) (agentrun.Result, error) {
		calls++
		if req.ResumeSessionID != "prior" || req.Sandbox != agentrun.SandboxReadOnly || req.StepRunID != req.RunID+"-8" || len(req.LocalImages) != 1 || req.LocalImages[0] != "a.png" {
			t.Errorf("changed request: %+v", req)
		}
		if calls <= len(dshResumeDelays)+1 {
			return agentrun.Result{}, agentrun.ErrDshSessionBusy
		}
		return agentrun.Result{Succeeded: true, FinalMessage: `{"verdict":"pass","summary":"done"}`}, nil
	}), nil)
	defer q.Close()
	s := dshFixture(t, q)
	if err := q.EnqueueWithAttachments(ctx, s.ID, "查看附件", []string{"a.png"}, false); err != nil {
		t.Fatal(err)
	}
	q.wg.Wait()
	for i, delay := range dshResumeDelays {
		s, err := q.Read(s.ID)
		if err != nil || s.DshResume == nil || s.DshResume.Count != i+1 || s.DshResume.Next.Sub(s.Updated) < delay-time.Second || s.PendingID(0) != "" {
			t.Fatalf("retry %d: %+v %v", i, s, err)
		}
		s.DshResume.Next = time.Time{}
		if err := q.save(s); err != nil {
			t.Fatal(err)
		}
		if err := q.Pump(ctx); err != nil {
			t.Fatal(err)
		}
		q.wg.Wait()
	}
	s, err := q.Read(s.ID)
	if err != nil || !s.CanRetryDsh() || s.Status != "paused" || len(s.Pending) != 1 {
		t.Fatalf("not paused: %+v %v", s, err)
	}
	if q.Enqueue(ctx, s.ID, "插队", false) == nil || q.RetryDsh(ctx, s.ID, 7) == nil {
		t.Fatal("accepted stale retry or bypassed blocked instruction")
	}
	if err := q.RetryDsh(ctx, s.ID, 8); err != nil {
		t.Fatal(err)
	}
	if q.RetryDsh(ctx, s.ID, 8) == nil {
		t.Fatal("duplicate retry")
	}
	q.wg.Wait()
	s, err = q.Read(s.ID)
	if err != nil || s.Status != "completed" || s.DshResume != nil || len(s.Pending) != 0 || s.Attempt != 8 {
		t.Fatalf("failed manual retry: %+v %v", s, err)
	}
}

func TestDshResumeSafety(t *testing.T) {
	for _, tc := range []string{"cancel", "crash", "started", "untyped", "other"} {
		t.Run(tc, func(t *testing.T) {
			ctx := t.Context()
			q := New(ctx, t.TempDir(), dshEngine(func(r agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
				if tc == "started" {
					sink(agentrun.Event{Kind: agentrun.KindStarted, Text: r.ResumeSessionID})
				}
				if tc == "untyped" {
					return agentrun.Result{}, errors.New("session is already owned by an active write handle")
				}
				return agentrun.Result{}, agentrun.ErrDshSessionBusy
			}), nil)
			defer q.Close()
			s := dshFixture(t, q)
			if tc == "other" {
				s.Harness = "agy"
				if err := q.save(s); err != nil {
					t.Fatal(err)
				}
			}
			if err := q.EnqueueSystem(ctx, s.ID, "汇总", false); err != nil {
				t.Fatal(err)
			}
			q.wg.Wait()
			want := "failed"
			switch tc {
			case "cancel":
				want = "cancelled"
				if err := q.Cancel(ctx, s.ID, 8); err != nil {
					t.Fatal(err)
				}
			case "crash":
				s, _ = q.Read(s.ID)
				s.Status = "running"
				if err := q.save(s); err != nil {
					t.Fatal(err)
				}
			}
			if err := q.Pump(ctx); err != nil {
				t.Fatal(err)
			}
			q.wg.Wait()
			s, err := q.Read(s.ID)
			if err != nil || s.Status != want || s.DshResume != nil || len(s.Pending) != 0 || s.CanRetryDsh() {
				t.Fatalf("unsafe retry: %+v %v", s, err)
			}
		})
	}
}

func TestLegacyDshRetryRequiresUndeliveredTurn(t *testing.T) {
	for _, tc := range []string{"busy", "partial", "delivered", "other-id"} {
		t.Run(tc, func(t *testing.T) {
			ctx := t.Context()
			q := New(ctx, t.TempDir(), nil, func(int) int { return 0 })
			defer q.Close()
			s := dshFixture(t, q)
			s.Status, s.Summary, s.Attempt = "failed", fmt.Sprintf("%s: prior", agentrun.ErrDshSessionBusy), 8
			if tc == "other-id" {
				s.AgentSession = "different"
			}
			s.Pending = []Turn{{Instruction: "later"}}
			s.History = []team.FeedItem{{ID: "turn/" + s.ID + "/8", Kind: "owner", Text: "汇总"}, {ID: "result/" + s.ID + "/8", Kind: "result", Text: s.Summary}}
			if err := q.save(s); err != nil {
				t.Fatal(err)
			}
			base, _, _ := q.sessionBase(s.ID)
			record := Record{Turn: 8, Owner: true, Event: agentrun.Event{Kind: agentrun.KindMessage, Text: "汇总", Attachments: []string{"image"}}}
			line, _ := json.Marshal(record)
			log := string(line) + "\n"
			if tc == "partial" {
				log += "{"
			}
			if tc == "delivered" {
				record.Owner = false
				record.Event.Kind = agentrun.KindStarted
				line, _ = json.Marshal(record)
				log += string(line) + "\n"
			}
			if err := os.WriteFile(base+".jsonl", []byte(log), 0600); err != nil {
				t.Fatal(err)
			}
			err := q.RetryDsh(ctx, s.ID, 8)
			if tc != "busy" {
				if err == nil {
					t.Fatal("replayed unverified turn")
				}
				return
			}
			if err != nil || q.RetryDsh(ctx, s.ID, 8) == nil {
				t.Fatalf("manual retry: %v", err)
			}
			s, err = q.Read(s.ID)
			if err != nil || s.Status != "queued" || s.DshResume == nil || len(s.History) != 1 || s.History[0].Kind != "owner" || len(s.Pending) != 2 || s.Pending[0].Instruction != "汇总" || s.Pending[0].Attachments[0] != "image" || s.Pending[0].Override || s.Pending[1].Instruction != "later" {
				t.Fatalf("bad legacy recovery: %+v %v", s, err)
			}
		})
	}
}
