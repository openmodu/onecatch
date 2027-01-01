package teamcli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/openmodu/onecatch/internal/domain/harnesses"
	"github.com/openmodu/onecatch/internal/domain/settings"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamengine"
	"github.com/openmodu/onecatch/pkg/localfile"
)

func TestTeamAgentRejectsInvalidInput(t *testing.T) {
	for _, input := range []struct{ id, prompt string }{{"sh", "echo bad"}, {"pi -p", "bad"}, {"dsh", ""}} {
		if err := RunAgent(t.Context(), []string{input.id}, strings.NewReader(input.prompt), io.Discard, io.Discard); err == nil {
			t.Fatalf("accepted %q", input.id)
		}
	}
}

// Exercise a real queued task through the managed service, executable dispatch
// and each transport. The child has a private HOME and only fixture model CLIs.
func buildTeamFixture(t *testing.T) (source, root, bin, app string) {
	t.Helper()
	source = os.Getenv("ONECATCH_TEST_TEAM_SOURCE")
	bun, err := exec.LookPath("bun")
	if source == "" || err != nil || runtime.GOOS == "windows" {
		t.Skip("requires the pinned service checkout, Bun and POSIX fixture scripts")
	}
	root = t.TempDir()
	bin = filepath.Join(root, "test bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(bun, filepath.Join(bin, "bun")); err != nil {
		t.Fatal(err)
	}
	app = filepath.Join(bin, "test host")
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "onecatch_headless", "-o", app, "../../../cmd/app")
	if log, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, log)
	}
	return
}

