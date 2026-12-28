package mobile

import (
	"image"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
)

const inputHoldDelay = 300 * time.Millisecond

type inputTouchConfig struct {
	id         string
	multiline  bool
	readOnly   bool
	password   bool
	padLeftDp  float32
	padRightDp float32
	padTopDp   float32
	fontSizeSp float32
}

type inputTouchCtrl struct {
	tag          struct{}
	lastOrigin   image.Point
	lastSize     image.Point
	pressing     bool
	held         bool
	scrubbed     bool
	relativeMode bool
	ptrID        pointer.ID
	pressLocal   f32.Point
	lastLocal    f32.Point
	pressRoot    f32.Point
	pressTime    time.Time
	anchorCaret  int
	currentCaret int
	lastText     string
	wasFocused   bool
}

type inputMenuState struct {
	open         bool
	inputID      string
	anchorRoot   f32.Point
	boxTopY      float32
	readOnly     bool
	password     bool
	openedAt     time.Time
	baseText     string
	pressingPill bool
	pillTag      struct{}
}

type inputScrubState struct {
	active     bool
	inputID    string
	text       string
	caret      int
	fingerRoot f32.Point
	boxTopY    float32
}

func (a *client) closeInputMenu() {
	a.inputMenu = inputMenuState{}
}

func (a *client) closeInputOverlays() {
	a.inputMenu = inputMenuState{}
	a.inputScrub = inputScrubState{}
}

