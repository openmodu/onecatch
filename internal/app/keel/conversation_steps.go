package keeldesktop

import (
	"encoding/json"
	"fmt"
	"image/color"
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type stepChecklistItem struct {
	Title  string
	Status string // "done", "in_progress", "pending", "skipped", "failed"
}

func normalizeStepStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "done", "completed", "complete", "finished", "passed", "succeeded", "success":
		return "done"
	case "in_progress", "in-progress", "inprogress", "running", "active":
		return "in_progress"
	case "failed", "error":
		return "failed"
	case "skipped", "cancelled", "canceled":
		return "skipped"
	default:
		return "pending"
	}
}

func parseStepChecklist(e *entry) ([]stepChecklistItem, bool) {
	if e == nil {
		return nil, false
	}
	body := strings.TrimSpace(e.text)
	if body == "" {
		return nil, false
	}
	switch e.kind {
	case agentrun.KindToolUse:
		return parseToolStepChecklist(body)
	case agentrun.KindReasoning:
		return parseMarkdownStepChecklist(body)
	default:
		return nil, false
	}
}

func parseToolStepChecklist(body string) ([]stepChecklistItem, bool) {
	name := ""
	rawJSON := body
	if start := strings.Index(body, " {"); start > 0 {
		name = strings.ToLower(strings.TrimSpace(body[:start]))
		rawJSON = body[start+1:]
	} else if !strings.HasPrefix(body, "{") {
		return nil, false
	}
	var args map[string]any
	if json.Unmarshal([]byte(rawJSON), &args) != nil {
		return nil, false
	}
	desc := ""
	if v, ok := args["description"].(string); ok {
		desc = strings.ToLower(strings.TrimSpace(v))
	}
	isKnownName := func(s string) bool {
		return strings.Contains(s, "update_steps") ||
			strings.Contains(s, "update_plan") ||
			strings.Contains(s, "todowrite") ||
			strings.Contains(s, "todo_write")
	}
	extract := func(key string) ([]stepChecklistItem, bool) {
		rawList, ok := args[key].([]any)
		if !ok || len(rawList) == 0 {
			return nil, false
		}
		items := make([]stepChecklistItem, 0, len(rawList))
		for _, rawItem := range rawList {
			obj, ok := rawItem.(map[string]any)
			if !ok {
				return nil, false
			}
			title := ""
			for _, field := range []string{"title", "content", "step", "label", "text"} {
				if v, ok := obj[field].(string); ok && strings.TrimSpace(v) != "" {
					title = strings.TrimSpace(v)
					break
				}
			}
			if title == "" {
				return nil, false
			}
			statusRaw, _ := obj["status"].(string)
			items = append(items, stepChecklistItem{
				Title:  title,
				Status: normalizeStepStatus(statusRaw),
			})
		}
		return items, len(items) > 0
	}
	if isKnownName(name) || isKnownName(desc) {
		for _, key := range []string{"steps", "todos", "plan", "entries"} {
			if items, ok := extract(key); ok {
				return items, true
			}
		}
		return nil, false
	}
	// Accept direct `steps` / `todos` / `plan` payloads when every element has
	// both a title and a status field.
	for _, key := range []string{"steps", "todos"} {
		if rawList, ok := args[key].([]any); ok && len(rawList) > 0 {
			allHaveStatus := true
			for _, rawItem := range rawList {
				obj, ok := rawItem.(map[string]any)
				if !ok {
					allHaveStatus = false
					break
				}
				if _, ok := obj["status"].(string); !ok {
					allHaveStatus = false
					break
				}
			}
			if allHaveStatus {
				if items, ok := extract(key); ok {
					return items, true
				}
			}
		}
	}
	return nil, false
}

// parseMarkdownStepChecklist recognizes ACP's formatted plan checklist
// (`- [x] ...`, `- [~] ...`, `- [ ] ...`) emitted as reasoning text.
func parseMarkdownStepChecklist(body string) ([]stepChecklistItem, bool) {
	lines := strings.Split(body, "\n")
	items := make([]stepChecklistItem, 0, len(lines))
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		var status, rest string
		switch {
		case strings.HasPrefix(line, "- [x] "), strings.HasPrefix(line, "- [X] "):
			status, rest = "done", strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "- [~] "):
			status, rest = "in_progress", strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "- [ ] "):
			status, rest = "pending", strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "- [!] "):
			status, rest = "failed", strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "- [-] "):
			status, rest = "skipped", strings.TrimSpace(line[6:])
		default:
			return nil, false
		}
		if rest == "" {
			return nil, false
		}
		items = append(items, stepChecklistItem{Title: rest, Status: status})
	}
	return items, len(items) > 0
}

