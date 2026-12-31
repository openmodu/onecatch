package keeldesktop

import (
	"fmt"
	"image/color"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	domaintasks "github.com/openmodu/onecatch/internal/domain/tasks"
	domainworkspaces "github.com/openmodu/onecatch/internal/domain/workspaces"
)

// sectionTitleWeight is shared by the Sidebar's section headings and the
// 项目管理 heading in its Header, which mirrors them.
const sectionTitleWeight = font.SemiBold

const (
	mainTitleBarHeight         float32 = 52
	macSidebarToggleLeft       float32 = 94
	sidebarPeekInset           float32 = 8
	sidebarHeaderRowHeight     float32 = 36
	sidebarProjectVisibleLimit         = 8
)

// defaultStartupWorkspace picks the first visible project in the same order
// the sidebar displays them (most recently active task first, preserving
// workspace order on ties), so startup always expands the top project.
func defaultStartupWorkspace(workspaces []domainworkspaces.Workspace, tasks map[string][]domaintasks.Task) string {
	bestID := ""
	var bestActivity time.Time
	for _, w := range workspaces {
		if w.Hidden {
			continue
		}
		var latest time.Time
		for _, task := range tasks[w.ID] {
			if activity := sidebarTaskActivity(task); activity.After(latest) {
				latest = activity
			}
		}
		if bestID == "" || latest.After(bestActivity) {
			bestID = w.ID
			bestActivity = latest
		}
	}
	return bestID
}

// Sidebar owns navigation, expansion, scrolling, keyboard handling and context
// menus. OneCatch supplies the model and calls its existing application actions.
func (a *app) sidebar(cx *el.Context) el.Element {
	_, height := cx.ViewportSize()
	return a.sidebarPanel(cx, sidebarContentHeight(runtime.GOOS, height), false)
}

