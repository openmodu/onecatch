package mobile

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
	default:
		return "跟随电脑"
	}
}

func (a *client) accessDisplay(id string) string {
	limit, choice := a.projectLimit(id), a.projectAccess(id)
	if limit == "" {
		return "电脑端管理"
	}
	if choice == "" {
		return "跟随电脑 · " + accessLabel(limit)
	}
	if choice == "workspace-write" && limit == "read-only" {
		return "只读 · 电脑限制"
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

func (a *client) setProjectAccess(id, value string) {
	limit := a.projectLimit(id)
	if limit == "" || (value != "" && value != "read-only" && value != limit) {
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
