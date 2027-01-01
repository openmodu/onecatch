package teamui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

func TestHubMemberToolOrder(t *testing.T) {
	calls := make(chan Request, 1)
	var s Console
	s.Open(Client{Call: func(ctx context.Context, q Request) (Result, error) {
		calls <- q
		<-ctx.Done()
		return Result{}, ctx.Err()
	}}, "home")
	t.Cleanup(s.Close)
	s.location = location{page: "members"}
	order := []string{"codex", "claude"}
	s.data.Options = &domain.Options{Agents: []domain.AgentOptions{{ID: "lead", CLIs: order}}}
	w := windowtest.New(t, window.Options{Width: 360, Height: 740, Content: el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return el.Div().WFull().HFull().Child(s.Render(cx, 12))
	}))})
	if ToolOrderLabel(order, "claude") != "首选 Codex，备用 Claude" || ToolOrderLabel(nil, "codex") != "仅用 Codex" {
		t.Fatal("member summary must show the primary and backup tools")
	}
	w.Click("执行工具")
	for _, label := range []string{"Claude", "Codex", "DSH", "Modu Code", "Pi", "Grok Build", "TRAE", "AGY"} {
		w.Want("首选 " + label)
		w.Want("备用 " + label)
	}
	w.Click("首选 Claude")
	if s.form.request.Value != "claude,codex" {
		t.Fatal("selecting the fallback as primary should swap them")
	}
	w.Click("备用 Codex")
	if s.form.request.Value != "claude" {
		t.Fatal("tapping a selected backup should clear it")
	}
	w.Click("首选 AGY")
	w.Click("备用 DSH")
	w.Click("保存")
	select {
	case q := <-calls:
		if q.Action != "agent.clis" || q.ID != "lead" || q.Previous != "codex,claude" || q.Value != "agy,dsh" {
			t.Fatalf("wrong tool order %+v", q)
		}
	case <-time.After(time.Second):
		t.Fatal("tool order was not saved")
	}
}

func TestHubPullRequiresConfirmation(t *testing.T) {
	calls := make(chan Request, 2)
	p := &domain.PullRequest{Title: "Update clients", Repo: "team/test", Number: 17, HeadRef: "client", BaseRef: "main", HeadSha: strings.Repeat("b", 40), AllowedMethods: []string{"squash"}, Ledger: &domain.Review{Verdict: "changes_requested", TaskID: "T-0002"}}
	var s Console
	s.Open(Client{Call: func(ctx context.Context, q Request) (Result, error) {
		calls <- q
		<-ctx.Done()
		return Result{}, ctx.Err()
	}}, "home")
	t.Cleanup(s.Close)
	s.location = location{page: "pr", request: Request{Op: "pr", ID: p.Repo, Number: p.Number}}
	s.data.Pull = p
	w := windowtest.New(t, window.Options{Width: 360, Height: 820, Content: el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return el.Div().WFull().HFull().Child(s.Render(cx, 12)) }))})
	w.Click("合并 · squash")
	w.Want("确认合并 · squash")
	if s.form == nil || !strings.Contains(s.form.detail, p.HeadSha) || !strings.Contains(s.form.detail, "main") {
		t.Fatal("missing target branch or reviewed revision")
	}
	w.Click("返回")
	if s.form != nil || s.busy || len(calls) > 0 {
		t.Fatal("return should dismiss without merging")
	}
	w.Click("合并 · squash")
	w.Click("确认")
	select {
	case q := <-calls:
		if q.Op != "pr.merge" || q.ID != p.Repo || q.Number != p.Number || q.Base != p.BaseRef || q.Head != p.HeadSha || q.Ledger != p.Seen() || q.Action != "squash" {
			t.Fatalf("unexpected merge %+v", q)
		}
	case <-time.After(time.Second):
		t.Fatal("confirmation didn't dispatch")
	}
}

