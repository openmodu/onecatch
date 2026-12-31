package desktop

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	domainharnesses "github.com/openmodu/onecatch/internal/domain/harnesses"
	domainsettings "github.com/openmodu/onecatch/internal/domain/settings"
	"github.com/openmodu/onecatch/internal/service/nooproutines"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"github.com/openmodu/onecatch/pkg/localfile"
)

type RuntimeConfig struct {
	// Binaries holds each harness's configured executable by runtime id. A map
	// rather than one field per harness, so a new harness needs no edit here or
	// at the sites that read it.
	Binaries        map[string]string `json:"binaries,omitempty"`
	ModuIntegration string            `json:"moduIntegration,omitempty"`
	ModuConfigPath  string            `json:"moduConfigPath,omitempty"`
	ModuAgentDir    string            `json:"moduAgentDir,omitempty"`
}

// Binary returns the configured executable for a runtime, or empty to let the
// adapter fall back to the harness's catalogued command.
func (c RuntimeConfig) Binary(id string) string { return c.Binaries[id] }

type RuntimeConfigInput struct {
	Runtime string `json:"runtime"`
	Binary  string `json:"binary"`
}

// RuntimeInfo is one harness as the UI sees it: the catalog's facts about what
// the harness is and can do, plus this machine's probe result.
//
// The capability fields exist so the desktop does not keep a second copy of the
// catalog. Without them the UI has to hardcode which harnesses have a reasoning
// control, which offer a provider, and what each one's command is called — and
// that copy drifts from the backend's the moment a harness is added.
type RuntimeInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Enabled   bool   `json:"enabled"`
	// RemoteFSEnabled is the user's switch; SupportsRemoteFS is the immutable
	// adapter capability. Both must be true before a remote workspace can offer
	// this harness.
	RemoteFSEnabled  bool      `json:"remoteFsEnabled"`
	SupportsRemoteFS bool      `json:"supportsRemoteFs"`
	Version          string    `json:"version,omitempty"`
	CheckedAt        time.Time `json:"checkedAt"`

	// Command is the harness's default executable, shown as the binary-path
	// placeholder.
	Command string `json:"command"`
	// Efforts is the reasoning-effort vocabulary; empty hides the control.
	Efforts []string `json:"efforts,omitempty"`
	// Providers is the provider vocabulary; empty hides the control.
	Providers []string `json:"providers,omitempty"`
	// ServiceTiers reports whether to offer the speed control.
	ServiceTiers bool `json:"serviceTiers,omitempty"`
	// Integrations lists the selectable integrations; one entry means the
	// choice is not worth showing.
	Integrations []string `json:"integrations,omitempty"`
	// EnvironmentHint is the placeholder for the environment allowlist.
	EnvironmentHint string `json:"environmentHint,omitempty"`
	// CanResume reports whether a finished run of this harness can continue.
	CanResume bool `json:"canResume"`
}

// RuntimeRegistry is a hot-swappable Engine. The orchestrator keeps this
// pointer while users update local CLI paths from the desktop application.
type RuntimeRegistry struct {
	mu                 sync.RWMutex
	probeMu            sync.Mutex
	config             RuntimeConfig
	settings           map[string]domainsettings.RuntimeSettings
	statusCache        map[string]runtimeStatusCacheEntry
	statusPath         string
	dataRoot           string
	statusRefreshing   bool
	interruptGrace     time.Duration
	engine             *agentrun.Engine
	permissionMu       sync.Mutex
	pendingPermissions map[string]*pendingPermission
	userInputMu        sync.Mutex
	pendingUserInputs  map[string]*pendingUserInput
	changedMu          sync.RWMutex
	changed            func([]RuntimeInfo)
}

// ListSkills uses the same long-lived runner instance as task execution. This
// lets runtimes such as Claude merge their filesystem preflight with metadata
// learned from a real session's initialization event.
func (r *RuntimeRegistry) ListSkills(ctx context.Context, runtime agentrun.Runtime, cwd string, environment []string) ([]agentrun.Skill, error) {
	r.mu.RLock()
	engine := r.engine
	r.mu.RUnlock()
	if engine == nil {
		return nil, fmt.Errorf("runtime engine is not configured")
	}
	return engine.ListSkills(ctx, runtime, cwd, environment)
}

type pendingPermission struct {
	runID     string
	stepRunID string
	request   agentrun.PermissionRequest
	response  chan agentrun.PermissionDecision
}

