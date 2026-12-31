// Package teamcli configures the same local team used by serve and team-daemon.
package teamcli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/openmodu/onecatch/internal/app/headless"
	"github.com/openmodu/onecatch/internal/domain/harnesses"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/repo/localstore"
	"github.com/openmodu/onecatch/internal/service/desktop"
	"github.com/openmodu/onecatch/internal/service/nooproutines"
	teamuc "github.com/openmodu/onecatch/internal/usecase/team"
	"github.com/openmodu/onecatch/pkg/localfile"
)

const usage = `用法: onecatch team <命令> [--data-dir DIR] [选项]
  status                          查看调度状态和配置
  config                          查看或修改自主等级、并发、影子裁决和自动简报
  config (--global | --project ID) [--proactive] [--auto-pr]   设置全局默认或项目例外
  config --project ID --inherit-delivery   恢复跟随全局交付设置
  pause | resume                  暂停或恢复调度
  models --harness ID             查询服务器上的模型 ID
  member list                     列出成员、角色、Harness 和模型
  member add --id ID --name NAME --harness ID [--model MODEL] [--profile TEXT]
  member set --id ID [--harness ID] [--model MODEL] [--enabled=false]
  routine list                    列出例行任务和生效配置
  routine add --name NAME --prompt TEXT [--every "daily 09:00"] [--project ID]
  routine set --name NAME [--every 2h] [--harness ID] [--model MODEL] [--enabled=false]
  goal list | goal add --project ID --title TITLE --prompt TEXT [--member ID]
各命令支持 --help。输出为 JSON。使用 onecatch serve --pair 启动调度和手机连接。`

type action func(context.Context, *desktop.Service) (any, error)

func Run(ctx context.Context, args []string, out, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(stderr, usage)
		return flag.ErrHelp
	}
	cmd, args := args[0], args[1:]
	if cmd == "member" || cmd == "routine" || cmd == "goal" {
		if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
			fmt.Fprintln(stderr, usage)
			return flag.ErrHelp
		}
		cmd += " " + args[0]
		args = args[1:]
	}
	f := flag.NewFlagSet("onecatch team "+cmd, flag.ContinueOnError)
	f.SetOutput(stderr)
	root := f.String("data-dir", "", "OneCatch 数据目录（默认 ~/.onecatch）")
	run := command(f, cmd)
	if run == nil {
		return fmt.Errorf("未知团队命令 %q，请查看 onecatch team --help", cmd)
	}
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return fmt.Errorf("多余参数 %q，布尔开关请使用 --enabled=false 等写法", f.Arg(0))
	}
	store, err := localstore.OpenStore(*root)
	if err != nil {
		return err
	}
	service, err := headless.Open(ctx, store)
	if err != nil {
		return err
	}
	defer service.Close()
	result, err := run(ctx, service)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(result)
}

// Distinguish an omitted flag from explicit false or an empty model override.
func supplied[T any](f *flag.FlagSet, key string, value *T) *T {
	var result *T
	f.Visit(func(v *flag.Flag) {
		if v.Name == key {
			result = value
		}
	})
	return result
}

