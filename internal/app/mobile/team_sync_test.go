package mobile

import (
	"context"
	"fmt"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/teamlog"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type pollingTeam struct {
	worker.SharedTeam
	worker.Engine
	snapshot     worker.TeamSnapshot
	calls        atomic.Int32
	cancelTest   bool
	cancelCalls  atomic.Int32
	stopped      atomic.Bool
	approvalTest bool
}

func (*pollingTeam) Available(agentrun.Runtime) bool { return false }

func (p *pollingTeam) Snapshot(context.Context) (worker.TeamSnapshot, error) {
	// The scheduler's snapshot can lag the session log.
	snap := p.snapshot
	snap.ServerTime = time.Now().UTC()
	return snap, nil
}

func (p *pollingTeam) JobAction(_ context.Context, id string, input worker.TeamJobActionInput) error {
	if id != "j1" || input.Action != "cancel" || input.TaskID != "ts_1" || input.Attempt == nil || *input.Attempt != 8 {
		return fmt.Errorf("wrong job or turn")
	}
	if p.cancelCalls.Add(1) == 1 {
		return fmt.Errorf("json: unknown field \"taskId\"")
	}
	return nil
}

func (p *pollingTeam) Session(_ context.Context, id string, offset int64) (worker.TeamSessionView, error) {
	call := p.calls.Add(1)
	view := worker.TeamSessionView{Session: teamlog.Session{ID: "ts_1", JobID: "j1", Status: "running"}}
	view.Session.Updated = p.snapshot.State.Jobs[0].LastActivityAt.Add(time.Duration(call) * time.Second)
	if id != view.Session.ID {
		return view, fmt.Errorf("unexpected session %s", id)
	}
	if p.approvalTest {
		view.Session.Attempt = 1
		view.NextOffset = 125
		perm := &agentrun.PermissionRequest{ID: "cmd/1", ToolName: "shell"}
		if offset == 0 {
			view.Records = []teamlog.Record{{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindPermissionRequest, Permission: perm}}}
		}
		return view, nil
	}
	if p.cancelTest {
		view.Session.Attempt = 8
		view.Session.Harness = "codex"
		view.NextOffset = 125
		if offset == 0 {
			view.Records = []teamlog.Record{{Turn: 8, Owner: true, Event: agentrun.Event{Text: "检查脚本"}}}
		}
		if p.stopped.Load() {
			view.Session.Status = "cancelled"
		} else if p.cancelCalls.Load() == 2 {
			view.Session.Status = "cancelling"
		}
		return view, nil
	}
	switch {
	case call == 1 && offset == 0:
		view.Session.Status = "queued"
		view.Session.Branch = "feat/team"
	case call == 2 && offset == 0:
		view.NextOffset = 125
		view.Records = []teamlog.Record{
			{Turn: 1, Owner: true, Event: agentrun.Event{Text: "测试构建脚本"}},
			{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "cmd", Text: `bash {"command":"go test ./..."}`}},
		}
	case call == 3 && offset == 125:
		view.NextOffset = 350
		view.Records = []teamlog.Record{
			{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "cmd", Text: "ok"}},
			{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindMessage, StreamID: "msg", Phase: agentrun.StreamDelta, Text: "测试通过"}},
		}
	case call >= 4 && offset == 350:
		// Session metadata is saved separately, after the last log append.
		view.Session.Status = "completed"
		view.NextOffset = 350
	default:
		return view, fmt.Errorf("request %d at unexpected offset %d", call, offset)
	}
	return view, nil
}

func TestTeamCancelButtons(t *testing.T) {
	host := &pollingTeam{cancelTest: true}
	a, w := openTeamTestHost(t, host)
	waitTeamSession(t, a, w, "running", 125)
	w.Click("中断")
	for deadline := time.Now().Add(2 * time.Second); a.team.busy && time.Now().Before(deadline); {
		w.Render()
		time.Sleep(10 * time.Millisecond)
	}
	if host.cancelCalls.Load() != 1 || a.toast != "" {
		t.Fatal("stop did not send exactly one cancellation or reported false success")
	}
	w.Want("电脑端暂不支持取消任务")
	a.loadTeamSession()
	w.Click("会话操作")
	w.Click("取消任务")
	waitTeamSession(t, a, w, "cancelling", 125)
	w.WantNot("电脑端暂不支持取消任务")
	w.WantNot("中断")
	w.Click("会话详情")
	w.Want("取消中")
	if a.team.session.poll == nil || host.cancelCalls.Load() != 2 {
		t.Fatal("stopped polling before the agent exited")
	}
	host.stopped.Store(true)
	waitTeamSession(t, a, w, "cancelled", 125)
	if a.team.session.poll != nil {
		t.Fatal("cancelled task continued polling")
	}
	w.Want("已取消")
	w.Click("关闭")
	w.Click("会话操作")
	w.WantNot("取消任务")
	w.WantNot("重新执行")
}

