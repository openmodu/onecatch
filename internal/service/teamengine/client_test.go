package teamengine

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/pkg/localfile"
)

func TestHubClientUsesLocalTokenAndPinsMerge(t *testing.T) {
	ctx := t.Context()
	secret := strings.Repeat("x", 32)
	expected := MergeRequest{Repo: "test/project", Number: 7, Head: strings.Repeat("a", 40), Method: "squash"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret || r.URL.Path != "/api/tasks" && r.URL.RawQuery != "" {
			t.Error("incorrect bearer transport")
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/prs/merge":
			var got MergeRequest
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil || got != expected || r.Method != "POST" {
				t.Errorf("wrong merge %+v %v", got, err)
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/messages":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["text"] != "query" || body["reply_to"] != "T-0001" || body["client_id"] == nil {
				t.Errorf("message %+v %v", body, err)
			}
			_, _ = w.Write([]byte(`{"id":"one"}`))
		case "/api/status":
			_, _ = w.Write([]byte(`{"decisions":[{"id":"D-0001","kind":"decision","held":true}]}`))
		case "/api/settings", "/api/tasks":
			_, _ = w.Write([]byte(`{}`))
		case "/api/channels":
			_, _ = w.Write([]byte(`{"channels":[{"slug":"mail","name":"mail","refs":["D-0001"]}]}`))
		case "/api/feed":
			_, _ = w.Write([]byte(`{"events":[{"id":"one","from":"lead","kind":"decision","ts":"2026-01-01T00:00:00Z","text":"choose","ref":"D-0001","options":["A","B"]}]}`))
		default:
			t.Errorf("unexpected call %s", r.URL.Path)
		}
	}))
	defer server.Close()
	c := Connection{Port: server.Listener.Addr().(*net.TCPAddr).Port, Host: "host", Token: secret}
	e := New(t.TempDir())
	if err := localfile.WriteJSONAtomic(e.config(), c); err != nil {
		t.Fatal(err)
	}
	var s domain.State
	if err := e.Project(ctx, &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Feed) != 1 || len(s.Channels) != 1 || s.Channels[0].Slug != "mail" || strings.Join(s.Feed[0].Channels, ",") != "mail" || s.Feed[0].Read || !strings.Contains(s.Feed[0].Text, "D-0001") {
		t.Fatalf("feed %+v", s.Feed)
	}
	if len(s.Decisions) != 1 || s.Decisions[0].ID != "hub-D-0001" || s.Feed[0].DecisionID != s.Decisions[0].ID || strings.Join(s.Decisions[0].Options, ",") != "A,B" {
		t.Fatalf("missing open card %+v", s.Decisions)
	}
	if data, _ := json.Marshal(s); strings.Contains(string(data), secret) {
		t.Fatal("token in snapshot")
	}
	if ev, err := c.Send(ctx, "query", "T-0001", "", nil); err != nil || ev.ID != "one" {
		t.Fatalf("send %+v %v", ev, err)
	}
	if _, err := c.Merge(ctx, MergeRequest{Repo: expected.Repo, Number: 7}); err == nil {
		t.Fatal("accepted unpinned merge")
	}
	if _, err := c.Merge(ctx, expected); err != nil {
		t.Fatal(err)
	}
}

func TestHubSetupDoesNotOverwriteExistingData(t *testing.T) {
	e := New(t.TempDir())
	if err := os.MkdirAll(filepath.Join(e.code(), "backend", "src"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.code(), "backend", "src", "cli.ts"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(e.data(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := e.Setup(context.Background(), "", 18787); err == nil {
		t.Fatal("unmanaged data was overwritten")
	}
}

func TestHubDecisionVisibilityAndChoices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/status" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"decisions":[{"id":"D-0001","kind":"decision","held":true},{"id":"D-0002","kind":"decision","held":false},{"id":"D-0003","kind":"menu","held":true},{"id":"P-0001","kind":"proposals"}]}`))
	}))
	defer server.Close()
	c := Connection{Port: server.Listener.Addr().(*net.TCPAddr).Port}
	events := []Event{
		{Ref: "D-0001", Kind: "decision"},
		{Ref: "D-0002", Kind: "decision"},
		{Ref: "D-0003", Kind: "menu", Options: []string{"1. check", "2 fix", "none"}},
		{Ref: "D-0004", Kind: "decision"},
		{Ref: "P-0001", Kind: "proposals"},
		{Ref: "P-0001", Kind: "notice", Withdrawn: "obsolete"},
		{Kind: "owner", Text: "D-0001 A"},
	}
	got, err := c.pendingCards(t.Context(), events)
	if err != nil || len(got) != 1 || strings.Join(cardChoices(got["D-0003"]), ",") != "1,2,none" {
		t.Fatalf("bad dashboard projection %+v %v", got, err)
	}
	if keys := cardChoices(Event{Kind: "decision", Options: []string{"A: 继续", "B：暂停", "B. 暂停", "忽略"}}); strings.Join(keys, ",") != "A,B" {
		t.Fatalf("wrong answer shortcuts %v", keys)
	}
}

func TestHubFeedSeparatesThreadsAndChannels(t *testing.T) {
	e := New(t.TempDir())
	s := domain.State{Engine: "hub"}
	events := []Event{
		{ID: "one", Kind: "notice", Text: "ready", Ref: "T-A0001", Brief: &domain.BriefTag{Agent: "lead", Tag: "flag"}},
		{ID: "two", Kind: "owner", Text: "only in ci", Channel: "ci", Ref: "T-A0001"},
		{ID: "three", Kind: "owner", Text: "only in thread", Thread: true, Ref: "T-A0001"},
	}
	e.projectFeed(&s, events, nil, map[string][]string{"T-A0001": {"build"}})
	if len(s.Feed) != 2 || len(s.MainFeed()) != 1 || s.MainFeed()[0].TaskID != "T-A0001" || s.MainFeed()[0].Brief.Agent != "lead" || strings.Join(s.Feed[1].Channels, ",") != "ci" {
		t.Fatalf("wrong visibility %+v", s.Feed)
	}
	for _, bad := range []string{"ts_old", "T-1", "T-../../etc", "T-0001?more", "T-AA0001"} {
		if domain.IsHubTask(bad) {
			t.Fatal(bad)
		}
	}
}
