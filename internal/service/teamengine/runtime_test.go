package teamengine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openmodu/onecatch/internal/domain/harnesses"
	"github.com/openmodu/onecatch/internal/domain/settings"
	"github.com/openmodu/onecatch/pkg/localfile"
)

func TestTeamRuntimePreferences(t *testing.T) {
	root := t.TempDir()
	e := New(root)
	self := filepath.Join(root, "app")
	environment := func() (map[string]string, map[string]settings.RuntimeSettings) {
		t.Helper()
		env, err := e.agentEnvironment(t.Context(), self)
		if err != nil {
			t.Fatal(err)
		}
		var commands map[string]string
		var prefs map[string]settings.RuntimeSettings
		for _, entry := range env {
			name, value, _ := strings.Cut(entry, "=")
			switch name {
			case "ONECATCH_TEAM_COMMANDS":
				err = json.Unmarshal([]byte(value), &commands)
			case "ONECATCH_TEAM_RUNTIMES":
				err = json.Unmarshal([]byte(value), &prefs)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		return commands, prefs
	}
	t.Setenv("PATH", t.TempDir())
	commands, prefs := environment()
	for _, h := range harnesses.Catalog() {
		if commands[h.ID] != h.Command || !prefs[h.ID].Enabled {
			t.Fatalf("standalone command for %s: %q", h.ID, commands[h.ID])
		}
	}
	cfg := settings.Defaults()
	trae, modu := cfg.Runtimes["trae"], cfg.Runtimes["modu"]
	trae.Enabled = false
	modu.ConfigSource = "onecatch"
	cfg.Runtimes["trae"], cfg.Runtimes["modu"] = trae, modu
	if err := localfile.WriteJSONAtomic(filepath.Join(root, "settings.json"), cfg); err != nil {
		t.Fatal(err)
	}
	commands, prefs = environment()
	if commands["trae"] != "" || prefs["trae"].Enabled || commands["modu"] != self || prefs["modu"].Integration != harnesses.IntegrationSDK {
		t.Fatalf("workbench settings ignored: %v", commands)
	}
	if prefs["modu"].ConfigPath != filepath.Join(root, "harnesses", "modu", "config.toml") {
		t.Fatal("different SDK configuration")
	}
	if _, err := os.Stat(filepath.Join(root, "harnesses")); !os.IsNotExist(err) {
		t.Fatal("runner setup initialized SDK data")
	}
}
