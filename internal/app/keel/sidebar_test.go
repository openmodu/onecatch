package keeldesktop

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	"github.com/openmodu/onecatch/internal/app/tasklabels"
	domaintasks "github.com/openmodu/onecatch/internal/domain/tasks"
	workspaces "github.com/openmodu/onecatch/internal/domain/workspaces"
	desktopservice "github.com/openmodu/onecatch/internal/service/desktop"
)

func TestKeelSidebarRecentActivityPreservesPinsAndUpdatesRunningLight(t *testing.T) {
	a := conversationFixture(t)
	base := time.Now()
	a.tasks["modu"] = []domaintasks.Task{
		{ID: "old", Title: "Old", UpdatedAt: base.Add(-2 * time.Minute)},
		{ID: "pin", Title: "Pinned", Pinned: true, UpdatedAt: base.Add(-2 * time.Hour)},
		{ID: "new", Title: "New", UpdatedAt: base},
		{ID: "middle", Title: "Middle", UpdatedAt: base.Add(-time.Minute)},
		{ID: "t4", Title: "Task 4", UpdatedAt: base.Add(-3 * time.Minute)},
		{ID: "t5", Title: "Task 5", UpdatedAt: base.Add(-4 * time.Minute)},
		{ID: "t6", Title: "Task 6", UpdatedAt: base.Add(-5 * time.Minute)},
		{ID: "t7", Title: "Task 7", UpdatedAt: base.Add(-6 * time.Minute)},
		{ID: "t8", Title: "Task 8", UpdatedAt: base.Add(-7 * time.Minute)},
		{ID: "oldest", Title: "Oldest", UpdatedAt: base.Add(-3 * time.Hour)},
	}
	router, frame, _ := alignmentRouter(el.Root(a), 1120, 900, 1)
	var hasLight func([]input.SemanticNode) bool
	hasLight = func(nodes []input.SemanticNode) bool {
		for _, node := range nodes {
			if node.Desc.Label == "正在运行" || hasLight(node.Children) {
				return true
			}
		}
		return false
	}
	if !slices.Equal(a.ui.SidebarVisibleTasks, []string{"pin", "new", "middle", "old", "t4", "t5", "t6", "t7", "t8"}) {
		t.Fatalf("initial order: %v", a.ui.SidebarVisibleTasks)
	}
	nav := a.ui.SidebarNav
	a.tasks["modu"][9].UpdatedAt = base.Add(time.Minute)
	a.tasks["modu"][9].Status = domaintasks.StatusRunning
	frame()
	frame()
	if !slices.Equal(a.ui.SidebarVisibleTasks, []string{"pin", "oldest", "new", "middle", "old", "t4", "t5", "t6", "t7"}) || a.ui.SidebarNav != nav {
		t.Fatalf("latest activity did not promote task while retaining pin/navigation: %v", a.ui.SidebarVisibleTasks)
	}
	if !hasLight(router.AppendSemantics(nil)) {
		t.Fatal("running task has no status light")
	}
	a.tasks["modu"][9].Status = domaintasks.StatusCompleted
	frame()
	frame()
	if hasLight(router.AppendSemantics(nil)) {
		t.Fatal("completed task retained status light")
	}
}

func TestDefaultStartupWorkspaceMatchesSidebarTopProject(t *testing.T) {
	base := time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC)
	ws := []workspaces.Workspace{
		{ID: "mirage", Name: "mirage", Pinned: true, LastOpenedAt: base},
		{ID: "onecatch", Name: "Onecatch", Pinned: true, LastOpenedAt: base.Add(-24 * time.Hour)},
		{ID: "hidden", Name: "Hidden", Hidden: true},
	}
	tasks := map[string][]domaintasks.Task{
		"mirage":   {{ID: "t1", UpdatedAt: base.Add(-12 * time.Hour)}},
		"onecatch": {{ID: "t2", UpdatedAt: base.Add(time.Hour)}},
		"hidden":   {{ID: "t3", UpdatedAt: base.Add(2 * time.Hour)}},
	}
	if got := defaultStartupWorkspace(ws, tasks); got != "onecatch" {
		t.Fatalf("defaultStartupWorkspace = %q, want onecatch", got)
	}
	// When no project has tasks yet, keep the first visible workspace order.
	if got := defaultStartupWorkspace(ws, nil); got != "mirage" {
		t.Fatalf("defaultStartupWorkspace without tasks = %q, want mirage", got)
	}
}

