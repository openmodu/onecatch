package keeldesktop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func outcomeFixture(t *testing.T) (*app, *entry) {
	a := conversationFixture(t)
	a.detail.Workflow = domainworkflows.Definition{ID: "migration", Steps: []domainworkflows.Step{{ID: "design", Name: "设计迁移方案"}, {ID: "review", Name: "Review 实现", Runtime: "trae", Model: "GPT-6-Astra"}}}
	a.detail.StepRuns = []domainworkflows.StepRun{{ID: "review-run", StepID: "review", Attempt: 7, Status: domainworkflows.StepRunSucceeded}}
	e := &entry{key: "outcome-example", step: "review-run", kind: agentrun.KindMessage, text: `{"verdict":"rework","target":"design","summary":"实现审阅已完成，Go 测试和文档检查通过。需要补全验收方案后再交实现整改。","feedback":"R1，确认当前只验收 CreateTool 本地骨架，已删除的 Provider 和迁移工具不再列为成果。 R2，将完整链测试放入 tests/sandbox_tool，Service 单测使用接口替身。 R3，补全参数边界、上下文取消和错误处理的回归要求。","extra":"retained"}`, at: time.Now()}
	a.docs[e.key] = newConversationDocument(e.text)
	return a, e
}

func TestWorkflowOutcomePresentationPreservesRawAndExpands(t *testing.T) {
	a, e := outcomeFixture(t)
	out, ok := a.workflowMessageOutcome(e)
	if !ok {
		t.Fatal("workflow outcome not recognized")
	}
	a.transcript = newTranscript()
	a.transcript.items[e.key] = e
	a.syncMessages()
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return a.conversation.selection.Decorate(cx, el.Div().WFull().HFull().P(20).ScrollY().Child(a.workflowOutcomeCard(cx, e, out)))
	}))
	router, frame, click := alignmentRouter(root, 800, 900, 1)
	if _, ok := alignmentNode(router.AppendSemantics(nil), "需要返工", false); !ok {
		t.Fatal("missing outcome status")
	}
	for _, label := range []string{"Review 实现", "节点 02", "第 7 次执行 · trae · GPT-6-Astra"} {
		if _, ok := alignmentNode(router.AppendSemantics(nil), label, false); !ok {
			t.Fatalf("result card omitted owning node metadata %q", label)
		}
	}
	paragraph, ok := alignmentNode(router.AppendSemantics(nil), out.Summary, false)
	if !ok {
		t.Fatal("missing readable summary")
	}
	click(paragraph.Bounds)
	selectionKey(router, frame, "A")
	selectionKey(router, frame, "C")
	_, copied, wrote := router.WriteClipboard()
	if !wrote || !strings.Contains(string(copied), out.Summary) || strings.Contains(string(copied), `"verdict"`) {
		t.Fatalf("selection copied hidden JSON instead of displayed prose: %q", copied)
	}
	b, ok := findSkillControl(router.AppendSemantics(nil), "查看原始结果")
	if !ok {
		t.Fatal("missing raw result disclosure")
	}
	click(b)
	doc := a.conversation.toolDocs[e.key+"/raw/code"]
	if doc == nil || !strings.Contains(doc.Source(), `"extra": "retained"`) || a.docs[e.key].Source() != e.text {
		t.Fatal("raw fields or original copy source changed")
	}
	if readable := outcomeReadableText(out.Feedback); !strings.Contains(readable, "\n\n**R2**") || !strings.Contains(readable, "**R3**") {
		t.Fatal("requirements not separated")
	}
	e.user = true
	if _, ok := a.workflowMessageOutcome(e); ok {
		t.Fatal("user JSON reinterpreted as workflow outcome")
	}
}

func TestRenderWorkflowOutcomeCards(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("set ONECATCH_KEEL_PREVIEWS")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	a, e := outcomeFixture(t)
	out, _ := a.workflowMessageOutcome(e)
	transition := &entry{key: "transition-example", at: e.at, transition: &workflowTransition{verdict: "rework", source: "Review 实现", target: "设计迁移方案", feedback: out.Feedback}}
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return el.Div().WFull().HFull().P(24).Bg(theme.Surface).Gap(24).Child(
			el.Text("Review 实现").TextSize(15).Bold(), a.workflowOutcomeCard(cx, e, out),
			a.workflowTransitionCard(cx, transition),
			el.Text("设计迁移方案").TextSize(15).Bold(),
			a.workflowOutcomeCard(cx, &entry{key: "pass-example", text: `{"verdict":"pass","summary":"验收要求已逐项补全"}`}, domainworkflows.OutcomeMessage{Outcome: domainworkflows.Outcome{Verdict: "pass", Summary: "验收要求已逐项补全。本轮只修改方案，文档检查通过，交给实现步骤继续。"}, JSON: `{"verdict":"pass","summary":"验收要求已逐项补全"}`}),
		)
	}))
	if err := window.Screenshot(screenshotRoot{core.Func(root.Layout)}, 860, 1000, filepath.Join(dir, "workflow-outcomes.png")); err != nil {
		t.Fatal(err)
	}
	if err := window.Screenshot(screenshotRoot{core.Func(root.Layout)}, 440, 1300, filepath.Join(dir, "workflow-outcomes-narrow.png")); err != nil {
		t.Fatal(err)
	}
	applyPalette(true)
	defer applyPalette(false)
	if err := window.Screenshot(screenshotRoot{core.Func(root.Layout)}, 860, 1000, filepath.Join(dir, "workflow-outcomes-dark.png")); err != nil {
		t.Fatal(err)
	}
}

