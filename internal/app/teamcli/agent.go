package teamcli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/openmodu/onecatch/internal/domain/harnesses"
	"github.com/openmodu/onecatch/internal/domain/settings"
	"github.com/openmodu/onecatch/internal/platform/processexec"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

// RunAgent executes one prompt in the directory assigned by the team service.
// The service owns the task, retries, timeouts and result parsing. No workbench
// session, project registration or workflow is created here.
func RunAgent(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer) error {
	assistant := len(args) == 2 && args[1] == "--assistant"
	if len(args) != 1 && !assistant {
		return errors.New("未知的团队执行工具")
	}
	h, ok := harnesses.Find(args[0])
	if !ok {
		return fmt.Errorf("未知的团队执行工具 %q", args[0])
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	const maxPrompt = 8 << 20
	prompt, err := io.ReadAll(io.LimitReader(in, maxPrompt+1))
	if err != nil {
		return err
	}
	if len(prompt) == 0 || len(prompt) > maxPrompt {
		return errors.New("团队任务内容为空或超过 8 MiB")
	}
	pref := settings.RuntimeSettings{Enabled: true, Integration: harnesses.IntegrationCLI}
	if raw := os.Getenv("ONECATCH_TEAM_RUNTIMES"); raw != "" {
		var runtimes map[string]settings.RuntimeSettings
		if err := json.Unmarshal([]byte(raw), &runtimes); err != nil {
			return err
		}
		pref = runtimes[h.ID]
		if !pref.Enabled {
			return fmt.Errorf("%s 未启用", h.Name)
		}
	}
	cfg := agentrun.Config{Binaries: map[string]string{h.ID: pref.Binary}, ModuIntegration: harnesses.IntegrationCLI}
	if h.ID == "modu" {
		cfg.ModuIntegration = pref.Integration
		if pref.ConfigPath != "" && pref.ConfigSource == "onecatch" {
			cfg.ModuConfigPath, cfg.ModuAgentDir = pref.ConfigPath, filepath.Dir(pref.ConfigPath)
		}
	}
	req := agentrun.Request{
		Runtime: agentrun.Runtime(h.ID), Workspace: dir, Prompt: string(prompt),
		Model: cmp.Or(os.Getenv("ONECATCH_TEAM_MODEL"), pref.DefaultModel), Provider: pref.Provider,
		ReasoningEffort: pref.ReasoningEffort, ServiceTier: pref.ServiceTier, MaxContextWindow: pref.MaxContextWindow,
		Sandbox: agentrun.SandboxWorkspaceWrite, Environment: os.Environ(),
		Ephemeral: true, SkipProjectRegistration: true,
	}
	// Assistant calls always get a separate temporary directory. AGY's ACP
	// supports sandbox mode only. Its approval requests remain denied.
	if assistant && req.Runtime != agentrun.RuntimeAgy {
		req.Sandbox = agentrun.SandboxReadOnly
	}
	if req.Runtime == agentrun.RuntimeDsh {
		// Pre-ACP releases interpret an unknown subcommand as a prompt.
		// Select their documented one-shot profile before submitting any task.
		helpCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		binary := cmp.Or(pref.Binary, h.Command)
		help, err := processexec.CommandContext(helpCtx, binary, "--help").Output()
		cancel()
		if err != nil {
			return fmt.Errorf("读取 DSH 命令帮助失败: %w", err)
		}
		if strings.Contains(string(help), "--profile headless") && !slices.Contains(strings.Fields(string(help)), "acp") {
			cmd := processexec.CommandContext(ctx, binary, "--profile", "headless", "\n"+req.Prompt)
			cmd.Env = append(req.Environment, "DSH_PERMISSION_MODE="+string(req.Sandbox))
			cmd.Stdout, cmd.Stderr = out, stderr
			cmd.WaitDelay = 2 * time.Second
			return cmd.Run()
		}
	}

	engine := agentrun.NewEngine(cfg)
	defer engine.Close()
	// Only the final answer belongs on stdout. Emit bounded activity signals
	// so the service's stall timer can distinguish a busy tool from a hang.
	var mu sync.Mutex
	var last time.Time
	var failure string
	res, err := engine.Run(ctx, req, func(e agentrun.Event) {
		mu.Lock()
		defer mu.Unlock()
		if e.Kind == agentrun.KindError && e.Text != "" {
			failure = e.Text
		}
		if time.Since(last) > 5*time.Second {
			fmt.Fprintln(stderr, h.ID, e.Kind)
			last = time.Now()
		}
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	mu.Lock()
	defer mu.Unlock()
	if err != nil {
		if failure != "" && !strings.Contains(err.Error(), failure) {
			return fmt.Errorf("%w: %s", err, failure)
		}
		return err
	}
	if !res.Succeeded || strings.TrimSpace(res.FinalMessage) == "" {
		if failure != "" {
			return errors.New(failure)
		}
		return fmt.Errorf("%s 未返回有效结果", h.Name)
	}
	_, err = fmt.Fprintln(out, res.FinalMessage)
	return err
}
