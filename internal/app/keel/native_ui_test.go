package keeldesktop

import (
	"context"
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/openmodu/onecatch/internal/domain/workspaces"
)

// Exercise Gio's actual pointer routing, without a GPU or native OS window.
// This verifies the overflowing seam hit area as well as the persisted width;
// it does not substitute for checking macOS window chrome on an unlocked Mac.
func TestSidebarResizePointerAndKeyboard(t *testing.T) {
	rootDir := t.TempDir()
	b, err := openBackendWithEngine(context.Background(), rootDir, testEngine{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	a := &app{backend: b, ui: uiState{Preferences: defaultUIPreferences()}}
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return el.Div().Row().WFull().HFull().Child(el.Div().W(el.Dp(a.sidebarWidth(cx))).HFull(), a.sidebarSeam(cx), el.Div().Grow().W(el.Dp(0)).HFull())
	}))
	var router input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		root.Layout(layout.Context{Ops: &ops, Now: time.Now(), Source: router.Source(), Constraints: layout.Exact(image.Pt(1120, 760)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
		router.Frame(&ops)
	}
	frame()
	// Start three pixels outside the visible 1px seam. The overlapping hit
	// region must accept the press and keep the drag outside its old bounds.
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(241, 400)})
	frame()
	// Cover several moves in one frame, a stationary pointer and a reversal.
	for _, positions := range [][]float32{{251}, {261, 271, 281}, {281}, {271}, {301}} {
		for _, x := range positions {
			router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, 400)})
		}
		frame()
		if want := positions[len(positions)-1] + 3; a.ui.Preferences.SidebarWidth != want {
			t.Errorf("moves %v: width %v, want %v", positions, a.ui.Preferences.SidebarWidth, want)
		}
	}
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(301, 400)})
	frame()
	if a.ui.Preferences.SidebarWidth != 304 {
		t.Fatalf("drag width: %v", a.ui.Preferences.SidebarWidth)
	}
	saved, err := loadUIPreferences(rootDir)
	if err != nil || saved.SidebarWidth != 304 {
		t.Fatalf("persisted width: %+v, %v", saved, err)
	}
	router.Queue(key.Event{Name: key.NameRightArrow, State: key.Press}, key.Event{Name: key.NameRightArrow, State: key.Release})
	frame()
	if a.ui.Preferences.SidebarWidth != 316 {
		t.Fatalf("keyboard width: %v", a.ui.Preferences.SidebarWidth)
	}

	// The viewport caps a saved width of 480 at 439. Dragging left should
	// move the visible seam immediately, even before crossing that difference.
	a.ui.Preferences.SidebarWidth = 480
	frame()
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(439, 400)})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(429, 400)})
	frame()
	if got := a.ui.Preferences.SidebarWidth; got != 429 {
		t.Fatalf("drag from constrained width: got %v, want 429", got)
	}
}

