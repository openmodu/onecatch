package keeldesktop

import (
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/ui/el"
	domaintasks "github.com/openmodu/onecatch/internal/domain/tasks"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	desktopservice "github.com/openmodu/onecatch/internal/service/desktop"
	"github.com/openmodu/onecatch/internal/service/desktop/runstream"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func assertUserMessages(t *testing.T, tx *transcript, want ...string) {
	t.Helper()
	var got []string
	for _, item := range buildConversationEntries(tx.visible()) {
		if item.user {
			got = append(got, item.text)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("user messages = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("user messages = %q, want %q", got, want)
		}
	}
}

func TestTranscriptRestoresLegacyUserBubblesWithoutDuplicatingRefreshes(t *testing.T) {
	at := time.Now().UTC()
	detail := desktopservice.RunDetail{
		Task: domaintasks.Task{Prompt: "initial", CreatedAt: at},
		Events: []desktopservice.WorkflowEventView{
			{Seq: 2, Type: "run.resumed", Payload: `{"instruction":"hello"}`, At: at.Add(time.Second).Format(time.RFC3339Nano)},
			{Seq: 4, Type: "run.resumed", Payload: `{"instruction":"hello"}`, At: at.Add(2 * time.Second).Format(time.RFC3339Nano)},
			{Seq: 6, Type: "run.resumed", Payload: `{"instruction":""}`},
			{Seq: 7, Type: "run.resumed", Payload: `invalid`},
		},
	}
	tx := newTranscript()
	tx.detail(detail)
	tx.detail(detail)
	// A live state snapshot has no event history. Keep restored legacy turns.
	tx.detail(desktopservice.RunDetail{Task: detail.Task})
	assertUserMessages(t, tx, "initial", "hello", "hello")
}

func TestTranscriptShowsInstructionsOnlyAfterApplication(t *testing.T) {
	tx := newTranscript()
	detail := desktopservice.RunDetail{Task: domaintasks.Task{Prompt: "initial"}, Instructions: []domainworkflows.Instruction{{ID: "queued", Content: "remove me", Status: domainworkflows.InstructionPending, CreatedAt: time.Now()}}}
	tx.detail(detail)
	assertUserMessages(t, tx, "initial")
	detail.Instructions[0].Status = domainworkflows.InstructionApplied
	detail.Instructions[0].AppliedAt = time.Now().Add(time.Second)
	tx.detail(detail)
	tx.detail(detail)
	assertUserMessages(t, tx, "initial", "remove me")
	// A pending snapshot must also remove a bubble from an earlier snapshot.
	detail.Instructions[0].Status = domainworkflows.InstructionPending
	tx.detail(detail)
	assertUserMessages(t, tx, "initial")
	detail.Instructions[0].Status = domainworkflows.InstructionRemoved
	tx.detail(detail)
	assertUserMessages(t, tx, "initial")
	detail.Instructions = nil
	tx.detail(detail)
	assertUserMessages(t, tx, "initial")
}

func TestTranscriptReconcilesLiveHistoryAndRepeatedFrames(t *testing.T) {
	tx := newTranscript()
	at := time.Now().UTC()
	f := runstream.Frame{StepRunID: "step", Seq: 1, Event: agentrun.Event{Kind: agentrun.KindMessage, StreamID: "answer", Phase: agentrun.StreamSnapshot, Revision: 2, Text: "Hello", At: at}}
	tx.frame(f)
	// A late disk read must not erase tokens that were already painted.
	tx.history([]desktopservice.RuntimeEventView{{StepRunID: "step", Seq: 1, Kind: "message", StreamID: "answer", Revision: 1, Text: "Hel", At: at.Format(time.RFC3339Nano)}})
	f.Phase, f.Revision, f.Text = agentrun.StreamDelta, 3, " world"
	tx.frame(f)
	tx.frame(f)
	items := tx.visible()
	if len(items) != 1 || items[0].text != "Hello world" || !items[0].streaming {
		t.Fatalf("live items = %+v", items)
	}
	f.Phase, f.Revision, f.Text = agentrun.StreamEnd, 4, "Hello world!"
	tx.frame(f)
	f.Phase, f.Revision, f.Text = agentrun.StreamSnapshot, 3, "Hello world"
	tx.frame(f)
	if got := tx.visible()[0]; got.text != "Hello world!" || got.streaming {
		t.Fatalf("finished entry = %+v", got)
	}
}

func TestTranscriptPreservesStreamedTextOnEmptyStreamEnd(t *testing.T) {
	tx := newTranscript()
	at := time.Now().UTC()
	tx.frame(runstream.Frame{StepRunID: "step", Seq: 1, Event: agentrun.Event{Kind: agentrun.KindMessage, StreamID: "dsh-message-1", Phase: agentrun.StreamDelta, Revision: 1, Text: "第一段", At: at}})
	tx.frame(runstream.Frame{StepRunID: "step", Seq: 2, Event: agentrun.Event{Kind: agentrun.KindMessage, StreamID: "dsh-message-1", Phase: agentrun.StreamDelta, Revision: 2, Text: "第二段", At: at}})
	tx.frame(runstream.Frame{StepRunID: "step", Seq: 3, Event: agentrun.Event{Kind: agentrun.KindMessage, StreamID: "dsh-message-1", Phase: agentrun.StreamEnd, Revision: 3, Text: "", At: at}})
	items := tx.visible()
	if len(items) != 1 || items[0].text != "第一段第二段" || items[0].streaming {
		t.Fatalf("expected empty StreamEnd to preserve streamed text, got %+v", items)
	}
}

func TestTranscriptSeparatesStepsWithEqualStreamIDs(t *testing.T) {
	tx := newTranscript()
	for _, step := range []string{"first", "second"} {
		tx.frame(runstream.Frame{StepRunID: step, Event: agentrun.Event{Kind: agentrun.KindMessage, StreamID: "one", Phase: agentrun.StreamEnd, Revision: 1, Text: step}})
	}
	if len(tx.visible()) != 2 {
		t.Fatalf("merged different steps: %+v", tx.visible())
	}
}

func TestTranscriptResolvedRequestsStayResolvedAfterLateHistory(t *testing.T) {
	tx := newTranscript()
	p := &agentrun.PermissionRequest{ID: "permission", ToolName: "shell"}
	q := &agentrun.UserInputRequest{ID: "question"}
	tx.frame(runstream.Frame{Seq: 2, Event: agentrun.Event{Kind: agentrun.KindPermissionResolved, Permission: p}})
	tx.frame(runstream.Frame{Seq: 4, Event: agentrun.Event{Kind: agentrun.KindUserInputResolved, UserInput: q}})
	tx.history([]desktopservice.RuntimeEventView{{Seq: 1, Kind: "permission_request", Permission: p}, {Seq: 3, Kind: "user_input_request", UserInput: q}})
	if len(tx.visible()) != 0 {
		t.Fatalf("resolved cards reappeared: %+v", tx.visible())
	}
}

func TestTranscriptRequestIDsAreScopedToStep(t *testing.T) {
	tx := newTranscript()
	q := &agentrun.UserInputRequest{ID: "modu-input-1"}
	p := &agentrun.PermissionRequest{ID: "permission-1"}
	tx.history([]desktopservice.RuntimeEventView{
		{StepRunID: "old", Seq: 1, Kind: "user_input_request", UserInput: q},
		{StepRunID: "old", Seq: 2, Kind: "user_input_resolved", UserInput: q},
		{StepRunID: "old", Seq: 3, Kind: "permission_request", Permission: p},
		{StepRunID: "old", Seq: 4, Kind: "permission_resolved", Permission: p},
		{StepRunID: "new", Seq: 1, Kind: "user_input_request", UserInput: q},
		{StepRunID: "new", Seq: 2, Kind: "permission_request", Permission: p},
	})
	visible := tx.visible()
	if len(visible) != 2 {
		t.Fatalf("new requests hidden by previous step: %+v", visible)
	}
	for _, e := range visible {
		if e.step != "new" {
			t.Fatalf("old request reappeared: %+v", e)
		}
	}
}

func TestCodexQuestionAnswerSurvivesHistoryReplay(t *testing.T) {
	tx := newTranscript()
	q := &agentrun.UserInputRequest{ID: "codex-question", Async: true, Questions: []agentrun.UserInputQuestion{{ID: "q", Question: "Which scope?"}, {ID: "secret", Question: "Token?", IsSecret: true}}}
	response := &agentrun.UserInputResponse{Answers: map[string]string{"q": "small", "secret": "private"}}
	tx.frame(runstream.Frame{StepRunID: "step", Seq: 2, Event: agentrun.Event{Kind: agentrun.KindUserInputResolved, UserInput: q, UserInputResponse: response}})
	tx.history([]desktopservice.RuntimeEventView{{StepRunID: "step", Seq: 1, Kind: "user_input_request", UserInput: q}, {StepRunID: "step", Seq: 2, Kind: "user_input_resolved", UserInput: q, UserInputResponse: response}})
	rows := tx.visible()
	if len(rows) != 1 || !rows[0].user || rows[0].text != "Which scope?\n\nsmall" || rows[0].question != nil {
		t.Fatalf("answer history: %+v", rows)
	}
}

func TestDirectInstructionIsVisibleBeforeDispatchClaimsIt(t *testing.T) {
	tx := newTranscript()
	at := time.Now()
	detail := desktopservice.RunDetail{Task: domaintasks.Task{Prompt: "initial", CreatedAt: at}, Instructions: []domainworkflows.Instruction{{ID: "direct", Content: "send now", Status: domainworkflows.InstructionReady, CreatedAt: at.Add(time.Second)}}}
	tx.detail(detail)
	assertUserMessages(t, tx, "initial", "send now")
	detail.Instructions[0].Status = domainworkflows.InstructionApplied
	detail.Instructions[0].AppliedAt = at.Add(2 * time.Second)
	tx.detail(detail)
	assertUserMessages(t, tx, "initial", "send now")
}

func TestDshBusySessionVisibleUntilResume(t *testing.T) {
	for _, message := range []string{`open DeepSeek Harness session: {"data":{"details":"session is already owned by an active write handle"}}`, "dsh_session_busy: s"} {
		tx := newTranscript()
		d := desktopservice.RunDetail{Run: domainworkflows.Run{ID: "r", Status: domainworkflows.RunPaused, PauseReason: "dsh_turn_failed", LastError: message, UpdatedAt: time.Now()}}
		a := app{detail: &d}
		tx.detail(d)
		tx.detail(d)
		rows := buildConversationEntries(tx.visible())
		if len(rows) != 1 || rows[0].kind != agentrun.KindError || !strings.Contains(rows[0].text, "消息未发送") || a.canResumeEmpty() {
			t.Fatalf("missing busy notice or unsafe resume: %+v", rows)
		}
		d.Run.Status = domainworkflows.RunRunning
		tx.detail(d)
		if len(tx.visible()) != 0 {
			t.Fatal("stale busy notice")
		}
		d.Run.Status = domainworkflows.RunPaused
		d.Run.PauseReason = "interrupted"
		if !a.canResumeEmpty() {
			t.Fatal("ordinary resume disabled")
		}
	}
}

func TestTranscriptHidesPreWindowUserMessagesUntilFullHistoryLoads(t *testing.T) {
	base := time.Date(2026, 12, 26, 7, 0, 0, 0, time.UTC)
	omittedEnd := base.Add(10 * time.Minute)
	detail := desktopservice.RunDetail{
		Run:  domainworkflows.Run{ID: "run-long", Status: domainworkflows.RunCompleted},
		Task: domaintasks.Task{Prompt: "initial prompt", CreatedAt: base},
		Events: []desktopservice.WorkflowEventView{
			{Seq: 1, Type: "run.resumed", Payload: `{"instruction":"legacy earlier"}`, At: base.Add(2 * time.Minute).Format(time.RFC3339Nano)},
		},
		Instructions: []domainworkflows.Instruction{
			{ID: "inst-1", Content: "earlier turn", Status: domainworkflows.InstructionApplied, CreatedAt: base.Add(5 * time.Minute), AppliedAt: base.Add(5 * time.Minute)},
			{ID: "inst-2", Content: "kept turn", Status: domainworkflows.InstructionApplied, CreatedAt: omittedEnd.Add(time.Second), AppliedAt: omittedEnd.Add(time.Second)},
		},
		RuntimeEvents: []desktopservice.RuntimeEventView{
			{StepRunID: "step-22", Seq: 1, Kind: "message", Text: "reply 22", At: omittedEnd.Add(5 * time.Second).Format(time.RFC3339Nano)},
		},
		RuntimeEventsTotal:         500,
		RuntimeEventsOmittedBefore: omittedEnd.Format(time.RFC3339Nano),
	}

	tx := newTranscript()
	tx.detail(detail)
	assertUserMessages(t, tx, "kept turn")
	rows := buildConversationEntries(tx.visible())
	if len(rows) != 2 || !rows[0].user || rows[0].text != "kept turn" || rows[1].text != "reply 22" {
		t.Fatalf("windowed rows = %+v, want only kept turn and reply 22", rows)
	}

	// A partial live runstate update carries no RuntimeEventsTotal; it must not
	// re-expose earlier user messages before full history has been loaded.
	tx.detail(desktopservice.RunDetail{Run: detail.Run, Task: detail.Task, Instructions: detail.Instructions})
	assertUserMessages(t, tx, "kept turn")

	// Loading full history reveals all earlier turns in chronological order.
	tx.history([]desktopservice.RuntimeEventView{
		{StepRunID: "step-1", Seq: 1, Kind: "message", Text: "reply 1", At: base.Add(time.Minute).Format(time.RFC3339Nano)},
		{StepRunID: "step-2", Seq: 1, Kind: "message", Text: "reply 2", At: base.Add(3 * time.Minute).Format(time.RFC3339Nano)},
		{StepRunID: "step-3", Seq: 1, Kind: "message", Text: "reply 3", At: omittedEnd.Format(time.RFC3339Nano)},
		detail.RuntimeEvents[0],
	})
	tx.markComplete()
	assertUserMessages(t, tx, "initial prompt", "legacy earlier", "earlier turn", "kept turn")
	full := buildConversationEntries(tx.visible())
	var texts []string
	for _, r := range full {
		texts = append(texts, r.text)
	}
	want := []string{"initial prompt", "reply 1", "legacy earlier", "reply 2", "earlier turn", "reply 3", "kept turn", "reply 22"}
	if strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Fatalf("full conversation = %q, want %q", texts, want)
	}
}

func TestWindowedConversationShowsTopLoaderAndResetsScrollerOnTaskSwitch(t *testing.T) {
	a := conversationFixture(t)
	base := time.Date(2026, 12, 26, 7, 0, 0, 0, time.UTC)
	omittedEnd := base.Add(10 * time.Minute)
	detail := desktopservice.RunDetail{
		Run:  domainworkflows.Run{ID: "windowed-run", Status: domainworkflows.RunCompleted},
		Task: domaintasks.Task{ID: "hello", Prompt: "initial hidden prompt", CreatedAt: base},
		Instructions: []domainworkflows.Instruction{
			{ID: "i1", Content: "hidden earlier follow-up", Status: domainworkflows.InstructionApplied, CreatedAt: base.Add(5 * time.Minute), AppliedAt: base.Add(5 * time.Minute)},
			{ID: "i2", Content: "visible kept follow-up", Status: domainworkflows.InstructionApplied, CreatedAt: omittedEnd.Add(time.Second), AppliedAt: omittedEnd.Add(time.Second)},
		},
		RuntimeEvents: []desktopservice.RuntimeEventView{
			{StepRunID: "step-22", Seq: 1, Kind: "message", Text: "visible reply 22", At: omittedEnd.Add(2 * time.Second).Format(time.RFC3339Nano)},
		},
		RuntimeEventsTotal:         500,
		RuntimeEventsOmittedBefore: omittedEnd.Format(time.RFC3339Nano),
	}
	a.transcript = newTranscript()
	a.runID = detail.Run.ID
	a.applyRunDetail(detail, nil)

	router, frame, click := alignmentRouter(el.Root(a), 1120, 900, 1)
	nodes := router.AppendSemantics(nil)
	btn, ok := findSkillControl(nodes, "加载更早的记录")
	if !ok {
		t.Fatal("missing top history loader button for windowed conversation")
	}
	if _, found := alignmentNode(nodes, "用户消息：hidden earlier follow-up", false); found {
		t.Fatal("pre-window user bubble leaked above windowed reply")
	}
	if _, found := alignmentNode(nodes, "用户消息：visible kept follow-up", false); !found {
		t.Fatal("kept turn user bubble missing")
	}

	// Clicking the top button marks history loading without waiting for scroll.
	a.historyLoading = map[string]bool{a.runID: false}
	click(btn)
	if !a.historyLoading[a.runID] {
		t.Fatal("clicking top history loader did not start loading")
	}
	frame()
	if _, found := findSkillControl(router.AppendSemantics(nil), "加载更早的记录"); found {
		t.Fatal("load button remained clickable while loading")
	}
	if _, found := alignmentNode(router.AppendSemantics(nil), "正在加载更早的记录…", false); !found {
		t.Fatal("loading indicator missing while history load is in flight")
	}

	// Completing full history removes the loader and renders earlier turns.
	delete(a.historyLoading, a.runID)
	a.transcript.history([]desktopservice.RuntimeEventView{
		{StepRunID: "step-1", Seq: 1, Kind: "message", Text: "earlier reply", At: omittedEnd.Format(time.RFC3339Nano)},
		detail.RuntimeEvents[0],
	})
	a.transcript.markComplete()
	a.detail.RuntimeEventsTotal = 2
	a.detail.RuntimeEvents = append([]desktopservice.RuntimeEventView{{StepRunID: "step-1", Seq: 1, Kind: "message", Text: "earlier reply", At: omittedEnd.Format(time.RFC3339Nano)}}, detail.RuntimeEvents...)
	a.detail.RuntimeEventsOmittedBefore = ""
	a.syncMessages()
	frame()
	frame()
	nodes = router.AppendSemantics(nil)
	if _, found := findSkillControl(nodes, "加载更早的记录"); found {
		t.Fatal("history loader remained after full history loaded")
	}
	if _, found := alignmentNode(nodes, "用户消息：hidden earlier follow-up", false); !found {
		t.Fatal("earlier user bubble did not appear after full history loaded")
	}

	// Switching tasks replaces the scroller so stale top-reached state cannot
	// block OnReachTop in the next conversation.
	prevScroller := a.scroller
	a.resetTask("modu")
	if a.scroller == prevScroller || a.scroller == nil {
		t.Fatal("resetTask reused previous scroller instance")
	}
}
