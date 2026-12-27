package desktop

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamrun"
)

// Explicit opt-in only: uses locally authenticated harnesses and consumes real
// model turns. OneCatch metadata and the project live in temporary directories.
func TestLiveTeamHarnesses(t *testing.T) {
	selected := os.Getenv("ONECATCH_LIVE_TEAM")
	if selected == "" {
		t.Skip("set ONECATCH_LIVE_TEAM=codex,agy,dsh for live execution")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	a, _ := newStorageTestApp(t)
	if err := a.InitializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	cfg, err := a.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	agents := strings.Split(selected, ",")
	for _, name := range agents {
		if name != "codex" && name != "agy" && name != "dsh" {
			t.Fatal("unsupported harness", name)
		}
		r := cfg.Runtimes[name]
		r.Enabled = true
		cfg.Runtimes[name] = r
	}
	if _, err = a.UpdateRuntimeSettings(ctx, cfg.Runtimes, cfg.Revision); err != nil {
		t.Fatal(err)
	}
	if err = a.ConfigureTeam(ctx, "onboarding", len(agents)); err != nil {
		t.Fatal(err)
	}
	w, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir(), Name: "Team isolation smoke", DefaultSandbox: "workspace-write"})
	if err != nil {
		t.Fatal(err)
	}
	type probe struct {
		name, marker, session string
		done                  bool
	}
	jobs := map[string]*probe{}
	for _, name := range agents {
		mode := "read-only"
		if name == "agy" {
			mode = "workspace-write"
		}
		marker := rand.Text()[:10]
		j, err := a.CreateTeamGoal(ctx, team.Job{Title: "Isolated dialogue " + name, Prompt: "这是会话隔离测试。不要调用工具、读写文件、委派或提问。记住本轮标记 " + marker + " 。只返回 JSON，verdict 为 pass，summary 精确等于该标记。", WorkspaceID: w.ID, WorkflowID: "team_lead", Harness: name, Sandbox: mode})
		if err != nil {
			t.Fatal(err)
		}
		jobs[j.ID] = &probe{name: name, marker: marker}
	}
	start := time.Now()
	left := len(jobs)
	for left > 0 {
		if ctx.Err() != nil {
			for _, p := range jobs {
				if !p.done {
					t.Errorf("%s timed out", p.name)
				}
			}
			break
		}
		if err = a.tickTeam(ctx); err != nil {
			t.Fatal(err)
		}
		state, err := a.TeamSnapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, job := range state.Jobs {
			p := jobs[job.ID]
			if p == nil || p.done {
				continue
			}
			if job.Status == "attention" || job.Status == "input" || job.Status == "failed" || job.Status == "paused" {
				t.Errorf("%s %s after %s: %.350s %.350s", p.name, job.Status, time.Since(start).Round(time.Second), job.Error, job.Summary)
				p.done = true
				left--
				continue
			}
			if job.Status != "completed" {
				continue
			}
			s, events, _, err := a.TeamSession(job.TaskID, 0)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s turn=%d elapsed=%s session=%s agent_session=%t events=%d marker_match=%t", p.name, s.Attempt, time.Since(start).Round(time.Second), s.ID, s.AgentSession != "", len(events), s.Summary == p.marker)
			if !teamrun.IsSession(s.ID) || job.RunID != s.ID || s.Harness != p.name || s.AgentSession == "" || s.Summary != p.marker || len(events) < 2*s.Attempt {
				t.Errorf("%s invalid delivery: summary=%.110s", p.name, s.Summary)
				p.done = true
				left--
				continue
			}
			if p.session == "" {
				p.session = s.AgentSession
				if err = a.SubmitTeamMessage(ctx, s.ID, "不要使用工具或访问文件。只返回 JSON，verdict 为 pass，summary 为上轮我让你记住的标记紧接 -OK，无其他字符。"); err != nil {
					t.Fatal(err)
				}
				p.marker += "-OK"
			} else {
				if s.Attempt != 2 || s.AgentSession != p.session {
					t.Errorf("%s continuation changed session", p.name)
				}
				p.done = true
				left--
			}
		}
		if left > 0 {
			time.Sleep(time.Second)
		}
	}
	tasks, err := a.store.Repos.Tasks.ListTasks(context.Background(), w.ID)
	if err != nil || len(tasks) > 0 {
		t.Fatalf("workbench tasks=%d err=%v", len(tasks), err)
	}
	defs, err := a.store.Repos.Workflows.ListDefinitions(context.Background())
	if err != nil || len(defs) > 0 {
		t.Fatalf("workbench definitions=%d err=%v", len(defs), err)
	}
	queue, err := a.QueueSnapshot(context.Background(), w.ID)
	if err != nil || len(queue) > 0 {
		t.Fatalf("workbench queue=%d err=%v", len(queue), err)
	}
	t.Log("workbench tasks=0 definitions=0 queued=0")
}
