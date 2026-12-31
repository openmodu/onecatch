// Package team schedules goals without owning agent processes or UI state.
package team

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
)

type Repository interface {
	Lock(context.Context) (func(), error)
	Load() (domain.State, error)
	Save(domain.State) error
}
type Observation struct {
	Status, RunID, Summary string
	Reports                []domain.ReportEvent
}
type Executor interface {
	Cancel(ctx context.Context, taskID string, attempt *int) error
	Resume(context.Context, string, string) error
	PollWait(context.Context, string) (bool, error)
	Validate(context.Context, domain.Job) error
	Prepare(context.Context, domain.Job) (string, error)
	Dispatch(context.Context, string) error
	Inspect(context.Context, string) (Observation, error)
}
type Usecase struct {
	repo     Repository
	executor Executor
	now      func() time.Time
}

func New(repo Repository, executor Executor) *Usecase {
	return &Usecase{repo: repo, executor: executor, now: time.Now}
}
func (u *Usecase) Snapshot(ctx context.Context) (domain.State, error) {
	release, err := u.repo.Lock(ctx)
	if err != nil {
		return domain.State{}, err
	}
	defer release()
	return u.repo.Load()
}
func (u *Usecase) change(ctx context.Context, fn func(*domain.State) error) error {
	release, err := u.repo.Lock(ctx)
	if err != nil {
		return err
	}
	defer release()
	s, err := u.repo.Load()
	if err != nil {
		return err
	}
	if err = fn(&s); err != nil {
		return err
	}
	return u.repo.Save(s)
}
func (u *Usecase) Add(ctx context.Context, j domain.Job) (domain.Job, error) {
	if err := domain.Validate(j); err != nil {
		return domain.Job{}, err
	}
	if err := u.executor.Validate(ctx, j); err != nil {
		return domain.Job{}, err
	}
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return domain.Job{}, err
	}
	source := j.Source
	if source == "" {
		if j.IntervalMinutes > 0 {
			source = "routine"
		} else {
			source = "owner"
		}
	}
	j = domain.Job{Implementation: j.Implementation, ID: "team_" + hex.EncodeToString(b[:]), Kind: j.Kind, Source: source, Channels: j.Channels, Title: j.Title, Prompt: j.Prompt, WorkspaceID: j.WorkspaceID, WorkflowID: j.WorkflowID, Harness: j.Harness, MemberID: j.MemberID, Sandbox: j.Sandbox, IntervalMinutes: j.IntervalMinutes, Calendar: j.Calendar, Enabled: true, NextRun: u.now().UTC(), CreatedAt: u.now().UTC(), Status: "scheduled"}
	if j.Calendar != "" {
		j.NextRun = j.NextScheduledTime(j.CreatedAt)
	}
	err := u.change(ctx, func(s *domain.State) error {
		if len(s.Jobs) >= 2000 {
			return errors.New("目标已达 2000 条，请整理历史目标")
		}
		if err := validateMember(*s, j); err != nil {
			return err
		}
		s.Jobs = append([]domain.Job{j}, s.Jobs...)
		u.audit(s, "goal.created", j.ID, j.Title)
		return nil
	})
	return j, err
}

// Pausing scheduling never cancels work already handed to the team runner.
func (u *Usecase) Pause(ctx context.Context, paused bool) error {
	return u.change(ctx, func(s *domain.State) error { s.Paused = paused; return nil })
}
func (u *Usecase) Action(ctx context.Context, id, action string) error {
	return u.action(ctx, id, action, "", nil)
}

// Cancel targets the session visible to the user. An overview only knows the
// dispatch ID, while an open conversation can also identify the exact turn.
func (u *Usecase) Cancel(ctx context.Context, id, taskID string, attempt *int) error {
	return u.action(ctx, id, "cancel", taskID, attempt)
}

