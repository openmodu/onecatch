package project

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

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

func (d dialog) access(label, current string, full bool, inherit string) (string, error) {
	values := []string{"inherit", "read-only", "workspace-write", "full"}
	labels := []string{"继承全局设置 (" + inherit + ")", "只读", "工作区读写", "完全访问（可访问工作区外的文件）"}
	var options []string
	fmt.Fprintln(d.out, label)
	for i, value := range values {
		if i == 0 && inherit == "" || i == 3 && !full {
			continue
		}
		fmt.Fprintf(d.out, "  %d  %s (%s)\n", i, labels[i], value)
		options = append(options, fmt.Sprint(i), value)
	}
	if !slices.Contains(options, current) {
		current = "workspace-write"
	}
	answer, err := d.ask("请选择编号或权限名", current, options...)
	if err != nil {
		return "", err
	}
	for i, value := range values {
		if answer == fmt.Sprint(i) {
			return value, nil
		}
	}
	return answer, nil
}

func (d dialog) configure(ctx context.Context, s *desktop.Service) error {
	cfg, err := s.GetSettings(ctx)
	if err != nil {
		return err
	}
	sec, exec := cfg.Security, cfg.Execution
	fmt.Fprintf(d.out, "全局配置 %s\n默认项目权限 %s\n允许完全访问 %s\n完全访问二次确认 %s\n手机最高权限 %s\n默认 Agent %s\n", s.DataRoot(), exec.DefaultSandbox, yesNo(sec.AllowFullSandbox), yesNo(sec.ConfirmFullSandboxEveryRun), sec.PhoneSandbox, exec.DefaultRuntime)
	sec.AllowFullSandbox, err = d.confirm("允许完全访问", sec.AllowFullSandbox)
	if err != nil {
		return err
	}
	sec.ConfirmFullSandboxEveryRun, err = d.confirm("每次完全访问前确认", sec.ConfirmFullSandboxEveryRun)
	if err != nil {
		return err
	}
	exec.DefaultSandbox, err = d.access("默认项目权限（影响所有继承此设置的项目）", exec.DefaultSandbox, sec.AllowFullSandbox, "")
	if err != nil {
		return err
	}
	sec.PhoneSandbox, err = d.access("手机最高权限", sec.PhoneSandbox, sec.AllowFullSandbox, "")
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
	if sec == cfg.Security && exec == cfg.Execution {
		fmt.Fprintln(d.out, "配置未变化")
		return nil
	}
	if _, err := s.UpdateAccessSettings(ctx, exec, sec, cfg.Revision); err != nil {
		return err
	}
	fmt.Fprintln(d.out, "全局配置已保存。")
	return nil
}
