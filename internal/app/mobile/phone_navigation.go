package mobile

import (
	"cmp"
	"fmt"
	"time"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
)

const (
	phoneHeaderHeight   = 52
	phoneTabHeight      = 60
	phoneTabCompact     = 50
	phoneTabMargin      = 18
	phoneTabBottom      = 12
	phoneTabInset       = phoneTabHeight + phoneTabBottom
	phoneTeamTabsHeight = 50
)

type phoneTab int

const (
	phoneWorkbench phoneTab = iota
	phoneTeam
	phoneUsage
)

type phoneNavigation struct {
	collapse, toolbar         el.AnimatedFloat
	listID                    string
	offset, viewport, content float32
	turn                      float32
	hidden                    bool
	offsets                   map[string]float32
}

// Keel releases unmounted lists. Restore each tab's position on its first
// paint only, then leave scrolling and flings to the native scroll handler.
func (n *phoneNavigation) restore(cx *el.Context, list *el.DivEl, id string) {
	y, view, content := cx.ScrollState(id)
	if view == 0 {
		if saved, ok := n.offsets[id]; ok {
			list.ScrollOffset(0, saved)
		}
		return
	}
	if id == "team-channel-feed" && y >= content-view-2 {
		// Stay pinned to new messages when the reader was following the end.
		delete(n.offsets, id)
		return
	}
	if n.offsets == nil {
		n.offsets = make(map[string]float32)
	}
	n.offsets[id] = y
}

// Track distance since the last change of direction, not the speed of one
// frame. Layout changes (keyboard, new messages, filters) aren't gestures.
func (n *phoneNavigation) observe(id string, y, view, content float32, pinned bool) {
	switch {
	case id != n.listID || view == 0 || pinned:
		n.hidden, n.turn = false, y
		n.collapse, n.toolbar = el.AnimatedFloat{}, el.AnimatedFloat{}
	case y <= 0 || content <= view:
		n.hidden, n.turn = false, y
	case view != n.viewport || content != n.content:
		n.turn = y
	case n.hidden:
		n.turn = max(n.turn, y)
		if n.turn-y >= 8 {
			n.hidden, n.turn = false, y
		}
	default:
		n.turn = min(n.turn, y)
		if y-n.turn >= 14 {
			n.hidden, n.turn = true, y
		}
	}
	n.listID, n.offset, n.viewport, n.content = id, y, view, content
}

// Keep the glass and its hit targets together as the active icon moves into
// the small circle. Invisible destinations must not cover the list beneath.
func (a *client) phoneTabBar(cx *el.Context, selected phoneTab, progress float32) el.Element {
	width, _ := a.usableSize(cx)
	full := min(width-2*phoneTabMargin, 420)
	expanded := 1 - progress
	left := phoneTabMargin + ((width-full)/2-phoneTabMargin)*expanded
	w := phoneTabCompact + (full-phoneTabCompact)*expanded
	h := phoneTabCompact + (phoneTabHeight-phoneTabCompact)*expanded
	bar := dockGlass(h/2, a.phoneNav.blockThrough).ID("phone-tabs").Role("group").
		Absolute().Left(left).Bottom(phoneTabBottom).W(el.Dp(w)).H(el.Dp(h))
	pressed := ui.ink
	pressed.A = 16
	tabs := [...]struct{ label, icon string }{
		{"工作台", "house"}, {"自主团队", "users-round"}, {"用量", "chart-no-axes-column"},
	}
	alpha := max(0, 1-progress*2)
	for i, item := range tabs {
		tab := phoneTab(i)
		active := selected == tab
		if !active && alpha == 0 {
			continue
		}
		icon, fg := item.icon, ui.muted
		if active {
			icon, fg = icon+"-filled", ui.ink
		}
		// The selected tab takes over the remaining width of the circle.
		size := (full - 2) / float32(len(tabs)) * expanded
		x := float32(i) * size
		if active {
			size += (phoneTabCompact - 2) * progress
		} else if tab > selected {
			x += (phoneTabCompact - 2) * progress
		}
		btn := el.Div().Name(item.label).Selected(active).Absolute().Left(x).Top(0).Bottom(0).
			W(el.Dp(size)).Rounded(h / 2).Center().Active(func(s *el.Style) { s.Bg(pressed) })
		btn.OnClick(func() {
			if active {
				a.phoneNav.hidden = false
				a.phoneNav.turn = a.phoneNav.offset
				return
			}
			if a.busy {
				return
			}
			cx.Focus("")
			switch tab {
			case phoneTeam:
				a.switchMode("team")
			case phoneUsage:
				a.openUsage()
			default:
				a.switchMode("")
			}
		})
		if !active && progress > 0 {
			btn.Opacity(alpha).Inert(true)
		}
		glyph := el.Div().Size(el.Dp(26)).Center().Child(assets.Lucide(cx, icon, 24, fg))
		if tab == phoneTeam && alpha > 0 {
			if count := a.teamPendingCount(); count > 0 {
				text := fmt.Sprint(count)
				if count > 99 {
					text = "99+"
				}
				glyph.Child(el.Div().Absolute().Top(-6).Left(17).Opacity(alpha).Px(4).MinW(el.Dp(17)).H(el.Dp(17)).
					Rounded(9).Center().Bg(ui.danger).Child(el.Text(text).TextSize(10).Bold().TextColor(ui.onAccent)))
			}
		}
		bar.Child(btn.Child(glyph))
	}
	return bar
}

