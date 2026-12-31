package team

import "time"

type Member struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Harness string `json:"harness"`
	Model   string `json:"model,omitempty"`
	Profile string `json:"profile"`
	Enabled bool   `json:"enabled"`
}

const (
	MemoryFocus      = "focus"
	MemoryTaste      = "taste"
	MemoryPrinciples = "principles"
	MemoryLessons    = "lessons"
)

func NormalizeMemoryCategory(category string) string {
	switch category {
	case MemoryFocus, MemoryTaste, MemoryPrinciples, MemoryLessons:
		return category
	default:
		return MemoryLessons
	}
}

func MemoryCategoryLabel(category string) string {
	switch NormalizeMemoryCategory(category) {
	case MemoryFocus:
		return "当前重心"
	case MemoryTaste:
		return "品味偏好"
	case MemoryPrinciples:
		return "工作原则"
	default:
		return "经验教训"
	}
}

type Memory struct {
	ID          string    `json:"id"`
	Category    string    `json:"category,omitempty"`
	Text        string    `json:"text"`
	WorkspaceID string    `json:"workspaceId,omitempty"`
	MemberID    string    `json:"memberId,omitempty"`
	Source      string    `json:"source"`
	Approved    bool      `json:"approved"`
	UpdatedAt   time.Time `json:"updatedAt"`
}
type Decision struct {
	Kind           string    `json:"kind,omitempty"` // "", "menu"
	SupersededBy   string    `json:"supersededBy,omitempty"`
	GateOverride   bool      `json:"gateOverride,omitempty"`
	RemindedAt     time.Time `json:"remindedAt,omitempty"`
	Repeat         bool      `json:"repeat,omitempty"`
	Automatic      bool      `json:"automatic,omitempty"`
	ShadowAnswer   string    `json:"shadowAnswer,omitempty"`
	ShadowReason   string    `json:"shadowReason,omitempty"`
	ShadowAgreed   *bool     `json:"shadowAgreed,omitempty"`
	ReportKey      string    `json:"reportKey"`
	Closed         bool      `json:"closed"`
	ID             string    `json:"id"`
	JobID          string    `json:"jobId"`
	TaskID         string    `json:"taskId"`
	RunID          string    `json:"runId"`
	Question       string    `json:"question"`
	Options        []string  `json:"options,omitempty"`
	Recommendation string    `json:"recommendation,omitempty"`
	Answer         string    `json:"answer,omitempty"`
	Applied        bool      `json:"applied"`
	Error          string    `json:"error,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	AnsweredAt     time.Time `json:"answeredAt,omitempty"`
}
type Audit struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind"`
	Ref  string    `json:"ref"`
	Text string    `json:"text"`
}

// Agent output can propose bounded work and memories, not change permissions.
type FollowUp struct {
	Title    string `json:"title"`
	Prompt   string `json:"prompt"`
	MemberID string `json:"memberId,omitempty"`
}
type Report struct {
	Review         string        `json:"review,omitempty"`
	Changed        bool          `json:"changed,omitempty"`
	Reason         string        `json:"reason,omitempty"`
	FollowUps      []FollowUp    `json:"followups,omitempty"`
	Lessons        []string      `json:"lessons,omitempty"`
	Options        []string      `json:"options,omitempty"`
	Recommendation string        `json:"recommendation,omitempty"`
	Attention      *Attention    `json:"attention,omitempty"`
	Channels       []ChannelPick `json:"channels,omitempty"`
}
type ReportEvent struct {
	Key, RunID, Question, Verdict string
	Report                        Report
}

func DefaultMembers() []Member {
	return []Member{
		{ID: "lead", Name: "协调员", Harness: "codex", Profile: "默认负责人，遵循比例原则：小改动或明确请求直接一步完成并自验，不做多余交接；只有真正可并行或多视角受益的大任务才通过 delegate 拆成独立子任务并汇总结果。结果简明有证据，不要问开放式问题。", Enabled: true},
		{ID: "chief-of-staff", Name: "幕僚长", Harness: "codex", Profile: "只读巡检各项目现状、未完成/失败任务、近期提交与 GitHub PR/Issue/CI，结合当前重心给出 1–5 条具体可执行的候选菜单（推荐项排第一），绝不问开放问题；老板选定编号后直接拆成对应子任务。", Enabled: true},
		{ID: "engineer", Name: "工程师", Harness: "codex", Profile: "实现目标，补充必要测试，保留验证证据。", Enabled: true},
		{ID: "reviewer", Name: "审查员", Harness: "codex", Profile: "独立审查正确性、回归风险和验收证据。不要把测试通过当作真实环境验证。", Enabled: true},
		{ID: "researcher", Name: "研究员", Harness: "codex", Profile: "收集可靠的一手资料，区分事实、推断与未知，给出可执行建议。", Enabled: true},
	}
}
