package keeldesktop

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/app/inputnav"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	teamuc "github.com/openmodu/onecatch/internal/usecase/team"
)

type teamManagement struct {
	extraGatesText string
	extraGatesInit bool
	channelName    string
	channelGoal    string

	syncWorkspace         *kit.SelectView
	syncNotice            string
	memoryFilter          string // "", focus, principles, taste, lessons
	memoryWorkspaceFilter *kit.SelectView
	memoryCategory        *kit.SelectView
	memoryWorkspace       *kit.SelectView
	memoryMember          *kit.SelectView
	member                domain.Member
	memberOpen            bool
	memberHarness         *kit.SelectView
	memory                domain.Memory
	memoryOpen            bool
	deliveryProject       *kit.SelectView
	proactiveSw, autoPRSw *filledToggle
	policy                *kit.SelectView
	maxActiveInput        *kit.NumberInputView
	autoBriefingSw        *filledToggle
	judgeSw               *filledToggle
	autoRepairSw          *filledToggle
	concurrency           string
	answers               map[string]string
	editing               string
}

func (a *app) teamSettingsErrorBanner() el.Element {
	msg := a.team.err
	if msg == "" {
		msg = a.team.loadErr
	}
	if msg == "" {
		return nil
	}
	return el.Div().P(10).Rounded(8).Bg(teamTintedBg(accessWarningColor(), 20)).Border(1, mixColor(accessWarningColor(), seamColor, 0.4)).Child(
		el.Text(msg).TextColor(accessWarningColor()).TextSize(12.5),
	)
}

func (a *app) teamSettingsMembersGroups() []kit.SettingGroup {
	return []kit.SettingGroup{{
		Title: "成员",
		Items: []kit.SettingItem{{
			Label:    "团队成员",
			Keywords: []string{"成员", "角色", "协调员", "幕僚长", "工程师", "审查员", "研究员", "Harness", "模型"},
			Content:  el.ViewFunc(a.teamSettingsMembersContent),
		}},
	}}
}

func (a *app) teamSettingsMembersContent(cx *el.Context) el.Element {
	m := &a.team.manage
	root := el.Div().ID("team-management").WFull().Gap(12)
	if banner := a.teamSettingsErrorBanner(); banner != nil {
		root.Child(banner)
	}
	root.Child(el.Div().Row().Wrap().Items(el.Center).Gap(10).Child(
		el.Text("成员的职责、Harness 和模型会注入新任务。正在运行的会话保留原配置。").TextSize(12.5).TextColor(theme.Muted).Grow().W(el.Dp(0)),
		teamActionBtn("添加成员", func() { a.editTeamMember(domain.Member{Enabled: true, Harness: "codex"}) }, true).Render(cx),
	))
	var editor el.Element
	if m.memberOpen {
		editor = el.Div().P(14).Rounded(10).Bg(theme.Subtle).Border(1, seamColor).Gap(10).Child(
			el.Text("编辑团队成员").TextSize(14).Medium(),
			field(cx, "team-member-name", "成员名称", &m.member.Name).WFull().H(el.Dp(34)).Bg(theme.Surface).Border(1, seamColor),
			el.Div().Grid(2).Gap(10).Items(el.Stretch).Child(
				el.Div().Gap(4).Items(el.Stretch).Child(
					el.Text("Harness").TextSize(12).TextColor(theme.Muted),
					el.Div().H(el.Dp(34)).Justify(el.Center).Bg(theme.Surface).Border(1, seamColor).Rounded(8).Px(6).Child(m.memberHarness.Render(cx)),
				),
				el.Div().Gap(4).Items(el.Stretch).Child(
					el.Text("模型（留空使用默认）").TextSize(12).TextColor(theme.Muted),
					field(cx, "team-member-model", "例如 gpt-5.4 / claude-sonnet-4", &m.member.Model).WFull().H(el.Dp(34)).Bg(theme.Surface).Border(1, seamColor),
				),
			),
			textArea(cx, "team-member-profile", "成员职责", &m.member.Profile, 3, 6).WFull(),
			el.Div().Row().Gap(8).Child(
				teamActionBtn("保存成员", func() {
					if m.member.ID == "" {
						m.member.ID = "member_" + rand.Text()
					}
					member := m.member
					member.Harness = m.memberHarness.Value()
					a.teamAction(func(ctx context.Context) error { return a.backend.service.SaveTeamMember(ctx, member) }, func() { m.memberOpen = false })
				}, true).Loading(a.team.busy).Render(cx),
				teamActionBtn("关闭编辑", func() { m.memberOpen = false }, false).Render(cx),
			),
		)
		if m.member.ID == "" || !slices.ContainsFunc(a.team.snapshot.Members, func(v domain.Member) bool { return v.ID == m.member.ID }) {
			root.Child(editor)
		}
	}
	list := el.Div().WFull()
	for idx, member := range a.team.snapshot.Members {
		item := member
		if idx > 0 {
			list.Child(el.Div().WFull().H(el.Dp(1)).Bg(seamColor))
		}
		if editor != nil && m.member.ID == item.ID {
			list.Child(editor)
			continue
		}
		toggle := "停用"
		if !item.Enabled {
			toggle = "启用"
		}
		meta := item.Harness
		if item.Model != "" {
			meta += " · " + item.Model
		}
		info := el.Div().Grow().W(el.Dp(0)).Gap(4).Child(
			el.Div().Row().Items(el.Center).Gap(6).Child(el.Text(item.Name).TextSize(14).Medium(), el.Text(item.ID).TextSize(11).TextColor(theme.Muted).MaxLines(1).Grow().W(el.Dp(0))),
			el.Text(item.Profile).TextSize(12.5).TextColor(theme.Muted).LineHeight(1.45).MaxLines(3))
		edit := button(meta, func() { a.editTeamMember(item) }, kit.ButtonSecondary).Name("编辑 " + item.Name).Compact(true).Size(30).Content(el.ViewFunc(func(cx *el.Context) el.Element {
			return el.Div().Row().Gap(6).Items(el.Center).Child(el.Text(meta).TextSize(12).MaxW(el.Dp(105)).MaxLines(1), kit.Icon(kit.IconChevronDown).Size(12).Render(cx))
		})).Render(cx)
		controls := el.Div().Row().Items(el.Center).Gap(6).Child(edit, button(toggle, func() {
			item.Enabled = !item.Enabled
			a.teamAction(func(ctx context.Context) error { return a.backend.service.SaveTeamMember(ctx, item) })
		}, kit.ButtonGhost).Loading(a.team.busy).Compact(true).Size(28).Render(cx))
		row := el.Div().Row().Items(el.Center).Gap(12).Child(teamSenderBadge(cx, item.Name, false), info)
		width, _ := cx.ViewportSize()
		if a.teamHome() && !a.sidebarCollapsed(cx) {
			width -= a.sidebarWidth(cx)
		}
		if width < 680 {
			list.Child(el.Div().Py(12).Gap(6).Child(row, controls))
		} else {
			list.Child(row.Py(12).Child(controls))
		}
	}
	root.Child(list)
	return root
}

