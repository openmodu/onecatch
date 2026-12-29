// Package desktop exposes the desktop-facing service for local Agent workflow
// orchestration. It composes repositories and use cases while keeping transport
// concerns such as Wails outside this package.
package desktop

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	domainsettings "github.com/openmodu/onecatch/internal/domain/settings"
	domaintasks "github.com/openmodu/onecatch/internal/domain/tasks"
	domainteam "github.com/openmodu/onecatch/internal/domain/team"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	domainworkspaces "github.com/openmodu/onecatch/internal/domain/workspaces"
	"github.com/openmodu/onecatch/internal/platform/remotefs"
	"github.com/openmodu/onecatch/internal/platform/sshcredentials"
	"github.com/openmodu/onecatch/internal/platform/sshendpoint"
	"github.com/openmodu/onecatch/internal/repo/git"
	localstore "github.com/openmodu/onecatch/internal/repo/localstore"
	settingsrepo "github.com/openmodu/onecatch/internal/repo/settings"
	repoworkflows "github.com/openmodu/onecatch/internal/repo/workflows"
	"github.com/openmodu/onecatch/internal/repo/workspacelock"
	"github.com/openmodu/onecatch/internal/service/desktop/runstate"
	"github.com/openmodu/onecatch/internal/service/desktop/runstream"
	"github.com/openmodu/onecatch/internal/service/nooproutines"
	"github.com/openmodu/onecatch/internal/service/skillmanager"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	agentrunseam "github.com/openmodu/onecatch/internal/usecase/agentrun/seam"
	teamuc "github.com/openmodu/onecatch/internal/usecase/team"
	workflowuc "github.com/openmodu/onecatch/internal/usecase/workflows"
	"github.com/openmodu/onecatch/pkg/localfile"
)

const directAgentWorkflowID = "single_agent"

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e Error) Error() string { return e.Code + ": " + e.Message }

func coded(code, message string) error { return Error{Code: code, Message: message} }

type AddWorkspaceInput struct {
	AutoWorktree   *bool                      `json:"autoWorktree,omitempty"`
	Path           string                     `json:"path"`
	Name           string                     `json:"name,omitempty"`
	DefaultSandbox string                     `json:"defaultSandbox,omitempty"`
	RemoteFS       *domainworkspaces.RemoteFS `json:"remoteFs,omitempty"`
	Password       string                     `json:"password,omitempty"`
}

type UpdateWorkspaceInput struct {
	AutoWorktree   *bool                      `json:"autoWorktree,omitempty"`
	ID             string                     `json:"id"`
	Path           string                     `json:"path"`
	Name           string                     `json:"name,omitempty"`
	DefaultSandbox string                     `json:"defaultSandbox,omitempty"`
	RemoteFS       *domainworkspaces.RemoteFS `json:"remoteFs,omitempty"`
	Password       string                     `json:"password,omitempty"`
}

type WorkspaceStatus struct {
	Workspace domainworkspaces.Workspace   `json:"workspace"`
	Git       domainworkspaces.GitSnapshot `json:"git"`
}

type CreateTaskInput struct {
	WorkerID        string   `json:"workerId,omitempty"`
	WorktreeMode    string   `json:"worktreeMode,omitempty"`
	WorktreeID      string   `json:"worktreeId,omitempty"`
	WorkspaceID     string   `json:"workspaceId"`
	Title           string   `json:"title"`
	Prompt          string   `json:"prompt"`
	WorkflowID      string   `json:"workflowId"`
	Sandbox         string   `json:"sandbox,omitempty"`
	Harness         string   `json:"harness,omitempty"`
	Model           string   `json:"model,omitempty"`
	ReasoningEffort string   `json:"reasoningEffort,omitempty"`
	ServiceTier     string   `json:"serviceTier,omitempty"`
	AttachmentPaths []string `json:"attachmentPaths,omitempty"`
}

type SearchTasksInput struct {
	Keyword string `json:"keyword,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

type TaskSearchItem struct {
	Task      domaintasks.Task           `json:"task"`
	Workspace domainworkspaces.Workspace `json:"workspace"`
	LatestRun *domainworkflows.Run       `json:"latestRun,omitempty"`
}

type TaskSearchPage struct {
	Items []TaskSearchItem `json:"items"`
	Total int              `json:"total"`
}

// InstructionInput is human guidance for a run. StepID addresses one workflow
// step; otherwise the guidance goes to whichever steps start next.
type InstructionInput struct {
	StepID          string   `json:"stepId,omitempty"`
	Content         string   `json:"content"`
	AttachmentPaths []string `json:"attachmentPaths,omitempty"`
}

// ResumeRunInput continues a paused or completed run. FromStepID reruns that
// step and every step after it; StepID selects the step a Harness override
// applies to.
type ResumeRunInput struct {
	Instruction     string `json:"instruction"`
	FromStepID      string `json:"fromStepId,omitempty"`
	StepID          string `json:"stepId,omitempty"`
	Harness         string `json:"harness,omitempty"`
	Model           string `json:"model,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
	ServiceTier     string `json:"serviceTier,omitempty"`
	Sandbox         string `json:"sandbox,omitempty"`
}

type PermissionDecisionInput struct {
	RunID     string `json:"runId"`
	RequestID string `json:"requestId"`
	Decision  string `json:"decision"`
}

type UserInputResponseInput struct {
	RunID     string            `json:"runId"`
	RequestID string            `json:"requestId"`
	Answers   map[string]string `json:"answers,omitempty"`
	Cancelled bool              `json:"cancelled,omitempty"`
}

type ListRunsInput struct {
	WorkspaceID string `json:"workspaceId"`
	Status      string `json:"status,omitempty"`
	Keyword     string `json:"keyword,omitempty"`
	Cursor      string `json:"cursor,omitempty"`
	Limit       int    `json:"limit,omitempty"`
}

type RunListItem struct {
	Run  domainworkflows.Run `json:"run"`
	Task domaintasks.Task    `json:"task"`
}

type RunListPage struct {
	Items      []RunListItem `json:"items"`
	NextCursor string        `json:"nextCursor,omitempty"`
	Total      int           `json:"total"`
}

type WorkflowEventView struct {
	RunID   string `json:"runId"`
	Seq     int64  `json:"seq"`
	Type    string `json:"type"`
	StepID  string `json:"stepId,omitempty"`
	Payload string `json:"payload"`
	At      string `json:"at"`
}

type RuntimeEventView struct {
	StepRunID          string                      `json:"stepRunId"`
	Seq                int64                       `json:"seq"`
	Kind               string                      `json:"kind"`
	StreamID           string                      `json:"streamId,omitempty"`
	Revision           uint64                      `json:"revision,omitempty"`
	Streaming          bool                        `json:"streaming,omitempty"`
	Text               string                      `json:"text,omitempty"`
	Failed             bool                        `json:"failed,omitempty"`
	Permission         *agentrun.PermissionRequest `json:"permission,omitempty"`
	PermissionDecision string                      `json:"permissionDecision,omitempty"`
	UserInput          *agentrun.UserInputRequest  `json:"userInput,omitempty"`
	UserInputResponse  *agentrun.UserInputResponse `json:"userInputResponse,omitempty"`
	FileChanges        []agentrun.FileChange       `json:"fileChanges,omitempty"`
	At                 string                      `json:"at"`
	QueueUpdatedAt     string                      `json:"queueUpdatedAt,omitempty"`
}

type RunDetail struct {
	Run           domainworkflows.Run        `json:"run"`
	Task          domaintasks.Task           `json:"task"`
	Workspace     domainworkspaces.Workspace `json:"workspace"`
	Workflow      domainworkflows.Definition `json:"workflow"`
	StepRuns      []domainworkflows.StepRun  `json:"stepRuns"`
	Events        []WorkflowEventView        `json:"events"`
	RuntimeEvents []RuntimeEventView         `json:"runtimeEvents"`
	// RuntimeEventsTotal is how many entries the transcript has in full, which
	// may exceed the window carried in RuntimeEvents.
	RuntimeEventsTotal int `json:"runtimeEventsTotal"`
	// RuntimeEventsOmittedBefore is the latest timestamp among runtime events
	// omitted by the initial transcript window. Non-runtime entries at or
	// before this instant belong to the omitted prefix and stay hidden until
	// the full transcript is loaded.
	RuntimeEventsOmittedBefore string                        `json:"runtimeEventsOmittedBefore,omitempty"`
	Instructions               []domainworkflows.Instruction `json:"instructions"`
	Active                     bool                          `json:"active"`
	LastError                  string                        `json:"lastError,omitempty"`
}

// runtimeTranscriptWindow bounds what opening a run ships to the UI. A long
// session's transcript is unbounded, and every entry becomes a mounted
// component, so the newest slice is sent first and the rest is fetched only if
// the user scrolls back for it.
const runtimeTranscriptWindow = 400

type Service struct {
	legacyTeamTasks   map[string]teamuc.Observation
	teamQueue         *teamrun.Queue
	team              *teamuc.Usecase
	teamOnce          sync.Once
	routines          *nooproutines.Runtime
	teamWG            sync.WaitGroup
	teamErrorMu       sync.Mutex
	teamError         error
	store             *localstore.Store
	orchestrator      *workflowuc.Usecase
	runtimes          *RuntimeRegistry
	git               *gitrepo.Inspector
	rootCtx           context.Context
	rootCancel        context.CancelFunc
	mu                sync.RWMutex
	active            map[string]context.CancelFunc
	lastErrors        map[string]string
	wg                sync.WaitGroup
	workers           *worker.Registry
	workerClient      *worker.Client
	remotePermissions *remotePermissionRegistry
	settings          settingsrepo.SettingsRepo
	worktreeMu        sync.RWMutex
	cleanupMu         sync.Mutex
	cleanupPlans      map[string]cleanupPlan
	confirmations     map[string]runConfirmation
	settingsReload    func(domainsettings.Settings) error
	queueMu           sync.Mutex
	followUpMu        sync.Mutex
	titleMu           sync.Mutex
	pendingTitles     map[string]string
	runStreams        *runstream.Hub
	runStates         *runstate.Hub
	remoteFSProbe     func(context.Context, domainworkspaces.RemoteFS) (string, error)
	remoteCredentials sshcredentials.Store
	remoteGitExecutor func(domainworkspaces.RemoteFS) agentrunseam.Executor
	skills            *skillmanager.Manager
	skillsErr         error
	skillsMu          sync.Mutex
	skillDebugMu      sync.Mutex
	skillDebugEmit    func(SkillDebugFrame)
	skillDebugRuns    map[string]*skillDebugRun
	hostWorker        *hostWorkerController
	hostWorkerOnce    sync.Once
	accountUsageCache *accountUsageCache
	accountUsageSync  sync.Mutex
	accountUsageWG    sync.WaitGroup
}