func (a *app) sidebarPanel(cx *el.Context, height float32, peek bool) el.Element {
	if a.ui.Preferences.Mode == "team" {
		return a.teamSidebar(cx, height, peek)
	}
	if a.ui.SidebarExpanded == nil {
		a.ui.SidebarExpanded = map[string]bool{}
	}
	if a.ui.SidebarNav != nil {
		for _, w := range a.workspaces {
			id := "project/" + w.ID
			if on := a.ui.SidebarNav.Expanded(id); on != a.ui.SidebarExpanded[id] {
				a.ui.Expanded[w.ID] = on
			}
		}
	}
	type section struct {
		title  string
		action el.View
		items  []kit.SidebarItem
	}
	var sections []section
	var links []kit.SidebarItem
	for _, item := range sidebarItems {
		if slices.Contains(a.ui.Preferences.Navigation, item.ID) {
			links = append(links, kit.SidebarItem{ID: item.ID, Label: uiText(item.Label), Icon: item.Icon})
		}
	}
	moreIcon := kit.IconChevronRight
	if a.ui.More != nil && a.ui.More.Value() {
		moreIcon = kit.IconChevronDown
	}
	links = append(links, kit.SidebarItem{ID: "more", Label: uiText("更多"), Icon: moreIcon, ContextMenu: a.ui.More})
	sections = append(sections, section{items: links})
	var pinned, projects []kit.SidebarItem
	projectActivity := map[string]time.Time{}
	var iconModel strings.Builder
	query := strings.ToLower(strings.TrimSpace(a.query))
	for _, w := range a.workspaces {
		if w.Hidden {
			continue
		}
		menu := a.projectMenu(w)
		project := kit.SidebarItem{ID: "project/" + w.ID, Label: w.Name, Icon: kit.IconFolder, ContextMenu: menu, SuffixOnHover: true,
			Suffix: el.ViewFunc(func(cx *el.Context) el.Element {
				return el.Div().Row().Items(el.Center).Child(
					iconAction(cx, "new-task/"+w.ID, "新建任务", "plus", func() { a.newTask(w.ID) }, false),
					iconAction(cx, "project-actions/"+w.ID, "项目操作", "ellipsis", menu.Toggle, menu.Value()))
			})}
		if w.RemoteFS != nil {
			project.Tag = kit.Tag("远端").Tone(kit.ToneInfo).Size(20)
		}
		// The model fingerprint reads labels, not tags.
		fmt.Fprintf(&iconModel, "%q/%v;", w.ID, w.RemoteFS != nil)
		var tasks []domaintasks.Task
		for _, task := range a.tasks[w.ID] {
			_, location := taskLocation(task)
			fmt.Fprintf(&iconModel, "%q/%q/%q/%q/%q/%t;", task.ID, task.Harness, task.WorkflowID, task.Title, location, task.Pinned)
			// Count all sessions, including pins and those hidden by a filter.
			if activity := sidebarTaskActivity(task); activity.After(projectActivity[project.ID]) {
				projectActivity[project.ID] = activity
			}
			if task.Pinned {
				pinned = append(pinned, a.sidebarTask(task))
				continue
			}
			if query != "" && !strings.Contains(strings.ToLower(task.Title+" "+task.Prompt+" "+w.Name), query) || a.ui.Filter != "" && string(task.Status) != a.ui.Filter {
				continue
			}
			tasks = append(tasks, task)
		}
		// Sort before limiting the collapsed project to eight tasks. Pinned
		// tasks stay in their separate section, preserving their order.
		slices.SortStableFunc(tasks, func(a, b domaintasks.Task) int {
			return sidebarTaskActivity(b).Compare(sidebarTaskActivity(a))
		})
		visible := len(tasks)
		if !a.ui.ShowAll[w.ID] && query == "" && a.ui.Filter == "" {
			visible = min(sidebarProjectVisibleLimit, visible)
		}
		for _, task := range tasks[:visible] {
			project.Children = append(project.Children, a.sidebarTask(task))
		}
		if len(tasks) > sidebarProjectVisibleLimit && query == "" && a.ui.Filter == "" {
			label := "展开显示"
			if a.ui.ShowAll[w.ID] {
				label = "收起"
			}
			project.Children = append(project.Children, kit.SidebarItem{ID: "show-all/" + w.ID, Label: label, Icon: kit.IconChevronDown})
		}
		projects = append(projects, project)
	}
	slices.SortStableFunc(projects, func(a, b kit.SidebarItem) int {
		return projectActivity[b.ID].Compare(projectActivity[a.ID])
	})
	if len(pinned) > 0 {
		sections = append(sections, section{title: "置顶", items: pinned})
	}
	projectActions := el.ViewFunc(func(cx *el.Context) el.Element {
		return el.Div().Row().Items(el.Center).Gap(4).Child(
			a.ui.Filters.Render(cx),
			iconAction(cx, "add-project", "新建项目", "plus", a.newProject, false),
		)
	})
	sections = append(sections, section{title: "项目", action: projectActions, items: projects})
	// Keep the component pointer stable so el retains scroll/focus identity.
	// Rebuild its data only when destinations change; normal frames retain its
	// selection/expansion state.
	var model strings.Builder
	model.WriteString(iconModel.String())

	visibleIDs := map[string]bool{}
	var fingerprint func([]kit.SidebarItem)
	fingerprint = func(items []kit.SidebarItem) {
		for _, item := range items {
			visibleIDs[item.ID] = true
			fmt.Fprintf(&model, "%q/%q/%v;", item.ID, item.Label, item.Icon)
			fingerprint(item.Children)
		}
	}
	for _, section := range sections {
		fmt.Fprintf(&model, "%q", section.title)
		fingerprint(section.items)
	}
	a.ui.SidebarVisibleTasks = nil
	var collectVisibleTasks func([]kit.SidebarItem)
	collectVisibleTasks = func(items []kit.SidebarItem) {
		for _, item := range items {
			if strings.HasPrefix(item.ID, "task/") {
				id := strings.TrimPrefix(item.ID, "task/")
				a.ui.SidebarVisibleTasks = append(a.ui.SidebarVisibleTasks, id)
			}
			if !strings.HasPrefix(item.ID, "project/") || a.ui.Expanded[strings.TrimPrefix(item.ID, "project/")] || query != "" || a.ui.Filter != "" {
				collectVisibleTasks(item.Children)
			}
		}
	}
	for _, section := range sections {
		collectVisibleTasks(section.items)
	}
	if a.ui.SidebarNav == nil {
		a.ui.SidebarNav = kit.Sidebar()
	}
	if a.ui.SidebarModel != model.String() {
		for id, menu := range a.project.Menus {
			if !visibleIDs["project/"+id] {
				menu.SetValue(false)
			}
		}
		for id, menu := range a.ui.TaskMenus {
			if !visibleIDs["task/"+id] {
				menu.SetValue(false)
			}
		}
		next := kit.Sidebar().BorderWidth(0).Collapsible(false).SectionTitleWeight(sectionTitleWeight).OnChange(a.sidebarSelect)
		for _, section := range sections {

			next.SectionAction(section.title, section.action, section.items...)
		}
		*a.ui.SidebarNav = *next
		a.ui.SidebarModel = model.String()
	}
	nav := a.ui.SidebarNav
	selected := a.page
	if a.page == "" && a.taskID != "" {
		selected = "task/" + a.taskID
	}
	if nav.Value() != selected {
		nav.SetValue(selected)
	}
	for _, w := range a.workspaces {
		id := "project/" + w.ID
		on := a.ui.Expanded[w.ID] || query != "" || a.ui.Filter != ""
		nav.SetExpanded(id, on)
		a.ui.SidebarExpanded[id] = nav.Expanded(id)
	}
	nav.Width(a.sidebarWidth(cx)).Height(height).Header(el.ViewFunc(func(cx *el.Context) el.Element { return a.sidebarPanelHeader(cx, peek) })).Footer(el.ViewFunc(a.sidebarFooter))
	palette := theme.Current()
	palette.Bg = sidebarPanelColor(peek)
	content := cx.Themed(palette, nav)
	a.sidebarTaskDetails(cx)
	return content
}

