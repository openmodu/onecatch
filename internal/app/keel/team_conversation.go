package keeldesktop

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/domain/workflows"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

// Open the transcript over the current page. A job without a session is
// the only case that needs a stand-alone overview.
func (a *app) openTeamJob(j team.Job) {
	s := &a.team
	target := j.TaskID
	if target == "" {
		target = j.RunID
	}
	if target != "" {
		a.openTeamTask(target)
		return
	}
	if s.view != "job" {
		s.jobOrigin = s.view
	}
	s.jobID = j.ID
	a.selectTeamPage("job")
}

func (a *app) backFromTeamJob() {
	s := &a.team
	a.closeTeamTask()
	if s.view == "job" {
		s.view, s.jobOrigin = s.jobOrigin, ""
		if s.view == "" {
			s.view = "channel"
		}
	}
}

func (s *teamState) conversationJob() *team.Job {
	if s.detail == nil || s.detail.taskID == "" {
		return nil
	}
	for i := range s.snapshot.Jobs {
		j := &s.snapshot.Jobs[i]
		if j.TaskID == s.detail.taskID || j.RunID == s.detail.taskID {
			return j
		}
	}
	return nil
}

// The renderer gets its own documents and scroller, with no workbench subscriptions.
func (a *app) openTeamTask(id string) {
	a.ui.SidebarPeek = false
	a.ui.SidebarPeekBlocked = true
	if a.team.detail != nil && a.team.detail.taskID == id {
		return
	}
	a.closeTeamTask()
	if a.team.threads == nil {
		a.team.threads = map[string]*teamThread{}
	}
	if teamrun.IsSession(id) && a.team.threads[id] == nil {
		a.team.threads[id] = &teamThread{}
	}
	c := newConversation(a.ctx, a.backend)
	c.taskID, c.loading = id, true
	a.team.detail = c
	if j := a.team.conversationJob(); j != nil {
		a.team.jobID = j.ID
	}
	c.team.snapshot.Members = a.team.snapshot.Members
	c.ui.Preferences.ChatFontSize = a.ui.Preferences.ChatFontSize
	c.postUpdate = a.postUpdate
	c.openURL = a.openURL
	c.workspaces = a.workspaces
	c.settings = a.settings
	a.team.log = teamLog{}
	if teamrun.IsSession(id) {
		c.runID = id
		c.team.pending = &teamPendingList{refresh: a.pollTeamConversation}
		a.pollTeamConversation()
		return
	}
	// Legacy sessions are available as read-only archives.
	go func() {
		detail, err := c.backend.service.ArchivedTeamConversation(c.ctx, id)
		core.Update(func() {
			if c.closed {
				return
			}
			c.loading = false
			if err != nil {
				c.fail(err)
				return
			}
			c.task, c.workspaceID, c.runID = &detail.Task, detail.Task.WorkspaceID, detail.Run.ID
			c.detail = &detail
			c.transcript.detail(detail)
			c.syncMessages()
			c.scroller.ScrollToEnd()
		})
	}()
}

func (a *app) closeTeamTask() {
	a.team.overviewOpen = false
	if c := a.team.detail; c != nil {
		if !c.loading && a.team.log.status != "ready" && a.team.history.runID == c.runID && teamrun.IsSession(c.runID) {
			// Carry the latest queue into the overview even if an earlier
			// history read is still in flight.
			a.team.history.version++
			a.team.history.reading = false
			a.team.history.waiting = a.team.log.waiting
		}
		a.team.detail = nil
		c.closed = true
		c.cancel()
		a.team.log = teamLog{}
	}
}

func (a *app) teamSession() bool { return teamrun.IsSession(a.taskID) }

