package teamengine

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
)

var (
	errControl = errors.New("无效的团队操作或设置值，请刷新后检查")
	errChanged = errors.New("此项已更新，请刷新后重试")
	repository = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	revision   = regexp.MustCompile(`^[a-fA-F0-9]{40}$`)
)
var readable = []string{"policies/", "memory/", "agents/", "decisions/closed/", "reports/", "reviews/"}

func readableFile(id string) bool {
	return path.Clean(id) == id && !strings.ContainsAny(id, "\\\x00") && !strings.Contains(id, "/.") && slices.ContainsFunc(readable, func(prefix string) bool { return strings.HasPrefix(id, prefix) })
}

// Console uses explicit hub operations. In particular, it never proxies a URL,
// the connection config or a caller-supplied settings patch. Credential changes
// are local only and never return values.
func (c Connection) Console(ctx context.Context, r domain.ConsoleRequest, local bool) (out domain.ConsoleResult, err error) {
	if len(r.Value) > 64<<10 || len(r.ID) > 1024 {
		return out, errControl
	}
	switch r.Op {
	case "loop.start":
		goal := strings.TrimSpace(r.Value)
		if goal == "" {
			return out, errors.New("请填写目标和验收条件")
		}
		result, err := c.Loop(ctx, "start "+goal)
		out.Message = result.Text
		return out, err
	case "loop":
		if !domain.IsHubTask(r.ID) || !slices.Contains([]string{"pause", "resume", "stop"}, r.Action) {
			return out, errControl
		}
		result, err := c.Loop(ctx, r.Action+" "+r.ID)
		out.Message = result.Text
		return out, err
	case "keys", "key.put", "key.remove":
		if !local {
			return out, errControl
		}
		return c.localKeys(ctx, r)
	case "channel.feed":
		if r.ID == "" {
			return out, errControl
		}
		var v struct{ Events []Event }
		if err = c.request(ctx, "channels/feed?slug="+url.QueryEscape(r.ID), "", nil, &v); err != nil {
			return out, err
		}
		var state domain.State
		projectEvents(&state, v.Events, nil, nil, time.Time{}, nil)
		for _, ev := range state.Feed {
			if ev.Topic != "" && ev.Topic != r.ID {
				continue
			}
			ev.Channels = []string{r.ID}
			out.Feed = append(out.Feed, ev)
		}
	case "channels", "channel":
		var v struct {
			Channels []struct {
				Slug, Name, Goal string
				Archived         bool
			}
		}
		if err = c.request(ctx, "channels", "", nil, &v); err != nil {
			return out, err
		}
		for _, ch := range v.Channels {
			if r.Op == "channels" {
				out.Channels = append(out.Channels, domain.Channel{Slug: ch.Slug, Name: ch.Name, Goal: ch.Goal, Archived: ch.Archived})
				continue
			}
			if r.ID != ch.Slug {
				continue
			}
			var value any = strings.TrimSpace(r.Value)
			old := ""
			switch r.Action {
			case "name":
				old = ch.Name
				if value == "" {
					return out, errControl
				}
			case "goal":
				old = ch.Goal
			case "archived":
				old = strconv.FormatBool(ch.Archived)
				if r.Value != "true" && r.Value != "false" {
					return out, errControl
				}
				value = r.Value == "true"
			default:
				return out, errControl
			}
			if old != r.Previous {
				return out, errChanged
			}
			var response struct{ OK bool }
			err = c.post(ctx, "channels", fields{"slug": r.ID, r.Action: value}, &response)
			if err == nil && !response.OK {
				return out, errControl
			}
			return out, err
		}
		if r.Op == "channel" {
			return out, errChanged
		}
	case "files":
		if !slices.Contains(readable, r.ID) {
			return out, errControl
		}
		var v struct{ Files []domain.TeamFile }
		err = c.request(ctx, "files/list?prefix="+url.QueryEscape(r.ID), "", nil, &v)
		for _, f := range v.Files {
			if strings.HasPrefix(f.Path, r.ID) && readableFile(f.Path) {
				out.Files = append(out.Files, f)
			}
		}
	case "file":
		if !readableFile(r.ID) {
			return out, errControl
		}
		var v domain.TeamFile
		err = c.request(ctx, "files/read?path="+url.QueryEscape(r.ID), "", nil, &v)
		if err == nil && v.Path != r.ID {
			return out, errControl
		}
		out.File = &v
	case "prs", "prs.refresh":
		out.Pulls = &domain.Pulls{}
		if r.Op == "prs" {
			err = c.request(ctx, "prs", "", nil, out.Pulls)
		} else {
			if r.ID != "" && !repository.MatchString(r.ID) {
				return out, errControl
			}
			err = c.post(ctx, "prs/refresh", map[string]any{"force": true, "repo": r.ID}, out.Pulls)
		}
	case "pr", "pr.action", "pr.merge", "pr.review", "pr.title":
		return c.pull(ctx, r)
	case "settings":
		return c.consoleSettings(ctx, local)
	case "fleet.update", "slack.check":
		endpoint := "slack/check"
		if r.Op == "fleet.update" {
			endpoint = "fleet/update"
		}
		var reply struct {
			OK     bool
			Result string
			Check  struct {
				Items []struct{ ID, Status, Detail, Code string }
			}
		}
		if err = c.post(ctx, endpoint, fields{}, &reply); err != nil {
			return out, err
		}
		if !reply.OK || r.Op == "fleet.update" && reply.Result != "ok" {
			return out, errors.New("团队服务未能完成此操作")
		}
		out.Message = "操作已提交"
		if r.Op == "slack.check" {
			var lines []string
			for _, i := range reply.Check.Items {
				lines = append(lines, strings.TrimSpace(i.ID+" · "+i.Status+" "+i.Detail+" "+i.Code))
			}
			out.Message = strings.Join(lines, "\n")
		}
	case "set":
		cfg, e := c.Settings(ctx)
		if e != nil {
			return out, e
		}
		patch, e := cfg.patch(r, local)
		if e != nil {
			return out, e
		}
		err = c.SaveSettings(ctx, patch)
		out.Message = "已保存"
	default:
		return out, errControl
	}
	return out, err
}

