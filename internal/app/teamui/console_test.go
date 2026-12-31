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