func TestSettingsAppearanceControlsFitAtMinimumWindowSize(t *testing.T) {
	b, err := openBackendWithEngine(context.Background(), t.TempDir(), testEngine{})
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(b)
	defer a.close()
	a.settings, err = b.service.GetSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []image.Point{{960, 800}, {860, 600}} {
		p := &settingsPage{app: a, runtime: kit.Select(""), enabled: newFilledToggle("", true, true), initialized: true}
		root := el.Root(p)
		var router input.Router
		var ops op.Ops
		root.Layout(layout.Context{Ops: &ops, Now: time.Now(), Source: router.Source(), Constraints: layout.Exact(size), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
		router.Frame(&ops)
		wanted := map[string]bool{"跟随系统": false, "浅色": false, "深色": false, "森绿": false, "深海": false, "暮紫": false, "琥珀": false}
		var inspect func([]input.SemanticNode)
		inspect = func(nodes []input.SemanticNode) {
			for _, node := range nodes {
				if _, ok := wanted[node.Desc.Label]; ok && node.Desc.Gestures&input.ClickGesture != 0 {
					box := node.Desc.Bounds
					if box.Empty() || !box.In(image.Rectangle{Max: size}) {
						t.Fatalf("%s clipped at %v: %v", node.Desc.Label, size, box)
					}
					wanted[node.Desc.Label] = true
				}
				inspect(node.Children)
			}
		}
		inspect(router.AppendSemantics(nil))
		for label, found := range wanted {
			if !found {
				t.Fatalf("%s missing at %v", label, size)
			}
		}
	}
}

func TestInspectorControlsFitAndMaximizeRestoresPanel(t *testing.T) {
	b, err := openBackendWithEngine(context.Background(), t.TempDir(), testEngine{})
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(b)
	defer a.close()
	// The rendered fixture uses the production header and sidebar; no native
	// window or OS dialog is opened by these pointer/semantic checks.
	a.logo = kit.Image(image.NewRGBA(image.Rect(0, 0, 22, 22)), "OneCatch").Size(22, 22)
	a.workbench.Visible = true
	a.workbench.Tab = "status"
	root := el.Root(a)
	var router input.Router
	var ops op.Ops
	size := image.Pt(1120, 760)
	frame := func() {
		ops.Reset()
		root.Layout(layout.Context{Ops: &ops, Now: time.Now(), Source: router.Source(), Constraints: layout.Exact(size), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
		router.Frame(&ops)
	}
	var find func([]input.SemanticNode, string) (image.Rectangle, bool)
	find = func(nodes []input.SemanticNode, label string) (image.Rectangle, bool) {
		for _, node := range nodes {
			if node.Desc.Label == label && node.Desc.Gestures&input.ClickGesture != 0 {
				return node.Desc.Bounds, true
			}
			if rect, ok := find(node.Children, label); ok {
				return rect, true
			}
		}
		return image.Rectangle{}, false
	}
	for _, viewport := range []image.Point{{1120, 760}, {860, 560}} {
		size = viewport
		frame()
		for _, label := range []string{"Session 状态", "事件时间轴", "放大状态栏", "收起检查面板", "展开侧栏"} {
			rect, ok := find(router.AppendSemantics(nil), label)
			if !ok || rect.Empty() || !rect.In(image.Rectangle{Max: viewport}) {
				t.Fatalf("%q clipped at %v: %v", label, viewport, rect)
			}
		}
	}
	size = image.Pt(1120, 760)
	frame()
	click := func(label string) {
		t.Helper()
		rect, ok := find(router.AppendSemantics(nil), label)
		if !ok {
			t.Fatalf("no %q", label)
		}
		center := f32.Pt(float32(rect.Min.X+rect.Dx()/2), float32(rect.Min.Y+rect.Dy()/2))
		router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: center}, pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: center}, pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: center})
		frame()
	}
	click("放大状态栏")
	if !a.workbench.Maximized {
		t.Fatal("maximize ignored")
	}
	click("还原状态栏")
	if a.workbench.Maximized {
		t.Fatal("restore ignored")
	}
	frame()
	frame()
	click("收起检查面板")
	if a.workbench.Visible {
		t.Fatal("collapse ignored")
	}
}

func TestFilledChoicesKeepKeyboardActivation(t *testing.T) {
	for _, checkbox := range []bool{false, true} {
		choice := newFilledToggle("选择", false, checkbox)
		root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return el.Div().P(10).Child(choice.Render(cx)) }))
		var router input.Router
		var ops op.Ops
		frame := func() {
			ops.Reset()
			root.Layout(layout.Context{Ops: &ops, Now: time.Now(), Source: router.Source(), Constraints: layout.Exact(image.Pt(300, 80)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
			router.Frame(&ops)
		}
		frame()
		router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(20, 22)}, pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(20, 22)})
		frame()
		if !choice.Value() {
			t.Fatal("pointer did not select filled choice")
		}
		router.Queue(key.Event{Name: key.NameSpace, State: key.Press}, key.Event{Name: key.NameSpace, State: key.Release})
		frame()
		if choice.Value() {
			t.Fatal("Space did not toggle filled choice once")
		}
		choice.SetDisabled(true)
		frame()
		router.Queue(key.Event{Name: key.NameReturn, State: key.Press}, key.Event{Name: key.NameReturn, State: key.Release})
		frame()
		if choice.Value() {
			t.Fatal("disabled choice accepted keyboard activation")
		}
	}
}

