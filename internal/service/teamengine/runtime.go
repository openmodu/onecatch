package teamengine

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/openmodu/onecatch/internal/domain/harnesses"
	"github.com/openmodu/onecatch/internal/domain/settings"
	settingsrepo "github.com/openmodu/onecatch/internal/repo/settings"
)

// Executable paths and model defaults belong to this host. Neither team
// settings nor a paired client can supply a command. Do not inspect logins.
func (e Engine) agentEnvironment(ctx context.Context, self string) ([]string, error) {
	root := filepath.Dir(filepath.Dir(e.Home))
	cfg := settings.Defaults()
	if _, err := os.Stat(filepath.Join(root, "settings.json")); err == nil {
		cfg, err = settingsrepo.NewSettingsRepo(root).Get(ctx)
		if err != nil {
			return nil, err
		}
	} else if os.IsNotExist(err) {
		// Standalone CLI installations may have no workbench preferences.
		modu := cfg.Runtimes["modu"]
		modu.Integration = harnesses.IntegrationCLI
		cfg.Runtimes["modu"] = modu
	} else {
		return nil, err
	}
	commands := make(map[string]string)
	for _, h := range harnesses.Catalog() {
		pref := cfg.Runtimes[h.ID]
		cmd := cmp.Or(pref.Binary, h.Command)
		switch {
		case !pref.Enabled:
			cmd = ""
		case h.ID == "modu" && pref.Integration == harnesses.IntegrationSDK:
			cmd = self
			pref.ConfigPath, _ = settingsrepo.ModuSDKPaths(root, pref)
		case h.ID == "modu" && pref.Binary == "":
			if _, err := exec.LookPath(cmd); err != nil {
				if legacy, err := exec.LookPath("modu-code"); err == nil {
					cmd = legacy
				}
			}
		}
		commands[h.ID] = cmd
		pref.EnvironmentAllowlist = nil
		cfg.Runtimes[h.ID] = pref
	}
	tools, err := json.Marshal(commands)
	if err != nil {
		return nil, err
	}
	prefs, err := json.Marshal(cfg.Runtimes)
	if err != nil {
		return nil, err
	}
	return []string{"ONECATCH_TEAM_COMMANDS=" + string(tools), "ONECATCH_TEAM_RUNTIMES=" + string(prefs)}, nil
}
