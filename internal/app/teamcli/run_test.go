package teamcli

import (
	"bytes"
	"encoding/json"
	"io"
	"os/exec"
	"testing"

	"github.com/openmodu/onecatch/internal/app/project"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/nooproutines"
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
	run := cli(t, root)
	var st domain.State
	run(&st, "config", "--autonomy", "assisted", "--max-active", "6", "--judge", "--auto-briefing")
	run(nil, "config", "--max-active", "17", "--autonomy", "autonomous", "--judge=false")
	run(&st, "config", "--auto-briefing=false")
	run(&st, "pause")
	if st.Autonomy != "assisted" || st.MaxActive != 6 || !st.JudgeEnabled || st.AutoBriefing || !st.Paused {
		t.Fatal(st)
	}
	run(&st, "resume")
	if st.Paused {
		t.Fatal(st)
	}
	var m domain.Member
	run(&m, "member", "add", "--id", "dev", "--name", "开发", "--harness", "trae", "--model", "alpha", "--profile", "验证代码")
	run(nil, "member", "add", "--id", "dev", "--name", "覆盖", "--harness", "codex")
	run(nil, "member", "set", "--id", "missing", "--enabled=false")
	run(nil, "member", "set", "--id", "dev", "--harness", "bad")
	m = domain.Member{}
	run(&m, "member", "set", "--id", "dev", "--enabled=false")
	if m.Enabled || m.Name != "开发" || m.Model != "alpha" || m.Profile != "验证代码" {
		t.Fatal(m)
	}
	m = domain.Member{}
	run(&m, "member", "set", "--id", "dev", "--harness", "codex", "--enabled")
	if m.Model != "" || !m.Enabled {
		t.Fatal(m)
	}
	m = domain.Member{}
	run(&m, "member", "set", "--id", "lead", "--model", "beta")
	if m.Profile == "" || m.Model != "beta" {
		t.Fatal(m)
	}
	m = domain.Member{}
	run(&m, "member", "set", "--id", "lead", "--model=")
	if m.Model != "" {
		t.Fatal(m)
	}
	var list []domain.Member
	run(&list, "member", "list")
	if len(list) != len(domain.DefaultMembers())+1 {
		t.Fatal(list)
	}
}

func TestTeamRoutineEdits(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("requires Bun")
	}
	root := t.TempDir()
	run := cli(t, root)
	var rows []nooproutines.Rule
	run(&rows, "routine", "add", "--name", "check", "--prompt", "inspect", "--harness", "trae", "--model", "first")
	run(&rows, "routine", "set", "--name", "check", "--enabled=false", "--prompt", "edited", "--every", "weekly MON 10:00", "--model", "second")
	run(nil, "routine", "set", "--name", "missing", "--enabled")
	run(nil, "routine", "set", "--name", "check", "--every", "bad", "--enabled")
	run(&rows, "routine", "list")
	for _, r := range rows {
		if r.Name == "check" {
			if r.Enabled || r.Desc != "edited" || r.Every != "weekly MON 10:00" || r.Harness != "trae" || r.Model != "second" {
				t.Fatal(r)
			}
			run(&rows, "routine", "set", "--name", "check", "--harness", "codex")
			for _, updated := range rows {
				if updated.Name == "check" && updated.Harness == "codex" && updated.Model == "" && !updated.Enabled {
					return
				}
			}
		}
	}
	t.Fatal(rows)
}

func TestTeamGoal(t *testing.T) {
	root := t.TempDir()
	var out bytes.Buffer
	if err := project.Run(t.Context(), []string{"add", "--data-dir", root, t.TempDir()}, nil, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := project.Run(t.Context(), []string{"list", "--data-dir", root}, nil, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	fields := bytes.Fields(out.Bytes())
	id := string(fields[len(fields)-1])
	run := cli(t, root)
	run(nil, "config", "--auto-pr")
	run(nil, "config", "--global", "--project", id, "--auto-pr")
	run(nil, "config", "--inherit-delivery")
	run(nil, "config", "--inherit-delivery", "--project", id, "--auto-pr")
	run(nil, "config", "--project", "missing", "--proactive")
	var state domain.State
	run(&state, "config", "--project", id, "--proactive", "--auto-pr")
	if p := state.DeliveryPolicies[id]; !p.Proactive || !p.AutoPR {
		t.Fatal(p)
	}
	state = domain.State{}
	run(&state, "config", "--project", id, "--auto-pr=false")
	if p := state.DeliveryPolicies[id]; !p.Proactive || p.AutoPR {
		t.Fatal(p)
	}
	run(&state, "config", "--global", "--auto-pr")
	if !state.DeliveryDefaults.AutoPR || state.DeliveryPolicyFor(id).AutoPR {
		t.Fatal("existing project exception lost")
	}
	state = domain.State{}
	run(&state, "config", "--project", id, "--inherit-delivery")
	if len(state.DeliveryPolicies) != 0 || !state.DeliveryPolicyFor(id).AutoPR {
		t.Fatal("expected project to inherit global PR policy")
	}
	state = domain.State{}
	run(&state, "config", "--project", id, "--auto-pr=false")
	state = domain.State{}
	run(&state, "status")
	if p, ok := state.DeliveryPolicies[id]; !ok || p.AutoPR || !state.DeliveryPolicyFor("other").AutoPR {
		t.Fatal("all-false exception must survive reload")
	}
	var j domain.Job
	args := []string{"goal", "add", "--project", id, "--member", "engineer", "--title", "Review", "--prompt", "check"}
	run(nil, append(args, "--sandbox", "unknown")...)
	run(&j, append(args, "--sandbox", "full")...)
	if j.Sandbox != "full" {
		t.Fatal(j)
	}
	run(&j, args...)
	if j.WorkspaceID != id || j.MemberID != "engineer" || j.Status != "scheduled" || j.Sandbox != "read-only" {
		t.Fatal(j)
	}
}
