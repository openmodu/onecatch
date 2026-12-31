package keeldesktop

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/markdown"
	"github.com/dyike/keel/ui/theme"
	accessui "github.com/openmodu/onecatch/internal/app/access"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	desktopservice "github.com/openmodu/onecatch/internal/service/desktop"
	"github.com/openmodu/onecatch/internal/service/teamrun"
)

func teamSenderBadge(cx *el.Context, name string, assistant bool) el.Element {
	if name == "" && assistant {
		name = "团队助手"
	}
	return uiassets.TeamAvatar(cx, name, 32)
}

var teamBubbleColor = theme.RGB(0x206462)

// Scope markdown, code, links and the long-message fade to the outgoing bubble.
func teamBubbleContent(cx *el.Context, content el.ViewFunc) el.Element {
	p := theme.Dark()
	p.Subtle, p.Bg, p.Surface = teamBubbleColor, teamBubbleColor, teamBubbleColor
	p.Text, p.Muted = theme.RGB(0xffffff), theme.RGB(0xd5eeeb)
	p.PrimaryText, p.Info = theme.RGB(0xb9fff2), theme.RGB(0xb9fff2)
	return cx.Themed(p, content)
}

// The queue and the editor share the same column, including when the task
// overview narrows the available space. Unlike the workbench, this dock
// participates in layout and never overlays the transcript.
func teamInputWrap(box *el.DivEl, above ...el.Element) el.Element {
	framed := cardRing(cardBorderColor, 16, box).Shadow(theme.ElevationSm)
	column := el.Div().WFull().MaxW(el.Dp(conversationMaxWidth)).Child(above...).Child(framed)
	return el.Div().NoShrink().Items(el.Center).Px(conversationGutter).Pt(6).Pb(14).Child(column)
}

// Keep team documents separate from workbench selection, links and image state.
func (a *app) teamBody(cx *el.Context, id, text string) el.Element {
	return a.teamMessageBody(cx, id, text, false)
}

func (a *app) teamMessageBody(cx *el.Context, id, text string, owner bool) el.Element {
	text = formatTeamDisplayText(text)
	if id == "" {
		body := el.Text(text).TextSize(chatFontSize(a.ui.Preferences.ChatFontSize)).LineHeight(1.55)
		if owner {
			body.TextColor(theme.RGB(0xffffff))
		}
		return body
	}
	if a.team.docs == nil {
		a.team.docs = map[string]*markdown.Doc{}
		a.team.views = map[string]*conversationDocView{}
	}
	doc := syncMessageDocument(a.team.docs, id, text, func(doc *markdown.Doc) {
		doc.Plugins(userMessageMarkdownPlugin(), teamHeadingPlugin())
		doc.OnLink(func(raw string) {
			if _, local, err := conversationLinkTarget(raw); err == nil && !local {
				a.openConversationLink(raw)
			}
		})
	})
	if a.team.view == "channel" || a.team.view == "job" || a.team.overviewOpen {
		a.team.selectable = append(a.team.selectable, doc)
	}
	return a.chatDocument(cx, a.team.views, id, doc, owner, owner)
}

// formatTeamDisplayText converts legacy/raw team JSON verdict dumps (such as
// historical "团队返回格式无效：{ \"verdict\":..., \"summary\":... }" records)
// into clean human-readable Markdown prose.
func formatTeamDisplayText(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	body := strings.TrimSpace(strings.TrimPrefix(text, "团队返回格式无效："))
	if summary := extractDesktopVerdictSummary(body); summary != "" {
		if idx := strings.Index(body, "```"); idx > 0 {
			intro := strings.TrimSpace(body[:idx])
			if intro != "" && !strings.Contains(summary, intro) {
				return intro + "\n\n" + summary
			}
		}
		return summary
	}
	return text
}

func extractDesktopVerdictSummary(body string) string {
	if !strings.Contains(body, `"verdict"`) || !strings.Contains(body, `"summary"`) {
		return ""
	}
	const key = `"summary"`
	pos := strings.Index(body, key)
	if pos < 0 {
		return ""
	}
	rest := strings.TrimSpace(body[pos+len(key):])
	if !strings.HasPrefix(rest, ":") {
		return ""
	}
	rest = strings.TrimSpace(rest[1:])
	if !strings.HasPrefix(rest, `"`) {
		return ""
	}
	var out strings.Builder
	escaped := false
	for i := 1; i < len(rest); i++ {
		ch := rest[i]
		if escaped {
			switch ch {
			case 'n':
				out.WriteByte('\n')
			case 'r':
			case 't':
				out.WriteByte('\t')
			case '"', '\\', '/':
				out.WriteByte(ch)
			default:
				out.WriteByte(ch)
			}
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			break
		}
		out.WriteByte(ch)
	}
	return strings.TrimSpace(out.String())
}

