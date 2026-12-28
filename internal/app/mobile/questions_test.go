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

func TestQuestionAnswerHistory(t *testing.T) {
	a := &client{}
	req := &agentrun.UserInputRequest{ID: "request", Questions: []agentrun.UserInputQuestion{
		{ID: "scope", Question: "系统？", Options: []agentrun.UserInputOption{{Label: "macOS"}}},
		{ID: "key", Question: "密钥", IsSecret: true},
		{ID: "detail", Question: "补充说明"},
	}}
	response := &agentrun.UserInputResponse{Answers: map[string]string{"detail": "关闭后重开", "scope": "macOS", "key": "secret"}}
	a.run.Events = []agentrun.Event{
		{Kind: agentrun.KindUserInputRequest, UserInput: req},
		{Kind: agentrun.KindUserInputResolved, UserInput: req, UserInputResponse: response},
	}
	for _, status := range []string{"running", "succeeded"} {
		a.run.Status = status
		got := transcript(a.run)
		if len(got) != 1 || got[0].question != nil || got[0].label != "我" || got[0].body != "系统？\n\nmacOS\n\n补充说明\n\n关闭后重开" {
			t.Fatalf("%s: unexpected answer history: %+v", status, got)
		}
		a.run.Events = a.run.Events[1:]
	}
	for _, r := range []agentrun.UserInputResponse{{Cancelled: true, Answers: response.Answers}, {Closed: true, Answers: response.Answers}, {Answers: map[string]string{"key": "secret"}}} {
		a.run.Events = []agentrun.Event{{Kind: agentrun.KindUserInputResolved, UserInput: req, UserInputResponse: &r, Text: "raw"}}
		if len(transcript(a.run)) != 0 {
			t.Fatal("unexpected answer for dismissed or secret request")
		}
	}
	// A later turn reusing the same question ID must still render its active card.
	nextReq := &agentrun.UserInputRequest{ID: "request", Questions: []agentrun.UserInputQuestion{{ID: "next", Question: "下一步？"}}}
	a.run.Status = "running"
	a.run.Events = []agentrun.Event{
		{Kind: agentrun.KindUserInputRequest, UserInput: req},
		{Kind: agentrun.KindUserInputResolved, UserInput: req, UserInputResponse: response},
		{Kind: agentrun.KindUserInputRequest, UserInput: nextReq},
	}
	got := transcript(a.run)
	if len(got) != 2 || got[1].question == nil || got[1].body != "下一步？" {
		t.Fatalf("reused question ID hidden by earlier answer: %+v", got)
	}
}
