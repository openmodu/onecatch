package teamui

import (
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/domain/harnesses"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

func toolName(id string) string {
	switch id {
	case "agy":
		return "AGY"
	case "claude":
		return "Claude"
	case "dsh":
		return "DSH"
	}
	if h, ok := harnesses.Find(id); ok {
		return strings.TrimSuffix(h.Name, " CLI")
	}
	return id
}

func toolNames(order []string) []string {
	names := make([]string, len(order))
	for i, id := range order {
		names[i] = toolName(id)
	}
	return names
}

func ToolOrderLabel(order []string, harness string) string {
	if len(order) == 0 && harness != "" {
		order = []string{harness}
	}
	switch len(order) {
	case 0:
		return "未设置"
	case 1:
		return "仅用 " + toolName(order[0])
	default:
		return "首选 " + toolName(order[0]) + "，备用 " + strings.Join(toolNames(order[1:]), "、")
	}
}

func AssistantLabel(order []string) string {
	if len(order) == 0 {
		return "个人助手"
	}
	return "个人助手 · " + toolName(order[0])
}

func inheritLabel(action string) string {
	switch action {
	case "personal.clis":
		return "自动选择 · 优先 AGY"
	case "agent.clis":
		return "跟随个人助手"
	default:
		return "跟随负责人"
	}
}

func (s *Console) toolField(order []string, r Request) el.Element {
	r.Previous = strings.Join(order, ",")
	r.Value = r.Previous
	title := "执行工具"
	if r.Action == "personal.clis" {
		title = "选择 Agent"
	}
	label := ToolOrderLabel(order, "")
	if len(order) == 0 {
		label = inheritLabel(r.Action)
		if r.Action == "personal.clis" || r.Action == "agent.clis" {
			r.Previous = "auto"
		}
		if r.Action == "personal.clis" && len(s.data.Options.Assistant) > 0 {
			label = "自动 · " + ToolOrderLabel(s.data.Options.Assistant, "")
		}
	}
	return link(title, label, func() {
		s.formFor(title, "首选未安装、额度用尽或需要登录时尝试备用。再点已选的备用可取消。", r, false)
	})
}

func (s *Console) toolPicker(box *el.DivEl, f *edit) {
	q := &f.request
	primary, backup, _ := strings.Cut(q.Value, ",")
	label := inheritLabel(q.Action)
	if primary == "" {
		label += " ✓"
	}
	box.Child(link(label, "", func() {
		if !s.busy {
			q.Value = ""
		}
	}))
	for _, id := range domain.ToolIDs() {
		name := toolName(id)
		label := el.Div().Grow().W(el.Dp(0)).Child(el.Text(name).TextSize(14).TextColor(theme.Text))
		if id == "agy" {
			label.Child(note("Antigravity"))
		}
		row := el.Div().Row().WFull().Gap(6).Items(el.Center).Child(label)
		for _, role := range []string{"首选", "备用"} {
			isPrimary := role == "首选"
			selected := isPrimary && id == primary || !isPrimary && id == backup
			disabled := !isPrimary && (primary == "" || primary == id)
			cell := el.Div().Name(role + " " + name).W(el.Dp(68)).MinH(el.Dp(44)).Rounded(8).Items(el.Center).Justify(el.Center)
			if selected {
				cell.Bg(theme.Subtle).Child(el.Text("✓ " + role).Medium().TextSize(14).TextColor(theme.PrimaryText))
			} else if disabled {
				cell.Child(note("—"))
			} else {
				cell.Child(el.Text(role).TextSize(14).TextColor(theme.Text))
			}
			if !disabled {
				cell.OnClick(func() {
					if s.busy {
						return
					}
					p, b := primary, backup
					switch {
					case isPrimary:
						if id == b {
							b = p
						}
						p = id
					case selected:
						b = ""
					default:
						b = id
					}
					q.Value = p
					if b != "" {
						q.Value += "," + b
					}
				})
			}
			row.Child(cell)
		}
		box.Child(row)
	}
}