func TestKeelSidebarOrdersSessionsAndProjectsByLastActivity(t *testing.T) {
	a := conversationFixture(t)
	base := time.Now()
	a.workspaces = append(a.workspaces,
		workspaces.Workspace{ID: "older", Name: "Older project"},
		workspaces.Workspace{ID: "newer", Name: "Newer project"},
	)
	a.tasks["modu"] = []domaintasks.Task{
		{ID: "pin-first", Title: "Pinned first", Pinned: true},
		{ID: "recent", Title: "Recent inactive", UpdatedAt: base},
	}
	a.tasks["older"] = []domaintasks.Task{
		{ID: "pin-second", Title: "Pinned second", Pinned: true},
		{ID: "old-new", Title: "Old project recent", UpdatedAt: base},
		{ID: "old-middle", Title: "Old project middle", UpdatedAt: base.Add(-time.Minute)},
		{ID: "old-older", Title: "Old project older", UpdatedAt: base.Add(-2 * time.Minute)},
		{ID: "old-4", Title: "Old project 4", UpdatedAt: base.Add(-3 * time.Minute)},
		{ID: "old-5", Title: "Old project 5", UpdatedAt: base.Add(-4 * time.Minute)},
		{ID: "old-6", Title: "Old project 6", UpdatedAt: base.Add(-5 * time.Minute)},
		{ID: "old-7", Title: "Old project 7", UpdatedAt: base.Add(-6 * time.Minute)},
		{ID: "old-8", Title: "Old project 8", UpdatedAt: base.Add(-7 * time.Minute)},
		{ID: "old-running", Title: "Old project running", CreatedAt: base.Add(-2 * time.Hour)},
	}
	a.tasks["newer"] = []domaintasks.Task{
		{ID: "new-new", Title: "New project recent", UpdatedAt: base},
		{ID: "new-running", Title: "New project running", UpdatedAt: base.Add(-time.Hour)},
	}
	a.ui.Expanded["older"], a.ui.Expanded["newer"] = true, true
	router, frame, _ := alignmentRouter(el.Root(a), 1120, 1000, 1)
	nav := a.ui.SidebarNav
	assertOrder := func(want ...string) {
		t.Helper()
		frame()
		frame()
		if !slices.Equal(a.ui.SidebarVisibleTasks, want) || a.ui.SidebarNav != nav {
			t.Fatalf("visible sessions = %v, want %v, stable navigation=%v", a.ui.SidebarVisibleTasks, want, a.ui.SidebarNav == nav)
		}
	}
	assertOrder("pin-first", "pin-second", "recent", "old-new", "old-middle", "old-older", "old-4", "old-5", "old-6", "old-7", "old-8", "new-new", "new-running")
	a.tasks["older"][9].Status = domaintasks.StatusRunning
	a.tasks["newer"][1].Status = domaintasks.StatusRunning
	assertOrder("pin-first", "pin-second", "recent", "old-new", "old-middle", "old-older", "old-4", "old-5", "old-6", "old-7", "old-8", "new-new", "new-running")
	a.tasks["older"][9].CreatedAt = base.Add(time.Minute)
	a.tasks["newer"][1].UpdatedAt = base.Add(2 * time.Minute)
	assertOrder("pin-first", "pin-second", "new-running", "new-new", "old-running", "old-new", "old-middle", "old-older", "old-4", "old-5", "old-6", "old-7", "recent")
	if dir := os.Getenv("ONECATCH_KEEL_PREVIEWS"); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := window.Screenshot(screenshotRoot{core.Func(el.Root(a).Layout)}, 1120, 1000, filepath.Join(dir, "sidebar-active-sessions-first.png")); err != nil {
			t.Fatal(err)
		}
	}
	// Project groups move with their active sessions; expanded state and the
	// persisted workspace/task order stay unchanged.
	newer, okNewer := findSkillControl(router.AppendSemantics(nil), "Newer project")
	older, okOlder := findSkillControl(router.AppendSemantics(nil), "Older project")
	modu, okModu := findSkillControl(router.AppendSemantics(nil), "modu")
	if !okNewer || !okOlder || !okModu || newer.Min.Y >= older.Min.Y || older.Min.Y >= modu.Min.Y {
		t.Fatalf("projects did not move with sessions: newer=%v older=%v modu=%v", newer, older, modu)
	}
	if !a.ui.SidebarNav.Expanded("project/older") || !a.ui.SidebarNav.Expanded("project/newer") || a.workspaces[0].ID != "modu" || a.tasks["older"][9].ID != "old-running" {
		t.Fatal("sorting changed stored order or expansion")
	}
	a.tasks["newer"][1].Status = domaintasks.StatusCompleted
	a.tasks["older"][9].Status = domaintasks.StatusPaused
	assertOrder("pin-first", "pin-second", "new-running", "new-new", "old-running", "old-new", "old-middle", "old-older", "old-4", "old-5", "old-6", "old-7", "recent")
	a.tasks["modu"][0].UpdatedAt = base.Add(3 * time.Minute)
	assertOrder("pin-first", "pin-second", "recent", "new-running", "new-new", "old-running", "old-new", "old-middle", "old-older", "old-4", "old-5", "old-6", "old-7")
}