func TestWorkflowOutcomeRendersCompleteLiveJSON(t *testing.T) {
	a, e := outcomeFixture(t)
	e.streaming = true
	a.detail.Active = true
	a.detail.StepRuns[0].Status = domainworkflows.StepRunRunning
	source := e.text
	e.text = strings.TrimSuffix(source, "}")
	if _, ok := a.workflowMessageOutcome(e); ok {
		t.Fatal("partial stream rendered a verdict")
	}
	e.text = source
	if _, ok := a.workflowMessageOutcome(e); !ok {
		t.Fatal("complete live JSON did not render outcome")
	}
	a.transcript = newTranscript()
	a.transcript.items[e.key] = e
	a.syncMessages()
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return el.Div().WFull().HFull().Child(a.messageEntry(cx, a.entries[0], 0))
	}))
	router, frame, _ := alignmentRouter(root, 800, 900, 1)
	frame()
	if _, ok := alignmentNode(router.AppendSemantics(nil), "需要返工", false); !ok {
		t.Fatal("live message missing result card")
	}
	if a.docs[e.key].Source() != source {
		t.Fatal("live result discarded original JSON")
	}
}

func TestWorkflowOutcomeAfterReportRendersCardAndKeepsReportSelectable(t *testing.T) {
	for _, fenced := range []bool{false, true} {
		t.Run(fmt.Sprintf("fenced=%v", fenced), func(t *testing.T) {
			a, e := outcomeFixture(t)
			prose := "已提交并推送本轮改动。\n\n- 测试通过\n- 工作树干净\n\n未执行部署。"
			raw := e.text
			if fenced {
				raw = "```json\n" + raw + "\n```"
			}
			e.text = prose + "\n\n" + raw
			a.transcript = newTranscript()
			a.transcript.items[e.key] = e
			a.syncMessages()
			root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
				return a.conversation.selection.Decorate(cx, el.Div().WFull().HFull().P(20).ScrollY().Child(a.messageEntry(cx, a.entries[0], 0)))
			}))
			router, frame, click := alignmentRouter(root, 800, 1200, 1)
			if dir := os.Getenv("ONECATCH_KEEL_PREVIEWS"); dir != "" && !fenced {
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
				if err := window.Screenshot(screenshotRoot{core.Func(root.Layout)}, 800, 1200, filepath.Join(dir, "workflow-outcome-after-report.png")); err != nil {
					t.Fatal(err)
				}
			}
			for _, label := range []string{"需要返工", "已提交并推送本轮改动。", "未执行部署。"} {
				if _, ok := alignmentNode(router.AppendSemantics(nil), label, false); !ok {
					t.Fatalf("mixed outcome omitted %q", label)
				}
			}
			paragraph, _ := alignmentNode(router.AppendSemantics(nil), "已提交并推送本轮改动。", false)
			click(paragraph.Bounds)
			selectionKey(router, frame, "A")
			selectionKey(router, frame, "C")
			_, copied, wrote := router.WriteClipboard()
			if !wrote || !strings.Contains(string(copied), "未执行部署。") || !strings.Contains(string(copied), "实现审阅已完成") || strings.Contains(string(copied), `"verdict"`) {
				t.Fatalf("mixed outcome copied hidden JSON or lost prose/card: %q", copied)
			}
			disclosure, ok := findSkillControl(router.AppendSemantics(nil), "查看原始结果")
			if !ok {
				t.Fatal("missing disclosure")
			}
			click(disclosure)
			jsonDoc := a.conversation.toolDocs[e.key+"/raw/code"]
			if jsonDoc == nil || !strings.Contains(jsonDoc.Source(), `"extra": "retained"`) || strings.Contains(jsonDoc.Source(), "未执行部署。") || a.docs[e.key].Source() != e.text {
				t.Fatal("raw JSON lost fields, included report, or altered message copy source")
			}
		})
	}
}

