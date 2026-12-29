package mobile

import (
	"context"
	"errors"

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

func (a *client) projectLimit(id string) string {
	for _, p := range a.host.Projects {
		if p.ID == id {
			return p.PhoneSandbox
		}
	}
	return ""
}

func (a *client) projectAccess(id string) string {
	return a.prefs.ProjectAccess[a.device.ID][id]
}

func (a *client) projectReadOnly() bool {
	return a.projectLimit(a.project) == "read-only" || a.projectAccess(a.project) == "read-only"
}

func accessLabel(value string) string {
	switch value {
	case "read-only":
		return "只读"
	case "workspace-write":
		return "项目内可写"
	case "full":
		return "完全访问"
	default:
		return "跟随电脑"
	}
}

func runSandboxLabel(value string) string {
	switch value {
	case "read-only":
		return "只读"
	case "full":
		return "完全访问"
	default:
		return "项目内可写"
	}
}

func sandboxRank(value string) int {
	switch value {
	case "read-only":
		return 0
	case "workspace-write":
		return 1
	case "full":
		return 2
	default:
		return -1
	}
}

func sandboxExceedsLimit(value, limit string) bool {
	vr, lr := sandboxRank(value), sandboxRank(limit)
	return vr >= 0 && lr >= 0 && vr > lr
}

func (a *client) accessDisplay(id string) string {
	limit, choice := a.projectLimit(id), a.projectAccess(id)
	if limit == "" {
		return "电脑端管理"
	}
	if choice == "" {
		return "跟随电脑 · " + accessLabel(limit)
	}
	if sandboxExceedsLimit(choice, limit) {
		return accessLabel(limit) + " · 电脑限制"
	}
	return accessLabel(choice)
}

func (a *client) openProjectAccess(id string) {
	if a.busy {
		return
	}
	a.accessProject = id
	a.composePicker = composePickerAccess
}

func (a *client) openRunAccess(r mobile.RunView) {
	if a.busy {
		return
	}
	a.accessRun = r
	a.composePicker = composePickerRunAccess
}

func (a *client) setRunAccess(sandbox string) {
	if a.busy {
		return
	}
	target := a.accessRun
	if target.ID == "" && target.ConversationID == "" {
		return
	}
	if target.Status == "running" {
		a.showToast("运行中无法切换权限")
		return
	}
	limit := a.projectLimit(target.WorkspaceID)
	if limit != "" && sandboxExceedsLimit(sandbox, limit) {
		a.showToast("电脑端限制最高权限为" + accessLabel(limit))
		return
	}
	convID := conversationKey(target)
	if target.Sandbox == sandbox {
		a.composePicker = composePickerNone
		return
	}
	a.composePicker = composePickerNone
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
			a.showToast("会话权限已切换为" + runSandboxLabel(sandbox))
		}, nil
	})
}

func (a *client) setProjectAccess(id, value string) {
	limit := a.projectLimit(id)
	if limit == "" || (value != "" && (sandboxRank(value) < 0 || sandboxExceedsLimit(value, limit))) {
		return
	}
	if a.prefs.ProjectAccess == nil {
		a.prefs.ProjectAccess = make(map[string]map[string]string)
	}
	device := a.device.ID
	if a.prefs.ProjectAccess[device] == nil {
		a.prefs.ProjectAccess[device] = map[string]string{}
	}
	settings := a.prefs.ProjectAccess[device]
	old := settings[id]
	if value == "" {
		delete(settings, id)
	} else {
		settings[id] = value
	}
	if err := a.savePrefs(); err != nil {
		settings[id] = old
		a.showToast("保存项目权限失败")
		return
	}
	if a.page == compose && a.project == id && a.projectReadOnly() && (a.worktreeMode == "new" || a.worktreeBranch != "") {
		a.worktreeMode, a.worktreeID, a.worktreeBranch = "", "", ""
	}
	a.composePicker = composePickerNone
	a.showToast("项目权限已保存")
}
