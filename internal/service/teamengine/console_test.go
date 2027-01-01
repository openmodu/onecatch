package teamengine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func testConsole(t *testing.T, fn http.HandlerFunc) Connection {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer console-test" {
			t.Error("missing host authentication")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fn(w, r)
	}))
	t.Cleanup(server.Close)
	return Connection{Port: server.Listener.Addr().(*net.TCPAddr).Port, Token: "console-test"}
}

func TestHubLoopCommands(t *testing.T) {
	c := testConsole(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Args string }
		if r.Method != "POST" || r.URL.Path != "/api/loop" || json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("invalid loop request")
			w.WriteHeader(400)
			return
		}
		switch req.Args {
		case "start --max 2 goal --until verified", "pause T-A0001":
			fmt.Fprint(w, `{"id":"T-A0001","text":"saved"}`)
		case "resume T-A0001":
			fmt.Fprint(w, `{"error":true,"text":"already running"}`)
		default:
			t.Errorf("unexpected loop request %q", req.Args)
			w.WriteHeader(400)
		}
	})
	for _, r := range []domain.ConsoleRequest{{Op: "loop.start", Value: "--max 2 goal --until verified"}, {Op: "loop", Action: "pause", ID: "T-A0001"}} {
		if out, err := c.Console(t.Context(), r, false); err != nil || out.Message != "saved" {
			t.Fatalf("%+v: %+v %v", r, out, err)
		}
	}
	for _, r := range []domain.ConsoleRequest{{Op: "loop.start", Value: " "}, {Op: "loop", Action: "start", ID: "T-0001"}, {Op: "loop", Action: "stop", ID: "T-0001 extra"}, {Op: "loop", Action: "resume", ID: "T-A0001"}} {
		if _, err := c.Console(t.Context(), r, false); err == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
	if _, err := (Settings{}).patch(domain.ConsoleRequest{Op: "set", Action: "command", Value: "LOOP other"}, true); err == nil {
		t.Fatal("shadowed built-in command")
	}
}

