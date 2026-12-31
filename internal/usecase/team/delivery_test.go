package team

import (
	"context"
	"testing"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
)

func TestDeliveryScheduler(t *testing.T) {
	for _, tc := range []struct {
		name   string
		pr     bool
		stages []string
	}{
		{"local", false, []string{"develop", "review", "fix", "review"}},
		{"remote", true, []string{"develop", "review", "fix", "review", "publish", "checks", "checks", "fix", "review", "publish", "checks"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			r := &memoryRepo{s: domain.State{Version: 1, Autonomy: "autonomous", Members: domain.DefaultMembers(), MaxActive: 2, DeliveryPolicies: map[string]domain.DeliveryPolicy{"project": {AutoPR: tc.pr}}}}
			e := &fleetExecutor{rows: map[string]Observation{}}
			u := New(r, e)
			now := time.Now().UTC()
			u.now = func() time.Time { return now }
			_, err := u.Add(ctx, domain.Job{Title: "Build", Prompt: "Implement", WorkspaceID: "project", WorkflowID: "team_goal", MemberID: "engineer", Sandbox: "workspace-write"})
			if err != nil {
				t.Fatal(err)
			}
			var deliveryID string
			for i, stage := range tc.stages {
				now = now.Add(6 * time.Minute)
				tick(t, u)
				tick(t, u)
				if len(e.prepared) != i+1 {
					t.Fatalf("%d %s: got %d dispatches, last job %+v", i, stage, len(e.prepared), r.s.Jobs[len(r.s.Jobs)-1])
				}
				j := r.s.Jobs[len(r.s.Jobs)-1]
				if j.Delivery == nil || j.Delivery.Stage != stage || j.Delivery.AutoPR != tc.pr || j.WorkspaceID != "project" {
					t.Fatalf("step %d: %+v", i, j)
				}
				if i == 0 {
					deliveryID = j.Delivery.ID
				}
				if deliveryID != j.Delivery.ID {
					t.Fatal("lost worktree binding")
				}
				ev := domain.ReportEvent{Verdict: "pass", Key: j.TaskID + "/1", RunID: j.TaskID}
				switch stage {
				case "review":
					if j.MemberID != "reviewer" || j.Sandbox != "read-only" {
						t.Fatal("review must be independent and read only")
					}
					ev.Report.Review = "approved"
					if i == 1 {
						ev.Report.Review = "changes_requested"
					}
				case "publish":
					if j.Delivery.ReviewTask == "" {
						t.Fatal("no approval reference")
					}
				case "checks":
					ev.Report.Recommendation = "passed"
					if i == 5 {
						ev.Report.Recommendation = "pending"
					}
					if i == 6 {
						ev.Report.Recommendation = "failed"
					}
				}
				e.rows[j.TaskID] = Observation{Status: "completed", RunID: j.TaskID, Summary: "result", Reports: []domain.ReportEvent{ev}}
				tick(t, u)
				// Resume from persisted state after every transition.
				u = New(r, e)
				u.now = func() time.Time { return now }
			}
			tick(t, u)
			if len(e.prepared) != len(tc.stages) {
				t.Fatal("unexpected extra tasks")
			}
		})
	}
}

func TestDeliveryPolicyAndBounds(t *testing.T) {
	u := New(&memoryRepo{}, &fleetExecutor{})
	s := domain.State{Autonomy: "autonomous", DeliveryPolicies: map[string]domain.DeliveryPolicy{"other": {AutoPR: true}}}
	j := domain.Job{ID: "a", MemberID: "engineer", WorkspaceID: "project", Sandbox: "read-only"}
	u.startDelivery(t.Context(), s, &j)
	if j.Delivery != nil {
		t.Fatal("read-only goal should not deliver")
	}
	j.Sandbox = "workspace-write"
	u.startDelivery(t.Context(), s, &j)
	if j.Delivery == nil || j.Delivery.AutoPR {
		t.Fatal("cross-project publication")
	}
	j.Delivery.Stage = "review"
	j.Delivery.Round = 3
	j.Enabled = true
	s.Jobs = []domain.Job{j}
	u.advanceDelivery(&s, 0, Observation{Status: "completed", Reports: []domain.ReportEvent{{Verdict: "pass", Report: domain.Report{Review: "changes_requested"}}}})
	if len(s.Jobs) != 1 || len(s.Feed) != 1 {
		t.Fatal("did not stop after three repairs")
	}
	j.Delivery.AutoPR = true
	if DeliveryAllowed(s, j) {
		t.Fatal("revoked policy ignored")
	}
}

