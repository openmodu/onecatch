package agentrun

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestDshWebApproval(t *testing.T) {
	for _, decision := range []string{"allow", "deny", "external", "stop"} {
		t.Run(decision, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			var replies atomic.Int32
			shown := make(chan struct{})
			mux := http.NewServeMux()
			mux.HandleFunc("/api/remote.mux", func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Cookie") != "dsh-auth-test=ok" || r.Header.Get("Origin") != "http://"+r.Host {
					t.Error("missing Web credentials")
				}
				upgrader := websocket.Upgrader{}
				c, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer c.Close()
				var open struct{ StreamID, Endpoint string }
				if c.ReadJSON(&open) != nil || open.StreamID == "" || open.Endpoint != "$events" {
					t.Error("missing stream subscription")
					return
				}
				send := func(value dshArgs) { c.WriteJSON(dshArgs{"type": "item", "streamId": open.StreamID, "value": value}) }
				send(dshArgs{"type": "ready", "clientId": "peer"})
				for _, entry := range [][3]string{{"foreign", "tool", "wrong-session"}, {"here", "previous", "wrong-turn"}, {"here", "tool", "ok"}} {
					send(dshArgs{"type": "waterfall", "event": "approval/request", "agentId": entry[0], "eventId": entry[2], "request": dshArgs{"toolName": "bash", "callId": entry[1], "reason": "requires access"}})
				}
				if decision == "external" {
					select {
					case <-shown:
						send(dshArgs{"type": "cancel", "eventId": "ok"})
					case <-ctx.Done():
						return
					}
				}
				c.ReadMessage()
			})
			mux.HandleFunc("/api/$events/result", func(w http.ResponseWriter, r *http.Request) {
				replies.Add(1)
				var frame struct {
					RPCID   string
					Payload struct {
						Args struct {
							ClientID, EventID string
							Outcome           struct{ Kind, Value string }
						}
					}
				}
				if json.NewDecoder(r.Body).Decode(&frame) != nil {
					t.Error("bad response")
					return
				}
				args := frame.Payload.Args
				want := map[string]string{"allow": "allowed-once", "deny": "rejected"}[decision]
				if args.ClientID != "peer" || args.EventID != "ok" || args.Outcome.Kind != "result" || args.Outcome.Value != want {
					t.Errorf("unexpected approval: %+v", args)
				}
				json.NewEncoder(w).Encode(dshArgs{"type": "server-response", "rpcId": frame.RPCID, "result": dshArgs{"ok": true}})
			})
			server := httptest.NewServer(mux)
			defer server.Close()
			web := dshWeb{Origin: server.URL, Cookie: "dsh-auth-test=ok"}
			raw, _ := json.Marshal(`{"command":"printf example","workdir":"/work"}`)
			turn := webTurn{owned: true, calls: map[string]webToolCall{"tool": {"bash", raw}}}
			req := Request{PermissionHandler: func(wait context.Context, p PermissionRequest) (PermissionDecision, error) {
				if p.ID != "dsh-web-ok" || !p.SuppressAlwaysAllow || p.Input["command"] != "printf example" {
					t.Fatalf("unsafe approval: %+v", p)
				}
				close(shown)
				if decision == "stop" {
					cancel()
				}
				if decision == "external" || decision == "stop" {
					<-wait.Done()
					return PermissionDecision{}, wait.Err()
				}
				return PermissionDecision{Behavior: decision}, nil
			}}
			var events []Event
			_, err := web.approve(ctx, "here", &turn, req, func(e Event) { events = append(events, e) })
			if (err != nil) != (decision == "stop") || len(events) != 2 || events[0].Kind != KindPermissionRequest || events[0].Text != "printf example" || events[1].Kind != KindPermissionResolved {
				t.Fatalf("events %+v err %v", events, err)
			}
			expected := int32(1)
			if decision == "stop" || decision == "external" {
				expected = 0
			}
			if replies.Load() != expected {
				t.Fatalf("sent %d responses", replies.Load())
			}
		})
	}
}