func TestReviewScrollRegionSurvivesWideAndNarrowLayout(t *testing.T) {
	b, err := openBackendWithEngine(context.Background(), t.TempDir(), testEngine{})
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(b)
	defer a.close()
	a.logo = kit.Image(image.NewRGBA(image.Rect(0, 0, 22, 22)), "OneCatch").Size(22, 22)
	a.workspaceID = "preview"
	a.workbench.Visible = true
	a.workbench.Tab = "review"
	a.workbench.Maximized = true
	a.reviewState("preview").Files = parseGitReview("diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@\n-old\n+new\n", "worktree")
	for _, width := range []int{1120, 860} {
		root := el.Root(a)
		var router input.Router
		var ops op.Ops
		size := image.Pt(width, 760)
		root.Layout(layout.Context{Ops: &ops, Now: time.Now(), Source: router.Source(), Constraints: layout.Exact(size), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
		router.Frame(&ops)
		var bounds image.Rectangle
		var inspect func([]input.SemanticNode)
		inspect = func(nodes []input.SemanticNode) {
			for _, node := range nodes {
				if node.Desc.Label == "代码差异" {
					bounds = node.Desc.Bounds
				}
				inspect(node.Children)
			}
		}
		inspect(router.AppendSemantics(nil))
		if bounds.Dx() < 300 || bounds.Dy() < 500 {
			t.Fatalf("diff scroll region collapsed at %d: %v", width, bounds)
		}
	}
}

func TestInspectorResizeWideHitAreaAndCapture(t *testing.T) {
	for _, offset := range []float32{1, 6, 11} {
		a := alignmentFixture(t)
		a.workbench.Width = 400
		a.ui.Preferences.Collapsed = true
		root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
			return el.Div().Row().WFull().HFull().Child(el.Div().Grow().W(el.Dp(0)), a.inspectorSeam(cx), el.Div().W(el.Dp(a.inspectorWidth(cx))).NoShrink().HFull())
		}))
		var router input.Router
		var ops op.Ops
		frame := func() {
			ops.Reset()
			root.Layout(layout.Context{Ops: &ops, Now: time.Now(), Source: router.Source(), Constraints: layout.Exact(image.Pt(1000, 600)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
			router.Frame(&ops)
		}
		frame()
		x := float32(588) + offset
		router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, 300)})
		frame()
		router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x-60, 300)})
		frame()
		if !a.workbench.Resizing || a.workbench.Width != 460 {
			t.Fatalf("offset %v: drag not captured: %v / %v", offset, a.workbench.Resizing, a.workbench.Width)
		}
		for _, distances := range [][]float32{{65}, {70}, {75, 80, 85}, {85}, {80}, {60}} {
			for _, distance := range distances {
				router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x-distance, 300)})
			}
			frame()
			if want := 400 + distances[len(distances)-1]; a.workbench.Width != want {
				t.Errorf("offset %v, moves %v: width %v, want %v", offset, distances, a.workbench.Width, want)
			}
		}
		router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(x-60, 300)})
		frame()
		if a.workbench.Resizing {
			t.Fatal("resize indicator stuck")
		}
	}
}

func TestNarrowComposerKeepsWorkspaceCaptionOnOneLine(t *testing.T) {
	for _, scale := range []int{1, 2} {
		a := sessionPanelFixture(t)
		a.ui.Preferences.Collapsed = true
		a.workbench.Width = 820
		a.workbench.Tab = "status"
		a.captionGit.Branch = "feat/keel-ui-overhaul"
		a.captionGit.Files = make([]workspaces.GitFile, 12)
		a.model = "DeepSeek V4.1 Flash 高"
		a.prompt = "草稿"
		router, _, click := alignmentRouter(el.Root(a), 1120, 760, scale)
		nodes := router.AppendSemantics(nil)
		project, p := alignmentNode(nodes, a.workspaces[0].Path, true)
		review, r := alignmentNode(nodes, "12 项未提交改动", true)
		send, s := alignmentNode(nodes, "发送", true)
		if !p || !r || !s || project.Bounds.Max.Y <= review.Bounds.Min.Y || project.Bounds.Min.Y >= review.Bounds.Max.Y || review.Bounds.Max.X > (288-38)*scale || send.Bounds.Max.X > (288-38)*scale {
			t.Fatalf("%dx project %v (%t), review %v (%t), send %v (%t)", scale, project.Bounds, p, review.Bounds, r, send.Bounds, s)
		}
		click(review.Bounds)
		if a.workbench.Tab != "review" {
			t.Fatal("review action not reachable")
		}
	}
}