func (a *app) teamConversationInfo(fallback string) (title, member, status, metadata string) {
	c, log := a.team.detail, &a.team.log
	title, member = fallback, "团队助手"
	if j := a.team.conversationJob(); j != nil {
		title = j.Title
		member = a.teamJobMember(*j)
	}
	var meta []string
	if teamrun.IsSession(c.taskID) && log.title != "" {
		title, status = log.title, log.status
		meta = append(meta, member)
		for _, v := range []string{log.harness, log.model, a.teamWorkspaceName(log.workspaceID)} {
			if v != "" {
				meta = append(meta, v)
			}
		}
		switch log.sandbox {
		case "read-only":
			meta = append(meta, "只读")
		case "workspace-write":
			meta = append(meta, "工作区读写")
		case "full", "danger-full-access":
			meta = append(meta, "完全访问")
		}
	} else if c.task != nil {
		title = c.task.Title
		meta = append(meta, "只读存档")
		if c.workspaceID != "" {
			meta = append(meta, a.teamWorkspaceName(c.workspaceID))
		}
	}
	return title, member, status, strings.Join(meta, " · ")
}

// Keep the caption on the native title-bar centerline, including when the
// sidebar is collapsed. The overview also shows the unabridged metadata.
func (a *app) teamConversationHeader(cx *el.Context, title string) el.Element {
	title, member, status, meta := a.teamConversationInfo(title)
	width := a.teamContentWidth(cx)
	row := el.Div().Row().Items(el.Center).Gap(10)
	if width >= 540 {
		row.Child(uiassets.TeamAvatar(cx, member, 26))
	}
	row.Child(el.Text(title).TextSize(14).Medium().MaxLines(1))
	if status != "" {
		job := team.Job{Status: status}
		fg := theme.PrimaryText
		if teamNeedsAttention(job) {
			fg = accessWarningColor()
		}
		row.Child(el.Div().Row().NoShrink().Items(el.Center).Gap(5).Child(
			teamDot(fg), el.Text(teamStatus(job)).TextSize(12).Medium().TextColor(fg).MaxLines(1)))
	}
	if width >= 760 && meta != "" {
		row.Child(el.Div().W(el.Dp(1)).H(el.Dp(12)).Bg(seamColor),
			el.Text(meta).TextSize(12).TextColor(theme.Muted).MaxLines(1))
	}
	return row
}

func (a *app) teamJobMember(j team.Job) string {
	for _, m := range a.team.snapshot.Members {
		if j.MemberID != "" && m.ID == j.MemberID && m.Name != "" {
			return m.Name
		}
	}
	if j.Kind == "briefing" {
		return "幕僚长"
	}
	if j.MemberID != "" {
		return j.MemberID
	}
	return "协调员"
}

func teamDesktopAlertBanner(cx *el.Context, iconName, text string) el.Element {
	return el.Div().NoShrink().WFull().Items(el.Center).Px(24).Py(6).Child(
		el.Div().WFull().MaxW(el.Dp(860)).Row().Items(el.Start).Gap(8).Px(14).Py(10).Rounded(10).
			Bg(teamTintedBg(accessWarningColor(), 18)).
			Border(1, mixColor(accessWarningColor(), seamColor, 0.45)).
			Child(
				el.Div().Pt(1).NoShrink().Child(uiassets.Lucide(cx, iconName, 15, accessWarningColor())),
				el.Text(text).TextSize(13).TextColor(accessWarningColor()).LineHeight(1.45).MaxLines(4).Grow().W(el.Dp(0)),
			),
	)
}

func teamDesktopInfoBanner(cx *el.Context, iconName, text string, actions ...el.Element) el.Element {
	return el.Div().NoShrink().WFull().Items(el.Center).Px(24).Py(6).Child(
		el.Div().WFull().MaxW(el.Dp(860)).Row().Items(el.Center).Gap(8).Px(14).Py(9).Rounded(10).
			Bg(theme.Subtle).Border(1, seamColor).
			Child(
				uiassets.Lucide(cx, iconName, 14, theme.Muted),
				el.Text(text).TextSize(12.5).TextColor(theme.Muted).Grow().W(el.Dp(0)),
			).Child(actions...),
	)
}

