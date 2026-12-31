package desktop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamengine"
	"github.com/openmodu/onecatch/internal/service/teamlog"
)

func (a *Service) TeamSnapshot(ctx context.Context) (domain.State, error) {
	s := domain.State{Version: 1, Engine: domain.HubEngine}
	engine := teamengine.New(a.DataRoot())
	if engine.Configured() {
		read, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		if err := engine.Project(read, &s); err != nil {
			a.mu.RLock()
			startErr := a.teamStartError
			a.mu.RUnlock()
			s = domain.State{Version: 1, Engine: domain.HubEngine, EngineError: err.Error()}
			if startErr != nil {
				s.EngineError = startErr.Error()
			}
		}
	}
	s.Jobs = append(s.Jobs, a.archivedJobs...)
	return s, ctx.Err()
}

func (a *Service) TeamChat(ctx context.Context, req domain.BrainRequest) (domain.BrainReply, error) {
	var reply domain.BrainReply
	if req.Sandbox != "" || req.WorkspaceID != "" {
		return reply, errors.New("团队服务使用自己的仓库和权限设置，请清除旧版项目和沙箱选择后再发送")
	}
	engine := teamengine.New(a.DataRoot())
	if engine.MainChannel(req.ChannelSlug) {
		req.ChannelSlug = ""
	}
	if req.ReplyTo != "" && !domain.IsHubTask(req.ReplyTo) {
		return reply, errors.New("旧版任务已归档，请在主会话发送新消息")
	}
	c, err := engine.Connection()
	if err != nil {
		return reply, err
	}
	_, err = c.Send(ctx, req.Text, req.ReplyTo, req.ChannelSlug, req.Images)
	return reply, err
}

func (a *Service) TeamHistory(id string) ([]domain.FeedItem, error) {
	if domain.IsHubTask(id) {
		return nil, nil
	}
	return teamlog.ArchiveHistory(a.DataRoot(), id)
}

func (a *Service) TeamSession(id string, offset int64) (teamlog.Session, []teamlog.Record, int64, error) {
	if !domain.IsHubTask(id) {
		return teamlog.ReadArchive(a.DataRoot(), id, offset)
	}
	c, err := teamengine.New(a.DataRoot()).Connection()
	if err != nil {
		return teamlog.Session{}, nil, offset, err
	}
	ctx, cancel := context.WithTimeout(a.rootCtx, 5*time.Second)
	defer cancel()
	s, records, err := c.Task(ctx, id)
	if err != nil {
		return s, nil, offset, err
	}
	if offset < 0 {
		return s, nil, offset, errors.New("无效的会话位置")
	}
	more, next := threadRecordsSince(records, offset)
	return s, more, next, nil
}

func (a *Service) SubmitTeamMessage(ctx context.Context, id, text string) error {
	return a.SubmitTeamMessageWithAttachments(ctx, id, text, nil)
}
func (a *Service) SubmitTeamMessageWithAttachments(ctx context.Context, id, text string, paths []string) error {
	c, err := teamengine.New(a.DataRoot()).Connection()
	if err != nil {
		return err
	}
	return c.FollowUp(ctx, id, text, paths)
}

func (a *Service) AnswerTeamDecision(ctx context.Context, id, answer string) error {
	return a.AnswerTeamDecisionWithOptions(ctx, id, answer, false)
}
func (a *Service) AnswerTeamDecisionWithOptions(ctx context.Context, id, answer string, unlock bool) error {
	if unlock {
		return errors.New("团队决定不能解锁本地工具")
	}
	engine := teamengine.New(a.DataRoot())
	c, err := engine.Connection()
	if err != nil {
		return err
	}
	return c.Answer(ctx, engine.DecisionID(id), answer)
}

func (a *Service) MarkTeamFeedRead(ctx context.Context, slug string) error {
	return teamengine.New(a.DataRoot()).MarkReadChannel(slug)
}

