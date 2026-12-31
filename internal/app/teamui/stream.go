package teamui

import (
	"context"
	"time"

	"github.com/dyike/keel/ui/core"
)

// Subscription is owned by the UI frame. The hub supplies a fresh dashboard
// after each reconnect. Polling remains available for older paired hosts.
type Subscription struct {
	cancel context.CancelFunc
	Live   bool
}

func (s *Subscription) Stop() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.Live = false
}
func (s *Subscription) Start(parent context.Context, watch func(context.Context, func()) error, refresh func()) {
	if s.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	go func() {
		for ctx.Err() == nil {
			changed := make(chan struct{}, 1)
			disconnected := make(chan struct{})
			go func() {
				defer close(disconnected)
				_ = watch(ctx, func() {
					select {
					case changed <- struct{}{}:
					default:
					}
				})
			}()
			var timer <-chan time.Time
		loop:
			for {
				select {
				case <-ctx.Done():
					return
				case <-disconnected:
					break loop
				case <-changed:
					if timer == nil {
						timer = time.After(125 * time.Millisecond)
					}
				case <-timer:
					timer = nil
					core.UpdateIf(func() bool {
						if ctx.Err() == nil {
							s.Live = true
							refresh()
						}
						return false
					})
				}
			}
			if ctx.Err() != nil {
				return
			}
			core.UpdateIf(func() bool {
				if ctx.Err() == nil && s.Live {
					s.Live = false
					refresh()
				}
				return false
			})
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
	}()
}
