package keeldesktop

import (
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestUsageHeatmapTrack(t *testing.T) {
	for _, scale := range []int{1, 2} {
		a := conversationFixture(t)
		now := time.Now()
		a.library.Usage = []agentrun.AccountUsage{{Runtime: "codex", DailyUsage: []agentrun.AccountDailyUsage{{StartDate: now.Format("2006-01-02"), Tokens: 123}}}}
		var offset, view, total float32
		root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
			offset, view, total = cx.ScrollStateX("usage-activity/")
			return el.Div().WFull().HFull().Child(a.usagePage(cx))
		}))
		router, frame, _ := alignmentRouter(root, 760, 780, scale)
		settle := func() { frame(); frame(); frame() }
		settle()
		nodes := router.AppendSemantics(nil)
		track, ok := alignmentNode(nodes, "横向滚动热力图", true)
		if !ok || track.Bounds.Dy() < 24*scale || offset <= 0 || offset < total-view-1 {
			t.Fatalf("track=%v offset=%v view=%v total=%v", track.Bounds, offset, view, total)
		}
		lastSaturday := now.AddDate(0, 0, -int(now.Weekday())-1)
		cell, ok := alignmentNode(nodes, lastSaturday.Format("2006-01-02")+" · 0 Token", false)
		if !ok || track.Bounds.Min.Y-cell.Bounds.Max.Y < 6*scale {
			t.Fatalf("cell=%v track=%v", cell.Bounds, track.Bounds)
		}
		router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse,
			Position: f32.Pt(float32(track.Bounds.Min.X+50*scale), float32(track.Bounds.Min.Y+2*scale)),
			Scroll:   f32.Pt(0, -40*float32(scale))})
		settle()
		if offset != total-view-40 {
			t.Fatalf("wheel offset=%v want %v", offset, total-view-40)
		}
		send := func(kind pointer.Kind, x int) {
			b := pointer.ButtonPrimary
			if kind == pointer.Release {
				b = 0
			}
			router.Queue(pointer.Event{Kind: kind, Source: pointer.Mouse, Buttons: b, Position: f32.Pt(float32(x), float32(track.Bounds.Min.Y+12*scale))})
			settle()
		}
		send(pointer.Press, track.Bounds.Min.X+2*scale)
		send(pointer.Release, track.Bounds.Min.X+2*scale)
		if offset != 0 {
			t.Fatalf("track click offset=%v", offset)
		}
		send(pointer.Press, track.Bounds.Min.X+30*scale)
		send(pointer.Move, track.Bounds.Max.X-2*scale)
		send(pointer.Release, track.Bounds.Max.X-2*scale)
		if offset < total-view-1 {
			t.Fatalf("drag offset=%v want %v", offset, total-view)
		}
	}
}