func (a *app) sidebarSelect(id string) {
	if id != "more" && !strings.HasPrefix(id, "show-all/") && !strings.HasPrefix(id, "project/") {
		a.ui.SidebarPeek = false
		a.ui.SidebarPeekBlocked = true
	}
	switch {
	case id == "more":
		a.ui.More.SetValue(true)
	case strings.HasPrefix(id, "show-all/"):
		workspaceID := strings.TrimPrefix(id, "show-all/")
		a.ui.ShowAll[workspaceID] = !a.ui.ShowAll[workspaceID]
	case strings.HasPrefix(id, "task/"):
		if task, ok := a.cachedTask(strings.TrimPrefix(id, "task/")); ok {
			a.openTask(task)
		}
	case strings.HasPrefix(id, "project/"):
		// A draft can change projects. An existing session keeps its execution target.
		project := strings.TrimPrefix(id, "project/")
		if a.task != nil || project == a.workspaceID {
			return
		}
		a.workspaceID = project
		a.workbench.WorktreeMode, a.workbench.Worktree, a.workbench.Worktrees = "", nil, nil
		a.workbench.WorktreeVersion++
		if a.workspaceForID(project).RemoteFS != nil {
			a.workerID = ""
		}
		a.updateWorkerSandbox()
		a.loadContextGit()
		a.buildWorktreeMenu()
	default:
		a.goPage(id)
	}
}

func (a *app) sidebarPanelHeader(cx *el.Context, peek bool) el.Element {
	header := el.Div().Gap(14)
	if !usesDesktopHeader(runtime.GOOS) {
		header.Child(a.sidebarTitle(cx, peek, runtime.GOOS))
	}
	return header.Child(a.modeSwitcher(cx))
}