func (s *teamState) selectableTimeline(cx *el.Context, timeline *el.DivEl) el.Element {
	s.selection.SetDocuments(s.selectable...)
	return s.selection.Decorate(cx, timeline)
}

func (a *app) teamMemoryPage(cx *el.Context) el.Element {
	return el.Div().ID("team-memory").Grow().H(el.Dp(0)).ScrollY().P(24).Gap(20).Child(a.teamMemoryListContent(cx), a.teamMemorySyncContent(cx))
}

func (a *app) teamActivityPage(cx *el.Context) el.Element {
	body := el.Div().WFull().MaxW(el.Dp(860)).Gap(20).Pt(16).Pb(24)
	if banner := a.teamSettingsErrorBanner(); banner != nil {
		body.Child(banner)
	}
	weekly := cardRing(cardBorderColor, 12, teamCard().Px(16).Py(14).Gap(10).Child(
		el.Text("近两周概览（按 UTC 自然日）").TextSize(14).Medium(),
		el.Div().Row().Wrap().Items(el.Center).Gap(8).Child(
			el.Text("最近七天").TextSize(13).Grow().W(el.Dp(0)),
			a.teamWeeklyRow(0),
		),
		el.Div().WFull().H(el.Dp(1)).Bg(seamColor),
		el.Div().Row().Wrap().Items(el.Center).Gap(8).Child(
			el.Text("前七天").TextSize(13).Grow().W(el.Dp(0)),
			a.teamWeeklyRow(1),
		),
	))
	auditHead := el.Div().Row().Items(el.Center).Gap(8).Child(
		el.Text("审计日志").TextSize(14).Medium().Grow().W(el.Dp(0)),
	)
	if n := len(a.team.snapshot.Audit); n > 0 {
		auditHead.Child(el.Text(fmt.Sprintf("共 %d 条", n)).TextSize(12).TextColor(theme.Muted))
	}
	audit := cardRing(cardBorderColor, 12, teamCard().Px(16).Py(14).Gap(6).Child(
		auditHead,
		a.teamAuditLogContent(cx),
	))
	body.Child(weekly, audit)
	return el.Div().ID("team-activity").Grow().H(el.Dp(0)).ScrollY().Px(24).Child(
		el.Div().WFull().Items(el.Center).Child(body),
	)
}

// Use the same open requests for the sidebar, channel reminder and focused page.
// Keep card construction lazy so a collapsed reminder has no interactive fields.
type teamRequest struct {
	id, title string
	card      func(*el.Context) el.Element
}

func (a *app) teamRequests() []teamRequest {
	s := &a.team
	var requests []teamRequest
	for _, p := range s.livePerms {
		requests = append(requests, teamRequest{"perm/" + p.RunID + "/" + p.RequestID, "审批 · " + p.JobTitle, func(cx *el.Context) el.Element { return a.teamLivePermissionCard(cx, p) }})
	}
	for _, d := range s.snapshot.Decisions {
		if !d.Applied && !d.Closed {
			requests = append(requests, teamRequest{"decision/" + d.ID, d.Question, func(cx *el.Context) el.Element { return a.teamDecisionCard(cx, d) }})
		}
	}
	for _, j := range s.snapshot.Jobs {
		if j.Status == "proposed" {
			requests = append(requests, teamRequest{"proposal/" + j.ID, j.Title, func(cx *el.Context) el.Element { return a.teamProposalCard(cx, j) }})
		}
	}
	return requests
}

func (a *app) teamPendingPage(cx *el.Context) el.Element {
	s := &a.team
	body := el.Div().ID("team-pending/" + s.focusID).Grow().H(el.Dp(0)).ScrollY().P(24).Gap(12)
	if banner := a.teamSettingsErrorBanner(); banner != nil {
		body.Child(banner)
	}
	for _, req := range a.teamRequests() {
		if s.focusID == req.id {
			return body.Child(req.card(cx))
		}
	}
	return body.Child(el.Text("这项请求已处理").TextColor(theme.Muted))
}

