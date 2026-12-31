package keeldesktop

import (
	"testing"

	"github.com/dyike/keel/ui/el"
)

func TestTeamDshRecoveryBanner(t *testing.T) {
	applyPalette(true)
	a := teamTestApp(t)
	a.ui.Preferences.Mode, a.team.view = "team", "channel"
	c := newConversation(a.ctx, a.backend)
	c.taskID, c.runID = "ts_dsh", "ts_dsh"
	a.team.detail = c
	defer a.closeTeamTask()
	log := &a.team.log
	log.title, log.harness, log.attempt = "项目巡检", "dsh", 8
	log.status, log.summary, log.canRetryDsh = "failed", "dsh_session_busy: prior", true
	for _, width := range []int{480, 1100} {
		a.ui.Preferences.Collapsed = width == 480
		router, frame, _ := alignmentRouter(el.Root(a), width, 850, 1)
		for range 4 {
			frame()
		}
		nodes := router.AppendSemantics(nil)
		btn, ok := alignmentButton(nodes, "重试原消息")
		box, hasBox := findReviewNode(nodes, "消息输入框")
		if !ok || !hasBox || btn.Bounds.Empty() || btn.Bounds.Max.X > width || btn.Bounds.Max.Y > box.Desc.Bounds.Min.Y {
			t.Fatalf("width %d: retry %v, composer %v", width, btn.Bounds, box.Desc.Bounds)
		}
		if _, raw := findReviewNode(nodes, log.summary); raw {
			t.Fatal("showed raw session ID instead of recovery instructions")
		}
		log.status, log.canRetryDsh, log.dshWaiting = "queued", false, true
		log.summary = "DSH 会话被占用，消息未发送。稍后自动重试。"
		frame()
		nodes = router.AppendSemantics(nil)
		if _, ok := findReviewNode(nodes, log.summary); !ok {
			t.Fatal("missing automatic retry notice")
		}
		if _, ok := alignmentButton(nodes, "重试原消息"); ok {
			t.Fatal("manual retry while queued")
		}
		log.status, log.summary, log.canRetryDsh, log.dshWaiting = "failed", "dsh_session_busy: prior", true, false
	}
}
