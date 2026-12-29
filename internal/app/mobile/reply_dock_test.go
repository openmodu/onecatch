package mobile

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/gpu/headless"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/service/mobile"
)

func TestPhoneReplyDockMotion(t *testing.T) {
	checkReplyDockMotion(t, 360, 680)
}

func TestTabletReplyDockMotion(t *testing.T) {
	t.Run("portrait", func(t *testing.T) { checkReplyDockMotion(t, 834, 1210) })
	t.Run("landscape", func(t *testing.T) { checkReplyDockMotion(t, 1210, 834) })
}

func TestReplyDockAlignmentAcrossWidths(t *testing.T) {
	prev := theme.ReducedMotion
	defer func() { theme.ReducedMotion = prev }()
	theme.ReducedMotion = false
	a := &client{page: conversation, run: mobile.RunView{ID: "r", Status: "succeeded", Model: "gpt-5.4", ReasoningEffort: "high"}}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	// Reuse the conversation so the previous editor height is still available.
	for _, width := range []int{390, 1194, 834, 390} {
		router, frame := mobileTestFramesAt(a, width, 834)
		frame()
		field, fieldOK := findSemanticTextboxCenter(router, "追加指令")
		clip, clipOK := findSemanticTextboxCenter(router, "添加图片")
		if !fieldOK || !clipOK || field.Y != clip.Y {
			t.Errorf("width %d first frame: model field %v, paperclip %v", width, field, clip)
		}
	}
}

// The editor and attachment hit boxes can be aligned even when the model's
// letters sit low or get clipped. Use mobile fonts and the real root scaling.
func TestReplyDockModelInkAlignment(t *testing.T) {
	face, shaper := theme.Material.Face, theme.Material.Shaper
	defer func() { theme.Material.Face, theme.Material.Shaper = face, shaper }()
	loadMobileFonts()
	defer applyTheme(ui.dark)
	for _, tc := range []struct {
		width            int
		model, draft     string
		scale, fontScale float32
		dark             bool
	}{
		{390, "gpt-5.4", "", 2, 1, false},
		// Pixel 8 at 420 dpi uses fractional layout and native font metrics.
		{411, "gemini-4-neon", "", 2.625, 1, true},
		{411, "gemini-4-neon", "继续", 2.625, 1, true},
		{411, "gpt-6.3-astra", "继续", 2.625, 1, false},
		{834, "gemini-4-neon", "", 2, 1, false},
		{390, "gemini-4-neon-with-a-very-long-model-name", "", 3, 1.3, false},
		{834, "gemini-4-neon", "继续", 2, 1, false},
	} {
		applyTheme(tc.dark)
		a := &client{page: conversation, dark: tc.dark, draft: tc.draft, run: mobile.RunView{
			ID: "r", Status: "succeeded", Model: tc.model, ReasoningEffort: "high",
		}}
		a.scroll = kit.MessageScroller(nil, 92, a.row)
		a.setMessages()
		root := &mobileRoot{a, el.Root(a)}
		var ops op.Ops
		var router input.Router
		metric := unit.Metric{PxPerDp: tc.scale, PxPerSp: tc.scale * tc.fontScale}
		size := image.Pt(metric.Dp(unit.Dp(tc.width)), metric.Dp(400))
		root.Layout(layout.Context{Ops: &ops, Source: router.Source(), Now: time.Now(),
			Constraints: layout.Exact(size), Metric: metric})
		router.Frame(&ops)
		clip, ok := findSemanticTextboxCenter(&router, "添加图片")
		if !ok {
			t.Fatal("missing paperclip")
		}
		gpu, err := headless.NewWindow(size.X, size.Y)
		if err != nil {
			t.Fatal(err)
		}
		pixels := image.NewRGBA(image.Rectangle{Max: size})
		if err = gpu.Frame(&ops); err == nil {
			err = gpu.Screenshot(pixels)
		}
		gpu.Release()
		if err != nil {
			t.Fatal(err)
		}
		// Scan the foreground within the capsule, excluding its border
		// and the permission and send buttons when the editor is expanded.
		threshold := (int(ui.muted.R) + int(ui.surface.R)) / 2
		center := func(left, right unit.Dp) float64 {
			x, y := int(clip.X), int(clip.Y)
			top, bottom := size.Y, 0
			for j := y - metric.Dp(18); j < y+metric.Dp(18); j++ {
				for i := x + metric.Dp(left); i < x+metric.Dp(right); i++ {
					if (int(pixels.RGBAAt(i, j).R) > threshold) == tc.dark {
						top, bottom = min(top, j), max(bottom, j)
						break
					}
				}
			}
			if bottom <= top {
				t.Fatalf("%+v: missing ink in %v..%v", tc, left, right)
			}
			return float64(top+bottom) / 2
		}
		start := unit.Dp(20)
		if tc.draft != "" {
			// Include the leading g below the baseline, even on a narrow phone.
			start = 62
			if sidebarWidth(float32(tc.width)) > 0 {
				start = 74
			}
		}
		icon, label := center(-14, 14), center(start, 245)
		if math.Abs(icon-label) > 1 {
			t.Errorf("%+v: paperclip center %.1fpx, model center %.1fpx", tc, icon, label)
		}
	}
}

