package team

import "time"

// FeedItem represents one quiet, owner-facing entry in the team channel timeline.
// Intermediate runtime noise (queued/running/retries) stays in task details;
// the feed only carries owner messages, brain replies, decisions, and outcomes.
type FeedItem struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"` // owner, brain, result, decision, notice
	From        string    `json:"from"`
	Text        string    `json:"text"`
	Actions     []string  `json:"actions,omitempty"`
	Channels    []string  `json:"channels,omitempty"`
	Brief       *BriefTag `json:"brief,omitempty"`
	Read        bool      `json:"read,omitempty"`
	WorkspaceID string    `json:"workspaceId,omitempty"`
	JobID       string    `json:"jobId,omitempty"`
	TaskID      string    `json:"taskId,omitempty"`
	DecisionID  string    `json:"decisionId,omitempty"`
	At          time.Time `json:"at"`
}

type BrainWorkspace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path,omitempty"`
}

type BrainRequest struct {
	RoutineContext string           `json:"-"`
	Text           string           `json:"text"`
	WorkspaceID    string           `json:"workspaceId,omitempty"`
	Sandbox        string           `json:"sandbox,omitempty"`
	Workspaces     []BrainWorkspace `json:"workspaces,omitempty"`
}

type BrainAction struct {
	Implementation  bool          `json:"implementation,omitempty"`
	Type            string        `json:"type"`
	Title           string        `json:"title,omitempty"`
	Prompt          string        `json:"prompt,omitempty"`
	WorkspaceID     string        `json:"workspaceId,omitempty"`
	WorkflowID      string        `json:"workflowId,omitempty"`
	MemberID        string        `json:"memberId,omitempty"`
	Harness         string        `json:"harness,omitempty"`
	Sandbox         string        `json:"sandbox,omitempty"`
	IntervalMinutes int           `json:"intervalMinutes,omitempty"`
	JobID           string        `json:"jobId,omitempty"`
	Action          string        `json:"action,omitempty"`
	Paused          *bool         `json:"paused,omitempty"`
	DecisionID      string        `json:"decisionId,omitempty"`
	Answer          string        `json:"answer,omitempty"`
	MemoryID        string        `json:"memoryId,omitempty"`
	Category        string        `json:"category,omitempty"`
	Text            string        `json:"text,omitempty"`
	Channels        []ChannelPick `json:"channels,omitempty"`
	ChannelSlug     string        `json:"channelSlug,omitempty"`
	ChannelName     string        `json:"channelName,omitempty"`
	ChannelGoal     string        `json:"channelGoal,omitempty"`
	Archived        *bool         `json:"archived,omitempty"`
}

type BrainReply struct {
	Reply   string   `json:"reply"`
	Actions []string `json:"actions,omitempty"`
}
