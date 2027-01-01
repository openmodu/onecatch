package teamcli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamengine"
	"github.com/openmodu/onecatch/pkg/localfile"
)

// Exercise the actual service and adapter processes. Only the model binaries
// are fixtures. The service must never dispatch a plain chat turn for /loop.
func TestHubGoalLoop(t *testing.T) {
	source, root, bin, app := buildTeamFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	engine := teamengine.New(root)
	if err := engine.Setup(ctx, source, port); err != nil {
		t.Fatal(err)
	}
	conn, err := engine.Connection()
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(engine.Home, "data")
	stub, err := os.ReadFile("testdata/agent.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"agy", "pi", "security"} {
		if err := os.WriteFile(filepath.Join(bin, name), stub, 0700); err != nil {
			t.Fatal(err)
		}
	}
	settings := `{"clis":{"personal":["agy"],"agents":{"lead":["pi"]}},"host":{"tick_seconds":1,"max_parallel":1},"resources":{"load_high":1000,"disk_min_pct":0,"mem_min_pct":0,"mem_low_pct":0},"judge":{"enabled":false},"idle":{"enabled":false},"routines":{"usage-report":{"enabled":false},"security-check":{"enabled":false},"discord-digest":{"enabled":false}}}`
	if err := localfile.WriteTextAtomic(filepath.Join(data, "settings.json"), settings); err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(root, "trace")
	calls := func() string { b, _ := os.ReadFile(trace); return strings.Join(strings.Fields(string(b)), ",") }
	observe := func(label string, ok func() bool) {
		t.Helper()
		end := time.Now().Add(12 * time.Second)
		for !ok() {
			if ctx.Err() != nil || time.Now().After(end) {
				t.Fatalf("timeout waiting for %s, calls %q", label, calls())
			}
			time.Sleep(40 * time.Millisecond)
		}
	}
	start := func() context.CancelFunc {
		run, stop := context.WithCancel(ctx)
		cmd := exec.CommandContext(run, app, "team", "start", "--data-dir", root)
		cmd.Dir = root
		cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + root, "TRACE=" + trace, "SCENARIO=loop"}
		cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
		cmd.WaitDelay = 4 * time.Second
		var output bytes.Buffer
		cmd.Stdout, cmd.Stderr = &output, &output
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := false
		closeService := func() {
			if done {
				return
			}
			done = true
			stop()
			cmd.Wait()
			if t.Failed() {
				t.Logf("%.2400s", output.String())
			}
		}
		t.Cleanup(closeService)
		observe("server", func() bool { _, err := conn.Settings(ctx); return err == nil })
		return closeService
	}
	chat := func(text, reply string) teamengine.LoopResult {
		t.Helper()
		ev, err := conn.Send(ctx, text, reply, "", nil)
		if err != nil || ev.Loop == nil {
			t.Fatalf("chat %q: %+v %v", text, ev, err)
		}
		return *ev.Loop
	}
	state := func(id, status string, round int) domain.Job {
		t.Helper()
		var got domain.Job
		observe(id+" "+status, func() bool {
			var snapshot domain.State
			if err := engine.Project(ctx, &snapshot); err != nil {
				t.Fatal(err)
			}
			for _, j := range snapshot.Jobs {
				if j.Title == "unbounded child" {
					t.Fatal("child escaped loop")
				}
				if j.TaskID == id {
					got = j
					return j.Status == status && j.Loop != nil && j.Loop.Round == round
				}
			}
			return false
		})
		return got
	}
	stop := start()
	if help := chat("/loop", ""); !strings.Contains(help.Text, "--until") {
		t.Fatal(help)
	}
	for _, args := range []string{"--max 0 goal", "--max 21 goal", "--agent sh goal", "--every 0m goal", "--repo ../x goal", "--oops goal", "stop ../bad", "pause", "start", "goal --until"} {
		if r := chat("/loop "+args, ""); !r.Error || r.ID != "" {
			t.Fatalf("%q accepted: %+v", args, r)
		}
	}
	if calls() != "" {
		t.Fatal("invalid commands invoked model", calls())
	}
	repo := filepath.Join(root, "work", "sample")
	if err := os.MkdirAll(repo, 0700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "fixture"}} {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = repo
		cmd.Env = []string{"HOME=" + root, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	first := chat("/loop --repo sample --max 3 verify-worktree --until A+B", "")
	if !domain.IsHubTask(first.ID) {
		t.Fatal(first)
	}
	job := state(first.ID, "completed", 2)
	if _, err := os.Stat(filepath.Join(repo, "progress")); !os.IsNotExist(err) {
		t.Fatal("modified owner's checkout")
	}
	if job.Loop.Last != "verified both" || job.Loop.Max != 3 || job.Harness != "agy" || calls() != "agy,assistant-agy,agy,assistant-agy" {
		t.Fatal(job, calls())
	}
	if r := chat("/loop status", first.ID); !strings.Contains(r.Text, "2/3") || !strings.Contains(r.Text, "A+B") {
		t.Fatal(r)
	}
	if r := chat("/loop resume "+first.ID, ""); !r.Error {
		t.Fatal("reopened completed task", r)
	}
	body, err := os.ReadFile(filepath.Join(data, "tasks", "done", first.ID+".md"))
	if err != nil || strings.Count(string(body), "## Run ") != 2 || !bytes.Contains(body, []byte("cases A+B")) {
		t.Fatalf("missing progress: %s %v", body, err)
	}
	var out bytes.Buffer
	if err := Run(ctx, []string{"goal", "loop", "--data-dir", root, "--max", "1", "--agent", "pi", "limit"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var second teamengine.LoopResult
	if err := json.Unmarshal(out.Bytes(), &second); err != nil {
		t.Fatal(err)
	}
	if j := state(second.ID, "failed", 1); j.Harness != "pi" || !strings.HasSuffix(calls(), ",pi,assistant-agy") {
		t.Fatal(j, calls())
	}
	if r := chat("/loop list", ""); !strings.Contains(r.Text, second.ID) || !strings.Contains(r.Text, first.ID) {
		t.Fatal(r)
	}
	r, err := conn.Console(ctx, domain.ConsoleRequest{Op: "loop.start", Value: "--every 1h scheduled --until A+B"}, false)
	if err != nil {
		t.Fatal(err)
	}
	id := strings.Fields(r.Message)[0]
	if j := state(id, "waiting", 1); j.Loop.WakeAt == "" || j.Loop.Every != "1h" {
		t.Fatal(j)
	}
	control := func(action string) {
		t.Helper()
		if _, err := conn.Console(ctx, domain.ConsoleRequest{Op: "loop", Action: action, ID: id}, false); err != nil {
			t.Fatal(err)
		}
	}
	control("pause")
	state(id, "paused", 1)
	stop()
	// Move the persisted deadline into the past while the service is down.
	file := filepath.Join(data, "tasks", "waiting", id+".md")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "wake_at:") {
			lines[i] = "wake_at: 2020-01-01T00:00:00Z"
		}
	}
	if err := localfile.WriteTextAtomic(file, strings.Join(lines, "\n")); err != nil {
		t.Fatal(err)
	}
	before := calls()
	stop = start()
	defer stop()
	state(id, "paused", 1)
	if before != calls() {
		t.Fatal("paused loop restarted automatically")
	}
	control("resume")
	state(id, "completed", 2)
	bad := chat("/loop invalid-review", "")
	state(bad.ID, "paused", 1)
	if r := chat("/loop stop", bad.ID); r.Error {
		t.Fatal(r)
	}
	state(bad.ID, "cancelled", 1)
	missing := chat("/loop --max 1 no-proof", "")
	state(missing.ID, "failed", 1)
	if !strings.HasSuffix(calls(), ",agy") {
		t.Fatal("accepted without evidence", calls())
	}
	slow := chat("/loop slow-review", "")
	observe("review", func() bool { return strings.HasSuffix(calls(), "review-started") })
	if r := chat("/loop stop "+slow.ID, ""); r.Error {
		t.Fatal(r)
	}
	state(slow.ID, "cancelled", 1)
	// A new round on a different task must be able to use the single slot.
	final := chat("/loop --max 1 final", "")
	state(final.ID, "failed", 1)
	state(slow.ID, "cancelled", 1)
	decision := chat("/loop approval-needed", "")
	if j := state(decision.ID, "paused", 1); j.Loop.Paused {
		t.Fatal("decision treated as a manual pause")
	}
	if r := chat("/loop resume "+decision.ID, ""); !r.Error {
		t.Fatal("bypassed decision", r)
	}
	if r := chat("/loop stop "+decision.ID, ""); r.Error {
		t.Fatal(r)
	}
	state(decision.ID, "cancelled", 1)
	if open, _ := filepath.Glob(filepath.Join(data, "decisions", "open", "D-*.md")); len(open) != 0 {
		t.Fatal("decision not cancelled", open)
	}
}