func command(f *flag.FlagSet, cmd string) action {
	switch cmd {
	case "config", "status", "pause", "resume":
		return policy(f, cmd)
	case "member add", "member set":
		return member(f, cmd == "member add")
	case "routine add", "routine set":
		return routine(f, cmd == "routine add")
	case "routine list":
		return func(ctx context.Context, s *desktop.Service) (any, error) { return s.TeamRoutines(ctx) }
	case "member list", "goal list":
		return func(ctx context.Context, s *desktop.Service) (any, error) {
			st, err := s.TeamSnapshot(ctx)
			if cmd == "member list" {
				return st.Members, err
			}
			return st.Jobs, err
		}
	case "models":
		h := f.String("harness", "", "Harness ID，如 codex、trae")
		return func(ctx context.Context, s *desktop.Service) (any, error) {
			cfg, err := s.GetSettings(ctx)
			if err != nil {
				return nil, err
			}
			if !harnesses.IsKnown(*h) {
				return nil, fmt.Errorf("请选择 --harness，支持 %s", strings.Join(harnesses.IDs(), ", "))
			}
			rt := cfg.Runtimes[*h]
			info, err := s.InspectHarnessConfiguration(ctx, *h, rt)
			if err != nil {
				return nil, err
			}
			return map[string]any{"harness": *h, "enabled": rt.Enabled, "defaultModel": rt.DefaultModel, "reportedModel": info.Model, "models": info.Models}, nil
		}
	case "goal add":
		var j domain.Job
		f.BoolVar(&j.Implementation, "implementation", false, "开发任务，自主模式完成后自动独立审查")
		f.StringVar(&j.Title, "title", "", "目标名称")
		f.StringVar(&j.Prompt, "prompt", "", "任务说明")
		f.StringVar(&j.WorkspaceID, "project", "", "onecatch project list 中的项目 ID")
		f.StringVar(&j.MemberID, "member", "lead", "执行成员 ID")
		f.StringVar(&j.Sandbox, "sandbox", "read-only", "read-only、workspace-write 或 full（完全访问）")
		f.StringVar(&j.WorkflowID, "policy", "team_lead", "team_lead、team_goal 或 single_agent")
		return func(ctx context.Context, s *desktop.Service) (any, error) {
			if j.MemberID == "" || !slices.Contains([]string{"team_lead", "team_goal", "single_agent"}, j.WorkflowID) {
				return nil, fmt.Errorf("请指定成员和有效的执行策略")
			}
			return s.CreateTeamGoal(ctx, j)
		}
	}
	return nil
}

func policy(f *flag.FlagSet, cmd string) action {
	var p teamuc.PolicyPatch
	if cmd == "config" {
		p.Autonomy = f.String("autonomy", "", "onboarding（谨慎）、assisted（辅助）或 autonomous（自主）")
		p.MaxActive = f.Int("max-active", 0, "并发上限 1–16")
		p.Judge = f.Bool("judge", false, "启用影子裁决")
		p.AutoBriefing = f.Bool("auto-briefing", false, "启用自动简报")
		f.BoolVar(&p.DeliveryGlobal, "global", false, "设置当前及今后本地项目的默认交付策略")
		f.BoolVar(&p.InheritDelivery, "inherit-delivery", false, "移除项目例外，恢复跟随全局")
		f.StringVar(&p.DeliveryProject, "project", "", "授权的本地项目 ID")
		p.Proactive = f.Bool("proactive", false, "允许闲时巡检主动派发一个有工作区写权限的修复任务")
		p.AutoPR = f.Bool("auto-pr", false, "允许独立工作树自动提交、推送、创建 GitHub PR 和跟踪 CI")
	}
	return func(ctx context.Context, s *desktop.Service) (any, error) {
		switch cmd {
		case "config":
			p.Autonomy = supplied(f, "autonomy", p.Autonomy)
			p.MaxActive = supplied(f, "max-active", p.MaxActive)
			p.Judge = supplied(f, "judge", p.Judge)
			p.AutoBriefing = supplied(f, "auto-briefing", p.AutoBriefing)
			p.Proactive = supplied(f, "proactive", p.Proactive)
			p.AutoPR = supplied(f, "auto-pr", p.AutoPR)
			if (p.Proactive != nil || p.AutoPR != nil) && p.DeliveryProject == "" && !p.DeliveryGlobal {
				return nil, fmt.Errorf("请用 --global 设置全局默认或用 --project 指定授权项目")
			}
			if p != (teamuc.PolicyPatch{}) {
				if err := s.UpdateTeamPolicy(ctx, p); err != nil {
					return nil, err
				}
			}
		case "pause", "resume":
			if err := s.PauseTeam(ctx, cmd == "pause"); err != nil {
				return nil, err
			}
		}
		st, err := s.TeamSnapshot(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"paused": st.Paused, "autonomy": st.Autonomy, "maxActive": st.MaxActive, "judgeEnabled": st.JudgeEnabled, "autoBriefing": st.AutoBriefing, "deliveryDefaults": st.DeliveryDefaults, "deliveryPolicies": st.DeliveryPolicies, "lastTickAt": st.LastTickAt, "memberCount": len(st.Members), "jobCount": len(st.Jobs)}, nil
	}
}