func NewService(store *localstore.Store, orchestrator *workflowuc.Usecase, runtimes *RuntimeRegistry, git *gitrepo.Inspector) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	app := &Service{
		store: store, orchestrator: orchestrator, runtimes: runtimes, git: git,
		rootCtx: ctx, rootCancel: cancel, active: make(map[string]context.CancelFunc), lastErrors: make(map[string]string),
		workers: worker.NewRegistry(filepath.Join(store.Data.Paths.Root, "workers.json")), workerClient: worker.NewClient(),
		settings:          settingsrepo.NewSettingsRepo(store.Data.Paths.Root),
		cleanupPlans:      make(map[string]cleanupPlan),
		confirmations:     make(map[string]runConfirmation),
		pendingTitles:     make(map[string]string),
		remoteFSProbe:     canonicalRemoteFSRoot,
		remoteCredentials: sshcredentials.KeyringStore{},
		remoteGitExecutor: newRemoteGitExecutor,
		accountUsageCache: newAccountUsageCache(store.Data.Paths.Root),
	}
	orchestrator.SetWorkspaceResolver(app.resolveTaskWorkspace)
	orchestrator.SetDefinitionResolver(app.taskDefinition)
	orchestrator.SetExecutionSettingsResolver(app.resolveExecutionSettings)
	app.remotePermissions = newRemotePermissionRegistry(app.workerClient)
	orchestrator.SetRemoteExecutor(&remoteExecutor{registry: app.workers, client: app.workerClient, permissions: app.remotePermissions, userInputs: app.runtimes, preparations: newRemotePreparationRegistry()})
	app.accountUsageWG.Add(1)
	go app.accountUsageSyncLoop()
	app.teamQueue = teamrun.New(ctx, app.DataRoot(), teamExecutor{app: app}, teamExecutor{app: app}.Capacity)
	app.indexLegacyTeamTasks()
	app.routines = nooproutines.New(app.DataRoot())
	app.initTeam()
	return app
}

func (a *Service) Close() error {
	a.rootCancel()
	a.teamWG.Wait()
	a.teamQueue.Close()
	a.mu.Lock()
	for _, cancel := range a.active {
		cancel()
	}
	a.mu.Unlock()
	a.wg.Wait()
	a.accountUsageWG.Wait()
	if a.hostWorker != nil {
		_ = a.hostWorker.stop(context.Background())
	}
	_ = a.runtimes.Close()
	return a.store.Close()
}

func (a *Service) DataRoot() string { return a.store.Data.Paths.Root }

func (a *Service) SetRunStreamHub(hub *runstream.Hub) {
	a.runStreams = hub
	a.orchestrator.SetRuntimeEventPublisher(hub)
}

// SetRunStateHub installs the push channel for the bounded half of a run's
// state. The hub only ever calls back into RunStateView, which reads run, step
// runs and instructions — never the transcript — so a push stays cheap however
// long the run has been going.
func (a *Service) SetRunStateHub(hub *runstate.Hub) {
	a.runStates = hub
	if hub == nil {
		return
	}
	hub.SetResolver(a.RunStateView)
}

// RunStateView assembles the pushed slice of a run. It returns false when the
// run has been deleted between the notification and this read.
func (a *Service) RunStateView(runID string) (runstate.View, bool) {
	ctx, cancel := context.WithTimeout(a.rootCtx, 5*time.Second)
	defer cancel()
	run, err := a.store.Repos.Workflows.GetRun(ctx, runID)
	if err != nil {
		return runstate.View{}, false
	}
	stepRuns, err := a.store.Repos.Workflows.ListStepRuns(ctx, runID)
	if err != nil {
		return runstate.View{}, false
	}
	instructions, err := a.store.Repos.Workflows.ListInstructions(ctx, runID)
	if err != nil {
		return runstate.View{}, false
	}
	return runstate.View{
		RunID:        runID,
		Run:          run,
		StepRuns:     stepRuns,
		Instructions: instructions,
		Active:       a.isActive(runID),
	}, true
}

func (a *Service) GetRunStreamSnapshot(runID string) []runstream.Frame {
	if a.runStreams == nil {
		return []runstream.Frame{}
	}
	return a.runStreams.Snapshot(runID)
}

func (a *Service) ListRuntimes() []RuntimeInfo { return a.runtimes.List() }

// ListSkills returns the selected runtime's effective user-invocable Skill
// catalog. OneCatch exposes every runtime through the same `$name` UI syntax;
// the runner retains ownership of discovery and native invocation details.
func (a *Service) ListSkills(ctx context.Context, runtime, cwd string) ([]agentrun.Skill, error) {
	settings, err := a.settings.Get(ctx)
	if err != nil {
		return nil, mapSettingsError(err)
	}
	runtimeID := agentrun.Runtime(strings.TrimSpace(runtime))
	runtimeSettings, ok := settings.Runtimes[string(runtimeID)]
	if !ok {
		return nil, coded("runtime_not_found", "Unknown runtime")
	}
	if !runtimeSettings.Enabled {
		return nil, coded("runtime_disabled", string(runtimeID)+" is disabled")
	}
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		cwd, _ = os.UserHomeDir()
	}
	listCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return a.runtimes.ListSkills(listCtx, runtimeID, cwd, allowedEnvironment(runtimeSettings.EnvironmentAllowlist))
}

// GetAccountUsage returns provider-level daily activity and rolling quota
// information for one enabled local harness. Each adapter owns its coverage:
// Codex reports the signed-in account, while local-only harnesses reconstruct
// the sessions visible on this device.
func (a *Service) GetAccountUsage(ctx context.Context, runtime string) (agentrun.AccountUsage, error) {
	return a.getAccountUsage(ctx, runtime, false)
}

// SyncAccountUsage bypasses the 30-minute cache and persists a new provider
// snapshot. It backs the explicit "sync now" action in the desktop UI.
func (a *Service) SyncAccountUsage(ctx context.Context, runtime string) (agentrun.AccountUsage, error) {
	return a.getAccountUsage(ctx, runtime, true)
}

func (a *Service) getAccountUsage(ctx context.Context, runtime string, force bool) (agentrun.AccountUsage, error) {
	runtimeID := agentrun.Runtime(strings.TrimSpace(runtime))
	if !runtimeID.Valid() {
		return agentrun.AccountUsage{}, coded("runtime_not_found", "Unknown runtime")
	}
	settings, err := a.settings.Get(ctx)
	if err != nil {
		return agentrun.AccountUsage{}, mapSettingsError(err)
	}
	runtimeSettings, ok := settings.Runtimes[string(runtimeID)]
	if !ok {
		return agentrun.AccountUsage{}, coded("runtime_not_found", "Unknown runtime")
	}
	if !runtimeSettings.Enabled {
		return agentrun.AccountUsage{}, coded("runtime_disabled", string(runtimeID)+" is disabled")
	}
	cached, cachedOK, fresh := a.accountUsageCache.get(runtimeID, accountUsageSyncInterval)
	if !force && fresh {
		return cached, nil
	}

	// Provider reads and cache writes are serialized. A second page load that
	// arrived while the first was syncing rechecks freshness after the lock and
	// returns the newly written snapshot instead of spawning another CLI.
	a.accountUsageSync.Lock()
	defer a.accountUsageSync.Unlock()
	if !force {
		if current, _, currentFresh := a.accountUsageCache.get(runtimeID, accountUsageSyncInterval); currentFresh {
			return current, nil
		}
	}
	home, _ := os.UserHomeDir()
	readCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	usage, err := a.runtimes.ReadAccountUsage(readCtx, runtimeID, home, allowedEnvironment(runtimeSettings.EnvironmentAllowlist))
	if err != nil {
		if !force && cachedOK {
			return cached, nil
		}
		return agentrun.AccountUsage{}, coded("runtime_usage_failed", err.Error())
	}
	if err := a.accountUsageCache.put(runtimeID, usage); err != nil {
		return agentrun.AccountUsage{}, coded("runtime_usage_cache_failed", err.Error())
	}
	return usage, nil
}

// CheckRuntime answers "is this runtime available right now", so unlike
// ListRuntimes it must not serve a cached probe.
func (a *Service) CheckRuntime(runtime string) (RuntimeInfo, error) {
	a.runtimes.invalidateRuntimeStatus(runtime)
	return a.runtimes.Check(runtime)
}
func (a *Service) UpdateRuntimeConfig(input RuntimeConfigInput) (RuntimeInfo, error) {
	current, err := a.settings.Get(context.Background())
	if err != nil {
		return RuntimeInfo{}, mapSettingsError(err)
	}
	runtime := current.Runtimes[input.Runtime]
	runtime.Binary = strings.TrimSpace(input.Binary)
	current.Runtimes[input.Runtime] = runtime
	_, err = a.UpdateRuntimeSettings(context.Background(), current.Runtimes, current.Revision)
	if err != nil {
		return RuntimeInfo{}, err
	}
	return a.runtimes.Check(input.Runtime)
}

func (a *Service) AddWorkspace(ctx context.Context, input AddWorkspaceInput) (domainworkspaces.Workspace, error) {
	return a.saveWorkspace(ctx, input, "")
}

func (a *Service) UpdateWorkspace(ctx context.Context, input UpdateWorkspaceInput) (domainworkspaces.Workspace, error) {
	id := strings.TrimSpace(input.ID)
	if id == "" {
		return domainworkspaces.Workspace{}, coded("workspace_invalid", "workspace id is required")
	}
	return a.saveWorkspace(ctx, AddWorkspaceInput{
		Path: input.Path, Name: input.Name, DefaultSandbox: input.DefaultSandbox,
		RemoteFS: input.RemoteFS, Password: input.Password, AutoWorktree: input.AutoWorktree,
	}, id)
}

