package keeldesktop

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/maphash"
	"slices"
	"strings"
	"sync"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/markdown"
	"github.com/dyike/keel/ui/window"
	domainsettings "github.com/openmodu/onecatch/internal/domain/settings"
	domaintasks "github.com/openmodu/onecatch/internal/domain/tasks"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	domainworkspaces "github.com/openmodu/onecatch/internal/domain/workspaces"
	desktopservice "github.com/openmodu/onecatch/internal/service/desktop"
	"github.com/openmodu/onecatch/internal/service/desktop/runstate"
	"github.com/openmodu/onecatch/internal/service/desktop/runstream"
	workerservice "github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type app struct {
	team                                                                                    teamState
	tray                                                                                    trayState
	applicationMenu                                                                         *window.MenuBar
	windowsMenu                                                                             *kit.MenuView
	promptTokenNext                                                                         uint64
	promptDocument                                                                          el.InputDocument
	composerFocusPending                                                                    bool
	skillPicker                                                                             composerSkillState
	projectWorkflows                                                                        projectWorkflowState
	mentionPicker                                                                           composerMentionState
	composerLoop                                                                            composerLoopState
	ui                                                                                      uiState
	updates                                                                                 appUpdates
	library                                                                                 libraryState
	skills                                                                                  skillWorkspaceState
	workbench                                                                               workbenchState
	terminal                                                                                terminalState
	attachments                                                                             attachmentState
	project                                                                                 projectState
	backend                                                                                 *backend
	ctx                                                                                     context.Context
	cancel                                                                                  context.CancelFunc
	closed                                                                                  bool
	openURL                                                                                 func(string) error
	openPath                                                                                func(string) error
	unsubscribe                                                                             func()
	window                                                                                  *window.Window
	settingsPanel                                                                           *settingsPage
	logo                                                                                    *kit.ImageView
	dark                                                                                    bool
	workspaces                                                                              []domainworkspaces.Workspace
	tasks                                                                                   map[string][]domaintasks.Task
	runtimes                                                                                []desktopservice.RuntimeInfo
	workers                                                                                 []workerservice.Info
	workerID                                                                                string
	settings                                                                                domainsettings.Settings
	definitions                                                                             []domainworkflows.Definition
	workspaceID, taskID, runID, page                                                        string
	task                                                                                    *domaintasks.Task
	detail                                                                                  *desktopservice.RunDetail
	stateView                                                                               *runstate.View
	transcript                                                                              *transcript
	entries                                                                                 []*entry
	conversationRows                                                                        []*entry
	docs                                                                                    map[string]*markdown.Doc
	conversation                                                                            conversationState
	profile                                                                                 runtimeProfileState
	scroller                                                                                *kit.MessageScrollerView
	scrollerKeys                                                                            []string
	composerHeight, teamComposerHeight                                                      float32
	historyLoading                                                                          map[string]bool
	prompt, query, model, reasoningEffort, serviceTier, projectPath, projectName, errorText string
	busy, loading                                                                           bool
	selection, refreshVersion                                                               uint64
	projectDialog, confirmation                                                             *kit.DialogView
	runtime, sandbox, workflow                                                              *kit.SelectView
	composeSandbox                                                                          string
	sandboxRemote                                                                           bool
	workflowEditor                                                                          *kit.CodeEditorView
	editingWorkflow                                                                         string
	captionGit                                                                              *domainworkspaces.GitSnapshot
	captionContext                                                                          string
	captionVersion                                                                          uint64
	captionLoading                                                                          bool
	answers                                                                                 map[string]string
	multiAnswers                                                                            map[string]map[string]bool
	pendingResponses                                                                        map[string]bool
	instructionEdit                                                                         instructionEdit
	instructionAction                                                                       instructionAction
	// live holds run-stream frames until the next UI frame applies them.
	live liveFrames
	// postUpdate schedules fn on the UI thread; tests replace it.
	postUpdate func(func())
	// rowSigs records each conversation row's content at its last measure,
	// so a token re-measures only the rows it changed.
	rowSigs map[string]uint64
}

// liveFrames batches run-stream frames. A provider may deliver dozens of
// small deltas between two frames; applying them one by one rebuilt the
// conversation dozens of times per frame.
type liveFrames struct {
	mu        sync.Mutex
	frames    []runstream.Frame
	scheduled bool
}

func newConversation(parent context.Context, b *backend) *app {
	ctx, cancel := context.WithCancel(parent)
	a := &app{backend: b, ctx: ctx, cancel: cancel, tasks: make(map[string][]domaintasks.Task), transcript: newTranscript(), docs: make(map[string]*markdown.Doc), answers: make(map[string]string), pendingResponses: make(map[string]bool)}
	a.scroller = a.newMessageScroller()
	return a
}