func (a *app) teamMemberDisplayName(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	for _, m := range a.team.snapshot.Members {
		if m.ID == id && strings.TrimSpace(m.Name) != "" {
			return strings.TrimSpace(m.Name)
		}
	}
	for _, m := range domain.DefaultMembers() {
		if m.ID == id {
			return m.Name
		}
	}
	return id
}

func (a *app) teamWorkspaceOptions(prefix ...kit.SelectOption) []kit.SelectOption {
	opts := append([]kit.SelectOption(nil), prefix...)
	for _, w := range a.workspaces {
		if !w.Hidden && w.RemoteFS == nil {
			opts = append(opts, kit.SelectOption{Value: w.ID, Label: w.Name})
		}
	}
	return opts
}

const (
	memoryScopeGlobal = "__global__"
	memoryMemberAll   = "__all__"
)

func (a *app) teamMemberOptions() []kit.SelectOption {
	opts := []kit.SelectOption{{Value: memoryMemberAll, Label: "所有成员（推荐）"}}
	for _, m := range a.team.snapshot.Members {
		if m.Enabled && m.ID != "" {
			opts = append(opts, kit.SelectOption{Value: m.ID, Label: m.Name})
		}
	}
	return opts
}

func (a *app) syncableMemoryCount(workspaceID string) int {
	if workspaceID == "" {
		return 0
	}
	n := 0
	for _, mem := range a.team.snapshot.Memories {
		if !mem.Approved || (mem.WorkspaceID != "" && mem.WorkspaceID != workspaceID) {
			continue
		}
		if mem.MemberID != "" && domain.NormalizeMemoryCategory(mem.Category) != domain.MemoryLessons {
			continue
		}
		n++
	}
	return n
}

