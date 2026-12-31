package desktop

import (
	"context"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamrun"
)

func TestDeliveryIsolatesAndPublishesOnlyReviewedTree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX gh fixture")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	ctx := context.Background()
	root := t.TempDir()
	repo := t.TempDir()
	bare := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0700); err != nil {
			t.Fatal(err)
		}
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := deliveryCommand(ctx, dir, "git", args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out
	}
	git(bare, "init", "--bare")
	git(repo, "init", "-b", "main")
	git(repo, "config", "user.name", "Team Test")
	git(repo, "config", "user.email", "test@example.invalid")
	write(filepath.Join(repo, "main.txt"), "original")
	git(repo, "add", "main.txt")
	git(repo, "commit", "-m", "base")
	base := git(repo, "rev-parse", "HEAD")
	git(repo, "remote", "add", "origin", "https://github.com/example/fixture.git")
	git(repo, "update-ref", "refs/remotes/origin/main", base)
	git(repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	write(filepath.Join(repo, "main.txt"), "private local edit")
	s := teamrun.Session{Path: repo, Delivery: &domain.Delivery{ID: "delivery_test", Stage: "develop", AutoPR: true}}
	c, err := openDelivery(ctx, root, s)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(c.dir, "main.txt")); err != nil || string(data) != "original" {
		t.Fatal("included a local change")
	}
	// Only a temp file remote is reachable. Stand in for the GitHub CLI.
	git(repo, "remote", "set-url", "origin", bare)
	c.Origin = bare
	write(filepath.Join(root, "gh"), `#!/bin/sh
case "$2" in
 create) echo https://github.com/example/fixture/pull/1 ;;
 view) echo "$FIXTURE_PR" ;;
 *) exit 1;;
esac
`)
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	change := func(text string) string {
		write(filepath.Join(c.dir, "main.txt"), text)
		git(c.dir, "add", "main.txt")
		tree, err := c.stagedTree(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return tree
	}
	c.Tree, c.ReviewTask = change("approved"), "review-1"
	change("unreviewed")
	if _, err = c.publish(ctx, "review-1", "test"); err == nil {
		t.Fatal("allowed changes after approval")
	}
	if git(c.dir, "rev-parse", "HEAD") != base {
		t.Fatal("committed unapproved changes")
	}
	change("approved")
	if _, err = c.publish(ctx, "review-1", "test"); err != nil {
		t.Fatal(err)
	}
	if git(bare, "rev-parse", "refs/heads/"+c.branch) != c.Head || git(repo, "rev-parse", "main") != base {
		t.Fatal("wrong commit or branch")
	}
	if data, _ := os.ReadFile(filepath.Join(repo, "main.txt")); string(data) != "private local edit" {
		t.Fatal("changed main checkout")
	}
	if _, err = c.publish(ctx, "review-1", "test"); err == nil {
		t.Fatal("reused approval")
	}
	for _, tc := range []struct{ checks, want string }{{"[]", "pending"}, {`[{"conclusion":"FAILURE","name":"unit"}]`, "failed"}, {`[{"state":"SUCCESS"}]`, "passed"}} {
		t.Setenv("FIXTURE_PR", `{"state":"OPEN","headRefName":"`+c.branch+`","headRefOid":"`+c.Head+`","statusCheckRollup":`+tc.checks+`}`)
		r, err := c.checks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		o, ok := teamrun.ParseOutcome(r.FinalMessage)
		if !ok || o.Team.Recommendation != tc.want {
			t.Fatalf("got %s", r.FinalMessage)
		}
	}
	t.Setenv("FIXTURE_PR", `{"state":"OPEN","headRefOid":"other"}`)
	if _, err = c.checks(ctx); err == nil {
		t.Fatal("accepted stale PR checks")
	}
}

type deliveryTestRunner struct{ teamDecisionRunner }

func (r deliveryTestRunner) Run(_ context.Context, req agentrun.Request, _ agentrun.Sink) (agentrun.Result, error) {
	r.requests <- req
	msg := `{"verdict":"pass","summary":"tests passed"}`
	if req.Sandbox == agentrun.SandboxReadOnly {
		msg = `{"verdict":"pass","summary":"review complete","team":{"review":"approved"}}`
	}
	return agentrun.Result{Succeeded: true, SessionID: "isolated-" + req.RunID, FinalMessage: msg}, nil
}