func (a *app) newMessageScroller() *kit.MessageScrollerView {
	// The Wails client's round arrow replaces the built-in latest pill.
	return kit.MessageScroller(nil, 140, a.message).LatestButton(false).OnReachTop(a.loadFullHistory)
}

func newApp(b *backend) *app {
	a := newConversation(context.Background(), b)
	a.composerFocusPending = true
	a.runtime = kit.Select("").Hint("选择 Agent").Appearance(false).MenuWidth(220).OnChange(func(id string) {
		a.resetProfileSelection()
	})
	a.sandbox = newAccessSelect()
	a.sandbox.SetValue("workspace-write")
	a.sandbox.OnChange(a.changeConversationSandbox)
	a.workflow = kit.Select("").Hint("单 Agent 完成").Appearance(false).MenuWidth(260)
	a.workflow.SetValue("single_agent")
	a.workflowEditor = kit.CodeEditor("").Language("json").Name("工作流定义").Fill()

	a.projectDialog = kit.Dialog("添加项目").Width(440).CloseButton(true).OnClose(func() { a.project.Password = "" }).BeforeCancel(func() bool { return !a.project.Saving && !a.project.Picking }).Body(el.ViewFunc(a.projectForm)).Footer(
		button("取消", func() {
			if !a.project.Saving {
				a.project.Password = ""
				a.projectDialog.SetValue(false)
			}
		}, kit.ButtonGhost),
		button("保存", a.addWorkspace, kit.ButtonPrimary),
	)
	a.confirmation = kit.Dialog("").Width(420)
	a.initNavigation()
	a.initTeamUI()
	a.initLibrary()
	a.initSkillWorkspace()
	a.initWorkbench()
	a.initTerminal()
	a.watchWorkspace()
	a.watchProjectWorkflows()
	a.unsubscribe = b.streams.Subscribe(a.receiveFrame)
	b.states.SetEmitter(func(v runstate.View) {
		core.Update(func() {
			if a.closed || a.runID != v.RunID {
				return
			}
			a.stateView = &v
			if a.detail == nil {
				return
			}
			a.detail.Run, a.detail.StepRuns, a.detail.Instructions, a.detail.Active = v.Run, v.StepRuns, v.Instructions, v.Active
			a.syncConversationSandbox()
			a.followActiveInspectorSource()
			a.transcript.detail(desktopservice.RunDetail{Run: v.Run, Task: a.detail.Task, Workflow: a.detail.Workflow, Instructions: v.Instructions})
			a.syncMessages()
		})
	})
	b.lists.SetEmitter(func() {
		core.Update(func() {
			if !a.closed {
				a.refresh()
			}
		})
	})
	if b.runtimes != nil {
		b.runtimes.SetRuntimesChanged(func(items []desktopservice.RuntimeInfo) {
			core.Update(func() {
				if !a.closed {
					a.runtimes = items
					a.updatePickers()
					if a.team.form {
						a.syncTeamPickers()
					}
					if a.page == "usage" {
						a.loadUsage(false)
					}
				}
			})
		})
	}
	return a
}

func (a *app) close() {
	a.closeTeamTask()
	if a.closed {
		return
	}
	a.closed = true
	if a.tray.icon != nil {
		_ = a.tray.icon.Close()
		a.tray.icon = nil
	}
	if a.tray.instance != nil {
		_ = a.tray.instance.Close()
		a.tray.instance = nil
	}
	if a.updates.service != nil {
		go a.updates.service.Close()
	}
	a.backend.service.SetSkillDebugEmitter(nil)
	a.closeTerminals()
	a.clearAttachments()
	a.cancel()
	a.unsubscribe()
	if a.workbench.DetachedWindow != nil {
		a.workbench.DetachedWindow.Close()
	}
	a.closeSettings()
	_ = a.backend.close()
}

func (a *app) fail(err error) {
	if err != nil && !a.closed {
		a.errorText = err.Error()
	}
}

