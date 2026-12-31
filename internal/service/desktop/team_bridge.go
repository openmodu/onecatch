package desktop

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/openmodu/onecatch/internal/repo/workspacelock"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"github.com/openmodu/onecatch/pkg/localfile"
)

type teamBridge struct {
	Port  int
	Token string
}

type teamSandboxRequest struct {
	ID, JobID, Sandbox string
}

type teamCancelRequest struct {
	ID      string
	Attempt int
}

func (a *Service) ServeTeamReplies(ctx context.Context) (func(), error) {
	release, err := workspacelock.New(filepath.Join(a.DataRoot(), "locks")).Acquire(ctx, "team-daemon", a.DataRoot(), "team-daemon")
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		release()
		return nil, err
	}
	bridge := teamBridge{ln.Addr().(*net.TCPAddr).Port, rand.Text()}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+bridge.Token)) != 1 {
			http.Error(w, "unauthorized", 403)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/live-permissions" {
			items, err := a.listLocalTeamLivePermissions(r.Context())
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(items)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", 405)
			return
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
		var err error
		switch r.URL.Path {
		case "/health":
			w.WriteHeader(http.StatusOK)
			return
		case "/sandbox":
			var in teamSandboxRequest
			if err = dec.Decode(&in); err == nil {
				err = a.setLocalTeamSandbox(r.Context(), in)
			}
		case "/cancel":
			var in teamCancelRequest
			if err = dec.Decode(&in); err == nil {
				// The caller holds the scheduler lock. Only signal the local
				// queue, never re-enter the scheduler or forward again.
				err = a.teamQueue.Cancel(r.Context(), in.ID, in.Attempt)
			}
		case "/permission":
			var in PermissionDecisionInput
			if err = dec.Decode(&in); err == nil {
				err = a.runtimes.ResolvePermission(in.RunID, in.RequestID, in.Decision)
			}
		case "/input":
			var in UserInputResponseInput
			if err = dec.Decode(&in); err == nil {
				err = a.runtimes.ResolveUserInput(in.RunID, in.RequestID, agentrun.UserInputResponse{Answers: in.Answers, Cancelled: in.Cancelled})
			}
		default:
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), 409)
		}
	})
	path := filepath.Join(a.DataRoot(), "team-daemon.json")
	if err = localfile.WriteJSONAtomic(path, bridge); err != nil {
		ln.Close()
		release()
		return nil, err
	}
	server := &http.Server{Handler: handler, ReadTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second}
	go server.Serve(ln)
	return func() { server.Close(); os.Remove(path); release() }, nil
}
func (a *Service) forwardTeamReply(path string, input any, original error) error {
	var b teamBridge
	if err := localfile.ReadJSON(filepath.Join(a.DataRoot(), "team-daemon.json"), &b); err != nil {
		return original
	}
	data, err := json.Marshal(input)
	if err != nil {
		return err
	}
	req, err := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/%s", b.Port, path), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+b.Token)
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return errors.New(string(msg))
	}
	return nil
}

func (a *Service) teamDaemonLive() bool {
	return a.forwardTeamReply("health", nil, errors.New("no daemon")) == nil
}

func (a *Service) fetchDaemonTeamLivePermissions(ctx context.Context) ([]TeamLivePermission, error) {
	var b teamBridge
	if err := localfile.ReadJSON(filepath.Join(a.DataRoot(), "team-daemon.json"), &b); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/live-permissions", b.Port), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+b.Token)
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("daemon live permissions status %d", resp.StatusCode)
	}
	var items []TeamLivePermission
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&items); err != nil {
		return nil, err
	}
	return items, nil
}
