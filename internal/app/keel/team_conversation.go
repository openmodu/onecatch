package keeldesktop

import (
	"fmt"
	"strings"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func (a *app) openTeamJob(j team.Job) {
	a.team.jobID = j.ID
	target := j.TaskID
	if target == "" {
		target = j.RunID
	}
	a.selectTeamPage("job")
	if target != "" {
		a.openTeamTask(target)
	}
}

// The renderer gets its own documents and scroller, with no workbench subscriptions.
func (a *app) openTeamTask(id string) {
	a.closeTeamTask()
	if a.team.threads == nil {
		a.team.threads = map[string]*teamThread{}
	}
	if teamrun.IsSession(id) && a.team.threads[id] == nil {
		a.team.threads[id] = &teamThread{}
	}
	c := newConversation(a.ctx, a.backend)
	a.team.detail = c
	c.team.snapshot.Members = a.team.snapshot.Members
	c.postUpdate = a.postUpdate
	c.openURL = a.openURL
	c.workspaces = a.workspaces
	c.settings = a.settings
	c.taskID, c.loading = id, true
	a.team.log = teamLog{}
	if teamrun.IsSession(id) {
		c.runID = id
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
	if c := a.team.detail; c != nil {
		a.team.detail = nil
		c.closed = true
		c.cancel()
		a.team.log = teamLog{}
	}
}

func (a *app) teamConversationHeader(cx *el.Context, avatar, title, status string, metaParts []string) el.Element {
	titleRow := el.Div().Row().WFull().Items(el.Center).Gap(10)
	if avatar != "" {
		titleRow.Child(uiassets.TeamAvatar(cx, avatar, 30))
	}
	titleRow.Child(
		el.Text(title).TextSize(15.5).Medium().MaxLines(1).Grow().W(el.Dp(0)),
	)
	if status != "" {
		job := team.Job{Status: status}
		titleRow.Child(teamStatusPill(teamStatus(job), teamStatusTone(job)))
	}
	if a.team.jobID != "" {
		titleRow.Child(teamActionBtn("任务概览", a.closeTeamTask, false).Render(cx))
	}
	inner := el.Div().WFull().MaxW(el.Dp(860)).Gap(4).Child(titleRow)
	if len(metaParts) > 0 {
		inner.Child(el.Text(strings.Join(metaParts, " · ")).TextSize(12).TextColor(theme.Muted).MaxLines(1))
	}
	return el.Div().NoShrink().WFull().Items(el.Center).Px(24).Pt(14).Child(
		inner,
		el.Div().WFull().MaxW(el.Dp(860)).H(el.Dp(1)).Mt(12).Bg(seamColor),
	)
}

func (a *app) teamMemberNameForTask(taskID string) string {
	for _, j := range a.team.snapshot.Jobs {
		if j.TaskID != taskID && j.RunID != taskID {
			continue
		}
		for _, m := range a.team.snapshot.Members {
			if m.ID == j.MemberID && m.Name != "" {
				return m.Name
			}
		}
		if j.Kind == "briefing" {
			return "幕僚长"
		}
		return "协调员"
	}
	return "团队助手"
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

func teamDesktopInfoBanner(cx *el.Context, iconName, text string) el.Element {
	return el.Div().NoShrink().WFull().Items(el.Center).Px(24).Py(6).Child(
		el.Div().WFull().MaxW(el.Dp(860)).Row().Items(el.Center).Gap(8).Px(14).Py(9).Rounded(10).
			Bg(theme.Subtle).Border(1, seamColor).
			Child(
				uiassets.Lucide(cx, iconName, 14, theme.Muted),
				el.Text(text).TextSize(12.5).TextColor(theme.Muted).Grow().W(el.Dp(0)),
			),
	)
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
		if log.title == "" {
			return root
		}
		memberName := a.teamMemberNameForTask(c.taskID)
		meta := []string{memberName}
		if log.workspaceID != "" {
			meta = append(meta, a.teamWorkspaceName(log.workspaceID))
		}
		if log.harness != "" {
			meta = append(meta, log.harness)
		}
		if log.model != "" {
			meta = append(meta, log.model)
		}
		if log.sandbox == "read-only" {
			meta = append(meta, "只读")
		} else if log.sandbox == "workspace-write" {
			meta = append(meta, "工作区读写")
		}
		root.Child(a.teamConversationHeader(cx, memberName, log.title, log.status, meta), c.errorBanner(cx), c.conversationScroll(cx))
		if _, items := c.activeRunSteps(); len(items) > 0 {
			root.Child(el.Div().WFull().Center().Px(24).Pt(6).Child(el.Div().WFull().MaxW(el.Dp(860)).Child(c.liveStepsDock(cx))))
		}
		if log.status == "failed" && strings.TrimSpace(log.summary) != "" {
			root.Child(teamDesktopAlertBanner(cx, "triangle-alert", formatTeamDisplayText(log.summary)))
		}
		if log.status == "ready" || log.status == "queued" {
			root.Child(teamDesktopInfoBanner(cx, "clock", "等待团队调度，开始执行后会自动显示对话。"))
		}
		if log.status == "ready" {
			return root
		}
		return root.Child(a.teamFollowUp(cx, c.runID))
	}
	if c.task != nil {
		var meta []string
		if c.workspaceID != "" {
			meta = append(meta, a.teamWorkspaceName(c.workspaceID))
		}
		root.Child(a.teamConversationHeader(cx, "团队助手", c.task.Title, "", meta))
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

type teamLog struct {
	offset, seq                                   int64
	title, status, summary, err                   string
	workspaceID, harness, model, sandbox          string
	reading                                       bool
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
			changed := c.loading
			c.loading = false
			if err != nil {
				changed = changed || l.err != err.Error()
				l.err = err.Error()
				return changed
			}
			changed = changed || l.err != "" || session.Status != l.status || l.summary != session.Summary || l.workspaceID != session.WorkspaceID || l.harness != session.Harness || l.model != session.Model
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