func TestKeelSidebarNativeProjectActionsAndExpansion(t *testing.T) {
	applyPalette(false)
	for _, scale := range []int{1, 2} {
		a := conversationFixture(t)
		router, frame, click := alignmentRouter(el.Root(a), 1120, 900, scale)
		find := func(label string) image.Rectangle {
			t.Helper()
			box, ok := sidebarControl(router.AppendSemantics(nil), label)
			if !ok {
				t.Fatalf("missing %q at %dx", label, scale)
			}
			return box
		}
		project := find("modu")
		if project.Dy() != 36*scale {
			t.Fatalf("not the standard Keel row: %v", project)
		}
		for _, label := range []string{"新建任务", "项目操作"} {
			if _, ok := sidebarControl(router.AppendSemantics(nil), label); ok {
				t.Fatalf("idle project exposes %q", label)
			}
		}
		move := func(p f32.Point) {
			router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: p})
			frame()
			frame()
		}
		move(f32.Pt(float32(project.Min.X+project.Dx()/2), float32(project.Min.Y+project.Dy()/2)))
		plus, actions := find("新建任务"), find("项目操作")
		move(f32.Pt(float32(700*scale), float32(400*scale)))
		for _, label := range []string{"新建任务", "项目操作"} {
			if _, ok := sidebarControl(router.AppendSemantics(nil), label); ok {
				t.Fatalf("project %q remains interactive after hover leaves", label)
			}
		}
		move(f32.Pt(float32(project.Min.X+project.Dx()/2), float32(project.Min.Y+project.Dy()/2)))
		if find("modu") != project || find("新建任务") != plus || find("项目操作") != actions {
			t.Fatal("project hover changed row geometry")
		}
		// Full-height project padding toggles the branch. Suffix controls remain
		// reachable when the pointer moves off the label, with stable geometry.
		p := f32.Pt(float32(project.Min.X+2*scale), float32(project.Min.Y+scale))
		router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: p})
		frame()
		router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p})
		frame()
		frame()
		if a.ui.SidebarNav.Expanded("project/modu") || a.ui.Expanded["modu"] {
			t.Fatal("project did not collapse")
		}
		for _, box := range []image.Rectangle{project, plus, actions} {
			router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(box.Min.X+box.Dx()/2), float32(box.Min.Y+box.Dy()/2))})
			frame()
			frame()
			if find("项目操作") != actions || find("新建任务") != plus {
				t.Fatal("suffix moved/disappeared on hover")
			}
		}
		click(actions)
		if !a.projectMenu(a.workspaces[0]).Value() || a.ui.SidebarNav.Expanded("project/modu") {
			t.Fatal("project menu toggled the branch")
		}
		find("编辑项目…")
		router.Queue(key.Event{Name: key.NameEscape, State: key.Press}, key.Event{Name: key.NameEscape, State: key.Release})
		frame()
		frame()
		if a.projectMenu(a.workspaces[0]).Value() {
			t.Fatal("Escape did not dismiss project menu")
		}
		// Keel also owns right-click menus and keyboard branch navigation.
		p = f32.Pt(float32(project.Min.X+project.Dx()/2), float32(project.Min.Y+project.Dy()/2))
		router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: p})
		frame()
		router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p})
		frame()
		frame()
		if !a.projectMenu(a.workspaces[0]).Value() {
			t.Fatal("right-click did not open Keel context menu")
		}
		router.Queue(key.Event{Name: key.NameEscape, State: key.Press}, key.Event{Name: key.NameEscape, State: key.Release})
		frame()
		frame()
		click(project)
		router.Queue(key.Event{Name: key.NameLeftArrow, State: key.Press}, key.Event{Name: key.NameLeftArrow, State: key.Release})
		frame()
		frame()
		router.Queue(key.Event{Name: key.NameRightArrow, State: key.Press}, key.Event{Name: key.NameRightArrow, State: key.Release})
		frame()
		frame()
		if !a.ui.SidebarNav.Expanded("project/modu") {
			t.Fatal("Right did not expand focused project")
		}
		router.Queue(key.Event{Name: key.NameLeftArrow, State: key.Press}, key.Event{Name: key.NameLeftArrow, State: key.Release})
		frame()
		frame()
		if a.ui.SidebarNav.Expanded("project/modu") {
			t.Fatal("Left did not collapse project")
		}
		click(plus)
		if a.task != nil || a.workspaceID != "modu" {
			t.Fatal("plus did not create a draft independently")
		}
		click(find("modu"))
		click(find("modu"))
		if !a.ui.SidebarNav.Expanded("project/modu") {
			t.Fatal("project did not expand")
		}
		click(find("查询北京未来7天天气"))
		if a.taskID != "weather" {
			t.Fatal("task selection not wired to application")
		}
	}
}

