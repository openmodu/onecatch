package desktop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	domainharnesses "github.com/openmodu/onecatch/internal/domain/harnesses"
	access "github.com/openmodu/onecatch/internal/domain/sandbox"
	domaintasks "github.com/openmodu/onecatch/internal/domain/tasks"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/service/desktop/runstream"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

// hostedRuns uses the same repositories and orchestrator as the desktop UI.
// The worker's execute/patch protocol is for separate clones, not these tasks.
type hostedRuns struct {
	app      *Service
	importMu sync.Mutex
}

func (h *hostedRuns) CheckWorkspace(ctx context.Context, id string) error {
	items, err := h.app.hostedWorkspaces(ctx)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Mapping.ID == id {
			return nil
		}
	}
	return coded("workspace_not_found", "workspace is not shared by this desktop")
}

func (h *hostedRuns) List(ctx context.Context, cursor string) (worker.SharedRunPage, error) {
	workspaces, err := h.app.hostedWorkspaces(ctx)
	if err != nil {
		return worker.SharedRunPage{}, err
	}
	ids := []string{}
	tasks := map[string]domaintasks.Task{}
	for _, workspace := range workspaces {
		items, err := h.app.ListTasks(ctx, workspace.Mapping.ID)
		if err != nil {
			return worker.SharedRunPage{}, err
		}
		for _, task := range items {
			ids = append(ids, task.ID)
			tasks[task.ID] = task
		}
	}
	page, err := h.app.store.Repos.Workflows.ListRuns(ctx, domainworkflows.RunListQuery{TaskIDs: ids, Cursor: cursor, Limit: 100})
	if err != nil {
		return worker.SharedRunPage{}, err
	}
	result := worker.SharedRunPage{Items: []worker.SharedRun{}, NextCursor: page.NextCursor}
	for _, run := range page.Items {
		active := h.app.isActive(run.ID)
		view := hostedRunView(run, tasks[run.TaskID], active)
		steps, err := h.app.store.Repos.Workflows.ListStepRuns(ctx, run.ID)
		if err != nil {
			return worker.SharedRunPage{}, err
		}
		view.TurnCount = len(steps)
		for _, step := range steps {
			view.UpdatedAt = maxTime(view.UpdatedAt, step.StartedAt, step.FinishedAt)
			if run.WorkflowID == directAgentWorkflowID || view.Model == "" {
				view.Model = strings.TrimSpace(step.Model)
			}
		}
		if instructions, ierr := h.app.store.Repos.Workflows.ListInstructions(ctx, run.ID); ierr == nil {
			view.Queued = pendingInstructions(instructions)
			for _, ins := range instructions {
				view.UpdatedAt = maxTime(view.UpdatedAt, ins.CreatedAt, ins.AppliedAt)
			}
		}
		if active {
			for _, frame := range h.app.GetRunStreamSnapshot(run.ID) {
				view.UpdatedAt = maxTime(view.UpdatedAt, frame.At)
			}
		}
		if view.Runtime == "" || view.Sandbox == "" {
			definition, err := h.app.store.Repos.Workflows.GetRunDefinition(ctx, run.ID)
			if err != nil {
				return worker.SharedRunPage{}, err
			}
			view.Sandbox = SessionSandbox(tasks[run.TaskID], definition)
			for _, step := range definition.Steps {
				if view.Runtime == "" && (step.ID == run.CurrentStepID || len(definition.Steps) == 1) {
					view.Runtime = agentrun.Runtime(step.Runtime)
				}
			}
		}
		result.Items = append(result.Items, view)
	}
	return result, nil
}

func maxTime(times ...time.Time) time.Time {
	var best time.Time
	for _, t := range times {
		if t.After(best) {
			best = t
		}
	}
	return best
}