func TestHubAgentExecution(t *testing.T) {
	source, root, bin, app := buildTeamFixture(t)
	e := teamengine.New(root)
	if err := e.Setup(t.Context(), source, 21990); err != nil {
		t.Fatal(err)
	}
	data, err := filepath.EvalSymlinks(filepath.Join(e.Home, "data"))
	if err != nil {
		t.Fatal(err)
	}
	stub, err := os.ReadFile("testdata/agent.js")
	if err != nil {
		t.Fatal(err)
	}
	write := func(path string, body []byte, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, body, mode); err != nil {
			t.Fatal(err)
		}
	}
	trace := filepath.Join(root, "trace")
	write(filepath.Join(bin, "security"), stub, 0700)
	var count int
	run := func(order, scenario, want, calls string) {
		t.Helper()
		count++
		id := fmt.Sprintf("T-%04d", count)
		settings := fmt.Sprintf(`{"clis":{"agents":{"lead":["%s"]}},"resources":{"load_high":1000,"disk_min_pct":0,"mem_min_pct":0,"mem_low_pct":0}}`, strings.ReplaceAll(order, ",", `","`))
		if order == "" {
			settings = strings.Replace(settings, `"lead":[""]`, "", 1)
		}
		if scenario == "personal" {
			settings = strings.Replace(settings, `"agents":`, `"personal":["dsh"],"agents":`, 1)
			card := "---\nid: D-0001\nquestion: unique-" + id + "\noptions: A: yes | B: no\nagent: lead\n---\n"
			write(filepath.Join(data, "decisions", "open", "D-0001.md"), []byte(card), 0600)
		}
		write(filepath.Join(data, "settings.json"), []byte(settings), 0600)
		task := "---\nid: " + id + "\ncreated: 2026-01-01T00:00:00Z\nplanned: 2026-01-01T00:00:01Z\nagent: lead\ntitle: unique-" + id + "\n---\nunique-" + id + "\n"
		if scenario == "only-agy" || scenario == "personal" {
			task = strings.Replace(task, "2026-01-01T00:00:00Z\nplanned: 2026-01-01T00:00:01Z", time.Now().UTC().Format(time.RFC3339), 1)
		}
		if scenario == "hint" {
			task = strings.Replace(task, "agent: lead", "agent: lead\ncli_hint: codex", 1)
		}
		if scenario == "pinned" {
			task = strings.Replace(task, "agent: lead", "agent: lead\ncli: pi", 1)
		}
		write(filepath.Join(data, "tasks", "inbox", id+".md"), []byte(task), 0600)
		write(trace, nil, 0600)
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, app, "team", "run", "--data-dir", root, "--", "tick")
		cmd.Dir = root
		cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + root, "TRACE=" + trace, "PROOF=" + id, "EXPECT_DIR=" + data, "SCENARIO=" + scenario}
		log, err := cmd.CombinedOutput()
		invoked, _ := os.ReadFile(trace)
		if err != nil || strings.Join(strings.Fields(string(invoked)), ",") != calls {
			t.Fatalf("%s %s: got calls %q, expected %q: %v %s", order, scenario, invoked, calls, err, log)
		}
		if scenario == "failure" {
			return
		}
		b, err := os.ReadFile(filepath.Join(data, "tasks", "done", id+".md"))
		if (scenario == "only-agy" || scenario == "personal") && !strings.Contains(string(b), "\nplanned: ") {
			t.Fatalf("planner did not receive the task: %.500s", b)
		}
		if scenario == "personal" {
			v, err := os.ReadFile(filepath.Join(data, "logs", "runs", "D-0001-judge.log"))
			if err != nil || !strings.Contains(string(v), "test-dsh") {
				t.Fatalf("personal agent did not evaluate decision: %v %.500s", err, v)
			}
		}
		if err != nil || !strings.Contains(string(b), "cli_used: "+want+"\n") || strings.Contains(string(b), "\naccount:") {
			files, _ := filepath.Glob(filepath.Join(data, "logs", "runs", id+"*"))
			for _, f := range files {
				v, _ := os.ReadFile(f)
				t.Logf("%.500s", v)
			}
			t.Fatalf("%s %s: expected %s, got %v %.500s %s", order, scenario, want, err, b, log)
		}
	}
	// A host with only AGY must accept unconfigured members immediately.
	write(filepath.Join(bin, "agy"), stub, 0700)
	run("", "only-agy", "agy", "assistant-agy,agy")
	if err := os.Remove(filepath.Join(bin, "agy")); err != nil {
		t.Fatal(err)
	}
	// No Codex or Claude on this host. Absence of either must not block work.
	write(filepath.Join(bin, "dsh"), stub, 0700)
	run("", "default", "dsh", "dsh")
	run("dsh", "legacy", "dsh", "dsh")
	run("trae,dsh", "missing", "dsh", "dsh")
	for _, h := range harnesses.Catalog() {
		write(filepath.Join(bin, h.Command), stub, 0700)
		run(h.ID, "acp", h.ID, h.Command)
	}
	run("", "hint", "agy", "agy")
	run("", "pinned", "pi", "pi")
	run("dsh", "explicit", "dsh", "dsh")
	run("pi", "personal", "pi", "assistant-dsh,assistant-dsh,pi")
	run("", "agy-auth", "claude", "agy,claude")
	run("agy,pi", "agy-auth", "pi", "agy,pi")
	run("agy,pi", "agy-quota", "pi", "agy,pi")
	run("dsh,pi", "quota", "pi", "dsh,pi")
	run("dsh,pi", "auth", "pi", "dsh,pi")
	run("dsh,pi", "failure", "", "dsh")
	t.Run("personal", func(t *testing.T) { testHubPersonal(t, app, bin, source) })
}

