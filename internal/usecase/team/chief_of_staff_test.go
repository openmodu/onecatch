package team

import (
	"context"
	"strings"
	"testing"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
)

func TestChiefOfStaffRequestBriefingDedupesAndRespectsOpenDecision(t *testing.T) {
	repo := &memoryRepo{s: domain.State{Version: 1, Members: domain.DefaultMembers()}}
	exec := &brainTestExecutor{observed: map[string]Observation{}}
	u := New(repo, exec)
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	u.now = func() time.Time { return now }

	job, err := u.RequestBriefing(context.Background(), "ws1")
	if err != nil {
		t.Fatal(err)
	}
	if job.Kind != "briefing" || job.WorkflowID != "team_chief_of_staff" || job.Sandbox != "read-only" || job.MemberID != "chief-of-staff" {
		t.Fatalf("unexpected briefing job: %+v", job)
	}
	if _, err := u.RequestBriefing(context.Background(), "ws1"); err == nil {
		t.Fatal("duplicate briefing should be rejected while scheduled")
	}

	// Complete the briefing job, but leave an open decision attached to it.
	repo.s.Jobs[0].Status = "completed"
	repo.s.Decisions = append(repo.s.Decisions, domain.Decision{
		ID:       "dec_brief",
		JobID:    job.ID,
		Question: "本周优先推进哪两项？",
		Options:  []string{"1, 2（推荐）", "暂不执行"},
	})
	if _, err := u.RequestBriefing(context.Background(), "ws1"); err == nil {
		t.Fatal("open briefing decision should block another briefing")
	}
}

func TestAutoBriefingRunsWhenIdleAfterCooldown(t *testing.T) {
	repo := &memoryRepo{s: domain.State{
		Version:      1,
		AutoBriefing: true,
		Members:      domain.DefaultMembers(),
		Jobs: []domain.Job{{
			ID:          "old_done",
			Title:       "旧任务",
			WorkspaceID: "ws1",
			WorkflowID:  "team_lead",
			Sandbox:     "workspace-write",
			Status:      "completed",
		}},
	}}
	exec := &brainTestExecutor{observed: map[string]Observation{}}
	u := New(repo, exec)
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	u.now = func() time.Time { return now }

	if err := u.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(repo.s.Jobs) != 2 || repo.s.Jobs[0].Kind != "briefing" {
		t.Fatalf("expected auto briefing queued on idle, got: %+v", repo.s.Jobs)
	}
	// Mark completed and tick within 12h cooldown -> should not mint another.
	repo.s.Jobs[0].Status = "completed"
	repo.s.Jobs[0].TaskID = ""
	now = now.Add(3 * time.Hour)
	if err := u.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(repo.s.Jobs) != 2 {
		t.Fatalf("auto briefing violated 12h cooldown: %d jobs", len(repo.s.Jobs))
	}
}

func TestLayeredMemoryInjectionOrderAndHardGates(t *testing.T) {
	state := domain.State{
		Members: domain.DefaultMembers(),
		Memories: []domain.Memory{
			{ID: "m1", Category: domain.MemoryLessons, Text: "用独立临时库跑测试", Approved: true},
			{ID: "m2", Category: domain.MemoryFocus, Text: "本周打磨团队频道", Approved: true},
			{ID: "m3", Category: domain.MemoryPrinciples, Text: "不绕过架构边界", Approved: true},
			{ID: "m4", Category: domain.MemoryTaste, Text: "界面安静克制", Approved: true},
		},
	}
	prepared := executionContext(state, domain.Job{WorkspaceID: "ws1", Sandbox: "workspace-write"})
	focusIdx := strings.Index(prepared.Context, "[当前重心] 记忆：本周打磨团队频道")
	princIdx := strings.Index(prepared.Context, "[工作原则] 记忆：不绕过架构边界")
	tasteIdx := strings.Index(prepared.Context, "[品味偏好] 记忆：界面安静克制")
	lessonIdx := strings.Index(prepared.Context, "[经验教训] 记忆：用独立临时库跑测试")
	if !(focusIdx > 0 && focusIdx < princIdx && princIdx < tasteIdx && tasteIdx < lessonIdx) {
		t.Fatalf("memories not injected in focus->principles->taste->lessons order:\n%s", prepared.Context)
	}
	if !strings.Contains(prepared.Context, "硬门控") {
		t.Fatalf("write-capable team job missing hard gate prompt note")
	}

	tools := domain.DisallowedToolsForGates(nil)
	if !strings.Contains(strings.Join(tools, ","), "Bash(gh pr merge:*)") {
		t.Fatalf("expected merge gate locked by default: %v", tools)
	}
	unlocked := domain.DisallowedToolsForGates([]string{domain.GateMerge})
	if strings.Contains(strings.Join(unlocked, ","), "Bash(gh pr merge:*)") {
		t.Fatalf("expected merge gate unlocked when approved: %v", unlocked)
	}
	if !strings.Contains(strings.Join(unlocked, ","), "Bash(gh repo delete:*)") {
		t.Fatalf("permanent gate must stay locked: %v", unlocked)
	}
}
