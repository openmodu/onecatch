package agentrun

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// codexBinaryDefault is the CLI invoked when no override is configured.
const codexBinaryDefault = "codex"

// CodexRunner drives Codex through the app-server JSON-RPC protocol so text and
// command output deltas are available.
type CodexRunner struct {
	// binary is the codex executable; overridable for tests.
	binary     string
	now        nowFunc
	sessionsMu sync.Mutex
	sessions   map[string]*codexAppProcess
	closed     bool
}

const codexAppServerIdleTimeout = 5 * time.Minute

// codexAppProcess owns one warm app-server connection. It is deliberately
// retained per Codex thread instead of shared globally: the child process has
// a frozen environment, and sharing it across unrelated tasks would bypass
// OneCatch's per-runtime environment allowlist.
type codexAppProcess struct {
	mu         sync.Mutex
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	encoder    *json.Encoder
	scanner    *codexLineReader
	readOnce   sync.Once
	reads      chan codexRead
	readStop   chan struct{}
	stderr     *lineCapture
	threadID   string
	skills     []Skill
	key        string
	idleTimer  *time.Timer
	stopRemote func()
	stopOnce   sync.Once
	waitOnce   sync.Once
	waitDone   chan struct{}
}

// NewCodexRunner builds a runner driving the given codex binary. An empty
// binary falls back to "codex" resolved from PATH.
func NewCodexRunner(binary string) *CodexRunner {
	if binary == "" {
		binary = defaultCodexBinary()
	}
	binary = resolveNativeCodexBinary(binary)
	return &CodexRunner{binary: binary, now: time.Now, sessions: make(map[string]*codexAppProcess)}
}

func (r *CodexRunner) Runtime() Runtime { return RuntimeCodex }

func (r *CodexRunner) Available() bool {
	_, err := exec.LookPath(r.binary)
	return err == nil
}

type CodexServiceTier struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type CodexModelInfo struct {
	ID                     string             `json:"id"`
	Model                  string             `json:"model"`
	DisplayName            string             `json:"displayName"`
	Description            string             `json:"description,omitempty"`
	DefaultReasoningEffort string             `json:"defaultReasoningEffort"`
	ReasoningEfforts       []string           `json:"reasoningEfforts"`
	ServiceTiers           []CodexServiceTier `json:"serviceTiers,omitempty"`
	DefaultServiceTier     string             `json:"defaultServiceTier,omitempty"`
	IsDefault              bool               `json:"isDefault"`
	ContextWindow          int                `json:"contextWindow,omitempty"`
	MaxContextWindow       int                `json:"maxContextWindow,omitempty"`
}

type CodexConfiguration struct {
	Model           string           `json:"model,omitempty"`
	ReasoningEffort string           `json:"reasoningEffort,omitempty"`
	ServiceTier     string           `json:"serviceTier,omitempty"`
	Models          []CodexModelInfo `json:"models"`
}

// ListSkills asks Codex app-server for the effective Skill catalog at cwd.
// This includes project, user, system, and plugin-provided Skills after Codex
// has applied its own precedence and enabled-state rules.
func (r *CodexRunner) ListSkills(ctx context.Context, cwd string, environment []string) ([]Skill, error) {
	raw, err := r.callAppServer(ctx, cwd, environment, "skills/list", map[string]any{"cwds": []string{cwd}, "forceReload": true})
	if err != nil {
		return nil, fmt.Errorf("list Codex skills: %w", err)
	}
	skills, err := decodeCodexSkills(raw, cwd)
	if err != nil {
		return nil, fmt.Errorf("decode Codex skills: %w", err)
	}
	return skills, nil
}

// callAppServer performs the initialize handshake and one request against a
// short-lived Codex app-server. Account/configuration reads should not borrow a
// warm task process: its environment belongs to that task and may differ from
// the settings currently being inspected.
func (r *CodexRunner) callAppServer(ctx context.Context, cwd string, environment []string, method string, params any) (json.RawMessage, error) {
	cmd := exec.CommandContext(ctx, r.binary, "app-server", "--listen", "stdio://")
	configureProcessWindow(cmd)
	if info, err := os.Stat(cwd); err == nil && info.IsDir() {
		cmd.Dir = cwd
	}
	cmd.Env = environment
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("Codex app-server stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("Codex app-server stdout: %w", err)
	}
	var stderr lineCapture
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start Codex app-server: %w", err)
	}
	defer stopCodexAppServer(cmd, stdin)

	encoder := json.NewEncoder(stdin)
	if err := encoder.Encode(map[string]any{
		"id": 1, "method": "initialize",
		"params": map[string]any{
			"clientInfo":   map[string]string{"name": "onecatch", "title": "OneCatch", "version": "0.1.0"},
			"capabilities": map[string]any{"experimentalApi": true, "requestAttestation": false},
		},
	}); err != nil {
		return nil, fmt.Errorf("initialize Codex app-server: %w", err)
	}

	scanner := newCodexLineReader(stdout)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		var envelope codexAppEnvelope
		if json.Unmarshal([]byte(line), &envelope) != nil {
			continue
		}
		if envelope.Method != "" && len(envelope.ID) > 0 {
			_ = respondUnsupportedCodexRequest(encoder, envelope)
			continue
		}
		switch responseID(envelope.ID) {
		case 1:
			if len(envelope.Error) > 0 {
				return nil, fmt.Errorf("initialize Codex app-server: %s", envelope.Error)
			}
			if err := encoder.Encode(map[string]any{"method": "initialized", "params": map[string]any{}}); err != nil {
				return nil, err
			}
			if err := encoder.Encode(map[string]any{"id": 2, "method": method, "params": params}); err != nil {
				return nil, err
			}
		case 2:
			if len(envelope.Error) > 0 {
				return nil, fmt.Errorf("%s: %s", method, envelope.Error)
			}
			return envelope.Result, nil
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return nil, fmt.Errorf("read Codex app-server: %w", err)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, fmt.Errorf("Codex app-server ended before %s completed%s", method, stderr.tail())
}