func stepChecklistProgress(items []stepChecklistItem) (done, total int, current string, failed int) {
	total = len(items)
	for _, item := range items {
		switch item.Status {
		case "done":
			done++
		case "in_progress":
			if current == "" {
				current = item.Title
			}
		case "failed":
			failed++
		}
	}
	return done, total, current, failed
}

func stepStatusIcon(cx *el.Context, status string) el.Element {
	box := el.Div().Size(el.Dp(16)).Center().NoShrink()
	switch status {
	case "done":
		return box.Child(uiassets.Lucide(cx, "circle-check", 14, theme.Success))
	case "in_progress":
		return box.Child(el.Div().Size(el.Dp(13)).Rounded(7).Bg(mixColor(theme.Info, theme.Surface, .18)).Center().
			Child(el.Div().Size(el.Dp(6)).Rounded(3).Bg(theme.Info)))
	case "failed":
		return box.Child(uiassets.Lucide(cx, "triangle-alert", 14, theme.Danger))
	case "skipped":
		return box.Child(el.Div().Size(el.Dp(13)).Rounded(7).Bg(mixColor(theme.Muted, theme.Surface, .42)).Center().
			Child(el.Div().Size(el.Dp(10)).Rounded(5).Bg(theme.Surface).Center().
				Child(el.Div().W(el.Dp(5)).H(el.Dp(1.5)).Bg(mixColor(theme.Muted, theme.Surface, .65)))))
	default:
		return box.Child(el.Div().Size(el.Dp(13)).Rounded(7).Bg(mixColor(theme.Muted, theme.Surface, .42)).Center().
			Child(el.Div().Size(el.Dp(10)).Rounded(5).Bg(theme.Surface)))
	}
}

func renderStepChecklistRows(cx *el.Context, items []stepChecklistItem) el.Element {
	list := el.Div().WFull().Gap(4).Px(12).Pt(6).Pb(10)
	for _, item := range items {
		textColor := theme.Muted
		if item.Status == "in_progress" {
			textColor = theme.Text
		} else if item.Status == "failed" {
			textColor = theme.Danger
		}
		label := el.Text(item.Title).TextSize(12.5).LineHeight(1.45).TextColor(textColor).Grow().W(el.Dp(0))
		if item.Status == "in_progress" {
			label.Medium()
		}
		row := el.Div().WFull().Row().Items(el.Start).Gap(8).Py(2).Child(
			el.Div().Pt(2).NoShrink().Child(stepStatusIcon(cx, item.Status)),
			label,
		)
		list.Child(row)
	}
	return list
}

// stepChecklistCard draws the structured step checklist inside a working
// process timeline (replacing noisy raw JSON update_steps tool rows).
func (a *app) stepChecklistCard(cx *el.Context, id string, items []stepChecklistItem) el.Element {
	done, total, current, failed := stepChecklistProgress(items)
	badgeColor := theme.Muted
	if done == total && total > 0 && failed == 0 {
		badgeColor = theme.Success
	} else if failed > 0 {
		badgeColor = theme.Danger
	} else if current != "" {
		badgeColor = theme.Info
	}
	header := el.Div().WFull().Row().Items(el.Center).Gap(8).Px(12).Py(8).Child(
		uiassets.Lucide(cx, "list-tree", 14, badgeColor),
		el.Text("执行步骤").TextSize(12.5).Medium().TextColor(theme.Text).NoShrink(),
		el.Div().Px(6).Py(1).Rounded(6).Bg(mixColor(badgeColor, theme.Surface, .12)).NoShrink().Child(
			el.Text(fmt.Sprintf("%d/%d", done, total)).Mono().TextSize(11).Medium().TextColor(badgeColor).MaxLines(1),
		),
	)
	if current != "" {
		header.Child(el.Text(current).TextSize(12).TextColor(theme.Muted).MaxLines(1).Grow().W(el.Dp(0)))
	} else if done == total && total > 0 && failed == 0 {
		header.Child(el.Text("已全部完成").TextSize(12).TextColor(theme.Muted).MaxLines(1).Grow().W(el.Dp(0)))
	}
	card := el.Div().ID(id).Role("region").Name("执行步骤").WFull().Bg(theme.Surface).Child(
		header,
		el.Div().H(el.Dp(1)).WFull().Bg(seamColor),
		renderStepChecklistRows(cx, items),
	)
	return cardRing(seamColor, 11, card)
}

