package teamdaemon

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/openmodu/onecatch/internal/repo/localstore"
	repoteam "github.com/openmodu/onecatch/internal/repo/team"
)

// Doctor can start even when the desktop store or the dispatch queue cannot.
func Doctor(ctx context.Context, args []string, out, stderr io.Writer) error {
	flags := flag.NewFlagSet("team-doctor", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("data-dir", "", "OneCatch data directory")
	project := flags.String("project", ".", "working directory for diagnosis")
	repair := flags.Bool("repair", false, "allow fixes inside the specified project")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if *root == "" {
		path, err := localstore.DefaultRoot()
		if err != nil {
			return err
		}
		*root = path
	}
	path, err := filepath.Abs(*project)
	if err != nil {
		return err
	}
	state, loadErr := repoteam.New(*root).Load()
	evidence := fmt.Sprintf("OS=%s; team state readable=%t; goals=%d; paused=%t", runtime.GOOS, loadErr == nil, len(state.Jobs), state.Paused)
	if loadErr != nil {
		evidence += "; error=" + loadErr.Error()
	}
	for _, name := range []string{"gh", "codex", "claude"} {
		_, err := exec.LookPath(name)
		evidence += fmt.Sprintf("; %s installed=%t", name, err == nil)
	}
	prompt := "诊断本地 OneCatch 团队服务。检查当前项目中的安装和调度实现、验证方法，指出明确原因或缺少的证据。不要读取或显示任何凭据。证据：" + evidence
	sandbox := "read-only"
	if *repair {
		sandbox = "workspace-write"
		prompt += "。在此项目内修复已复现的故障并验证。"
	}
	cmd := exec.CommandContext(ctx, "codex", "exec", "--skip-git-repo-check", "--sandbox", sandbox, prompt)
	cmd.Dir = path
	cmd.Stdout = out
	cmd.Stderr = stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}