func (a *client) phoneTools(cx *el.Context, tab phoneTab) el.Element {
	dot := ui.success
	refresh, label := a.refresh, "刷新"
	spinning := (a.busy || a.syncing && a.pollFailures == 0) && !a.inboxPull.motion.refreshing
	switch tab {
	case phoneTeam:
		spinning, refresh = a.team.syncing, func() { a.refreshTeam(true) }
		if a.team.err != "" || a.team.unsupported {
			dot = ui.warning
		} else if a.team.snapshot.State.Paused {
			dot = ui.muted
		}
	case phoneUsage:
		spinning, label, refresh = a.usageLoading, usageRefreshLabel, a.refreshUsage
		if a.usageErr != "" {
			dot = ui.warning
		}
	default:
		if a.problem != "" || a.pollFailures > 0 || spinning {
			dot = ui.muted
		}
	}
	chev, fg := "chevron-down", ui.ink
	if a.hostMenuOpen {
		chev, fg = "chevron-up", ui.accentInk
	}
	host := row().Name("切换电脑").H(el.Dp(44)).MaxW(el.Dp(max(80, a.usableWidth(cx)-124))).Px(6).Gap(7).
		OnClick(a.toggleHostMenu).Child(
		el.Div().Size(el.Dp(8)).NoShrink().Rounded(4).Bg(dot),
		el.Text(cmp.Or(a.device.Name, "电脑连接")).TextSize(bodySize).Weight(font.SemiBold).MaxLines(1).TextColor(fg),
		assets.Lucide(cx, chev, 15, fg),
	)
	action := func(icon, name string, loading bool, click func()) el.Element {
		b := el.Div().Name(name).Size(el.Dp(44)).Rounded(22).NoShrink().Center()
		if loading {
			return b.Child(syncIcon(cx, icon, true))
		}
		return b.Active(func(s *el.Style) { s.Bg(ui.subtle) }).OnClick(click).
			Child(assets.Lucide(cx, icon, 19, ui.ink))
	}
	return row().Gap(0).H(el.Dp(phoneHeaderHeight)).NoShrink().Px(10).Child(
		host, el.Div().Grow(),
		action("sun-moon", "切换深浅外观", false, a.toggleTheme),
		action("refresh-cw", label, spinning, refresh),
	)
}

// Paint both bars above the scrollable area. Their animation never changes
// the list's viewport, so the gesture and the scroll range remain stable.
func (a *client) phoneChrome(cx *el.Context, tab phoneTab, id string, height float32, extra ...el.Element) el.Element {
	n := &a.phoneNav
	y, view, content := cx.ScrollState(id)
	pinned := tab != phoneWorkbench || a.hostMenuOpen || a.detailSlide.active
	n.observe(id, y, view, content, pinned)
	var progress, shift float32
	if !pinned {
		progress = replyProgress(cx, &n.collapse, n.hidden, el.Tween(235*time.Millisecond, el.EaseOut))
		// Wait for the list to clear the top inset before hiding the toolbar.
		shift = height * replyProgress(cx, &n.toolbar, n.hidden && y >= height, el.Tween(175*time.Millisecond, el.EaseOut))
	}
	tools := el.Div().WFull().H(el.Dp(height)).Bg(ui.canvas).Translate(0, -shift).Inert(shift >= height).
		Decorate(n.blockThrough).Child(a.phoneTools(cx, tab)).Child(extra...)
	layer := el.Div().Absolute().Left(0).Right(0).Top(0).Bottom(0).
		Decorate(func(gtx core.C, draw func()) {
			// Keep the translated toolbar out of the status bar's safe area.
			defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
			draw()
		}).Child(tools)
	if !a.hidePhoneTabs(cx, tab) {
		layer.Child(a.phoneTabBar(cx, tab, progress))
	}
	if tab == phoneWorkbench && len(a.host.Projects) > 0 {
		fab := el.Div().Name("新建任务").Absolute().Right(phoneTabMargin).
			Bottom(phoneTabBottom + (phoneTabHeight+10)*(1-progress)).
			Size(el.Dp(phoneTabCompact)).Rounded(phoneTabCompact / 2).Center().
			Bg(ui.accent).
			Active(func(s *el.Style) { s.Bg(ui.accentHover) }).
			OnClick(func() {
				if a.busy || len(a.host.Projects) == 0 {
					return
				}
				if a.hasDraft() {
					a.openOrFocusCompose("")
				} else {
					a.openCompose(a.orderedProjects()[0].ID)
				}
			}).
			Child(assets.Lucide(cx, "plus", 23, ui.onAccent))
		layer.Child(fab)
	}
	return layer
}

// The space between toolbar buttons covers real list actions while scrolled.
func (n *phoneNavigation) blockThrough(gtx core.C, draw func()) {
	if gtx.Enabled() {
		area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
		for {
			if _, ok := gtx.Event(pointer.Filter{Target: n, Kinds: pointer.Press}); !ok {
				break
			}
		}
		event.Op(gtx.Ops, n)
		// Only bound the hit area. A rectangular paint clip cuts the
		// outer edge of the capsule off at all four tangents.
		area.Pop()
	}
	draw()
}