func (c Connection) consoleSettings(ctx context.Context, local bool) (domain.ConsoleResult, error) {
	cfg, err := c.Settings(ctx)
	if err != nil {
		return domain.ConsoleResult{}, err
	}
	opts := cfg.Effective
	opts.Judge = cfg.Current.Judge.Enabled == nil || *cfg.Current.Judge.Enabled
	opts.Notifications = cfg.Current.Notify
	opts.Commands = cfg.Current.Commands
	opts.MCP = nil
	for _, raw := range cfg.Current.MCP {
		var server mcp
		if err := json.Unmarshal(raw, &server); err != nil {
			return domain.ConsoleResult{}, errControl
		}
		item := domain.MCPService{Name: server.Name, Type: server.Type, Enabled: server.Enabled == nil || *server.Enabled}
		if local {
			item.Definition = string(raw)
		}
		opts.MCP = append(opts.MCP, item)
	}
	var online struct{ Hosts []domain.Machine }
	if err := c.request(ctx, "status", "", nil, &online); err != nil {
		return domain.ConsoleResult{}, err
	}
	for _, h := range online.Hosts {
		idx := slices.IndexFunc(opts.Hosts, func(v domain.Machine) bool { return v.Host == h.Host })
		if idx < 0 {
			opts.Hosts = append(opts.Hosts, h)
			continue
		}
		v := opts.Hosts[idx]
		h.Tags, h.Priority, h.Primary = v.Tags, v.Priority, h.Primary || v.Primary
		if h.Caps == nil {
			h.Caps = v.Caps
		}
		opts.Hosts[idx] = h
	}
	return domain.ConsoleResult{Options: &opts}, nil
}