// UI callbacks only enqueue I/O; background results always re-enter Keel's
// serialized frame queue. Versions discard stale results after navigation.
func (a *app) refresh() {
	a.refreshVersion++
	version := a.refreshVersion
	go func() {
		workspaces, err := a.backend.service.ListWorkspaces(a.ctx)
		tasks := make(map[string][]domaintasks.Task, len(workspaces))
		categories := make(map[string]string)
		if err == nil && len(workspaces) > 0 {
			// ListTasks scans the entire task directory even for one project.
			var all []domaintasks.Task
			all, err = a.backend.service.ListTasks(a.ctx, "")
			for _, w := range workspaces {
				tasks[w.ID] = nil
			}
			for _, task := range all {
				if _, ok := tasks[task.WorkspaceID]; ok {
					tasks[task.WorkspaceID] = append(tasks[task.WorkspaceID], task)
					if task.Category == "" {
						categories[task.ID] = taskCategory(task)
					}
				}
			}
		}
		definitions, defsErr := a.backend.service.ListDefinitions(a.ctx)
		settings, settingsErr := a.backend.service.GetSettings(a.ctx)
		workers, workersErr := a.backend.service.ListWorkers(a.ctx)
		runtimes := a.backend.service.ListRuntimes()
		core.Update(func() {
			if a.closed || version != a.refreshVersion {
				return
			}
			a.fail(err)
			a.fail(defsErr)
			a.fail(settingsErr)
			a.fail(workersErr)
			if workersErr == nil {
				a.workers = workers
			}
			a.ui.SidebarCategories = categories
			a.workspaces, a.tasks, a.runtimes, a.definitions = workspaces, tasks, runtimes, definitions
			if settingsErr == nil {
				a.applySessionDefaults(settings)
			}
			if a.page == "usage" {
				a.loadUsage(false)
			}
			if a.workspaceID == "" && len(workspaces) > 0 {
				if id := defaultStartupWorkspace(workspaces, tasks); id != "" {
					a.workspaceID = id
					a.ui.Expanded[a.workspaceID] = true
				}
			}
			a.updatePickers()
			if a.captionContext != a.workspaceContext() {
				a.loadContextGit()
			}
			if task, ok := a.cachedTask(a.taskID); ok {
				a.task = &task
				if a.runID == "" && !a.loading && (task.Status == domaintasks.StatusRunning || task.ExecutionMode == domaintasks.ExecutionQueued && task.Status != domaintasks.StatusQueued) {
					a.attachQueuedRun(task.ID)
				}
			}
			a.refreshTrayMenu()
		})
	}()
}

func (a *app) applySessionDefaults(settings domainsettings.Settings) {
	changed := a.settings.Execution.DefaultSandbox != settings.Execution.DefaultSandbox
	a.settings = settings
	if changed && a.task == nil && a.composeSandbox == "" {
		a.updateWorkerSandbox()
	}
}

func (a *app) updatePickers() {
	a.followActiveInspectorSource()
	a.buildExecutorMenu()
	a.updateWorkerSandbox()
	opts := make([]kit.SelectOption, 0, len(a.runtimes))
	for _, r := range a.runtimes {
		name := r.Name
		if !r.Available {
			name += " · 未安装"
		}
		opts = append(opts, kit.SelectOption{Value: r.ID, Label: name, Disabled: !r.Enabled || !r.Available})
	}
	a.runtime.SetEntries(opts...)
	if a.runtime.Value() == "" {
		candidate := ""
		for _, r := range a.runtimes {
			if !r.Enabled || !r.Available {
				continue
			}
			if candidate == "" {
				candidate = r.ID
			}
			if r.ID == a.settings.Execution.DefaultRuntime {
				candidate = r.ID
				break
			}
		}
		if candidate != "" {
			a.runtime.SetValue(candidate)
			a.resetProfileSelection()
		}
	}
	a.syncWorkflowEntries()
}

// syncWorkflowEntries offers the app's workflows and the open project's
// workflow files, and falls back to a single Agent when the chosen workflow
// is gone (a project file was removed, or another project is open).
func (a *app) syncWorkflowEntries() {
	flows := []kit.SelectOption{{Value: "single_agent", Label: "单 Agent 完成"}}
	selectable := map[string]bool{"single_agent": true}
	for _, d := range a.selectableDefinitions() {
		selectable[d.ID] = true
		flows = append(flows, kit.SelectOption{Value: d.ID, Label: d.Name})
	}
	a.workflow.SetEntries(uniqueSelectOptions(flows)...)
	if a.task == nil && !selectable[a.workflow.Value()] || a.workflow.Value() == "" {
		a.workflow.SetValue("single_agent")
	}
}

func (a *app) newTask(workspaceID string) {
	before := a.currentLocation()
	a.resetTask(workspaceID)
	a.composerFocusPending = true
	a.recordNavigation(before)
}

func (a *app) resetTask(workspaceID string) {
	a.selection++
	if workspaceID != "" {
		a.workspaceID = workspaceID
		a.ui.Expanded[workspaceID] = true
	}
	a.composeSandbox = ""
	a.taskID, a.runID, a.page, a.prompt, a.errorText = "", "", "", "", ""
	a.composerLoop = composerLoopState{}
	a.resetProfileSelection()
	a.workerID = ""
	a.task, a.detail, a.loading = nil, nil, false
	a.updateWorkerSandbox()
	a.clearAttachments()
	a.workbench.WorktreeMode, a.workbench.Worktree = "", nil
	a.workbench.Worktrees = nil
	a.workbench.WorktreeVersion++
	a.buildWorktreeMenu()
	a.stateView = nil
	a.transcript, a.docs = newTranscript(), make(map[string]*markdown.Doc)
	a.conversation = conversationState{}
	a.scroller, a.scrollerKeys, a.rowSigs = a.newMessageScroller(), nil, nil
	a.answers, a.multiAnswers, a.pendingResponses = make(map[string]string), nil, make(map[string]bool)
	a.runtime.SetDisabled(false)
	a.workflow.SetDisabled(false)
	a.sandbox.SetDisabled(false)
	a.syncMessages()
	a.loadContextGit()
}

