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
	for range 2 {
		var out bytes.Buffer
		if err := Run(t.Context(), []string{"add", "--data-dir", root, "."}, strings.NewReader(""), &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		items, err := store.Repos.Tasks.ListWorkspaces(t.Context())
		if err != nil || len(items) != 1 {
			t.Fatalf("workspaces = %+v, %v", items, err)
		}
		got := items[0]
		if got.Path != path || !strings.Contains(out.String(), path) || (id != "" && id != got.ID) {
			t.Fatalf("workspace = %+v, output = %q", got, out.String())
		}
		id = got.ID
	}
}

func TestAccessPrompt(t *testing.T) {
	for _, input := range []string{"", "q\n", "invalid\n"} {
		if _, err := (dialog{bufio.NewScanner(strings.NewReader(input)), io.Discard}).access("权限", "workspace-write"); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
	if got, err := (dialog{bufio.NewScanner(strings.NewReader("3\n")), io.Discard}).access("权限", "workspace-write"); err != nil || got != "full" {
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
	run("add", "", dir)
	run("add", "", other)
	configure := func(input string) error {
		return Config(ctx, []string{"--data-dir", root}, strings.NewReader(input), io.Discard, io.Discard)
	}
	if err := configure("3\nq\n"); err == nil {
		t.Fatal("cancelled configuration committed")
	}
	if err := configure("1\nclaude\n"); err != nil {
		t.Fatal(err)
	}
	if list := run("list", ""); !strings.Contains(list, dir) || !strings.Contains(list, other) {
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
