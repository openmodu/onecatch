package keeldesktop

import (
	"encoding/json"
	"fmt"
	"image/color"
	"regexp"
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	domainteam "github.com/openmodu/onecatch/internal/domain/team"
	domainworkflows "github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/service/teamlog"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type workflowTransition struct {
	verdict, source, target, feedback, summary string
}

func (a *app) workflowMessageOutcome(e *entry) (domainworkflows.OutcomeMessage, bool) {
	var out domainworkflows.OutcomeMessage
	if e.user || e.kind != agentrun.KindMessage || e.step == "" || a.detail == nil || a.detail.Workflow.ID == "single_agent" {
		return out, false
	}
	out, err := domainworkflows.ParseOutcomeMessage(e.text)
	return out, err == nil
}

func (a *app) teamMessageOutcome(e *entry) (teamlog.ParsedOutcome, bool) {
	if e.user || e.kind != agentrun.KindMessage || e.streaming || !teamlog.IsSession(a.taskID) {
		return teamlog.ParsedOutcome{}, false
	}
	return teamlog.ParseOutcome(e.text)
}

func teamOutcomeStyle(verdict string) (string, string, color.NRGBA) {
	switch verdict {
	case "pass":
		return "已完成", "circle-check", theme.Success
	case "fail":
		return "执行失败", "triangle-alert", accessWarningColor()
	case "delegate":
		return "已提出子任务", "git-branch", theme.Info
	case "wait":
		return "等待外部状态", "clock", theme.Warning
	case "ask_human":
		return "等待你的决定", "circle-help", theme.Info
	default:
		return "执行结果", "circle-check", theme.Info
	}
}

func teamOutcomeText(out teamlog.ParsedOutcome) string {
	var parts []string
	if summary := strings.TrimSpace(out.Summary); summary != "" {
		parts = append(parts, summary)
	}
	if reason := strings.TrimSpace(out.Team.Reason); reason != "" && !strings.Contains(out.Summary, reason) {
		parts = append(parts, "**原因**："+reason)
	}
	return strings.Join(parts, "\n\n")
}

func (a *app) teamOutcomeCard(cx *el.Context, e *entry, out teamlog.ParsedOutcome) el.Element {
	bodySize := chatFontSize(a.ui.Preferences.ChatFontSize)
	label, icon, tone := teamOutcomeStyle(out.Verdict)
	header := el.Div().Row().Wrap().Items(el.Center).Gap(8).Child(
		el.Div().Row().Items(el.Center).Gap(6).Px(10).Py(5).Rounded(8).Bg(mixColor(tone, theme.Surface, .12)).
			Child(uiassets.Lucide(cx, icon, 14, tone), el.Text(label).TextSize(12).Medium().TextColor(tone)),
	)
	if n := len(out.Team.FollowUps); n > 0 {
		header.Child(el.Div().Px(8).Py(4).Rounded(7).Bg(theme.Subtle).Child(
			el.Text(fmt.Sprintf("%d 项后续建议", n)).TextSize(12).TextColor(theme.Muted),
		))
	}
	if n := len(out.Team.Lessons); n > 0 {
		header.Child(el.Div().Px(8).Py(4).Rounded(7).Bg(theme.Subtle).Child(
			el.Text(fmt.Sprintf("%d 条经验", n)).TextSize(12).TextColor(theme.Muted),
		))
	}

	card := el.Div().WFull().P(16).Gap(14).Rounded(12).Bg(mixColor(theme.Subtle, theme.Surface, .38)).Border(1, seamColor).Child(header)
	if body := teamOutcomeText(out); body != "" {
		card.Child(a.conversationDocument(cx, &entry{key: e.key + "/readable", text: body}, false))
	}
	if att := domainteam.ValidAttention(out.Team.Attention); att != nil {
		warn := accessWarningColor()
		attLabel := "风险提示"
		switch att.Reason {
		case "milestone":
			attLabel = "重要进展"
		case "blocker":
			attLabel = "阻塞提醒"
		}
		card.Child(el.Div().WFull().Row().Items(el.Start).Gap(8).Px(12).Py(9).Rounded(9).
			Bg(teamTintedBg(warn, 14)).Border(1, mixColor(warn, seamColor, 0.45)).Child(
			el.Div().Pt(1).NoShrink().Child(uiassets.Lucide(cx, "triangle-alert", 14, warn)),
			el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
				el.Text(attLabel).TextSize(12).Medium().TextColor(warn),
				el.Text(att.Why).TextSize(bodySize).TextColor(theme.Text).LineHeight(1.45),
			),
		))
	}
	if len(out.Team.Options) > 0 {
		optBox := el.Div().WFull().Gap(6).Child(
			el.Text("候选方案").TextSize(12).Medium().TextColor(theme.Muted),
		)
		for i, opt := range out.Team.Options {
			opt = strings.TrimSpace(opt)
			if opt == "" {
				continue
			}
			optBox.Child(el.Div().Row().Items(el.Start).Gap(8).Px(10).Py(7).Rounded(8).Bg(theme.Surface).Border(1, seamColor).Child(
				el.Text(fmt.Sprintf("%d.", i+1)).TextSize(12).Medium().TextColor(theme.Info),
				el.Text(opt).TextSize(bodySize).TextColor(theme.Text).LineHeight(1.45).Grow().W(el.Dp(0)),
			))
		}
		if rec := strings.TrimSpace(out.Team.Recommendation); rec != "" {
			optBox.Child(el.Text("建议：" + rec).TextSize(bodySize).TextColor(theme.Info).LineHeight(1.45))
		}
		card.Child(optBox)
	}
	if len(out.Team.FollowUps) > 0 {
		sec := el.Div().WFull().Gap(8).Child(
			el.Div().Row().Items(el.Center).Gap(6).Child(
				uiassets.Lucide(cx, "list-checks", 13, theme.Muted),
				el.Text("后续任务建议").TextSize(12).Medium().TextColor(theme.Muted),
			),
		)
		for _, f := range out.Team.FollowUps {
			memberName := a.teamMemberDisplayName(f.MemberID)
			if memberName == "" {
				memberName = "协调员"
			}
			itemRow := el.Div().WFull().Px(12).Py(9).Rounded(9).Bg(theme.Surface).Border(1, seamColor).Gap(4).Child(
				el.Div().Row().Items(el.Center).Gap(8).Child(
					uiassets.TeamAvatar(cx, memberName, 20),
					el.Text(strings.TrimSpace(f.Title)).TextSize(bodySize).Medium().TextColor(theme.Text).Grow().W(el.Dp(0)).MaxLines(1),
					el.Div().Px(7).Py(2).Rounded(5).Bg(theme.Subtle).Child(
						el.Text(memberName).TextSize(11).TextColor(theme.Muted),
					),
				),
			)
			if p := strings.TrimSpace(f.Prompt); p != "" {
				itemRow.Child(el.Text(p).TextSize(bodySize).TextColor(theme.Muted).LineHeight(1.45).MaxLines(2))
			}
			sec.Child(itemRow)
		}
		card.Child(sec)
	}
	if len(out.Team.Lessons) > 0 {
		sec := el.Div().WFull().Gap(6).Child(
			el.Div().Row().Items(el.Center).Gap(6).Child(
				uiassets.Lucide(cx, "sparkles", 13, theme.Muted),
				el.Text("经验沉淀").TextSize(12).Medium().TextColor(theme.Muted),
			),
		)
		for _, lesson := range out.Team.Lessons {
			lesson = strings.TrimSpace(lesson)
			if lesson == "" {
				continue
			}
			sec.Child(el.Div().Row().Items(el.Start).Gap(7).Px(4).Child(
				el.Text("·").TextSize(13).Medium().TextColor(theme.Muted),
				el.Text(lesson).TextSize(bodySize).TextColor(theme.Muted).LineHeight(1.48).Grow().W(el.Dp(0)),
			))
		}
		card.Child(sec)
	}

	rawKey := e.key + "/raw"
	open := a.conversationOpen(rawKey, false)
	caret := "chevron-right"
	if open {
		caret = "chevron-down"
	}
	card.Child(el.Div().H(el.Dp(1)).WFull().Bg(seamColor),
		el.Div().ID(rawKey).Role("button").Name("查看原始结果").Focusable(true).CursorPointer().Row().Items(el.Center).Gap(6).MinH(el.Dp(28)).
			OnClick(func() { a.toggleConversation(rawKey, false); a.invalidateConversationEntry(e.key) }).FocusStyle(neutralFocus).
			Child(uiassets.Lucide(cx, caret, 12, theme.Muted), el.Text("原始结果 · JSON").TextSize(11).TextColor(theme.Muted)),
	)
	if open {
		var value any
		text := out.JSON
		if json.Unmarshal([]byte(text), &value) == nil {
			formatted, _ := json.MarshalIndent(value, "", "  ")
			text = string(formatted)
		}
		card.Child(a.toolCodeSection(cx, toolCodeContent{"原始结果", "json", text}, rawKey+"/code"))
	}

	message := el.Div().ID("message/" + e.key).WFull().Gap(14)
	if out.Prose != "" {
		message.Child(a.conversationDocument(cx, &entry{key: e.key + "/prose", text: out.Prose}, false))
	}
	return message.Child(card, a.messageActions(cx, e, false))
}

