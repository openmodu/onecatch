package teamcli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/openmodu/onecatch/internal/service/teamengine"

	domain "github.com/openmodu/onecatch/internal/domain/team"

	"github.com/openmodu/onecatch/internal/testutil/teamtest"
)

func cli(t *testing.T, root string) func(any, ...string) {
	t.Helper()
	return func(dst any, args ...string) {
		t.Helper()
		var out bytes.Buffer
		err := Run(t.Context(), append(args, "--data-dir", root), &out, io.Discard)
		if dst == nil {
			if err == nil {
				t.Fatalf("accepted invalid args %v", args)
			}
			return
		}
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if err = json.Unmarshal(out.Bytes(), dst); err != nil {
			t.Fatalf("%v: %v: %s", args, err, out.String())
		}
	}
}

func TestTeamPolicyAndMembers(t *testing.T) {
	root := t.TempDir()
	teamtest.Start(t, root)
	run := cli(t, root)
	var cfg struct {
		Engine, Autonomy     string
		MaxActive            int
		JudgeEnabled, Paused bool
	}
	run(&cfg, "config", "--autonomy", "assisted", "--max-active", "6", "--judge")
	if cfg.Engine != "hub" || cfg.Autonomy != "assisted" || cfg.MaxActive != 6 || !cfg.JudgeEnabled {
		t.Fatal(cfg)
	}
	run(&cfg, "pause")
	if !cfg.Paused || cfg.MaxActive != 0 {
		t.Fatal(cfg)
	}
	run(&cfg, "resume")
	if cfg.Paused || cfg.MaxActive != 6 {
		t.Fatal(cfg)
	}
	var member domain.Member
	run(&member, "member", "set", "--id", "lead", "--harness", "codex")
	var members []domain.Member
	run(&members, "member", "list")
	if len(members) != 1 || members[0].Harness != "codex" {
		t.Fatal(members)
	}
	run(nil, "member", "set", "--id", "lead", "--harness", "unsupported")
	run(nil, "config", "--autonomy", "bad")
	run(nil, "config", "--max-active", "-1")
	run(nil, "config", "--project", "local", "--proactive")
}

func TestTeamRoutineEdits(t *testing.T) {
	root := t.TempDir()
	teamtest.Start(t, root)
	run := cli(t, root)
	var rows []teamengine.Routine
	run(&rows, "routine", "set", "--name", "focus-check", "--every", "2h", "--enabled=true")
	if len(rows) != 1 || !rows[0].Enabled || rows[0].Every != "2h" {
		t.Fatal(rows)
	}
	run(&rows, "routine", "set", "--name", "focus-check", "--enabled=false")
	if rows[0].Enabled || rows[0].Every != "2h" {
		t.Fatal(rows)
	}
	run(nil, "routine", "set", "--name", "missing", "--every", "1h")
	run(nil, "routine", "set", "--name", "focus-check", "--every", "bad")
}

func TestTeamCommandsUseHub(t *testing.T) {
	root := t.TempDir()
	run := cli(t, root)
	run(nil, "goal", "add", "--title", "offline")
	run(nil, "status")
	messages := teamtest.Start(t, root)
	var hosts []domain.TeamHost
	run(&hosts, "hosts")
	if len(hosts) != 1 || hosts[0].ID != "test" {
		t.Fatal(hosts)
	}
	var jobs []domain.Job
	run(&jobs, "goal", "list")
	if len(jobs) != 1 || jobs[0].ID != "T-0001" || jobs[0].Status != "running" {
		t.Fatal(jobs)
	}
	args := []string{"send", "--data-dir", root, "--channel", "ci", "--reply-to", "T-0001", "follow up"}
	if err := Run(t.Context(), args, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	select {
	case m := <-messages:
		if m.Text != "follow up" || m.Reply != "T-0001" || m.Channel != "ci" {
			t.Fatal(m)
		}
	default:
		t.Fatal("message missing")
	}
	if _, err := os.Stat(filepath.Join(root, "team.json")); !os.IsNotExist(err) {
		t.Fatal("created local scheduler data")
	}
}