func TestTeamOutcomeCardRendersStructuredSectionsAndHidesRawJSON(t *testing.T) {
	a := dagTestApp(t)
	a.taskID = "ts_p_teamcard"
	raw := `{"verdict":"pass","summary":"已按用户要求完成提交。\n\n提交内容：8 个代码修复文件。","team":{"followups":[{"title":"决定 AGENTS.md 是否单独提交","prompt":"确认 onecatch:team-rules 段落是否保留","memberId":"lead"},{"title":"继续处理高优先级问题","prompt":"修复 Android clipboard","memberId":"engineer"}],"lessons":["提交前应先将落后远端的本地分支变基。"]}}`
	e := &entry{key: "team-msg-1", step: "ts_p_teamcard-5", kind: agentrun.KindMessage, text: raw, at: time.Now()}
	a.transcript = newTranscript()
	a.transcript.items[e.key] = e
	a.syncMessages()
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return a.conversation.selection.Decorate(cx, el.Div().WFull().HFull().P(20).ScrollY().Child(a.messageEntry(cx, a.entries[0], 0)))
	}))
	router, frame, click := alignmentRouter(root, 860, 1200, 1)
	sem := router.AppendSemantics(nil)
	for _, label := range []string{"已完成", "已按用户要求完成提交。", "后续任务建议", "决定 AGENTS.md 是否单独提交", "协调员", "工程师", "经验沉淀"} {
		if _, ok := alignmentNode(sem, label, false); !ok {
			t.Fatalf("team outcome card omitted %q", label)
		}
	}
	if _, ok := alignmentNode(sem, `"verdict"`, false); ok {
		t.Fatal("raw JSON should be collapsed by default")
	}
	// Drag-select / Cmd+A copy copies readable prose, not raw JSON.
	para, _ := alignmentNode(sem, "已按用户要求完成提交。", false)
	click(para.Bounds)
	selectionKey(router, frame, "A")
	selectionKey(router, frame, "C")
	_, copied, wrote := router.WriteClipboard()
	if !wrote || !strings.Contains(string(copied), "已按用户要求完成提交。") || strings.Contains(string(copied), `"verdict"`) {
		t.Fatalf("team outcome copy leaked JSON or lost summary: %q", copied)
	}
	// Original raw JSON remains preserved behind the disclosure.
	disclosure, ok := findSkillControl(sem, "查看原始结果")
	if !ok {
		t.Fatal("missing raw JSON disclosure")
	}
	click(disclosure)
	jsonDoc := a.conversation.toolDocs[e.key+"/raw/code"]
	if jsonDoc == nil || !strings.Contains(jsonDoc.Source(), `"verdict": "pass"`) || a.docs[e.key].Source() != raw {
		t.Fatal("raw JSON disclosure missing or original message source mutated")
	}
}

func TestTeamReportTypography(t *testing.T) {
	applyPalette(false)
	a := teamTestApp(t)
	c := newConversation(a.ctx, a.backend)
	defer c.cancel()
	c.taskID = "ts_report"
	a.team.detail = c
	const raw = `{"verdict":"pass","summary":"# 发布检查结果\n\n## 检查结论\n\n已经核对本次发布的变更记录。\n\n## 证据清单\n\n- 构建检查通过。\n- 单元测试通过。\n\n### 复核范围\n\n本次检查覆盖桌面端与移动端。","team":{"lessons":["发布前先核对变更记录。"]}}`
	e := &entry{key: "report", step: "ts_report-1", kind: agentrun.KindMessage, text: raw}
	c.transcript.items[e.key] = e
	c.syncMessages()
	root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
		return el.Div().WFull().HFull().Bg(theme.Bg).P(24).Gap(16).Child(
			a.teamBody(cx, "channel", "主会话正文示例。"),
			c.messageEntry(cx, c.entries[0], 0))
	}))
	router, frame, _ := alignmentRouter(root, 820, 960, 1)
	height := func(label string) int {
		t.Helper()
		n, ok := alignmentNode(router.AppendSemantics(nil), label, false)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return n.Bounds.Dy()
	}
	previous := 0
	for _, size := range []string{"small", "standard", "large", "extra-large"} {
		a.setChatFontSize(size)
		frame()
		frame()
		title, section, body, channel := height("发布检查结果"), height("检查结论"), height("已经核对本次发布的变更记录。"), height("主会话正文示例。")
		if body <= previous || body != channel || section != body || title < body || title*4 > body*5 {
			t.Fatalf("%s: title=%d section=%d body=%d channel=%d previous=%d", size, title, section, body, channel, previous)
		}
		previous = body
		if dir := os.Getenv("ONECATCH_KEEL_PREVIEWS"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := window.Screenshot(root, 820, 960, filepath.Join(dir, "team-report-"+size+".png")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !strings.HasPrefix(c.docs["report/readable"].Source(), "# 发布检查结果\n\n## 检查结论") || c.docs["report"].Source() != raw {
		t.Fatal("report typography changed the source")
	}
}
