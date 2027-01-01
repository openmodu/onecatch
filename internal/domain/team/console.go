package team

import "strconv"

// ConsoleRequest is the complete vocabulary exposed to paired clients. The
// host resolves identifiers and builds the actual hub request itself.
type ConsoleRequest struct {
	Op       string `json:"op"`
	ID       string `json:"id,omitempty"`
	Value    string `json:"value,omitempty"`
	Previous string `json:"previous,omitempty"`
	Number   int    `json:"number,omitempty"`
	Head     string `json:"head,omitempty"`
	Base     string `json:"base,omitempty"`
	Ledger   string `json:"ledger,omitempty"`
	Action   string `json:"action,omitempty"`
}

// Only the local desktop accesses secret names and update times. Keep them
// out of serialized replies as well as the team snapshot and phone cache.
type SecretInfo struct {
	Name    string `json:"name"`
	Updated string `json:"updated"`
}

type ConsoleResult struct {
	Keys     []SecretInfo `json:"-"`
	Feed     []FeedItem   `json:"feed,omitempty"`
	Channels []Channel    `json:"channels,omitempty"`
	Options  *Options     `json:"options,omitempty"`
	Files    []TeamFile   `json:"files,omitempty"`
	File     *TeamFile    `json:"file,omitempty"`
	Pulls    *Pulls       `json:"pulls,omitempty"`
	Pull     *PullRequest `json:"pull,omitempty"`
	Message  string       `json:"message,omitempty"`
}

type TeamFile struct {
	Path, Updated, Content string
	Size                   int64
}

type Options struct {
	// Personal is the saved preference. Assistant is the resolved order,
	// including automatic selection when no preference is set.
	Personal    []string
	Assistant   []string
	Autonomy    string
	MaxParallel *int `json:"max_parallel"`
	MediaDays   int  `json:"media_days"`
	Agents      []AgentOptions
	Routines    []Routine
	Hosts       []Machine
	GitHub      struct {
		Repos  []string
		Method string `json:"default_merge_method"`
	}
	Slack, Discord Integration
	// Only named preferences leave the host. Raw settings can contain secrets.
	Judge         bool
	Notifications NotificationOptions
	MCP           []MCPService
	Commands      []Shortcut
}
type Shortcut struct {
	Name string `json:"name"`
	Text string `json:"text"`
}
type MCPService struct {
	Name, Type string
	Enabled    bool
	Definition string `json:"definition,omitempty"`
}
type NotificationOptions struct {
	Kinds map[string]bool `json:"kinds"`
	Quiet *QuietHours     `json:"quiet_hours"`
	TZ    string          `json:"tz"`
}
type QuietHours struct {
	Start string `json:"start"`
	End   string `json:"end"`
}
type Integration struct {
	State, Team, User, Bot, Error string
	Received, Replied, Waiting    int
	Rules                         struct {
		Enabled                 bool
		Channels, Keywords, CLI []string
		Signature               string
		DailyLimit              int `json:"daily_limit"`
		Guilds                  []Guild
	}
	Guilds []struct {
		ID, Name string
		Channels []struct{ ID, Name string }
	}
	Check struct {
		Items []struct{ ID, Status, Detail, Code string }
	}
}
type Guild struct {
	ID       string   `json:"id"`
	Name     string   `json:"name,omitempty"`
	Channels []string `json:"channels"`
}
type AgentOptions struct {
	ID, Title, About, Autonomy string
	CLIs                       []string
	FollowsPersonal            bool
}
type Routine struct {
	Name, Desc, Every, Agent string
	Enabled                  bool
}
type Machine struct {
	Host, Seen, OS, Arch, Rev string
	Priority                  int
	Primary                   bool
	Tags, Caps, CLIs          []string
	Running, Recent           []struct{ ID, Title, State string }
	Update                    struct{ State, Detail string }
}
type Pulls struct {
	Items                                []PullRequest
	Repos                                []string
	UpdatedAt, Error, DefaultMergeMethod string
	Refreshing                           bool
	Ops                                  []struct{ PrID, State, Message, TaskID string }
}
type PullRequest struct {
	Repo, Title, Body, Excerpt, Author, URL                                                        string
	Number, Additions, Deletions, ChangedFiles, UnresolvedThreads                                  int
	HeadRef, BaseRef, HeadSha, ReviewStatus, ReviewSource, Mergeable, MergeStateStatus, DecisionID string
	AllowedMethods                                                                                 []string
	IsDraft, ReviewStale, LabelUnverified, InvolvesMe                                              bool
	Risks                                                                                          struct {
		APISummary, PerfSummary, Security string
		APIChange, PerfRegression         bool
	}
	CI struct {
		State  string
		Checks []struct{ Name, Status, URL string }
	}
	Discussions    []struct{ Author, State, Path, Body, At string }
	LinkedTasks    []struct{ ID, Title, State, Summary, Step string }
	Story          []struct{ At, Agent, Text, TaskID string }
	PrivateReports []struct{ Path, Name, Kind string }
	Ledger         *Review
	LedgerRounds   []Review
	Merge          *struct{ State, Note, TaskID string }
}
type Review struct {
	Date, HeadSha, TaskID, Summary, Verdict string
	Round                                   *int
}

func (p PullRequest) Seen() string {
	r := p.Ledger
	if r == nil || r.Verdict != "changes_requested" {
		return ""
	}
	round := ""
	if r.Round != nil {
		round = strconv.Itoa(*r.Round)
	}
	return r.Date + "|" + r.HeadSha + "|" + round + "|" + r.TaskID
}