func TestReplyDockFocusedCaretAlignsWithModelHint(t *testing.T) {
	face, shaper := theme.Material.Face, theme.Material.Shaper
	defer func() { theme.Material.Face, theme.Material.Shaper = face, shaper }()
	loadMobileFonts()
	defer applyTheme(ui.dark)

	prev := theme.ReducedMotion
	theme.ReducedMotion = true
	defer func() { theme.ReducedMotion = prev }()

	for _, tc := range []struct {
		name             string
		width            int
		scale, fontScale float32
		running          bool
	}{
		{"phone-1x", 411, 2.625, 1.0, false},
		{"phone-1.3x", 411, 2.625, 1.3, false},
		{"phone-running", 411, 2.625, 1.0, true},
		{"tablet-1x", 834, 2.0, 1.0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			applyTheme(false)
			status := "succeeded"
			if tc.running {
				status = "running"
			}
			a := &client{
				page: conversation,
				run: mobile.RunView{
					ID:              "r",
					Status:          status,
					Model:           "gemini-4-neon",
					ReasoningEffort: "high",
				},
			}
			a.scroll = kit.MessageScroller(nil, 92, a.row)
			a.setMessages()
			root := &mobileRoot{a, el.Root(a)}
			var ops op.Ops
			var router input.Router
			metric := unit.Metric{PxPerDp: tc.scale, PxPerSp: tc.scale * tc.fontScale}
			size := image.Pt(metric.Dp(unit.Dp(tc.width)), metric.Dp(320))
			now := time.Unix(5000, 0)
			frame := func() {
				ops.Reset()
				root.Layout(layout.Context{
					Ops:         &ops,
					Source:      router.Source(),
					Now:         now,
					Constraints: layout.Exact(size),
					Metric:      metric,
				})
				router.Frame(&ops)
			}

			frame()
			fieldPos, ok := findSemanticTextboxCenter(&router, "追加指令")
			if !ok {
				t.Fatal("missing 追加指令")
			}
			router.Queue(
				pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: fieldPos},
				pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: fieldPos},
			)
			frame()
			frame()
			frame()

			var fieldRect image.Rectangle
			var walk func(n input.SemanticNode)
			walk = func(n input.SemanticNode) {
				if n.Desc.Label == "追加指令" {
					fieldRect = n.Desc.Bounds
				}
				for _, c := range n.Children {
					walk(c)
				}
			}
			for _, n := range router.AppendSemantics(nil) {
				walk(n)
			}
			if fieldRect.Empty() {
				t.Fatal("missing field bounds")
			}

			gpu, err := headless.NewWindow(size.X, size.Y)
			if err != nil {
				t.Fatal(err)
			}
			pixels := image.NewRGBA(image.Rectangle{Max: size})
			if err = gpu.Frame(&ops); err == nil {
				err = gpu.Screenshot(pixels)
			}
			gpu.Release()
			if err != nil {
				t.Fatal(err)
			}

			caretBox := image.Rectangle{Min: image.Pt(size.X, size.Y)}
			hintBox := image.Rectangle{Min: image.Pt(size.X, size.Y)}
			for y := fieldRect.Min.Y + 2; y < fieldRect.Max.Y-2; y++ {
				for x := fieldRect.Min.X; x < fieldRect.Max.X; x++ {
					c := pixels.RGBAAt(x, y)
					if c.R < 55 && c.G < 55 && c.B < 55 {
						caretBox.Min.X = min(caretBox.Min.X, x)
						caretBox.Min.Y = min(caretBox.Min.Y, y)
						caretBox.Max.X = max(caretBox.Max.X, x+1)
						caretBox.Max.Y = max(caretBox.Max.Y, y+1)
					} else if c.R < 200 && c.G < 200 && c.B < 200 && x > fieldRect.Min.X+metric.Dp(14) {
						hintBox.Min.X = min(hintBox.Min.X, x)
						hintBox.Min.Y = min(hintBox.Min.Y, y)
						hintBox.Max.X = max(hintBox.Max.X, x+1)
						hintBox.Max.Y = max(hintBox.Max.Y, y+1)
					}
				}
			}
			if caretBox.Empty() || hintBox.Empty() {
				t.Fatalf("missing caret %v or hint %v", caretBox, hintBox)
			}
			if gap := hintBox.Min.X - caretBox.Max.X; gap < metric.Dp(2) {
				t.Fatalf("caret %v too close to hint %v: gap=%dpx want >= %dpx", caretBox, hintBox, gap, metric.Dp(2))
			}
			caretCenter := float64(caretBox.Min.Y+caretBox.Max.Y) / 2
			hintCenter := float64(hintBox.Min.Y+hintBox.Max.Y) / 2
			if math.Abs(caretCenter-hintCenter) > float64(metric.Dp(1.5)) {
				t.Fatalf("caret centerY=%.1f differs from hint centerY=%.1f (caret=%v hint=%v)", caretCenter, hintCenter, caretBox, hintBox)
			}
		})
	}
}

