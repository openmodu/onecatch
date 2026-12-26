package agentrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

var ErrDshSessionBusy = errors.New("dsh_session_busy")

// DshSessionBusy also recognizes the original RPC error saved by older builds.
func DshSessionBusy(message string) bool {
	return strings.Contains(message, ErrDshSessionBusy.Error()) ||
		strings.Contains(message, "already owned by an active write handle")
}

// ACPRunner drives CLIs that expose their controls as ACP session options.
type ACPRunner struct{ launch acpLaunch }

func NewDshRunner(binary string) *ACPRunner {
	if binary == "" {
		binary = "dsh"
	}
	return &ACPRunner{launch: acpLaunch{
		runtime: RuntimeDsh, displayName: "DeepSeek Harness", binary: binary,
		command: dshCommand, resumeMethod: "session/resume", requireApproval: true,
	}}
}

func NewAgyRunner(binary string) *ACPRunner {
	if binary == "" {
		binary = "agy"
	}
	return &ACPRunner{launch: acpLaunch{
		runtime: RuntimeAgy, displayName: "Antigravity CLI", binary: binary,
		command: agyCommand, resumeMethod: "session/resume", requireApproval: true,
	}}
}

func (r *ACPRunner) Runtime() Runtime { return r.launch.runtime }
func (r *ACPRunner) Available() bool  { _, err := exec.LookPath(r.launch.binary); return err == nil }
func (r *ACPRunner) SupportsInteractivePermissions(s Sandbox) bool {
	return s == "" || s == SandboxWorkspaceWrite || (s == SandboxReadOnly && r.launch.runtime == RuntimeDsh)
}
func (r *ACPRunner) Run(ctx context.Context, req Request, sink Sink) (Result, error) {
	if req.Remote != nil {
		return Result{}, fmt.Errorf("%s does not support remote FS runs", r.launch.displayName)
	}
	if r.Runtime() == RuntimeDsh && req.dshWeb != nil {
		return req.dshWeb.run(ctx, req, sink)
	}
	result, err := runACPSession(ctx, r.launch, req, sink, nil)
	// Web can start after the initial probe but before ACP takes the lock.
	// Only a rejected resume guarantees that ACP never sent the prompt.
	if r.Runtime() == RuntimeDsh && errors.Is(err, ErrDshSessionBusy) && ctx.Err() == nil {
		web, probeErr := localDshWeb(ctx, req)
		if probeErr != nil {
			return result, probeErr
		}
		if web != nil {
			return web.run(ctx, req, sink)
		}
	}
	return result, err
}

func dshCommand(req Request) (acpCommand, error) {
	mode, model, effort, err := dshRunSettings(req)
	if err != nil {
		return acpCommand{}, err
	}
	cmd := acpCommand{args: []string{"acp"}, environment: []string{"DSH_PERMISSION_MODE=" + mode}}
	cmd.setOption("model", model)
	cmd.setOption("reasoning_effort", effort)
	return cmd, nil
}

func dshRunSettings(req Request) (string, string, string, error) {
	mode := string(req.Sandbox)
	switch req.Sandbox {
	case "":
		mode = "workspace-write"
	case SandboxReadOnly, SandboxWorkspaceWrite:
	case SandboxFull:
		mode = "danger-full-access"
	default:
		return "", "", "", fmt.Errorf("dsh: unsupported sandbox %q", req.Sandbox)
	}
	model, effort := req.Model, req.ReasoningEffort
	if model == "" {
		defaults, err := dshProfileDefaults(req.Environment)
		if err != nil {
			return "", "", "", err
		}
		if defaults.Provider != "" && defaults.Model != "" {
			model = dshModelValue(defaults.Provider, defaults.Model)
			if effort == "" {
				effort = defaults.ReasoningEffort
			}
		}
	} else if !isDshModelValue(model) {
		// Existing settings can still supply a bare model and separate provider.
		provider := req.Provider
		if provider == "" {
			provider = "deepseek-official"
		}
		model = dshModelValue(provider, model)
	}
	return mode, model, effort, nil
}

func agyCommand(req Request) (acpCommand, error) {
	cmd := acpCommand{args: []string{"acp"}}
	switch req.Sandbox {
	case "", SandboxWorkspaceWrite:
		cmd.args = append(cmd.args, "--sandbox")
		cmd.setOption("mode", "default")
	case SandboxReadOnly:
		return acpCommand{}, fmt.Errorf("agy acp cannot enforce a read-only workspace")
	case SandboxFull:
		cmd.args = append(cmd.args, "--dangerously-skip-permissions")
	default:
		return acpCommand{}, fmt.Errorf("agy: unsupported sandbox %q", req.Sandbox)
	}
	cmd.setOption("model", req.Model)
	cmd.setOption("thought_level", req.ReasoningEffort)
	return cmd, nil
}

// DSH freezes promptCapabilities.image during initialize, before the usual
// session/set_config_option call. Apply only the requested route at boot.
// Its normal capability and per-session model checks still decide admission.
func dshImagePatch(options []acpOption) (string, error) {
	for _, opt := range options {
		if opt.id != "model" {
			continue
		}
		var pair []string
		if json.Unmarshal([]byte(opt.value), &pair) != nil || len(pair) != 2 {
			return "", fmt.Errorf("invalid DSH image model")
		}
		file, err := os.CreateTemp("", "onecatch-dsh-image-*.yml")
		if err != nil {
			return "", err
		}
		patch := []map[string]any{{"id": "acp", "config": map[string]string{"provider": pair[0], "model": pair[1]}}}
		err = json.NewEncoder(file).Encode(patch)
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(file.Name())
			return "", err
		}
		return file.Name(), nil
	}
	return "", nil
}
