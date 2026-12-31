// Package team defines the shared Team Hub views and types used to read older conversations.
package team

import "time"

// GeneralWorkspace is the goal picker option for a task without a local repository.
const GeneralWorkspace = "team:general"

func TeamWide(id string) bool { return id == GeneralWorkspace || id == RoutineWorkspace }

type Activity struct {
	At    string     `json:"at"`
	Step  string     `json:"step,omitempty"`
	Steps int        `json:"steps,omitempty"`
	Model string     `json:"model,omitempty"`
	Plan  []PlanItem `json:"plan,omitempty"`
}
type PlanItem struct {
	Text  string `json:"text"`
	State string `json:"state"`
}
type TaskStep struct {
	Day  string `json:"day,omitempty"`
	Time string `json:"time,omitempty"`
	Host string `json:"host,omitempty"`
	Kind string `json:"kind,omitempty"`
	Text string `json:"text"`
}

type Job struct {
	Activity        *Activity  `json:"activity,omitempty"`
	Steps           []TaskStep `json:"steps,omitempty"`
	Images          []string   `json:"images,omitempty"`
	Requires        string     `json:"requires,omitempty"`
	Host            string     `json:"host,omitempty"`
	Priority        string     `json:"priority,omitempty"`
	Implementation  bool       `json:"implementation,omitempty"`
	Kind            string     `json:"kind,omitempty"` // "", "briefing"
	Source          string     `json:"source,omitempty"`
	Channels        []string   `json:"channels,omitempty"`
	LastActivityAt  time.Time  `json:"lastActivityAt,omitempty"`
	RepairTaskID    string     `json:"repairTaskId,omitempty"`
	JudgeDecisionID string     `json:"judgeDecisionId,omitempty"`
	Model           string     `json:"model,omitempty"`
	MemberID        string     `json:"memberId,omitempty"`
	ParentID        string     `json:"parentId,omitempty"`

	ID              string      `json:"id"`
	Title           string      `json:"title"`
	Prompt          string      `json:"prompt"`
	WorkspaceID     string      `json:"workspaceId"`
	WorkflowID      string      `json:"workflowId"`
	Harness         string      `json:"harness"`
	Sandbox         string      `json:"sandbox"`
	Calendar        string      `json:"calendar,omitempty"`
	IntervalMinutes int         `json:"intervalMinutes"`
	Enabled         bool        `json:"enabled"`
	NextRun         time.Time   `json:"nextRun"`
	CreatedAt       time.Time   `json:"createdAt"`
	TaskID          string      `json:"taskId,omitempty"`
	RunID           string      `json:"runId,omitempty"`
	Status          string      `json:"status"`
	Summary         string      `json:"summary,omitempty"`
	Error           string      `json:"error,omitempty"`
	Runs            int         `json:"runs"`
	History         []Execution `json:"history,omitempty"`
}

type Execution struct {
	TaskID    string    `json:"taskId"`
	StartedAt time.Time `json:"startedAt"`
}

type State struct {
	Commands     []Shortcut          `json:"commands,omitempty"`
	Notify       NotificationOptions `json:"notify,omitempty"`
	Engine       string              `json:"engine,omitempty"`
	Connected    bool                `json:"connected,omitempty"`
	EngineError  string              `json:"engineError,omitempty"`
	Channels     []Channel           `json:"channels,omitempty"`
	Feed         []FeedItem          `json:"feed,omitempty"`
	JudgeEnabled bool                `json:"judgeEnabled"`
	Autonomy     string              `json:"autonomy,omitempty"`
	MaxActive    int                 `json:"maxActive,omitempty"`
	Members      []Member            `json:"members,omitempty"`
	Decisions    []Decision          `json:"decisions,omitempty"`

	Version int   `json:"version"`
	Paused  bool  `json:"paused"`
	Jobs    []Job `json:"jobs"`
}

func Busy(status string) bool {
	return status == "blocked" || status == "delegated" || status == "input" || status == "waiting" || status == "dispatching" || status == "ready" || status == "queued" || status == "running" || status == "cancelling" || status == "paused"
}

func CanCancel(status string) bool {
	return Busy(status) && status != "dispatching" && status != "cancelling"
}
