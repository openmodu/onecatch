package agentrun

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDshWebLoginAndRouting(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fallback fixture")
	}
	home, workspace := t.TempDir(), t.TempDir()
	ws, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	var prompts atomic.Int32
	var requestID string
	var reject atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/remote.mux" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Path == "/" {
			if r.URL.Query().Get("token") != "launch-secret" {
				t.Error("missing token")
			}
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: "test-cookie", Path: "/"})
			w.WriteHeader(http.StatusSeeOther)
			return
		}
		if reject.Load() || r.Header.Get("Cookie") != "dsh-auth-test=test-cookie" {
			w.WriteHeader(401)
			return
		}
		var frame struct {
			Type, RPCID, Method string
			Payload             struct {
				Args struct {
					Request struct {
						SessionID, WorkspaceID, Path, RequestID, Preset string
						Content                                         []struct{ Text, Type, MediaType, Data string }
						Attachment                                      struct{ ID string }
					}
				}
			}
		}
		if json.NewDecoder(r.Body).Decode(&frame) != nil || frame.Type != "client-request" || r.URL.Path != "/api/"+frame.Method {
			t.Error("bad envelope")
			w.WriteHeader(400)
			return
		}
		in := frame.Payload.Args.Request
		if strings.HasPrefix(frame.Method, "session/") && frame.Method != "session/create" && frame.Method != "session/events" && in.SessionID != "same" {
			t.Errorf("changed session on %s", frame.Method)
		}
		var value any
		switch frame.Method {
		case "permissionPresets/catalog":
			value = dshArgs{"options": []dshArgs{{"value": "read-only"}}}
		case "workspace/create":
			if in.Path != ws {
				t.Errorf("cwd %s", in.Path)
			}
			value = dshArgs{"workspace": dshArgs{"workspaceId": "project", "path": ws}}
		case "session/create":
			if in.WorkspaceID != "project" {
				t.Error("missing project")
			}
			value = dshArgs{"sessionId": "same"}
		case "session/state":
			value = dshArgs{"active": true, "cursor": 10}
		case "session/projections":
			value = dshArgs{"values": dshArgs{"workingDirectory": ws, "permissions": dshArgs{"currentValue": "workspace-write"}}}
		case "permissionPresets/set":
			if in.Preset != "read-only" {
				t.Error("wrong permission")
			}
			value = dshArgs{"currentValue": in.Preset}
		case "session/attachment":
			if in.Attachment.ID != "picture" {
				t.Error("wrong attachment reference")
			}
			value = dshArgs{"data": testAgentPNG}
		case "session/prompt":
			if in.RequestID == "" || len(in.Content) != 2 || in.Content[0].Text != "only this turn" || in.Content[1].Type != "image" || in.Content[1].MediaType != "image/png" || in.Content[1].Data != testAgentPNG {
				t.Error("bad prompt")
			}
			if prompts.Add(1) > 1 {
				w.WriteHeader(503)
				return
			}
			requestID = in.RequestID
			value = dshArgs{"accepted": true}
		case "session/wait":
			value = dshArgs{"reason": "idle", "state": dshArgs{"cursor": 14}}
		case "session/events":
			var events any
			if err := json.Unmarshal([]byte(`{"records":[
    {"event":{"seq":11,"type":"assistant/message","data":{"message":{"content":[{"type":"text","text":"foreign"}]}}}},
    {"event":{"seq":12,"type":"user/message","data":{"source":{"rpcId":"`+requestID+`"}}}},
    {"event":{"seq":13,"type":"assistant/message","data":{"message":{"content":[{"type":"text","text":"OK"},{"type":"image","attachment":{"id":"picture"}}]},"usage":{"inputTokens":5,"cacheReadTokens":9,"outputTokens":1}}}},
    {"event":{"seq":14,"type":"turn/end","data":{"reason":{"kind":"completed"}}}}
   ]}`), &events); err != nil {
				t.Error(err)
			}
			value = events
		default:
			t.Errorf("unexpected %s", frame.Method)
		}
		json.NewEncoder(w).Encode(dshArgs{"rpcId": frame.RPCID, "type": "server-response", "result": dshArgs{"ok": true, "value": value}})
	}))
	defer server.Close()
	ctx := t.Context()
	if err := ConnectDshWeb(ctx, server.URL+"/?token=launch-secret"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(dshWebFile(home))
	if err != nil || strings.Contains(string(raw), "launch-secret") {
		t.Fatal("launch URL must not be persisted", err)
	}
	info, _ := os.Stat(dshWebFile(home))
	if info.Mode().Perm() != 0600 {
		t.Fatal("credential permissions")
	}
	stub := filepath.Join(home, "dsh")
	if err := os.WriteFile(stub, []byte(`#!/bin/sh
while IFS= read -r line; do
 echo "$line" >> "$HOME/acp"
 case "$line" in
 *'"method":"initialize"'*) echo '{"id":1,"result":{}}';;
 *'"method":"session/resume"'*) echo '{"id":2,"result":{}}';;
 *'"method":"session/prompt"'*) echo '{"id":3,"result":{"stopReason":"end_turn"}}';;
 *) exit 1;;
 esac
done
`), 0700); err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(Config{Binaries: map[string]string{"dsh": stub}})
	req := Request{Runtime: RuntimeDsh, Workspace: workspace, Environment: []string{"HOME=" + home}, Sandbox: SandboxReadOnly, Prompt: "only this turn", LocalImages: []string{testAgentImage(t)}}
	var text string
	var received bool
	result, err := engine.Run(ctx, req, func(e Event) {
		if e.Kind == KindMessage {
			if strings.HasPrefix(e.Text, "![") {
				received = true
			} else {
				text += e.Text
			}
		}
	})
	if err != nil || !result.Succeeded || result.SessionID != "same" || !received || text != "OK" || result.Usage.InputTokens != 14 {
		t.Fatalf("%+v %q %v", result, text, err)
	}
	req.ResumeSessionID = result.SessionID
	req.Workspace = t.TempDir()
	if _, err = engine.Run(ctx, req, nil); err == nil || prompts.Load() != 1 {
		t.Fatal("wrong workspace was accepted")
	}
	req.Workspace = workspace
	if _, err = engine.Run(ctx, req, nil); err == nil || prompts.Load() != 2 {
		t.Fatal("expected rejected prompt")
	}
	reject.Store(true)
	if _, err = engine.Run(ctx, req, nil); err == nil {
		t.Fatal("missing auth failure")
	}
	if _, err = os.Stat(filepath.Join(home, "acp")); !os.IsNotExist(err) {
		t.Fatal("unsafe ACP replay")
	}
	// Simulate Web taking the write handle after the initial offline probe.
	reject.Store(false)
	prompts.Store(0)
	busy := filepath.Join(home, "dsh-busy")
	if err := os.WriteFile(busy, []byte(`#!/bin/sh
while IFS= read -r line; do
 echo "$line" >> "$HOME/blocked"
 case "$line" in
 *'"method":"initialize"'*) echo '{"id":1,"result":{}}';;
 *'"method":"session/resume"'*) echo '{"id":2,"error":{"message":"session is already owned by an active write handle"}}';;
 *) exit 1;;
 esac
done
`), 0700); err != nil {
		t.Fatal(err)
	}
	result, err = NewDshRunner(busy).Run(ctx, req, nil)
	blocked, _ := os.ReadFile(filepath.Join(home, "blocked"))
	if err != nil || !result.Succeeded || result.SessionID != "same" || prompts.Load() != 1 || strings.Contains(string(blocked), "session/prompt") || strings.Contains(string(blocked), "session/new") {
		t.Fatalf("failed to hand off busy resume to Web: %v %v %s", result, err, blocked)
	}
	server.Close()
	result, err = engine.Run(ctx, req, nil)
	frames, _ := os.ReadFile(filepath.Join(home, "acp"))
	if err != nil || !result.Succeeded || result.SessionID != "same" || !strings.Contains(string(frames), `"sessionId":"same"`) || strings.Contains(string(frames), "session/new") {
		t.Fatalf("offline resume %v %v %s", result, err, frames)
	}
	if err = DisconnectDshWeb(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(dshWebFile(home)); !os.IsNotExist(err) {
		t.Fatal("disconnect retained credential")
	}
}

func TestDshWebRejectsRemoteOrMalformedLinks(t *testing.T) {
	for _, link := range []string{"https://example.org:3080/?token=secret", "http://127.0.0.1:3080@host:8080/?token=secret", "file:///tmp/x?token=secret", "http://127.0.0.1:3080/nope?token=secret", "http://127.0.0.1:3080/"} {
		if err := ConnectDshWeb(t.Context(), link); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("unsafe URL or error")
		}
	}
}
