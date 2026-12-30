//go:build conformance

package desktop

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domainsettings "github.com/openmodu/onecatch/internal/domain/settings"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/worker"
)

// Start the installed CLI with an isolated home and a local model that never
// sends a response. A cancelled status alone cannot prove the CLI stopped.
func TestCodexTeamCancelConformance(t *testing.T) {
	binary, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("Codex CLI is not installed")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	started, stopped := make(chan struct{}, 1), make(chan struct{}, 1)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/responses") {
			http.NotFound(w, r)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
			select {
			case stopped <- struct{}{}:
			default:
			}
		case <-ctx.Done():
		}
	}))
	defer model.Close()
	defer cancel()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", home)
	config := fmt.Sprintf(`model = "seam-mock"
model_provider = "seam"
[model_providers.seam]
name = "seam"
base_url = %q
wire_api = "responses"
requires_openai_auth = false
supports_websockets = false
`, model.URL+"/v1")
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	a, _ := newStorageTestApp(t)
	if err := a.InitializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	a.runtimes.ApplySettings(map[string]domainsettings.RuntimeSettings{"codex": {Binary: binary, EnvironmentAllowlist: []string{"CODEX_HOME"}}}, 2)
	w, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	j, err := a.CreateTeamGoal(ctx, domain.Job{Title: "Cancel test", Prompt: "Reply OK.", WorkspaceID: w.ID, WorkflowID: "single_agent", Harness: "codex", Sandbox: "read-only"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.team.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	state, err := a.TeamSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := state.Jobs[0].TaskID
	select {
	case <-started:
	case <-ctx.Done():
		s, _ := a.teamQueue.Read(id)
		t.Fatalf("no local model call, status %s: %s", s.Status, s.Summary)
	}
	s := waitTeamSession(t, a, id, "running")
	host := worker.NewServer("desktop", "Desktop", "test", nil, a.runtimes, 1)
	host.SetSharedTeam(&hostedTeam{app: a})
	ts := httptest.NewServer(host.Handler())
	defer ts.Close()
	cfg := worker.Config{ID: "desktop", BaseURL: ts.URL, Token: "test", Enabled: true}
	if err := worker.NewClient().SubmitTeamJobAction(ctx, cfg, j.ID, worker.TeamJobActionInput{Action: "cancel", TaskID: id, Attempt: &s.Attempt}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(6 * time.Second):
		t.Fatal("Codex kept the model request open")
	}
	done := waitTeamSession(t, a, id, "cancelled")
	if done.AgentSession == "" || done.AgentSession != s.AgentSession {
		t.Fatal("native thread lost")
	}
}
