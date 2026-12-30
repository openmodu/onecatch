package mobile

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	access "github.com/openmodu/onecatch/internal/domain/sandbox"
	"github.com/openmodu/onecatch/internal/service/worker"
)

// WatchRun follows one open conversation. Keep any pages loaded before the
// live window, and never let a cancelled stream overwrite a later action.
func (s *Service) WatchRun(ctx context.Context, workerID, id string, receive func(RunView)) error {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return err
	}
	// The host owns durable history. Keep live revisions in memory and
	// checkpoint the latest view on completion, disconnect or navigation.
	dirty := false
	defer func() {
		if dirty {
			s.mu.Lock()
			_ = s.persistRunsLocked()
			s.mu.Unlock()
		}
	}()
	return s.client.WatchSharedRun(ctx, config, id, func(view RunView) {
		s.mu.Lock()
		state := s.runs[id]
		if ctx.Err() != nil || state == nil || !state.view.Shared || state.view.WorkerID != workerID {
			s.mu.Unlock()
			return
		}
		view.WorkerID, view.Shared = workerID, true
		view = mergeTranscriptWindow(state.view, view)
		dirty = s.cacheSharedRunLocked(config, view) || dirty
		s.mu.Unlock()
		receive(view)
	})
}

func (s *Service) cacheSharedRun(config worker.Config, view RunView) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cacheSharedRunLocked(config, view) {
		_ = s.persistRunsLocked()
	}
}

const maxCachedSharedTranscripts = 4

func (s *Service) cacheSharedRunLocked(config worker.Config, view RunView) bool {
	view.WorkerID = config.ID
	view.Shared = true
	view.UpdatedAt = runActivityTime(view)
	previous := s.runs[view.ID]
	s.runs[view.ID] = &runState{config: config, view: copyRunView(view), window: view.EventsOffset, cachedAt: time.Now()}
	s.trimCachedSharedTranscriptsLocked(view.ID)
	// Persisting rewrites the whole history file. That is nothing on a laptop
	// and real work on a phone, so a refresh that changed nothing skips it.
	return previous == nil || !sameCachedRun(previous.view, view)
}

// trimCachedSharedTranscriptsLocked bounds how many shared conversations retain
// full event arrays in memory and runs.json. Metadata stays intact for instant
// inbox listings, while older transcripts are fetched on demand by GetRun.
func (s *Service) trimCachedSharedTranscriptsLocked(keepID string) bool {
	type entry struct {
		id string
		at time.Time
	}
	var cached []entry
	for id, state := range s.runs {
		if !state.view.Shared || len(state.view.Events) == 0 || id == keepID {
			continue
		}
		at := state.cachedAt
		if at.IsZero() {
			at = runActivityTime(state.view)
		}
		cached = append(cached, entry{id: id, at: at})
	}
	limit := maxCachedSharedTranscripts
	if keepID != "" {
		if st := s.runs[keepID]; st != nil && st.view.Shared && len(st.view.Events) > 0 {
			limit--
		}
	}
	if limit < 0 {
		limit = 0
	}
	if len(cached) <= limit {
		return false
	}
	slices.SortFunc(cached, func(a, b entry) int {
		return b.at.Compare(a.at)
	})
	trimmed := false
	for _, evict := range cached[limit:] {
		if state := s.runs[evict.id]; state != nil {
			state.view.Events = nil
			state.view.EventsOffset = 0
			state.window = 0
			trimmed = true
		}
	}
	return trimmed
}

// RenameConversation and DeleteConversation act on every run of a session at
// once, because a conversation is what the phone lists. A shared one is the
// host's record, so the host decides; a phone-only one lives here alone.
func (s *Service) RenameConversation(ctx context.Context, conversationID, title string) error {
	title = strings.TrimSpace(title)
	if title == "" || len([]rune(title)) > 160 {
		return worker.RemoteError{Code: "mobile_title_invalid", Message: "title must contain 1 to 160 characters"}
	}
	config, runs, shared := s.conversationRuns(conversationID)
	if len(runs) == 0 {
		return worker.RemoteError{Code: "mobile_run_not_found", Message: "conversation was not found on this device"}
	}
	if shared {
		if err := s.client.RenameSharedConversation(ctx, config, conversationID, title); err != nil {
			return err
		}
	}
	s.mu.Lock()
	now := time.Now().UTC()
	for _, id := range runs {
		if state := s.runs[id]; state != nil {
			state.view.Title = title
			if now.After(state.view.UpdatedAt) {
				state.view.UpdatedAt = now
			}
		}
	}
	_ = s.persistRunsLocked()
	s.mu.Unlock()
	return nil
}

