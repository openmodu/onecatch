package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestAccountUsageCachePersistsAndExpiresAfterThirtyMinutes(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC)
	cache := newAccountUsageCache(root)
	cache.now = func() time.Time { return now }
	usage := agentrun.AccountUsage{
		Runtime:    agentrun.RuntimeCodex,
		FetchedAt:  now,
		DailyUsage: []agentrun.AccountDailyUsage{{StartDate: "2026-09-03", Tokens: 42}},
	}
	if err := cache.put(agentrun.RuntimeCodex, usage); err != nil {
		t.Fatal(err)
	}

	restarted := newAccountUsageCache(root)
	restarted.now = func() time.Time { return now.Add(29 * time.Minute) }
	got, ok, fresh := restarted.get(agentrun.RuntimeCodex, accountUsageSyncInterval)
	if !ok || !fresh || len(got.DailyUsage) != 1 || got.DailyUsage[0].Tokens != 42 {
		t.Fatalf("restarted cache = %+v, ok=%v fresh=%v", got, ok, fresh)
	}
	service := &Service{accountUsageCache: restarted}
	ids := []string{"codex", "claude"}
	items, pending := service.CachedAccountUsage(ids)
	if len(items) != 1 || len(pending) != 1 || pending[0] != "claude" {
		t.Fatalf("fresh cache: items=%v pending=%v", items, pending)
	}
	restarted.now = func() time.Time { return now.Add(30 * time.Minute) }
	items, pending = service.CachedAccountUsage(ids)
	if len(items) != 1 || items[0].DailyUsage[0].Tokens != 42 || len(pending) != 2 || pending[0] != "codex" {
		t.Fatalf("stale cache: items=%v pending=%v", items, pending)
	}
	if _, ok, fresh := restarted.get(agentrun.RuntimeCodex, accountUsageSyncInterval); !ok || fresh {
		t.Fatalf("30-minute entry should remain available but stale: ok=%v fresh=%v", ok, fresh)
	}
	info, err := os.Stat(filepath.Join(root, accountUsageCacheFile))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("cache permissions = %o", info.Mode().Perm())
	}
}

type cachedUsageRunner struct {
	mu    sync.Mutex
	calls int
	err   error
}

func (r *cachedUsageRunner) Runtime() agentrun.Runtime { return agentrun.RuntimeCodex }
func (r *cachedUsageRunner) Available() bool           { return true }
func (r *cachedUsageRunner) Run(context.Context, agentrun.Request, agentrun.Sink) (agentrun.Result, error) {
	return agentrun.Result{}, nil
}
func (r *cachedUsageRunner) ReadAccountUsage(context.Context, string, []string) (agentrun.AccountUsage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if r.err != nil {
		return agentrun.AccountUsage{}, r.err
	}
	return agentrun.AccountUsage{
		Runtime:    agentrun.RuntimeCodex,
		FetchedAt:  time.Date(2026, 9, 4, 12, r.calls, 0, 0, time.UTC),
		DailyUsage: []agentrun.AccountDailyUsage{{StartDate: "2026-09-03", Tokens: int64(r.calls)}},
	}, nil
}
func (r *cachedUsageRunner) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}
func (r *cachedUsageRunner) fail(err error) {
	r.mu.Lock()
	r.err = err
	r.mu.Unlock()
}

func TestAccountUsageReadCachesAndManualSyncBypassesCache(t *testing.T) {
	app, _ := newLocalTestApp(t, completingEngine{})
	runner := &cachedUsageRunner{}
	app.runtimes.mu.Lock()
	app.runtimes.engine = agentrun.NewEngineWithRunners(runner)
	app.runtimes.mu.Unlock()
	now := time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC)
	app.accountUsageCache.now = func() time.Time { return now }

	first, err := app.GetAccountUsage(context.Background(), "codex")
	if err != nil {
		t.Fatal(err)
	}
	second, err := app.GetAccountUsage(context.Background(), "codex")
	if err != nil {
		t.Fatal(err)
	}
	if runner.callCount() != 1 || first.DailyUsage[0].Tokens != 1 || second.DailyUsage[0].Tokens != 1 {
		t.Fatalf("ordinary reads did not share cache: calls=%d first=%+v second=%+v", runner.callCount(), first, second)
	}
	manual, err := app.SyncAccountUsage(context.Background(), "codex")
	if err != nil {
		t.Fatal(err)
	}
	if runner.callCount() != 2 || manual.DailyUsage[0].Tokens != 2 {
		t.Fatalf("manual sync did not bypass cache: calls=%d usage=%+v", runner.callCount(), manual)
	}

	// Automatic reads can fall back to a stale persisted snapshot when Codex is
	// temporarily offline; an explicit sync still reports that failure.
	now = now.Add(31 * time.Minute)
	runner.fail(errors.New("offline"))
	stale, err := app.GetAccountUsage(context.Background(), "codex")
	if err != nil || stale.DailyUsage[0].Tokens != 2 {
		t.Fatalf("stale fallback = %+v, %v", stale, err)
	}
	if _, err := app.SyncAccountUsage(context.Background(), "codex"); err == nil {
		t.Fatal("manual sync should surface the provider failure")
	}
}

