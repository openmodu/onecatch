package keeldesktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/locale"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

func TestSharedMessageInputEnter(t *testing.T) {
	var draft string
	sends := 0
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		input := messageInput(cx, "test", "测试输入", "输入", 1, 6, func() { sends++ }, nil).Bind(&draft).WFull()
		return el.Div().WFull().HFull().Child(messageEditor(cx, input).WFull())
	}))
	router, frame, click := alignmentRouter(root, 480, 200, 1)
	input, ok := alignmentNode(router.AppendSemantics(nil), "测试输入", false)
	if !ok {
		t.Fatal("editor missing")
	}
	click(input.Bounds)
	router.Queue(key.EditEvent{Text: "中文"}, key.SelectionEvent{Start: 2, End: 2})
	frame()
	frame()
	router.Queue(key.Event{Name: key.NameReturn, Modifiers: key.ModShift, State: key.Press})
	frame()
	frame()
	if sends != 0 || draft != "中文\n" {
		t.Fatalf("shift enter: %q sends=%d", draft, sends)
	}
	router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	frame()
	frame()
	if sends != 1 || draft != "中文\n" {
		t.Fatalf("enter: %q sends=%d", draft, sends)
	}
}

func TestTeamCrossMessageSelectionAndFullCopy(t *testing.T) {
	defer applyPalette(false)
	for _, scale := range []int{1, 2} {
		t.Run(fmt.Sprint(scale), func(t *testing.T) {
			applyPalette(true)
			a := teamTestApp(t)
			a.ui.Preferences.Mode = "team"
			a.team.view = "channel"
			a.team.snapshot.Feed = []domain.FeedItem{
				{ID: "a", Kind: "owner", Text: "第一段内容"},
				{ID: "b", Kind: "brain", Text: "第二段内容"},
				{ID: "c", Kind: "brain", Text: "正在更新"},
			}
			router, frame, click := alignmentRouter(el.Root(a), 1100, 800, scale)
			frame()
			start, ok := alignmentNode(router.AppendSemantics(nil), "第一段内容", false)
			end, ok2 := alignmentNode(router.AppendSemantics(nil), "第二段内容", false)
			if !ok || !ok2 {
				t.Fatal("messages missing")
			}
			from := f32.Pt(float32(start.Bounds.Min.X+1), float32(start.Bounds.Min.Y+start.Bounds.Dy()/2))
			to := f32.Pt(float32(end.Bounds.Max.X-1), float32(end.Bounds.Min.Y+end.Bounds.Dy()/2))
			router.Queue(pointer.Event{Source: pointer.Mouse, Kind: pointer.Press, Buttons: pointer.ButtonPrimary, Position: from, Time: time.Second})
			frame()
			router.Queue(pointer.Event{Source: pointer.Mouse, Kind: pointer.Move, Buttons: pointer.ButtonPrimary, Position: to, Time: 2 * time.Second})
			frame()
			router.Queue(pointer.Event{Source: pointer.Mouse, Kind: pointer.Release, Position: to, Time: 3 * time.Second})
			frame()
			frame()
			a.team.snapshot.Feed[2].Text = "后台已修正"
			frame()
			selectionKey(router, frame, "C")
			_, data, ok := router.WriteClipboard()
			if !ok || strings.Join(strings.Fields(string(data)), "") != "第一段内容第二段内容" {
				t.Fatalf("selection copy: %q", data)
			}
			a.team.snapshot.Feed[0].Text = "**更新后的原文**"
			frame()
			frame()
			btn, ok := alignmentButton(router.AppendSemantics(nil), "复制消息")
			if !ok {
				t.Fatal("copy button missing")
			}
			click(btn.Bounds)
			_, data, ok = router.WriteClipboard()
			if !ok || string(data) != a.team.snapshot.Feed[0].Text {
				t.Fatalf("source copy: %q", data)
			}
		})
	}
}