func (a *app) openTask(task domaintasks.Task) {
	before := a.currentLocation()
	a.resetTask(task.WorkspaceID)
	a.taskID, a.task, a.loading = task.ID, &task, true
	a.workerID = task.WorkerID
	a.updateWorkerSandbox()
	a.recordNavigation(before)
	a.runtime.SetValue(task.Harness)
	a.model, a.reasoningEffort, a.serviceTier = task.Model, task.ReasoningEffort, task.ServiceTier
	a.workflow.SetValue(task.WorkflowID)
	a.runtime.SetDisabled(true)
	a.workflow.SetDisabled(true)
	a.syncConversationSandbox()
	a.loadContextGit()
	version := a.selection
	go func() {
		runs, err := a.backend.service.ListRunsByTask(a.ctx, task.ID)
		core.Update(func() {
			if a.closed || version != a.selection {
				return
			}
			a.loading = false
			a.fail(err)
			if len(runs) > 0 {
				a.openRun(runs[0].ID)
			} else {
				a.transcript.detail(desktopservice.RunDetail{Task: task})
				a.syncMessages()
			}
		})
	}()
}

func (a *app) openRun(id string) {
	a.runID, a.loading = id, true
	version := a.selection
	go func() {
		detail, err := a.backend.service.GetRunDetail(a.ctx, id)
		snapshot := a.backend.service.GetRunStreamSnapshot(id)
		core.Update(func() {
			if a.closed || version != a.selection || id != a.runID {
				return
			}
			a.loading = false
			a.fail(err)
			if err != nil {
				return
			}
			a.applyRunDetail(detail, snapshot)
			a.restoreDshRunProfile()
			a.scroller.ScrollToEnd()
		})
	}()
}

// reloadRun reconciles the open run after an action, in the background, as
// the Wails client does: no loading state, the composer stays usable and the
// conversation does not jump. Live frames and run-state pushes have usually
// shown the change already; this only fills what they do not carry.
func (a *app) reloadRun(id string) {
	if id == "" || id != a.runID || a.detail == nil {
		a.openRun(id)
		return
	}
	version := a.selection
	go func() {
		detail, err := a.backend.service.GetRunDetail(a.ctx, id)
		snapshot := a.backend.service.GetRunStreamSnapshot(id)
		core.Update(func() {
			if a.closed || version != a.selection || id != a.runID {
				return
			}
			a.fail(err)
			if err == nil {
				a.applyRunDetail(detail, snapshot)
			}
		})
	}()
}

// applyRunDetail merges a loaded run with the live snapshot taken after it.
func (a *app) applyRunDetail(detail desktopservice.RunDetail, snapshot []runstream.Frame) {
	a.detail = &detail
	if a.task != nil && detail.Task.ID == a.task.ID {
		t := detail.Task
		a.task = &t
	}
	if v := a.stateView; v != nil && v.Run.Revision >= detail.Run.Revision {
		a.detail.Run, a.detail.StepRuns, a.detail.Instructions, a.detail.Active = v.Run, v.StepRuns, v.Instructions, v.Active
	}
	a.syncConversationSandbox()
	a.transcript.detail(*a.detail)
	for _, f := range snapshot {
		a.transcript.frame(f)
	}
	a.syncMessages()
	a.followActiveInspectorSource()
	// A workflow timeline needs its earlier lanes even if queue snapshots
	// made the initial window too short to scroll to the history trigger.
	if len(a.detail.Workflow.Steps) > 1 && a.backend != nil && a.backend.service != nil {
		a.loadFullHistory()
	}
}

// receiveFrame queues a run-stream frame from the publishing goroutine and
// schedules one UI update for everything queued before the next frame, as
// the Wails client batches frames per animation frame.
func (a *app) receiveFrame(f runstream.Frame) {
	q := &a.live
	q.mu.Lock()
	q.frames = append(q.frames, f)
	schedule := !q.scheduled
	q.scheduled = true
	q.mu.Unlock()
	if !schedule {
		return
	}
	if a.postUpdate != nil {
		a.postUpdate(func() { a.applyLiveFrames() })
		return
	}
	core.UpdateIf(a.applyLiveFrames)
}

