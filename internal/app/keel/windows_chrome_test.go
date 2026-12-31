package keeldesktop

import (
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/system"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/window"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"testing"
)

type captionTestWindow struct {
	maximized bool
	calls     []string
}

func (*captionTestWindow) Focused() bool                                   { return true }
func (*captionTestWindow) Frameless() bool                                 { return true }
func (*captionTestWindow) TitleBarArea(float32, float32, float32, float32) {}
func (w *captionTestWindow) Maximized() bool                               { return w.maximized }
func (w *captionTestWindow) Minimize()                                     { w.calls = append(w.calls, "min") }
func (w *captionTestWindow) ToggleMaximize() {
	w.maximized = !w.maximized
	w.calls = append(w.calls, "max")
}
func (w *captionTestWindow) Close() { w.calls = append(w.calls, "close") }

func TestWindowsCaptionControls(t *testing.T) {
	for _, scale := range []int{1, 2} {
		w := &captionTestWindow{}
		restore := core.SetCurrentWindow(w)
		root := el.Root(el.ViewFunc(windowsWindowButtons))
		router, frame, click := alignmentRouter(root, 140, 44, scale)
		for _, label := range []string{"最小化", "最大化", "还原", "关闭"} {
			frame()
			node, ok := alignmentButton(router.AppendSemantics(nil), label)
			if !ok {
				t.Fatalf("missing %s", label)
			}
			if node.Bounds.Dx() != 44*scale || node.Bounds.Max.X > 140*scale {
				t.Fatalf("caption geometry %v", node.Bounds)
			}
			click(node.Bounds)
		}
		restore()
		if len(w.calls) != 4 || w.calls[0] != "min" || w.calls[3] != "close" || w.maximized {
			t.Fatalf("actions %v", w.calls)
		}
	}
}

func TestDesktopHeaderKeepsSidebarToggleBesideAppIcon(t *testing.T) {
	a := alignmentFixture(t)
	menu, err := window.NewMenuBar(window.MenuItem{Title: "OneCatch", Children: []window.MenuItem{{Title: "设置", OnSelect: func() {}}}})
	if err != nil {
		t.Fatal(err)
	}
	a.applicationMenu = menu
	for _, platform := range []string{"windows", "linux"} {
		for _, mode := range []string{"workspace", "team"} {
			for _, collapsed := range []bool{false, true} {
				a.ui.Preferences.Mode = mode
				a.ui.Preferences.Collapsed = collapsed
				root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return a.headerForPlatform(cx, platform) }))
				router, _, _ := alignmentRouter(root, 1000, 44, 1)
				nodes := router.AppendSemantics(nil)
				appIcon, ok := alignmentButton(nodes, "OneCatch 应用菜单")
				if !ok {
					t.Fatal("app icon menu missing")
				}
				label := "收起侧栏"
				if collapsed {
					label = "展开侧栏"
				}
				toggle, ok := alignmentButton(nodes, label)
				if !ok || toggle.Bounds.Max.Y > 44 {
					t.Fatalf("%s/%s collapsed=%v missing toggle: %v", platform, mode, collapsed, toggle.Bounds)
				}
				search, hasSearch := alignmentButton(nodes, "搜索任务")
				if !hasSearch || search.Bounds.Min.X-appIcon.Bounds.Max.X != 4 {
					t.Fatalf("%s/%s collapsed=%v search should sit 4px right of app icon: icon=%v search=%v", platform, mode, collapsed, appIcon.Bounds, search.Bounds)
				}
				if collapsed {
					// When collapsed, search and toggle tuck snugly beside the app icon.
					if toggle.Bounds.Min.X-search.Bounds.Max.X != 4 {
						t.Fatalf("%s/%s collapsed toggle not tucked beside search: search=%v toggle=%v", platform, mode, search.Bounds, toggle.Bounds)
					}
				} else {
					// When expanded, toggle aligns to the right edge of the sidebar header.
					wantRight := int(a.ui.Preferences.SidebarWidth) - 18
					if toggle.Bounds.Max.X != wantRight {
						t.Fatalf("%s/%s expanded toggle not right-aligned: toggle=%v want Max.X=%d", platform, mode, toggle.Bounds, wantRight)
					}
				}
			}
		}
	}
	a.ui.Preferences.Mode = "workspace"
	for _, platform := range []string{"windows", "linux"} {
		if got := sidebarContentHeight(platform, 600); got != 556 {
			t.Fatalf("%s sidebar footer exceeds content area: %v", platform, got)
		}
	}
	if got := sidebarContentHeight("darwin", 600); got != 600 {
		t.Fatalf("macOS sidebar changed: %v", got)
	}
}