func hostedRunView(run domainworkflows.Run, task domaintasks.Task, active bool) worker.SharedRun {
	status := string(run.Status)
	if active || run.Status == domainworkflows.RunReady {
		status = "running"
	} else if run.Status == domainworkflows.RunCompleted {
		status = "succeeded"
	}
	updatedAt := maxTime(run.UpdatedAt, run.CompletedAt, task.UpdatedAt, run.StartedAt)
	view := worker.SharedRun{ID: run.ID, ConversationID: task.ID, WorkerID: hostWorkerID(), WorkspaceID: task.WorkspaceID,
		RemoteWorker: task.WorkerID != "" && task.WorkerID != "local",
		Runtime:      agentrun.Runtime(task.Harness), Sandbox: strings.TrimSpace(task.Sandbox), Model: strings.TrimSpace(task.Model), ReasoningEffort: strings.TrimSpace(task.ReasoningEffort),
		Prompt: task.Prompt, Title: task.Title, Category: task.Category, Attachments: task.Attachments,
		Status: status, CanSteer: active, Shared: true, UpdatedAt: updatedAt, StartedAt: run.StartedAt, Error: run.LastError}
	// A steer briefly exposes the interrupted pause before the next dispatch.
	if CanResumeQueuedInstruction(run) && view.Error == context.Canceled.Error() {
		view.Error = ""
	}
	if saved, ok := run.RuntimeSettings[task.Harness]; ok && run.WorkflowID == directAgentWorkflowID {
		view.ReasoningEffort = saved.ReasoningEffort
	}
	if task.Worktree != nil {
		wt := *task.Worktree
		view.Worktree = &wt
		view.Branch = strings.TrimSpace(wt.Branch)
	}
	if !active && !run.CompletedAt.IsZero() {
		at := run.CompletedAt
		view.FinishedAt = &at
	}
	return view
}

