package mobile

import (
	"context"
	"testing"
	"time"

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
