package keeldesktop

import (
	"image/color"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
)

// Keep native input identity, bindings and selection at the caller. Only the
// editor presentation and keyboard policy are shared across surfaces.
func textInput(id, name string, multiline bool) *el.InputEl {
	var input *el.InputEl
	if multiline {
		input = el.TextArea().P(10).LineHeight(1.5)
	} else {
		input = el.Input().Px(12)
	}
	return input.ID(id).Name(name).Border(0, color.NRGBA{}).Bg(theme.Subtle).Rounded(8).TextSize(13).FocusStyle(neutralInputFocus)
}

func field(id, hint string, value *string) *el.InputEl {
	return textInput(id, uiText(hint), false).Placeholder(uiText(hint)).Bind(value)
}

func textArea(id, name string, value *string, minRows, maxRows int) *el.InputEl {
	return textInput(id, uiText(name), true).Bind(value).AutoGrow(minRows, maxRows)
}

// Capture only unmodified Enter. Keel handles IME confirmation and Shift+Enter.
func messageInput(id, name, hint string, minRows, maxRows int, send func(), intercept func(el.KeyEvent) bool) *el.InputEl {
	// The native empty caret needs at least 4dp of horizontal inset.
	input := textInput(id, uiText(name), true).Placeholder(hint).AutoGrow(minRows, maxRows).
		Bg(color.NRGBA{}).Px(5).Py(3).TextSize(14).Weight(font.Normal).LineHeight(1.6).
		FocusStyle(func(s *el.Style) { s.BorderColor(color.NRGBA{}).Bg(color.NRGBA{}) })
	input.CaptureKeys(string(key.NameReturn), string(key.NameEnter)).OnKey(func(e el.KeyEvent) bool {
		if intercept != nil && intercept(e) {
			return true
		}
		if e.State == el.KeyPress {
			send()
		}
		return true
	})
	return input
}

func messageEditor(cx *el.Context, input *el.InputEl) *el.DivEl {
	palette := theme.Current()
	palette.Frameless = false
	palette.Subtle = mixColor(theme.Info, theme.Subtle, .20)
	return cx.Themed(palette, el.ViewFunc(func(*el.Context) el.Element { return input }))
}

func messageBox(id string) *el.DivEl {
	return el.Div().ID(id).Role("group").Name("消息输入框").WFull().Px(14).Py(11).Gap(8).Rounded(15).Bg(theme.Surface)
}

func sendButton(cx *el.Context, id, label string, send func(), busy, disabled bool) el.Element {
	b := button("", send, kit.ButtonPrimary).ID(id).Name(label).Compact(true).Size(30).Loading(busy).
		Content(el.ViewFunc(func(cx *el.Context) el.Element { return uiassets.Lucide(cx, "arrow-up", 16, theme.OnColor) }))
	b.SetDisabled(disabled)
	box := b.Render(cx).(*el.DivEl).Rounded(9).Size(el.Dp(32)).Px(0).NoShrink()
	if disabled {
		box.DisabledStyle(func(s *el.Style) { s.Bg(mixColor(theme.Primary, theme.Subtle, .42)) })
	}
	return box
}
