package desktop

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	repoteam "github.com/openmodu/onecatch/internal/repo/team"
	teamuc "github.com/openmodu/onecatch/internal/usecase/team"
)

type teamExecutor struct {
	app   *Service
	check func(context.Context, string) (string, error)
}

func (e teamExecutor) Validate(ctx context.Context, j domain.Job) error {
	if err := e.app.rootCtx.Err(); err != nil {
		return err
	}
	if err := domain.Validate(j); err != nil {
		return err
	}
	if _, err := e.app.GetWorkspace(ctx, j.WorkspaceID); err != nil {
		return err
	}
	d, err := e.app.definitionFor(ctx, j.WorkflowID, j.WorkspaceID)
	if err != nil {
		return err
	}
	if d.LoopEnabled {
		return errors.New("例行任务请使用单轮工作流，频率由团队调度管理")
	}
	for _, step := range d.Steps {
		if step.Sandbox == "full" || step.WorkerID != "" && step.WorkerID != "local" {
			return errors.New("自主团队当前仅支持本地、非完全访问的工作流")
		}
	}
	return nil
}
func (e teamExecutor) Prepare(ctx context.Context, j domain.Job) (string, error) {
	if j.MemberID != "" && j.WorkflowID == "team_goal" {
		d, err := e.app.definitionFor(ctx, j.WorkflowID, j.WorkspaceID)
		if err != nil {
			return "", err
		}
		d.ID = "team-goal-" + j.ID
		d.Name = "自主团队 · " + j.MemberID
		for i := range d.Steps {
			d.Steps[i].Runtime = j.Harness
			d.Steps[i].Model = j.Model
		}
		if _, err = e.app.store.Repos.Workflows.SaveDefinition(ctx, d); err != nil {
			return "", err
		}
		j.WorkflowID = d.ID
	}

	task, err := e.app.CreateTask(ctx, CreateTaskInput{Title: j.Title, Prompt: j.Prompt + j.Context, WorkspaceID: j.WorkspaceID, WorkflowID: j.WorkflowID, Harness: j.Harness, Model: j.Model, Sandbox: j.Sandbox, WorktreeMode: "project"})
	return task.ID, err
}
func (e teamExecutor) Dispatch(ctx context.Context, id string) error {
	_, err := e.app.EnqueueTask(ctx, id, "")
	return err
}
func (e teamExecutor) Inspect(ctx context.Context, id string) (teamuc.Observation, error) {
	task, err := e.app.store.Repos.Tasks.GetTask(ctx, id)
	if err != nil {
		return teamuc.Observation{}, fmt.Errorf("关联任务不可用，请检查工作台: %w", err)
	}
	o := teamuc.Observation{Status: string(task.Status)}
	runs, err := e.app.ListRunsByTask(ctx, id)
	if err != nil {
		return o, err
	}
	if len(runs) > 0 {
		run := runs[0]
		o.RunID = run.ID
		if run.Status == domainworkflows.RunPaused && run.PauseReason == "delegated" {
			o.Status = "delegated"
		}
		for id, node := range run.Nodes {
			if (node.Status == domainworkflows.NodeCompleted || node.Status == domainworkflows.NodePaused) && (node.Team != nil || node.Verdict == domainworkflows.VerdictAskHuman) {
				report := domain.Report{}
				if node.Team != nil {
					report = *node.Team
				}
				o.Reports = append(o.Reports, domain.ReportEvent{Key: fmt.Sprintf("%s/%s/%d", run.ID, id, node.Attempt), RunID: run.ID, Verdict: node.Verdict, Question: node.Summary, Report: report})
			}
		}

		if e.app.runtimes.teamNeedsInput(run.ID) {
			o.Status = "input"
		}
		if run.Status == domainworkflows.RunPaused && run.PauseReason == "waiting" {
			o.Status = "waiting"
		}
		o.Summary = run.LastError
		if o.Summary == "" {
			steps, err := e.app.store.Repos.Workflows.ListStepRuns(ctx, run.ID)
			if err != nil {
				return o, err
			}
			// Step records are ordered by execution; retain the latest useful summary.
			var latest time.Time
			for _, step := range steps {
				if step.Summary != "" && !step.StartedAt.Before(latest) {
					o.Summary = step.Summary
					latest = step.StartedAt
				}
			}
		}
	}
	return o, nil
}