func (a *app) teamRequestBar(cx *el.Context, requests []teamRequest) el.Element {
	s := &a.team
	label := fmt.Sprintf("%d 项待你决定", len(requests))
	icon := "chevron-right"
	if s.pendingExpanded {
		icon = "chevron-down"
	}
	fg := theme.Warning
	toggle := el.Div().ID("team-requests-toggle").Role("button").Name(label).Focusable(true).CursorPointer().
		Row().Items(el.Center).Gap(9).WFull().Px(14).H(el.Dp(36)).Rounded(18).Bg(teamTintedBg(fg, 16)).
		Hover(func(st *el.Style) { st.Bg(teamTintedBg(fg, 28)) }).
		OnClick(func() { s.pendingExpanded = !s.pendingExpanded }).
		Child(uiassets.Lucide(cx, "shield-alert", 15, fg), el.Text(label).TextSize(13).Medium().TextColor(fg).Grow().W(el.Dp(0)), uiassets.Lucide(cx, icon, 14, fg))
	col := el.Div().WFull().MaxW(el.Dp(860)).Gap(8).Child(toggle)
	if s.pendingExpanded {
		_, height := cx.ViewportSize()
		list := el.Div().ID("team-requests").ScrollY().MaxH(el.Dp(min(380, height*.42))).Gap(8)
		for _, req := range requests {
			list.Child(req.card(cx))
		}
		col.Child(list)
	}
	return el.Div().NoShrink().Items(el.Center).Px(24).Py(6).Child(col)
}

type teamThread struct {
	access     *kit.SelectView
	draft, err string
	sending    bool
}

func (a *app) teamContentWidth(cx *el.Context) float32 {
	width, _ := cx.ViewportSize()
	if !a.sidebarCollapsed(cx) {
		width -= a.sidebarWidth(cx) + 1
	}
	return width
}

// Keep the transcript, composer and queue mounted while inspecting the job.
func (a *app) teamConversationPage(cx *el.Context) el.Element {
	s := &a.team
	conversation := a.teamConversation(cx)
	root := el.Div().Grow().H(el.Dp(0)).Child(el.Div().H(el.Dp(1)).NoShrink().Bg(seamColor))
	chat := el.Div().Grow().H(el.Dp(0)).Pt(conversationGutter).Child(conversation)
	j := s.conversationJob()
	if !s.overviewOpen || j == nil {
		s.selection.SetDocuments()
		return root.Child(chat)
	}
	width := a.teamContentWidth(cx)
	_, height := cx.ViewportSize()
	panel := el.Div().ID("team-overview/" + j.ID).ScrollY().P(conversationGutter).Gap(16).Bg(theme.Surface)
	panel.Child(el.Div().Row().Items(el.Center).Gap(8).Child(
		el.Text("任务概览").Medium().TextSize(14).Grow().W(el.Dp(0)),
		iconAction(cx, "close-team-overview", "关闭概览", "x", func() { s.overviewOpen = false }, false),
	))
	parts := []string{cadenceLabel(*j)}
	if j.Runs > 0 {
		parts = append(parts, fmt.Sprintf("已派发 %d 轮", j.Runs))
	}
	if j.Enabled && !j.NextRun.IsZero() && j.IntervalMinutes > 0 {
		parts = append(parts, "下次执行 "+j.NextRun.Local().Format("01-02 15:04"))
	}
	_, _, _, meta := a.teamConversationInfo(j.Title)
	info := el.Div().Gap(6).Child(el.Text(j.Title).TextSize(14).Medium())
	if meta != "" {
		info.Child(el.Text(meta).TextSize(12).TextColor(theme.Muted))
	}
	panel.Child(info)
	panel.Child(el.Text(strings.Join(parts, " · ")).TextSize(12).TextColor(theme.Muted))
	for _, p := range s.livePerms {
		if p.JobID == j.ID {
			panel.Child(a.teamLivePermissionCard(cx, p))
		}
	}
	if j.Error != "" {
		panel.Child(el.Text(j.Error).TextSize(13).TextColor(accessWarningColor()))
	}
	section := func(id, label, text string) {
		if strings.TrimSpace(text) == "" {
			return
		}
		key := id + "/" + j.ID
		panel.Child(el.Div().H(el.Dp(1)).Bg(seamColor), el.Div().Gap(8).Child(
			el.Div().Row().Items(el.Center).Child(el.Text(label).TextSize(12).Medium().TextColor(theme.Muted).Grow(), a.teamCopy(cx, key, text)),
			a.teamBody(cx, key, text)))
	}
	section("request", "原始请求", j.Prompt)
	section("summary", "最新进展", j.Summary)
	if width >= 820 {
		panel.W(el.Dp(max(300, min(390, width*.32)))).HFull().NoShrink()
		return root.Child(el.Div().Row().Grow().H(el.Dp(0)).Child(chat.W(el.Dp(0)).HFull(), el.Div().W(el.Dp(1)).Bg(seamColor), s.selectableTimeline(cx, panel)))
	}
	panel.WFull().MaxH(el.Dp(min(320, height*.35))).NoShrink()
	return root.Child(s.selectableTimeline(cx, panel), el.Div().H(el.Dp(1)).Bg(seamColor), chat)
}