type pendingUserInput struct {
	runID     string
	stepRunID string
	request   agentrun.UserInputRequest
	response  chan agentrun.UserInputResponse
	ctx       context.Context
	answered  bool
	closed    chan struct{}
	closeOnce sync.Once
}

const runtimeStatusCacheTTL = 5 * time.Minute

// runtimeStatusFile persists the last probe result across restarts. Probing
// spawns `<binary> --version` per runtime — hundreds of milliseconds of process
// startup for the Node-based CLIs — and the in-memory cache alone means every
// cold launch pays it again before the runtime list can be shown.
const runtimeStatusFile = "runtime-status.json"

type runtimeStatusCacheEntry struct {
	Configured string      `json:"configured"`
	Info       RuntimeInfo `json:"info"`
}

type runtimeStatusSnapshot struct {
	Version int                                `json:"version"`
	Entries map[string]runtimeStatusCacheEntry `json:"entries"`
}

func NewRuntimeRegistry(root string) (*RuntimeRegistry, error) {
	registry := &RuntimeRegistry{dataRoot: strings.TrimSpace(root), pendingPermissions: make(map[string]*pendingPermission), pendingUserInputs: make(map[string]*pendingUserInput), statusCache: make(map[string]runtimeStatusCacheEntry)}
	if strings.TrimSpace(root) != "" {
		registry.statusPath = filepath.Join(root, runtimeStatusFile)
		registry.loadStatusCache()
	}
	registry.replace(RuntimeConfig{})
	return registry, nil
}

// SetRuntimesChanged registers the sink for background probe results. It is
// wired once during startup, before any window exists, so a plain guarded field
// is enough.
func (r *RuntimeRegistry) SetRuntimesChanged(notify func([]RuntimeInfo)) {
	r.changedMu.Lock()
	r.changed = notify
	r.changedMu.Unlock()
}

func (r *RuntimeRegistry) notifyRuntimesChanged(items []RuntimeInfo) {
	r.changedMu.RLock()
	notify := r.changed
	r.changedMu.RUnlock()
	if notify != nil {
		notify(items)
	}
}

func (r *RuntimeRegistry) NotifyRuntimePreferencesChanged() {
	r.changedMu.RLock()
	hasListener := r.changed != nil
	r.changedMu.RUnlock()
	if hasListener {
		r.notifyRuntimesChanged(r.List())
	}
}

// loadStatusCache seeds the in-memory cache from disk. A missing or unreadable
// snapshot is not an error: it only means the next List() probes for real.
func (r *RuntimeRegistry) loadStatusCache() {
	var snapshot runtimeStatusSnapshot
	if err := localfile.ReadJSON(r.statusPath, &snapshot); err != nil || snapshot.Version != 1 {
		return
	}
	for id, entry := range snapshot.Entries {
		if entry.Info.ID == id {
			r.statusCache[id] = entry
		}
	}
}

// persistStatusCacheLocked must be called with probeMu held.
func (r *RuntimeRegistry) persistStatusCacheLocked() {
	if r.statusPath == "" {
		return
	}
	entries := make(map[string]runtimeStatusCacheEntry, len(r.statusCache))
	for id, entry := range r.statusCache {
		entries[id] = entry
	}
	// A failed write only costs the next launch one probe round.
	_ = localfile.WriteJSONAtomic(r.statusPath, runtimeStatusSnapshot{Version: 1, Entries: entries})
}

// Runtimes lists every harness the engine can drive, installed or not.
func (r *RuntimeRegistry) Runtimes() []agentrun.Runtime {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.engine.Runtimes()
}

// InspectConfiguration asks a harness to report its models and reasoning levels.
func (r *RuntimeRegistry) InspectConfiguration(ctx context.Context, runtime agentrun.Runtime, cwd string, environment []string) (agentrun.HarnessConfiguration, error) {
	r.mu.RLock()
	engine := r.engine
	r.mu.RUnlock()
	return engine.InspectConfiguration(ctx, runtime, cwd, environment)
}

// ReadAccountUsage uses the current long-lived registry configuration while
// the runner itself opens a short-lived provider connection for the read.
func (r *RuntimeRegistry) ReadAccountUsage(ctx context.Context, runtime agentrun.Runtime, cwd string, environment []string) (agentrun.AccountUsage, error) {
	r.mu.RLock()
	engine := r.engine
	r.mu.RUnlock()
	return engine.ReadAccountUsage(ctx, runtime, cwd, environment)
}