func (c Connection) pull(ctx context.Context, r domain.ConsoleRequest) (out domain.ConsoleResult, err error) {
	if !repository.MatchString(r.ID) || r.Number < 1 {
		return out, errControl
	}
	b := map[string]any{"repo": r.ID, "number": r.Number}
	if r.Op == "pr" {
		var reply struct {
			OK   bool
			Item domain.PullRequest
		}
		if err = c.post(ctx, "prs/detail", b, &reply); err != nil {
			return out, err
		}
		if !reply.OK || reply.Item.Number != r.Number || !strings.EqualFold(reply.Item.Repo, r.ID) {
			return out, errControl
		}
		out.Pull = &reply.Item
		return out, nil
	}
	if !revision.MatchString(r.Head) || r.Base == "" {
		return out, errControl
	}
	var snap domain.Pulls
	if err = c.request(ctx, "prs", "", nil, &snap); err != nil {
		return out, err
	}
	idx := slices.IndexFunc(snap.Items, func(p domain.PullRequest) bool { return p.Repo == r.ID && p.Number == r.Number })
	if idx < 0 {
		return out, errChanged
	}
	p := snap.Items[idx]
	if p.HeadSha != r.Head || p.BaseRef != r.Base || p.Seen() != r.Ledger {
		return out, errChanged
	}
	opID := rand.Text()
	b["opId"] = opID
	var reply struct {
		OK              bool
		Message, TaskID string
	}
	endpoint := ""
	switch r.Op {
	case "pr.merge":
		if !slices.Contains(p.AllowedMethods, r.Action) || p.IsDraft {
			return out, errControl
		}
		raw, e := c.Merge(ctx, MergeRequest{Repo: r.ID, Number: r.Number, Head: r.Head, Base: r.Base, Method: r.Action, Ledger: &r.Ledger, OpID: opID})
		if e != nil {
			return out, e
		}
		err = json.Unmarshal(raw, &reply)
	case "pr.title":
		if strings.TrimSpace(r.Value) == "" || p.Title != r.Previous {
			return out, errChanged
		}
		b["title"] = r.Value
		endpoint = "prs/title"
	case "pr.review":
		if !slices.Contains([]string{"approved", "changes_requested"}, r.Action) {
			return out, errControl
		}
		b["status"], b["reason"] = r.Action, r.Value
		endpoint = "prs/override"
	case "pr.action":
		if !slices.Contains([]string{"review", "fix_ci", "resolve_conflict", "resolve_conflict_and_merge", "followup_stale", "fix_review", "write_review", "custom", "cancel_merge"}, r.Action) {
			return out, errControl
		}
		if r.Action == "custom" && strings.TrimSpace(r.Value) == "" {
			return out, errControl
		}
		b["action"], b["note"], b["headSha"], b["baseRef"], b["ledgerSeen"] = r.Action, r.Value, r.Head, r.Base, r.Ledger
		endpoint = "prs/action"
	default:
		return out, errControl
	}
	if endpoint != "" {
		err = c.post(ctx, endpoint, b, &reply)
	}
	if err != nil {
		return out, err
	}
	if !reply.OK {
		return out, errors.New("团队服务未接受此 PR 操作")
	}
	out.Message = strings.TrimSpace(reply.Message + " " + reply.TaskID)
	return out, nil
}

var (
	hostID = regexp.MustCompile(`^[\w.-]{1,64}$`)
	levels = []string{"assisted", "onboarding", "autonomous"}
)

func words(s string) []string {
	list := []string{}
	for _, w := range strings.FieldsFunc(s, func(c rune) bool { return c == ',' || c == '，' || c == '\n' || c == ' ' }) {
		if !slices.Contains(list, w) {
			list = append(list, w)
		}
	}
	return list
}

type fields = map[string]any