// attachInputTouch gives every mobile Input/TextArea native Android touch UX:
//  1. Prevents Keel's RootWidget.blur from closing the soft keyboard on touch
//     press/long-press inside an editor.
//  2. Long-press (or horizontal slide on focused text) glides the caret smoothly
//     character-by-character under a floating magnifier preview without closing IME.
//  3. Stationary long-press opens a native floating Copy/Cut/Paste/Select All
//     pill right above the input while keeping focus and keyboard open.
func (a *client) attachInputTouch(cx *el.Context, inp *el.InputEl, cfg inputTouchConfig) *el.InputEl {
	if inp == nil || cfg.id == "" {
		return inp
	}
	if a.inputCtrls == nil {
		a.inputCtrls = make(map[string]*inputTouchCtrl)
	}
	ctrl := a.inputCtrls[cfg.id]
	if ctrl == nil {
		ctrl = &inputTouchCtrl{}
		a.inputCtrls[cfg.id] = ctrl
	}

	if reader := platformClipboardReader(a.win); reader != nil && !cfg.readOnly {
		inp.PasteReader(reader)
	}

	inp.Decorate(func(gtx core.C, draw func()) {
		origin := image.Point{}
		if cx != nil {
			origin, _ = cx.PaintGeometry()
		}
		inputOrigin := ctrl.lastOrigin
		if gtx.Enabled() {
			ctrl.lastOrigin = origin
		}
		bounds := image.Rectangle{Max: gtx.Constraints.Max}
		if bounds.Empty() {
			draw()
			return
		}
		if gtx.Enabled() {
			ctrl.lastSize = bounds.Max
		}

		// Register our touch observer wrapping the input so taps/scrolls still
		// reach widget.Editor while long-press & cursor scrubbing can grab cleanly.
		area := clip.Rect(bounds).Push(gtx.Ops)
		event.Op(gtx.Ops, &ctrl.tag)
		draw()
		area.Pop()

		if !gtx.Enabled() {
			return
		}

		ed, hasEd := cx.InputSelection(cfg.id)
		focused := cx.Focused(cfg.id)

		// Auto-dismiss the floating action menu once the user actually types on
		// the keyboard. Focus-loss dismissal is handled inside renderInputMenuOverlay
		// AFTER the floating pill has processed its own pointer.Press, so tapping
		// Paste/Copy/Cut/SelectAll never self-dismisses before OnClick fires.
		if a.inputMenu.open && a.inputMenu.inputID == cfg.id {
			if hasEd && ed.Text != a.inputMenu.baseText && !a.inputMenu.openedAt.IsZero() && gtx.Now.Sub(a.inputMenu.openedAt) > 150*time.Millisecond {
				a.closeInputMenu()
			}
		}

		keepIME := func() {
			if !cfg.readOnly {
				cx.Focus(cfg.id)
				gtx.Execute(key.SoftKeyboardCmd{Show: true})
			}
		}

		resolveCaret := func(localPt f32.Point, text string) int {
			runes := []rune(text)
			if len(runes) == 0 {
				return 0
			}
			if ctrl.relativeMode {
				stepPx := float32(gtx.Sp(unit.Sp(cfg.fontSizeSp))) * 0.62
				if stepPx < 8 {
					stepPx = 8
				}
				delta := int(math.Round(float64(localPt.X-ctrl.pressLocal.X) / float64(stepPx)))
				pos := ctrl.anchorCaret + delta
				return max(0, min(len(runes), pos))
			}
			return inputCoordToRune(gtx, text, bounds.Max, cfg, localPt)
		}

		enterHold := func(localPt, rootPt f32.Point, startScrub bool) {
			ctrl.held = true
			ctrl.scrubbed = startScrub
			keepIME()
			gtx.Execute(pointer.GrabCmd{Tag: &ctrl.tag, ID: ctrl.ptrID})

			text := ""
			start, end := 0, 0
			if hasEd {
				text, start, end = ed.Text, ed.Start, ed.End
			}
			ctrl.lastText = text
			ctrl.relativeMode = !cfg.multiline && textExceedsInputWidth(gtx, text, bounds.Max.X, cfg)
			if startScrub || start == end {
				if ctrl.relativeMode {
					ctrl.anchorCaret = start
					ctrl.currentCaret = resolveCaret(localPt, text)
				} else {
					pos := inputCoordToRune(gtx, text, bounds.Max, cfg, localPt)
					ctrl.anchorCaret = pos
					ctrl.currentCaret = pos
				}
				cx.SelectInput(cfg.id, ctrl.currentCaret, ctrl.currentCaret)
			} else {
				ctrl.anchorCaret = start
				ctrl.currentCaret = end
			}
			a.inputScrub = inputScrubState{
				active:     true,
				inputID:    cfg.id,
				text:       text,
				caret:      ctrl.currentCaret,
				fingerRoot: rootPt,
				boxTopY:    float32(inputOrigin.Y),
			}
		}

		slop := float32(gtx.Dp(10))
		slop2 := slop * slop
		horizStart := float32(gtx.Dp(12))

		for {
			ev, ok := gtx.Event(pointer.Filter{
				Target: &ctrl.tag,
				Kinds:  pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel,
			})
			if !ok {
				break
			}
			pe, ok := ev.(pointer.Event)
			if !ok {
				continue
			}
			rootPt := f32.Pt(pe.Position.X+float32(inputOrigin.X), pe.Position.Y+float32(inputOrigin.Y))

			switch pe.Kind {
			case pointer.Press:
				if pe.Source != pointer.Touch {
					if a.inputMenu.open && a.inputMenu.inputID == cfg.id {
						a.closeInputMenu()
					}
					continue
				}
				// Re-affirm focus and IME immediately on touch press so Keel's
				// RootWidget.blur never closes the soft keyboard while holding.
				keepIME()
				if a.inputMenu.open && a.inputMenu.inputID == cfg.id {
					a.closeInputMenu()
				}
				ctrl.pressing = true
				ctrl.held = false
				ctrl.scrubbed = false
				ctrl.relativeMode = false
				ctrl.ptrID = pe.PointerID
				ctrl.pressLocal = pe.Position
				ctrl.lastLocal = pe.Position
				ctrl.pressRoot = rootPt
				ctrl.pressTime = gtx.Now
				ctrl.wasFocused = focused
				if hasEd {
					ctrl.anchorCaret = ed.Start
					ctrl.currentCaret = ed.Start
					ctrl.lastText = ed.Text
				}
				gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(inputHoldDelay)})

			case pointer.Drag:
				if !ctrl.pressing || pe.PointerID != ctrl.ptrID {
					continue
				}
				ctrl.lastLocal = pe.Position
				dx := pe.Position.X - ctrl.pressLocal.X
				dy := pe.Position.Y - ctrl.pressLocal.Y

				if !ctrl.held {
					// If already focused with text and user deliberately slides
					// horizontally, enter cursor scrubbing immediately.
					if ctrl.wasFocused && hasEd && len(ed.Text) > 0 &&
						float32(math.Abs(float64(dx))) >= horizStart &&
						math.Abs(float64(dx)) > math.Abs(float64(dy))*1.8 {
						enterHold(pe.Position, rootPt, true)
						continue
					}
					if dx*dx+dy*dy > slop2 {
						// Vertical scroll inside multiline textarea; cancel hold.
						ctrl.pressing = false
					}
					continue
				}

				// Active cursor scrubbing: move caret smoothly and update magnifier.
				keepIME()
				text := ctrl.lastText
				if hasEd {
					text = ed.Text
					ctrl.lastText = text
				}
				newPos := resolveCaret(pe.Position, text)
				if newPos != ctrl.currentCaret {
					ctrl.currentCaret = newPos
					ctrl.scrubbed = true
					cx.SelectInput(cfg.id, newPos, newPos)
				} else if dx*dx+dy*dy > slop2 {
					ctrl.scrubbed = true
				}
				a.inputScrub = inputScrubState{
					active:     true,
					inputID:    cfg.id,
					text:       text,
					caret:      ctrl.currentCaret,
					fingerRoot: rootPt,
					boxTopY:    float32(inputOrigin.Y),
				}

			case pointer.Release:
				if !ctrl.pressing || pe.PointerID != ctrl.ptrID {
					continue
				}
				wasHeld := ctrl.held
				wasScrubbed := ctrl.scrubbed
				finalCaret := ctrl.currentCaret
				ctrl.pressing = false
				ctrl.held = false
				ctrl.scrubbed = false
				if a.inputScrub.active && a.inputScrub.inputID == cfg.id {
					a.inputScrub = inputScrubState{}
				}
				if wasHeld {
					keepIME()
					if wasScrubbed {
						cx.SelectInput(cfg.id, finalCaret, finalCaret)
					} else {
						curText := ctrl.lastText
						if hasEd {
							curText = ed.Text
						}
						a.inputMenu = inputMenuState{
							open:       true,
							inputID:    cfg.id,
							anchorRoot: rootPt,
							boxTopY:    float32(inputOrigin.Y),
							readOnly:   cfg.readOnly,
							password:   cfg.password,
							openedAt:   gtx.Now,
							baseText:   curText,
						}
					}
				}

			case pointer.Cancel:
				if ctrl.pressing && (pe.PointerID == ctrl.ptrID || pe.PointerID == 0) {
					ctrl.pressing = false
					ctrl.held = false
					ctrl.scrubbed = false
					if a.inputScrub.active && a.inputScrub.inputID == cfg.id {
						a.inputScrub = inputScrubState{}
					}
				}
			}
		}

		// Fire long-press once the finger has remained stationary for inputHoldDelay.
		if ctrl.pressing && !ctrl.held {
			due := ctrl.pressTime.Add(inputHoldDelay)
			if !gtx.Now.Before(due) {
				enterHold(ctrl.lastLocal, ctrl.pressRoot, false)
			} else {
				gtx.Execute(op.InvalidateCmd{At: due})
			}
		}
	})
	return inp
}

