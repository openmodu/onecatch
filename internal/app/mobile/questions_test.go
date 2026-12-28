package mobile

import (
	"testing"

	"github.com/dyike/keel/ui/kit"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestQuestionDraftRefresh(t *testing.T) {
	a := &client{page: conversation}
	a.scroll = kit.MessageScroller(nil, 96, a.row)
	a.run.ID, a.run.Status = "run", "running"
	req := &agentrun.UserInputRequest{ID: "thread/turn/item", Async: true, Questions: []agentrun.UserInputQuestion{
		{ID: "scope", Question: "作用范围？", Options: []agentrun.UserInputOption{{Label: "手机"}, {Label: "电脑"}}},
		{ID: "reason", Question: "详细说明"},
	}}
	a.run.Events = []agentrun.Event{{Kind: agentrun.KindUserInputRequest, UserInput: req}}
	a.setMessages()
	d := a.messages[0].question
	d.fields[0].selected = "手机"
	if d.answers() != nil {
		t.Fatal("partial answer")
	}
	d.fields[1].text = "  保留草稿  "
	a.run.Events = append(a.run.Events, agentrun.Event{Kind: agentrun.KindToolUse, Text: "Read"})
	a.setMessages()
	if got := a.messages[0].question.answers(); got["scope"] != "手机" || got["reason"] != "保留草稿" {
		t.Fatal(got)
	}
	assertTouchInputStaysOpenWhenKeyboardShrinks(t, "question", "2. 详细说明", a)
	a.run.Events = append(a.run.Events, agentrun.Event{Kind: agentrun.KindUserInputResolved, UserInput: req})
	a.setMessages()
	if len(a.messages) != 1 || a.messages[0].question != nil {
		t.Fatal("resolved request still visible")
	}
	a.run.Events = a.run.Events[:1]
	a.run.Status = "succeeded"
	if len(transcript(a.run)) != 0 {
		t.Fatal("stale request")
	}
	a.run.Status = "running"
	req.Questions[0].IsSecret = true
	if transcript(a.run)[0].question != nil {
		t.Fatal("secret requested in unmasked input")
	}
}
