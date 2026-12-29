// Package settings defines the versioned, local application settings model.
package settings

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	domainharnesses "github.com/openmodu/onecatch/internal/domain/harnesses"
)

const CurrentSchemaVersion = 2

const (
	SectionRuntime      = "runtime"
	SectionTerminal     = "terminal"
	SectionExecution    = "execution"
	SectionSecurity     = "security"
	SectionStorage      = "storage"
	SectionExperimental = "experimental"
)

type Settings struct {
	SchemaVersion int                        `json:"schemaVersion"`
	Revision      int64                      `json:"revision"`
	Runtimes      map[string]RuntimeSettings `json:"runtimes"`
	Terminal      TerminalSettings           `json:"terminal"`
	Execution     ExecutionSettings          `json:"execution"`
	Security      SecuritySettings           `json:"security"`
	Storage       StorageSettings            `json:"storage"`
	Experimental  ExperimentalSettings       `json:"experimental"`
	UpdatedAt     time.Time                  `json:"updatedAt"`
}

type RuntimeSettings struct {
	Enabled         bool   `json:"enabled"`
	RemoteFSEnabled bool   `json:"remoteFsEnabled"`
	Integration     string `json:"integration,omitempty"`
	ConfigSource    string `json:"configSource,omitempty"`
	ConfigPath      string `json:"configPath,omitempty"`
	Binary          string `json:"binary,omitempty"`
	DefaultModel    string `json:"defaultModel,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
	ServiceTier     string `json:"serviceTier,omitempty"`
	// MaxContextWindow runs the model at the largest window it accepts instead
	// of the harness default. Off by default: a larger window raises the input
	// size of every turn once the context fills, and only some models have any
	// headroom over the default.
	MaxContextWindow     bool     `json:"maxContextWindow,omitempty"`
	Provider             string   `json:"provider,omitempty"`
	EnvironmentAllowlist []string `json:"environmentAllowlist,omitempty"`
}

type TerminalSettings struct {
	Shell     string   `json:"shell,omitempty"`
	Arguments []string `json:"arguments,omitempty"`
	Theme     string   `json:"theme"`
}

type ExecutionSettings struct {
	DefaultRuntime         string `json:"defaultRuntime"`
	MaxReworkRounds        int    `json:"maxReworkRounds"`
	MaxConsecutiveFailures int    `json:"maxConsecutiveFailures"`
	StepTimeoutSeconds     int    `json:"stepTimeoutSeconds"`
	MaxConcurrency         int    `json:"maxConcurrency"`
	InterruptGraceSeconds  int    `json:"interruptGraceSeconds"`
	DefaultSandbox         string `json:"defaultSandbox"`
}

type SecuritySettings struct {
	PhoneSandbox                string `json:"phoneSandbox"`
	AllowFullSandbox            bool   `json:"allowFullSandbox"`
	ConfirmFullSandboxEveryRun  bool   `json:"confirmFullSandboxEveryRun"`
	DiagnosticsIncludePrompt    bool   `json:"diagnosticsIncludePrompt"`
	DiagnosticsIncludeRawEvents bool   `json:"diagnosticsIncludeRawEvents"`
}

type StorageSettings struct {
	CompletedRunRetentionDays int    `json:"completedRunRetentionDays"`
	LogLevel                  string `json:"logLevel"`
	LogMaxSizeMB              int    `json:"logMaxSizeMB"`
	LogMaxBackups             int    `json:"logMaxBackups"`
	LogMaxAgeDays             int    `json:"logMaxAgeDays"`
}

type ExperimentalSettings struct {
	RemoteWorkersEnabled bool `json:"remoteWorkersEnabled"`
}

// defaultRuntimes seeds one entry per catalogued harness with its own default
// integration, so a new harness needs no edit here.
func defaultRuntimes() map[string]RuntimeSettings {
	runtimes := make(map[string]RuntimeSettings)
	for _, harness := range domainharnesses.Catalog() {
		settings := RuntimeSettings{
			Enabled:         true,
			RemoteFSEnabled: harness.SupportsRemoteFS,
			Integration:     harness.DefaultIntegration(),
		}
		// A harness with a choice of integration also has a configuration
		// source; sharing the harness's own is the safe starting point.
		if len(harness.Integrations) > 1 {
			settings.ConfigSource = "shared"
		}
		if len(harness.Providers) > 0 {
			settings.Provider = harness.Providers[0]
		}
		runtimes[harness.ID] = settings
	}
	return runtimes
}

func Defaults() Settings {
	return Settings{
		SchemaVersion: CurrentSchemaVersion,
		Revision:      1,
		Runtimes:      defaultRuntimes(),
		Terminal:      TerminalSettings{Theme: "system"},
		Execution: ExecutionSettings{
			MaxReworkRounds: 3, MaxConsecutiveFailures: 3, StepTimeoutSeconds: 1800,
			MaxConcurrency: 4, InterruptGraceSeconds: 10, DefaultSandbox: "workspace-write", DefaultRuntime: "codex",
		},
		Security: SecuritySettings{ConfirmFullSandboxEveryRun: true, PhoneSandbox: "workspace-write"},
		Storage: StorageSettings{
			CompletedRunRetentionDays: 0, LogLevel: "info", LogMaxSizeMB: 20, LogMaxBackups: 5, LogMaxAgeDays: 14,
		},
		Experimental: ExperimentalSettings{},
	}
}

// Normalize fills fields introduced by schema v1 without changing explicit
// boolean values. It is intentionally schema-aware so false remains meaningful.
func Normalize(input Settings) (Settings, error) {
	if input.SchemaVersion > CurrentSchemaVersion {
		return Settings{}, fmt.Errorf("unsupported settings schema version %d", input.SchemaVersion)
	}
	defaults := Defaults()
	sourceVersion := input.SchemaVersion
	if input.SchemaVersion == 0 {
		sourceVersion = 1
	}
	input.SchemaVersion = CurrentSchemaVersion
	if input.Revision < 1 {
		input.Revision = 1
	}
	if input.Runtimes == nil {
		input.Runtimes = defaults.Runtimes
	}
	for _, id := range knownRuntimes {
		if _, ok := input.Runtimes[id]; !ok {
			input.Runtimes[id] = defaults.Runtimes[id]
		}
	}
	// Schema v1 had no per-harness switches. Preserve its behaviour during the
	// upgrade: every existing harness stays enabled, and only adapters that
	// actually support Remote FS receive that permission.
	if sourceVersion < 2 {
		for _, harness := range domainharnesses.Catalog() {
			runtime := input.Runtimes[harness.ID]
			runtime.Enabled = true
			runtime.RemoteFSEnabled = harness.SupportsRemoteFS
			input.Runtimes[harness.ID] = runtime
		}
	}
	if input.Execution.MaxReworkRounds == 0 {
		input.Execution.MaxReworkRounds = defaults.Execution.MaxReworkRounds
	}
	input.Terminal.Shell = strings.TrimSpace(input.Terminal.Shell)
	input.Terminal.Theme = strings.ToLower(strings.TrimSpace(input.Terminal.Theme))
	if input.Terminal.Theme == "" {
		input.Terminal.Theme = defaults.Terminal.Theme
	}
	arguments := make([]string, 0, len(input.Terminal.Arguments))
	for _, argument := range input.Terminal.Arguments {
		if argument = strings.TrimSpace(argument); argument != "" {
			arguments = append(arguments, argument)
		}
	}
	input.Terminal.Arguments = arguments
	if input.Execution.MaxConsecutiveFailures == 0 {
		input.Execution.MaxConsecutiveFailures = defaults.Execution.MaxConsecutiveFailures
	}
	if input.Execution.StepTimeoutSeconds == 0 {
		input.Execution.StepTimeoutSeconds = defaults.Execution.StepTimeoutSeconds
	}
	if input.Execution.MaxConcurrency == 0 {
		input.Execution.MaxConcurrency = defaults.Execution.MaxConcurrency
	}
	if input.Execution.InterruptGraceSeconds == 0 {
		input.Execution.InterruptGraceSeconds = defaults.Execution.InterruptGraceSeconds
	}
	if input.Security.PhoneSandbox == "" {
		if input.Security.AllowFullSandbox && input.Execution.DefaultSandbox == "full" {
			input.Security.PhoneSandbox = "full"
		} else {
			input.Security.PhoneSandbox = defaults.Security.PhoneSandbox
		}
	}
	if input.Execution.DefaultRuntime == "" {
		input.Execution.DefaultRuntime = defaults.Execution.DefaultRuntime
	}
	if input.Execution.DefaultSandbox == "" {
		input.Execution.DefaultSandbox = defaults.Execution.DefaultSandbox
	}
	if input.Storage.LogLevel == "" {
		input.Storage.LogLevel = defaults.Storage.LogLevel
	}
	if input.Storage.LogMaxSizeMB == 0 {
		input.Storage.LogMaxSizeMB = defaults.Storage.LogMaxSizeMB
	}
	if input.Storage.LogMaxBackups == 0 {
		input.Storage.LogMaxBackups = defaults.Storage.LogMaxBackups
	}
	if input.Storage.LogMaxAgeDays == 0 {
		input.Storage.LogMaxAgeDays = defaults.Storage.LogMaxAgeDays
	}
	for id, runtime := range input.Runtimes {
		harness, _ := domainharnesses.Find(id)
		runtime.Integration = strings.ToLower(strings.TrimSpace(runtime.Integration))
		if runtime.Integration == "" {
			runtime.Integration = harness.DefaultIntegration()
		}
		runtime.ConfigSource = strings.ToLower(strings.TrimSpace(runtime.ConfigSource))
		if runtime.ConfigSource == "" && len(harness.Integrations) > 1 {
			runtime.ConfigSource = "shared"
		}
		runtime.ConfigPath = strings.TrimSpace(runtime.ConfigPath)
		runtime.Binary = strings.TrimSpace(runtime.Binary)
		runtime.DefaultModel = strings.TrimSpace(runtime.DefaultModel)
		runtime.ReasoningEffort = strings.ToLower(strings.TrimSpace(runtime.ReasoningEffort))
		runtime.ServiceTier = strings.ToLower(strings.TrimSpace(runtime.ServiceTier))
		runtime.Provider = strings.ToLower(strings.TrimSpace(runtime.Provider))
		runtime.EnvironmentAllowlist = normalizeKeys(runtime.EnvironmentAllowlist)
		input.Runtimes[id] = runtime
	}
	return input, nil
}

var (
	environmentKey = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,127}$`)
	serviceTierKey = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