func (r *RuntimeRegistry) Available(runtime agentrun.Runtime) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.engine.Available(runtime)
}

// SupportsInteractivePermissions completes the worker engine contract, so a
// desktop hosting a worker for a phone answers permission prompts the same way
// the standalone worker does.
func (r *RuntimeRegistry) SupportsInteractivePermissions(runtime agentrun.Runtime, sandbox agentrun.Sandbox) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.engine.SupportsInteractivePermissions(runtime, sandbox)
}

func (r *RuntimeRegistry) Run(ctx context.Context, request agentrun.Request, sink agentrun.Sink) (agentrun.Result, error) {
	return r.run(ctx, request, sink, true)
}

func (r *RuntimeRegistry) run(ctx context.Context, request agentrun.Request, sink agentrun.Sink, interactivePermissions bool) (agentrun.Result, error) {
	r.mu.RLock()
	engine := r.engine
	runtimeSettings := r.settings[string(request.Runtime)]
	interruptGrace := r.interruptGrace
	r.mu.RUnlock()
	if !request.RuntimeDefaultsResolved {
		if request.Provider == "" && request.Runtime == agentrun.RuntimeDsh {
			request.Provider = runtimeSettings.Provider
		}
		if request.Model == "" {
			request.Model = runtimeSettings.DefaultModel
		}
		if request.ReasoningEffort == "" {
			request.ReasoningEffort = runtimeSettings.ReasoningEffort
		}
		if request.ServiceTier == "" {
			request.ServiceTier = runtimeSettings.ServiceTier
		}
	}
	allowlist := runtimeSettings.EnvironmentAllowlist
	if request.EnvironmentAllowlist != nil {
		allowlist = request.EnvironmentAllowlist
	}
	if request.Environment == nil {
		request.Environment = allowedEnvironment(allowlist)
	}
	if request.TeamProfile {
		if home := nooproutines.New(r.dataRoot); r.dataRoot != "" && request.Workspace == home.Data() {
			request.Environment = home.Environment(request.Environment)
		}
	}
	if request.Runtime == agentrun.RuntimeModu {
		provider := runtimeSettings.Provider
		if request.Provider != "" {
			provider = request.Provider
		}
		request.Environment = configureModuProvider(request.Environment, provider)
	}
	if request.InterruptGrace <= 0 {
		request.InterruptGrace = interruptGrace
	}
	if interactivePermissions && engine.SupportsInteractivePermissions(request.Runtime, request.Sandbox) && request.RunID != "" && request.PermissionHandler == nil {
		runID, stepRunID, grant := request.RunID, request.StepRunID, request.FullAccessGranted
		request.PermissionHandler = func(ctx context.Context, permission agentrun.PermissionRequest) (agentrun.PermissionDecision, error) {
			return r.awaitPermissionWithGrant(ctx, runID, stepRunID, permission, grant)
		}
	}
	if engine.SupportsInteractiveUserInput(request.Runtime) && request.RunID != "" && request.UserInputHandler == nil {
		runID, stepRunID := request.RunID, request.StepRunID
		request.UserInputHandler = func(ctx context.Context, input agentrun.UserInputRequest) (agentrun.UserInputResponse, error) {
			return r.awaitUserInput(ctx, runID, stepRunID, input)
		}
	}
	return engine.Run(ctx, request, r.userInputSink(ctx, request, sink))
}

// Provider request IDs can repeat in unrelated CLI processes.
func runtimeRequestKey(runID, id string) string {
	if teamrun.IsSession(runID) {
		return runID + "\x00" + id
	}
	return id
}
func (r *RuntimeRegistry) userInputSink(ctx context.Context, request agentrun.Request, sink agentrun.Sink) agentrun.Sink {
	return func(event agentrun.Event) {
		// Install the waiter before publishing the card. A fast click must not
		// race the runtime's handler goroutine registering the same request.
		if event.Kind == agentrun.KindUserInputRequest && event.UserInput != nil && request.RunID != "" {
			r.registerUserInput(ctx, request.RunID, request.StepRunID, *event.UserInput)
		}
		if event.Kind == agentrun.KindUserInputResolved && event.UserInput != nil {
			r.userInputMu.Lock()
			if pending := r.pendingUserInputs[runtimeRequestKey(request.RunID, event.UserInput.ID)]; pending != nil {
				pending.closeOnce.Do(func() { close(pending.closed) })
			}
			delete(r.pendingUserInputs, runtimeRequestKey(request.RunID, event.UserInput.ID))
			r.userInputMu.Unlock()
		}
		if sink != nil {
			sink(event)
		}
	}
}