func openPollingTeam(t *testing.T) (*client, *windowtest.App) {
	return openTeamTestHost(t, &pollingTeam{})
}

func openTeamTestHost(t *testing.T, host *pollingTeam) (*client, *windowtest.App) {
	t.Helper()
	a := teamTestClient(t)
	a.mode = "team"
	a.team.view = "activity"
	a.team.snapshot.State.Jobs[0].Status = "queued"
	host.snapshot = a.team.snapshot
	server := worker.NewServer("mac", "Mac", "secret", nil, host, 1)
	server.SetSharedTeam(host)
	server.EnablePairing("TEAM2345", time.Now().Add(time.Minute), false)
	tls := httptest.NewTLSServer(server.Handler())
	t.Cleanup(tls.Close)
	service, err := mobile.NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Close)
	a.service = service
	a.device, err = service.PairWorker(t.Context(), tls.URL, "TEAM2345")
	if err != nil {
		t.Fatal(err)
	}

	a.refreshTeam(false)
	a.openTeamJob("j1")
	t.Cleanup(func() { a.resetTeamForHost("") })
	return a, windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
}

func waitTeamSession(t *testing.T, a *client, w *windowtest.App, status string, offset int64) {
	t.Helper()
	s := &a.team.session
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		w.Render()
		if s.session.Status == status && s.nextOffset == offset {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("want %s at %d, got %s at %d, err=%q", status, offset, s.session.Status, s.nextOffset, s.err)
}

func TestTeamSessionPollFollowsExecution(t *testing.T) {
	a, w := openPollingTeam(t)
	checkActivity := func(label string) {
		t.Helper()
		s := &a.team.session
		act, active := conversationActiveActivity(s.session.Status, "", s.messages)
		if act.label != label || active != (label != "") {
			t.Fatalf("want activity %q, got %+v active=%v", label, act, active)
		}
	}
	waitTeamSession(t, a, w, "queued", 0)
	checkActivity("排队中")
	w.Want("等待团队调度")
	waitTeamSession(t, a, w, "running", 125)
	checkActivity("运行单元测试")
	w.Want("中断")
	waitTeamSession(t, a, w, "running", 350)
	checkActivity("回复中")
	waitTeamSession(t, a, w, "completed", 350)
	checkActivity("")
	w.WantNot("中断")
	w.Click("会话详情")
	w.Want("已完成")
	s := &a.team.session
	if s.poll != nil || s.cancel != nil {
		t.Fatal("completed session kept fast polling")
	}
	if s.session.Branch != "feat/team" || len(s.records) != 4 || len(s.messages) != 3 || s.messages[2].streaming || s.messages[2].body != "测试通过" {
		t.Fatalf("incorrect final transcript: branch=%q records=%d messages=%+v", s.session.Branch, len(s.records), s.messages)
	}
	a.dismissTeamOverlay()
	w.Click("返回")
	w.Want("最近完成 (1)")
	if a.team.snapshot.State.Jobs[0].Status != "queued" {
		t.Fatal("session updates mutated the host snapshot")
	}
}

func TestTeamSessionPollPausesAndResumes(t *testing.T) {
	a, w := openPollingTeam(t)
	waitTeamSession(t, a, w, "queued", 0)
	s := &a.team.session
	if s.poll == nil {
		t.Fatal("queued session did not schedule a read")
	}
	a.setForeground(false)
	if s.poll != nil || s.cancel != nil || a.team.poll != nil {
		t.Fatal("team polling continued in the background")
	}
	a.setForeground(true)
	waitTeamSession(t, a, w, "running", 125)
	a.setForeground(false)
	a.setForeground(true)
	waitTeamSession(t, a, w, "running", 350)
	if len(s.records) != 4 {
		t.Fatalf("resume did not keep the previous offset: %d records", len(s.records))
	}
	// Close the view with an incremental read outstanding. Its completion
	// cannot modify the previous transcript or schedule another read.
	a.loadTeamSession()
	a.openTeamView("pending")
	w.Render()
	if s.poll != nil || s.cancel != nil || s.loading || s.session.Status != "running" {
		t.Fatal("hidden session still polling or modified after leaving")
	}
}

func TestTeamSessionPollUnchangedAndStreaming(t *testing.T) {
	a := teamTestClient(t)
	s := &a.team.session
	s.taskID = "ts_1"
	view := worker.TeamSessionView{
		Session:    teamlog.Session{ID: s.taskID, Status: "running", Branch: "main"},
		Records:    []teamlog.Record{{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindMessage, StreamID: "m", Phase: agentrun.StreamDelta, Text: "第一段"}}},
		NextOffset: 90,
	}
	if !a.applyTeamSession(view, 0) || len(s.messages) != 1 {
		t.Fatal("missing opening message")
	}
	row, doc := &s.messages[0], s.messages[0].doc
	view.Session.Branch = ""
	view.Records = nil
	if a.applyTeamSession(view, 90) || row != &s.messages[0] || s.session.Branch != "main" {
		t.Fatal("unchanged response rebuilt the transcript or cleared the branch")
	}
	view.NextOffset = 127
	view.Records = []teamlog.Record{{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindMessage, StreamID: "m", Phase: agentrun.StreamDelta, Text: "，第二段"}}}
	if !a.applyTeamSession(view, 90) || len(s.messages) != 1 || s.messages[0].doc != doc || doc.Source() != "第一段，第二段" {
		t.Fatal("incremental reply did not append to the same document")
	}
	view.Records = nil
	view.Session.Status = "failed"
	if !a.applyTeamSession(view, 127) || len(s.messages) != 1 || s.messages[0].streaming {
		t.Fatal("status-only failure left the reply streaming")
	}
}