func TestDesktopHeaderNativeDragHitRegion(t *testing.T) {
	a := alignmentFixture(t)
	a.ui.Preferences.Collapsed = false
	w := &captionTestWindow{}
	defer core.SetCurrentWindow(w)()
	for _, platform := range []string{"windows", "linux"} {
		for _, scale := range []int{1, 2} {
			root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return a.headerForPlatform(cx, platform) }))
			router, _, _ := alignmentRouter(root, 1000, 44, scale)
			position := f32.Pt(float32((a.ui.Preferences.SidebarWidth+100)*float32(scale)), 22*float32(scale))
			if action, ok := router.ActionAt(position); !ok || action != system.ActionMove {
				t.Fatalf("title area does not produce native move action at %v: %v %v", position, action, ok)
			}
			for _, label := range []string{"最小化", "最大化", "关闭", "收起侧栏", "搜索任务"} {
				node, ok := alignmentButton(router.AppendSemantics(nil), label)
				if !ok {
					t.Fatal(label)
				}
				p := f32.Pt(float32(node.Bounds.Min.X+node.Bounds.Dx()/2), float32(node.Bounds.Min.Y+node.Bounds.Dy()/2))
				if _, ok := router.ActionAt(p); ok {
					t.Fatalf("%s is covered by drag region", label)
				}
			}
		}
	}
}

type decoratedCaptionTestWindow struct{ captionTestWindow }

func (*decoratedCaptionTestWindow) Frameless() bool { return false }

func TestDecoratedDesktopDoesNotDuplicateCaptionButtons(t *testing.T) {
	w := &decoratedCaptionTestWindow{}
	defer core.SetCurrentWindow(w)()
	root := el.Root(el.ViewFunc(desktopWindowButtons))
	router, _, _ := alignmentRouter(root, 140, 44, 1)
	for _, label := range []string{"最小化", "最大化", "关闭"} {
		if _, ok := alignmentButton(router.AppendSemantics(nil), label); ok {
			t.Fatalf("duplicate system caption button: %s", label)
		}
	}
}

type teamCaptionWindow struct {
	captionTestWindow
	x, y, width, height float32
}

func (w *teamCaptionWindow) TitleBarArea(x, y, width, height float32) {
	w.x, w.y, w.width, w.height = x, y, width, height
}

