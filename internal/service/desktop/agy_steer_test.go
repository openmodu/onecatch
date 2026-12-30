package desktop

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	domaintasks "github.com/openmodu/onecatch/internal/domain/tasks"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

// Agy reports a silent tool failure, then acknowledges session/cancel on the
// outstanding prompt. Drive this through the same queue endpoint as the phone.
func TestHostedAgySteerDuringTool(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	stub := filepath.Join(home, "agy")
	if err := os.WriteFile(stub, []byte(`#!/bin/sh
trap '' INT
if [ "$1" = "--project" ]; then
 echo '{"event":"init","conversation_id":"same"}'
 exit
fi
while IFS= read -r frame; do
 case "$frame" in
 *'"method":"initialize"'*) echo '{"id":1,"result":{"protocolVersion":1,"agentCapabilities":{"promptCapabilities":{"image":true}}}}';;
 *'"method":"session/resume"'*'"sessionId":"same"'*) echo '{"id":2,"result":{}}';;
 *'"method":"session/set_config_option"'*)
   case "$frame" in
   *'"id":4,'*) echo '{"id":4,"result":{}}';;
   *'"id":5,'*) echo '{"id":5,"result":{}}';;
   *'"id":6,'*) echo '{"id":6,"result":{}}';;
   esac;;
 *'"method":"session/prompt"'*)
   printf '%s\n' "$frame" >> "$HOME/prompts"
   case "$frame" in
   *'"text":"previous"'*)
     echo '{"method":"session/update","params":{"update":{"sessionUpdate":"tool_call","toolCallId":"test","kind":"execute","title":"go test"}}}';;
   *) echo '{"id":3,"result":{"stopReason":"end_turn"}}';;
   esac;;
 *'"method":"session/cancel"'*)
   echo '{"method":"session/update","params":{"update":{"sessionUpdate":"tool_call_update","toolCallId":"test","status":"failed"}}}'
   echo '{"id":3,"result":{"stopReason":"cancelled","usage":{"inputTokens":17,"outputTokens":4}}}';;
 *) exit 1;;
 esac
done
`), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	engine := agentrun.NewEngine(agentrun.Config{Binaries: map[string]string{"agy": stub}})
	app, _ := newLocalTestApp(t, engine)
	host := &hostedRuns{app: app}
	ws, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: ws.ID, WorkflowID: directAgentWorkflowID, Title: "steer", Prompt: "start", Harness: "agy"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	wait := func(status string, turns int) worker.SharedRun {
		t.Helper()
		for {
			v, err := host.Get(ctx, run.ID, worker.TranscriptWindow{})
			if err != nil {
				t.Fatal(err)
			}
			if v.Status == status && v.TurnCount == turns && (status != "running" || len(v.Events) > 0 && v.Events[len(v.Events)-1].Kind == agentrun.KindToolUse) {
				return v
			}
			if ctx.Err() != nil {
				t.Fatalf("waiting for %s, turn %d, got %+v", status, turns, v)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	wait("succeeded", 1)
	image := filepath.Join(home, "input.png")
	if err := os.WriteFile(image, []byte("\x89PNG\r\n\x1a\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SubmitRunMessage(ctx, run.ID, RunMessageInput{Resume: ResumeRunInput{Instruction: "previous"}, AttachmentPaths: []string{image}}); err != nil {
		t.Fatal(err)
	}
	wait("running", 2)
	queue, err := host.Queue(ctx, run.ID, "correction")
	if err != nil || len(queue) != 1 {
		t.Fatalf("queue: %+v, %v", queue, err)
	}
	if _, err := host.SteerQueued(ctx, run.ID, queue[0].ID); err != nil {
		t.Fatal(err)
	}
	v := wait("succeeded", 3)
	var messages, interrupted int
	for _, e := range v.Events {
		if e.Kind == agentrun.KindError || e.Failed {
			t.Errorf("unexpected failure on steer: %+v", e)
		}
		if e.Kind == agentrun.KindToolResult && strings.HasSuffix(e.StreamID, ":agy-tool-test") && e.Text == "已中断" {
			interrupted++
		}
		if e.Kind == "user_message" && e.Text == "correction" {
			messages++
		}
	}
	if v.Error != "" || v.Result.SessionID != "same" || v.Result.Usage.InputTokens != 17 || interrupted != 1 || messages != 1 || len(v.Queued) != 0 {
		t.Errorf("interrupted=%d messages=%d result=%+v queue=%+v error=%q", interrupted, messages, v.Result, v.Queued, v.Error)
	}
	frames, err := os.ReadFile(filepath.Join(home, "prompts"))
	if err != nil || strings.Count(string(frames), "previous") != 1 || strings.Count(string(frames), `"type":"image"`) != 1 || strings.Count(string(frames), `"text":"correction"`) != 1 {
		t.Fatalf("unexpected ACP prompts: %s, %v", frames, err)
	}
}

func TestLegacyAgyInterruption(t *testing.T) {
	at := time.Now()
	step := domainworkflows.StepRun{Runtime: "agy", Status: domainworkflows.StepRunInterrupted, Error: context.Canceled.Error(),
		StartedAt: at.Add(-time.Second), FinishedAt: at.Add(time.Second)}
	views := []RuntimeEventView{
		{Kind: "tool_result", StreamID: "agy-tool-1", Failed: true, At: at.Add(-time.Millisecond).Format(time.RFC3339Nano)},
		{Kind: "tool_result", StreamID: "agy-tool-2", Failed: true, Text: "exit 1", At: at.Format(time.RFC3339Nano)},
		{Kind: "tool_result", StreamID: "agy-tool-3", Failed: true, At: at.Add(time.Millisecond).Format(time.RFC3339Nano)},
		{Kind: "usage"},
		{Kind: "error", Text: "Antigravity CLI stopped: cancelled"},
		{Kind: "result", Failed: true},
	}
	if !legacyAgyCancellation(step, views) {
		t.Fatal("missed interrupted turn")
	}
	if got := restoreAgyCancellation(step, views, nil); len(got) != 4 || !got[2].Failed {
		t.Fatalf("no steer evidence: %+v", got)
	}
	got := restoreAgyCancellation(step, views, []domainworkflows.WorkflowEvent{{Type: "instruction.steered", At: at}})
	if len(got) != 4 || !got[0].Failed || !got[1].Failed || got[2].Failed || got[2].Text != "已中断" || got[3].Kind != "usage" {
		t.Fatalf("interrupted history: %+v", got)
	}
	step.Status = domainworkflows.StepRunFailed
	if legacyAgyCancellation(step, views) {
		t.Fatal("suppressed an unsolicited cancellation")
	}
	run := domainworkflows.Run{Status: domainworkflows.RunPaused, PauseReason: "interrupted", LastError: context.Canceled.Error()}
	if view := hostedRunView(run, domaintasks.Task{Harness: "agy"}, false); view.Error != "" || view.Status != "paused" {
		t.Fatalf("intermediate pause: %+v", view)
	}
}