// applyLiveFrames merges the queued frames of the open run and rebuilds the
// conversation once. It reports whether the window needs a redraw: frames that
// only touch hidden content, such as a folded tool's streaming output, update
// the conversation's data without repainting the window.
func (a *app) applyLiveFrames() bool {
	q := &a.live
	q.mu.Lock()
	frames := q.frames
	q.frames, q.scheduled = nil, false
	q.mu.Unlock()
	if a.closed {
		return false
	}
	before := a.visibleConversationSignature()
	changed := false
	for _, f := range frames {
		if f.RunID == a.runID && a.transcript.frame(f) {
			changed = true
		}
	}
	if !changed {
		return false
	}
	a.syncMessages()
	return a.liveFramesNeedRedraw(before)
}

func (a *app) syncMessages() {
	a.entries = buildConversationEntriesWith(a.transcript.visible(), &a.conversation.copies)
	a.labelWorkflowSteps()
	a.conversationRows = buildWorkflowTimeline(a.entries, a.detail)
	keys := make([]string, len(a.conversationRows))
	var selectable []*markdown.Doc
	for _, e := range a.entries {
		if e.kind == "message" || e.kind == agentrun.KindError || e.user {
			doc := a.conversationSource(e.key, e.text, e.user)
			doc.SetStreaming(e.streaming && a.detail != nil && a.detail.Active)
			if out, ok := a.workflowMessageOutcome(e); ok {
				if out.Prose != "" {
					key := e.key + "/prose"
					prose := a.conversationSource(key, out.Prose, false)
					selectable = append(selectable, prose)
				}
				key := e.key + "/readable"
				readable := a.conversationSource(key, workflowOutcomeText(out.Outcome), false)
				// Drag selection follows displayed prose; message copy retains
				// the untouched raw JSON in the original document.
				doc = readable
			} else if out, ok := a.teamMessageOutcome(e); ok {
				if out.Prose != "" {
					key := e.key + "/prose"
					prose := a.conversationSource(key, out.Prose, false)
					selectable = append(selectable, prose)
				}
				if body := teamOutcomeText(out); body != "" {
					key := e.key + "/readable"
					doc = a.conversationSource(key, body, false)
				}
			}
			selectable = append(selectable, doc)
		}
	}
	for i, e := range a.conversationRows {
		keys[i] = e.key
	}
	a.conversation.selection.SetDocuments(selectable...)
	if !slices.Equal(a.scrollerKeys, keys) {
		a.scroller.SetKeys(keys)
		a.scrollerKeys = keys
	}
	a.syncParallelLanes()
	// Re-measure only rows whose content changed: a streaming token touches
	// one row, and re-measuring every row's Markdown made long runs stutter.
	if a.rowSigs == nil {
		a.rowSigs = map[string]uint64{}
	}
	active := a.detail != nil && a.detail.Active
	for _, e := range a.entries {
		if e.isProcessGroup() {
			a.syncProcessCollapse(e.key, a.processState(e).active)
		}
	}
	seen := make(map[string]bool, len(a.entries))
	var changed []string
	for i, e := range a.conversationRows {
		var sig uint64
		if isParallelBody(e) {
			// Lane contents scroll inside a fixed-height viewport. Their growth
			// must not reset the outer row to its estimated height.
			sig = uint64(len(e.columns))
		} else {
			rowActive := active
			if e.isProcessGroup() {
				rowActive = a.processState(e).active
			}
			sig = rowSignature(e, rowActive, i == len(a.conversationRows)-1)
		}
		if i == 0 && a.hasOmittedHistory() {
			sig ^= 0x9e3779b97f4a7c15
		}
		seen[e.key] = true
		if a.rowSigs[e.key] != sig {
			a.rowSigs[e.key] = sig
			// Mounted rows are measured by Keel every frame. Resetting their
			// height to 140 dp can clamp a reader deep inside a long reply.
			if !a.conversation.renderedRows[e.key] {
				changed = append(changed, e.key)
			}
		}
	}
	for key := range a.rowSigs {
		if !seen[key] {
			delete(a.rowSigs, key)
		}
	}
	if len(changed) > 0 {
		a.scroller.Invalidate(changed...)
	}
	parallel := false
	for _, row := range a.conversationRows {
		parallel = parallel || len(row.columns) > 0
	}
	if !parallel {
		a.conversationRows = nil
	}
}