func (a *Service) initTeam() { a.team = teamuc.New(repoteam.New(a.DataRoot()), teamExecutor{app: a}) }

// StartTeamScheduler is called only after settings and builtins are ready.
func (a *Service) StartTeamScheduler()   { a.startTeamScheduler(false) }
func (a *Service) StartDaemonScheduler() { a.startTeamScheduler(true) }
func (a *Service) startTeamScheduler(daemon bool) {
	a.teamOnce.Do(func() {
		a.teamWG.Add(1)
		go func() {
			defer a.teamWG.Done()
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-a.rootCtx.Done():
					return
				case <-ticker.C:
					if !daemon && a.teamDaemonLive() {
						continue
					}
					err := a.team.Tick(a.rootCtx)
					a.teamErrorMu.Lock()
					a.teamError = err
					a.teamErrorMu.Unlock()
				}
			}
		}()
	})
}
func (a *Service) TeamSnapshot(ctx context.Context) (domain.State, error) {
	s, err := a.team.Snapshot(ctx)
	if err != nil {
		return s, err
	}
	a.teamErrorMu.Lock()
	defer a.teamErrorMu.Unlock()
	return s, a.teamError
}
func (a *Service) CreateTeamGoal(ctx context.Context, j domain.Job) (domain.Job, error) {
	j.Title = strings.TrimSpace(j.Title)
	j.Prompt = strings.TrimSpace(j.Prompt)
	return a.team.Add(ctx, j)
}
func (a *Service) PauseTeam(ctx context.Context, paused bool) error { return a.team.Pause(ctx, paused) }
func (a *Service) TeamGoalAction(ctx context.Context, id, action string) error {
	return a.team.Action(ctx, id, action)
}
func (e teamExecutor) PollWait(ctx context.Context, taskID string) (bool, error) {
	runs, err := e.app.ListRunsByTask(ctx, taskID)
	if err != nil {
		return false, err
	}
	if len(runs) == 0 {
		return false, errors.New("等待任务缺少运行记录")
	}
	run := runs[0]
	if run.Status != domainworkflows.RunPaused || run.PauseReason != "waiting" || e.app.isActive(run.ID) {
		return false, nil
	}
	found := false
	for _, node := range run.Nodes {
		if node.Status == domainworkflows.NodePaused && node.Verdict == domainworkflows.VerdictAskHuman {
			return false, errors.New("此运行还有待人工回答的决定，请先处理对话中的问题")
		}
		if node.Status != domainworkflows.NodePaused || node.Verdict != domainworkflows.VerdictWait {
			continue
		}
		endpoint, err := domainworkflows.GitHubRunEndpoint(node.Wait)
		if err != nil {
			return false, err
		}
		found = true
		check := e.check
		if check == nil {
			check = checkTeamGitHubRun
		}
		out, err := check(ctx, endpoint)
		if err != nil {
			return false, err
		}
		if strings.TrimSpace(out) != "completed" {
			return false, nil
		}
	}
	if !found {
		return false, errors.New("等待条件缺失，请手动处理")
	}
	err = e.Resume(ctx, taskID, "等待的 GitHub 事件已结束。检查 CI 或部署结论、PR 是否实际合并，再决定后续操作。")
	return err == nil, err
}