func TestTeamMacCaptionSeparatesTextFromMoveHandle(t *testing.T) {
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.ui.Preferences.Collapsed = true
	a.team.detail = newConversation(a.ctx, a.backend)
	a.team.detail.taskID = "ts_probe"
	a.team.snapshot.Jobs = []domain.Job{{ID: "test", TaskID: "ts_probe", Title: "测试任务"}}
	a.team.log = teamLog{title: "测试任务", model: "gpt-5.4", harness: "trae", status: "completed"}
	w := &teamCaptionWindow{}
	defer core.SetCurrentWindow(w)()
	for _, scale := range []int{1, 2} {
		root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return a.headerForPlatform(cx, "darwin") }))
		router, _, _ := alignmentRouter(root, 1040, int(mainTitleBarHeight), scale)
		for _, label := range []string{"测试任务", "已完成", "未指定成员 · trae · gpt-5.4", "返回上一页", "任务概览", "服务设置", "展开侧栏"} {
			n, ok := alignmentNode(router.AppendSemantics(nil), label, false)
			if !ok {
				n, ok = alignmentButton(router.AppendSemantics(nil), label)
			}
			if !ok {
				t.Fatalf("missing %q", label)
			}
			pt := f32.Pt(float32(n.Bounds.Min.X+n.Bounds.Dx()/2), float32(n.Bounds.Min.Y+n.Bounds.Dy()/2))
			if act, ok := router.ActionAt(pt); ok && act == system.ActionMove {
				t.Fatalf("click on %s at %v starts drag", label, pt)
			}
			if label == "测试任务" && (pt.X < float32(scale)*w.x || pt.X >= float32(scale)*(w.x+w.width) || pt.Y < float32(scale)*w.y || pt.Y >= float32(scale)*(w.y+w.height)) {
				t.Fatal("title outside double-click region")
			}
			if dy := pt.Y - float32(scale)*mainTitleBarHeight/2; dy < -1 || dy > 1 {
				t.Fatalf("%s off native title-bar center by %vpx", label, dy)
			}
		}
		if action, ok := router.ActionAt(f32.Pt(720*float32(scale), mainTitleBarHeight/2*float32(scale))); !ok || action != system.ActionMove {
			t.Fatal("blank caption no longer moves the window")
		}
		a.team.log.title = "研究员复核调研 sandbox v2 原子能力和实现差异"
		narrow, _, _ := alignmentRouter(root, 480, int(mainTitleBarHeight), scale)
		nodes := narrow.AppendSemantics(nil)
		status, foundStatus := alignmentNode(nodes, "已完成", false)
		toggle, foundToggle := alignmentButton(nodes, "任务概览")
		if !foundStatus || !foundToggle || toggle.Bounds.Min.X-status.Bounds.Max.X < 24*scale {
			t.Fatalf("narrow caption lacks space between status %v and overview %v", status.Bounds, toggle.Bounds)
		}
		handle := f32.Pt(float32(toggle.Bounds.Min.X-16*scale), mainTitleBarHeight/2*float32(scale))
		if action, ok := narrow.ActionAt(handle); !ok || action != system.ActionMove {
			t.Fatal("long task title displaced the drag handle")
		}
		a.team.log.title = "测试任务"
	}
}

func TestTeamMainCaptionSharesNativeCenter(t *testing.T) {
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.ui.Preferences.Collapsed = true
	a.team.view = "channel"
	a.team.snapshot.Members = domain.DefaultMembers()
	defer core.SetCurrentWindow(&teamCaptionWindow{})()
	for _, scale := range []int{1, 2} {
		for _, width := range []int{480, 1040} {
			root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return a.headerForPlatform(cx, "darwin") }))
			router, _, _ := alignmentRouter(root, width, int(mainTitleBarHeight), scale)
			nodes := router.AppendSemantics(nil)
			labels := []string{"展开侧栏", "主会话", "团队服务已连接", "服务设置", "团队操作"}
			if width > 540 {
				labels = append(labels[:3], "5 位成员已启用", "服务设置", "团队操作")
			}
			last := 0
			for _, label := range labels {
				n, ok := alignmentNode(nodes, label, false)
				if !ok {
					n, ok = alignmentButton(nodes, label)
				}
				if !ok || n.Bounds.Min.X < last || n.Bounds.Max.X > width*scale {
					t.Fatalf("width %d: missing or overlapping %q %v", width, label, n.Bounds)
				}
				last = n.Bounds.Max.X
				pt := f32.Pt(float32(n.Bounds.Min.X+n.Bounds.Dx()/2), float32(n.Bounds.Min.Y+n.Bounds.Dy()/2))
				if dy := pt.Y - mainTitleBarHeight*float32(scale)/2; dy < -1 || dy > 1 {
					t.Fatalf("%s center off by %v", label, dy)
				}
				if action, ok := router.ActionAt(pt); ok && action == system.ActionMove {
					t.Fatalf("%s drags window", label)
				}
			}
		}
	}
}
