package desktop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/openmodu/onecatch/internal/service/teamengine"
)

type engineProcess struct {
	cancel context.CancelFunc
	done   chan struct{}
	err    error

	preferenceMu sync.Mutex
	stopped      bool
}

// The first successful startup probe can return after a manual stop. Serialize
// the preference writes and let a stop win for this process's entire lifetime.
func (p *engineProcess) setAutoStart(engine teamengine.Engine, on bool) error {
	p.preferenceMu.Lock()
	defer p.preferenceMu.Unlock()
	if p.stopped {
		return nil
	}
	if err := engine.SetAutoStart(on); err != nil {
		return err
	}
	p.stopped = !on
	return nil
}

// Own only the child we started. A separately launched CLI process remains
// under its operator's control when a desktop window goes away.
func (a *Service) TeamEngineRunning() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.teamProcess != nil
}

func (a *Service) StopTeamEngine(ctx context.Context) error {
	a.mu.RLock()
	p := a.teamProcess
	a.mu.RUnlock()
	if p == nil {
		return nil
	}
	if err := p.setAutoStart(teamengine.New(a.DataRoot()), false); err != nil {
		return err
	}
	p.cancel()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-p.done:
		return p.err
	}
}

// StartConfiguredTeamEngine never installs software on first launch. An external
// team-daemon can own the same hub, in which case we only use its API.
func (a *Service) StartConfiguredTeamEngine() {
	engine := teamengine.New(a.DataRoot())
	if !engine.AutoStart() {
		return
	}
	a.mu.Lock()
	if a.rootCtx.Err() != nil {
		a.mu.Unlock()
		return
	}
	a.wg.Add(1)
	a.mu.Unlock()
	go func() {
		defer a.wg.Done()
		if err := a.StartTeamEngine(a.rootCtx); err != nil {
			a.mu.Lock()
			a.teamStartError = err
			a.mu.Unlock()
		}
	}()
}

func (a *Service) StartTeamEngine(ctx context.Context) error {
	if a.TeamEngineRunning() {
		return nil
	}
	engine := teamengine.New(a.DataRoot())
	if c, err := engine.Connection(); err == nil {
		probe, finish := context.WithTimeout(ctx, 2*time.Second)
		_, err = c.View(probe, "status")
		finish()
		if err == nil {
			return engine.SetAutoStart(true)
		}
	}
	setup, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := engine.Setup(setup, "", 18787); err != nil {
		return err
	}
	c, err := engine.Connection()
	if err != nil {
		return err
	}
	a.mu.Lock()
	if a.teamProcess != nil {
		a.mu.Unlock()
		return nil
	}
	if err := a.rootCtx.Err(); err != nil {
		a.mu.Unlock()
		return err
	}
	run, stop := context.WithCancel(a.rootCtx)
	p := &engineProcess{cancel: stop, done: make(chan struct{})}
	a.teamProcess = p
	a.teamStartError = nil
	a.wg.Add(1)
	a.mu.Unlock()
	go func() {
		defer a.wg.Done()
		defer stop()
		var buf bytes.Buffer
		p.err = engine.Run(run, []string{"start"}, io.Discard, &limitedErrorOutput{buf: &buf})
		if p.err != nil && buf.Len() > 0 {
			message := strings.ReplaceAll(buf.String(), c.Token, "[redacted]")
			p.err = fmt.Errorf("%w %s", p.err, strings.TrimSpace(message))
		}
		a.mu.Lock()
		a.teamProcess = nil
		a.teamStartError = p.err
		a.mu.Unlock()
		close(p.done)
	}()
	startup, finish := context.WithTimeout(ctx, 15*time.Second)
	defer finish()
	for {
		select {
		case <-p.done:
			if p.err != nil {
				return p.err
			}
			return errors.New("团队服务在启动时已退出")
		case <-startup.Done():
			stop()
			return fmt.Errorf("团队服务启动失败，请检查端口和 Bun 环境 %w", startup.Err())
		case <-time.After(250 * time.Millisecond):
			if _, err := c.View(startup, "status"); err == nil {
				return p.setAutoStart(engine, true)
			}
		}
	}
}

type limitedErrorOutput struct{ buf *bytes.Buffer }

func (w *limitedErrorOutput) Write(b []byte) (int, error) {
	if left := 2048 - w.buf.Len(); left > 0 {
		w.buf.Write(b[:min(left, len(b))])
	}
	return len(b), nil
}
