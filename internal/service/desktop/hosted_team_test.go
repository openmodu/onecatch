package desktop

import (
	"context"
	"testing"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestHostedTeamSnapshotAndDaemonLivePermissionsBridge(t *testing.T) {
	a := newTeamTestApp(t)
	ctx := context.Background()
	if err := a.InitializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.EnsureBuiltinDefinitions(ctx); err != nil {
		t.Fatal(err)
	}
	ws, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	job, err := a.CreateTeamGoal(ctx, domain.Job{
		Title:       "Inspect CI",
		Prompt:      "Check workflow logs",
		WorkspaceID: ws.ID,
		WorkflowID:  "single_agent",
		Harness:     "codex",
		Sandbox:     "read-only",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.team.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	state, err := a.TeamSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	runID := state.Jobs[0].RunID
	if runID == "" {
		runID = state.Jobs[0].TaskID
	}

	// Simulate a team-daemon owning a live permission prompt and verify the
	// loopback bridge exposes it to ListTeamLivePermissions and hostedTeam.
	stopBridge, err := a.ServeTeamReplies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stopBridge()

	a.runtimes.permissionMu.Lock()
	a.runtimes.pendingPermissions["req-bridge"] = &pendingPermission{
		runID: runID,
		request: agentrun.PermissionRequest{
			ID:       "req-bridge",
			ToolName: "bash",
			Title:    "Run tests",
			Input:    map[string]any{"command": "go test ./..."},
		},
		response: make(chan agentrun.PermissionDecision, 1),
	}
	a.runtimes.permissionMu.Unlock()

	remotePerms, err := a.fetchDaemonTeamLivePermissions(ctx)
	if err != nil {
		t.Fatalf("fetchDaemonTeamLivePermissions: %v", err)
	}
	if len(remotePerms) != 1 || remotePerms[0].RequestID != "req-bridge" || remotePerms[0].JobID != job.ID {
		t.Fatalf("remotePerms = %+v", remotePerms)
	}

	ht := &hostedTeam{app: a}
	snap, err := ht.Snapshot(ctx)
	if err != nil {
		t.Fatalf("hostedTeam.Snapshot: %v", err)
	}
	if len(snap.LivePermissions) != 1 || snap.PendingCount < 1 {
		t.Fatalf("expected 1 deduped live permission, got %+v", snap)
	}
	if err := ht.Pause(ctx, true); err != nil {
		t.Fatal(err)
	}
	snap, err = ht.Snapshot(ctx)
	if err != nil || !snap.State.Paused {
		t.Fatalf("expected paused=true, got %+v err=%v", snap, err)
	}
}
