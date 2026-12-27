package keeldesktop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/window"
	workflows "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/service/desktop/runstream"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestParseStepChecklistAcrossHarnesses(t *testing.T) {
	cases := []struct {
		name      string
		entry     *entry
		wantCount int
		wantDone  int
		wantCur   string
	}{
		{
			name: "agy update_steps",
			entry: &entry{
				kind: agentrun.KindToolUse,
				text: `Tool {"description":"Run update_steps","steps":[{"status":"done","title":"Inspect conversation layout and tests"},{"status":"in_progress","title":"Implement unified working process UI"},{"status":"pending","title":"Run full tests"}]}`,
			},
			wantCount: 3, wantDone: 1, wantCur: "Implement unified working process UI",
		},
		{
			name: "claude TodoWrite",
			entry: &entry{
				kind: agentrun.KindToolUse,
				text: `TodoWrite {"todos":[{"content":"Read code","status":"completed"},{"content":"Edit file","status":"in_progress"}]}`,
			},
			wantCount: 2, wantDone: 1, wantCur: "Edit file",
		},
		{
			name: "codex update_plan",
			entry: &entry{
				kind: agentrun.KindToolUse,
				text: `update_plan {"plan":[{"step":"Check diff","status":"completed"},{"step":"Verify build","status":"completed"}]}`,
			},
			wantCount: 2, wantDone: 2, wantCur: "",
		},
		{
			name: "acp plan markdown",
			entry: &entry{
				kind: agentrun.KindReasoning,
				text: "- [x] Inspect code\n- [~] Apply fix\n- [ ] Run tests",
			},
			wantCount: 3, wantDone: 1, wantCur: "Apply fix",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			items, ok := parseStepChecklist(tc.entry)
			if !ok {
				t.Fatalf("failed to parse %s", tc.name)
			}
			done, total, cur, _ := stepChecklistProgress(items)
			if total != tc.wantCount || done != tc.wantDone || cur != tc.wantCur {
				t.Fatalf("got done=%d total=%d cur=%q, want done=%d total=%d cur=%q", done, total, cur, tc.wantDone, tc.wantCount, tc.wantCur)
			}
		})
	}
	if _, ok := parseStepChecklist(&entry{kind: agentrun.KindToolUse, text: `Bash {"command":"git status"}`}); ok {
		t.Fatal("ordinary bash tool was misclassified as step checklist")
	}
	if _, ok := parseStepChecklist(&entry{kind: agentrun.KindReasoning, text: "先检查一下代码结构"}); ok {
		t.Fatal("ordinary reasoning prose was misclassified as step checklist")
	}
}

func TestAgyUpdateStepsDeduplicateAndRenderNatively(t *testing.T) {
	at := time.Date(2026, 12, 27, 14, 36, 0, 0, time.Local)
	tx := newTranscript()
	frames := []runstream.Frame{
		{StepRunID: "s1", Seq: 1, Event: agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "tool-s1", Text: `Tool {"description":"Run update_steps","steps":[{"status":"in_progress","title":"Inspect conversation layout and tests"},{"status":"pending","title":"Implement unified working process UI"},{"status":"pending","title":"Run full tests"}]}`, Revision: 1, At: at}},
		{StepRunID: "s1", Seq: 2, Event: agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "tool-s1", Text: "OK", Revision: 1, At: at.Add(time.Second)}},
		{StepRunID: "s1", Seq: 3, Event: agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "tool-r1", Text: `Read {"file_path":"internal/app/keel/conversation.go"}`, Revision: 1, At: at.Add(2 * time.Second)}},
		{StepRunID: "s1", Seq: 4, Event: agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "tool-r1", Text: "package keeldesktop", Revision: 1, At: at.Add(3 * time.Second)}},
		{StepRunID: "s1", Seq: 5, Event: agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "tool-s2", Text: `Tool {"description":"Run update_steps","steps":[{"status":"done","title":"Inspect conversation layout and tests"},{"status":"in_progress","title":"Implement unified working process UI"},{"status":"pending","title":"Run full tests"}]}`, Revision: 1, At: at.Add(5 * time.Second)}},
		{StepRunID: "s1", Seq: 6, Event: agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "tool-s2", Text: "OK", Revision: 1, At: at.Add(6 * time.Second)}},
	}
	for _, f := range frames {
		tx.frame(f)
	}
	rows := buildConversationEntries(tx.visible())
	if len(rows) != 1 {
		t.Fatalf("expected 1 unified working group, got %d", len(rows))
	}
	group := rows[0]
	if len(group.process) != 1 {
		t.Fatalf("expected only real tool calls in process, got %d items: %+v", len(group.process), group.process)
	}
	done, total, current, _ := stepChecklistProgress(group.steps)
	if done != 1 || total != 3 || current != "Implement unified working process UI" {
		t.Fatalf("unexpected step progress: done=%d total=%d cur=%q", done, total, current)
	}

	// Verify live composer steps dock and expanded working process render native
	// steps rather than raw "Run update_steps" JSON.
	a := conversationFixture(t)
	a.detail.Active = true
	a.detail.StepRuns = []workflows.StepRun{{ID: "s1", StepID: "s1", Status: workflows.StepRunRunning}}
	a.transcript = tx
	a.transcript.items["prompt"] = &entry{key: "prompt", user: true, text: "改成 Codex/AGY 风格", at: at.Add(-time.Second)}
	a.syncMessages()

	root := el.Root(a)
	router, frame, click := alignmentRouter(root, 1100, 820, 1)
	nodes := router.AppendSemantics(nil)
	if _, ok := findSkillControl(nodes, "调用工具 · Run update_steps"); ok {
		t.Fatal("raw Run update_steps tool row leaked into UI")
	}
	dockBtn, ok := alignmentButton(nodes, "执行步骤 1/3 · Implement unified working process UI")
	if !ok {
		t.Fatal("missing live steps dock above composer")
	}
	if _, ok := alignmentNode(nodes, "Inspect conversation layout and tests", false); !ok {
		t.Fatal("step checklist item missing from UI")
	}
	// Collapsing the live steps dock keeps the summary header visible.
	click(dockBtn.Bounds)
	frame()
	if a.conversationOpen("live-steps/"+group.key, true) {
		t.Fatal("live steps dock did not collapse")
	}
	// Once the run completes, the pinned live dock hides while the working
	// group retains the step count and checklist.
	a.detail.Active = false
	a.detail.StepRuns[0].Status = workflows.StepRunSucceeded
	a.syncMessages()
	frame()
	nodes = router.AppendSemantics(nil)
	if _, ok := alignmentButton(nodes, "执行步骤 1/3 · Implement unified working process UI"); ok {
		t.Fatal("live steps dock remained visible after run completed")
	}
	if _, ok := findSkillControl(nodes, "工作过程 · 运行了 1 个工具"); !ok {
		t.Fatal("completed working process header missing")
	}
	if _, ok := alignmentNode(nodes, "1/3 步骤", false); !ok {
		t.Fatal("completed working process header missing step progress")
	}
}

