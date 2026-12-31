package mobile

import (
	"bytes"
	"fmt"
	"image/png"
	"strings"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestPhoneDockGlassHasNoOuterShadow(t *testing.T) {
	defer applyTheme(ui.dark)
	for _, dark := range []bool{false, true} {
		applyTheme(dark)
		a := teamTestClient(t)
		a.mode, a.dark = "team", dark
		const width, height = 390, 740
		w := windowtest.New(t, window.Options{Width: width, Height: height, Content: el.Root(a)})
		img, err := png.Decode(bytes.NewReader(w.Screenshot()))
		if err != nil {
			t.Fatal(err)
		}
		// With a short feed, the gaps below both capsules should be bare
		// canvas all the way across, including just outside the rounded ends.
		for _, bottom := range []int{height - phoneTabInset - 12, height - phoneTabBottom} {
			for y := bottom + 1; y < bottom+6; y++ {
				bg := img.At(0, y)
				for x := 12; x < width-12; x++ {
					if c := img.At(x, y); c != bg {
						t.Fatalf("dark=%v: stray shadow at %d,%d: %v, want %v", dark, x, y, c, bg)
					}
				}
			}
		}
	}
}

func TestPhoneTeamFeedBehindGlass(t *testing.T) {
	a := teamTestClient(t)
	a.mode = "team"
	a.team.snapshot.State.Feed[0].Text = strings.Repeat("测试滚动区域。", 64)
	w := windowtest.New(t, window.Options{Width: 390, Height: 640, Content: el.Root(a)})
	w.Render()
	end := w.Find("查看任务")
	editor := w.Find("团队指令")
	if end.Y+end.Height > editor.Y || a.phoneNav.offset <= 0 {
		t.Fatalf("expected final action above editor: action=%+v editor=%+v offset=%v", end, editor, a.phoneNav.offset)
	}
	// Put the action directly under the editor. Tapping there must focus
	// the editor and never open the task underneath.
	w.Scroll("查看任务", -float32(editor.Y+editor.Height/2-end.Y-end.Height/2))
	w.Render()
	behind := w.Find("查看任务")
	if behind.Y >= editor.Y+editor.Height || behind.Y+behind.Height <= editor.Y {
		t.Fatalf("action did not scroll behind the editor: %+v vs %+v", behind, editor)
	}
	w.Click("查看任务")
	w.Type("保留草稿")
	if a.team.view != "channel" || a.team.chatDraft != "保留草稿" {
		t.Fatalf("touch leaked through editor: view=%q, draft=%q", a.team.view, a.team.chatDraft)
	}
}

func TestPhoneNavigationPreservesTabState(t *testing.T) {
	a := teamTestClient(t)
	a.draft = "待提交的任务"
	a.pendingImages = []pendingImage{{Name: "draft.png"}}
	a.team.chatDraft = "待发送的团队指令"
	a.usageLoadedFor = a.device.ID
	a.usageItems = []agentrun.AccountUsage{
		{Runtime: "codex", Warning: "Codex 额度不足"},
		{Runtime: "claude", Warning: "Claude 额度不足"},
	}
	const width, height = 320, 740
	w := windowtest.New(t, window.Options{Width: width, Height: height, Content: el.Root(a)})
	checkBottomTabs := func() int {
		t.Helper()
		work, team, stats := w.Find("工作台"), w.Find("自主团队"), w.Find("用量")
		if work.X < 0 || work.X+work.Width > team.X || team.X+team.Width > stats.X || stats.X+stats.Width > width {
			t.Fatalf("phone tabs overlap or overflow at 320dp: %+v %+v %+v", work, team, stats)
		}
		for _, tab := range []window.Element{work, team, stats} {
			if tab.Width < 44 || tab.Height < 44 {
				t.Fatalf("expected a minimum 44dp touch target, got %+v", tab)
			}
			if tab.Y != work.Y || tab.Height != work.Height || tab.Y < height-96 || tab.Y+tab.Height > height {
				t.Fatalf("expected aligned tabs at the bottom, got %+v %+v %+v", work, team, stats)
			}
		}
		return work.Y
	}
	if fab, top := w.Find("新建任务"), checkBottomTabs(); fab.Y+fab.Height > top {
		t.Fatalf("new task button overlaps bottom navigation at y=%d: %+v", top, fab)
	}

	w.Click("自主团队")
	if editor, top := w.Find("团队指令"), checkBottomTabs(); editor.Y+editor.Height > top {
		t.Fatalf("team editor overlaps bottom navigation at y=%d: %+v", top, editor)
	}
	w.Click("简报")
	w.Want("有帮助")
	w.Click("用量")
	checkBottomTabs()
	w.Want("强制刷新全部用量")
	w.WantNot("有帮助")
	w.WantNot("工作台会话 A")
	if a.prefs.Mode != "team" {
		t.Fatalf("usage changed the preferred mode to %q", a.prefs.Mode)
	}
	w.Want("Claude 额度不足")
	w.Click("筛选 Codex")
	w.WantNot("Claude 额度不足")

	w.Click("自主团队")
	w.Want("有帮助")
	w.WantNot("强制刷新全部用量")
	w.Click("查看任务")
	w.Want("任务追加指令")
	w.WantNot("工作台")
	w.WantNot("自主团队")
	w.WantNot("用量")
	w.Click("返回")
	checkBottomTabs()
	w.Click("主会话")
	w.Want("待发送的团队指令")
	w.Click("工作台")
	w.Want("工作台会话 A")
	w.WantNot("团队指令")
	if a.prefs.Mode != "" || a.draft != "待提交的任务" || len(a.pendingImages) != 1 || a.pendingImages[0].Name != "draft.png" {
		t.Fatalf("lost workbench state: mode=%q draft=%q attachments=%d", a.prefs.Mode, a.draft, len(a.pendingImages))
	}

	w.Click("用量")
	w.Want("Codex 额度不足")
	w.WantNot("Claude 额度不足")
}

func TestPhoneNavigationSystemBackFromUsage(t *testing.T) {
	for _, mode := range []string{"", "team"} {
		a := teamTestClient(t)
		a.switchMode(mode)
		a.draft, a.team.chatDraft = "工作台草稿", "团队草稿"
		a.openUsage()
		router, frame := mobileTestFrames(a)
		frame()
		router.Queue(key.Event{Name: key.NameBack, State: key.Press})
		frame()
		frame()
		if a.page != inbox || a.mode != mode || a.draft != "工作台草稿" || a.team.chatDraft != "团队草稿" {
			t.Fatalf("back from usage lost mode %q or drafts: page=%v mode=%q drafts=%q/%q", mode, a.page, a.mode, a.draft, a.team.chatDraft)
		}
	}
}

func TestPhoneNavigationScroll(t *testing.T) {
	previous := theme.ReducedMotion
	t.Cleanup(func() { theme.ReducedMotion = previous })
	for _, reduced := range []bool{false, true} {
		theme.ReducedMotion = reduced
		for _, tab := range []string{"工作台", "自主团队", "用量"} {
			t.Run(fmt.Sprintf("%s/reduced=%t", tab, reduced), func(t *testing.T) {
				a := teamTestClient(t)
				switch tab {
				case "工作台":
					a.host = inboxStatusFixture().host
				case "自主团队":
					a.mode, a.team.view = "team", "activity"
				case "用量":
					a.page = usage
					for range 10 {
						a.usageItems = append(a.usageItems, agentrun.AccountUsage{Runtime: "codex", Warning: "用量提示"})
					}
				}
				r, frame := mobileTestFramesAt(a, 360, 460)
				settle := func() {
					for range 18 {
						frame()
					}
				}
				touch := func(kind pointer.Kind, pt f32.Point) {
					r.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 1, Position: pt})
					frame()
				}
				center := func(name string) f32.Point {
					t.Helper()
					pt, ok := findSemanticTextboxCenter(r, name)
					if !ok {
						t.Fatalf("missing %s", name)
					}
					return pt
				}
				settle()
				start := center(tab)
				tools := center("切换电脑")
				if a.phoneNav.content <= a.phoneNav.viewport+120 {
					t.Fatalf("non-scrollable test fixture for %s: %f / %f", tab, a.phoneNav.content, a.phoneNav.viewport)
				}
				touch(pointer.Press, f32.Pt(90, 310))
				touch(pointer.Move, f32.Pt(90, 275))
				touch(pointer.Move, f32.Pt(90, 190))
				frame()
				frame()
				if tab != "工作台" {
					checkPinned := func() {
						t.Helper()
						if a.phoneNav.hidden || a.phoneNav.collapse.Get() != 0 || center(tab) != start || center("切换电脑") != tools {
							t.Fatalf("%s navigation moved at y=%v", tab, a.phoneNav.offset)
						}
						for _, name := range []string{"工作台", "自主团队", "用量"} {
							if center(name).Y != start.Y {
								t.Fatalf("%s tab moved during scroll", name)
							}
						}
					}
					checkPinned()
					settle()
					before := a.phoneNav.offset
					if before < 50 {
						t.Fatalf("%s list did not scroll: %v", tab, before)
					}
					checkPinned()
					touch(pointer.Move, f32.Pt(90, 225))
					touch(pointer.Release, f32.Pt(90, 225))
					settle()
					if a.phoneNav.offset >= before {
						t.Fatalf("%s list did not reverse: %v -> %v", tab, before, a.phoneNav.offset)
					}
					checkPinned()
					return
				}
				if p := a.phoneNav.collapse.Get(); reduced && p != 1 || !reduced && (p <= 0 || p >= 1) {
					t.Fatalf("unexpected intermediate progress %v", p)
				}
				settle()
				compact := center(tab)
				if compact.X >= 60 || compact.Y < 400 || a.phoneNav.collapse.Get() != 1 {
					t.Fatalf("did not contract to the lower left: %v, y=%f collapse=%f", compact, a.phoneNav.offset, a.phoneNav.collapse.Get())
				}
				for _, other := range []string{"工作台", "自主团队", "用量"} {
					if _, ok := findSemanticTextboxCenter(r, other); other != tab && ok {
						t.Fatalf("inactive tab still accessible while compact: %q", other)
					}
				}
				if p := center("新建任务"); p.Y != compact.Y || p.X < 300 {
					t.Fatalf("misaligned new-task button %v and tab %v", p, compact)
				}
				touch(pointer.Move, f32.Pt(90, 225))
				touch(pointer.Release, f32.Pt(90, 225))
				settle()
				if p := center(tab); p != start || a.phoneNav.offset <= 0 || a.phoneNav.collapse.Get() != 0 {
					t.Fatalf("reverse should expand before reaching top: got %v want %v (offset %v)", p, start, a.phoneNav.offset)
				}
				r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(90, 240), Scroll: f32.Pt(0, 40)})
				settle()
				if !a.phoneNav.hidden {
					t.Fatal("failed to collapse a second time")
				}
				before := a.phoneNav.offset
				touch(pointer.Press, compact)
				touch(pointer.Release, compact)
				settle()
				if center(tab) != start || a.phoneNav.offset != before {
					t.Fatal("tap should expand without changing the scroll position")
				}
			})
		}
	}
}