func (a *app) sidebarTitle(cx *el.Context, peek bool, platform string) el.Element {
	title := el.Div().H(el.Dp(sidebarHeaderRowHeight))
	toolbar := el.Div().Row().Items(el.Center).H(el.Dp(sidebarHeaderRowHeight)).WFull().Gap(4)
	if platform == "darwin" {
		inset := float32(0)
		if peek {
			inset = sidebarPeekInset
		}
		// Keel Sidebar owns its padding; AppKit owns the traffic-light geometry.
		// Keep the toolbar slot's size but position its controls in window space.
		toolbar.Absolute().Left(0).Right(0).Top(mainTitleBarHeight/2 - theme.SpaceLg - inset - sidebarHeaderRowHeight/2).
			Pl(macSidebarToggleLeft - theme.SpaceLg - inset)
	}
	id, label, icon := "hide-sidebar", "收起侧栏", "panel-left"
	if peek {
		id, label, icon = "peek-show-sidebar", "展开侧栏", "panel-left"
	}
	toolbar.Child(iconAction(cx, id, label, icon, a.toggleSidebar, false))
	if a.ui.Preferences.Mode != "team" {
		toolbar.Child(a.sidebarSearch(cx, platform, peek))
	}
	toolbar.Child(dragArea(cx, el.Div().Grow().HFull()))
	return title.Child(toolbar)
}

func (a *app) sidebarSearch(cx *el.Context, platform string, peek bool) el.Element {
	tip := &a.ui.SearchTip
	id := "task-search-box"
	if peek {
		tip = &a.ui.PeekSearchTip
		id = "peek-task-search-box"
	}
	if *tip == nil {
		*tip = kit.WithTooltip(el.ViewFunc(func(cx *el.Context) el.Element {
			return iconAction(cx, id, "搜索任务", "search", a.focusTaskSearch, false)
		}), "").Placement(el.Bottom, el.Start)
	}
	shortcut := "Ctrl K"
	if platform == "darwin" {
		shortcut = "⌘K"
	}
	(*tip).SetText(uiText("搜索任务") + "  " + shortcut)
	return (*tip).Render(cx)
}

func (a *app) sidebarTask(t domaintasks.Task) kit.SidebarItem {
	menu := a.taskMenu(t)
	// Use the background inference only for display, never for editing.
	if t.Category == "" {
		t.Category = a.ui.SidebarCategories[t.ID]
	}
	item := kit.SidebarItem{ID: "task/" + t.ID, Label: categoryLabel(taskCategory(t)), ContextMenu: menu, SuffixOnHover: true,
		Suffix: el.ViewFunc(func(cx *el.Context) el.Element {
			return a.sidebarTaskActions(cx, t.ID)
		})}
	// Keel places the tag directly after the label. Keep the type in the
	// label slot and let only the title shrink inside the remaining space.
	category := item.Label
	item.Tag = el.ViewFunc(func(cx *el.Context) el.Element {
		// Account for sidebar gutters, row padding, location icon, label gap
		// and the hover action. Project children have an extra 14dp indent.
		room := a.sidebarWidth(cx) - 2*theme.SpaceLg - 20 - (16 + 10) - 6 - (26 + theme.SpaceSm)
		if !t.Pinned {
			room -= 14
		}
		typeWidth, _ := cx.MeasureText(category, theme.TextControl, font.Bold)
		// Expand the compact layout gradually so widening the sidebar never
		// costs the title a whole character at a breakpoint.
		available := room - typeWidth
		compact := min(1, max(0, (76-available)/48))
		size, gap := 16-3*compact, 6-3*compact
		icon := el.Div().Size(el.Dp(size)).NoShrink().Center()
		if t.WorkflowID == "single_agent" || t.WorkflowID == "" && t.Harness != "" {
			icon.Role("image").Name("Agent 图标：" + t.Harness).Child(runtimeMark(cx, t.Harness, size))
		} else {
			icon.Child(kit.Icon(kit.IconArchive).Size(size).Color(theme.Muted).Render(cx))
		}
		title := el.Text(t.Title).Name(t.Title).Grow().W(el.Dp(0)).MaxLines(1)
		if a.taskID == t.ID && a.page == "" {
			title.Medium()
		}
		// On narrow sidebars use the padding on either side of the tag
		// before truncating text. The action retains its full hit target.
		inset, end := 3*compact, 9*compact
		title.TextSize(theme.TextControl - (theme.TextControl-11)*compact)
		// Keel rounds each gutter, icon and gap separately to device pixels.
		// Let the tag extend into the row's trailing padding to absorb those
		// rounding errors instead of truncating the type by a single pixel.
		const roundingRoom = 4
		tagWidth := max(size+2*gap+1, available+inset+end)
		return el.Div().Row().Ml(-inset).Mr(-end-roundingRoom).W(el.Dp(tagWidth)).Items(el.Center).Gap(gap).Child(
			el.Div().NoShrink().W(el.Dp(1)).H(el.Dp(13)).Bg(seamColor), icon, title)
	})
	item.IconView = el.ViewFunc(func(cx *el.Context) el.Element {
		name, location := taskLocation(t)
		fg := theme.Muted
		if t.Worktree != nil && !t.Worktree.Main && !t.Worktree.Unavailable {
			fg = theme.PrimaryText
		}
		icon := el.Div().Size(el.Dp(16)).Center().Role("image").Name(location).Child(uiassets.Lucide(cx, name, 15, fg))
		// The cached Sidebar keeps its icon closures across status updates.
		// Read the current task so starting/stopping updates the light at once.
		current := t
		if updated, ok := a.cachedTask(t.ID); ok {
			current = updated
		}
		if current.Status == domaintasks.StatusRunning && a.settingsPanel == nil && (a.ui.SearchPalette == nil || !a.ui.SearchPalette.Value()) {
			// Status changes redraw this light; a steady status must not keep
			// the entire window and its GPU buffers animating indefinitely.
			// Skip deferred paint while a modal overlay covers the sidebar so
			// the dot can never bleed through fullscreen dialogs.
			icon.Child(el.Div().ID("task-running/" + t.ID).Role("image").Name("正在运行").Absolute().Left(-9).Top(5).
				Size(el.Dp(5)).Rounded(3).Bg(theme.Success).
				Decorate(func(gtx core.C, draw func()) {
					macro := op.Record(gtx.Ops)
					draw()
					op.Defer(gtx.Ops, macro.Stop())
				}))
		}
		return icon
	})
	return item
}