func (s *Service) SetConversationSandbox(ctx context.Context, conversationID, sandbox string) error {
	sandbox = strings.TrimSpace(sandbox)
	if !access.Valid(sandbox) {
		return worker.RemoteError{Code: "phone_sandbox_invalid", Message: "invalid permission for this task"}
	}
	config, runs, shared := s.conversationRuns(conversationID)
	if len(runs) == 0 {
		return worker.RemoteError{Code: "mobile_run_not_found", Message: "conversation was not found on this device"}
	}
	for _, id := range runs {
		s.mu.RLock()
		running := s.runs[id] != nil && s.runs[id].view.Status == "running"
		s.mu.RUnlock()
		if running {
			return worker.RemoteError{Code: "mobile_run_active", Message: "stop the running turn before changing permissions"}
		}
	}
	if !shared {
		return worker.RemoteError{Code: "phone_sandbox_unsupported", Message: "host does not support per-session permissions"}
	}
	config, err := s.enabledWorker(ctx, config.ID)
	if err != nil {
		return err
	}
	if err := s.client.SetSharedConversationSandbox(ctx, config, conversationID, sandbox); err != nil {
		return err
	}
	s.mu.Lock()
	now := time.Now().UTC()
	for _, id := range runs {
		if state := s.runs[id]; state != nil {
			state.view.Sandbox = sandbox
			if now.After(state.view.UpdatedAt) {
				state.view.UpdatedAt = now
			}
		}
	}
	_ = s.persistRunsLocked()
	s.mu.Unlock()
	return nil
}

func (s *Service) DeleteConversation(ctx context.Context, conversationID string) error {
	config, runs, shared := s.conversationRuns(conversationID)
	if len(runs) == 0 {
		return worker.RemoteError{Code: "mobile_run_not_found", Message: "conversation was not found on this device"}
	}
	for _, id := range runs {
		s.mu.RLock()
		running := s.runs[id] != nil && s.runs[id].view.Status == "running"
		s.mu.RUnlock()
		if running {
			return worker.RemoteError{Code: "mobile_run_active", Message: "stop the running turn before deleting this conversation"}
		}
	}
	if shared {
		if err := s.client.RemoveSharedConversation(ctx, config, conversationID); err != nil {
			return err
		}
	}
	s.mu.Lock()
	for _, id := range runs {
		delete(s.runs, id)
	}
	_ = s.persistRunsLocked()
	s.mu.Unlock()
	return nil
}

