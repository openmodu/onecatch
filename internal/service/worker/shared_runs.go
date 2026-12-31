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
	"unicode/utf8"

	domaintasks "github.com/openmodu/onecatch/internal/domain/tasks"
	domainworkspaces "github.com/openmodu/onecatch/internal/domain/workspaces"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

// SharedRun is a projection of the host's durable task record. Clients cache
// it for offline viewing; only the host owns execution and history.
type SharedRun struct {
	RemoteWorker    bool                       `json:"remoteWorker,omitempty"`
	CanSteer        bool                       `json:"canSteer,omitempty"`
	Attachments     []domaintasks.Attachment   `json:"attachments,omitempty"`
	ID              string                     `json:"id"`
	ConversationID  string                     `json:"conversationId"`
	WorkerID        string                     `json:"workerId"`
	WorkspaceID     string                     `json:"workspaceId"`
	Runtime         agentrun.Runtime           `json:"runtime"`
	Sandbox         string                     `json:"sandbox,omitempty"`
	Model           string                     `json:"model,omitempty"`
	ReasoningEffort string                     `json:"reasoningEffort,omitempty"`
	ServiceTier     string                     `json:"serviceTier,omitempty"`
	Provider        string                     `json:"provider,omitempty"`
	Branch          string                     `json:"branch,omitempty"`
	Worktree        *domainworkspaces.Worktree `json:"worktree,omitempty"`
	Prompt          string                     `json:"prompt"`
	Category        string                     `json:"category,omitempty"`
	Title           string                     `json:"title,omitempty"`
	TurnCount       int                        `json:"turnCount,omitempty"`
	Status          string                     `json:"status"`
	Shared          bool                       `json:"shared,omitempty"`
	Events          []agentrun.Event           `json:"events,omitempty"`
	// EventsTotal is the length of the whole transcript and EventsOffset the
	// index Events starts at, so a phone that was handed the newest page can
	// tell how much history is still on the host and ask for the page before.
	EventsTotal  int              `json:"eventsTotal,omitempty"`
	EventsOffset int              `json:"eventsOffset,omitempty"`
	Result       *agentrun.Result `json:"result,omitempty"`
	// Queued is what the reader sent while this turn was still running, in the
	// order the host will hand it to the agent.
	Queued     []QueuedInstruction `json:"queued,omitempty"`
	Error      string              `json:"error,omitempty"`
	UpdatedAt  time.Time           `json:"updatedAt"`
	StartedAt  time.Time           `json:"startedAt"`
	FinishedAt *time.Time          `json:"finishedAt,omitempty"`
}

