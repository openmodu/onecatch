package keeldesktop

import (
	"errors"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/theme"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/app/keel/terminalview"
	desktopservice "github.com/openmodu/onecatch/internal/service/desktop"
	"github.com/openmodu/onecatch/internal/service/skillmanager"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type layoutWidget interface {
	Layout(layout.Context) layout.Dimensions
}

func reviewFrame(root layoutWidget, router *input.Router, size image.Point) {
	var ops op.Ops
	root.Layout(layout.Context{
		Ops:         &ops,
		Now:         time.Now(),
		Source:      router.Source(),
		Constraints: layout.Exact(size),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
	})
	router.Frame(&ops)
}

func reviewClick(root layoutWidget, router *input.Router, size image.Point, rect image.Rectangle) {
	center := f32.Pt(float32(rect.Min.X+rect.Dx()/2), float32(rect.Min.Y+rect.Dy()/2))
	router.Queue(
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: center},
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: center},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: center},
	)
	reviewFrame(root, router, size)
}

func findReviewNode(nodes []input.SemanticNode, label string) (input.SemanticNode, bool) {
	for _, n := range nodes {
		if n.Desc.Label == label || n.Desc.Description == label {
			return n, true
		}
		if found, ok := findReviewNode(n.Children, label); ok {
			return found, true
		}
	}
	return input.SemanticNode{}, false
}

func findReviewNodeContaining(nodes []input.SemanticNode, substr string) (input.SemanticNode, bool) {
	for _, n := range nodes {
		if strings.Contains(n.Desc.Label, substr) || strings.Contains(n.Desc.Description, substr) {
			return n, true
		}
		if found, ok := findReviewNodeContaining(n.Children, substr); ok {
			return found, true
		}
	}
	return input.SemanticNode{}, false
}