func TestKeelSidebarSearchShowAllAndModelRefresh(t *testing.T) {
	a := conversationFixture(t)
	base := time.Now()
	for i := range a.tasks["modu"] {
		a.tasks["modu"][i].UpdatedAt = base.Add(-time.Duration(i) * time.Minute)
	}
	for i := len(a.tasks["modu"]); i < sidebarProjectVisibleLimit; i++ {
		a.tasks["modu"] = append(a.tasks["modu"], domaintasks.Task{
			ID: "task-" + string(rune('a'+i)), Title: "Visible task " + string(rune('A'+i)),
			WorkspaceID: "modu", UpdatedAt: base.Add(-time.Duration(i) * time.Minute),
		})
	}
	router, frame, click := alignmentRouter(el.Root(a), 1120, 900, 1)
	if _, ok := findSkillControl(router.AppendSemantics(nil), "展开显示"); ok {
		t.Fatalf("show-all appeared at %d tasks", len(a.tasks["modu"]))
	}
	a.tasks["modu"] = append(a.tasks["modu"], domaintasks.Task{
		ID: "extra", Title: "Ninth task", WorkspaceID: "modu",
		Prompt: "unique search phrase", UpdatedAt: base.Add(-time.Hour),
	})
	frame()
	frame()
	if _, ok := sidebarControl(router.AppendSemantics(nil), "Ninth task"); ok {
		t.Fatal("task past 8-session limit was visible before expanding")
	}
	box, ok := findSkillControl(router.AppendSemantics(nil), "展开显示")
	if !ok {
		t.Fatal("missing show-all command")
	}
	view := a.ui.SidebarNav
	click(box)
	if !a.ui.ShowAll["modu"] || a.ui.SidebarNav != view {
		t.Fatal("show-all rebuilt component identity")
	}
	if _, ok := sidebarControl(router.AppendSemantics(nil), "Ninth task"); !ok {
		t.Fatal("show-all omitted task")
	}
	a.query = "unique search phrase"
	frame()
	frame()
	if _, ok := sidebarControl(router.AppendSemantics(nil), "Ninth task"); !ok {
		t.Fatal("prompt search omitted match")
	}
	if _, ok := sidebarControl(router.AppendSemantics(nil), "Say hello"); ok {
		t.Fatal("search retained nonmatching task")
	}
	a.query = ""
	a.tasks["modu"][8].Title = "Renamed task"
	frame()
	frame()
	if _, ok := sidebarControl(router.AppendSemantics(nil), "Renamed task"); !ok {
		t.Fatal("refreshed model omitted renamed task")
	}
}

func TestRenderKeelSidebarStandard(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("set ONECATCH_KEEL_PREVIEWS")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	locale.Apply(locale.Chinese())
	a := conversationFixture(t)
	// Include every supported Agent mark in the production sidebar capture.
	a.tasks["modu"] = a.tasks["modu"][:2]
	for _, agent := range []struct{ id, name string }{
		{"codex", "Codex"}, {"claude", "Claude Code"}, {"modu", "Modu Code"},
		{"trae", "TRAE CLI"}, {"dsh", "DeepSeek Harness"}, {"agy", "Antigravity CLI"},
	} {
		a.tasks["modu"] = append(a.tasks["modu"], domaintasks.Task{
			ID: "preview-" + agent.id, Title: agent.name, WorkspaceID: "modu",
			WorkflowID: "single_agent", Harness: agent.id,
		})
	}
	a.ui.ShowAll["modu"] = true
	for _, dark := range []bool{false, true} {
		a.dark = dark
		applyPalette(dark)
		root := el.Root(a)
		var router input.Router
		warm := true
		widget := core.Func(func(gtx core.C) core.D {
			gtx.Source = router.Source()
			if warm {
				var ops op.Ops
				pre := gtx
				pre.Ops = &ops
				frame := func() { ops.Reset(); root.Layout(pre); router.Frame(&ops) }
				for range 4 {
					frame()
				}
				if box, ok := findSkillControl(router.AppendSemantics(nil), "modu"); ok {
					router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(box.Min.X+20), float32(box.Min.Y+20))})
				}
				for range 3 {
					frame()
				}
				warm = false
			}
			return root.Layout(gtx)
		})
		name := "sidebar-standard-light.png"
		if dark {
			name = "sidebar-standard-dark.png"
		}
		if err := window.Screenshot(screenshotRoot{widget}, 1120, 900, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	applyPalette(false)
}

