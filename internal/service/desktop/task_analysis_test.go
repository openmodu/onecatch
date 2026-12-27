package desktop

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type taskAnalysisRunner struct {
	output string
	onRun  func(agentrun.Request)
}

func (r *taskAnalysisRunner) Runtime() agentrun.Runtime { return agentrun.RuntimeCodex }
func (r *taskAnalysisRunner) Available() bool           { return true }
func (r *taskAnalysisRunner) Run(_ context.Context, request agentrun.Request, _ agentrun.Sink) (agentrun.Result, error) {
	if r.onRun != nil {
		r.onRun(request)
	}
	return agentrun.Result{Succeeded: true, FinalMessage: r.output}, nil
}

func TestAnalyzeTaskDetails(t *testing.T) {
	for _, scenario := range []string{"success", "invalid", "concurrent edit"} {
		t.Run(scenario, func(t *testing.T) {
			app, _ := newLocalTestApp(t, completingEngine{})
			ctx := context.Background()
			workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: directAgentWorkflowID, Harness: string(agentrun.RuntimeCodex), Prompt: "修复登录后页面空白"})
			if err != nil {
				t.Fatal(err)
			}
			runner := &taskAnalysisRunner{output: `{"title":"修复登录白屏","category":"fix"}`}
			runner.onRun = func(request agentrun.Request) {
				if request.Sandbox != agentrun.SandboxReadOnly || request.ResumeSessionID != "" || !strings.Contains(request.Prompt, task.Prompt) {
					t.Fatalf("unexpected analysis request: %+v", request)
				}
				if scenario == "concurrent edit" {
					if _, err := app.UpdateTaskDetails(ctx, task.ID, "用户修改", "feat"); err != nil {
						t.Fatal(err)
					}
				}
			}
			if scenario == "invalid" {
				runner.output = `{"title":"错误输出","category":"unknown"}`
			}
			app.runtimes.mu.Lock()
			app.runtimes.engine = agentrun.NewEngineWithRunners(runner)
			app.runtimes.mu.Unlock()
			result, err := app.AnalyzeTaskDetails(ctx, task.ID)
			saved, readErr := app.store.Repos.Tasks.GetTask(ctx, task.ID)
			if readErr != nil {
				t.Fatal(readErr)
			}
			switch scenario {
			case "success":
				if err != nil || result.Title != "修复登录白屏" || saved.Category != "fix" || saved.CategorySource != "ai" || saved.Status != task.Status {
					t.Fatalf("result=%+v saved=%+v err=%v", result, saved, err)
				}
				updated, err := app.UpdateTaskDetails(ctx, task.ID, saved.Title, "docs")
				if err != nil || updated.CategorySource != "" {
					t.Fatalf("manual override source: %+v %v", updated, err)
				}
			case "invalid":
				if err == nil || saved.Title != task.Title || saved.Category != task.Category {
					t.Fatalf("invalid output changed task: %+v %v", saved, err)
				}
			case "concurrent edit":
				if err == nil || saved.Title != "用户修改" || saved.Category != "feat" {
					t.Fatalf("AI overwrote edit: %+v %v", saved, err)
				}
			}
		})
	}
}

func TestParseAnalyzedTaskDetails(t *testing.T) {
	for _, input := range []string{`{"title":"Fix login","category":"fix"}`, "```json\n{\"title\":\"Fix login\",\"category\":\"fix\"}\n```"} {
		if _, err := parseAnalyzedTaskDetails(input); err != nil {
			t.Fatal(err)
		}
	}
	for _, input := range []string{`{}`, `{"title":"","category":"fix"}`, `{"title":"Fix login","category":"invalid"}`, `{"title":"Fix login","category":""}`, `not JSON`} {
		if _, err := parseAnalyzedTaskDetails(input); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}

func TestAgyTaskTitlesUseSandboxedScratchDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	app, _ := newLocalTestApp(t, completingEngine{})
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	ws, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: ws.ID, WorkflowID: directAgentWorkflowID, Harness: "codex", Prompt: "Fix login"})
	if err != nil {
		t.Fatal(err)
	}
	task.Harness, task.Sandbox = "agy", "full"
	if err := app.store.Repos.Tasks.SaveTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	stub := filepath.Join(t.TempDir(), "agy")
	const script = `#!/bin/sh
[ "$*" = "acp --sandbox" ] || exit 1
pwd >> "$0.dirs"
while IFS= read -r frame; do
 case "$frame" in
 *'"method":"initialize"'*) echo '{"id":1,"result":{"protocolVersion":1}}';;
 *'"method":"session/new"'*) echo '{"id":2,"result":{"sessionId":"s"}}';;
 *'"method":"session/set_config_option"'*)
   id=$(printf '%s' "$frame" | sed 's/.*"id":\([0-9]*\).*/\1/')
   echo "{\"id\":$id,\"result\":{}}";;
 *'"method":"session/prompt"'*)
   case "$frame" in
   *'Generate a concise task title'*) title='Login repair';;
   *) title='{\"title\":\"Login repair\",\"category\":\"fix\"}';;
   esac
   echo '{"id":90,"method":"session/request_permission","params":{"sessionId":"s","toolCall":{"toolCallId":"tool"},"options":[{"optionId":"yes","kind":"allow_once"},{"optionId":"no","kind":"reject_once"}]}}';;
 *'"optionId":"no"'*)
   printf '{"method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"%s"}}}}\n' "$title"
   echo '{"id":3,"result":{"stopReason":"end_turn"}}';;
 *) exit 1;;
 esac
done
`
	if err := os.WriteFile(stub, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	app.runtimes.mu.Lock()
	app.runtimes.engine = agentrun.NewEngineWithRunners(agentrun.NewAgyRunner(stub))
	app.runtimes.mu.Unlock()
	got, err := app.AnalyzeTaskDetails(ctx, task.ID)
	if err != nil || got.Title != "Login repair" || got.Category != "fix" {
		t.Fatalf("manual analysis: %q %q %v", got.Title, got.Category, err)
	}
	if title := app.generateTaskTitle(ctx, ws.Path, domainworkflows.Definition{}, CreateTaskInput{Harness: "agy", Prompt: task.Prompt}); title != "Login repair" {
		t.Fatalf("automatic title = %q", title)
	}
	data, err := os.ReadFile(stub + ".dirs")
	dirs := strings.Split(strings.TrimSpace(string(data)), "\n")
	if err != nil || len(dirs) != 2 || dirs[0] == dirs[1] {
		t.Fatalf("scratch directories = %q, err=%v", data, err)
	}
	for _, dir := range dirs {
		if _, err := os.Stat(dir); dir == ws.Path || !os.IsNotExist(err) {
			t.Fatalf("expected cleaned scratch directory, got %s", dir)
		}
	}
}
