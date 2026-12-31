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

func TestBriefingDelegationUsesChosenMember(t *testing.T) {
	u, r, e, id := fleetFixture(t)
	r.s.Autonomy = "autonomous"
	r.s.Jobs[0].Kind = "briefing"
	r.s.Jobs[0].MemberID = "chief-of-staff"
	r.s.Jobs[0].Sandbox = "read-only"
	for i, m := range r.s.Members {
		if m.ID == "engineer" {
			r.s.Members[i].Harness = "dsh"
			r.s.Members[i].Model = "test-model"
		}
	}
	o := e.rows[id]
	o.Status = "paused"
	o.Reports = []domain.ReportEvent{{Key: id + "/6", RunID: o.RunID, Verdict: "ask_human", Question: "候选行动\n1. [engineer] 清理复审建议 — 验证修改\n2. [reviewer] 独立复审", Report: domain.Report{Options: []string{"1（推荐）", "暂不执行"}}}}
	e.rows[id] = o
	tick(t, u)
	if len(r.s.Decisions) != 1 {
		t.Fatalf("missing menu: %+v", r.s.Decisions)
	}
	if err := u.ResolveDecision(t.Context(), r.s.Decisions[0].ID, "1（推荐）"); err != nil {
		t.Fatal(err)
	}
	o.Status = "delegated"
	o.Reports = []domain.ReportEvent{{Key: id + "/7", RunID: o.RunID, Verdict: "delegate", Report: domain.Report{FollowUps: []domain.FollowUp{{Title: "检查修复项", Prompt: "检查当前改动"}}}}}
	e.rows[id] = o
	tick(t, u)
	tick(t, u)
	if len(e.prepared) != 2 || len(r.s.Jobs) != 2 {
		t.Fatalf("unexpected jobs: %+v", r.s.Jobs)
	}
	child := e.prepared[1]
	if child.MemberID != "engineer" || child.Harness != "dsh" || child.Model != "test-model" || child.Sandbox != "read-only" || child.Delivery != nil {
		t.Fatalf("wrong role, model or access: %+v", child)
	}
	e.rows[r.s.Jobs[1].TaskID] = Observation{Status: "completed", RunID: "child", Summary: "检查完成"}
	tick(t, u)
	last := r.s.Feed[len(r.s.Feed)-1]
	if last.From != "工程师" || last.JobID != child.ID {
		t.Fatalf("wrong outcome: %+v", last)
	}
}

func TestDelegatedMemberResolution(t *testing.T) {
	for _, tc := range []struct{ name, answer, explicit, previous, want string }{
		{"explicit wins", "1", "reviewer", "p/1", "reviewer"},
		{"display name", "2", "", "p/1", "researcher"},
		{"multiple", "1, 2（推荐）", "", "p/1", "engineer,researcher"},
		{"older decision", "1", "", "p/3", "lead"},
		{"free text", "1 先等等", "", "p/1", "lead"},
		{"unknown member", "3", "", "p/1", "missing"},
		{"missing selection", "4", "", "p/1", "lead"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, r, _, _ := fleetFixture(t)
			parent := &r.s.Jobs[0]
			parent.Kind = "briefing"
			parent.ProcessedReports = []string{tc.previous}
			r.s.Decisions = []domain.Decision{{Kind: "menu", JobID: parent.ID, TaskID: parent.TaskID, RunID: "p", ReportKey: "p/1", Applied: true, Question: "1. [engineer] 修复\n2. [研究员] 调研\n3. [missing] 其他", Answer: tc.answer}}
			follow := []domain.FollowUp{{Title: "检查", Prompt: "检查", MemberID: tc.explicit}}
			if tc.name == "multiple" {
				follow = append(follow, domain.FollowUp{Title: "调研", Prompt: "调研"})
			}
			u.reconcileReports(&r.s, 0, []domain.ReportEvent{{Key: "p/4", RunID: "p", Verdict: "delegate", Report: domain.Report{FollowUps: follow}}})
			var got []string
			for _, j := range r.s.Jobs[1:] {
				got = append(got, j.MemberID)
				if j.MemberID == "missing" && validateMember(r.s, j) == nil {
					t.Fatal("unknown role accepted")
				}
			}
			if strings.Join(got, ",") != tc.want {
				t.Fatalf("got %v want %s", got, tc.want)
			}
		})
	}
}

func TestBriefingDisabledMemberDoesNotFallBackToLead(t *testing.T) {
	u, r, e, id := fleetFixture(t)
	r.s.Autonomy = "autonomous"
	for i := range r.s.Members {
		if r.s.Members[i].ID == "engineer" {
			r.s.Members[i].Enabled = false
		}
	}
	parent := &r.s.Jobs[0]
	parent.Kind = "briefing"
	parent.ProcessedReports = []string{"p/1"}
	r.s.Decisions = []domain.Decision{{Kind: "menu", JobID: parent.ID, TaskID: parent.TaskID, RunID: "p", ReportKey: "p/1", Applied: true, Question: "1. [engineer] 修复问题", Answer: "1"}}
	e.rows[id] = Observation{Status: "delegated", RunID: "p", Reports: []domain.ReportEvent{{Key: "p/2", RunID: "p", Verdict: "delegate", Report: domain.Report{FollowUps: []domain.FollowUp{{Title: "修复", Prompt: "修复"}}}}}}
	tick(t, u)
	tick(t, u)
	if len(e.prepared) != 1 || len(r.s.Jobs) != 2 || r.s.Jobs[1].MemberID != "engineer" || r.s.Jobs[1].Status != "attention" {
		t.Fatalf("disabled member silently replaced or dispatched: %+v", r.s.Jobs)
	}
}
