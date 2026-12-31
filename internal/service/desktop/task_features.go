package desktop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	domaintasks "github.com/openmodu/onecatch/internal/domain/tasks"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"

	"github.com/openmodu/onecatch/internal/platform/processexec"
	"github.com/openmodu/onecatch/internal/service/worker"
	workflowuc "github.com/openmodu/onecatch/internal/usecase/workflows"
)

const (
	maxAttachmentCount     = 8
	maxAttachmentSize      = 20 << 20
	maxVideoAttachmentSize = worker.MaxSharedVideoBytes
	maxAttachmentTotal     = 100 << 20
)

func attachmentSizeLimit(path string) int64 {
	if worker.IsVideoExt(path) {
		return maxVideoAttachmentSize
	}
	return maxAttachmentSize
}

type PastedImageInput struct {
	Name       string `json:"name"`
	MIMEType   string `json:"mimeType"`
	DataBase64 string `json:"dataBase64"`
}

var pastedImageExtensions = map[string]string{
	"image/gif":  ".gif",
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

func pastedAttachmentRoot() string {
	return filepath.Join(os.TempDir(), "onecatch-pasted-attachments")
}

func (a *Service) localAttachmentRoot() string {
	return filepath.Join(a.store.Data.Paths.Root, "attachments")
}

// StagePastedImage turns a browser clipboard Blob into an ordinary local file.
// Every runtime receives attachment paths, so keeping pasted screenshots on the
// same path-based pipeline makes the feature available to all Agent harnesses.
func (a *Service) StagePastedImage(ctx context.Context, input PastedImageInput) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	encoded := strings.TrimSpace(input.DataBase64)
	if len(encoded) == 0 || len(encoded) > base64.StdEncoding.EncodedLen(maxAttachmentSize)+4 {
		return "", coded("attachment_invalid", "pasted image data is empty or too large")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 || len(data) > maxAttachmentSize {
		return "", coded("attachment_invalid", "pasted image data is invalid")
	}
	detected := http.DetectContentType(data)
	extension, supported := pastedImageExtensions[detected]
	if !supported {
		return "", coded("attachment_invalid", "clipboard content is not a supported image")
	}
	if requested := strings.TrimSpace(input.MIMEType); requested != "" && requested != detected {
		return "", coded("attachment_invalid", "clipboard image type does not match its content")
	}
	name := safeAttachmentName(strings.TrimSpace(input.Name))
	if name == "attachment" {
		name = "screenshot" + extension
	} else if strings.Split(mime.TypeByExtension(strings.ToLower(filepath.Ext(name))), ";")[0] != detected {
		name = strings.TrimSuffix(name, filepath.Ext(name)) + extension
	}
	directory := filepath.Join(pastedAttachmentRoot(), randomID("paste"))
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", fmt.Errorf("create pasted attachment directory: %w", err)
	}
	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		_ = os.RemoveAll(directory)
		return "", fmt.Errorf("write pasted attachment: %w", err)
	}
	return path, nil
}

func (a *Service) DiscardStagedAttachment(path string) error {
	if !isStagedAttachment(path) {
		return nil
	}
	return os.RemoveAll(filepath.Dir(filepath.Clean(path)))
}

// ReadAttachmentPreview is intentionally limited to OneCatch-managed task and
// clipboard directories. The asset handler must never become an arbitrary
// local-file server just because the frontend supplies an absolute path.
func (a *Service) ReadAttachmentPreview(ctx context.Context, path string) ([]byte, string, error) {
	clean := filepath.Clean(strings.TrimSpace(path))
	allowed := isStagedAttachment(clean) && resolvedPathWithin(clean, pastedAttachmentRoot())
	if !allowed {
		allowed = resolvedPathWithin(clean, a.localAttachmentRoot())
	}
	if !allowed {
		workspaces, err := a.store.Repos.Tasks.ListWorkspaces(ctx)
		if err != nil {
			return nil, "", err
		}
		for _, workspace := range workspaces {
			if workspace.RemoteFS == nil && resolvedPathWithin(clean, filepath.Join(workspace.Path, ".onecatch", "attachments")) {
				allowed = true
				break
			}
		}
	}
	if !allowed {
		tasks, err := a.store.Repos.Tasks.ListTasks(ctx, "")
		if err != nil {
			return nil, "", err
		}
		for _, task := range tasks {
			if task.Worktree == nil {
				continue
			}
			for _, attachment := range task.Attachments {
				if filepath.Clean(attachment.StoredPath) == clean && resolvedPathWithin(clean, filepath.Join(task.Worktree.Path, ".onecatch", "attachments", task.ID)) {
					allowed = true
					break
				}
			}
			if allowed {
				break
			}
		}
	}
	if !allowed {
		return nil, "", coded("attachment_invalid", "attachment preview path is not managed by OneCatch")
	}
	data, err := os.ReadFile(clean)
	if err != nil || len(data) == 0 || len(data) > maxAttachmentSize {
		return nil, "", coded("attachment_invalid", "attachment preview is unavailable")
	}
	mimeType := http.DetectContentType(data)
	if _, supported := pastedImageExtensions[mimeType]; !supported {
		return nil, "", coded("attachment_invalid", "attachment is not a previewable image")
	}
	return data, mimeType, nil
}

