package mobile

import (
	"image/color"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
)

type sheetMotion struct {
	key               string
	start             float32
	dragging, closing bool
	y                 el.AnimatedFloat
}

func (m *sheetMotion) drag(e el.DragEvent) {
	if m.closing {
		return
	}
	switch e.Kind {
	case el.DragStart:
		m.dragging = true
		m.start = e.Y - m.y.Get()
	case el.DragMove, el.DragEnd:
		if !m.dragging {
			return
		}
		if !e.Canceled {
			m.y.Set(max(0, e.Y-m.start))
		}
		if e.Kind == el.DragEnd {
			m.dragging = false
			m.closing = !e.Canceled && m.y.Get() >= 56
		}
	}
}

func (a *client) bottomSheet(cx *el.Context, key string, body *el.DivEl, closeSheet func()) el.Element {
	safe := a.safeInsets()
	width, height := a.usableSize(cx)
	dismiss := func() {
		if !a.busy {
			closeSheet()
		}
	}
	// On iPad / tablet screens, present dialogs as native centered floating
	// modal sheets centered over the active detail pane (never skewed up against
	// a docked sidebar) while keeping the entire scrim clickable to dismiss.
	if sidebarWidth(width) > 0 {
		scrim := color.NRGBA{A: 96}
		if ui.dark {
			scrim.A = 148
		}
		dockedSide := a.activeSidebarWidth(width)
		paneW := max(float32(340), width-dockedSide)
		modalW := min(float32(480), max(float32(340), paneW-48))
		dialog := el.Div().W(el.Dp(modalW)).NoShrink().Rounded(20).Bg(ui.surface).Border(1, ui.seam).
			Shadow(theme.ElevationLg).Pt(18).Child(body)
		if height > 0 {
			dialog.MaxH(el.Dp(max(200, height-36)))
		}
		// Surround the centered dialog with non-overlapping click-to-dismiss
		// gutters so tapping inside the dialog never falls through to a backdrop.
		topGutter := el.Div().Grow().WFull().OnClick(dismiss)
		botGutter := el.Div().Grow().WFull().OnClick(dismiss)
		leftGutter := el.Div().Grow().W(el.Dp(0)).OnClick(dismiss)
		rightGutter := el.Div().Grow().W(el.Dp(0)).OnClick(dismiss)
		midRow := el.Div().Row().WFull().Items(el.Stretch).Child(leftGutter, dialog, rightGutter)
		stage := el.Div().Absolute().Top(safe.Top).Bottom(safe.Bottom).Left(safe.Left+dockedSide).Right(safe.Right).
			Child(topGutter, midRow, botGutter)
		overlay := el.Div().Absolute().Top(0).Bottom(0).Left(0).Right(0).Bg(scrim)
		if dockedSide > 0 {
			overlay.Child(el.Div().Absolute().Top(0).Bottom(0).Left(0).W(el.Dp(safe.Left + dockedSide)).OnClick(dismiss))
		}
		return overlay.Child(stage)
	}

	m := &a.sheet
	if m.key != key {
		*m = sheetMotion{key: key}
	}
	offset := m.y.Get()
	if !m.dragging {
		target := float32(0)
		if m.closing {
			target = max(height, offset)
		}
		offset = m.y.Sample(cx, target, el.Tween(170*time.Millisecond, el.EaseOut))
		if m.closing && offset >= target {
			closeSheet()
			*m = sheetMotion{}
			return el.Div().Hidden(true)
		}
	}
	scrim := color.NRGBA{A: 110}
	if ui.dark {
		scrim.A = 155
	}
	scrim.A = uint8(float32(scrim.A) * max(0, 1-offset/max(1, height)))
	overlay := el.Div().Absolute().Top(0).Bottom(0).Left(0).Right(0).Bg(scrim).Justify(el.End)
	handle := el.Div().H(el.Dp(40)).NoShrink().Center().Child(el.Div().W(el.Dp(38)).H(el.Dp(4)).Rounded(2).Bg(ui.border))
	panel := el.Div().Bg(ui.surface).RoundedCorners(22, 22, 0, 0).Border(1, ui.seam).Pb(safe.Bottom).Translate(0, offset).Child(handle, body)
	// Keep the hit area stationary during the drag so its local delta stays
	// independent of the panel translation. The list below owns its scroll.
	sensor := el.Div().Absolute().Top(0).Left(0).Right(0).H(el.Dp(40)).Name("下拉关闭").
		OnDrag(func(e el.DragEvent) {
			if !a.busy || m.dragging {
				m.drag(e)
			}
		}).
		DragAccept(func(dx, dy float32) bool { return dy > 0 && dy > dx && dy > -dx })
	return overlay.Child(el.Div().Grow().OnClick(dismiss), el.Div().Mx(sheetMargin(cx)).Child(panel, sensor))
}
