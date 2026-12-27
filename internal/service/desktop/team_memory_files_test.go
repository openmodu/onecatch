package desktop

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamrun"
)

func TestTeamMemoryMarkdownArchiveAndSnapshotPruning(t *testing.T) {
	root := t.TempDir()
	state := domain.State{
		Memories: []domain.Memory{
			{ID: "m1", Category: domain.MemoryFocus, Text: "聚焦团队模式体验", Approved: true},
			{ID: "m2", Category: domain.MemoryPrinciples, Text: "绝不绕过回归测试", Approved: true},
			{ID: "m3", Category: domain.MemoryLessons, Text: "未确认条目不应落盘", Approved: false},
		},
	}

	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	for i := 0; i < 16; i++ {
		if err := writeTeamMemoryArchive(root, state, base.AddDate(0, 0, i)); err != nil {
			t.Fatal(err)
		}
	}

	focusBytes, err := os.ReadFile(filepath.Join(root, "team", "memory", "focus.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(focusBytes), "聚焦团队模式体验") {
		t.Fatalf("focus.md missing entry: %s", string(focusBytes))
	}
	lessonsBytes, err := os.ReadFile(filepath.Join(root, "team", "memory", "lessons.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(lessonsBytes), "未确认条目不应落盘") {
		t.Fatalf("unapproved memory leaked into lessons.md: %s", string(lessonsBytes))
	}

	entries, err := os.ReadDir(filepath.Join(root, "team", "memory-snapshots"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != maxTeamMemorySnapshotDays {
		t.Fatalf("expected %d daily snapshots, got %d", maxTeamMemorySnapshotDays, len(entries))
	}
}

func TestServiceRequestTeamBriefingAndSaveMemorySyncsArchive(t *testing.T) {
	svc := newTeamTestApp(t)
	ctx := context.Background()
	if err := svc.InitializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureBuiltinDefinitions(ctx); err != nil {
		t.Fatal(err)
	}
	ws, err := svc.AddWorkspace(ctx, AddWorkspaceInput{Name: "OneCatch", Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.SaveTeamMemory(ctx, domain.Memory{Category: domain.MemoryTaste, Text: "汇报控制在三行以内", WorkspaceID: ws.ID}); err != nil {
		t.Fatal(err)
	}
	tasteBytes, err := os.ReadFile(filepath.Join(svc.DataRoot(), "team", "memory", "taste.md"))
	if err != nil || !strings.Contains(string(tasteBytes), "汇报控制在三行以内") {
		t.Fatalf("taste.md not synced after SaveTeamMemory: %v %s", err, string(tasteBytes))
	}

	job, err := svc.RequestTeamBriefing(ctx, ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.WorkflowID != "team_chief_of_staff" || job.Sandbox != "read-only" {
		t.Fatalf("unexpected briefing job: %+v", job)
	}
}

func TestWorkbenchDoesNotSeedTeamPolicies(t *testing.T) {
	svc, _ := newStorageTestApp(t)
	ctx := context.Background()
	if err := svc.InitializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	// Simulate an upgraded data directory that already has .builtins-v2 but predates team workflows.
	if err := os.MkdirAll(svc.store.Data.Paths.Workflows, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svc.store.Data.Paths.Workflows, ".builtins-v2"), []byte("seeded\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureBuiltinDefinitions(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"team_lead", "team_chief_of_staff", "team_goal", "team_judge"} {
		if _, err := svc.store.Repos.Workflows.GetDefinition(ctx, id); err == nil {
			t.Fatalf("unexpected team workflow %s after upgrade: %v", id, err)
		}
	}
}

func TestExtraGatesAppliedOnFirstRunAndDecisionResumeDoesNotDeadlock(t *testing.T) {
	svc, _ := newStorageTestApp(t)
	ctx := context.Background()
	if err := svc.InitializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureBuiltinDefinitions(ctx); err != nil {
		t.Fatal(err)
	}
	ws, err := svc.AddWorkspace(ctx, AddWorkspaceInput{Name: "OneCatch", Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetTeamExtraGates(ctx, []string{"Bash(docker push:*)"}); err != nil {
		t.Fatal(err)
	}
	engine := &verdictEngine{}
	svc.teamQueue = teamrun.New(svc.rootCtx, svc.DataRoot(), engine, nil)
	e := teamExecutor{app: svc}
	id, err := e.Prepare(ctx, domain.Job{ID: "goal", WorkspaceID: ws.ID, WorkflowID: "team_lead", Title: "测试首次门控", Prompt: "检查构建", Sandbox: "workspace-write"})
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Dispatch(ctx, id); err != nil {
		t.Fatal(err)
	}
	waitTeamSession(t, svc, id, "completed")
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if len(engine.requests) != 1 || !slices.Contains(engine.requests[0].DisallowedTools, "Bash(docker push:*)") {
		t.Fatal("missing first turn gates")
	}
}