func pathWithin(path, root string) bool {
	relative, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	return err == nil && relative != "." && relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}

func resolvedPathWithin(path, root string) bool {
	resolvedPath, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return false
	}
	resolvedRoot, err := filepath.EvalSymlinks(filepath.Clean(root))
	return err == nil && pathWithin(resolvedPath, resolvedRoot)
}

func isStagedAttachment(path string) bool {
	if !pathWithin(path, pastedAttachmentRoot()) {
		return false
	}
	relative, err := filepath.Rel(pastedAttachmentRoot(), filepath.Clean(path))
	return err == nil && len(strings.Split(relative, string(os.PathSeparator))) == 2
}

func (a *Service) RenameTask(ctx context.Context, taskID, title string) (domaintasks.Task, error) {
	task, err := a.store.Repos.Tasks.GetTask(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return task, coded("task_not_found", "task was not found")
	}
	title = strings.TrimSpace(title)
	if title == "" || len([]rune(title)) > 160 {
		return task, coded("task_invalid", "task title must contain 1 to 160 characters")
	}
	task.Title = title
	task.UpdatedAt = time.Now().UTC()
	if err := a.store.Repos.Tasks.SaveTask(ctx, task); err != nil {
		return task, err
	}
	a.cancelTaskTitleRefinement(task.ID)
	return task, nil
}

func (a *Service) SetTaskPinned(ctx context.Context, taskID string, pinned bool) (domaintasks.Task, error) {
	task, err := a.store.Repos.Tasks.GetTask(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return task, coded("task_not_found", "task was not found")
	}
	task.Pinned = pinned
	if err := a.store.Repos.Tasks.SaveTask(ctx, task); err != nil {
		return task, err
	}
	return task, nil
}

func (a *Service) DeleteTask(ctx context.Context, taskID string) error {
	task, err := a.store.Repos.Tasks.GetTask(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return coded("task_not_found", "task was not found")
	}
	runs, err := a.store.Repos.Workflows.ListRunsByTask(ctx, task.ID)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if a.isActive(run.ID) || run.Status == domainworkflows.RunRunning {
			return coded("task_active", "interrupt the active run before deleting this task")
		}
	}
	workspace, _ := a.resolveTaskWorkspace(ctx, task)
	if err := a.store.Repos.Tasks.DeleteTask(ctx, task.ID); err != nil {
		return err
	}
	a.cancelTaskTitleRefinement(task.ID)
	_ = os.RemoveAll(filepath.Join(a.localAttachmentRoot(), task.ID))
	if workspace.Path != "" && workspace.RemoteFS == nil {
		_ = os.RemoveAll(filepath.Join(workspace.Path, ".onecatch", "attachments", task.ID))
	}
	go a.reconcileWorkspaceQueue(task.WorkspaceID)
	return nil
}

func (a *Service) EnqueueInstruction(ctx context.Context, runID string, input InstructionInput) (domainworkflows.Instruction, error) {
	return a.enqueueInstruction(ctx, runID, input, false, false, domainworkflows.InstructionPending)
}

// QueueFollowUp persists a message for the next Agent turn. If the active turn
// reaches its terminal transition before the message is observed, dispatch's
// completion hook resumes the same run and session automatically.
func (a *Service) QueueFollowUp(ctx context.Context, runID string, input InstructionInput) (domainworkflows.Instruction, error) {
	a.followUpMu.Lock()
	defer a.followUpMu.Unlock()
	instruction, err := a.enqueueInstruction(ctx, runID, input, false, true, domainworkflows.InstructionPending)
	if err != nil {
		return instruction, err
	}
	if err := a.resumePendingFollowUpLocked(ctx, runID); err != nil {
		return instruction, err
	}
	return instruction, nil
}

