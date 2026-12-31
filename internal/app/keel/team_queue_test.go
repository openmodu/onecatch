package keeldesktop

import (
	"context"
	"testing"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type teamQueueEngine struct {
	started chan struct{}
	release chan struct{}
}

func (e teamQueueEngine) Run(ctx context.Context, req agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
	e.started <- struct{}{}
	select {
	case <-e.release:
		return agentrun.Result{Succeeded: true, FinalMessage: `{"verdict":"pass","summary":"done"}`}, nil
	case <-ctx.Done():
		return agentrun.Result{}, ctx.Err()
	}
}

func TestTeamConversationPendingQueue(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.team.view = "job"
	a.prompt = "工作台草稿"
	a.team.loading = true // Keep the test focused on the selected session.
	engine := teamQueueEngine{make(chan struct{}, 3), make(chan struct{}, 3)}
	q := teamrun.New(a.ctx, a.backend.service.DataRoot(), engine, nil)
	defer q.Close()
	defer close(engine.release)
	job := team.Job{ID: "job", WorkspaceID: "project", Title: "Team", Prompt: "当前执行", WorkflowID: "single_agent", Harness: "codex", Sandbox: "read-only", Status: "running"}
	id, err := q.Prepare(job, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	job.RunID, job.TaskID = id, id
	a.team.jobID = job.ID
	a.team.snapshot.Jobs = []team.Job{job}
	a.team.history.runID = id
	if err = q.Enqueue(a.ctx, id, "", false); err != nil {
		t.Fatal(err)
	}
	awaitStart := func() {
		t.Helper()
		select {
		case <-engine.started:
		case <-time.After(3 * time.Second):
			t.Fatal("agent not started")
		}
	}
	awaitStart()
	updates := make(chan func(), 10)
	a.postUpdate = func(f func()) { updates <- f }
	drain := func() {
		t.Helper()
		select {
		case f := <-updates:
			f()
		case <-time.After(3 * time.Second):
			t.Fatal("session read timed out")
		}
		if a.team.log.err != "" {
			t.Fatal(a.team.log.err)
		}
	}
	a.ui.Preferences.ChatFontSize = "large"
	a.openTeamTask(id)
	drain()
	if a.team.detail.ui.Preferences.ChatFontSize != "large" {
		t.Fatal("team session ignored the current chat font size")
	}
	offset := a.team.log.offset
	thread := a.team.threads[id]
	thread.draft = "稍后汇总"
	router, frame, click := alignmentRouter(el.Root(a), 1100, 850, 1)
	check := func(label string, want bool) {
		t.Helper()
		frame()
		if _, ok := findReviewNode(router.AppendSemantics(nil), label); ok != want {
			t.Fatalf("%q visible=%t, want %t; waiting=%+v", label, ok, want, a.team.log.waiting)
		}
	}
	check("待执行的后续消息", false)
	send, ok := alignmentButton(router.AppendSemantics(nil), "发送")
	if !ok {
		t.Fatal("missing follow-up send button")
	}
	// Hold a snapshot taken before the send. Finishing it after the send
	// callback must trigger a fresh read without waiting for the next tick.
	a.pollTeamConversation()
	var stale func()
	select {
	case stale = <-updates:
	case <-time.After(3 * time.Second):
		t.Fatal("initial poll timed out")
	}
	click(send.Bounds)
	drain()
	stale()
	drain()
	if thread.draft != "" || thread.err != "" || a.team.log.offset != offset || len(a.team.log.waiting) != 1 {
		t.Fatalf("send: %+v, log: %+v", thread, a.team.log)
	}
	check("待发送队列 · 1", true)
	check("稍后汇总", true)
	thread.draft = "下一条草稿"
	if err = q.Enqueue(a.ctx, id, "检查变更", false); err != nil {
		t.Fatal(err)
	}
	a.pollTeamConversation()
	drain()
	check("待发送队列 · 2", true)
	check("检查变更", true)
	original := a.team.detail
	for _, label := range []string{"任务概览", "关闭概览"} {
		btn, ok := alignmentButton(router.AppendSemantics(nil), label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		click(btn.Bounds)
		frame()
		check("原始请求", label == "任务概览")
		check("待发送队列 · 2", true)
		if a.team.detail != original || thread.draft != "下一条草稿" {
			t.Fatal("opening overview replaced the active transcript or draft")
		}
	}
	if a.team.log.waiting[0].Instruction != "稍后汇总" || a.team.log.waiting[1].Instruction != "检查变更" {
		t.Fatal("queue order changed")
	}
	a.closeTeamTask()
	check("待发送队列 · 2", true)
	a.loadTeamHistory(false)
	drain()
	check("待发送队列 · 2", true)
	a.openTeamTask(id)
	drain()
	check("待发送队列 · 2", true)
	for _, want := range []int{1, 0} {
		engine.release <- struct{}{}
		deadline := time.Now().Add(3 * time.Second)
		for {
			s, err := q.Read(id)
			if err != nil {
				t.Fatal(err)
			}
			if s.Status == "queued" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("turn did not finish: %s", s.Status)
			}
			time.Sleep(time.Millisecond)
		}
		a.pollTeamConversation()
		drain()
		if len(a.team.log.waiting) != want+1 {
			t.Fatal("the next turn should stay visible until the scheduler claims it")
		}
		if err = q.Pump(a.ctx); err != nil {
			t.Fatal(err)
		}
		awaitStart()
		a.pollTeamConversation()
		drain()
		if len(a.team.log.waiting) != want {
			t.Fatalf("waiting=%+v", a.team.log.waiting)
		}
		check("待执行的后续消息", want > 0)
	}
	if thread.draft != "下一条草稿" || a.prompt != "工作台草稿" {
		t.Fatal("queue refresh changed drafts")
	}
}

func TestTeamConversationFixedSandbox(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	c := newConversation(a.ctx, a.backend)
	t.Cleanup(c.cancel)
	c.runID = "ts_review"
	a.team.detail = c
	a.team.log.sandbox = "read-only"
	a.team.log.sandboxFixed = true
	_, frame, _ := alignmentRouter(el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return a.teamFollowUp(cx, c.runID, nil) })), 1100, 850, 1)
	frame()
	thread := a.team.threads[a.team.detail.runID]
	if thread == nil || thread.access != nil {
		t.Fatal("fixed review should show the access label without a picker")
	}
	a.team.log.sandboxFixed = false
	frame()
	if thread.access == nil {
		t.Fatal("ordinary read-only session lost its permission picker")
	}
}
