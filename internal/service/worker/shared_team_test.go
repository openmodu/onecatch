package worker

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	domainteam "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type stubSharedTeam struct {
	snap           TeamSnapshot
	lastChat       TeamChatInput
	answeredID     string
	answeredText   string
	answeredUnlock bool
	permRun        string
	permReq        string
	permDecision   string
	jobActionID    string
	jobAction      string
	msgTaskID      string
	msgText        string
	msgImageCount  int
	sandboxJobID   string
	sandboxTaskID  string
	sandboxValue   string
	feedbackID     string
	feedbackUseful bool
	readSlug       string
	paused         bool
}

func (s *stubSharedTeam) Snapshot(context.Context) (TeamSnapshot, error) { return s.snap, nil }
func (s *stubSharedTeam) Chat(_ context.Context, in TeamChatInput) (domainteam.BrainReply, error) {
	s.lastChat = in
	return domainteam.BrainReply{Reply: "收到", Actions: []string{"已创建目标"}}, nil
}
func (s *stubSharedTeam) AnswerDecision(_ context.Context, id, answer string, unlock bool) error {
	s.answeredID, s.answeredText, s.answeredUnlock = id, answer, unlock
	return nil
}
func (s *stubSharedTeam) RespondPermission(_ context.Context, runID, reqID, decision string) error {
	s.permRun, s.permReq, s.permDecision = runID, reqID, decision
	return nil
}
func (s *stubSharedTeam) CreateJob(_ context.Context, job domainteam.Job) (domainteam.Job, error) {
	job.ID = "job-created"
	return job, nil
}
func (s *stubSharedTeam) JobAction(_ context.Context, id string, input TeamJobActionInput) error {
	s.jobActionID, s.jobAction = id, input.Action
	return nil
}
func (s *stubSharedTeam) ChangePending(context.Context, string, teamrun.PendingChange) error {
	return nil
}
func (s *stubSharedTeam) SubmitJobMessage(_ context.Context, taskID, text string, images []UploadedImage) error {
	s.msgTaskID, s.msgText, s.msgImageCount = taskID, text, len(images)
	return nil
}
func (s *stubSharedTeam) SetJobSandbox(_ context.Context, jobID, taskID, sandbox string) error {
	s.sandboxJobID, s.sandboxTaskID, s.sandboxValue = jobID, taskID, sandbox
	return nil
}
func (s *stubSharedTeam) Session(_ context.Context, taskID string, offset int64) (TeamSessionView, error) {
	big := strings.Repeat("x", MaxSharedEventText+500)
	return TeamSessionView{
		Session:    teamrun.Session{ID: taskID, Title: "Check CI", Status: "running"},
		Records:    TrimTeamSessionRecords([]teamrun.Record{{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindToolResult, Text: big}}}),
		NextOffset: offset + 128,
	}, nil
}
func (s *stubSharedTeam) BriefingFeedback(_ context.Context, feedID string, useful bool) error {
	s.feedbackID, s.feedbackUseful = feedID, useful
	return nil
}
func (s *stubSharedTeam) RequestBriefing(_ context.Context, wsID string) (domainteam.Job, error) {
	return domainteam.Job{ID: "job-brief", WorkspaceID: wsID, Kind: "briefing"}, nil
}
func (s *stubSharedTeam) MarkFeedRead(_ context.Context, slug string) error {
	s.readSlug = slug
	return nil
}
func (s *stubSharedTeam) Pause(_ context.Context, paused bool) error {
	s.paused = paused
	return nil
}