func (a *app) teamMemorySyncContent(cx *el.Context) el.Element {
	m := &a.team.manage
	if m.syncWorkspace == nil {
		m.syncWorkspace = teamSelect("").Hint("选择项目").RenderValue(func(cx *el.Context, entries []kit.SelectOption) el.Element {
			return el.Div().Row().Items(el.Center).Gap(6).H(el.Dp(24)).Child(
				uiassets.Lucide(cx, "folder", 15, theme.Muted),
				el.Text(entries[0].Label).TextSize(13).TextColor(theme.Text).MaxLines(1),
			)
		})
	}
	wsOpts := a.teamWorkspaceOptions()
	m.syncWorkspace.SetEntries(wsOpts...)
	if cur := m.syncWorkspace.Value(); cur == "" || !slices.ContainsFunc(wsOpts, func(o kit.SelectOption) bool { return o.Value == cur }) {
		if len(wsOpts) > 0 {
			m.syncWorkspace.SetValue(wsOpts[0].Value)
		}
	}
	targetID := m.syncWorkspace.Value()
	targetName := a.teamWorkspaceName(targetID)
	syncCount := a.syncableMemoryCount(targetID)

	hint := "仅更新仓库已有的 AGENTS.md / CLAUDE.md（均不存在时仅新建 AGENTS.md）；所有已确认记忆也会自动镜像到数据目录 team/memory/*.md（保留 14 天每日快照）。"
	if targetID != "" {
		hint = fmt.Sprintf("当前将为「%s」同步 %d 条已确认记忆（含全局记忆与项目经验）；", targetName, syncCount) + hint
	}
	syncBtn := teamActionBtn("同步偏好到 AGENTS.md / CLAUDE.md", func() {
		id := m.syncWorkspace.Value()
		name := a.teamWorkspaceName(id)
		m.syncNotice = ""
		a.teamAction(func(ctx context.Context) error {
			return a.backend.service.SyncTeamRules(ctx, id)
		}, func() {
			m.syncNotice = fmt.Sprintf("已同步到「%s」的规则文件", name)
		})
	}, false).Size(34).Loading(a.team.busy)
	syncBtn.SetDisabled(targetID == "")
	root := el.Div().WFull().Gap(8).Child(
		el.Div().Row().Wrap().Items(el.Center).Gap(8).Child(
			el.Div().W(el.Dp(220)).H(el.Dp(34)).Justify(el.Center).Bg(theme.Subtle).Border(1, seamColor).Rounded(8).Px(6).Child(
				m.syncWorkspace.Render(cx),
			),
			syncBtn.Render(cx),
		),
		el.Text(hint).TextSize(12).TextColor(theme.Muted).LineHeight(1.45),
	)
	if m.syncNotice != "" {
		root.Child(el.Text(m.syncNotice).TextSize(12).TextColor(theme.Success))
	}
	return root
}

