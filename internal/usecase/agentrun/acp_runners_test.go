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
if [ "$1" = "--project" ]; then
 echo "$*" >> "$HOME/precreate"
 echo '{"event":"init","conversation_id":"s"}'
 exit 0
fi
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
			methods := []string{"session/new", "session/resume"}
			if rt == RuntimeAgy {
				methods = []string{"session/resume", "session/resume"}
			}
			for turn, method := range methods {
				if turn == 1 {
					model = "next-model"
					if rt == RuntimeDsh {
						model = `["deepseek-official","next-model"]`
					}
					req.Model = model
				}
				var snapshots []Usage
				var started int
				result, err := engine.Run(ctx, req, func(e Event) {
					if e.Kind == KindStarted {
						started++
					}
					if e.Kind == KindUsage && e.Usage != nil {
						snapshots = append(snapshots, *e.Usage)
					}
				})
				if started != 1 {
					t.Fatalf("turn %d started events = %d, want 1", turn, started)
				}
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
				precreated, _ := os.ReadFile(filepath.Join(home, "precreate"))
				lines := strings.Split(strings.TrimSpace(string(precreated)), "\n")
				if len(lines) != 1 || !strings.Contains(lines[0], "--project ") || !strings.Contains(lines[0], "--input-format stream-json") {
					t.Fatalf("expected exactly one agy project pre-creation, got %q", string(precreated))
				}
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

func TestACPToolClassificationOutputsDiffsAndPlan(t *testing.T) {
	c := acpClient{
		launch: NewAgyRunner("").launch,
		now:    time.Now,
		tools:  make(map[string]acpTool),
	}
	var events []Event
	sink := func(e Event) { events = append(events, e) }

	// 1. Read tool with "File ..." title and locations.
	c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":{"sessionUpdate":"tool_call","toolCallId":"r1","title":"File internal/app/keel/usage.go","kind":"read","locations":[{"path":"internal/app/keel/usage.go"}]}}`)}, "", sink)
	c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":{"sessionUpdate":"tool_call_update","toolCallId":"r1","status":"completed","content":[{"type":"content","content":{"type":"text","text":"package keeldesktop"}}]}}`)}, "", sink)

	// 2. Non-command tool ("other") with no output must not echo its title as result.
	c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":{"sessionUpdate":"tool_call","toolCallId":"t1","title":"Run update_steps","kind":"other","rawInput":{"steps":[{"title":"Step 1","status":"in_progress"}]}}}`)}, "", sink)
	c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed","rawOutput":{"output":"OK"}}}`)}, "", sink)

	// 3. Edit tool carrying Target/Replacement in rawInput synthesizes a unified diff.
	c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":{"sessionUpdate":"tool_call","toolCallId":"e1","title":"File a.go","kind":"edit","rawInput":{"Path":"a.go","Target":"oldLine","Replacement":"newLine"},"locations":[{"path":"a.go"}]}}`)}, "", sink)
	c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":{"sessionUpdate":"tool_call_update","toolCallId":"e1","status":"completed"}}`)}, "", sink)

	// 4. Plan update renders as a readable markdown checklist instead of raw JSON.
	c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":{"sessionUpdate":"plan","entries":[{"content":"Inspect code","status":"completed"},{"content":"Apply fix","status":"in_progress"},{"content":"Run tests","status":"pending"}]}}`)}, "", sink)

	var toolUses, toolResults []string
	var fileChanges []FileChange
	var planText string
	for _, ev := range events {
		switch ev.Kind {
		case KindToolUse:
			toolUses = append(toolUses, ev.Text)
		case KindToolResult:
			toolResults = append(toolResults, ev.Text)
		case KindFileChange:
			fileChanges = append(fileChanges, ev.FileChanges...)
		case KindReasoning:
			planText = ev.Text
		}
	}
	if len(toolUses) != 3 {
		t.Fatalf("tool uses = %v", toolUses)
	}
	if !strings.HasPrefix(toolUses[0], "Read ") || !strings.Contains(toolUses[0], "internal/app/keel/usage.go") {
		t.Fatalf("read tool not classified: %q", toolUses[0])
	}
	if !strings.HasPrefix(toolUses[1], "Tool ") || !strings.Contains(toolUses[1], "Run update_steps") {
		t.Fatalf("other tool not classified: %q", toolUses[1])
	}
	if !strings.HasPrefix(toolUses[2], "Edit ") {
		t.Fatalf("edit tool not classified: %q", toolUses[2])
	}
	if len(toolResults) != 3 || toolResults[0] != "package keeldesktop" || toolResults[1] != "OK" || toolResults[2] != "" {
		t.Fatalf("tool results = %#v", toolResults)
	}
	if len(fileChanges) == 0 || !strings.Contains(fileChanges[0].Diff, "-oldLine") || !strings.Contains(fileChanges[0].Diff, "+newLine") {
		t.Fatalf("synthesized file change diff missing: %+v", fileChanges)
	}
	wantPlan := "- [x] Inspect code\n- [~] Apply fix\n- [ ] Run tests"
	if planText != wantPlan {
		t.Fatalf("plan text = %q, want %q", planText, wantPlan)
	}
}

func TestAgyProjectSessionPrecreationIsIdempotent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	home, ws := t.TempDir(), t.TempDir()
	wsResolved, err := filepath.EvalSymlinks(ws)
	if err != nil {
		wsResolved = ws
	}
	// Pre-seed an existing Antigravity project JSON (like one created by the
	// Antigravity Desktop App) so OneCatch must reuse its exact UUID.
	projectsDir := filepath.Join(home, ".gemini", "config", "projects")
	if err := os.MkdirAll(projectsDir, 0700); err != nil {
		t.Fatal(err)
	}
	const existingProjectID = "6838ffb0-23fa-454f-a735-f042014de817"
	existingProject := `{"id":"` + existingProjectID + `","name":"onecatch","projectResources":{"resources":[{"gitFolder":{"folderUri":"file://` + filepath.ToSlash(wsResolved) + `"}}]}}`
	if err := os.WriteFile(filepath.Join(projectsDir, existingProjectID+".json"), []byte(existingProject), 0600); err != nil {
		t.Fatal(err)
	}

	stub := filepath.Join(home, "agy")
	script := `#!/bin/sh
if [ "$1" = "--project" ]; then
 echo "$*" >> "$HOME/precreate"
 echo '{"event":"init","conversation_id":"agy-proj-1"}'
 exit 0
fi
while IFS= read -r frame; do
 printf '%s\n' "$frame" >> "$HOME/acp.log"
 case "$frame" in
 *'"method":"initialize"'*) echo '{"id":1,"result":{"protocolVersion":1}}';;
 *'"method":"session/resume"'*) echo '{"id":2,"result":{"sessionId":"agy-proj-1"}}';;
 *'"method":"session/set_config_option"'*)
   case "$frame" in
   *'"value":"bad-model"'*) echo '{"id":4,"error":{"code":-32602,"message":"bad model"}}';;
   *'"id":4,'*) echo '{"id":4,"result":{}}';;
   *'"id":5,'*) echo '{"id":5,"result":{}}';;
   esac;;
 *'"method":"session/prompt"'*)
   echo '{"method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"DONE"}}}}'
   echo '{"id":3,"result":{"stopReason":"end_turn"}}';;
 esac
done
`
	if err := os.WriteFile(stub, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(Config{Binaries: map[string]string{string(RuntimeAgy): stub}})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	// 1. Read-only sandbox must fail BEFORE pre-creating any conversation.
	if _, err := engine.Run(ctx, Request{
		Runtime: RuntimeAgy, Workspace: ws, Environment: []string{"HOME=" + home},
		Sandbox: SandboxReadOnly, Prompt: "should fail before create",
	}, nil); err == nil {
		t.Fatal("expected read-only sandbox error")
	}
	if _, err := os.Stat(filepath.Join(home, "precreate")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read-only run should not pre-create session, err=%v", err)
	}

	// 2. First attempt fails during config option setup, but still returns and
	// emits the pre-created session ID so retries stay idempotent.
	var startedIDs []string
	res1, err := engine.Run(ctx, Request{
		Runtime: RuntimeAgy, Workspace: ws, Environment: []string{"HOME=" + home},
		Sandbox: SandboxFull, Model: "bad-model", Prompt: "turn 1",
	}, func(e Event) {
		if e.Kind == KindStarted {
			startedIDs = append(startedIDs, e.Text)
		}
	})
	if err == nil || !strings.Contains(err.Error(), "bad model") {
		t.Fatalf("expected bad model error, got %v", err)
	}
	if res1.SessionID != "agy-proj-1" {
		t.Fatalf("failed first attempt lost session id: %+v", res1)
	}
	if len(startedIDs) != 1 || startedIDs[0] != "agy-proj-1" {
		t.Fatalf("started events = %v, want [agy-proj-1]", startedIDs)
	}

	// 3. Retry using the returned session ID must NOT allocate a second session.
	res2, err := engine.Run(ctx, Request{
		Runtime: RuntimeAgy, Workspace: ws, Environment: []string{"HOME=" + home},
		Sandbox: SandboxFull, Model: "good-model", ResumeSessionID: res1.SessionID, Prompt: "turn 1 retry",
	}, nil)
	if err != nil || !res2.Succeeded || res2.SessionID != "agy-proj-1" || res2.FinalMessage != "DONE" {
		t.Fatalf("retry result = %+v, err = %v", res2, err)
	}

	precreateRaw, err := os.ReadFile(filepath.Join(home, "precreate"))
	if err != nil {
		t.Fatal(err)
	}
	precreateLines := strings.Split(strings.TrimSpace(string(precreateRaw)), "\n")
	if len(precreateLines) != 1 {
		t.Fatalf("expected exactly 1 pre-creation, got %d: %s", len(precreateLines), precreateRaw)
	}
	if !strings.Contains(precreateLines[0], "--project "+existingProjectID) || !strings.Contains(precreateLines[0], "--dangerously-skip-permissions") {
		t.Fatalf("unexpected pre-create args: %s", precreateLines[0])
	}
	entries, err := os.ReadDir(projectsDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected existing project json to be reused without duplicates, got %v %v", entries, err)
	}
}

func TestAgyProjectSessionFallsBackWhenFlagsUnsupported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	home, ws := t.TempDir(), t.TempDir()
	stub := filepath.Join(home, "agy")
	script := `#!/bin/sh
if [ "$1" = "--project" ]; then
 echo "flags provided but not defined: -input-format" >&2
 exit 2
fi
while IFS= read -r frame; do
 case "$frame" in
 *'"method":"initialize"'*) echo '{"id":1,"result":{"protocolVersion":1}}';;
 *'"method":"session/new"'*) echo '{"id":2,"result":{"sessionId":"fallback-s"}}';;
 *'"method":"session/set_config_option"'*) echo '{"id":4,"result":{}}';;
 *'"method":"session/prompt"'*)
   echo '{"method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"OK"}}}}'
   echo '{"id":3,"result":{"stopReason":"end_turn"}}';;
 esac
done
`
	if err := os.WriteFile(stub, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(Config{Binaries: map[string]string{string(RuntimeAgy): stub}})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	res, err := engine.Run(ctx, Request{
		Runtime: RuntimeAgy, Workspace: ws, Environment: []string{"HOME=" + home},
		Sandbox: SandboxWorkspaceWrite, Prompt: "hello",
	}, nil)
	if err != nil || !res.Succeeded || res.SessionID != "fallback-s" || res.FinalMessage != "OK" {
		t.Fatalf("fallback result = %+v, err = %v", res, err)
	}
}

func TestACPMessageAndReasoningStreamsSplitAcrossTools(t *testing.T) {
	clock := time.Date(2026, 12, 26, 21, 29, 0, 0, time.UTC)
	c := acpClient{
		launch: NewAgyRunner("").launch,
		now: func() time.Time {
			clock = clock.Add(time.Second)
			return clock
		},
		tools: make(map[string]acpTool),
	}
	var events []Event
	sink := func(e Event) { events = append(events, e) }

	// Turn sequence: thought 1 -> intermediate message -> tool call -> thought 2 -> final reply.
	c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"Think 1"}}}`)}, "", sink)
	c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Waiting for tests..."}}}`)}, "", sink)
	c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":{"sessionUpdate":"tool_call","toolCallId":"cmd-1","title":"Run git status","kind":"execute","rawInput":{"CommandLine":"git status --short"}}}`)}, "", sink)
	c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":{"sessionUpdate":"tool_call_update","toolCallId":"cmd-1","status":"completed","rawOutput":{"output":"clean"}}}`)}, "", sink)
	c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"Think 2"}}}`)}, "", sink)
	c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"All done."}}}`)}, "", sink)
	c.finishTurn("end_turn", "", "", sink)

	var msgStreams, reasonStreams []string
	var msgEndCount, reasonEndCount int
	var toolAt, finalMsgAt time.Time
	for _, ev := range events {
		switch {
		case ev.Kind == KindMessage && ev.Phase == StreamDelta:
			msgStreams = append(msgStreams, ev.StreamID)
			if ev.Text == "All done." {
				finalMsgAt = ev.At
			}
		case ev.Kind == KindMessage && ev.Phase == StreamEnd:
			msgEndCount++
		case ev.Kind == KindReasoning && ev.Phase == StreamDelta:
			reasonStreams = append(reasonStreams, ev.StreamID)
		case ev.Kind == KindReasoning && ev.Phase == StreamEnd:
			reasonEndCount++
		case ev.Kind == KindToolUse:
			toolAt = ev.At
		}
	}
	if len(msgStreams) != 2 || msgStreams[0] != "agy-message-1" || msgStreams[1] != "agy-message-2" {
		t.Fatalf("message streams = %v, want [agy-message-1 agy-message-2]", msgStreams)
	}
	if len(reasonStreams) != 2 || reasonStreams[0] != "agy-reasoning-1" || reasonStreams[1] != "agy-reasoning-2" {
		t.Fatalf("reasoning streams = %v, want [agy-reasoning-1 agy-reasoning-2]", reasonStreams)
	}
	if msgEndCount != 2 || reasonEndCount != 2 {
		t.Fatalf("stream ends: msg=%d reasoning=%d, want 2 each", msgEndCount, reasonEndCount)
	}
	if !finalMsgAt.After(toolAt) {
		t.Fatalf("final message at %v must come after tool at %v", finalMsgAt, toolAt)
	}
	if got := c.result().FinalMessage; got != "All done." {
		t.Fatalf("FinalMessage = %q, want %q", got, "All done.")
	}
}

