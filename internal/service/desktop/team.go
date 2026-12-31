package desktop

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/openmodu/onecatch/internal/domain/githubwait"
	access "github.com/openmodu/onecatch/internal/domain/sandbox"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	repoteam "github.com/openmodu/onecatch/internal/repo/team"
	"github.com/openmodu/onecatch/internal/service/nooproutines"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	teamuc "github.com/openmodu/onecatch/internal/usecase/team"
)

type teamExecutor struct {
	app   *Service
	check func(context.Context, string) (string, error)
}

// Revalidate the project and Agent at execution time, including after a
// restart or permission change. Never redirect a session to a different path.
func (e teamExecutor) Run(ctx context.Context, req agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
	s, err := e.app.teamQueue.Read(req.RunID)
	if err != nil {
		return agentrun.Result{}, err
	}
	if s.WorkspaceID == routineWorkspace {
		if s.Path != e.app.routines.Data() {
			return agentrun.Result{}, errors.New("例行任务目录已变化")
		}
	} else {
		w, err := e.app.storedWorkspace(ctx, s.WorkspaceID)
		if err != nil || w.RemoteFS != nil || (w.Hidden && s.Delivery != nil) || w.Path != s.Path || !routineDirectoryExists(w.Path) {
			return agentrun.Result{}, errors.New("团队项目不可用或路径已变化")
		}
	}
	settings, err := e.app.settings.Get(ctx)
	if err != nil {
		return agentrun.Result{}, err
	}
	if !settings.HarnessEnabled(s.Harness) {
		return agentrun.Result{}, fmt.Errorf("Agent %q 已停用", s.Harness)
	}
	req.Sandbox = agentrun.Sandbox(access.ResolveStep(string(req.Sandbox), s.Sandbox, false))
	if s.Delivery != nil {
		return e.runDelivery(ctx, s, req, sink)
	}
	if s.ConfigurationTask == "" {
		return e.app.runtimes.Run(ctx, req, sink)
	}
	turn := nooproutines.Turn{ID: s.ConfigurationTask, Title: s.Title, Goal: s.Goal}
	if s.Attempt > 1 && len(s.Pending) > 0 {
		turn.Answer = s.Pending[0].Instruction
	}
	req.Prompt, err = e.app.routines.ConfigurationTurn(ctx, turn)
	if err != nil {
		return agentrun.Result{}, err
	}
	result, err := e.app.runtimes.Run(ctx, req, sink)
	if err != nil || !result.Succeeded {
		return result, err
	}
	turn.Output = &result.FinalMessage
	result.FinalMessage, err = e.app.routines.ConfigurationTurn(ctx, turn)
	return result, err
}

func (e teamExecutor) Validate(ctx context.Context, j domain.Job) error {
	if err := domain.Validate(j); err != nil {
		return err
	}
	if _, err := teamrun.Lookup(j.WorkflowID); err != nil {
		return err
	}
	if j.WorkspaceID == routineWorkspace {
		if j.RoutineTask == "" && (j.Source != "owner@chat" || j.IntervalMinutes != 0) {
			return errors.New("例行任务来源无效")
		}
		return nil
	}
	w, err := e.app.storedWorkspace(ctx, j.WorkspaceID)
	if err != nil {
		return err
	}
	if w.RemoteFS != nil || w.Path == "" || (w.Hidden && j.Delivery != nil) {
		return errors.New("自主团队仅支持本地项目")
	}
	if j.RoutineTask != "" && !routineDirectoryExists(w.Path) {
		return errors.New("例行任务的项目目录不可用")
	}
	return nil
}

func (e teamExecutor) prepare(ctx context.Context, j domain.Job, repair bool) (string, error) {
	if err := e.Validate(ctx, j); err != nil {
		return "", err
	}
	if j.WorkspaceID == routineWorkspace || j.RoutineTask != "" {
		j.Context = e.app.routineContext(j)
	}
	if j.WorkspaceID == routineWorkspace {
		return e.app.teamQueue.Prepare(j, e.app.routines.Data(), repair)
	}
	w, err := e.app.storedWorkspace(ctx, j.WorkspaceID)
	if err != nil {
		return "", err
	}
	return e.app.teamQueue.Prepare(j, w.Path, repair)
}

func (e teamExecutor) BriefingProjects(ctx context.Context) ([]string, error) {
	workspaces, err := e.app.ListWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, w := range workspaces {
		if !w.Hidden && w.RemoteFS == nil && w.Path != "" {
			ids = append(ids, w.ID)
		}
	}
	return ids, nil
}

func (e teamExecutor) Prepare(ctx context.Context, j domain.Job) (string, error) {
	return e.prepare(ctx, j, false)
}