func (r *RuntimeRegistry) Close() error {
	r.mu.RLock()
	engine := r.engine
	r.mu.RUnlock()
	return engine.Close()
}

func (r *RuntimeRegistry) awaitPermission(ctx context.Context, runID, stepRunID string, request agentrun.PermissionRequest) (agentrun.PermissionDecision, error) {
	return r.awaitPermissionWithGrant(ctx, runID, stepRunID, request, nil)
}

func (r *RuntimeRegistry) awaitPermissionWithGrant(ctx context.Context, runID, stepRunID string, request agentrun.PermissionRequest, grant <-chan struct{}) (agentrun.PermissionDecision, error) {
	allow := func() (agentrun.PermissionDecision, error) {
		if err := ctx.Err(); err != nil {
			return agentrun.PermissionDecision{}, err
		}
		return agentrun.PermissionDecision{Behavior: "allow", DecisionClassification: "user_temporary"}, nil
	}
	select {
	case <-grant:
		return allow()
	default:
	}
	pending := &pendingPermission{runID: runID, stepRunID: stepRunID, request: request, response: make(chan agentrun.PermissionDecision, 1)}
	r.permissionMu.Lock()
	r.pendingPermissions[runtimeRequestKey(runID, request.ID)] = pending
	r.permissionMu.Unlock()
	remove := func() {
		r.permissionMu.Lock()
		if r.pendingPermissions[runtimeRequestKey(runID, request.ID)] == pending {
			delete(r.pendingPermissions, runtimeRequestKey(runID, request.ID))
		}
		r.permissionMu.Unlock()
	}
	select {
	case decision := <-pending.response:
		remove()
		return decision, nil
	case <-grant:
		// Preserve an explicit decision delivered before the mode change.
		remove()
		select {
		case decision := <-pending.response:
			return decision, nil
		default:
			return allow()
		}
	case <-ctx.Done():
		remove()
		return agentrun.PermissionDecision{}, ctx.Err()
	}
}

// ResolvePermission delivers a desktop decision to the harness process that is
// blocked on requestID. The run check prevents one task card from answering a
// request belonging to another concurrently running workflow.
func (r *RuntimeRegistry) ResolvePermission(runID, requestID, decision string) error {
	r.permissionMu.Lock()
	pending := r.pendingPermissions[runtimeRequestKey(runID, requestID)]
	if pending == nil || pending.runID != runID {
		r.permissionMu.Unlock()
		return coded("permission_not_pending", "permission request is no longer pending")
	}
	var response agentrun.PermissionDecision
	switch decision {
	case "allow_once":
		response = agentrun.PermissionDecision{Behavior: "allow", DecisionClassification: "user_temporary"}
	case "allow_always":
		// Whether a harness can remember a decision is the adapter's call:
		// Claude needs provider-authored rules to persist, while an ACP agent
		// simply offers the option and keeps the memory itself. Both express
		// the answer through SuppressAlwaysAllow.
		if pending.request.SuppressAlwaysAllow {
			r.permissionMu.Unlock()
			return coded("permission_persistent_unavailable", "this request cannot be permanently allowed")
		}
		response = agentrun.PermissionDecision{Behavior: "allow", UpdatedPermissions: pending.request.Suggestions, DecisionClassification: "user_permanent"}
	case "deny":
		response = agentrun.PermissionDecision{Behavior: "deny", Message: "Permission denied by user", DecisionClassification: "user_reject"}
	default:
		r.permissionMu.Unlock()
		return coded("permission_decision_invalid", "permission decision must be allow_once, allow_always or deny")
	}
	select {
	case pending.response <- response:
		r.permissionMu.Unlock()
		return nil
	default:
		r.permissionMu.Unlock()
		return coded("permission_not_pending", "permission request was already answered")
	}
}

