package worker

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	domainteam "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

// TeamLivePermission represents a live runtime tool-permission prompt owned by
// an active autonomous team job.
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

// TeamSnapshot is the mobile-facing projection of autonomous team state.
// Heavy desktop-only fields (full audit log, raw paths) are trimmed host-side.
type TeamSnapshot struct {
	State           domainteam.State     `json:"state"`
	LivePermissions []TeamLivePermission `json:"livePermissions,omitempty"`
	PendingCount    int                  `json:"pendingCount"`
	TeamError       string               `json:"teamError,omitempty"`
	ServerTime      time.Time            `json:"serverTime"`
}

type TeamChatInput struct {
	Text        string `json:"text"`
	WorkspaceID string `json:"workspaceId,omitempty"`
	Sandbox     string `json:"sandbox,omitempty"`
}

type TeamDecisionAnswerInput struct {
	Answer      string `json:"answer"`
	UnlockGates bool   `json:"unlockGates,omitempty"`
}

type TeamJobActionInput struct {
	Action  string `json:"action"`
	TaskID  string `json:"taskId,omitempty"`
	Attempt *int   `json:"attempt,omitempty"`
}

type TeamJobMessageInput struct {
	Text   string          `json:"text"`
	Images []UploadedImage `json:"images,omitempty"`
}

type TeamJobSandboxInput struct {
	TaskID  string `json:"taskId,omitempty"`
	Sandbox string `json:"sandbox"`
}

type TeamBriefingFeedbackInput struct {
	FeedID string `json:"feedId"`
	Useful bool   `json:"useful"`
}

type TeamBriefingRequestInput struct {
	WorkspaceID string `json:"workspaceId,omitempty"`
}

type TeamReadInput struct {
	ChannelSlug string `json:"channelSlug,omitempty"`
}

type TeamPauseInput struct {
	Paused bool `json:"paused"`
}

type TeamSessionView struct {
	Session    teamrun.Session  `json:"session"`
	Records    []teamrun.Record `json:"records,omitempty"`
	NextOffset int64            `json:"nextOffset"`
}

// SharedTeam exposes the host's autonomous team to paired mobile clients.
type SharedTeam interface {
	Snapshot(ctx context.Context) (TeamSnapshot, error)
	Chat(ctx context.Context, input TeamChatInput) (domainteam.BrainReply, error)
	AnswerDecision(ctx context.Context, id, answer string, unlockGates bool) error
	RespondPermission(ctx context.Context, runID, requestID, decision string) error
	CreateJob(ctx context.Context, job domainteam.Job) (domainteam.Job, error)
	JobAction(ctx context.Context, id string, input TeamJobActionInput) error
	SubmitJobMessage(ctx context.Context, taskID, text string, images []UploadedImage) error
	ChangePending(ctx context.Context, taskID string, change teamrun.PendingChange) error
	SetJobSandbox(ctx context.Context, jobID, taskID, sandbox string) error
	Session(ctx context.Context, taskID string, offset int64) (TeamSessionView, error)
	BriefingFeedback(ctx context.Context, feedID string, useful bool) error
	RequestBriefing(ctx context.Context, workspaceID string) (domainteam.Job, error)
	MarkFeedRead(ctx context.Context, channelSlug string) error
	Pause(ctx context.Context, paused bool) error
}

func (s *Server) SetSharedTeam(team SharedTeam) { s.sharedTeam = team }

