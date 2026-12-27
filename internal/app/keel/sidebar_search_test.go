package keeldesktop

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
)

func TestSidebarSearchOpensPaletteAndFilters(t *testing.T) {
	applyPalette(false)
	a := conversationFixture(t)
	focused := false
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		view := a.Render(cx)
		if a.ui.SearchPalette != nil {
			focused = cx.Focused(a.ui.SearchPalette.FocusID())
		}
		return view
	}))
	router, frame, click := alignmentRouter(root, 1120, 800, 1)
	search, ok := findSkillControl(router.AppendSemantics(nil), "搜索任务")
	if !ok {
		t.Fatal("missing search entry")
	}
	click(search)
	frame()
	frame()
	if a.ui.SearchPalette == nil || !a.ui.SearchPalette.Value() {
		t.Fatal("search did not open")
	}
	if !focused {
		t.Fatal("opening search did not focus input")
	}
	router.Queue(key.EditEvent{Text: "Say hello"})
	frame()
	frame()
	if a.ui.SearchPalette.Query() != "Say hello" || a.ui.SearchPalette.MatchedCount() != 1 {
		t.Fatalf("palette search failed: %q / %d", a.ui.SearchPalette.Query(), a.ui.SearchPalette.MatchedCount())
	}
	if a.query != "" {
		t.Fatal("palette changed sidebar filtering")
	}
	a.ui.SearchCategory = "projects"
	a.refreshSearchItems()
	if a.ui.SearchPalette.MatchedCount() != 0 {
		t.Fatal("project category retained conversation")
	}
	a.ui.SearchPalette.SetQuery("modu")
	frame()
	if a.ui.SearchPalette.MatchedCount() != 1 {
		t.Fatal("project search failed")
	}
	a.ui.SearchPalette.SetQuery("")
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	frame()
	frame()
	if a.ui.SearchPalette.Value() {
		t.Fatal("Escape did not close search")
	}
	a.ui.Preferences.Collapsed = true
	a.focusTaskSearch()
	frame()
	frame()
	if !focused || !a.ui.Preferences.Collapsed || !a.ui.SearchPalette.Value() {
		t.Fatal("shortcut should open palette without expanding sidebar")
	}
	close, ok := findSkillControl(router.AppendSemantics(nil), locale.Current().Close)
	if !ok {
		t.Fatal("missing close button")
	}
	click(close)
	frame()
	frame()
	if a.ui.SearchPalette.Value() {
		t.Fatal("close button did not dismiss search")
	}
}

func TestRenderSidebarSearchPalette(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("set ONECATCH_KEEL_PREVIEWS")
	}
	defer applyPalette(false)
	for _, dark := range []bool{false, true} {
		applyPalette(dark)
		a := conversationFixture(t)
		a.dark = dark
		a.focusTaskSearch()
		root := el.Root(a)
		router, frame, _ := alignmentRouter(root, 1120, 800, 1)
		frame()
		frame()
		widget := core.Func(func(gtx core.C) core.D { gtx.Source = router.Source(); return root.Layout(gtx) })
		if err := window.Screenshot(screenshotRoot{widget}, 1120, 800, filepath.Join(dir, fmt.Sprintf("search-palette-%v.png", dark))); err != nil {
			t.Fatal(err)
		}
		a.ui.SearchPalette.SetValue(false)
		a.ui.Footer.SetValue(true)
		frame()
		frame()
		if err := window.Screenshot(screenshotRoot{widget}, 1120, 800, filepath.Join(dir, fmt.Sprintf("footer-menu-%v.png", dark))); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSidebarSearchAndProjectActions(t *testing.T) {
	for _, scale := range []int{1, 2} {
		a := conversationFixture(t)
		router, frame, click := alignmentRouter(el.Root(a), 1120, 800, scale)
		nodes := router.AppendSemantics(nil)
		for _, pair := range [][2]string{{"收起侧栏", "搜索任务"}, {"筛选任务状态", "新建项目"}} {
			left, l := findSkillControl(nodes, pair[0])
			right, r := findSkillControl(nodes, pair[1])
			if !l || !r || right.Min.X-left.Max.X != 4*scale || left.Min.Y != right.Min.Y || left.Size() != right.Size() {
				t.Fatalf("%v controls misaligned at %dx: %v %v", pair, scale, left, right)
			}
		}
		filter, _ := findSkillControl(nodes, "筛选任务状态")
		click(filter)
		frame()
		if !a.ui.Filters.Value() {
			t.Fatal("project filter did not open")
		}
	}
}

func TestMacSearchBesideSidebarToggle(t *testing.T) {
	for _, mode := range []string{"docked", "peek", "collapsed"} {
		for _, scale := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/%dx", mode, scale), func(t *testing.T) {
				a := conversationFixture(t)
				a.ui.Preferences.Collapsed = mode != "docked"
				root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
					if mode == "collapsed" {
						return el.Div().WFull().HFull().Child(a.headerForPlatform(cx, "darwin"))
					}
					inset := float32(0)
					if mode == "peek" {
						inset = sidebarPeekInset
					}
					return el.Div().W(el.Dp(180)).P(theme.SpaceLg + inset).Child(a.sidebarTitle(cx, mode == "peek", "darwin"))
				}))
				router, _, click := alignmentRouter(root, 1000, 100, scale)
				nodes := router.AppendSemantics(nil)
				label := "展开侧栏"
				if mode == "docked" {
					label = "收起侧栏"
				}
				toggle, ok := findSkillControl(nodes, label)
				search, found := findSkillControl(nodes, "搜索任务")
				if !ok || !found || toggle.Min.X != 94*scale || search.Min.X-toggle.Max.X != 4*scale || search.Min.Y+search.Dy()/2 != 26*scale || search.Dx() != 26*scale {
					t.Fatalf("toggle=%v search=%v", toggle, search)
				}
				click(search)
				if a.ui.SearchPalette == nil || !a.ui.SearchPalette.Value() {
					t.Fatal("search button did not open palette")
				}
			})
		}
	}
}
