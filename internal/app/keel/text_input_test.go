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
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

func TestSharedMessageInputEnter(t *testing.T) {
	var draft string
	sends := 0
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		input := messageInput("test", "测试输入", "输入", 1, 6, func() { sends++ }, nil).Bind(&draft).WFull()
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
