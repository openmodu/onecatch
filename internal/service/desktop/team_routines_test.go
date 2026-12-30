package desktop

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/nooproutines"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestNoopRoutineQueue(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("requires Bun")
	}
	t.Setenv("HOME", t.TempDir())
	a := newTeamTestApp(t)
	ctx := context.Background()
	if _, err := a.TeamRoutines(ctx); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.routines.Data(), "config.toml"), []byte(`
[[routine]]
name="inspect"
agent="reporter"
every="15m"
prompt="check"
readonly=true
[[routine]]
name="edit"
agent="architect"
every="1h"
prompt="update"
[[routine]]
name="security-check"
every="1h"
enabled=false
[[routine]]
name="usage-report"
every="1h"
enabled=false
`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.generateRoutines(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.tickTeam(ctx); err != nil {
		t.Fatal(err)
	}
	s, err := a.TeamSnapshot(ctx)
	if err != nil || len(s.Jobs) != 2 {
		t.Fatalf("jobs: %+v %v", s.Jobs, err)
	}
	for _, j := range s.Jobs {
		switch j.Source {
		case "routine:inspect":
			if !teamrun.IsSession(j.TaskID) {
				t.Fatalf("not dispatched: %+v", j)
			}
			got := waitTeamSession(t, a, j.TaskID, "completed")
			if got.Path != a.routines.Data() || got.Sandbox != "read-only" {
				t.Fatal("wrong execution context")
			}
		case "routine:edit":
			if j.Status != "proposed" || j.TaskID != "" {
				t.Fatal("approval bypassed")
			}
		default:
			t.Fatal(j.Source)
		}
	}
	if err := a.tickTeam(ctx); err != nil {
		t.Fatal(err)
	}
	a.initTeam()
	if err := a.generateRoutines(ctx); err != nil {
		t.Fatal(err)
	}
	s, err = a.TeamSnapshot(ctx)
	if err != nil || len(s.Jobs) != 2 {
		t.Fatalf("duplicate jobs after restart: %v %v", s.Jobs, err)
	}
	if tasks, err := a.ListTasks(ctx, ""); err != nil || len(tasks) > 0 {
		t.Fatalf("workbench: %v %v", tasks, err)
	}
}

// Substitute only the model. Noop generates the original task and prompt,
// opens/closes the card and re-reads the TOML edited in the resumed turn.
type coachRunner struct{ seen chan agentrun.Request }

func (coachRunner) Runtime() agentrun.Runtime { return agentrun.RuntimeCodex }
func (coachRunner) Available() bool           { return true }
func (r coachRunner) Run(_ context.Context, req agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
	r.seen <- req
	msg := `{"status":"done","summary":"未添加"}`
	switch {
	case strings.Contains(req.Prompt, "Chosen option") && strings.Contains(req.Prompt, "> B: 添加报告"), strings.Contains(req.Prompt, "老板原始请求：添加报告"):
		f, err := os.OpenFile(filepath.Join(req.Workspace, "config.toml"), os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return agentrun.Result{}, err
		}
		_, err = f.WriteString(`
[[routine]]
name="owner-report"
agent="reporter"
cli="codex"
every="15m"
readonly=true
prompt="Prepare a short owner report."
`)
		if closeErr := f.Close(); err != nil || closeErr != nil {
			return agentrun.Result{}, errors.Join(err, closeErr)
		}
		msg = `{"status":"done","summary":"已添加报告"}`
	case req.ResumeSessionID == "":
		msg = "说明\n```json\n" + `{"status":"needs_decision","summary":"每 15 分钟汇总一次","question":"要添加报告吗？","options":["A: 暂不添加","B: 添加报告"],"recommendation":"B"}` + "\n```"
	}
	sink(agentrun.Event{Kind: agentrun.KindMessage, Text: msg})
	return agentrun.Result{Succeeded: true, FinalMessage: msg, SessionID: "coach-thread"}, nil
}

func TestNoopCoachCreation(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("requires Bun")
	}
	for _, answer := range []string{"A", "B", "chat"} {
		t.Run(answer, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			a, _ := newStorageTestApp(t)
			ctx := context.Background()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(a.InitializeSettings(ctx))
			runner := coachRunner{seen: make(chan agentrun.Request, 5)}
			a.runtimes.mu.Lock()
			a.runtimes.engine = agentrun.NewEngineWithRunners(runner)
			a.runtimes.mu.Unlock()
			rows, err := a.TeamRoutines(ctx)
			must(err)
			for _, row := range rows {
				off := false
				on := true
				if answer != "chat" && row.Name == "workflow-coach" {
					must(a.PatchTeamRoutine(ctx, row.Name, "", &on))
					must(a.PatchTeamRoutine(ctx, row.Name, "15m", nil))
				} else {
					must(a.PatchTeamRoutine(ctx, row.Name, "", &off))
				}
			}
			state := func() domain.State { t.Helper(); s, err := a.TeamSnapshot(ctx); must(err); return s }
			config := filepath.Join(a.routines.Data(), "config.toml")
			before, err := os.ReadFile(config)
			must(err)
			var id string
			if answer == "chat" {
				stub := &stubBrainRunner{plan: `{"actions":[{"type":"create_goal","workspaceId":"noop:team","title":"添加报告","prompt":"每15分钟汇总一次"}]}`}
				reply, err := a.teamChatWithRunner(ctx, domain.BrainRequest{Text: "添加报告", Sandbox: "workspace-write"}, stub)
				must(err)
				if len(reply.Actions) != 1 || !strings.Contains(stub.seen, "workflow-coach") {
					t.Fatalf("missing task or context %+v", reply)
				}
				for until := time.Now().Add(time.Second * 3); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
					if id = state().Jobs[0].TaskID; id != "" {
						break
					}
				}
			} else {
				must(a.generateRoutines(ctx))
				jobs := state().Jobs
				if len(jobs) != 1 || jobs[0].Status != "proposed" {
					t.Fatalf("missing proposal %+v", jobs)
				}
				must(a.TeamGoalAction(ctx, jobs[0].ID, "approve"))
				must(a.tickTeam(ctx))
				id = state().Jobs[0].TaskID
				waitTeamSession(t, a, id, "paused")
				must(a.tickTeam(ctx))
				d := state().Decisions
				if len(d) != 1 || len(d[0].Options) != 2 || d[0].Recommendation != "B" {
					t.Fatalf("missing decision %+v", d)
				}
				check, err := os.ReadFile(config)
				must(err)
				if string(check) != string(before) {
					t.Fatal("rule written before owner decision")
				}
				must(a.generateRoutines(ctx))
				a.initTeam()
				if answer == "A" {
					reply, err := a.teamChatWithRunner(ctx, domain.BrainRequest{Text: answer}, &stubBrainRunner{})
					must(err)
					if len(reply.Actions) != 1 {
						t.Fatalf("unresolved chat answer: %+v", reply)
					}
				} else {
					must(a.AnswerTeamDecision(ctx, d[0].ID, answer))
				}
				if err := a.AnswerTeamDecision(ctx, d[0].ID, answer); err == nil {
					t.Fatal("decision replayed")
				}
			}
			waitTeamSession(t, a, id, "completed")
			if len(runner.seen) == 0 {
				t.Fatal("no requests")
			}
			first := <-runner.seen
			wantDir, err := filepath.EvalSymlinks(a.routines.Data())
			must(err)
			if first.Workspace != wantDir {
				t.Fatalf("coach workspace = %q, want %q", first.Workspace, wantDir)
			}
			if !strings.Contains(first.Prompt, "needs_decision") {
				t.Fatal("coach prompt missing needs_decision")
			}
			if answer != "chat" {
				if len(runner.seen) == 0 {
					t.Fatal("missing second turn")
				}
				second := <-runner.seen
				if !strings.Contains(first.Prompt, "When the owner agrees") || second.ResumeSessionID != "coach-thread" || !strings.Contains(second.Prompt, "Chosen option") || !strings.Contains(second.Prompt, "> "+answer+":") {
					t.Fatal("missing coach or selected option")
				}
			}
			must(a.tickTeam(ctx))
			rows, err = a.TeamRoutines(ctx)
			must(err)
			if answer == "A" {
				after, err := os.ReadFile(config)
				must(err)
				if string(after) != string(before) || len(rows) != 10 {
					t.Fatal("declined proposal modified the configuration")
				}
				return
			}
			var found bool
			for _, r := range rows {
				if r.Name == "owner-report" && r.Enabled && r.Every == "15m" {
					found = true
				}
			}
			if !found {
				t.Fatal("missing rule")
			}
			must(a.generateRoutines(ctx))
			must(a.generateRoutines(ctx))
			jobs := state().Jobs
			if len(jobs) != 2 || jobs[0].Source != "routine:owner-report" || jobs[1].IntervalMinutes != 0 {
				t.Fatalf("unexpected run count %v", len(jobs))
			}
			if tasks, err := a.ListTasks(ctx, ""); err != nil || len(tasks) > 0 {
				t.Fatalf("workbench tasks %v %v", tasks, err)
			}
		})
	}
}

