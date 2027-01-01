// Package teamtest provides a loopback hub for client tests without Bun or a model.
package teamtest

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/openmodu/onecatch/internal/service/teamengine"
	"github.com/openmodu/onecatch/pkg/localfile"
)

type Message struct {
	Text, Channel string
	Reply         string `json:"reply_to"`
	Thread        bool
}

func Start(t *testing.T, root string) <-chan Message {
	t.Helper()
	messages := make(chan Message, 10)
	var mu sync.Mutex
	limit := 2
	level, order, every := "onboarding", []string{"claude"}, "weekly MON 09:30"
	enabled, judge := false, false
	var personal []string
	var feed []teamengine.Event
	token := strings.Repeat("test", 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", 401)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		write := func(v any) {
			if err := json.NewEncoder(w).Encode(v); err != nil {
				t.Error(err)
			}
		}
		switch r.URL.Path {
		case "/api/settings":
			if r.Method == "PUT" {
				var patch struct {
					Host struct {
						Limit *int `json:"max_parallel"`
					}
					Autonomy struct{ Level string }
					CLIs     struct {
						Agents   map[string][]string
						Personal []string
					}
					Routines map[string]struct {
						Enabled *bool
						Every   string
					}
					Judge struct{ Enabled *bool }
				}
				if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
					t.Error(err)
				}
				if patch.Host.Limit != nil {
					limit = *patch.Host.Limit
				}
				if patch.Autonomy.Level != "" {
					level = patch.Autonomy.Level
				}
				if patch.Judge.Enabled != nil {
					judge = *patch.Judge.Enabled
				}
				if patch.CLIs.Personal != nil {
					personal = patch.CLIs.Personal
				}
				if clis, ok := patch.CLIs.Agents["lead"]; ok {
					order = clis
				}
				if v, ok := patch.Routines["focus-check"]; ok {
					if v.Enabled != nil {
						enabled = *v.Enabled
					}
					if v.Every != "" {
						every = v.Every
					}
				}
			}
			assistant := personal
			if len(assistant) == 0 {
				assistant = []string{"agy", "claude"}
			}
			member := order
			if len(member) == 0 {
				member = assistant
			}
			write(map[string]any{"current": map[string]any{"judge": map[string]bool{"enabled": judge}}, "effective": map[string]any{
				"personal": personal, "assistant": assistant, "autonomy": level, "max_parallel": limit,
				"agents":   []any{map[string]any{"id": "lead", "title": "Lead", "clis": member, "followsPersonal": len(order) == 0}},
				"routines": []any{map[string]any{"name": "focus-check", "enabled": enabled, "every": every, "agent": "lead"}},
			}})
		case "/api/status":
			write(map[string]any{"hosts": []any{map[string]any{"host": "test", "clis": []string{"codex"}}}})
		case "/api/tasks":
			write(map[string]any{"tasks": []any{map[string]any{"id": "T-0001", "state": "active", "title": "Team", "agent": "lead"}}, "total": 1})
		case "/api/tasks/get":
			if r.URL.Query().Get("id") != "T-0001" {
				http.NotFound(w, r)
				return
			}
			write(map[string]any{"id": "T-0001", "state": "active", "title": "Team", "agent": "lead", "request": "当前执行", "events": feed})
		case "/api/channels":
			write(map[string]any{"channels": []any{map[string]any{"slug": "ci", "name": "CI"}}})
		case "/api/feed":
			write(map[string]any{"events": feed})
		case "/api/messages":
			var msg Message
			if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
				t.Error(err)
			}
			messages <- msg
			ev := teamengine.Event{ID: "owner-1", At: time.Now().UTC(), From: "owner", Kind: "owner", Ref: msg.Reply, Text: msg.Text, Channel: msg.Channel, Thread: msg.Thread}
			feed = append(feed, ev)
			write(ev)
		default:
			t.Errorf("unexpected hub request %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	c := teamengine.Connection{Port: server.Listener.Addr().(*net.TCPAddr).Port, Host: "test", Token: token}
	if err := localfile.WriteJSONAtomic(filepath.Join(teamengine.New(root).Home, "connection.json"), c); err != nil {
		t.Fatal(err)
	}
	return messages
}
