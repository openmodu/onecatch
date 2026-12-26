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

// The server withholds the committed message until the first delta reaches the sink.
func TestDshWebLiveText(t *testing.T) {
	for _, disconnect := range []bool{false, true} {
		name := "complete"
		if disconnect {
			name = "disconnect"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			ws := t.TempDir()
			t.Setenv("HOME", t.TempDir())
			t.Setenv("DSH_HOME", t.TempDir())
			request := make(chan string, 1)
			first := make(chan struct{})
			var prompts atomic.Int32
			record := func(seq int, kind string, data dshArgs) dshArgs {
				return dshArgs{"type": "event", "event": dshArgs{"seq": seq, "type": kind, "data": data}}
			}
			message := record(13, "assistant/message", dshArgs{"message": dshArgs{"content": []dshArgs{{"type": "text", "text": "你好！"}}}})
			end := record(14, "turn/end", dshArgs{"reason": dshArgs{"kind": "completed"}})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/remote.mux" {
					upgrader := websocket.Upgrader{}
					c, err := upgrader.Upgrade(w, r, nil)
					if err != nil {
						t.Error(err)
						return
					}
					defer c.Close()
					var open struct {
						StreamID, Endpoint string
						Payload            struct {
							Args struct {
								Request struct {
									AssistantStream bool
									Address         struct{ SessionID string }
								}
							}
						}
					}
					if c.ReadJSON(&open) != nil || open.Endpoint != "session/follow" || !open.Payload.Args.Request.AssistantStream || open.Payload.Args.Request.Address.SessionID != "session" {
						t.Error("missing session subscription")
						return
					}
					send := func(value dshArgs) { c.WriteJSON(dshArgs{"type": "item", "streamId": open.StreamID, "value": value}) }
					send(dshArgs{"type": "snapshot", "cursor": 11})
					var id string
					select {
					case id = <-request:
					case <-ctx.Done():
						return
					}
					frame := func(kind string, index int, text string) {
						send(dshArgs{"type": "assistant-stream", "frame": dshArgs{"type": kind, "attemptId": "attempt", "index": index, "chunk": dshArgs{"type": "text-delta", "text": text}}})
					}
					frame("start", 0, "")
					frame("chunk", 0, "foreign")
					send(record(12, "user/message", dshArgs{"source": dshArgs{"rpcId": id}}))
					frame("start", 0, "")
					frame("chunk", 0, "你")
					select {
					case <-first:
					case <-ctx.Done():
						return
					}
					if disconnect {
						return
					}
					frame("chunk", 0, "duplicate")
					frame("chunk", 1, "好")
					send(message)
					send(end)
					return
				}
				var rpc struct {
					RPCID, Method string
					Payload       struct {
						Args struct {
							Request struct {
								RequestID string
								AfterSeq  int
							}
						}
					}
				}
				if json.NewDecoder(r.Body).Decode(&rpc) != nil {
					t.Error("bad request")
					return
				}
				var value any
				switch rpc.Method {
				case "session/state":
					value = dshArgs{"active": true, "cursor": 10}
				case "session/projections":
					value = dshArgs{"values": dshArgs{"workingDirectory": ws, "permissions": dshArgs{"currentValue": "workspace-write"}}}
				case "session/prompt":
					prompts.Add(1)
					request <- rpc.Payload.Args.Request.RequestID
					value = dshArgs{"accepted": true}
				case "session/wait":
					if !disconnect || rpc.Payload.Args.Request.AfterSeq != 12 {
						t.Error("wrong durable cursor")
					}
					value = dshArgs{"reason": "idle", "state": dshArgs{"cursor": 14}}
				case "session/events":
					value = dshArgs{"records": []dshArgs{message, end}}
				default:
					t.Errorf("unexpected %s", rpc.Method)
					w.WriteHeader(400)
					return
				}
				json.NewEncoder(w).Encode(dshArgs{"type": "server-response", "rpcId": rpc.RPCID, "result": dshArgs{"ok": true, "value": value}})
			}))
			defer server.Close()
			web := dshWeb{Origin: server.URL, Cookie: "dsh-auth-test=ok"}
			var stream, deltas string
			var ends int
			result, err := web.run(ctx, Request{Workspace: ws, ResumeSessionID: "session", Prompt: "hello"}, func(e Event) {
				if e.Kind != KindMessage {
					return
				}
				if stream == "" {
					stream = e.StreamID
				}
				if stream == "" || e.StreamID != stream {
					t.Error("split stream")
				}
				switch e.Phase {
				case StreamDelta:
					if deltas == "" {
						close(first)
					}
					deltas += e.Text
				case StreamEnd:
					ends++
					if e.Text != "你好！" {
						t.Error("missing final correction")
					}
				default:
					t.Error("duplicate message")
				}
			})
			want := "你好"
			if disconnect {
				want = "你"
			}
			if err != nil || !result.Succeeded || result.FinalMessage != "你好！" || deltas != want || ends != 1 || prompts.Load() != 1 {
				t.Fatalf("result=%+v err=%v deltas=%q ends=%d prompts=%d", result, err, deltas, ends, prompts.Load())
			}
		})
	}
}