func (a *app) teamMemoryListContent(cx *el.Context) el.Element {
	m := &a.team.manage
	if m.memoryCategory == nil {
		m.memoryCategory = teamSelect(domain.MemoryFocus,
			kit.SelectOption{Value: domain.MemoryFocus, Label: "当前重心（Focus）"},
			kit.SelectOption{Value: domain.MemoryPrinciples, Label: "工作原则（Principles）"},
			kit.SelectOption{Value: domain.MemoryTaste, Label: "品味偏好（Taste）"},
			kit.SelectOption{Value: domain.MemoryLessons, Label: "经验教训（Lessons）"},
		)
	}
	if m.memoryWorkspaceFilter == nil {
		m.memoryWorkspaceFilter = teamSelect("all").Hint("筛选项目").RenderValue(func(cx *el.Context, entries []kit.SelectOption) el.Element {
			return el.Div().Row().Items(el.Center).Gap(6).H(el.Dp(24)).Child(
				uiassets.Lucide(cx, "folder", 14, theme.Muted),
				el.Text(entries[0].Label).TextSize(12.5).TextColor(theme.Text).MaxLines(1),
			)
		})
	}
	filterOpts := a.teamWorkspaceOptions(
		kit.SelectOption{Value: "all", Label: "全部项目"},
		kit.SelectOption{Value: "global", Label: "仅全局"},
	)
	m.memoryWorkspaceFilter.SetEntries(filterOpts...)
	if cur := m.memoryWorkspaceFilter.Value(); cur == "" || !slices.ContainsFunc(filterOpts, func(o kit.SelectOption) bool { return o.Value == cur }) {
		m.memoryWorkspaceFilter.SetValue("all")
	}
	if m.memoryWorkspace == nil {
		m.memoryWorkspace = teamSelect(memoryScopeGlobal).Hint("适用项目")
	}
	editWSOpts := a.teamWorkspaceOptions(kit.SelectOption{Value: memoryScopeGlobal, Label: "全部项目（全局）"})
	m.memoryWorkspace.SetEntries(editWSOpts...)
	if cur := m.memoryWorkspace.Value(); cur == "" || !slices.ContainsFunc(editWSOpts, func(o kit.SelectOption) bool { return o.Value == cur }) {
		m.memoryWorkspace.SetValue(memoryScopeGlobal)
	}
	if m.memoryMember == nil {
		m.memoryMember = teamSelect(memoryMemberAll).Hint("适用成员")
	}
	memberOpts := a.teamMemberOptions()
	m.memoryMember.SetEntries(memberOpts...)
	if cur := m.memoryMember.Value(); cur == "" || !slices.ContainsFunc(memberOpts, func(o kit.SelectOption) bool { return o.Value == cur }) {
		m.memoryMember.SetValue(memoryMemberAll)
	}

	root := el.Div().WFull().Gap(12)
	if banner := a.teamSettingsErrorBanner(); banner != nil {
		root.Child(banner)
	}
	catTabs := teamSegmentedBar()
	for _, cat := range []struct{ id, label string }{
		{"", "全部"},
		{domain.MemoryFocus, "当前重心"},
		{domain.MemoryPrinciples, "工作原则"},
		{domain.MemoryTaste, "品味偏好"},
		{domain.MemoryLessons, "经验教训"},
	} {
		cid := cat.id
		catTabs.Child(teamSegmentedTab(cx, "team-memory-cat/"+cid, cat.label, m.memoryFilter == cid, func() { m.memoryFilter = cid }))
	}
	root.Child(el.Div().Row().Wrap().Items(el.Center).Gap(8).Child(
		catTabs,
		el.Div().W(el.Dp(160)).H(el.Dp(32)).Justify(el.Center).Bg(theme.Subtle).Border(1, seamColor).Rounded(8).Px(6).Child(
			m.memoryWorkspaceFilter.Render(cx),
		),
		el.Div().Grow(),
		teamActionBtn("添加记忆", func() {
			cat := m.memoryFilter
			if cat == "" {
				cat = domain.MemoryFocus
			}
			wsID := ""
			if fv := m.memoryWorkspaceFilter.Value(); fv != "" && fv != "all" && fv != "global" {
				wsID = fv
			}
			m.memory = domain.Memory{Category: cat, WorkspaceID: wsID}
			m.memoryCategory.SetValue(cat)
			if wsID == "" {
				m.memoryWorkspace.SetValue(memoryScopeGlobal)
			} else {
				m.memoryWorkspace.SetValue(wsID)
			}
			m.memoryMember.SetValue(memoryMemberAll)
			m.memoryOpen = true
		}, true).Render(cx),
	))
	if m.memoryOpen {
		selectBox := func(label string, view *kit.SelectView) el.Element {
			return el.Div().Gap(4).Items(el.Stretch).Child(
				el.Text(label).TextSize(12).TextColor(theme.Muted),
				el.Div().H(el.Dp(34)).Justify(el.Center).Bg(theme.Surface).Border(1, seamColor).Rounded(8).Px(6).Child(view.Render(cx)),
			)
		}
		root.Child(el.Div().P(14).Rounded(10).Bg(theme.Subtle).Border(1, seamColor).Gap(10).Child(
			el.Text("编辑团队记忆").TextSize(14).Medium(),
			el.Div().Grid(3).Gap(10).Items(el.Stretch).Child(
				selectBox("分类", m.memoryCategory),
				selectBox("适用项目", m.memoryWorkspace),
				selectBox("适用成员", m.memoryMember),
			),
			textArea(cx, "team-memory-text", "记忆内容", &m.memory.Text, 3, 6).WFull(),
			el.Text("经验教训推荐设为「所有成员」，让同项目下的所有角色都能共享并可同步到规则文件。").TextSize(12).TextColor(theme.Muted),
			el.Div().Row().Gap(8).Child(
				teamActionBtn("保存记忆", func() {
					if m.memory.ID == "" {
						m.memory.ID = "memory_" + rand.Text()
					}
					memory := m.memory
					memory.Category = m.memoryCategory.Value()
					if wsVal := m.memoryWorkspace.Value(); wsVal == memoryScopeGlobal {
						memory.WorkspaceID = ""
					} else {
						memory.WorkspaceID = wsVal
					}
					if memVal := m.memoryMember.Value(); memVal == memoryMemberAll {
						memory.MemberID = ""
					} else {
						memory.MemberID = memVal
					}
					a.teamAction(func(ctx context.Context) error { return a.backend.service.SaveTeamMemory(ctx, memory) }, func() { m.memoryOpen = false })
				}, true).Loading(a.team.busy).Render(cx),
				teamActionBtn("关闭编辑", func() { m.memoryOpen = false }, false).Render(cx),
			),
		))
	}
	wsFilter := m.memoryWorkspaceFilter.Value()
	list := el.Div().WFull()
	shown := 0
	for _, memory := range a.team.snapshot.Memories {
		item := memory
		cat := domain.NormalizeMemoryCategory(item.Category)
		if m.memoryFilter != "" && cat != m.memoryFilter {
			continue
		}
		if wsFilter == "global" && item.WorkspaceID != "" {
			continue
		}
		if wsFilter != "" && wsFilter != "all" && wsFilter != "global" && item.WorkspaceID != wsFilter {
			continue
		}
		if shown > 0 {
			list.Child(el.Div().WFull().H(el.Dp(1)).Bg(seamColor))
		}
		shown++
		state, tone := "待确认", "warn"
		if item.Approved {
			state, tone = "已确认", "ok"
		}
		scope := "全局"
		if item.WorkspaceID != "" {
			scope = a.teamWorkspaceName(item.WorkspaceID)
		}
		header := el.Div().Row().Wrap().Items(el.Center).Gap(8).Child(
			el.Div().Px(7).Py(2).Rounded(5).Bg(theme.Subtle).Child(
				el.Text(domain.MemoryCategoryLabel(cat)).TextSize(11).Medium().TextColor(theme.Text),
			),
			el.Text(scope).TextSize(12).TextColor(theme.Muted),
		)
		if item.MemberID != "" {
			memberName := a.teamMemberDisplayName(item.MemberID)
			header.Child(
				el.Div().Row().Items(el.Center).Gap(5).Child(
					uiassets.TeamAvatar(cx, memberName, 18),
					el.Text(memberName).TextSize(12).TextColor(theme.Muted),
				),
			)
		}
		header.Child(
			teamStatusPill(state, tone),
			el.Div().Grow(),
		)
		if !item.Approved {
			header.Child(teamActionBtn("确认记忆", func() {
				a.teamAction(func(ctx context.Context) error { return a.backend.service.TeamMemoryAction(ctx, item.ID, "approve") })
			}, true).Loading(a.team.busy).Render(cx))
		}
		header.Child(
			teamActionBtn("编辑", func() {
				m.memory = item
				m.memoryCategory.SetValue(cat)
				if item.WorkspaceID == "" {
					m.memoryWorkspace.SetValue(memoryScopeGlobal)
				} else {
					m.memoryWorkspace.SetValue(item.WorkspaceID)
				}
				if item.MemberID == "" {
					m.memoryMember.SetValue(memoryMemberAll)
				} else {
					m.memoryMember.SetValue(item.MemberID)
				}
				m.memoryOpen = true
			}, false).Render(cx),
			button("删除", func() {
				a.teamAction(func(ctx context.Context) error { return a.backend.service.TeamMemoryAction(ctx, item.ID, "delete") })
			}, kit.ButtonGhost).Loading(a.team.busy).Compact(true).Size(28).Render(cx),
		)
		list.Child(el.Div().Py(12).Gap(6).Child(
			header,
			el.Text(item.Text).TextSize(13).LineHeight(1.5),
		))
	}
	if shown == 0 {
		list.Child(el.Div().Py(16).Gap(4).Child(
			el.Text("当前筛选条件下还没有记忆").TextSize(13.5).Medium(),
			el.Text("可以直接在「主会话」说“记住…”，或点击右上角「添加记忆」。").TextSize(12).TextColor(theme.Muted),
		))
	}
	root.Child(list)
	return root
}