// rowSignature identifies what a conversation row draws: its records'
// revisions and text, streaming and outcome flags, and, for process groups
// and streaming messages, whether the run is active and the row is last.
// It is a hash rather than a string: every live frame signs every row, and
// building those strings grew with the whole run's history.
func rowSignature(e *entry, active, last bool) uint64 {
	var h maphash.Hash
	h.SetSeed(rowSignatureSeed)
	str := func(s string) {
		h.WriteString(s)
		h.WriteByte(0)
	}
	num := func(n uint64) { writeSignatureNumber(&h, n) }
	flag := func(v bool) {
		if v {
			h.WriteByte(1)
		} else {
			h.WriteByte(0)
		}
	}
	var write func(*entry)
	write = func(e *entry) {
		str(e.key)
		str(string(e.kind))
		flag(e.user)
		num(e.revision)
		num(uint64(len(e.text)))
		flag(e.streaming)
		flag(e.failed)
		flag(e.settled)
		str(e.stepLabel)
		str(e.stepContext)
		str(e.recipient)
		num(uint64(len(e.attachments)))
		for _, attachment := range e.attachments {
			str(attachment.Path)
			str(attachment.Name)
			str(attachment.MIMEType)
		}
		if e.kind == agentrun.KindQueueStatus {
			str(e.text)
			num(uint64(e.queueUpdatedAt.UnixNano()))
		}
		flag(e.transition != nil)
		if e.transition != nil {
			str(e.transition.verdict)
			str(e.transition.source)
			str(e.transition.target)
			str(e.transition.summary)
			str(e.transition.feedback)
		}
		flag(e.permission != nil)
		if e.permission != nil {
			str(e.permission.ID)
		}
		flag(e.question != nil)
		if e.question != nil {
			str(e.question.ID)
		}
		num(uint64(len(e.stack)))
		for _, child := range e.stack {
			write(child)
		}
		num(uint64(len(e.columns)))
		for _, cell := range e.columns {
			flag(cell != nil)
			if cell != nil {
				write(cell)
			}
		}
		num(uint64(len(e.details)))
		for _, d := range e.details {
			write(d)
		}
		num(uint64(len(e.process)))
		for _, p := range e.process {
			write(p)
		}
		num(uint64(len(e.steps)))
		for _, step := range e.steps {
			str(step.Status)
			str(step.Title)
		}
		num(uint64(e.stepsEndAt.UnixNano()))
	}
	write(e)
	// Run activity only changes a process group's label and a streaming
	// message's caret; re-estimating every row when a run ends lost the
	// view's place at the bottom.
	if e.isProcessGroup() || e.streaming || len(e.columns) > 0 {
		flag(active)
		flag(last)
	}
	return h.Sum64()
}

var rowSignatureSeed = maphash.MakeSeed()

func (a *app) send() {
	if a.page == "skills" {
		if a.skillDebugActive() && a.skills.Debug.PromptFocused {
			a.runSkillDebug()
		}
		return
	}
	if a.page != "" {
		return
	}
	a.sendWithMode(false)
}

func (a *app) sendSteering() {
	if a.page == "" {
		a.sendWithMode(true)
	}
}

func (a *app) canResumeEmpty() bool {
	// An empty resume after a rejected Dsh turn would send a generic
	// continuation against the previous task, not the rejected prompt.
	return a.detail != nil && !a.detail.Active && a.detail.Run.Status == domainworkflows.RunPaused && !dshSessionBlocked(a.detail.Run)
}

