package keeldesktop

import (
	"bytes"
	"embed"
	"fmt"
	"image/png"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/markdown"
	"github.com/dyike/keel/ui/theme"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	desktopservice "github.com/openmodu/onecatch/internal/service/desktop"
	"github.com/openmodu/onecatch/internal/service/teamrun"
)

// Rendered at 3x from huacnlee/noop app/avatars.ts. See assets/noop/LICENSE.
//
//go:embed assets/noop/*.png
var teamFaces embed.FS

var teamPortraits = sync.OnceValue(func() map[string]*kit.ImageView {
	faces := map[string]*kit.ImageView{}
	for name, id := range map[string]string{"协调员": "kai", "幕僚长": "hermes", "研究员": "scribe", "审查员": "sentinel", "工程师": "argus", "团队助手": "ferris"} {
		data, _ := teamFaces.ReadFile("assets/noop/" + id + ".png")
		if img, err := png.Decode(bytes.NewReader(data)); err == nil {
			faces[name] = kit.Image(img, name).Size(32, 32).Rounded(16)
		}
	}
	return faces
})

func teamSenderBadge(cx *el.Context, name string, assistant bool) el.Element {
	if name == "" && assistant {
		name = "团队助手"
	}
	if img := teamPortraits()[name]; img != nil {
		return el.Div().Size(el.Dp(32)).NoShrink().Child(img.Render(cx))
	}
	initial := "团"
	for _, r := range name {
		initial = string(r)
		break
	}
	return el.Div().Size(el.Dp(32)).NoShrink().Rounded(16).Center().Bg(teamTintedBg(theme.Info, 30)).Child(el.Text(initial).TextSize(14).Medium())
}

func teamInputBar(id string) *el.DivEl {
	return messageBox(id).Row().MaxW(el.Dp(860)).Items(el.Center).Gap(6).Px(10).Py(6).Rounded(15).Bg(theme.Surface)
}
func teamInputWrap(box el.Element) el.Element {
	framed := el.Div().WFull().MaxW(el.Dp(860)).P(1).Rounded(16).Bg(cardBorderColor).Shadow(theme.ElevationSm).Child(box)
	return el.Div().NoShrink().Items(el.Center).Px(24).Pt(6).Pb(14).Child(framed)
}

// Keep team documents separate from workbench selection, links and image state.
func (a *app) teamBody(cx *el.Context, id, text string) el.Element {
	if id == "" {
		return el.Text(text).TextSize(15).LineHeight(1.55)
	}
	if a.team.docs == nil {
		a.team.docs = map[string]*markdown.Doc{}
	}
	doc := syncMessageDocument(a.team.docs, id, text, func(doc *markdown.Doc) {
		doc.Plugins(userMessageMarkdownPlugin())
		doc.OnLink(func(raw string) {
			if _, local, err := conversationLinkTarget(raw); err == nil && !local {
				a.openConversationLink(raw)
			}
		})
	})
	if a.team.view == "channel" || a.team.view == "job" {
		a.team.selectable = append(a.team.selectable, doc)
	}
	return renderConversationDocument(cx, doc)
}

func (s *teamState) selectableTimeline(cx *el.Context, timeline *el.DivEl) el.Element {
	s.selection.SetDocuments(s.selectable...)
	return s.selection.Decorate(cx, timeline)
}