func TestDeliveryRealQueueWithIndependentReviewer(t *testing.T) {
	a, _ := newStorageTestApp(t)
	ctx := context.Background()
	if err := a.InitializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	runner := deliveryTestRunner{teamDecisionRunner{requests: make(chan agentrun.Request, 5)}}
	a.runtimes.mu.Lock()
	a.runtimes.engine = agentrun.NewEngineWithRunners(runner)
	a.runtimes.mu.Unlock()
	w, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.ConfigureTeam(ctx, "autonomous", 2); err != nil {
		t.Fatal(err)
	}
	if _, err = a.CreateTeamGoal(ctx, domain.Job{Title: "修复登录", Prompt: "修复登录并验证", MemberID: "engineer", WorkflowID: "team_goal", Harness: "codex", WorkspaceID: w.ID, Sandbox: "workspace-write"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = a.tickTeam(ctx); err != nil {
			t.Fatal(err)
		}
		snap, err := a.TeamSnapshot(ctx)
		if err != nil || len(snap.Jobs) != i+1 || snap.Jobs[i].TaskID == "" {
			t.Fatalf("step %d: %v %+v", i, err, snap.Jobs)
		}
		waitTeamSession(t, a, snap.Jobs[i].TaskID, "completed")
		if err = a.tickTeam(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(runner.requests) != 2 {
		t.Fatalf("got %d turns", len(runner.requests))
	}
	dev, review := <-runner.requests, <-runner.requests
	if dev.PermissionHandler == nil || review.PermissionHandler != nil || review.FullAccessGranted != nil {
		t.Fatal("development should allow interactive approvals, independent review should not")
	}
	if !strings.Contains(review.Prompt, "不要运行测试") || !strings.Contains(review.Prompt, "仅作审查依据") {
		t.Fatal("reviewer may replay development instructions")
	}
	if dev.RunID == review.RunID || review.ResumeSessionID != "" || review.Sandbox != agentrun.SandboxReadOnly || dev.Sandbox == agentrun.SandboxReadOnly || !strings.Contains(review.Prompt, "tests passed") {
		t.Fatal("review session, evidence or access incorrect")
	}
	snap, _ := a.TeamSnapshot(ctx)
	if len(snap.Jobs) != 2 || snap.Jobs[1].MemberID != "reviewer" {
		t.Fatal("local review attempted to publish")
	}
}

func TestDeliveryGlobalGitHubEligibility(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	ctx := t.Context()
	svc := newTeamTestApp(t)
	path := t.TempDir()
	w, err := svc.AddWorkspace(ctx, AddWorkspaceInput{Name: "sample", Path: path})
	if err != nil {
		t.Fatal(err)
	}
	host := teamExecutor{app: svc}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(args ...string) {
		t.Helper()
		if _, err := deliveryCommand(ctx, path, "git", args...); err != nil {
			t.Fatal(err)
		}
	}
	git("init")
	git("remote", "add", "origin", "git@gitlab.example:org/project.git")
	if host.HasGitHubOrigin(ctx, w.ID) {
		t.Fatal("GitLab is not a GitHub remote")
	}
	git("remote", "set-url", "origin", "git@github.com:org/project.git")
	if !host.HasGitHubOrigin(ctx, w.ID) {
		t.Fatal("expected GitHub origin")
	}
}

func TestIndependentReviewRejectsRepeatedTraeApprovals(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	dir := t.TempDir()
	cli := filepath.Join(dir, "traecli")
	const script = `#!/bin/sh
while IFS= read -r line; do
 printf '%s\n' "$line" >> frames
 case "$line" in
  *'"method":"initialize"'*) echo '{"id":1,"result":{"userAgent":"TraeCode CLI/0.207.1"}}' ;;
  *'"method":"skills/list"'*) echo '{"id":2,"result":{"data":[]}}' ;;
  *'"method":"thread/start"'*) echo '{"id":3,"result":{"thread":{"id":"thread"}}}' ;;
  *'"method":"turn/start"'*)
   echo '{"id":4,"result":{"turn":{"id":"turn","status":"inProgress"}}}'
   for id in 101 102 103; do
    printf '{"id":%s,"method":"item/commandExecution/requestApproval","params":{"threadId":"thread","turnId":"turn","itemId":"cmd%s","command":"go test ./...","availableDecisions":["accept","cancel"]}}\n' "$id" "$id"
    IFS= read -r reply || exit 1
    printf '%s\n' "$reply" >> frames
   done
   echo '{"method":"turn/completed","params":{"threadId":"thread","turn":{"id":"turn","status":"completed"}}}' ;;
 esac
done
`
	if err := os.WriteFile(cli, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	registry := &RuntimeRegistry{engine: agentrun.NewEngineWithRunners(agentrun.NewTraeRunner(cli))}
	req := agentrun.Request{Runtime: agentrun.RuntimeTrae, RunID: "ts_review", Workspace: dir, Sandbox: agentrun.SandboxFull, TeamProfile: true, Prompt: "review", SkipProjectRegistration: true}
	req.PermissionHandler = func(context.Context, agentrun.PermissionRequest) (agentrun.PermissionDecision, error) {
		t.Error("review attempted to prompt the user")
		return agentrun.PermissionDecision{Behavior: "allow"}, nil
	}
	result, err := registry.runIndependentReview(ctx, req, func(e agentrun.Event) {
		if e.Kind == agentrun.KindPermissionRequest || e.Kind == agentrun.KindPermissionResolved {
			t.Errorf("unexpected approval event %v", e.Kind)
		}
	})
	if err != nil || !result.Succeeded {
		t.Fatalf("review failed: %v %+v", err, result)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "frames"))
	frames := string(raw)
	if err != nil || !strings.Contains(frames, `"approvalPolicy":"never"`) || !strings.Contains(frames, `"sandbox":"read-only"`) || strings.Count(frames, `"decision":"cancel"`) != 3 {
		t.Fatalf("unexpected TRAE requests: %v %s", err, frames)
	}
}
