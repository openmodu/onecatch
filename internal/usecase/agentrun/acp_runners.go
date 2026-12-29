package agentrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/openmodu/onecatch/internal/platform/processexec"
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
		supportsUserInput: true,
	}}
}

func (r *ACPRunner) Runtime() Runtime { return r.launch.runtime }
func (r *ACPRunner) Available() bool  { _, err := exec.LookPath(r.launch.binary); return err == nil }
func (r *ACPRunner) SupportsInteractivePermissions(s Sandbox) bool {
	return s == "" || s == SandboxWorkspaceWrite || (s == SandboxReadOnly && r.launch.runtime == RuntimeDsh)
}
func (r *ACPRunner) SupportsInteractiveUserInput() bool {
	return r.launch.supportsUserInput
}
func (r *ACPRunner) Run(ctx context.Context, req Request, sink Sink) (Result, error) {
	if req.Remote != nil {
		return Result{}, fmt.Errorf("%s does not support remote FS runs", r.launch.displayName)
	}
	if r.Runtime() == RuntimeDsh && req.dshWeb != nil {
		return req.dshWeb.run(ctx, req, sink)
	}
	var precreatedAgySession string
	acpSink := sink
	if r.Runtime() == RuntimeAgy && req.ResumeSessionID == "" && req.agyProjectID != "" && !req.Ephemeral {
		// Validate ACP launch flags (for example rejecting unsupported read-only
		// sandboxes) before allocating a project-bound conversation so invalid
		// requests never leave an empty orphan session behind.
		if _, err := r.launch.command(req); err != nil {
			return Result{}, err
		}
		sessionID, rawLine, unsupported, err := r.createAgyProjectSession(ctx, req)
		if err != nil {
			if !unsupported {
				return Result{}, err
			}
		} else if sessionID != "" {
			precreatedAgySession = sessionID
			req.ResumeSessionID = sessionID
			if sink != nil {
				sink(Event{Kind: KindStarted, Text: sessionID, Raw: rawLine, At: time.Now()})
				acpSink = func(e Event) {
					if e.Kind == KindStarted && e.Text == precreatedAgySession {
						return
					}
					sink(e)
				}
			}
		}
	}
	result, err := runACPSession(ctx, r.launch, req, acpSink, nil)
	if precreatedAgySession != "" && result.SessionID == "" {
		result.SessionID = precreatedAgySession
	}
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

// createAgyProjectSession allocates an empty Antigravity conversation bound to
// req.agyProjectID with zero LLM turns. `agy acp` 1.6.4 always creates new
// sessions under `default-cli-project`, whereas `agy --project <id>` binds the
// immutable project_id so the Antigravity Desktop App displays the session
// under the matching project while `agy acp` `session/resume` runs the turn.
func (r *ACPRunner) createAgyProjectSession(ctx context.Context, req Request) (sessionID, rawLine string, unsupported bool, err error) {
	args := []string{"--project", req.agyProjectID}
	switch req.Sandbox {
	case "", SandboxWorkspaceWrite:
		args = append(args, "--sandbox")
	case SandboxFull:
		args = append(args, "--dangerously-skip-permissions")
	default:
		return "", "", false, fmt.Errorf("agy: unsupported sandbox %q", req.Sandbox)
	}
	args = append(args, "--input-format", "stream-json", "--output-format", "stream-json")

	cmd := processexec.CommandContext(ctx, r.launch.binary, args...)
	cmd.Dir = req.Workspace
	cmd.Env = req.Environment
	cmd.Stdin = nil
	var stdout bytes.Buffer
	var stderr lineCapture
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	var resultErr string
	for _, line := range strings.Split(stdout.String(), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var frame struct {
			Event          string `json:"event"`
			ConversationID string `json:"conversation_id"`
			Result         struct {
				ConversationID string `json:"conversation_id"`
				Status         string `json:"status"`
				Error          string `json:"error"`
			} `json:"result"`
		}
		if json.Unmarshal([]byte(line), &frame) != nil {
			continue
		}
		if id := strings.TrimSpace(frame.ConversationID); id != "" {
			return id, line, false, nil
		}
		if id := strings.TrimSpace(frame.Result.ConversationID); id != "" {
			return id, line, false, nil
		}
		if frame.Result.Error != "" {
			resultErr = frame.Result.Error
		}
	}
	if ctx.Err() != nil {
		return "", "", false, ctx.Err()
	}
	if runErr != nil {
		tail := stderr.tail()
		lower := strings.ToLower(tail + " " + resultErr)
		if strings.Contains(lower, "provided but not defined") || strings.Contains(lower, "unknown flag") {
			return "", "", true, runErr
		}
		if resultErr != "" {
			return "", "", false, fmt.Errorf("create %s project session: %s", r.launch.displayName, resultErr)
		}
		return "", "", false, fmt.Errorf("create %s project session: %w%s", r.launch.displayName, runErr, tail)
	}
	if resultErr != "" {
		return "", "", false, fmt.Errorf("create %s project session: %s", r.launch.displayName, resultErr)
	}
	return "", "", false, fmt.Errorf("create %s project session: missing conversation_id%s", r.launch.displayName, stderr.tail())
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