func member(f *flag.FlagSet, add bool) action {
	id := f.String("id", "", "成员 ID，如 lead、engineer、reviewer")
	name := f.String("name", "", "成员名称")
	profile := f.String("profile", "", "职责说明")
	h := f.String("harness", "", "Harness ID")
	model := f.String("model", "", "模型 ID，--model= 恢复默认")
	enabled := f.Bool("enabled", true, "是否启用")
	return func(ctx context.Context, s *desktop.Service) (any, error) {
		if !localfile.ValidID(*id) {
			return nil, fmt.Errorf("请指定有效的 --id")
		}
		st, err := s.TeamSnapshot(ctx)
		if err != nil {
			return nil, err
		}
		var previous domain.Member
		for _, m := range st.Members {
			if m.ID == *id {
				previous = m
				break
			}
		}
		if add && previous.ID != "" {
			return nil, fmt.Errorf("成员 %q 已存在，请使用 member set", *id)
		}
		if !add && previous.ID == "" {
			return nil, fmt.Errorf("成员 %q 不存在，请使用 member add", *id)
		}
		m := previous
		if add {
			m.ID = *id
			m.Enabled = true
		}
		if supplied(f, "name", name) != nil {
			m.Name = strings.TrimSpace(*name)
		}
		if supplied(f, "profile", profile) != nil {
			m.Profile = strings.TrimSpace(*profile)
		}
		if supplied(f, "enabled", enabled) != nil {
			m.Enabled = *enabled
		}
		if supplied(f, "harness", h) != nil && m.Harness != *h {
			m.Harness = *h
			m.Model = ""
		}
		if supplied(f, "model", model) != nil {
			m.Model = strings.TrimSpace(*model)
		}
		if !harnesses.IsKnown(m.Harness) || strings.ContainsAny(m.Model, "\r\n\x00") {
			return nil, fmt.Errorf("无效的 Harness 或模型，请使用 team models --harness ID 查询")
		}
		if m.Enabled {
			cfg, err := s.GetSettings(ctx)
			if err != nil {
				return nil, err
			}
			if !cfg.HarnessEnabled(m.Harness) {
				return nil, fmt.Errorf("Harness %q 未启用", m.Harness)
			}
		}
		if m != previous {
			if err := s.SaveTeamMemberIf(ctx, m, previous); err != nil {
				return nil, err
			}
		}
		return m, nil
	}
}

func routine(f *flag.FlagSet, add bool) action {
	var input nooproutines.CreateInput
	f.StringVar(&input.Name, "name", "", "例行任务名称")
	f.StringVar(&input.Harness, "harness", "", "Harness ID")
	f.StringVar(&input.Model, "model", "", "模型 ID，--model= 恢复默认")
	var enabled *bool
	f.StringVar(&input.Prompt, "prompt", "", "任务内容")
	f.StringVar(&input.WorkspaceID, "project", "", "本地项目 ID，新建时省略则在团队目录执行")
	if add {
		input.Every = domain.DailyMorning
	} else {
		enabled = f.Bool("enabled", false, "是否启用")
	}
	f.StringVar(&input.Every, "every", input.Every, "15m、30m、1h、2h、6h、1d、daily 09:00、weekdays 09:00 或 weekly MON 09:00")
	return func(ctx context.Context, s *desktop.Service) (any, error) {
		input.Name = strings.TrimSpace(input.Name)
		input.Model = strings.TrimSpace(input.Model)
		if input.Name == "" || strings.ContainsAny(input.Model, "\r\n\x00") || (supplied(f, "harness", &input.Harness) != nil && input.Harness == "") {
			return nil, fmt.Errorf("请检查任务名称、Harness 和模型")
		}
		if add {
			return s.CreateTeamRoutine(ctx, input)
		}
		p := nooproutines.RulePatch{
			Every: input.Every, Enabled: supplied(f, "enabled", enabled),
			Harness: input.Harness, Model: supplied(f, "model", &input.Model),
			Prompt: supplied(f, "prompt", &input.Prompt), WorkspaceID: supplied(f, "project", &input.WorkspaceID),
		}
		if err := s.UpdateTeamRoutine(ctx, input.Name, p); err != nil {
			return nil, err
		}
		return s.TeamRoutines(ctx)
	}
}