// ReadAccountUsage fetches the signed-in Codex account's rate-limit snapshot
// and account-wide daily token history through app-server. Neither request
// starts a thread or consumes model quota.
func (r *CodexRunner) ReadAccountUsage(ctx context.Context, cwd string, environment []string) (AccountUsage, error) {
	raw, err := r.callAppServer(ctx, cwd, environment, "account/rateLimits/read", nil)
	if err != nil {
		return AccountUsage{}, fmt.Errorf("read Codex account usage: %w", err)
	}
	var response struct {
		RateLimits     codexAccountRateLimit            `json:"rateLimits"`
		RateLimitsByID map[string]codexAccountRateLimit `json:"rateLimitsByLimitId"`
		ResetCredits   *AccountRateLimitResetCredits    `json:"rateLimitResetCredits"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return AccountUsage{}, fmt.Errorf("decode Codex account usage: %w", err)
	}
	usage := AccountUsage{
		Runtime: RuntimeCodex, Scope: AccountUsageScopeAccount, Source: "app-server",
		FetchedAt: r.now(), ResetCredits: response.ResetCredits,
	}
	dailyRaw, err := r.callAppServer(ctx, cwd, environment, "account/usage/read", nil)
	if err != nil {
		return AccountUsage{}, fmt.Errorf("read Codex daily usage: %w", err)
	}
	var activity struct {
		DailyUsage []AccountDailyUsage `json:"dailyUsageBuckets"`
		Summary    AccountUsageSummary `json:"summary"`
	}
	if err := json.Unmarshal(dailyRaw, &activity); err != nil {
		return AccountUsage{}, fmt.Errorf("decode Codex daily usage: %w", err)
	}
	usage.DailyUsage = activity.DailyUsage
	usage.Summary = activity.Summary
	sort.Slice(usage.DailyUsage, func(i, j int) bool {
		return usage.DailyUsage[i].StartDate < usage.DailyUsage[j].StartDate
	})
	if len(response.RateLimitsByID) == 0 {
		usage.RateLimits = append(usage.RateLimits, response.RateLimits.accountRateLimit())
		return usage, nil
	}
	keys := make([]string, 0, len(response.RateLimitsByID))
	for id := range response.RateLimitsByID {
		keys = append(keys, id)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i] == string(RuntimeCodex) || keys[j] == string(RuntimeCodex) {
			return keys[i] == string(RuntimeCodex)
		}
		return keys[i] < keys[j]
	})
	for _, id := range keys {
		limit := response.RateLimitsByID[id].accountRateLimit()
		if limit.ID == "" {
			limit.ID = id
		}
		usage.RateLimits = append(usage.RateLimits, limit)
	}
	return usage, nil
}

// codexAccountRateLimit keeps provider wire names at the adapter boundary;
// AccountRateLimit remains suitable for other harnesses and for the desktop
// binding instead of leaking app-server's limitId/limitName vocabulary.
type codexAccountRateLimit struct {
	ID                   string                  `json:"limitId"`
	Name                 string                  `json:"limitName"`
	PlanType             string                  `json:"planType"`
	Primary              *AccountRateLimitWindow `json:"primary"`
	Secondary            *AccountRateLimitWindow `json:"secondary"`
	Credits              *AccountCredits         `json:"credits"`
	IndividualLimit      *AccountSpendControl    `json:"individualLimit"`
	SpendControlReached  *bool                   `json:"spendControlReached"`
	RateLimitReachedType string                  `json:"rateLimitReachedType"`
}

func (l codexAccountRateLimit) accountRateLimit() AccountRateLimit {
	return AccountRateLimit{
		ID: l.ID, Name: l.Name, PlanType: l.PlanType,
		Primary: l.Primary, Secondary: l.Secondary, Credits: l.Credits,
		IndividualLimit: l.IndividualLimit, SpendControlReached: l.SpendControlReached,
		RateLimitReachedType: l.RateLimitReachedType,
	}
}

func decodeCodexSkills(raw json.RawMessage, _ string) ([]Skill, error) {
	var response struct {
		Data []struct {
			CWD    string `json:"cwd"`
			Skills []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				Path        string `json:"path"`
				Scope       string `json:"scope"`
				Enabled     bool   `json:"enabled"`
				Interface   *struct {
					DisplayName      string `json:"displayName"`
					ShortDescription string `json:"shortDescription"`
				} `json:"interface"`
			} `json:"skills"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, err
	}
	items := make([]Skill, 0)
	for _, group := range response.Data {
		for _, item := range group.Skills {
			if !item.Enabled || strings.TrimSpace(item.Name) == "" || strings.TrimSpace(item.Path) == "" {
				continue
			}
			skill := Skill{Name: item.Name, Description: item.Description, Path: item.Path, Scope: item.Scope}
			if item.Interface != nil {
				skill.DisplayName = item.Interface.DisplayName
				skill.ShortDescription = item.Interface.ShortDescription
			}
			items = append(items, skill)
		}
	}
	return items, nil
}

