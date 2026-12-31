package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	teamuc "github.com/openmodu/onecatch/internal/usecase/team"
	"github.com/openmodu/onecatch/pkg/localfile"
)

// The model supplies review findings, never a push destination, commit or PR
// number. Keep the approved tree and remote binding outside the checkout.
type deliveryRecord struct {
	Origin, Repo, Base, BaseOID, Head, Tree, ReviewTask, PR string
}

type deliveryCheckout struct {
	dir, record, branch string
	deliveryRecord
}

var githubOrigin = regexp.MustCompile("^(?:https://github[.]com/|git@github[.]com:|ssh://git@github[.]com/)([a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+)$")

func deliveryCommand(ctx context.Context, dir, name string, args ...string) (string, error) {
	timeout := 2 * time.Minute
	if name == "git" && (args[0] == "commit" || args[0] == "push") {
		timeout = 15 * time.Minute
	} // repository hooks can run the full test suite
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1")
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		// Git's stderr may include credentialed URLs. Do not copy it into chat.
		return "", fmt.Errorf("%s %s 执行失败，请检查本机授权、分支及仓库钩子：%w", name, args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

func (c *deliveryCheckout) git(ctx context.Context, args ...string) (string, error) {
	return deliveryCommand(ctx, c.dir, "git", args...)
}

func (e teamExecutor) HasGitHubOrigin(ctx context.Context, id string) bool {
	w, err := e.app.storedWorkspace(ctx, id)
	if err != nil || w.Hidden || w.RemoteFS != nil || w.Path == "" {
		return false
	}
	origin, err := deliveryCommand(ctx, w.Path, "git", "remote", "get-url", "--push", "--all", "origin")
	return err == nil && githubOrigin.MatchString(origin)
}

func openDelivery(ctx context.Context, root string, s teamrun.Session) (*deliveryCheckout, error) {
	d := s.Delivery
	if !localfile.ValidID(d.ID) || !strings.HasPrefix(d.ID, "delivery_") {
		return nil, errors.New("交付标识无效")
	}
	parent := filepath.Join(root, "team", "delivery")
	c := &deliveryCheckout{dir: filepath.Join(parent, d.ID), record: filepath.Join(parent, d.ID+".json"), branch: "onecatch/" + d.ID}
	origin, err := deliveryCommand(ctx, s.Path, "git", "remote", "get-url", "--push", "--all", "origin")
	if err != nil {
		return nil, err
	}
	m := githubOrigin.FindStringSubmatch(origin)
	if m == nil {
		return nil, errors.New("自动 PR 仅支持单一 GitHub origin，请检查远端配置")
	}
	if err = localfile.ReadJSON(c.record, &c.deliveryRecord); err != nil {
		if !errors.Is(err, os.ErrNotExist) || d.Stage != "develop" {
			return nil, err
		}
		c.Origin, c.Repo = origin, strings.TrimSuffix(m[1], ".git")
		fetch, err := deliveryCommand(ctx, s.Path, "git", "remote", "get-url", "origin")
		if err != nil || fetch != origin {
			return nil, errors.New("origin 拉取和推送地址不一致")
		}
		base, err := deliveryCommand(ctx, s.Path, "git", "symbolic-ref", "refs/remotes/origin/HEAD")
		if err != nil || !strings.HasPrefix(base, "refs/remotes/origin/") {
			return nil, errors.New("需要设置 origin/HEAD 才能确定 PR 基线")
		}
		c.Base = strings.TrimPrefix(base, "refs/remotes/origin/")
		if c.Base == c.branch {
			return nil, errors.New("交付分支不能是默认分支")
		}
		c.Head, err = deliveryCommand(ctx, s.Path, "git", "rev-parse", "--verify", base+"^{commit}")
		if err != nil {
			return nil, err
		}
		c.BaseOID = c.Head
		if err = os.MkdirAll(parent, 0700); err != nil {
			return nil, err
		}
		if _, err = deliveryCommand(ctx, s.Path, "git", "worktree", "add", "-b", c.branch, c.dir, c.Head); err != nil {
			return nil, err
		}
		if err = localfile.WriteJSONExclusive(c.record, c.deliveryRecord); err != nil {
			return nil, err
		}
	}
	if origin != c.Origin || strings.TrimSuffix(m[1], ".git") != c.Repo {
		return nil, errors.New("项目远端已变化，停止自动交付")
	}
	if err = c.verify(ctx); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *deliveryCheckout) verify(ctx context.Context) error {
	branch, err := c.git(ctx, "symbolic-ref", "--short", "HEAD")
	if err != nil || branch != c.branch {
		return errors.New("交付工作树分支已变化")
	}
	head, err := c.git(ctx, "rev-parse", "HEAD")
	if err != nil || head != c.Head {
		return errors.New("交付工作树 HEAD 已变化，请人工检查")
	}
	url, err := c.git(ctx, "remote", "get-url", "--push", "--all", "origin")
	if err != nil || url != c.Origin {
		return errors.New("交付远端已变化")
	}
	return nil
}

func (c *deliveryCheckout) stagedTree(ctx context.Context) (string, error) {
	if err := c.verify(ctx); err != nil {
		return "", err
	}
	if _, err := c.git(ctx, "diff", "--quiet", "--"); err != nil {
		return "", errors.New("有未暂存变更，无法确认审查范围")
	}
	if untracked, err := c.git(ctx, "ls-files", "--others", "--exclude-standard"); err != nil || untracked != "" {
		return "", errors.New("存在未跟踪文件，需核对交付范围")
	}
	tree, err := c.git(ctx, "write-tree")
	if err != nil {
		return "", err
	}
	headTree, err := c.git(ctx, "rev-parse", "HEAD^{tree}")
	if err != nil || headTree == tree {
		return "", errors.New("没有可交付的暂存变更")
	}
	return tree, nil
}

func deliveryResult(summary, status string) (agentrun.Result, error) {
	out := teamrun.ParsedOutcome{Verdict: "pass", Summary: summary, Team: domain.Report{Recommendation: status}}
	data, err := json.Marshal(out)
	return agentrun.Result{Succeeded: err == nil, FinalMessage: string(data)}, err
}

func (c *deliveryCheckout) publish(ctx context.Context, reviewTask, title string) (agentrun.Result, error) {
	tree, err := c.stagedTree(ctx)
	if err != nil {
		return agentrun.Result{}, err
	}
	if reviewTask == "" || reviewTask != c.ReviewTask || tree != c.Tree {
		return agentrun.Result{}, errors.New("提交内容与已批准的审查不一致，停止发布")
	}
	if c.PR != "" {
		// Stop when the PR has been closed or updated by another contributor.
		if _, err := c.checks(ctx); err != nil {
			return agentrun.Result{}, err
		}
	}
	if _, err = c.git(ctx, "commit", "-m", title); err != nil {
		return agentrun.Result{}, err
	}
	actual, err := c.git(ctx, "show", "-s", "--format=%H %T %P", "HEAD")
	fields := strings.Fields(actual)
	if err != nil || len(fields) != 3 || fields[1] != tree || fields[2] != c.Head {
		return agentrun.Result{}, errors.New("提交钩子改变了已审查内容或父提交，未推送")
	}
	c.Head = fields[0]
	if err = c.verify(ctx); err != nil {
		return agentrun.Result{}, err
	}
	c.Tree, c.ReviewTask = "", ""
	if err = localfile.WriteJSONAtomic(c.record, c.deliveryRecord); err != nil {
		return agentrun.Result{}, err
	}
	if _, err = c.git(ctx, "push", "--no-follow-tags", "origin", c.Head+":refs/heads/"+c.branch); err != nil {
		return agentrun.Result{}, err
	}
	if c.PR == "" {
		url, err := deliveryCommand(ctx, c.dir, "gh", "pr", "create", "--repo", c.Repo, "--base", c.Base, "--head", c.branch, "--title", title, "--body", "由 OneCatch 自主团队完成开发与独立审查。请核对 CI 结果后人工合并。")
		if err != nil {
			return agentrun.Result{}, err
		}
		if !strings.HasPrefix(url, "https://github.com/"+c.Repo+"/pull/") {
			return agentrun.Result{}, errors.New("无法确认 PR 地址")
		}
		c.PR = url
		if err = localfile.WriteJSONAtomic(c.record, c.deliveryRecord); err != nil {
			return agentrun.Result{}, err
		}
	}
	return deliveryResult("已推送审查通过的变更，正在跟踪 CI。"+c.PR, "")
}

type deliveryChecks struct {
	State, HeadRefOid, HeadRefName string
	StatusCheckRollup              []struct{ Name, Context, Status, Conclusion, State, DetailsURL string }
}

func (c *deliveryCheckout) checks(ctx context.Context) (agentrun.Result, error) {
	if c.PR == "" {
		return agentrun.Result{}, errors.New("缺少已创建的 PR")
	}
	raw, err := deliveryCommand(ctx, c.dir, "gh", "pr", "view", c.PR, "--repo", c.Repo, "--json", "state,headRefOid,headRefName,statusCheckRollup")
	if err != nil {
		return agentrun.Result{}, err
	}
	var pr deliveryChecks
	if json.Unmarshal([]byte(raw), &pr) != nil || pr.HeadRefOid != c.Head || pr.HeadRefName != c.branch || pr.State != "OPEN" {
		return agentrun.Result{}, errors.New("PR 已关闭或提交已变化，停止跟踪：" + c.PR)
	}
	pending := len(pr.StatusCheckRollup) == 0
	passed := false
	var failed []string
	for _, ch := range pr.StatusCheckRollup {
		state := ch.Conclusion
		if state == "" {
			state = ch.State
		}
		switch state {
		case "SUCCESS":
			passed = true
		case "NEUTRAL", "SKIPPED":
		case "FAILURE", "TIMED_OUT", "ERROR":
			failed = append(failed, ch.Name+ch.Context+" "+ch.DetailsURL)
		case "ACTION_REQUIRED", "CANCELLED", "STALE", "STARTUP_FAILURE":
			return agentrun.Result{}, errors.New("CI 需要人工处理：" + c.PR)
		default:
			pending = true
		}
	}
	if pending {
		return deliveryResult("等待 CI 检查："+c.PR, "pending")
	}
	if len(failed) > 0 {
		return deliveryResult("CI 失败："+c.PR+"\n"+strings.Join(failed, "\n"), "failed")
	}
	if !passed {
		return agentrun.Result{}, errors.New("没有实际通过的 CI 检查，请人工确认：" + c.PR)
	}
	return deliveryResult("PR 检查已通过，等待人工合并："+c.PR, "passed")
}

// A nil handler selects the runners' non-interactive, deny-on-escalation
// policy. Keep ordinary read-only sessions eligible for user approvals.
func (r *RuntimeRegistry) runIndependentReview(ctx context.Context, req agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
	req.Sandbox = agentrun.SandboxReadOnly
	req.PermissionHandler = nil
	req.FullAccessGranted = nil
	if req.Runtime == agentrun.RuntimeClaude {
		// Claude normally adds these restrictions with its interactive channel.
		req.DisallowedTools = append(req.DisallowedTools, "Bash", "Edit", "Write", "NotebookEdit")
	}
	return r.run(ctx, req, sink, false)
}

func (e teamExecutor) runDelivery(ctx context.Context, s teamrun.Session, req agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
	state, err := e.app.team.Snapshot(ctx)
	if err != nil {
		return agentrun.Result{}, err
	}
	d := s.Delivery
	authorized := false
	for _, j := range state.Jobs {
		if j.ID == s.JobID && j.TaskID == s.ID && j.WorkspaceID == s.WorkspaceID && j.Enabled && j.Delivery != nil && *j.Delivery == *d && teamuc.DeliveryAllowed(state, j) {
			authorized = true
			break
		}
	}
	if !authorized || state.Paused {
		return agentrun.Result{}, errors.New("交付已暂停或授权已变化")
	}
	run := e.app.runtimes.Run
	if d.Stage == "review" {
		run = e.app.runtimes.runIndependentReview
	}
	if !d.AutoPR {
		return run(ctx, req, sink)
	}
	c, err := openDelivery(ctx, e.app.DataRoot(), s)
	if err != nil {
		return agentrun.Result{}, err
	}
	req.Workspace = c.dir
	switch d.Stage {
	case "publish":
		if s.Sandbox == "read-only" || s.Attempt != 1 || d.ReviewTask == "" {
			return agentrun.Result{}, errors.New("不允许重复或只读发布")
		}
		for _, rule := range state.ExtraGates {
			if strings.Contains(rule, "git") || strings.Contains(rule, "gh ") || strings.Contains(rule, "Bash(*") || rule == "Bash" {
				return agentrun.Result{}, errors.New("项目自定义命令限制可能禁止发布，已保留本地分支供人工检查")
			}
		}
		return c.publish(ctx, d.ReviewTask, strings.TrimPrefix(s.Title, "提交并创建 PR · "))
	case "checks":
		return c.checks(ctx)
	case "review":
		tree, err := c.stagedTree(ctx)
		if err != nil {
			return agentrun.Result{}, err
		}
		req.Prompt += "\n审查从基线 " + c.BaseOID + " 到当前暂存区的完整变更（git diff --cached " + c.BaseOID + "），核对测试证据。"
		result, err := run(ctx, req, sink)
		if err != nil || !result.Succeeded {
			return result, err
		}
		out, ok := teamrun.ParseOutcome(result.FinalMessage)
		if ok && out.Verdict == "pass" && out.Team.Review == "approved" {
			current, err := c.stagedTree(ctx)
			if err != nil || current != tree {
				return agentrun.Result{}, errors.New("审查期间变更已变化，请重新审查")
			}
			c.Tree, c.ReviewTask = tree, s.ID
			if err = localfile.WriteJSONAtomic(c.record, c.deliveryRecord); err != nil {
				return agentrun.Result{}, err
			}
		}
		return result, nil
	case "develop", "fix":
		return e.app.runtimes.Run(ctx, req, sink)
	default:
		return agentrun.Result{}, errors.New("未知交付步骤")
	}
}