func (a *app) stepHasActiveWork(step string) bool {
	if a.detail == nil || !a.detail.Active {
		return false
	}
	for _, run := range a.detail.StepRuns {
		if run.ID == step && run.Status != "running" {
			return false
		}
	}
	for i := len(a.entries) - 1; i >= 0; i-- {
		item := a.entries[i]
		if item.step != step || item.kind == agentrun.KindQueueStatus {
			continue
		}
		return item.isProcessGroup() || item.kind == agentrun.KindFileChange
	}
	return false
}

// activeRunSteps returns the latest step checklist for the currently running
// conversation, so the composer dock can keep live progress visible.
func (a *app) activeRunSteps() (string, []stepChecklistItem) {
	if a.detail == nil || !a.detail.Active {
		return "", nil
	}
	for i := len(a.entries) - 1; i >= 0; i-- {
		e := a.entries[i]
		if len(e.steps) == 0 {
			continue
		}
		if a.stepHasActiveWork(e.step) {
			return e.key, e.steps
		}
	}
	return "", nil
}

func (a *app) isLiveStepsDocked(key string) bool {
	activeKey, items := a.activeRunSteps()
	return activeKey == key && len(items) > 0
}

// liveStepsDock renders a compact, collapsible step checklist pinned right
// above the composer while the agent is actively working through steps.
func (a *app) liveStepsDock(cx *el.Context) el.Element {
	key, items := a.activeRunSteps()
	if len(items) == 0 {
		return el.Div().Hidden(true)
	}
	done, total, current, failed := stepChecklistProgress(items)
	dockKey := "live-steps/" + key
	open := a.conversationOpen(dockKey, true)
	caret := "chevron-down"
	if !open {
		caret = "chevron-up"
	}
	badgeColor := theme.Info
	if done == total && total > 0 && failed == 0 {
		badgeColor = theme.Success
	} else if failed > 0 {
		badgeColor = theme.Danger
	}
	summary := fmt.Sprintf("执行步骤 %d/%d", done, total)
	if current != "" {
		summary += " · " + current
	}
	header := el.Div().ID(dockKey).Role("button").Name(summary).Focusable(true).CursorPointer().
		WFull().Row().Items(el.Center).Gap(8).MinH(el.Dp(34)).Px(12).Py(6).
		Hover(func(s *el.Style) { s.Bg(mixColor(theme.Subtle, theme.Surface, .55)) }).FocusStyle(neutralFocus).
		OnClick(func() { a.toggleConversation(dockKey, true) }).
		Child(
			uiassets.Lucide(cx, "list-tree", 14, badgeColor),
			el.Text("执行步骤").TextSize(12.5).Medium().TextColor(theme.Text).NoShrink(),
			el.Div().Px(6).Py(1).Rounded(6).Bg(mixColor(badgeColor, theme.Surface, .12)).NoShrink().Child(
				el.Text(fmt.Sprintf("%d/%d", done, total)).Mono().TextSize(11).Medium().TextColor(badgeColor).MaxLines(1),
			),
		)
	if current != "" {
		header.Child(el.Text(current).TextSize(12).TextColor(theme.Muted).MaxLines(1).Grow().W(el.Dp(0)))
	} else if done == total && total > 0 && failed == 0 {
		header.Child(el.Text("已全部完成").TextSize(12).TextColor(theme.Muted).MaxLines(1).Grow().W(el.Dp(0)))
	} else {
		header.Child(el.Div().Grow().W(el.Dp(0)))
	}
	header.Child(uiassets.Lucide(cx, caret, 14, color.NRGBA(theme.Muted)))
	card := el.Div().WFull().Bg(theme.Surface).Child(header)
	if open {
		card.Child(el.Div().H(el.Dp(1)).WFull().Bg(seamColor), renderStepChecklistRows(cx, items))
	}
	return cardRing(cardBorderColor, 12, card)
}