func sidebarTaskActivity(task domaintasks.Task) time.Time {
	if task.UpdatedAt.IsZero() {
		return task.CreatedAt
	}
	return task.UpdatedAt
}

// Menu triggers outside Sidebar also use the standard Keel button behavior.
func (a *app) nav(cx *el.Context, id, text string, icon kit.IconName, selected bool, callback func()) el.Element {
	return button(text, callback, kit.ButtonGhost).ID(id).Icon(icon).Selected(selected).
		Render(cx).(*el.DivEl).WFull().Justify(el.Start).FocusStyle(neutralFocus)
}
func runtimeMark(cx *el.Context, id string, size float32) el.Element {
	if id == "modu" || id == "modu-code" {
		return uiassets.Raster(cx, "runtimeicons/modu-code.png", size, theme.Text)
	}
	if id == "agy" {
		return uiassets.Raster(cx, "runtimeicons/antigravity.png", size)
	}
	if id == "trae" {
		return uiassets.Raster(cx, "runtimeicons/trae.png", size)
	}
	names := map[string]string{"codex": "codex.svg", "claude": "claude-code.svg", "pi": "pi.svg", "grok": "grok.svg", "dsh": "deepseek.svg"}
	if name, ok := names[id]; ok {
		return uiassets.Icon(cx, "runtimeicons/"+name, size, theme.Text, id != "pi" && id != "grok")
	}
	return uiassets.Lucide(cx, "bot", size, theme.Muted)
}

