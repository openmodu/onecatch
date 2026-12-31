package keeldesktop

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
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
	"github.com/dyike/keel/ui/theme"
)

// The overlay and the header both expose an expand button. Only the overlay is clickable where they overlap.
func previewToggle(nodes []input.SemanticNode) (image.Rectangle, bool) {
	for _, node := range nodes {
		if node.Desc.Label == "侧栏预览" {
			return findSkillControl(node.Children, "展开侧栏")
		}
		if box, ok := previewToggle(node.Children); ok {
			return box, true
		}
	}
	return image.Rectangle{}, false
}

func TestCollapsedSidebarHoverPreviewAndNestedMenus(t *testing.T) {
	applyPalette(false)
	for _, scale := range []int{1, 2} {
		t.Run(fmt.Sprint(scale), func(t *testing.T) {
			a := conversationFixture(t)
			root := el.Root(a)
			var router input.Router
			var ops op.Ops
			now := time.Now()
			frame := func() {
				ops.Reset()
				root.Layout(layout.Context{Ops: &ops, Source: router.Source(), Now: now, Constraints: layout.Exact(image.Pt(1120*scale, 800*scale)), Metric: unit.Metric{PxPerDp: float32(scale), PxPerSp: float32(scale)}})
				router.Frame(&ops)
			}
			settle := func() {
				for range 3 {
					frame()
				}
			}
			move := func(x, y float32) {
				router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(x, y)})
				settle()
			}
			click := func(box image.Rectangle) {
				p := f32.Pt(float32(box.Min.X+box.Dx()/2), float32(box.Min.Y+box.Dy()/2))
				router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: p}, pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: p})
				frame()
				router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p})
				settle()
			}
			find := func(label string) image.Rectangle {
				t.Helper()
				box, ok := findSkillControl(router.AppendSemantics(nil), label)
				if !ok {
					t.Fatalf("missing %q", label)
				}
				return box
			}
			settle()
			click(find("收起侧栏"))
			if !a.ui.Preferences.Collapsed || a.ui.SidebarPeek {
				t.Fatalf("collapse failed: collapsed=%v peek=%v blocked=%v", a.ui.Preferences.Collapsed, a.ui.SidebarPeek, a.ui.SidebarPeekBlocked)
			}
			toggle := find("展开侧栏")
			move(float32(700*scale), float32(300*scale))
			move(float32(toggle.Min.X+toggle.Dx()/2), float32(toggle.Min.Y+toggle.Dy()/2))
			if !a.ui.SidebarPeek || !a.ui.Preferences.Collapsed {
				t.Fatal("hover did not open a temporary preview")
			}
			panel, ok := alignmentNode(router.AppendSemantics(nil), "侧栏预览", false)
			// The preview is anchored inside the content, below any desktop header.
			top := 8
			if usesDesktopHeader(runtime.GOOS) {
				top += 44
			}
			if !ok || panel.Bounds.Min != image.Pt(8*scale, top*scale) || panel.Bounds.Dy() != 560*scale {
				t.Fatal("preview misplaced", panel.Bounds)
			}
			row, ok := sidebarControl(router.AppendSemantics(nil), "Say hello")
			if !ok {
				t.Fatal("missing session in temporary sidebar")
			}
			move(float32(row.Min.X+row.Dx()/2), float32(row.Min.Y+row.Dy()/2))
			now = now.Add(kit.TooltipDelay + time.Millisecond)
			settle()
			checkPreviewSelection(t, &router, settle, &now, scale)
			if !a.ui.SidebarPeek {
				t.Fatal("selection closed temporary sidebar")
			}
			router.Queue(key.Event{Name: key.NameEscape, State: key.Press}, key.Event{Name: key.NameEscape, State: key.Release})
			settle()
			project := find("modu")
			move(float32(project.Min.X+project.Dx()/2), float32(project.Min.Y+project.Dy()/2))
			now = now.Add(200 * time.Millisecond)
			settle()
			if !a.ui.SidebarPeek {
				t.Fatal("moving into preview closed it")
			}
			click(find("项目操作"))
			edit := find("编辑项目…")
			move(float32(edit.Min.X+edit.Dx()/2), float32(edit.Min.Y+edit.Dy()/2))
			now = now.Add(500 * time.Millisecond)
			settle()
			if !a.ui.SidebarPeek || !a.projectMenu(a.workspaces[0]).Value() {
				t.Fatal("nested menu closed the preview")
			}
			router.Queue(key.Event{Name: key.NameEscape, State: key.Press}, key.Event{Name: key.NameEscape, State: key.Release})
			settle()
			if a.projectMenu(a.workspaces[0]).Value() {
				t.Fatal("Escape did not close nested menu")
			}
			move(float32(700*scale), float32(300*scale))
			now = now.Add(100 * time.Millisecond)
			settle()
			if !a.ui.SidebarPeek {
				t.Fatal("preview closed before grace period")
			}
			now = now.Add(100 * time.Millisecond)
			settle()
			if a.ui.SidebarPeek {
				t.Fatal("preview stayed open after pointer left")
			}
			toggle = find("展开侧栏")
			move(float32(toggle.Min.X+toggle.Dx()/2), float32(toggle.Min.Y+toggle.Dy()/2))
			if !a.ui.SidebarPeek {
				t.Fatal("preview did not reopen")
			}
			pin, ok := previewToggle(router.AppendSemantics(nil))
			if !ok {
				t.Fatal("missing preview toggle")
			}
			click(pin)
			if a.ui.Preferences.Collapsed || a.ui.SidebarPeek {
				t.Fatal("click did not pin sidebar open")
			}
			find("收起侧栏")
		})
	}
}