type scanHost struct{ *fleetExecutor }

func (scanHost) BriefingProjects(context.Context) ([]string, error) { return []string{"b", "a"}, nil }

func TestDeliveryIdleRoundRobinAndBoundedWork(t *testing.T) {
	ctx := context.Background()
	u := New(&memoryRepo{}, scanHost{&fleetExecutor{}})
	now := time.Now()
	u.now = func() time.Time { return now }
	s := domain.State{AutoBriefing: true, Autonomy: "autonomous", Members: domain.DefaultMembers(), DeliveryDefaults: domain.DeliveryPolicy{Proactive: true}, DeliveryPolicies: map[string]domain.DeliveryPolicy{"b": {}}}
	if !u.maybeScheduleAutoBriefing(ctx, &s) || s.Jobs[0].WorkspaceID != "a" || s.Jobs[0].Sandbox != "read-only" {
		t.Fatal("no initial read-only scan")
	}
	ev := domain.ReportEvent{Key: "scan", Verdict: "delegate", Report: domain.Report{FollowUps: []domain.FollowUp{{Title: "Bug", Prompt: "test", MemberID: "lead"}, {Title: "Another", Prompt: "more"}}}}
	u.reconcileReports(&s, 0, []domain.ReportEvent{ev, ev})
	if len(s.Jobs) != 2 || s.Jobs[1].MemberID != "engineer" || s.Jobs[1].Sandbox != "workspace-write" || s.Jobs[1].Source != "proactive" {
		t.Fatal("expected a single scoped engineering assignment")
	}
	for i := range s.Jobs {
		s.Jobs[i].Status = "completed"
	}
	now = now.Add(13 * time.Hour)
	if !u.maybeScheduleAutoBriefing(ctx, &s) || s.Jobs[0].WorkspaceID != "b" || s.Jobs[0].Source == "autonomous-scan" {
		t.Fatal("expected next project without write authorization")
	}
}

func (scanHost) HasGitHubOrigin(_ context.Context, id string) bool { return id == "github" }

func TestDeliveryGlobalDefaults(t *testing.T) {
	r := &memoryRepo{s: domain.State{Version: 1, Autonomy: "autonomous"}}
	u := New(r, scanHost{&fleetExecutor{}})
	on, off := true, false
	update := func(p PolicyPatch) {
		t.Helper()
		if err := u.UpdatePolicy(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
	update(PolicyPatch{DeliveryGlobal: true, AutoPR: &on, Proactive: &on})
	if r.s.DeliveryPolicyFor(domain.RoutineWorkspace).AutoPR || r.s.DeliveryPolicyFor("").Proactive {
		t.Fatal("global default leaked to non-project scope")
	}
	develop := func(id string) domain.Job {
		j := domain.Job{ID: id, WorkspaceID: id, MemberID: "engineer", Sandbox: "workspace-write"}
		u.startDelivery(t.Context(), r.s, &j)
		return j
	}
	j := develop("github")
	if !j.Delivery.AutoPR || develop("gitlab").Delivery.AutoPR {
		t.Fatal("global PR policy should apply only to GitHub repos")
	}
	update(PolicyPatch{DeliveryProject: "github", AutoPR: &off})
	if DeliveryAllowed(r.s, j) || !r.s.DeliveryPolicyFor("github").Proactive || develop("github").Delivery.AutoPR {
		t.Fatal("exception must revoke publication and preserve effective proactive setting")
	}
	update(PolicyPatch{DeliveryGlobal: true, Proactive: &off})
	if !r.s.DeliveryPolicyFor("github").Proactive || r.s.DeliveryPolicyFor("new").Proactive {
		t.Fatal("global update changed exception or was not inherited")
	}
	update(PolicyPatch{DeliveryProject: "github", InheritDelivery: true})
	if !develop("github").Delivery.AutoPR || r.s.DeliveryPolicyFor("github").Proactive {
		t.Fatal("expected global settings after reset")
	}
	update(PolicyPatch{DeliveryGlobal: true, AutoPR: &off})
	if DeliveryAllowed(r.s, j) {
		t.Fatal("global revocation ignored")
	}
}