// Each notification must reach the sink before the next one, even when
// agy reuses a message ID and two consecutive chunks have the same text.
func TestAgyACPStreamsBeforePromptResponse(t *testing.T) {
	c := acpClient{launch: NewAgyRunner("").launch, now: time.Now}
	var events []Event
	sink := func(e Event) { events = append(events, e) }
	for _, part := range []struct {
		update, text, stream string
		kind                 EventKind
	}{
		{"agent_thought_chunk", "检查", "agy-reasoning-1", KindReasoning},
		{"agent_thought_chunk", "依赖", "agy-reasoning-1", KindReasoning},
		{"agent_message_chunk", "继续。", "agy-message-1", KindMessage},
		{"agent_message_chunk", "继续。", "agy-message-1", KindMessage},
	} {
		params, err := json.Marshal(map[string]any{"update": map[string]any{
			"sessionUpdate": part.update, "messageId": "same-id",
			"content": map[string]string{"type": "text", "text": part.text},
		}})
		if err != nil {
			t.Fatal(err)
		}
		before := len(events)
		c.handleNotification(acpEnvelope{Method: "session/update", Params: params}, "", sink)
		if len(events) == before {
			t.Fatalf("%s was buffered", part.update)
		}
		got := events[len(events)-1]
		if got.Kind != part.kind || got.Phase != StreamDelta || got.StreamID != part.stream || got.Text != part.text {
			t.Fatalf("unexpected live event: %+v", got)
		}
	}
	c.finishTurn("end_turn", "", "", sink)
	if got := events[len(events)-1]; got.Kind != KindResult || got.Text != "继续。继续。" {
		t.Fatalf("unexpected terminal result: %+v", got)
	}
}