func (u *Usecase) action(ctx context.Context, id, action, taskID string, attempt *int) error {
	return u.change(ctx, func(s *domain.State) error {
		for i := range s.Jobs {
			j := &s.Jobs[i]
			if j.ID != id {
				continue
			}
			if taskID != "" && j.TaskID != taskID {
				return errors.New("任务会话已变化，请刷新后再取消")
			}
			// A user may have resumed a session since the last polling pass.
			// Re-read it before accepting a second dispatch or removing its goal.
			if j.TaskID != "" && (action == "run" || action == "delete") {
				observed, err := u.executor.Inspect(ctx, j.TaskID)
				if err == nil && (domain.Busy(observed.Status) || action == "run" && observed.Status == "failed") {
					return errors.New("关联任务仍在运行或等待处理，请先打开对话处理")
				}
				if err != nil && action == "run" {
					return err
				}
			}
			// Older phones use cancel for the "ignore proposal" button too.
			if action == "cancel" && j.Status == "proposed" {
				action = "reject"
			}
			switch action {
			case "cancel":
				if j.TaskID == "" {
					if j.Status != "scheduled" {
						return errors.New("没有可取消的团队任务")
					}
					j.Status, j.Summary = "cancelled", "任务已取消"
				} else {
					// The conversation can have a new turn even if the scheduler
					// still shows a previous result. Consult the execution owner.
					if err := u.executor.Cancel(ctx, j.TaskID, attempt); err != nil {
						return err
					}
					o, err := u.executor.Inspect(ctx, j.TaskID)
					if err != nil {
						return err
					}
					if o.Status != "cancelling" && o.Status != "cancelled" {
						return errors.New("任务状态已变化，请刷新后重试")
					}
					if j.Status == o.Status {
						return nil
					}
					j.Status, j.Summary, j.RunID = o.Status, o.Summary, o.RunID
					for k := range s.Decisions {
						if d := &s.Decisions[k]; d.TaskID == j.TaskID && !d.Applied {
							d.Closed = true
						}
					}
				}
				j.Error, j.StallNotified, j.LastActivityAt = "", false, u.now().UTC()
				// Skip a missed interval rather than immediately restarting the
				// cancelled dispatch. Keep future scheduled runs enabled.
				if j.IntervalMinutes > 0 && !j.NextRun.After(j.LastActivityAt) {
					j.NextRun = j.NextScheduledTime(j.LastActivityAt)
				}
				u.audit(s, "task."+j.Status, j.ID, j.Title)
			case "approve":
				if j.Status != "proposed" {
					return errors.New("此目标不是待批准提案")
				}
				j.Status = "scheduled"
				u.audit(s, "task.approved", j.ID, j.Title)
			case "reject":
				if j.Status != "proposed" {
					return errors.New("此目标不是待批准提案")
				}
				j.Status = "rejected"
				j.Enabled = false
				u.audit(s, "task.rejected", j.ID, j.Title)
			case "disable":
				j.Enabled = false
			case "enable":
				if !j.Enabled && j.Calendar != "" {
					j.NextRun = j.NextScheduledTime(u.now())
				}
				j.Enabled = true
				j.WakeCount = 0
				j.NextCheck = time.Time{}
			case "run":
				if j.Delivery != nil && j.Delivery.Stage != "develop" {
					return errors.New("请从原始开发目标重新发起交付")
				}
				if j.Status == "proposed" || j.Status == "rejected" {
					return errors.New("未批准的提案不能执行")
				}
				if domain.Busy(j.Status) || j.Status == "failed" {
					return errors.New("当前任务尚未结束，请先处理已有运行")
				}
				if j.Delivery != nil && pendingChildren(*s, *j) {
					return errors.New("该目标仍有交付步骤未结束")
				}
				j.Delivery = nil
				j.Enabled = true
				j.NextRun = u.now().UTC()
				j.Status = "scheduled"
				j.Error = ""
			case "delete":
				for _, parent := range s.Jobs {
					if parent.ID == j.ParentID && (domain.Busy(parent.Status) || pendingChildren(*s, parent)) {
						return errors.New("父目标仍在等待子任务，请保留记录；可拒绝未批准的提案")
					}
				}
				if domain.Busy(j.Status) {
					return errors.New("请先结束当前任务，再删除目标")
				}
				if j.RoutineTask != "" {
					if s.RetiredRoutineTasks == nil {
						s.RetiredRoutineTasks = map[string]bool{}
					}
					s.RetiredRoutineTasks[j.RoutineTask] = true
				}
				s.Jobs = append(s.Jobs[:i], s.Jobs[i+1:]...)
			default:
				return errors.New("unknown team action")
			}
			return nil
		}
		return errors.New("目标不存在")
	})
}

