package desktop

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	workflows "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/repo/workspacelock"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"github.com/openmodu/onecatch/pkg/localfile"
)

func TestEarliestAddressedStep(t *testing.T) {
	d := workflows.Definition{Steps: []workflows.Step{{ID: "implement"}, {ID: "review"}}, Edges: []workflows.Edge{{From: "implement", To: "review"}}}
	if got := earliestStep(d, []string{"review", "implement"}); got != "implement" {
		t.Fatalf("earliest = %s", got)
	}
}

func TestSubmitRunMessageUsesBackendActivity(t *testing.T) {
	engine := &fifoEngine{started: make(chan agentrun.Request, 4), release: make(chan struct{})}
	service, _ := newLocalTestApp(t, engine)
	ctx := context.Background()
	workspace, err := service.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := service.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: "single_agent", Title: "Follow up", Prompt: "start", Harness: "codex", Sandbox: "read-only", WorktreeMode: "project"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := service.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-engine.started:
	case <-time.After(3 * time.Second):
		t.Fatal("run did not start")
	}
	persisted, err := service.SubmitRunMessage(ctx, run.ID, RunMessageInput{Resume: ResumeRunInput{Instruction: "queued while running"}})
	if err != nil || !persisted {
		t.Fatalf("active followup: %v %v", persisted, err)
	}
	detail, err := service.GetRunDetail(ctx, run.ID)
	if err != nil || !detail.Active || len(detail.Instructions) != 1 || detail.Instructions[0].Content != "queued while running" {
		t.Fatalf("followup: %+v %v", detail, err)
	}
	persisted, err = service.SubmitRunMessage(ctx, run.ID, RunMessageInput{Resume: ResumeRunInput{Instruction: "step message"}, StepIDs: []string{"execute"}})
	if err != nil || !persisted {
		t.Fatalf("step followup: %v %v", persisted, err)
	}
	detail, err = service.GetRunDetail(ctx, run.ID)
	if err != nil || len(detail.Instructions) != 2 || detail.Instructions[1].StepID != "execute" {
		t.Fatalf("step message: %+v %v", detail, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if persisted, err := service.SubmitRunMessage(cancelled, run.ID, RunMessageInput{Resume: ResumeRunInput{Instruction: "cancelled"}, Steer: true}); err == nil || persisted {
		t.Fatalf("cancelled send: %v %v", persisted, err)
	}
}

func TestFollowUpsRunOneMessagePerTurn(t *testing.T) {
	ctx := context.Background()
	engine := &fifoEngine{started: make(chan agentrun.Request, 8), release: make(chan struct{}, 8)}
	service, _ := newLocalTestApp(t, engine)
	workspace, err := service.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := service.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: "single_agent", Title: "FIFO", Prompt: "initial", Harness: "codex", Sandbox: "read-only", WorktreeMode: "project"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := service.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	next := func() agentrun.Request {
		t.Helper()
		select {
		case request := <-engine.started:
			return request
		case <-time.After(3 * time.Second):
			t.Fatal("next turn did not start")
			return agentrun.Request{}
		}
	}
	next()
	texts := []string{"first follow-up", "second follow-up", "third follow-up"}
	var ids []string
	for _, text := range texts {
		item, err := service.QueueFollowUp(ctx, run.ID, InstructionInput{Content: text})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, item.ID)
	}
	for i, text := range texts {
		engine.release <- struct{}{}
		request := next()
		if request.ResumeSessionID != "session_fifo" {
			t.Fatalf("lost session: %+v", request)
		}
		for j, other := range texts {
			if strings.Contains(request.Prompt, other) != (i == j) {
				t.Fatalf("turn %d wanted only %q, got %q", i, text, request.Prompt)
			}
		}
		detail, err := service.GetRunDetail(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for j, item := range detail.Instructions {
			status := workflows.InstructionPending
			if j <= i {
				status = workflows.InstructionApplied
			}
			if item.ID != ids[j] || item.Status != status {
				t.Fatalf("turn %d reordered/drained queue: %+v", i, detail.Instructions)
			}
		}
	}
	engine.release <- struct{}{}
	deadline := time.Now().Add(3 * time.Second)
	for service.isActive(run.ID) {
		if time.Now().After(deadline) {
			t.Fatal("final turn did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// A stopped instance sends directly without a pending queue record.
	persisted, err := service.SubmitRunMessage(ctx, run.ID, RunMessageInput{Resume: ResumeRunInput{Instruction: "direct continuation"}})
	if err != nil || !persisted {
		t.Fatalf("idle send: %v %v", persisted, err)
	}
	request := next()
	if !strings.Contains(request.Prompt, "direct continuation") {
		t.Fatalf("direct message missing: %q", request.Prompt)
	}
	detail, err := service.GetRunDetail(ctx, run.ID)
	if err != nil || len(detail.Instructions) != 4 {
		t.Fatalf("direct send not durable: %+v %v", detail.Instructions, err)
	}
	for _, item := range detail.Instructions {
		if item.Status == workflows.InstructionPending {
			t.Fatalf("idle send entered queue: %+v", item)
		}
	}
	engine.release <- struct{}{}
}

func TestSubmitRunMessageAfterDesktopCrash(t *testing.T) {
	ctx := t.Context()
	a, store := newLocalTestApp(t, completingEngine{})
	ws, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := a.CreateTask(ctx, CreateTaskInput{WorkspaceID: ws.ID, WorkflowID: "single_agent", Title: "recover", Prompt: "start", Harness: "codex", WorktreeMode: "project"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := a.orchestrator.StartTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := a.resolveTaskWorkspace(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	msg := RunMessageInput{Resume: ResumeRunInput{Instruction: "continue once"}}
	reject := func() {
		t.Helper()
		if saved, err := a.SubmitRunMessage(ctx, run.ID, msg); saved || err == nil {
			t.Fatalf("unsafe send: %v %v", saved, err)
		}
		d, err := a.GetRunDetail(ctx, run.ID)
		if err != nil || d.Run.Status != workflows.RunRunning || len(d.Instructions) != 0 {
			t.Fatalf("changed running task: %v", err)
		}
	}
	reject()
	release, err := workspacelock.New(store.Data.Paths.Locks).Acquire(ctx, bound.LockID, bound.Path, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	reject()
	if _, err := a.orchestrator.RecoverRun(ctx, run.ID); err == nil {
		t.Fatal("recovered a live owner")
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.Data.Paths.Locks, bound.LockID+".lock")
	lock := workspacelock.Metadata{WorkspaceID: bound.LockID, WorkspacePath: bound.Path, RunID: "other", PID: 2147483647}
	if err := localfile.WriteJSONAtomic(path, lock); err != nil {
		t.Fatal(err)
	}
	reject()
	lock.RunID = run.ID
	if err := localfile.WriteJSONAtomic(path, lock); err != nil {
		t.Fatal(err)
	}
	if saved, err := a.SubmitRunMessage(ctx, run.ID, msg); !saved || err != nil {
		t.Fatalf("recovery: %v %v", saved, err)
	}
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		d, err := a.GetRunDetail(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Active {
			if d.Run.Status != workflows.RunCompleted || len(d.Instructions) != 1 || d.Instructions[0].Content != "continue once" {
				t.Fatalf("status=%s instructions=%v", d.Run.Status, d.Instructions)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("recovered turn did not finish")
}

func TestSteerInstructionAfterDesktopCrash(t *testing.T) {
	ctx := t.Context()
	engine := &fifoEngine{started: make(chan agentrun.Request, 4), release: make(chan struct{})}
	a, store := newLocalTestApp(t, engine)
	ws, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := a.CreateTask(ctx, CreateTaskInput{WorkspaceID: ws.ID, WorkflowID: directAgentWorkflowID, Title: "recover queue", Prompt: "initial", WorktreeMode: "project"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := a.orchestrator.StartTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := a.resolveTaskWorkspace(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	var selected string
	for _, text := range []string{"first pending", "selected pending", "last pending"} {
		item, err := a.QueueFollowUp(ctx, run.ID, InstructionInput{Content: text})
		if err != nil {
			t.Fatal(err)
		}
		if text == "selected pending" {
			selected = item.ID
		}
	}
	release, err := workspacelock.New(store.Data.Paths.Locks).Acquire(ctx, bound.LockID, bound.Path, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SteerInstruction(ctx, run.ID, selected); err == nil {
		t.Fatal("stole live run")
	}
	before, err := a.GetRunDetail(ctx, run.ID)
	if err != nil || before.Run.Status != workflows.RunRunning || len(before.Instructions) != 3 {
		t.Fatal("changed live run", err)
	}
	for _, event := range before.Events {
		if event.Type == "instruction.steered" {
			t.Fatal("recorded a failed steer")
		}
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	lock := workspacelock.Metadata{WorkspaceID: bound.LockID, WorkspacePath: bound.Path, RunID: run.ID, PID: 2147483647}
	if err := localfile.WriteJSONAtomic(filepath.Join(store.Data.Paths.Locks, bound.LockID+".lock"), lock); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SteerInstruction(ctx, run.ID, selected); err != nil {
		t.Fatal(err)
	}
	select {
	case req := <-engine.started:
		if !strings.Contains(req.Prompt, "selected pending") || strings.Contains(req.Prompt, "first pending") || strings.Contains(req.Prompt, "last pending") {
			t.Fatal("wrong instruction claimed")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no resumed turn")
	}
	items, err := store.Repos.Workflows.ListInstructions(ctx, run.ID)
	if err != nil || len(items) != 3 {
		t.Fatalf("queue: %v %v", items, err)
	}
	for _, item := range items {
		if item.ID == selected {
			if item.Status != workflows.InstructionApplied {
				t.Fatal("not applied")
			}
		} else if !item.FollowUp || item.Status != workflows.InstructionPending {
			t.Fatal("unselected message changed")
		}
	}
}