func (r *RuntimeRegistry) registerUserInput(ctx context.Context, runID, stepRunID string, request agentrun.UserInputRequest) *pendingUserInput {
	r.userInputMu.Lock()
	defer r.userInputMu.Unlock()
	if r.pendingUserInputs == nil {
		r.pendingUserInputs = make(map[string]*pendingUserInput)
	}
	if pending := r.pendingUserInputs[runtimeRequestKey(runID, request.ID)]; pending != nil {
		return pending
	}
	pending := &pendingUserInput{runID: runID, stepRunID: stepRunID, request: request, ctx: ctx, closed: make(chan struct{}), response: make(chan agentrun.UserInputResponse, 1)}
	r.pendingUserInputs[runtimeRequestKey(runID, request.ID)] = pending
	return pending
}

func (r *RuntimeRegistry) awaitUserInput(ctx context.Context, runID, stepRunID string, request agentrun.UserInputRequest) (agentrun.UserInputResponse, error) {
	if err := ctx.Err(); err != nil {
		return agentrun.UserInputResponse{}, err
	}
	pending := r.registerUserInput(ctx, runID, stepRunID, request)
	defer func() {
		r.userInputMu.Lock()
		if ctx.Err() != nil {
			pending.closeOnce.Do(func() { close(pending.closed) })
		}
		if r.pendingUserInputs[runtimeRequestKey(runID, request.ID)] == pending && (!request.WaitForDelivery || ctx.Err() != nil) {
			delete(r.pendingUserInputs, runtimeRequestKey(runID, request.ID))
		}
		r.userInputMu.Unlock()
	}()
	select {
	case response := <-pending.response:
		return response, nil
	case <-ctx.Done():
		return agentrun.UserInputResponse{}, ctx.Err()
	}
}

// ResolveUserInput delivers answers to the runtime blocked on requestID. Every
// question must have a non-empty answer unless the whole card was dismissed.
func (r *RuntimeRegistry) ResolveUserInput(runID, requestID string, response agentrun.UserInputResponse) error {
	r.userInputMu.Lock()
	pending := r.pendingUserInputs[runtimeRequestKey(runID, requestID)]
	if pending == nil || pending.runID != runID || pending.answered || pending.ctx.Err() != nil {
		r.userInputMu.Unlock()
		return coded("user_input_not_pending", "user input request is no longer pending")
	}
	if !response.Cancelled {
		answers := make(map[string]string, len(pending.request.Questions))
		for _, question := range pending.request.Questions {
			answer := strings.TrimSpace(response.Answers[question.ID])
			if answer == "" {
				r.userInputMu.Unlock()
				return coded("user_input_incomplete", "every question requires an answer")
			}
			answers[question.ID] = answer
		}
		response.Answers = answers
	} else {
		response.Answers = nil
	}
	if pending.request.WaitForDelivery {
		response.Delivered = make(chan error, 1)
	}
	select {
	case pending.response <- response:
		pending.answered = true
		r.userInputMu.Unlock()
		if response.Delivered != nil {
			select {
			case err := <-response.Delivered:
				return err
			case <-pending.closed:
				// Delivery and closing the waiter can happen in the same frame.
				select {
				case err := <-response.Delivered:
					return err
				default:
				}
				return coded("user_input_not_pending", "user input request is no longer pending")
			}
		}
		return nil
	default:
		r.userInputMu.Unlock()
		return coded("user_input_not_pending", "user input request was already answered")
	}
}

type runtimeSpec struct {
	runtime    agentrun.Runtime
	name       string
	configured string
	cacheKey   string
}

// runtimeSpecs derives one probe target per catalogued harness. cacheKey is
// everything whose change invalidates a cached probe result.
func runtimeSpecs(config RuntimeConfig) []runtimeSpec {
	specs := make([]runtimeSpec, 0, len(domainharnesses.Catalog()))
	for _, harness := range domainharnesses.Catalog() {
		binary := config.Binary(harness.ID)
		cacheKey := binary
		// Modu's probe answer also depends on which integration it runs and
		// where that integration reads its configuration from.
		if len(harness.Integrations) > 1 {
			cacheKey = strings.Join([]string{config.ModuIntegration, binary, config.ModuConfigPath, config.ModuAgentDir}, "\x00")
		}
		specs = append(specs, runtimeSpec{agentrun.Runtime(harness.ID), harness.Name, binary, cacheKey})
	}
	return specs
}

