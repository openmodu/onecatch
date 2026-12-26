package team

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
)

type gateCaptureExecutor struct {
	brainTestExecutor
	lastGateOverride bool
	resumed          int
}

func (e *gateCaptureExecutor) ResumeWithGateOverride(_ context.Context, id, _ string, gateOverride bool, _ []string) error {
	e.resumed++
	e.lastGateOverride = gateOverride
	obs := e.observed[id]
	obs.Status = "running"
	e.observed[id] = obs
	return nil
}

func TestDecisionDedupeMenuSupersedeAndGateOverride(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	repo := &memoryRepo{s: domain.State{
		Version:      1,
		JudgeEnabled: true,
		Members:      domain.DefaultMembers(),
		Jobs: []domain.Job{
			{ID: "brief_old", Kind: "briefing", Title: "旧巡检", WorkspaceID: "ws1", WorkflowID: "team_chief_of_staff", Sandbox: "read-only", Status: "paused", TaskID: "t_old", Enabled: true, ProcessedReports: []string{"r_old/brief/1"}},
			{ID: "brief_new", Kind: "briefing", Title: "新巡检", WorkspaceID: "ws1", WorkflowID: "team_chief_of_staff", Sandbox: "read-only", Status: "paused", TaskID: "t_new", Enabled: true},
			{ID: "release_job", Title: "合并发布 PR", WorkspaceID: "ws1", WorkflowID: "team_lead", Sandbox: "workspace-write", Status: "paused", TaskID: "t_rel", Enabled: true},
		},
		Decisions: []domain.Decision{
			{ID: "dec_old_menu", Kind: "menu", JobID: "brief_old", TaskID: "t_old", RunID: "r_old", ReportKey: "r_old/brief/1", Question: "昨天做什么？"},
		},
	}}
	exec := &gateCaptureExecutor{
		brainTestExecutor: brainTestExecutor{observed: map[string]Observation{
			"t_old": {
				Status: "paused",
				RunID:  "r_old",
				Reports: []domain.ReportEvent{{
					Key:      "r_old/brief/1",
					RunID:    "r_old",
					Verdict:  "ask_human",
					Question: "昨天做什么？",
				}},
			},
			"t_new": {
				Status: "paused",
				RunID:  "r_new",
				Reports: []domain.ReportEvent{{
					Key:      "r_new/brief/1",
					RunID:    "r_new",
					Verdict:  "ask_human",
					Question: "今天优先哪两项？",
					Report:   domain.Report{Options: []string{"1, 2（推荐）", "暂不执行"}, Recommendation: "1, 2（推荐）"},
				}},
			},
			"t_rel": {
				Status: "paused",
				RunID:  "r_rel",
				Reports: []domain.ReportEvent{{
					Key:      "r_rel/lead/1",
					RunID:    "r_rel",
					Verdict:  "ask_human",
					Question: "是否合并 PR #42？",
					Report:   domain.Report{Options: []string{"A：合并", "B：暂不"}, Recommendation: "A：合并"},
				}},
			},
		}},
	}
	u := New(repo, exec)
	u.now = func() time.Time { return now }

	if err := u.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Old menu must be superseded and its job cancelled; no shadow judge created for menu.
	if !repo.s.Decisions[0].Closed || repo.s.Decisions[0].SupersededBy == "" {
		t.Fatalf("old menu was not superseded: %+v", repo.s.Decisions[0])
	}
	if repo.s.Jobs[0].Status != "cancelled" {
		t.Fatalf("superseded briefing job should be cancelled, got %q", repo.s.Jobs[0].Status)
	}
	for _, j := range repo.s.Jobs {
		if j.JudgeDecisionID != "" && j.JudgeDecisionID == repo.s.Decisions[0].SupersededBy {
			t.Fatal("shadow judge must never run on Chief of Staff menu cards")
		}
	}

	// Same task asking again refreshes the open card instead of creating a duplicate.
	exec.observed["t_rel"] = Observation{
		Status: "paused",
		RunID:  "r_rel",
		Reports: []domain.ReportEvent{{
			Key:      "r_rel/lead/2",
			RunID:    "r_rel",
			Verdict:  "ask_human",
			Question: "是否合并 PR #42（已补齐测试）？",
			Report:   domain.Report{Options: []string{"A：合并", "B：暂不"}},
		}},
	}
	if err := u.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	relCards := 0
	var relDecID string
	for _, d := range repo.s.Decisions {
		if d.TaskID == "t_rel" && !d.Closed {
			relCards++
			relDecID = d.ID
		}
	}
	if relCards != 1 {
		t.Fatalf("expected 1 refreshed card for t_rel, got %d", relCards)
	}

	// Approving with unlockGates passes gateOverride=true to ResumeWithGateOverride.
	if err := u.ResolveDecisionWithOptions(context.Background(), relDecID, "A：合并", true); err != nil {
		t.Fatal(err)
	}
	if exec.resumed != 1 || !exec.lastGateOverride {
		t.Fatalf("expected gateOverride=true on resume, got resumed=%d override=%v", exec.resumed, exec.lastGateOverride)
	}

	// Verify permanent + extra gates remain locked even under override.
	relaxed := domain.DisallowedTools(true, []string{"Bash(docker push:*)"})
	if strings.Contains(strings.Join(relaxed, ","), "gh pr merge") {
		t.Fatalf("approvable merge gate should be relaxed under override: %v", relaxed)
	}
	for _, mustStay := range []string{"Bash(pkill:*)", "Bash(killall:*)", "Bash(gh repo delete:*)", "Bash(docker push:*)"} {
		if !slices.Contains(relaxed, mustStay) {
			t.Fatalf("permanent/extra gate %q leaked under override: %v", mustStay, relaxed)
		}
	}
}