func (s *Server) sharedTeamHandler(w http.ResponseWriter, r *http.Request) {
	if s.sharedTeam == nil {
		writeError(w, http.StatusNotImplemented, "shared_team_unavailable", "this worker does not expose autonomous team")
		return
	}
	var (
		value any
		err   error
	)
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/team/snapshot":
		value, err = s.sharedTeam.Snapshot(r.Context())
	case r.Method == http.MethodPost && r.URL.Path == "/v1/team/chat":
		var input TeamChatInput
		if err = decodeTeamBody(r, &input); err == nil {
			value, err = s.sharedTeam.Chat(r.Context(), input)
		}
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/team/decisions/") && strings.HasSuffix(r.URL.Path, "/answer"):
		var input TeamDecisionAnswerInput
		if err = decodeTeamBody(r, &input); err == nil {
			err = s.sharedTeam.AnswerDecision(r.Context(), r.PathValue("decisionID"), input.Answer, input.UnlockGates)
		}
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/team/permissions/"):
		var input PermissionResponse
		if err = decodeTeamBody(r, &input); err == nil {
			err = s.sharedTeam.RespondPermission(r.Context(), r.PathValue("runID"), r.PathValue("requestID"), input.Decision)
		}
	case r.Method == http.MethodPost && r.URL.Path == "/v1/team/jobs":
		var input domainteam.Job
		if err = decodeTeamBody(r, &input); err == nil {
			value, err = s.sharedTeam.CreateJob(r.Context(), input)
		}
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/team/jobs/") && strings.HasSuffix(r.URL.Path, "/action"):
		var input TeamJobActionInput
		if err = decodeTeamBody(r, &input); err == nil {
			err = s.sharedTeam.JobAction(r.Context(), r.PathValue("jobID"), input)
		}
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/team/jobs/") && strings.HasSuffix(r.URL.Path, "/message"):
		var input TeamJobMessageInput
		if err = decodeTeamBodyLimit(r, &input, MaxMediaUploadBodyBytes); err == nil {
			err = s.sharedTeam.SubmitJobMessage(r.Context(), r.PathValue("taskID"), input.Text, input.Images)
		}
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/team/jobs/") && strings.HasSuffix(r.URL.Path, "/sandbox"):
		var input TeamJobSandboxInput
		if err = decodeTeamBody(r, &input); err == nil {
			err = s.sharedTeam.SetJobSandbox(r.Context(), r.PathValue("jobID"), input.TaskID, input.Sandbox)
		}
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/team/sessions/") && strings.HasSuffix(r.URL.Path, "/pending"):
		var input teamrun.PendingChange
		if err = decodeTeamBodyLimit(r, &input, 2<<20); err == nil {
			err = s.sharedTeam.ChangePending(r.Context(), r.PathValue("taskID"), input)
		}
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/team/sessions/"):
		var offset int64
		if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
			if n, perr := strconv.ParseInt(raw, 10, 64); perr == nil && n >= 0 {
				offset = n
			}
		}
		value, err = s.sharedTeam.Session(r.Context(), r.PathValue("taskID"), offset)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/team/briefing/feedback":
		var input TeamBriefingFeedbackInput
		if err = decodeTeamBody(r, &input); err == nil {
			err = s.sharedTeam.BriefingFeedback(r.Context(), input.FeedID, input.Useful)
		}
	case r.Method == http.MethodPost && r.URL.Path == "/v1/team/briefing/request":
		var input TeamBriefingRequestInput
		if err = decodeTeamBodyOptional(r, &input); err == nil {
			value, err = s.sharedTeam.RequestBriefing(r.Context(), input.WorkspaceID)
		}
	case r.Method == http.MethodPost && r.URL.Path == "/v1/team/read":
		var input TeamReadInput
		if err = decodeTeamBodyOptional(r, &input); err == nil {
			err = s.sharedTeam.MarkFeedRead(r.Context(), input.ChannelSlug)
		}
	case r.Method == http.MethodPost && r.URL.Path == "/v1/team/pause":
		var input TeamPauseInput
		if err = decodeTeamBody(r, &input); err == nil {
			err = s.sharedTeam.Pause(r.Context(), input.Paused)
		}
	default:
		writeError(w, http.StatusNotFound, "shared_team_not_found", "unknown team endpoint")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "shared_team_failed", err.Error())
		return
	}
	if value == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func decodeTeamBody(r *http.Request, dst any) error {
	return decodeTeamBodyLimit(r, dst, 512<<10)
}

func decodeTeamBodyLimit(r *http.Request, dst any, maxBytes int64) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBytes))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func decodeTeamBodyOptional(r *http.Request, dst any) error {
	err := decodeTeamBody(r, dst)
	if err == io.EOF {
		return nil
	}
	return err
}

// TrimTeamSessionRecords shortens oversized tool output before sending over the
// network to a mobile client. Prose (owner instructions, assistant messages,
// and reasoning) is never truncated, matching Workbench's trimSharedEvents.
func TrimTeamSessionRecords(records []teamrun.Record) []teamrun.Record {
	out := make([]teamrun.Record, len(records))
	copy(out, records)
	for i := range out {
		if out[i].Owner {
			continue
		}
		if out[i].Event.Kind != agentrun.KindToolUse && out[i].Event.Kind != agentrun.KindToolResult {
			continue
		}
		if len(out[i].Event.Text) > MaxSharedEventText {
			out[i].Event.Text = truncateEventText(out[i].Event.Text)
		}
	}
	return out
}

func (c *Client) TeamSnapshot(ctx context.Context, config Config) (TeamSnapshot, error) {
	var snap TeamSnapshot
	err := c.do(ctx, config, http.MethodGet, "/v1/team/snapshot", nil, &snap)
	return snap, err
}

