package teamrun

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestTeamPendingEditRecallAndClaim(t *testing.T) {
	ctx, root := t.Context(), t.TempDir()
	q := New(ctx, root, nil, func(int) int { return 0 })
	defer q.Close()
	id := prepare(t, q, "initial goal")
	if err := q.Enqueue(ctx, id, "", false); err != nil {
		t.Fatal(err)
	}
	for _, image := range []string{"first.png", "second.png"} {
		if err := q.EnqueueWithAttachments(ctx, id, "same", []string{image}, false); err != nil {
			t.Fatal(err)
		}
	}
	s, err := q.Read(id)
	if err != nil || len(s.Pending) != 3 || s.PendingID(0) != "" || s.PendingID(1) == "" || s.PendingID(1) == s.PendingID(2) {
		t.Fatalf("bad queue: %+v %v", s.Pending, err)
	}
	first, second := s.Pending[1], s.Pending[2]
	edit := PendingChange{ID: second.ID, Original: "same", Text: "edited"}
	if err := q.ChangePending(ctx, id, edit); err != nil {
		t.Fatal(err)
	}
	if err := q.ChangePending(ctx, id, PendingChange{ID: second.ID, Original: "same", Recall: true}); err == nil {
		t.Fatal("stale recall overwrote an edit")
	}
	if err := q.ChangePending(ctx, id, PendingChange{ID: first.ID, Original: "same", Recall: true}); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	starts := make(chan agentrun.Request, 2)
	daemon := New(ctx, root, scripted(func(req agentrun.Request, _ agentrun.Sink) agentrun.Result {
		starts <- req
		if len(req.LocalImages) > 0 {
			<-release
		}
		return agentrun.Result{Succeeded: true, FinalMessage: `{"verdict":"pass","summary":"done"}`}
	}), nil)
	defer daemon.Close()
	defer close(release)
	s, err = daemon.Read(id)
	if err != nil || len(s.Pending) != 2 || s.Pending[1].Instruction != "edited" || s.Pending[1].ID != second.ID || !s.Pending[1].At.Equal(second.At) || s.Pending[1].Attachments[0] != "second.png" {
		t.Fatalf("edit changed metadata or order: %+v %v", s.Pending, err)
	}
	if err := daemon.Pump(ctx); err != nil {
		t.Fatal(err)
	}
	daemon.wg.Wait()
	if req := <-starts; !strings.HasPrefix(req.Prompt, "initial goal") {
		t.Fatal("lost initial goal")
	}
	if err := daemon.Pump(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case req := <-starts:
		if !strings.HasPrefix(req.Prompt, "edited") || req.LocalImages[0] != "second.png" {
			t.Fatal("wrong instruction dispatched")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("pending turn never dispatched")
	}
	edit.Original = "edited"
	if q.ChangePending(ctx, id, edit) == nil {
		t.Fatal("edited an active instruction")
	}
	edit.Recall = true
	if q.ChangePending(ctx, id, edit) == nil {
		t.Fatal("recalled an active instruction")
	}
}

func TestTeamPendingRecallRestoresIdleSession(t *testing.T) {
	ctx := t.Context()
	q := New(ctx, t.TempDir(), nil, func(int) int { return 0 })
	defer q.Close()
	for _, status := range []string{"completed", "paused", "cancelled", "waiting", "failed"} {
		t.Run(status, func(t *testing.T) {
			id := prepare(t, q, status)
			s, _ := q.Read(id)
			s.Pending, s.Status, s.Attempt = nil, status, 2
			if status == "paused" {
				s.Pending = []Turn{{Instruction: "older", At: time.Now().UTC()}}
			}
			if err := q.save(s); err != nil {
				t.Fatal(err)
			}
			if err := q.EnqueueWithAttachments(ctx, id, "resume", nil, false); err != nil {
				t.Fatal(err)
			}
			queued, _ := q.Read(id)
			if err := q.ChangePending(ctx, id, PendingChange{ID: queued.PendingID(0), Original: "resume", Recall: true}); err != nil {
				t.Fatal(err)
			}
			after, err := q.Read(id)
			if err != nil || after.Status != status || len(after.Pending) != len(s.Pending) {
				t.Fatalf("unexpected state: %+v %v", after, err)
			}
			if _, err := os.Stat(q.marker(id)); !os.IsNotExist(err) {
				t.Fatal("pending marker remains")
			}
			if status == "paused" {
				if err := q.ChangePending(ctx, id, PendingChange{ID: queued.PendingID(1), Original: "older", Text: "legacy edit"}); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