func (a *Service) enqueueInstruction(ctx context.Context, runID string, input InstructionInput, priority, followUp bool, status domainworkflows.InstructionStatus) (domainworkflows.Instruction, error) {
	run, err := a.store.Repos.Workflows.GetRun(ctx, strings.TrimSpace(runID))
	if err != nil {
		return domainworkflows.Instruction{}, coded("run_not_found", "run was not found")
	}
	if run.Status != domainworkflows.RunRunning && run.Status != domainworkflows.RunPaused && run.Status != domainworkflows.RunCompleted {
		return domainworkflows.Instruction{}, coded("run_invalid_state", "instructions can only be queued for running, paused, or completed runs")
	}
	if followUp && run.Status == domainworkflows.RunPaused {
		return domainworkflows.Instruction{}, coded("run_invalid_state", "follow-ups can only be queued while a run is active or just completed")
	}
	stepID := strings.TrimSpace(input.StepID)
	if stepID != "" {
		definition, err := a.store.Repos.Workflows.GetRunDefinition(ctx, run.ID)
		if err != nil {
			return domainworkflows.Instruction{}, mapError(err)
		}
		if _, ok := domainworkflows.FindStep(definition, stepID); !ok {
			return domainworkflows.Instruction{}, coded("workflow_step_not_found", "the workflow step was not found")
		}
	}
	task, err := a.store.Repos.Tasks.GetTask(ctx, run.TaskID)
	if err != nil {
		return domainworkflows.Instruction{}, err
	}
	attachments, err := a.persistAttachments(ctx, task, input.AttachmentPaths)
	if err != nil {
		return domainworkflows.Instruction{}, err
	}
	paths := make([]string, 0, len(attachments))
	for _, attachment := range attachments {
		paths = append(paths, attachment.StoredPath)
	}
	instruction := domainworkflows.Instruction{ID: randomID("instruction"), StepID: stepID, Content: strings.TrimSpace(input.Content), Attachments: paths, Priority: priority, FollowUp: followUp, Status: status, CreatedAt: time.Now().UTC()}
	if instruction.Content == "" && len(paths) > 0 {
		instruction.Content = "Review the attached files."
	}
	eventStepID := run.CurrentStepID
	if stepID != "" {
		eventStepID = stepID
	}
	saved, err := a.store.Repos.Workflows.EnqueueInstruction(ctx, run.ID, instruction)
	if err != nil {
		return saved, mapError(err)
	}
	_, _ = a.store.Repos.Workflows.AppendEvent(ctx, domainworkflows.WorkflowEvent{RunID: run.ID, Type: "instruction.queued", StepID: eventStepID, Payload: localEventPayload(map[string]any{"instructionId": saved.ID, "priority": priority, "attachments": len(paths)}), At: time.Now().UTC()})
	return saved, nil
}

func (a *Service) EditInstruction(ctx context.Context, runID, instructionID, content string) (domainworkflows.Instruction, error) {
	item, err := a.store.Repos.Workflows.UpdateInstructionContent(ctx, runID, instructionID, content)
	if err != nil {
		return item, mapError(err)
	}
	_, _ = a.store.Repos.Workflows.AppendEvent(ctx, domainworkflows.WorkflowEvent{RunID: runID, Type: "instruction.edited", Payload: localEventPayload(map[string]any{"instructionId": instructionID}), At: time.Now().UTC()})
	return item, nil
}

func (a *Service) RemoveInstruction(ctx context.Context, runID, instructionID string) error {
	if err := a.store.Repos.Workflows.RemoveInstruction(ctx, runID, instructionID); err != nil {
		return mapError(err)
	}
	_, _ = a.store.Repos.Workflows.AppendEvent(ctx, domainworkflows.WorkflowEvent{RunID: runID, Type: "instruction.removed", Payload: localEventPayload(map[string]any{"instructionId": instructionID}), At: time.Now().UTC()})
	return nil
}