func (a *app) teamJobPage(cx *el.Context) el.Element {
	s := &a.team
	for _, j := range s.snapshot.Jobs {
		if j.ID != s.jobID {
			continue
		}
		memberName := a.teamJobMember(j)
		parts := []string{memberName}
		for _, part := range []string{a.teamWorkspaceName(j.WorkspaceID), j.Harness, j.Model, cadenceLabel(j)} {
			if part != "" {
				parts = append(parts, part)
			}
		}
		titleRow := el.Div().Row().WFull().Items(el.Center).Gap(10).Child(
			uiassets.TeamAvatar(cx, memberName, 34),
			el.Text(j.Title).TextSize(20).Medium().Grow().W(el.Dp(0)).MaxLines(2),
			teamStatusPill(teamStatus(j), teamStatusTone(j)),
		)
		if j.TaskID != "" || j.RunID != "" {
			titleRow.Child(teamActionBtn("查看对话", func() { a.openTeamJob(j) }, false).Render(cx))
			if teamrun.IsSession(j.TaskID) && domain.CanCancel(j.Status) {
				titleRow.Child(a.teamCancelButton(cx, j.ID, j.TaskID, nil))
			}
		}
		headerBlock := el.Div().WFull().Gap(6).Child(titleRow)
		if len(parts) > 0 {
			headerBlock.Child(el.Text(strings.Join(parts, " · ")).TextSize(12.5).TextColor(theme.Muted))
		}

		reqCard := cardRing(cardBorderColor, 12, teamCard().Px(16).Py(14).Gap(8).Child(
			el.Div().Row().Items(el.Center).Gap(6).Child(
				el.Text("原始请求").TextSize(12).Medium().TextColor(theme.Muted).Grow().W(el.Dp(0)),
				a.teamCopy(cx, "request/"+j.ID, j.Prompt),
			),
			a.teamBody(cx, "request/"+j.ID, j.Prompt),
		))

		body := el.Div().WFull().MaxW(el.Dp(860)).Gap(16).Child(
			headerBlock,
			el.Div().WFull().H(el.Dp(1)).Bg(seamColor),
			reqCard,
		)
		if banner := a.teamSettingsErrorBanner(); banner != nil {
			body.Child(banner)
		}
		if j.Error != "" {
			body.Child(el.Div().WFull().Px(14).Py(10).Rounded(10).
				Bg(teamTintedBg(accessWarningColor(), 18)).
				Border(1, mixColor(accessWarningColor(), seamColor, 0.45)).
				Child(el.Text(j.Error).TextSize(13).TextColor(accessWarningColor()).LineHeight(1.45)))
		}
		if s.history.runID == j.RunID && j.RunID != "" {
			if s.history.err != "" {
				body.Child(el.Div().WFull().Px(14).Py(10).Rounded(10).
					Bg(teamTintedBg(accessWarningColor(), 18)).
					Border(1, mixColor(accessWarningColor(), seamColor, 0.45)).
					Child(el.Text(s.history.err).TextSize(13).TextColor(accessWarningColor()).LineHeight(1.45)))
			}
			for _, item := range s.history.items {
				if item.Text != j.Summary {
					body.Child(a.teamFeedRow(cx, item))
				}
			}
		}
		if j.Summary != "" {
			body.Child(el.Div().WFull().Gap(8).Pt(4).Child(
				el.Div().Row().Items(el.Center).Gap(6).Child(
					el.Text("最新进展").TextSize(12).Medium().TextColor(theme.Muted),
					a.teamCopy(cx, "summary/"+j.ID, j.Summary),
				),
				a.teamBody(cx, "summary/"+j.ID, j.Summary),
			))
		}
		for _, item := range s.snapshot.Feed {
			if (item.JobID == j.ID || j.TaskID != "" && item.TaskID == j.TaskID) && item.Text != j.Summary {
				body.Child(a.teamFeedRow(cx, item))
			}
		}
		for _, p := range s.livePerms {
			if p.JobID == j.ID {
				body.Child(a.teamLivePermissionCard(cx, p))
			}
		}
		timeline := el.Div().ID("team-task/" + j.ID).Grow().H(el.Dp(0)).ScrollY().Items(el.Center).P(24).Child(body)
		root := el.Div().Grow().H(el.Dp(0)).Child(s.selectableTimeline(cx, timeline))
		if teamrun.IsSession(j.RunID) {
			var waiting []teamrun.Turn
			if s.history.runID == j.RunID {
				waiting = s.history.waiting
			}
			if j.Status == "running" || j.Status == "completed" || j.Status == "paused" || j.Status == "queued" && len(waiting) > 0 {
				root.Child(a.teamFollowUp(cx, j.RunID, waiting))
			} else if len(waiting) > 0 {
				root.Child(el.Div().NoShrink().Items(el.Center).Px(24).Pb(14).Child(a.teamPendingTray(cx, j.RunID, waiting)))
			}
		}
		return root
	}
	return el.Div().P(24).Child(el.Text("该任务已移除"))
}

