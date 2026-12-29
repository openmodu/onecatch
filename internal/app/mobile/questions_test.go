package mobile

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/window"
	"github.com/openmodu/onecatch/internal/service/mobile"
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

func TestQuestionDraftMultiSelect(t *testing.T) {
	req := &agentrun.UserInputRequest{ID: "agy-input-1", Questions: []agentrun.UserInputQuestion{
		{
			ID:          "q1",
			Question:    "多选测试？",
			MultiSelect: true,
			Options: []agentrun.UserInputOption{
				{Label: "Apple"},
				{Label: "Banana"},
				{Label: "Pear"},
			},
		},
	}}
	d := newQuestionDraft("run-1", req)
	if d == nil || d.answers() != nil {
		t.Fatalf("empty multi-select draft should not be complete: %+v", d)
	}
	d.fields[0].multiSelected = map[string]bool{"Pear": true, "Apple": true}
	if got := d.answers(); got["q1"] != "Apple\nPear" {
		t.Fatalf("expected option order preserved, got %+v", got)
	}
	d.fields[0].text = "  Mango  "
	if got := d.answers(); got["q1"] != "Apple\nPear\nMango" {
		t.Fatalf("expected custom answer appended, got %+v", got)
	}
	d.fields[0].multiSelected = nil
	if got := d.answers(); got["q1"] != "Mango" {
		t.Fatalf("expected custom-only answer, got %+v", got)
	}
}

func TestQuestionCardMultiSelectInteraction(t *testing.T) {
	applyTheme(false)
	a := &client{page: conversation}
	req := &agentrun.UserInputRequest{ID: "agy-input-2", Questions: []agentrun.UserInputQuestion{
		{
			ID:          "q1",
			Question:    "具体是哪些操作失效了？",
			MultiSelect: true,
			Options: []agentrun.UserInputOption{
				{Label: "输入框粘贴"},
				{Label: "拖选复制"},
			},
		},
	}}
	d := newQuestionDraft("run-1", req)
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return a.questionCard(cx, d) }))
	var router input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		root.Layout(layout.Context{Ops: &ops, Now: time.Now(), Source: router.Source(), Constraints: layout.Exact(image.Pt(360, 420)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
		router.Frame(&ops)
	}
	var find func([]input.SemanticNode, string) (image.Rectangle, bool)
	find = func(nodes []input.SemanticNode, label string) (image.Rectangle, bool) {
		for _, n := range nodes {
			if n.Desc.Label == label && !n.Desc.Disabled && n.Desc.Gestures&input.ClickGesture != 0 {
				return n.Desc.Bounds, true
			}
			if b, ok := find(n.Children, label); ok {
				return b, true
			}
		}
		return image.Rectangle{}, false
	}
	click := func(label string) {
		box, ok := find(router.AppendSemantics(nil), label)
		if !ok {
			t.Fatalf("%s missing", label)
		}
		pos := f32.Pt(float32(box.Min.X+box.Dx()/2), float32(box.Min.Y+box.Dy()/2))
		router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pos})
		frame()
		router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pos})
		frame()
		frame()
	}
	a.run.ID = "run-1"
	frame()
	click("提交回答")
	if a.toast != "请回答所有问题后再提交" {
		t.Fatalf("expected incomplete toast on empty submit, got %q", a.toast)
	}
	click("输入框粘贴")
	click("拖选复制")
	if got := d.answers(); got["q1"] != "输入框粘贴\n拖选复制" {
		t.Fatalf("unexpected mobile multi-select answers: %+v", got)
	}
	click("输入框粘贴")
	if got := d.answers(); got["q1"] != "拖选复制" {
		t.Fatalf("unexpected answers after toggle off: %+v", got)
	}
}

func TestRenderMultiSelectQuestionPreview(t *testing.T) {
	dir := os.Getenv("ONECATCH_PREVIEW")
	if dir == "" {
		t.Skip("set ONECATCH_PREVIEW to render mobile question card previews")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	locale.Apply(locale.Chinese())
	a := &client{page: conversation}
	a.scroll = kit.MessageScroller(nil, 96, a.row)
	a.run = mobile.RunView{
		ID:          "agy-run-preview",
		Title:       "修复一下复制 粘贴，又不能用了。",
		WorkspaceID: "onecatch",
		Runtime:     agentrun.RuntimeAgy,
		Status:      "running",
		Prompt:      "帮我修复一下复制 粘贴，又不能用了。",
		Model:       "gemini-4-neon",
	}
	req := &agentrun.UserInputRequest{
		ID: "agy-input-preview",
		Questions: []agentrun.UserInputQuestion{
			{
				ID:       "q1",
				Question: "是哪个端上的复制粘贴不能用了？",
				Options: []agentrun.UserInputOption{
					{Label: "(Recommended) Linux 桌面端（当前 Hyprland/Wayland）"},
					{Label: "macOS 桌面端"},
					{Label: "iOS / iPadOS 移动端"},
					{Label: "Android 移动端"},
				},
			},
			{
				ID:          "q2",
				Question:    "具体是哪些操作失效了？（也可补充是复制文字还是图片）",
				MultiSelect: true,
				Options: []agentrun.UserInputOption{
					{Label: "(Recommended) 底部对话输入框粘贴（Ctrl+V / Cmd+V）"},
					{Label: "其他输入框粘贴（团队频道、搜索框、设置等）"},
					{Label: "拖选对话正文后复制（Ctrl+C / Cmd+C）"},
					{Label: "点击“复制”按钮 / 终端内复制粘贴"},
				},
			},
		},
	}
	a.run.Events = []agentrun.Event{
		{Kind: agentrun.KindUserInputRequest, UserInput: req},
	}
	a.setMessages()
	for _, m := range a.messages {
		if m.question != nil {
			m.question.fields[0].selected = req.Questions[0].Options[0].Label
			m.question.fields[1].multiSelected = map[string]bool{
				req.Questions[1].Options[0].Label: true,
				req.Questions[1].Options[2].Label: true,
			}
			m.question.fields[1].text = "截图粘贴也不行"
		}
	}
	for _, tc := range []struct {
		name string
		dark bool
		w, h int
	}{
		{"mobile-question-light.png", false, 390, 960},
		{"mobile-question-dark.png", true, 390, 960},
		{"mobile-question-narrow-dark.png", true, 320, 960},
	} {
		applyTheme(tc.dark)
		a.dark = tc.dark
		if err := window.Screenshot(el.Root(a), tc.w, tc.h, filepath.Join(dir, tc.name)); err != nil {
			t.Fatal(err)
		}
	}
}
