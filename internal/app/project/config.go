package project

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	accessui "github.com/openmodu/onecatch/internal/app/access"
	"github.com/openmodu/onecatch/internal/domain/harnesses"
	"github.com/openmodu/onecatch/internal/service/desktop"
)

type dialog struct {
	in  *bufio.Scanner
	out io.Writer
}

func (d dialog) ask(label, current string, options ...string) (string, error) {
	for {
		fmt.Fprintf(d.out, "%s [回车沿用 %s，q 取消] ", label, current)
		if !d.in.Scan() {
			if err := d.in.Err(); err != nil {
				return "", err
			}
			return "", fmt.Errorf("输入中断，未保存")
		}
		s := strings.ToLower(strings.TrimSpace(d.in.Text()))
		if s == "q" {
			return "", fmt.Errorf("已取消，未保存")
		}
		if s == "" {
			s = current
		}
		if slices.Contains(options, s) {
			return s, nil
		}
		fmt.Fprintln(d.out, "请输入可用的选项。")
	}
}

func yesNo(b bool) string {
	if b {
		return "y"
	}
	return "n"
}

func (d dialog) confirm(label string, current bool) (bool, error) {
	v, err := d.ask(label+" (y/n)", yesNo(current), "y", "yes", "n", "no")
	return v == "y" || v == "yes", err
}

func (d dialog) access(label, current string) (string, error) {
	choices := accessui.Options()
	var options []string
	fmt.Fprintln(d.out, label)
	for i, opt := range choices {
		fmt.Fprintf(d.out, "  %d  %s (%s)  %s\n", i+1, opt.Label, opt.Value, opt.Description)
		options = append(options, fmt.Sprint(i+1), opt.Value)
	}
	if !slices.Contains(options, current) {
		current = "workspace-write"
	}
	answer, err := d.ask("请选择编号或权限名", current, options...)
	if err != nil {
		return "", err
	}
	for i, opt := range choices {
		if answer == fmt.Sprint(i+1) {
			return opt.Value, nil
		}
	}
	return answer, nil
}

func (d dialog) configure(ctx context.Context, s *desktop.Service) error {
	cfg, err := s.GetSettings(ctx)
	if err != nil {
		return err
	}
	exec := cfg.Execution
	fmt.Fprintf(d.out, "全局配置 %s\n", s.DataRoot())
	exec.DefaultSandbox, err = d.access("默认访问权限", exec.DefaultSandbox)
	if err != nil {
		return err
	}
	agents := harnesses.IDs()
	exec.DefaultRuntime, err = d.ask("默认 Agent ("+strings.Join(agents, "/")+")", exec.DefaultRuntime, agents...)
	if err != nil {
		return err
	}
	if !cfg.HarnessEnabled(exec.DefaultRuntime) {
		fmt.Fprintln(d.out, "该 Agent 已停用，将回退到可用的 Agent。")
	}
	if exec == cfg.Execution {
		fmt.Fprintln(d.out, "配置未变化")
		return nil
	}
	if _, err := s.UpdateExecutionSettings(ctx, exec, cfg.Revision); err != nil {
		return err
	}
	fmt.Fprintln(d.out, "全局配置已保存。")
	return nil
}