func (a *Service) InterruptAndInsert(ctx context.Context, runID string, input InstructionInput) (domainworkflows.Instruction, error) {
	instruction, err := a.enqueueInstruction(ctx, runID, input, true, false, domainworkflows.InstructionPending)
	if err != nil {
		return instruction, err
	}
	if err := a.interruptAndResume(ctx, runID); err != nil {
		_ = a.store.Repos.Workflows.RemoveInstruction(context.Background(), runID, instruction.ID)
		return instruction, err
	}
	return instruction, nil
}

// CanResumeQueuedInstruction excludes pauses that require a separate decision.
func CanResumeQueuedInstruction(run domainworkflows.Run) bool {
	return run.Status == domainworkflows.RunPaused && run.PauseReason == workflowuc.PauseReasonInterrupted
}

// SteerInstruction promotes one pending message, keeping its ID and attachments.
func (a *Service) SteerInstruction(ctx context.Context, runID, instructionID string) (domainworkflows.Instruction, error) {
	a.followUpMu.Lock()
	defer a.followUpMu.Unlock()
	runID, instructionID = strings.TrimSpace(runID), strings.TrimSpace(instructionID)
	active := a.isActive(runID)
	if !active {
		// Verify the previous owner before mutating queue order or recording a steer.
		if err := a.recoverBeforeSend(ctx, runID); err != nil {
			return domainworkflows.Instruction{}, err
		}
		run, err := a.store.Repos.Workflows.GetRun(ctx, runID)
		if err != nil {
			return domainworkflows.Instruction{}, mapError(err)
		}
		if !CanResumeQueuedInstruction(run) && run.Status != domainworkflows.RunCompleted {
			return domainworkflows.Instruction{}, coded("run_invalid_state", "请先处理当前任务状态，再发送队列消息。")
		}
	}
	instruction, err := a.store.Repos.Workflows.UpdateInstructionMode(ctx, runID, instructionID, true, false)
	if err != nil {
		return instruction, mapError(err)
	}
	if active {
		err = a.interruptAndResume(ctx, runID)
	} else {
		_, err = a.ResumeRun(ctx, runID, "")
	}
	if err != nil {
		_, _ = a.store.Repos.Workflows.UpdateInstructionMode(context.Background(), runID, instruction.ID, false, true)
		return instruction, err
	}
	_, _ = a.store.Repos.Workflows.AppendEvent(ctx, domainworkflows.WorkflowEvent{RunID: runID, Type: "instruction.steered", Payload: localEventPayload(map[string]any{"instructionId": instruction.ID}), At: time.Now().UTC()})
	return instruction, nil
}

func (a *Service) interruptAndResume(ctx context.Context, runID string) error {
	if _, err := a.InterruptRun(ctx, runID); err != nil {
		// The turn may have completed between the UI reading "running" and
		// this interrupt reaching the service. Preserve the user's message by
		// starting it as the next turn instead of reporting a stale-state error.
		run, getErr := a.store.Repos.Workflows.GetRun(ctx, runID)
		if getErr == nil && run.Status == domainworkflows.RunCompleted && !a.isActive(runID) {
			if _, resumeErr := a.ResumeRun(ctx, runID, ""); resumeErr == nil {
				return nil
			}
		}
		return err
	}
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		timer := time.NewTimer(15 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-a.rootCtx.Done():
				return
			case <-timer.C:
				return
			case <-ticker.C:
				if a.isActive(runID) {
					continue
				}
				run, getErr := a.store.Repos.Workflows.GetRun(context.Background(), runID)
				if getErr == nil && run.Status == domainworkflows.RunPaused {
					_, _ = a.ResumeRun(context.Background(), runID, "")
				}
				return
			}
		}
	}()
	return nil
}

func (a *Service) resumePendingFollowUp(runID string) {
	a.followUpMu.Lock()
	defer a.followUpMu.Unlock()
	if err := a.resumePendingFollowUpLocked(context.Background(), runID); err != nil {
		a.mu.Lock()
		a.lastErrors[runID] = mapError(err).Error()
		a.mu.Unlock()
		a.markRunStateDirty(runID)
	}
}

func (a *Service) resumePendingFollowUpLocked(ctx context.Context, runID string) error {
	run, err := a.store.Repos.Workflows.GetRun(ctx, runID)
	if err != nil || run.Status != domainworkflows.RunCompleted || a.isActive(runID) {
		return err
	}
	instructions, err := a.store.Repos.Workflows.ListInstructions(ctx, runID)
	if err != nil {
		return err
	}
	for _, instruction := range instructions {
		if instruction.Status == domainworkflows.InstructionPending && instruction.FollowUp {
			_, err = a.ResumeRun(ctx, runID, "")
			return err
		}
	}
	return nil
}

