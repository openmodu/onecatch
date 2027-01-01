package teamui

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

type Request = domain.ConsoleRequest
type Result = domain.ConsoleResult
type Client struct {
	SystemNotice func() bool
	ToggleNotice func()
	Local        bool
	Call         func(context.Context, Request) (Result, error)
	Refresh      func()
	Editor       func(*el.Context, string, string, *string) el.Element
	Password     func(*el.Context, string, string, *string) el.Element
	Draft        func(string)
	Jobs         func() []domain.Job
	Task         func(string)
	Media        func(string)
}
type location struct {
	page          string
	request       Request
	filter, query string
	created       bool
	count         int
}
type Console struct {
	client Client
	location
	history                   []location
	cancel                    context.CancelFunc
	active                    context.Context
	data                      Result
	busy, background, pending bool
	message, err              string
	form                      *edit
}
type edit struct {
	title, detail string
	request       Request
	choices       []choice
	text, focus   bool
}
type choice struct{ value, label string }

const EditorID = "team-console-editor"
const Title = "团队管理"

var pages = []struct{ key, label, hint string }{
	{"prs", "Pull Requests", "查看检查、审查与合并队列"},
	{"loops", "目标 Loop", "设置验收条件，查看轮次、暂停或停止"},
	{"history", "任务历史", "按成员、任务编号、标题和状态查找"},
	{"library", "规则与记忆", "团队规则、成员档案、决策和报告"},
	{"channels", "主题频道", "编辑名称、目标和归档状态"},
	{"members", "个人助手与成员", "选择对话 Agent，设置成员工具和自主等级"},
	{"fleet", "团队主机", "已安装工具、运行状态、优先级和标签"},
	{"routines", "例行任务", "启用状态与运行时间"},
	{"policy", "运行设置", "自主等级、并发数、裁决与附件保留"},
	{"notify", "通知", "提醒类型、免打扰时段和时区"},
	{"commands", "快捷指令", "管理常用指令并插入对话草稿"},
	{"github", "GitHub", "监控仓库和默认合并方式"},
	{"slack", "Slack", "连接检查、频道和回复规则"},
	{"discord", "Discord", "社区频道、关键词和回复规则"},
	{"mcp", "MCP 服务", "工具服务器与启用状态"},
	{"keys", "团队密钥", "管理执行工具和集成使用的环境变量"},
}

