package mobile

import (
	"context"
	"testing"
	"time"

	"github.com/dyike/keel/ui/kit"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
)

func TestReconnectAfterNetworkFailure(t *testing.T) {
	for _, page := range []screen{inbox, conversation} {
		a := &client{page: page, device: worker.Info{ID: "pc"}, draft: "未发送"}
		offline := worker.RemoteError{Code: "worker_unavailable"}
		for i := 1; i <= 4; i++ {
			if a.poll != nil {
				a.poll.Stop()
				a.poll = nil
			}
			changed := a.syncFailed(offline)
			if a.poll == nil || changed != (page == inbox && i == 1 || page == conversation && i == 2) {
				t.Fatalf("page %v failure %d changed=%v", page, i, changed)
			}
		}
		if a.problem != reconnectNotice || a.stale != (page == conversation) {
			t.Fatal("missing offline state")
		}
		a.poll.Stop()
		a.syncRecovered()
		if a.problem != "" || a.stale || a.pollFailures != 0 || a.draft != "未发送" {
			t.Fatal("recovery cleared draft or left a warning")
		}
	}
}

func TestReconnectStopsOnDeniedAccess(t *testing.T) {
	a := &client{page: inbox}
	a.syncFailed(worker.RemoteError{Code: "worker_unauthorized"})
	if a.poll != nil || a.problem == "" || a.problem == reconnectNotice {
		t.Fatal("unexpected retry on revoked pairing")
	}
}

func TestResumeSyncOnlyOnReturn(t *testing.T) {
	a := &client{page: inbox, device: worker.Info{ID: "pc"}}
	a.setForeground(true)
	a.setForeground(false)
	if a.poll != nil {
		t.Fatal("unexpected background read")
	}
	a.setForeground(true)
	if a.poll == nil {
		t.Fatal("missing resume read")
	}
	timer := a.poll
	a.setForeground(true)
	if a.poll != timer {
		t.Fatal("duplicate resume read")
	}
	a.navigate(pairing)
	if a.poll != nil {
		t.Fatal("retry not cancelled on navigation")
	}
}

func TestRunStreamStopsOnBackgroundAndFallsBack(t *testing.T) {
	a := &client{page: conversation, device: worker.Info{ID: "pc"}}
	a.run.Status = "running"
	a.run.Shared = true
	a.run.WorkerID = "pc"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.stopStream = cancel
	a.followRun()
	if a.poll != nil {
		t.Fatal("polling while stream connected")
	}
	a.setForeground(false)
	if ctx.Err() == nil || a.stopStream != nil {
		t.Fatal("socket retained in background")
	}
	a.unfocused = false
	a.service = &mobile.Service{}
	a.streamRetry = time.Now().Add(time.Minute)
	a.followRun()
	defer a.stopPoll()
	if a.poll == nil || a.stopStream != nil {
		t.Fatal("missing HTTPS fallback")
	}
}

func TestInboxAutoPollIntervalAndLiveStatusMirror(t *testing.T) {
	now := time.Now()
	a := &client{
		page:   inbox,
		device: worker.Info{ID: "pc"},
		host: mobile.HostSnapshot{
			Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}},
			Runtimes: map[string]bool{"codex": true},
			Runs: []mobile.RunView{
				{ID: "r1", ConversationID: "c1", WorkspaceID: "p1", Title: "任务一", Status: "running", UpdatedAt: now},
			},
		},
	}
	if got := a.inboxPollInterval(); got != 3*time.Second {
		t.Fatalf("running inbox poll interval = %v, want 3s", got)
	}
	if !sameHostSnapshot(a.host, a.host) {
		t.Fatal("identical host snapshots should compare equal")
	}

	next := a.host
	next.Runs = append([]mobile.RunView(nil), a.host.Runs...)
	next.Runs[0].Status = "succeeded"
	if sameHostSnapshot(a.host, next) {
		t.Fatal("status transition running -> succeeded must invalidate host snapshot")
	}

	// Backgrounding must stop pending inbox poll timers; returning resumes them.
	a.scheduleSync(time.Minute)
	a.setForeground(false)
	if a.poll != nil {
		t.Fatal("inbox poll timer should stop when backgrounded")
	}
	a.setForeground(true)
	if a.poll == nil {
		t.Fatal("inbox poll timer should resume immediately on foreground")
	}
	a.stopPoll()

	// show(view) must mirror live conversation completion back into a.host.Runs immediately.
	a.page = conversation
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	updated := a.host.Runs[0]
	updated.Status = "succeeded"
	updated.UpdatedAt = now.Add(time.Minute)
	a.show(updated)
	if got := a.host.Runs[0].Status; got != "succeeded" {
		t.Fatalf("host.Runs[0].Status = %q, want succeeded", got)
	}
	if got := a.inboxPollInterval(); got != 8*time.Second {
		t.Fatalf("idle inbox poll interval = %v, want 8s", got)
	}
}
