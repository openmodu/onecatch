package mobile

import (
	"context"
	"errors"
	"image/color"

	accessui "github.com/openmodu/onecatch/internal/app/access"
	access "github.com/openmodu/onecatch/internal/domain/sandbox"
	"github.com/openmodu/onecatch/internal/service/mobile"
)

func (a *client) hasProject(id string) bool {
	for _, p := range a.host.Projects {
		if p.ID == id {
			return true
		}
	}
	return false
}

func (a *client) isRemoteProject(id string) bool {
	for _, p := range a.host.Projects {
		if p.ID == id {
			return p.RemoteHost != ""
		}
	}
	return false
}

func (a *client) remoteRun(r mobile.RunView) bool {
	return r.RemoteWorker || a.isRemoteProject(r.WorkspaceID)
}

func (a *client) effectiveComposeSandbox() string {
	return access.Resolve(a.composeSandbox, a.host.DefaultSandbox, a.isRemoteProject(a.project))
}

func (a *client) composeReadOnly() bool {
	return a.effectiveComposeSandbox() == "read-only"
}

func (a *client) applyComposeDefault(value string) {
	if access.Valid(value) {
		a.host.DefaultSandbox = value
	}
	a.syncComposeWorktree()
}

func (a *client) syncComposeWorktree() {
	if a.composeReadOnly() && (a.worktreeMode == "new" || a.worktreeBranch != "") {
		a.worktreeMode, a.worktreeID, a.worktreeBranch = "", "", ""
	}
}

func runSandboxLabel(value string) string {
	return accessui.For(value).Label
}

func sandboxVisual(value string) (icon string, fg, bg color.NRGBA) {
	icon = accessui.For(value).Icon
	if value == "full" {
		return icon, ui.warning, ui.warningSoft
	}
	return icon, ui.muted, transparent()
}

func (a *client) openComposeAccess() {
	if a.busy {
		return
	}
	a.composePicker = composePickerAccess
}

func (a *client) setComposeSandbox(sandbox string) {
	if !access.Allowed(sandbox, a.isRemoteProject(a.project)) {
		return
	}
	a.composeSandbox = sandbox
	a.syncComposeWorktree()
	a.composePicker = composePickerNone
}

// The menu and picker can stay open while a turn ends or another client
// changes access. Keep their actions tied to the refreshed run.
func (a *client) syncRunActions(r *mobile.RunView) {
	if a.runMenu.open && a.runMenu.run.ID == r.ID {
		a.runMenu.run = *r
	}
	if a.composePicker == composePickerRunAccess && a.accessRun.ID == r.ID {
		a.accessRun = *r
		if r.Status == "cancelled" {
			a.composePicker = composePickerNone
		}
	}
}

func (a *client) openRunAccess(r mobile.RunView) {
	if a.busy || r.Status == "cancelled" {
		return
	}
	a.accessRun = r
	a.composePicker = composePickerRunAccess
}

func (a *client) setRunAccess(sandbox string) {
	if a.busy || !access.Valid(sandbox) {
		return
	}
	target := a.accessRun
	if target.ID == "" && target.ConversationID == "" {
		return
	}
	if target.Status == "running" || target.Status == "cancelled" {
		a.showToast("当前会话无法切换权限")
		return
	}
	if !access.Allowed(sandbox, a.remoteRun(target)) {
		a.showToast(accessui.RemoteFullUnavailable)
		return
	}
	convID := conversationKey(target)
	// A stopped conversation may have changed on the desktop since the
	// phone loaded it. Honour an explicit tap even on the cached selection.
	a.composePicker = composePickerNone
	if a.service == nil {
		return
	}
	a.request(func(ctx context.Context) (commit, error) {
		if err := a.service.SetConversationSandbox(ctx, convID, sandbox); err != nil {
			msg, _ := describeActionError(err, "切换会话权限失败，请检查电脑连接或更新电脑端")
			return nil, errors.New(msg)
		}
		return func() {
			for i := range a.host.Runs {
				if conversationKey(a.host.Runs[i]) == convID || a.host.Runs[i].ID == target.ID {
					a.host.Runs[i].Sandbox = sandbox
				}
			}
			if a.page == conversation && (conversationKey(a.run) == convID || a.run.ID == target.ID) {
				a.run.Sandbox = sandbox
				a.problem = ""
			}
			if a.runMenu.open && (conversationKey(a.runMenu.run) == convID || a.runMenu.run.ID == target.ID) {
				a.runMenu.run.Sandbox = sandbox
			}
			a.showToast("会话权限已切换为" + runSandboxLabel(sandbox))
		}, nil
	})
}
