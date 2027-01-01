// Package teamengine runs the pinned service shared by all team clients.
package teamengine

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/openmodu/onecatch/internal/repo/workspacelock"
	"github.com/openmodu/onecatch/pkg/localfile"
)

const Revision = "64c66cf251202c676e61d1a1be79bad834735825"
const releaseTag = "v1.3.6"

type Engine struct{ Home string }

func (e Engine) code() string   { return filepath.Join(e.Home, "code-"+Revision) }
func (e Engine) data() string   { return filepath.Join(e.Home, "data") }
func (e Engine) config() string { return filepath.Join(e.Home, "connection.json") }

func (e Engine) lock(ctx context.Context) (func() error, error) {
	if err := os.MkdirAll(e.Home, 0700); err != nil {
		return nil, err
	}
	id := "hub"
	if name, ok := strings.CutSuffix(filepath.Base(e.Home), "-engine"); ok {
		// Share the lock with a still-running installation of an earlier client.
		id = name
	}
	return workspacelock.New(filepath.Join(e.Home, "locks")).Acquire(ctx, id, e.Home, id)
}

// Export only committed files. Never run a checkout's modified CLI, git
// hooks, or self-updater. Keep LICENSE with the installed sources.
func (e Engine) installCode(ctx context.Context, source string) error {
	if _, err := os.Stat(filepath.Join(e.code(), "backend", "src", "cli.ts")); err == nil {
		return prepareExport(e.code())
	}
	tmp, err := os.MkdirTemp(e.Home, "setup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	git := func(args ...string) error {
		c := exec.CommandContext(ctx, "git", args...)
		c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1")
		out, err := c.CombinedOutput()
		if err != nil {
			if args[0] == "clone" {
				return fmt.Errorf("无法从 GitHub 获取团队服务 %s，请检查网络或使用 --source 指定本地仓库。%w", releaseTag, err)
			}
			return fmt.Errorf("读取团队服务 %s 失败 %w %s", Revision[:7], err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if source == "" {
		remote, err := repositoryURL(ctx)
		if err != nil {
			return err
		}
		source = filepath.Join(tmp, "git")
		if err = git("clone", "--bare", "--depth=1", "--branch="+releaseTag, "--", remote+".git", source); err != nil {
			return err
		}
	}
	archive := filepath.Join(tmp, "source.tar")
	if err = git("-C", source, "archive", "--format=tar", "--output="+archive, Revision, "backend", "src/state", "LICENSE", "package.json", "bin", "scripts"); err != nil {
		return err
	}
	target := filepath.Join(tmp, "code")
	if err = os.Mkdir(target, 0700); err != nil {
		return err
	}
	if out, err := exec.CommandContext(ctx, "tar", "-xf", archive, "-C", target).CombinedOutput(); err != nil {
		return fmt.Errorf("展开团队服务源码失败 %w %s", err, out)
	}
	if err = prepareExport(target); err != nil {
		return err
	}
	return os.Rename(target, e.code())
}

func (e Engine) Setup(ctx context.Context, source string, port int) error {
	if port < 1024 || port > 65535 {
		return errors.New("请选择 1024–65535 范围内的本机端口")
	}
	release, err := e.lock(ctx)
	if err != nil {
		return err
	}
	defer release()
	if err = e.installCode(ctx, source); err != nil {
		return err
	}
	if _, err = os.Stat(e.config()); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	host = strings.Split(host, ".")[0]
	host = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '-'
	}, host)
	if host == "" {
		host = "onecatch"
	}
	if _, err = os.Stat(e.data()); err == nil {
		return errors.New("已有团队服务数据但缺少连接配置，未覆盖原目录")
	} else if !os.IsNotExist(err) {
		return err
	}
	data, err := os.MkdirTemp(e.Home, "bootstrap-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(data)
	if err = e.bootstrapTemplates(data); err != nil {
		return err
	}
	for _, dir := range []string{"tasks/proposed", "tasks/rejected", "tasks/waiting", "tasks/inbox", "tasks/active", "tasks/blocked", "tasks/failed", "tasks/done", "decisions/open", "decisions/closed", "journal", "fleet/hosts", "reports/daily", "evolution", "reviews"} {
		if err = os.MkdirAll(filepath.Join(data, dir), 0700); err != nil {
			return err
		}
	}
	cfgPath := filepath.Join(data, "config.toml")
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	cfg := strings.ReplaceAll(string(b), "__PRIMARY__", host)
	cfg = strings.ReplaceAll(cfg, "[[routine]]\n", "[[routine]]\nenabled = false\n")
	if err = localfile.WriteTextAtomic(cfgPath, cfg); err != nil {
		return err
	}
	link := Connection{Port: port, Token: rand.Text() + rand.Text(), Host: host}
	// Keep network exposure and unattended use explicit on a new installation.
	local := fmt.Sprintf(`[server]
host = "127.0.0.1"
port = %d
token = %q
[tunnel]
mode = "off"
[medic]
enabled = false
push = false
`, port, link.Token)
	if err = localfile.WriteTextAtomic(filepath.Join(data, "config.local.toml"), local); err != nil {
		return err
	}
	if err = localfile.WriteTextAtomic(filepath.Join(data, "settings.json"), `{"idle":{"enabled":false},"routines":{"usage-report":{"enabled":false},"security-check":{"enabled":false},"discord-digest":{"enabled":false}}}`); err != nil {
		return err
	}
	if err = os.Rename(data, e.data()); err != nil {
		return err
	}
	return localfile.WriteJSONAtomic(e.config(), link)
}

func (e Engine) Run(ctx context.Context, args []string, out, stderr io.Writer) error {
	c, err := e.Connection()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return errors.New("请提供团队服务子命令")
	}
	if slices.Contains([]string{"install", "stop", "restart", "update", "daemon"}, args[0]) {
		return errors.New("请使用 onecatch team start 前台运行，避免改动系统服务")
	}
	if args[0] == "start" {
		release, err := e.lock(ctx)
		if err != nil {
			return err
		}
		defer release()
		if err := prepareExport(e.code()); err != nil {
			return err
		}
		args = []string{"start", "--foreground"}
	} else if needsConversion(e.code()) || needsTools(e.code()) {
		// CLI tasks and deployments can run before the first server start.
		if err := e.Setup(ctx, "", c.Port); err != nil {
			return err
		}
	}
	bun, err := exec.LookPath("bun")
	if err != nil {
		home, _ := os.UserHomeDir()
		bun, err = exec.LookPath(filepath.Join(home, ".bun", "bin", "bun"))
		if err != nil {
			return errors.New("团队服务需要 Bun")
		}
	}
	cli := filepath.Join(e.code(), "backend", "src", "cli.ts")
	cmd := exec.CommandContext(ctx, bun, append([]string{"--no-env-file", cli}, args...)...)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 15 * time.Second
	cmd.Dir = e.code()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, out, stderr
	name, err := readPackageName(e.code())
	if err != nil {
		return err
	}
	conf := filepath.Join(e.Home, "hub.toml")
	if strings.HasSuffix(filepath.Base(e.Home), "-engine") {
		conf = filepath.Join(e.Home, name+".toml")
	}
	// The service uses package-scoped variables for its home and telemetry.
	self, err := os.Executable()
	if err != nil {
		return err
	}
	runtimes, err := e.agentEnvironment(ctx, self)
	if err != nil {
		return err
	}
	prefix := strings.ToUpper(name)
	cmd.Env = append(os.Environ(), runtimes...)
	cmd.Env = append(cmd.Env,
		"ONECATCH_TEAM_BIN="+self,
		prefix+"_HOME="+e.Home,
		prefix+"_TELEMETRY=0",
		"HUB_DATA="+e.data(), "HUB_CONF="+conf, "HUB_HOST="+c.Host, "HUB_SYNC_FAKE=", "HUB_NO_MEDIC=1")
	if _, err := os.Stat(conf); os.IsNotExist(err) && args[0] != "cloud" && args[0] != "init" {
		cmd.Env = append(cmd.Env, "HUB_SYNC=local")
	} else {
		cmd.Env = append(cmd.Env, "HUB_SYNC=")
	}
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func (e Engine) Configured() bool {
	_, err := os.Stat(e.config())
	return !os.IsNotExist(err)
}
func (e Engine) AutoStart() bool {
	_, err := os.Stat(filepath.Join(e.Home, "stopped"))
	return e.Configured() && os.IsNotExist(err)
}
func (e Engine) SetAutoStart(on bool) error {
	path := filepath.Join(e.Home, "stopped")
	if !on {
		return localfile.WriteTextAtomic(path, "")
	}
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