func relativeLuminance(c color.NRGBA) float64 {
	lin := func(v uint8) float64 {
		s := float64(v) / 255.0
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

func contrastRatio(fg, bg color.NRGBA) float64 {
	l1, l2 := relativeLuminance(fg), relativeLuminance(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func compositeOver(top, bottom color.NRGBA) color.NRGBA {
	a := float64(top.A) / 255.0
	blend := func(t, b uint8) uint8 {
		return uint8(math.Round(float64(t)*a + float64(b)*(1-a)))
	}
	return color.NRGBA{R: blend(top.R, bottom.R), G: blend(top.G, bottom.G), B: blend(top.B, bottom.B), A: 255}
}

func TestGitBranchContrastAllAccents(t *testing.T) {
	defer applyPalette(false)
	for _, dark := range []bool{false, true} {
		for _, accent := range []string{"forest", "ocean", "violet", "amber"} {
			applyAppPalette(dark, accent)
			pillBg := compositeOver(teamTintedBg(theme.Primary, 18), theme.Subtle)
			for _, bg := range []struct {
				name string
				c    color.NRGBA
			}{
				{"subtle", theme.Subtle},
				{"branch-pill", pillBg},
			} {
				ratio := contrastRatio(theme.PrimaryText, bg.c)
				if ratio < 4.5 {
					t.Errorf("dark=%v accent=%s on %s: contrast %.2f < 4.5 (fg=%#v bg=%#v)", dark, accent, bg.name, ratio, theme.PrimaryText, bg.c)
				}
			}
		}
	}
}

func TestDAGNarrowAndJSONControlsReachable(t *testing.T) {
	locale.Apply(locale.Chinese())
	defer applyPalette(false)
	applyPalette(false)

	sizes := []image.Point{{X: 640, Y: 480}, {X: 960, Y: 720}, {X: 1440, Y: 900}}
	modes := []string{"canvas", "split", "source"}

	for _, size := range sizes {
		for _, mode := range modes {
			a := conversationFixture(t)
			a.selectWorkflow("design_to_pr", true)
			a.openSettingsSection("workflows")
			a.ui.WorkflowSource = true
			a.ui.WorkflowFullscreen = true
			a.ui.DAG.ViewMode = mode
			a.ui.DAG.InspectorOpen = mode != "source"
			root := el.Root(a)
			var router input.Router
			reviewFrame(root, &router, size)

			for _, label := range []string{"返回工作流", "节点配置", "保存"} {
				node, ok := findReviewNode(router.AppendSemantics(nil), label)
				if !ok {
					t.Fatalf("size=%v mode=%s missing control %q", size, mode, label)
				}
				b := node.Desc.Bounds
				if b.Empty() || !b.In(image.Rectangle{Max: size}) {
					t.Fatalf("size=%v mode=%s control %q clipped: bounds=%v viewport=%v", size, mode, label, b, size)
				}
			}
			// Verify toggling node inspector works in every mode/size.
			before := a.ui.DAG.InspectorOpen
			node, _ := findReviewNode(router.AppendSemantics(nil), "节点配置")
			reviewClick(root, &router, size, node.Desc.Bounds)
			if a.ui.DAG.InspectorOpen == before {
				t.Fatalf("size=%v mode=%s clicking 节点配置 did not toggle InspectorOpen", size, mode)
			}
			if mode == "source" {
				reviewFrame(root, &router, size)
				if _, ok := findReviewNode(router.AppendSemantics(nil), "收起节点配置"); !ok {
					t.Fatalf("size=%v mode=%s drawer close button missing after opening inspector", size, mode)
				}
			}
		}
	}
}

func TestSkillDebugShortcutWorksFromUnifiedTab(t *testing.T) {
	a, _ := skillTestApp(t)
	api := &controlledSkillDebug{started: make(chan desktopservice.SkillDebugInput, 2), stopped: make(chan string, 1), release: make(chan struct{})}
	a.skills.Debug.api = api
	a.library.SkillName = "review"
	a.skills.Debug.Prompt = "Run via unified debug tab"

	// Real UI entry point (sets Pane="debug" and renders through full app Root).
	a.openSkillInspector("debug")
	root := el.Root(a)
	var router input.Router
	reviewFrame(root, &router, image.Pt(1280, 800))

	// Unfocused shortcut must not fire.
	a.send()
	select {
	case <-api.started:
		t.Fatal("unfocused shortcut started a debug run")
	default:
	}

	// Focused Mod+Enter fires exactly once.
	a.skills.Debug.PromptFocused = true
	a.send()
	select {
	case input := <-api.started:
		if input.Name != "review" || input.Prompt != "Run via unified debug tab" {
			t.Fatalf("unexpected debug input: %+v", input)
		}
	case <-time.After(time.Second):
		t.Fatal("debug shortcut did not fire from unified debug tab")
	}
	select {
	case extra := <-api.started:
		t.Fatalf("debug shortcut fired more than once: %+v", extra)
	case <-time.After(60 * time.Millisecond):
	}
	a.stopSkillDebug()
}

type failingReadSkillService struct {
	*skillFixtureService
	failPath string
	failErr  error
	override map[string]string
}

func (s *failingReadSkillService) ReadSkillFile(name string) (skillmanager.SkillFileContent, error) {
	if s.failPath != "" && name == s.failPath && s.failErr != nil {
		return skillmanager.SkillFileContent{}, s.failErr
	}
	if content, ok := s.override[name]; ok {
		return skillmanager.SkillFileContent{Path: name, Content: content}, nil
	}
	return s.skillFixtureService.ReadSkillFile(name)
}

func TestSkillFileReadErrorShowsInlineBannerAndPreservesDraft(t *testing.T) {
	a, base := skillTestApp(t)
	svc := &failingReadSkillService{
		skillFixtureService: base,
		failPath:            "review/broken.md",
		failErr:             errors.New("permission denied"),
		override:            map[string]string{},
	}
	a.skills.api = svc
	a.library.SkillName = "review"
	a.openSkillInspector("files")

	// Seed an open file with an unsaved local draft.
	a.skills.Buffers["review/SKILL.md"] = &skillFileBuffer{
		File:  skillmanager.SkillFileContent{Path: "review/SKILL.md", Content: "original"},
		Draft: "unsaved local changes",
	}
	a.skills.Active = "review/SKILL.md"

	// Attempt to open a failing file and deliver the async read result on the UI thread.
	prevActive := a.skills.Active
	a.skills.FileVersion++
	ver := a.skills.FileVersion
	file, err := svc.ReadSkillFile("review/broken.md")
	a.applySkillFileRead("review/broken.md", prevActive, ver, file, err)
	if !strings.Contains(a.skills.FileError, "permission denied") {
		t.Fatalf("expected FileError to contain permission denied, got %q", a.skills.FileError)
	}
	if a.skills.Active != "review/SKILL.md" {
		t.Fatalf("expected active buffer preserved as review/SKILL.md, got %q", a.skills.Active)
	}
	if got := a.skills.Buffers["review/SKILL.md"].Draft; got != "unsaved local changes" {
		t.Fatalf("unsaved draft was lost: got %q", got)
	}

	root := el.Root(a)
	var router input.Router
	size := image.Pt(1200, 800)
	reviewFrame(root, &router, size)
	sems := router.AppendSemantics(nil)
	retryNode, ok := findReviewNode(sems, "重试")
	if !ok {
		t.Fatal("missing inline 重试 button on file read failure")
	}
	if _, ok := findReviewNodeContaining(sems, "permission denied"); !ok {
		t.Fatal("missing inline error reason on files pane")
	}

	// Fix service error, click retry, and deliver the recovered read result.
	svc.failErr = nil
	svc.override["review/broken.md"] = "recovered content"
	reviewClick(root, &router, size, retryNode.Desc.Bounds)
	recovered, err := svc.ReadSkillFile("review/broken.md")
	a.applySkillFileRead("review/broken.md", prevActive, a.skills.FileVersion, recovered, err)
	if a.skills.Active != "review/broken.md" || a.skills.FileError != "" {
		t.Fatalf("retry did not recover file: active=%q err=%q", a.skills.Active, a.skills.FileError)
	}
	if got := a.skills.Buffers["review/SKILL.md"].Draft; got != "unsaved local changes" {
		t.Fatalf("unsaved draft in previous buffer was lost after retry: got %q", got)
	}
}

func TestSkillFilesEditorWidthAt960(t *testing.T) {
	a, _ := skillTestApp(t)
	a.library.SkillName = "review"
	a.openSkillInspector("files")
	a.skills.Buffers["review/SKILL.md"] = &skillFileBuffer{
		File:  skillmanager.SkillFileContent{Path: "review/SKILL.md", Content: "# Review\n"},
		Draft: "# Review\n",
	}
	a.skills.Active = "review/SKILL.md"
	root := el.Root(a)
	var router input.Router
	reviewFrame(root, &router, image.Pt(960, 720))
	editorNode, ok := findReviewNode(router.AppendSemantics(nil), "review/SKILL.md")
	if !ok {
		t.Fatal("skill file editor not rendered at 960x720")
	}
	if editorNode.Desc.Bounds.Dx() < 400 {
		t.Fatalf("skill file editor too narrow at 960px: %d < 400", editorNode.Desc.Bounds.Dx())
	}
}

func TestTeamDecisionGateUnlockCheckboxDefaultsOff(t *testing.T) {
	locale.Apply(locale.Chinese())
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.team.view = "channel"
	a.team.snapshot = domain.State{
		Version: 1,
		Members: domain.DefaultMembers(),
		Decisions: []domain.Decision{{
			ID:        "dec-1",
			TaskID:    "task-1",
			Question:  "是否合并 PR #42？",
			Options:   []string{"合并", "延后"},
			CreatedAt: time.Now(),
		}},
	}
	root := el.Root(a)
	var router input.Router
	size := image.Pt(1280, 800)
	reviewFrame(root, &router, size)
	sems := router.AppendSemantics(nil)
	if a.team.unlockGate["dec-1"] {
		t.Fatal("temporary gate unlock must default to false")
	}
	cb, ok := findReviewNodeContaining(sems, "同时临时解锁本次硬门控")
	if !ok {
		t.Fatal("missing explicit temporary gate unlock checkbox")
	}
	if cb.Desc.Selected {
		t.Fatal("checkbox must render unselected by default")
	}
	reviewClick(root, &router, size, cb.Desc.Bounds)
	if !a.team.unlockGate["dec-1"] {
		t.Fatal("clicking checkbox did not enable temporary gate unlock")
	}
	reviewFrame(root, &router, size)
	cbAfter, ok := findReviewNodeContaining(router.AppendSemantics(nil), "提交决定时将附带本次临时硬门控解锁")
	if !ok || !cbAfter.Desc.Selected {
		t.Fatal("checked state label/selected state did not update")
	}
}

func TestUsageHeatmapMonthLabelsAligned(t *testing.T) {
	locale.Apply(locale.Chinese())
	a := conversationFixture(t)
	a.page = "usage"
	now := time.Now()
	var daily []agentrun.AccountDailyUsage
	for i := 180; i >= 0; i-- {
		daily = append(daily, agentrun.AccountDailyUsage{StartDate: now.AddDate(0, 0, -i).Format("2006-01-02"), Tokens: 100000})
	}
	a.library.Usage = []agentrun.AccountUsage{{Runtime: "claude", DailyUsage: daily}}
	a.library.UsageVersion++
	root := el.Root(a)
	var router input.Router
	reviewFrame(root, &router, image.Pt(1440, 900))
	seen := map[string]bool{}
	var xs []int
	var walk func([]input.SemanticNode)
	walk = func(nodes []input.SemanticNode) {
		for _, n := range nodes {
			text := n.Desc.Label
			if text == "" {
				text = n.Desc.Description
			}
			if strings.HasSuffix(text, "月") && len([]rune(text)) <= 3 && !seen[text] {
				seen[text] = true
				xs = append(xs, n.Desc.Bounds.Min.X)
			}
			walk(n.Children)
		}
	}
	walk(router.AppendSemantics(nil))
	if len(xs) < 6 {
		t.Fatalf("expected individual month labels aligned across columns, found %d", len(xs))
	}
	for i := 1; i < len(xs); i++ {
		if xs[i] <= xs[i-1] {
			t.Fatalf("month labels not strictly advancing by week column: %v", xs)
		}
	}
}

func TestTeamWorkflowsIsolatedFromWorkbench(t *testing.T) {
	locale.Apply(locale.Chinese())
	a := teamTestApp(t)
	a.definitions = []domainworkflows.Definition{
		{ID: "single_agent", Name: "单 Agent 完成"},
		{ID: "implement_review", Name: "实现与审查", Steps: []domainworkflows.Step{{ID: "s1", Name: "实现", Runtime: "codex"}}},
		{ID: "design_to_pr", Name: "设计到 PR", Steps: []domainworkflows.Step{{ID: "s1", Name: "设计", Runtime: "claude"}}},
		{ID: "team_lead", Name: "自主团队：协调执行（比例原则）", Steps: []domainworkflows.Step{{ID: "lead", Name: "协调", Runtime: "codex"}}},
		{ID: "team_goal", Name: "自主团队：规划、执行与复核", Steps: []domainworkflows.Step{{ID: "plan", Name: "规划", Runtime: "codex"}}},
		{ID: "team_chief_of_staff", Name: "自主团队：幕僚长巡检", Steps: []domainworkflows.Step{{ID: "scan", Name: "巡检", Runtime: "codex"}}},
		{ID: "team_judge", Name: "团队影子裁决", Steps: []domainworkflows.Step{{ID: "judge", Name: "建议", Runtime: "codex"}}},
		{ID: "team-lead-job1", Name: "自主团队 · reviewer", Steps: []domainworkflows.Step{{ID: "lead", Name: "协调", Runtime: "codex"}}},
		{ID: "team-goal-job2", Name: "自主团队 · reviewer", Steps: []domainworkflows.Step{{ID: "plan", Name: "规划", Runtime: "codex"}}},
	}

	// 1. Workbench selectableDefinitions & @ mention options exclude all team workflows.
	a.task = nil
	for _, d := range a.selectableDefinitions() {
		if isTeamWorkflow(d.ID) {
			t.Fatalf("team workflow %q leaked into workbench selectableDefinitions", d.ID)
		}
	}
	for _, opt := range a.mentionOptions("") {
		if isTeamWorkflow(opt.ID) {
			t.Fatalf("team workflow %q leaked into composer @ mention picker", opt.ID)
		}
	}
	// Stale team workflow selection resets cleanly to single_agent on new workbench task.
	a.workflow.SetValue("team-lead-job1")
	a.syncWorkflowEntries()
	if a.workflow.Value() != "single_agent" {
		t.Fatalf("expected stale team workflow to reset to single_agent, got %q", a.workflow.Value())
	}
	// Existing team task header can still resolve its workflow name via findDefinition.
	if d, ok := a.findDefinition("team-lead-job1"); !ok || d.Name != "自主团队 · reviewer" {
		t.Fatalf("findDefinition lost team workflow lookup: ok=%v def=%+v", ok, d)
	}

	// 2. Settings workflow library separates workbench and team workflows, hiding ephemeral copies.
	a.openSettingsSection("workflows")
	a.ui.WorkflowSource = false
	root := el.Root(a)
	var router input.Router
	size := image.Pt(1100, 760)
	reviewFrame(root, &router, size)
	sems := router.AppendSemantics(nil)
	if _, ok := findReviewNode(sems, "实现与审查"); !ok {
		t.Fatal("workbench workflow missing from default workbench tab")
	}
	if _, ok := findReviewNodeContaining(sems, "自主团队：协调执行"); ok {
		t.Fatal("team workflow leaked into workbench tab of workflow library")
	}
	if _, ok := findReviewNodeContaining(sems, "自主团队 · reviewer"); ok {
		t.Fatal("ephemeral team workflow leaked into workbench tab")
	}

	// Switch to Autonomous Team workflows tab.
	teamTab, ok := findReviewNode(sems, "自主团队工作流")
	if !ok {
		t.Fatal("missing 自主团队工作流 tab in workflow library")
	}
	reviewClick(root, &router, size, teamTab.Desc.Bounds)
	teamSems := router.AppendSemantics(nil)
	if _, ok := findReviewNodeContaining(teamSems, "自主团队：协调执行"); !ok {
		t.Fatal("team_lead missing from 自主团队工作流 tab")
	}
	if _, ok := findReviewNode(teamSems, "实现与审查"); ok {
		t.Fatal("workbench workflow leaked into 自主团队工作流 tab")
	}
	if _, ok := findReviewNodeContaining(teamSems, "自主团队 · reviewer"); ok {
		t.Fatal("ephemeral per-job team copy should be hidden from 自主团队工作流 tab")
	}

	// 3. Autonomous Team form picker only contains team workflows (isolated from workbench workflows).
	a.team.workflow.SetValue("design_to_pr")
	a.syncTeamPickers()
	if got := a.team.workflow.Value(); got != "team_lead" && got != "team_goal" {
		t.Fatalf("expected team selector to pick a team workflow, got %q", got)
	}
}

func TestConversationScrollerReachesBottomRegardlessOfComposerHeight(t *testing.T) {
	locale.Apply(locale.Chinese())
	applyPalette(false)
	a := conversationFixture(t)
	now := time.Now()
	a.transcript = newTranscript()
	for i := 0; i < 16; i++ {
		key := string(rune('a' + i))
		a.transcript.items[key] = &entry{
			key:  key,
			step: "s1",
			kind: agentrun.KindMessage,
			text: "第 " + key + " 条长消息，用于验证对话滚动条高度独立于底部输入框，并可直达窗口底边。",
			at:   now.Add(time.Duration(i) * time.Second),
		}
	}
	a.syncMessages()

	root := el.Root(a)
	var router input.Router
	size := image.Pt(1280, 800)
	reviewFrame(root, &router, size)

	findLogBounds := func(nodes []input.SemanticNode) (image.Rectangle, bool) {
		var walk func([]input.SemanticNode) (image.Rectangle, bool)
		walk = func(ns []input.SemanticNode) (image.Rectangle, bool) {
			for _, n := range ns {
				if n.Desc.Bounds.Dy() > 500 && n.Desc.Bounds.Max.Y >= size.Y-2 && n.Desc.Bounds.Dx() > 400 && n.Desc.Bounds.Min.Y > 0 {
					return n.Desc.Bounds, true
				}
				if b, ok := walk(n.Children); ok {
					return b, true
				}
			}
			return image.Rectangle{}, false
		}
		return walk(nodes)
	}
	b1, ok := findLogBounds(router.AppendSemantics(nil))
	if !ok {
		t.Fatal("conversation scroll area did not reach bottom edge of window")
	}

	// Grow composer significantly (multiline prompt + error banner).
	a.errorText = "simulated error banner to grow composer dock"
	a.prompt = "line1\nline2\nline3\nline4\nline5\nline6"
	reviewFrame(root, &router, size)
	reviewFrame(root, &router, size)
	b2, ok := findLogBounds(router.AppendSemantics(nil))
	if !ok {
		t.Fatal("conversation scroll area stopped reaching bottom edge after composer grew")
	}
	if b2.Dy() != b1.Dy() || b2.Max.Y != size.Y {
		t.Fatalf("conversation scroll height changed with composer growth: before=%v after=%v viewport=%v", b1, b2, size)
	}
	if a.composerHeight < 140 {
		t.Fatalf("expected composerHeight measured > 140dp, got %.1f", a.composerHeight)
	}

	if dir := os.Getenv("ONECATCH_SCROLL_SHOT"); dir != "" {
		_ = os.MkdirAll(dir, 0755)
		el.SetScrollbarDefault(el.ScrollbarAlways)
		defer el.SetScrollbarDefault(el.ScrollbarHover)
		a.terminal.Open = true
		a.workbench.Width = 440
		if err := screenshotWithFocus(el.Root(a), 1440, 900, filepath.Join(dir, "scroll_full_height.png")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTerminalResizeDoesNotTriggerBlinkWakeupStorm(t *testing.T) {
	screen := terminalview.New(nil)
	defer screen.Close()
	screen.RequestFocus()

	var router input.Router
	var ops op.Ops
	now := time.Now()
	// Frame 1: acquire focus at initial size.
	layoutAt := func(sz image.Point, at time.Time) (time.Time, bool) {
		ops.Reset()
		screen.Layout(layout.Context{
			Ops:         &ops,
			Now:         at,
			Source:      router.Source(),
			Constraints: layout.Exact(sz),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		})
		router.Frame(&ops)
		return router.WakeupTime()
	}
	layoutAt(image.Pt(600, 400), now)
	// Frame 2..6: actively resizing every frame must not schedule cursor-blink wakeups.
	for i := 1; i <= 5; i++ {
		if at, ok := layoutAt(image.Pt(600-i*12, 400), now.Add(time.Duration(i)*16*time.Millisecond)); ok {
			t.Fatalf("resize frame %d unexpectedly scheduled wakeup at %v", i, at)
		}
	}
	// Frame 7: once size settles, cursor blink wakeup is scheduled ~550ms ahead (not immediate/overflow).
	settledAt := now.Add(100 * time.Millisecond)
	at, ok := layoutAt(image.Pt(540, 400), settledAt)
	if !ok {
		t.Fatal("expected cursor blink wakeup once resize settles")
	}
	if delta := at.Sub(settledAt); delta < 400*time.Millisecond || delta > 600*time.Millisecond {
		t.Fatalf("unexpected cursor blink wakeup delta: %v", delta)
	}
}

func TestTerminalTitleShorteningAndHeader(t *testing.T) {
	cases := map[string]string{
		"ityike@workmuch:~/Work/code/go/src/github.com/openmodu/onecatch": "onecatch",
		"user@host:~":               "~",
		"/tmp/my-project/":          "my-project",
		"zsh":                       "zsh",
		"":                          "终端",
	}
	for in, want := range cases {
		if got := shortTerminalTitle(in); got != want {
			t.Errorf("shortTerminalTitle(%q) = %q, want %q", in, got, want)
		}
	}
	if dir := os.Getenv("ONECATCH_TERM_SHOT"); dir != "" {
		loadPlatformFonts()
		applyPalette(false)
		locale.Apply(locale.Chinese())
		a := conversationFixture(t)
		a.terminal.Open = true
		a.workbench.Width = 520
		screen := terminalview.New(nil)
		screen.Write([]byte("\x1b[1;32monecatch\x1b[0m \x1b[36m\ue0a0 feat/keel-ui-overhaul\x1b[0m \x1b[33m\uf07b ?\x1b[0m \x1b[35m❯\x1b[0m "))
		a.terminal.Panes = map[string]*terminalPane{
			"p1": {ID: "p1", Title: "ityike@workmuch:~/Work/code/go/src/github.com/openmodu/onecatch", Running: true, Screen: screen},
		}
		a.terminal.Tabs = []*terminalTab{{ID: "t1", Root: &terminalSplit{ID: "s1", Pane: "p1"}}}
		a.terminal.Active = "t1"
		a.terminal.Focused = "p1"
		_ = os.MkdirAll(dir, 0755)
		if err := screenshotWithFocus(el.Root(a), 1440, 900, filepath.Join(dir, "terminal_fixed.png")); err != nil {
			t.Fatal(err)
		}
	}
}

// Optional visual snapshot helper for review verification (skipped unless ONECATCH_REVIEW_SHOTS is set).
func TestCaptureReviewFixesVisuals(t *testing.T) {
	dir := os.Getenv("ONECATCH_REVIEW_SHOTS")
	if dir == "" {
		t.Skip("set ONECATCH_REVIEW_SHOTS")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	locale.Apply(locale.Chinese())
	defer applyPalette(false)

	applyPalette(false)
	for _, tc := range []struct {
		name, mode string
		w, h       int
		insp       bool
	}{
		{"dag_640_canvas.png", "canvas", 640, 480, false},
		{"dag_640_drawer.png", "canvas", 640, 480, true},
		{"dag_960_split.png", "split", 960, 720, false},
		{"dag_960_json.png", "source", 960, 720, false},
	} {
		a := conversationFixture(t)
		a.selectWorkflow("design_to_pr", true)
		a.openSettingsSection("workflows")
		a.ui.WorkflowSource, a.ui.WorkflowFullscreen = true, true
		a.ui.DAG.ViewMode, a.ui.DAG.InspectorOpen = tc.mode, tc.insp
		if err := screenshotWithFocus(el.Root(a), tc.w, tc.h, filepath.Join(dir, tc.name)); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := skillTestApp(t)
	a.library.SkillName = "review"
	a.openSkillInspector("files")
	a.skills.Buffers["review/SKILL.md"] = &skillFileBuffer{
		File:  skillmanager.SkillFileContent{Path: "review/SKILL.md", Content: "# Review\n"},
		Draft: "# Review\n\n未保存的本地草稿内容",
	}
	a.skills.Active = "review/SKILL.md"
	a.skills.FailedFile = "review/broken.md"
	a.skills.FileError = "permission denied"
	if err := screenshotWithFocus(el.Root(a), 960, 720, filepath.Join(dir, "skills_960_error.png")); err != nil {
		t.Fatal(err)
	}
	for _, unlocked := range []bool{false, true} {
		ta := teamTestApp(t)
		ta.ui.Preferences.Mode = "team"
		ta.team.view = "channel"
		ta.team.unlockGate["dec-1"] = unlocked
		ta.team.snapshot = domain.State{
			Version: 1, Members: domain.DefaultMembers(),
			Decisions: []domain.Decision{{ID: "dec-1", TaskID: "t1", Question: "是否合并 PR #42？", Options: []string{"合并", "延后"}, CreatedAt: time.Now()}},
		}
		name := "team_unlock_off.png"
		if unlocked {
			name = "team_unlock_on.png"
		}
		if err := screenshotWithFocus(el.Root(ta), 1280, 760, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	ua := conversationFixture(t)
	ua.page = "usage"
	now := time.Now()
	var daily []agentrun.AccountDailyUsage
	for i := 180; i >= 0; i-- {
		if i%3 != 0 {
			daily = append(daily, agentrun.AccountDailyUsage{StartDate: now.AddDate(0, 0, -i).Format("2006-01-02"), Tokens: int64(200000 + (i*91237)%800000)})
		}
	}
	ua.library.Usage = []agentrun.AccountUsage{{Runtime: "claude", DailyUsage: daily}}
	ua.library.UsageVersion++
	if err := screenshotWithFocus(el.Root(ua), 1440, 900, filepath.Join(dir, "usage_months_light.png")); err != nil {
		t.Fatal(err)
	}
}