func (a *Service) saveWorkspace(ctx context.Context, input AddWorkspaceInput, updateID string) (domainworkspaces.Workspace, error) {
	var updating *domainworkspaces.Workspace
	if updateID != "" {
		current, err := a.GetWorkspace(ctx, updateID)
		if err != nil {
			return domainworkspaces.Workspace{}, err
		}
		updating = &current
	}
	workspacePath := strings.TrimSpace(input.Path)
	identity := workspacePath
	var remoteFS *domainworkspaces.RemoteFS
	var stagedCredentialID string
	credentialCommitted := false
	credentials := a.remoteCredentials
	if credentials == nil {
		credentials = sshcredentials.KeyringStore{}
	}
	defer func() {
		if stagedCredentialID != "" && !credentialCommitted {
			_ = credentials.Delete(stagedCredentialID)
		}
	}()
	if input.RemoteFS != nil {
		settings, settingsErr := a.settings.Get(ctx)
		if settingsErr != nil {
			return domainworkspaces.Workspace{}, mapSettingsError(settingsErr)
		}
		if !settings.HasRemoteFSHarness() {
			return domainworkspaces.Workspace{}, coded("remote_fs_no_harness", "enable at least one remote FS capable Agent in Settings")
		}
		remote := domainworkspaces.RemoteFS{
			Host:     strings.TrimSpace(input.RemoteFS.Host),
			Root:     pathpkg.Clean(strings.TrimSpace(input.RemoteFS.Root)),
			Username: strings.TrimSpace(input.RemoteFS.Username),
		}
		if input.Password == "" && updating != nil && updating.RemoteFS != nil && strings.TrimSpace(updating.RemoteFS.Username) == remote.Username {
			remote.CredentialID = updating.RemoteFS.CredentialID
		}
		for _, option := range input.RemoteFS.SSHOptions {
			if option = strings.TrimSpace(option); option != "" {
				remote.SSHOptions = append(remote.SSHOptions, option)
			}
		}
		if remote.Host == "" {
			return domainworkspaces.Workspace{}, coded("remote_fs_invalid", "SSH host is required")
		}
		endpoint, err := sshendpoint.Parse(remote.Host)
		if err != nil {
			return domainworkspaces.Workspace{}, coded("remote_fs_invalid", err.Error())
		}
		remote.Host = endpoint.String()
		if !pathpkg.IsAbs(remote.Root) {
			return domainworkspaces.Workspace{}, coded("remote_fs_invalid", "remote root must be absolute")
		}
		if strings.ContainsAny(remote.Username, "\x00\r\n") {
			return domainworkspaces.Workspace{}, coded("remote_fs_invalid", "SSH username contains invalid characters")
		}
		if input.Password != "" {
			if remote.Username == "" {
				return domainworkspaces.Workspace{}, coded("remote_fs_credentials_invalid", "SSH username is required for password authentication")
			}
			if len(input.Password) > 2048 || strings.ContainsAny(input.Password, "\x00\r\n") {
				return domainworkspaces.Workspace{}, coded("remote_fs_credentials_invalid", "SSH password contains unsupported characters or is too long")
			}
			credentialID, err := sshcredentials.NewID()
			if err != nil {
				return domainworkspaces.Workspace{}, coded("remote_fs_credentials_unavailable", err.Error())
			}
			if err := credentials.Set(credentialID, input.Password); err != nil {
				return domainworkspaces.Workspace{}, coded("remote_fs_credentials_unavailable", err.Error())
			}
			remote.CredentialID = credentialID
			stagedCredentialID = credentialID
		}
		probe := a.remoteFSProbe
		if probe == nil {
			probe = canonicalRemoteFSRoot
		}
		canonical, err := probe(ctx, remote)
		if err != nil {
			return domainworkspaces.Workspace{}, coded("remote_fs_unavailable", err.Error())
		}
		remote.Root = pathpkg.Clean(canonical)
		remoteFS = &remote
		workspacePath = remote.Root
		identity = "ssh://" + remote.Host + remote.Root
		if remote.Username != "" {
			identity = "ssh://" + remote.Username + "@" + remote.Host + remote.Root
		}
	}
	if workspacePath == "" {
		return domainworkspaces.Workspace{}, coded("workspace_invalid", "path is required")
	}
	if remoteFS == nil {
		abs, err := filepath.Abs(workspacePath)
		if err != nil {
			return domainworkspaces.Workspace{}, coded("workspace_invalid", "path cannot be resolved")
		}
		if resolved, resolveErr := filepath.EvalSymlinks(abs); resolveErr == nil {
			abs = resolved
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			return domainworkspaces.Workspace{}, coded("workspace_not_found", "directory does not exist")
		}
		workspacePath = filepath.Clean(abs)
		identity = workspacePath
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = pathpkg.Base(filepath.ToSlash(workspacePath))
	}
	sandbox := strings.TrimSpace(input.DefaultSandbox)
	inherit := sandbox == "" || sandbox == "inherit"
	if inherit {
		settings, settingsErr := a.settings.Get(ctx)
		if settingsErr != nil {
			return domainworkspaces.Workspace{}, mapSettingsError(settingsErr)
		}
		sandbox = settings.ProjectSandbox(remoteFS != nil)
	}
	if sandbox == string(agentrun.SandboxFull) {
		if remoteFS != nil {
			return domainworkspaces.Workspace{}, coded("remote_fs_full_sandbox_unsupported", "remote FS workspaces support read-only or workspace-write sandboxing")
		}
		settings, settingsErr := a.settings.Get(ctx)
		if settingsErr != nil {
			return domainworkspaces.Workspace{}, mapSettingsError(settingsErr)
		}
		if !settings.Security.AllowFullSandbox {
			return domainworkspaces.Workspace{}, coded("security_full_sandbox_disabled", "Full access sandbox is disabled in Settings")
		}
	}
	now := time.Now().UTC()
	id := workspaceID(identity)
	if updateID != "" {
		id = updateID
	}
	workspace := domainworkspaces.Workspace{InheritSandbox: inherit, ID: id, Name: name, Path: workspacePath, RemoteFS: remoteFS, DefaultSandbox: sandbox, CreatedAt: now, LastOpenedAt: now}
	oldCredentialID := ""
	if current, getErr := a.store.Repos.Tasks.GetWorkspace(ctx, workspace.ID); getErr == nil {
		workspace.CreatedAt = current.CreatedAt
		workspace.LastOpenedAt = current.LastOpenedAt
		workspace.Pinned = current.Pinned
		workspace.AutoWorktree = current.AutoWorktree
		if current.RemoteFS != nil {
			oldCredentialID = current.RemoteFS.CredentialID
		}
	}
	if input.AutoWorktree != nil {
		workspace.AutoWorktree = *input.AutoWorktree
	}
	if workspace.AutoWorktree {
		if workspace.RemoteFS != nil {
			return domainworkspaces.Workspace{}, coded("worktree_local_only", "automatic worktrees require a local Git project")
		}
		checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		_, checkErr := a.git.WorktreeIdentity(checkCtx, workspace.Path)
		cancel()
		if checkErr != nil {
			return domainworkspaces.Workspace{}, coded("worktree_git_required", "automatic worktrees require a Git working directory")
		}
	}
	if err := a.store.Repos.Tasks.SaveWorkspace(ctx, workspace); err != nil {
		return domainworkspaces.Workspace{}, err
	}
	credentialCommitted = true
	newCredentialID := ""
	if remoteFS != nil {
		newCredentialID = remoteFS.CredentialID
	}
	if oldCredentialID != "" && oldCredentialID != newCredentialID {
		_ = credentials.Delete(oldCredentialID)
	}
	a.refreshHostedWorkspaces(ctx)
	return workspace, nil
}

func canonicalRemoteFSRoot(ctx context.Context, remote domainworkspaces.RemoteFS) (string, error) {
	backend, err := remotefs.NewSFTPBackend(ctx, remotefs.SFTPConfig{
		Host: remote.Host, Root: remote.Root, Username: remote.Username, CredentialID: remote.CredentialID, SSHOptions: remote.SSHOptions,
	})
	if err != nil {
		return "", err
	}
	defer backend.Close()
	return backend.RealPath(".")
}

func (a *Service) ListWorkspaces(ctx context.Context) ([]domainworkspaces.Workspace, error) {
	items, err := a.store.Repos.Tasks.ListWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	var settings *domainsettings.Settings
	for i := range items {
		if !items[i].InheritSandbox {
			continue
		}
		if settings == nil {
			current, err := a.GetSettings(ctx)
			if err != nil {
				return nil, err
			}
			settings = &current
		}
		items[i].DefaultSandbox = settings.ProjectSandbox(items[i].RemoteFS != nil)
	}
	return items, nil
}

func (a *Service) OpenWorkspace(ctx context.Context, id string) (domainworkspaces.Workspace, error) {
	workspace, err := a.GetWorkspace(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainworkspaces.Workspace{}, err
	}
	workspace.LastOpenedAt = time.Now().UTC()
	if err := a.store.Repos.Tasks.SaveWorkspace(ctx, workspace); err != nil {
		return domainworkspaces.Workspace{}, err
	}
	return workspace, nil
}

func (a *Service) SetWorkspacePinned(ctx context.Context, id string, pinned bool) (domainworkspaces.Workspace, error) {
	workspace, err := a.GetWorkspace(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainworkspaces.Workspace{}, err
	}
	workspace.Pinned = pinned
	if err := a.store.Repos.Tasks.SaveWorkspace(ctx, workspace); err != nil {
		return domainworkspaces.Workspace{}, err
	}
	return workspace, nil
}

