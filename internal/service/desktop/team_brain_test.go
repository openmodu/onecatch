package desktop

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	gitrepo "github.com/openmodu/onecatch/internal/repo/git"
	localstore "github.com/openmodu/onecatch/internal/repo/localstore"
	"github.com/openmodu/onecatch/internal/repo/workspacelock"
	workflowuc "github.com/openmodu/onecatch/internal/usecase/workflows"
)

type stubBrainRunner struct {
	plan string
	seen string
}

func (s *stubBrainRunner) Plan(_ context.Context, prompt string) (string, error) {
	s.seen = prompt
	return s.plan, nil
}

func TestServiceTeamChatCreatesGoalAndPopulatesWorkspaces(t *testing.T) {
	svc, _ := newStorageTestApp(t)
	ctx := context.Background()
	if err := svc.InitializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureBuiltinDefinitions(ctx); err != nil {
		t.Fatal(err)
	}
	ws, err := svc.AddWorkspace(ctx, AddWorkspaceInput{Name: "Alpha", Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	stub := &stubBrainRunner{
		plan: `{"reply":"收到，已经安排推进。","actions":[{"type":"create_goal","title":"整理发布说明","prompt":"汇总最近变更并写出发布说明","workspaceId":"` + ws.ID + `","sandbox":"read-only"}]}`,
	}

	reply, err := svc.teamChatWithRunner(ctx, domain.BrainRequest{
		Text:        "帮我整理一下最近变更的发布说明",
		WorkspaceID: ws.ID,
		Sandbox:     "read-only",
	}, stub)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stub.seen, "Alpha") {
		t.Fatalf("expected workspace list in prompt, got: %s", stub.seen)
	}
	if reply.Reply != "收到，已经安排推进。" || len(reply.Actions) != 1 {
		t.Fatalf("unexpected reply: %+v", reply)
	}
	snap, err := svc.TeamSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Jobs) != 1 || snap.Jobs[0].Title != "整理发布说明" {
		t.Fatalf("expected created goal in snapshot, got: %+v", snap.Jobs)
	}
	if len(snap.Feed) < 2 || snap.Feed[0].Kind != "owner" || snap.Feed[1].Kind != "brain" {
		t.Fatalf("expected owner and brain items in feed, got: %+v", snap.Feed)
	}
}

func TestLiveTeamDebugFlow(t *testing.T) {
	if os.Getenv("ONECATCH_LIVE_TEAM_DEBUG") == "" {
		t.Skip("set ONECATCH_LIVE_TEAM_DEBUG=1 for live local runtime debugging")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	tmpData := t.TempDir()
	store, err := localstore.OpenStore(tmpData)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	runtimes, err := NewRuntimeRegistry(store.Data.Paths.Root)
	if err != nil {
		t.Fatal(err)
	}
	git := gitrepo.New("")
	orchestrator := workflowuc.NewUsecase(store.Repos.Tasks, store.Repos.Workflows, runtimes, workspacelock.New(store.Data.Paths.Locks), git)
	svc := NewService(store, orchestrator, runtimes, git)
	defer svc.Close()

	if err := svc.InitializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureBuiltinDefinitions(ctx); err != nil {
		t.Fatal(err)
	}
	for _, r := range svc.ListRuntimes() {
		t.Logf("RUNTIME id=%s enabled=%v available=%v version=%s", r.ID, r.Enabled, r.Available, r.Version)
	}
	ws, err := svc.AddWorkspace(ctx, AddWorkspaceInput{
		Name: "onecatch",
		Path: "/home/ityike/Work/code/go/src/github.com/openmodu/onecatch",
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.StartTeamScheduler()

	t0 := time.Now()
	reply, err := svc.TeamChat(ctx, domain.BrainRequest{
		Text:        "帮我快速检查一下当前 git status 和最新提交改动有没有明显问题，给我简明结论（不需要跑全量慢测试）",
		WorkspaceID: ws.ID,
		Sandbox:     "workspace-write",
	})
	t.Logf("TeamChat took %v, err=%v, reply=%+v", time.Since(t0).Round(time.Millisecond), err, reply)

	deadline := time.Now().Add(3 * time.Minute)
	last := ""
	for time.Now().Before(deadline) {
		snap, err := svc.TeamSnapshot(ctx)
		if err != nil {
			t.Logf("TeamSnapshot err: %v", err)
			time.Sleep(2 * time.Second)
			continue
		}
		perms, _ := svc.ListTeamLivePermissions(ctx)
		var b strings.Builder
		for _, j := range snap.Jobs {
			b.WriteString(j.ID + ":" + j.Status + "(wf=" + j.WorkflowID + ",sb=" + j.Sandbox + ",h=" + j.Harness + ",err=" + j.Error + ",sum=" + j.Summary + ") ")
		}
		for _, p := range perms {
			b.WriteString("PERM[" + p.ToolName + ":" + p.Title + ":" + p.Detail + "] ")
		}
		if cur := b.String(); cur != last {
			t.Logf("[%s] jobs=%d feed=%d dec=%d perms=%d %s", time.Since(t0).Round(time.Second), len(snap.Jobs), len(snap.Feed), len(snap.Decisions), len(perms), cur)
			last = cur
		}
		if len(snap.Jobs) == 0 {
			t.Fatalf("Brain created 0 jobs! reply=%+v", reply)
		}
		done := true
		for _, j := range snap.Jobs {
			if j.Status != "completed" && j.Status != "failed" && j.Status != "attention" && j.Status != "paused" {
				done = false
			}
		}
		if done {
			raw, _ := json.MarshalIndent(snap, "", "  ")
			t.Logf("FINAL SNAPSHOT:\n%s", string(raw))
			return
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatal("timed out waiting for job completion")
}
