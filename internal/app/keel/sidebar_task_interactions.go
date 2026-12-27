package keeldesktop

import (
	"fmt"
	"time"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
)

type sidebarTaskPreview struct {
	id           string
	shown, muted bool
}

// Expanded Sidebar rows do not yet expose a preview slot. Keep the dependency
// on Keel's row IDs here; layout, hit testing and context menus stay in Sidebar.
func (a *app) sidebarTaskRowID(id string) string {
	return fmt.Sprintf("kit-sidebar-%p/task/%s", a.ui.SidebarNav, id)
}

func (a *app) sidebarTaskActions(cx *el.Context, id string) el.Element {
	task, exists := a.cachedTask(id)
	if !exists {
		return el.Div()
	}
	menu := a.taskMenu(task)
	return iconAction(cx, "task-actions/"+id, "任务操作", "ellipsis-vertical", menu.Toggle, menu.Value())
}

const sidebarPreviewPanel = "sidebar-task-preview"

func (a *app) sidebarTaskDetails(cx *el.Context) {
	state := &a.ui.SidebarPreview
	hovered := ""
	for _, taskID := range a.ui.SidebarVisibleTasks {
		rowID := a.sidebarTaskRowID(taskID)
		if cx.Hovered(rowID) && !cx.Hovered(rowID+"/suffix") {
			hovered = taskID
			break
		}
	}
	if state.shown && !state.muted && !a.taskMenuForIDOpen(state.id) {
		// Crossing the action slot, the gap or a neighboring row must not
		// replace the card under the pointer. Re-entry cancels this timer.
		if !cx.Hovered(a.sidebarTaskRowID(state.id)+"/frame") && !cx.Hovered(sidebarPreviewPanel) {
			cx.After("sidebar-preview-hide", 300*time.Millisecond, func() { *state = sidebarTaskPreview{} })
		}
	} else {
		if state.id != hovered {
			*state = sidebarTaskPreview{id: hovered}
		}
		if hovered == "" || state.muted || a.taskMenuForIDOpen(hovered) {
			return
		}
		cx.AfterEnabled(a.sidebarTaskRowID(hovered), "sidebar-task-preview/"+hovered, kit.TooltipDelay, func() {
			if state.id == hovered {
				state.shown = true
			}
		})
		return
	}
	task, ok := a.cachedTask(state.id)
	if !ok {
		*state = sidebarTaskPreview{}
		return
	}
	rowID := a.sidebarTaskRowID(state.id)
	project := a.workspaceForID(task.WorkspaceID)
	_, location := taskLocation(task)
	meta := categoryLabel(taskCategory(task)) + " · " + location
	if project.Name != "" {
		meta += " · " + project.Name
	}
	path, branch := project.Path, ""
	if task.Worktree != nil {
		path, branch = task.Worktree.Path, task.Worktree.Branch
	}
	const padding, actionSpace = 12, 32
	const titleSize, metaSize, detailSize = 14, 11, 12
	width, _ := cx.ViewportSize()
	limit := min(520, width-16, max(300, width-a.sidebarWidth(cx)-16))
	titleWidth, _ := cx.MeasureText(task.Title, titleSize, font.Medium)
	metaWidth, _ := cx.MeasureText(meta, metaSize, font.Normal)
	branchWidth, _ := cx.MeasureText(branch, detailSize, font.Normal)
	pathWidth, _ := cx.MeasureText(path, detailSize, font.Normal)
	detailWidth := max(branchWidth, pathWidth)
	if path != "" {
		detailWidth += actionSpace
	}
	panelWidth := max(300, max(titleWidth, metaWidth, detailWidth)+2*padding+2)
	id := "sidebar-preview-text/" + task.ID
	panel := el.Div().Role("group").Name("任务详情："+task.Title).W(el.Dp(min(panelWidth, limit))).P(padding).Gap(4).
		Bg(theme.Surface).TextColor(theme.Text).Rounded(12).Shadow(theme.ElevationSm).Child(
		el.Text(task.Title).ID(id+"/title").Selectable().WFull().TextSize(titleSize).Medium().LineHeight(1.4),
		el.Text(meta).ID(id+"/meta").Selectable().WFull().TextSize(metaSize).TextColor(theme.Muted),
	)
	if branch != "" || path != "" {
		details := branch
		if branch != "" && path != "" {
			details += "\n"
		}
		details += path
		row := el.Div().Row().WFull().Gap(6).Items(el.End).Mt(3).Child(
			el.Text(details).ID(id + "/details").Selectable().Grow().W(el.Dp(0)).TextSize(detailSize).LineHeight(1.6),
		)
		if path != "" {
			row.Child(iconAction(cx, "sidebar-copy-path/"+task.ID, uiText("复制路径"), "copy", func() {
				el.WriteClipboard(path)
			}, false))
		}
		panel.Child(row)
	}
	// Include the visual gap in the hover target even for slow pointer motion.
	target := el.Div().ID(sidebarPreviewPanel).Pl(6).Child(panel)
	cx.Overlay(sidebarPreviewPanel, el.Anchored(rowID+"/frame", target).Owner(rowID).Placement(el.Right, el.Center).Offset(0).OnDismiss(func() { state.muted = true }))
}

func (a *app) taskMenuForIDOpen(id string) bool {
	return a.ui.TaskMenus[id] != nil && a.ui.TaskMenus[id].Value()
}