func checkReplyDockMotion(t *testing.T, width, height int) {
	prev := theme.ReducedMotion
	defer func() { theme.ReducedMotion = prev }()
	theme.ReducedMotion = false
	a := &client{page: conversation, run: mobile.RunView{ID: "r", Status: "succeeded", Runtime: "codex"}}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	router, frame := mobileTestFramesAt(a, width, height)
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
	outside := f32.Pt(idle.X, 280)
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
	if width >= 680 {
		for _, n := range router.AppendSemantics(nil) {
			switch n.Desc.Label {
			case "会话权限", "发送", "添加图片":
				if b := n.Desc.Bounds; b.Dx() < 44 || b.Dy() < 44 {
					t.Errorf("%s tap target too small: %v", n.Desc.Label, b)
				}
			}
		}
	}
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
	if _, ok := findSemanticTextboxCenter(router, a.replyHint()); !ok {
		t.Fatal("missing model hint before typing")
	}
	router.Queue(key.EditEvent{Text: "继续"}, key.SelectionEvent{Start: 2, End: 2})
	frame()
	if _, ok := findSemanticTextboxCenter(router, a.replyHint()); ok {
		t.Fatal("model hint overlaps the first edit")
	}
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
			if width >= 680 && (b.Dx() < 44 || b.Dy() < 44) {
				t.Errorf("remove image target too small: %v", b)
			}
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
	a.draft = "下一条"
	settle()
	if center("排队") != send {
		t.Fatal("running draft must switch stop to queue")
	}
	a.draft = ""
	settle()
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