func TestKeelSidebarTaskHoverPreviewActions(t *testing.T) {
	locale.Apply(locale.Chinese())
	applyPalette(false)
	for _, scale := range []int{1, 2} {
		a := conversationFixture(t)
		wt := &workspaces.Worktree{Branch: "onecatch/test-preview", Path: "/tmp/有空格的目录/worktree"}
		a.tasks["modu"][0].Worktree = wt
		root := el.Root(a)
		var router input.Router
		var ops op.Ops
		now := time.Now()
		frame := func() {
			ops.Reset()
			root.Layout(layout.Context{Ops: &ops, Now: now, Source: router.Source(), Constraints: layout.Exact(image.Pt(1120*scale, 900*scale)), Metric: unit.Metric{PxPerDp: float32(scale), PxPerSp: float32(scale)}})
			router.Frame(&ops)
		}
		settle := func() {
			for range 3 {
				frame()
			}
		}
		move := func(box image.Rectangle) {
			router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(box.Min.X+box.Dx()/2), float32(box.Min.Y+box.Dy()/2))})
			settle()
		}
		click := func(box image.Rectangle) {
			move(box)
			p := f32.Pt(float32(box.Min.X+box.Dx()/2), float32(box.Min.Y+box.Dy()/2))
			router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: p})
			frame()
			router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p})
			settle()
		}
		find := func(label string) image.Rectangle {
			t.Helper()
			box, ok := sidebarControl(router.AppendSemantics(nil), label)
			if !ok {
				t.Fatalf("missing %q at %dx", label, scale)
			}
			return box
		}
		shown := func(label string) bool {
			if label == "任务详情：Say hello" {
				_, ok := alignmentNode(router.AppendSemantics(nil), label, false)
				return ok
			}
			_, ok := sidebarControl(router.AppendSemantics(nil), label)
			return ok
		}
		settle()
		hello := find("Say hello")
		if shown("任务操作") {
			t.Fatal("idle task exposes pointer actions")
		}
		move(hello)
		actions := find("任务操作")
		if find("Say hello") != hello || actions.Dy() != 26*scale {
			t.Fatal("hover changed row geometry")
		}
		if shown("任务详情：Say hello") {
			t.Fatal("preview did not wait for hover delay")
		}
		now = now.Add(kit.TooltipDelay + time.Millisecond)
		settle()
		if !shown("任务详情：Say hello") {
			t.Fatalf("preview missing: state=%+v order=%v hello=%v", a.ui.SidebarPreview, a.ui.SidebarVisibleTasks, hello)
		}
		move(actions)
		now = now.Add(time.Second)
		settle()
		checkPreviewSelection(t, &router, settle, &now, scale)
		copyPath := find("复制路径")
		click(copyPath)
		if _, data, ok := router.WriteClipboard(); !ok || string(data) != wt.Path {
			t.Fatalf("copy path got %q, want %q", data, wt.Path)
		}
		panel, ok := alignmentNode(router.AppendSemantics(nil), "任务详情：Say hello", false)
		if !ok {
			t.Fatal("copying the path dismissed the preview")
		}
		// Focus the start of the path, then select both detail lines.
		pathStart := image.Pt(panel.Bounds.Min.X+20*scale, panel.Bounds.Max.Y-21*scale)
		click(image.Rectangle{Min: pathStart, Max: pathStart.Add(image.Pt(1, 1))})
		selectionKey(&router, settle, "A")
		selectionKey(&router, settle, "C")
		if _, data, ok := router.WriteClipboard(); !ok || string(data) != wt.Branch+"\n"+wt.Path {
			t.Fatalf("preview selection missing branch or path: %q", data)
		}
		move(hello)
		router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
		settle()
		if shown("任务详情：Say hello") {
			t.Fatal("Escape did not dismiss preview")
		}
		move(actions)
		if find("任务操作") != actions || shown("任务详情：Say hello") {
			t.Fatal("moving to actions lost the row or retained preview")
		}
		click(actions)
		click(find("删除"))
		if !a.confirmation.Value() || a.taskID != "hello" {
			t.Fatal("delete skipped confirmation or selected a task")
		}
		router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
		settle()
		if a.confirmation.Value() || a.taskID != "hello" {
			t.Fatal("cancel changed the task")
		}
		click(hello)
		router.Queue(key.Event{Name: "2", Modifiers: key.ModCtrl, State: key.Press}, key.Event{Name: "2", Modifiers: key.ModCtrl, State: key.Release})
		settle()
		if a.taskID != "hello" {
			t.Fatal("removed numeric shortcut still switched tasks")
		}
	}
}

