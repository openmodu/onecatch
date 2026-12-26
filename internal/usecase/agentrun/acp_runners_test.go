package agentrun

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestLocalACPAdapters(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	for _, rt := range []Runtime{RuntimeDsh, RuntimeAgy} {
		t.Run(string(rt), func(t *testing.T) {
			home, ws := t.TempDir(), t.TempDir()
			stub := filepath.Join(home, "stub")
			script := `#!/bin/sh
echo "$*:$DSH_PERMISSION_MODE" > "$HOME/args"
while IFS= read -r frame;do
 printf '%s\n' "$frame" >> "$HOME/log"
 case "$frame" in
 *'"method":"initialize"'*) echo '{"id":1,"result":{"protocolVersion":1}}';;
 *'"method":"session/resume"'*) echo '{"id":2,"result":{}}';;
 *'"method":"session/new"'*) echo '{"id":2,"result":{"sessionId":"s"}}';;
 *'"method":"session/set_config_option"'*)
   case "$frame" in
   *'"value":"invalid"'*) echo '{"id":4,"error":{"code":-32602,"message":"bad model"}}';;
   *'"id":4,'*) echo '{"id":4,"result":{}}';;
   *'"id":5,'*) echo '{"id":5,"result":{}}';;
   *'"id":6,'*) echo '{"id":6,"result":{}}';;
   esac;;
 *'"method":"session/prompt"'*)
 echo '{"method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"OK"}}}}'
 echo '{"method":"session/update","params":{"update":{"sessionUpdate":"usage_update","used":43,"size":512}}}'
 echo '{"id":3,"result":{"stopReason":"end_turn"}}';;
 esac
done
`
			if rt == RuntimeAgy {
				script = strings.Replace(script, `"size":512`, `"size":512,"_meta":{"antigravity":{"turnUsage":{"inputTokens":50,"cachedReadTokens":10,"outputTokens":6,"thoughtTokens":4}}}`, 1)
				script = strings.Replace(script, `"stopReason":"end_turn"`, `"stopReason":"end_turn","usage":{"inputTokens":80,"cachedReadTokens":20,"cachedWriteTokens":5,"outputTokens":9,"thoughtTokens":7,"totalTokens":114}`, 1)
			}
			if err := os.WriteFile(stub, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			engine := NewEngine(Config{Binaries: map[string]string{string(rt): stub}})
			req := Request{Runtime: rt, Workspace: ws, Environment: []string{"HOME=" + home}, Model: "my-model", ReasoningEffort: "high", Prompt: "hello"}
			options := []string{"mode", "model", "thought_level"}
			args := "acp --sandbox:"
			model := req.Model
			if rt == RuntimeDsh {
				options = []string{"model", "reasoning_effort"}
				args = "acp:workspace-write"
				req.Provider = "pi-ai"
				model = `["pi-ai","my-model"]`
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			for _, method := range []string{"session/new", "session/resume"} {
				var snapshots []Usage
				result, err := engine.Run(ctx, req, func(e Event) {
					if e.Kind == KindUsage && e.Usage != nil {
						snapshots = append(snapshots, *e.Usage)
					}
				})
				if rt == RuntimeAgy {
					live := Usage{InputTokens: 60, CachedInputTokens: 10, OutputTokens: 6, ReasoningOutputTokens: 4}
					final := Usage{InputTokens: 105, CachedInputTokens: 20, CacheCreationInputTokens: 5, OutputTokens: 9, ReasoningOutputTokens: 7}
					if len(snapshots) != 2 || snapshots[0] != live || snapshots[1] != final || result.Usage != final {
						t.Fatalf("snapshots %v, result %+v, err %v", snapshots, result, err)
					}
				}
				if err != nil || !result.Succeeded || result.FinalMessage != "OK" || result.SessionID != "s" || result.Context.Tokens != 43 {
					t.Fatalf("%+v %v", result, err)
				}
				req.ResumeSessionID = result.SessionID
				got, _ := os.ReadFile(filepath.Join(home, "args"))
				if strings.TrimSpace(string(got)) != args {
					t.Fatal(string(got))
				}
				raw, _ := os.ReadFile(filepath.Join(home, "log"))
				frames := strings.Split(strings.TrimSpace(string(raw)), "\n")
				if len(frames) != len(options)+3 || !strings.Contains(frames[1], method) || !strings.Contains(frames[len(frames)-1], "session/prompt") {
					t.Fatal(string(raw))
				}
				for i, key := range options {
					var msg struct {
						Params struct{ ConfigID, Value, SessionID string }
					}
					if json.Unmarshal([]byte(frames[i+2]), &msg) != nil || msg.Params.ConfigID != key || msg.Params.SessionID != "s" || key == "model" && msg.Params.Value != model {
						t.Fatal(frames[i+2])
					}
				}
				if err := os.Remove(filepath.Join(home, "log")); err != nil {
					t.Fatal(err)
				}
			}
			if rt == RuntimeDsh {
				raw, err := os.ReadFile(filepath.Join(home, ".dsh", "storages", "workspace.json"))
				var registry struct {
					Tables struct {
						Workspaces map[string]struct {
							Path       string
							SessionIDs []string
						}
					}
				}
				if err != nil || json.Unmarshal(raw, &registry) != nil || len(registry.Tables.Workspaces) != 1 {
					t.Fatalf("registry: %s %v", raw, err)
				}
				for _, row := range registry.Tables.Workspaces {
					if !sameProject(ws, row.Path) || len(row.SessionIDs) != 1 || row.SessionIDs[0] != "s" {
						t.Fatalf("workspace: %+v", row)
					}
				}
			}
			if rt == RuntimeAgy {
				req.Model = "invalid"
				req.Sandbox = SandboxFull
				if _, err := engine.Run(ctx, req, nil); err == nil || !strings.Contains(err.Error(), "bad model") {
					t.Fatal(err)
				}
				raw, _ := os.ReadFile(filepath.Join(home, "log"))
				if strings.Contains(string(raw), "session/prompt") {
					t.Fatal("sent prompt after failed configuration")
				}
			}
		})
	}
}

func TestACPLaunchPermissions(t *testing.T) {
	for sandbox, mode := range map[Sandbox]string{SandboxReadOnly: "read-only", SandboxFull: "danger-full-access", SandboxWorkspaceWrite: "workspace-write"} {
		cmd, err := dshCommand(Request{Sandbox: sandbox})
		if err != nil || cmd.environment[0] != "DSH_PERMISSION_MODE="+mode {
			t.Fatal(cmd, err)
		}
	}
	if _, err := agyCommand(Request{Sandbox: SandboxReadOnly}); err == nil {
		t.Fatal("read-only must not silently grant writes")
	}
	for _, r := range []*ACPRunner{NewAgyRunner(""), NewDshRunner("")} {
		if !r.Available() {
			continue
		}
		cmd, err := r.launch.command(Request{Sandbox: SandboxWorkspaceWrite})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, r.launch.binary, append(cmd.args, "--help")...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", r.Runtime(), err, out)
		}
		assertNoUsageRejection(t, string(r.Runtime()), string(out))
	}
}

func TestDshApprovalUsesPrecedingToolDetails(t *testing.T) {
	var output strings.Builder
	c := acpClient{launch: NewDshRunner("").launch, encoder: json.NewEncoder(&output), now: time.Now, tools: make(map[string]acpTool)}
	sink := func(Event) {}
	c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":{"sessionUpdate":"tool_call","title":"bash","kind":"execute","toolCallId":"call","rawInput":{"command":"pwd"}}}`)}, "", sink)
	frame := acpEnvelope{ID: json.RawMessage("1"), Params: json.RawMessage(`{"toolCall":{"toolCallId":"call"},"options":[{"kind":"allow_once","optionId":"yes"},{"kind":"reject_once","optionId":"no"}]}`)}
	req := Request{Sandbox: SandboxWorkspaceWrite}
	c.handlePermission(t.Context(), frame, req, "", sink)
	if !strings.Contains(output.String(), `"optionId":"no"`) {
		t.Fatal(output.String())
	}
	output.Reset()
	req.PermissionHandler = func(ctx context.Context, r PermissionRequest) (PermissionDecision, error) {
		if r.Title != "bash" || r.Input["command"] != "pwd" {
			t.Fatal(r)
		}
		return PermissionDecision{Behavior: "allow"}, nil
	}
	c.handlePermission(t.Context(), frame, req, "", sink)
	if !strings.Contains(output.String(), `"optionId":"yes"`) {
		t.Fatal(output.String())
	}
}

func TestDshResumePreservesThinking(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	for _, effort := range []string{"", "off", "max"} {
		t.Run("effort-"+effort, func(t *testing.T) {
			dir := t.TempDir()
			stub := filepath.Join(dir, "dsh")
			script := `#!/bin/sh
while IFS= read -r frame;do
 printf '%s\n' "$frame" >> requests
 case "$frame" in
 *'"method":"initialize"'*) echo '{"id":1,"result":{"protocolVersion":1}}';;
 *'"method":"session/resume"'*) echo '{"id":2,"result":{"configOptions":[{"id":"model","currentValue":"[\"gw\",\"flash\"]"},{"id":"reasoning_effort","currentValue":"high"}]}}';;
 *'"configId":"reasoning_effort"'*) echo '{"id":4,"result":{}}';;
 *'"method":"session/prompt"'*) echo '{"id":3,"result":{"stopReason":"end_turn"}}';;
 *) exit 1;;
 esac
done
`
			if err := os.WriteFile(stub, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			result, err := NewDshRunner(stub).Run(ctx, Request{Workspace: dir, ResumeSessionID: "prior", Model: `["gw","flash"]`, ReasoningEffort: effort, Prompt: "next"}, nil)
			raw, _ := os.ReadFile(filepath.Join(dir, "requests"))
			if err != nil || !result.Succeeded || strings.Contains(string(raw), `"configId":"model"`) {
				t.Fatalf("%v %s", err, raw)
			}
			if effort == "" && strings.Contains(string(raw), "set_config_option") || effort != "" && !strings.Contains(string(raw), `"value":"`+effort+`"`) {
				t.Fatal(string(raw))
			}
		})
	}
}

func TestDshBusyResumeDoesNotForkOrPrompt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	dir := t.TempDir()
	stub := filepath.Join(dir, "dsh")
	if err := os.WriteFile(stub, []byte(`#!/bin/sh
while IFS= read -r frame; do
 echo "$frame" >> frames
 case "$frame" in
 *'"method":"initialize"'*) echo '{"id":1,"result":{"protocolVersion":1}}';;
 *'"method":"session/resume"'*) echo '{"id":2,"error":{"code":-32603,"message":"Internal error","data":{"details":"session is already owned by an active write handle"}}}';;
 *) exit 1;;
 esac
done
`), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err := NewDshRunner(stub).Run(ctx, Request{Workspace: dir, Environment: []string{"HOME=" + dir}, ResumeSessionID: "prior", Prompt: "must not send"}, nil)
	raw, _ := os.ReadFile(filepath.Join(dir, "frames"))
	if !errors.Is(err, ErrDshSessionBusy) || strings.Count(string(raw), "session/resume") != 1 || strings.Contains(string(raw), "session/new") || strings.Contains(string(raw), "session/prompt") {
		t.Fatalf("%v %s", err, raw)
	}
}
