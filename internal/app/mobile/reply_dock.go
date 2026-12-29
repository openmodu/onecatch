package mobile

import (
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/motion"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
)

var (
	replyTransition = el.Tween(240*time.Millisecond, el.CubicBezier(.24, .4, .26, 1))
	replyFade       = el.Tween(120*time.Millisecond, el.EaseOut)
)

func replyProgress(cx *el.Context, value *el.AnimatedFloat, on bool, transition el.Animation) float32 {
	var target float32
	if on {
		target = 1
	}
	return value.Sample(cx, target, transition)
}

// Keep the same editor mounted while the capsule expands above the paperclip.
func (a *client) phoneReplyDock(cx *el.Context, id string, input *el.InputEl, hasDraft bool, sendLabel string) el.Element {
	g := &a.replyGrowth
	running := a.run.Status == "running"
	expanded := cx.Focused(id) || a.draft != "" || len(a.pendingImages) > 0
	open := replyProgress(cx, &g.open, expanded, replyTransition)
	images := replyProgress(cx, &g.images, len(a.pendingImages) > 0, replyTransition)
	typing := replyProgress(cx, &g.typing, a.draft != "", replyFade)

	// Move the text above the paperclip before reclaiming its horizontal space.
	tools := motion.MapRange(open, .6, 1, 0, 1, true)
	input.Pl(46 - 32*tools).Pr(14)
	if running {
		input.Pr(46 - 32*tools)
	}
	capsule := el.Div().Rounded(24-6*open).
		Bg(ui.surface).Border(1, ui.border).Shadow(theme.ElevationSm).
		Child(el.Div().Row().WFull().Pt(5 + 2*open).Pb(5 + 40*open).Child(g.wrap(cx, input)))

	strip := el.Div().Reveal(images)
	if thumbs := a.renderPendingImagesStrip(cx); thumbs != nil {
		strip.Pb(8).Child(thumbs)
	} else if images > 0 {
		// Release the thumbnail immediately and animate out its space.
		strip.H(el.Dp(58 + 8))
	}

	tool := func() *el.DivEl {
		return el.Div().Absolute().Bottom(5).W(el.Dp(36)).H(el.Dp(36)).Rounded(18).Center().
			Active(func(s *el.Style) { s.Bg(ui.subtle) })
	}
	attachFg, attachBg := ui.muted, transparent()
	if len(a.pendingImages) > 0 {
		attachFg, attachBg = ui.accentInk, ui.accentSoft
	}
	attach := tool().Left(5).Name("添加图片").Bg(attachBg).
		Child(assets.Lucide(cx, "paperclip", 18, attachFg))
	a.attachReliableTap(cx, "attach-"+a.run.ID, attach, a.busy, a.pickImages)
	capsule.Child(attach)

	if running || tools > 0 {
		action := tool().Right(5)
		if !running {
			action.Opacity(tools)
		}
		a.replyAction(cx, action, id, sendLabel, hasDraft)
		capsule.Child(action)
	} else {
		// A turn can finish while collapsed. Don't fade in a stale stop icon.
		g.stop.Set(0)
		g.ready.Set(0)
	}

	if tools > 0 {
		icon, fg, bg := sandboxVisual(a.run.Sandbox)
		access := tool().Left(45).Name("会话权限").Bg(bg).Opacity(tools).
			Child(assets.Lucide(cx, icon, 17, fg))
		// Keep the empty editor open through the press, then dismiss the
		// keyboard when the permission sheet takes over.
		if cx.Focused(id) {
			access.FocusOnPress(id)
		}
		a.attachReliableTap(cx, "access-"+a.run.ID, access, a.busy, func() {
			cx.Focus("")
			a.openRunAccess(a.run)
		})
		capsule.Child(access)
	}
	// Keep the model visible while the editor contains text.
	if fade := min(typing, tools); fade > 0 {
		capsule.Child(el.Div().Absolute().Left(92).Right(54).Bottom(5).H(el.Dp(36)).
			Justify(el.Center).Opacity(fade).Translate(0, 4*(1-fade)).Child(
			el.Text(a.replyHint()).TextSize(captionSize).TextColor(ui.muted).MaxLines(1)))
	}
	return el.Div().NoShrink().Bg(ui.canvas).Px(12).Pt(6).Pb(12).Child(strip, capsule)
}

func (a *client) replyAction(cx *el.Context, btn *el.DivEl, id, label string, hasDraft bool) {
	stop := a.run.Status == "running" && !hasDraft
	enabled := hasDraft && !a.busy
	halt := replyProgress(cx, &a.replyGrowth.stop, stop, replyFade)
	ready := replyProgress(cx, &a.replyGrowth.ready, enabled, replyFade)
	if stop {
		btn.Bg(ui.dangerSoft).Active(func(s *el.Style) { s.Bg(ui.dangerBorder) })
		a.attachReliableTap(cx, "stop-"+a.run.ID, btn.Name("中断"), a.busy, func() { a.confirmStop = true })
	} else {
		if enabled {
			btn.Bg(ui.accent).Active(func(s *el.Style) { s.Bg(ui.accentHover) })
		} else {
			btn.Bg(ui.subtle)
		}
		a.attachTap(cx, "send-"+a.run.ID, btn.Name(label), !enabled, a.send, id)
	}
	// Fade fixed-color glyphs instead of caching a new SVG at every tint.
	arrow := func() *el.DivEl {
		return el.Div().Absolute().Top(0).Left(0).WFull().HFull().Center()
	}
	if ready < 1 && halt < 1 {
		btn.Child(arrow().Opacity((1 - ready) * (1 - halt)).Child(assets.Lucide(cx, "arrow-up", 18, ui.faint)))
	}
	if ready > 0 {
		btn.Child(arrow().Opacity(ready).Child(assets.Lucide(cx, "arrow-up", 18, ui.onAccent)))
	}
	if halt > 0 {
		btn.Child(el.Div().W(el.Dp(12)).H(el.Dp(12)).Rounded(3).Bg(ui.danger).Opacity(halt))
	}
}