// InspectConfiguration reads Codex's effective configuration and model catalog
// through app-server without starting a thread or consuming model quota.
func (r *CodexRunner) InspectConfiguration(ctx context.Context, cwd string, environment []string) (CodexConfiguration, error) {
	cmd := exec.CommandContext(ctx, r.binary, "app-server", "--listen", "stdio://")
	configureProcessWindow(cmd)
	if cwd != "" {
		cmd.Dir = cwd
	}
	cmd.Env = environment
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return CodexConfiguration{}, fmt.Errorf("Codex app-server stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return CodexConfiguration{}, fmt.Errorf("Codex app-server stdout: %w", err)
	}
	var stderr lineCapture
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return CodexConfiguration{}, fmt.Errorf("start Codex app-server: %w", err)
	}
	defer stopCodexAppServer(cmd, stdin)

	encoder := json.NewEncoder(stdin)
	if err := encoder.Encode(map[string]any{
		"id": 1, "method": "initialize",
		"params": map[string]any{
			"clientInfo":   map[string]string{"name": "onecatch", "title": "OneCatch", "version": "0.1.0"},
			"capabilities": map[string]any{"experimentalApi": true, "requestAttestation": false},
		},
	}); err != nil {
		return CodexConfiguration{}, fmt.Errorf("initialize Codex app-server: %w", err)
	}

	var configuration CodexConfiguration
	var modelProvider, catalogPath string
	seenCursors := make(map[string]bool)
	gotConfig, gotModels := false, false
	scanner := newCodexLineReader(stdout)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		var envelope codexAppEnvelope
		if json.Unmarshal([]byte(line), &envelope) != nil {
			continue
		}
		if envelope.Method != "" && len(envelope.ID) > 0 {
			_ = respondUnsupportedCodexRequest(encoder, envelope)
			continue
		}
		switch responseID(envelope.ID) {
		case 1:
			if len(envelope.Error) > 0 {
				return CodexConfiguration{}, fmt.Errorf("initialize Codex app-server: %s", envelope.Error)
			}
			if err := encoder.Encode(map[string]any{"method": "initialized", "params": map[string]any{}}); err != nil {
				return CodexConfiguration{}, err
			}
			if err := encoder.Encode(map[string]any{"id": 2, "method": "config/read", "params": map[string]any{"includeLayers": false, "cwd": cwd}}); err != nil {
				return CodexConfiguration{}, err
			}
			if err := encoder.Encode(map[string]any{"id": 3, "method": "model/list", "params": map[string]any{"includeHidden": false}}); err != nil {
				return CodexConfiguration{}, err
			}
		case 2:
			if len(envelope.Error) > 0 {
				return CodexConfiguration{}, fmt.Errorf("read Codex configuration: %s", envelope.Error)
			}
			var response struct {
				Config struct {
					Model            string `json:"model"`
					ReasoningEffort  string `json:"model_reasoning_effort"`
					ServiceTier      string `json:"service_tier"`
					ModelProvider    string `json:"model_provider"`
					ModelCatalogJSON string `json:"model_catalog_json"`
				} `json:"config"`
			}
			if err := json.Unmarshal(envelope.Result, &response); err != nil {
				return CodexConfiguration{}, fmt.Errorf("decode Codex configuration: %w", err)
			}
			modelProvider, catalogPath = response.Config.ModelProvider, response.Config.ModelCatalogJSON
			configuration.Model = response.Config.Model
			configuration.ReasoningEffort = response.Config.ReasoningEffort
			configuration.ServiceTier = response.Config.ServiceTier
			gotConfig = true
		case 3:
			if len(envelope.Error) > 0 {
				return CodexConfiguration{}, fmt.Errorf("list Codex models: %s", envelope.Error)
			}
			var response struct {
				Data []struct {
					ID                     string `json:"id"`
					Model                  string `json:"model"`
					DisplayName            string `json:"displayName"`
					Description            string `json:"description"`
					DefaultReasoningEffort string `json:"defaultReasoningEffort"`
					SupportedEfforts       []struct {
						ReasoningEffort string `json:"reasoningEffort"`
					} `json:"supportedReasoningEfforts"`
					ServiceTiers       []CodexServiceTier `json:"serviceTiers"`
					DefaultServiceTier string             `json:"defaultServiceTier"`
					IsDefault          bool               `json:"isDefault"`
					ContextWindow      int                `json:"contextWindow"`
					MaxContextWindow   int                `json:"maxContextWindow"`
				} `json:"data"`
				NextCursor string `json:"nextCursor"`
			}
			if err := json.Unmarshal(envelope.Result, &response); err != nil {
				return CodexConfiguration{}, fmt.Errorf("decode Codex models: %w", err)
			}
			if configuration.Models == nil {
				configuration.Models = make([]CodexModelInfo, 0, len(response.Data))
			}
			for _, item := range response.Data {
				model := CodexModelInfo{ID: item.ID, Model: item.Model, DisplayName: item.DisplayName, Description: item.Description, DefaultReasoningEffort: item.DefaultReasoningEffort, ServiceTiers: item.ServiceTiers, DefaultServiceTier: item.DefaultServiceTier, IsDefault: item.IsDefault, ContextWindow: item.ContextWindow, MaxContextWindow: item.MaxContextWindow}
				for _, effort := range item.SupportedEfforts {
					model.ReasoningEfforts = append(model.ReasoningEfforts, effort.ReasoningEffort)
				}
				configuration.Models = append(configuration.Models, model)
			}
			if response.NextCursor != "" {
				if seenCursors[response.NextCursor] {
					return CodexConfiguration{}, fmt.Errorf("Codex model/list repeated cursor")
				}
				seenCursors[response.NextCursor] = true
				if err := encoder.Encode(map[string]any{"id": 3, "method": "model/list", "params": map[string]any{"includeHidden": false, "cursor": response.NextCursor}}); err != nil {
					return CodexConfiguration{}, err
				}
			} else {
				gotModels = true
			}
		}
		if gotConfig && gotModels {
			mergeCodexCatalog(&configuration, cwd, environment, modelProvider, catalogPath)
			return configuration, nil
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return CodexConfiguration{}, fmt.Errorf("read Codex app-server: %w", err)
	}
	if ctx.Err() != nil {
		return CodexConfiguration{}, ctx.Err()
	}
	return CodexConfiguration{}, fmt.Errorf("Codex app-server ended before configuration was available%s", stderr.tail())
}

func (r *CodexRunner) Run(ctx context.Context, req Request, sink Sink) (Result, error) {
	return r.runAppServer(ctx, req, sink)
}

type codexAppEnvelope struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

type codexAppParams struct {
	ThreadID   string       `json:"threadId"`
	TurnID     string       `json:"turnId"`
	ItemID     string       `json:"itemId"`
	Delta      string       `json:"delta"`
	Item       codexAppItem `json:"item"`
	Turn       codexAppTurn `json:"turn"`
	TokenUsage struct {
		Last  codexTokenUsageBreakdown `json:"last"`
		Total codexTokenUsageBreakdown `json:"total"`
		// ModelContextWindow is null for models whose window Codex does not
		// know, so it must stay a pointer: 0 and "unreported" are different
		// answers and only one of them may be drawn as a full gauge.
		ModelContextWindow *int `json:"modelContextWindow"`
	} `json:"tokenUsage"`
}

type codexTokenUsageBreakdown struct {
	InputTokens           int `json:"inputTokens"`
	CachedInputTokens     int `json:"cachedInputTokens"`
	OutputTokens          int `json:"outputTokens"`
	ReasoningOutputTokens int `json:"reasoningOutputTokens"`
	TotalTokens           int `json:"totalTokens"`
}

func (u codexTokenUsageBreakdown) empty() bool {
	return u.InputTokens == 0 && u.CachedInputTokens == 0 && u.OutputTokens == 0 && u.ReasoningOutputTokens == 0 && u.TotalTokens == 0
}

func (u codexTokenUsageBreakdown) usage() Usage {
	return Usage{InputTokens: u.InputTokens, CachedInputTokens: u.CachedInputTokens, OutputTokens: u.OutputTokens, ReasoningOutputTokens: u.ReasoningOutputTokens}
}

type codexAppTurn struct {
	ID     string          `json:"id"`
	Status string          `json:"status"`
	Error  json.RawMessage `json:"error"`
}