func TestDshArkCLIModel(t *testing.T) {
	_, model, _, err := dshRunSettings(Request{Provider: "arkcli-agent-plan", Model: "deepseek-v4.1-flash-1214"})
	if err != nil || model != `["arkcli-agent-plan","deepseek-v4.1-flash-1214"]` {
		t.Fatalf("model = %q, err = %v", model, err)
	}
}

func TestAgyInterruptionKeepsRealErrors(t *testing.T) {
	for _, tc := range []struct {
		name, stop, output            string
		cancel, failBefore, wantError bool
	}{
		{name: "unsolicited", stop: "cancelled", wantError: true},
		{name: "real failure during cancel", stop: "error", cancel: true, wantError: true},
		{name: "earlier silent failure", stop: "cancelled", cancel: true, failBefore: true},
		{name: "tool diagnostics", stop: "cancelled", cancel: true, output: "exit status 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			turn, closeTurn := context.WithCancel(ctx)
			c := acpClient{launch: NewAgyRunner("").launch, now: time.Now, tools: make(map[string]acpTool), runCtx: ctx, turnCtx: turn, turnCancel: closeTurn}
			var events []Event
			sink := func(e Event) { events = append(events, e) }
			notify := func(update string) {
				c.handleNotification(acpEnvelope{Method: "session/update", Params: json.RawMessage(`{"update":` + update + `}`)}, "", sink)
			}
			notify(`{"sessionUpdate":"tool_call","kind":"execute","toolCallId":"cmd"}`)
			if tc.cancel && !tc.failBefore {
				cancel()
			}
			notify(`{"sessionUpdate":"tool_call_update","toolCallId":"cmd","status":"failed","rawOutput":"` + tc.output + `"}`)
			if tc.failBefore {
				cancel()
			}
			c.closePendingElicitations()
			c.finishTurn(tc.stop, "", "", sink)
			if c.succeeded || len(events) < 2 || events[1].Kind != KindToolResult || !events[1].Failed || events[1].Text != tc.output {
				t.Fatalf("tool failure missing: %+v", events)
			}
			if tc.wantError {
				if len(events) != 4 || events[2].Kind != KindError || events[3].Kind != KindResult || !events[3].Failed {
					t.Fatalf("lost terminal failure: %+v", events)
				}
			} else if len(events) != 2 {
				t.Fatalf("unexpected cancellation error: %+v", events)
			}
		})
	}
}