func TestProjectRoutineDispatch(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("requires Bun")
	}
	t.Setenv("HOME", t.TempDir())
	ctx := context.Background()
	a := newTeamTestApp(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(a.InitializeSettings(ctx))
	cfg, err := a.GetSettings(ctx)
	must(err)
	cfg.Execution.DefaultSandbox = "read-only"
	_, err = a.UpdateExecutionSettings(ctx, cfg.Execution, cfg.Revision)
	must(err)
	w, err := a.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	must(err)
	rows, err := a.TeamRoutines(ctx)
	must(err)
	off := false
	for _, r := range rows {
		must(a.PatchTeamRoutine(ctx, r.Name, "", &off))
	}
	if _, err := a.CreateTeamRoutine(ctx, nooproutines.CreateInput{Name: "missing", Prompt: "check", Every: "15m", WorkspaceID: "missing"}); err == nil {
		t.Fatal("unknown project accepted")
	}
	_, err = a.CreateTeamRoutine(ctx, nooproutines.CreateInput{Name: "check-project", Prompt: "check", Every: "15m", WorkspaceID: w.ID, Harness: "trae", Model: "old-model"})
	must(err)
	model := "model-probe"
	must(a.UpdateTeamRoutine(ctx, "check-project", nooproutines.RulePatch{Harness: "codex", Model: &model}))
	rows, err = a.TeamRoutines(ctx)
	must(err)
	found := false
	for _, r := range rows {
		if r.Name == "check-project" && r.WorkspaceID == w.ID && r.Harness == "codex" && r.Model == "model-probe" {
			found = true
		}
	}
	if !found {
		t.Fatal("project binding not persisted")
	}
	must(a.generateRoutines(ctx))
	st, err := a.TeamSnapshot(ctx)
	must(err)
	if len(st.Jobs) != 1 || st.Jobs[0].WorkspaceID != w.ID || st.Jobs[0].Status != "proposed" {
		t.Fatalf("%+v", st.Jobs)
	}
	must(a.TeamGoalAction(ctx, st.Jobs[0].ID, "approve"))
	must(a.tickTeam(ctx))
	st, err = a.TeamSnapshot(ctx)
	must(err)
	id := st.Jobs[0].TaskID
	session := waitTeamSession(t, a, id, "completed")
	if session.Path != w.Path || session.Sandbox != "read-only" || session.Model != "model-probe" || session.Harness != "codex" {
		t.Fatalf("wrong project or permission: %+v", session)
	}
	dir := filepath.Join(a.DataRoot(), "team", "projects", w.ID, "sessions")
	for _, ext := range []string{".json", ".jsonl"} {
		_, err := os.Stat(filepath.Join(dir, id+ext))
		must(err)
	}
	again := teamrun.New(ctx, a.DataRoot(), &verdictEngine{}, nil)
	defer again.Close()
	reopened, err := again.Read(id)
	must(err)
	records, _, err := again.Records(id, 0)
	must(err)
	if reopened.AgentSession != session.AgentSession || len(records) == 0 {
		t.Fatal("session not restored")
	}
	if tasks, err := a.ListTasks(ctx, w.ID); err != nil || len(tasks) != 0 {
		t.Fatalf("workbench leak: %v %v", tasks, err)
	}
	must(os.Rename(w.Path, w.Path+"-missing"))
	defer os.Rename(w.Path+"-missing", w.Path)
	if err := (teamExecutor{app: a}).Validate(ctx, st.Jobs[0]); err == nil {
		t.Fatal("missing project must block execution")
	}
}
