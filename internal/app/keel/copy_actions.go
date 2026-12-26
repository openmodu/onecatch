package keeldesktop

import (
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

// The button keeps its feedback timer while each render refreshes its source.
// In particular, never join a tool group's output on the frame path.
type copyAction struct {
	button *kit.CopyButtonView
	source func() string
}

type copyActions map[string]*copyAction

func (actions *copyActions) render(cx *el.Context, id, label string, source func() string, showLabel bool) el.Element {
	if *actions == nil {
		*actions = copyActions{}
	}
	action := (*actions)[id]
	if action == nil {
		action = &copyAction{}
		action.button = kit.CopyButton(func() string { return action.source() })
		(*actions)[id] = action
	}
	action.source = source
	name, icon, fg := label, "copy", theme.Muted
	if action.button.Copied() {
		name, icon, fg = "已复制", "check", theme.Info
	}
	action.button.Content(el.ViewFunc(func(cx *el.Context) el.Element {
		row := el.Div().Row().Items(el.Center).Gap(5).Child(uiassets.Lucide(cx, icon, 15, fg))
		if showLabel {
			row.Child(el.Text(name).TextSize(12).TextColor(fg).MaxLines(1))
		}
		return row
	}))
	box := action.button.Render(cx).(*el.DivEl).Name(name).NoShrink().Center().FocusStyle(neutralFocus)
	if !showLabel {
		box.Size(el.Dp(28)).P(0)
	}
	return box
}

func (a *app) toolCopyLabel(e *entry) string {
	if e.kind == agentrun.KindToolResult {
		return "复制结果"
	}
	if e.kind != agentrun.KindToolUse || e.question != nil || e.permission != nil {
		return ""
	}
	m := a.toolMemo(e)
	if m.body == "" || strings.HasSuffix(m.title, "参数未保存") {
		return ""
	}
	if m.icon == "square-terminal" {
		return "复制命令"
	}
	return "复制参数"
}

func (a *app) toolCopyText(e *entry) string {
	switch a.toolCopyLabel(e) {
	case "复制命令":
		return a.toolSections(e, "命令")[0].text
	case "复制参数":
		return a.toolMemo(e).body
	case "复制结果":
		return e.text
	}
	return ""
}

func (a *app) groupCopyText(group *entry) string {
	var parts []string
	for _, item := range group.process {
		if item.kind != agentrun.KindToolUse {
			continue
		}
		if text := a.toolCopyText(item); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n\n")
}

func (a *app) teamCopy(cx *el.Context, id, text string) el.Element {
	if id == "" || text == "" {
		return nil
	}
	return a.team.copyActions.render(cx, id, "复制消息", func() string { return text }, false)
}