type codexAppItem struct {
	Path      string `json:"path"`
	SavedPath string `json:"savedPath"`
	FileID    string `json:"fileId"`

	ID               string                `json:"id"`
	Type             string                `json:"type"`
	Delivery         string                `json:"delivery"`
	Questions        []codexAsyncQuestion  `json:"questions"`
	Text             string                `json:"text"`
	Command          string                `json:"command"`
	Status           string                `json:"status"`
	AggregatedOutput *string               `json:"aggregatedOutput"`
	ExitCode         *int                  `json:"exitCode"`
	Arguments        json.RawMessage       `json:"arguments"`
	Result           json.RawMessage       `json:"result"`
	ContentItems     json.RawMessage       `json:"contentItems"`
	Success          *bool                 `json:"success"`
	Error            json.RawMessage       `json:"error"`
	Server           string                `json:"server"`
	Tool             string                `json:"tool"`
	Content          []string              `json:"content"`
	Summary          []string              `json:"summary"`
	Changes          []appServerFileChange `json:"changes"`
}

// appServerFileChange is one entry of a Codex or TRAE app-server fileChange
// item. Both protocols send the same shape.
type appServerFileChange struct {
	Path string `json:"path"`
	Kind struct {
		Type     string `json:"type"`
		MovePath string `json:"move_path"`
	} `json:"kind"`
	Diff string `json:"diff"`
}

func appServerFileChanges(changes []appServerFileChange) []FileChange {
	out := make([]FileChange, 0, len(changes))
	for _, change := range changes {
		if change.Path != "" {
			out = append(out, NewFileChange(change.Path, change.Kind.Type, change.Kind.MovePath, change.Diff))
		}
	}
	return out
}

type codexAppState struct {
	workspace      string
	remote         bool
	final          string
	sessionID      string
	usage          Usage
	context        ContextUsage
	usageEmitted   bool
	completed      bool
	failed         bool
	messageOpen    map[string]bool
	reasoningOpen  map[string]bool
	fileChangeOpen map[string]bool
	toolOpen       map[string]bool
	toolCalls      map[string]string
	toolVersions   map[string]uint64
}

func newCodexAppState() *codexAppState {
	return &codexAppState{
		messageOpen:    make(map[string]bool),
		reasoningOpen:  make(map[string]bool),
		fileChangeOpen: make(map[string]bool),
		toolOpen:       make(map[string]bool),
		toolCalls:      make(map[string]string),
		toolVersions:   make(map[string]uint64),
	}
}

func (r *CodexRunner) runAppServer(ctx context.Context, req Request, sink Sink) (Result, error) {
	if sink == nil {
		sink = func(Event) {}
	}
	commandArgs := []string{"app-server", "--listen", "stdio://"}
	if req.ServiceTier == "fast" {
		commandArgs = append(commandArgs, "-c", "features.fast_mode=true")
	}
	if req.MaxContextWindow {
		inspectCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		cwd := req.Workspace
		if req.Remote != nil {
			cwd, _ = os.UserHomeDir()
		}
		configuration, err := r.InspectConfiguration(inspectCtx, cwd, req.Environment)
		cancel()
		if err != nil {
			return Result{}, fmt.Errorf("read Codex model context window: %w", err)
		}
		if override, ok := codexMaxContextWindowOverride(configuration, req.Model); ok {
			commandArgs = append(commandArgs, "-c", override)
		}
	}
	environment := req.Environment
	if req.Remote != nil {
		var err error
		req, err = prepareRemoteRequest(req)
		if err != nil {
			return Result{}, err
		}
		remote, err := setupRemoteCodex(req)
		if err != nil {
			return Result{}, err
		}
		defer remote.cleanup()
		commandArgs = append(commandArgs, remote.args...)
		environment = mergeEnvironment(environment, remote.env)
	}

	// Workflow turns have a durable run ID and may be resumed later. Keep that
	// thread's app-server alive so the next message does not pay the CLI,
	// plugin, Skill and (for remote runs) SSH/SFTP cold-start cost again. The
	// process key includes the remote target and sandbox because the delegated
	// environment freezes both when its exec-server starts.
	cacheable := req.RunID != "" && !req.Ephemeral
	processKey := codexAppProcessKey(req, commandArgs, environment)
	if cacheable && strings.TrimSpace(req.ResumeSessionID) != "" {
		if process := r.takeSession(strings.TrimSpace(req.ResumeSessionID), processKey); process != nil {
			result, err := r.runCodexTurn(ctx, process, req, sink, true)
			if err == nil && result.Succeeded {
				r.keepSession(result.SessionID, process)
				return result, nil
			}
			r.discardProcess(process)
			process.stop()
			return result, err
		}
	}

	process, err := r.startCodexAppProcess(req, commandArgs, environment, processKey)
	if err != nil {
		return Result{}, err
	}
	keepAlive := false
	defer func() {
		if !keepAlive {
			process.stop()
		}
	}()
	result, err := r.runCodexTurn(ctx, process, req, sink, false)
	if err == nil && result.Succeeded && cacheable && result.SessionID != "" {
		keepAlive = true
		r.keepSession(result.SessionID, process)
	}
	return result, err
}

func (r *CodexRunner) startCodexAppProcess(req Request, commandArgs, environment []string, processKey string) (*codexAppProcess, error) {
	cmd := exec.Command(r.binary, commandArgs...)
	configureProcessWindow(cmd)
	cmd.Dir = req.Workspace
	cmd.Env = environment
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("Codex app-server stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("Codex app-server stdout: %w", err)
	}
	stderr := &lineCapture{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start Codex app-server: %w", err)
	}
	scanner := newCodexLineReader(stdout)
	return &codexAppProcess{
		cmd: cmd, stdin: stdin, encoder: json.NewEncoder(stdin), scanner: scanner,
		stderr: stderr, key: processKey, waitDone: make(chan struct{}),
	}, nil
}

func (r *CodexRunner) runCodexTurn(ctx context.Context, process *codexAppProcess, req Request, sink Sink, warm bool) (Result, error) {
	process.mu.Lock()
	defer process.mu.Unlock()
	reads := process.readLines()

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			process.stopWithGrace(req.InterruptGrace)
		case <-done:
		}
	}()
	defer close(done)

	state := newCodexAppState()
	state.workspace, state.remote = req.Workspace, req.Remote != nil
	initialized := warm
	threadStarted := warm
	turnStarted := false
	forked := false
	activeTurnID := ""
	if warm {
		state.sessionID = process.threadID
		sink(Event{Kind: KindStarted, Text: process.threadID, At: r.now()})
		if err := sendCodexTurnStart(process.encoder, req, process.threadID, process.skills); err != nil {
			return Result{}, err
		}
	} else if err := process.encoder.Encode(map[string]any{
		"id": 1, "method": "initialize",
		"params": map[string]any{
			"clientInfo":   map[string]string{"name": "onecatch", "title": "OneCatch", "version": "0.1.0"},
			"capabilities": map[string]any{"experimentalApi": true, "requestAttestation": false},
		},
	}); err != nil {
		return Result{}, fmt.Errorf("initialize Codex app-server: %w", err)
	}

	questions := newCodexQuestions(ctx, req, process.encoder, sink, r.now)
	defer questions.close()
	var readErr error
