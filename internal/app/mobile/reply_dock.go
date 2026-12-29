package mobile

import (
	"image"
	"strings"
	"time"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/text"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/gio/widget/material"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/motion"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"golang.org/x/image/math/fixed"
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

func (a *client) hasDraft() bool {
	return strings.TrimSpace(a.draft) != "" || len(a.pendingImages) > 0
}

// Keep at least 8dp on each side so the empty-field caret isn't clipped.
func (a *client) draftEditor(id, label, hint string, lines int, size float32) *el.InputEl {
	return a.attachPasteReader(el.TextArea().
		ID(id).Name(label).Bind(&a.draft).
		Placeholder(hint).ReadOnly(a.busy).AutoGrow(1, lines).
		TextSize(bodySize).TextColor(ui.ink).
		MinH(el.Dp(size)).Px(8).Py((size-22)/2).
		Bg(transparent()).Border(0, transparent()).
		FocusStyle(func(s *el.Style) { s.Bg(transparent()).BorderColor(transparent()) }).
		WFull().NoShrink(), a.busy)
}

// Keep the same editor mounted while the capsule expands above the paperclip.
func (a *client) replyDock(cx *el.Context, wide bool, padX float32) el.Element {
	replyID := "reply-" + a.run.ID
	g := &a.replyGrowth
	if g.id != replyID {
		*g = replyGrowth{id: replyID, wide: wide}
	} else if g.wide != wide {
		// Match the new toolbar height on the first frame after resizing.
		g.wide, g.target = wide, 0
	}
	maxGrowLines, size := 3, float32(36)
	icon, glyphSize := assets.Lucide, float32(18)
	if wide {
		maxGrowLines, size = 5, 44
		icon, glyphSize = tabletIcon, 21
	}
	// Pass a space hint so Keel reserves its native 2dp leading caret gap before
	// replyModelLabel instead of drawing the caret on top of the first glyph.
	input := a.draftEditor(replyID, "追加指令", " ", maxGrowLines, size)
	// Use the editor's mixed-script line metrics. A fixed 22dp line can
	// grow the empty editor past the button on Android and at tablet scale.
	_, line := cx.MeasureText("国Ag", bodySize, font.Normal)
	input.Py(max(0, (size-line)/2))
	if a.draft == "" && line <= size {
		input.H(el.Dp(size))
	}
	running := a.run.Status == "running"
	expanded := cx.Focused(replyID) || a.draft != "" || len(a.pendingImages) > 0
	open := replyProgress(cx, &g.open, expanded, replyTransition)
	images := replyProgress(cx, &g.images, len(a.pendingImages) > 0, replyTransition)
	typing := replyProgress(cx, &g.typing, a.draft != "", replyFade)

	// Move the text above the paperclip before reclaiming its horizontal space.
	tools := motion.MapRange(open, .6, 1, 0, 1, true)
	left, right := 14+(size-4)*(1-tools), float32(14)
	if running {
		right = left
	}
	input.Pl(left).Pr(right)
	bottom := 5 + (size+4)*open
	capsule := el.Div().Rounded(size/2+6*(1-open)).
		Bg(ui.surface).Border(1, ui.border).Shadow(theme.ElevationSm).
		Child(el.Div().Row().WFull().Pt(5 + 2*open).Pb(bottom).Child(g.wrap(cx, input)))

	strip := el.Div().Reveal(images)
	if thumbs := a.renderPendingImagesStrip(cx); thumbs != nil {
		strip.Pb(8).Child(thumbs)
	} else if images > 0 {
		// Release the thumbnail immediately and animate out its space.
		strip.H(el.Dp(58 + 8))
	}

	tool := func() *el.DivEl {
		return el.Div().Absolute().Bottom(5).Size(el.Dp(size)).Rounded(size / 2).Center().
			Active(func(s *el.Style) { s.Bg(ui.subtle) })
	}
	attachFg, attachBg := ui.muted, transparent()
	if len(a.pendingImages) > 0 {
		attachFg, attachBg = ui.accentInk, ui.accentSoft
	}
	attach := tool().Left(5).Name("添加图片").Bg(attachBg).
		Child(icon(cx, "paperclip", glyphSize, attachFg))
	a.attachReliableTap(cx, "attach-"+a.run.ID, attach, a.busy, a.pickImages)
	capsule.Child(attach)

	if running || tools > 0 {
		action := tool().Right(5)
		if !running {
			action.Opacity(tools)
		}
		a.replyAction(cx, action, replyID, wide)
		capsule.Child(action)
	} else {
		// A turn can finish while collapsed. Don't fade in a stale stop icon.
		g.stop.Set(0)
		g.ready.Set(0)
	}

	if tools > 0 {
		symbol, fg, bg := sandboxVisual(a.run.Sandbox)
		access := tool().Left(size + 9).Name("会话权限").Bg(bg).Opacity(tools).
			Child(icon(cx, symbol, glyphSize-1, fg))
		// Keep the empty editor open through the press, then dismiss the
		// keyboard when the permission sheet takes over.
		if cx.Focused(replyID) {
			access.FocusOnPress(replyID)
		}
		a.attachReliableTap(cx, "access-"+a.run.ID, access, a.busy, func() {
			cx.Focus("")
			a.openRunAccess(a.run)
		})
		capsule.Child(access)
	}
	// A multiline placeholder starts at the editor's first baseline and can
	// clip descenders at larger font sizes. Center the hint in the paperclip
	// row, following the editor as it opens, without intercepting taps.
	hintH := max(size, line)
	capsule.Child(el.Div().Absolute().Left(left).Right(right).Bottom(bottom).H(el.Dp(hintH)).
		Decorate(func(_ core.C, draw func()) {
			// Bind processes edits during paint, after the view was built.
			if a.draft == "" {
				draw()
			}
		}).Child(replyModelLabel(a.replyHint(), bodySize)))
	// Keep the model visible while the editor contains text.
	if fade := min(typing, tools); fade > 0 {
		capsule.Child(el.Div().Absolute().Left(2*size+20).Right(size+18).Bottom(5).H(el.Dp(size)).
			Opacity(fade).Translate(0, 4*(1-fade)).Child(replyModelLabel(a.replyHint(), captionSize)))
	}
	return el.Div().NoShrink().Bg(ui.canvas).Px(padX).Pt(6).Pb(12).Child(strip, capsule)
}

// Center the visible glyphs, including descenders in names like "gemini".
// Measure the same truncated line the label draws at the device's text scale.
func replyModelLabel(hint string, size unit.Sp) el.Element {
	return el.Widget(core.Func(func(gtx core.C) core.D {
		label := material.Label(theme.Material, size, hint)
		label.MaxLines, label.Color = 1, ui.muted
		cs := gtx.Constraints
		label.Shaper.LayoutString(text.Parameters{
			Font: label.Font, PxPerEm: fixed.I(gtx.Sp(size)), Locale: gtx.Locale,
			MinWidth: cs.Min.X, MaxWidth: cs.Max.X, MaxLines: label.MaxLines,
		}, hint)
		top, bottom := cs.Max.Y, 0
		for g, ok := label.Shaper.NextGlyph(); ok; g, ok = label.Shaper.NextGlyph() {
			if g.Bounds.Min.Y != g.Bounds.Max.Y {
				top = min(top, int(g.Y)+g.Bounds.Min.Y.Floor())
				bottom = max(bottom, int(g.Y)+g.Bounds.Max.Y.Ceil())
			}
		}
		defer op.Offset(image.Pt(0, (cs.Max.Y-top-bottom)/2)).Push(gtx.Ops).Pop()
		return label.Layout(gtx)
	})).WFull().HFull()
}

func (a *client) replyAction(cx *el.Context, btn *el.DivEl, id string, wide bool) {
	icon, glyphSize := assets.Lucide, float32(18)
	if wide {
		icon, glyphSize = tabletIcon, 21
	}
	label := "发送"
	if a.run.Status == "running" {
		label = "排队"
	}
	hasDraft := a.hasDraft()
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
		btn.Child(arrow().Opacity((1 - ready) * (1 - halt)).Child(icon(cx, "arrow-up", glyphSize, ui.faint)))
	}
	if ready > 0 {
		btn.Child(arrow().Opacity(ready).Child(icon(cx, "arrow-up", glyphSize, ui.onAccent)))
	}
	if halt > 0 {
		btn.Child(el.Div().W(el.Dp(12)).H(el.Dp(12)).Rounded(3).Bg(ui.danger).Opacity(halt))
	}
}
