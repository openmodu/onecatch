package keeldesktop

import (
	"fmt"
	"testing"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/testutil/teamtest"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestTeamConversationHubFollowUp(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.team.view = "job"
	a.prompt = "工作台草稿"
	a.team.loading = true
	messages := teamtest.Start(t, a.backend.service.DataRoot())
	var err error
	a.team.snapshot, err = a.backend.service.TeamSnapshot(a.ctx)
	if err != nil || !a.team.snapshot.Connected || len(a.team.snapshot.Jobs) != 1 {
		t.Fatalf("hub %v %+v", err, a.team.snapshot)
	}
	id := "T-0001"
	a.team.jobID = id
	a.team.history.runID = id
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
			t.Fatalf("%q visible=%t, want %t", label, ok, want)
		}
	}
	check("待执行的后续消息", false)
	check("添加附件", true)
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
	if thread.draft != "" || thread.err != "" || a.team.log.offset <= offset {
		t.Fatalf("follow-up: %+v, log: %+v", thread, a.team.log)
	}
	select {
	case msg := <-messages:
		if !msg.Thread || msg.Reply != id || msg.Text != "稍后汇总" {
			t.Fatalf("wrong target %+v", msg)
		}
	default:
		t.Fatal("missing hub request")
	}
	check("待发送队列 · 1", false)
	if a.prompt != "工作台草稿" {
		t.Fatal("changed workbench draft")
	}
}

func teamDockFixture(t *testing.T) *app {
	t.Helper()
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.ui.Preferences.Collapsed = false
	a.ui.Preferences.SidebarWidth = 300
	a.team.view = "channel"
	a.team.loading = true
	c := newConversation(a.ctx, a.backend)
	t.Cleanup(c.cancel)
	a.team.detail = c
	const id = "T-0001"
	c.taskID, c.runID = id, id
	c.team.activeStep = id + "-1"
	const title = "检查接口变更并运行回归测试"
	a.team.snapshot.Members = team.DefaultMembers()
	a.team.snapshot.Jobs = []team.Job{{ID: "job", TaskID: id, Title: title, MemberID: "engineer", Status: "running", Enabled: true}}
	a.team.log = teamLog{title: title, jobID: "job", status: "running", harness: "dsh", sandbox: "workspace-write", attempt: 1}
	for i := range 20 {
		k := fmt.Sprint(i)
		c.transcript.items[k] = &entry{key: k, step: c.team.activeStep, seq: int64(i + 1), kind: agentrun.KindMessage, text: "已完成上一组接口检查。"}
	}
	c.transcript.items["call"] = &entry{key: "call", step: c.team.activeStep, seq: 21, kind: agentrun.KindToolUse, text: `Bash {"command":"go test ./...","description":"运行回归测试"}`}
	c.syncMessages()
	c.scroller.ScrollToEnd()
	return a
}

func TestTeamConversationDockAlignment(t *testing.T) {
	applyPalette(false)
	a := teamDockFixture(t)
	for _, width := range []int{1900, 1100, 480} {
		a.ui.Preferences.Collapsed = width == 480
		for _, overview := range []bool{false, true} {
			a.team.overviewOpen = overview
			router, frame, _ := alignmentRouter(el.Root(a), width, 850, 1)
			for range 5 {
				frame()
			}
			nodes := router.AppendSemantics(nil)
			if _, ok := findReviewNode(nodes, "待执行的后续消息"); ok {
				t.Fatal("retired queue visible")
			}
			box, b := findReviewNode(nodes, "消息输入框")
			if !b || box.Desc.Bounds.Min.X < 0 || box.Desc.Bounds.Max.X > width {
				t.Fatalf("width %d composer not visible", width)
			}
			last, ok := alignmentButton(nodes, "执行命令 · 运行回归测试")
			if !ok || last.Bounds.Max.Y > box.Desc.Bounds.Min.Y {
				t.Fatalf("width %d overview %v: tool %v overlaps composer %v", width, overview, last.Bounds, box.Desc.Bounds)
			}
		}
	}
}

func TestTeamConversationCompactProcess(t *testing.T) {
	applyPalette(false)
	a := teamDockFixture(t).team.detail
	step := a.team.activeStep
	group := &entry{key: "trace", step: step, process: []*entry{
		{key: "earlier", step: step, kind: agentrun.KindToolUse, text: `Bash {"command":"git status","description":"检查工作区"}`, settled: true},
		{key: "thought", step: step, kind: agentrun.KindReasoning, text: "过程详情"},
		a.transcript.items["call"],
		{key: "permission", step: step, kind: agentrun.KindPermissionRequest, permission: &agentrun.PermissionRequest{ID: "approval", ToolName: "shell"}},
	}}
	a.entries = []*entry{group}
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return a.processGroup(cx, group) }))
	router, frame, click := alignmentRouter(root, 850, 700, 1)
	check := func(label string, want bool) {
		t.Helper()
		if _, ok := findReviewNode(router.AppendSemantics(nil), label); ok != want {
			t.Fatalf("visibility of %q = %v, want %v", label, ok, want)
		}
	}
	check("执行命令 · 运行回归测试", true)
	check("执行命令 · 检查工作区", false)
	check("过程详情", false)
	check("允许一次", false)
	check("拒绝", false)
	header, ok := alignmentButton(router.AppendSemantics(nil), "处理中 · 2 个工具")
	if !ok {
		t.Fatal("missing process disclosure")
	}
	click(header.Bounds)
	frame()
	check("执行命令 · 检查工作区", true)
	check("过程详情", true)
	check("允许一次", false)
	a.team.activeStep = ""
	frame()
	check("执行命令 · 运行回归测试", false)
	check("过程详情", false)
	check("允许一次", false)
}