func (a *app) teamMemoryPage(cx *el.Context) el.Element {
	return el.Div().ID("team-memory").Grow().H(el.Dp(0)).ScrollY().P(24).Gap(20).Child(a.teamSettingsMemoryListContent(cx), a.teamSettingsMemorySyncContent(cx))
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

func (a *app) teamPendingPage(cx *el.Context) el.Element {
	s := &a.team
	body := el.Div().ID("team-pending/" + s.focusID).Grow().H(el.Dp(0)).ScrollY().P(24).Gap(12)
	if banner := a.teamSettingsErrorBanner(); banner != nil {
		body.Child(banner)
	}
	for _, p := range s.livePerms {
		if s.focusID == "perm/"+p.RunID+"/"+p.RequestID {
			return body.Child(a.teamLivePermissionCard(cx, p))
		}
	}
	for _, d := range s.snapshot.Decisions {
		if s.focusID == "decision/"+d.ID && !d.Applied && !d.Closed {
			return body.Child(a.teamDecisionCard(cx, d))
		}
	}
	for _, j := range s.snapshot.Jobs {
		if s.focusID == "proposal/"+j.ID && j.Status == "proposed" {
			return body.Child(a.teamProposalCard(cx, j))
		}
	}
	return body.Child(el.Text("这项请求已处理").TextColor(theme.Muted))
}

type teamThread struct {
	draft, err string
	sending    bool
}

func (a *app) teamJobPage(cx *el.Context) el.Element {
	s := &a.team
	for _, j := range s.snapshot.Jobs {
		if j.ID != s.jobID {
			continue
		}
		head := el.Div().Row().Items(el.Center).Gap(8).Child(teamStatusPill(teamStatus(j), teamStatusTone(j)), el.Text(j.ID).TextSize(12).TextColor(theme.Muted).Grow().W(el.Dp(0)).MaxLines(1))
		if j.TaskID != "" {
			head.Child(teamActionBtn("完整对话", func() { a.openTeamTask(j.TaskID) }, false).Render(cx))
		}
		var parts []string
		for _, m := range s.snapshot.Members {
			if m.ID == j.MemberID {
				parts = append(parts, m.Name)
				break
			}
		}
		for _, part := range []string{a.teamWorkspaceName(j.WorkspaceID), j.Harness, j.Model, cadenceLabel(j)} {
			if part != "" {
				parts = append(parts, part)
			}
		}
		body := el.Div().WFull().MaxW(el.Dp(860)).Gap(12).Child(head, el.Text(j.Title).TextSize(19).Medium(), el.Text(strings.Join(parts, " · ")).TextSize(13).TextColor(theme.Muted), el.Div().Row().Items(el.Center).Gap(6).Pt(8).Child(el.Text("原始请求").TextSize(12).Medium().TextColor(theme.Muted), a.teamCopy(cx, "request/"+j.ID, j.Prompt)), a.teamBody(cx, "request/"+j.ID, j.Prompt))
		if banner := a.teamSettingsErrorBanner(); banner != nil {
			body.Child(banner)
		}
		if j.Error != "" {
			body.Child(el.Text(j.Error).TextColor(accessWarningColor()))
		}
		if s.history.runID == j.RunID && j.RunID != "" {
			if s.history.err != "" {
				body.Child(el.Text(s.history.err).TextColor(accessWarningColor()))
			}
			for _, item := range s.history.items {
				if item.Text != j.Summary {
					body.Child(a.teamFeedRow(cx, item))
				}
			}
		}
		if j.Summary != "" {
			body.Child(el.Div().Row().Items(el.Center).Gap(6).Pt(8).Child(el.Text("最新进展").TextSize(12).Medium().TextColor(theme.Muted), a.teamCopy(cx, "summary/"+j.ID, j.Summary)), a.teamBody(cx, "summary/"+j.ID, j.Summary))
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
		if teamrun.IsSession(j.RunID) && (j.Status == "running" || j.Status == "completed" || j.Status == "paused") {
			root.Child(a.teamFollowUp(cx, j.RunID))
		}
		return root
	}
	return el.Div().P(24).Child(el.Text("该任务已移除"))
}

func (a *app) teamFollowUp(cx *el.Context, runID string) el.Element {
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
		go func() {
			err := a.backend.service.SubmitTeamMessage(a.ctx, runID, draft)
			core.Update(func() {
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
				a.pollTeamConversation()
				if a.teamHome() && a.team.view == "job" && a.team.history.runID == runID {
					a.loadTeamHistory(true)
				}
				a.loadTeam()
			})
		}()
	}
	input := messageInput("team-follow/"+runID, "追加指令", "继续这项任务…", 1, 6, send, nil).Bind(&t.draft).WFull()
	btn := sendButton(cx, "team-follow-send", "发送", send, t.sending, t.sending || strings.TrimSpace(t.draft) == "")
	wrap := el.Div().NoShrink()
	if t.err != "" {
		wrap.Child(el.Text(t.err).TextSize(12).TextColor(accessWarningColor()).Px(24))
	}
	return wrap.Child(teamInputWrap(teamInputBar("team-follow-composer").Pl(14).Child(messageEditor(cx, input).Grow().W(el.Dp(0)), btn)))
}

// Read execution details only on navigation, submission, or a change to the
// selected execution. Never install these results into the workbench.
type teamHistory struct {
	runID, status, err string
	version            uint64
	items              []domain.FeedItem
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
		if !force && s.history.runID == runID && s.history.status == status {
			return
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
		go func() {
			var items []domain.FeedItem
			var err error
			if teamrun.IsSession(runID) {
				items, err = a.backend.service.TeamHistory(runID)
			} else {
				var detail desktopservice.RunDetail
				detail, err = a.backend.service.ArchivedTeamConversation(a.ctx, job.TaskID)
				items = teamRunMessages(detail)
			}
			core.UpdateIf(func() bool {
				if a.closed || s.history.version != version {
					return false
				}
				msg := ""
				if err != nil {
					msg = "无法读取执行记录：" + err.Error()
				}
				if s.history.err == msg && slices.EqualFunc(s.history.items, items, func(a, b domain.FeedItem) bool {
					return a.ID == b.ID && a.Text == b.Text && a.From == b.From && a.At.Equal(b.At)
				}) {
					return false
				}
				s.history.items = items
				s.pruneTeamDocs(s.snapshot)
				s.history.err = msg
				return a.teamHome() && s.view == "job" && s.jobID == job.ID
			})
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
		}
	}
}
