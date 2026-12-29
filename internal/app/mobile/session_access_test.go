package mobile

import (
	"testing"

	"github.com/dyike/keel/ui/kit"
	"github.com/openmodu/onecatch/internal/service/worker"
)

func TestComposeSessionSandboxSelection(t *testing.T) {
	a := &client{page: compose, device: worker.Info{ID: "pc"}, project: "local", worktreeMode: "new", draft: "保留草稿"}
	a.host.DefaultSandbox = "workspace-write"
	a.host.Projects = []worker.WorkspaceMapping{
		{ID: "local", Name: "Local", Path: "/tmp/local"},
		{ID: "remote", Name: "Remote", Path: "/srv/remote", RemoteHost: "srv"},
	}

	if got := a.effectiveComposeSandbox(); got != "workspace-write" {
		t.Fatalf("default compose sandbox = %q, want workspace-write", got)
	}

	// Each session can freely pick any of the 3 permissions on local projects.
	a.openComposeAccess()
	a.setComposeSandbox("read-only")
	if a.worktreeMode != "" || a.draft != "保留草稿" || a.composePicker != composePickerNone || !a.composeReadOnly() {
		t.Fatal("read-only selection failed")
	}
	a.setComposeSandbox("full")
	if got := a.effectiveComposeSandbox(); got != "full" {
		t.Fatalf("full selection = %q, want full", got)
	}

	// Switching to a remote FS project caps full back to workspace-write.
	a.selectComposeProject("remote")
	if got := a.effectiveComposeSandbox(); got != "workspace-write" {
		t.Fatalf("remote project sandbox = %q, want workspace-write", got)
	}
	a.setComposeSandbox("full")
	if got := a.effectiveComposeSandbox(); got != "workspace-write" {
		t.Fatalf("remote project must not allow full, got %q", got)
	}
	a.selectComposeProject("local")
	if got := a.effectiveComposeSandbox(); got != "full" {
		t.Fatalf("lost explicit choice when switching back to local: %q", got)
	}
	a.host.DefaultSandbox = "read-only"
	a.navigate(inbox)
	if got := a.effectiveComposeSandbox(); got != "read-only" {
		t.Fatalf("next session reused previous permission: %q", got)
	}
	a.host.DefaultSandbox = "full"
	if got := a.effectiveComposeSandbox(); got != "full" {
		t.Fatalf("unmodified draft missed new default: %q", got)
	}
}

func TestComposeDefaultRefreshKeepsExplicitChoice(t *testing.T) {
	a := &client{page: compose, worktreeMode: "new", draft: "草稿"}
	a.host.DefaultSandbox = "full"
	a.applyComposeDefault("read-only")
	if !a.composeReadOnly() || a.worktreeMode != "" || a.composeSandbox != "" || a.draft != "草稿" {
		t.Fatal("new default was not applied cleanly")
	}
	a.setComposeSandbox("workspace-write")
	a.worktreeMode = "new"
	a.applyComposeDefault("read-only")
	if a.effectiveComposeSandbox() != "workspace-write" || a.worktreeMode != "new" {
		t.Fatal("refresh overrode an explicit session choice")
	}
	a.navigate(inbox)
	if !a.composeReadOnly() {
		t.Fatal("new draft did not return to the desktop default")
	}
}

func TestAccessMenuTracksRefreshedSession(t *testing.T) {
	a := &client{page: conversation}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.run.ID, a.run.Status, a.run.Sandbox = "r", "running", "read-only"
	a.openRunMenu(a.run, true)
	fresh := a.run
	fresh.Status, fresh.Sandbox = "succeeded", "workspace-write"
	a.show(fresh)
	if r := a.runMenu.run; r.Status != fresh.Status || r.Sandbox != fresh.Sandbox {
		t.Fatalf("menu kept stale access %q and status %q", r.Sandbox, r.Status)
	}
	a.openRunAccess(a.runMenu.run)
	a.closeRunMenu()
	fresh.Sandbox = "full"
	a.show(fresh)
	if a.accessRun.Sandbox != fresh.Sandbox {
		t.Fatal("picker did not follow the desktop selection")
	}
	fresh.Status = "cancelled"
	a.show(fresh)
	if a.composePicker != composePickerNone {
		t.Fatal("cancelled conversation still offers access changes")
	}
}