func TestPhoneNavigationHidesWhileEditingTeam(t *testing.T) {
	a := teamTestClient(t)
	a.mode, a.team.chatDraft = "team", "继续测试"
	r, frame := focusTouchInput(t, "team-chat-input", "团队指令", a)
	check := func(h int, visible bool) {
		t.Helper()
		frame(h)
		for _, label := range []string{"工作台", "自主团队", "用量"} {
			if _, ok := findSemanticTextboxCenter(r, label); ok != visible {
				t.Fatalf("%s visible=%t at height %d, want %t", label, ok, h, visible)
			}
		}
		// 18dp from the tool's center to its edge, 5dp inset, 1dp border.
		center, ok := findSemanticTextboxCenter(r, "选择团队项目")
		gap := float32(h) - center.Y - 24
		wantGap := float32(8)
		if visible {
			wantGap = phoneTabInset + 12
		}
		if !ok || gap < wantGap-1 || gap > wantGap+1 {
			t.Fatalf("space below team editor at height %d: got %vdp, want %vdp", h, gap, wantGap)
		}
	}
	check(812, false)
	check(700, false)
	check(420, false)
	check(560, false)
	// Android Back can dismiss the keyboard while retaining editor focus.
	check(812, true)
	check(420, false)
	check(812, true)
	pos, ok := findSemanticTextboxCenter(r, "用量")
	if !ok {
		t.Fatal("missing usage tab")
	}
	r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: pos})
	frame(812)
	r.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: pos})
	frame(812)
	frame(812)
	if a.page != usage || a.team.chatDraft != "继续测试" {
		t.Fatal("could not switch tabs with the draft intact after keyboard dismissal")
	}
}

