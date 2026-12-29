package keeldesktop

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	accessui "github.com/openmodu/onecatch/internal/app/access"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/domain/sandbox"
)

func accessEntries(remote bool) []kit.SelectOption {
	var entries []kit.SelectOption
	for _, opt := range accessui.Options() {
		entries = append(entries, kit.SelectOption{
			Value: opt.Value, Label: uiText(opt.Label), Disabled: !sandbox.Allowed(opt.Value, remote),
		})
	}
	return entries
}

func newAccessSelect() *kit.SelectView {
	selector := kit.Select("").Hint(uiText("会话权限")).Appearance(false).Size(32).MenuWidth(212).RowHeight(40)
	selector.SetEntries(accessEntries(false)...)
	selector.RenderItem(func(cx *el.Context, item kit.SelectItemContext) el.Element {
		opt := accessui.For(item.Option.Value)
		tint := theme.Text
		if item.Option.Disabled {
			tint = theme.Muted
			opt.Description = accessui.RemoteFullUnavailable
		} else if opt.Value == "full" {
			tint = accessWarningColor()
		}
		return el.Div().Row().Items(el.Center).Gap(6).Child(
			uiassets.Lucide(cx, opt.Icon, 15, tint),
			el.Div().Grow().W(el.Dp(0)).Gap(1).Child(
				el.Text(item.Option.Label).TextSize(12.5).TextColor(tint).MaxLines(1),
				el.Text(uiText(opt.Description)).TextSize(11).TextColor(theme.Muted).MaxLines(1),
			),
		)
	}).RenderValue(func(cx *el.Context, entries []kit.SelectOption) el.Element {
		return el.Div().Row().Child(accessValue(cx, entries[0].Value, entries[0].Label))
	})
	return selector
}

func accessValue(cx *el.Context, value, label string) el.Element {
	tint, opt := theme.Text, accessui.For(value)
	row := el.Div().Row().Items(el.Center).Gap(5).H(el.Dp(24))
	if value == "full" {
		tint = accessWarningColor()
		background := tint
		background.A = 24
		row.Bg(background).Rounded(14).Px(8)
	}
	return row.Child(uiassets.Lucide(cx, opt.Icon, 16, tint), el.Text(label).TextColor(tint).MaxLines(1))
}