func toolChange(r domain.ConsoleRequest, previous []string) ([]string, error) {
	old := strings.Join(previous, ",")
	if old == "" {
		old = "auto"
	}
	if r.Previous != "" && old != r.Previous {
		return nil, errChanged
	}
	if r.Value == "" {
		return []string{}, nil
	}
	order := strings.Split(r.Value, ",")
	if !domain.ValidTools(order) {
		return nil, errControl
	}
	return order, nil
}

func (cfg Settings) patch(r domain.ConsoleRequest, local bool) (fields, error) {
	v, id := strings.TrimSpace(r.Value), r.ID
	n, nerr := strconv.Atoi(v)
	on := v == "true"
	switch r.Action {
	case "judge", "routine.enabled", "notify", "slack.enabled", "discord.enabled", "mcp.enabled":
		if !on && v != "false" {
			return nil, errControl
		}
	}
	e := cfg.Effective
	switch r.Action {
	case "personal.clis":
		order, err := toolChange(r, e.Personal)
		if err != nil {
			return nil, err
		}
		return fields{"clis": fields{"personal": order}}, nil
	case "agent.clis", "agent.autonomy":
		idx := slices.IndexFunc(e.Agents, func(a domain.AgentOptions) bool { return a.ID == id })
		if idx < 0 {
			return nil, errControl
		}
		if r.Action == "agent.autonomy" {
			if !slices.Contains(levels, v) {
				return nil, errControl
			}
			return fields{"autonomy": fields{"agents": fields{id: v}}}, nil
		}
		prev := e.Agents[idx].CLIs
		if e.Agents[idx].FollowsPersonal {
			prev = nil
		}
		order, err := toolChange(r, prev)
		if err != nil {
			return nil, err
		}
		return fields{"clis": fields{"agents": fields{id: order}}}, nil
	case "autonomy":
		if !slices.Contains(levels, v) {
			return nil, errControl
		}
		return fields{"autonomy": fields{"level": v}}, nil
	case "judge":
		return fields{"judge": fields{"enabled": on}}, nil
	case "parallel":
		if v == "auto" {
			return fields{"host": fields{"max_parallel": nil}}, nil
		}
		if nerr != nil || n < 0 || n > 1024 {
			return nil, errControl
		}
		return fields{"host": fields{"max_parallel": n}}, nil
	case "media":
		if !slices.Contains([]int{7, 14, 30, 90}, n) {
			return nil, errControl
		}
		return fields{"media_days": n}, nil
	case "routine.enabled", "routine.every":
		if !slices.ContainsFunc(e.Routines, func(rt Routine) bool { return rt.Name == id }) {
			return nil, errControl
		}
		p := fields{"enabled": on}
		if r.Action == "routine.every" {
			if err := ValidateEvery(v); err != nil {
				return nil, err
			}
			p = fields{"every": v}
		}
		return fields{"routines": fields{id: p}}, nil
	case "priority", "tags":
		if !hostID.MatchString(id) || !slices.ContainsFunc(e.Hosts, func(h domain.Machine) bool { return h.Host == id }) {
			return nil, errControl
		}
		if r.Action == "priority" {
			if nerr != nil || n < -99 || n > 99 {
				return nil, errors.New("优先级应在 -99 到 99 之间")
			}
			return fields{"fleet": fields{"host_priority": fields{id: n}}}, nil
		}
		tags := words(v)
		if len(tags) > 20 {
			return nil, errControl
		}
		for _, tag := range tags {
			if regexp.MustCompile(`^-?(host|os|arch|cli):`).MatchString(tag) {
				return nil, errors.New("系统标签由主机上报")
			}
		}
		return fields{"fleet": fields{"host_tags": fields{id: tags}}}, nil
	case "github.repos":
		repos := words(v)
		for _, repo := range repos {
			if !repository.MatchString(repo) {
				return nil, errors.New("仓库请使用 owner/repo 格式")
			}
		}
		return fields{"github": fields{"repos": repos}}, nil
	case "github.method":
		if !slices.Contains([]string{"squash", "merge", "rebase"}, v) {
			return nil, errControl
		}
		return fields{"github": fields{"default_merge_method": v}}, nil
	case "notify":
		if !slices.Contains([]string{"decision", "menu", "proposals", "result"}, id) {
			return nil, errControl
		}
		return fields{"notify_prefs": fields{"kinds": fields{id: on}}}, nil
	case "quiet":
		var hours *domain.QuietHours
		if v != "off" {
			a, b, ok := strings.Cut(v, "-")
			if !ok || len(a) != 5 || len(b) != 5 {
				return nil, errControl
			}
			if _, err := time.Parse("15:04", a); err != nil {
				return nil, errControl
			}
			if _, err := time.Parse("15:04", b); err != nil {
				return nil, errControl
			}
			hours = &domain.QuietHours{Start: a, End: b}
		}
		return fields{"notify_prefs": fields{"quiet_hours": hours}}, nil
	case "tz":
		if v == "" || v == "Local" {
			return nil, errControl
		}
		if _, err := time.LoadLocation(v); err != nil {
			return nil, errors.New("请填写有效的时区，如 Asia/Shanghai")
		}
		return fields{"notify_prefs": fields{"tz": v}}, nil
	case "mcp.enabled", "mcp.edit", "mcp.remove":
		return cfg.mcpPatch(r, local)
	case "command", "command.remove":
		list := slices.Clone(cfg.Current.Commands)
		idx := slices.IndexFunc(list, func(c domain.Shortcut) bool { return c.Name == id })
		if idx >= 0 && list[idx].Text != r.Previous {
			return nil, errChanged
		}
		if r.Action == "command.remove" {
			if idx < 0 {
				return nil, errChanged
			}
			list = slices.Delete(list, idx, idx+1)
		} else if idx >= 0 {
			if v == "" {
				return nil, errControl
			}
			list[idx].Text = v
		} else {
			name, text, ok := strings.Cut(v, " ")
			if strings.EqualFold(name, "loop") {
				return nil, errors.New("/loop 是内置的目标循环命令，请使用其他名称")
			}
			if !ok || name == "" || id != "" || strings.ContainsAny(name, "/\\\n") || strings.TrimSpace(text) == "" || slices.ContainsFunc(list, func(c domain.Shortcut) bool { return c.Name == name }) {
				return nil, errors.New("请输入未使用的命令名，空格后填写指令")
			}
			list = append(list, domain.Shortcut{Name: name, Text: strings.TrimSpace(text)})
		}
		return fields{"commands": list}, nil
	}
	name, key, _ := strings.Cut(r.Action, ".")
	if name != "slack" && name != "discord" {
		return nil, errControl
	}
	var val any
	switch key {
	case "enabled":
		val = on
	case "signature":
		if len([]rune(v)) > 120 {
			return nil, errControl
		}
		val = v
	case "daily_limit":
		if nerr != nil || n < 0 || n > 100 {
			return nil, errControl
		}
		val = n
	case "cli":
		if v != "" && !domain.ValidTools(strings.Split(v, ",")) {
			return nil, errControl
		}
		val = words(v)
	case "channels":
		if name != "slack" {
			return nil, errControl
		}
		channels := words(strings.ToUpper(v))
		for _, ch := range channels {
			if !regexp.MustCompile(`^[CGD][A-Z0-9]{6,14}$`).MatchString(ch) {
				return nil, errControl
			}
		}
		val = channels
	case "keywords":
		if name != "discord" {
			return nil, errControl
		}
		val = words(v)
	case "guild":
		if name != "discord" || !regexp.MustCompile(`^\d{5,25}$`).MatchString(id) {
			return nil, errControl
		}
		list := slices.Clone(e.Discord.Rules.Guilds)
		idx := slices.IndexFunc(list, func(g domain.Guild) bool { return g.ID == id })
		if idx < 0 {
			i := slices.IndexFunc(e.Discord.Guilds, func(g struct {
				ID, Name string
				Channels []struct{ ID, Name string }
			}) bool {
				return g.ID == id
			})
			if i < 0 {
				return nil, errControl
			}
			idx = len(list)
			list = append(list, domain.Guild{ID: id, Name: e.Discord.Guilds[i].Name})
		}
		list[idx].Channels = words(v)
		for _, ch := range list[idx].Channels {
			if !regexp.MustCompile(`^\d{5,25}$`).MatchString(ch) {
				return nil, errControl
			}
		}
		if len(list[idx].Channels) == 0 {
			list = slices.Delete(list, idx, idx+1)
		}
		key, val = "guilds", list
	default:
		return nil, errControl
	}
	return fields{name: fields{key: val}}, nil
}

