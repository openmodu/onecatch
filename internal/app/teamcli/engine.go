package teamcli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/repo/localstore"
	"github.com/openmodu/onecatch/internal/service/teamengine"
)

const engineUsage = `用法  onecatch team <命令> [--data-dir DIR]
  setup [--source 源码目录] [--port 18787]   从固定版本初始化团队服务
  start             前台运行，桌面和配对手机共用此服务
  info              显示本机接口地址与配置位置
  feed | status | tasks | prs | channels    查询正在运行的团队服务
  send [--reply-to ID] [--channel 主题] 消息 [图片路径 ...]
  loop [--max 5] [--agent agy] [--repo owner/name] [--every 10m] 目标 [--until 验收条件]
  loop list | loop status|pause|resume|stop T-0001
  merge --repo OWNER/REPO --number N --head 完整SHA [--method squash|merge|rebase]  提交用户合并请求
  run -- <服务子命令> [参数 ...]    使用同一数据目录运行 pr、cloud、guest 等命令

团队运行时按自己的配置执行命令，可能调用模型并消耗额度。首次 setup 从 GitHub 获取团队服务源码，指定 --source 可离线初始化。`

func runEngine(ctx context.Context, args []string, out, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(stderr, engineUsage)
		return flag.ErrHelp
	}
	op, params := args[0], args[1:]
	f := flag.NewFlagSet("team "+op, flag.ContinueOnError)
	f.SetOutput(stderr)
	root := f.String("data-dir", "", "OneCatch 数据目录")
	var source, reply, ch, primary, backup string
	var auto bool
	var port int
	var merge teamengine.MergeRequest
	switch op {
	case "loop":
		params = loopArgs(params)
		f.Usage = func() { fmt.Fprintln(stderr, engineUsage) }
	case "assistant":
		f.StringVar(&primary, "harness", "", "首选 Agent "+strings.Join(domain.ToolIDs(), ", "))
		f.StringVar(&backup, "backup", "", "备用 Agent")
		f.BoolVar(&auto, "auto", false, "恢复自动选择")
	case "merge":
		f.StringVar(&merge.Repo, "repo", "", "GitHub 仓库 OWNER/REPO")
		f.IntVar(&merge.Number, "number", 0, "PR 编号")
		f.StringVar(&merge.Head, "head", "", "用户已确认的 PR 头提交完整 SHA")
		f.StringVar(&merge.Method, "method", "", "squash、merge 或 rebase")
		f.StringVar(&merge.Base, "base", "", "已确认的目标分支")
	case "setup":
		f.StringVar(&source, "source", "", "本地团队服务 Git 仓库")
		f.IntVar(&port, "port", 18787, "本机端口")
	case "send":
		f.StringVar(&reply, "reply-to", "", "原任务或决定编号")
		f.StringVar(&ch, "channel", "", "主题")
	}
	if err := f.Parse(params); err != nil {
		return err
	}
	if op != "send" && op != "run" && op != "loop" && f.NArg() != 0 {
		return fmt.Errorf("多余参数 %q", f.Args())
	}
	paths, err := localstore.ResolvePaths(*root)
	if err != nil {
		return err
	}
	e := teamengine.New(paths.Root)
	if op == "setup" {
		if err = e.Setup(ctx, source, port); err != nil {
			return err
		}
		op = "info"
	}
	c, err := e.Connection()
	if err != nil {
		return err
	}
	switch op {
	case "loop":
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		result, err := c.Loop(ctx, strings.Join(f.Args(), " "))
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(result)
	case "assistant":
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if auto || primary != "" || backup != "" {
			order, err := toolOrder(primary, backup, auto)
			if err != nil {
				return err
			}
			q := domain.ConsoleRequest{Op: "set", Action: "personal.clis", Value: strings.Join(order, ",")}
			if _, err := c.Console(ctx, q, true); err != nil {
				return err
			}
		}
		cfg, err := c.Settings(ctx)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(map[string]any{"auto": len(cfg.Effective.Personal) == 0, "agents": cfg.Effective.Assistant})
	case "merge":
		ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		data, err := c.Merge(ctx, merge)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(data)
	case "info":
		return json.NewEncoder(out).Encode(map[string]string{"revision": teamengine.Revision, "url": c.URL(), "config": filepath.Join(e.Home, "data", "config.local.toml"), "start": "onecatch team start"})
	case "start":
		return e.Run(ctx, []string{"start"}, out, stderr)
	case "run":
		return e.Run(ctx, f.Args(), out, stderr)
	case "send":
		if f.NArg() < 1 {
			return fmt.Errorf("请输入消息")
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		event, err := c.Send(ctx, f.Arg(0), reply, ch, f.Args()[1:])
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(event)
	default:
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		data, err := c.View(ctx, op)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(data)
	}
}

// The service parses the same goal and control arguments as /loop in chat.
// Keep local options out of the prompt, even after a subcommand or task ID.
func loopArgs(args []string) []string {
	var local, words []string
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		switch {
		case arg == "--":
			words = append(words, args...)
			args = nil
		case arg == "--data-dir" || arg == "-data-dir":
			if len(args) == 0 {
				return []string{"--data-dir"} // flag reports the missing argument.
			}
			local = append(local, arg, args[0])
			args = args[1:]
		case strings.HasPrefix(arg, "--data-dir=") || strings.HasPrefix(arg, "-data-dir="), arg == "--help", arg == "-h":
			local = append(local, arg)
		default:
			words = append(words, arg)
		}
	}
	return append(append(local, "--"), words...)
}