func (a *Service) RemoveWorkspace(ctx context.Context, id string) error {
	workspace, err := a.GetWorkspace(ctx, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	workspace.Hidden = true
	workspace.Pinned = false
	if err := a.store.Repos.Tasks.SaveWorkspace(ctx, workspace); err != nil {
		return err
	}
	a.refreshHostedWorkspaces(ctx)
	return nil
}

func (a *Service) GetWorkspace(ctx context.Context, id string) (domainworkspaces.Workspace, error) {
	if strings.HasPrefix(id, "worktree:") {
		return a.resolveWorktreeContext(ctx, id)
	}
	if strings.HasPrefix(id, "task:") {
		task, err := a.store.Repos.Tasks.GetTask(ctx, strings.TrimPrefix(id, "task:"))
		if err != nil {
			return domainworkspaces.Workspace{}, err
		}
		return a.resolveTaskWorkspace(ctx, task)
	}
	return a.storedWorkspace(ctx, id)
}

func (a *Service) storedWorkspace(ctx context.Context, id string) (domainworkspaces.Workspace, error) {
	workspace, err := a.store.Repos.Tasks.GetWorkspace(ctx, id)
	if err != nil {
		return workspace, coded("workspace_not_found", "workspace was not found")
	}
	if workspace.InheritSandbox {
		settings, err := a.GetSettings(ctx)
		if err != nil {
			return domainworkspaces.Workspace{}, err
		}
		workspace.DefaultSandbox = settings.ProjectSandbox(workspace.RemoteFS != nil)
	}
	return workspace, nil
}

func (a *Service) GetWorkspaceStatus(ctx context.Context, id string) (WorkspaceStatus, error) {
	workspace, err := a.GetWorkspace(ctx, id)
	if err != nil {
		return WorkspaceStatus{}, err
	}
	if workspace.RemoteFS != nil {
		probe := a.remoteFSProbe
		if probe == nil {
			probe = canonicalRemoteFSRoot
		}
		probeCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		if _, err := probe(probeCtx, *workspace.RemoteFS); err != nil {
			return WorkspaceStatus{}, coded("remote_fs_unavailable", err.Error())
		}
		return WorkspaceStatus{Workspace: workspace}, nil
	}
	snapshot, err := a.git.Inspect(ctx, workspace.Path)
	if err != nil {
		return WorkspaceStatus{}, err
	}
	return WorkspaceStatus{Workspace: workspace, Git: snapshot}, nil
}

func (a *Service) ValidateDefinition(input domainworkflows.Definition) []domainworkflows.ValidationIssue {
	err := domainworkflows.Validate(input)
	var issues domainworkflows.ValidationErrors
	if errors.As(err, &issues) {
		return []domainworkflows.ValidationIssue(issues)
	}
	return []domainworkflows.ValidationIssue{}
}

func (a *Service) SaveDefinition(ctx context.Context, input domainworkflows.Definition) (domainworkflows.Definition, error) {
	input, err := a.prepareDefinition(ctx, input)
	if err != nil {
		return domainworkflows.Definition{}, err
	}
	definition, err := a.store.Repos.Workflows.SaveDefinition(ctx, input)
	if err != nil {
		return domainworkflows.Definition{}, mapDefinitionError(err)
	}
	return definition, nil
}

func (a *Service) CreateDefinition(ctx context.Context, input domainworkflows.Definition) (domainworkflows.Definition, error) {
	if _, err := a.store.Repos.Workflows.GetDefinition(ctx, input.ID); err == nil {
		return domainworkflows.Definition{}, coded("workflow_already_exists", "a workflow with this ID already exists")
	} else if !errors.Is(err, repoworkflows.ErrDefinitionNotFound) {
		return domainworkflows.Definition{}, err
	}
	return a.SaveDefinition(ctx, input)
}

func (a *Service) UpdateDefinition(ctx context.Context, currentID string, input domainworkflows.Definition) (domainworkflows.Definition, error) {
	if strings.TrimSpace(currentID) == directAgentWorkflowID {
		return domainworkflows.Definition{}, coded("workflow_builtin_readonly", "the direct Agent definition is managed by OneCatch")
	}
	input, err := a.prepareDefinition(ctx, input)
	if err != nil {
		return domainworkflows.Definition{}, err
	}
	var previous domainworkflows.Definition
	var taskReferences []domaintasks.Task
	if currentID != input.ID {
		previous, err = a.store.Repos.Workflows.GetDefinition(ctx, currentID)
		if err != nil {
			return domainworkflows.Definition{}, mapDefinitionError(err)
		}
		taskReferences, err = a.store.Repos.Tasks.ListTasks(ctx, "")
		if err != nil {
			return domainworkflows.Definition{}, err
		}
	}
	definition, err := a.store.Repos.Workflows.UpdateDefinition(ctx, currentID, input)
	if err != nil {
		return domainworkflows.Definition{}, mapDefinitionError(err)
	}
	if currentID != definition.ID {
		var migrated []domaintasks.Task
		for _, task := range taskReferences {
			if task.WorkflowID != currentID {
				continue
			}
			original := task
			task.WorkflowID = definition.ID
			if err := a.store.Repos.Tasks.SaveTask(ctx, task); err != nil {
				rollbackErrors := []error{err}
				if _, rollbackErr := a.store.Repos.Workflows.UpdateDefinition(ctx, definition.ID, previous); rollbackErr != nil {
					rollbackErrors = append(rollbackErrors, rollbackErr)
				}
				for _, migratedTask := range migrated {
					if rollbackErr := a.store.Repos.Tasks.SaveTask(ctx, migratedTask); rollbackErr != nil {
						rollbackErrors = append(rollbackErrors, rollbackErr)
					}
				}
				return domainworkflows.Definition{}, fmt.Errorf("migrate workflow task references: %w", errors.Join(rollbackErrors...))
			}
			migrated = append(migrated, original)
		}
	}
	return definition, nil
}

func (a *Service) DeleteDefinition(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == directAgentWorkflowID {
		return coded("workflow_builtin_readonly", "the direct Agent definition is managed by OneCatch")
	}
	if err := a.store.Repos.Workflows.DeleteDefinition(ctx, id); err != nil {
		return mapDefinitionError(err)
	}
	return nil
}

func (a *Service) prepareDefinition(ctx context.Context, input domainworkflows.Definition) (domainworkflows.Definition, error) {
	settings, err := a.settings.Get(ctx)
	if err != nil {
		return domainworkflows.Definition{}, mapSettingsError(err)
	}
	if input.Policy.MaxReworkRounds == 0 {
		input.Policy.MaxReworkRounds = settings.Execution.MaxReworkRounds
	}
	if input.Policy.MaxConsecutiveFailures == 0 {
		input.Policy.MaxConsecutiveFailures = settings.Execution.MaxConsecutiveFailures
	}
	if input.Policy.StepTimeoutSeconds == 0 {
		input.Policy.StepTimeoutSeconds = settings.Execution.StepTimeoutSeconds
	}
	if err := validateDefinitionSettings(input, settings); err != nil {
		return domainworkflows.Definition{}, err
	}
	return input, nil
}

func mapDefinitionError(err error) error {
	var issues domainworkflows.ValidationErrors
	if errors.As(err, &issues) {
		return coded("workflow_invalid_definition", err.Error())
	}
	if errors.Is(err, repoworkflows.ErrDefinitionNotFound) {
		return coded("workflow_not_found", "workflow was not found")
	}
	if errors.Is(err, repoworkflows.ErrDefinitionExists) {
		return coded("workflow_already_exists", "a workflow with this ID already exists")
	}
	return err
}

func (a *Service) ListDefinitions(ctx context.Context) ([]domainworkflows.Definition, error) {
	items, err := a.store.Repos.Workflows.ListDefinitions(ctx)
	return slices.DeleteFunc(items, func(d domainworkflows.Definition) bool { return domainteam.IsTeamWorkflow(d.ID) }), err
}

func (a *Service) GetDefinition(ctx context.Context, id string) (domainworkflows.Definition, error) {
	id = strings.TrimSpace(id)
	if id == directAgentWorkflowID {
		if err := a.ensureDirectAgentDefinition(ctx); err != nil {
			return domainworkflows.Definition{}, mapDefinitionError(err)
		}
	}
	definition, err := a.store.Repos.Workflows.GetDefinition(ctx, id)
	if err != nil {
		return definition, coded("workflow_not_found", "workflow was not found")
	}
	return definition, nil
}

func (a *Service) EnsureBuiltinDefinitions(ctx context.Context) error {
	marker := filepath.Join(a.store.Data.Paths.Workflows, ".builtins-v2")
	if _, err := os.Stat(marker); errors.Is(err, os.ErrNotExist) {
		if err := a.reseedBuiltinDefinitions(ctx); err != nil {
			return err
		}
		if err := localfile.WriteTextAtomic(marker, "seeded\n"); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	return a.ensureDirectAgentDefinition(ctx)
}

// reseedBuiltinDefinitions replaces the signal-based workflows of earlier
// versions with the graph built-ins. Old definitions cannot express edges, so
// they are moved aside to workflows/.retired rather than reinterpreted.
func (a *Service) reseedBuiltinDefinitions(ctx context.Context) error {
	root := a.store.Data.Paths.Workflows
	entries, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	retired := filepath.Join(root, ".retired")
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, entry.Name(), "workflow.json"))
		if err != nil || !bytes.Contains(raw, []byte(`"transitions"`)) {
			continue
		}
		if err := os.MkdirAll(retired, 0o700); err != nil {
			return err
		}
		if err := os.Rename(filepath.Join(root, entry.Name()), filepath.Join(retired, entry.Name())); err != nil {
			return err
		}
	}
	for _, definition := range builtinDefinitions() {
		if _, err := a.store.Repos.Workflows.GetDefinition(ctx, definition.ID); err == nil {
			continue
		}
		if _, err := a.store.Repos.Workflows.SaveDefinition(ctx, definition); err != nil {
			return err
		}
	}
	return nil
}

func (a *Service) ensureDirectAgentDefinition(ctx context.Context) error {
	if _, err := a.store.Repos.Workflows.GetDefinition(ctx, directAgentWorkflowID); err == nil {
		return nil
	} else if !errors.Is(err, repoworkflows.ErrDefinitionNotFound) {
		return err
	}
	_, err := a.store.Repos.Workflows.SaveDefinition(ctx, builtinDefinitions()[0])
	if errors.Is(err, repoworkflows.ErrDefinitionExists) {
		return nil
	}
	return err
}

// RecoverInterruptedRuns repairs the narrow crash window between persisting a
// running Run and owning its Agent process. A live lock means another OneCatch
// process is still executing that workspace, so the Run is not changed.
func (a *Service) RecoverInterruptedRuns(ctx context.Context) error {
	runs, err := a.store.Repos.Workflows.ListRunsByTask(ctx, "")
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.Status != domainworkflows.RunRunning {
			continue
		}
		if _, err := a.orchestrator.RecoverRun(ctx, run.ID); errors.Is(err, workspacelock.ErrLocked) {
			continue
		} else if err != nil {
			return mapError(err)
		}
	}
	workspaces, err := a.store.Repos.Tasks.ListWorkspaces(ctx)
	if err != nil {
		return err
	}
	for _, workspace := range workspaces {
		a.reconcileWorkspaceQueue(workspace.ID)
	}
	return nil
}

