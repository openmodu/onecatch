package desktop

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	domainharnesses "github.com/openmodu/onecatch/internal/domain/harnesses"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"github.com/openmodu/onecatch/pkg/localfile"
)

const (
	accountUsageCacheFile    = "account-usage-cache.json"
	accountUsageCacheVersion = 3
	accountUsageSyncInterval = 30 * time.Minute
)

type accountUsageCacheEntry struct {
	SyncedAt time.Time             `json:"syncedAt"`
	Usage    agentrun.AccountUsage `json:"usage"`
}

type accountUsageCacheSnapshot struct {
	Version int                               `json:"version"`
	Entries map[string]accountUsageCacheEntry `json:"entries"`
}

// accountUsageCache persists provider snapshots separately from workflow
// history. The provider owns the account-wide series, while the local file
// makes opening the page and restarting the app independent of CLI latency.
type accountUsageCache struct {
	reads   sync.Map // agentrun.Runtime -> *accountUsageRead
	pending chan []string
	writeMu sync.Mutex
	mu      sync.RWMutex
	path    string
	now     func() time.Time
	entries map[string]accountUsageCacheEntry
}

func newAccountUsageCache(root string) *accountUsageCache {
	cache := &accountUsageCache{
		path:    filepath.Join(root, accountUsageCacheFile),
		pending: make(chan []string, 1),
		now:     time.Now,
		entries: make(map[string]accountUsageCacheEntry),
	}
	var snapshot accountUsageCacheSnapshot
	if err := localfile.ReadJSON(cache.path, &snapshot); err == nil && snapshot.Version == accountUsageCacheVersion {
		for runtime, entry := range snapshot.Entries {
			if entry.Usage.Runtime == agentrun.Runtime(runtime) && !entry.SyncedAt.IsZero() {
				cache.entries[runtime] = entry
			}
		}
	}
	return cache
}

func (c *accountUsageCache) get(runtime agentrun.Runtime, maxAge time.Duration) (agentrun.AccountUsage, bool, bool) {
	c.mu.RLock()
	entry, ok := c.entries[string(runtime)]
	now := c.now()
	c.mu.RUnlock()
	if !ok {
		return agentrun.AccountUsage{}, false, false
	}
	age := now.Sub(entry.SyncedAt)
	fresh := age >= 0 && age < maxAge
	return entry.Usage, true, fresh
}

// CachedAccountUsage returns read-only snapshots for the enabled, available
// runtimes selected by the desktop. Missing or stale entries need a page read.
func (a *Service) CachedAccountUsage(ids []string) (items []agentrun.AccountUsage, pending []string) {
	for _, id := range ids {
		item, ok, fresh := a.accountUsageCache.get(agentrun.Runtime(id), accountUsageSyncInterval)
		if ok {
			items = append(items, item)
		}
		if !fresh {
			pending = append(pending, id)
		}
	}
	return items, pending
}

type accountUsageRead struct {
	done chan struct{}
	item agentrun.AccountUsage
	err  error
}

// A manual refresh may arrive while a background fill is already reading
// that provider. Join the live read instead of paying for two CLI timeouts.
func (c *accountUsageCache) read(ctx context.Context, id agentrun.Runtime, fetch func() (agentrun.AccountUsage, error)) (agentrun.AccountUsage, error) {
	call := &accountUsageRead{done: make(chan struct{})}
	if value, loaded := c.reads.LoadOrStore(id, call); loaded {
		active := value.(*accountUsageRead)
		select {
		case <-ctx.Done():
			return agentrun.AccountUsage{}, ctx.Err()
		case <-active.done:
			return active.item, active.err
		}
	}
	defer c.reads.Delete(id)
	defer close(call.done)
	call.item, call.err = fetch()
	return call.item, call.err
}

// Serialize the entire copy/write/swap so concurrent providers never drop
// each other's updates. Readers can still see the last snapshot during I/O.
func (c *accountUsageCache) put(runtime agentrun.Runtime, usage agentrun.AccountUsage) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.mu.RLock()
	entries := make(map[string]accountUsageCacheEntry, len(c.entries)+1)
	for id, entry := range c.entries {
		entries[id] = entry
	}
	entries[string(runtime)] = accountUsageCacheEntry{SyncedAt: c.now(), Usage: usage}
	c.mu.RUnlock()
	if err := localfile.WriteJSONAtomic(c.path, accountUsageCacheSnapshot{Version: accountUsageCacheVersion, Entries: entries}); err != nil {
		return err
	}
	c.mu.Lock()
	c.entries = entries
	c.mu.Unlock()
	return nil
}

// Use the existing background worker for stale phone reads. At most one
// follow-up is queued, and getAccountUsage rechecks freshness before reading.
func (a *Service) accountUsageSyncLoop() {
	defer a.accountUsageWG.Done()
	ticker := time.NewTicker(accountUsageSyncInterval)
	defer ticker.Stop()
	for {
		var ids []string
		var force bool
		select {
		case <-a.rootCtx.Done():
			return
		case ids = <-a.accountUsageCache.pending:
		case <-ticker.C:
			ids = domainharnesses.IDs()
			force = true
		}
		for _, id := range ids {
			if a.rootCtx.Err() != nil {
				return
			}
			ctx, cancel := context.WithTimeout(a.rootCtx, 25*time.Second)
			_, _ = a.getAccountUsage(ctx, id, force)
			cancel()
		}
	}
}