func (e teamExecutor) Dispatch(ctx context.Context, id string) error {
	return e.app.teamQueue.Enqueue(ctx, id, "", false)
}

func (e teamExecutor) Cancel(ctx context.Context, id string, attempt *int) error {
	if attempt == nil {
		s, err := e.app.teamQueue.Read(id)
		if err != nil {
			return err
		}
		attempt = &s.Attempt
	}
	err := e.app.teamQueue.Cancel(ctx, id, *attempt)
	if errors.Is(err, teamrun.ErrNotLocal) {
		return e.app.forwardTeamReply("cancel", teamCancelRequest{ID: id, Attempt: *attempt}, err)
	}
	return err
}

func (e teamExecutor) Inspect(ctx context.Context, id string) (teamuc.Observation, error) {
	if !teamrun.IsSession(id) {
		o, ok := e.app.legacyTeamTasks[id]
		if !ok {
			return o, errors.New("旧团队会话不存在")
		}
		return o, nil
	}
	s, err := e.app.teamQueue.Read(id)
	if err != nil {
		return teamuc.Observation{}, err
	}
	if s.Status == "running" && e.app.runtimes.teamNeedsInput(id) {
		s.Status = "input"
	}
	return teamuc.Observation{RunID: id, Status: s.Status, Summary: s.Summary, Reports: s.Reports}, nil
}

func (a *Service) TeamHistory(id string) ([]domain.FeedItem, []teamrun.Turn, error) {
	s, err := a.teamQueue.Read(id)
	if s.Status == "ready" {
		return s.History, nil, err
	}
	return s.History, s.WaitingTurns(), err
}

func (a *Service) TeamSession(id string, offset int64) (teamrun.Session, []teamrun.Record, int64, error) {
	s, err := a.teamQueue.Read(id)
	if err != nil {
		return s, nil, offset, err
	}
	records, next, err := a.teamQueue.Records(id, offset)
	return s, records, next, err
}

func (a *Service) SubmitTeamMessage(ctx context.Context, id, text string) error {
	return a.SubmitTeamMessageWithAttachments(ctx, id, text, nil)
}

func (a *Service) SubmitTeamMessageWithAttachments(ctx context.Context, id, text string, attachments []string) error {
	if strings.TrimSpace(text) == "" && len(attachments) == 0 {
		return errors.New("请填写指令或添加图片")
	}
	return a.teamQueue.EnqueueWithAttachments(ctx, id, text, attachments, false)
}

func (a *Service) ChangeTeamPending(ctx context.Context, taskID string, change teamrun.PendingChange) error {
	return a.teamQueue.ChangePending(ctx, taskID, change)
}

func (a *Service) RetryTeamDsh(ctx context.Context, taskID string, attempt int) error {
	return a.teamQueue.RetryDsh(ctx, taskID, attempt)
}

func (a *Service) setLocalTeamSandbox(ctx context.Context, in teamSandboxRequest) error {
	s, err := a.teamQueue.Read(in.ID)
	if err != nil {
		return err
	}
	if in.JobID != "" && s.JobID != in.JobID {
		return errors.New("任务与会话不匹配，请刷新后重试")
	}
	return a.teamQueue.SetSandbox(ctx, in.ID, in.Sandbox)
}

func (a *Service) SetTeamSandbox(ctx context.Context, jobID, taskID, sandbox string) error {
	sandbox = strings.TrimSpace(sandbox)
	if !access.Valid(sandbox) {
		return errors.New("团队任务权限无效")
	}
	if taskID = strings.TrimSpace(taskID); taskID != "" && teamrun.IsSession(taskID) {
		in := teamSandboxRequest{ID: taskID, JobID: strings.TrimSpace(jobID), Sandbox: sandbox}
		err := a.setLocalTeamSandbox(ctx, in)
		if errors.Is(err, teamrun.ErrNotLocal) {
			err = a.forwardTeamReply("sandbox", in, err)
		}
		if err != nil {
			return err
		}
	}
	if jobID = strings.TrimSpace(jobID); jobID != "" {
		snap, err := a.team.Snapshot(ctx)
		if err != nil {
			return err
		}
		for _, j := range snap.Jobs {
			if j.ID == jobID {
				// A paused or queued session can change its next turn without
				// editing the active goal, which is locked until it finishes.
				if j.Sandbox == sandbox || (teamrun.IsSession(taskID) && domain.Busy(j.Status)) {
					return nil
				}
				j.Sandbox = sandbox
				return a.team.EditGoal(ctx, j)
			}
		}
	}
	return nil
}

func (a *Service) tickTeam(ctx context.Context) error {
	return errors.Join(a.teamQueue.Pump(ctx), a.team.Tick(ctx))
}