type mcp struct {
	Name    string            `json:"name"`
	Type    string            `json:"type"`
	Enabled *bool             `json:"enabled,omitempty"`
	URL     string            `json:"url,omitempty"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

var mcpVar = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*\}`)
var mcpSensitive = regexp.MustCompile(`(?i)\b(gh[pousr]_[A-Za-z0-9]{20,}|github_pat_\w{20,}|sk-[A-Za-z0-9_-]{16,}|xox[abprs]-[\w-]{10,}|AKIA[0-9A-Z]{16}|AIza[\w-]{30,}|glpat-[\w-]{16,})\b|^(Bearer|Basic|token)\s+\S{12,}$|^[A-Za-z0-9+/_=.-]{32,}$`)

func (cfg Settings) mcpPatch(r domain.ConsoleRequest, local bool) (fields, error) {
	// A stdio definition starts a process on the host. Only the local settings
	// editor can add or change definitions. Phones may switch existing entries.
	if !local && r.Action != "mcp.enabled" {
		return nil, errControl
	}
	var all []mcp
	found := false
	decode := func(raw []byte) (mcp, error) {
		var s mcp
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if !json.Valid(raw) || dec.Decode(&s) != nil {
			return s, errors.New("请检查 MCP 服务 JSON")
		}
		return s, nil
	}
	for _, raw := range cfg.Current.MCP {
		s, err := decode(raw)
		if err != nil {
			return nil, err
		}
		if s.Name == r.ID {
			found = true
			if r.Action == "mcp.enabled" {
				on := r.Value == "true"
				s.Enabled = &on
			} else {
				if string(raw) != r.Previous {
					return nil, errChanged
				}
				continue
			}
		}
		all = append(all, s)
	}
	if !found && (r.ID != "" || r.Action != "mcp.edit") {
		return nil, errChanged
	}
	if r.Action == "mcp.edit" {
		s, err := decode([]byte(r.Value))
		if err != nil {
			return nil, err
		}
		all = append(all, s)
	}
	names := map[string]bool{}
	for _, s := range all {
		if names[s.Name] || !regexp.MustCompile(`^[A-Za-z0-9][\w-]{0,39}$`).MatchString(s.Name) {
			return nil, errors.New("MCP 服务名无效或重复")
		}
		names[s.Name] = true
		switch s.Type {
		case "http":
			u, err := url.Parse(s.URL)
			if err != nil || u.User != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" || strings.ContainsAny(s.URL, " \r\n") {
				return nil, errControl
			}
		case "stdio":
			if strings.TrimSpace(s.Command) == "" {
				return nil, errControl
			}
		default:
			return nil, errControl
		}
		values := append(slices.Clone(s.Args), s.URL)
		for _, env := range []map[string]string{s.Env, s.Headers} {
			for _, v := range env {
				values = append(values, v)
			}
		}
		for _, v := range values {
			if mcpSensitive.MatchString(strings.TrimSpace(mcpVar.ReplaceAllString(v, ""))) {
				return nil, fmt.Errorf("%s 请用环境变量引用密钥", s.Name)
			}
		}
	}
	if all == nil {
		all = []mcp{}
	}
	return fields{"mcp_servers": all}, nil
}