func (a *app) teamSettingsPolicyGroups() []kit.SettingGroup {
	return []kit.SettingGroup{
		{
			Title: "自主与调度",
			Items: []kit.SettingItem{
				{
					Label:       "自主等级",
					Description: "控制 Agent 提出的后续子任务是否需要你批准；不会放宽沙箱或跳过工具权限。",
					Keywords:    []string{"自主", "谨慎", "辅助", "调度"},
					Control:     el.ViewFunc(a.teamPolicyAutonomyControl),
				},
				{
					Label:       "同时派发任务上限",
					Description: "允许同时推进的自主团队任务数量（1–16）。",
					Keywords:    []string{"并发", "任务数", "上限"},
					Control:     el.ViewFunc(a.teamPolicyMaxActiveControl),
				},
				{
					Label:       "闲时幕僚长巡检",
					Description: "空闲时每隔至少 12 小时只读巡检一个项目。自主模式会轮换本地项目，默认给出候选菜单。",
					Keywords:    []string{"幕僚长", "巡检", "闲时", "简报"},
					Control:     el.ViewFunc(a.teamPolicyAutoBriefingControl),
				},
				{
					Label:       "影子裁决",
					Description: "在后台模拟判断待决策事项，用于统计与你的一致率。",
					Keywords:    []string{"影子", "裁决", "Judge"},
					Control:     el.ViewFunc(a.teamPolicyJudgeControl),
				},
				{
					Label:       "失败后自动诊修",
					Description: "任务执行失败时自动派发诊断与修复任务。",
					Keywords:    []string{"诊修", "失败", "自动修复"},
					Control:     el.ViewFunc(a.teamPolicyAutoRepairControl),
				},
			},
		},
		{
			Title: "项目交付",
			Items: []kit.SettingItem{{Label: "项目交付", Keywords: []string{"PR", "CI", "审查", "主动修复", "返修"}, Content: el.ViewFunc(a.teamDeliverySettings)}},
		},
		{
			Title: "硬门控保护（Hard Gates）",
			Items: []kit.SettingItem{{
				Label:    "自定义永久硬门控",
				Keywords: []string{"硬门控", "Hard Gates", "强推", "发布", "删库", "禁令"},
				Content:  el.ViewFunc(a.teamPolicyHardGatesContent),
			}},
		},
		{
			Title: "工作主题频道",
			Items: []kit.SettingItem{{
				Label:    "工作主题频道",
				Keywords: []string{"主题", "频道", "Channel", "归档"},
				Content:  el.ViewFunc(a.teamPolicyChannelsContent),
			}},
		},
	}
}

const deliveryScopeGlobal = "delivery/global"