func TestStepChecklistStaysSingleAcrossFileChanges(t *testing.T) {
	at := time.Date(2026, 12, 27, 16, 30, 0, 0, time.Local)
	tx := newTranscript()
	change := previewFileChange()
	frames := []runstream.Frame{
		{StepRunID: "s1", Seq: 1, Event: agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "st1", Text: `Tool {"description":"Run update_steps","steps":[{"status":"in_progress","title":"Step 1"},{"status":"pending","title":"Step 2"},{"status":"pending","title":"Step 3"}]}`, Revision: 1, At: at}},
		{StepRunID: "s1", Seq: 2, Event: agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "st1", Text: "OK", Revision: 1, At: at.Add(time.Second)}},
		{StepRunID: "s1", Seq: 3, Event: agentrun.Event{Kind: agentrun.KindFileChange, Text: change.Path, FileChanges: []agentrun.FileChange{change}, Revision: 1, At: at.Add(2 * time.Second)}},
		{StepRunID: "s1", Seq: 4, Event: agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "st2", Text: `Tool {"description":"Run update_steps","steps":[{"status":"done","title":"Step 1"},{"status":"in_progress","title":"Step 2"},{"status":"pending","title":"Step 3"}]}`, Revision: 1, At: at.Add(3 * time.Second)}},
		{StepRunID: "s1", Seq: 5, Event: agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "st2", Text: "OK", Revision: 1, At: at.Add(4 * time.Second)}},
		{StepRunID: "s1", Seq: 6, Event: agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "r1", Text: `Read {"file_path":"app.go"}`, Revision: 1, At: at.Add(5 * time.Second)}},
		{StepRunID: "s1", Seq: 7, Event: agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "r1", Text: "package keeldesktop", Revision: 1, At: at.Add(6 * time.Second)}},
		{StepRunID: "s1", Seq: 8, Event: agentrun.Event{Kind: agentrun.KindFileChange, Text: "/repo/b.go", FileChanges: []agentrun.FileChange{agentrun.NewFileChange("/repo/b.go", "update", "", "@@ -1 +1 @@\n-a\n+b\n")}, Revision: 1, At: at.Add(7 * time.Second)}},
		{StepRunID: "s1", Seq: 9, Event: agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "st3", Text: `Tool {"description":"Run update_steps","steps":[{"status":"done","title":"Step 1"},{"status":"done","title":"Step 2"},{"status":"in_progress","title":"Step 3"}]}`, Revision: 1, At: at.Add(8 * time.Second)}},
		{StepRunID: "s1", Seq: 10, Event: agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "st3", Text: "OK", Revision: 1, At: at.Add(9 * time.Second)}},
	}
	for _, f := range frames {
		tx.frame(f)
	}
	var copies entryCopies
	rows := buildConversationEntriesWith(tx.visible(), &copies)
	fresh := buildConversationEntries(tx.visible())
	if len(rows) != len(fresh) {
		t.Fatalf("reused build rows=%d fresh=%d", len(rows), len(fresh))
	}
	stepsRows := 0
	for _, row := range rows {
		if len(row.steps) > 0 {
			stepsRows++
			done, total, cur, _ := stepChecklistProgress(row.steps)
			if done != 2 || total != 3 || cur != "Step 3" {
				t.Fatalf("expected only latest 2/3 checklist, got %d/%d cur=%q", done, total, cur)
			}
		}
		if row.isProcessGroup() && len(row.process) == 0 && len(row.steps) == 0 {
			t.Fatalf("empty detached process stub left in rows: %+v", row)
		}
	}
	if stepsRows != 1 {
		t.Fatalf("expected exactly 1 step checklist row across file changes, got %d", stepsRows)
	}

	// Expanding an earlier process group while the step is still running must
	// never show a stale second checklist card alongside the live dock.
	a := conversationFixture(t)
	a.detail.Active = true
	a.detail.StepRuns = []workflows.StepRun{{ID: "s1", StepID: "s1", Status: workflows.StepRunRunning}}
	a.transcript = tx
	a.syncMessages()
	for _, row := range a.entries {
		if row.isProcessGroup() && len(row.steps) == 0 {
			a.toggleConversation(row.key, false)
		}
	}
	root := el.Root(a)
	router, _, _ := alignmentRouter(root, 1100, 860, 1)
	nodes := router.AppendSemantics(nil)
	if _, ok := alignmentNode(nodes, "1/3", false); ok {
		t.Fatal("stale 1/3 step badge appeared in conversation")
	}
	if _, ok := alignmentButton(nodes, "执行步骤 2/3 · Step 3"); !ok {
		t.Fatal("missing single live 2/3 steps dock")
	}
}