func TestInputCommandArrows(t *testing.T) {
	for _, kind := range []string{"field", "area", "prompt"} {
		t.Run(kind, func(t *testing.T) {
			const id = "target"
			value := "中文🙂"
			if kind != "field" {
				value = "甲\n中文🙂\n乙"
			}
			var doc el.InputDocument
			if err := doc.SetText(value); err != nil {
				t.Fatal(err)
			}
			var edit el.InputEdit
			first := true
			root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
				var input *el.InputEl
				switch kind {
				case "field":
					input = field(cx, id, "测试", &value)
				case "area":
					input = textArea(cx, id, "测试", &value, 2, 5)
				case "prompt":
					input = messageInput(cx, id, "测试", "", 1, 6, func() { t.Fatal("unexpected send") }, nil).Document(&doc)
				}
				if first {
					cx.Focus(id)
					first = false
				}
				edit, _ = cx.InputSelection(id)
				return el.Div().WFull().HFull().Child(input.WFull())
			}))
			router, frame, _ := alignmentRouter(root, 440, 240, 1)
			run := func(name key.Name, mods key.Modifiers, start, end int) {
				t.Helper()
				router.Queue(key.Event{Name: name, Modifiers: mods, State: key.Press})
				frame()
				frame()
				if edit.Start != start || edit.End != end || edit.Text != value {
					t.Fatalf("%v %v: got %+v, want %d,%d in %q", mods, name, edit, start, end, value)
				}
			}
			n := len([]rune(value))
			run(key.NameDownArrow, key.ModCommand, n, n)
			lo, hi := 0, n
			if kind != "field" {
				run(key.NameLeftArrow, 0, 6, 6)
				run(key.NameLeftArrow, 0, 5, 5)
				lo, hi = 2, 5
			}
			run(key.NameLeftArrow, key.ModCommand|key.ModShift, lo, hi)
			run(key.NameRightArrow, key.ModCommand|key.ModShift, hi, hi)
			run(key.NameLeftArrow, key.ModCommand, lo, lo)
			run(key.NameRightArrow, key.ModCommand, hi, hi)
			run(key.NameUpArrow, key.ModCommand|key.ModShift, 0, hi)
			run(key.NameDownArrow, key.ModCommand|key.ModShift, n, hi)
			run(key.NameUpArrow, key.ModCommand, 0, 0)
			run("A", key.ModShortcut, 0, n)
			run(key.NameLeftArrow, 0, 0, 0)
			run("A", key.ModShortcut, 0, n)
			run(key.NameRightArrow, 0, n, n)
		})
	}
}

func TestComposerCommandArrowsAndSearchFocus(t *testing.T) {
	a := conversationFixture(t)
	a.prompt = "先看这里\n都来了到了到了"
	a.composerFocusPending = true
	root := el.Root(a)
	router, frame, _ := alignmentRouter(root, 1120, 800, 1)
	press := func(name key.Name) {
		router.Queue(key.Event{Name: name, Modifiers: key.ModCommand, State: key.Press})
		frame()
		frame()
	}
	press(key.NameDownArrow)
	press(key.NameLeftArrow)
	start := len("先看这里\n")
	if r := a.promptDocument.Selection(); r.Start != start || r.End != start {
		t.Fatalf("composer line start: %+v", r)
	}
	a.openSearchPalette()
	frame()
	frame()
	router.Queue(key.EditEvent{Text: "查找"}, key.SelectionEvent{Start: 2, End: 2})
	frame()
	frame()
	press(key.NameLeftArrow)
	if r := router.EditorState().Selection.Range; r.Start != 0 || r.End != 0 || a.ui.SearchPalette.Query() != "查找" {
		t.Fatalf("search start: %+v, query=%q", r, a.ui.SearchPalette.Query())
	}
	press(key.NameRightArrow)
	if r := router.EditorState().Selection.Range; r.Start != 2 || r.End != 2 {
		t.Fatalf("search end: %+v", r)
	}
	if r := a.promptDocument.Selection(); r.Start != start || r.End != start {
		t.Fatalf("background composer moved: %+v", r)
	}
}

func TestKitSearchInputCommandArrows(t *testing.T) {
	for _, name := range []string{"settings", "find", "replace"} {
		t.Run(name, func(t *testing.T) {
			a := dagTestApp(t)
			p := workerTestSettings(a)
			p.section = "execution"
			editor := a.workflowEditor
			editor.OpenSearch(true)
			root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
				if name == "settings" {
					return p.Render(cx)
				}
				return renderCodeEditor(cx, editor)
			}))
			router, frame, click := alignmentRouter(root, 1080, 800, 1)
			if name != "find" {
				label := locale.Current().SearchSettings
				if name == "replace" {
					label = locale.Current().Replace
				}
				node, ok := alignmentNode(router.AppendSemantics(nil), label, false)
				if !ok {
					t.Fatalf("missing %q", label)
				}
				click(node.Bounds)
			}
			router.Queue(key.EditEvent{Text: "搜索"}, key.SelectionEvent{Start: 2, End: 2})
			frame()
			frame()
			router.Queue(key.Event{Name: key.NameLeftArrow, Modifiers: key.ModCommand | key.ModShift, State: key.Press})
			frame()
			frame()
			if r := router.EditorState().Selection.Range; r.Start != 0 || r.End != 2 {
				t.Fatalf("search selection: %+v", r)
			}
		})
	}
}