func (a *app) teamDeliverySettings(cx *el.Context) el.Element {
	s := &a.team
	m := &s.manage
	projects := a.teamWorkspaceOptions(kit.SelectOption{Value: deliveryScopeGlobal, Label: "全局默认"})
	exceptions := 0
	for i := 1; i < len(projects); i++ {
		if _, ok := s.snapshot.DeliveryPolicies[projects[i].Value]; ok {
			projects[i].Label += " · 单独设置"
			exceptions++
		} else {
			projects[i].Label += " · 跟随全局"
		}
	}
	if m.deliveryProject == nil {
		m.deliveryProject = teamSelect(deliveryScopeGlobal, projects...).Hint("适用范围")
	}
	m.deliveryProject.SetEntries(projects...)
	m.deliveryProject.SetDisabled(s.busy)
	id := m.deliveryProject.Value()
	if id == deliveryScopeGlobal || !a.teamChatProjectAvailable(id) {
		if id != deliveryScopeGlobal {
			m.deliveryProject.SetValue(deliveryScopeGlobal)
		}
		id = ""
	}
	save := func(patch teamuc.PolicyPatch) {
		patch.DeliveryProject, patch.DeliveryGlobal = id, id == ""
		a.teamAction(func(ctx context.Context) error { return a.backend.service.UpdateTeamPolicy(ctx, patch) })
	}
	p := s.snapshot.DeliveryDefaults
	hint := "适用于当前和新增的本地项目。"
	if exceptions > 0 {
		hint += fmt.Sprintf("已单独设置的 %d 个项目不受影响。", exceptions)
	}
	scope := el.Div().Row().Items(el.Center).WFull().Gap(12).Child(
		el.Text("适用范围").TextSize(14).MaxLines(1),
		el.Div().Grow().W(el.Dp(0)).Bg(theme.Subtle).Rounded(8).Child(m.deliveryProject.Render(cx)))
	if id != "" {
		p = s.snapshot.DeliveryPolicyFor(id)
		hint = "当前跟随全局。修改后，这两项设置将由该项目单独管理。"
		if _, ok := s.snapshot.DeliveryPolicies[id]; ok {
			hint = "该项目已单独设置，不受全局调整影响。"
			reset := teamActionBtn("恢复跟随全局", func() {
				save(teamuc.PolicyPatch{InheritDelivery: true})
			}, false)
			reset.SetDisabled(s.busy)
			scope.Child(reset.Render(cx))
		}
	}
	root := el.Div().WFull().Gap(14).Child(
		el.Text("自主模式下，开发完成后自动独立审查，发现问题最多返修 3 轮。").TextSize(13).TextColor(theme.Muted).LineHeight(1.5),
		el.Div().WFull().Gap(6).Child(scope, el.Text(hint).TextSize(12).TextColor(theme.Muted).LineHeight(1.5)))
	toggle := func(label, detail string, on bool, proactive bool) el.Element {
		slot := &m.autoPRSw
		if proactive {
			slot = &m.proactiveSw
		}
		if *slot == nil {
			*slot = newFilledToggle(label, on, false)
		}
		sw := *slot
		sw.SetValue(on)
		sw.hideLabel = true
		sw.SetDisabled(s.busy)
		sw.onChange = func(value bool) {
			var patch teamuc.PolicyPatch
			if proactive {
				patch.Proactive = &value
			} else {
				patch.AutoPR = &value
			}
			save(patch)
		}
		text := el.Div().Grow().W(el.Dp(0)).Gap(4).Child(
			el.Text(label).TextSize(14).Medium(),
			el.Text(detail).TextSize(13).TextColor(theme.Muted).LineHeight(1.5))
		return el.Div().WFull().Row().Gap(16).Items(el.Center).Child(text, sw.Render(cx))
	}
	root.Child(el.Div().WFull().H(el.Dp(1)).Bg(seamColor), toggle("巡检后主动修复", "需开启闲时巡检。每次最多派发一个低风险修复，允许工程师写入工作区。", p.Proactive, true),
		el.Div().WFull().H(el.Dp(1)).Bg(seamColor),
		toggle("自动创建 GitHub PR", "GitHub 项目在独立工作树开发，审查通过后提交、推送分支、创建 PR 并跟踪 CI。需登录 gh，不自动合并。其他平台跟随全局时仅在本地开发和审查。", p.AutoPR, false))
	if s.snapshot.Autonomy != "autonomous" {
		root.Child(el.Text("切换为自主等级后生效").TextSize(12).TextColor(theme.Muted))
	}
	return root
}

func (a *app) teamPolicyAutonomyControl(cx *el.Context) el.Element {
	m := &a.team.manage
	autonomy := a.team.snapshot.Autonomy
	if autonomy == "" {
		autonomy = "onboarding"
	}
	if m.policy == nil {
		m.policy = teamSelect(autonomy,
			kit.SelectOption{Value: "onboarding", Label: "谨慎：所有自主提案先确认"},
			kit.SelectOption{Value: "assisted", Label: "辅助：只读子任务自动执行"},
			kit.SelectOption{Value: "autonomous", Label: "自主：目标范围内子任务自动执行"},
		).OnChange(func(level string) {
			n := a.team.snapshot.MaxActive
			if n < 1 {
				n = 2
			}
			a.teamAction(func(ctx context.Context) error { return a.backend.service.ConfigureTeam(ctx, level, n) })
		})
	} else if m.policy.Value() != autonomy && !a.team.busy {
		m.policy.SetValue(autonomy)
	}
	m.policy.SetDisabled(a.team.busy)
	return el.Div().W(el.Dp(252)).MaxW(el.Full).Child(m.policy.Render(cx))
}