func (a *app) sendWithMode(steer bool) {
	if a.task != nil && a.task.Worktree != nil && a.task.Worktree.Unavailable {
		a.errorText = "此会话的 Worktree 已清理，请新建会话继续工作"
		return
	}
	if a.busy || a.loading || a.closed || a.instructionBusy() || a.attachments.Loading || a.attachments.Picking {
		return
	}
	if a.task != nil && a.task.Status == domaintasks.StatusQueued && a.runID == "" {
		return
	}
	prompt := strings.TrimSpace(a.prompt)
	attachments := a.attachmentPaths()
	if prompt == "" && len(attachments) > 0 {
		prompt = "请查看附件并继续任务。"
	}
	if a.task == nil && prompt == "" {
		return
	}
	if a.workspaceID == "" {
		a.newProject()
		return
	}
	if a.task == nil && a.workflow.Value() == "single_agent" && a.runtime.Value() == "" {
		a.errorText = "请先在设置中配置一个可用的 Agent。"
		return
	}
	version, runID := a.selection, a.runID
	a.busy, a.errorText = true, ""
	if runID != "" {
		if prompt == "" && !a.canResumeEmpty() {
			a.busy = false
			return
		}
		input := desktopservice.ResumeRunInput{Instruction: prompt, Model: a.model, ReasoningEffort: a.profileRequestEffort(), ServiceTier: a.serviceTier, Harness: a.continuationHarness()}
		// A workflow's steps carry their own Agent and model; a follow-up is
		// only text, so it never replaces a step's model or session.
		if a.task != nil && a.task.WorkflowID != "single_agent" {
			input = desktopservice.ResumeRunInput{Instruction: prompt}
		}
		definition, workflow := a.mentionWorkflow()
		var steps []string
		if workflow {
			var rest string
			if steps, rest = splitStepMentions(definition, prompt); len(steps) > 0 {
				if rest == "" && len(attachments) == 0 {
					a.busy = false
					a.errorText = "写下要交给这个步骤的内容。"
					return
				}
				input.Instruction = rest
			}
		}
		active := a.detail != nil && a.detail.Active
		if a.detail != nil && !active && a.detail.Run.Status != domainworkflows.RunRunning && a.detail.Run.Status != domainworkflows.RunPaused && a.detail.Run.Status != domainworkflows.RunCompleted {
			a.busy = false
			a.errorText = "此执行已结束，暂不支持继续。请新建任务。"
			return
		}
		go func() {
			persisted, err := a.backend.service.SubmitRunMessage(a.ctx, runID, desktopservice.RunMessageInput{
				Resume: input, AttachmentPaths: attachments, StepIDs: steps, Steer: steer,
			})
			core.Update(func() {
				if a.closed {
					return
				}
				a.busy = false
				if version != a.selection {
					return
				}
				a.fail(err)
				if err == nil || persisted {
					a.prompt = ""
					a.clearAttachments()
					// Like Wails: follow the conversation to the new message
					// and reconcile quietly; frames and run-state pushes show it.
					a.scroller.ScrollToEnd()
					a.reloadRun(runID)
				}
			})
		}()
		return
	}
	queued := a.task == nil && a.library.Queue
	var loop *bool
	if _, ok := a.composerWorkflow(); ok {
		a.syncComposerLoop()
		enabled := a.composerLoop.enabled
		loop = &enabled
	}
	if queued && loop != nil && *loop {
		a.busy = false
		a.errorText = "循环工作流请直接发送运行；关闭循环后可加入任务队列。"
		return
	}
	input := a.createTaskInput(prompt)
	var existing string
	if a.task != nil {
		existing = a.task.ID
	}
	go func() {
		var task domaintasks.Task
		var err error
		if existing == "" {
			task, err = a.backend.service.CreateTask(a.ctx, input)
		} else {
			task.ID = existing
		}
		core.Update(func() {
			if a.closed {
				return
			}
			a.busy = false
			if version != a.selection {
				return
			}
			a.fail(err)
			if task.ID != "" && existing == "" {
				a.taskID, a.task = task.ID, &task
				a.prompt = ""
				a.clearAttachments()
				a.loadContextGit()
				a.transcript.detail(desktopservice.RunDetail{Task: task})
				a.syncMessages()
				a.refresh()
			}
			if err != nil {
				return
			}
			if queued {
				a.enqueueTask(task.ID)
			} else {
				a.startWithLoop(task.ID, loop)
			}
		})
	}()
}

func (a *app) startWithLoop(taskID string, loop *bool) {
	a.busy = true
	version := a.selection
	go func() {
		var run domainworkflows.Run
		var err error
		if loop != nil {
			run, err = a.backend.service.StartRunLoop(a.ctx, taskID, *loop)
		} else {
			run, err = a.backend.service.StartRun(a.ctx, taskID)
		}
		core.Update(func() {
			if a.closed {
				return
			}
			a.busy = false
			if version != a.selection {
				return
			}
			a.fail(err)
			if err == nil {
				a.prompt = ""
				a.runtime.SetDisabled(true)
				a.workflow.SetDisabled(true)
				a.sandbox.SetDisabled(true)
				a.openRun(run.ID)
			}
		})
	}()
}

func (a *app) stop() {
	id, version := a.runID, a.selection
	if id == "" || a.busy || a.closed || a.instructionBusy() {
		return
	}
	a.busy = true
	go func() {
		_, err := a.backend.service.InterruptRun(a.ctx, id)
		core.Update(func() {
			if a.closed {
				return
			}
			a.busy = false
			if version != a.selection {
				return
			}
			a.fail(err)
			a.reloadRun(id)
		})
	}()
}

func (a *app) hasOmittedHistory() bool {
	return a.detail != nil && !a.transcript.complete && a.detail.RuntimeEventsTotal > len(a.detail.RuntimeEvents)
}

func (a *app) loadFullHistory() {
	id, version := a.runID, a.selection
	if id == "" || a.loading || !a.hasOmittedHistory() || a.historyLoading[id] {
		return
	}
	if a.historyLoading == nil {
		a.historyLoading = map[string]bool{}
	}
	a.historyLoading[id] = true
	go func() {
		events, err := a.backend.service.GetRunTranscript(a.ctx, id)
		core.Update(func() {
			delete(a.historyLoading, id)
			if a.closed || version != a.selection || a.runID != id {
				return
			}
			a.fail(err)
			if err == nil {
				a.transcript.history(events)
				a.transcript.markComplete()
				if a.detail != nil {
					a.detail.RuntimeEventsTotal = len(events)
					a.detail.RuntimeEvents = events
					a.detail.RuntimeEventsOmittedBefore = ""
				}
				a.syncMessages()
			}
		})
	}()
}