func TestRenderAgyLiveStepsPreview(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("set ONECATCH_KEEL_PREVIEWS")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	defer applyPalette(false)
	locale.Apply(locale.Chinese())
	for _, dark := range []bool{false, true} {
		applyPalette(dark)
		a := conversationFixture(t)
		a.dark = dark
		a.ui.Preferences.Collapsed = true
		a.detail.Active = true
		a.detail.Run.Status = workflows.RunRunning
		a.detail.StepRuns = []workflows.StepRun{{ID: "agy", StepID: "agy", Status: workflows.StepRunRunning}}
		a.transcript = newTranscript()
		at := time.Date(2026, 12, 27, 14, 36, 0, 0, time.Local)
		for _, e := range []entry{
			{key: "prompt", user: true, text: "把中间干活过程改成 Codex / DSH / AGY 那种，并把 AGY 的步骤显示出来", at: at},
			{key: "t1", step: "agy", seq: 1, kind: agentrun.KindReasoning, text: "先阅读对话渲染与回归测试，确认选区组和文件差异卡片约束。", at: at.Add(time.Second)},
			{key: "s1", step: "agy", stream: "s1", seq: 2, kind: agentrun.KindToolUse, text: `Tool {"description":"Run update_steps","steps":[{"status":"done","title":"Inspect conversation layout and tests"},{"status":"done","title":"Implement unified working process UI"},{"status":"in_progress","title":"Add step checklist UI for AGY"},{"status":"pending","title":"Verify with offscreen screenshots"},{"status":"pending","title":"Run full tests and vet checks"}]}`, at: at.Add(2 * time.Second)},
			{key: "sr1", step: "agy", stream: "s1", seq: 3, kind: agentrun.KindToolResult, text: "OK", at: at.Add(2*time.Second + 35*time.Millisecond)},
			{key: "c1", step: "agy", stream: "c1", seq: 4, kind: agentrun.KindToolUse, text: `Read {"file_path":"internal/app/keel/conversation.go"}`, at: at.Add(4 * time.Second)},
			{key: "cr1", step: "agy", stream: "c1", seq: 5, kind: agentrun.KindToolResult, text: "package keeldesktop", at: at.Add(5 * time.Second)},
			{key: "c2", step: "agy", stream: "c2", seq: 6, kind: agentrun.KindToolUse, text: `Bash {"command":"go test ./internal/app/keel -count=1","description":"运行界面包回归测试"}`, at: at.Add(7 * time.Second)},
		} {
			item := e
			a.transcript.items[item.key] = &item
		}
		a.syncMessages()
		name := "agy-live-steps-light.png"
		if dark {
			name = "agy-live-steps-dark.png"
		}
		if err := window.ScreenshotAtScale(el.Root(a), 1100, 860, 2, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}
