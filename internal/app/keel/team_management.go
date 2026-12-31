package keeldesktop

import (
	"context"
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamengine"
)

type teamManagement struct {
	webTokenCopy copyActions
	policy       *kit.SelectView
	answers      map[string]string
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

	root := el.Div().WFull().Gap(12)
	if !a.team.snapshot.Connected {
		return a.teamServiceSettings(cx)
	}
	for _, m := range a.team.snapshot.Members {
		tools := strings.Join(m.CLIs, " → ")
		if tools == "" {
			tools = m.Harness
		}
		root.Child(el.Div().Gap(4).Child(el.Text(m.Name+" · "+m.ID+" · "+tools+" · "+m.Autonomy).TextSize(14).Medium(), el.Text(m.Profile).TextSize(12).TextColor(theme.Muted)))
	}
	return root.Child(teamActionBtn("管理成员和执行顺序", func() { a.openTeamConsole("members") }, false).Render(cx))
}

func (a *app) teamSettingsPolicyGroups() []kit.SettingGroup {

	groups := []kit.SettingGroup{{Title: "本机服务", Items: []kit.SettingItem{{Label: "团队服务", Content: el.ViewFunc(a.teamServiceSettings)}}}}
	if a.team.snapshot.Connected {
		groups = append(groups, kit.SettingGroup{Title: "团队设置", Items: []kit.SettingItem{
			{Label: "自主等级", Control: el.ViewFunc(a.teamPolicyAutonomyControl)},
			{Label: "主题频道", Content: el.ViewFunc(a.teamPolicyChannelsContent)},
		}})
	}
	return groups
}

func (a *app) teamPolicyAutonomyControl(cx *el.Context) el.Element {
	m := &a.team.manage
	autonomy := a.team.snapshot.Autonomy
	if autonomy == "" {
		autonomy = "onboarding"
	}
	if m.policy == nil {
		m.policy = teamSelect(autonomy,
			kit.SelectOption{Value: "onboarding", Label: "谨慎：团队自行发起的提案先确认"},
			kit.SelectOption{Value: "assisted", Label: "辅助：团队自行提出的只读任务自动执行"},
			kit.SelectOption{Value: "autonomous", Label: "自主：目标范围内子任务自动执行"},
		).OnChange(func(level string) {
			a.teamAction(func(ctx context.Context) error {
				return a.backend.service.UpdateTeamPolicy(ctx, teamengine.PolicyPatch{Autonomy: &level})
			})
		})
	} else if m.policy.Value() != autonomy && !a.team.busy {
		m.policy.SetValue(autonomy)
	}
	m.policy.SetDisabled(a.team.busy)
	return el.Div().W(el.Dp(252)).MaxW(el.Full).Child(m.policy.Render(cx))
}

func (a *app) teamPolicyChannelsContent(cx *el.Context) el.Element {
	root := el.Div().WFull().Gap(10).Child(el.Text("可在主会话中请团队创建主题。").TextSize(12).TextColor(theme.Muted))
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

func (a *app) openTeamWeb() {
	c, err := teamengine.New(a.backend.service.DataRoot()).Connection()
	if err != nil {
		a.fail(err)
		return
	}
	a.openConversationLink(c.URL())
}

func (a *app) teamServiceSettings(cx *el.Context) el.Element {
	root := el.Div().WFull().Gap(9)
	root.Child(el.Text("团队服务处理主会话、任务和审批。首次启动会从 GitHub 下载 v1.3.6 的源码，需要 Bun、Git 和 tar。").TextSize(13).LineHeight(1.45))
	root.Child(el.Text("任务遵循团队的仓库与权限设置，可能消耗模型额度。网页仅监听本机，已配对的手机也能交办任务。旧版任务只读，不会自动重跑。").TextSize(12).TextColor(theme.Muted).LineHeight(1.45))
	if a.backend == nil || a.backend.service == nil {
		return root
	}
	service := a.backend.service
	if a.team.err != "" {
		root.Child(a.teamSettingsErrorBanner())
	}
	row := el.Div().Row().Wrap().Items(el.Center).Gap(8)
	if msg := a.team.snapshot.EngineError; msg != "" {
		root.Child(el.Text(msg).TextColor(accessWarningColor()).TextSize(12))
	}
	if service.TeamEngineRunning() {
		row.Child(teamActionBtn("停止团队服务", func() { a.teamAction(service.StopTeamEngine) }, false).Loading(a.team.busy).Render(cx))
	} else if !a.team.snapshot.Connected {
		row.Child(teamActionBtn("安装并启动团队服务", func() { a.teamAction(service.StartTeamEngine) }, true).Loading(a.team.busy).Render(cx))
	}
	if a.team.snapshot.Connected {
		row.Child(teamActionBtn("团队管理", func() { a.openTeamConsole("home") }, true).Render(cx), teamActionBtn("打开本机网页", a.openTeamWeb, false).Render(cx))
		row.Child(a.team.manage.webTokenCopy.render(cx, "team-web-token", "复制网页登录令牌", func() string {
			c, err := teamengine.New(service.DataRoot()).Connection()
			if err != nil {
				a.fail(err)
				return ""
			}
			return c.Token
		}, true))
	}
	return root.Child(row)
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