readLoop:
	for {
		var line string
		select {
		case <-ctx.Done():
			return state.result(), ctx.Err()
		case answer := <-questions.answers:
			if err := questions.answer(answer); err != nil {
				return state.result(), err
			}
			continue
		case read, ok := <-reads:
			if !ok {
				break readLoop
			}
			if read.err != nil {
				readErr = read.err
				break readLoop
			}
			line = read.line
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		var envelope codexAppEnvelope
		if err := json.Unmarshal([]byte(line), &envelope); err != nil {
			sink(Event{Kind: KindReasoning, Text: strings.TrimSpace(line), Raw: line, At: r.now()})
			continue
		}
		if questions.ack(envelope) {
			continue
		}
		if envelope.Method != "" && len(envelope.ID) > 0 {
			if envelope.Method == "item/tool/requestUserInput" {
				if err := questions.request(envelope, state.sessionID, activeTurnID, line); err != nil {
					return state.result(), err
				}
				continue
			}
			if err := r.handleCodexApproval(ctx, process.encoder, envelope, req, state.sessionID, activeTurnID, line, sink); err != nil {
				return state.result(), err
			}
			continue
		}
		if responseID(envelope.ID) == 1 {
			if len(envelope.Error) > 0 {
				return Result{}, fmt.Errorf("initialize Codex app-server: %s", envelope.Error)
			}
			initialized = true
			if err := process.encoder.Encode(map[string]any{"method": "initialized", "params": map[string]any{}}); err != nil {
				return Result{}, err
			}
		}
		if id := responseID(envelope.ID); id == 1 || id == codexProjectListID || id == codexProjectImportID {
			pending, err := codexProjectStep(process.encoder, &req, envelope)
			if err != nil {
				return Result{}, err
			}
			if pending {
				continue
			}
			params := map[string]any{"cwds": []string{req.Workspace}, "forceReload": true}
			if err := process.encoder.Encode(map[string]any{"id": 2, "method": "skills/list", "params": params}); err != nil {
				return Result{}, err
			}
			continue
		}
		if responseID(envelope.ID) == 2 {
			// Skill discovery enriches explicit `$name` inputs but must not stop a
			// normal text turn if an older app-server cannot list Skills.
			if len(envelope.Error) == 0 {
				if skills, err := decodeCodexSkills(envelope.Result, req.Workspace); err == nil {
					process.skills = skills
				}
			}
			if err := sendCodexThreadStart(process.encoder, req); err != nil {
				return Result{}, err
			}
			continue
		}
		if responseID(envelope.ID) == 3 {
			if len(envelope.Error) > 0 {
				// Another client can keep the writer lease even between turns.
				// Branch its stored history instead of stealing the lease or
				// discarding the conversation. Only retry this specific failure.
				if !forked && req.ResumeSessionID != "" && codexActiveWriterError(envelope.Error) {
					forked = true
					sink(Event{Kind: KindReasoning, Text: "Codex 会话被其他客户端占用，正在从已有历史创建分支继续对话。", At: r.now()})
					if err := sendCodexThreadRequest(process.encoder, req, "thread/fork"); err != nil {
						return Result{}, err
					}
					continue
				}
				if forked {
					return Result{}, fmt.Errorf("fork occupied Codex thread: %s", envelope.Error)
				}
				return Result{}, fmt.Errorf("start Codex thread: %s", envelope.Error)
			}
			var response struct {
				Thread struct {
					ID string `json:"id"`
				} `json:"thread"`
			}
			if err := json.Unmarshal(envelope.Result, &response); err != nil {
				return Result{}, fmt.Errorf("decode Codex thread response: %w", err)
			}
			if response.Thread.ID == "" {
				return Result{}, errors.New("decode Codex thread response: missing thread id")
			}
			threadStarted = true
			state.sessionID = response.Thread.ID
			process.threadID = response.Thread.ID
			sink(Event{Kind: KindStarted, Text: response.Thread.ID, Raw: line, At: r.now()})
			if req.ResumeSessionID == "" && !req.Ephemeral && strings.TrimSpace(req.ThreadTitle) != "" {
				_ = sendCodexThreadNameSet(process.encoder, response.Thread.ID, req.ThreadTitle)
			}
			if err := sendCodexTurnStart(process.encoder, req, response.Thread.ID, process.skills); err != nil {
				return Result{}, err
			}
			continue
		}
		if responseID(envelope.ID) == 5 {
			// thread/name/set is best-effort metadata for native Codex clients.
			continue
		}
		if responseID(envelope.ID) == 4 {
			if len(envelope.Error) > 0 {
				return state.result(), fmt.Errorf("start Codex turn: %s", envelope.Error)
			}
			var response struct {
				Turn struct {
					ID string `json:"id"`
				} `json:"turn"`
			}
			_ = json.Unmarshal(envelope.Result, &response)
			activeTurnID = response.Turn.ID
			turnStarted = true
			continue
		}
		if envelope.Method != "" {
			if !turnStarted || !codexNotificationMatches(envelope.Params, state.sessionID, activeTurnID) {
				continue
			}
			state.handleNotification(envelope.Method, envelope.Params, line, r.now(), sink)
			questions.notification(envelope, state.sessionID, activeTurnID, line)
			if state.completed || state.failed {
				break
			}
		}
	}
	if readErr != nil && ctx.Err() == nil {
		return state.result(), fmt.Errorf("read Codex app-server: %w", readErr)
	}
	if !state.completed && !state.failed {
		// The scanner reached EOF rather than stopping after a terminal turn
		// notification. Wait joins exec.Cmd's stderr-copy goroutine. Without
		// this, a fast process can close stdout and reach the error path before
		// its stderr tail has been copied, intermittently hiding the only useful
		// failure message. A healthy warm process must never be waited here.
		<-process.startWait()
	}
	if ctx.Err() != nil {
		return state.result(), ctx.Err()
	}
	if !initialized || !threadStarted {
		return Result{}, fmt.Errorf("Codex app-server ended before thread started%s", process.stderr.tail())
	}
	if !state.completed && !state.failed {
		return state.result(), fmt.Errorf("Codex app-server ended before turn completion%s", process.stderr.tail())
	}
	return state.result(), nil
}