// Keep enough space for the composer without changing the user's saved sidebar width.
func (a *app) sidebarAvailableWidth(cx *el.Context) float32 {
	w, _ := cx.ViewportSize()
	if a.page == "" && (a.workbench.Visible || a.terminal.Open) && !a.workbench.Maximized && !a.terminal.Maximized {
		w -= min(a.workbench.Width, max(float32(320), w-680)) + 1
	}
	return w
}
func (a *app) sidebarCollapsed(cx *el.Context) bool {
	return a.ui.Preferences.Collapsed || a.page == "" && a.sidebarAvailableWidth(cx) < 861
}
func (a *app) sidebarWidth(cx *el.Context) float32 {
	if a.sidebarCollapsed(cx) {
		return min(a.ui.Preferences.SidebarWidth, 280)
	}
	return min(a.ui.Preferences.SidebarWidth, max(180, a.sidebarAvailableWidth(cx)-681))
}
func (a *app) toggleSidebar() {
	a.ui.Preferences.Collapsed = !a.ui.Preferences.Collapsed
	a.ui.SidebarPeek = false
	a.ui.SidebarPeekBlocked = a.ui.Preferences.Collapsed
	a.saveUIPreferences()
}
func (a *app) sidebarSeam(cx *el.Context) el.Element {
	// All moves in this frame are relative to the same rendered seam.
	renderedWidth := a.sidebarWidth(cx)
	// Keep one visible pixel; a wider overlapping hit area makes it draggable.
	return el.Div().W(el.Dp(1)).HFull().Bg(seamColor).NoShrink().Child(el.Div().Absolute().Left(-4).Top(0).Bottom(0).W(el.Dp(9)).ID("sidebar-resize").Name("调整侧栏宽度").Role("separator").Focusable(true).Cursor(pointer.CursorColResize).OnDrag(func(e el.DragEvent) {
		switch e.Kind {
		case el.DragStart:
			a.ui.SidebarDragOffset = e.X
		case el.DragMove:
			a.ui.Preferences.SidebarWidth = max(180, min(480, renderedWidth+e.X-a.ui.SidebarDragOffset))
		case el.DragEnd:
			a.saveUIPreferences()
		}
	}).OnKey(func(e el.KeyEvent) bool {
		if e.State != el.KeyPress {
			return false
		}
		width := a.ui.Preferences.SidebarWidth
		switch e.Name {
		case "←":
			width -= 12
		case "→":
			width += 12
		case "Home":
			width = 180
		case "End":
			width = 480
		default:
			return false
		}
		a.ui.Preferences.SidebarWidth = max(180, min(480, width))
		a.saveUIPreferences()
		return true
	}).FocusStyle(neutralFocus))
}
func (a *app) executorPicker(cx *el.Context) el.Element {
	if a.task != nil && a.task.WorkflowID != "" && a.task.WorkflowID != "single_agent" {
		name := a.task.WorkflowID
		if a.detail != nil && a.detail.Workflow.Name != "" {
			name = a.detail.Workflow.Name
		} else if d, ok := a.findDefinition(a.task.WorkflowID); ok {
			name = d.Name
		}
		return el.Div().Row().Items(el.Center).Gap(7).H(el.Dp(32)).Px(10).Rounded(16).Bg(theme.Subtle).Child(uiassets.Lucide(cx, "workflow", 14, theme.Muted), el.Text(name).TextSize(12).MaxLines(1))
	}
	if a.task != nil {
		label := a.task.Harness
		for _, r := range a.runtimes {
			if r.ID == a.task.Harness {
				label = r.Name
			}
		}
		return el.Div().Row().Items(el.Center).Gap(7).H(el.Dp(32)).Px(10).Rounded(16).Bg(theme.Subtle).Child(runtimeMark(cx, a.task.Harness, 14), el.Text(a.conversationLabel(label)).TextSize(12).MaxLines(1))
	}
	if a.ui.Executor == nil {
		a.buildExecutorMenu()
	}
	return a.ui.Executor.Render(cx)
}
func (a *app) buildExecutorMenu() {
	menu := kit.Popover(el.ViewFunc(a.executorOptions)).Width(236).Placement(el.Top, el.Start).
		PanelStyle(func(panel *el.DivEl) { panel.P(8).Rounded(12).Name("选择 Agent 与工作流") })
	menu.Trigger(el.ViewFunc(func(cx *el.Context) el.Element {
		label, id := "选择 Agent", a.runtime.Value()
		direct := a.workflow.Value() == "single_agent"
		if direct {
			for _, r := range a.runtimes {
				if r.ID == id {
					label = r.Name
				}
			}
		} else if d, ok := a.findDefinition(a.workflow.Value()); ok {
			label = d.Name
		}
		if label == "选择 Agent" && id != "" {
			label = id
		}
		if direct {
			label = a.conversationLabel(label)
		}
		row := el.Div().ID("executor").Name(label).Role("button").Focusable(true).Row().Items(el.Center).Gap(7).H(el.Dp(32)).Px(10).Rounded(16).Bg(theme.Subtle).CursorPointer().OnClick(func() {
			menu.Toggle()
		}).Hover(func(s *el.Style) { s.Bg(theme.Highlight) }).FocusStyle(neutralFocus)
		if direct {
			row.Child(runtimeMark(cx, id, 14))
		} else {
			row.Child(uiassets.Lucide(cx, "workflow", 14, theme.Muted))
		}
		return row.Child(el.Text(label).TextSize(12).MaxLines(1), uiassets.Lucide(cx, "chevron-down", 12, theme.Muted))
	}))
	a.ui.Executor = menu
}

