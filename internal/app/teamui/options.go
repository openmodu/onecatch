package teamui

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"github.com/dyike/keel/ui/el"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

var levels = []choice{{"onboarding", "谨慎 · 先确认提案"}, {"assisted", "辅助 · 自动执行只读任务"}, {"autonomous", "自主 · 自动执行提案"}}
var tools = []choice{{"claude", "Claude"}, {"codex", "Codex"}, {"codex,claude", "Codex → Claude"}, {"claude,codex", "Claude → Codex"}}

func names(values ...string) []choice {
	var opts []choice
	for _, v := range values {
		opts = append(opts, choice{v, v})
	}
	return opts
}
func (s *Console) options(list *el.DivEl, o *domain.Options) {
	switch s.page {
	case "members":
		for _, a := range o.Agents {
			list.Child(card(cmp.Or(a.Title, a.ID)+" · "+a.ID, a.About).Child(
				s.field("执行工具", strings.Join(a.CLIs, ","), a.ID+" · 左侧工具优先，失败时尝试下一项", setting("agent.clis", a.ID), tools...),
				s.field("自主等级", a.Autonomy, a.ID, setting("agent.autonomy", a.ID), levels...)))
		}
	case "policy":
		limit := "auto"
		if o.MaxParallel != nil {
			limit = strconv.Itoa(*o.MaxParallel)
		}
		list.Child(card("调度与裁决", "设置由团队服务执行，适用于这支团队。").Child(
			s.field("团队自主等级", o.Autonomy, "", setting("autonomy", ""), levels...),
			s.field("最大并发数", limit, "填写正整数，0 表示暂停，auto 表示自动分配", setting("parallel", "")),
			s.toggle("自动裁决", "", "judge", o.Judge),
			s.field("附件保留天数", strconv.Itoa(o.MediaDays), "超过期限后附件会被清理", setting("media", ""), names("7", "14", "30", "90")...)))
	case "routines":
		for _, rt := range o.Routines {
			list.Child(card(rt.Name+" · "+rt.Agent, rt.Desc).Child(
				s.toggle("启用例行任务", rt.Name, "routine.enabled", rt.Enabled),
				s.field("运行时间", rt.Every, rt.Name+" · 可填写 3h、hourly、daily 09:00、weekdays 09:00 或 weekly MON 09:00", setting("routine.every", rt.Name))))
		}
	case "fleet":
		if len(o.Hosts) == 0 {
			list.Child(note("还没有主机上报状态"))
		}
		for _, h := range o.Hosts {
			s.machine(list, h)
		}
		list.Child(link("更新全部主机", "由团队服务在主机空闲时更新", func() {
			s.formFor("确认更新全部主机", "这会通知所有主机更新和重启。已配置云端时，发布主机也会重新部署线上服务。", Request{Op: "fleet.update"}, false)
		}))
	case "github":
		list.Child(card("GitHub", "仓库使用 owner/repo 格式，每行一项。").Child(
			s.field("监控仓库", strings.Join(o.GitHub.Repos, "\n"), "每行填写一个仓库。清空将停止监控。", setting("github.repos", "")),
			s.field("默认合并方式", o.GitHub.Method, "", setting("github.method", ""), names("squash", "merge", "rebase")...),
			link("查看 Pull Requests", "", func() { s.section("prs") })))
	case "notify":
		n := o.Notifications
		box := card("提醒类型", "通知偏好由团队共享。手机在应用前台显示提醒。")
		if s.client.SystemNotice != nil {
			description := "关闭 · 点此允许系统通知"
			if s.client.SystemNotice() {
				description = "开启 · 应用运行时提醒，点此关闭"
			}
			box.Child(link("本机系统通知", description, s.client.ToggleNotice))
		}
		for _, k := range []choice{{"decision", "决策"}, {"menu", "菜单"}, {"proposals", "待批任务"}, {"login", "登录"}, {"result", "执行结果"}} {
			on, ok := n.Kinds[k.value]
			box.Child(s.toggle(k.label, k.value, "notify", !ok || on))
		}
		quiet := "off"
		if n.Quiet != nil {
			quiet = n.Quiet.Start + "-" + n.Quiet.End
		}
		box.Child(s.field("免打扰时段", quiet, "", setting("quiet", ""), choice{"off", "关闭"}, choice{"22:00-08:00", "22:00 – 08:00"}, choice{"23:00-07:00", "23:00 – 07:00"}, choice{"00:00-09:00", "00:00 – 09:00"}),
			s.field("时区", n.TZ, "使用 IANA 时区名称，如 Asia/Shanghai", setting("tz", "")))
		list.Child(box)
	case "commands":
		list.Child(link("新建快捷指令", "", func() {
			s.formFor("新建快捷指令", "填写命令名，空格后填写完整指令。", setting("command", ""), true)
		}))
		for _, c := range o.Commands {
			list.Child(card("/"+c.Name, c.Text).Child(link("插入主会话草稿", "", func() { s.client.Draft(c.Text) }),
				link("编辑指令", "", func() {
					q := setting("command", c.Name)
					q.Value, q.Previous = c.Text, c.Text
					s.formFor("编辑指令", "/"+c.Name, q, true)
				}),
				link("删除指令", "", func() {
					q := setting("command.remove", c.Name)
					q.Previous = c.Text
					s.formFor("确认删除 /"+c.Name, c.Text, q, false)
				})))
		}
	case "slack":
		s.integration(list, o.Slack, "Slack")
	case "discord":
		s.integration(list, o.Discord, "Discord")
	case "mcp":
		const help = "填写单个服务的 JSON。请用 \u0024{变量名} 引用密钥。stdio 命令将在主机上运行，请确认来源。"
		if s.client.Local {
			list.Child(link("添加 MCP 服务", "支持 HTTP 和 stdio", func() {
				q := setting("mcp.edit", "")
				q.Value = `{"name":"","type":"http","url":"https://","enabled":false}`
				s.formFor("添加 MCP 服务", help, q, true)
			}))
		} else {
			list.Child(note("在桌面端添加或编辑服务定义。这里可以开关已有服务。"))
		}
		for _, m := range o.MCP {
			box := card(m.Name, m.Type).Child(s.toggle("启用服务", m.Name, "mcp.enabled", m.Enabled))
			if s.client.Local {
				box.Child(link("编辑服务", "", func() {
					q := setting("mcp.edit", m.Name)
					q.Value, q.Previous = m.Definition, m.Definition
					s.formFor("编辑 "+m.Name, help, q, true)
				}),
					link("移除服务", "", func() {
						q := setting("mcp.remove", m.Name)
						q.Previous = m.Definition
						s.formFor("移除 "+m.Name, "会从团队配置中删除服务定义。", q, false)
					}))
			}
			list.Child(box)
		}
	}
}
func (s *Console) machine(list *el.DivEl, h domain.Machine) {
	state := "离线"
	if h.Seen != "" || h.OS != "" {
		state = "在线 · " + stamp(h.Seen)
	}
	if h.Primary {
		state = "主机 · " + state
	}
	box := card(h.Host, strings.TrimSpace(state+"  "+h.OS+" "+h.Arch+" "+h.Rev))
	box.Child(note(strings.Join(h.Caps, " · ")), note(h.Update.State+" "+h.Update.Detail),
		s.field("任务优先级", strconv.Itoa(h.Priority), h.Host+" · -99 至 99，数值高的机器优先接任务", setting("priority", h.Host)),
		s.field("主机标签", strings.Join(h.Tags, ", "), h.Host+" · 多个标签用逗号分隔", setting("tags", h.Host)))
	for _, cli := range []string{"claude", "codex"} {
		mode := "auto"
		opts := []choice{{"auto", "自动选择"}, {"oauth", "OAuth"}, {"api", "API"}}
		for _, acc := range h.Accounts {
			if acc.CLI != cli {
				continue
			}
			if acc.Mode != "" {
				mode = acc.Mode
			}
			desc := strings.TrimSpace(acc.CLI + " · " + cmp.Or(acc.Label, acc.Name) + " · " + acc.State + " " + acc.Model + " " + acc.Auth)
			if acc.Active {
				desc += " · 当前使用"
			}
			box.Child(note(desc))
			if acc.Name != "" {
				opts = append(opts, choice{acc.Name, cmp.Or(acc.Label, acc.Name)})
			}
		}
		box.Child(s.field(cli+" 登录方式", mode, h.Host+" · 下次运行生效", Request{Op: "fleet.auth", Action: cli, ID: h.Host}, opts...))
	}
	for _, t := range h.Running {
		box.Child(link("执行中 · "+t.ID, t.Title, func() { s.client.Task(t.ID) }))
	}
	for _, t := range h.Recent {
		box.Child(link(t.ID+" · "+t.State, t.Title, func() { s.client.Task(t.ID) }))
	}
	list.Child(box)
}
func (s *Console) integration(list *el.DivEl, v domain.Integration, title string) {
	key := strings.ToLower(title)
	r := v.Rules
	box := card(title+" · "+v.State, strings.TrimSpace(v.Team+" "+v.User+" "+v.Bot+" "+v.Error))
	box.Child(note(fmt.Sprintf("收到 %d · 已回复 %d · 待处理 %d", v.Received, v.Replied, v.Waiting)),
		s.toggle("启用 "+title, "", key+".enabled", r.Enabled),
		s.field("每日上限", strconv.Itoa(r.DailyLimit), "0 – 100", setting(key+".daily_limit", "")),
		s.field("签名", r.Signature, "最长 120 个字符", setting(key+".signature", "")),
		s.field("执行工具", strings.Join(r.CLI, ","), "", setting(key+".cli", ""), append([]choice{{"", "跟随负责人"}}, tools...)...))
	if key == "slack" {
		box.Child(s.field("允许的频道", strings.Join(r.Channels, ", "), "多个频道 ID 用逗号分隔", setting("slack.channels", "")),
			link("检查 Slack 连接", "", func() { s.load(Request{Op: "slack.check"}, true, false) }))
		for _, i := range v.Check.Items {
			box.Child(note(i.ID + " · " + i.Status + " " + i.Detail))
		}
	} else {
		box.Child(s.field("关键词", strings.Join(r.Keywords, ", "), "多个关键词用逗号分隔", setting("discord.keywords", "")))
		seen := map[string]bool{}
		for _, g := range v.Guilds {
			seen[g.ID] = true
			var channels, available []string
			for _, rule := range r.Guilds {
				if rule.ID == g.ID {
					channels = rule.Channels
				}
			}
			for _, ch := range g.Channels {
				available = append(available, ch.Name+"  "+ch.ID)
			}
			box.Child(s.field("频道 · "+g.Name, strings.Join(channels, ", "), "填写频道 ID，用逗号分隔\n"+strings.Join(available, "\n"), setting("discord.guild", g.ID)))
		}
		for _, g := range r.Guilds {
			if !seen[g.ID] {
				box.Child(s.field("频道 · "+cmp.Or(g.Name, g.ID), strings.Join(g.Channels, ", "), "填写频道 ID，用逗号分隔", setting("discord.guild", g.ID)))
			}
		}
	}
	list.Child(box)
}
