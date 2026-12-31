// Package team models durable goals and recurring work above workflow runs.
package team

import (
	"errors"
	"strings"
	"time"

	access "github.com/openmodu/onecatch/internal/domain/sandbox"
)

const MaxAutomaticWakes = 6

// DeliveryPolicy is granted by the owner, never by a plan.
type DeliveryPolicy struct {
	Proactive bool `json:"proactive,omitempty"`
	AutoPR    bool `json:"autoPR,omitempty"`
}

// DeliveryPolicyFor keeps explicit opt-outs, including all-false overrides.
func (s State) DeliveryPolicyFor(id string) DeliveryPolicy {
	if id == "" || id == RoutineWorkspace {
		return DeliveryPolicy{}
	}
	if p, ok := s.DeliveryPolicies[id]; ok {
		return p
	}
	return s.DeliveryDefaults
}

// Each step gets a separate session. All steps refer to the original goal
// and the same checkout. Only the scheduler can set these fields.
type Delivery struct {
	ID         string
	Stage      string
	Round      int
	AutoPR     bool
	Proactive  bool
	ReviewTask string
}

func (d *Delivery) FixedSandbox() bool {
	return d != nil && (d.Stage != "develop" || d.AutoPR || d.Proactive)
}

type Job struct {
	Implementation   bool      `json:"implementation,omitempty"`
	Delivery         *Delivery `json:"delivery,omitempty"`
	Kind             string    `json:"kind,omitempty"`   // "", "briefing"
	Source           string    `json:"source,omitempty"` // owner@chat, owner, routine, briefing, delegate
	Channels         []string  `json:"channels,omitempty"`
	LastActivityAt   time.Time `json:"lastActivityAt,omitempty"`
	StallNotified    bool      `json:"stallNotified,omitempty"`
	UnlockedGates    []string  `json:"unlockedGates,omitempty"`
	RepairTaskID     string    `json:"repairTaskId,omitempty"`
	RepairAttempt    string    `json:"repairAttempt,omitempty"`
	JudgeDecisionID  string    `json:"judgeDecisionId,omitempty"`
	Context          string    `json:"-"`
	Model            string    `json:"model,omitempty"`
	MemberID         string    `json:"memberId,omitempty"`
	ParentID         string    `json:"parentId,omitempty"`
	Depth            int       `json:"depth,omitempty"`
	ProcessedReports []string  `json:"processedReports,omitempty"`
	DispatchedAt     time.Time `json:"dispatchedAt,omitempty"`
	ChildrenRound    int       `json:"childrenRound,omitempty"`

	WakeCount       int         `json:"wakeCount,omitempty"`
	NextCheck       time.Time   `json:"nextCheck,omitempty"`
	WaitChecks      int         `json:"waitChecks,omitempty"`
	ID              string      `json:"id"`
	Title           string      `json:"title"`
	Prompt          string      `json:"prompt"`
	WorkspaceID     string      `json:"workspaceId"`
	WorkflowID      string      `json:"workflowId"`
	Harness         string      `json:"harness"`
	Sandbox         string      `json:"sandbox"`
	PreviousTaskID  string      `json:"-"` // Resolved from team history at dispatch only.
	RoutineAgent    string      `json:"routineAgent,omitempty"`
	RoutineTask     string      `json:"routineTask,omitempty"`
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

type ChannelPost struct {
	WorkspaceID string    `json:"workspaceId"`
	Text        string    `json:"text"`
	At          time.Time `json:"at"`
}
type State struct {
	DeliveryDefaults    DeliveryPolicy            `json:"deliveryDefaults,omitzero"`
	DeliveryPolicies    map[string]DeliveryPolicy `json:"deliveryPolicies,omitempty"`
	RetiredRoutineTasks map[string]bool           `json:"retiredRoutineTasks,omitempty"`
	ReportWeek          string                    `json:"reportWeek,omitempty"`
	AutoBriefing        bool                      `json:"autoBriefing,omitempty"`
	LastBriefingAt      time.Time                 `json:"lastBriefingAt,omitempty"`
	LastTickAt          time.Time                 `json:"lastTickAt,omitempty"`
	Channels            []Channel                 `json:"channels,omitempty"`
	Attention           AttentionBudget           `json:"attention,omitempty"`
	ExtraGates          []string                  `json:"extraGates,omitempty"`
	Feed                []FeedItem                `json:"feed,omitempty"`
	Posts               []ChannelPost             `json:"posts,omitempty"`
	Daily               map[string]map[string]int `json:"daily,omitempty"`
	AutoRepair          bool                      `json:"autoRepair,omitempty"`
	JudgeEnabled        bool                      `json:"judgeEnabled"`
	Autonomy            string                    `json:"autonomy,omitempty"`
	MaxActive           int                       `json:"maxActive,omitempty"`
	Members             []Member                  `json:"members,omitempty"`
	Memories            []Memory                  `json:"memories,omitempty"`
	Decisions           []Decision                `json:"decisions,omitempty"`
	Audit               []Audit                   `json:"audit,omitempty"`

	Version int   `json:"version"`
	Paused  bool  `json:"paused"`
	Jobs    []Job `json:"jobs"`
}

func Validate(j Job) error {
	if strings.TrimSpace(j.Title) == "" || strings.TrimSpace(j.Prompt) == "" || j.WorkspaceID == "" || j.WorkflowID == "" {
		return errors.New("请填写目标名称、任务说明并选择项目和执行策略")
	}
	if len([]rune(j.Title)) > 160 || len(j.Prompt) > 100000 {
		return errors.New("目标名称或任务说明过长")
	}
	if j.IntervalMinutes != 0 || j.Calendar != "" {
		if err := ValidateCadence(j.IntervalMinutes, j.Calendar); err != nil {
			return err
		}
	}
	if !access.Valid(j.Sandbox) {
		return errors.New("团队任务权限无效")
	}
	return nil
}

func Busy(status string) bool {
	return status == "delegated" || status == "input" || status == "waiting" || status == "dispatching" || status == "ready" || status == "queued" || status == "running" || status == "cancelling" || status == "paused"
}

func CanCancel(status string) bool {
	return Busy(status) && status != "dispatching" && status != "cancelling"
}
