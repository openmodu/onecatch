package teamengine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openmodu/onecatch/pkg/localfile"
)

func TestHubSourceRequiresPinnedRepository(t *testing.T) {
	repo := fmt.Sprintf(`{"id":%d,"name":"sample","html_url":%q}`, repositoryID, releaseSource+"sample")
	if got, err := parseRepository(strings.NewReader(repo)); err != nil || got != releaseSource+"sample" {
		t.Fatalf("repository %q %v", got, err)
	}
	for _, input := range []string{
		strings.ReplaceAll(repo, "github.com", "example.org"),
		strings.ReplaceAll(repo, "sample", "../other"),
		strings.ReplaceAll(repo, fmt.Sprint(repositoryID), "1"),
		"invalid",
	} {
		if _, err := parseRepository(strings.NewReader(input)); err == nil {
			t.Fatalf("accepted %s", input)
		}
	}
}

func installTestPackage(t *testing.T, e Engine) {
	t.Helper()
	path := filepath.Join(e.code(), "package.json")
	if err := localfile.WriteTextAtomic(path, `{"name":"sample","bin":{"sample":"backend/src/cli.ts","hub":"backend/src/cli.ts"}}`); err != nil {
		t.Fatal(err)
	}
	if err := localfile.WriteTextAtomic(filepath.Join(e.code(), "backend", "src", "cli.ts"), ""); err != nil {
		t.Fatal(err)
	}
}

func TestHubExistingHomeAndCachedIDs(t *testing.T) {
	root := t.TempDir()
	legacy := Engine{Home: filepath.Join(root, "team", "sample-engine")}
	installTestPackage(t, legacy)
	link := Connection{Port: 18787, Host: "old-host", Token: strings.Repeat("x", 32)}
	if err := localfile.WriteJSONAtomic(legacy.config(), link); err != nil {
		t.Fatal(err)
	}
	if err := legacy.SetAutoStart(false); err != nil {
		t.Fatal(err)
	}
	if err := localfile.WriteTextAtomic(filepath.Join(legacy.data(), "config.toml"), "preserve"); err != nil {
		t.Fatal(err)
	}
	e := New(root)
	if e.Home != legacy.Home || e.AutoStart() {
		t.Fatal("lost existing home or stop state")
	}
	if err := e.Setup(t.Context(), "", 24911); err != nil {
		t.Fatal(err)
	}
	if got, err := e.Connection(); err != nil || got != link {
		t.Fatal("overwrote existing connection")
	}
	if data, err := os.ReadFile(filepath.Join(e.data(), "config.toml")); err != nil || string(data) != "preserve" {
		t.Fatal("changed existing settings")
	}
	if !e.MainChannel("external:sample") || !e.MainChannel("") || e.MainChannel("external:other") || e.MainChannel("ci") {
		t.Fatal("incorrect main channel alias")
	}
	for _, id := range []string{"D-0001", "sample-D-0001", DecisionPrefix + "D-0001"} {
		if got := e.DecisionID(id); got != "D-0001" {
			t.Fatalf("wrong decision ID %q", got)
		}
	}
	release, err := e.lock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := os.Stat(filepath.Join(e.Home, "locks", "sample.lock")); err != nil {
		t.Fatal("lost legacy process lock", err)
	}
	current := filepath.Join(root, "team", "engine")
	if err := os.Mkdir(current, 0700); err != nil {
		t.Fatal(err)
	}
	if got := New(root); got.Home != current {
		t.Fatal("new home should take precedence")
	}
}

func TestHubNewInstallUsesNeutralTemplates(t *testing.T) {
	root := t.TempDir()
	e := New(root)
	if e.Home != filepath.Join(root, "team", "engine") {
		t.Fatal(e.Home)
	}
	installTestPackage(t, e)
	templates := filepath.Join(e.code(), "backend", "templates")
	const source = "# Sample CLI: sample add\n# ~/.sample/work\n"
	for _, file := range []string{"config.toml", "agents/lead/profile.md"} {
		if err := localfile.WriteTextAtomic(filepath.Join(templates, file), source); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Setup(t.Context(), "", 18787); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"config.toml", "agents/lead/profile.md"} {
		if data, err := os.ReadFile(filepath.Join(e.data(), file)); err != nil || !strings.Contains(string(data), "hub add") || strings.Contains(strings.ToLower(string(data)), "sample") {
			t.Fatalf("template %q %s %v", file, data, err)
		}
		if data, err := os.ReadFile(filepath.Join(templates, file)); err != nil || string(data) != source {
			t.Fatal("modified source template")
		}
	}
}
