package mobile

import (
	"context"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type delayedUsageHost struct {
	worker.Engine
	worker.SharedRuns
	calls   atomic.Int32
	release <-chan struct{}
}

func (*delayedUsageHost) Available(id agentrun.Runtime) bool { return id == "codex" }

func (h *delayedUsageHost) Usage(ctx context.Context, force bool) ([]agentrun.AccountUsage, error) {
	call := h.calls.Add(1)
	used := 11 // Seed the phone cache before restarting.
	if force {
		used = 33
	} else if call > 1 {
		select {
		case <-h.release:
			used = 22
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return []agentrun.AccountUsage{{Runtime: "codex", RateLimits: []agentrun.AccountRateLimit{{
		Primary: &agentrun.AccountRateLimitWindow{UsedPercent: used, WindowDurationMins: 300},
	}}}}, nil
}

func TestPhoneUsageCacheAndManualRefresh(t *testing.T) {
	gate, release := context.WithCancel(t.Context())
	host := &delayedUsageHost{release: gate.Done()}
	server := worker.NewServer("mac", "Mac", "secret", nil, host, 1)
	server.SetSharedRuns(host)
	server.EnablePairing("USAG2345", time.Now().Add(time.Minute), false)
	tls := httptest.NewTLSServer(server.Handler())
	defer tls.Close()
	defer release()

	root := t.TempDir()
	service, err := mobile.NewService(root)
	if err != nil {
		t.Fatal(err)
	}
	device, err := service.PairWorker(t.Context(), tls.URL, "USAG2345")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.AccountUsage(device.ID, false); err != nil {
		t.Fatal(err)
	}
	service.Close()

	service, err = mobile.NewService(root)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	a := &client{page: inbox, device: device, service: service}
	w := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
	wait := func(ready func() bool) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			w.Render()
			if ready() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out after %d calls, checking=%v loading=%v error=%q", host.calls.Load(), a.usageChecking, a.usageLoading, a.usageErr)
	}

	w.Click("用量")
	w.Want("剩余 89%")
	w.WantNot("正在读取用量")
	wait(func() bool { return host.calls.Load() == 2 })
	w.Click("强制刷新全部用量")
	wait(func() bool { return !a.usageChecking })
	w.Want("剩余 67%")

	// The delayed automatic check must not overwrite the manual result.
	gen := a.usageReqGen
	release()
	w.Click("自主团队")
	wait(func() bool { return !a.team.inFlight })
	w.Click("用量")
	w.Want("剩余 67%")
	if a.usageReqGen != gen || host.calls.Load() != 3 {
		t.Fatalf("reopening usage triggered another request: generation=%d, calls=%d", a.usageReqGen, host.calls.Load())
	}
	if items := service.CachedAccountUsage(device.ID); len(items) != 1 || items[0].RateLimits[0].Primary.UsedPercent != 33 {
		t.Fatalf("stale response replaced the phone cache: %+v", items)
	}
}
