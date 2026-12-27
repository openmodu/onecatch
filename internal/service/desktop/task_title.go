package desktop

import (
	"context"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

const maxGeneratedTaskTitleCharacters = 48

var taskTitlePrefix = regexp.MustCompile(`(?i)^(?:task\s+title|title|任务标题|标题)\s*[:：]\s*`)

// queueTaskTitleRefinement remembers the AI title request without starting a
// second Agent beside the user's first turn. On Linux, two simultaneous Codex
// app-server cold starts were effectively serial and delayed the real message
// by the entire title-generation turn.
func (a *Service) queueTaskTitleRefinement(taskID, provisionalTitle string) {
	a.titleMu.Lock()
	a.pendingTitles[taskID] = provisionalTitle
	a.titleMu.Unlock()
}

// refineTaskTitleAfterRun starts the queued title request only after the first
// real run has left the active set. The provisional prompt title is visible in
// the meantime, and this background work can no longer delay the first answer.
func (a *Service) refineTaskTitleAfterRun(runID string) {
	if a.rootCtx.Err() != nil {
		return
	}
	run, err := a.store.Repos.Workflows.GetRun(a.rootCtx, runID)
	if err != nil {
		return
	}
	a.titleMu.Lock()
	pending, ok := a.pendingTitles[run.TaskID]
	if ok {
		delete(a.pendingTitles, run.TaskID)
	}
	a.titleMu.Unlock()
	if !ok {
		return
	}
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		ctx, cancel := context.WithTimeout(a.rootCtx, 30*time.Second)
		defer cancel()
		task, err := a.store.Repos.Tasks.GetTask(ctx, run.TaskID)
		if err != nil || task.Title != pending || task.Category != "" || !task.DeletedAt.IsZero() {
			return
		}
		// Use the first turn's actual context and save both fields atomically.
		// The repository rejects a concurrent rename or category edit.
		_, _ = a.analyzeTaskDetails(ctx, task)
	}()
}

func (a *Service) cancelTaskTitleRefinement(taskID string) {
	a.titleMu.Lock()
	delete(a.pendingTitles, taskID)
	a.titleMu.Unlock()
}

// runTaskTitle never resumes the working session. Agy cannot enforce a
// read-only workspace, so only give it a disposable directory with --sandbox.
// Without a run ID or permission handler its ACP approval requests are denied.
func (a *Service) runTaskTitle(ctx context.Context, req agentrun.Request) (agentrun.Result, error) {
	req.Ephemeral = true
	req.Sandbox = agentrun.SandboxReadOnly
	if req.Workspace == "" || req.Runtime == agentrun.RuntimeAgy {
		dir, err := os.MkdirTemp("", "onecatch-session-analysis-")
		if err != nil {
			return agentrun.Result{}, err
		}
		defer os.RemoveAll(dir)
		req.Workspace = dir
		if req.Runtime == agentrun.RuntimeAgy {
			req.Sandbox = agentrun.SandboxWorkspaceWrite
		}
	}
	return a.runtimes.Run(ctx, req, nil)
}

func normalizeGeneratedTaskTitle(value string) string {
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(value), "```", ""), "\n")
	title := ""
	for _, line := range lines {
		if candidate := strings.TrimSpace(line); candidate != "" {
			title = candidate
			break
		}
	}
	title = taskTitlePrefix.ReplaceAllString(title, "")
	title = strings.TrimSpace(strings.Trim(title, "\"'`“”‘’"))
	title = strings.TrimRight(title, "。.!！?？;；")
	return truncateTaskTitle(title)
}

var titleBullet = regexp.MustCompile(`^(?:#{1,6}|[-*+]|\d+[.)])\s+`)
var titleCourtesy = regexp.MustCompile(`^(?:请帮我|麻烦帮我|帮我|请你)\s*`)

func taskTitleFromPrompt(value, fallback string) string {
	for _, line := range strings.Split(value, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" {
			continue
		}
		line = titleBullet.ReplaceAllString(line, "")
		if strings.HasPrefix(line, "```") {
			continue
		}
		line = titleCourtesy.ReplaceAllString(line, "")
		if line == "" {
			continue
		}
		return truncateTaskTitle(strings.Join(strings.Fields(line), " "))
	}
	return fallback
}

func truncateTaskTitle(value string) string {
	characters := []rune(strings.TrimSpace(value))
	if len(characters) <= maxGeneratedTaskTitleCharacters {
		return string(characters)
	}
	return string(characters[:maxGeneratedTaskTitleCharacters-1]) + "…"
}
