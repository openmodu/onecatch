// Package worker contains the trusted-network remote Agent worker protocol and
// the coordinator-side worker registry.
package worker

import (
	"time"

	domainworkspaces "github.com/openmodu/onecatch/internal/domain/workspaces"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"github.com/openmodu/onecatch/internal/usecase/agentrun/seam"
)

const MaxRunDuration = 24 * time.Hour

type Config struct {
	SyncLocal               bool      `json:"syncLocal"`
	Provider                string    `json:"provider,omitempty"`
	RemotePath              string    `json:"remotePath,omitempty"`
	ID                      string    `json:"id"`
	Name                    string    `json:"name"`
	BaseURL                 string    `json:"baseUrl"`
	Token                   string    `json:"token"`
	CAFile                  string    `json:"caFile,omitempty"`
	ClientCertFile          string    `json:"clientCertFile,omitempty"`
	ClientKeyFile           string    `json:"clientKeyFile,omitempty"`
	ServerName              string    `json:"serverName,omitempty"`
	ServerCertificateSHA256 string    `json:"serverCertificateSha256,omitempty"`
	Enabled                 bool      `json:"enabled"`
	CreatedAt               time.Time `json:"createdAt"`
	UpdatedAt               time.Time `json:"updatedAt"`
}

type Input struct {
	SyncLocal               bool   `json:"syncLocal"`
	Provider                string `json:"provider,omitempty"`
	RemotePath              string `json:"remotePath,omitempty"`
	ID                      string `json:"id"`
	Name                    string `json:"name"`
	BaseURL                 string `json:"baseUrl"`
	Token                   string `json:"token,omitempty"`
	CAFile                  string `json:"caFile,omitempty"`
	ClientCertFile          string `json:"clientCertFile,omitempty"`
	ClientKeyFile           string `json:"clientKeyFile,omitempty"`
	ServerName              string `json:"serverName,omitempty"`
	ServerCertificateSHA256 string `json:"serverCertificateSha256,omitempty"`
	Enabled                 bool   `json:"enabled"`
}

type UpdateInput struct {
	SyncLocal               bool   `json:"syncLocal"`
	Provider                string `json:"provider,omitempty"`
	RemotePath              string `json:"remotePath,omitempty"`
	ID                      string `json:"id"`
	Name                    string `json:"name"`
	BaseURL                 string `json:"baseUrl"`
	CAFile                  string `json:"caFile,omitempty"`
	ClientCertFile          string `json:"clientCertFile,omitempty"`
	ClientKeyFile           string `json:"clientKeyFile,omitempty"`
	ServerName              string `json:"serverName,omitempty"`
	ServerCertificateSHA256 string `json:"serverCertificateSha256,omitempty"`
	Enabled                 bool   `json:"enabled"`
}

type Info struct {
	SyncLocal               bool      `json:"syncLocal"`
	Provider                string    `json:"provider,omitempty"`
	RemotePath              string    `json:"remotePath,omitempty"`
	ID                      string    `json:"id"`
	Name                    string    `json:"name"`
	BaseURL                 string    `json:"baseUrl"`
	CAFile                  string    `json:"caFile,omitempty"`
	ClientCertFile          string    `json:"clientCertFile,omitempty"`
	ClientKeyFile           string    `json:"clientKeyFile,omitempty"`
	ServerName              string    `json:"serverName,omitempty"`
	ServerCertificateSHA256 string    `json:"serverCertificateSha256,omitempty"`
	Enabled                 bool      `json:"enabled"`
	HasToken                bool      `json:"hasToken"`
	CreatedAt               time.Time `json:"createdAt"`
	UpdatedAt               time.Time `json:"updatedAt"`
}

type Health struct {
	OS              string          `json:"os,omitempty"`
	Arch            string          `json:"arch,omitempty"`
	Active          int             `json:"active,omitempty"`
	Capacity        int             `json:"capacity,omitempty"`
	DefaultRuntime  string          `json:"defaultRuntime,omitempty"`
	DefaultSandbox  string          `json:"defaultSandbox,omitempty"`
	WorkerID        string          `json:"workerId"`
	Name            string          `json:"name"`
	ProtocolVersion int             `json:"protocolVersion"`
	Runtimes        map[string]bool `json:"runtimes"`
	Capabilities    map[string]bool `json:"capabilities"`
}

type PairRequest struct {
	Code string `json:"code"`
}

