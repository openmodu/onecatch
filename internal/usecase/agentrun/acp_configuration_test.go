package agentrun

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDshRouteSelection(t *testing.T) {
	dir := t.TempDir()
	profile := filepath.Join(dir, "profiles", "acp")
	if err := os.MkdirAll(profile, 0700); err != nil {
		t.Fatal(err)
	}
	patch := filepath.Join(profile, "cordis.patch.yml")
	defaults := `- id: agent-default-model
  config: {provider: gateway, model: v4/flash, reasoningEffort: high}
`
	if err := os.WriteFile(patch, []byte(defaults), 0600); err != nil {
		t.Fatal(err)
	}
	req := Request{Environment: []string{"DSH_HOME=" + dir}, Provider: "deepseek-official", ResumeSessionID: "previous"}
	cmd, err := dshCommand(req)
	if err != nil || len(cmd.options) != 2 || cmd.options[0].value != `["gateway","v4/flash"]` || cmd.options[1].value != "high" {
		t.Fatal(cmd, err)
	}
	req.Model = `["other","v4/flash"]`
	cmd, err = dshCommand(req)
	if err != nil || len(cmd.options) != 1 || cmd.options[0].value != req.Model {
		t.Fatal(cmd, err)
	}
	if err := os.WriteFile(patch, []byte(defaults+"- id: acp\n  config: {provider: separate, model: other}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	req.Model = ""
	cmd, err = dshCommand(req)
	if err != nil || len(cmd.options) != 0 {
		t.Fatal("overrode explicit ACP profile", cmd, err)
	}
}

func TestACPFlatConfiguration(t *testing.T) {
	cfg, err := parseACPConfiguration([]byte(`{"configOptions":[{"id":"model","currentValue":"m","options":[{"value":"m","name":"Model"}]},{"id":"thought_level","currentValue":"low","options":[{"value":"low"}]}]}`))
	if err != nil || len(cfg.Models) != 1 || cfg.Models[0].DefaultEffort != "low" || cfg.Models[0].DisplayName != "Model" {
		t.Fatal(cfg, err)
	}
	if _, err := parseACPConfiguration([]byte(`{"configOptions":[]}`)); err == nil {
		t.Fatal("empty catalog accepted")
	}
	grouped, err := parseACPConfiguration([]byte(`{"configOptions":[{"id":"model","currentValue":"[\"gw\",\"m\"]","options":[{"name":"Gateway","options":[{"value":"[\"gw\",\"m\"]","name":""}]}]}]}`))
	if err != nil || len(grouped.Models) != 1 || grouped.Models[0].DisplayName != `["gw","m"] · Gateway` {
		t.Fatalf("grouped unnamed model = %+v, %v", grouped, err)
	}
}

func TestDshEffortValue(t *testing.T) {
	for _, tc := range []struct{ menu, effort, want string }{
		{`[{"value":""},{"value":"high"}]`, "off", ""},
		{`[{"value":""},{"value":"off"}]`, "off", "off"},
		{`[{"value":""},{"value":"high"}]`, "high", "high"},
		{`[{"value":"low"}]`, "off", "off"},
		{`[{}]`, "off", "off"},
	} {
		raw := []byte(`{"configOptions":[{"id":"reasoning_effort","options":` + tc.menu + `}]}`)
		if got := dshEffortValue(raw, tc.effort); got != tc.want {
			t.Errorf("menu %s, effort %q: got %q, want %q", tc.menu, tc.effort, got, tc.want)
		}
	}
}