func (a *app) teamDshRetryBanner(cx *el.Context) el.Element {
	c, attempt := a.team.detail, a.team.log.attempt
	id := c.runID
	retry := teamActionBtn("重试原消息", func() {
		a.teamAction(func(ctx context.Context) error {
			return a.backend.service.RetryTeamDsh(ctx, id, attempt)
		}, func() {
			if a.team.detail == c {
				a.team.log.refreshPending = a.team.log.reading
				a.pollTeamConversation()
			}
		})
	}, false).Loading(a.team.busy).Render(cx)
	return teamDesktopInfoBanner(cx, "clock", "上次恢复 DSH 会话时被占用，消息未发送。请确认其他窗口已释放该会话，再重试。", retry)
}

func (a *app) teamConversation(cx *el.Context) el.Element {
	c := a.team.detail
	root := el.Div().Grow().H(el.Dp(0))
	if teamrun.IsSession(c.taskID) {
		log := &a.team.log
		if c.loading {
			return root.Child(el.Div().Grow().Center().Gap(8).Child(
				uiassets.Lucide(cx, "message-square", 20, theme.Muted),
				el.Text("正在读取团队对话…").TextSize(13).TextColor(theme.Muted),
			))
		}
		if log.err != "" {
			root.Child(teamDesktopAlertBanner(cx, "triangle-alert", log.err))
		}
		if a.team.err != "" {
			root.Child(teamDesktopAlertBanner(cx, "triangle-alert", a.team.err))
		}
		if log.title == "" {
			return root
		}
		root.Child(c.errorBanner(cx), c.conversationScroll(cx))
		if _, items := c.activeRunSteps(); len(items) > 0 {
			root.Child(el.Div().WFull().Center().Px(24).Pt(6).Child(el.Div().WFull().MaxW(el.Dp(860)).Child(c.liveStepsDock(cx))))
		}
		switch {
		case log.canRetryDsh:
			root.Child(a.teamDshRetryBanner(cx))
		case log.dshWaiting:
			root.Child(teamDesktopInfoBanner(cx, "clock", log.summary))
		case log.status == "failed" && strings.TrimSpace(log.summary) != "":
			root.Child(teamDesktopAlertBanner(cx, "triangle-alert", formatTeamDisplayText(log.summary)))
		case log.status == "ready" || log.status == "queued":
			root.Child(teamDesktopInfoBanner(cx, "clock", "等待团队调度，开始执行后会自动显示对话。"))
		}
		if log.status == "ready" {
			return root
		}
		if c.team.pending != nil {
			return root.Child(c.pendingInstructionList(cx), a.teamFollowUp(cx, c.runID, nil))
		}
		return root.Child(a.teamFollowUp(cx, c.runID, log.waiting))
	}
	if c.errorText != "" {
		root.Child(c.errorBanner(cx))
	}
	if c.loading {
		return root.Child(el.Div().Grow().Center().Gap(8).Child(
			uiassets.Lucide(cx, "message-square", 20, theme.Muted),
			el.Text("正在读取对话…").TextSize(13).TextColor(theme.Muted),
		))
	}
	if c.detail == nil {
		return root
	}
	root.Child(c.conversationScroll(cx))
	return root.Child(teamDesktopInfoBanner(cx, "history", "旧版团队会话 · 只读"))
}

// Only the child conversation owns this list. Keep it separate from the
// workbench run detail and refresh it even when no log entries were appended.
type teamPendingList struct {
	items   []workflows.Instruction
	refresh func()
}

func (p *teamPendingList) sync(s teamrun.Session) bool {
	var items []workflows.Instruction
	for i, turn := range s.Pending {
		if id := s.PendingID(i); id != "" {
			items = append(items, workflows.Instruction{
				ID: id, Content: turn.Instruction, Attachments: turn.Attachments,
				CreatedAt: turn.At, Status: workflows.InstructionPending,
			})
		}
	}
	if reflect.DeepEqual(p.items, items) {
		return false
	}
	p.items = items
	return true
}

