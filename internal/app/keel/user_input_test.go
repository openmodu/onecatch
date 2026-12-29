package keeldesktop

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
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	desktop "github.com/openmodu/onecatch/internal/service/desktop"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestQuestionCardRequiresAnswersAndPreventsDuplicateClicks(t *testing.T) {
	a := &app{detail: &desktop.RunDetail{Active: true}, answers: map[string]string{}, pendingResponses: map[string]bool{}}
	e := &entry{step: "step", question: &agentrun.UserInputRequest{ID: "input", Async: true, Questions: []agentrun.UserInputQuestion{{ID: "scope", Question: "Which scope?", Options: []agentrun.UserInputOption{{Label: "Small"}, {Label: "Large"}}}}}}
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return a.requestMessage(cx, e) }))
	var router input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		root.Layout(layout.Context{Ops: &ops, Now: time.Now(), Source: router.Source(), Constraints: layout.Exact(image.Pt(680, 420)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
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
	frame()
	if _, ok := find(router.AppendSemantics(nil), "提交回答"); ok {
		t.Fatal("empty question was submittable")
	}
	box, ok := find(router.AppendSemantics(nil), "Small")
	if !ok {
		t.Fatal("suggested choice missing")
	}
	pos := f32.Pt(float32(box.Min.X+box.Dx()/2), float32(box.Min.Y+box.Dy()/2))
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pos})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pos})
	frame()
	frame()
	if a.answers[requestKey("step", "input")+"/scope"] != "Small" {
		t.Fatal("choice click did not fill answer")
	}
	if _, ok := find(router.AppendSemantics(nil), "提交回答"); !ok {
		t.Fatal("complete answer cannot be submitted")
	}
	a.pendingResponses["input"] = true
	frame()
	for _, label := range []string{"提交回答", "跳过", "Large"} {
		if _, ok := find(router.AppendSemantics(nil), label); ok {
			t.Fatalf("%s remained enabled during submission", label)
		}
	}
	delete(a.pendingResponses, "input")
	a.detail.Active = false
	frame()
	if _, ok := find(router.AppendSemantics(nil), "提交回答"); ok {
		t.Fatal("ended turn still accepts answer")
	}
}

func TestQuestionCardMultiSelectTogglesAndCombinesCustomAnswer(t *testing.T) {
	a := &app{detail: &desktop.RunDetail{Active: true}, answers: map[string]string{}, pendingResponses: map[string]bool{}}
	q := agentrun.UserInputQuestion{
		ID:          "q2",
		Question:    "具体是哪些操作失效了？",
		MultiSelect: true,
		Options: []agentrun.UserInputOption{
			{Label: "输入框粘贴"},
			{Label: "拖选复制"},
			{Label: "终端复制粘贴"},
		},
	}
	e := &entry{step: "step", question: &agentrun.UserInputRequest{ID: "agy-input-1", Questions: []agentrun.UserInputQuestion{q}}}
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return a.requestMessage(cx, e) }))
	var router input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		root.Layout(layout.Context{Ops: &ops, Now: time.Now(), Source: router.Source(), Constraints: layout.Exact(image.Pt(680, 460)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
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

	frame()
	if _, ok := find(router.AppendSemantics(nil), "提交回答"); ok {
		t.Fatal("empty multi-select question was submittable")
	}
	click("输入框粘贴")
	click("终端复制粘贴")
	key := requestKey("step", "agy-input-1") + "/q2"
	if got := a.questionAnswer(key, q); got != "输入框粘贴\n终端复制粘贴" {
		t.Fatalf("multi-select answer = %q", got)
	}
	if _, ok := find(router.AppendSemantics(nil), "提交回答"); !ok {
		t.Fatal("answered multi-select question cannot be submitted")
	}
	// Adding custom text appends to the selected choices.
	a.answers[key] = "还有右键菜单"
	frame()
	if got := a.questionAnswer(key, q); got != "输入框粘贴\n终端复制粘贴\n还有右键菜单" {
		t.Fatalf("combined answer = %q", got)
	}
	// Toggling an option off removes only that option.
	click("输入框粘贴")
	if got := a.questionAnswer(key, q); got != "终端复制粘贴\n还有右键菜单" {
		t.Fatalf("after toggle off = %q", got)
	}
}

func TestRenderQuestionCardPreview(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("set ONECATCH_KEEL_PREVIEWS to render question card previews")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	locale.Apply(locale.Chinese())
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
	e := &entry{step: "step", kind: agentrun.KindUserInputRequest, question: req}
	a := &app{
		detail:           &desktop.RunDetail{Active: true},
		answers:          map[string]string{requestKey("step", req.ID) + "/q1": req.Questions[0].Options[0].Label, requestKey("step", req.ID) + "/q2": "截图粘贴也不行"},
		multiAnswers:     map[string]map[string]bool{requestKey("step", req.ID) + "/q2": {req.Questions[1].Options[0].Label: true, req.Questions[1].Options[2].Label: true}},
		pendingResponses: map[string]bool{},
	}
	for _, tc := range []struct {
		name string
		dark bool
		w, h int
	}{
		{"desktop-question-light.png", false, 760, 780},
		{"desktop-question-dark.png", true, 760, 780},
		{"desktop-question-narrow-dark.png", true, 420, 860},
	} {
		applyPalette(tc.dark)
		view := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
			return el.Div().WFull().HFull().Bg(theme.Bg).P(24).Items(el.Center).Child(
				el.Div().WFull().MaxW(el.Dp(680)).Rounded(12).Bg(theme.Surface).Border(1, cardBorderColor).Child(
					a.requestMessage(cx, e),
				),
			)
		}))
		if err := window.Screenshot(view, tc.w, tc.h, filepath.Join(dir, tc.name)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDshWebPermissionCard(t *testing.T) {
	a := &app{detail: &desktop.RunDetail{Active: true}}
	e := &entry{kind: agentrun.KindPermissionRequest, text: "printf example", permission: &agentrun.PermissionRequest{ID: "dsh-web-event", ToolName: "bash", Description: "需要授权", SuppressAlwaysAllow: true}}
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return a.requestMessage(cx, e) }))
	router, _, _ := alignmentRouter(root, 680, 420, 1)
	nodes := router.AppendSemantics(nil)
	for _, label := range []string{"允许一次", "拒绝"} {
		if _, ok := findSkillControl(nodes, label); !ok {
			t.Fatalf("missing %s", label)
		}
	}
	if _, ok := findSkillControl(nodes, "始终允许"); ok {
		t.Fatal("unexpected permanent permission")
	}
}