// probeRuntimes runs the given probes concurrently and writes each result into
// items at its own index.
func probeRuntimes(engine *agentrun.Engine, specs []runtimeSpec, indexes []int, items []RuntimeInfo) {
	type probeResult struct {
		index int
		info  RuntimeInfo
	}
	results := make(chan probeResult, len(indexes))
	for _, index := range indexes {
		go func(index int, spec runtimeSpec) {
			results <- probeResult{index: index, info: runtimeInfo(engine, spec.runtime, spec.name, spec.configured)}
		}(index, specs[index])
	}
	for range indexes {
		result := <-results
		items[result.index] = result.info
	}
}

// List reports the status of every known runtime.
//
// A cached entry is returned even once it has aged past the TTL, because the
// only way to refresh it is to spawn `<binary> --version` — half a second of
// process startup that must never sit in front of a window's first paint. The
// stale entry goes out immediately and a background refresh pushes the
// corrected list through SetRuntimesChanged. Only a runtime with no usable
// entry at all (first ever launch, or a binary path the user just changed) is
// probed synchronously, since there is nothing else to show for it.
func (r *RuntimeRegistry) List() []RuntimeInfo {
	r.probeMu.Lock()
	if r.statusCache == nil {
		r.statusCache = make(map[string]runtimeStatusCacheEntry)
	}
	r.mu.RLock()
	config := r.config
	engine := r.engine
	r.mu.RUnlock()
	specs := runtimeSpecs(config)
	items := make([]RuntimeInfo, len(specs))
	var uncached []int
	stale := false
	for index, spec := range specs {
		cached, ok := r.statusCache[string(spec.runtime)]
		if !ok || cached.Configured != spec.cacheKey {
			uncached = append(uncached, index)
			continue
		}
		items[index] = cached.Info
		if time.Since(cached.Info.CheckedAt) >= runtimeStatusCacheTTL {
			stale = true
		}
	}
	if len(uncached) > 0 {
		probeRuntimes(engine, specs, uncached, items)
		for _, index := range uncached {
			r.statusCache[string(specs[index].runtime)] = runtimeStatusCacheEntry{Configured: specs[index].cacheKey, Info: items[index]}
		}
		r.persistStatusCacheLocked()
	}
	refresh := stale && !r.statusRefreshing
	if refresh {
		r.statusRefreshing = true
	}
	r.probeMu.Unlock()
	if refresh {
		go r.refreshStatus()
	}
	return r.withRuntimePreferences(items)
}

func (r *RuntimeRegistry) withRuntimePreferences(items []RuntimeInfo) []RuntimeInfo {
	r.mu.RLock()
	settings := make(map[string]domainsettings.RuntimeSettings, len(r.settings))
	for id, runtime := range r.settings {
		settings[id] = runtime
	}
	r.mu.RUnlock()
	decorated := append([]RuntimeInfo(nil), items...)
	for index := range decorated {
		harness, _ := domainharnesses.Find(decorated[index].ID)
		decorated[index].SupportsRemoteFS = harness.SupportsRemoteFS
		if runtime, ok := settings[decorated[index].ID]; ok {
			decorated[index].Enabled = runtime.Enabled
			decorated[index].RemoteFSEnabled = runtime.RemoteFSEnabled && harness.SupportsRemoteFS
		} else {
			decorated[index].Enabled = true
			decorated[index].RemoteFSEnabled = harness.SupportsRemoteFS
		}
	}
	return decorated
}

// refreshStatus re-probes every runtime off the caller's path and announces the
// result only when it differs from what the UI was already shown.
func (r *RuntimeRegistry) refreshStatus() {
	r.probeMu.Lock()
	r.mu.RLock()
	config := r.config
	engine := r.engine
	r.mu.RUnlock()
	specs := runtimeSpecs(config)
	items := make([]RuntimeInfo, len(specs))
	indexes := make([]int, len(specs))
	previous := make([]RuntimeInfo, len(specs))
	for index, spec := range specs {
		indexes[index] = index
		previous[index] = r.statusCache[string(spec.runtime)].Info
	}
	probeRuntimes(engine, specs, indexes, items)
	for index, spec := range specs {
		r.statusCache[string(spec.runtime)] = runtimeStatusCacheEntry{Configured: spec.cacheKey, Info: items[index]}
	}
	r.persistStatusCacheLocked()
	r.statusRefreshing = false
	r.probeMu.Unlock()

	for index := range items {
		// CheckedAt moves on every probe; only a real status change is worth a
		// re-render in every open window.
		if previous[index].Available != items[index].Available || previous[index].Version != items[index].Version {
			r.notifyRuntimesChanged(r.withRuntimePreferences(items))
			return
		}
	}
}

