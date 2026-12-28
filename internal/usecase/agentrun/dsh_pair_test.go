package agentrun

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDshWebPairing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	}
	var cancelled atomic.Bool
	var denied atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/permissionPresets/catalog" {
			var frame struct{ RPCID string }
			if r.Header.Get("Cookie") != "dsh-remote-test=authorized" || json.NewDecoder(r.Body).Decode(&frame) != nil {
				w.WriteHeader(401)
				return
			}
			json.NewEncoder(w).Encode(dshArgs{"rpcId": frame.RPCID, "type": "server-response", "result": dshArgs{"ok": true, "value": dshArgs{"options": []dshArgs{{"value": "read-only"}}}}})
			return
		}
		var req struct{ ID, Secret string }
		if r.Method != "POST" || r.Header.Get("Origin") != "http://"+r.Host || json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Secret) != 43 || req.ID == "" {
			t.Error("invalid pairing request")
			w.WriteHeader(400)
			return
		}
		switch r.URL.Path {
		case "/pairing/request":
			json.NewEncoder(w).Encode(dshArgs{"id": req.ID, "secret": req.Secret, "authority": "http://" + r.Host, "code": "ABC23456", "expiresInMs": 30000, "pollIntervalMs": 250})
		case "/pairing/status":
			if denied.Load() {
				json.NewEncoder(w).Encode(dshArgs{"status": "denied"})
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "dsh-remote-test", Value: "authorized"})
			json.NewEncoder(w).Encode(dshArgs{"status": "completed"})
		case "/pairing/cancel":
			cancelled.Store(true)
			json.NewEncoder(w).Encode(dshArgs{"status": "cancelled"})
		default:
			t.Error("unexpected endpoint")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	ctx := t.Context()
	if status, err := DshWebStatus(ctx); err != nil || !strings.Contains(status, "未授权") {
		t.Fatal(status, err)
	}
	pending, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := PairDshWeb(pending, server.URL, func(string) { cancel() }); err == nil || !cancelled.Load() {
		t.Fatal("missing cancellation")
	}
	denied.Store(true)
	if err := PairDshWeb(ctx, server.URL, func(string) {}); err == nil {
		t.Fatal("accepted rejected pairing")
	}
	if _, err := os.Stat(dshWebFile(home)); !os.IsNotExist(err) {
		t.Fatal("stored unapproved credential")
	}
	denied.Store(false)
	var code string
	if err := PairDshWeb(ctx, server.URL, func(s string) { code = s }); err != nil || code != "ABC2 3456" {
		t.Fatal(code, err)
	}
	if status, err := DshWebStatus(ctx); err != nil || !strings.Contains(status, server.URL) {
		t.Fatal(status, err)
	}
	server.Close()
	if status, err := DshWebStatus(ctx); err != nil || !strings.Contains(status, "离线") {
		t.Fatal(status, err)
	}
}

func TestDshProbeRetriesOnlyOnceOnEOF(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		panic(http.ErrAbortHandler)
	}))
	defer server.Close()
	web := dshWeb{Origin: server.URL}
	if err := web.probe(t.Context()); err == nil || calls.Load() != 2 {
		t.Fatalf("probe: err=%v, calls=%d", err, calls.Load())
	}
	if err := web.call(t.Context(), "session/start", nil, nil); err == nil || calls.Load() != 3 {
		t.Fatalf("mutation: err=%v, total calls=%d", err, calls.Load())
	}
}