func TestPhoneNavigationKeepsEachListPosition(t *testing.T) {
	a := teamTestClient(t)
	a.host = inboxStatusFixture().host
	a.team.view = "activity"
	for range 8 {
		a.usageItems = append(a.usageItems, agentrun.AccountUsage{Runtime: "codex", Warning: "暂未更新"})
	}
	w := windowtest.New(t, window.Options{Width: 360, Height: 480, Content: el.Root(a)})
	for i, name := range []string{"工作台", "自主团队", "用量"} {
		w.Click(name)
		distance := float32(42 + i*20)
		w.Scroll([]string{"检查移动端列表的触控区域", "暂停调度", "使用限额"}[i], distance)
		w.Render()
		if a.phoneNav.offset != distance {
			t.Fatalf("%s y=%v, want %v", name, a.phoneNav.offset, distance)
		}
		if name == "工作台" {
			w.Click(name) // expand the compact button
		}
	}
	for i, name := range []string{"工作台", "自主团队", "用量"} {
		w.Click(name)
		w.Render()
		if a.phoneNav.hidden || a.phoneNav.offset != float32(42+i*20) {
			t.Fatalf("returning to %s should restore its offset with tabs open, got y=%v compact=%t", name, a.phoneNav.offset, a.phoneNav.hidden)
		}
	}
}

func TestPhoneNavigationIgnoresLayoutChanges(t *testing.T) {
	var n phoneNavigation
	for _, step := range []struct {
		y, view, content float32
		collapsed        bool
	}{
		{0, 0, 0, false},
		{200, 600, 800, false}, // follow the latest message on entry
		{520, 280, 800, false}, // keyboard opens
		{565, 280, 845, false}, // a new message arrives
		{550, 280, 845, false},
		{555, 280, 845, false},
		{565, 280, 845, true},
		{561, 280, 845, true}, // small jitter
		{555, 280, 845, false},
	} {
		n.observe("team-channel-feed", step.y, step.view, step.content, false)
		if n.hidden != step.collapsed {
			t.Fatalf("at %+v, compact=%v", step, n.hidden)
		}
	}
}
