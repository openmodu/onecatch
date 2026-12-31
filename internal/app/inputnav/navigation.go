// Package inputnav shares keyboard navigation across OneCatch text fields.
package inputnav

import "github.com/dyike/keel/ui/el"

func Input(cx *el.Context, id string) *el.InputEl {
	Bind(cx, id)
	return el.Input().ID(id)
}

func TextArea(cx *el.Context, id string) *el.InputEl {
	Bind(cx, id)
	return el.TextArea().ID(id)
}

// Bind adds Command-arrow movement to a Keel input, including inputs owned
// by kit controls. Keep Ctrl/Option word movement with the native editor.
func Bind(cx *el.Context, id string) {
	if !cx.Focused(id) || !cx.Enabled(id) {
		return
	}
	// A bare arrow collapses a selection to its corresponding edge. Leave
	// normal caret movement (including grapheme boundaries) to the editor.
	if edit, ok := cx.InputSelection(id); ok && edit.Start != edit.End {
		left, right := min(edit.Start, edit.End), max(edit.Start, edit.End)
		cx.Shortcut("left", func() { cx.SelectInput(id, left, left) })
		cx.Shortcut("right", func() { cx.SelectInput(id, right, right) })
	}
	for _, direction := range []string{"left", "right", "up", "down"} {
		cx.Shortcut("cmd+"+direction, func() { move(cx, id, direction, false) })
		cx.Shortcut("cmd+shift+"+direction, func() { move(cx, id, direction, true) })
	}
}

func move(cx *el.Context, id, direction string, extend bool) {
	edit, ok := cx.InputSelection(id)
	if !ok {
		return
	}
	// Both bound inputs and InputDocument expose rune offsets here. Start
	// is the moving caret and End is the anchor, even for reverse selections.
	text := []rune(edit.Text)
	pos := min(max(edit.Start, 0), len(text))
	switch direction {
	case "left":
		for pos > 0 && text[pos-1] != '\n' {
			pos--
		}
	case "right":
		for pos < len(text) && text[pos] != '\n' {
			pos++
		}
	case "up":
		pos = 0
	case "down":
		pos = len(text)
	}
	anchor := pos
	if extend {
		anchor = edit.End
	}
	cx.SelectInput(id, pos, anchor)
}
