// Package teamcli connects to the team service used by the desktop, serve and team-daemon.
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
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/repo/localstore"
	"github.com/openmodu/onecatch/internal/service/desktop"
	"github.com/openmodu/onecatch/internal/service/teamengine"
)

const usage = `用法  onecatch team <命令> [--data-dir DIR] [选项]
  setup [--source 本地仓库] [--port 18787]   安装固定版本的团队服务
  start                       前台运行团队服务
  info | status | feed | tasks | channels | prs | hosts   查询团队服务
  send [--reply-to ID] [--channel 主题] 消息 [图片 ...]   发送给团队服务
  config [--autonomy onboarding|assisted|autonomous] [--max-active N] [--judge=false]
  pause | resume              暂停或恢复领取新任务
  assistant [--harness ID [--backup ID] | --auto]   查看或选择个人助手
  member list | member set --id ID (--harness ID [--backup ID] | --follow)
  routine list | routine set --name NAME [--every 2h] [--enabled=false]
  loop [--max 5] [--agent agy] [--repo owner/name] [--every 10m] 目标 [--until 验收条件]
  loop list | loop status|pause|resume|stop T-0001
  goal list | goal add --title 标题 [--prompt 内容] [--project ID] [--member ID] [--harness ID] [--host ID]
  run -- <服务命令> [参数 ...]   在同一数据目录使用团队服务 CLI`

type action func(context.Context, *desktop.Service) (any, error)

func Run(ctx context.Context, args []string, out, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(stderr, usage+"\n执行工具  "+strings.Join(domain.ToolIDs(), ", "))
		return flag.ErrHelp
	}
	cmd, args := args[0], args[1:]
	if cmd == "goal" && len(args) > 0 && args[0] == "loop" {
		cmd, args = "loop", args[1:]
	}
	if slices.Contains([]string{"setup", "start", "status", "info", "send", "feed", "tasks", "channels", "prs", "merge", "run", "settings", "assistant", "loop"}, cmd) {
		return runEngine(ctx, append([]string{cmd}, args...), out, stderr)
	}
	if cmd == "member" || cmd == "routine" || cmd == "goal" {
		if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
			fmt.Fprintln(stderr, usage+"\n执行工具  "+strings.Join(domain.ToolIDs(), ", "))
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

// Distinguish an omitted flag from explicit false or an empty value.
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
	case "config", "pause", "resume":
		var policy teamengine.PolicyPatch
		if cmd == "config" {
			policy.Autonomy = f.String("autonomy", "", "团队自主等级")
			policy.MaxActive = f.Int("max-active", 0, "并发上限")
			policy.Judge = f.Bool("judge", false, "启用团队裁决")
		}
		return func(ctx context.Context, s *desktop.Service) (any, error) {
			if cmd == "config" {
				policy.Autonomy = supplied(f, "autonomy", policy.Autonomy)
				policy.MaxActive = supplied(f, "max-active", policy.MaxActive)
				policy.Judge = supplied(f, "judge", policy.Judge)
				if policy != (teamengine.PolicyPatch{}) {
					if err := s.UpdateTeamPolicy(ctx, policy); err != nil {
						return nil, err
					}
				}
			} else if err := s.PauseTeam(ctx, cmd == "pause"); err != nil {
				return nil, err
			}
			st, err := snapshot(ctx, s)
			var limit *int
			if st.MaxActive > 0 || st.Paused {
				limit = &st.MaxActive
			}
			return map[string]any{"engine": st.Engine, "paused": st.Paused, "autonomy": st.Autonomy, "maxActive": limit, "judgeEnabled": st.JudgeEnabled, "memberCount": len(st.Members), "jobCount": len(st.Jobs)}, err
		}
	case "member list", "goal list":
		return func(ctx context.Context, s *desktop.Service) (any, error) {
			st, err := snapshot(ctx, s)
			if cmd == "member list" {
				return st.Members, err
			}
			return st.Jobs, err
		}
	case "member set":
		id := f.String("id", "", "团队成员")
		choices := strings.Join(domain.ToolIDs(), ", ")
		cli := f.String("harness", "", "首选工具 "+choices)
		backup := f.String("backup", "", "可选备用工具 "+choices)
		follow := f.Bool("follow", false, "跟随个人助手")
		return func(ctx context.Context, s *desktop.Service) (any, error) {
			st, err := snapshot(ctx, s)
			if err != nil {
				return nil, err
			}
			for _, m := range st.Members {
				if m.ID == *id {
					previous := m
					order, err := toolOrder(*cli, *backup, *follow)
					if err != nil {
						return nil, err
					}
					m.FollowsPersonal = *follow
					if *follow {
						order = st.Assistant
					}
					m.Harness, m.CLIs = "", order
					if len(order) > 0 {
						m.Harness = order[0]
					}
					return m, s.SaveTeamMemberIf(ctx, m, previous)
				}
			}
			return nil, fmt.Errorf("团队成员不存在 %q", *id)
		}
	case "routine set", "routine list":
		var name, every string
		var enabled bool
		if cmd == "routine set" {
			f.StringVar(&name, "name", "", "团队例行任务名称")
			f.StringVar(&every, "every", "", "运行间隔")
			f.BoolVar(&enabled, "enabled", false, "是否启用")
		}
		return func(ctx context.Context, s *desktop.Service) (any, error) {
			if cmd == "routine set" {
				if err := s.PatchTeamRoutine(ctx, name, every, supplied(f, "enabled", &enabled)); err != nil {
					return nil, err
				}
			}
			return s.TeamRoutines(ctx)
		}
	case "hosts":
		return func(ctx context.Context, s *desktop.Service) (any, error) { return s.TeamHosts(ctx) }
	case "goal add":
		var j domain.Job
		f.StringVar(&j.Title, "title", "", "目标名称")
		f.StringVar(&j.Prompt, "prompt", "", "任务说明")
		f.StringVar(&j.WorkspaceID, "project", domain.GeneralWorkspace, "本机项目 ID")
		f.StringVar(&j.Host, "host", "", "团队设备 ID")
		f.StringVar(&j.Requires, "requires", "", "设备要求")
		f.StringVar(&j.MemberID, "member", "lead", "团队成员 ID")
		f.StringVar(&j.Harness, "harness", "", "成员可用的 CLI")
		return func(ctx context.Context, s *desktop.Service) (any, error) { return s.CreateTeamGoal(ctx, j) }
	}
	return nil
}

func snapshot(ctx context.Context, s *desktop.Service) (domain.State, error) {
	st, err := s.TeamSnapshot(ctx)
	if err == nil && !st.Connected {
		if st.EngineError != "" {
			err = fmt.Errorf("%s", st.EngineError)
		} else {
			err = fmt.Errorf("请先运行 onecatch team setup 和 onecatch team start")
		}
	}
	return st, err
}

func toolOrder(primary, backup string, inherit bool) ([]string, error) {
	if inherit {
		if primary != "" || backup != "" {
			return nil, fmt.Errorf("自动选择或跟随助手时，不能同时指定首选和备用 Agent")
		}
		return []string{}, nil
	}
	order := []string{primary}
	if backup != "" {
		order = append(order, backup)
	}
	if !domain.ValidTools(order) {
		return nil, fmt.Errorf("请选择不同的首选和备用 Agent，可选 %s", strings.Join(domain.ToolIDs(), ", "))
	}
	return order, nil
}