// conversationRuns collects a session's runs, the worker that owns them and
// whether the host is the one holding the record.
func (s *Service) conversationRuns(conversationID string) (worker.Config, []string, bool) {
	conversationID = strings.TrimSpace(conversationID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	var config worker.Config
	ids := []string{}
	shared := false
	for id, state := range s.runs {
		if state.view.ConversationID != conversationID && state.view.ID != conversationID {
			continue
		}
		ids = append(ids, id)
		if state.view.Shared {
			config, shared = state.config, true
		}
	}
	return config, ids, shared
}

func sameCachedRun(left, right RunView) bool {
	if !sameRunMetadata(left, right) || len(left.Events) != len(right.Events) ||
		left.EventsOffset != right.EventsOffset || left.EventsTotal != right.EventsTotal {
		return false
	}
	if left.Result == nil || right.Result == nil {
		return left.Result == right.Result
	}
	return *left.Result == *right.Result
}

// syncSharedRuns adopts the host's history. The phone polls it every couple of
// seconds, so a sync that outlives its interval must not stack: a queue of
// syncs holding syncMu is what starves GetRun, and a conversation whose body
// never arrives renders as its prompt and final message alone.
func (s *Service) syncSharedRuns(ctx context.Context) {
	if !s.syncMu.TryLock() {
		return
	}
	defer s.syncMu.Unlock()
	workers, err := s.registry.List(ctx)
	if err != nil {
		return
	}
	for _, info := range workers {
		_, _ = s.syncHost(ctx, info.ID)
	}
}

// HostSnapshot contains only projects and runs shared by the selected desktop.
type HostSnapshot struct {
	DefaultRuntime string
	DefaultSandbox string
	TeamSupported  bool
	Projects       []worker.WorkspaceMapping
	Runtimes       map[string]bool
	Runs           []RunView
}

// RefreshHost reports connection errors so the UI can distinguish an offline
// desktop from a successful sync with no conversations.
func (s *Service) RefreshHost(ctx context.Context, id string) (HostSnapshot, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	host, err := s.syncHost(ctx, id)
	host.Runs = s.CachedHostRuns(id)
	return host, err
}

// CachedHostRuns returns only shared summaries for this computer. The project
// list and default session access come from a live sync.
func (s *Service) CachedHostRuns(id string) []RunView {
	var runs []RunView
	for _, run := range s.runSummaries() {
		if run.WorkerID == id && run.Shared {
			runs = append(runs, run)
		}
	}
	return runs
}

func (s *Service) syncHost(ctx context.Context, id string) (HostSnapshot, error) {
	var host HostSnapshot
	config, err := s.enabledWorker(ctx, id)
	if err != nil {
		return host, err
	}
	health, err := s.client.Health(ctx, config)
	if err != nil {
		return host, err
	}
	if !health.Capabilities["sharedRuns"] {
		return host, errors.New("电脑未开启任务共享")
	}
	mappings, err := s.client.ListWorkspaces(ctx, config)
	if err != nil {
		return host, err
	}
	host.Runtimes = health.Runtimes
	host.DefaultRuntime = health.DefaultRuntime
	host.DefaultSandbox = health.DefaultSandbox
	host.TeamSupported = health.Capabilities["team"]
	sharedWorkspaces := map[string]bool{}
	for _, mapping := range mappings {
		if mapping.Shared {
			host.Projects = append(host.Projects, mapping)
			sharedWorkspaces[mapping.ID] = true
		}
	}
	// Upload historical phone-only runs once before adopting host history.
	// A failed import leaves the original local record untouched for retry.
	s.mu.RLock()
	legacy := s.runViewsLocked()
	s.mu.RUnlock()
	for i := len(legacy) - 1; i >= 0; i-- {
		view := legacy[i]
		if view.Shared || view.WorkerID != config.ID || view.Status == "running" || !sharedWorkspaces[view.WorkspaceID] {
			continue
		}
		imported, err := s.client.ImportSharedRun(ctx, config, view)
		if err == nil {
			s.cacheSharedRun(config, imported)
		}
	}
	// Anything this device caches from here on — a turn the reader just
	// started — is newer than the listing below and survives the sweep.
	listedAt := time.Now()
	views := []RunView{}
	cursor := ""

	for {
		page, err := s.client.ListSharedRuns(ctx, config, cursor)
		if err != nil {
			return host, err
		}
		views = append(views, page.Items...)
		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == cursor {
			return host, errors.New("重复的任务分页标记")
		}
		cursor = page.NextCursor
	}

	s.mu.Lock()
	changed := false
	found := make(map[string]bool, len(views))
	for _, view := range views {
		view.WorkerID, view.Shared = config.ID, true
		found[view.ID] = true
		state := &runState{config: config, view: view}
		if previous := s.runs[view.ID]; previous != nil {
			// A listing carries no transcript, so the page the reader has
			// open survives the sync that refreshes its metadata.
			view.Events = previous.view.Events
			view.EventsOffset, view.EventsTotal = previous.view.EventsOffset, previous.view.EventsTotal
			view.Result = previous.view.Result
			view.UpdatedAt = runActivityTime(view)
			if prevAct := runActivityTime(previous.view); prevAct.After(view.UpdatedAt) {
				view.UpdatedAt = prevAct
			}
			state.view = view
			state.window, state.cachedAt = previous.window, previous.cachedAt
			if sameRunMetadata(previous.view, view) {
				continue
			}
		} else {
			view.UpdatedAt = runActivityTime(view)
			state.view = view
		}
		s.runs[view.ID] = state
		changed = true
	}
	if s.sweepStaleRunsLocked(config.ID, found, listedAt) {
		changed = true
	}
	if changed {
		_ = s.persistRunsLocked()
	}
	s.mu.Unlock()
	return host, nil
}

// sweepStaleRunsLocked adopts the host's deletions. A run this device cached
// after the listing was taken — the turn the reader just sent — was never in
// it and stays, which is what lets a send skip the sync's lock entirely.
func (s *Service) sweepStaleRunsLocked(workerID string, found map[string]bool, listedAt time.Time) bool {
	changed := false
	for id, state := range s.runs {
		if state.cachedAt.After(listedAt) || !state.view.Shared || state.view.WorkerID != workerID || found[id] {
			continue
		}
		delete(s.runs, id)
		changed = true
	}
	return changed
}

func sameRunMetadata(left, right RunView) bool {
	sameWT := (left.Worktree == nil && right.Worktree == nil) ||
		(left.Worktree != nil && right.Worktree != nil && *left.Worktree == *right.Worktree)
	return left.ID == right.ID && left.ConversationID == right.ConversationID && left.WorkerID == right.WorkerID &&
		slices.Equal(left.Attachments, right.Attachments) && left.WorkspaceID == right.WorkspaceID && left.Runtime == right.Runtime &&
		left.RemoteWorker == right.RemoteWorker && left.Sandbox == right.Sandbox && left.Model == right.Model && left.ReasoningEffort == right.ReasoningEffort && left.Branch == right.Branch && sameWT &&
		left.Prompt == right.Prompt && left.Title == right.Title && left.Category == right.Category && left.TurnCount == right.TurnCount && left.Status == right.Status &&
		left.Shared == right.Shared && left.Error == right.Error &&
		left.UpdatedAt.Equal(right.UpdatedAt) && left.StartedAt.Equal(right.StartedAt) && sameOptionalTime(left.FinishedAt, right.FinishedAt)
}

func sameOptionalTime(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.Equal(*right)
}