func TestDshResumeResponseIdentity(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	for _, id := range []string{"prior", "other"} {
		t.Run(id, func(t *testing.T) {
			dir := t.TempDir()
			stub := filepath.Join(dir, "dsh")
			script := `#!/bin/sh
while IFS= read -r frame; do
 echo "$frame" >> frames
 case "$frame" in
 *'"method":"initialize"'*) echo '{"id":1,"result":{"protocolVersion":1}}';;
 *'"method":"session/resume"'*) echo '{"id":2,"result":{"sessionId":"` + id + `"}}';;
 *'"method":"session/prompt"'*)
   echo '{"id":2,"error":{"message":"session is already owned by an active write handle"}}'
   echo '{"id":3,"result":{"stopReason":"end_turn"}}';;
 *) exit 1;;
 esac
done
`
			if err := os.WriteFile(stub, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			result, err := NewDshRunner(stub).Run(ctx, Request{Workspace: dir, Environment: []string{"HOME=" + dir}, SkipProjectRegistration: true, ResumeSessionID: "prior", Prompt: "once"}, nil)
			raw, _ := os.ReadFile(filepath.Join(dir, "frames"))
			prompts := strings.Count(string(raw), "session/prompt")
			if errors.Is(err, ErrDshSessionBusy) || (id == "prior" && (err != nil || !result.Succeeded || prompts != 1)) || (id == "other" && (err == nil || prompts != 0)) {
				t.Fatalf("unsafe resume: %v %s", err, raw)
			}
		})
	}
}