func TestRenderKeelSidebarCodexInteractions(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("set ONECATCH_KEEL_PREVIEWS")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	locale.Apply(locale.Chinese())
	defer applyPalette(false)
	for _, dark := range []bool{false, true} {
		a := conversationFixture(t)
		a.dark = dark
		applyPalette(dark)
		a.ui.Preferences.SidebarWidth = 320
		a.tasks["modu"][0].Title = "更新 onecatch 桌面菜单"
		a.tasks["modu"][1].Title = "设计 Git Worktree 支持，保留独立工作目录中的修改和执行记录"
		a.tasks["modu"][1].Worktree = &workspaces.Worktree{Managed: true, Branch: "onecatch/sidebar", Path: "/tmp/worktrees/sidebar"}
		a.tasks["modu"][1].WorkspaceID = "modu"
		a.tasks["modu"][2].Title = "吸收 Void 项目优点"
		a.tasks["modu"] = append(a.tasks["modu"], domaintasks.Task{ID: "ios", Title: "你能自己测 ios 吗", WorkspaceID: "modu", Harness: "codex"})
		a.ui.ShowAll["modu"] = true
		root := el.Root(a)
		var router input.Router
		now := time.Now()
		warm := true
		var hoverSample image.Point
		widget := core.Func(func(gtx core.C) core.D {
			gtx.Source = router.Source()
			gtx.Now = now
			if warm {
				var ops op.Ops
				pre := gtx
				pre.Ops = &ops
				frame := func() { ops.Reset(); pre.Now = now; root.Layout(pre); router.Frame(&ops) }
				for range 4 {
					frame()
				}
				box, ok := sidebarControl(router.AppendSemantics(nil), a.tasks["modu"][1].Title)
				if !ok {
					t.Fatal("missing preview task")
				}
				hoverSample = image.Pt(box.Max.X+2, box.Min.Y+box.Dy()/2)
				router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(box.Min.X+box.Dx()/2), float32(box.Min.Y+box.Dy()/2))})
				for range 3 {
					frame()
				}
				now = now.Add(kit.TooltipDelay + time.Millisecond)
				for range 4 {
					frame()
				}
				warm = false
			}
			gtx.Now = now
			return root.Layout(gtx)
		})
		name := "sidebar-codex-light.png"
		if dark {
			name = "sidebar-codex-dark.png"
		}
		if err := window.Screenshot(screenshotRoot{widget}, 1120, 900, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
		capture, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		pixels, err := png.Decode(capture)
		capture.Close()
		if err != nil {
			t.Fatal(err)
		}
		got := color.NRGBAModel.Convert(pixels.At(hoverSample.X, hoverSample.Y)).(color.NRGBA)
		if got != theme.SubtleHover {
			t.Fatalf("hover background stops before the suffix: got %v want %v at %v", got, theme.SubtleHover, hoverSample)
		}
	}
}