// knownRuntimes is every harness the settings model accepts, taken from the
// catalog rather than restated here.
var knownRuntimes = domainharnesses.IDs()

func Validate(input Settings) error {
	if input.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("schemaVersion must be %d", CurrentSchemaVersion)
	}
	if input.Revision < 1 {
		return errors.New("revision must be positive")
	}
	for id, runtime := range input.Runtimes {
		if !contains(knownRuntimes, id) {
			return fmt.Errorf("unknown runtime %q", id)
		}
		if strings.ContainsAny(runtime.Integration+runtime.ConfigSource+runtime.ConfigPath+runtime.Binary+runtime.DefaultModel+runtime.ReasoningEffort+runtime.ServiceTier+runtime.Provider, "\r\n\x00") {
			return fmt.Errorf("runtime %s contains control characters", id)
		}
		harness, _ := domainharnesses.Find(id)
		if runtime.RemoteFSEnabled && !harness.SupportsRemoteFS {
			return fmt.Errorf("runtime %s does not support remote FS", id)
		}
		if runtime.Integration != "" && !harness.SupportsIntegration(runtime.Integration) {
			return fmt.Errorf("runtime %s does not support the %s integration", id, runtime.Integration)
		}
		// Only a harness with more than one integration has a configuration
		// source to choose between; for the rest the setting is meaningless.
		if len(harness.Integrations) > 1 {
			if !contains([]string{"", "shared", "onecatch"}, runtime.ConfigSource) {
				return fmt.Errorf("runtime %s config source must be shared or onecatch", id)
			}
		} else if runtime.ConfigSource != "" || runtime.ConfigPath != "" {
			return fmt.Errorf("runtime %s does not support config source settings", id)
		}
		if !harness.SupportsEffort(runtime.ReasoningEffort) {
			if len(harness.Efforts) == 0 {
				return fmt.Errorf("runtime %s does not support reasoning settings", id)
			}
			return fmt.Errorf("runtime %s reasoning effort is invalid", id)
		}
		if runtime.ServiceTier != "" {
			if !harness.ServiceTiers {
				return fmt.Errorf("runtime %s does not support service tier settings", id)
			}
			if !serviceTierKey.MatchString(runtime.ServiceTier) {
				return fmt.Errorf("runtime %s service tier is invalid", id)
			}
		}
		if !harness.SupportsProvider(runtime.Provider) {
			if len(harness.Providers) == 0 {
				return fmt.Errorf("runtime %s does not support provider selection", id)
			}
			return fmt.Errorf("runtime %s provider is invalid", id)
		}
		for _, key := range runtime.EnvironmentAllowlist {
			if !environmentKey.MatchString(key) || forbiddenEnvironmentKey(key) {
				return fmt.Errorf("environment key %q is not allowed", key)
			}
		}
	}
	if strings.ContainsAny(input.Terminal.Shell, "\r\n\x00") {
		return errors.New("terminal shell contains control characters")
	}
	for _, argument := range input.Terminal.Arguments {
		if strings.ContainsAny(argument, "\r\n\x00") {
			return errors.New("terminal argument contains control characters")
		}
	}
	if !contains([]string{"system", "paper", "midnight", "contrast"}, input.Terminal.Theme) {
		return errors.New("terminal theme is invalid")
	}
	e := input.Execution
	if e.MaxReworkRounds < 1 || e.MaxReworkRounds > 50 {
		return errors.New("maxReworkRounds must be between 1 and 50")
	}
	if e.MaxConsecutiveFailures < 1 || e.MaxConsecutiveFailures > 100 {
		return errors.New("maxConsecutiveFailures must be between 1 and 100")
	}
	if e.StepTimeoutSeconds < 30 || e.StepTimeoutSeconds > 86400 {
		return errors.New("stepTimeoutSeconds must be between 30 and 86400")
	}
	if e.MaxConcurrency < 1 || e.MaxConcurrency > 16 {
		return errors.New("maxConcurrency must be between 1 and 16")
	}
	if e.InterruptGraceSeconds < 1 || e.InterruptGraceSeconds > 60 {
		return errors.New("interruptGraceSeconds must be between 1 and 60")
	}
	if e.DefaultRuntime != "" {
		if _, ok := domainharnesses.Find(e.DefaultRuntime); !ok {
			return errors.New("unknown default runtime")
		}
	}
	if input.Security.PhoneSandbox != "" && input.Security.PhoneSandbox != "read-only" && input.Security.PhoneSandbox != "workspace-write" && input.Security.PhoneSandbox != "full" {
		return errors.New("phoneSandbox must be read-only, workspace-write or full")
	}
	if e.DefaultSandbox != "read-only" && e.DefaultSandbox != "workspace-write" && e.DefaultSandbox != "full" {
		return errors.New("defaultSandbox must be read-only, workspace-write or full")
	}
	if input.Storage.CompletedRunRetentionDays != 0 && input.Storage.CompletedRunRetentionDays != 30 && input.Storage.CompletedRunRetentionDays != 90 && input.Storage.CompletedRunRetentionDays != 180 {
		return errors.New("completedRunRetentionDays must be 0, 30, 90, or 180")
	}
	if !contains([]string{"error", "warn", "info", "debug"}, input.Storage.LogLevel) {
		return errors.New("logLevel is invalid")
	}
	if input.Storage.LogMaxSizeMB < 1 || input.Storage.LogMaxSizeMB > 1024 {
		return errors.New("logMaxSizeMB must be between 1 and 1024")
	}
	if input.Storage.LogMaxBackups < 1 || input.Storage.LogMaxBackups > 50 {
		return errors.New("logMaxBackups must be between 1 and 50")
	}
	if input.Storage.LogMaxAgeDays < 1 || input.Storage.LogMaxAgeDays > 365 {
		return errors.New("logMaxAgeDays must be between 1 and 365")
	}
	return nil
}