func (a *app) executorOptions(cx *el.Context) el.Element {
	_, height := cx.ViewportSize()
	column := el.Div().ID("executor-options").Gap(2).MaxH(el.Dp(min(float32(420), max(float32(120), height-120)))).ScrollY().Scrollbars(el.ScrollbarAlways)
	if _, viewport, content := cx.ScrollState("executor-options"); viewport > 0 && content > viewport {
		column.Pr(12)
	}
	column.Child(el.Text(uiText("Agent")).TextSize(11).TextColor(theme.Muted).Px(8).Py(4))
	for _, runtime := range a.runtimes {
		r := runtime
		column.Child(listOption(cx, "executor-runtime/"+r.ID, r.Name, runtimeMark(cx, r.ID, 16), func() { a.selectLocalConversation(r.ID, "single_agent") },
			!a.remoteConversation() && a.workflow.Value() == "single_agent" && a.runtime.Value() == r.ID,
			a.task != nil || a.busy || a.loading || !r.Available || !r.Enabled))
	}
	if a.settings.Experimental.RemoteWorkersEnabled && a.workspaceForID(a.workspaceID).RemoteFS == nil {
		for _, info := range a.workers {
			w := info
			for _, runtime := range a.runtimes {
				r := runtime
				if !r.Enabled || !r.Available || !workerSupportsHarness(w, r.ID) {
					continue
				}
				label := r.Name + " · " + workerLabel(w)
				if w.Provider == "volcengine-sandbox" {
					label = workerLabel(w)
				}
				column.Child(listOption(cx, "executor-worker/"+w.ID+"/"+r.ID, label, runtimeMark(cx, r.ID, 16), func() { a.selectConversationWorker(w.ID, r.ID) },
					a.remoteConversation() && a.workerID == w.ID && a.runtime.Value() == r.ID,
					a.task != nil || a.busy || a.loading || len(a.attachments.Items) > 0 || a.attachments.Loading || a.attachments.Picking))
			}
		}
	}
	if a.task == nil {
		column.Child(el.Div().H(el.Dp(1)).WFull().Bg(seamColor).My(6), el.Text(uiText("工作流")).TextSize(11).TextColor(theme.Muted).Px(8))
		for _, definition := range a.selectableDefinitions() {
			d := definition
			icon := "workflow"
			if isProjectWorkflow(d.ID) {
				icon = "file-code-2"
			}
			column.Child(listOption(cx, "executor-workflow/"+d.ID, d.Name, uiassets.Lucide(cx, icon, 16, theme.Muted), func() { a.selectLocalConversation(a.runtime.Value(), d.ID) }, a.workflow.Value() == d.ID, a.busy || a.loading))
		}
	}
	return column
}

func (a *app) focusTaskSearch() {
	a.openSearchPalette()
}