func TestBriefingAllowanceFeedbackAndWorkChannels(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	repo := &memoryRepo{s: domain.State{Version: 1, Members: domain.DefaultMembers()}}
	exec := &brainTestExecutor{observed: map[string]Observation{}}
	u := New(repo, exec)
	u.now = func() time.Time { return now }

	// Reject path traversal channel slugs.
	if _, err := u.SaveChannel(context.Background(), domain.Channel{Slug: "../../evil", Name: "evil"}); err == nil {
		t.Fatal("path traversal channel slug should be rejected")
	}

	// Read-only owner ceiling cannot be escalated by brain model output.
	brain := &fakeBrainRunner{
		reply: `{"reply":"开始处理","actions":[{"type":"create_goal","title":"越权尝试","prompt":"测试权限上限","workspaceId":"ws1","sandbox":"workspace-write"}]}`,
	}
	if _, err := u.Chat(context.Background(), domain.BrainRequest{
		Text:        "看看代码",
		WorkspaceID: "ws1",
		Sandbox:     "read-only",
	}, brain); err != nil {
		t.Fatal(err)
	}
	if len(repo.s.Jobs) == 0 || repo.s.Jobs[0].Sandbox != "read-only" {
		t.Fatalf("brain escalated past read-only ceiling: %+v", repo.s.Jobs)
	}

	// Create and resolve topic channels.
	ch, err := u.SaveChannel(context.Background(), domain.Channel{Name: "发布质量", Goal: "保障发版与回归测试"})
	if err != nil || ch.Slug == "" {
		t.Fatalf("SaveChannel failed: %+v %v", ch, err)
	}
	slugs := resolveChannels(&repo.s, []domain.ChannelPick{
		{Name: ch.Slug},
		{Name: "新主题", Goal: "追踪性能基准"},
		{Name: "没有目标的拼写错误"},
	}, now)
	if len(slugs) != 2 {
		t.Fatalf("expected 2 resolved channels, got %v", slugs)
	}

	// Routine can only flag blockers; non-blocker is dropped from briefing.
	routineJob := domain.Job{ID: "r1", MemberID: "reviewer", Source: "routine", IntervalMinutes: 60}
	if tag := u.briefForOutcome(&repo.s, routineJob, &domain.Attention{Reason: "milestone", Why: "nice"}); tag != nil {
		t.Fatalf("routine milestone should not enter briefing: %+v", tag)
	}
	tag := u.briefForOutcome(&repo.s, routineJob, &domain.Attention{Reason: "blocker", Why: "CI blocked"})
	if tag == nil || tag.Tag != "flag" || tag.Reason != "blocker" {
		t.Fatalf("routine blocker should enter briefing: %+v", tag)
	}
	u.appendFeed(&repo.s, domain.FeedItem{ID: "feed_flag_1", Kind: "result", From: "审查员", Text: "CI 阻断", Channels: []string{ch.Slug}, Brief: tag})

	// Owner marks it "not important" -> cuts reviewer's daily flag allowance.
	if err := u.BriefingFeedback(context.Background(), "feed_flag_1", false); err != nil {
		t.Fatal(err)
	}
	if left := repo.s.Attention.FlagsLeft("reviewer", now); left != 0 {
		t.Fatalf("expected 0 flags left after 1 used + 1 noise penalty, got %d", left)
	}
	// Marking useful restores 1 slot.
	if err := u.BriefingFeedback(context.Background(), "feed_flag_1", true); err != nil {
		t.Fatal(err)
	}
	if left := repo.s.Attention.FlagsLeft("reviewer", now); left != 1 {
		t.Fatalf("expected 1 flag left after useful feedback, got %d", left)
	}

	// Mark read clears unread count.
	u.appendFeed(&repo.s, domain.FeedItem{ID: "feed_u1", Kind: "notice", From: "团队", Text: "未读通知", Channels: []string{ch.Slug}})
	if err := u.MarkFeedRead(context.Background(), ch.Slug); err != nil {
		t.Fatal(err)
	}
	for _, f := range repo.s.Feed {
		if f.ID == "feed_u1" && !f.Read {
			t.Fatal("MarkFeedRead did not mark channel item read")
		}
	}
}

func TestStallWatchdogCompensatesHostSleep(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	repo := &memoryRepo{s: domain.State{
		Version:    1,
		LastTickAt: now,
		Jobs: []domain.Job{{
			ID:             "j_run",
			Title:          "长耗时重构",
			Status:         "running",
			LastActivityAt: now,
		}},
	}}
	exec := &brainTestExecutor{observed: map[string]Observation{}}
	u := New(repo, exec)

	// Host sleeps for 2 hours -> gap > 3*tick -> credited back, must NOT alert as stalled.
	now = now.Add(2 * time.Hour)
	u.now = func() time.Time { return now }
	u.checkStalledJobs(&repo.s, 5*time.Second, 45*time.Minute)
	if repo.s.Jobs[0].StallNotified {
		t.Fatal("sleep gap should be compensated without false stall alert")
	}

	// Now advance steadily every 5 seconds for 46 minutes with no activity -> MUST alert once.
	for i := 0; i < 46*12; i++ {
		now = now.Add(5 * time.Second)
		u.checkStalledJobs(&repo.s, 5*time.Second, 45*time.Minute)
	}
	if !repo.s.Jobs[0].StallNotified {
		t.Fatal("truly stalled running job should trigger stall notice")
	}
	stallNotices := 0
	for _, f := range repo.s.Feed {
		if strings.Contains(f.Text, "长耗时重构") {
			stallNotices++
		}
	}
	if stallNotices != 1 {
		t.Fatalf("expected 1 stall notice, got %d", stallNotices)
	}
}
