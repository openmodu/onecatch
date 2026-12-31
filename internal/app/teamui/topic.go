package teamui

import (
	"context"
	"reflect"
	"slices"
	"time"

	"github.com/dyike/keel/ui/core"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

// Only the open topic needs history beyond the shared feed. The hub supplies
// the digest, including results linked to this topic from the main chat.
type TopicHistory struct {
	slug   string
	last   time.Time
	ready  bool
	active context.Context
	cancel context.CancelFunc
	Items  []domain.FeedItem
}

func (h *TopicHistory) Close() {
	if h.cancel != nil {
		h.cancel()
	}
	*h = TopicHistory{}
}

func (h *TopicHistory) Load(slug string, channels []domain.Channel, call func(context.Context, Request) (Result, error)) {
	if h.slug != slug {
		h.Close()
	}
	i := slices.IndexFunc(channels, func(ch domain.Channel) bool { return ch.Slug == slug })
	if i < 0 || slug == "" {
		return
	}
	last := channels[i].LastActivityAt
	if h.last.Equal(last) && (h.ready || h.cancel != nil) {
		return
	}
	if h.cancel != nil {
		h.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	h.active, h.cancel, h.slug, h.last, h.ready = ctx, cancel, slug, last, false
	go func() {
		defer cancel()
		result, err := call(ctx, Request{Op: "channel.feed", ID: slug})
		core.UpdateIf(func() bool {
			if h.active != ctx {
				return false
			}
			h.active, h.cancel = nil, nil
			if err != nil {
				return false
			}
			h.ready = true
			if reflect.DeepEqual(h.Items, result.Feed) {
				return false
			}
			h.Items = result.Feed
			return true
		})
	}()
}

func (h *TopicHistory) Feed(slug string, live []domain.FeedItem) []domain.FeedItem {
	var items []domain.FeedItem
	seen := make(map[string]bool)
	for _, ev := range live {
		if slices.Contains(ev.Channels, slug) {
			seen[ev.ID] = true
			items = append(items, ev)
		}
	}
	if h.slug != slug {
		return items
	}
	// Prefer live decision and read state when the same event appears in both.
	for _, ev := range h.Items {
		if !seen[ev.ID] {
			seen[ev.ID] = true
			items = append(items, ev)
		}
	}
	slices.SortStableFunc(items, func(a, b domain.FeedItem) int { return a.At.Compare(b.At) })
	return items
}