func outcomeStyle(verdict string) (string, string, color.NRGBA) {
	switch verdict {
	case domainworkflows.VerdictPass:
		return "步骤通过", "circle-check", theme.Success
	case domainworkflows.VerdictRework:
		return "需要返工", "rotate-ccw", theme.Warning
	default:
		return "等待你的确认", "circle-help", theme.Info
	}
}

var outcomeRequirement = regexp.MustCompile(`(?:^|[\s。；])(?:R)(\d+)[，、：:]\s*`)

func outcomeReadableText(text string) string {
	// Existing R1/R2 references are paragraph boundaries, not new requirements.
	return strings.TrimSpace(outcomeRequirement.ReplaceAllString(text, "\n\n**R$1** · "))
}

func (a *app) workflowStepName(id string) string {
	if a.detail != nil {
		if step, ok := domainworkflows.FindStep(a.detail.Workflow, id); ok {
			return step.Name
		}
	}
	return id
}

func (a *app) workflowOutcomeCard(cx *el.Context, e *entry, out domainworkflows.OutcomeMessage) el.Element {
	label, icon, tone := outcomeStyle(out.Verdict)
	header := el.Div().Row().Wrap().Items(el.Center).Gap(10).Child(
		el.Div().Row().Items(el.Center).Gap(6).Px(9).Py(5).Rounded(7).Bg(mixColor(tone, theme.Surface, .10)).
			Child(uiassets.Lucide(cx, icon, 14, tone), el.Text(label).TextSize(12).Medium().TextColor(tone)),
	)
	if out.Target != "" {
		header.Child(el.Text("交给 " + a.workflowStepName(out.Target)).TextSize(12).Medium().TextColor(theme.Text))
	}
	body := workflowOutcomeText(out.Outcome)
	card := el.Div().WFull().P(16).Gap(14).Rounded(12).Bg(mixColor(theme.Subtle, theme.Surface, .4)).Child(
		a.workflowNodeHeading(cx, e, true), header, a.conversationDocument(cx, &entry{key: e.key + "/readable", text: body}, false),
	)
	return a.workflowOutcomeDetails(cx, e, card, out)
}