type gatedUsageRunner struct {
	cachedUsageRunner
	id      agentrun.Runtime
	started chan agentrun.Runtime
	release <-chan struct{}
}

func (r *gatedUsageRunner) Runtime() agentrun.Runtime { return r.id }
func (r *gatedUsageRunner) ReadAccountUsage(ctx context.Context, cwd string, env []string) (agentrun.AccountUsage, error) {
	r.started <- r.id
	select {
	case <-r.release:
	case <-ctx.Done():
		return agentrun.AccountUsage{}, ctx.Err()
	}
	item, err := r.cachedUsageRunner.ReadAccountUsage(ctx, cwd, env)
	item.Runtime = r.id
	return item, err
}

func TestPhoneUsageReturnsStaleBoardBeforeMissingAndExpiredReads(t *testing.T) {
	app, _ := newLocalTestApp(t, completingEngine{})
	started, release := make(chan agentrun.Runtime, 2), make(chan struct{})
	defer close(release)
	app.runtimes.mu.Lock()
	app.runtimes.engine = agentrun.NewEngineWithRunners(
		&gatedUsageRunner{id: "codex", started: started, release: release},
		&gatedUsageRunner{id: "claude", started: started, release: release},
	)
	app.runtimes.mu.Unlock()
	now := time.Now()
	app.accountUsageCache.now = func() time.Time { return now.Add(-time.Hour) }
	for _, id := range []agentrun.Runtime{"codex", "pi"} {
		if err := app.accountUsageCache.put(id, agentrun.AccountUsage{Runtime: id}); err != nil {
			t.Fatal(err)
		}
	}
	app.accountUsageCache.now = time.Now
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	// The phone can render Codex even with two blocked reads. Pi is cached
	// but is no longer installed, so it must not appear.
	items, err := (&hostedRuns{app: app}).Usage(ctx, false)
	if err != nil || len(items) != 1 || items[0].Runtime != "codex" {
		t.Fatalf("cached usage = %+v, err=%v", items, err)
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("no background fill after stale cache hit")
	}
}

func TestPhoneUsageRefreshReadsAllInParallelAndPersistsInCatalogOrder(t *testing.T) {
	app, _ := newLocalTestApp(t, completingEngine{})
	started, release := make(chan agentrun.Runtime, 4), make(chan struct{})
	codex := &gatedUsageRunner{id: "codex", started: started, release: release}
	claude := &gatedUsageRunner{id: "claude", started: started, release: release}
	app.runtimes.mu.Lock()
	app.runtimes.engine = agentrun.NewEngineWithRunners(claude, codex)
	app.runtimes.mu.Unlock()
	host := &hostedRuns{app: app}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := host.Usage(ctx, true)
		done <- err
	}()
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("one provider blocked another")
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	restart := &Service{accountUsageCache: newAccountUsageCache(app.DataRoot())}
	items, pending := restart.CachedAccountUsage([]string{"codex", "claude"})
	if len(items) != 2 || len(pending) != 0 {
		t.Fatalf("parallel writes lost a provider: items=%+v pending=%v", items, pending)
	}
	claude.fail(errors.New("offline"))
	items, err := host.Usage(ctx, true)
	if err != nil || len(items) != 2 || items[0].Runtime != "codex" || items[1].Runtime != "claude" ||
		items[0].DailyUsage[0].Tokens != 2 || items[1].DailyUsage[0].Tokens != 1 || items[1].Warning == "" {
		t.Fatalf("partial refresh did not preserve the board: %+v %v", items, err)
	}
}