func TestSharedTeamEndpointsAndCapabilities(t *testing.T) {
	ctx := context.Background()
	stub := &stubSharedTeam{
		snap: TeamSnapshot{
			State: domainteam.State{
				Version: 7,
				Jobs:    []domainteam.Job{{ID: "j1", Title: "Fix flaky test", Status: "running"}},
				Decisions: []domainteam.Decision{{
					ID:       "d1",
					Question: "是否发布热修？",
					Options:  []string{"立即发布", "延后到明天"},
				}},
			},
			PendingCount: 1,
			ServerTime:   time.Now().UTC(),
		},
	}

	server := NewServer("desktop", "Desktop", "tok", nil, &fakeEngine{}, 1)
	ts := httptest.NewServer(server.Handler())
	defer ts.Close()
	client := NewClient()
	cfg := Config{ID: "desktop", BaseURL: ts.URL, Token: "tok", Enabled: true}

	// Without SharedTeam configured, capability is false and endpoints return 501.
	h, err := client.Health(ctx, cfg)
	if err != nil || h.Capabilities["team"] {
		t.Fatalf("expected team capability false, got %+v err=%v", h, err)
	}
	if _, err := client.TeamSnapshot(ctx, cfg); err == nil {
		t.Fatal("expected error when sharedTeam is unset")
	}

	server.SetSharedTeam(stub)
	h, err = client.Health(ctx, cfg)
	if err != nil || !h.Capabilities["team"] {
		t.Fatalf("expected team capability true, got %+v err=%v", h, err)
	}

	snap, err := client.TeamSnapshot(ctx, cfg)
	if err != nil || snap.State.Version != 7 || snap.PendingCount != 1 {
		t.Fatalf("snapshot = %+v, err=%v", snap, err)
	}
	reply, err := client.TeamChat(ctx, cfg, TeamChatInput{Text: "帮我检查测试", WorkspaceID: "ws1", Sandbox: "read-only"})
	if err != nil || reply.Reply != "收到" || stub.lastChat.WorkspaceID != "ws1" {
		t.Fatalf("chat = %+v stub=%+v err=%v", reply, stub.lastChat, err)
	}
	if err := client.AnswerTeamDecision(ctx, cfg, "d1", "立即发布", true); err != nil || stub.answeredID != "d1" || !stub.answeredUnlock {
		t.Fatalf("answer err=%v stub=%+v", err, stub)
	}
	if err := client.RespondTeamPermission(ctx, cfg, "ts_1", "req_1", "allow_once"); err != nil || stub.permRun != "ts_1" || stub.permDecision != "allow_once" {
		t.Fatalf("perm err=%v stub=%+v", err, stub)
	}
	if err := client.TeamJobAction(ctx, cfg, "j1", "cancel"); err != nil || stub.jobActionID != "j1" || stub.jobAction != "cancel" {
		t.Fatalf("job action err=%v stub=%+v", err, stub)
	}
	if err := client.SubmitTeamJobMessage(ctx, cfg, "ts_1", "优先修复构建", UploadedImage{Name: "shot.png", MIMEType: "image/png", Data: []byte("png")}); err != nil || stub.msgTaskID != "ts_1" || stub.msgText != "优先修复构建" || stub.msgImageCount != 1 {
		t.Fatalf("job message err=%v stub=%+v", err, stub)
	}
	if err := client.SetTeamJobSandbox(ctx, cfg, "j1", "ts_1", "read-only"); err != nil || stub.sandboxJobID != "j1" || stub.sandboxTaskID != "ts_1" || stub.sandboxValue != "read-only" {
		t.Fatalf("job sandbox err=%v stub=%+v", err, stub)
	}
	sess, err := client.TeamSession(ctx, cfg, "ts_1", 64)
	if err != nil || sess.NextOffset != 192 || len(sess.Records) != 1 || len(sess.Records[0].Event.Text) > MaxSharedEventText+64 {
		t.Fatalf("session = %+v err=%v", sess, err)
	}
	if err := client.TeamBriefingFeedback(ctx, cfg, "f1", false); err != nil || stub.feedbackID != "f1" || stub.feedbackUseful {
		t.Fatalf("feedback err=%v", err)
	}
	if _, err := client.RequestTeamBriefing(ctx, cfg, "ws1"); err != nil {
		t.Fatalf("briefing request err=%v", err)
	}
	if err := client.MarkTeamFeedRead(ctx, cfg, "release"); err != nil || stub.readSlug != "release" {
		t.Fatalf("mark read err=%v", err)
	}
	if err := client.PauseTeam(ctx, cfg, true); err != nil || !stub.paused {
		t.Fatalf("pause err=%v", err)
	}
}

func TestTrimTeamSessionRecordsPreservesProse(t *testing.T) {
	big := strings.Repeat("审查正文", MaxSharedEventText)
	recs := []teamrun.Record{
		{Turn: 1, Owner: true, Event: agentrun.Event{Kind: agentrun.KindMessage, Text: big}},
		{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindToolResult, Text: big}},
		{Turn: 1, Event: agentrun.Event{Kind: agentrun.KindMessage, Text: big}},
	}
	got := TrimTeamSessionRecords(recs)
	if got[0].Event.Text != big {
		t.Fatalf("owner prompt was truncated: len=%d want %d", len(got[0].Event.Text), len(big))
	}
	if len(got[1].Event.Text) >= len(big) {
		t.Fatalf("tool result should be truncated: len=%d", len(got[1].Event.Text))
	}
	if got[2].Event.Text != big {
		t.Fatalf("assistant prose was truncated: len=%d want %d", len(got[2].Event.Text), len(big))
	}
}
