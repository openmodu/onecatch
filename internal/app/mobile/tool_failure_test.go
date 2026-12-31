package mobile

import (
	"testing"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"

	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestSilentToolResultsStayPaired(t *testing.T) {
	for _, id := range []string{"", "step:command"} {
		rows := transcript(mobile.RunView{Events: []agentrun.Event{
			{Kind: agentrun.KindToolUse, StreamID: id, Text: "rg missing"},
			{Kind: agentrun.KindToolResult, StreamID: id, Failed: true},
			{Kind: agentrun.KindToolUse, Text: "pwd"},
			{Kind: agentrun.KindToolResult, Text: "/repo"},
		}})
		if len(rows) != 1 || len(rows[0].tools) != 2 {
			t.Fatalf("unexpected rows: %+v", rows)
		}
		first, second := rows[0].tools[0], rows[0].tools[1]
		if !first.settled || !first.failed || len(first.details) != 1 || first.details[0].text != "" || second.failed || !second.settled || len(second.details) != 1 || second.details[0].text != "/repo" {
			t.Fatalf("id %q: misplaced result: %+v", id, rows[0].tools)
		}
	}
}

func TestFailedEditCountsOnceWithFileChange(t *testing.T) {
	rows := transcript(mobile.RunView{Events: []agentrun.Event{
		{Kind: agentrun.KindToolUse, StreamID: "s:agy-tool-call_1", Text: "Edit"},
		{Kind: agentrun.KindFileChange, StreamID: "s:agy-files-call_1", Text: "main.go", Failed: true},
		{Kind: agentrun.KindToolResult, StreamID: "s:agy-tool-call_1", Text: "target content not found", Failed: true},
		{Kind: agentrun.KindFileChange, StreamID: "s:agy-files-call_2", Text: "other.go", Failed: true},
	}})
	if len(rows) != 1 || len(rows[0].tools) != 3 {
		t.Fatalf("lost file detail: %+v", rows)
	}
	if got := processSummary(rows[0]); got.tools != 2 || got.failed != 2 {
		t.Fatalf("counted a failed edit twice: %+v", got)
	}
}

func TestMobileCommandFailureVisibleWithoutOutput(t *testing.T) {
	a := &client{page: conversation, expanded: map[string]bool{}, run: mobile.RunView{ID: "test", Status: "succeeded", Runtime: "codex", Events: []agentrun.Event{
		{Kind: agentrun.KindToolUse, StreamID: "test", Text: "go test"},
		{Kind: agentrun.KindToolResult, StreamID: "test", Phase: agentrun.StreamEnd, Failed: true, CommandFailure: &agentrun.CommandFailure{ExitCode: 1}},
	}}}
	a.scroll = kit.MessageScroller(nil, 88, a.row)
	a.setMessages()
	ui := windowtest.New(t, window.Options{Width: 360, Height: 730, Content: &mobileRoot{a, el.Root(a)}})
	ui.Click("运行了 1 个工具 · 1 次工具报错")
	ui.Click("执行命令 · go test")
	ui.Want("命令退出码 1")
}