func (a *app) respondPermission(e *entry, decision string) {
	id := e.permission.ID
	if a.pendingResponses[id] {
		return
	}
	a.pendingResponses[id] = true
	runID, version := a.runID, a.selection
	go func() {
		err := a.backend.service.RespondPermission(desktopservice.PermissionDecisionInput{RunID: runID, RequestID: id, Decision: decision})
		core.Update(func() {
			if a.closed || version != a.selection {
				return
			}
			delete(a.pendingResponses, id)
			a.fail(err)
			if err == nil {
				a.transcript.resolvedPermissions[requestKey(e.step, id)] = true
				a.syncMessages()
			}
		})
	}()
}

func (a *app) toggleMultiAnswer(key, label string) {
	if a.multiAnswers == nil {
		a.multiAnswers = make(map[string]map[string]bool)
	}
	selected := a.multiAnswers[key]
	if selected == nil {
		selected = make(map[string]bool)
		a.multiAnswers[key] = selected
	}
	if selected[label] {
		delete(selected, label)
	} else {
		selected[label] = true
	}
}

func (a *app) questionAnswer(key string, q agentrun.UserInputQuestion) string {
	if !q.MultiSelect {
		return a.answers[key]
	}
	var parts []string
	selected := a.multiAnswers[key]
	for _, opt := range q.Options {
		if selected[opt.Label] {
			parts = append(parts, opt.Label)
		}
	}
	if custom := strings.TrimSpace(a.answers[key]); custom != "" {
		parts = append(parts, custom)
	}
	return strings.Join(parts, "\n")
}

func (a *app) respondQuestion(e *entry, cancelled bool) {
	id := e.question.ID
	if a.pendingResponses[id] {
		return
	}
	a.pendingResponses[id] = true
	answers := make(map[string]string)
	for _, q := range e.question.Questions {
		answers[q.ID] = a.questionAnswer(requestKey(e.step, id)+"/"+q.ID, q)
	}
	runID, version := a.runID, a.selection
	go func() {
		err := a.backend.service.RespondUserInput(desktopservice.UserInputResponseInput{RunID: runID, RequestID: id, Answers: answers, Cancelled: cancelled})
		core.Update(func() {
			if a.closed || version != a.selection {
				return
			}
			delete(a.pendingResponses, id)
			a.fail(err)
			if err == nil {
				a.transcript.resolvedQuestions[requestKey(e.step, id)] = true
				a.syncMessages()
			}
		})
	}()
}

func (a *app) editWorkflow(d domainworkflows.Definition) {
	a.editingWorkflow = d.ID
	a.ui.WorkflowDraft = domainworkflows.Normalize(d)
	a.ui.WorkflowRaw, a.ui.WorkflowStep = false, 0
	a.resetWorkflowForm()
	data, _ := json.MarshalIndent(d, "", "  ")
	a.workflowEditor.SetValue(string(data))
	a.workflowEditor.SetReadOnly(d.ID == "single_agent")
}

func (a *app) saveWorkflow() {
	var definition domainworkflows.Definition
	if err := json.Unmarshal([]byte(a.workflowEditor.Value()), &definition); err != nil {
		a.fail(fmt.Errorf("工作流 JSON 无效：%w", err))
		return
	}
	if err := domainworkflows.Validate(definition); err != nil {
		// Validate what is being saved, which in source mode is the JSON.
		a.ui.DAG.Validation, _ = err.(domainworkflows.ValidationErrors)
		a.fail(err)
		return
	}
	if a.editingWorkflow == "single_agent" {
		a.fail(fmt.Errorf("内置单 Agent 工作流不可修改"))
		return
	}
	if err := a.validateWorkflowModels(definition); err != nil {
		a.fail(err)
		return
	}
	id := a.editingWorkflow
	if a.busy {
		return
	}
	a.busy = true
	go func() {
		var err error
		if id == "" {
			_, err = a.backend.service.CreateDefinition(a.ctx, definition)
		} else {
			_, err = a.backend.service.UpdateDefinition(a.ctx, id, definition)
		}
		core.Update(func() {
			if a.closed {
				return
			}
			a.busy = false
			a.fail(err)
			if err == nil {
				a.editingWorkflow = definition.ID
				a.ui.SelectedWorkflow = definition.ID
				a.ui.WorkflowSource = false
				a.refresh()
			}
		})
	}()
}

func (a *app) enqueueTask(id string) {
	a.busy = true
	version := a.selection
	go func() {
		task, err := a.backend.service.EnqueueTask(a.ctx, id)
		core.Update(func() {
			if a.closed {
				return
			}
			a.busy = false
			a.fail(err)
			if err == nil {
				a.refresh()
				if version == a.selection {
					a.prompt = ""
					a.openTask(task)
				}
			}
		})
	}()
}
