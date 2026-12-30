package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/openmodu/onecatch/internal/domain/settings"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestInspectDshConfigurationUsesDraftAndProfile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	profile := filepath.Join(home, ".dsh", "profiles", "acp")
	if err := os.MkdirAll(profile, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "cordis.patch.yml"), []byte(`- id: agent-default-model
  config:
    provider: gateway
    model: v4/flash
`), 0600); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(home, "dsh-draft")
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then echo 1.0; exit; fi
[ "$1" = acp ] && [ "$2" = --patch ] && [ -f "$3" ] || exit 1
echo "$3" > "$HOME/patch-path"
while IFS= read -r msg;do
 case "$msg" in
 *'"method":"initialize"'*) echo '{"id":1,"result":{"protocolVersion":1}}';;
 *'"method":"session/new"'*) echo '{"id":2,"result":{"sessionId":"test","configOptions":[]}}';;
 *'"method":"session/set_config_option"'*'arkcli-agent-plan'*'flash-1214'*)
 echo '{"id":4,"result":{"configOptions":[{"id":"model","currentValue":"[\"arkcli-agent-plan\",\"flash-1214\"]","options":[{"value":"[\"arkcli-agent-plan\",\"flash-1214\"]"}]},{"id":"reasoning_effort","currentValue":"","options":[{"value":""},{"value":"high"}]}]}}';;
 *'"method":"session/set_config_option"'*'gateway'*)
 echo '{"id":4,"result":{"configOptions":[{"id":"model","currentValue":"[\"gateway\",\"v4/flash\"]","options":[{"name":"Gateway","options":[{"value":"[\"gateway\",\"v4/flash\"]","name":"Flash"}]},{"name":"Account","options":[{"value":"[\"account\",\"v4/flash\"]","name":"Flash"}]}]},{"id":"reasoning_effort","currentValue":"off","options":[{"value":"off"},{"value":"high"}]}]}}';;
 *) echo unexpected > "$HOME/unexpected";exit 2;;
 esac
done
`
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	app, _ := newLocalTestApp(t, agentrun.NewEngine(agentrun.Config{}))
	draft := settings.Defaults().Runtimes["dsh"]
	draft.Binary = binary
	config, err := app.InspectHarnessConfiguration(t.Context(), "dsh", draft)
	if err != nil {
		t.Fatal(err)
	}
	if len(config.Models) != 2 || config.Model != config.Models[0].Model || config.Models[0].DefaultEffort != "off" || config.Models[1].Model != `["account","v4/flash"]` || config.Models[1].DisplayName != "Flash · Account" || len(config.Efforts) != 2 {
		t.Fatalf("%+v", config)
	}
	draft.Provider, draft.DefaultModel = "arkcli-agent-plan", "flash-1214"
	config, err = app.InspectHarnessConfiguration(t.Context(), "dsh", draft)
	if err != nil || config.Model != `["arkcli-agent-plan","flash-1214"]` || strings.Join(config.Efforts, ",") != "high" {
		t.Fatalf("draft inspection: %+v, %v", config, err)
	}
	if _, err := os.Stat(filepath.Join(home, "unexpected")); !os.IsNotExist(err) {
		t.Fatal("unexpected ACP request during inspection")
	}
	path, err := os.ReadFile(filepath.Join(home, "patch-path"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(strings.TrimSpace(string(path))); !os.IsNotExist(err) {
		t.Fatal("probe session directory leaked")
	}

	// Clearing a saved custom binary back to "" must inspect PATH, not the stale saved binary.
	pathDir := filepath.Join(home, "bin")
	if err := os.MkdirAll(pathDir, 0700); err != nil {
		t.Fatal(err)
	}
	pathBinary := filepath.Join(pathDir, "dsh")
	pathScript := `#!/bin/sh
if [ "$1" = "--version" ]; then echo 2.0; exit; fi
while IFS= read -r msg;do
 case "$msg" in
 *'"method":"initialize"'*) echo '{"id":1,"result":{"protocolVersion":1}}';;
 *'"method":"session/new"'*) echo '{"id":2,"result":{"sessionId":"path-test","configOptions":[]}}';;
 *'"method":"session/set_config_option"'*)
 echo '{"id":4,"result":{"configOptions":[{"id":"model","currentValue":"[\"path\",\"v5\"]","options":[{"name":"PATH","options":[{"value":"[\"path\",\"v5\"]","name":"V5"}]}]}]}}';;
 esac
done
`
	if err := os.WriteFile(pathBinary, []byte(pathScript), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", pathDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	appWithSaved, _ := newLocalTestApp(t, agentrun.NewEngine(agentrun.Config{Binaries: map[string]string{"dsh": binary}}))
	cleared := settings.Defaults().Runtimes["dsh"]
	cleared.Binary = ""
	config, err = appWithSaved.InspectHarnessConfiguration(t.Context(), "dsh", cleared)
	if err != nil {
		t.Fatal(err)
	}
	if config.Model != `["path","v5"]` || len(config.Models) != 1 || config.Models[0].DisplayName != "V5 · PATH" {
		t.Fatalf("expected PATH binary configuration, got %+v", config)
	}
}