type PairResult struct {
	WorkerID                string          `json:"workerId"`
	Name                    string          `json:"name"`
	Token                   string          `json:"token"`
	ProtocolVersion         int             `json:"protocolVersion"`
	Runtimes                map[string]bool `json:"runtimes"`
	Capabilities            map[string]bool `json:"capabilities"`
	ServerCertificateSHA256 string          `json:"serverCertificateSha256,omitempty"`
}

type PermissionResponse struct {
	Decision string `json:"decision"`
}

type PatchAckRequest struct {
	Digest string `json:"digest"`
}

type WorkspaceMapping struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Path      string `json:"path"`
	RemoteURL string `json:"remoteUrl,omitempty"`
	Revision  string `json:"revision,omitempty"`
	Managed   bool   `json:"managed,omitempty"`
	// Shared marks a mapping this worker serves but does not own — a project
	// the desktop hosting it already had. The phone can run against it; only
	// the desktop can change or remove it.
	Shared bool `json:"shared,omitempty"`
	// RemoteHost names the machine a shared Remote FS project lives on, so the
	// phone can tell a project on the desktop from one the desktop reaches over
	// SSH. Empty for anything on the worker's own disk.
	RemoteHost string    `json:"remoteHost,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// SharedWorkspace is a project the process hosting this worker already has.
// The worker serves it without owning it, and everything about where it lives
// stays server-side: the phone only ever sees Mapping.
type SharedWorkspace struct {
	Mapping WorkspaceMapping
	// Remote redirects the agent's commands and filesystem to another machine.
	// It is set for a Remote FS project, whose files never existed here.
	Remote *seam.Target
	// Git runs git where the workspace actually lives. Nil means this machine.
	Git GitRunner
	// Inspector reads the workspace's git state from wherever it lives. Nil
	// falls back to the worker's own inspector.
	Inspector GitInspector
}

type WorkspacePrepareRequest struct {
	Name      string `json:"name,omitempty"`
	Path      string `json:"path,omitempty"`
	RemoteURL string `json:"remoteUrl,omitempty"`
	Revision  string `json:"revision,omitempty"`
}

type WorkspacePrepareResult struct {
	Mapping WorkspaceMapping             `json:"mapping"`
	Git     domainworkspaces.GitSnapshot `json:"git"`
}

// WorkspacePatch is the complete Git worktree delta produced by a writable
// remote run. Data carries a binary-capable git patch using Encoding;
// BaseRevision and Digest keep application and cleanup fail-closed when either
// worktree moved.
type WorkspacePatch struct {
	BaseRevision   string   `json:"baseRevision"`
	Digest         string   `json:"digest"`
	Encoding       string   `json:"encoding,omitempty"`
	Data           string   `json:"data"`
	UntrackedPaths []string `json:"untrackedPaths,omitempty"`
}

type ExecuteRequest struct {

	// RunID correlates this execution with an interrupt call. The coordinator
	// generates it; the worker keys its in-flight run registry on it so
	// POST /v1/runs/{runID}/interrupt can find and stop the right run.
	RunID                 string           `json:"runId"`
	WorkspaceID           string           `json:"workspaceId"`
	Runtime               agentrun.Runtime `json:"runtime"`
	Model                 string           `json:"model,omitempty"`
	ReasoningEffort       string           `json:"reasoningEffort,omitempty"`
	ServiceTier           string           `json:"serviceTier,omitempty"`
	Provider              string           `json:"provider,omitempty"`
	Sandbox               agentrun.Sandbox `json:"sandbox"`
	Prompt                string           `json:"prompt"`
	ResumeSessionID       string           `json:"resumeSessionId,omitempty"`
	EnvironmentAllowlist  []string         `json:"environmentAllowlist"`
	TimeoutSeconds        int              `json:"timeoutSeconds,omitempty"`
	InterruptGraceSeconds int              `json:"interruptGraceSeconds,omitempty"`
	BaseRevision          string           `json:"baseRevision,omitempty"`
	SyncChanges           bool             `json:"syncChanges,omitempty"`
}

// Frame is one line of the NDJSON execute stream. Exactly one field is set: a
// run emits many Event frames as work happens, then a single terminal frame —
// Result on completion (or graceful interrupt) or Error on failure. Streaming
// the events as they occur, rather than buffering them into one response, is
// what lets the coordinator's UI show a remote run live, the same as a local one.
type Frame struct {
	Event  *agentrun.Event  `json:"event,omitempty"`
	Patch  *WorkspacePatch  `json:"patch,omitempty"`
	Result *agentrun.Result `json:"result,omitempty"`
	Error  *RemoteError     `json:"error,omitempty"`
}

type RemoteError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e RemoteError) Error() string { return e.Code + ": " + e.Message }
