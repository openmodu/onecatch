package keeldesktop

import (
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"image"
	"image/color"
	"path"
	"runtime"
	"strings"
)

const (
	sidePanelInset  = 8
	sidePanelBorder = 1
)

func (a *app) sidePanelCard(cx *el.Context, content el.Element) el.Element {
	inner := el.Div().WFull().HFull().Bg(theme.Surface).Rounded(13).Decorate(func(gtx core.C, draw func()) {
		defer clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Max}, gtx.Dp(13)).Push(gtx.Ops).Pop()
		draw()
	}).Child(content)
	return el.Div().W(el.Dp(a.inspectorWidth(cx))).HFull().NoShrink().P(sidePanelInset).Pl(0).Child(
		el.Div().WFull().HFull().P(sidePanelBorder).Rounded(14).Bg(cardBorderColor).Child(inner),
	)
}

func (a *app) panelHeader(cx *el.Context, title string) *el.DivEl {
	bar := el.Div().Row().Items(el.Center).H(el.Dp(40)).Px(10).Gap(4).NoShrink().Bg(theme.Surface)
	if title != "" {
		bar.Child(el.Text(title).TextSize(13).TextColor(theme.Muted))
	}
	if runtime.GOOS == "darwin" && (a.workbench.Maximized || a.terminal.Maximized) && a.sidebarCollapsed(cx) {
		// Align with the window title bar from inside the inset card border.
		bar.Pl(macSidebarToggleLeft - inspectorSeamWidth - sidePanelBorder).
			H(el.Dp(mainTitleBarHeight - 2*(sidePanelInset+sidePanelBorder)))
	}
	return bar
}

func (a *app) inspectorPanelHeader(cx *el.Context) *el.DivEl {
	w := &a.workbench
	if w.MoreMenu == nil {
		menu := kit.Menu().Width(1).Placement(el.Bottom, el.End)
		for _, tab := range inspectorTabs {
			if tab.ID != "status" && tab.ID != "events" {
				continue
			}
			tab := tab
			menu.ContentItem(tab.Label, "", menuIcon(tab.Icon, tab.Label), func() { w.Tab = tab.ID; a.loadInspector() })
		}
		menu.Trigger(el.ViewFunc(func(cx *el.Context) el.Element {
			return iconAction(cx, "inspector-more", "面板更多操作", "ellipsis-vertical", menu.Toggle, menu.Value())
		}))
		w.MoreMenu = menu
	}
	label, icon := "放大状态栏", "maximize-2"
	if w.Maximized {
		label, icon = "还原状态栏", "minimize-2"
	}
	tabStrip := el.Div().Row().Items(el.Center).Gap(2).P(3).Rounded(8).Bg(theme.Subtle).NoShrink()
	shortLabels := map[string]string{"status": "状态", "files": "文件", "git": "Git", "review": "审阅", "events": "事件"}
	for _, tab := range inspectorTabs {
		t := tab
		active := w.Tab == t.ID
		fg, bg := theme.Muted, color.NRGBA{}
		if active {
			fg, bg = theme.Text, theme.Surface
		}
		tabStrip.Child(el.Div().ID("inspector-tab/" + t.ID).Role("button").Name(t.Label).Selected(active).Focusable(true).CursorPointer().
			Row().Items(el.Center).Gap(4).Px(7).H(el.Dp(24)).Rounded(6).Bg(bg).
			OnClick(func() { w.Tab = t.ID; a.loadInspector() }).
			Hover(func(s *el.Style) {
				if !active {
					s.Bg(theme.SubtleHover)
				}
			}).FocusStyle(neutralFocus).
			Child(el.Text(shortLabels[t.ID]).TextSize(11.5).Medium().TextColor(fg).MaxLines(1)))
	}
	var subHeader el.Element
	if w.Tab == "review" {
		subHeader = a.reviewPanelHeader(cx)
	} else if w.Tab == "files" {
		subHeader = a.filesPanelHeader(cx)
	}
	topRow := a.panelHeader(cx, "")
	if w.Maximized && a.sidebarCollapsed(cx) {
		topRow.Child(iconAction(cx, "show-sidebar", "展开侧栏", "panel-left", a.toggleSidebar, false))
	}
	topRow.Child(
		tabStrip,
		el.Div().Grow(),
		iconAction(cx, "maximize-inspector", label, icon, func() { w.Maximized = !w.Maximized }, false),
		iconAction(cx, "hide-inspector", "收起检查面板", "x", func() { w.Visible = false; w.Maximized = false }, false),
	)
	wrap := el.Div().NoShrink().WFull().Child(topRow, el.Div().H(el.Dp(1)).WFull().Bg(seamColor))
	if subHeader != nil {
		wrap.Child(subHeader, el.Div().H(el.Dp(1)).WFull().Bg(seamColor))
	}
	return wrap
}