func (a *app) teamFollowUp(cx *el.Context, runID string, waiting []teamrun.Turn) el.Element {
	if a.team.threads == nil {
		a.team.threads = map[string]*teamThread{}
	}
	t := a.team.threads[runID]
	if t == nil {
		t = &teamThread{}
		a.team.threads[runID] = t
	}
	send := func() {
		draft := t.draft
		if t.sending || strings.TrimSpace(draft) == "" {
			return
		}
		t.sending = true
		t.err = ""
		post := a.postUpdate
		if post == nil {
			post = core.Update
		}
		go func() {
			err := a.backend.service.SubmitTeamMessage(a.ctx, runID, draft)
			post(func() {
				if a.closed {
					return
				}
				t.sending = false
				if err == nil {
					if t.draft == draft {
						t.draft = ""
					}
				}
				if err != nil {
					t.err = err.Error()
				}
				if c := a.team.detail; c != nil && c.runID == runID {
					if a.team.log.reading {
						a.team.log.refreshPending = true
					} else {
						a.pollTeamConversation()
					}
				}
				if a.teamHome() && a.team.view == "job" && a.team.detail == nil && a.team.history.runID == runID {
					a.loadTeamHistory(true)
				}
				a.loadTeam()
			})
		}()
	}
	input := messageInput(cx, "team-follow/"+runID, "追加指令", "继续这项任务…", 1, 6, send, nil).Bind(&t.draft).WFull()
	btn := sendButton(cx, "team-follow-send", "发送", send, t.sending, t.sending || strings.TrimSpace(t.draft) == "")
	box := messageBox("team-follow-composer").Child(messageEditor(cx, input).WFull())
	controls := el.Div().WFull().Row().Items(el.Center).Gap(8)
	c := a.team.detail
	showAccess := c != nil && c.runID == runID && a.team.log.sandbox != ""
	if showAccess && a.team.log.sandboxFixed {
		value := a.team.log.sandbox
		controls.Child(accessValue(cx, value, uiText(accessui.For(value).Label)+" · 已固定"))
	} else if showAccess {
		if t.access == nil {
			t.access = newAccessSelect().OnChange(func(value string) {
				jobID := a.team.log.jobID
				a.teamAction(func(ctx context.Context) error {
					return a.backend.service.SetTeamSandbox(ctx, jobID, runID, value)
				}, func() {
					if current := a.team.detail; current != nil && current.runID == runID {
						a.team.log.sandbox = value
						a.team.log.refreshPending = a.team.log.reading
						a.pollTeamConversation()
					}
				})
			})
		}
		if t.access.Value() != a.team.log.sandbox {
			t.access.SetValue(a.team.log.sandbox)
		}
		running := a.team.log.status == "running"
		t.access.SetDisabled(a.team.busy || a.team.log.status == "cancelling" || running && a.team.log.sandbox == "full")
		controls.Child(el.Div().Row().NoShrink().W(el.Dp(148)).Child(t.access.Render(cx)))
	}
	box.Child(controls.Child(el.Div().Grow(), btn))
	var above []el.Element
	if t.err != "" {
		above = append(above, el.Text(t.err).TextSize(12).TextColor(accessWarningColor()).Pb(6))
	}
	if c := a.team.detail; c != nil && c.runID == runID && c.team.pending != nil {
		above = append(above, c.pendingInstructionList(cx))
	} else if len(waiting) > 0 {
		above = append(above, a.teamPendingTray(cx, runID, waiting))
	}
	return teamInputWrap(box, above...)
}