func (r *RuntimeRegistry) teamNeedsInput(runID string) bool {
	r.permissionMu.Lock()
	found := false
	for _, p := range r.pendingPermissions {
		if p.runID == runID {
			found = true
			break
		}
	}
	r.permissionMu.Unlock()
	if found {
		return true
	}
	r.userInputMu.Lock()
	defer r.userInputMu.Unlock()
	for _, p := range r.pendingUserInputs {
		if p.runID == runID && !p.answered && (p.ctx == nil || p.ctx.Err() == nil) {
			return true
		}
	}
	return false
}

func checkTeamGitHubRun(ctx context.Context, endpoint string) (string, error) {
	checkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	query := ".status"
	if strings.HasSuffix(endpoint, "/statuses") {
		query = `if (.[0].state | IN("success","failure","error","inactive")) then "completed" else "pending" end`
	} else if parts := strings.Split(endpoint, "/"); len(parts) == 5 && parts[3] == "pulls" {
		query = `if .state=="closed" then "completed" else "pending" end`
	}
	out, err := exec.CommandContext(checkCtx, "gh", "api", "--hostname", "github.com", endpoint, "--jq", query).Output()
	if err != nil {
		return "", fmt.Errorf("CI 检查失败，请检查 gh 安装、登录及仓库权限: %w", err)
	}
	return string(out), nil
}

func (e teamExecutor) Resume(ctx context.Context, taskID, instruction string) error {
	e.app.queueMu.Lock()
	defer e.app.queueMu.Unlock()
	task, err := e.app.store.Repos.Tasks.GetTask(ctx, taskID)
	if err != nil {
		return err
	}
	tasks, err := e.app.store.Repos.Tasks.ListTasks(ctx, task.WorkspaceID)
	if err != nil {
		return err
	}
	for _, other := range tasks {
		if other.ID != taskID && (other.Status == "running" || e.app.taskHasActiveRun(ctx, other.ID)) {
			return errors.New("项目正在执行其他任务，稍后继续汇总")
		}
	}

	runs, err := e.app.ListRunsByTask(ctx, taskID)
	if err != nil {
		return err
	}
	if len(runs) == 0 {
		return errors.New("运行不存在")
	}
	_, err = e.app.ResumeRun(ctx, runs[0].ID, instruction)
	return err
}
func (a *Service) SaveTeamMember(ctx context.Context, m domain.Member) error {
	return a.team.SaveMember(ctx, m)
}
func (a *Service) SaveTeamMemory(ctx context.Context, m domain.Memory) error {
	return a.team.SaveMemory(ctx, m)
}
func (a *Service) TeamMemoryAction(ctx context.Context, id, action string) error {
	return a.team.MemoryAction(ctx, id, action)
}
func (a *Service) ConfigureTeam(ctx context.Context, autonomy string, maxActive int) error {
	return a.team.Configure(ctx, autonomy, maxActive)
}
func (a *Service) AnswerTeamDecision(ctx context.Context, id, answer string) error {
	return a.team.ResolveDecision(ctx, id, answer)
}
func (a *Service) EditTeamGoal(ctx context.Context, j domain.Job) error {
	return a.team.EditGoal(ctx, j)
}

func (a *Service) SetTeamJudge(ctx context.Context, enabled bool) error {
	return a.team.SetJudge(ctx, enabled)
}

func (a *Service) taskHasActiveRun(ctx context.Context, taskID string) bool {
	runs, err := a.ListRunsByTask(ctx, taskID)
	return err == nil && len(runs) > 0 && a.isActive(runs[0].ID)
}

func (a *Service) RepeatTeamDecision(ctx context.Context, id string, on bool) error {
	return a.team.RepeatDecision(ctx, id, on)
}

func (a *Service) PostTeamMessage(ctx context.Context, id, text string) error {
	if _, err := a.GetWorkspace(ctx, id); err != nil {
		return err
	}
	return a.team.Post(ctx, id, text)
}

func (a *Service) teamRunActive(id string, status domainworkflows.RunStatus) bool {
	return a.isActive(id) || status == domainworkflows.RunRunning && a.forwardTeamReply("active", id, errors.New("inactive")) == nil
}