func shortTerminalTitle(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "终端"
	}
	// Trim shell prompt titles like "user@host:~/Work/code/.../onecatch" to the
	// concise directory name so tabs stay compact and scannable.
	if idx := strings.IndexByte(s, ':'); idx > 0 && idx+1 < len(s) {
		rest := strings.TrimSpace(s[idx+1:])
		if strings.HasPrefix(rest, "/") || strings.HasPrefix(rest, "~") {
			s = rest
		}
	}
	if s == "~" || s == "/" {
		return s
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~/") {
		base := path.Base(strings.TrimRight(s, "/"))
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	return s
}

func (a *app) terminalPanelHeader(cx *el.Context) *el.DivEl {
	s := &a.terminal
	if s.MoreMenu == nil {
		menu := kit.Menu().Width(1).Placement(el.Bottom, el.End)
		menu.ContentItem("搜索终端", "", menuIcon("search", "搜索终端"), a.openTerminalSearch).
			ContentItem("左右分屏", "", menuIcon("columns-2", "左右分屏"), func() { a.createTerminal("vertical") }).
			ContentItem("上下分屏", "", menuIcon("rows-2", "上下分屏"), func() { a.createTerminal("horizontal") })
		menu.Trigger(el.ViewFunc(func(cx *el.Context) el.Element {
			return iconAction(cx, "terminal-more", "终端更多操作", "ellipsis-vertical", menu.Toggle, menu.Value())
		}))
		s.MoreMenu = menu
	}
	bar := a.panelHeader(cx, "终端")
	tabs := el.Div().Row().Items(el.Center).Gap(4).Grow().W(el.Dp(0)).ScrollX().Scrollbars(el.ScrollbarHidden)
	for _, tab := range s.Tabs {
		tab := tab
		ids := tab.Root.panes()
		if len(ids) == 0 || s.Panes[ids[0]] == nil {
			continue
		}
		rawTitle := s.Panes[ids[0]].Title
		title := shortTerminalTitle(rawTitle)
		label := button(title, func() { a.selectTerminalTab(tab) }, kit.ButtonGhost).Size(26).Compact(true).Render(cx).(*el.DivEl)
		label.MaxW(el.Dp(168)).Hover(func(s *el.Style) { s.Bg(color.NRGBA{}) })
		close := iconAction(cx, "terminal-close/"+tab.ID, "关闭终端标签 "+rawTitle, "x", func() { a.closeTerminalTab(tab.ID) }, false).(*el.DivEl)
		close.Size(el.Dp(22)).Rounded(4).Hover(func(s *el.Style) { s.Bg(theme.Highlight) })
		item := el.Div().Row().Items(el.Center).NoShrink().H(el.Dp(28)).Pr(3).Rounded(7).
			Hover(func(s *el.Style) { s.Bg(theme.SubtleHover) }).Child(label, close)
		if tab.ID == s.Active {
			item.Bg(theme.Subtle)
		}
		tabs.Child(item)
	}
	label, icon := "放大终端", "maximize-2"
	if s.Maximized {
		label, icon = "还原终端", "minimize-2"
	}
	bar.Child(tabs, iconAction(cx, "terminal-new", "新建终端", "plus", func() { a.createTerminal("") }, false),
		s.MoreMenu.Render(cx), iconAction(cx, "terminal-maximize", label, icon, func() { s.Maximized = !s.Maximized }, false),
		iconAction(cx, "terminal-collapse", "关闭所有终端", "x", a.closeTerminalPanel, false))
	return el.Div().NoShrink().WFull().Child(bar, el.Div().H(el.Dp(1)).WFull().Bg(seamColor))
}