func TestTeamPollIgnoresClockOnlyChanges(t *testing.T) {
	a := teamTestClient(t)
	a.team.snapshot.State.Jobs[0].Status = "queued"
	if a.teamPollInterval() != 3*time.Second {
		t.Fatal("queued job should use the active refresh interval")
	}
	next := a.team.snapshot
	next.ServerTime = time.Now()
	if !sameTeamSnapshot(a.team.snapshot, next) {
		t.Fatal("server clock alone should not trigger a redraw")
	}
	next.State.Paused = true
	if sameTeamSnapshot(a.team.snapshot, next) {
		t.Fatal("team pause must be visible")
	}
}

func TestTeamSessionPollPreservesReadingPosition(t *testing.T) {
	a := teamTestClient(t)
	a.mode = "team"
	a.openTeamJob("j1")
	view := worker.TeamSessionView{Session: teamlog.Session{ID: "ts_1", Status: "running"}, NextOffset: 1000}
	for i := range 36 {
		view.Records = append(view.Records, teamlog.Record{Turn: i + 1, Owner: true, Event: agentrun.Event{Text: fmt.Sprintf("历史记录 %02d", i)}})
	}
	a.applyTeamSession(view, 0)
	w := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
	w.Scroll("历史记录 32", -450)
	w.Want("回到底部")
	before := w.Find("历史记录 24").Y
	view.Records = []teamlog.Record{{Turn: 36, Event: agentrun.Event{Kind: agentrun.KindMessage, Text: "新回复"}}}
	view.NextOffset = 1100
	a.applyTeamSession(view, 1000)
	if after := w.Find("历史记录 24").Y; after != before {
		t.Fatalf("new reply moved older history from %d to %d", before, after)
	}
	w.Want("回到底部")
}

func teamQuestionClient(t *testing.T) *client {
	t.Helper()
	a := teamTestClient(t)
	a.mode = "team"
	a.openTeamJob("j1")
	q := &agentrun.UserInputRequest{ID: "q", Questions: []agentrun.UserInputQuestion{{ID: "scope", Question: "执行范围"}}}
	a.applyTeamSession(worker.TeamSessionView{
		Session:    teamlog.Session{ID: "ts_1", Status: "running"},
		Records:    []teamlog.Record{{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindUserInputRequest, UserInput: q}}},
		NextOffset: 120,
	}, 0)
	a.team.session.messages[0].question.fields[0].text = "只检查本次提交"
	return a
}

func TestTeamSessionPollPreservesQuestionDraft(t *testing.T) {
	a := teamQuestionClient(t)
	s := &a.team.session
	draft := s.messages[0].question
	assertTouchInputStaysOpenWhenKeyboardShrinks(t, "team-question", "执行范围", a)
	a.applyTeamSession(worker.TeamSessionView{
		Session: s.session, NextOffset: 180,
		Records: []teamlog.Record{{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindReasoning, Text: "等待确认"}}},
	}, 120)
	if got := s.messages[0].question; got != draft || got.fields[0].text != "只检查本次提交" {
		t.Fatal("log append replaced the in-progress answer")
	}
}

func TestTeamOldToolApprovalIsReadOnly(t *testing.T) {
	host := &pollingTeam{approvalTest: true}
	a, w := openTeamTestHost(t, host)
	waitTeamSession(t, a, w, "running", 125)
	w.WantNot("允许一次")
	w.WantNot("拒绝")
}