// QueuedInstruction is a message waiting for the current turn to end. The
// host owns the queue — the phone may be closed before the agent gets to it.
type QueuedInstruction struct {
	CanSteer    bool      `json:"canSteer,omitempty"`
	ID          string    `json:"id"`
	Text        string    `json:"text"`
	Attachments []string  `json:"attachments,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

// QueuedPrompt is the body of a queue request.
type QueuedPrompt struct {
	Prompt string          `json:"prompt"`
	Images []UploadedImage `json:"images,omitempty"`
}

// UploadedImage carries a mobile-picked image inline for a new task, resume,
// or queued follow-up so the desktop host can persist it as a task attachment.
type UploadedImage struct {
	Name     string `json:"name,omitempty"`
	MIMEType string `json:"mimeType,omitempty"`
	Data     []byte `json:"data"`
}

type SharedRunInput struct {
	Sandbox         string          `json:"sandbox,omitempty"`
	WorkspaceID     string          `json:"workspaceId"`
	ConversationID  string          `json:"conversationId,omitempty"`
	Runtime         string          `json:"runtime"`
	Prompt          string          `json:"prompt"`
	Images          []UploadedImage `json:"images,omitempty"`
	Model           string          `json:"model,omitempty"`
	ReasoningEffort string          `json:"reasoningEffort,omitempty"`
	ServiceTier     string          `json:"serviceTier,omitempty"`
	WorktreeMode    string          `json:"worktreeMode,omitempty"`
	WorktreeID      string          `json:"worktreeId,omitempty"`
	Branch          string          `json:"branch,omitempty"`
}

// ComposeOptions advertises the desktop host's live models, reasoning/thinking
// levels, worktrees, and git branches for a project + runtime pair so mobile
// can offer the same composer pickers as desktop.
type ComposeOptions struct {
	DefaultSandbox string                       `json:"defaultSandbox,omitempty"`
	Runtime        string                       `json:"runtime,omitempty"`
	DefaultModel   string                       `json:"defaultModel,omitempty"`
	DefaultEffort  string                       `json:"defaultEffort,omitempty"`
	Models         []agentrun.HarnessModel      `json:"models,omitempty"`
	Efforts        []string                     `json:"efforts,omitempty"`
	AutoWorktree   bool                         `json:"autoWorktree,omitempty"`
	IsGitRepo      bool                         `json:"isGitRepo,omitempty"`
	CurrentBranch  string                       `json:"currentBranch,omitempty"`
	Worktrees      []domainworkspaces.Worktree  `json:"worktrees,omitempty"`
	Branches       []domainworkspaces.GitBranch `json:"branches,omitempty"`
}

// SharedComposeProvider is an optional extension implemented by hosts that can
// advertise live compose pickers (models, thinking levels, worktrees, branches).
type SharedComposeProvider interface {
	ComposeOptions(ctx context.Context, workspaceID, runtime string) (ComposeOptions, error)
}

type SharedRunPage struct {
	Items      []SharedRun `json:"items"`
	NextCursor string      `json:"nextCursor,omitempty"`
}

// TranscriptWindow asks for one page of a run's transcript, counted from the
// start of the transcript so offsets stay valid while a run keeps appending.
type TranscriptWindow struct {
	// Limit bounds the page; 0 asks for the whole transcript.
	Limit int
	// Before is the exclusive end of the page. Zero or less asks for the
	// newest page, which is what opening a conversation wants.
	Before int
}

// MaxSharedEventText caps one tool event's text on its way to a remote client.
// A file edit's result can be 150 KB — the whole file, echoed back — and a page
// of two hundred of those is megabytes that a phone spends seconds receiving,
// decoding and laying out, to draw a line it keeps collapsed anyway.
const MaxSharedEventText = 4096

// Apply slices the assembled transcript to the requested page, trims tool
// output no remote client will read in full, and reports where the page starts.
func (w TranscriptWindow) Apply(events []agentrun.Event) ([]agentrun.Event, int) {
	end := len(events)
	if w.Before > 0 && w.Before < end {
		end = w.Before
	}
	start := 0
	if w.Limit > 0 && end-w.Limit > 0 {
		start = end - w.Limit
	}
	return trimSharedEvents(events[start:end]), start
}

// trimSharedEvents shortens oversized tool bodies. Prose — the prompt, the
// reply, the reasoning — is what the reader opened the conversation for and is
// never cut. The page is copied only when something actually needs trimming, so
// an ordinary one is passed through untouched.
func trimSharedEvents(events []agentrun.Event) []agentrun.Event {
	trimmed := events
	for i, event := range events {
		if event.Kind != agentrun.KindToolUse && event.Kind != agentrun.KindToolResult {
			continue
		}
		if len(event.Text) <= MaxSharedEventText {
			continue
		}
		if &trimmed[0] == &events[0] {
			trimmed = append([]agentrun.Event{}, events...)
		}
		trimmed[i].Text = truncateEventText(event.Text)
	}
	return trimmed
}

// truncateEventText cuts on a rune boundary and says so, so the reader can tell
// a trimmed tool result from one that really ended there.
func truncateEventText(text string) string {
	cut := MaxSharedEventText
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "\n…（输出过长，完整内容在桌面端）"
}

type SharedRuns interface {
	List(context.Context, string) (SharedRunPage, error)
	Get(context.Context, string, TranscriptWindow) (SharedRun, error)
	Start(context.Context, SharedRunInput) (SharedRun, error)
	Import(context.Context, SharedRun) (SharedRun, error)
	Interrupt(context.Context, string) error
	RespondUserInput(context.Context, string, string, agentrun.UserInputResponse) error
	RespondPermission(context.Context, string, string, string) error
	// Rename and Remove act on a conversation, not one of its runs: that is
	// what a phone shows in its list and what the host stores as a task.
	Rename(ctx context.Context, conversationID, title string) error
	Remove(ctx context.Context, conversationID string) error
	// Queue holds a message until the running turn ends, the way the desktop
	// composer does; EditQueued updates a pending item in place and Dequeue
	// takes one back out. All answer with the queue as it now stands.
	Queue(ctx context.Context, runID, prompt string) ([]QueuedInstruction, error)
	EditQueued(ctx context.Context, runID, instructionID, prompt string) ([]QueuedInstruction, error)
	Steer(ctx context.Context, runID, prompt string, images []UploadedImage) ([]QueuedInstruction, error)
	SteerQueued(ctx context.Context, runID, instructionID string) ([]QueuedInstruction, error)
	Dequeue(ctx context.Context, runID, instructionID string) ([]QueuedInstruction, error)
	// Usage reports each runtime's account quota and recent daily activity, so
	// the phone can show the same board the desktop does. A runtime the host
	// cannot report is left out rather than failing the request.
	Usage(ctx context.Context, refresh bool) ([]agentrun.AccountUsage, error)
}

type ConversationTitle struct {
	Title string `json:"title"`
}

type ConversationSandbox struct {
	Sandbox string `json:"sandbox"`
}

// SharedSandboxUpdater is an optional extension implemented by hosts that let
// mobile clients change a stopped conversation's sandbox.
type SharedSandboxUpdater interface {
	SetSandbox(ctx context.Context, conversationID, sandbox string) error
}

// SharedQueueWithImages is an optional extension implemented by hosts that
// accept image attachments on queued follow-up messages.
type SharedQueueWithImages interface {
	QueueWithImages(ctx context.Context, runID, prompt string, images []UploadedImage) ([]QueuedInstruction, error)
}

func (s *Server) SetSharedRuns(runs SharedRuns) { s.sharedRuns = runs }

func (s *Server) sharedRunsHandler(w http.ResponseWriter, r *http.Request) {
	if s.sharedRuns == nil {
		writeError(w, http.StatusNotImplemented, "shared_runs_unavailable", "this worker does not share task history")
		return
	}
	var value any
	var err error
	id := r.PathValue("runID")
	switch {
	case r.Pattern == "POST /v1/shared-runs/{runID}/user-input/{requestID}":
		var input agentrun.UserInputResponse
		if err = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&input); err == nil {
			err = s.sharedRuns.RespondUserInput(r.Context(), id, r.PathValue("requestID"), input)
		}
	case r.URL.Path == "/v1/shared-runs/import":
		var input SharedRun
		if err = json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&input); err == nil {
			value, err = s.sharedRuns.Import(r.Context(), input)
		}
	case r.Method == http.MethodGet && id == "":
		value, err = s.sharedRuns.List(r.Context(), r.URL.Query().Get("cursor"))
	case r.Method == http.MethodGet:
		query := r.URL.Query()
		limit, _ := strconv.Atoi(query.Get("limit"))
		before, _ := strconv.Atoi(query.Get("before"))
		value, err = s.sharedRuns.Get(r.Context(), id, TranscriptWindow{Limit: limit, Before: before})
	case r.Method == http.MethodPost && r.PathValue("instructionID") != "":
		value, err = s.sharedRuns.SteerQueued(r.Context(), id, r.PathValue("instructionID"))
	case r.Method == http.MethodPost && (strings.HasSuffix(r.URL.Path, "/queue") || strings.HasSuffix(r.URL.Path, "/steer")):
		var input QueuedPrompt
		if err = json.NewDecoder(io.LimitReader(r.Body, MaxMediaUploadBodyBytes)).Decode(&input); err == nil {
			if strings.HasSuffix(r.URL.Path, "/steer") {
				value, err = s.sharedRuns.Steer(r.Context(), id, input.Prompt, input.Images)
			} else if len(input.Images) > 0 {
				if q, ok := s.sharedRuns.(SharedQueueWithImages); ok {
					value, err = q.QueueWithImages(r.Context(), id, input.Prompt, input.Images)
				} else {
					value, err = s.sharedRuns.Queue(r.Context(), id, input.Prompt)
				}
			} else {
				value, err = s.sharedRuns.Queue(r.Context(), id, input.Prompt)
			}
		}
	case strings.Contains(r.URL.Path, "/queue/") && r.Method == http.MethodPatch:
		var input QueuedPrompt
		if err = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&input); err == nil {
			value, err = s.sharedRuns.EditQueued(r.Context(), id, r.PathValue("instructionID"), input.Prompt)
		}
	case strings.Contains(r.URL.Path, "/queue/"):
		value, err = s.sharedRuns.Dequeue(r.Context(), id, r.PathValue("instructionID"))
	case r.Method == http.MethodDelete:
		err = s.sharedRuns.Remove(r.Context(), r.PathValue("conversationID"))
	case strings.HasSuffix(r.URL.Path, "/rename"):
		var input ConversationTitle
		if err = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&input); err == nil {
			err = s.sharedRuns.Rename(r.Context(), r.PathValue("conversationID"), input.Title)
		}
	case strings.HasSuffix(r.URL.Path, "/sandbox"):
		updater, ok := s.sharedRuns.(SharedSandboxUpdater)
		if !ok || updater == nil {
			writeError(w, http.StatusNotImplemented, "worker_unsupported", "this worker does not support switching conversation permissions")
			return
		}
		var input ConversationSandbox
		if err = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&input); err == nil {
			err = updater.SetSandbox(r.Context(), r.PathValue("conversationID"), input.Sandbox)
		}
	case strings.HasSuffix(r.URL.Path, "/interrupt"):
		err = s.sharedRuns.Interrupt(r.Context(), id)
	case strings.Contains(r.URL.Path, "/permissions/"):
		var input PermissionResponse
		if err = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&input); err == nil {
			err = s.sharedRuns.RespondPermission(r.Context(), id, r.PathValue("requestID"), input.Decision)
		}
	default:
		var input SharedRunInput
		decoder := json.NewDecoder(io.LimitReader(r.Body, MaxMediaUploadBodyBytes))
		decoder.DisallowUnknownFields()
		if err = decoder.Decode(&input); err == nil {
			value, err = s.sharedRuns.Start(r.Context(), input)
		}
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "shared_run_failed", err.Error())
		return
	}
	if value == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (c *Client) ListSharedRuns(ctx context.Context, config Config, cursor string) (SharedRunPage, error) {
	var page SharedRunPage
	err := c.do(ctx, config, http.MethodGet, "/v1/shared-runs?cursor="+url.QueryEscape(cursor), nil, &page)
	return page, err
}
func (c *Client) GetSharedRun(ctx context.Context, config Config, id string, window TranscriptWindow) (SharedRun, error) {
	var run SharedRun
	path := "/v1/shared-runs/" + url.PathEscape(id)
	query := url.Values{}
	if window.Limit > 0 {
		query.Set("limit", strconv.Itoa(window.Limit))
	}
	if window.Before > 0 {
		query.Set("before", strconv.Itoa(window.Before))
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	err := c.do(ctx, config, http.MethodGet, path, nil, &run)
	return run, err
}
func (c *Client) StartSharedRun(ctx context.Context, config Config, input SharedRunInput) (SharedRun, error) {
	if len(input.Images) > 0 {
		var cancel context.CancelFunc
		ctx, cancel = withMediaUploadTimeout(ctx)
		defer cancel()
	}
	var run SharedRun
	err := c.do(ctx, config, http.MethodPost, "/v1/shared-runs", input, &run)
	return run, err
}

// usage answers the phone's usage board. A worker that shares no history has
// nothing to report either, so it answers the same "unavailable" as the rest.
func (s *Server) usage(w http.ResponseWriter, r *http.Request) {
	if s.sharedRuns == nil {
		writeError(w, http.StatusNotImplemented, "shared_runs_unavailable", "this worker does not share task history")
		return
	}
	items, err := s.sharedRuns.Usage(r.Context(), r.URL.Query().Get("refresh") != "")
	if err != nil {
		writeError(w, http.StatusBadRequest, "usage_failed", err.Error())
		return
	}
	if items == nil {
		items = []agentrun.AccountUsage{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (c *Client) SharedUsage(ctx context.Context, config Config, refresh bool) ([]agentrun.AccountUsage, error) {
	// A cold board or a manual refresh can spend up to 20s reading a
	// provider. Leave room for the response without changing other RPCs.
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	var usage []agentrun.AccountUsage
	path := "/v1/usage"
	if refresh {
		path += "?refresh=1"
	}
	err := c.do(ctx, config, http.MethodGet, path, nil, &usage)
	return usage, err
}

func (c *Client) RenameSharedConversation(ctx context.Context, config Config, id, title string) error {
	return c.do(ctx, config, http.MethodPost, "/v1/shared-conversations/"+url.PathEscape(id)+"/rename", ConversationTitle{Title: title}, nil)
}

func (c *Client) SetSharedConversationSandbox(ctx context.Context, config Config, id, sandbox string) error {
	return c.do(ctx, config, http.MethodPost, "/v1/shared-conversations/"+url.PathEscape(id)+"/sandbox", ConversationSandbox{Sandbox: sandbox}, nil)
}

func (c *Client) RemoveSharedConversation(ctx context.Context, config Config, id string) error {
	return c.do(ctx, config, http.MethodDelete, "/v1/shared-conversations/"+url.PathEscape(id), nil, nil)
}

// QueueSharedFollowUp holds a message for the turn that is still running, and
// RemoveSharedQueued takes one back out. Both answer with the whole queue.
func (c *Client) QueueSharedFollowUp(ctx context.Context, config Config, id, prompt string, images ...UploadedImage) ([]QueuedInstruction, error) {
	if len(images) > 0 {
		var cancel context.CancelFunc
		ctx, cancel = withMediaUploadTimeout(ctx)
		defer cancel()
	}
	queued := []QueuedInstruction{}
	err := c.do(ctx, config, http.MethodPost, "/v1/shared-runs/"+url.PathEscape(id)+"/queue", QueuedPrompt{Prompt: prompt, Images: images}, &queued)
	return queued, err
}

func (c *Client) EditSharedQueued(ctx context.Context, config Config, id, instructionID, prompt string) ([]QueuedInstruction, error) {
	queued := []QueuedInstruction{}
	err := c.do(ctx, config, http.MethodPatch, "/v1/shared-runs/"+url.PathEscape(id)+"/queue/"+url.PathEscape(instructionID), QueuedPrompt{Prompt: prompt}, &queued)
	return queued, err
}

func (c *Client) SteerSharedRun(ctx context.Context, config Config, id, prompt string, images []UploadedImage) ([]QueuedInstruction, error) {
	if len(images) > 0 {
		var cancel context.CancelFunc
		ctx, cancel = withMediaUploadTimeout(ctx)
		defer cancel()
	}
	queued := []QueuedInstruction{}
	err := c.do(ctx, config, http.MethodPost, "/v1/shared-runs/"+url.PathEscape(id)+"/steer", QueuedPrompt{Prompt: prompt, Images: images}, &queued)
	return queued, err
}

func (c *Client) SteerSharedQueued(ctx context.Context, config Config, id, instructionID string) ([]QueuedInstruction, error) {
	queued := []QueuedInstruction{}
	err := c.do(ctx, config, http.MethodPost, "/v1/shared-runs/"+url.PathEscape(id)+"/queue/"+url.PathEscape(instructionID)+"/steer", nil, &queued)
	return queued, err
}

func (c *Client) RemoveSharedQueued(ctx context.Context, config Config, id, instructionID string) ([]QueuedInstruction, error) {
	queued := []QueuedInstruction{}
	err := c.do(ctx, config, http.MethodDelete, "/v1/shared-runs/"+url.PathEscape(id)+"/queue/"+url.PathEscape(instructionID), nil, &queued)
	return queued, err
}

func (c *Client) InterruptSharedRun(ctx context.Context, config Config, id string) error {
	return c.do(ctx, config, http.MethodPost, "/v1/shared-runs/"+url.PathEscape(id)+"/interrupt", nil, nil)
}
func (c *Client) RespondSharedUserInput(ctx context.Context, config Config, id, requestID string, response agentrun.UserInputResponse) error {
	return c.do(ctx, config, http.MethodPost, "/v1/shared-runs/"+url.PathEscape(id)+"/user-input/"+url.PathEscape(requestID), response, nil)
}

func (c *Client) RespondSharedPermission(ctx context.Context, config Config, id, requestID, decision string) error {
	return c.do(ctx, config, http.MethodPost, "/v1/shared-runs/"+url.PathEscape(id)+"/permissions/"+url.PathEscape(requestID), PermissionResponse{Decision: decision}, nil)
}

func (s *Server) sharedCompose(w http.ResponseWriter, r *http.Request) {
	provider, ok := s.sharedRuns.(SharedComposeProvider)
	if !ok || provider == nil {
		writeError(w, http.StatusNotImplemented, "worker_unsupported", "this worker does not expose compose options")
		return
	}
	query := r.URL.Query()
	opts, err := provider.ComposeOptions(r.Context(), strings.TrimSpace(query.Get("workspaceId")), strings.TrimSpace(query.Get("runtime")))
	if err != nil {
		writeError(w, http.StatusBadRequest, "compose_options_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, opts)
}

func (c *Client) SharedComposeOptions(ctx context.Context, config Config, workspaceID, runtime string) (ComposeOptions, error) {
	var opts ComposeOptions
	query := url.Values{}
	if workspaceID != "" {
		query.Set("workspaceId", workspaceID)
	}
	if runtime != "" {
		query.Set("runtime", runtime)
	}
	path := "/v1/shared-compose"
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	err := c.do(ctx, config, http.MethodGet, path, nil, &opts)
	return opts, err
}

func (c *Client) ImportSharedRun(ctx context.Context, config Config, input SharedRun) (SharedRun, error) {
	var run SharedRun
	err := c.do(ctx, config, http.MethodPost, "/v1/shared-runs/import", input, &run)
	return run, err
}
