package keeldesktop

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	accessui "github.com/openmodu/onecatch/internal/app/access"
)

func TestRenderComposerAccessMenu(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("set ONECATCH_KEEL_PREVIEWS")
	}
	defer applyPalette(false)
	for _, dark := range []bool{false, true} {
		applyPalette(dark)
		a := alignmentFixture(t)
		a.composerFocusPending = false
		a.sandbox.SetValue("full")
		height := 450
		root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
			return el.Div().WFull().HFull().Bg(theme.Bg).P(20).Child(a.composer(cx))
		}))
		router, frame, click := alignmentRouter(root, 800, height, 2)
		box, ok := findSkillControl(router.AppendSemantics(nil), "会话权限")
		if !ok {
			t.Fatal("missing session access selector")
		}
		click(box)
		frame()
		if _, ok := findSkillControl(router.AppendSemantics(nil), "只读访问"); !ok {
			t.Fatal("access menu did not open")
		}
		widget := core.Func(func(gtx core.C) core.D {
			gtx.Source = router.Source()
			gtx.Now = time.Now().Add(5 * time.Second)
			return root.Layout(gtx)
		})
		if err := window.Screenshot(screenshotRoot{widget}, 800, height, filepath.Join(dir, fmt.Sprintf("access-menu-dark-%v.png", dark))); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSessionAccessDefaultAndDraft(t *testing.T) {
	a := alignmentFixture(t)
	a.composerFocusPending = false
	cfg := a.settings
	cfg.Execution.DefaultSandbox = "read-only"
	a.applySessionDefaults(cfg)
	if got := a.sandbox.Value(); got != "read-only" {
		t.Fatalf("new session default = %q", got)
	}
	if got := a.createTaskInput("test").Sandbox; got != "" {
		t.Fatalf("displayed default became an override: %q", got)
	}
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return el.Div().WFull().HFull().Child(a.composer(cx))
	}))
	router, frame, click := alignmentRouter(root, 800, 450, 1)
	for _, label := range []string{"会话权限", "完全访问"} {
		box, ok := findSkillControl(router.AppendSemantics(nil), label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		click(box)
		frame()
	}
	cfg.Execution.DefaultSandbox = "workspace-write"
	a.applySessionDefaults(cfg)
	a.updatePickers()
	if got := a.createTaskInput("test").Sandbox; got != "full" {
		t.Fatalf("draft lost explicit choice: %q", got)
	}
	a.sidebarSelect("project/h5000")
	if got := a.createTaskInput("test").Sandbox; got != "workspace-write" {
		t.Fatalf("remote draft still has local access: %q", got)
	}
	a.sidebarSelect("project/modu")
	if got := a.createTaskInput("test").Sandbox; got != "full" {
		t.Fatalf("lost explicit choice on return to local project: %q", got)
	}
	a.resetTask("onecatch")
	if got := a.sandbox.Value(); got != "workspace-write" {
		t.Fatalf("session choice leaked into next draft: %q", got)
	}
	cfg.Execution.DefaultSandbox = "full"
	a.applySessionDefaults(cfg)
	a.resetTask("h5000")
	if got := a.sandbox.Value(); got != "workspace-write" {
		t.Fatalf("remote session default = %q", got)
	}
	a.resetTask("modu")
	if got := a.sandbox.Value(); got != "full" {
		t.Fatalf("local session default = %q", got)
	}
}

func TestCompactDefaultAccessMenu(t *testing.T) {
	defer locale.Apply(locale.Chinese())
	for _, scale := range []int{1, 2} {
		a := alignmentFixture(t)
		p := workerTestSettings(a)
		p.section = "security"
		a.settingsPanel = p
		for _, lang := range []string{"en", "zh-CN"} {
			a.ui.Preferences.Language = lang
			a.applyLanguage()
			router, frame, click := alignmentRouter(el.Root(p), 960, 800, scale)
			trigger, ok := findSkillControl(router.AppendSemantics(nil), uiText("默认访问权限"))
			if !ok {
				t.Fatalf("missing default access selector in %s", lang)
			}
			click(trigger)
			frame()
			nodes := router.AppendSemantics(nil)
			for _, opt := range accessui.Options() {
				row, ok := findSkillControl(nodes, uiText(opt.Label))
				if !ok || row.Dx() > 212*scale || row.Dy() > 40*scale {
					t.Fatalf("expected compact option %q, got %v", opt.Value, row)
				}
				title, ok := alignmentTextAtRow(nodes, uiText(opt.Label), row)
				desc, found := alignmentTextAtRow(nodes, uiText(opt.Description), row)
				if !ok || !found || title.Min.X != desc.Min.X || title.Max.Y > desc.Min.Y || !desc.In(row) {
					t.Fatalf("%s: expected two lines inside %v, title %v, description %v", opt.Value, row, title, desc)
				}
			}
			choice, _ := findSkillControl(nodes, uiText("只读访问"))
			click(choice)
			frame()
			draft, err := p.draftForSave()
			if err != nil || draft.Execution.DefaultSandbox != "read-only" || a.sandbox.Value() != "workspace-write" {
				t.Fatalf("default draft %q, session %q, error %v", draft.Execution.DefaultSandbox, a.sandbox.Value(), err)
			}
		}
	}
}

func TestSessionAccessOptionsFollowTargetAndLanguage(t *testing.T) {
	defer locale.Apply(locale.Chinese())
	a := alignmentFixture(t)
	check := func(remote bool) {
		t.Helper()
		entries := a.sandbox.Entries()
		if len(entries) != 3 {
			t.Fatalf("expected three access levels, got %+v", entries)
		}
		for i, opt := range accessui.Options() {
			entry := entries[i]
			if entry.Value != opt.Value || entry.Label != uiText(opt.Label) || entry.Disabled != (remote && opt.Value == "full") {
				t.Fatalf("remote=%v: unexpected access option %+v", remote, entry)
			}
		}
	}
	a.resetTask("h5000")
	check(true)
	a.ui.Preferences.Language = "en"
	a.applyLanguage()
	check(true)
	a.resetTask("modu")
	check(false)
	a.workerID = "remote-worker"
	a.updateWorkerSandbox()
	check(true)
	a.selectLocalConversation("codex", "single_agent")
	check(false)
}