func (c *Client) TeamChat(ctx context.Context, config Config, input TeamChatInput) (domainteam.BrainReply, error) {
	var reply domainteam.BrainReply
	err := c.do(ctx, config, http.MethodPost, "/v1/team/chat", input, &reply)
	return reply, err
}

func (c *Client) AnswerTeamDecision(ctx context.Context, config Config, id, answer string, unlockGates bool) error {
	return c.do(ctx, config, http.MethodPost, "/v1/team/decisions/"+url.PathEscape(id)+"/answer", TeamDecisionAnswerInput{
		Answer:      answer,
		UnlockGates: unlockGates,
	}, nil)
}

func (c *Client) RespondTeamPermission(ctx context.Context, config Config, runID, requestID, decision string) error {
	return c.do(ctx, config, http.MethodPost, "/v1/team/permissions/"+url.PathEscape(runID)+"/"+url.PathEscape(requestID), PermissionResponse{
		Decision: decision,
	}, nil)
}

func (c *Client) CreateTeamJob(ctx context.Context, config Config, job domainteam.Job) (domainteam.Job, error) {
	var created domainteam.Job
	err := c.do(ctx, config, http.MethodPost, "/v1/team/jobs", job, &created)
	return created, err
}

func (c *Client) TeamJobAction(ctx context.Context, config Config, jobID, action string) error {
	return c.SubmitTeamJobAction(ctx, config, jobID, TeamJobActionInput{Action: action})
}

func (c *Client) SubmitTeamJobAction(ctx context.Context, config Config, jobID string, input TeamJobActionInput) error {
	return c.do(ctx, config, http.MethodPost, "/v1/team/jobs/"+url.PathEscape(jobID)+"/action", input, nil)
}

func (c *Client) SubmitTeamJobMessage(ctx context.Context, config Config, taskID, text string, images ...UploadedImage) error {
	if len(images) > 0 {
		var cancel context.CancelFunc
		ctx, cancel = withMediaUploadTimeout(ctx)
		defer cancel()
	}
	return c.do(ctx, config, http.MethodPost, "/v1/team/jobs/"+url.PathEscape(taskID)+"/message", TeamJobMessageInput{
		Text:   text,
		Images: images,
	}, nil)
}

func (c *Client) ChangeTeamPending(ctx context.Context, config Config, taskID string, change teamrun.PendingChange) error {
	return c.do(ctx, config, http.MethodPost, "/v1/team/sessions/"+url.PathEscape(taskID)+"/pending", change, nil)
}

func (c *Client) SetTeamJobSandbox(ctx context.Context, config Config, jobID, taskID, sandbox string) error {
	return c.do(ctx, config, http.MethodPost, "/v1/team/jobs/"+url.PathEscape(jobID)+"/sandbox", TeamJobSandboxInput{
		TaskID:  taskID,
		Sandbox: sandbox,
	}, nil)
}

func (c *Client) TeamSession(ctx context.Context, config Config, taskID string, offset int64) (TeamSessionView, error) {
	var view TeamSessionView
	path := "/v1/team/sessions/" + url.PathEscape(taskID)
	if offset > 0 {
		path += "?offset=" + strconv.FormatInt(offset, 10)
	}
	err := c.do(ctx, config, http.MethodGet, path, nil, &view)
	return view, err
}

func (c *Client) TeamBriefingFeedback(ctx context.Context, config Config, feedID string, useful bool) error {
	return c.do(ctx, config, http.MethodPost, "/v1/team/briefing/feedback", TeamBriefingFeedbackInput{
		FeedID: feedID,
		Useful: useful,
	}, nil)
}

func (c *Client) RequestTeamBriefing(ctx context.Context, config Config, workspaceID string) (domainteam.Job, error) {
	var job domainteam.Job
	err := c.do(ctx, config, http.MethodPost, "/v1/team/briefing/request", TeamBriefingRequestInput{
		WorkspaceID: workspaceID,
	}, &job)
	return job, err
}

func (c *Client) MarkTeamFeedRead(ctx context.Context, config Config, channelSlug string) error {
	return c.do(ctx, config, http.MethodPost, "/v1/team/read", TeamReadInput{
		ChannelSlug: channelSlug,
	}, nil)
}

func (c *Client) PauseTeam(ctx context.Context, config Config, paused bool) error {
	return c.do(ctx, config, http.MethodPost, "/v1/team/pause", TeamPauseInput{
		Paused: paused,
	}, nil)
}