func (a *app) teamPendingTray(cx *el.Context, runID string, waiting []teamrun.Turn) el.Element {
	list := pendingMessageList()
	for i, turn := range waiting {
		if i > 0 {
			list.Child(el.Div().H(el.Dp(1)).WFull().Bg(seamColor))
		}
		id := fmt.Sprintf("team/%s/%d/%d", runID, turn.At.UnixNano(), i)
		list.Child(a.pendingMessageRow(cx, id, turn.Instruction, turn.Attachments, nil))
	}
	return pendingMessageTray(cx, list, len(waiting))
}

// Keep team history and the pending queue separate from the workbench.
type teamHistory struct {
	runID, status, err string
	version            uint64
	reading            bool
	items              []domain.FeedItem
	waiting            []teamrun.Turn
}

func teamRunMessages(detail desktopservice.RunDetail) []domain.FeedItem {
	var items []domain.FeedItem
	for _, ins := range detail.Instructions {
		if ins.Content != "" {
			items = append(items, domain.FeedItem{ID: "instruction/" + ins.ID, Kind: "owner", Text: ins.Content, At: ins.CreatedAt})
		}
	}
	for _, step := range detail.StepRuns {
		if step.Summary == "" {
			continue
		}
		sender := step.StepID
		for _, node := range detail.Workflow.Steps {
			if node.ID == step.StepID && node.Name != "" {
				sender = node.Name
				break
			}
		}
		items = append(items, domain.FeedItem{ID: "step/" + step.ID, Kind: "result", From: sender, Text: step.Summary, At: step.FinishedAt})
	}
	slices.SortStableFunc(items, func(a, b domain.FeedItem) int { return a.At.Compare(b.At) })
	return items
}

func (a *app) loadTeamHistory(force bool) {
	s := &a.team
	for _, job := range s.snapshot.Jobs {
		if job.ID != s.jobID {
			continue
		}
		runID := job.RunID
		status := job.Status + "/" + job.LastActivityAt.Format(time.RFC3339Nano)
		if !force && s.history.runID == runID {
			if s.history.reading || !teamrun.IsSession(runID) && s.history.status == status {
				return
			}
		}
		version := s.history.version + 1
		if s.history.runID != runID {
			s.history = teamHistory{runID: runID}
		}
		s.history.version = version
		s.history.status = status
		if runID == "" {
			return
		}
		s.history.reading = true
		go func() {
			var items []domain.FeedItem
			var waiting []teamrun.Turn
			var err error
			if teamrun.IsSession(runID) {
				items, waiting, err = a.backend.service.TeamHistory(runID)
			} else {
				var detail desktopservice.RunDetail
				detail, err = a.backend.service.ArchivedTeamConversation(a.ctx, job.TaskID)
				items = teamRunMessages(detail)
			}
			apply := func() bool {
				if a.closed || s.history.version != version {
					return false
				}
				s.history.reading = false
				msg := ""
				if err != nil {
					msg = "无法读取执行记录：" + err.Error()
				}
				if s.history.err == msg && reflect.DeepEqual(s.history.waiting, waiting) && slices.EqualFunc(s.history.items, items, func(a, b domain.FeedItem) bool {
					return a.ID == b.ID && a.Text == b.Text && a.From == b.From && a.At.Equal(b.At)
				}) {
					return false
				}
				s.history.waiting = waiting
				s.history.items = items
				s.pruneTeamDocs(s.snapshot)
				s.history.err = msg
				return a.teamHome() && s.view == "job" && s.detail == nil && s.jobID == job.ID
			}
			if a.postUpdate != nil {
				a.postUpdate(func() { apply() })
			} else {
				core.UpdateIf(apply)
			}
		}()
		return
	}
}

func (s *teamState) pruneTeamDocs(snapshot domain.State) {
	if len(s.docs) == 0 && len(s.copyActions) == 0 {
		return
	}
	live := make(map[string]bool, len(snapshot.Feed))
	for _, item := range snapshot.Feed {
		live[item.ID] = true
	}
	for _, item := range s.history.items {
		live[item.ID] = true
	}
	live["summary/"+s.jobID] = true
	live["request/"+s.jobID] = true
	for id := range s.copyActions {
		if !live[id] {
			delete(s.copyActions, id)
		}
	}
	for id := range s.docs {
		if !live[id] {
			delete(s.docs, id)
			delete(s.views, id)
		}
	}
}