func TestHubConsolePullActions(t *testing.T) {
	head := strings.Repeat("a", 40)
	item := fmt.Sprintf(`{"repo":"test/client","number":3,"title":"draft","baseRef":"main","headSha":%q,"allowedMethods":["squash"],"ledger":{"verdict":"changes_requested","headSha":"aabb","date":"2026-01-01","round":2,"taskId":"T-0003"},"ci":{"state":"failed","checks":[{"name":"test","status":"failed"}]}}`, head)
	const seen = "2026-01-01|aabb|2|T-0003"
	var written atomic.Int32
	c := testConsole(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/prs" && r.Method == http.MethodGet {
			fmt.Fprintf(w, `{"items":[%s]}`, item)
			return
		}
		var v map[string]any
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&v) != nil || v["repo"] != "test/client" || v["number"] != float64(3) {
			t.Errorf("invalid request %s %#v", r.URL.Path, v)
			w.WriteHeader(400)
			return
		}
		if r.URL.Path == "/api/prs/detail" {
			fmt.Fprintf(w, `{"ok":true,"item":%s}`, item)
			return
		}
		written.Add(1)
		if id, _ := v["opId"].(string); id == "" {
			t.Error("missing operation ID")
		}
		switch r.URL.Path {
		case "/api/prs/merge", "/api/prs/action":
			if v["headSha"] != head || v["baseRef"] != "main" || v["ledgerSeen"] != seen {
				t.Errorf("dropped reviewed state %#v", v)
			}
			if r.URL.Path == "/api/prs/merge" && v["method"] != "squash" || r.URL.Path == "/api/prs/action" && v["action"] != "fix_ci" {
				t.Errorf("incorrect action %#v", v)
			}
		case "/api/prs/override":
			if v["status"] != "changes_requested" || v["reason"] != "check CI" {
				t.Errorf("incorrect review %#v", v)
			}
		case "/api/prs/title":
			if v["title"] != "check CI" {
				t.Errorf("incorrect title %#v", v)
			}
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"ok":true,"message":"accepted"}`)
	})
	q := domain.ConsoleRequest{Op: "pr", ID: "test/client", Number: 3}
	detail, err := c.Console(t.Context(), q, false)
	if err != nil || detail.Pull == nil || len(detail.Pull.CI.Checks) != 1 || detail.Pull.Seen() != seen {
		t.Fatalf("missing detail %+v %v", detail, err)
	}
	q.Op, q.Action, q.Head, q.Base, q.Ledger = "pr.merge", "squash", head, "main", detail.Pull.Seen()
	for _, change := range []func(*domain.ConsoleRequest){
		func(v *domain.ConsoleRequest) { v.Head = strings.Repeat("b", 40) },
		func(v *domain.ConsoleRequest) { v.Base = "release" },
		func(v *domain.ConsoleRequest) { v.Ledger = "" },
		func(v *domain.ConsoleRequest) { v.Op = "pr.title"; v.Previous = "old"; v.Value = "new" },
	} {
		stale := q
		change(&stale)
		if _, err := c.Console(t.Context(), stale, false); !errors.Is(err, errChanged) {
			t.Errorf("should require refresh %v", err)
		}
	}
	for _, action := range []string{"rebase", "other"} {
		bad := q
		bad.Action = action
		if _, err := c.Console(t.Context(), bad, false); !errors.Is(err, errControl) {
			t.Errorf("unexpected method permitted %v", err)
		}
	}
	if written.Load() != 0 {
		t.Fatal("a stale or invalid request reached the hub")
	}
	for _, op := range [][2]string{{"pr.merge", "squash"}, {"pr.review", "changes_requested"}, {"pr.action", "fix_ci"}, {"pr.title", ""}} {
		req := q
		req.Op, req.Action, req.Value, req.Previous = op[0], op[1], "check CI", "draft"
		if reply, err := c.Console(t.Context(), req, false); err != nil || reply.Message != "accepted" {
			t.Fatalf("%s: %+v %v", req.Op, reply, err)
		}
	}
	if written.Load() != 4 {
		t.Fatalf("%d writes, want 4", written.Load())
	}
}

func TestHubConsolePairedSettingsOnlyExposeNamedFields(t *testing.T) {
	c := testConsole(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/settings":
			if r.Method != http.MethodGet {
				t.Error("unexpected change")
			}
			fmt.Fprint(w, `{"current":{"mcp_servers":[{"name":"local","type":"stdio","command":"hidden-program","env":{"PRIVATE":"private-value"}}],"server":{"token":"hidden-token"}},"effective":{"mcp":[{"definition":"hidden-definition"}]}}`)
		case "/api/status":
			fmt.Fprint(w, `{}`)
		default:
			t.Errorf("unexpected endpoint %q", r.URL.Path)
		}
	})
	ctx := t.Context()
	for _, local := range []bool{false, true} {
		reply, err := c.Console(ctx, domain.ConsoleRequest{Op: "settings"}, local)
		if err != nil || reply.Options == nil || len(reply.Options.MCP) != 1 || reply.Options.MCP[0].Name != "local" {
			t.Fatalf("MCP %v", err)
		}
		raw, _ := json.Marshal(reply)
		if strings.Contains(string(raw), "hidden-token") || strings.Contains(string(raw), "hidden-definition") || strings.Contains(string(raw), "private-value") != local || strings.Contains(string(raw), "hidden-program") != local {
			t.Fatalf("wrong host boundary for local=%v", local)
		}
	}
	for _, action := range []string{"mcp.edit", "mcp.remove", "secrets"} {
		if _, err := c.Console(ctx, domain.ConsoleRequest{Op: "set", Action: action, ID: "local"}, false); !errors.Is(err, errControl) {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestHubTaskThreadKeepsMediaAndDeduplicatesRun(t *testing.T) {
	c := testConsole(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/api/tasks/get?id=T-0002" {
			t.Errorf("unexpected path %s", r.URL)
		}
		fmt.Fprint(w, `{"id":"T-0002","title":"build","state":"done","attempt":"3","request":"check\n\nAttached images from the owner (absolute paths on the host):\n- /private/home/media/a.mp4\n","events":[{"kind":"result","text":"done","attachments":["/media/b.png","/media/b.png","/media/../test"]}],"runs":[{"summary":"done"}]}`)
	})
	session, records, err := c.Task(context.Background(), "T-0002")
	if err != nil || session.Goal != "check" || session.Attempt != 3 || len(records) != 2 || !records[0].Owner || records[1].Owner || strings.Join(records[0].Event.Attachments, ",") != "/media/a.mp4" || strings.Join(records[1].Event.Attachments, ",") != "/media/b.png" {
		t.Fatalf("session %+v records %+v err %v", session, records, err)
	}
}

func TestHubChannelDigest(t *testing.T) {
	c := testConsole(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/channels/feed" || r.URL.Query().Get("slug") != "build&docs" || len(r.URL.Query()) != 1 {
			t.Errorf("wrong channel %s", r.URL)
		}
		fmt.Fprint(w, `{"events":[{"id":"1","kind":"result","from":"dev","ref":"T-0001","text":"older"},{"id":"2","kind":"owner","channel":"build&docs","text":"newer"},{"id":"3","thread":true},{"id":"4","channel":"other"}]}`)
	})
	out, err := c.Console(t.Context(), domain.ConsoleRequest{Op: "channel.feed", ID: "build&docs"}, false)
	if err != nil || len(out.Feed) != 2 || out.Feed[0].TaskID != "T-0001" || out.Feed[1].Text != "newer" {
		t.Fatalf("%+v %v", out.Feed, err)
	}
}

func TestTeamToolSettings(t *testing.T) {
	var cfg Settings
	cfg.Effective.Agents = []domain.AgentOptions{{ID: "lead", CLIs: []string{"codex", "claude"}}}
	for _, action := range []string{"personal.clis", "agent.clis", "slack.cli", "discord.cli"} {
		q := domain.ConsoleRequest{Op: "set", Action: action, ID: "lead"}
		for _, v := range []string{"dsh", "dsh,pi", "agy,modu", "trae,grok", "codex,claude", "claude,codex", ""} {
			q.Value = v
			_, err := cfg.patch(q, false)
			if err != nil {
				t.Errorf("%s %q: %v", action, v, err)
			}
		}
		for _, v := range []string{"dsh,dsh", "pi,", "dsh,pi,trae", "unknown", "/tmp/dsh", "pi -p", "modu_code", "traecli"} {
			q.Value = v
			if _, err := cfg.patch(q, false); !errors.Is(err, errControl) {
				t.Errorf("%s accepted %q", action, v)
			}
		}
	}
	q := domain.ConsoleRequest{Op: "set", Action: "agent.clis", ID: "lead", Previous: "codex", Value: "dsh,pi"}
	if _, err := cfg.patch(q, false); !errors.Is(err, errChanged) {
		t.Fatal("did not detect changed backup", err)
	}
	if _, err := (Connection{}).Console(t.Context(), domain.ConsoleRequest{Op: "fleet.auth", Action: "claude", ID: "host", Value: "auto"}, true); !errors.Is(err, errControl) {
		t.Fatal("unexpected account controls", err)
	}
}