type teamLog struct {
	jobID                                string
	attempt                              int
	offset, seq                          int64
	title, status, summary, err          string
	workspaceID, harness, model, sandbox string
	sandboxFixed                         bool
	reading, refreshPending              bool
	canRetryDsh, dshWaiting              bool
	waiting                              []teamrun.Turn
}

// Consume only complete, newly appended events. The daemon may own the agent.
func (a *app) pollTeamConversation() {
	c := a.team.detail
	if c == nil || !teamrun.IsSession(c.taskID) || a.team.log.reading {
		return
	}
	a.team.log.reading = true
	offset, id := a.team.log.offset, c.taskID
	go func() {
		session, records, next, err := c.backend.service.TeamSession(id, offset)
		apply := func() bool {
			if c.closed || a.team.detail != c {
				return false
			}
			l := &a.team.log
			l.reading = false
			if l.refreshPending {
				// A send completed during this read. Discard the stale snapshot
				// and re-read from the same offset, including all unread records.
				l.refreshPending = false
				a.pollTeamConversation()
				return false
			}
			changed := c.loading
			c.loading = false
			if err != nil {
				changed = changed || l.err != err.Error()
				l.err = err.Error()
				return changed
			}
			// Enqueueing a follow-up changes the session before it writes any records.
			waiting := session.WaitingTurns()
			if !reflect.DeepEqual(l.waiting, waiting) {
				l.waiting = waiting
				changed = true
			}
			changed = changed || l.err != "" || session.Status != l.status || l.summary != session.Summary || l.workspaceID != session.WorkspaceID || l.harness != session.Harness || l.model != session.Model || l.sandbox != session.Sandbox || l.attempt != session.Attempt
			fixed := teamrun.SandboxFixed(session.Policy, session.Delivery)
			changed = changed || l.sandboxFixed != fixed
			l.sandboxFixed = fixed
			changed = c.team.pending.sync(session) || changed
			canRetry, waitingDsh := session.CanRetryDsh(), session.Status == "queued" && session.DshResume != nil
			changed = changed || l.canRetryDsh != canRetry || l.dshWaiting != waitingDsh
			l.canRetryDsh, l.dshWaiting = canRetry, waitingDsh
			l.jobID, l.attempt = session.JobID, session.Attempt
			c.team.activeStep = ""
			if session.Status == "running" {
				c.team.activeStep = fmt.Sprintf("%s-%d", id, session.Attempt)
			}
			l.err, l.title, l.status, l.summary, l.offset = "", session.Title, session.Status, session.Summary, next
			l.workspaceID, l.harness, l.model, l.sandbox = session.WorkspaceID, session.Harness, session.Model, session.Sandbox
			for _, r := range records {
				l.seq++
				e := r.Event
				step := fmt.Sprintf("%s-%d", id, r.Turn)
				c.transcript.merge(entry{key: eventKey(step, e.StreamID, l.seq, e.Kind), step: step, stream: e.StreamID, seq: l.seq, kind: e.Kind, text: e.Text, at: e.At, revision: uint64(l.seq), streaming: e.Phase != "" && e.Phase != agentrun.StreamEnd, failed: e.Failed, user: r.Owner, permission: e.Permission, question: e.UserInput, answer: e.UserInputResponse, changes: e.FileChanges}, e.Phase == agentrun.StreamDelta)
			}
			if len(records) > 0 {
				c.syncMessages()
				if offset == 0 {
					c.scroller.ScrollToEnd()
				}
				return true
			}
			return changed
		}
		if c.postUpdate != nil {
			c.postUpdate(func() { apply() })
		} else {
			core.UpdateIf(apply)
		}
	}()
}