func textExceedsInputWidth(gtx core.C, str string, boxW int, cfg inputTouchConfig) bool {
	if str == "" || boxW <= 0 {
		return false
	}
	innerW := boxW - gtx.Dp(unit.Dp(cfg.padLeftDp)) - gtx.Dp(unit.Dp(cfg.padRightDp))
	if innerW <= 0 {
		return false
	}
	sh := layoutTouchTextStyled(gtx, str, activeFace(), font.Normal, cfg.fontSizeSp, 1.35, 1<<20)
	if len(sh.clusters) == 0 {
		return false
	}
	return sh.clusters[len(sh.clusters)-1].x1 > float32(innerW)
}

// inputCoordToRune maps a touch position in input-local coordinates to the
// nearest rune boundary using the exact shaped cluster geometry.
func inputCoordToRune(gtx core.C, str string, boxSize image.Point, cfg inputTouchConfig, localPt f32.Point) int {
	totalRunes := utf8.RuneCountInString(str)
	if totalRunes == 0 {
		return 0
	}
	padL := float32(gtx.Dp(unit.Dp(cfg.padLeftDp)))
	padR := float32(gtx.Dp(unit.Dp(cfg.padRightDp)))
	padT := float32(gtx.Dp(unit.Dp(cfg.padTopDp)))
	innerW := int(float32(boxSize.X) - padL - padR)
	if innerW < 16 {
		innerW = max(16, boxSize.X)
	}
	maxW := innerW
	if !cfg.multiline {
		maxW = 1 << 20
	}
	sh := layoutTouchTextStyled(gtx, str, activeFace(), font.Normal, cfg.fontSizeSp, 1.38, maxW)
	if len(sh.clusters) == 0 || len(sh.lines) == 0 {
		return totalRunes
	}

	x := localPt.X - padL
	y := localPt.Y - padT
	if !cfg.multiline {
		y = sh.lines[0].yTop + (sh.lines[0].yBottom-sh.lines[0].yTop)*0.5
	}

	// Pick the closest visual line.
	bestLine := 0
	bestDistY := float32(math.MaxFloat32)
	for li, ln := range sh.lines {
		var dy float32
		if y < ln.yTop {
			dy = ln.yTop - y
		} else if y > ln.yBottom {
			dy = y - ln.yBottom
		}
		if dy < bestDistY {
			bestDistY = dy
			bestLine = li
		}
	}

	// Pick the nearest rune boundary on that line.
	firstIdx, lastIdx := -1, -1
	for ci, cl := range sh.clusters {
		if cl.line != bestLine {
			continue
		}
		if firstIdx < 0 {
			firstIdx = ci
		}
		lastIdx = ci
		if x <= cl.x0 {
			return cl.runeStart
		}
		if x < cl.x1 {
			mid := (cl.x0 + cl.x1) * 0.5
			if x < mid {
				return cl.runeStart
			}
			return cl.runeEnd
		}
	}
	if firstIdx < 0 {
		return totalRunes
	}
	if x <= sh.clusters[firstIdx].x0 {
		return sh.clusters[firstIdx].runeStart
	}
	return sh.clusters[lastIdx].runeEnd
}

