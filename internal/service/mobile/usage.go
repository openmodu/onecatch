package mobile

import (
	"context"
	"strings"
	"sync"

	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"github.com/openmodu/onecatch/pkg/localfile"
)

// usageCache holds the last successful board for each paired host. A response
// from an older request or an old pairing must not replace a newer snapshot.
type usageCache struct {
	mu         sync.Mutex
	path       string
	items      map[string][]agentrun.AccountUsage
	generation map[string]uint64
}

func (c *usageCache) load(path string) {
	c.path = path
	c.generation = make(map[string]uint64)
	if err := localfile.ReadJSON(path, &c.items); err != nil || c.items == nil {
		c.items = make(map[string][]agentrun.AccountUsage)
	}
}

func (c *usageCache) forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation[id]++
	if _, ok := c.items[id]; ok {
		delete(c.items, id)
		_ = localfile.WriteJSONAtomic(c.path, c.items)
	}
}

// CachedAccountUsage returns the read-only snapshot without a network probe.
func (s *Service) CachedAccountUsage(workerID string) []agentrun.AccountUsage {
	s.usage.mu.Lock()
	defer s.usage.mu.Unlock()
	return s.usage.items[strings.TrimSpace(workerID)]
}

func (s *Service) AccountUsage(workerID string, refresh bool) ([]agentrun.AccountUsage, error) {
	id := strings.TrimSpace(workerID)
	c := &s.usage
	c.mu.Lock()
	c.generation[id]++
	gen := c.generation[id]
	c.mu.Unlock()

	ctx := context.Background()
	config, err := s.enabledWorker(ctx, id)
	if err != nil {
		return nil, err
	}
	items, err := s.client.SharedUsage(ctx, config, refresh)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen == c.generation[id] {
		c.items[id] = items
		_ = localfile.WriteJSONAtomic(c.path, c.items)
	}
	return items, nil
}