func (a *Service) persistAttachments(ctx context.Context, task domaintasks.Task, paths []string) ([]domaintasks.Attachment, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	if task.WorkerID != "" && task.WorkerID != "local" {
		return nil, coded("worker_attachments_unsupported", "remote conversations cannot access local attachments")
	}
	if len(paths) > maxAttachmentCount {
		return nil, coded("attachment_limit", fmt.Sprintf("a maximum of %d attachments is allowed", maxAttachmentCount))
	}
	workspace, err := a.resolveTaskWorkspace(ctx, task)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(workspace.Path, ".onecatch", "attachments", task.ID)
	if workspace.RemoteFS != nil {
		for _, source := range paths {
			if !isStagedAttachment(source) {
				return nil, coded("remote_fs_attachments_unsupported", "remote FS workspaces only accept locally pasted images")
			}
		}
		root = filepath.Join(a.localAttachmentRoot(), task.ID)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("create attachment directory: %w", err)
	}
	if workspace.RemoteFS == nil {
		_ = excludeLocalOneCatch(workspace.Path)
	}
	var total int64
	items := make([]domaintasks.Attachment, 0, len(paths))
	for _, source := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		abs, err := filepath.Abs(strings.TrimSpace(source))
		if err != nil {
			return nil, coded("attachment_invalid", "attachment path cannot be resolved")
		}
		info, err := os.Stat(abs)
		if err != nil || !info.Mode().IsRegular() {
			return nil, coded("attachment_invalid", "attachment must be a readable file")
		}
		limit := attachmentSizeLimit(abs)
		if info.Size() > limit || total+info.Size() > maxAttachmentTotal {
			return nil, coded("attachment_limit", "attachment size limit exceeded")
		}
		total += info.Size()
		id := randomID("attachment")
		name := safeAttachmentName(filepath.Base(abs))
		destination := filepath.Join(root, id+"-"+name)
		if err := copyFileAtomic(abs, destination, limit); err != nil {
			return nil, err
		}
		items = append(items, domaintasks.Attachment{ID: id, Name: filepath.Base(abs), OriginalPath: abs, StoredPath: destination, MIMEType: mime.TypeByExtension(strings.ToLower(filepath.Ext(abs))), Size: info.Size(), CreatedAt: time.Now().UTC()})
	}
	return items, nil
}

func safeAttachmentName(value string) string {
	value = regexp.MustCompile(`[^a-zA-Z0-9._-]+`).ReplaceAllString(value, "-")
	value = strings.Trim(value, ".-")
	if value == "" {
		return "attachment"
	}
	return value
}

func copyFileAtomic(source, destination string, limit int64) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	temp := destination + ".tmp"
	output, err := os.OpenFile(temp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, io.LimitReader(input, limit+1))
	closeErr := output.Close()
	if copyErr != nil {
		_ = os.Remove(temp)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(temp)
		return closeErr
	}
	return os.Rename(temp, destination)
}

func excludeLocalOneCatch(workspace string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	output, err := processexec.CommandContext(ctx, "git", "-C", workspace, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude").Output()
	if err != nil {
		return nil
	} // ordinary non-Git workspace
	path := strings.TrimSuffix(string(output), "\n")
	content, _ := os.ReadFile(path)
	if strings.Contains(string(content), "\n.onecatch/\n") || strings.HasPrefix(string(content), ".onecatch/\n") {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.WriteString("\n.onecatch/\n")
	return err
}

func localEventPayload(value any) json.RawMessage {
	payload, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return payload
}

func (a *Service) UpdateTaskDetails(ctx context.Context, taskID, title, category string) (domaintasks.Task, error) {
	title, category = strings.TrimSpace(title), strings.TrimSpace(category)
	if title == "" || len([]rune(title)) > 160 || !domaintasks.ValidCategory(category) {
		return domaintasks.Task{}, coded("task_invalid", "invalid task title or category")
	}
	task, err := a.store.Repos.Tasks.UpdateTaskDetails(ctx, strings.TrimSpace(taskID), title, category, time.Now().UTC())
	if err != nil {
		return task, err
	}
	a.cancelTaskTitleRefinement(task.ID)
	return task, nil
}
