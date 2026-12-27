package desktop

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	teamuc "github.com/openmodu/onecatch/internal/usecase/team"
)

type runtimeBrainRunner struct {
	service   *Service
	runtime   agentrun.Runtime
	model     string
	workspace string
}

func (r runtimeBrainRunner) Plan(ctx context.Context, prompt string) (string, error) {
	planCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	result, err := r.service.runtimes.Run(planCtx, agentrun.Request{
		Runtime:   r.runtime,
		Workspace: r.workspace,
		Prompt:    prompt,
		Model:     r.model,
		Sandbox:   agentrun.SandboxReadOnly,
		Ephemeral: true,
	}, nil)
	if err != nil {
		return "", err
	}
	if !result.Succeeded {
		if strings.TrimSpace(result.FinalMessage) != "" {
			return "", errors.New(strings.TrimSpace(result.FinalMessage))
		}
		return "", errors.New("主脑模型未返回有效结果")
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
	if err == nil && len(req.Workspaces) == 0 {
		for _, w := range workspaces {
			if w.Hidden || w.RemoteFS != nil {
				continue
			}
			req.Workspaces = append(req.Workspaces, domain.BrainWorkspace{
				ID:   w.ID,
				Name: w.Name,
				Path: w.Path,
			})
		}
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

	// Prefer the configured lead member's runtime if available.
	if state, err := a.team.Snapshot(ctx); err == nil {
		for _, m := range state.Members {
			if m.ID == "lead" && m.Enabled {
				rt := agentrun.Runtime(strings.TrimSpace(m.Harness))
				if rt.Valid() && a.runtimes.Available(rt) {
					return runtimeBrainRunner{service: a, runtime: rt, model: strings.TrimSpace(m.Model), workspace: workDir}
				}
			}
		}
	}

	preferred := []agentrun.Runtime{agentrun.RuntimeClaude, agentrun.RuntimeCodex, agentrun.RuntimeModu}
	for _, rt := range preferred {
		if a.runtimes.Available(rt) {
			return runtimeBrainRunner{service: a, runtime: rt, workspace: workDir}
		}
	}
	for _, info := range a.runtimes.List() {
		if info.Enabled && info.Available {
			rt := agentrun.Runtime(info.ID)
			if rt.Valid() {
				return runtimeBrainRunner{service: a, runtime: rt, workspace: workDir}
			}
		}
	}
	return nil
}
