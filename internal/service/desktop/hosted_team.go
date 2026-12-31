package desktop

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamrun"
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
	perms, _ := h.app.ListTeamLivePermissions(ctx)
	wirePerms := make([]worker.TeamLivePermission, 0, len(perms))
	for _, p := range perms {
		wirePerms = append(wirePerms, worker.TeamLivePermission{
			RunID:     p.RunID,
			RequestID: p.RequestID,
			JobID:     p.JobID,
			TaskID:    p.TaskID,
			JobTitle:  p.JobTitle,
			ToolName:  p.ToolName,
			Title:     p.Title,
			Detail:    p.Detail,
		})
	}
	projected := projectTeamStateForMobile(state)
	pending := len(wirePerms)
	for _, d := range projected.Decisions {
		if !d.Applied && !d.Closed {
			pending++
		}
	}
	for _, j := range projected.Jobs {
		if j.Status == "proposed" {
			pending++
		}
	}
	snap := worker.TeamSnapshot{
		State:           projected,
		LivePermissions: wirePerms,
		PendingCount:    pending,
		ServerTime:      time.Now().UTC(),
	}
	if teamErr != nil {
		snap.TeamError = teamErr.Error()
	}
	return snap, nil
}

func projectTeamStateForMobile(state domain.State) domain.State {
	const (
		maxFeedItems  = 160
		maxAuditItems = 30
	)
	if len(state.Feed) > maxFeedItems {
		state.Feed = append([]domain.FeedItem(nil), state.Feed[len(state.Feed)-maxFeedItems:]...)
	}
	if len(state.Audit) > maxAuditItems {
		state.Audit = append([]domain.Audit(nil), state.Audit[len(state.Audit)-maxAuditItems:]...)
	}
	return state
}

func (h *hostedTeam) Chat(ctx context.Context, input worker.TeamChatInput) (domain.BrainReply, error) {
	return h.app.TeamChat(ctx, domain.BrainRequest{
		Text:        strings.TrimSpace(input.Text),
		WorkspaceID: strings.TrimSpace(input.WorkspaceID),
		Sandbox:     strings.TrimSpace(input.Sandbox),
	})
}

func (h *hostedTeam) AnswerDecision(ctx context.Context, id, answer string, unlockGates bool) error {
	return h.app.AnswerTeamDecisionWithOptions(ctx, strings.TrimSpace(id), answer, unlockGates)
}

func (h *hostedTeam) RespondPermission(_ context.Context, runID, requestID, decision string) error {
	return h.app.RespondPermission(PermissionDecisionInput{
		RunID:     strings.TrimSpace(runID),
		RequestID: strings.TrimSpace(requestID),
		Decision:  strings.TrimSpace(decision),
	})
}

func (h *hostedTeam) CreateJob(ctx context.Context, job domain.Job) (domain.Job, error) {
	return h.app.CreateTeamGoal(ctx, job)
}

func (h *hostedTeam) JobAction(ctx context.Context, id string, input worker.TeamJobActionInput) error {
	id = strings.TrimSpace(id)
	action := strings.TrimSpace(input.Action)
	if action == "cancel" {
		return h.app.CancelTeamJob(ctx, id, input.TaskID, input.Attempt)
	}
	if action == "repair" {
		return h.app.RepairTeamGoal(ctx, id)
	}
	// Older phones send "retry" from the cancelled session's menu.
	if action == "retry" {
		action = "run"
	}
	return h.app.TeamGoalAction(ctx, id, action)
}

func (h *hostedTeam) SubmitJobMessage(ctx context.Context, taskID, text string, images []worker.UploadedImage) error {
	taskID = strings.TrimSpace(taskID)
	text = strings.TrimSpace(text)
	if text == "" && len(images) == 0 {
		return coded("instruction_empty", "请填写指令或添加图片")
	}
	var stored []string
	if len(images) > 0 {
		if !teamrun.IsSession(taskID) {
			return coded("team_session_invalid", "无效的团队会话")
		}
		if len(images) > maxAttachmentCount {
			return coded("attachment_limit", "最多可添加 4 张图片")
		}
		dir := filepath.Join(h.app.DataRoot(), "team", "attachments", taskID)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		for _, img := range images {
			if len(img.Data) == 0 {
				return coded("image_invalid", "上传的附件为空")
			}
			detected := worker.DetectMediaMIME(img.Data, img.Name)
			if !worker.IsSupportedUploadMedia(detected) {
				return coded("image_invalid", "仅支持 PNG、JPEG、WEBP、GIF 图片或 MP4、MOV、WEBM、MKV 视频")
			}
			if len(img.Data) > worker.MaxMediaBytesForMIME(detected) {
				if worker.IsVideoMIME(detected) {
					return coded("image_invalid", "上传的视频超过 50MB 限制")
				}
				return coded("image_invalid", "上传的图片超过 20MB 限制")
			}
			ext := worker.MediaExtension(detected)
			prefix := "img_"
			if worker.IsVideoMIME(detected) {
				prefix = "vid_"
			}
			dst := filepath.Join(dir, prefix+rand.Text()+ext)
			if err := os.WriteFile(dst, img.Data, 0o600); err != nil {
				return err
			}
			stored = append(stored, dst)
		}
	}
	return h.app.SubmitTeamMessageWithAttachments(ctx, taskID, text, stored)
}

func (h *hostedTeam) ChangePending(ctx context.Context, taskID string, change teamrun.PendingChange) error {
	return h.app.ChangeTeamPending(ctx, taskID, change)
}

func (h *hostedTeam) SetJobSandbox(ctx context.Context, jobID, taskID, sandbox string) error {
	return h.app.SetTeamSandbox(ctx, strings.TrimSpace(jobID), strings.TrimSpace(taskID), strings.TrimSpace(sandbox))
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
	// Strip host-local filesystem path and raw prompt injection context.
	session.Path = ""
	session.Context = ""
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