// renderInputScrubOverlay draws a native-style floating caret preview bubble
// above the user's thumb while scrubbing the cursor left/right inside an input.
func (a *client) renderInputScrubOverlay(cx *el.Context) el.Element {
	if !a.inputScrub.active {
		return nil
	}
	scale := cx.PixelScale()
	if scale <= 0 {
		scale = 1
	}
	vw, vh := cx.ViewportSize()
	runes := []rune(a.inputScrub.text)
	caret := max(0, min(len(runes), a.inputScrub.caret))

	const ctxWindow = 9
	lo := max(0, caret-ctxWindow)
	hi := min(len(runes), caret+ctxWindow)
	before := strings.ReplaceAll(string(runes[lo:caret]), "\n", "↵")
	after := strings.ReplaceAll(string(runes[caret:hi]), "\n", "↵")
	if lo > 0 {
		before = "…" + before
	}
	if hi < len(runes) {
		after += "…"
	}

	content := row().Gap(0).Px(12).H(el.Dp(38)).Rounded(19).
		Bg(ui.surface).Border(1, ui.accentBorder).Shadow(theme.ElevationMd).Items(el.Center)
	if len(runes) == 0 {
		content.Child(
			el.Div().W(el.Dp(2)).H(el.Dp(18)).Rounded(1).Bg(ui.accent),
			el.Div().W(el.Dp(6)),
			el.Text("松开可粘贴").TextSize(captionSize).Medium().TextColor(ui.muted),
		)
	} else {
		if before != "" {
			content.Child(el.Text(before).TextSize(bodySize).TextColor(ui.ink).MaxLines(1))
		}
		content.Child(el.Div().W(el.Dp(2)).H(el.Dp(18)).Rounded(1).Bg(ui.accent))
		if after != "" {
			content.Child(el.Text(after).TextSize(bodySize).TextColor(ui.ink).MaxLines(1))
		}
	}

	const estW = float32(200)
	const pillH = float32(40)
	cxDp := a.inputScrub.fingerRoot.X / scale
	topDp := a.inputScrub.boxTopY/scale - pillH - 14
	if topDp < 10 {
		topDp = min(max(10, vh-pillH-10), a.inputScrub.fingerRoot.Y/scale+34)
	}
	leftDp := max(12, min(max(12, vw-estW-12), cxDp-estW*0.5))

	return el.Div().Absolute().Top(topDp).Left(leftDp).Child(content)
}