func (a *Service) CreateTeamGoal(ctx context.Context, j domain.Job) (domain.Job, error) {
	title := strings.TrimSpace(j.Title)
	if title == "" {
		return domain.Job{}, errors.New("请填写任务标题")
	}
	if j.Sandbox != "" || j.WorkflowID != "" || j.IntervalMinutes != 0 || j.Calendar != "" || j.Implementation || len(j.Images) > 0 {
		return domain.Job{}, errors.New("团队任务不支持旧版沙箱、工作流或计划，请在主会话描述需求")
	}
	engine := teamengine.New(a.DataRoot())
	c, err := engine.Connection()
	if err != nil {
		return domain.Job{}, err
	}
	cfg, err := c.Settings(ctx)
	if err != nil {
		return domain.Job{}, err
	}
	if j.MemberID == "" {
		j.MemberID = "lead"
	}
	var valid bool
	for _, m := range cfg.Effective.Agents {
		if m.ID == j.MemberID && (j.Harness == "" || slices.Contains(m.CLIs, j.Harness)) {
			valid = true
			break
		}
	}
	if !valid {
		return domain.Job{}, errors.New("请选择团队已配置的成员和 CLI")
	}
	args := []string{"add", "--agent=" + j.MemberID, "--body=" + j.Prompt}
	if j.WorkspaceID != "" && j.WorkspaceID != domain.GeneralWorkspace {
		w, err := a.storedWorkspace(ctx, j.WorkspaceID)
		if err != nil {
			return domain.Job{}, err
		}
		if w.Path == "" {
			return domain.Job{}, errors.New("项目目录不可用")
		}
		args = append(args, "--repo="+w.Path)
	}
	if j.Harness != "" {
		args = append(args, "--cli="+j.Harness)
	}
	if j.Requires != "" {
		args = append(args, "--requires="+j.Requires)
	}
	if j.Host != "" && j.Host != "any" {
		if j.Host == "local" {
			j.Host = c.Host
		}
		args = append(args, "--host="+j.Host)
	}
	var out bytes.Buffer
	if err = engine.Run(ctx, append(args, "--", title), &out, io.Discard); err != nil {
		return domain.Job{}, fmt.Errorf("团队服务创建任务失败 %w", err)
	}
	id := strings.TrimSpace(out.String())
	if !domain.IsHubTask(id) {
		return domain.Job{}, errors.New("未识别团队服务返回的编号，请先刷新任务列表")
	}
	return domain.Job{ID: id, TaskID: id, RunID: id, Title: title, Prompt: j.Prompt, MemberID: j.MemberID, Source: domain.HubEngine, Status: "queued"}, nil
}
func (a *Service) CancelTeamJob(ctx context.Context, id, taskID string, attempt *int) error {
	return a.CloseTeamJob(ctx, id, taskID, attempt, false)
}
func (a *Service) CloseTeamJob(ctx context.Context, id, taskID string, attempt *int, done bool) error {
	if taskID != "" && id != taskID {
		return errors.New("任务编号不匹配，请刷新")
	}
	c, err := teamengine.New(a.DataRoot()).Connection()
	if err != nil {
		return err
	}
	if attempt != nil {
		s, _, err := c.Task(ctx, id)
		if err != nil {
			return err
		}
		if s.Attempt != *attempt {
			return errors.New("任务执行轮次已变化，请刷新")
		}
	}
	return c.CloseTask(ctx, id, done)
}

func (a *Service) TeamBriefingFeedback(ctx context.Context, id string, useful bool) error {
	s, err := a.TeamSnapshot(ctx)
	if err != nil {
		return err
	}
	c, err := teamengine.New(a.DataRoot()).Connection()
	if err != nil {
		return err
	}
	for _, item := range s.Feed {
		if item.ID == id && item.Brief != nil && item.Brief.Agent != "" {
			return c.Feedback(ctx, item.Brief.Agent, useful)
		}
	}
	return errors.New("简报已失效")
}
func (a *Service) RequestTeamBriefing(ctx context.Context, workspace string) (domain.Job, error) {
	_, err := a.TeamChat(ctx, domain.BrainRequest{Text: "请整理一份团队简报", WorkspaceID: workspace})
	return domain.Job{}, err
}
func (a *Service) SaveTeamChannel(ctx context.Context, ch domain.Channel) (domain.Channel, error) {
	c, err := teamengine.New(a.DataRoot()).Connection()
	if err != nil {
		return ch, err
	}
	return ch, c.UpdateChannel(ctx, ch, nil)
}
func (a *Service) ArchiveTeamChannel(ctx context.Context, slug string, archive bool) error {
	c, err := teamengine.New(a.DataRoot()).Connection()
	if err != nil {
		return err
	}
	return c.UpdateChannel(ctx, domain.Channel{Slug: slug}, &archive)
}

// Team Hub returns a rolling window of runs and events. An array index would
// skip a reply each time an old run drops out. Order by event time and
// disambiguate events in the same millisecond. The phone treats this cursor
// as opaque, just as it does the byte offset of an archived session.
func threadRecordsSince(records []teamlog.Record, offset int64) ([]teamlog.Record, int64) {
	var current int64
	start := 0
	for i, r := range records {
		if r.Event.At.IsZero() {
			current++
		} else {
			current = max(current+1, r.Event.At.UnixMilli()*4096)
		}
		if current <= offset {
			start = i + 1
		}
	}
	return records[start:], max(current, offset)
}

func (a *Service) WatchTeam(ctx context.Context, changed func()) error {
	c, err := teamengine.New(a.DataRoot()).Connection()
	if err != nil {
		return err
	}
	return c.Watch(ctx, changed)
}
func (a *Service) TeamMedia(ctx context.Context, ref string) ([]byte, error) {
	c, err := teamengine.New(a.DataRoot()).Connection()
	if err != nil {
		return nil, err
	}
	return c.Media(ctx, ref)
}
func (h *hostedTeam) WatchTeam(ctx context.Context, changed func()) error {
	return h.app.WatchTeam(ctx, changed)
}
func (h *hostedTeam) TeamMedia(ctx context.Context, ref string) ([]byte, error) {
	return h.app.TeamMedia(ctx, ref)
}

func (a *Service) TeamConsole(ctx context.Context, r domain.ConsoleRequest) (domain.ConsoleResult, error) {
	return a.console(ctx, r, true)
}
func (h *hostedTeam) TeamConsole(ctx context.Context, r domain.ConsoleRequest) (domain.ConsoleResult, error) {
	return h.app.console(ctx, r, false)
}
func (a *Service) console(ctx context.Context, r domain.ConsoleRequest, local bool) (domain.ConsoleResult, error) {
	c, err := teamengine.New(a.DataRoot()).Connection()
	if err != nil {
		return domain.ConsoleResult{}, err
	}
	return c.Console(ctx, r, local)
}
