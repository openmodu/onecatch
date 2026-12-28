package project

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openmodu/onecatch/internal/repo/localstore"
)

func TestAddCurrentDirectory(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	t.Chdir(dir)
	path, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := localstore.OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var id string
	for _, tc := range []struct{ input, want string }{{"3\ninvalid\n1\n", "read-only"}, {"\n", "read-only"}, {"2\n", "workspace-write"}} {
		var out bytes.Buffer
		if err := Run(t.Context(), []string{"add", "--data-dir", root, "."}, strings.NewReader(tc.input), &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		items, err := store.Repos.Tasks.ListWorkspaces(t.Context())
		if err != nil || len(items) != 1 {
			t.Fatalf("workspaces = %+v, %v", items, err)
		}
		got := items[0]
		if got.Path != path || !strings.Contains(out.String(), path) || got.DefaultSandbox != tc.want || (id != "" && id != got.ID) {
			t.Fatalf("workspace = %+v, output = %q", got, out.String())
		}
		id = got.ID
	}
}

func TestAccessPrompt(t *testing.T) {
	for _, input := range []string{"", "q\n", "full\n"} {
		if _, err := (dialog{bufio.NewScanner(strings.NewReader(input)), io.Discard}).access("权限", "workspace-write", false, "workspace-write"); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
	if got, err := (dialog{bufio.NewScanner(strings.NewReader("3\n")), io.Discard}).access("权限", "workspace-write", true, "workspace-write"); err != nil || got != "full" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestProjectLifecycleAndGlobalAccess(t *testing.T) {
	root, dir, other := t.TempDir(), t.TempDir(), t.TempDir()
	ctx := t.Context()
	var out bytes.Buffer
	run := func(action, input string, paths ...string) string {
		t.Helper()
		out.Reset()
		args := append([]string{action, "--data-dir", root}, paths...)
		if err := Run(ctx, args, strings.NewReader(input), &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	run("add", "\n", dir)
	run("add", "2\n", other)
	configure := func(input string) error {
		return Config(ctx, []string{"--data-dir", root}, strings.NewReader(input), io.Discard, io.Discard)
	}
	if err := configure("y\nn\n3\nq\n"); err == nil {
		t.Fatal("cancelled configuration committed")
	}
	if list := run("list", ""); !strings.Contains(list, "继承全局 (workspace-write)") {
		t.Fatal(list)
	}
	if err := configure("\n\n1\n1\nclaude\n"); err != nil {
		t.Fatal(err)
	}
	if list := run("list", ""); !strings.Contains(list, "继承全局 (read-only)") || !strings.Contains(list, "workspace-write") {
		t.Fatal(list)
	}
	run("edit", "0\n", other)
	if list := run("list", ""); strings.Count(list, "继承全局 (read-only)") != 2 {
		t.Fatal(list)
	}
	run("remove", "\n", dir)
	if list := run("list", ""); !strings.Contains(list, dir) {
		t.Fatal(list)
	}
	run("remove", "y\n", dir)
	if list := run("list", ""); strings.Contains(list, dir) || !strings.Contains(list, other) {
		t.Fatal(list)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
}