// The peek uses the same Sidebar instance, model and menus as the docked view.
// It is temporary: only a click on the toggle changes the stored preference.
func (a *app) sidebarPeek(cx *el.Context) el.Element {
	left := float32(24)
	if runtime.GOOS == "darwin" {
		left = macSidebarToggleLeft
	}
	probe := el.Div().ID("sidebar-peek-trigger").Absolute().Left(left).Top((mainTitleBarHeight - 28) / 2).Size(el.Dp(28))
	position := el.Div().ID("sidebar-peek-position").Absolute().Left(sidebarPeekInset).Top(sidebarPeekInset - 1).Size(el.Dp(1))
	trigger := el.Div().Absolute().Left(0).Top(0).Child(position)
	// Desktop headers sit outside the content area. Their button already
	// handles hover, so a second trigger here would cover the first row.
	if !usesDesktopHeader(runtime.GOOS) {
		trigger.Child(probe)
	}
	if !a.sidebarCollapsed(cx) {
		a.ui.SidebarPeek = false
		return trigger
	}
	hovered := cx.Hovered("sidebar-peek-trigger") || cx.Hovered("show-sidebar") || cx.Hovered("peek-show-sidebar")
	// The collapse frame still reports hover on the outgoing button.
	if !hovered && !cx.Hovered("hide-sidebar") && !cx.Hovered("sidebar-peek-panel") {
		a.ui.SidebarPeekBlocked = false
	}
	if (hovered || cx.FocusVisible("show-sidebar")) && !a.ui.SidebarPeekBlocked {
		if !a.ui.SidebarPeek {
			a.ui.SidebarPeekKeyboard = !hovered && cx.FocusVisible("show-sidebar")
		}
		a.ui.SidebarPeek = true
	}
	if !a.ui.SidebarPeek {
		return trigger
	}
	if cx.Hovered("sidebar-peek-panel") {
		a.ui.SidebarPeekKeyboard = false
	}
	keep := hovered || (a.ui.SidebarPreview.shown && !a.ui.SidebarPreview.muted) || cx.Hovered("sidebar-peek-panel") || cx.FocusVisible("show-sidebar") || a.sidebarMenuOpen() || (a.ui.SidebarPeekKeyboard && cx.FocusWithin("sidebar-peek-panel"))
	if !keep {
		cx.AfterEnabled("sidebar-peek-panel", "sidebar-peek-hide", 120*time.Millisecond, func() { a.ui.SidebarPeek = false })
	}
	_, height := cx.ViewportSize()
	panelHeight := min(float32(560), max(float32(80), sidebarContentHeight(runtime.GOOS, height)-2*sidebarPeekInset))
	panel := el.Div().ID("sidebar-peek-panel").Role("navigation").Name("侧栏预览").W(el.Dp(a.sidebarWidth(cx))).H(el.Dp(panelHeight)).Bg(sidebarPanelColor(true)).Rounded(16).Shadow(theme.ElevationMd)
	dismiss := func() { a.ui.SidebarPeek = false; a.ui.SidebarPeekBlocked = true }
	cx.Overlay("sidebar-peek", el.Anchored("sidebar-peek-position", panel).Placement(el.Bottom, el.Start).Offset(0).OnDismiss(dismiss))
	// Declare the parent before rendering nested Sidebar menus and previews.
	panel.Child(a.sidebarPanel(cx, panelHeight, true))
	return trigger
}

func (a *app) sidebarMenuOpen() bool {
	for _, menu := range []*kit.MenuView{a.ui.More, a.ui.Footer, a.ui.Filters} {
		if menu != nil && menu.Value() {
			return true
		}
	}
	for _, menu := range a.project.Menus {
		if menu.Value() {
			return true
		}
	}
	for _, menu := range a.ui.TaskMenus {
		if menu.Value() {
			return true
		}
	}
	return false
}

// A temporary pane is an elevated surface; the docked pane sits between the
// page and controls. Keel still owns the navigation rows and their interaction.
func sidebarPanelColor(peek bool) color.NRGBA {
	if peek {
		return theme.Surface
	}
	return sidebarColor
}

func sidebarContentHeight(platform string, height float32) float32 {
	if usesDesktopHeader(platform) {
		return max(float32(0), height-44)
	}
	return height
}