// renderInputMenuOverlay draws a native Android ActionMode.TYPE_FLOATING pill
// (`复制 | 剪切 | 粘贴 | 全选`) directly above the focused input without stealing
// focus or closing the soft keyboard.
func (a *client) renderInputMenuOverlay(cx *el.Context) el.Element {
	if !a.inputMenu.open || a.inputMenu.inputID == "" {
		return nil
	}
	id := a.inputMenu.inputID
	ed, ok := cx.InputSelection(id)
	if !ok {
		return nil
	}
	totalRunes := utf8.RuneCountInString(ed.Text)
	hasText := totalRunes > 0
	hasSel := ed.Start != ed.End
	selLo, selHi := min(ed.Start, ed.End), max(ed.Start, ed.End)
	allSel := hasText && selLo == 0 && selHi == totalRunes

	type menuItem struct {
		label  string
		accent bool
		fn     func()
	}
	var items []menuItem
	if hasSel && !a.inputMenu.password {
		items = append(items, menuItem{
			label:  "复制",
			accent: true,
			fn: func() {
				cx.InputAction(id, el.InputCopy)
				cx.Focus(id)
				a.closeInputMenu()
				a.showToast("已复制")
			},
		})
	}
	if hasSel && !a.inputMenu.password && !a.inputMenu.readOnly {
		items = append(items, menuItem{
			label: "剪切",
			fn: func() {
				cx.InputAction(id, el.InputCut)
				cx.Focus(id)
				a.closeInputMenu()
				a.showToast("已剪切")
			},
		})
	}
	if !a.inputMenu.readOnly {
		items = append(items, menuItem{
			label:  "粘贴",
			accent: !hasSel,
			fn: func() {
				cx.InputAction(id, el.InputPaste)
				cx.Focus(id)
				a.closeInputMenu()
			},
		})
	}
	if hasText && !allSel {
		items = append(items, menuItem{
			label: "全选",
			fn: func() {
				cx.InputAction(id, el.InputSelectAll)
				cx.Focus(id)
				a.inputMenu.openedAt = cx.Now()
			},
		})
	}
	if len(items) == 0 {
		return nil
	}

	pill := row().Gap(0).Px(4).Rounded(22).Bg(ui.surface).Border(1, ui.seam).Shadow(theme.ElevationMd)
	for i, it := range items {
		it := it
		if i > 0 {
			pill.Child(el.Div().W(el.Dp(1)).H(el.Dp(18)).Bg(ui.seam))
		}
		fg := ui.ink
		if it.accent {
			fg = ui.accentInk
		}
		txt := el.Text(it.label).TextSize(subSize).TextColor(fg)
		if it.accent {
			txt.Bold()
		} else {
			txt.Medium()
		}
		btn := row().Name(it.label).Px(15).H(el.Dp(40)).Rounded(20).Justify(el.Center).
			Active(func(s *el.Style) { s.Bg(ui.subtle) }).
			OnClick(it.fn).
			Child(txt)
		pill.Child(btn)
	}

	// Observe pointer events on top of the pill in pass-through mode so every
	// tap on Paste/Copy/Cut/SelectAll keeps focus & IME alive while still
	// letting the child button receive OnClick. Only dismiss on focus loss when
	// the press did NOT land on the pill itself.
	readOnly := a.inputMenu.readOnly
	pill.Decorate(func(gtx core.C, draw func()) {
		bounds := image.Rectangle{Max: gtx.Constraints.Max}
		if bounds.Empty() {
			draw()
			return
		}
		draw()
		pass := pointer.PassOp{}.Push(gtx.Ops)
		area := clip.Rect(bounds).Push(gtx.Ops)
		event.Op(gtx.Ops, &a.inputMenu.pillTag)
		area.Pop()
		pass.Pop()
		if !gtx.Enabled() {
			return
		}
		sawPress := false
		for {
			ev, ok := gtx.Event(pointer.Filter{
				Target: &a.inputMenu.pillTag,
				Kinds:  pointer.Press | pointer.Release | pointer.Cancel,
			})
			if !ok {
				break
			}
			pe, ok := ev.(pointer.Event)
			if !ok {
				continue
			}
			switch pe.Kind {
			case pointer.Press:
				sawPress = true
				a.inputMenu.pressingPill = true
				if !readOnly {
					cx.Focus(id)
					gtx.Execute(key.SoftKeyboardCmd{Show: true})
				}
			case pointer.Release, pointer.Cancel:
				a.inputMenu.pressingPill = false
				if !readOnly {
					cx.Focus(id)
				}
			}
		}
		if !sawPress && !a.inputMenu.pressingPill && !cx.Focused(id) &&
			!a.inputMenu.openedAt.IsZero() && gtx.Now.Sub(a.inputMenu.openedAt) > 250*time.Millisecond {
			a.closeInputMenu()
			gtx.Execute(op.InvalidateCmd{})
		}
	})

	scale := cx.PixelScale()
	if scale <= 0 {
		scale = 1
	}
	vw, vh := cx.ViewportSize()
	pillW := float32(len(items)*64 + 12)
	const pillH = float32(42)
	cxDp := a.inputMenu.anchorRoot.X / scale
	leftDp := max(12, min(max(12, vw-pillW-12), cxDp-pillW*0.5))
	topDp := a.inputMenu.boxTopY/scale - pillH - 10
	if topDp < 8 {
		topDp = min(max(8, vh-pillH-8), a.inputMenu.boxTopY/scale+54)
	}
	return el.Div().Absolute().Top(topDp).Left(leftDp).Child(pill)
}
