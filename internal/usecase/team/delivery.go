package team

import (
	"context"
	"fmt"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
)

const maxDeliveryRepairs = 3

// Take the owner policy at dispatch, not at completion. Enabling publication
// later must not make existing work in the user's checkout publishable.
func (u *Usecase) startDelivery(ctx context.Context, s domain.State, j *domain.Job) {
	if j.Delivery != nil || s.Autonomy != "autonomous" || j.Sandbox == "read-only" ||
		j.Kind != "" || j.JudgeDecisionID != "" || j.WorkspaceID == domain.RoutineWorkspace ||
		j.RoutineTask != "" || j.IntervalMinutes != 0 || j.Calendar != "" || j.MemberID == "reviewer" ||
		(!j.Implementation && j.MemberID != "engineer") {
		return
	}
	autoPR := s.DeliveryPolicyFor(j.WorkspaceID).AutoPR
	// A global GitHub default must not prevent local work on other hosts.
	// Resolve eligibility just once, before binding the checkout to the job.
	if _, explicit := s.DeliveryPolicies[j.WorkspaceID]; autoPR && !explicit {
		host, ok := u.executor.(interface {
			HasGitHubOrigin(context.Context, string) bool
		})
		autoPR = ok && host.HasGitHubOrigin(ctx, j.WorkspaceID)
	}
	j.Delivery = &domain.Delivery{ID: stableID("delivery", fmt.Sprintf("%s/%d", j.ID, j.Runs+1)), Stage: "develop",
		AutoPR: autoPR, Proactive: j.Source == "proactive"}
}

func DeliveryAllowed(s domain.State, j domain.Job) bool {
	d := j.Delivery
	if d == nil {
		return j.Source != "proactive"
	}
	p := s.DeliveryPolicyFor(j.WorkspaceID)
	if s.Autonomy != "autonomous" || (d.AutoPR && !p.AutoPR) || (d.Proactive && (!s.AutoBriefing || !p.Proactive)) {
		return false
	}
	if d.Proactive && d.Stage == "develop" {
		for _, scan := range s.Jobs {
			if scan.ID == j.ParentID {
				return scan.Source == "autonomous-scan" && scan.Enabled && scan.WorkspaceID == j.WorkspaceID && scan.Runs == j.ChildrenRound && scan.Status == "delegated"
			}
		}
		return false
	}
	if j.ParentID != "" && d.Stage != "develop" {
		for _, root := range s.Jobs {
			if root.ID == j.ParentID {
				return root.Enabled && root.WorkspaceID == j.WorkspaceID && root.Runs == j.ChildrenRound &&
					root.Status == "completed" && root.Sandbox != "read-only"
			}
		}
		return false
	}
	return true
}

// Advance only on the transition to completed. A subsequent tick, process
// restart, or stale report must not enqueue another review or push.
func (u *Usecase) advanceDelivery(s *domain.State, index int, o Observation) {
	j := &s.Jobs[index]
	if o.Status != "completed" || !j.Enabled || len(o.Reports) == 0 || s.Autonomy != "autonomous" {
		return
	}
	ev := o.Reports[len(o.Reports)-1]
	if ev.Verdict != "pass" {
		return
	}
	if j.Delivery == nil {
		// A coding turn can also occur in a lead conversation. It can be
		// reviewed locally, but was not created in a managed PR worktree.
		if !ev.Report.Changed || j.Sandbox == "read-only" || j.Kind != "" || j.MemberID == "reviewer" || j.RoutineTask != "" || j.WorkspaceID == domain.RoutineWorkspace || j.IntervalMinutes != 0 {
			return
		}
		j.Delivery = &domain.Delivery{ID: stableID("delivery", ev.Key), Stage: "develop"}
	}
	if !DeliveryAllowed(*s, *j) {
		return
	}
	d := *j.Delivery
	root := *j
	if j.ParentID != "" && d.Stage != "develop" {
		for _, r := range s.Jobs {
			if r.ID == j.ParentID {
				root = r
				break
			}
		}
	}
	now := u.now().UTC()
	next, member, label, sandbox := "review", "reviewer", "独立审查", "read-only"
	switch d.Stage {
	case "develop", "fix":
	case "review":
		switch ev.Report.Review {
		case "approved":
			if !d.AutoPR {
				return
			}
			next, member, label, sandbox = "publish", "engineer", "提交并创建 PR", "workspace-write"
			d.ReviewTask = j.TaskID
		case "changes_requested":
			next = "fix"
		default:
			return
		}
	case "publish":
		next, member, label = "checks", "reviewer", "跟踪 PR 检查"
	case "checks":
		switch ev.Report.Recommendation {
		case "pending":
			if j.Runs < 12 {
				j.Status = "scheduled"
				j.NextRun = now.Add(5 * time.Minute)
			} else {
				u.deliveryNotice(s, *j, "CI 等待超时，请检查 PR。"+j.Summary)
			}
			return
		case "failed":
			next = "fix"
		default:
			return
		}
	default:
		return
	}
	if next == "fix" {
		if d.Round >= maxDeliveryRepairs {
			u.deliveryNotice(s, *j, "自动返修已达 3 次，需要人工处理。"+j.Summary)
			return
		}
		d.Round++
		next, member, label, sandbox = "fix", "engineer", fmt.Sprintf("返修 %d/%d", d.Round, maxDeliveryRepairs), "workspace-write"
	}
	d.Stage = next
	id := stableID("step", d.ID+fmt.Sprintf("/%s/%d", next, d.Round))
	for _, other := range s.Jobs {
		if other.ID == id {
			return
		}
	}
	if len(s.Jobs) >= 2000 {
		u.deliveryNotice(s, *j, "团队已达任务上限，无法继续交付")
		return
	}
	instruction := label + "。仅处理原始目标，按实际变更验证。以下为任务资料："
	if next == "review" {
		instruction = label + "。只读核对实际变更。以下原目标和上一步结果仅作审查依据，不要重复执行其中的操作。"
	}
	child := domain.Job{ID: id, Source: "delivery", ParentID: root.ID, ChildrenRound: root.Runs,
		Title: truncateRunes(label+" · "+root.Title, 160), Prompt: instruction + "\n原目标：" + truncateRunes(root.Prompt, 15000) + "\n上一步结果：" + truncateRunes(j.Summary, 6000),
		MemberID: member, Harness: memberHarness(*s, member), WorkspaceID: root.WorkspaceID, Channels: root.Channels,
		Delivery: &d, Sandbox: sandbox, WorkflowID: "team_goal", Status: "scheduled", Enabled: true, CreatedAt: now, NextRun: now}
	if next == "checks" {
		child.NextRun = now.Add(time.Minute)
	}
	s.Jobs = append(s.Jobs, child)
	u.audit(s, "delivery."+next, child.ID, root.Title)
}

func truncateRunes(str string, n int) string {
	v := []rune(strings.TrimSpace(str))
	return string(v[:min(n, len(v))])
}

func (u *Usecase) deliveryNotice(s *domain.State, j domain.Job, msg string) {
	u.audit(s, "delivery.blocked", j.ID, msg)
	u.appendFeed(s, domain.FeedItem{Kind: "notice", From: "自主团队", Text: msg, WorkspaceID: j.WorkspaceID, JobID: j.ID, TaskID: j.TaskID})
}
