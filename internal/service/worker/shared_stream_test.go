package worker

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type streamFixture struct {
	SharedRuns
	stopped chan struct{}
}

func (f streamFixture) CheckRunAccess(context.Context, string) error { return nil }
func (f streamFixture) WatchRun(string, chan<- struct{}, chan<- agentrun.Event) func() {
	return func() { close(f.stopped) }
}
func (f streamFixture) Get(_ context.Context, id string, _ TranscriptWindow) (SharedRun, error) {
	return SharedRun{ID: id, Status: "running"}, nil
}

func TestSharedRunStreamLifecycle(t *testing.T) {
	for _, mode := range []string{"cancel", "shutdown", "token", "pin", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			s := NewServer("test", "Desktop", "token", nil, fakeEngine{}, 1)
			f := streamFixture{stopped: make(chan struct{})}
			if mode != "legacy" {
				s.SetSharedRuns(f)
			}
			s.EnablePairing("PAIR1234", time.Now().Add(time.Minute), false)
			server := httptest.NewTLSServer(s.Handler())
			defer server.Close()
			c := NewClient()
			paired, err := c.Pair(ctx, server.URL, "PAIR1234")
			if err != nil {
				t.Fatal(err)
			}
			cfg := Config{BaseURL: server.URL, Token: paired.Token, ServerCertificateSHA256: paired.ServerCertificateSHA256}
			if mode == "pin" {
				cfg.ServerCertificateSHA256 = strings.Repeat("0", 64)
			}
			if mode == "token" {
				cfg.Token = "invalid"
			}
			received := false
			err = c.WatchSharedRun(ctx, cfg, "run", func(v SharedRun) {
				received = true
				switch mode {
				case "cancel":
					cancel()
				case "shutdown":
					s.CloseRunStreams()
				default:
					t.Fatal("unexpected snapshot")
				}
			})
			if err == nil || errors.Is(ctx.Err(), context.DeadlineExceeded) {
				t.Fatalf("stream did not stop promptly: %v", err)
			}
			switch mode {
			case "cancel", "shutdown":
				if !received {
					t.Fatalf("missing initial snapshot: %v", err)
				}
				select {
				case <-f.stopped:
				case <-time.After(time.Second):
					t.Fatal("subscription leaked")
				}
			case "token", "legacy":
				var remote RemoteError
				want := "worker_unauthorized"
				if mode == "legacy" {
					want = "worker_unsupported"
				}
				if !errors.As(err, &remote) || remote.Code != want {
					t.Fatalf("expected %s: %v", want, err)
				}
			case "pin":
				if !strings.Contains(err.Error(), "fingerprint") {
					t.Fatalf("incorrect certificate error: %v", err)
				}
			}
		})
	}
}