func (a *Service) CreateTask(ctx context.Context, input CreateTaskInput) (domaintasks.Task, error) {
	workspace, err := a.GetWorkspace(ctx, strings.TrimSpace(input.WorkspaceID))
	if err != nil {
		return domaintasks.Task{}, err
	}
	if domainteam.IsTeamWorkflow(strings.TrimSpace(input.WorkflowID)) {
		return domaintasks.Task{}, coded("workflow_not_found", "团队策略不能用于工作台任务")
	}
	definition, err := a.definitionFor(ctx, input.WorkflowID, workspace.ID)
	if err != nil {
		return domaintasks.Task{}, err
	}
	settings, err := a.settings.Get(ctx)
	if err != nil {
		return domaintasks.Task{}, mapSettingsError(err)
	}
	validationDefinition := definition
	validationDefinition.Steps = append([]domainworkflows.Step(nil), definition.Steps...)
	if strings.TrimSpace(input.Harness) != "" && validationDefinition.ID == directAgentWorkflowID && len(validationDefinition.Steps) == 1 {
		validationDefinition.Steps[0].Runtime = strings.TrimSpace(input.Harness)
	}
	workerID := strings.TrimSpace(input.WorkerID)
	if workerID == "local" {
		workerID = ""
	}
	if workerID != "" {
		if definition.ID != directAgentWorkflowID || len(definition.Steps) != 1 {
			return domaintasks.Task{}, coded("worker_direct_agent_only", "choose workers on workflow nodes for orchestrated tasks")
		}
		if !settings.Experimental.RemoteWorkersEnabled {
			return domaintasks.Task{}, coded("experimental_remote_workers_disabled", "remote workers are disabled in Settings")
		}
		if workspace.RemoteFS != nil {
			return domaintasks.Task{}, coded("remote_fs_local_agent_required", "remote FS workspaces cannot use a remote worker")
		}
		config, err := a.workers.Get(ctx, workerID)
		if err != nil || !config.Enabled {
			return domaintasks.Task{}, coded("worker_not_found", "worker is missing or disabled")
		}
		if config.Provider == worker.ProviderVolcengineSandbox && validationDefinition.Steps[0].Runtime != "codex" {
			return domaintasks.Task{}, coded("sandbox_codex_required", "Volcengine sandbox requires Codex")
		}
		if len(input.AttachmentPaths) > 0 {
			return domaintasks.Task{}, coded("worker_attachments_unsupported", "remote conversations cannot access local attachments")
		}
		if input.WorktreeID != "" || (input.WorktreeMode != "" && input.WorktreeMode != "project") {
			return domaintasks.Task{}, coded("worktree_local_only", "remote conversations cannot use local worktrees")
		}
		input.WorktreeMode = "project"
		input.Harness = validationDefinition.Steps[0].Runtime
	}
	if err := validateHarnessSettings(validationDefinition, settings, workspace.RemoteFS != nil); err != nil {
		return domaintasks.Task{}, err
	}
	title := strings.TrimSpace(input.Title)
	refineTitle := title == ""
	if refineTitle {
		title = taskTitleFromPrompt(input.Prompt, "新建任务")
	}
	now := time.Now().UTC()
	task := domaintasks.Task{WorkerID: workerID, ID: randomID("task"), WorkspaceID: strings.TrimSpace(input.WorkspaceID), Title: title, Prompt: strings.TrimSpace(input.Prompt), WorkflowID: strings.TrimSpace(input.WorkflowID), Sandbox: strings.TrimSpace(input.Sandbox), Harness: strings.TrimSpace(input.Harness), Model: strings.TrimSpace(input.Model), ReasoningEffort: strings.TrimSpace(input.ReasoningEffort), ServiceTier: strings.TrimSpace(input.ServiceTier), Status: domaintasks.StatusReady, ExecutionMode: domaintasks.ExecutionImmediate, CreatedAt: now, UpdatedAt: now}
	mode, err := resolveWorktreeMode(workspace.AutoWorktree, input.WorktreeMode, input.WorktreeID)
	if err != nil {
		return domaintasks.Task{}, err
	}
	// Validate before allocating a checkout, including local-only execution.
	if err := domaintasks.Validate(task); err != nil {
		return domaintasks.Task{}, coded("task_invalid", err.Error())
	}
	if mode != "project" {
		for _, step := range definition.Steps {
			if step.WorkerID != "" && step.WorkerID != "local" {
				return domaintasks.Task{}, coded("worktree_local_only", "worktree tasks currently require local workflow nodes")
			}
		}
	}
	if mode == "new" {
		binding, err := a.createTaskWorktree(ctx, workspace, task.ID)
		if err != nil {
			return domaintasks.Task{}, err
		}
		task.Worktree = &binding
		// If a later attachment or persistence operation fails, preserve the new
		// checkout and return its location so the user can recover it from the picker.
	}
	if mode == "existing" {
		a.worktreeMu.RLock()
		defer a.worktreeMu.RUnlock()
		if !strings.HasPrefix(input.WorktreeID, "worktree:"+workspace.ID+":") {
			return domaintasks.Task{}, coded("worktree_invalid", "worktree does not belong to this project")
		}
		items, err := a.GitListWorktrees(ctx, workspace.ID)
		if err != nil {
			return domaintasks.Task{}, err
		}
		for _, item := range items {
			if item.ContextID == input.WorktreeID && !item.Unavailable {
				copy := item
				task.Worktree = &copy
				break
			}
		}
		if task.Worktree == nil {
			return domaintasks.Task{}, coded("worktree_unavailable", "worktree is no longer available")
		}
	}
	if task.Worktree != nil {
		workspace, err = a.resolveTaskWorkspace(ctx, task)
		if err != nil {
			return domaintasks.Task{}, worktreeTaskError(task, err)
		}
	}
	attachments, err := a.persistAttachments(ctx, task, input.AttachmentPaths)
	if err != nil {
		return domaintasks.Task{}, worktreeTaskError(task, err)
	}
	task.Attachments = attachments
	if err := a.store.Repos.Tasks.SaveTask(ctx, task); err != nil {
		return domaintasks.Task{}, worktreeTaskError(task, coded("task_invalid", err.Error()))
	}
	if refineTitle && workerID == "" {
		a.queueTaskTitleRefinement(task.ID, title)
	}
	return task, nil
}

func (a *Service) ListTasks(ctx context.Context, workspaceID string) ([]domaintasks.Task, error) {
	items, err := a.store.Repos.Tasks.ListTasks(ctx, workspaceID)
	return workbenchTasks(items, a.legacyTeamTasks), err
}

func (a *Service) SearchTasks(ctx context.Context, input SearchTasksInput) (TaskSearchPage, error) {
	workspaces, err := a.store.Repos.Tasks.ListWorkspaces(ctx)
	if err != nil {
		return TaskSearchPage{}, err
	}
	workspaceByID := make(map[string]domainworkspaces.Workspace, len(workspaces))
	for _, workspace := range workspaces {
		workspaceByID[workspace.ID] = workspace
	}
	tasks, err := a.ListTasks(ctx, "")
	if err != nil {
		return TaskSearchPage{}, err
	}
	keyword := strings.ToLower(strings.TrimSpace(input.Keyword))
	matches := make([]domaintasks.Task, 0, len(tasks))
	for _, task := range tasks {
		workspace, visible := workspaceByID[task.WorkspaceID]
		if !visible {
			continue
		}
		if keyword != "" {
			haystack := strings.ToLower(strings.Join([]string{task.Title, task.ID, task.Prompt, workspace.Name, workspace.Path}, "\n"))
			if !strings.Contains(haystack, keyword) {
				continue
			}
		}
		matches = append(matches, task)
	}
	total := len(matches)
	limit := input.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	if len(matches) > limit {
		matches = matches[:limit]
	}
	items := make([]TaskSearchItem, 0, len(matches))
	for _, task := range matches {
		runs, listErr := a.store.Repos.Workflows.ListRunsByTask(ctx, task.ID)
		if listErr != nil {
			return TaskSearchPage{}, listErr
		}
		item := TaskSearchItem{Task: task, Workspace: workspaceByID[task.WorkspaceID]}
		if len(runs) > 0 {
			latest := runs[0]
			item.LatestRun = &latest
		}
		items = append(items, item)
	}
	return TaskSearchPage{Items: items, Total: total}, nil
}

func (a *Service) StartRun(ctx context.Context, taskID string) (domainworkflows.Run, error) {
	return a.startRun(ctx, taskID, "")
}

func (a *Service) StartRunConfirmed(ctx context.Context, taskID, confirmationToken string) (domainworkflows.Run, error) {
	return a.startRun(ctx, taskID, confirmationToken)
}

func (a *Service) startRun(ctx context.Context, taskID, confirmationToken string) (domainworkflows.Run, error) {
	if err := a.validateTaskSecurity(ctx, taskID, confirmationToken); err != nil {
		return domainworkflows.Run{}, err
	}
	return a.startRunAuthorized(ctx, taskID)
}

func (a *Service) ResumeRun(ctx context.Context, runID, instruction string) (domainworkflows.Run, error) {
	return a.ResumeRunConfigured(ctx, runID, ResumeRunInput{Instruction: instruction})
}

func validateResumeHarness(task domaintasks.Task, definition domainworkflows.Definition, requested string) error {
	requested = strings.TrimSpace(requested)
	if requested == "" || task.WorkflowID != directAgentWorkflowID {
		return nil
	}
	locked := strings.TrimSpace(task.Harness)
	if locked == "" && len(definition.Steps) > 0 {
		locked = strings.TrimSpace(definition.Steps[0].Runtime)
	}
	if locked != "" && requested != locked {
		return coded("runtime_locked", "the Agent selected for this conversation cannot be changed")
	}
	return nil
}

func (a *Service) ResumeRunConfigured(ctx context.Context, runID string, input ResumeRunInput) (domainworkflows.Run, error) {
	run, err := a.store.Repos.Workflows.GetRun(ctx, runID)
	if err != nil {
		return run, coded("run_not_found", "run was not found")
	}
	if run.Status != domainworkflows.RunPaused && run.Status != domainworkflows.RunCompleted {
		return run, coded("run_invalid_state", "only paused or completed runs can be resumed")
	}
	if a.isActive(runID) {
		return run, coded("run_invalid_state", "run is still stopping")
	}
	definition, err := a.store.Repos.Workflows.GetRunDefinition(ctx, runID)
	if err != nil {
		return run, mapError(err)
	}
	task, err := a.store.Repos.Tasks.GetTask(ctx, run.TaskID)
	if err != nil {
		return run, coded("task_not_found", "task was not found")
	}
	if a.archivedTask(task) {
		return run, coded("task_archived", "旧版团队任务只供查阅")
	}
	if requestedSandbox := strings.TrimSpace(input.Sandbox); requestedSandbox != "" {
		currentSandbox := effectiveRunSandbox(task, definition)
		if requestedSandbox != currentSandbox || requestedSandbox != strings.TrimSpace(task.Sandbox) {
			updatedTask, updateErr := a.UpdateTaskSandbox(ctx, task.ID, requestedSandbox)
			if updateErr != nil {
				return run, updateErr
			}
			task = updatedTask
			definition, err = a.store.Repos.Workflows.GetRunDefinition(ctx, runID)
			if err != nil {
				return run, mapError(err)
			}
		}
	}
	// In a multi-step workflow every step's Agent comes from the definition.
	// An override without a named step would silently replace the model of
	// whichever step ran last and discard its session, so it is ignored.
	if strings.TrimSpace(input.StepID) == "" && (definition.ID != directAgentWorkflowID || len(definition.Steps) != 1) {
		input.Harness, input.Model, input.ReasoningEffort, input.ServiceTier = "", "", "", ""
	}
	if err := validateResumeHarness(task, definition, input.Harness); err != nil {
		return run, err
	}
	settings, err := a.settings.Get(ctx)
	if err != nil {
		return run, mapSettingsError(err)
	}
	var modelDefinition *domainworkflows.Definition
	if definition.ID != directAgentWorkflowID {
		if latest, loadErr := a.taskDefinition(ctx, task); loadErr == nil {
			latest.Steps = append([]domainworkflows.Step(nil), latest.Steps...)
			for i := range latest.Steps {
				if latest.Steps[i].Model == "" {
					latest.Steps[i].Model = settings.Runtimes[latest.Steps[i].Runtime].DefaultModel
				}
			}
			modelDefinition = &latest
			definition = workflowuc.RefreshRunDefinition(definition, latest)
		}
	}
	if err := validateDefinitionSettings(definition, settings); err != nil {
		return run, err
	}
	workspace, err := a.store.Repos.Tasks.GetWorkspace(ctx, task.WorkspaceID)
	if err != nil {
		return run, coded("workspace_not_found", "workspace was not found")
	}
	if err := validateHarnessSettings(definition, settings, workspace.RemoteFS != nil); err != nil {
		return run, err
	}
	fromStepID := strings.TrimSpace(input.FromStepID)
	if fromStepID != "" {
		if _, ok := domainworkflows.FindStep(definition, fromStepID); !ok {
			return run, coded("workflow_step_not_found", "the workflow step was not found")
		}
	}
	profile := workflowuc.ResumeProfile{FromStepID: fromStepID, ModelDefinition: modelDefinition}
	if harness := strings.TrimSpace(input.Harness); harness != "" {
		runtime := agentrun.Runtime(harness)
		if !runtime.Valid() {
			return run, coded("runtime_unknown", "selected runtime is unknown")
		}
		if resumeUsesLocalHarness(definition, strings.TrimSpace(input.StepID), harness) && !a.runtimes.Available(runtime) {
			return run, coded("runtime_unavailable", "selected runtime is unavailable")
		}
		resolved := resolvedRuntimeSetting(harness, settings.Runtimes[harness])
		if reasoningEffort := strings.TrimSpace(input.ReasoningEffort); reasoningEffort != "" {
			resolved.ReasoningEffort = reasoningEffort
		}
		if serviceTier := strings.TrimSpace(input.ServiceTier); serviceTier != "" {
			resolved.ServiceTier = serviceTier
		}
		model := strings.TrimSpace(input.Model)
		if model == "" {
			model = settings.Runtimes[harness].DefaultModel
		}
		profile = workflowuc.ResumeProfile{FromStepID: fromStepID, ModelDefinition: modelDefinition, StepID: strings.TrimSpace(input.StepID), Harness: harness, Model: model, RuntimeSettings: resolved}
	}
	a.dispatch(run.ID, func(runCtx context.Context) (domainworkflows.Run, error) {
		return a.orchestrator.ResumeRunWithProfile(runCtx, run.ID, input.Instruction, profile)
	})
	return run, nil
}

