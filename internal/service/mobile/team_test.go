package mobile

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	domainteam "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/worker"
)

type testSharedTeam struct {
	snap worker.TeamSnapshot
}

func (t *testSharedTeam) Snapshot(context.Context) (worker.TeamSnapshot, error) { return t.snap, nil }
func (t *testSharedTeam) Chat(context.Context, worker.TeamChatInput) (domainteam.BrainReply, error) {
	return domainteam.BrainReply{Reply: "已安排"}, nil
}
func (t *testSharedTeam) AnswerDecision(context.Context, string, string, bool) error { return nil }

func (t *testSharedTeam) CreateJob(_ context.Context, j domainteam.Job) (domainteam.Job, error) {
	return j, nil
}
func (t *testSharedTeam) JobAction(context.Context, string, worker.TeamJobActionInput) error {
	return nil
}
func (t *testSharedTeam) SubmitJobMessage(context.Context, string, string, []worker.UploadedImage) error {
	return nil
}
func (t *testSharedTeam) Session(context.Context, string, int64) (worker.TeamSessionView, error) {
	return worker.TeamSessionView{}, nil
}
func (t *testSharedTeam) BriefingFeedback(context.Context, string, bool) error { return nil }
func (t *testSharedTeam) RequestBriefing(context.Context, string) (domainteam.Job, error) {
	return domainteam.Job{ID: "brief-1"}, nil
}
func (t *testSharedTeam) MarkFeedRead(context.Context, string) error { return nil }
func (t *testSharedTeam) Pause(_ context.Context, paused bool) error {
	t.snap.State.Paused = paused
	return nil
}

func TestMobileServiceTeamSnapshotAndCache(t *testing.T) {
	ctx := context.Background()
	teamStub := &testSharedTeam{
		snap: worker.TeamSnapshot{
			State: domainteam.State{
				Version: 3, Engine: "previous",
				Feed: []domainteam.FeedItem{{
					ID:   "previous/f1",
					Kind: "brain",
					From: "协调员",
					Text: "测试已通过",
					At:   time.Now().UTC(),
				}},
			},
			PendingCount: 2,
		},
	}

	server := worker.NewServer("desktop", "Desktop", "secret", nil, &mobileTestEngine{}, 1)
	server.SetSharedWorkspaces([]worker.SharedWorkspace{{Mapping: worker.WorkspaceMapping{ID: "project", Path: t.TempDir()}}})
	server.SetSharedRuns(testDesktop{})
	server.SetSharedTeam(teamStub)
	server.EnablePairing("TEAM2345", time.Now().Add(time.Minute), false)

	tls := httptest.NewTLSServer(server.Handler())
	defer tls.Close()

	root := t.TempDir()
	svc, err := NewService(root)
	if err != nil {
		t.Fatal(err)
	}
	paired, err := svc.PairWorker(ctx, tls.URL, "TEAM2345")
	if err != nil {
		t.Fatal(err)
	}
	host, err := svc.RefreshHost(ctx, paired.ID)
	if err != nil || !host.TeamSupported {
		t.Fatalf("expected TeamSupported=true, got %+v err=%v", host, err)
	}
	snap, err := svc.TeamSnapshot(ctx, paired.ID)
	if err != nil || snap.State.Version != 3 || snap.PendingCount != 2 {
		t.Fatalf("team snapshot = %+v err=%v", snap, err)
	}
	if err := svc.MarkTeamFeedRead(ctx, paired.ID, ""); err != nil {
		t.Fatal(err)
	}
	snap, err = svc.TeamSnapshot(ctx, paired.ID)
	if err != nil || !snap.State.Feed[0].Read || teamStub.snap.State.Feed[0].Read {
		t.Fatal("read receipts should be private to this phone")
	}
	if err := svc.PauseTeam(ctx, paired.ID, true); err != nil {
		t.Fatal(err)
	}
	svc.Close()

	// Reopening the mobile service restores cached team state for offline viewing.
	reopened, err := NewService(root)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	cached, ok := reopened.CachedTeamSnapshot(paired.ID)
	if !ok || cached.State.Version != 3 || len(cached.State.Feed) != 1 || !cached.State.Feed[0].Read || cached.State.Feed[0].Text != "测试已通过" {
		t.Fatalf("cached snapshot = %+v ok=%v", cached, ok)
	}
	// Updating the host changes the transport prefix, not which events the
	// phone has read. New event IDs must still appear as unread.
	teamStub.snap.State.Engine = domainteam.HubEngine
	teamStub.snap.State.Feed[0].ID = "hub/f1"
	teamStub.snap.State.Feed = append(teamStub.snap.State.Feed, domainteam.FeedItem{ID: "hub/f2", Kind: "brain"})
	updated, err := reopened.TeamSnapshot(ctx, paired.ID)
	if err != nil || len(updated.State.Feed) != 2 || !updated.State.Feed[0].Read || updated.State.Feed[1].Read {
		t.Fatalf("lost read status across host upgrade: %v %+v", err, updated.State.Feed)
	}
}