func sendCodexThreadStart(encoder *json.Encoder, req Request) error {
	method := "thread/start"
	if req.ResumeSessionID != "" {
		method = "thread/resume"
	}
	return sendCodexThreadRequest(encoder, req, method)
}

func codexActiveWriterError(raw json.RawMessage) bool {
	var rpcError struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	return json.Unmarshal(raw, &rpcError) == nil && rpcError.Code == -32600 &&
		strings.Contains(rpcError.Message, "already has an active writer")
}

func sendCodexThreadRequest(encoder *json.Encoder, req Request, method string) error {
	cwd := strings.TrimSpace(req.Workspace)
	if cwd != "" {
		cwd = filepath.Clean(cwd)
	}
	params := map[string]any{"cwd": cwd, "approvalPolicy": codexApprovalPolicy(req), "sandbox": codexSandbox(req.Sandbox)}
	if method == "thread/start" && req.codexProjectID != "" {
		params["projectId"] = req.codexProjectID
	}
	if req.Ephemeral && method == "thread/start" {
		params["ephemeral"] = true
	}
	if req.Remote != nil {
		params["developerInstructions"] = remoteCodexGuidance
	}
	if req.ResumeSessionID != "" {
		params["threadId"] = req.ResumeSessionID
		// Codex restores its context internally; OneCatch already stores the
		// conversation events and only needs the thread identity here.
		params["excludeTurns"] = true
	}
	if req.Model != "" {
		params["model"] = req.Model
	}
	if req.ServiceTier != "" {
		if req.ServiceTier == "standard" {
			params["serviceTier"] = nil
		} else {
			params["serviceTier"] = req.ServiceTier
		}
	}
	return encoder.Encode(map[string]any{"id": 3, "method": method, "params": params})
}

func sendCodexThreadNameSet(encoder *json.Encoder, threadID, title string) error {
	name := strings.Join(strings.Fields(strings.TrimSpace(title)), " ")
	if threadID == "" || name == "" {
		return nil
	}
	if runes := []rune(name); len(runes) > 120 {
		name = string(runes[:120])
	}
	return encoder.Encode(map[string]any{
		"id":     5,
		"method": "thread/name/set",
		"params": map[string]any{"threadId": threadID, "name": name},
	})
}

func sendCodexTurnStart(encoder *json.Encoder, req Request, threadID string, skills []Skill) error {
	input := []map[string]string{{"type": "text", "text": req.Prompt}}
	for _, path := range req.LocalImages {
		input = append(input, map[string]string{"type": "localImage", "path": path})
	}
	for _, skill := range referencedSkills(req.Prompt, skills) {
		input = append(input, map[string]string{"type": "skill", "name": skill.Name, "path": skill.Path})
	}
	turnParams := map[string]any{"threadId": threadID, "input": input}
	if req.Model != "" {
		turnParams["model"] = req.Model
	}
	if req.ReasoningEffort != "" {
		turnParams["effort"] = req.ReasoningEffort
	}
	if req.ServiceTier != "" {
		if req.ServiceTier == "standard" {
			turnParams["serviceTier"] = nil
		} else {
			turnParams["serviceTier"] = req.ServiceTier
		}
	}
	return encoder.Encode(map[string]any{"id": 4, "method": "turn/start", "params": turnParams})
}

func codexNotificationMatches(raw json.RawMessage, threadID, turnID string) bool {
	var ids struct {
		ThreadID string `json:"threadId"`
		TurnID   string `json:"turnId"`
	}
	if json.Unmarshal(raw, &ids) != nil {
		return true
	}
	if ids.ThreadID != "" && threadID != "" && ids.ThreadID != threadID {
		return false
	}
	return ids.TurnID == "" || turnID == "" || ids.TurnID == turnID
}