func (a *Service) initTeam() { a.team = teamuc.New(repoteam.New(a.DataRoot()), teamExecutor{app: a}) }

// StartTeamScheduler is called only after settings and builtins are ready.
func (a *Service) StartTeamScheduler() { a.startTeamScheduler(false) }

func (a *Service) StartDaemonScheduler() { a.startTeamScheduler(true) }

func (a *Service) startTeamScheduler(daemon bool) {
	a.teamOnce.Do(func() {
		a.teamWG.Add(1)
		go func() {
			defer a.teamWG.Done()
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			var routineErr error
			routineTicker := time.NewTicker(time.Minute)
			defer routineTicker.Stop()
			routineDue := true
			var result <-chan error
			for {
				select {
				case <-a.rootCtx.Done():
					return
				case routineErr = <-result:
					result = nil
				case <-routineTicker.C:
					routineDue = true
				case <-ticker.C:
					if !daemon && a.teamDaemonLive() {
						continue
					}
					if routineDue && result == nil {
						routineDue = false
						ch := make(chan error, 1)
						result = ch
						a.teamWG.Add(1)
						go func() { defer a.teamWG.Done(); ch <- a.generateRoutines(a.rootCtx) }()
					}
					err := errors.Join(routineErr, a.tickTeam(a.rootCtx))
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

func (a *Service) CancelTeamJob(ctx context.Context, id, taskID string, attempt *int) error {
	return a.team.Cancel(ctx, id, taskID, attempt)
}

func (e teamExecutor) PollWait(ctx context.Context, id string) (bool, error) {
	s, err := e.app.teamQueue.Read(id)
	if err != nil {
		return false, err
	}
	if s.Status != "waiting" {
		return false, nil
	}
	endpoint, err := githubwait.GitHubRunEndpoint(s.Wait)
	if err != nil {
		return false, err
	}
	check := e.check
	if check == nil {
		check = checkTeamGitHubRun
	}
	out, err := check(ctx, endpoint)
	if err != nil || strings.TrimSpace(out) != "completed" {
		return false, err
	}
	err = e.Resume(ctx, id, "等待的 GitHub 事件已结束。检查实际结论，再决定后续操作。")
	return err == nil, err
}

type TeamLivePermission struct {
	RunID     string `json:"runId"`
	RequestID string `json:"requestId"`
	JobID     string `json:"jobId"`
	TaskID    string `json:"taskId"`
	JobTitle  string `json:"jobTitle"`
	ToolName  string `json:"toolName"`
	Title     string `json:"title"`
	Detail    string `json:"detail,omitempty"`
}

// ListTeamLivePermissions returns active runtime tool-permission prompts owned
// by team jobs (including those owned by a running team-daemon) so the desktop
// and paired phones can surface one-tap allow/deny cards.
func (a *Service) ListTeamLivePermissions(ctx context.Context) ([]TeamLivePermission, error) {
	out, err := a.listLocalTeamLivePermissions(ctx)
	if err != nil {
		return nil, err
	}
	remote, rerr := a.fetchDaemonTeamLivePermissions(ctx)
	if rerr == nil && len(remote) > 0 {
		seen := make(map[string]bool, len(out))
		for _, item := range out {
			seen[item.RunID+"\x00"+item.RequestID] = true
		}
		for _, item := range remote {
			key := item.RunID + "\x00" + item.RequestID
			if !seen[key] {
				seen[key] = true
				out = append(out, item)
			}
		}
	}
	return out, nil
}

func (a *Service) listLocalTeamLivePermissions(ctx context.Context) ([]TeamLivePermission, error) {
	snap, err := a.TeamSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	byRun := map[string]domain.Job{}
	for _, j := range snap.Jobs {
		if j.RunID != "" {
			byRun[j.RunID] = j
		}
		if j.TaskID != "" {
			byRun[j.TaskID] = j
		}
	}
	if len(byRun) == 0 || a.runtimes == nil {
		return nil, nil
	}
	a.runtimes.permissionMu.Lock()
	defer a.runtimes.permissionMu.Unlock()
	var out []TeamLivePermission
	for _, p := range a.runtimes.pendingPermissions {
		job, ok := byRun[p.runID]
		if !ok {
			continue
		}
		detail := strings.TrimSpace(p.request.DecisionReason)
		if detail == "" {
			detail = strings.TrimSpace(p.request.Description)
		}
		if detail == "" {
			if cmd, ok := p.request.Input["command"].(string); ok {
				detail = strings.TrimSpace(cmd)
			}
		}
		out = append(out, TeamLivePermission{
			RunID:     p.runID,
			RequestID: p.request.ID,
			JobID:     job.ID,
			TaskID:    job.TaskID,
			JobTitle:  job.Title,
			ToolName:  p.request.ToolName,
			Title:     p.request.Title,
			Detail:    detail,
		})
	}
	return out, nil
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
	return e.ResumeWithGateOverride(ctx, taskID, instruction, false, nil)
}

func (e teamExecutor) ResumeWithGateOverride(ctx context.Context, taskID, instruction string, gateOverride bool, _ []string) error {
	return e.app.teamQueue.EnqueueSystem(ctx, taskID, instruction, gateOverride)
}

func (a *Service) SaveTeamMember(ctx context.Context, m domain.Member) error {
	return a.team.SaveMember(ctx, m)
}

func (a *Service) SaveTeamMemory(ctx context.Context, m domain.Memory) error {
	if err := a.team.SaveMemory(ctx, m); err != nil {
		return err
	}
	if snap, err := a.team.Snapshot(ctx); err == nil {
		_ = a.syncTeamMemoryArchive(snap)
	}
	return nil
}

func (a *Service) TeamMemoryAction(ctx context.Context, id, action string) error {
	if err := a.team.MemoryAction(ctx, id, action); err != nil {
		return err
	}
	if snap, err := a.team.Snapshot(ctx); err == nil {
		_ = a.syncTeamMemoryArchive(snap)
	}
	return nil
}

func (a *Service) RequestTeamBriefing(ctx context.Context, workspaceID string) (domain.Job, error) {
	job, err := a.team.RequestBriefing(ctx, workspaceID)
	if err != nil {
		return domain.Job{}, err
	}
	if a.rootCtx.Err() == nil && !a.teamDaemonLive() {
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			_ = a.tickTeam(a.rootCtx)
		}()
	}
	return job, nil
}

func (a *Service) SetTeamAutoBriefing(ctx context.Context, on bool) error {
	return a.team.SetAutoBriefing(ctx, on)
}

func (a *Service) UpdateTeamPolicy(ctx context.Context, patch teamuc.PolicyPatch) error {
	if patch.DeliveryProject != "" {
		w, err := a.storedWorkspace(ctx, patch.DeliveryProject)
		if err != nil || w.Hidden || w.RemoteFS != nil || w.Path == "" {
			return errors.New("请选择可用的本地项目")
		}
	}
	return a.team.UpdatePolicy(ctx, patch)
}

func (a *Service) ConfigureTeam(ctx context.Context, autonomy string, maxActive int) error {
	return a.team.Configure(ctx, autonomy, maxActive)
}

func (a *Service) AnswerTeamDecision(ctx context.Context, id, answer string) error {
	return a.team.ResolveDecision(ctx, id, answer)
}

func (a *Service) AnswerTeamDecisionWithOptions(ctx context.Context, id, answer string, unlockGates bool) error {
	return a.team.ResolveDecisionWithOptions(ctx, id, answer, unlockGates)
}

func (a *Service) TeamBriefingFeedback(ctx context.Context, feedID string, useful bool) error {
	return a.team.BriefingFeedback(ctx, feedID, useful)
}

func (a *Service) MarkTeamFeedRead(ctx context.Context, channelSlug string) error {
	return a.team.MarkFeedRead(ctx, channelSlug)
}

func (a *Service) SaveTeamChannel(ctx context.Context, ch domain.Channel) (domain.Channel, error) {
	saved, err := a.team.SaveChannel(ctx, ch)
	if err != nil {
		return domain.Channel{}, err
	}
	if snap, snapErr := a.team.Snapshot(ctx); snapErr == nil {
		_ = a.syncTeamMemoryArchive(snap)
	}
	return saved, nil
}

func (a *Service) ArchiveTeamChannel(ctx context.Context, slug string, archived bool) error {
	if err := a.team.ArchiveChannel(ctx, slug, archived); err != nil {
		return err
	}
	if snap, snapErr := a.team.Snapshot(ctx); snapErr == nil {
		_ = a.syncTeamMemoryArchive(snap)
	}
	return nil
}

func (a *Service) SetTeamExtraGates(ctx context.Context, rules []string) error {
	return a.team.SetExtraGates(ctx, rules)
}

func (a *Service) EditTeamGoal(ctx context.Context, j domain.Job) error {
	return a.team.EditGoal(ctx, j)
}

func (a *Service) SetTeamJudge(ctx context.Context, enabled bool) error {
	return a.team.SetJudge(ctx, enabled)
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

func (a *Service) SetTeamRoutineCadence(ctx context.Context, id string, minutes int, calendar string) error {
	return a.team.SetRoutineCadence(ctx, id, minutes, calendar)
}

func (a *Service) SaveTeamMemberIf(ctx context.Context, m, previous domain.Member) error {
	return a.team.SaveMemberIf(ctx, m, previous)
}