// Only forward normalized prose, never raw provider frames. A slow phone
// falls back to a fresh page without blocking the engine's publisher.
func (h *hostedRuns) WatchRun(id string, changed chan<- struct{}, text chan<- agentrun.Event) func() {
	stopState := h.app.runStates.Watch(id, changed)
	stopFrames := h.app.runStreams.Subscribe(func(frame runstream.Frame) {
		if frame.RunID != id {
			return
		}
		if text != nil && frame.Phase == agentrun.StreamDelta && (frame.Kind == agentrun.KindMessage || frame.Kind == agentrun.KindReasoning) {
			select {
			case text <- agentrun.Event{Kind: frame.Kind, StreamID: frame.StepRunID + ":" + frame.StreamID,
				Phase: frame.Phase, Text: frame.Text, Revision: frame.Revision, At: frame.At}:
				return
			default:
			}
		}
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	return func() { stopFrames(); stopState() }
}

func (h *hostedRuns) Get(ctx context.Context, id string, window worker.TranscriptWindow) (worker.SharedRun, error) {
	// The phone applies its window after merging follow-ups and live text.
	// Fold the transcript once, without first cutting a desktop window.
	detail, err := h.app.getRunDetail(ctx, id, 0)
	if err != nil {
		return worker.SharedRun{}, err
	}
	if err := h.CheckWorkspace(ctx, detail.Task.WorkspaceID); err != nil {
		return worker.SharedRun{}, err
	}
	view := hostedRunView(detail.Run, detail.Task, detail.Active)
	view.Sandbox = SessionSandbox(detail.Task, detail.Workflow)
	view.TurnCount = len(detail.StepRuns)
	view.Queued = pendingInstructions(detail.Instructions)
	for _, step := range detail.Workflow.Steps {
		if step.ID == detail.Run.CurrentStepID || len(detail.Workflow.Steps) == 1 {
			if view.Runtime == "" {
				view.Runtime = agentrun.Runtime(step.Runtime)
			}
			if detail.Workflow.ID == directAgentWorkflowID || view.Model == "" {
				view.Model = strings.TrimSpace(step.Model)
			}
			if (detail.Workflow.ID == directAgentWorkflowID || view.ReasoningEffort == "") && strings.TrimSpace(step.ReasoningEffort) != "" {
				view.ReasoningEffort = strings.TrimSpace(step.ReasoningEffort)
			}
		}
	}
	if view.Branch == "" {
		if snap, err := h.app.GitStatus(ctx, detail.Task.WorkspaceID); err == nil && snap.IsRepo {
			view.Branch = strings.TrimSpace(snap.Branch)
		}
	}
	view.Events = []agentrun.Event{}
	indexes := map[string]int{}
	for _, item := range detail.RuntimeEvents {
		at, _ := time.Parse(time.RFC3339Nano, item.At)
		event := agentrun.Event{Kind: agentrun.EventKind(item.Kind), Text: item.Text, Failed: item.Failed, CommandFailure: item.CommandFailure, At: at, Revision: item.Revision,
			Permission: item.Permission, PermissionDecision: item.PermissionDecision, UserInput: item.UserInput, UserInputResponse: item.UserInputResponse, FileChanges: item.FileChanges}
		if item.StreamID != "" {
			event.StreamID = item.StepRunID + ":" + item.StreamID
			event.Phase = agentrun.StreamEnd
			if item.Streaming {
				event.Phase = agentrun.StreamSnapshot
			}
			if event.Kind == agentrun.KindToolUse {
				event.Phase = ""
			}
			indexes[event.StreamID+":"+item.Kind] = len(view.Events)
		}
		view.Events = append(view.Events, event)
	}
	// Include live snapshots that have not reached the durable event log yet.
	for _, frame := range h.app.GetRunStreamSnapshot(id) {
		key := frame.StepRunID + ":" + frame.StreamID
		event := agentrun.Event{Kind: frame.Kind, StreamID: key, Phase: frame.Phase, Revision: frame.Revision, Text: frame.Text, At: frame.At, Failed: frame.Failed, CommandFailure: frame.CommandFailure, FileChanges: frame.FileChanges}
		if index, ok := indexes[key+":"+string(frame.Kind)]; ok {
			if frame.Revision > view.Events[index].Revision {
				if frame.Kind != agentrun.KindToolResult && !view.Events[index].At.IsZero() {
					event.At = view.Events[index].At
				}
				if len(event.FileChanges) == 0 {
					event.FileChanges = view.Events[index].FileChanges
				}
				view.Events[index] = event
			}
		} else {
			view.Events = append(view.Events, event)
		}
	}
	// Human follow-ups are workflow records, not runtime messages.
	for _, item := range detail.Events {
		if item.Type == "mobile.imported" {
			var payload struct {
				Prompt string `json:"prompt"`
			}
			if json.Unmarshal([]byte(item.Payload), &payload) == nil && payload.Prompt != "" {
				view.Prompt = payload.Prompt
			}
		}
		if item.Type != "run.resumed" {
			continue
		}
		var payload struct {
			Instruction string `json:"instruction"`
		}
		if json.Unmarshal([]byte(item.Payload), &payload) == nil && payload.Instruction != "" {
			at, _ := time.Parse(time.RFC3339Nano, item.At)
			view.Events = append(view.Events, agentrun.Event{Kind: "user_message", Text: payload.Instruction, At: at})
		}
	}
	for _, item := range detail.Instructions {
		if item.Status != domainworkflows.InstructionApplied && item.Status != domainworkflows.InstructionReady {
			continue
		}
		at := item.CreatedAt
		if !item.AppliedAt.IsZero() {
			at = item.AppliedAt
		}
		view.Events = append(view.Events, agentrun.Event{Kind: "user_message", Text: item.Content, Attachments: item.Attachments, At: at})
	}
	sort.SliceStable(view.Events, func(i, j int) bool { return view.Events[i].At.Before(view.Events[j].At) })
	for _, step := range detail.StepRuns {
		view.UpdatedAt = maxTime(view.UpdatedAt, step.StartedAt, step.FinishedAt)
		if detail.Workflow.ID != directAgentWorkflowID && view.Model == "" && strings.TrimSpace(step.Model) != "" {
			view.Model = strings.TrimSpace(step.Model)
		}
	}
	for _, ins := range detail.Instructions {
		view.UpdatedAt = maxTime(view.UpdatedAt, ins.CreatedAt, ins.AppliedAt)
	}
	for _, ev := range view.Events {
		view.UpdatedAt = maxTime(view.UpdatedAt, ev.At)
	}
	// Opening a conversation on the phone ships the newest page rather than
	// years of history: every entry costs a JSON round trip through the
	// WebView bridge and a mounted component. Offsets count from the start of
	// the transcript, so a page stays addressable while the run appends.
	view.EventsTotal = len(view.Events)
	view.Events, view.EventsOffset = window.Apply(view.Events)
	result := agentrun.Result{Succeeded: view.Status == "succeeded"}
	result.Usage, _ = detail.SessionUsage()
	for _, step := range detail.StepRuns {
		result.FinalMessage = step.Summary
		result.SessionID = step.SessionIDAfter
	}
	view.Result = &result
	if detail.LastError != "" {
		view.Error = detail.LastError
	}
	return view, nil
}

func defaultUploadPrompt(uploads []worker.UploadedImage) string {
	hasImage, hasVideo := false, false
	for _, item := range uploads {
		mimeType := worker.DetectMediaMIME(item.Data, item.Name)
		if worker.IsVideoMIME(mimeType) || worker.IsVideoExt(item.Name) {
			hasVideo = true
		} else {
			hasImage = true
		}
	}
	switch {
	case hasVideo && hasImage:
		return "请查看附件"
	case hasVideo:
		return "请查看附件视频"
	default:
		return "请查看附件图片"
	}
}

func (h *hostedRuns) stageUploadedImages(images []worker.UploadedImage) ([]string, func(), error) {
	if len(images) == 0 {
		return nil, func() {}, nil
	}
	if len(images) > maxAttachmentCount {
		return nil, func() {}, coded("attachment_limit", "too many attachments")
	}
	dir, err := os.MkdirTemp("", "onecatch-mobile-img-*")
	if err != nil {
		return nil, func() {}, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	paths := make([]string, 0, len(images))
	for i, img := range images {
		if len(img.Data) == 0 {
			cleanup()
			return nil, func() {}, coded("image_invalid", "uploaded attachment is empty")
		}
		detected := worker.DetectMediaMIME(img.Data, img.Name)
		if !worker.IsSupportedUploadMedia(detected) {
			cleanup()
			return nil, func() {}, coded("image_invalid", "uploaded file must be a supported image or video (PNG, JPEG, WEBP, GIF, MP4, MOV, WEBM, MKV)")
		}
		maxBytes := worker.MaxMediaBytesForMIME(detected)
		if len(img.Data) > maxBytes {
			cleanup()
			return nil, func() {}, coded("image_invalid", "uploaded attachment exceeds size limit")
		}
		ext := worker.MediaExtension(detected)
		if ext == "" {
			ext = ".bin"
		}
		basePrefix := "image-"
		if worker.IsVideoMIME(detected) {
			basePrefix = "video-"
		}
		name := safeAttachmentName(strings.TrimSpace(img.Name))
		if name == "" || name == "attachment" {
			name = basePrefix + string(rune('1'+i%9)) + ext
		} else if filepath.Ext(name) == "" {
			name += ext
		}
		dest := filepath.Join(dir, name)
		if err := os.WriteFile(dest, img.Data, 0o600); err != nil {
			cleanup()
			return nil, func() {}, err
		}
		paths = append(paths, dest)
	}
	return paths, cleanup, nil
}

func (h *hostedRuns) DefaultRuntime(ctx context.Context) string {
	cfg, err := h.app.GetSettings(ctx)
	if err != nil {
		return ""
	}
	return cfg.Execution.DefaultRuntime
}

func (h *hostedRuns) DefaultSandbox(ctx context.Context) string {
	cfg, err := h.app.GetSettings(ctx)
	if err != nil || cfg.Execution.DefaultSandbox == "" {
		return string(agentrun.SandboxWorkspaceWrite)
	}
	return cfg.Execution.DefaultSandbox
}

func (h *hostedRuns) Start(ctx context.Context, input worker.SharedRunInput) (worker.SharedRun, error) {
	input.WorkspaceID = strings.TrimSpace(input.WorkspaceID)
	input.Prompt = strings.TrimSpace(input.Prompt)
	input.ConversationID = strings.TrimSpace(input.ConversationID)
	if input.Prompt == "" && len(input.Images) > 0 {
		input.Prompt = defaultUploadPrompt(input.Images)
	}
	if (input.Prompt == "" && len(input.Images) == 0) || !agentrun.Runtime(input.Runtime).Valid() {
		return worker.SharedRun{}, coded("task_invalid", "a prompt and valid runtime are required")
	}
	if err := h.CheckWorkspace(ctx, input.WorkspaceID); err != nil {
		return worker.SharedRun{}, err
	}
	if input.Sandbox != "" && !access.Valid(input.Sandbox) {
		return worker.SharedRun{}, coded("phone_sandbox_invalid", "invalid permission for this task")
	}
	attachmentPaths, cleanup, err := h.stageUploadedImages(input.Images)
	if err != nil {
		return worker.SharedRun{}, err
	}
	defer cleanup()
	if input.ConversationID != "" {
		task, err := h.app.store.Repos.Tasks.GetTask(ctx, input.ConversationID)
		if err != nil || task.WorkspaceID != input.WorkspaceID {
			return worker.SharedRun{}, coded("task_not_found", "conversation was not found in this workspace")
		}
		runs, err := h.app.ListRunsByTask(ctx, task.ID)
		if err != nil {
			return worker.SharedRun{}, err
		}
		if len(runs) == 0 {
			return worker.SharedRun{}, coded("run_not_found", "conversation has no run")
		}
		sort.Slice(runs, func(i, j int) bool { return runs[i].StartedAt.After(runs[j].StartedAt) })
		// Open desktop conversations receive instructions via run-state pushes.
		// A text-only ResumeRunConfigured would put the prompt only in history.
		runID := runs[0].ID
		if input.Sandbox != "" {
			if err := h.SetSandbox(ctx, task.ID, input.Sandbox); err != nil {
				return worker.SharedRun{}, err
			}
		}
		if err := h.CheckRunAccess(ctx, runID); err != nil {
			return worker.SharedRun{}, err
		}
		// Mobile replies identify the runtime even when the user made no
		// profile selection. Reapplying defaults here can discard the session.
		resume := ResumeRunInput{
			Instruction: input.Prompt, Harness: input.Runtime, Model: input.Model,
			ReasoningEffort: input.ReasoningEffort, ServiceTier: input.ServiceTier,
			partialProfile: true,
		}
		if _, err := h.app.SubmitRunMessage(ctx, runID, RunMessageInput{
			Resume:          resume,
			AttachmentPaths: attachmentPaths,
		}); err != nil {
			return worker.SharedRun{}, err
		}
		return h.Get(ctx, runID, worker.TranscriptWindow{})
	}
	task, err := h.app.CreateTask(ctx, CreateTaskInput{WorkspaceID: input.WorkspaceID, Title: taskTitleFromPrompt(input.Prompt, "新建任务"), Prompt: input.Prompt,
		WorkflowID: directAgentWorkflowID, Sandbox: input.Sandbox, Harness: input.Runtime,
		Model: input.Model, ReasoningEffort: input.ReasoningEffort, ServiceTier: input.ServiceTier,
		WorktreeMode: strings.TrimSpace(input.WorktreeMode), WorktreeID: strings.TrimSpace(input.WorktreeID), Branch: input.Branch, AttachmentPaths: attachmentPaths})
	if err != nil {
		return worker.SharedRun{}, err
	}
	run, err := h.app.StartRun(ctx, task.ID)
	if err != nil {
		return worker.SharedRun{}, err
	}
	return h.Get(ctx, run.ID, worker.TranscriptWindow{})
}

func (h *hostedRuns) ComposeOptions(ctx context.Context, workspaceID, runtime string) (worker.ComposeOptions, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	runtime = strings.TrimSpace(runtime)
	opts := worker.ComposeOptions{Runtime: runtime}
	var wsPath string
	if workspaceID != "" {
		if err := h.CheckWorkspace(ctx, workspaceID); err != nil {
			return worker.ComposeOptions{}, err
		}
		if ws, err := h.app.GetWorkspace(ctx, workspaceID); err == nil {
			opts.AutoWorktree = ws.AutoWorktree
			wsPath = ws.Path
		}
		if snap, err := h.app.GitStatus(ctx, workspaceID); err == nil && snap.IsRepo {
			opts.IsGitRepo = true
			opts.CurrentBranch = snap.Branch
		}
		if wts, err := h.app.GitListWorktrees(ctx, workspaceID); err == nil {
			opts.Worktrees = wts
		}
		if branches, err := h.app.GitListBranches(ctx, workspaceID); err == nil {
			opts.Branches = branches
		}
	}
	if cap, ok := domainharnesses.Find(runtime); ok {
		opts.Efforts = append([]string(nil), cap.Efforts...)
	}
	settings, err := h.app.settings.Get(ctx)
	if err != nil {
		return opts, nil
	}
	opts.DefaultSandbox = settings.Execution.DefaultSandbox
	if runtime == "" {
		return opts, nil
	}
	rtSettings := settings.Runtimes[runtime]
	opts.DefaultModel = strings.TrimSpace(rtSettings.DefaultModel)
	opts.DefaultEffort = strings.TrimSpace(rtSettings.ReasoningEffort)
	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	switch runtime {
	case "codex":
		if cfg, err := h.app.InspectCodexConfiguration(probeCtx, rtSettings, wsPath); err == nil {
			if opts.DefaultModel == "" {
				opts.DefaultModel = cfg.Model
			}
			if opts.DefaultEffort == "" {
				opts.DefaultEffort = cfg.ReasoningEffort
			}
			for _, m := range cfg.Models {
				if opts.DefaultModel == "" && m.IsDefault {
					opts.DefaultModel = m.Model
				}
				opts.Models = append(opts.Models, agentrun.HarnessModel{
					Model:         m.Model,
					DisplayName:   m.DisplayName,
					Description:   m.Description,
					DefaultEffort: m.DefaultReasoningEffort,
					Efforts:       m.ReasoningEfforts,
				})
			}
		}
	case "claude":
		if cfg, err := h.app.InspectClaudeConfiguration(probeCtx, rtSettings, wsPath); err == nil {
			if opts.DefaultModel == "" {
				opts.DefaultModel = cfg.Model
			}
			if len(cfg.Efforts) > 0 {
				opts.Efforts = cfg.Efforts
			}
			for _, m := range cfg.Models {
				opts.Models = append(opts.Models, agentrun.HarnessModel{
					Model:       m.Model,
					DisplayName: m.DisplayName,
				})
			}
		}
	default:
		if cfg, err := h.app.InspectHarnessConfiguration(probeCtx, runtime, rtSettings); err == nil {
			if opts.DefaultModel == "" {
				opts.DefaultModel = cfg.Model
			}
			if len(cfg.Efforts) > 0 {
				opts.Efforts = cfg.Efforts
			}
			opts.Models = cfg.Models
		}
	}
	return opts, nil
}

func (h *hostedRuns) Interrupt(ctx context.Context, id string) error {
	if _, err := h.Get(ctx, id, worker.TranscriptWindow{}); err != nil {
		return err
	}
	_, err := h.app.InterruptRun(ctx, id)
	return err
}

// Rename and Remove take a conversation id, which on this side is the task the
// phone's session maps onto. Both check the task belongs to a shared workspace
// first, so a phone cannot reach a project the desktop does not share.
func (h *hostedRuns) Rename(ctx context.Context, conversationID, title string) error {
	if err := h.conversationWorkspace(ctx, conversationID); err != nil {
		return err
	}
	_, err := h.app.RenameTask(ctx, conversationID, title)
	return err
}

func (h *hostedRuns) SetSandbox(ctx context.Context, conversationID, sandbox string) error {
	sandbox = strings.TrimSpace(sandbox)
	if !access.Valid(sandbox) {
		return coded("phone_sandbox_invalid", "invalid permission for this task")
	}
	if err := h.conversationWorkspace(ctx, conversationID); err != nil {
		return err
	}
	_, err := h.app.UpdateTaskSandbox(ctx, conversationID, sandbox)
	return err
}

func (h *hostedRuns) Remove(ctx context.Context, conversationID string) error {
	if err := h.conversationWorkspace(ctx, conversationID); err != nil {
		return err
	}
	return h.app.DeleteTask(ctx, conversationID)
}

// Usage serves the same persisted board as the desktop. A missing or stale
// provider must not hold up the providers that already have data.
func (h *hostedRuns) Usage(ctx context.Context, refresh bool) ([]agentrun.AccountUsage, error) {
	settings, err := h.app.settings.Get(ctx)
	if err != nil {
		return nil, mapSettingsError(err)
	}
	var ids []string
	for _, id := range domainharnesses.IDs() {
		if settings.Runtimes[id].Enabled && h.app.runtimes.Available(agentrun.Runtime(id)) {
			ids = append(ids, id)
		}
	}
	if !refresh {
		items, pending := h.app.CachedAccountUsage(ids)
		if len(items) > 0 {
			if len(pending) > 0 {
				select {
				case h.app.accountUsageCache.pending <- pending:
				default:
				}
			}
			return items, nil
		}
	}

	// A cold start or explicit refresh reads all providers in parallel. Keep
	// catalog order regardless of which provider finishes first.
	var reads sync.WaitGroup
	results := make([]agentrun.AccountUsage, len(ids))
	for i, id := range ids {
		reads.Go(func() {
			item, err := h.app.getAccountUsage(ctx, id, refresh)
			if err == nil {
				results[i] = item
			}
		})
	}
	reads.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	items := make([]agentrun.AccountUsage, 0, len(ids))
	for i, item := range results {
		if item.Runtime == "" {
			// Keep a failed provider's last good data without marking it
			// fresh in the desktop cache.
			cached, ok, _ := h.app.accountUsageCache.get(agentrun.Runtime(ids[i]), accountUsageSyncInterval)
			if !ok {
				continue
			}
			item = cached
			item.Warning = "刷新失败，已保留上次用量"
		}
		items = append(items, item)
	}
	if len(items) == 0 && len(ids) > 0 {
		return nil, coded("runtime_usage_failed", "No provider could report usage")
	}
	return items, nil
}

func (h *hostedRuns) conversationWorkspace(ctx context.Context, conversationID string) error {
	task, err := h.app.store.Repos.Tasks.GetTask(ctx, strings.TrimSpace(conversationID))
	if err != nil {
		return coded("task_not_found", "conversation was not found")
	}
	return h.CheckWorkspace(ctx, task.WorkspaceID)
}

func (h *hostedRuns) RespondUserInput(ctx context.Context, id, requestID string, response agentrun.UserInputResponse) error {
	if err := h.CheckRunAccess(ctx, id); err != nil {
		return err
	}
	return h.app.RespondUserInput(UserInputResponseInput{RunID: id, RequestID: requestID, Answers: response.Answers, Cancelled: response.Cancelled})
}

func (h *hostedRuns) RespondPermission(ctx context.Context, id, requestID, decision string) error {
	if err := h.CheckRunAccess(ctx, id); err != nil {
		return err
	}
	return h.app.RespondPermission(PermissionDecisionInput{RunID: id, RequestID: requestID, Decision: decision})
}

// Queue holds a message until the running turn ends, the same 待发区 the
// desktop composer writes to. The host owns the queue, so the phone can go back
// in a pocket while the agent works through it.
func (h *hostedRuns) Queue(ctx context.Context, runID, prompt string) ([]worker.QueuedInstruction, error) {
	return h.QueueWithImages(ctx, runID, prompt, nil)
}

func (h *hostedRuns) QueueWithImages(ctx context.Context, runID, prompt string, images []worker.UploadedImage) ([]worker.QueuedInstruction, error) {
	return h.sendInstruction(ctx, runID, prompt, images, false)
}

func (h *hostedRuns) Steer(ctx context.Context, runID, prompt string, images []worker.UploadedImage) ([]worker.QueuedInstruction, error) {
	return h.sendInstruction(ctx, runID, prompt, images, true)
}

func (h *hostedRuns) sendInstruction(ctx context.Context, runID, prompt string, images []worker.UploadedImage, steer bool) ([]worker.QueuedInstruction, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" && len(images) > 0 {
		prompt = defaultUploadPrompt(images)
	}
	if prompt == "" && len(images) == 0 {
		return nil, coded("instruction_empty", "a queued message needs text or an image")
	}
	if err := h.CheckRunAccess(ctx, runID); err != nil {
		return nil, err
	}
	paths, cleanup, err := h.stageUploadedImages(images)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	send := h.app.QueueFollowUp
	if steer {
		send = h.app.InterruptAndInsert
	}
	if _, err := send(ctx, strings.TrimSpace(runID), InstructionInput{Content: prompt, AttachmentPaths: paths}); err != nil {
		return nil, err
	}
	return h.queued(ctx, runID)
}

func (h *hostedRuns) EditQueued(ctx context.Context, runID, instructionID, prompt string) ([]worker.QueuedInstruction, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil, coded("instruction_empty", "a queued message needs text")
	}
	if err := h.CheckRunAccess(ctx, runID); err != nil {
		return nil, err
	}
	if _, err := h.app.EditInstruction(ctx, strings.TrimSpace(runID), strings.TrimSpace(instructionID), prompt); err != nil {
		return nil, err
	}
	return h.queued(ctx, runID)
}

func (h *hostedRuns) SteerQueued(ctx context.Context, runID, instructionID string) ([]worker.QueuedInstruction, error) {
	if err := h.CheckRunAccess(ctx, runID); err != nil {
		return nil, err
	}
	if _, err := h.app.SteerInstruction(ctx, runID, instructionID); err != nil {
		return nil, err
	}
	return h.queued(ctx, runID)
}

func (h *hostedRuns) Dequeue(ctx context.Context, runID, instructionID string) ([]worker.QueuedInstruction, error) {
	if err := h.CheckRunAccess(ctx, runID); err != nil {
		return nil, err
	}
	if err := h.app.RemoveInstruction(ctx, strings.TrimSpace(runID), strings.TrimSpace(instructionID)); err != nil {
		return nil, err
	}
	return h.queued(ctx, runID)
}

func (h *hostedRuns) queued(ctx context.Context, runID string) ([]worker.QueuedInstruction, error) {
	instructions, err := h.app.store.Repos.Workflows.ListInstructions(ctx, strings.TrimSpace(runID))
	if err != nil {
		return nil, err
	}
	return pendingInstructions(instructions), nil
}

// pendingInstructions is what the queue looks like to a remote reader: the
// messages still waiting, in the order the agent will be handed them.
func pendingInstructions(items []domainworkflows.Instruction) []worker.QueuedInstruction {
	queued := []worker.QueuedInstruction{}
	for _, item := range items {
		if item.Status != domainworkflows.InstructionPending {
			continue
		}
		queued = append(queued, worker.QueuedInstruction{CanSteer: item.FollowUp, ID: item.ID, Text: item.Content, Attachments: item.Attachments, CreatedAt: item.CreatedAt})
	}
	return queued
}

// Verify the run belongs to a workspace currently shared by this desktop.
func (h *hostedRuns) CheckRunAccess(ctx context.Context, runID string) error {
	run, err := h.app.store.Repos.Workflows.GetRun(ctx, strings.TrimSpace(runID))
	if err != nil {
		return coded("run_not_found", "run was not found")
	}
	task, err := h.app.store.Repos.Tasks.GetTask(ctx, run.TaskID)
	if err != nil {
		return coded("task_not_found", "conversation was not found")
	}
	return h.CheckWorkspace(ctx, task.WorkspaceID)
}