func (a *app) teamPolicyMaxActiveControl(cx *el.Context) el.Element {
	m := &a.team.manage
	cur := a.team.snapshot.MaxActive
	if cur < 1 {
		cur = 2
	}
	if m.maxActiveInput == nil {
		m.maxActiveInput = kit.NumberInput("").Size(32).Decimals(0).Range(1, 16).VerticalButtons(true).OnChange(func(value float64) {
			n := int(value)
			if n < 1 || n > 16 || n == a.team.snapshot.MaxActive {
				return
			}
			level := a.team.snapshot.Autonomy
			if level == "" {
				level = "onboarding"
			}
			a.teamAction(func(ctx context.Context) error { return a.backend.service.ConfigureTeam(ctx, level, n) })
		})
	}
	if int(m.maxActiveInput.Value()) != cur && !a.team.busy {
		m.maxActiveInput.SetValue(float64(cur))
	}
	m.maxActiveInput.SetDisabled(a.team.busy)
	inputnav.Bind(cx, m.maxActiveInput.FocusID())
	return el.Div().W(el.Dp(80)).MaxW(el.Full).Bg(theme.Subtle).Rounded(8).Items(el.Stretch).Child(m.maxActiveInput.Render(cx))
}

func (a *app) teamPolicyAutoBriefingControl(cx *el.Context) el.Element {
	m := &a.team.manage
	if m.autoBriefingSw == nil {
		m.autoBriefingSw = newFilledToggle("闲时幕僚长巡检", a.team.snapshot.AutoBriefing, false)
		m.autoBriefingSw.hideLabel = true
		m.autoBriefingSw.onChange = func(on bool) {
			a.teamAction(func(ctx context.Context) error { return a.backend.service.SetTeamAutoBriefing(ctx, on) })
		}
	}
	m.autoBriefingSw.SetValue(a.team.snapshot.AutoBriefing)
	m.autoBriefingSw.SetDisabled(a.team.busy)
	return m.autoBriefingSw.Render(cx)
}

func (a *app) teamPolicyJudgeControl(cx *el.Context) el.Element {
	m := &a.team.manage
	if m.judgeSw == nil {
		m.judgeSw = newFilledToggle("影子裁决", a.team.snapshot.JudgeEnabled, false)
		m.judgeSw.hideLabel = true
		m.judgeSw.onChange = func(on bool) {
			a.teamAction(func(ctx context.Context) error { return a.backend.service.SetTeamJudge(ctx, on) })
		}
	}
	m.judgeSw.SetValue(a.team.snapshot.JudgeEnabled)
	m.judgeSw.SetDisabled(a.team.busy)
	return m.judgeSw.Render(cx)
}

func (a *app) teamPolicyAutoRepairControl(cx *el.Context) el.Element {
	m := &a.team.manage
	if m.autoRepairSw == nil {
		m.autoRepairSw = newFilledToggle("失败后自动诊修", a.team.snapshot.AutoRepair, false)
		m.autoRepairSw.hideLabel = true
		m.autoRepairSw.onChange = func(on bool) {
			a.teamAction(func(ctx context.Context) error { return a.backend.service.SetTeamAutoRepair(ctx, on) })
		}
	}
	m.autoRepairSw.SetValue(a.team.snapshot.AutoRepair)
	m.autoRepairSw.SetDisabled(a.team.busy)
	return m.autoRepairSw.Render(cx)
}

func (a *app) teamPolicyHardGatesContent(cx *el.Context) el.Element {
	m := &a.team.manage
	if !m.extraGatesInit {
		m.extraGatesText = strings.Join(a.team.snapshot.ExtraGates, "\n")
		m.extraGatesInit = true
	}
	scored, agreed := 0, 0
	for _, d := range a.team.snapshot.Decisions {
		if !d.Automatic && d.ShadowAgreed != nil {
			scored++
			if *d.ShadowAgreed {
				agreed++
			}
		}
	}
	root := el.Div().WFull().Gap(10)
	if banner := a.teamSettingsErrorBanner(); banner != nil {
		root.Child(banner)
	}
	if a.team.snapshot.Autonomy != "autonomous" && scored >= 10 && agreed*10 >= scored*9 {
		root.Child(el.Div().Px(10).Py(8).Rounded(8).Bg(teamTintedBg(theme.Info, 18)).Child(
			el.Text(fmt.Sprintf("影子裁决已比较 %d 次，一致率达到 90%%，可考虑在上方切换为自主模式。", scored)).TextSize(12).TextColor(theme.Info),
		))
	}
	root.Child(
		el.Text("自主团队写任务默认锁定推送 main/master、强推、合并 PR、创建 Release、发布包、pkill/killall 与删库；可在决策卡按需临时解锁本次运行的常规门控，永久禁令与下方自定义禁令始终保持锁定。").TextSize(12).TextColor(theme.Muted).LineHeight(1.5),
		el.Text("自定义永久硬门控（每行一条规则，例如 Bash(docker push:*)）").TextSize(12).Medium(),
		textArea(cx, "team-extra-gates", "自定义硬门控", &m.extraGatesText, 2, 5).WFull().Mono().TextSize(12).LineHeight(1.45),
		el.Div().Row().Gap(8).Child(
			teamActionBtn("保存自定义禁令", func() {
				lines := strings.Split(m.extraGatesText, "\n")
				a.teamAction(func(ctx context.Context) error { return a.backend.service.SetTeamExtraGates(ctx, lines) })
			}, false).Loading(a.team.busy).Render(cx),
		),
	)
	return root
}

