package mobile

import (
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/service/mobile"
)

func TestPhoneReplyDockMotion(t *testing.T) {
	prev := theme.ReducedMotion
	defer func() { theme.ReducedMotion = prev }()
	theme.ReducedMotion = false
	a := &client{page: conversation, run: mobile.RunView{ID: "r", Status: "succeeded", Runtime: "codex"}}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	router, frame := mobileTestFrames(a)
	center := func(label string) f32.Point {
		t.Helper()
		p, ok := findSemanticTextboxCenter(router, label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		return p
	}
	tap := func(p f32.Point) {
		for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
			router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 1, Position: p})
			frame()
		}
		frame()
	}
	settle := func() {
		for range 18 {
			frame()
		}
	}
	frame()
	idle, clip := center("追加指令"), center("添加图片")
	checkCollapsed := func() {
		t.Helper()
		if center("追加指令") != idle || center("添加图片") != clip || clip.Y != idle.Y {
			t.Fatalf("paperclip and field must share the idle row: %v %v", clip, idle)
		}
		if clip.X >= idle.X {
			t.Fatal("paperclip must be on the left")
		}
		for _, name := range []string{"会话权限", "发送"} {
			if _, ok := findSemanticTextboxCenter(router, name); ok {
				t.Fatalf("%s still present in empty dock", name)
			}
		}
	}
	checkCollapsed()
	outside := f32.Pt(160, 280)
	tap(idle)
	for range 3 {
		frame()
	}
	mid := center("追加指令")
	for range 16 {
		frame()
		if center("添加图片") != clip {
			t.Fatal("paperclip moved during expansion")
		}
	}
	full, send := center("追加指令"), center("发送")
	if send.Y != clip.Y || center("会话权限").Y != clip.Y {
		t.Fatal("expanded controls must align with the paperclip")
	}
	if !(idle.Y > mid.Y && mid.Y > full.Y && full.Y < center("会话权限").Y-30) {
		t.Fatalf("missing focus transition: %v -> %v -> %v", idle, mid, full)
	}
	tap(outside)
	for range 3 {
		frame()
	}
	if p := center("追加指令"); p.Y <= full.Y || p.Y >= idle.Y {
		t.Fatalf("abrupt blur: %v -> %v", full, p)
	}
	// Reverse before the capsule is closed and type during the transition.
	tap(center("追加指令"))
	router.Queue(key.EditEvent{Text: "继续"}, key.SelectionEvent{Start: 2, End: 2})
	settle()
	typed := center("追加指令")
	tap(outside)
	settle()
	if a.draft != "继续" || center("追加指令") != typed || typed.Y > full.Y+1 {
		t.Fatalf("draft lost or collapsed on blur: %q, %v", a.draft, center("追加指令"))
	}
	a.draft = ""
	settle()
	checkCollapsed()

	// Press the paperclip without launching a native picker, then supply its result.
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: clip})
	frame()
	if st := a.taps["attach-r"]; st == nil || !st.pressed {
		t.Fatal("empty field intercepted paperclip tap")
	}
	router.Queue(pointer.Event{Kind: pointer.Cancel, Source: pointer.Touch, PointerID: 1})
	frame()
	img, err := preparePendingImage(pickedImage{Name: "test.png", MIMEType: "image/png", Data: makeTestPNG(t, 80, 80)})
	if err != nil {
		t.Fatal(err)
	}
	a.pendingImages = []pendingImage{img}
	settle()
	if center("发送") != send || center("追加指令") != full {
		t.Fatal("image-only draft did not expand")
	}
	for _, n := range router.AppendSemantics(nil) {
		if n.Desc.Label == "移除图片" {
			b := n.Desc.Bounds
			tap(f32.Pt(float32(b.Min.X+b.Max.X)/2, float32(b.Min.Y+b.Max.Y)/2))
			break
		}
	}
	settle()
	if len(a.pendingImages) != 0 {
		t.Fatal("image was not removed")
	}
	checkCollapsed()

	// An empty editor must stay expanded until the access button is released.
	tap(idle)
	settle()
	pos := center("会话权限")
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: pos})
	settle()
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: pos})
	settle()
	if a.composePicker != composePickerRunAccess || a.accessRun.ID != a.run.ID {
		t.Fatal("permission tap lost when empty editor blurred")
	}
	a.composePicker = composePickerNone
	frame()
	checkCollapsed()

	theme.ReducedMotion = true
	tap(idle)
	if center("追加指令") != full {
		t.Fatal("reduced motion animated expansion")
	}
	tap(outside)
	checkCollapsed()
	a.run.Status = "running"
	frame()
	if center("中断") != send {
		t.Fatal("stop must remain available at the send position")
	}
	tap(send)
	if !a.confirmStop {
		t.Fatal("idle stop tap did not open confirmation")
	}
}

func TestPhoneAccessFastTapClosesKeyboard(t *testing.T) {
	a := &client{page: conversation, run: mobile.RunView{ID: "r", Status: "succeeded"}}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	router, frame := mobileTestFrames(a)
	frame()
	for _, label := range []string{"追加指令", "会话权限"} {
		pos, ok := findSemanticTextboxCenter(router, label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: pos},
			pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: pos})
		var state input.TextInputState
		for range 20 {
			frame()
			if st := router.TextInputState(); st != input.TextInputKeep {
				state = st
			}
		}
		if label == "会话权限" && (a.composePicker != composePickerRunAccess || state != input.TextInputClose) {
			t.Fatalf("sheet %v, keyboard %v", a.composePicker, state)
		}
	}
}