func workflowOutcomeText(out domainworkflows.Outcome) string {
	body := "### 摘要\n\n" + outcomeReadableText(out.Summary)
	if out.Feedback != "" {
		section := "补充说明"
		if out.Verdict == domainworkflows.VerdictRework {
			section = "返工要求"
		}
		body += "\n\n### " + section + "\n\n" + outcomeReadableText(out.Feedback)
	}
	return body
}

func (a *app) workflowOutcomeDetails(cx *el.Context, e *entry, card *el.DivEl, out domainworkflows.OutcomeMessage) el.Element {
	key := e.key + "/raw"
	open := a.conversationOpen(key, false)
	caret := "chevron-right"
	if open {
		caret = "chevron-down"
	}
	card.Child(el.Div().H(el.Dp(1)).WFull().Bg(seamColor),
		el.Div().ID(key).Role("button").Name("查看原始结果").Focusable(true).CursorPointer().Row().Items(el.Center).Gap(6).MinH(el.Dp(28)).
			OnClick(func() { a.toggleConversation(key, false); a.invalidateConversationEntry(e.key) }).FocusStyle(neutralFocus).
			Child(uiassets.Lucide(cx, caret, 12, theme.Muted), el.Text("原始结果 · JSON").TextSize(11).TextColor(theme.Muted)),
	)
	if open {
		var value any
		text := out.JSON
		if json.Unmarshal([]byte(text), &value) == nil {
			formatted, _ := json.MarshalIndent(value, "", "  ")
			text = string(formatted)
		}
		card.Child(a.toolCodeSection(cx, toolCodeContent{"原始结果", "json", text}, key+"/code"))
	}
	message := el.Div().ID("message/" + e.key).WFull().Gap(14)
	if out.Prose != "" {
		message.Child(a.conversationDocument(cx, &entry{key: e.key + "/prose", text: out.Prose}, false))
	}
	return message.Child(card, a.messageActions(cx, e, false))
}