func TestTeamAgentCancellation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin:/bin")
	t.Setenv("READY", filepath.Join(dir, "ready"))
	err := os.WriteFile(filepath.Join(dir, "pi"), []byte(`#!/bin/sh
echo ready > "$READY"
exec sleep 30
`), 0700)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- RunAgent(ctx, []string{"pi"}, strings.NewReader("cancel-me"), io.Discard, io.Discard) }()
	for {
		if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("tool quit early: %v", err)
		case <-ctx.Done():
			t.Fatal("tool did not start")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != context.Canceled {
			t.Fatalf("cancel: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("tool did not stop")
	}
}

// Switch the assistant without restarting the actual server. The model
// processes are offline fixtures. AGY asks for live status before replying.
func testHubPersonal(t *testing.T, app, bin, source string) {
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	engine := teamengine.New(root)
	if err := engine.Setup(ctx, source, port); err != nil {
		t.Fatal(err)
	}
	conn, err := engine.Connection()
	if err != nil {
		t.Fatal(err)
	}
	// Workbench-only AGY location, absent from PATH.
	prefs := settings.Defaults()
	agy, modu := prefs.Runtimes["agy"], prefs.Runtimes["modu"]
	agy.Binary = filepath.Join(root, "custom bin", "agy")
	agy.DefaultModel, agy.ReasoningEffort = "test-model", "high"
	if err := os.Mkdir(filepath.Dir(agy.Binary), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(bin, "agy"), agy.Binary); err != nil {
		t.Fatal(err)
	}
	modu.Integration = harnesses.IntegrationCLI
	prefs.Runtimes["agy"], prefs.Runtimes["modu"] = agy, modu
	if err := localfile.WriteJSONAtomic(filepath.Join(root, "settings.json"), prefs); err != nil {
		t.Fatal(err)
	}
	if err := localfile.WriteTextAtomic(filepath.Join(engine.Home, "data", "channels", "test-room.md"), "---\nname: TestRoom\ngoal: topic-test\nstatus: active\n---\n"); err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(root, "trace")
	cmd := exec.CommandContext(ctx, app, "team", "start", "--data-dir", root)
	cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + root, "TRACE=" + trace, "PROOF=personal", "EXPECT_DIR=" + filepath.Join(engine.Home, "data"), "SCENARIO=acp"}
	cmd.Dir = root
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		cmd.Wait()
		if t.Failed() {
			t.Logf("%.1800s", output.String())
		}
	}()
	for {
		cfg, err := conn.Settings(ctx)
		if err == nil {
			if got := strings.Join(cfg.Effective.Assistant, ","); got != "agy,claude" || len(cfg.Effective.Personal) != 0 {
				t.Fatalf("unexpected automatic selection %q", got)
			}
			break
		}
		if ctx.Err() != nil {
			t.Fatal(err)
		}
		time.Sleep(40 * time.Millisecond)
	}
	var calls []string
	choose := func(args ...string) string {
		t.Helper()
		var result bytes.Buffer
		if err := Run(ctx, append([]string{"assistant", "--data-dir", root}, args...), &result, io.Discard); err != nil {
			t.Fatal(err)
		}
		return result.String()
	}
	send := func(message, channel, want string) {
		t.Helper()
		if _, err := conn.Send(ctx, "unique-personal "+message, "", channel, nil); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(4 * time.Second)
		for {
			var feed string
			if channel == "" {
				b, err := conn.View(ctx, "feed")
				if err != nil {
					t.Fatal(err)
				}
				feed = string(b)
			} else {
				r, err := conn.Console(ctx, domain.ConsoleRequest{Op: "channel.feed", ID: channel}, false)
				if err != nil {
					t.Fatal(err)
				}
				for _, event := range r.Feed {
					feed += event.Text
				}
			}
			if strings.Contains(feed, want) {
				break
			}
			if time.Now().After(deadline) || ctx.Err() != nil {
				got, _ := os.ReadFile(trace)
				t.Fatalf("%s assistant reply missing: trace %s %.800s", want, got, feed)
			}
			time.Sleep(30 * time.Millisecond)
		}
	}
	for _, h := range harnesses.Catalog() {
		if result := choose("--harness", h.ID); !strings.Contains(result, `"agents":["`+h.ID+`"]`) {
			t.Fatalf("unexpected selected agent: %s", result)
		}
		call := "assistant-" + h.Command
		calls = append(calls, call)
		if h.ID == "agy" {
			calls = append(calls, call)
		}
		send(h.ID, "", "personal-answer-"+h.Command)
	}
	choose("--harness", "agy", "--backup", "pi")
	send("trigger-quota", "test-room", "backup-answer-pi")
	calls = append(calls, "assistant-agy", "assistant-pi")
	// AGY is on cooldown. A private message pinned to that tool must not
	// be silently converted to a task for another agent.
	choose("--harness", "agy")
	send("private message", "", "个人助手暂时无法回答")
	if jobs, err := os.ReadDir(filepath.Join(engine.Home, "data", "tasks", "inbox")); err != nil || len(jobs) != 0 {
		t.Fatalf("unexpected jobs %v %v", jobs, err)
	}
	if got, err := os.ReadFile(trace); err != nil || strings.Join(strings.Fields(string(got)), ",") != strings.Join(calls, ",") {
		t.Fatalf("unexpected assistant launches %q: %v", got, err)
	}
	if result := choose("--auto"); !strings.Contains(result, `"auto":true`) || !strings.Contains(result, `"agents":["agy","claude"]`) {
		t.Fatal(result)
	}
}
