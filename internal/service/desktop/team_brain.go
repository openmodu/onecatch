package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/repo/workspacelock"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	teamuc "github.com/openmodu/onecatch/internal/usecase/team"
	"github.com/openmodu/onecatch/pkg/localfile"
)

type runtimeBrainRunner struct {
	service     *Service
	runtime     agentrun.Runtime
	model       string
	workspace   string
	workspaceID string
}

func (r runtimeBrainRunner) Plan(ctx context.Context, prompt string) (string, error) {
	planCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	// Keep the read-only planner separate from member jobs. Model and effort
	// are turn settings, not part of a native conversation's identity.
	registry := r.service.runtimes
	registry.mu.RLock()
	profile := registry.settings[string(r.runtime)]
	registry.mu.RUnlock()
	scope, err := json.Marshal([]any{
		r.workspaceID, r.workspace, r.runtime, profile.Integration,
		profile.ConfigSource, profile.ConfigPath, profile.Provider, profile.EnvironmentAllowlist,
	})
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("%x", sha256.Sum256(scope))
	dir := filepath.Join(r.service.DataRoot(), "team", "brain")
	// Desktop and phone can submit to the same channel concurrently.
	release, err := workspacelock.New(dir).Acquire(planCtx, key, r.workspace, "brain")
	if errors.Is(err, workspacelock.ErrLocked) {
		return "", errors.New("主会话正在处理上一条消息，请稍后重试")
	}
	if err != nil {
		return "", err
	}
	defer release()
	path := filepath.Join(dir, key+".json")
	var session string
	if err := localfile.ReadJSON(path, &session); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	var mu sync.Mutex
	var saveErr error
	remember := func(id string) {
		mu.Lock()
		defer mu.Unlock()
		if id != "" && id != session {
			saveErr = localfile.WriteJSONAtomic(path, id)
			if saveErr == nil {
				session = id
			}
		}
	}
	result, err := registry.Run(planCtx, agentrun.Request{
		Runtime:                 r.runtime,
		Workspace:               r.workspace,
		Prompt:                  prompt,
		Model:                   r.model,
		Sandbox:                 agentrun.SandboxReadOnly,
		TeamProfile:             true,
		SkipProjectRegistration: r.workspace == r.service.DataRoot(),
		ThreadTitle:             "OneCatch 自主团队主会话",
		ResumeSessionID:         session,
	}, func(e agentrun.Event) {
		if e.Kind == agentrun.KindStarted {
			remember(e.Text)
		}
	})
	remember(result.SessionID)
	if saveErr != nil {
		return "", errors.Join(err, fmt.Errorf("保存主会话失败: %w", saveErr))
	}
	if err != nil {
		return "", err
	}
	if !result.Succeeded {
		if strings.TrimSpace(result.FinalMessage) != "" {
			return "", errors.New(strings.TrimSpace(result.FinalMessage))
		}
		return "", errors.New("主脑模型未返回有效结果")
	}
	if session == "" {
		return "", errors.New("主脑未返回可续聊的会话 ID")
	}
	return result.FinalMessage, nil
}

// TeamChat handles an owner message in the main team channel through the chat
// brain, executing validated team actions and immediately nudging the scheduler.
func (a *Service) TeamChat(ctx context.Context, req domain.BrainRequest) (domain.BrainReply, error) {
	return a.teamChatWithRunner(ctx, req, nil)
}

func (a *Service) teamChatWithRunner(ctx context.Context, req domain.BrainRequest, override teamuc.BrainRunner) (domain.BrainReply, error) {
	workspaces, err := a.ListWorkspaces(ctx)
	if err != nil {
		return domain.BrainReply{}, err
	}
	// Only the host knows which projects are visible and local.
	req.Workspaces = nil
	available := req.WorkspaceID == ""
	for _, w := range workspaces {
		if w.Hidden || w.RemoteFS != nil {
			continue
		}
		available = available || req.WorkspaceID == w.ID
		req.Workspaces = append(req.Workspaces, domain.BrainWorkspace{
			ID:   w.ID,
			Name: w.Name,
			Path: w.Path,
		})
	}

	if !available {
		return domain.BrainReply{}, errors.New("主会话项目已不可用，请切换项目")
	}

	// Noop includes the effective schedule in the brain context. Ordinary chat
	// remains available if the local Noop runtime cannot load.
	if rows, err := a.TeamRoutines(ctx); err == nil {
		var b strings.Builder
		for _, r := range rows {
			fmt.Fprintf(&b, "- %q (%s, %s, enabled=%t)\n", r.Name, r.Every, r.Agent, r.Enabled)
		}
		req.RoutineContext = b.String()
	}
	runner := override
	if runner == nil {
		runner = a.resolveTeamBrainRunner(ctx, req.WorkspaceID)
	}

	reply, err := a.team.Chat(ctx, req, runner)
	if err != nil {
		return domain.BrainReply{}, err
	}

	// Nudge the scheduler asynchronously so newly created goals dispatch promptly,
	// and keep the layered Markdown memory archive in sync.
	if len(reply.Actions) > 0 {
		if snap, err := a.team.Snapshot(ctx); err == nil {
			_ = a.syncTeamMemoryArchive(snap)
		}
		if a.rootCtx.Err() == nil && !a.teamDaemonLive() {
			a.wg.Add(1)
			go func() {
				defer a.wg.Done()
				_ = a.tickTeam(a.rootCtx)
			}()
		}
	}
	return reply, nil
}

func (a *Service) resolveTeamBrainRunner(ctx context.Context, workspaceID string) teamuc.BrainRunner {
	if a.runtimes == nil {
		return nil
	}
	workDir := a.DataRoot()
	if workspaceID != "" {
		if w, err := a.GetWorkspace(ctx, workspaceID); err == nil && w.RemoteFS == nil && strings.TrimSpace(w.Path) != "" {
			workDir = w.Path
		}
	}

	brain := func(rt agentrun.Runtime, model string) runtimeBrainRunner {
		return runtimeBrainRunner{service: a, runtime: rt, model: model, workspace: workDir, workspaceID: workspaceID}
	}

	// Prefer the configured lead member's runtime if available.
	if state, err := a.team.Snapshot(ctx); err == nil {
		for _, m := range state.Members {
			if m.ID == "lead" && m.Enabled {
				rt := agentrun.Runtime(strings.TrimSpace(m.Harness))
				if rt.Valid() && a.runtimes.Available(rt) {
					return brain(rt, strings.TrimSpace(m.Model))
				}
			}
		}
	}

	preferred := []agentrun.Runtime{agentrun.RuntimeClaude, agentrun.RuntimeCodex, agentrun.RuntimeModu}
	for _, rt := range preferred {
		if a.runtimes.Available(rt) {
			return brain(rt, "")
		}
	}
	for _, info := range a.runtimes.List() {
		if info.Enabled && info.Available {
			rt := agentrun.Runtime(info.ID)
			if rt.Valid() {
				return brain(rt, "")
			}
		}
	}
	return nil
}