func (r *RuntimeRegistry) Check(runtime string) (RuntimeInfo, error) {
	for _, item := range r.List() {
		if item.ID == runtime {
			return item, nil
		}
	}
	return RuntimeInfo{}, coded("runtime_unknown", "unknown runtime")
}

func (r *RuntimeRegistry) Update(input RuntimeConfigInput) (RuntimeInfo, error) {
	input.Runtime = strings.TrimSpace(input.Runtime)
	input.Binary = strings.TrimSpace(input.Binary)
	if input.Binary != "" {
		if _, err := exec.LookPath(input.Binary); err != nil {
			return RuntimeInfo{}, coded("runtime_unavailable", "binary is not executable")
		}
	}
	if !domainharnesses.IsKnown(input.Runtime) {
		return RuntimeInfo{}, coded("runtime_unknown", "unknown runtime")
	}
	r.mu.Lock()
	config := r.config
	binaries := make(map[string]string, len(config.Binaries)+1)
	for id, binary := range config.Binaries {
		binaries[id] = binary
	}
	binaries[input.Runtime] = input.Binary
	config.Binaries = binaries
	r.replace(config)
	r.mu.Unlock()
	r.invalidateRuntimeStatus(input.Runtime)
	return r.Check(input.Runtime)
}

// ApplySettings deliberately does not drop the status cache. It runs on every
// startup and after every settings save, including saves that touch nothing a
// runtime probe depends on. Entries are keyed by the configured binary path, so
// a path that actually changed is re-probed by List() on its own; a path that
// did not is refreshed in the background once its TTL expires.
func (r *RuntimeRegistry) ApplySettings(runtimes map[string]domainsettings.RuntimeSettings, interruptGraceSeconds int) {
	r.ensureIsolatedModuConfig(runtimes["modu"])
	r.mu.Lock()
	copySettings := make(map[string]domainsettings.RuntimeSettings, len(runtimes))
	for id, item := range runtimes {
		copySettings[id] = item
	}
	r.settings = copySettings
	r.interruptGrace = time.Duration(interruptGraceSeconds) * time.Second
	binaries := make(map[string]string, len(runtimes))
	for _, harness := range domainharnesses.Catalog() {
		if binary := strings.TrimSpace(runtimes[harness.ID].Binary); binary != "" {
			binaries[harness.ID] = binary
		}
	}
	config := RuntimeConfig{
		Binaries: binaries, ModuIntegration: runtimes["modu"].Integration,
	}
	config.ModuConfigPath, config.ModuAgentDir = r.moduSDKPaths(runtimes["modu"])
	r.replace(config)
	r.mu.Unlock()
}

func (r *RuntimeRegistry) ensureIsolatedModuConfig(settings domainsettings.RuntimeSettings) {
	if settings.Integration == "cli" || settings.ConfigSource != "onecatch" || strings.TrimSpace(settings.ConfigPath) != "" {
		return
	}
	target, _ := r.moduSDKPaths(settings)
	if target == "" {
		return
	}
	if _, err := os.Stat(target); err == nil || !os.IsNotExist(err) {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	data, err := os.ReadFile(filepath.Join(home, ".modu", "config.toml"))
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return
	}
	file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return
	}
	if _, err = file.Write(data); err != nil {
		_ = file.Close()
		_ = os.Remove(target)
		return
	}
	_ = file.Close()
}

// invalidateRuntimeStatus forces the next List() to probe one runtime for real.
// It exists for the explicit "check this runtime" actions, where the path may be
// unchanged while its reality is not — the user just installed or removed the
// CLI — and a stale-serving List() would otherwise answer from the cache.
func (r *RuntimeRegistry) invalidateRuntimeStatus(id string) {
	r.probeMu.Lock()
	delete(r.statusCache, id)
	r.persistStatusCacheLocked()
	r.probeMu.Unlock()
}

