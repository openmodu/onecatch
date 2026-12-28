package mobile

import (
	"image"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/openmodu/onecatch/internal/service/mobile"
)

func TestSentPreview(t *testing.T) {
	six := "一\n二\n三\n四\n五\n六"
	limit := strings.Repeat("好", 159) + "e\u0301"
	for _, body := range []string{six, limit} {
		if got, long := sentPreview(body); long || got != body {
			t.Fatalf("unexpected preview %q", got)
		}
		if got, long := sentPreview(body + "\n下一行"); !long || got != body+"…" {
			t.Fatalf("wrong preview %q", got)
		}
	}
	if got, long := sentPreview(limit + "🙂"); !long || got != limit+"…" {
		t.Fatalf("split character: %q", got)
	}
}

func TestSentPreviewTap(t *testing.T) {
	body := "一\n二\n三\n四\n五\n六\n七\n八"
	a := &client{page: conversation, run: mobile.RunView{ID: "r", Prompt: body, Runtime: "codex"}}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	root := el.Root(a)
	var router input.Router
	var ops op.Ops
	now := time.Unix(1000, 0)
	frame := func() {
		ops.Reset()
		now = now.Add(16 * time.Millisecond)
		root.Layout(layout.Context{Ops: &ops, Source: router.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(390, 812))})
		router.Frame(&ops)
	}
	tap := func(label string) {
		t.Helper()
		frame()
		pt, ok := findSemanticTextboxCenter(&router, label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
			router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 1, Position: pt})
			frame()
		}
		frame()
	}
	frame()
	tap("展开全文")
	a.setMessages()
	tap("收起")
	if a.expanded["prompt"] || a.messages[0].body != body {
		t.Fatal("folding changed the message or failed to collapse")
	}
}