func (a *app) teamPolicyChannelsContent(cx *el.Context) el.Element {
	m := &a.team.manage
	root := el.Div().WFull().Gap(10).Child(
		el.Text("按工作主题自动聚合对话、决定与任务，而非按代码仓库映射。").TextSize(12).TextColor(theme.Muted),
		el.Div().Row().Wrap().Items(el.Center).Gap(8).Child(
			field(cx, "team-channel-name", "主题名称（如 发布质量）", &m.channelName).W(el.Dp(180)).H(el.Dp(34)).Border(1, seamColor),
			field(cx, "team-channel-goal", "一句话主题目标", &m.channelGoal).Grow().W(el.Dp(200)).H(el.Dp(34)).Border(1, seamColor),
			teamActionBtn("新建主题", func() {
				ch := domain.Channel{Name: m.channelName, Goal: m.channelGoal}
				a.teamAction(func(ctx context.Context) error { _, err := a.backend.service.SaveTeamChannel(ctx, ch); return err }, func() {
					m.channelName = ""
					m.channelGoal = ""
				})
			}, false).Size(32).Loading(a.team.busy).Render(cx),
		),
	)
	for idx, ch := range a.team.snapshot.Channels {
		item := ch
		if idx > 0 {
			root.Child(el.Div().WFull().H(el.Dp(1)).Bg(seamColor))
		}
		label, status, tone := "归档", "活跃", "ok"
		if item.Archived {
			label, status, tone = "恢复", "已归档", "muted"
		}
		root.Child(el.Div().Py(8).Row().Items(el.Center).Gap(8).Child(
			el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
				el.Text("# "+item.Name).TextSize(13).Medium(),
				el.Text(item.Goal).TextSize(12).TextColor(theme.Muted),
			),
			teamStatusPill(status, tone),
			teamActionBtn(label, func() {
				a.teamAction(func(ctx context.Context) error {
					return a.backend.service.ArchiveTeamChannel(ctx, item.Slug, !item.Archived)
				})
			}, false).Render(cx),
		))
	}
	return root
}

func (a *app) teamWeeklyRow(week int) el.Element {
	now := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1)
	end := now.AddDate(0, 0, -7*week)
	start := end.AddDate(0, 0, -7)
	counts := map[string]int{}
	if a.team.snapshot.Daily != nil {
		for k := 0; k < 7; k++ {
			for kind, n := range a.team.snapshot.Daily[start.AddDate(0, 0, k).Format("2006-01-02")] {
				counts[kind] += n
			}
		}
	} else {
		for _, event := range a.team.snapshot.Audit {
			if !event.At.Before(start) && event.At.Before(end) {
				counts[event.Kind]++
			}
		}
	}
	return el.Text(fmt.Sprintf("派发 %d · 完成 %d · 失败 %d · 决定 %d",
		counts["task.dispatched"], counts["task.completed"], counts["task.failed"], counts["decision.answered"],
	)).TextSize(12.5).TextColor(theme.Muted).MaxLines(1)
}

func (a *app) teamAuditLogContent(*el.Context) el.Element {
	if len(a.team.snapshot.Audit) == 0 {
		return el.Div().Py(12).Gap(4).Child(
			el.Text("暂无审计记录").TextSize(13.5).Medium(),
			el.Text("任务派发、决定回答、记忆变更和门控解锁都会自动记入此处。").TextSize(12).TextColor(theme.Muted),
		)
	}
	list := el.Div().WFull()
	for i := len(a.team.snapshot.Audit) - 1; i >= 0; i-- {
		if i < len(a.team.snapshot.Audit)-1 {
			list.Child(el.Div().WFull().H(el.Dp(1)).Bg(seamColor))
		}
		e := a.team.snapshot.Audit[i]
		list.Child(el.Div().Py(10).Gap(4).Child(
			el.Div().Row().Items(el.Center).Gap(8).Child(
				el.Div().Px(6).Py(2).Rounded(4).Bg(theme.Subtle).Child(
					el.Text(e.Kind).Mono().TextSize(10.5).TextColor(theme.Muted),
				),
				el.Div().Grow(),
				el.Text(e.At.Local().Format("01-02 15:04")).TextSize(11).TextColor(theme.Muted),
			),
			el.Text(e.Text).TextSize(13).LineHeight(1.45),
		))
	}
	return list
}

func (a *app) editTeamMember(m domain.Member) {
	a.team.manage.member = m
	a.team.manage.memberOpen = true
	options := []kit.SelectOption{}
	for _, r := range a.runtimes {
		options = append(options, kit.SelectOption{Value: r.ID, Label: r.Name})
	}
	a.team.manage.memberHarness = teamSelect(m.Harness, options...)
}
