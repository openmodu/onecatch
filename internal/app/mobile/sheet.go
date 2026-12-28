package mobile

import (
	"image/color"
	"time"

	"github.com/dyike/keel/ui/el"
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
	m := &a.sheet
	if m.key != key {
		*m = sheetMotion{key: key}
	}
	_, height := cx.ViewportSize()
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
	dismiss := func() {
		if !a.busy {
			closeSheet()
		}
	}
	handle := el.Div().H(el.Dp(40)).NoShrink().Center().Child(el.Div().W(el.Dp(38)).H(el.Dp(4)).Rounded(2).Bg(ui.border))
	panel := el.Div().Bg(ui.surface).RoundedCorners(22, 22, 0, 0).Border(1, ui.seam).Translate(0, offset).Child(handle, body)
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
