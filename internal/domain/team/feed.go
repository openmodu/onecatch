package team

import (
	"strings"
	"time"
)

// FeedItem represents one quiet, owner-facing entry in the team channel timeline.
// Intermediate runtime noise (queued/running/retries) stays in task details;
// the feed only carries owner messages, brain replies, decisions, and outcomes.
type FeedItem struct {
	EventKind   string   `json:"eventKind,omitempty"`
	Priority    string   `json:"priority,omitempty"`
	Attachments []string `json:"attachments,omitempty"`
	// Topic is set only for messages sent in a channel. Channels also includes
	// inferred task associations, which may appear in the main feed.
	Topic       string    `json:"topic,omitempty"`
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

const UnassignedMember = "未指定成员"

// MemberName reports the recorded assignment even if the member was later
// disabled. A missing assignment does not imply the lead performed the work.
func (j Job) MemberName(members []Member) string {
	if id := strings.TrimSpace(j.MemberID); id != "" {
		for _, m := range members {
			if m.ID == id && strings.TrimSpace(m.Name) != "" {
				return strings.TrimSpace(m.Name)
			}
		}
		return id
	}
	if j.Kind == "briefing" {
		return "幕僚长"
	}
	return UnassignedMember
}

// FeedSender preserves the name recorded at completion. Older outcome
// messages used "团队" when the scheduler had no member to attribute them to.
func (s State) FeedSender(item FeedItem) string {
	name := strings.TrimSpace(item.From)
	if (item.Kind != "result" && item.Kind != "decision") || (name != "" && name != "团队") {
		return name
	}
	// Brief.Agent can be a quota bucket ("lead") even for unassigned work.
	for _, j := range s.Jobs {
		if item.JobID != "" && j.ID == item.JobID && (item.TaskID == "" || item.TaskID == j.TaskID) {
			return j.MemberName(s.Members)
		}
	}
	return UnassignedMember
}

// ReplyTitle only resolves the current dispatch. A historical result must
// never redirect a reply to a later run of the same goal.
func (s State) ReplyTitle(id string) string {
	if id != "" {
		for _, j := range s.Jobs {
			if j.TaskID == id && j.Enabled && j.JudgeDecisionID == "" && j.Status != "cancelled" && j.Status != "cancelling" && j.Status != "scheduled" && j.Status != "rejected" {
				return j.Title
			}
		}
	}
	return ""
}

type TeamHost struct {
	OS        string   `json:"os,omitempty"`
	Arch      string   `json:"arch,omitempty"`
	Active    int      `json:"active,omitempty"`
	Capacity  int      `json:"capacity,omitempty"`
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Online    bool     `json:"online"`
	Available bool     `json:"available"`
	Runtimes  []string `json:"runtimes"`
}

type BrainRequest struct {
	Images      []string `json:"-"`
	ChannelSlug string   `json:"channelSlug,omitempty"`
	ReplyTo     string   `json:"replyTo,omitempty"`
	Text        string   `json:"text"`
	WorkspaceID string   `json:"workspaceId,omitempty"`
	Sandbox     string   `json:"sandbox,omitempty"`
}

type BrainReply struct {
	Reply   string   `json:"reply"`
	Actions []string `json:"actions,omitempty"`
}

func (r BrainRequest) Channels() []string {
	if r.ChannelSlug != "" {
		return []string{r.ChannelSlug}
	}
	return nil
}

func (s State) MainFeed() []FeedItem {
	for i, item := range s.Feed {
		if item.Topic == "" {
			continue
		}
		main := make([]FeedItem, i, len(s.Feed))
		copy(main, s.Feed[:i])
		for _, item := range s.Feed[i+1:] {
			if item.Topic == "" {
				main = append(main, item)
			}
		}
		return main
	}
	return s.Feed
}