func TestHubTopicHistoryMergesLiveItems(t *testing.T) {
	h := TopicHistory{slug: "mobile", Items: []domain.FeedItem{{ID: "first", At: time.Unix(1, 0)}, {ID: "second", Text: "old", At: time.Unix(2, 0)}}}
	live := []domain.FeedItem{{ID: "second", Channels: []string{"mobile"}, Text: "live", At: time.Unix(2, 0)}, {ID: "other", Channels: []string{"web"}}}
	got := h.Feed("mobile", live)
	if len(got) != 2 || got[0].ID != "first" || got[1].Text != "live" {
		t.Fatalf("history %+v", got)
	}
	if got = h.Feed("web", live); len(got) != 1 || got[0].ID != "other" {
		t.Fatalf("mixed topics %+v", got)
	}
	h.Close()
	if got = h.Feed("mobile", live); len(got) != 1 || got[0].Text != "live" {
		t.Fatalf("retained history %+v", got)
	}
}

func TestHubTaskHistorySearchFilterAndSort(t *testing.T) {
	jobs := []domain.Job{
		{TaskID: "T-0001", MemberID: "dev", Title: "test", Status: "queued", LastActivityAt: time.Unix(5, 0), CreatedAt: time.Unix(1, 0)},
		{TaskID: "T-0002", MemberID: "dev", Title: "fix", Status: "blocked", LastActivityAt: time.Unix(4, 0), CreatedAt: time.Unix(3, 0)},
		{TaskID: "T-0003", MemberID: "lead", Title: "test", Status: "completed"},
		{TaskID: "ts_archive", MemberID: "dev", Status: "queued"},
	}
	s := Console{location: location{filter: "waiting", query: "dev"}}
	rows := s.historyRows(jobs)
	if len(rows) != 2 || rows[0].TaskID != "T-0001" {
		t.Fatalf("wrong waiting filter %v", rows)
	}
	s.created = true
	rows = s.historyRows(jobs)
	if len(rows) != 2 || rows[0].TaskID != "T-0002" || jobs[0].TaskID != "T-0001" {
		t.Fatal("wrong sort or mutated shared state")
	}
	s.query = "test"
	if got := s.historyRows(jobs); len(got) != 1 || got[0].TaskID != "T-0001" {
		t.Fatal("filter and search should compose")
	}
}

func TestTeamIntegrationInheritAndOverride(t *testing.T) {
	for _, page := range []string{"slack", "discord"} {
		t.Run(page, func(t *testing.T) {
			s := Console{location: location{page: page}}
			s.data.Options = &domain.Options{}
			w := windowtest.New(t, window.Options{Width: 390, Height: 844, Content: el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
				return el.Div().WFull().HFull().Child(s.Render(cx, 10))
			}))})
			w.Click("执行工具")
			w.Click("首选 Grok Build")
			w.Click("备用 DSH")
			if s.form.request.Action != page+".cli" || s.form.request.Value != "grok,dsh" {
				t.Fatalf("unexpected selection: %+v", s.form.request)
			}
			w.Click("跟随负责人")
			if s.form.request.Value != "" {
				t.Fatal("did not clear override")
			}
		})
	}
}

func TestTeamPersonalAgentSelection(t *testing.T) {
	for _, width := range []int{360, 820, 1140} {
		s := Console{location: location{page: "members"}}
		s.data.Options = &domain.Options{
			Assistant: []string{"agy", "claude"},
			Agents:    []domain.AgentOptions{{ID: "lead", CLIs: []string{"dsh"}}},
		}
		w := windowtest.New(t, window.Options{Width: width, Height: 740, Content: el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
			return el.Div().WFull().HFull().Child(s.Render(cx, 12))
		}))})
		w.Click("选择 Agent")
		for _, id := range domain.ToolIDs() {
			w.Want("首选 " + toolName(id))
			w.Want("备用 " + toolName(id))
		}
		w.Click("首选 AGY")
		w.Click("备用 Pi")
		if q := s.form.request; q.Action != "personal.clis" || q.Previous != "auto" || q.Value != "agy,pi" || q.ID != "" {
			t.Fatalf("wrong assistant request %+v", q)
		}
		w.Click("自动选择 · 优先 AGY")
		if s.form.request.Value != "" {
			t.Fatal("could not restore automatic selection")
		}
		w.Click("返回")
		w.Click("执行工具")
		w.Click("跟随个人助手")
		if q := s.form.request; q.Action != "agent.clis" || q.Previous != "dsh" || q.Value != "" || q.ID != "lead" {
			t.Fatalf("wrong member reset %+v", q)
		}
	}
}
