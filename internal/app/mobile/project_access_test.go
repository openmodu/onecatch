package mobile

import (
	"testing"

	"github.com/openmodu/onecatch/internal/service/worker"
)

func TestProjectAccessPreferences(t *testing.T) {
	root := t.TempDir()
	a := &client{page: compose, device: worker.Info{ID: "pc"}, project: "p", prefsPath: mobilePrefsPath(root), worktreeMode: "new", draft: "保留草稿"}
	a.host.Projects = []worker.WorkspaceMapping{{ID: "p", PhoneSandbox: "workspace-write"}}
	a.openProjectAccess("p")
	a.setProjectAccess("p", "read-only")
	defer func() { a.toastTimer.Stop() }()
	if a.worktreeMode != "" || a.draft != "保留草稿" || a.composePicker != composePickerNone || !a.projectReadOnly() {
		t.Fatal("read-only selection failed")
	}
	a.prefs = loadMobilePrefs(root)
	if a.projectAccess("p") != "read-only" || a.projectAccess("other") != "" {
		t.Fatal("project setting not persisted independently")
	}
	a.device.ID = "other"
	if a.projectAccess("p") != "" {
		t.Fatal("permission crossed host boundary")
	}
	a.device.ID = "pc"
	a.host.Projects[0].PhoneSandbox = "read-only"
	a.setProjectAccess("p", "workspace-write")
	if a.projectAccess("p") != "read-only" {
		t.Fatal("write above ceiling")
	}
	a.setProjectAccess("p", "")
	if loadMobilePrefs(root).ProjectAccess["pc"]["p"] != "" || !a.projectReadOnly() {
		t.Fatal("follow host failed")
	}
	a.host.Projects[0].PhoneSandbox = "workspace-write"
	a.setProjectAccess("p", "full")
	if a.projectAccess("p") != "" {
		t.Fatal("full accepted above workspace-write ceiling")
	}
	a.host.Projects[0].PhoneSandbox = "full"
	a.setProjectAccess("p", "full")
	if a.projectAccess("p") != "full" {
		t.Fatal("full selection failed when host allows full")
	}
}
