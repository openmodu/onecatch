package desktop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/worker"
)

type hostedTeam struct {
	app *Service
}

func (h *hostedTeam) Snapshot(ctx context.Context) (worker.TeamSnapshot, error) {
	state, teamErr := h.app.TeamSnapshot(ctx)
	if teamErr != nil && state.Version == 0 && len(state.Jobs) == 0 && len(state.Feed) == 0 && len(state.Members) == 0 {
		return worker.TeamSnapshot{}, teamErr
	}
	projected := projectTeamStateForMobile(state)
	pending := 0
	for _, d := range projected.Decisions {
		if !d.Applied && !d.Closed {
			pending++
		}
	}
	snap := worker.TeamSnapshot{
		State:        projected,
		PendingCount: pending,
		ServerTime:   time.Now().UTC(),
	}
	if teamErr != nil {
		snap.TeamError = teamErr.Error()
	}
	return snap, nil
}

func projectTeamStateForMobile(state domain.State) domain.State {
	// Local installation errors may contain filesystem paths and child stderr.
	// The phone only needs to know whether the paired host is connected.
	state.EngineError = ""
	const maxFeedItems = 160
	if len(state.Feed) > maxFeedItems {
		state.Feed = append([]domain.FeedItem(nil), state.Feed[len(state.Feed)-maxFeedItems:]...)
	}
	return state
}

func (h *hostedTeam) Chat(ctx context.Context, input worker.TeamChatInput) (domain.BrainReply, error) {
	var paths []string
	if len(input.Images) > 0 {
		dir := filepath.Join(h.app.DataRoot(), "team", "attachments", "chat")
		if err := os.MkdirAll(dir, 0700); err != nil {
			return domain.BrainReply{}, err
		}
		var err error
		var cleanup func()
		paths, cleanup, err = worker.StageTeamImages(input.Images, dir)
		if err != nil {
			return domain.BrainReply{}, err
		}
		defer cleanup()
	}
	return h.app.TeamChat(ctx, domain.BrainRequest{Images: paths,
		ChannelSlug: strings.TrimSpace(input.ChannelSlug), ReplyTo: strings.TrimSpace(input.ReplyTo),
		Text:        strings.TrimSpace(input.Text),
		WorkspaceID: strings.TrimSpace(input.WorkspaceID),
		Sandbox:     strings.TrimSpace(input.Sandbox),
	})
}

func (h *hostedTeam) AnswerDecision(ctx context.Context, id, answer string, unlockGates bool) error {
	return h.app.AnswerTeamDecisionWithOptions(ctx, strings.TrimSpace(id), answer, unlockGates)
}

func (h *hostedTeam) CreateJob(ctx context.Context, job domain.Job) (domain.Job, error) {
	return h.app.CreateTeamGoal(ctx, job)
}

func (h *hostedTeam) JobAction(ctx context.Context, id string, input worker.TeamJobActionInput) error {
	id = strings.TrimSpace(id)
	action := strings.TrimSpace(input.Action)
	if action == "cancel" || action == "done" {
		return h.app.CloseTeamJob(ctx, id, input.TaskID, input.Attempt, action == "done")
	}
	return coded("team_action_invalid", "团队任务支持取消或标记完成，提案请通过团队决定卡片处理")
}

func (h *hostedTeam) SubmitJobMessage(ctx context.Context, taskID, text string, images []worker.UploadedImage) error {
	taskID = strings.TrimSpace(taskID)
	text = strings.TrimSpace(text)
	if text == "" && len(images) == 0 {
		return coded("instruction_empty", "请填写指令或添加附件")
	}
	var stored []string
	if len(images) > 0 {
		if !domain.IsHubTask(taskID) {
			return coded("team_session_invalid", "无效的团队会话")
		}
		dir := filepath.Join(h.app.DataRoot(), "team", "attachments", taskID)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		var err error
		var cleanup func()
		stored, cleanup, err = worker.StageTeamImages(images, dir)
		if err != nil {
			return err
		}
		defer cleanup()
	}
	return h.app.SubmitTeamMessageWithAttachments(ctx, taskID, text, stored)
}

func (h *hostedTeam) Session(ctx context.Context, taskID string, offset int64) (worker.TeamSessionView, error) {
	session, records, next, err := h.app.TeamSession(strings.TrimSpace(taskID), offset)
	if err != nil {
		return worker.TeamSessionView{}, err
	}
	if session.Branch == "" && session.WorkspaceID != "" && offset == 0 {
		gitCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		if snap, err := h.app.GitStatus(gitCtx, session.WorkspaceID); err == nil && snap.IsRepo {
			session.Branch = strings.TrimSpace(snap.Branch)
		}
		cancel()
	}
	return worker.TeamSessionView{
		Session:    session,
		Records:    worker.TrimTeamSessionRecords(records),
		NextOffset: next,
	}, nil
}

func (h *hostedTeam) BriefingFeedback(ctx context.Context, feedID string, useful bool) error {
	return h.app.TeamBriefingFeedback(ctx, strings.TrimSpace(feedID), useful)
}

func (h *hostedTeam) RequestBriefing(ctx context.Context, workspaceID string) (domain.Job, error) {
	return h.app.RequestTeamBriefing(ctx, strings.TrimSpace(workspaceID))
}

func (h *hostedTeam) MarkFeedRead(ctx context.Context, channelSlug string) error {
	return h.app.MarkTeamFeedRead(ctx, strings.TrimSpace(channelSlug))
}

func (h *hostedTeam) Pause(ctx context.Context, paused bool) error {
	return h.app.PauseTeam(ctx, paused)
}