// ProjectSandbox resolves inheritance without granting full access when it
// is disabled globally or unsupported by a remote filesystem.
func (s Settings) ProjectSandbox(remote bool) string {
	value := s.Execution.DefaultSandbox
	if value == "" || value == "full" && (remote || !s.Security.AllowFullSandbox) {
		return "workspace-write"
	}
	return value
}

// HarnessEnabled is the durable user choice for whether a harness may be used
// by new tasks, reviews, or workflow runs.
func (s Settings) HarnessEnabled(id string) bool {
	runtime, ok := s.Runtimes[id]
	return ok && runtime.Enabled
}

// HarnessRemoteFSEnabled additionally requires an adapter capability. Keeping
// the capability check here prevents a malformed settings file from granting a
// feature that the runner cannot enforce.
func (s Settings) HarnessRemoteFSEnabled(id string) bool {
	harness, ok := domainharnesses.Find(id)
	if !ok || !harness.SupportsRemoteFS {
		return false
	}
	runtime, ok := s.Runtimes[id]
	return ok && runtime.Enabled && runtime.RemoteFSEnabled
}

func (s Settings) HasRemoteFSHarness() bool {
	for _, harness := range domainharnesses.Catalog() {
		if s.HarnessRemoteFSEnabled(harness.ID) {
			return true
		}
	}
	return false
}

func DefaultSection(section string) (any, error) {
	d := Defaults()
	switch section {
	case SectionRuntime:
		return d.Runtimes, nil
	case SectionTerminal:
		return d.Terminal, nil
	case SectionExecution:
		return d.Execution, nil
	case SectionSecurity:
		return d.Security, nil
	case SectionStorage:
		return d.Storage, nil
	case SectionExperimental:
		return d.Experimental, nil
	default:
		return nil, fmt.Errorf("unknown settings section %q", section)
	}
}

func forbiddenEnvironmentKey(key string) bool {
	return contains([]string{"PATH", "HOME", "SHELL", "BASH_ENV", "ENV", "ZDOTDIR"}, key) || strings.HasPrefix(key, "DYLD_") || strings.HasPrefix(key, "LD_")
}

func normalizeKeys(keys []string) []string {
	seen := make(map[string]struct{}, len(keys))
	out := make([]string, 0, len(keys))
	for _, raw := range keys {
		key := strings.ToUpper(strings.TrimSpace(raw))
		if key == "" {
			continue
		}
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

func contains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}