func effectiveRunSandbox(task domaintasks.Task, definition domainworkflows.Definition) string {
	rank := map[string]int{"read-only": 0, "workspace-write": 1, "full": 2}
	best := ""
	for _, step := range definition.Steps {
		if step.Kind == domainworkflows.StepCommand {
			continue
		}
		sb := strings.TrimSpace(step.Sandbox)
		if _, ok := rank[sb]; !ok {
			continue
		}
		if best == "" || rank[sb] > rank[best] {
			best = sb
		}
	}
	if best != "" {
		return best
	}
	if sb := strings.TrimSpace(task.Sandbox); sb != "" {
		return sb
	}
	return "workspace-write"
}

// UpdateTaskSandbox switches a stopped conversation's permission level and
// updates its resumable run definitions without discarding existing agent
// sessions.
func (a *Service) UpdateTaskSandbox(ctx context.Context, taskID, sandbox string) (domaintasks.Task, error) {
	sandbox = strings.TrimSpace(sandbox)
	if sandbox != "read-only" && sandbox != "workspace-write" && sandbox != "full" {
		return domaintasks.Task{}, coded("task_invalid", "sandbox must be read-only, workspace-write or full")
	}
	task, err := a.store.Repos.Tasks.GetTask(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return domaintasks.Task{}, coded("task_not_found", "task was not found")
	}
	if a.archivedTask(task) {
		return domaintasks.Task{}, coded("task_archived", "旧版团队任务只供查阅")
	}
	settings, err := a.settings.Get(ctx)
	if err != nil {
		return domaintasks.Task{}, mapSettingsError(err)
	}
	workspace, err := a.GetWorkspace(ctx, task.WorkspaceID)
	if err != nil {
		return domaintasks.Task{}, err
	}
	if sandbox == "full" {
		if !settings.Security.AllowFullSandbox {
			return domaintasks.Task{}, coded("security_full_sandbox_disabled", "Full access sandbox is disabled in Settings")
		}
		if task.WorkerID != "" && task.WorkerID != "local" {
			return domaintasks.Task{}, coded("worker_full_sandbox_unsupported", "remote workers do not support full access")
		}
		if workspace.RemoteFS != nil {
			return domaintasks.Task{}, coded("remote_fs_full_sandbox_unsupported", "remote FS workspaces do not support full access")
		}
	}
	if !workspace.InheritSandbox && workspace.DefaultSandbox != "" {
		if capSandbox(sandbox, workspace.DefaultSandbox) != sandbox {
			return domaintasks.Task{}, coded("workspace_sandbox_exceeded", "当前项目限制了最高权限，无法切换到更高权限")
		}
	}
	runs, err := a.store.Repos.Workflows.ListRunsByTask(ctx, task.ID)
	if err != nil {
		return domaintasks.Task{}, mapError(err)
	}
	for _, run := range runs {
		if a.isActive(run.ID) || run.Status == domainworkflows.RunRunning {
			return domaintasks.Task{}, coded("run_invalid_state", "请先暂停或等待当前轮次结束后再切换权限")
		}
	}
	task.Sandbox = sandbox
	task.UpdatedAt = time.Now().UTC()
	if err := a.store.Repos.Tasks.SaveTask(ctx, task); err != nil {
		return domaintasks.Task{}, mapError(err)
	}
	for _, run := range runs {
		if run.Status == domainworkflows.RunCancelled {
			continue
		}
		definition, defErr := a.store.Repos.Workflows.GetRunDefinition(ctx, run.ID)
		if defErr != nil {
			return domaintasks.Task{}, mapError(defErr)
		}
		definition.Steps = append([]domainworkflows.Step(nil), definition.Steps...)
		for i := range definition.Steps {
			if definition.Steps[i].Kind == domainworkflows.StepCommand {
				continue
			}
			definition.Steps[i].Sandbox = sandbox
		}
		if err := a.store.Repos.Workflows.UpdateRunDefinition(ctx, run.ID, definition); err != nil {
			return domaintasks.Task{}, mapError(err)
		}
		if a.runStates != nil {
			a.runStates.MarkDirty(run.ID)
		}
	}
	return task, nil
}

// SetRunLoop changes only the outer execution mode, while the run is stopped.
func (a *Service) SetRunLoop(ctx context.Context, runID string, enabled bool) (domainworkflows.Run, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active[runID] != nil {
		return domainworkflows.Run{}, coded("run_invalid_state", "pause the run before changing loop mode")
	}
	run, err := a.store.Repos.Workflows.GetRun(ctx, runID)
	if err != nil {
		return run, mapError(err)
	}
	if run.Status != domainworkflows.RunPaused && run.Status != domainworkflows.RunCompleted && run.Status != domainworkflows.RunReady {
		return run, coded("run_invalid_state", "loop mode can only change while stopped")
	}
	run.LoopEnabled = enabled
	run.LoopRound = max(1, run.LoopRound)
	run.UpdatedAt = time.Now()
	return a.store.Repos.Workflows.UpdateRun(ctx, run, run.Revision)
}

func (a *Service) InterruptRun(ctx context.Context, runID string) (domainworkflows.Run, error) {
	a.mu.RLock()
	cancel := a.active[runID]
	a.mu.RUnlock()
	if cancel == nil {
		return domainworkflows.Run{}, coded("run_invalid_state", "run is not actively executing")
	}
	cancel()
	return a.store.Repos.Workflows.GetRun(ctx, runID)
}

func (a *Service) CancelRun(ctx context.Context, runID string) (domainworkflows.Run, error) {
	if a.isActive(runID) {
		return domainworkflows.Run{}, coded("run_invalid_state", "interrupt the active run before cancelling it")
	}
	run, err := a.orchestrator.CancelRun(ctx, runID)
	if err == nil {
		go a.reconcileQueueForRun(runID)
	}
	return run, mapError(err)
}

func (a *Service) ListRunsByTask(ctx context.Context, taskID string) ([]domainworkflows.Run, error) {
	return a.store.Repos.Workflows.ListRunsByTask(ctx, taskID)
}

func (a *Service) ListRuns(ctx context.Context, input ListRunsInput) (RunListPage, error) {
	workspaceID := strings.TrimSpace(input.WorkspaceID)
	if _, err := a.GetWorkspace(ctx, workspaceID); err != nil {
		return RunListPage{}, err
	}
	status := domainworkflows.RunStatus(strings.TrimSpace(input.Status))
	if status != "" {
		switch status {
		case domainworkflows.RunReady, domainworkflows.RunRunning, domainworkflows.RunPaused, domainworkflows.RunCompleted, domainworkflows.RunFailed, domainworkflows.RunCancelled:
		default:
			return RunListPage{}, coded("run_query_invalid_status", "run status filter is invalid")
		}
	}
	tasks, err := a.ListTasks(ctx, workspaceID)
	if err != nil {
		return RunListPage{}, err
	}
	keyword := strings.ToLower(strings.TrimSpace(input.Keyword))
	taskIDs := make([]string, 0, len(tasks))
	titleTaskIDs := make([]string, 0)
	taskByID := make(map[string]domaintasks.Task, len(tasks))
	for _, task := range tasks {
		taskIDs = append(taskIDs, task.ID)
		taskByID[task.ID] = task
		if keyword != "" && (strings.Contains(strings.ToLower(task.Title), keyword) || strings.Contains(strings.ToLower(task.ID), keyword)) {
			titleTaskIDs = append(titleTaskIDs, task.ID)
		}
	}
	page, err := a.store.Repos.Workflows.ListRuns(ctx, domainworkflows.RunListQuery{TaskIDs: taskIDs, TitleTaskIDs: titleTaskIDs, Status: status, Keyword: keyword, Cursor: strings.TrimSpace(input.Cursor), Limit: input.Limit})
	if errors.Is(err, repoworkflows.ErrInvalidRunCursor) {
		return RunListPage{}, coded("run_query_invalid_cursor", "run cursor is invalid")
	}
	if err != nil {
		return RunListPage{}, err
	}
	items := make([]RunListItem, 0, len(page.Items))
	for _, run := range page.Items {
		task, ok := taskByID[run.TaskID]
		if !ok {
			continue
		}
		items = append(items, RunListItem{Run: run, Task: task})
	}
	return RunListPage{Items: items, NextCursor: page.NextCursor, Total: page.Total}, nil
}

func (a *Service) ListRunEvents(ctx context.Context, runID string, afterSeq int64) ([]WorkflowEventView, error) {
	events, err := a.store.Repos.Workflows.ListEvents(ctx, runID, afterSeq, 1_000)
	if err != nil {
		return nil, err
	}
	out := make([]WorkflowEventView, 0, len(events))
	for _, event := range events {
		out = append(out, WorkflowEventView{RunID: event.RunID, Seq: event.Seq, Type: event.Type, StepID: event.StepID, Payload: string(event.Payload), At: event.At.Format(time.RFC3339Nano)})
	}
	return out, nil
}

func (a *Service) RespondPermission(input PermissionDecisionInput) error {
	runID, requestID, decision := strings.TrimSpace(input.RunID), strings.TrimSpace(input.RequestID), strings.TrimSpace(input.Decision)
	if found, err := a.remotePermissions.resolve(runID, requestID, decision); found {
		return err
	}
	err := a.runtimes.ResolvePermission(runID, requestID, decision)
	if err != nil && teamrun.IsSession(runID) {
		return a.forwardTeamReply("permission", input, err)
	}
	return err
}

func (a *Service) RespondUserInput(input UserInputResponseInput) error {
	runID, requestID := strings.TrimSpace(input.RunID), strings.TrimSpace(input.RequestID)
	response := agentrun.UserInputResponse{Answers: input.Answers, Cancelled: input.Cancelled}
	if found, err := a.remotePermissions.resolveUserInput(runID, requestID, response); found {
		return err
	}
	err := a.runtimes.ResolveUserInput(runID, requestID, response)
	if err != nil && teamrun.IsSession(runID) {
		return a.forwardTeamReply("input", input, err)
	}
	return err
}

