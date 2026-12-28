// Package project manages projects and access settings in the shared store.
package project

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/openmodu/onecatch/internal/app/headless"
	"github.com/openmodu/onecatch/internal/domain/workspaces"
	"github.com/openmodu/onecatch/internal/repo/localstore"
	"github.com/openmodu/onecatch/internal/service/desktop"
)

func Run(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(stderr, "用法: onecatch project {add|edit|remove} [--data-dir DIR] PATH\n      onecatch project list [--data-dir DIR]")
		return flag.ErrHelp
	}
	switch args[0] {
	case "add", "edit", "remove", "list":
		return run(ctx, "project "+args[0], args[1:], in, out, stderr)
	default:
		return fmt.Errorf("未知项目命令 %q", args[0])
	}
}

func Config(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer) error {
	return run(ctx, "config", args, in, out, stderr)
}

func run(ctx context.Context, cmd string, args []string, in io.Reader, out, stderr io.Writer) error {
	flags := flag.NewFlagSet("onecatch "+cmd, flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("data-dir", "", "OneCatch 数据目录（默认 ~/.onecatch）")
	needsPath := cmd != "config" && cmd != "project list"
	flags.Usage = func() {
		usage := "用法: " + flags.Name() + " [--data-dir DIR]"
		if needsPath {
			usage += " PATH"
		}
		fmt.Fprintln(stderr, usage)
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if needsPath && (flags.NArg() != 1 || strings.TrimSpace(flags.Arg(0)) == "") || !needsPath && flags.NArg() != 0 {
		flags.Usage()
		return fmt.Errorf("参数错误")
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
	prompt := dialog{bufio.NewScanner(in), out}
	if cmd == "config" {
		return prompt.configure(ctx, service)
	}
	projects, err := service.ListWorkspaces(ctx)
	if err != nil {
		return err
	}
	if cmd == "project list" {
		w := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
		fmt.Fprintln(w, "项目\t权限\t路径")
		for _, p := range projects {
			path := p.Path
			if p.RemoteFS != nil {
				path = p.RemoteFS.Host + ":" + path
			}
			fmt.Fprintf(w, "%s\t%s\t%s\n", p.Name, accessLabel(p), path)
		}
		return w.Flush()
	}
	path, err := filepath.Abs(flags.Arg(0))
	if err != nil {
		return err
	}
	if resolved, e := filepath.EvalSymlinks(path); e == nil {
		path = resolved
	} else if cmd != "project remove" {
		return e
	}
	var existing workspaces.Workspace
	for _, p := range projects {
		if p.RemoteFS == nil && p.Path == path {
			existing = p
			break
		}
	}
	if existing.ID == "" && cmd != "project add" {
		return fmt.Errorf("未找到本地项目 %q", path)
	}
	if cmd == "project remove" {
		fmt.Fprintf(out, "从列表移除 %s，保留源码和历史记录。\n", path)
		ok, err := prompt.confirm("确认移除", false)
		if err != nil {
			return err
		}
		if !ok {
			fmt.Fprintln(out, "已取消")
			return nil
		}
		if err := service.RemoveWorkspace(ctx, existing.ID); err != nil {
			return err
		}
		fmt.Fprintln(out, "已移除项目", existing.Name)
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || strings.TrimSpace(path) != path {
		return fmt.Errorf("无效的项目目录 %q", path)
	}
	settings, err := service.GetSettings(ctx)
	if err != nil {
		return err
	}
	name, access := filepath.Base(path), "inherit"
	if existing.ID != "" {
		name = existing.Name
		if !existing.InheritSandbox {
			access = existing.DefaultSandbox
		}
		fmt.Fprintln(out, "项目已存在，本次更新权限。")
	}
	fmt.Fprintf(out, "项目 %s\n路径 %s\n数据目录 %s\n", name, path, service.DataRoot())
	choice, err := prompt.access("项目权限", access, settings.Security.AllowFullSandbox, settings.ProjectSandbox(false))
	if err != nil {
		return err
	}
	var saved workspaces.Workspace
	if existing.ID == "" {
		saved, err = service.AddWorkspace(ctx, desktop.AddWorkspaceInput{Path: path, Name: name, DefaultSandbox: choice})
	} else {
		saved, err = service.UpdateWorkspace(ctx, desktop.UpdateWorkspaceInput{ID: existing.ID, Path: path, Name: name, DefaultSandbox: choice})
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "已保存项目 %s，权限为 %s。\n", name, accessLabel(saved))
	return nil
}

func accessLabel(p workspaces.Workspace) string {
	if p.InheritSandbox {
		return "继承全局 (" + p.DefaultSandbox + ")"
	}
	return p.DefaultSandbox
}