func (s *Console) Close() {
	if s.cancel != nil {
		s.cancel()
	}
	*s = Console{}
}
func (s *Console) Open(client Client, page string) {
	s.Close()
	s.client = client
	s.location = location{page: "home"}
	if page != "" && page != "home" {
		s.section(page)
	}
}
func (s *Console) section(page string) {
	op := "settings"
	if page == "keys" {
		if !s.client.Local || s.client.Password == nil {
			return
		}
		op = "keys"
	}
	if page == "channels" {
		op = "channels"
	}
	if page == "prs" {
		op = "prs"
	}
	if page == "library" || page == "history" || page == "loops" {
		op = ""
	}
	s.push(page, Request{Op: op})
}
func (s *Console) push(page string, q Request) {
	s.history = append(s.history, s.location)
	s.goTo(location{page: page, request: q, count: 50})
}
func (s *Console) goTo(loc location) {
	if s.cancel != nil {
		s.cancel()
	}
	s.active, s.cancel = nil, nil
	s.busy, s.pending, s.background = false, false, false
	s.data = Result{}
	s.form = nil
	s.location = loc
	s.message, s.err = "", ""
	if loc.request.Op != "" {
		s.load(loc.request, false, false)
	}
}
func (s *Console) Back() bool {
	if s.form != nil {
		if !s.busy {
			s.form = nil
			s.err = ""
		}
		return true
	}
	n := len(s.history)
	if n == 0 {
		return false
	}
	prev := s.history[n-1]
	s.history = s.history[:n-1]
	s.goTo(prev)
	return true
}
func (s *Console) Changed() {
	if s.page != "prs" || s.form != nil {
		return
	}
	if s.busy || s.background {
		s.pending = true
		return
	}
	s.load(s.request, false, true)
}
func (s *Console) load(q Request, write, background bool) {
	if s.busy || s.client.Call == nil {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	s.background, s.busy = background, !background
	if !background {
		s.err, s.message = "", ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	s.active, s.cancel = ctx, cancel
	call, here := s.client.Call, s.request
	go func() {
		defer cancel()
		out, err := call(ctx, q)
		var saved string
		if write && err == nil {
			saved = out.Message
			if saved == "" {
				saved = "操作已提交"
			}
			if here.Op != "" {
				out, err = call(ctx, here)
			}
		}
		core.UpdateIf(func() bool {
			if s.active != ctx {
				return false
			}
			s.active, s.cancel = nil, nil
			s.busy, s.background = false, false
			if saved != "" {
				s.message = saved
				s.form = nil
				if s.client.Refresh != nil {
					s.client.Refresh()
				}
			}
			if s.pending {
				s.pending = false
				defer s.Changed()
			}
			if err != nil {
				if background {
					return false
				}
				s.err = err.Error()
				return true
			}
			if background && reflect.DeepEqual(s.data, out) {
				return false
			}
			s.data = out
			return true
		})
	}()
}

func heading(t string) el.Element {
	return el.Text(t).TextColor(theme.Text).TextSize(16).Medium().LineHeight(1.35)
}
func note(t string) el.Element {
	if t == "" {
		return nil
	}
	return el.Text(t).TextColor(theme.Muted).TextSize(13).LineHeight(1.48)
}
func card(title, detail string) *el.DivEl {
	return el.Div().WFull().P(15).Gap(10).Rounded(13).Bg(theme.Surface).Border(1, theme.Subtle).Child(heading(title), note(detail))
}
func link(label, detail string, fn func()) el.Element {
	return el.Div().WFull().Row().Items(el.Center).Gap(10).Name(label).OnClick(fn).Px(12).Py(10).MinH(el.Dp(46)).Bg(theme.Subtle).Rounded(9).Child(
		el.Div().Grow().W(el.Dp(0)).Gap(4).Child(el.Text(label).TextSize(14).Medium().TextColor(theme.Text), note(detail)),
		el.Text("›").TextSize(18).TextColor(theme.Muted))
}
func action(cx *el.Context, label string, fn func()) el.Element {
	return kit.Button(label, fn).Variant(kit.ButtonSecondary).Compact(true).Size(36).Render(cx)
}
func (s *Console) formFor(title, detail string, q Request, text bool, options ...choice) {
	if s.busy {
		return
	}
	s.form = &edit{title: title, detail: detail, request: q, text: text, focus: text, choices: options}
	s.err, s.message = "", ""
}
func choiceLabel(value string, options []choice) string {
	for _, o := range options {
		if o.value == value {
			return o.label
		}
	}
	if value == "" {
		return "未设置"
	}
	return value
}
func (s *Console) field(label, value, detail string, r Request, options ...choice) el.Element {
	r.Previous = value
	r.Value = value
	display := choiceLabel(value, options)
	return link(label, display, func() { s.formFor(label, detail, r, len(options) == 0, options...) })
}
func setting(action, id string) Request { return Request{Op: "set", Action: action, ID: id} }
func (s *Console) toggle(label, id, key string, on bool) el.Element {
	return s.field(label, fmt.Sprint(on), "", setting(key, id), choice{"true", "开启"}, choice{"false", "关闭"})
}
func (s *Console) editView(cx *el.Context) *el.DivEl {
	f := s.form
	box := card(f.title, f.detail)
	if f.text {
		id, editor := EditorID, s.client.Editor
		if f.request.Op == "key.put" {
			id, editor = "team-console-key", s.client.Password
		}
		if f.focus {
			cx.Focus(id)
			if _, ok := cx.InputSelection(id); ok {
				end := utf8.RuneCountInString(f.request.Value)
				cx.SelectInput(id, end, end)
				f.focus = false
			}
		}
		box.Child(editor(cx, id, f.title, &f.request.Value))
	}
	if f.request.Op == "set" && (f.request.Action == "personal.clis" || f.request.Action == "agent.clis" || f.request.Action == "slack.cli" || f.request.Action == "discord.cli") {
		s.toolPicker(box, f)
	}
	for _, v := range f.choices {
		selected := v.value == f.request.Value
		row := el.Div().WFull().Row().Gap(10).Items(el.Center).MinH(el.Dp(44)).Px(12).Rounded(8).Name(v.label).OnClick(func() {
			if !s.busy {
				f.request.Value = v.value
			}
		})
		if selected {
			row.Bg(theme.Subtle).Child(el.Text("✓").TextColor(theme.PrimaryText))
		}
		box.Child(row.Child(el.Text(v.label).TextColor(theme.Text).TextSize(14)))
	}
	label := "确认"
	if f.request.Op == "loop.start" {
		label = "开始执行"
	}
	if f.request.Op == "key.name" {
		label = "下一步"
	}
	if f.request.Op == "set" || f.request.Op == "key.put" {
		label = "保存"
	}
	if f.request.Op == "search" {
		label = "搜索"
	}
	box.Child(el.Div().Row().Gap(10).Child(
		action(cx, "返回", func() { s.Back() }),
		kit.Button(label, func() {
			if f.request.Op == "key.name" {
				name := strings.TrimSpace(f.request.Value)
				if name == "" {
					s.err = "请先填写名称"
					return
				}
				s.formFor("设置 "+name, "保存后本机不会回显密钥值。如已存在，请返回列表选择替换。", Request{Op: "key.put", ID: name}, true)
				return
			}
			if f.request.Op == "search" {
				s.query = strings.ToLower(strings.TrimSpace(f.request.Value))
				s.count = 50
				s.form = nil
				return
			}
			s.load(f.request, true, false)
		}).Loading(s.busy).Variant(kit.ButtonPrimary).Size(40).Render(cx)))
	if s.err != "" {
		box.Child(el.Text(s.err).TextColor(theme.DangerText).TextSize(13))
	}
	return box
}

func (s *Console) Render(cx *el.Context, top float32) el.Element {
	title := Title
	for _, p := range pages {
		if s.page == p.key {
			title = p.label
		}
	}
	switch s.page {
	case "files":
		title = s.request.ID
	case "file":
		title = "查看文件"
	case "pr":
		title = fmt.Sprintf("%s #%d", s.request.ID, s.request.Number)
	}
	name := "team-console/" + s.page
	if s.form != nil {
		name += "/edit"
	}
	list := el.Div().WFull().MaxW(el.Dp(810)).Gap(12)
	root := el.Div().ID(name).Grow().H(el.Dp(0)).ScrollY().Items(el.Center).Px(16).Pt(top).Pb(40).Child(list)
	if s.form != nil {
		list.Child(s.editView(cx))
		return root
	}
	bar := el.Div().WFull().Row().Items(el.Center).Gap(8)
	if len(s.history) > 0 {
		bar.Child(action(cx, "上一级", func() { s.Back() }))
	}
	bar.Child(el.Div().Grow().W(el.Dp(0)).Child(heading(title)))
	if s.request.Op != "" {
		bar.Child(action(cx, "刷新", func() { s.load(s.request, false, false) }))
	}
	if s.page != "home" {
		list.Child(bar)
	}
	if s.err != "" {
		list.Child(el.Text(s.err).TextSize(14).TextColor(theme.DangerText))
	}
	if s.message != "" {
		list.Child(note(s.message))
	}
	if s.busy {
		list.Child(note("正在加载…"))
		return root
	}
	switch s.page {
	case "home":
		icons := map[string]string{"loops": "refresh-cw", "history": "list-tree", "prs": "git-fork", "library": "book-open", "channels": "blocks", "members": "users-round", "fleet": "monitor", "routines": "clock", "policy": "sliders-horizontal", "notify": "message-square", "commands": "terminal", "github": "git-branch", "slack": "message-square", "discord": "users-round", "mcp": "wrench", "keys": "lock"}
		var group *el.DivEl
		for _, p := range pages {
			if p.key == "keys" && (!s.client.Local || s.client.Password == nil) {
				continue
			}
			if title := map[string]string{"prs": "协作", "members": "团队与运行", "notify": "个人偏好", "github": "集成"}[p.key]; title != "" {
				group = el.Div().WFull().Bg(theme.Surface).Rounded(13).Border(1, theme.Subtle).Px(14)
				list.Child(el.Div().WFull().Pt(4).Gap(7).Child(el.Text(title).TextColor(theme.Muted).TextSize(12).Medium(), group))
			} else {
				group.Child(el.Div().WFull().H(el.Dp(1)).Bg(theme.Subtle))
			}
			group.Child(el.Div().Name(p.label).WFull().Row().Gap(12).Items(el.Center).Py(11).OnClick(func() { s.section(p.key) }).Child(
				el.Div().Size(el.Dp(32)).NoShrink().Center().Rounded(9).Bg(theme.Subtle).Child(assets.Lucide(cx, icons[p.key], 17, theme.PrimaryText)),
				el.Div().Grow().W(el.Dp(0)).Gap(3).Child(el.Text(p.label).TextSize(14).Medium().TextColor(theme.Text), note(p.hint)),
				assets.Lucide(cx, "chevron-right", 15, theme.Muted)))
		}
	case "channels":
		list.Child(link("新建主题", "在主会话中向团队描述主题和目标", func() { s.client.Draft("请为团队创建一个新主题，目标是") }))
		for _, ch := range s.data.Channels {
			list.Child(card("# "+ch.Slug, "").Child(
				s.field("主题名称", ch.Name, "", Request{Op: "channel", ID: ch.Slug, Action: "name"}),
				s.field("工作目标", ch.Goal, "", Request{Op: "channel", ID: ch.Slug, Action: "goal"}),
				s.field("归档状态", fmt.Sprint(ch.Archived), "", Request{Op: "channel", ID: ch.Slug, Action: "archived"}, choice{"true", "已归档"}, choice{"false", "活跃"})))
		}
	case "library":
		for _, p := range []choice{{"policies/", "团队规则"}, {"memory/", "团队记忆"}, {"agents/", "成员档案"}, {"decisions/closed/", "已关闭的决定"}, {"reports/", "报告"}, {"reviews/", "审查记录"}} {
			list.Child(link(p.label, p.value, func() { s.push("files", Request{Op: "files", ID: p.value}) }))
		}
	case "files":
		s.search(cx, list)
		count := 0
		for _, file := range s.data.Files {
			if !s.match(file.Path) {
				continue
			}
			count++
			if count > s.count {
				break
			}
			list.Child(link(strings.TrimPrefix(file.Path, s.request.ID), fmt.Sprintf("%d B   %s", file.Size, stamp(file.Updated)), func() { s.push("file", Request{Op: "file", ID: file.Path}) }))
		}
		s.more(list, count)
	case "file":
		if f := s.data.File; f != nil {
			list.Child(card(f.Path, stamp(f.Updated)).Child(link("向团队提出修改", "写入主会话草稿，确认后发送", func() { s.client.Draft("请修改 " + f.Path + "，具体要求如下\n") }), prose(f.Content)))
		}
	case "keys":
		list.Child(note("本机团队服务管理密钥。此处仅显示名称和更新时间。"),
			link("添加密钥", "", func() {
				s.formFor("密钥名称", "填写环境变量名称，如 SLACK_BOT_TOKEN。", Request{Op: "key.name"}, true)
			}))
		for _, k := range s.data.Keys {
			list.Child(card(k.Name, stamp(k.Updated)).Child(
				link("替换密钥", "", func() {
					s.formFor("替换 "+k.Name, "保存后将覆盖原值。", Request{Op: "key.put", ID: k.Name, Previous: k.Updated}, true)
				}),
				link("删除密钥", "", func() {
					s.formFor("确认删除 "+k.Name, "依赖此密钥的成员和工具可能停止工作。", Request{Op: "key.remove", ID: k.Name, Previous: k.Updated}, false)
				})))
		}
	case "history":
		s.tasks(cx, list)
	case "loops":
		s.loops(list)
	case "prs":
		s.pulls(cx, list)
	case "pr":
		if p := s.data.Pull; p != nil {
			s.pull(list, *p)
		}
	default:
		if opts := s.data.Options; opts != nil {
			s.options(list, opts)
		}
	}
	return root
}
func prose(t string) el.Element {
	if t == "" {
		return nil
	}
	return el.Text(t).Selectable().TextSize(14).LineHeight(1.55).TextColor(theme.Text)
}
func stamp(t string) string {
	if at, err := time.Parse(time.RFC3339Nano, t); err == nil {
		return at.Local().Format("2006-01-02 15:04")
	}
	return t
}
func (s *Console) Search() {
	s.formFor("搜索内容", "", Request{Op: "search", Value: s.query}, true)
}
func (s *Console) search(cx *el.Context, list *el.DivEl) {
	row := el.Div().Row().Gap(8).Items(el.Center).Child(action(cx, "搜索", s.Search))
	if s.query != "" {
		row.Child(action(cx, "清除", func() { s.query = ""; s.count = 50 }), note(s.query))
	}
	list.Child(row)
}
func (s *Console) match(v string) bool {
	return s.query == "" || strings.Contains(strings.ToLower(v), s.query)
}
func (s *Console) more(list *el.DivEl, count int) {
	if count == 0 && s.err == "" {
		list.Child(note("暂无内容"))
	}
	if count > s.count {
		list.Child(link("显示更多", "", func() { s.count += 50 }))
	}
}
