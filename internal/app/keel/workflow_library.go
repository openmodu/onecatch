package keeldesktop

import (
	"fmt"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
)

// workflowLibrary shares the settings content area instead of nesting another sidebar.
func (a *app) workflowLibrary(cx *el.Context) el.Element {
	scope := a.ui.WorkflowScope
	if scope != "team" {
		scope = "workbench"
	}
	scopeTabs := teamSegmentedBar()
	for _, tab := range []struct{ id, label string }{
		{"workbench", "工作台工作流"},
		{"team", "自主团队工作流"},
	} {
		t := tab
		scopeTabs.Child(button(t.label, func() { a.ui.WorkflowScope = t.id }, kit.ButtonGhost).
			ID("workflow-scope/" + t.id).Selected(scope == t.id).Compact(true).Size(28).Render(cx))
	}

	list := el.Div().ID("workflow-library").WFull()
	count := 0
	for _, definition := range a.definitions {
		if definition.ID == "single_agent" || isEphemeralTeamWorkflow(definition.ID) {
			continue
		}
		teamOwned := isTeamWorkflow(definition.ID)
		if scope == "workbench" && teamOwned {
			continue
		}
		if scope == "team" && !teamOwned {
			continue
		}
		d := definition
		count++
		icon := "workflow"
		heading := el.Div().Row().Items(el.Center).Gap(8).Child(
			el.Text(d.Name).Medium().TextSize(14).MaxLines(1),
		)
		content := el.Div().Grow().W(el.Dp(0)).Gap(6).Child(heading)
		if d.Description != "" {
			content.Child(el.Text(d.Description).TextSize(12).TextColor(theme.Muted).MaxLines(2))
		}
		content.Child(el.Text(workflowSummary(d)).TextSize(11).TextColor(theme.Muted).MaxLines(1),
			el.Div().WFull().NoShrink().ScrollX().Pt(4).Child(flowChart(cx, d, flowChartOptions{ID: "workflow-chart/" + d.ID})))
		edit := button("配置", func() {
			if a.editingWorkflow == d.ID && a.ui.WorkflowDraft.ID == d.ID {
				a.ui.WorkflowSource = true
				return
			}
			a.selectWorkflow(d.ID, true)
		}, kit.ButtonGhost).Size(30).Compact(true)
		row := el.Div().Row().Items(el.Start).Gap(12).Py(16).Child(
			el.Div().Size(el.Dp(32)).Rounded(8).Bg(theme.Subtle).Center().NoShrink().Child(uiassets.Lucide(cx, icon, 16, theme.Primary)),
			content,
			el.Div().Row().Items(el.Center).Gap(4).NoShrink().Child(edit.Render(cx), a.workflowRowMenu(d).Render(cx)),
		)
		list.Child(row, el.Div().H(el.Dp(1)).WFull().Bg(seamColor).NoShrink())
	}
	header := el.Div().Row().Wrap().Items(el.Center).Gap(10).Pb(10).NoShrink().Child(
		scopeTabs,
		el.Text(fmt.Sprintf("%d 个工作流", count)).TextSize(12).TextColor(theme.Muted).Grow(),
	)
	if scope == "workbench" {
		header.Child(a.newWorkflowMenu(cx))
	}
	wrap := el.Div().WFull().Child(header)
	if scope == "team" {
		wrap.Child(el.Text("仅用于自主团队调度与协作，不会出现在工作台输入框的工作流列表中。").TextSize(12).TextColor(theme.Muted).Pb(6))
	}
	if count == 0 {
		emptyHint := "点击右上角 +，从空白或内置模板开始。"
		if scope == "team" {
			emptyHint = "自主团队内置工作流尚未加载。"
		}
		list.Child(el.Div().Py(32).Gap(8).Child(el.Text("还没有工作流").Medium(), el.Text(emptyHint).TextSize(12).TextColor(theme.Muted)))
	}
	return wrap.Child(list)
}
