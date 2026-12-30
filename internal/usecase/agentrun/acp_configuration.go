package agentrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

var _ ConfigurationInspector = (*ACPRunner)(nil)

// Both servers report their model menus on session/new, not initialize.
// Use the same session setup as a real run, stopping before session/prompt.
func (r *ACPRunner) InspectConfiguration(ctx context.Context, cwd string, environment []string) (HarnessConfiguration, error) {
	return r.InspectModelConfiguration(ctx, cwd, environment, "", "")
}

// InspectModelConfiguration selects the requested model before reading its effort menu.
func (r *ACPRunner) InspectModelConfiguration(ctx context.Context, cwd string, environment []string, provider, model string) (HarnessConfiguration, error) {
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return HarnessConfiguration{}, err
		}
	}
	launch := r.launch
	req := Request{Provider: provider, Model: model, Workspace: cwd, Environment: environment, Sandbox: SandboxWorkspaceWrite}
	cmd, err := launch.command(req)
	if err != nil {
		return HarnessConfiguration{}, err
	}
	if r.Runtime() == RuntimeDsh {
		// dsh flushes even empty ACP sessions into its durable store.
		dir, err := os.MkdirTemp("", "onecatch-dsh-inspect-*")
		if err != nil {
			return HarnessConfiguration{}, err
		}
		defer os.RemoveAll(dir)
		patch := filepath.Join(dir, "inspect.yml")
		root, _ := json.Marshal(filepath.Join(dir, "sessions"))
		if err := os.WriteFile(patch, []byte("- id: session-persistence-jsonl\n  config:\n    root: "+string(root)+"\n"), 0600); err != nil {
			return HarnessConfiguration{}, err
		}
		cmd.args = append(cmd.args, "--patch", patch)
	}
	if r.Runtime() == RuntimeAgy {
		// Isolate model inspection so agy acp does not persist empty ghost
		// conversations into ~/.gemini/antigravity-cli.
		dir, err := os.MkdirTemp("", "onecatch-agy-inspect-*")
		if err != nil {
			return HarnessConfiguration{}, err
		}
		defer os.RemoveAll(dir)
		cmd.args = append(cmd.args, "--gemini-dir", dir)
	}
	launch.command = func(Request) (acpCommand, error) { return cmd, nil }
	var config HarnessConfiguration
	launch.inspect = func(raw json.RawMessage) error {
		var err error
		config, err = parseACPConfiguration(raw)
		return err
	}
	_, err = runACPSession(ctx, launch, req, nil, nil)
	return config, err
}

type acpChoice struct {
	Value   string
	Name    string
	Options []acpChoice
}

func parseACPConfiguration(raw json.RawMessage) (HarnessConfiguration, error) {
	var response struct {
		ConfigOptions []struct {
			ID           string
			CurrentValue json.RawMessage
			Options      []acpChoice
		}
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return HarnessConfiguration{}, fmt.Errorf("decode ACP configuration: %w", err)
	}
	var config HarnessConfiguration
	var effort string
	for _, opt := range response.ConfigOptions {
		switch opt.ID {
		case "model":
			_ = json.Unmarshal(opt.CurrentValue, &config.Model)
			for _, item := range opt.Options {
				if len(item.Options) == 0 {
					if item.Value != "" {
						config.Models = append(config.Models, HarnessModel{Model: item.Value, DisplayName: item.Name})
					}
					continue
				}
				// dsh groups by provider. Keep the exact wire value to distinguish
				// identically named models served by different providers.
				for _, choice := range item.Options {
					if choice.Value == "" {
						continue
					}
					label := strings.TrimSpace(choice.Name)
					if label == "" {
						label = choice.Value
					}
					if item.Name != "" {
						label += " · " + item.Name
					}
					config.Models = append(config.Models, HarnessModel{Model: choice.Value, DisplayName: label})
				}
			}
		case "reasoning_effort", "thought_level":
			_ = json.Unmarshal(opt.CurrentValue, &effort)
			for _, choice := range opt.Options {
				if choice.Value != "" {
					config.Efforts = append(config.Efforts, choice.Value)
				}
			}
		}
	}
	if len(config.Models) == 0 {
		return HarnessConfiguration{}, errors.New("ACP session reported no selectable models")
	}
	for i, m := range config.Models {
		if m.Model == config.Model {
			config.Models[i].DefaultEffort = effort
		}
	}
	return config, nil
}

type dshSelection struct {
	Provider        string `yaml:"provider"`
	Model           string `yaml:"model"`
	ReasoningEffort string `yaml:"reasoningEffort"`
}

// The bundled ACP plugin pins its own deepseek-official model, masking the
// user's agent-default-model. Respect an explicit ACP override first.
func dshProfileDefaults(env []string) (dshSelection, error) {
	home := usageHome(env)
	root := expandUsagePath(environmentValue(env, "DSH_HOME"), home)
	if root == "" {
		root = filepath.Join(home, ".dsh")
	}
	data, err := os.ReadFile(filepath.Join(root, "profiles", "acp", "cordis.patch.yml"))
	if errors.Is(err, os.ErrNotExist) {
		return dshSelection{}, nil
	}
	if err != nil {
		return dshSelection{}, err
	}
	var rows []struct {
		ID     string    `yaml:"id"`
		Config yaml.Node `yaml:"config"`
	}
	if err := yaml.Unmarshal(data, &rows); err != nil {
		return dshSelection{}, errors.New("invalid dsh ACP profile patch")
	}
	var selected dshSelection
	for _, row := range rows {
		if row.ID != "agent-default-model" && row.ID != "acp" {
			continue
		}
		var choice dshSelection
		if row.Config.Decode(&choice) != nil || choice.Provider == "" || choice.Model == "" {
			continue
		}
		if row.ID == "acp" {
			return dshSelection{}, nil
		}
		selected = choice
	}
	return selected, nil
}

func dshModelValue(provider, model string) string {
	raw, _ := json.Marshal([]string{provider, model})
	return string(raw)
}

func isDshModelValue(value string) bool {
	var pair []string
	return strings.HasPrefix(value, "[") && json.Unmarshal([]byte(value), &pair) == nil && len(pair) == 2 && pair[0] != "" && pair[1] != ""
}

// Dsh may replace "off" with the empty provider default after a model switch.
// Only reset a stale "off" if the new menu explicitly offers that default.
func dshEffortValue(raw json.RawMessage, value string) string {
	if value != "off" {
		return value
	}
	var response struct {
		ConfigOptions []struct {
			ID      string
			Options []struct{ Value *string }
		}
	}
	if json.Unmarshal(raw, &response) != nil {
		return value
	}
	for _, opt := range response.ConfigOptions {
		if opt.ID != "reasoning_effort" {
			continue
		}
		hasDefault := false
		for _, choice := range opt.Options {
			if choice.Value == nil {
				continue
			}
			switch *choice.Value {
			case value:
				return value
			case "":
				hasDefault = true
			}
		}
		if hasDefault {
			return ""
		}
	}
	return value
}