// Tick persists a dispatch reservation before any side effects. A crash in the
// creation window is surfaced for human recovery, never retried blindly.
// Holding the repository lock prevents another desktop from dispatching a copy.
func (u *Usecase) Tick(ctx context.Context) error {
	release, err := u.repo.Lock(ctx)
	if err != nil {
		return err
	}
	defer release()
	s, err := u.repo.Load()
	if err != nil {
		return err
	}
	dirty := u.reviewCalendar(&s)
	if u.checkStalledJobs(&s, defaultTickInterval, defaultStallThreshold) {
		dirty = true
	}
	if u.maybeScheduleAutoBriefing(ctx, &s) {
		dirty = true
	}
	limit := s.MaxActive
	if limit < 1 {
		limit = 2
	}
	capacityChecked := false
	count := len(s.Jobs)
	for i := 0; i < count; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		j := &s.Jobs[i]
		if j.Status == "dispatching" {
			j.Status = "attention"
			j.Error = "上次派发被中断。请检查团队执行记录，确认没有重复执行后再运行。"
			dirty = true
		}
		if j.TaskID != "" && j.Status != "scheduled" {
			o, e := u.executor.Inspect(ctx, j.TaskID)
			if e != nil {
				if j.Error != e.Error() {
					j.Error = e.Error()
					j.Status = "attention"
					dirty = true
				}
				continue
			}
			for d := range s.Decisions {
				decision := &s.Decisions[d]
				if decision.TaskID != j.TaskID || decision.Applied || decision.Closed {
					continue
				}
				present := false
				for _, r := range o.Reports {
					if r.Key == decision.ReportKey && r.Verdict == "ask_human" {
						present = true
						break
					}
				}
				if !present {
					decision.Closed = true
					dirty = true
				}
			}
			if u.reconcileReports(&s, i, o.Reports) {
				dirty = true
				j = &s.Jobs[i]
			}
			// A ready task after interrupted dispatch is not automatically authorized.
			if j.Status == "attention" && o.Status == "ready" {
				continue
			}
			if j.Status != o.Status || j.RunID != o.RunID || j.Summary != o.Summary {
				prevStatus := j.Status
				if j.Status != o.Status {
					u.audit(&s, "task."+o.Status, j.ID, j.Title)
				}
				j.Status = o.Status
				j.RunID = o.RunID
				j.Summary = o.Summary
				j.Error = ""
				j.LastActivityAt = u.now().UTC()
				j.StallNotified = false
				if prevStatus != o.Status && j.JudgeDecisionID == "" && (o.Status == "completed" || o.Status == "failed") {
					var latestAttention *domain.Attention
					for ri := len(o.Reports) - 1; ri >= 0; ri-- {
						if o.Reports[ri].Report.Attention != nil {
							latestAttention = o.Reports[ri].Report.Attention
							break
						}
					}
					countBefore := len(s.Jobs)
					if o.Status == "completed" {
						u.advanceDelivery(&s, i, o)
						j = &s.Jobs[i]
					}
					if j.Status != "scheduled" {
						// Keep the agent's original summary in the session. Only the
						// owner-facing feed describes the scheduled hand-off.
						result := *j
						if len(s.Jobs) > countBefore {
							result.Summary = "下一步：" + s.Jobs[countBefore].Title + "\n" + result.Summary
						}
						u.recordOutcomeFeed(&s, result, latestAttention)
					}
				}
				dirty = true
			}
		}
		if j.Delivery == nil && s.AutoRepair && !s.Paused && j.Enabled && j.Status == "failed" && j.RepairAttempt == "" {
			if err := u.repair(ctx, &s, i); err != nil {
				j.Error = err.Error()
				dirty = true
			}
		}
		if j.Status == "delegated" && !s.Paused && j.Enabled && !j.NextCheck.After(u.now()) {
			ready, summary := u.childrenReady(s, *j)
			if ready && j.WakeCount >= domain.MaxAutomaticWakes {
				if j.Error != "自动汇总已达 6 次，请打开对话检查" {
					j.Error = "自动汇总已达 6 次，请打开对话检查"
					dirty = true
				}
				continue
			}
			if ready {
				if err := u.repo.Save(s); err != nil {
					return err
				}
				err := u.executor.Resume(ctx, j.TaskID, "子任务已结束，请检查成果并汇总。未执行的子任务不代表成功：\n"+summary)
				if err != nil {
					j.Error = err.Error()
				} else {
					j.Status = "running"
					j.WakeCount++
					j.Error = ""
				}
				j.NextCheck = u.now().UTC().Add(time.Minute)
				dirty = true
			}
		}
		if j.Status == "waiting" && !s.Paused && j.Enabled && !j.NextCheck.After(u.now()) {
			if j.WakeCount >= domain.MaxAutomaticWakes {
				message := "自动唤醒已达 6 次，请打开对话检查进展。停用后重新启用可重置次数。"
				if j.Error != message {
					j.Error = message
					dirty = true
				}
				continue
			}
			if err := u.executor.Validate(ctx, *j); err != nil {
				j.Error = err.Error()
				j.NextCheck = u.now().UTC().Add(5 * time.Minute)
				dirty = true
				continue
			}
			resumed, err := u.executor.PollWait(ctx, j.TaskID)
			if err != nil {
				j.Error = err.Error()
			} else {
				j.Error = ""
			}
			if resumed {
				j.Status = "running"
				j.WakeCount++
				j.WaitChecks = 0
			} else {
				j.WaitChecks++
			}
			minutes := 5 * (1 << min(3, max(0, j.WaitChecks-1)))
			j.NextCheck = u.now().UTC().Add(time.Duration(minutes) * time.Minute)
			dirty = true
		}
		due := j.Status == "scheduled" || (j.Status == "completed" || j.Status == "cancelled") && j.IntervalMinutes > 0
		if s.Paused || !j.Enabled || !due || j.NextRun.After(u.now()) || pendingChildren(s, *j) {
			continue
		}
		active := 0
		for _, other := range s.Jobs {
			if other.Status == "running" || other.Status == "cancelling" || other.Status == "queued" || other.Status == "input" || other.Status == "dispatching" {
				active++
			}
		}
		if !capacityChecked {
			if host, ok := u.executor.(interface{ Capacity(int) int }); ok {
				limit = host.Capacity(limit)
			}
			capacityChecked = true
		}
		if active >= limit {
			continue
		}
		if err := validateMember(s, *j); err != nil {
			if j.Delivery != nil {
				u.deliveryNotice(&s, *j, err.Error())
			}
			j.Status = "attention"
			j.Error = err.Error()
			dirty = true
			continue
		}
		u.startDelivery(ctx, s, j)
		if !DeliveryAllowed(s, *j) {
			j.Status, j.Error = "attention", "交付授权或原始目标已变更，请检查项目设置"
			u.deliveryNotice(&s, *j, j.Error)
			dirty = true
			continue
		}
		// Revalidate current definitions and permissions, not only the saved form.
		if err := u.executor.Validate(ctx, *j); err != nil {
			j.Status = "attention"
			j.Error = err.Error()
			dirty = true
			continue
		}
		j.RepairAttempt = ""
		j.RepairTaskID = ""
		j.Status = "dispatching"
		j.TaskID = ""
		j.RunID = ""
		j.Error = ""
		j.Summary = ""
		j.WaitChecks = 0
		j.WakeCount = 0
		j.NextCheck = time.Time{}
		j.LastActivityAt = u.now().UTC()
		j.StallNotified = false
		if err := u.repo.Save(s); err != nil {
			return err
		}
		prepared := executionContext(s, *j)
		taskID, e := u.executor.Prepare(ctx, prepared)
		if e != nil {
			j.Status = "attention"
			j.Error = e.Error()
			dirty = true
			continue
		}
		j.TaskID = taskID
		j.Runs++
		j.DispatchedAt = u.now().UTC()
		j.History = append([]domain.Execution{{TaskID: taskID, StartedAt: u.now().UTC()}}, j.History...)
		if len(j.History) > 20 {
			j.History = j.History[:20]
		}
		j.NextRun = j.NextScheduledTime(j.DispatchedAt)
		if err := u.repo.Save(s); err != nil {
			return fmt.Errorf("任务已创建但关联保存失败: %w", err)
		}
		if e = u.executor.Dispatch(ctx, taskID); e != nil {
			j.Status = "attention"
			j.Error = e.Error()
		} else {
			j.Status = "queued"
			u.audit(&s, "task.dispatched", j.ID, j.Title+" → "+taskID)
		}
		dirty = true
		// Persist each dispatch before considering the next job.
		if err := u.repo.Save(s); err != nil {
			return err
		}
	}
	if dirty {
		if err := u.repo.Save(s); err != nil {
			return err
		}
	}
	return u.repeatDecisions(ctx, &s)
}