func codexAppProcessKey(req Request, args, environment []string) string {
	hash := sha256.New()
	values := append(append([]string{req.Workspace}, args...), environment...)
	// Warm turns skip thread/resume, where the sandbox and approval policy are
	// set. A changed permission level must therefore reopen the durable thread.
	values = append(values, "sandbox:"+codexSandbox(req.Sandbox), "approval:"+codexApprovalPolicy(req))
	if req.Remote != nil {
		remote, _ := json.Marshal(req.Remote)
		values = append(values, "remote:"+string(remote))
	}
	for _, value := range values {
		_, _ = io.WriteString(hash, value)
		_, _ = hash.Write([]byte{0})
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

func (r *CodexRunner) takeSession(sessionID, key string) *codexAppProcess {
	r.sessionsMu.Lock()
	defer r.sessionsMu.Unlock()
	process := r.sessions[sessionID]
	if process == nil {
		return nil
	}
	if process.idleTimer != nil {
		process.idleTimer.Stop()
		process.idleTimer = nil
	}
	// While a turn is using the process it is not idle and must not remain
	// reachable by the timer callback or a second resume call.
	delete(r.sessions, sessionID)
	if process.key != key {
		// A changed configuration needs a fresh process, but the old one still
		// owns the thread's writer lease. Wait for it to exit before resuming.
		process.stop()
		return nil
	}
	return process
}

func (r *CodexRunner) keepSession(sessionID string, process *codexAppProcess) {
	if sessionID == "" {
		return
	}
	r.sessionsMu.Lock()
	if r.closed {
		r.sessionsMu.Unlock()
		// A settings change can retire this runner during an active turn.
		// Join its process before returning so the next turn can resume safely.
		process.stop()
		return
	}
	if previous := r.sessions[sessionID]; previous != nil && previous != process {
		go previous.stop()
	}
	r.sessions[sessionID] = process
	if process.idleTimer != nil {
		process.idleTimer.Stop()
	}
	process.idleTimer = time.AfterFunc(codexAppServerIdleTimeout, func() {
		r.sessionsMu.Lock()
		shouldStop := false
		if r.sessions[sessionID] == process {
			delete(r.sessions, sessionID)
			shouldStop = true
		}
		r.sessionsMu.Unlock()
		if shouldStop {
			process.stop()
		}
	})
	r.sessionsMu.Unlock()
}

func (r *CodexRunner) discardProcess(process *codexAppProcess) {
	r.sessionsMu.Lock()
	for sessionID, candidate := range r.sessions {
		if candidate == process {
			delete(r.sessions, sessionID)
		}
	}
	if process.idleTimer != nil {
		process.idleTimer.Stop()
		process.idleTimer = nil
	}
	r.sessionsMu.Unlock()
}

// Close retires the runner and stops warm app-server processes. Active turns
// finish normally but release their processes instead of caching them again.
// The idle timeout also bounds callers that do not own the runner lifecycle.
func (r *CodexRunner) Close() error {
	r.sessionsMu.Lock()
	r.closed = true
	processes := make([]*codexAppProcess, 0, len(r.sessions))
	for _, process := range r.sessions {
		if process.idleTimer != nil {
			process.idleTimer.Stop()
		}
		processes = append(processes, process)
	}
	r.sessions = make(map[string]*codexAppProcess)
	r.sessionsMu.Unlock()
	for _, process := range processes {
		process.stop()
	}
	return nil
}

func (p *codexAppProcess) stop() {
	p.stopWithGrace(2 * time.Second)
}

func (p *codexAppProcess) stopWithGrace(grace time.Duration) {
	p.stopOnce.Do(func() {
		p.readLines()
		close(p.readStop)
		if p.stopRemote != nil {
			p.stopRemote()
			return
		}
		if grace <= 0 {
			grace = 2 * time.Second
		}
		if p.cmd.Process != nil {
			_ = p.cmd.Process.Signal(os.Interrupt)
		}
		_ = p.stdin.Close()
		done := p.startWait()
		select {
		case <-done:
		case <-time.After(grace):
			if p.cmd.Process != nil {
				_ = p.cmd.Process.Kill()
			}
			<-done
		}
	})
}

func (p *codexAppProcess) startWait() <-chan struct{} {
	p.waitOnce.Do(func() {
		go func() {
			if p.cmd != nil {
				_ = p.cmd.Wait()
			}
			close(p.waitDone)
		}()
	})
	return p.waitDone
}

func stopCodexAppServer(cmd *exec.Cmd, stdin io.Closer) {
	_ = stdin.Close()
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
	}
}

func responseID(raw json.RawMessage) int {
	var id int
	_ = json.Unmarshal(raw, &id)
	return id
}

func respondUnsupportedCodexRequest(encoder *json.Encoder, envelope codexAppEnvelope) error {
	return encoder.Encode(map[string]any{
		"id":    envelope.ID,
		"error": map[string]any{"code": -32601, "message": "Unsupported Codex app-server request: " + envelope.Method},
	})
}

func (s *codexAppState) handleNotification(method string, raw json.RawMessage, line string, at time.Time, sink Sink) {
	var params codexAppParams
	if json.Unmarshal(raw, &params) != nil {
		return
	}
	switch method {
	case "item/started":
		s.handleItemStarted(params.Item, line, at, sink)
	case "item/agentMessage/delta":
		id := codexStreamID("message", params.ItemID)
		if !s.messageOpen[params.ItemID] {
			s.messageOpen[params.ItemID] = true
			sink(Event{Kind: KindMessage, StreamID: id, Phase: StreamStart, Raw: line, At: at})
		}
		if params.Delta != "" {
			sink(Event{Kind: KindMessage, StreamID: id, Phase: StreamDelta, Text: params.Delta, Raw: line, At: at})
		}
	case "item/reasoning/textDelta", "item/reasoning/summaryTextDelta":
		id := codexStreamID("reasoning", params.ItemID)
		if !s.reasoningOpen[params.ItemID] {
			s.reasoningOpen[params.ItemID] = true
			sink(Event{Kind: KindReasoning, StreamID: id, Phase: StreamStart, Raw: line, At: at})
		}
		if params.Delta != "" {
			sink(Event{Kind: KindReasoning, StreamID: id, Phase: StreamDelta, Text: params.Delta, Raw: line, At: at})
		}
	case "item/commandExecution/outputDelta":
		id := codexStreamID("tool-output", params.ItemID)
		if !s.toolOpen[params.ItemID] {
			s.toolOpen[params.ItemID] = true
			sink(Event{Kind: KindToolResult, StreamID: id, Phase: StreamStart, Raw: line, At: at})
		}
		if params.Delta != "" {
			sink(Event{Kind: KindToolResult, StreamID: id, Phase: StreamDelta, Text: params.Delta, Raw: line, At: at})
		}
	case "item/completed":
		s.handleItemCompleted(params.Item, line, at, sink)
	case "thread/compacted":
		// Deprecated app-server versions emitted a notification instead of the
		// canonical contextCompaction item used by current v2 clients.
		sink(Event{Kind: KindContextCompaction, Raw: line, At: at})
	case "thread/tokenUsage/updated":
		// `total` includes earlier turns of a resumed thread. SessionUsage
		// counts it once per thread. `last` covers only one model call.
		breakdown := params.TokenUsage.Total
		if breakdown.empty() {
			breakdown = params.TokenUsage.Last
		}
		s.usage = breakdown.usage()
		// Match Codex's own context indicator. `total` accumulates usage across
		// model calls, while `last.totalTokens` is the latest active context size
		// used by Codex's percent-of-context-window calculation.
		if params.TokenUsage.ModelContextWindow != nil {
			s.context.Window = *params.TokenUsage.ModelContextWindow
		}
		if !params.TokenUsage.Last.empty() {
			s.context.Tokens = params.TokenUsage.Last.TotalTokens
			// totalTokens is required by the current app-server protocol. Keep the
			// input-only fallback for older Codex builds that did not send it.
			if s.context.Tokens == 0 {
				s.context.Tokens = params.TokenUsage.Last.InputTokens
			}
		}
		usage := s.usage
		context := s.context
		s.usageEmitted = true
		sink(Event{Kind: KindUsage, Usage: &usage, Context: &context, Raw: line, At: at})
	case "turn/completed":
		s.completed = params.Turn.Status == "completed"
		s.failed = params.Turn.Status == "failed" || params.Turn.Status == "interrupted"
		if s.failed {
			sink(Event{Kind: KindError, Text: codexRawText(params.Turn.Error), Raw: line, At: at})
		} else if !s.usageEmitted {
			// Older app-server versions may only make usage available at the end.
			usage := s.usage
			sink(Event{Kind: KindUsage, Usage: &usage, Raw: line, At: at})
		}
	case "error":
		s.failed = true
		sink(Event{Kind: KindError, Text: string(raw), Raw: line, At: at})
	}
}

func (s *codexAppState) handleItemStarted(item codexAppItem, line string, at time.Time, sink Sink) {
	switch item.Type {
	case "agentMessage":
		id := codexStreamID("message", item.ID)
		s.messageOpen[item.ID] = true
		sink(Event{Kind: KindMessage, StreamID: id, Phase: StreamStart, Raw: line, At: at})
	case "reasoning":
		id := codexStreamID("reasoning", item.ID)
		s.reasoningOpen[item.ID] = true
		sink(Event{Kind: KindReasoning, StreamID: id, Phase: StreamStart, Raw: line, At: at})
	case "commandExecution":
		s.emitToolCall(item, item.Command, line, at, sink)
	case "fileChange":
		if item.ID != "" {
			changes := appServerFileChanges(item.Changes)
			text := FileChangePaths(changes)
			if text == "" {
				text = "修改文件"
			}
			s.fileChangeOpen[item.ID] = true
			sink(Event{
				Kind:        KindFileChange,
				StreamID:    codexStreamID("file-change", item.ID),
				Phase:       StreamSnapshot,
				Revision:    1,
				Text:        text,
				FileChanges: changes,
				Raw:         line,
				At:          at,
			})
		}
	case "mcpToolCall", "dynamicToolCall":
		s.emitToolCall(item, codexAppToolText(item), line, at, sink)
	}
}

func (s *codexAppState) handleItemCompleted(item codexAppItem, line string, at time.Time, sink Sink) {
	switch item.Type {
	case "imageGeneration", "imageView":
		s.emitCodexImage(item, at, sink)
	case "agentMessage":
		s.final = item.Text
		if s.messageOpen[item.ID] {
			sink(Event{Kind: KindMessage, StreamID: codexStreamID("message", item.ID), Phase: StreamEnd, Text: item.Text, Raw: line, At: at})
			delete(s.messageOpen, item.ID)
		} else if strings.TrimSpace(item.Text) != "" {
			sink(Event{Kind: KindMessage, Text: item.Text, Raw: line, At: at})
		}
	case "reasoning":
		text := strings.Join(item.Summary, "\n")
		if text == "" {
			text = strings.Join(item.Content, "\n")
		}
		if s.reasoningOpen[item.ID] {
			sink(Event{Kind: KindReasoning, StreamID: codexStreamID("reasoning", item.ID), Phase: StreamEnd, Text: text, Raw: line, At: at})
			delete(s.reasoningOpen, item.ID)
		} else if strings.TrimSpace(text) != "" {
			sink(Event{Kind: KindReasoning, Text: text, Raw: line, At: at})
		}
	case "commandExecution":
		s.emitToolCall(item, item.Command, line, at, sink)
		output := ""
		if item.AggregatedOutput != nil {
			output = *item.AggregatedOutput
		}
		result := commandResult(item.Status, item.ExitCode, output)
		result.StreamID, result.Raw, result.At = codexToolID(item.ID), line, at
		if s.toolOpen[item.ID] {
			result.Phase = StreamEnd
			delete(s.toolOpen, item.ID)
		}
		sink(result)
	case "fileChange":
		changes := appServerFileChanges(item.Changes)
		ev := Event{Kind: KindFileChange, Text: FileChangePaths(changes), FileChanges: changes, Failed: item.Status == "failed", Raw: line, At: at}
		if s.fileChangeOpen[item.ID] {
			ev.StreamID = codexStreamID("file-change", item.ID)
			ev.Phase = StreamEnd
			ev.Revision = 2
			delete(s.fileChangeOpen, item.ID)
		}
		sink(ev)
	case "contextCompaction":
		sink(Event{Kind: KindContextCompaction, Raw: line, At: at})
	case "mcpToolCall", "dynamicToolCall":
		text, images := codexToolImages(item)
		if len(images) > 0 {
			// Do not persist a second copy of base64 data in raw tool events.
			line = ""
		}
		if len(item.Arguments) > 0 || s.toolCalls[item.ID] == "" {
			s.emitToolCall(item, codexAppToolText(item), line, at, sink)
		}
		if text == "" {
			text = codexToolResultText(item.Result)
		}
		if text == "" {
			text = traeContentText(item.ContentItems)
		}
		if text == "" {
			text = codexRawText(item.Error)
		}
		failed := item.Status == "failed" || item.Status == "declined" || (item.Success != nil && !*item.Success)
		sink(Event{Kind: KindToolResult, StreamID: codexToolID(item.ID), Text: text, Failed: failed, Raw: line, At: at})
		for _, image := range images {
			path, err := cacheAgentImage(image)
			if err != nil {
				sink(Event{Kind: KindToolResult, Failed: true, Text: err.Error(), At: at})
				continue
			}
			emitAgentImagePath(path, "工具返回的图片", at, sink)
		}
	}
}

func codexStreamID(kind, itemID string) string { return "codex-" + kind + "-" + itemID }

// Keep the existing output stream identity for compatibility. Event kind
// distinguishes the call from its output in live and durable transcripts.
func codexToolID(itemID string) string {
	if itemID == "" {
		return ""
	}
	return codexStreamID("tool-output", itemID)
}

func (s *codexAppState) emitToolCall(item codexAppItem, text, line string, at time.Time, sink Sink) {
	if text == "" || (s.toolCalls[item.ID] == text && item.ID != "") {
		return
	}
	if item.ID != "" {
		s.toolCalls[item.ID] = text
		s.toolVersions[item.ID]++
	}
	sink(Event{Kind: KindToolUse, StreamID: codexToolID(item.ID), Revision: s.toolVersions[item.ID], Text: text, Raw: line, At: at})
}

func codexToolResultText(raw json.RawMessage) string {
	var result struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &result) == nil && len(result.Content) > 0 {
		if text := traeContentText(result.Content); text != "" {
			return text
		}
	}
	return codexRawText(raw)
}

func codexAppToolText(item codexAppItem) string {
	name := item.Tool
	if item.Server != "" {
		name = item.Server + "." + name
	}
	if name == "" {
		name = "tool"
	}
	args := codexRawText(item.Arguments)
	if args == "" {
		return name
	}
	return name + " " + args
}

func codexRawText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var value struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &value) == nil && value.Message != "" {
		return value.Message
	}
	return strings.TrimSpace(string(raw))
}

func (s *codexAppState) result() Result {
	return Result{FinalMessage: s.final, Usage: s.usage, Context: s.context, SessionID: s.sessionID, Succeeded: s.completed && !s.failed}
}

// codexSandbox maps the engine's sandbox vocabulary onto codex's flag values.
func codexSandbox(s Sandbox) string {
	switch s {
	case SandboxReadOnly:
		return "read-only"
	case SandboxFull:
		return "danger-full-access"
	default:
		return "workspace-write"
	}
}
