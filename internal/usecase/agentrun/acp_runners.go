package agentrun

import (
	"context"
	"fmt"
	"os/exec"
)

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
	return runACPSession(ctx, r.launch, req, sink, nil)
}

func dshCommand(req Request) (acpCommand, error) {
	mode := string(req.Sandbox)
	switch req.Sandbox {
	case "":
		mode = "workspace-write"
	case SandboxReadOnly, SandboxWorkspaceWrite:
	case SandboxFull:
		mode = "danger-full-access"
	default:
		return acpCommand{}, fmt.Errorf("dsh: unsupported sandbox %q", req.Sandbox)
	}
	cmd := acpCommand{args: []string{"acp"}, environment: []string{"DSH_PERMISSION_MODE=" + mode}}
	model, effort := req.Model, req.ReasoningEffort
	if model == "" {
		defaults, err := dshProfileDefaults(req.Environment)
		if err != nil {
			return acpCommand{}, err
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
	cmd.setOption("model", model)
	cmd.setOption("reasoning_effort", effort)
	return cmd, nil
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