func TestKeelSidebarDirectPinAndConfirmedDeletePersist(t *testing.T) {
	locale.Apply(locale.Chinese())
	a := conversationFixture(t)
	w, err := a.backend.service.AddWorkspace(context.Background(), desktopservice.AddWorkspaceInput{Name: "Actions", Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := a.backend.service.CreateTask(context.Background(), desktopservice.CreateTaskInput{WorkspaceID: w.ID, Title: "Persist sidebar actions", Prompt: "Say hello", WorkflowID: "single_agent", Harness: "codex", Sandbox: "read-only", WorktreeMode: "project"})
	if err != nil {
		t.Fatal(err)
	}
	a.workspaces = []workspaces.Workspace{w}
	a.tasks = map[string][]domaintasks.Task{w.ID: {task}}
	a.ui.Expanded[w.ID] = true
	a.task, a.taskID = nil, ""
	a.workspaceID = w.ID
	router, frame, click := alignmentRouter(el.Root(a), 1120, 900, 1)
	find := func(label string) image.Rectangle {
		t.Helper()
		box, ok := sidebarControl(router.AppendSemantics(nil), label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		return box
	}
	move := func(b image.Rectangle) {
		router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(b.Min.X+b.Dx()/2), float32(b.Min.Y+b.Dy()/2))})
		frame()
		frame()
	}
	openActions := func() {
		t.Helper()
		move(find(task.Title))
		// Let the task preview close when the pointer reaches the suffix.
		move(find("任务操作"))
		click(find("任务操作"))
	}
	getTask := func() (domaintasks.Task, error) {
		items, e := a.backend.service.ListTasks(a.ctx, w.ID)
		if e != nil {
			return domaintasks.Task{}, e
		}
		for _, v := range items {
			if v.ID == task.ID {
				return v, nil
			}
		}
		return domaintasks.Task{}, domaintasks.ErrNotFound
	}
	wait := func(done func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for !done() {
			if time.Now().After(deadline) {
				t.Fatal("sidebar action did not persist")
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	openActions()
	click(find("置顶"))
	wait(func() bool {
		current, e := getTask()
		return e == nil && current.Pinned
	})
	task, err = getTask()
	if err != nil {
		t.Fatal(err)
	}
	a.tasks[w.ID] = []domaintasks.Task{task}
	frame()
	frame()
	openActions()
	click(find("取消置顶"))
	wait(func() bool {
		current, e := getTask()
		return e == nil && !current.Pinned
	})
	openActions()
	click(find("删除"))
	click(find("取消"))
	if _, err = getTask(); err != nil {
		t.Fatal("cancel deleted the persisted task", err)
	}
	openActions()
	click(find("删除"))
	click(find("删除"))
	wait(func() bool { items, e := a.backend.service.ListTasks(a.ctx, w.ID); return e == nil && len(items) == 0 })
}

func TestRunningSidebarIconDoesNotScheduleAnimation(t *testing.T) {
	a := conversationFixture(t)
	item := a.sidebarTask(domaintasks.Task{ID: "steady-running", Status: domaintasks.StatusRunning})
	router, frame, _ := alignmentRouter(el.Root(item.IconView), 32, 32, 1)
	frame()
	frame()
	if at, ok := router.PeekWakeup(); ok {
		t.Fatalf("steady running icon scheduled a redraw at %v", at)
	}
}

func TestSidebarSessionTypeAndWorktreeMenu(t *testing.T) {
	a := conversationFixture(t)
	task := &a.tasks["modu"][0]
	task.Title = "fix(ui): 支持截图"
	task.Worktree = &workspaces.Worktree{Managed: true, Branch: "onecatch/hello", Root: "/tmp/hello"}
	if taskCategory(*task) != "fix" {
		t.Fatal("missing inferred type")
	}
	router, frame, _ := alignmentRouter(el.Root(a), 1120, 800, 1)
	check := func(name string) {
		t.Helper()
		if _, ok := alignmentNode(router.AppendSemantics(nil), name, name == uiText("清理 Worktree")); !ok {
			t.Fatalf("missing %s", name)
		}
	}
	check("Worktree")
	check(uiText("修复"))
	task.Category = "perf"
	frame()
	frame()
	check(uiText("性能"))
	menu := a.taskMenu(*task)
	menu.SetValue(true)
	frame()
	frame()
	check(uiText("清理 Worktree"))
	task.Worktree.Unavailable = true
	frame()
	frame()
	if a.taskMenu(*task) == menu || menu.Value() {
		t.Fatal("stale cleanup action")
	}
	check(uiText("已清理"))
}

func TestLegacySessionCategories(t *testing.T) {
	for text, want := range map[string]string{"修复登录异常": "fix", "增加图片预览": "feat", "性能优化": "perf", "重构项目列表": "refactor", "补齐测试": "test", "完善文档": "docs", "调研模型": "research", "升级依赖": "chore", "Hello": "other"} {
		if got := taskCategory(domaintasks.Task{Prompt: text}); got != want {
			t.Errorf("%s: %s", text, got)
		}
	}
}

func TestSidebarWorktreeAndTypePrecedeLongTitle(t *testing.T) {
	for _, scale := range []int{1, 2} {
		a := conversationFixture(t)
		a.ui.Preferences.SidebarWidth = 180
		task := &a.tasks["modu"][0]
		task.Title = "长标题需要截断时应保留工作目录和操作类型"
		task.Category = "fix"
		task.Worktree = &workspaces.Worktree{Managed: true}
		router, frame, _ := alignmentRouter(el.Root(a), 1120, 800, scale)
		for _, pinned := range []bool{false, true} {
			task.Pinned = pinned
			frame()
			frame()
			nodes := router.AppendSemantics(nil)
			loc, l := alignmentNode(nodes, "Worktree", false)
			kind, k := alignmentNode(nodes, uiText("修复"), false)
			label, b := alignmentNode(nodes, task.Title, false)
			agent, r := alignmentNode(nodes, "Agent 图标："+task.Harness, false)
			if !l || !b || !k || !r || loc.Bounds.Max.X > kind.Bounds.Min.X || kind.Bounds.Max.X >= agent.Bounds.Min.X || agent.Bounds.Max.X >= label.Bounds.Min.X || label.Bounds.Dx() < 21*scale {
				t.Fatalf("pinned=%v scale=%d location=%v type=%v label=%v agent=%v", pinned, scale, loc.Bounds, kind.Bounds, label.Bounds, agent.Bounds)
			}
		}
	}
}

// Session titles live inside the clickable sidebar row alongside the agent.
func sidebarControl(nodes []input.SemanticNode, name string) (image.Rectangle, bool) {
	for _, n := range nodes {
		if !n.Desc.Disabled && n.Desc.Gestures&input.ClickGesture != 0 {
			if n.Desc.Label == name {
				return n.Desc.Bounds, true
			}
			for _, category := range tasklabels.Categories {
				if n.Desc.Label == uiText(category.Label) {
					if _, ok := alignmentNode(n.Children, name, false); ok {
						return n.Desc.Bounds, true
					}
					break
				}
			}
		}
		if box, ok := sidebarControl(n.Children, name); ok {
			return box, true
		}
	}
	return image.Rectangle{}, false
}

func checkPreviewSelection(t *testing.T, router *input.Router, frame func(), now *time.Time, scale int) {
	t.Helper()
	panel, ok := alignmentNode(router.AppendSemantics(nil), "任务详情：Say hello", false)
	if !ok {
		t.Fatal("missing session preview")
	}
	start := f32.Pt(float32(panel.Bounds.Min.X+12*scale), float32(panel.Bounds.Min.Y+21*scale))
	end := start.Add(f32.Pt(float32(23*scale), 0))
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: start})
	frame()
	*now = now.Add(time.Second)
	frame()
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: start, Buttons: pointer.ButtonPrimary, Time: time.Second})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: end, Buttons: pointer.ButtonPrimary, Time: time.Second + 100*time.Millisecond})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: end, Time: time.Second + 150*time.Millisecond})
	frame()
	selectionKey(router, frame, "C")
	if _, data, ok := router.WriteClipboard(); !ok || string(data) != "Say" {
		t.Fatalf("drag copy got %q, want just Say", data)
	}
}

