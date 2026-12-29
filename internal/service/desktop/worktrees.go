package desktop

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	domaintasks "github.com/openmodu/onecatch/internal/domain/tasks"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	domainworkspaces "github.com/openmodu/onecatch/internal/domain/workspaces"
	"github.com/openmodu/onecatch/internal/repo/workspacelock"
)

func (a *Service) GitListWorktrees(ctx context.Context, workspaceID string) ([]domainworkspaces.Worktree, error) {
	workspace, err := a.store.Repos.Tasks.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if workspace.RemoteFS != nil {
		return nil, coded("worktree_local_only", "worktree selection is currently available for local projects")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	items, err := a.git.ListWorktrees(ctx, workspace.Path)
	if err != nil {
		return nil, err
	}
	for n := range items {
		items[n].ContextID = fmt.Sprintf("worktree:%s:%x", workspace.ID, sha256.Sum256([]byte(items[n].Path)))
	}
	return items, nil
}

func (a *Service) resolveWorktreeContext(ctx context.Context, id string) (domainworkspaces.Workspace, error) {
	parts := strings.Split(id, ":")
	if len(parts) != 3 {
		return domainworkspaces.Workspace{}, coded("worktree_invalid", "invalid worktree context")
	}
	items, err := a.GitListWorktrees(ctx, parts[1])
	if err != nil {
		return domainworkspaces.Workspace{}, err
	}
	for _, item := range items {
		if item.ContextID == id && !item.Unavailable {
			return a.resolveTaskWorkspace(ctx, domaintasks.Task{WorkspaceID: parts[1], Worktree: &item})
		}
	}
	return domainworkspaces.Workspace{}, coded("worktree_unavailable", "worktree is no longer available")
}

func (a *Service) resolveTaskWorkspace(ctx context.Context, task domaintasks.Task) (domainworkspaces.Workspace, error) {
	workspace, err := a.storedWorkspace(ctx, task.WorkspaceID)
	if err != nil {
		return domainworkspaces.Workspace{}, err
	}
	if task.Worktree == nil {
		if workspace.RemoteFS == nil {
			canonical, err := filepath.EvalSymlinks(workspace.Path)
			if err != nil {
				return domainworkspaces.Workspace{}, err
			}
			probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			if identity, err := a.git.WorktreeIdentity(probeCtx, canonical); err == nil {
				canonical = identity.Root
			}
			workspace.LockID = fmt.Sprintf("workdir_%x", sha256.Sum256([]byte(canonical)))
		}
		return workspace, nil
	}
	if workspace.RemoteFS != nil {
		return domainworkspaces.Workspace{}, coded("worktree_local_only", "worktree target must be local")
	}
	binding := task.Worktree
	if binding.Unavailable {
		return domainworkspaces.Workspace{}, coded("worktree_removed", "此会话的 Worktree 已清理，请新建会话继续工作")
	}
	info, err := os.Stat(binding.Path)
	if err != nil || !info.IsDir() {
		return domainworkspaces.Workspace{}, coded("worktree_missing", "the task's worktree directory is missing")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	identity, err := a.git.WorktreeIdentity(ctx, binding.Path)
	if err != nil || identity.GitDir != binding.GitDir || identity.CommonDir != binding.CommonDir || identity.Root != binding.Root {
		return domainworkspaces.Workspace{}, coded("worktree_changed", "the task's worktree identity has changed")
	}
	workspace.Path = filepath.Clean(binding.Path)
	workspace.LockID = fmt.Sprintf("workdir_%x", sha256.Sum256([]byte(binding.Root)))
	workspace.ID = binding.ContextID
	// Tools use the validated directory context; locks use physical checkout identity.
	return workspace, nil
}

// Empty mode follows the saved project preference. An explicit checkout or
// project-directory override applies only to the task being created.
func resolveWorktreeMode(auto bool, mode, id string) (string, error) {
	switch mode {
	case "", "default":
		if id != "" {
			return "existing", nil
		}
		if auto {
			return "new", nil
		}
		return "project", nil
	case "project", "new":
		if id != "" {
			return "", coded("worktree_invalid", "worktree mode conflicts with a selected directory")
		}
		return mode, nil
	case "existing":
		if id != "" {
			return mode, nil
		}
	}
	return "", coded("worktree_invalid", "invalid worktree selection")
}

// Check the resolved session permission before any checkout. A read-only
// session can use the current branch without attempting a Git switch.
func (a *Service) selectTaskBranch(ctx context.Context, workspace domainworkspaces.Workspace, task domaintasks.Task, mode, branch string) error {
	if mode != "project" || task.WorkerID != "" || task.WorkspaceID != workspace.ID {
		return coded("worktree_invalid", "branch selection requires the project directory")
	}
	git := a.gitForWorkspace(workspace)
	if task.Sandbox != "read-only" {
		return git.SwitchBranch(ctx, workspace.Path, branch)
	}
	branches, err := git.ListBranches(ctx, workspace.Path)
	if err != nil {
		return err
	}
	for _, b := range branches {
		if b.Current && b.Name == branch {
			return nil
		}
	}
	return coded("task_read_only", "read-only tasks cannot switch branches")
}

func (a *Service) createTaskWorktree(ctx context.Context, workspace domainworkspaces.Workspace, taskID string) (domainworkspaces.Worktree, error) {
	if workspace.RemoteFS != nil {
		return domainworkspaces.Worktree{}, coded("worktree_local_only", "automatic worktrees currently require a local Git project")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	destination := filepath.Join(a.store.Data.Paths.Root, "worktrees", workspace.ID, taskID)
	branch := "onecatch/" + taskID
	binding, err := a.git.CreateWorktree(ctx, workspace.Path, destination, branch)
	if err != nil {
		return domainworkspaces.Worktree{}, coded("worktree_create_failed", fmt.Sprintf("could not create worktree at %s (branch %s): %v; the project directory was not used as a fallback", destination, branch, err))
	}
	binding.ContextID = fmt.Sprintf("worktree:%s:%x", workspace.ID, sha256.Sum256([]byte(binding.Path)))
	binding.Managed = true
	return binding, nil
}

func worktreeTaskError(task domaintasks.Task, err error) error {
	if task.Worktree == nil || !task.Worktree.Managed {
		return err
	}
	return coded("worktree_task_failed", fmt.Sprintf("%v; worktree preserved at %s on branch %s; select it under existing worktrees to retry", err, task.Worktree.Root, task.Worktree.Branch))
}

// Check again under the checkout lock after the user accepts the preview.
func (a *Service) PreviewTaskWorktreeCleanup(ctx context.Context, id string) (string, error) {
	return a.taskWorktreeCleanup(ctx, id, false)
}

func (a *Service) CleanTaskWorktree(ctx context.Context, id string) error {
	_, err := a.taskWorktreeCleanup(ctx, id, true)
	return err
}

func (a *Service) taskWorktreeCleanup(ctx context.Context, id string, remove bool) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	a.worktreeMu.Lock()
	defer a.worktreeMu.Unlock()
	task, err := a.store.Repos.Tasks.GetTask(ctx, id)
	if err != nil {
		return "", err
	}
	w := task.Worktree
	if task.ID != id || !task.DeletedAt.IsZero() || w == nil || !w.Managed || w.Main || w.Current || w.Unavailable || w.Branch != "onecatch/"+id {
		return "", fmt.Errorf("只能清理 OneCatch 为本会话新建的 Worktree")
	}
	dataRoot, err := filepath.EvalSymlinks(a.store.Data.Paths.Root)
	if err != nil {
		return "", err
	}
	if w.Root != filepath.Join(dataRoot, "worktrees", task.WorkspaceID, id) {
		return "", fmt.Errorf("Worktree 路径不匹配")
	}
	bound, err := a.resolveTaskWorkspace(ctx, task)
	if err != nil {
		return "", err
	}
	release, err := workspacelock.New(a.store.Data.Paths.Locks).Acquire(ctx, bound.LockID, bound.Path, "cleanup_"+id)
	if err != nil {
		return "", err
	}
	defer release()
	if task.Status == domaintasks.StatusRunning || task.Status == domaintasks.StatusQueued || task.Status == domaintasks.StatusPaused {
		return "", fmt.Errorf("请先结束正在运行、排队或暂停的会话")
	}
	runs, err := a.store.Repos.Workflows.ListRunsByTask(ctx, id)
	if err != nil {
		return "", err
	}
	for _, run := range runs {
		if a.isActive(run.ID) || run.Status == domainworkflows.RunRunning {
			return "", fmt.Errorf("会话仍在运行")
		}
	}
	tasks, err := a.store.Repos.Tasks.ListTasks(ctx, "")
	if err != nil {
		return "", err
	}
	for _, other := range tasks {
		if other.ID != id && other.Worktree != nil && other.Worktree.Root == w.Root {
			return "", fmt.Errorf("会话「%s」也在使用此 Worktree", other.Title)
		}
	}
	projects, err := a.store.Repos.Tasks.ListWorkspaces(ctx)
	if err != nil {
		return "", err
	}
	for _, project := range projects {
		if project.RemoteFS != nil {
			continue
		}
		path := project.Path
		if resolved, e := filepath.EvalSymlinks(path); e == nil {
			path = resolved
		}
		if path == w.Root || strings.HasPrefix(path, w.Root+string(filepath.Separator)) {
			return "", fmt.Errorf("项目「%s」也在使用此 Worktree", project.Name)
		}
	}
	project, err := a.store.Repos.Tasks.GetWorkspace(ctx, task.WorkspaceID)
	if err != nil {
		return "", err
	}
	info, err := a.git.CheckWorktreeRemoval(ctx, project.Path, *w)
	if err != nil {
		return "", err
	}
	if !remove {
		return fmt.Sprintf("会话「%s」\n%s\n%s\n仅移除工作目录，保留分支 %s 和会话记录。清理后此会话不能继续执行。", task.Title, w.Root, info, w.Branch), nil
	}
	if err := a.git.RemoveWorktree(ctx, project.Path, w.Root); err != nil {
		return "", err
	}
	return "", a.store.Repos.Tasks.MarkWorktreeRemoved(context.WithoutCancel(ctx), id, w.Root)
}