func (a *Service) GetRunDetail(ctx context.Context, runID string) (RunDetail, error) {
	// Sample activity before reading state: a run that stops in between then
	// reports Active with its final state, never inactive with a stale one.
	active, lastError := a.isActive(runID), a.lastError(runID)
	run, err := a.store.Repos.Workflows.GetRun(ctx, runID)
	if err != nil {
		return RunDetail{}, coded("run_not_found", "run was not found")
	}
	workflow, err := a.store.Repos.Workflows.GetRunDefinition(ctx, runID)
	if err != nil {
		return RunDetail{}, err
	}
	task, err := a.store.Repos.Tasks.GetTask(ctx, run.TaskID)
	if err != nil {
		return RunDetail{}, err
	}
	workspace, err := a.store.Repos.Tasks.GetWorkspace(ctx, task.WorkspaceID)
	if err != nil {
		return RunDetail{}, err
	}
	stepRuns, err := a.store.Repos.Workflows.ListStepRuns(ctx, runID)
	if err != nil {
		return RunDetail{}, err
	}
	events, err := a.store.Repos.Workflows.ListEvents(ctx, runID, 0, 10_000)
	if err != nil {
		return RunDetail{}, err
	}
	instructions, err := a.store.Repos.Workflows.ListInstructions(ctx, runID)
	if err != nil {
		return RunDetail{}, err
	}
	// History remains readable even if its checkout has since been removed.
	if task.Worktree != nil {
		workspace.Path = task.Worktree.Path
		workspace.ID = "task:" + task.ID
	}
	detail := RunDetail{Run: run, Task: task, Workspace: workspace, Workflow: workflow, StepRuns: stepRuns, Events: make([]WorkflowEventView, 0, len(events)), RuntimeEvents: []RuntimeEventView{}, Instructions: instructions, Active: active, LastError: lastError}
	for _, event := range events {
		detail.Events = append(detail.Events, WorkflowEventView{RunID: event.RunID, Seq: event.Seq, Type: event.Type, StepID: event.StepID, Payload: string(event.Payload), At: event.At.Format(time.RFC3339Nano)})
	}
	dshHistory := make(dshHistoryCache)
	traeTools := map[string]map[string]string{}
	codexTools := map[string][]agentrun.CodexToolHistory{}
	for stepIndex, stepRun := range stepRuns {
		items, listErr := a.store.Repos.Workflows.ListRuntimeEvents(ctx, runID, stepRun.ID, 0, 10_000)
		if listErr != nil {
			return RunDetail{}, listErr
		}
		views, usage := foldRuntimeEventViewsForRuntime(stepRun.ID, items, needsUsageBackfill(detail.StepRuns[stepIndex]), agentrun.Runtime(stepRun.Runtime))
		restoreTraeToolArguments(views, traeTools)
		restoreCodexToolCalls(views, codexTools)
		applyUsageBackfill(&detail.StepRuns[stepIndex], usage)
		views = dshHistory.restore(&detail.StepRuns[stepIndex], views)
		detail.RuntimeEvents = append(detail.RuntimeEvents, views...)
	}
	detail.RuntimeEventsTotal = len(detail.RuntimeEvents)
	detail.RuntimeEvents, detail.RuntimeEventsOmittedBefore = windowRuntimeEvents(detail.RuntimeEvents, runtimeTranscriptWindow)
	return detail, nil
}

// windowRuntimeEvents keeps the newest slice of folded runtime events within
// limit, aligning the cut to a whole StepRun boundary when possible so opening
// a long conversation does not land mid-turn. It also returns the latest
// timestamp among omitted events so callers can hide earlier prompts and
// follow-ups until the full transcript is loaded.
func windowRuntimeEvents(events []RuntimeEventView, limit int) ([]RuntimeEventView, string) {
	if limit <= 0 || len(events) <= limit {
		return events, ""
	}
	cut := len(events) - limit
	if cut > 0 && events[cut].StepRunID != "" && events[cut-1].StepRunID == events[cut].StepRunID {
		next := cut + 1
		for next < len(events) && events[next].StepRunID == events[cut].StepRunID {
			next++
		}
		if next < len(events) {
			cut = next
		}
	}
	var omittedBefore time.Time
	for _, ev := range events[:cut] {
		if at, err := time.Parse(time.RFC3339Nano, ev.At); err == nil && at.After(omittedBefore) {
			omittedBefore = at
		}
	}
	cutoff := ""
	if !omittedBefore.IsZero() {
		cutoff = omittedBefore.Format(time.RFC3339Nano)
	}
	return events[cut:], cutoff
}

// GetRunTranscript returns the whole folded transcript, without the window
// GetRunDetail applies. It backs the frontend's "load earlier" control.
func (a *Service) GetRunTranscript(ctx context.Context, runID string) ([]RuntimeEventView, error) {
	stepRuns, err := a.store.Repos.Workflows.ListStepRuns(ctx, runID)
	if err != nil {
		return nil, err
	}
	out := []RuntimeEventView{}
	dshHistory := make(dshHistoryCache)
	traeTools := map[string]map[string]string{}
	codexTools := map[string][]agentrun.CodexToolHistory{}
	for _, stepRun := range stepRuns {
		items, listErr := a.store.Repos.Workflows.ListRuntimeEvents(ctx, runID, stepRun.ID, 0, 10_000)
		if listErr != nil {
			return nil, listErr
		}
		views, _ := foldRuntimeEventViews(stepRun.ID, items, false)
		restoreTraeToolArguments(views, traeTools)
		restoreCodexToolCalls(views, codexTools)
		views = dshHistory.restore(&stepRun, views)
		out = append(out, views...)
	}
	return out, nil
}

// needsUsageBackfill reports whether a step run predates the detailed usage
// fields. A run finished by the current code writes them at completion, so the
// derivation below is a compatibility layer for old data — and skipping it lets
// the fold pass ignore Raw entirely for everything written since.
func needsUsageBackfill(stepRun domainworkflows.StepRun) bool {
	return stepRun.InputTokens == 0 && stepRun.OutputTokens == 0 &&
		stepRun.CachedInputTokens == 0 && stepRun.CacheCreationInputTokens == 0 &&
		stepRun.ReasoningOutputTokens == 0
}

// applyUsageBackfill fills in a step run's token breakdown from what the fold
// pass recovered. It only ever raises a value, so a partially populated step run
// keeps whatever it already recorded.
func applyUsageBackfill(stepRun *domainworkflows.StepRun, usage agentrun.Usage) {
	if usage.InputTokens > stepRun.InputTokens {
		stepRun.InputTokens = usage.InputTokens
	}
	if usage.OutputTokens > stepRun.OutputTokens {
		stepRun.OutputTokens = usage.OutputTokens
	}
	if usage.CachedInputTokens > stepRun.CachedInputTokens {
		stepRun.CachedInputTokens = usage.CachedInputTokens
	}
	if usage.CacheCreationInputTokens > stepRun.CacheCreationInputTokens {
		stepRun.CacheCreationInputTokens = usage.CacheCreationInputTokens
	}
	if usage.ReasoningOutputTokens > stepRun.ReasoningOutputTokens {
		stepRun.ReasoningOutputTokens = usage.ReasoningOutputTokens
	}
}