func TestRenderCollapsedSidebarPreview(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("set ONECATCH_KEEL_PREVIEWS to render")
	}
	defer applyPalette(false)
	for _, dark := range []bool{false, true} {
		applyPalette(dark)
		a := conversationFixture(t)
		a.dark = dark
		a.ui.Preferences.Collapsed = true
		root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { a.ui.SidebarPeek = true; return a.Render(cx) }))
		if err := screenshotWithFocus(root, 1120, 800, filepath.Join(dir, fmt.Sprintf("sidebar-peek-dark-%v.png", dark))); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSidebarToggleSharesNativeTrafficLightCenter(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("native traffic lights are macOS only")
	}
	for _, width := range []int{860, 1120} {
		for _, scale := range []int{1, 2} {
			t.Run(fmt.Sprintf("%d/%dx", width, scale), func(t *testing.T) {
				a := conversationFixture(t)
				router, frame, click := alignmentRouter(el.Root(a), width, 800, scale)
				find := func(label string) image.Rectangle {
					t.Helper()
					box, ok := findSkillControl(router.AppendSemantics(nil), label)
					if !ok {
						t.Fatalf("missing %s", label)
					}
					return box
				}
				assertCenter := func(box image.Rectangle, wantMinX, wantMaxX int) {
					t.Helper()
					if box.Min.Y+box.Dy()/2 != int(mainTitleBarHeight/2)*scale {
						t.Fatalf("toggle %v differs from native center %.0fdp", box, mainTitleBarHeight/2)
					}
					if wantMinX >= 0 && box.Min.X != wantMinX {
						t.Fatalf("toggle %v want Min.X=%d", box, wantMinX)
					}
					if wantMaxX >= 0 && box.Max.X != wantMaxX {
						t.Fatalf("toggle %v want Max.X=%d", box, wantMaxX)
					}
				}
				sidebarW := int(a.ui.Preferences.SidebarWidth)
				if sidebarW == 0 {
					sidebarW = 240
				}
				if width >= 861 {
					fixed := find("收起侧栏")
					assertCenter(fixed, -1, (sidebarW-int(theme.SpaceLg))*scale)
					click(fixed)
				}
				collapsed := find("展开侧栏")
				assertCenter(collapsed, int(macSidebarToggleLeft+30)*scale, -1)
				// Open the overlay through state here; the hover lifecycle has its own
				// real-pointer regression. Check geometry after layout settles.
				a.ui.SidebarPeek = true
				frame()
				frame()
				box, ok := previewToggle(router.AppendSemantics(nil))
				if !ok {
					t.Fatal("missing preview toggle")
				}
				assertCenter(box, -1, (sidebarW+int(sidebarPeekInset)-int(theme.SpaceLg))*scale)
			})
		}
	}
}

// Check rendered pixels: Sidebar owns child fills, so changing only its outer
// container previously left the pane at the same shade as the conversation.
func TestDarkSidebarPreviewHasAnElevatedSurface(t *testing.T) {
	applyPalette(true)
	defer applyPalette(false)
	a := conversationFixture(t)
	a.dark = true
	a.ui.Preferences.Collapsed = true
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { a.ui.SidebarPeek = true; return a.Render(cx) }))
	paneColor, pageColor := theme.Surface, theme.Bg
	path := filepath.Join(t.TempDir(), "preview.png")
	if err := screenshotWithFocus(root, 1120, 800, path); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	pixels, err := png.Decode(file)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(pixels.At(x*2, y*2)).(color.NRGBA) }
	if got := at(15, 150); got != paneColor {
		t.Fatalf("preview filled by its child: got %v want %v", got, paneColor)
	}
	if got := at(600, 80); got != pageColor {
		t.Fatalf("pane palette leaked into page: got %v want %v", got, pageColor)
	}
	if paneColor == pageColor {
		t.Fatal("preview indistinguishable from page")
	}
	if theme.Bg != pageColor {
		t.Fatal("scoped sidebar palette changed the global palette")
	}
}