func (r *RuntimeRegistry) CheckDraft(runtime string, input domainsettings.RuntimeSettings) (RuntimeInfo, error) {
	harness, ok := domainharnesses.Find(runtime)
	if !ok {
		return RuntimeInfo{}, coded("runtime_unknown", "unknown runtime")
	}
	// Probe only the harness being edited: every other binary is left unset so
	// the draft engine cannot report a neighbour's installed state as this
	// one's.
	config := agentrun.Config{Binaries: map[string]string{runtime: input.Binary}}
	if len(harness.Integrations) > 1 {
		config.ModuIntegration = input.Integration
		config.ModuConfigPath, config.ModuAgentDir = r.moduSDKPaths(input)
	}
	info := runtimeInfo(agentrun.NewEngine(config), agentrun.Runtime(runtime), harness.Name, input.Binary)
	info.Enabled = input.Enabled
	info.RemoteFSEnabled = input.RemoteFSEnabled
	return info, nil
}

func (r *RuntimeRegistry) replace(config RuntimeConfig) {
	if r.engine != nil && maps.Equal(r.config.Binaries, config.Binaries) &&
		r.config.ModuIntegration == config.ModuIntegration &&
		r.config.ModuConfigPath == config.ModuConfigPath &&
		r.config.ModuAgentDir == config.ModuAgentDir {
		return
	}
	// Cached Codex processes retain the thread writer between turns. Release
	// them before publishing a new engine that could resume the same thread.
	if r.engine != nil {
		_ = r.engine.Close()
	}
	r.config = config
	r.engine = newRuntimeEngine(config)
}

func newRuntimeEngine(config RuntimeConfig) *agentrun.Engine {
	return agentrun.NewEngine(agentrun.Config{
		Binaries: config.Binaries, ModuIntegration: config.ModuIntegration,
		ModuConfigPath: config.ModuConfigPath, ModuAgentDir: config.ModuAgentDir,
	})
}

func (r *RuntimeRegistry) moduSDKPaths(settings domainsettings.RuntimeSettings) (string, string) {
	if settings.Integration == "cli" || settings.ConfigSource != "onecatch" {
		return "", ""
	}
	configPath := expandHomePath(settings.ConfigPath)
	if configPath == "" {
		configPath = filepath.Join(r.dataRoot, "harnesses", "modu", "config.toml")
	}
	return configPath, filepath.Dir(configPath)
}

func expandHomePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	if path == "" {
		return ""
	}
	return filepath.Clean(path)
}

func allowedEnvironment(allowlist []string) []string {
	keys := append([]string{"PATH", "HOME", "TMPDIR", "USER", "LANG", "LC_ALL"}, allowlist...)
	seen := make(map[string]struct{}, len(keys))
	environment := make([]string, 0, len(keys))
	for _, key := range keys {
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if value, ok := os.LookupEnv(key); ok {
			environment = append(environment, key+"="+value)
		}
	}
	return environment
}

func configureModuProvider(environment []string, provider string) []string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	filtered := make([]string, 0, len(environment)+1)
	for _, item := range environment {
		if !strings.HasPrefix(item, "MODU_CODE_PROVIDER=") {
			filtered = append(filtered, item)
		}
	}
	if provider != "" && provider != "auto" {
		filtered = append(filtered, "MODU_CODE_PROVIDER="+provider)
	}
	return filtered
}

// runtimeInfo probes one harness and returns it as the UI sees it: the
// catalog's facts plus this machine's result.
func runtimeInfo(engine *agentrun.Engine, runtime agentrun.Runtime, name, configured string) RuntimeInfo {
	harness, _ := domainharnesses.Find(string(runtime))
	available := engine.Available(runtime)
	binary := configured
	if binary == "" {
		binary = harness.Command
	}
	info := RuntimeInfo{
		ID: string(runtime), Name: name, Available: available, CheckedAt: time.Now().UTC(),
		Command: harness.Command, Efforts: harness.Efforts, Providers: harness.Providers,
		ServiceTiers: harness.ServiceTiers, Integrations: harness.Integrations,
		EnvironmentHint: harness.EnvironmentHint, CanResume: harness.CanResume,
		SupportsRemoteFS: harness.SupportsRemoteFS,
	}
	if !available {
		return info
	}
	// A harness that can run in-process has no executable to interrogate, so
	// its integration is what there is to report.
	if integration, ok := engine.Runner(runtime).(interface{ ModuIntegration() string }); ok {
		if integration.ModuIntegration() == "sdk" {
			info.Version = "Native Go SDK"
		} else {
			info.Version = "Print · NDJSON"
		}
		return info
	}
	if executable, ok := engine.Runner(runtime).(interface{ Executable() string }); ok {
		binary = executable.Executable()
	}
	info.Version = probeRuntimeVersion(binary)
	return info
}