func TestSidebarCategoryStableDuringFractionalResize(t *testing.T) {
	for _, scale := range []float32{1.25, 1.5, 1.6, 1.75} {
		a := conversationFixture(t)
		task := &a.tasks["modu"][0]
		task.Title = "优化用量页面刷新及项目和会话排序测试"
		task.Category = "fix"
		root := el.Root(a)
		var router input.Router
		var ops op.Ops
		var initial image.Rectangle
		for _, width := range []float32{380, 381, 382, 383, 384, 383, 382, 381, 380, 244, 211, 180} {
			a.ui.Preferences.SidebarWidth = width
			ops.Reset()
			root.Layout(layout.Context{Ops: &ops, Now: time.Now(), Source: router.Source(), Constraints: layout.Exact(image.Pt(int(1120*scale), int(800*scale))), Metric: unit.Metric{PxPerDp: scale, PxPerSp: scale}})
			router.Frame(&ops)
			nodes := router.AppendSemantics(nil)
			kind, ok := alignmentNode(nodes, uiText("修复"), false)
			if !ok {
				t.Fatal("missing category")
			}
			if initial.Empty() {
				initial = kind.Bounds
			}
			if kind.Bounds != initial {
				t.Fatalf("scale %v width %v: category changed from %v to %v", scale, width, initial, kind.Bounds)
			}
			if title, ok := alignmentTextAtRow(nodes, task.Title, kind.Bounds); !ok || title.Dx() < int(20*scale) {
				t.Fatalf("scale %v width %v: title %v", scale, width, title)
			}
		}
	}
}
