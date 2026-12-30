package team

import (
	"context"
	"fmt"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"strings"
	"testing"
)

type fleetExecutor struct {
	rows     map[string]Observation
	prepared []domain.Job
	resumes  []string
}

func (e *fleetExecutor) Validate(context.Context, domain.Job) error { return nil }
func (e *fleetExecutor) Cancel(_ context.Context, id string, _ *int) error {
	e.rows[id] = Observation{Status: "cancelled", RunID: id}
	return nil
}
func (e *fleetExecutor) Prepare(_ context.Context, j domain.Job) (string, error) {
	e.prepared = append(e.prepared, j)
	id := fmt.Sprint(len(e.prepared))
	e.rows[id] = Observation{Status: "ready", RunID: "run" + id}
	return id, nil
}
func (e *fleetExecutor) Dispatch(_ context.Context, id string) error {
	o := e.rows[id]
	o.Status = "running"
	e.rows[id] = o
	return nil
}
func (e *fleetExecutor) Inspect(_ context.Context, id string) (Observation, error) {
	return e.rows[id], nil
}
func (e *fleetExecutor) Resume(_ context.Context, id, instruction string) error {
	e.resumes = append(e.resumes, instruction)
	o := e.rows[id]
	o.Status = "running"
	o.Reports = nil
	e.rows[id] = o
	return nil
}
func (e *fleetExecutor) PollWait(context.Context, string) (bool, error) { return false, nil }
func fleetFixture(t *testing.T) (*Usecase, *memoryRepo, *fleetExecutor, string) {
	t.Helper()
	r := &memoryRepo{s: domain.State{Version: 1, Autonomy: "onboarding", MaxActive: 2, Members: domain.DefaultMembers()}}
	e := &fleetExecutor{rows: map[string]Observation{}}
	u := New(r, e)
	_, err := u.Add(context.Background(), domain.Job{Title: "Parent", Prompt: "Build feature", WorkspaceID: "project", WorkflowID: "team_goal", Sandbox: "workspace-write"})
	if err != nil {
		t.Fatal(err)
	}
	tick(t, u)
	return u, r, e, r.s.Jobs[0].TaskID
}
func TestDelegationIsDurableBoundedAndRequiresApproval(t *testing.T) {
	u, r, e, parent := fleetFixture(t)
	o := e.rows[parent]
	o.Status = "delegated"
	o.Reports = []domain.ReportEvent{{Key: "parent/1", RunID: o.RunID, Verdict: "delegate", Report: domain.Report{FollowUps: []domain.FollowUp{{Title: "Test", Prompt: "Write tests", MemberID: "engineer"}}}}}
	e.rows[parent] = o
	tick(t, u)
	tick(t, u)
	if len(r.s.Jobs) != 2 || r.s.Jobs[1].Status != "proposed" || len(e.prepared) != 1 {
		t.Fatalf("proposal %+v", r.s.Jobs)
	}
	u = New(r, e)
	tick(t, u)
	if len(r.s.Jobs) != 2 {
		t.Fatal("reopen duplicated child")
	}
	child := r.s.Jobs[1]
	if child.WorkspaceID != "project" || child.Sandbox != "workspace-write" || child.Depth != 1 {
		t.Fatal("child escaped parent bounds")
	}
	if err := u.Action(context.Background(), child.ID, "approve"); err != nil {
		t.Fatal(err)
	}
	tick(t, u)
	task := r.s.Jobs[1].TaskID
	e.rows[task] = Observation{Status: "completed", RunID: "child-run", Summary: "tests passed"}
	tick(t, u)
	tick(t, u)
	if len(e.resumes) != 1 || r.s.Jobs[0].Status != "running" {
		t.Fatalf("parent not resumed: %+v %+v", e.resumes, r.s.Jobs)
	}
}
func TestAssistedOnlyAutoApprovesReadOnlyChildren(t *testing.T) {
	for _, sandbox := range []string{"read-only", "workspace-write"} {
		t.Run(sandbox, func(t *testing.T) {
			u, r, e, id := fleetFixture(t)
			r.s.Autonomy = "assisted"
			r.s.Jobs[0].Sandbox = sandbox
			o := e.rows[id]
			o.Status = "completed"
			o.Reports = []domain.ReportEvent{{Key: "r", Verdict: "pass", Report: domain.Report{FollowUps: []domain.FollowUp{{Title: "check", Prompt: "check"}}}}}
			e.rows[id] = o
			tick(t, u)
			want := "proposed"
			if sandbox == "read-only" {
				want = "scheduled"
			}
			if r.s.Jobs[1].Status != want {
				t.Fatal(r.s.Jobs[1].Status)
			}
		})
	}
}
func TestLessonsNeedConfirmationAndPreserveAudit(t *testing.T) {
	u, r, e, id := fleetFixture(t)
	o := e.rows[id]
	o.Status = "completed"
	o.Reports = []domain.ReportEvent{{Key: "lesson", Verdict: "pass", Report: domain.Report{Lessons: []string{"Use targeted tests"}}}}
	e.rows[id] = o
	tick(t, u)
	tick(t, u)
	if len(r.s.Memories) != 1 || r.s.Memories[0].Approved {
		t.Fatal("unconfirmed lesson became memory")
	}
	if got := executionContext(r.s, r.s.Jobs[0]).Context; strings.Contains(got, "记忆：Use targeted tests") {
		t.Fatal("unapproved memory injected")
	}
	if err := u.MemoryAction(context.Background(), r.s.Memories[0].ID, "approve"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(executionContext(r.s, r.s.Jobs[0]).Context, "记忆：Use targeted tests") {
		t.Fatal("confirmed memory absent")
	}
	if err := u.MemoryAction(context.Background(), r.s.Memories[0].ID, "delete"); err != nil {
		t.Fatal(err)
	}
	if len(r.s.Memories) != 0 || r.s.Audit[len(r.s.Audit)-1].Kind != "memory.deleted" {
		t.Fatal("delete lost audit")
	}
}
func TestDecisionCannotAnswerLaterPauseAndShadowDoesNotResume(t *testing.T) {
	u, r, e, id := fleetFixture(t)
	r.s.JudgeEnabled = true
	o := e.rows[id]
	o.Status = "paused"
	o.Reports = []domain.ReportEvent{{Key: "decision/1", RunID: o.RunID, Verdict: "ask_human", Question: "Choose storage", Report: domain.Report{Options: []string{"A: SQLite", "B: other"}}}}
	e.rows[id] = o
	tick(t, u)
	if len(r.s.Decisions) != 1 || len(r.s.Jobs) != 2 || r.s.Jobs[1].JudgeDecisionID == "" {
		t.Fatal("missing judge task")
	}
	tick(t, u)
	judge := r.s.Jobs[1]
	e.rows[judge.TaskID] = Observation{Status: "completed", RunID: "judge-run", Reports: []domain.ReportEvent{{Key: "judge/1", Verdict: "pass", Report: domain.Report{Recommendation: "A", Reason: "Matches previous choice"}}}}
	tick(t, u)
	if len(e.resumes) != 0 || r.s.Decisions[0].ShadowAnswer != "A" {
		t.Fatal("shadow judge acted as owner")
	}
	d := r.s.Decisions[0]
	if err := u.ResolveDecision(context.Background(), d.ID, "A: SQLite"); err != nil {
		t.Fatal(err)
	}
	if r.s.Decisions[0].ShadowAgreed == nil || !*r.s.Decisions[0].ShadowAgreed || len(e.resumes) != 1 {
		t.Fatal("decision not scored")
	}
	if err := u.ResolveDecision(context.Background(), d.ID, "B"); err == nil {
		t.Fatal("duplicate answer accepted")
	}
	// A saved unanswered card from another attempt must not address today's pause.
	r.s.Decisions[0].Applied = false
	e.rows[id] = Observation{Status: "paused", RunID: d.RunID, Reports: []domain.ReportEvent{{Key: "decision/2", Verdict: "ask_human"}}}
	if err := u.ResolveDecision(context.Background(), d.ID, "B"); err == nil {
		t.Fatal("late decision crossed attempts")
	}
}
func TestMaxActiveStopsExtraDispatch(t *testing.T) {
	u, r, e, _ := fleetFixture(t)
	r.s.MaxActive = 1
	_, err := u.Add(context.Background(), domain.Job{Title: "Another", Prompt: "work", WorkspaceID: "another", WorkflowID: "team_goal", Sandbox: "read-only"})
	if err != nil {
		t.Fatal(err)
	}
	tick(t, u)
	if len(e.prepared) != 1 {
		t.Fatal("exceeded max active")
	}
}

func TestDelegationLimitAndMemberValidation(t *testing.T) {
	u, r, e, id := fleetFixture(t)
	r.s.Jobs[0].Depth = 4
	o := e.rows[id]
	o.Status = "delegated"
	o.Reports = []domain.ReportEvent{{Key: "too-deep", Verdict: "delegate", Report: domain.Report{FollowUps: []domain.FollowUp{{Title: "more", Prompt: "more"}}}}}
	e.rows[id] = o
	tick(t, u)
	if len(r.s.Jobs) != 1 || len(e.resumes) != 1 || !strings.Contains(e.resumes[0], "未创建") {
		t.Fatal("depth limit silently deadlocked parent")
	}
	j := domain.Job{Title: "bad member", Prompt: "work", WorkspaceID: "project", WorkflowID: "team_goal", Sandbox: "read-only", MemberID: "unknown"}
	if _, err := u.Add(context.Background(), j); err == nil {
		t.Fatal("unknown member accepted")
	}
}
func TestRecurringParentWaitsForPendingChildren(t *testing.T) {
	u, r, e, id := fleetFixture(t)
	r.s.Jobs[0].IntervalMinutes = 60
	o := e.rows[id]
	o.Status = "completed"
	o.Reports = []domain.ReportEvent{{Key: "next", Report: domain.Report{FollowUps: []domain.FollowUp{{Title: "follow up", Prompt: "work"}}}}}
	e.rows[id] = o
	tick(t, u)
	tick(t, u)
	if len(e.prepared) != 1 {
		t.Fatal("recurring parent overlapped unresolved child")
	}
	if err := u.Action(context.Background(), r.s.Jobs[1].ID, "delete"); err == nil {
		t.Fatal("deleted child needed for summary")
	}
}
func TestRepeatingDecisionRequiresExactAuthorization(t *testing.T) {
	u, r, e, id := fleetFixture(t)
	s := &r.s
	s.Autonomy = "autonomous"
	o := e.rows[id]
	o.Status = "paused"
	o.Reports = []domain.ReportEvent{{Key: "later", Verdict: "ask_human", RunID: o.RunID, Question: "Keep format?"}}
	e.rows[id] = o
	old := domain.Decision{ID: "old", JobID: "job", Question: "Keep format?", Options: []string{"yes", "no"}, Answer: "yes", Applied: true, Repeat: true}
	current := domain.Decision{ID: "new", JobID: "job", TaskID: id, RunID: o.RunID, ReportKey: "later", Question: old.Question, Options: []string{"yes", "remove"}, ShadowAnswer: "yes"}
	s.Decisions = []domain.Decision{old, current}
	if err := u.repeatDecisions(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if len(e.resumes) != 0 {
		t.Fatal("changed choices bypassed owner")
	}
	s.Decisions[1].Options = old.Options
	if err := u.repeatDecisions(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if !s.Decisions[1].Automatic || len(e.resumes) != 1 {
		t.Fatal("authorized decision was not delivered")
	}
}

type repairExecutor struct {
	*fleetExecutor
	starts int
}

func (e *repairExecutor) PrepareRepair(context.Context, domain.Job) (string, error) {
	return "repair-task", nil
}
func (e *repairExecutor) StartRepair(context.Context, string) error { e.starts++; return nil }
func TestAutomaticRepairReservedOnceAcrossRestart(t *testing.T) {
	u, r, base, id := fleetFixture(t)
	e := &repairExecutor{fleetExecutor: base}
	u.executor = e
	o := base.rows[id]
	o.Status = "failed"
	base.rows[id] = o
	tick(t, u)
	if e.starts != 0 {
		t.Fatal("repair before opt-in")
	}
	if err := u.SetAutoRepair(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	tick(t, u)
	tick(t, New(r, e))
	if e.starts != 1 || r.s.Jobs[0].RepairTaskID != "repair-task" {
		t.Fatal("repair duplicated or lost after restart")
	}
}

func TestPreviousRoutineExecution(t *testing.T) {
	prev := domain.Job{ID: "one", Source: "routine:report", RoutineTask: "T-1", WorkspaceID: domain.RoutineWorkspace, RoutineAgent: "lead", Status: "completed", TaskID: "ts_first"}
	j := prev
	j.ID = "two"
	j.RoutineTask = "T-2"
	j.TaskID = ""
	state := domain.State{Jobs: []domain.Job{j, prev}}
	if got := executionContext(state, j).PreviousTaskID; got != prev.TaskID {
		t.Fatal(got)
	}
	j.Source = "routine:other"
	if got := executionContext(state, j).PreviousTaskID; got != "" {
		t.Fatal(got)
	}
	j.Source = prev.Source
	j.RoutineAgent = "other"
	if got := executionContext(state, j).PreviousTaskID; got != "" {
		t.Fatal(got)
	}
}
