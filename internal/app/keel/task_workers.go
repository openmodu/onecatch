package keeldesktop

import (
	"strings"

	"github.com/dyike/keel/ui/core"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	domainworkspaces "github.com/openmodu/onecatch/internal/domain/workspaces"
	"github.com/openmodu/onecatch/internal/service/worker"
)

func workerLabel(w worker.Info) string {
	name := w.Name
	if name == "" {
		name = w.ID
	}
	if name == "volc sandbox" || name == "Volcengine Sandbox" || strings.HasPrefix(name, "Volcengine Sandbox ·") {
		return "codex volc_sandbox"
	}
	return name
}

func workerSupportsHarness(w worker.Info, harness string) bool {
	return w.Enabled && (w.Provider != worker.ProviderVolcengineSandbox || harness == "codex")
}

func (a *app) remoteConversation() bool { return a.workerID != "" && a.workerID != "local" }

func (a *app) conversationWorkerReady() bool {
	if !a.remoteConversation() {
		return true
	}
	w, found := a.selectedWorker()
	return found && a.settings.Experimental.RemoteWorkersEnabled && a.workspaceForID(a.workspaceID).RemoteFS == nil && workerSupportsHarness(w, a.runtime.Value()) && len(a.attachments.Items) == 0
}

func (a *app) selectedWorker() (worker.Info, bool) {
	for _, w := range a.workers {
		if w.ID == a.workerID {
			return w, true
		}
	}
	return worker.Info{}, false
}

// Execution targets are immutable once a task exists. Remote FS and local
// attachments stay on the local Agent path, as in the original composer.
func (a *app) selectConversationWorker(id, harness string) bool {
	if a.task != nil || a.busy || a.loading || !a.settings.Experimental.RemoteWorkersEnabled || a.workspaceForID(a.workspaceID).RemoteFS != nil || len(a.attachments.Items) > 0 || a.attachments.Loading || a.attachments.Picking {
		return false
	}
	for _, w := range a.workers {
		if w.ID != id || !workerSupportsHarness(w, harness) {
			continue
		}
		for _, r := range a.runtimes {
			if r.ID == harness && r.Enabled && r.Available {
				a.workerID = id
				a.workflow.SetValue("single_agent")
				a.runtime.SetValue(harness)
				a.resetProfileSelection()
				a.workbench.WorktreeMode, a.workbench.Worktree = "project", nil
				a.workbench.WorktreeVersion++
				a.buildWorktreeMenu()
				a.loadContextGit()
				a.updateWorkerSandbox()
				if a.ui.Executor != nil {
					a.ui.Executor.SetValue(false)
				}
				return true
			}
		}
	}
	return false
}

func (a *app) selectLocalConversation(harness, workflow string) {
	if a.task != nil || a.busy || a.loading {
		return
	}
	if a.remoteConversation() {
		a.resetProfileSelection()
	} else if a.runtime.Value() != harness {
		a.resetProfileSelection()
	}
	a.workerID = ""
	a.runtime.SetValue(harness)
	a.workflow.SetValue(workflow)
	a.updateWorkerSandbox()
	if a.ui.Executor != nil {
		a.ui.Executor.SetValue(false)
	}
}

func (a *app) activeWorkspace() (domainworkspaces.Workspace, bool) {
	for _, w := range a.workspaces {
		if w.ID == a.workspaceID {
			return w, true
		}
	}
	if a.detail != nil && a.detail.Workspace.ID != "" {
		return a.detail.Workspace, true
	}
	return domainworkspaces.Workspace{}, false
}

func (a *app) effectiveConversationSandbox() string {
	if a.detail != nil && len(a.detail.Workflow.Steps) > 0 {
		rank := map[string]int{"read-only": 0, "workspace-write": 1, "full": 2}
		best := ""
		for _, step := range a.detail.Workflow.Steps {
			if step.Kind == domainworkflows.StepCommand {
				continue
			}
			if _, ok := rank[step.Sandbox]; ok && (best == "" || rank[step.Sandbox] > rank[best]) {
				best = step.Sandbox
			}
		}
		if best != "" {
			return best
		}
	}
	if a.task != nil && a.task.Sandbox != "" {
		return a.task.Sandbox
	}
	return "workspace-write"
}

func (a *app) syncConversationSandbox() {
	a.updateWorkerSandbox()
	if a.task == nil {
		a.sandbox.SetDisabled(false)
		return
	}
	current := a.effectiveConversationSandbox()
	if a.sandbox.Value() != current {
		a.sandbox.SetValue(current)
	}
	disabled := a.busy || (a.detail != nil && (a.detail.Active || a.detail.Run.Status == domainworkflows.RunRunning || a.detail.Run.Status == domainworkflows.RunCancelled))
	a.sandbox.SetDisabled(disabled)
}

func (a *app) changeConversationSandbox(next string) {
	if a.task == nil || a.backend == nil || a.backend.service == nil {
		return
	}
	prev := a.effectiveConversationSandbox()
	if next == "" || next == prev {
		return
	}
	if a.busy || a.loading || (a.detail != nil && (a.detail.Active || a.detail.Run.Status == domainworkflows.RunRunning)) {
		a.sandbox.SetValue(prev)
		return
	}
	taskID, version := a.task.ID, a.selection
	a.busy, a.errorText = true, ""
	a.sandbox.SetDisabled(true)
	go func() {
		updated, err := a.backend.service.UpdateTaskSandbox(a.ctx, taskID, next)
		core.Update(func() {
			if a.closed {
				return
			}
			a.busy = false
			if version != a.selection {
				return
			}
			if err != nil {
				a.sandbox.SetValue(prev)
				a.syncConversationSandbox()
				a.fail(err)
				return
			}
			if a.task != nil && a.task.ID == updated.ID {
				t := updated
				a.task = &t
			}
			if a.detail != nil && a.detail.Task.ID == updated.ID {
				a.detail.Task = updated
				for i := range a.detail.Workflow.Steps {
					if a.detail.Workflow.Steps[i].Kind != domainworkflows.StepCommand {
						a.detail.Workflow.Steps[i].Sandbox = updated.Sandbox
					}
				}
			}
			a.syncConversationSandbox()
			a.refresh()
		})
	}()
}

func (a *app) updateWorkerSandbox() {
	ws, hasWS := a.activeWorkspace()
	fullBlocked := !a.settings.Security.AllowFullSandbox || a.remoteConversation() || (hasWS && ws.RemoteFS != nil)
	writeBlocked := false
	if hasWS && !ws.InheritSandbox && ws.DefaultSandbox != "" {
		if ws.DefaultSandbox != "full" {
			fullBlocked = true
		}
		if ws.DefaultSandbox == "read-only" {
			writeBlocked = true
		}
	}
	a.sandbox.SetOptionDisabled("full", fullBlocked)
	a.sandbox.SetOptionDisabled("workspace-write", writeBlocked)
	if a.task == nil {
		if fullBlocked && a.sandbox.Value() == "full" {
			a.sandbox.SetValue("workspace-write")
		}
		if writeBlocked && a.sandbox.Value() != "read-only" {
			a.sandbox.SetValue("read-only")
		}
	}
}

func (a *app) conversationLabel(local string) string {
	if !a.remoteConversation() {
		return local
	}
	w, ok := a.selectedWorker()
	if !ok {
		return local + " · " + a.workerID
	}
	if w.Provider == worker.ProviderVolcengineSandbox {
		return workerLabel(w)
	}
	return local + " · " + workerLabel(w)
}