func (a *app) workflowTransitionCard(cx *el.Context, e *entry) el.Element {
	t := e.transition
	if t == nil {
		return el.Div().Px(12).Py(10).Rounded(10).Bg(theme.Subtle).Child(el.Text(e.text).TextSize(12).TextColor(theme.Text))
	}
	label, icon, tone := outcomeStyle(t.verdict)
	if t.verdict == domainworkflows.VerdictRework {
		label = "返工流转"
	}
	header := el.Div().Row().Wrap().Items(el.Center).Gap(8).Child(
		uiassets.Lucide(cx, icon, 14, tone), el.Text(label).TextSize(12).Medium().TextColor(tone),
		el.Text(t.source).TextSize(12).Medium(),
	)
	if t.target != "" && t.verdict == domainworkflows.VerdictRework {
		header.Child(uiassets.Lucide(cx, "arrow-right", 12, theme.Muted), el.Text(t.target).TextSize(12).Medium())
	}
	header.Child(el.Div().Grow(), el.Text(e.at.Local().Format("15:04")).TextSize(11).TextColor(theme.Muted))
	text := t.feedback
	if text == "" {
		text = t.summary
	}
	key := e.key + "/details"
	open := a.conversationOpen(key, false)
	card := el.Div().ID("message/" + e.key).WFull().P(12).Gap(8).Rounded(10).Bg(mixColor(tone, theme.Surface, .06)).Child(header)
	if text != "" {
		caret := "chevron-right"
		if open {
			caret = "chevron-down"
		}
		card.Child(el.Div().ID(key).Role("button").Name("查看流转详情").Focusable(true).CursorPointer().Row().Items(el.Center).Gap(6).MinH(el.Dp(26)).OnClick(func() { a.toggleConversation(key, false); a.invalidateConversationEntry(e.key) }).FocusStyle(neutralFocus).
			Child(uiassets.Lucide(cx, caret, 12, theme.Muted), el.Text("查看流转详情").TextSize(11).TextColor(theme.Muted)))
		if open {
			card.Child(a.conversationDocument(cx, &entry{key: key + "/text", text: outcomeReadableText(text)}, false))
		}
	}
	return card
}
