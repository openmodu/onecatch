package nooproutines

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOriginalRules(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("requires Bun")
	}
	ctx := context.Background()
	r := New(t.TempDir())
	run := func(j map[string]Progress) Result {
		out, err := r.Run(ctx, j)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	first := run(nil)
	if len(first.Rows) != 10 || first.Rows[0].Name != "workflow-coach" || first.Rows[9].Name != "discord-digest" {
		t.Fatalf("%+v", first.Rows)
	}
	for _, row := range first.Rows {
		if row.Enabled {
			t.Fatalf("expected default routine to be disabled: %+v", row)
		}
	}
	on := true
	if err := r.Patch(ctx, "daily-report", "", &on); err != nil {
		t.Fatal(err)
	}
	if err := r.Patch(ctx, "daily-report", "2h", nil); err != nil {
		t.Fatal(err)
	}
	if row := run(nil).Rows[1]; !row.Enabled || row.Every != "2h" {
		t.Fatal(row)
	}
	off := false
	if err := r.Patch(ctx, "daily-report", "", &off); err != nil {
		t.Fatal(err)
	}
	if row := run(nil).Rows[1]; row.Enabled {
		t.Fatal(row)
	}
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile(filepath.Join(r.Data(), "config.toml"), []byte(`[[routine]]
name="check"
every="15m"
readonly=true
agent="lead"
prompt="hello"
[[routine]]
name="security-check"
every="1h"
enabled=false
[[routine]]
name="usage-report"
every="1h"
kind="usage-report"
`), 0600); err != nil {
		t.Fatal(err)
	}
	a := run(map[string]Progress{})
	if len(a.Rows) != 4 || len(a.Tasks) != 1 || a.Tasks[0].Proposed || !strings.HasPrefix(a.Tasks[0].Prompt, "hello") || len(a.Notices) != 1 {
		t.Fatalf("%+v", a)
	}
	if b := run(map[string]Progress{a.Tasks[0].ID: {Folder: "active"}}); len(b.Tasks) != 0 {
		t.Fatal("duplicate")
	}
}

func TestLearnWithSyntheticHistory(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("requires Bun")
	}
	root := t.TempDir()
	t.Setenv("HOME", root)
	r := New(root)
	if err := r.initialize(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Data(), "config.toml"), []byte(`
[learn]
claude_dir="~/test-claude"
codex_dir="~/test-codex"
[[routine]]
name="learn-ceo"
kind="learn"
every="1h"
[[routine]]
name="security-check"
every="1d"
enabled=false
[[routine]]
name="usage-report"
every="1d"
enabled=false
`), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "test-codex", "session.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"timestamp":"2026-12-25T12:30:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"text":"Test message for demo@example.org"}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	out, err := r.Run(context.Background(), map[string]Progress{})
	if err != nil || len(out.Tasks) != 1 || out.Tasks[0].Agent != "apprentice" {
		t.Fatalf("learn %v %+v", err, out.Tasks)
	}
	files, _ := filepath.Glob(filepath.Join(r.home, "learn", "digest-*.md"))
	if len(files) != 1 {
		t.Fatal("no digest")
	}
	data, err := os.ReadFile(files[0])
	if err != nil || !strings.Contains(string(data), "Test message for [email]") {
		t.Fatal("digest did not redact fixture")
	}
}

func TestManualRoutine(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("requires Bun")
	}
	ctx := context.Background()
	root := t.TempDir()
	r := New(root)
	initial, err := r.Run(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	off := false
	for _, row := range initial.Rows {
		if err := r.Patch(ctx, row.Name, "", &off); err != nil {
			t.Fatal(err)
		}
	}
	config := filepath.Join(r.Data(), "config.toml")
	read := func() string {
		b, e := os.ReadFile(config)
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	original := read()
	const name = "团队待办"
	const prompt = "整理 \"昨天\" 的待办。\n[[routine]]\nname=\"不会新增\"\n路径 C:\\team"
	const model = `["provider","model"]`
	rows, err := r.Create(ctx, CreateInput{Name: name, Prompt: prompt, Every: "15m", Harness: "dsh", Model: model})
	if err != nil || len(rows) != len(initial.Rows)+1 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	added := read()
	if !strings.HasPrefix(added, original) {
		t.Fatal("existing config changed")
	}
	for _, bad := range [][3]string{{name, "重复", "15m"}, {"security-check", "内置", "15m"}, {"  ", "空", "15m"}, {"空白", " ", "15m"}, {"错误", "时间", "daily 24:00"}} {
		if _, err := r.Create(ctx, CreateInput{Name: bad[0], Prompt: bad[1], Every: bad[2], Harness: "codex"}); err == nil || read() != added {
			t.Fatalf("invalid creation: %v", bad)
		}
	}
	out, err := New(root).Run(ctx, map[string]Progress{})
	if err != nil || len(out.Tasks) != 1 {
		t.Fatalf("%+v %v", out.Tasks, err)
	}
	task := out.Tasks[0]
	if task.Source != "routine:"+name || task.Agent != "lead" || !strings.Contains(task.Prompt, prompt) || !task.Proposed || len(task.CLIs) != 1 || task.CLIs[0] != "dsh" || task.Model != model {
		t.Fatalf("%+v", task)
	}
}
