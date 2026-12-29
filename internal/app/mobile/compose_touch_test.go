package mobile

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
)

func TestComposeHoldAcrossKeyboardResize(t *testing.T) {
	for _, draft := range []string{"", "test 任务"} {
		t.Run("draft="+draft, func(t *testing.T) {
			a := &client{
				page: compose, device: worker.Info{ID: "pc", Name: "Computer"},
				project: "p", harness: "codex", draft: draft,
				host: mobile.HostSnapshot{Projects: []worker.WorkspaceMapping{{ID: "p", Name: "OneCatch"}}},
			}
			root := el.Root(a)
			var router input.Router
			var ops op.Ops
			now := time.Unix(1000, 0)
			frame := func(height int) {
				ops.Reset()
				gtx := layout.Context{Ops: &ops, Source: router.Source(), Now: now,
					Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(412, height))}
				root.Layout(gtx)
				router.Frame(&ops)
				if router.TextInputState() == input.TextInputClose {
					t.Fatal("keyboard closed during hold")
				}
			}
			frame(830)
			pos, ok := findSemanticTextboxCenter(&router, "任务内容")
			if !ok {
				t.Fatal("missing task editor")
			}
			router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: pos})
			for _, height := range []int{830, 740, 610, 550, 510, 510} {
				now = now.Add(40 * time.Millisecond)
				frame(height)
				if p, ok := findSemanticTextboxCenter(&router, "任务内容"); !ok || p != pos {
					t.Fatalf("editor moved under finger at height %d: %v -> %v", height, pos, p)
				}
			}
			now = now.Add(500 * time.Millisecond)
			frame(510)
			router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: pos})
			frame(510)
			frame(510)
			if _, ok := findSemanticTextboxCenter(&router, "粘贴"); !ok {
				t.Fatal("missing paste")
			}
			if draft != "" {
				all, ok := findSemanticTextboxCenter(&router, "全选")
				if !ok {
					t.Fatal("missing select all")
				}
				for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
					router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 2, Position: all})
					frame(510)
				}
				frame(510)
				for _, label := range []string{"复制", "剪切"} {
					if _, ok := findSemanticTextboxCenter(&router, label); !ok {
						t.Fatalf("missing %s", label)
					}
				}
			}
		})
	}
}