func usageFromRuntimeRaw(raw string) (agentrun.Usage, bool) {
	var envelope struct {
		Type  string `json:"type"`
		Usage struct {
			InputTokens              int `json:"input_tokens"`
			CachedInputTokens        int `json:"cached_input_tokens"`
			CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int `json:"cache_read_input_tokens"`
			OutputTokens             int `json:"output_tokens"`
			ReasoningOutputTokens    int `json:"reasoning_output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal([]byte(raw), &envelope) != nil {
		return agentrun.Usage{}, false
	}
	switch envelope.Type {
	case "turn.completed":
		return agentrun.Usage{
			InputTokens:           envelope.Usage.InputTokens,
			CachedInputTokens:     envelope.Usage.CachedInputTokens,
			OutputTokens:          envelope.Usage.OutputTokens,
			ReasoningOutputTokens: envelope.Usage.ReasoningOutputTokens,
		}, true
	case "result":
		return agentrun.Usage{
			InputTokens:              envelope.Usage.InputTokens + envelope.Usage.CacheCreationInputTokens + envelope.Usage.CacheReadInputTokens,
			CachedInputTokens:        envelope.Usage.CacheReadInputTokens,
			CacheCreationInputTokens: envelope.Usage.CacheCreationInputTokens,
			OutputTokens:             envelope.Usage.OutputTokens,
		}, true
	default:
		return grokUsageFromRuntimeRaw(raw)
	}
}

// grokUsageFromRuntimeRaw recovers runs written before the ACP adapter read
// usage from session/prompt responses. Those records have no structured usage
// event, but the original response is still preserved on the result event.
func grokUsageFromRuntimeRaw(raw string) (agentrun.Usage, bool) {
	var envelope struct {
		Result struct {
			Meta struct {
				Usage struct {
					InputTokens              int `json:"inputTokens"`
					OutputTokens             int `json:"outputTokens"`
					CachedReadTokens         int `json:"cachedReadTokens"`
					CachedInputTokens        int `json:"cachedInputTokens"`
					CacheCreationTokens      int `json:"cacheCreationTokens"`
					CacheCreationInputTokens int `json:"cacheCreationInputTokens"`
					ReasoningTokens          int `json:"reasoningTokens"`
					ReasoningOutputTokens    int `json:"reasoningOutputTokens"`
				} `json:"usage"`
			} `json:"_meta"`
		} `json:"result"`
	}
	if json.Unmarshal([]byte(raw), &envelope) != nil {
		return agentrun.Usage{}, false
	}
	fields := envelope.Result.Meta.Usage
	usage := agentrun.Usage{
		InputTokens:              fields.InputTokens,
		CachedInputTokens:        max(fields.CachedReadTokens, fields.CachedInputTokens),
		CacheCreationInputTokens: max(fields.CacheCreationTokens, fields.CacheCreationInputTokens),
		OutputTokens:             fields.OutputTokens,
		ReasoningOutputTokens:    max(fields.ReasoningTokens, fields.ReasoningOutputTokens),
	}
	return usage, usage != (agentrun.Usage{})
}

// foldRuntimeEventViews collapses a step's stored events into the transcript
// the UI renders. When withUsage is set it also reports the last usage it saw,
// in the same pass: a stored payload is several kilobytes of provider JSON, and
// decoding the whole file once per thing we want out of it made opening a run
// cost three passes over the same megabytes.
func foldRuntimeEventViews(stepRunID string, items []domainworkflows.RuntimeEvent, withUsage bool) ([]RuntimeEventView, agentrun.Usage) {
	return foldRuntimeEventViewsForRuntime(stepRunID, items, withUsage, "")
}

func foldRuntimeEventViewsForRuntime(stepRunID string, items []domainworkflows.RuntimeEvent, withUsage bool, runtime agentrun.Runtime) ([]RuntimeEventView, agentrun.Usage) {
	views := make([]RuntimeEventView, 0, len(items))
	streamIndexes := make(map[string]int)
	queueIndex := -1
	var usage agentrun.Usage
	parseUsage := usageFromRuntimeRaw
	if runtime == agentrun.RuntimeAgy {
		parseUsage = agentrun.AgyUsageFromRaw
	}
	for _, item := range items {
		var event agentrun.Event
		if json.Unmarshal(item.Payload, &event) != nil {
			continue
		}
		event.FileChanges = agentrun.FileChangesFromEvent(event)
		if withUsage {
			if event.Usage != nil {
				usage = *event.Usage
			} else if event.Raw != "" {
				if found, ok := parseUsage(event.Raw); ok {
					usage = found
				}
			}
		}
		at := item.At
		if !event.At.IsZero() {
			at = event.At
		}
		view := RuntimeEventView{StepRunID: stepRunID, Seq: item.Seq, Kind: string(event.Kind), StreamID: event.StreamID, Revision: event.Revision, Text: event.Text, Failed: event.Failed, Permission: event.Permission, PermissionDecision: event.PermissionDecision, UserInput: event.UserInput, UserInputResponse: event.UserInputResponse, FileChanges: event.FileChanges, At: at.Format(time.RFC3339Nano)}
		if event.Kind == agentrun.KindQueueStatus {
			view.QueueUpdatedAt = view.At
			if queueIndex >= 0 {
				view.At, view.Seq = views[queueIndex].At, views[queueIndex].Seq
				views[queueIndex] = view
			} else {
				queueIndex = len(views)
				views = append(views, view)
			}
			continue
		}
		if event.StreamID != "" && event.Kind == agentrun.KindToolUse && event.Phase == "" {
			key := string(event.Kind) + "/" + event.StreamID
			if index, exists := streamIndexes[key]; exists {
				view.At, view.Seq = views[index].At, views[index].Seq
				views[index] = view
			} else {
				streamIndexes[key] = len(views)
				views = append(views, view)
			}
			continue
		}
		if event.StreamID == "" || event.Phase == "" {
			views = append(views, view)
			continue
		}
		index, exists := streamIndexes[event.StreamID]
		if !exists {
			view.Streaming = event.Phase != agentrun.StreamEnd
			if event.Phase == agentrun.StreamStart {
				view.Text = ""
			}
			streamIndexes[event.StreamID] = len(views)
			views = append(views, view)
			continue
		}
		current := views[index]
		switch event.Phase {
		case agentrun.StreamDelta:
			current.Text += event.Text
		case agentrun.StreamSnapshot, agentrun.StreamEnd:
			current.Text = event.Text
		}
		current.Kind = string(event.Kind)
		current.Revision = event.Revision
		current.Streaming = event.Phase != agentrun.StreamEnd
		current.Failed = current.Failed || event.Failed
		current.At = view.At
		views[index] = current
	}
	return views, usage
}

func (a *Service) dispatch(runID string, execute func(context.Context) (domainworkflows.Run, error)) {
	runCtx, cancel := context.WithCancel(a.rootCtx)
	a.mu.Lock()
	delete(a.lastErrors, runID)
	a.active[runID] = cancel
	a.mu.Unlock()
	a.markRunStateDirty(runID)
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer func() {
			if a.runStreams != nil {
				a.runStreams.ClearRun(runID)
			}
		}()
		_, err := execute(runCtx)
		a.mu.Lock()
		delete(a.active, runID)
		if err != nil && !errors.Is(err, context.Canceled) {
			a.lastErrors[runID] = mapError(err).Error()
		}
		a.mu.Unlock()
		a.resumePendingFollowUp(runID)
		// active is repository-adjacent state (isActive reads it directly) but
		// lives outside the WorkflowRepository the notifier decorates, so its
		// transitions need their own push. Without this, a paused run's Resume
		// button stays disabled for the run's InterruptGrace window (10s by
		// default) after the underlying goroutine actually stops — the run
		// already reports status "paused", but active only flips to false here,
		// and nothing else re-reads it until the window regains focus. From the
		// user's side that reads as "the button needs two clicks": the first
		// lands on a still-disabled button before this fires.
		a.markRunStateDirty(runID)
		a.reconcileQueueForRun(runID)
		a.refineTaskTitleAfterRun(runID)
	}()
}

func (a *Service) markRunStateDirty(runID string) {
	if a.runStates != nil {
		a.runStates.MarkDirty(runID)
	}
}

func (a *Service) isActive(runID string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.active[runID] != nil
}
func (a *Service) lastError(runID string) string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.lastErrors[runID]
}

func workspaceID(path string) string {
	slug := regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(filepath.Base(path)), "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		slug = "workspace"
	}
	sum := sha256.Sum256([]byte(filepath.Clean(path)))
	return fmt.Sprintf("%s-%x", slug, sum[:6])
}

func randomID(prefix string) string {
	bytes := make([]byte, 8)
	if _, err := rand.Read(bytes); err != nil {
		return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	}
	return prefix + "_" + hex.EncodeToString(bytes)
}

func mapError(err error) error {
	if err == nil {
		return nil
	}
	var appErr Error
	if errors.As(err, &appErr) {
		return err
	}
	if errors.Is(err, domainworkflows.ErrInvalidRunState) {
		return coded("run_invalid_state", err.Error())
	}
	if errors.Is(err, repoworkflows.ErrStateConflict) {
		return coded("workflow_state_conflict", err.Error())
	}
	if errors.Is(err, repoworkflows.ErrRunNotFound) {
		return coded("run_not_found", err.Error())
	}
	if errors.Is(err, workspacelock.ErrLocked) {
		return coded("workspace_locked", err.Error())
	}
	if strings.Contains(err.Error(), "runtime") && strings.Contains(err.Error(), "unavailable") {
		return coded("runtime_unavailable", err.Error())
	}
	return err
}

// WorkflowTemplates returns the built-in workflows other than the direct Agent,
// as starting points for new user workflows.
func WorkflowTemplates() []domainworkflows.Definition {
	return builtinDefinitions()[1:]
}

func builtinDefinitions() []domainworkflows.Definition {
	rework := domainworkflows.EdgeRework
	return []domainworkflows.Definition{
		{ID: directAgentWorkflowID, Name: "单 Agent 完成", Description: "由选定的 coding agent 持续执行任务，需要时暂停给人处理。", Steps: []domainworkflows.Step{
			{ID: "execute", Name: "执行", Runtime: "codex", Sandbox: "workspace-write"},
		}},
		{ID: "implement_review", Name: "实现与审查", Description: "Codex 实现，Claude Code 审查；不通过就带着意见回到实现。",
			Layout: domainworkflows.Layout{Nodes: map[string]domainworkflows.Point{"implement": {X: 80, Y: 120}, "review": {X: 380, Y: 120}}},
			Steps: []domainworkflows.Step{
				{ID: "implement", Name: "实现", Runtime: "codex", Sandbox: "workspace-write", Prompt: "实现需求并运行相关测试。"},
				{ID: "review", Name: "审查", Runtime: "claude", Model: "sonnet", Sandbox: "read-only", Prompt: "独立审查当前改动：需求是否满足、有没有缺陷和风险、测试是否充分。有必须修改的问题就返工给实现。"},
			},
			Edges: []domainworkflows.Edge{{From: "implement", To: "review"}, {From: "review", To: "implement", Kind: rework}},
		},
		{ID: "design_to_pr", Name: "设计到 PR", Description: "Opus 设计，Codex 实现，Sonnet 审查，Modu 跑 E2E 并提交 PR；任一环节不通过就带着细节退回。",
			Layout: domainworkflows.Layout{Nodes: map[string]domainworkflows.Point{"design": {X: 60, Y: 140}, "implement": {X: 320, Y: 140}, "review": {X: 580, Y: 140}, "e2e": {X: 840, Y: 140}, "pr": {X: 1100, Y: 140}}},
			Steps: []domainworkflows.Step{
				{ID: "design", Name: "架构设计", Runtime: "claude", Model: "opus", Sandbox: "read-only", Prompt: "阅读相关代码，给出实现方案：要改哪些模块、接口和数据结构、关键取舍和风险、怎么验证。不要写代码。"},
				{ID: "implement", Name: "实现", Runtime: "codex", Sandbox: "workspace-write", Prompt: "按设计方案实现，补齐测试并确保本地通过。"},
				{ID: "review", Name: "代码审查", Runtime: "claude", Model: "sonnet", Sandbox: "read-only", Prompt: "对照设计方案审查当前改动。实现问题返工给实现；方案本身有问题返工给架构设计。"},
				{ID: "e2e", Name: "E2E 测试", Runtime: "modu", Sandbox: "workspace-write", Prompt: "运行项目的端到端测试并检查关键流程。失败时把失败用例、日志和复现步骤返工给实现。"},
				{ID: "pr", Name: "提交 PR", Runtime: "modu", Sandbox: "workspace-write", Prompt: "新建分支，按仓库规范提交改动，推送并创建 Pull Request，在描述里写清楚改了什么和怎么验证的。"},
			},
			Edges: []domainworkflows.Edge{
				{From: "design", To: "implement"}, {From: "implement", To: "review"}, {From: "review", To: "e2e"}, {From: "e2e", To: "pr"},
				{From: "review", To: "implement", Kind: rework}, {From: "review", To: "design", Kind: rework}, {From: "e2e", To: "implement", Kind: rework},
			},
		},
		{ID: "parallel_review", Name: "并行审查", Description: "安全与测试两路只读审查同时进行，全部完成后汇总落地修改。",
			Layout: domainworkflows.Layout{Nodes: map[string]domainworkflows.Point{"security": {X: 80, Y: 60}, "tests": {X: 80, Y: 240}, "synthesis": {X: 420, Y: 150}}},
			Steps: []domainworkflows.Step{
				{ID: "security", Name: "安全审查", Runtime: "codex", Sandbox: "read-only", Prompt: "独立检查安全风险并给出可操作建议。"},
				{ID: "tests", Name: "测试审查", Runtime: "claude", Sandbox: "read-only", Prompt: "独立检查测试覆盖、并发和回归风险。"},
				{ID: "synthesis", Name: "汇总落地", Runtime: "codex", Sandbox: "workspace-write", Prompt: "结合两路审查结果实施修改并验证。"},
			},
			Edges: []domainworkflows.Edge{{From: "security", To: "synthesis"}, {From: "tests", To: "synthesis"}},
		},
	}
}

func restoreTraeToolArguments(views []RuntimeEventView, cache map[string]map[string]string) {
	session := ""
	needed := false
	for _, view := range views {
		if view.Kind == string(agentrun.KindStarted) {
			session = view.Text
		}
		if view.Kind == string(agentrun.KindToolUse) && strings.HasPrefix(view.StreamID, "trae-tool-") && !strings.ContainsAny(view.Text, " \n\t") {
			needed = true
		}
	}
	if !needed || session == "" {
		return
	}
	tools, ok := cache[session]
	if !ok {
		tools = agentrun.ReadTraeToolHistory(session)
		cache[session] = tools
	}
	for i := range views {
		view := &views[i]
		if view.Kind != string(agentrun.KindToolUse) || strings.ContainsAny(view.Text, " \n\t") {
			continue
		}
		if text := tools[view.StreamID]; text != "" {
			view.Text = text
			view.Revision++
		}
	}
}
