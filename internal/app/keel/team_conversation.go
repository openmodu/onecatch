package keeldesktop

import (
	"fmt"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamrun"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

// The renderer gets its own documents and scroller, with no workbench subscriptions.
func (a *app) openTeamTask(id string) {
	a.closeTeamTask()
	c := newConversation(a.ctx, a.backend)
	a.team.detail = c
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

func (a *app) teamConversation(cx *el.Context) el.Element {
	c := a.team.detail
	root := el.Div().Grow().H(el.Dp(0))
	if teamrun.IsSession(c.taskID) {
		log := &a.team.log
		if c.loading {
			return root.Child(el.Text("正在读取团队对话…").TextColor(theme.Muted))
		}
		if log.err != "" {
			root.Child(el.Text(log.err).TextColor(accessWarningColor()))
		}
		if log.title == "" {
			return root
		}
		root.Child(el.Text(log.title+" · "+teamStatus(team.Job{Status: log.status})).Medium().MaxLines(1).Px(24).Py(8), c.errorBanner(cx), c.conversationScroll(cx))
		if _, items := c.activeRunSteps(); len(items) > 0 {
			root.Child(el.Div().WFull().Center().Px(24).Pt(6).Child(el.Div().WFull().MaxW(el.Dp(860)).Child(c.liveStepsDock(cx))))
		}
		if log.status == "failed" {
			root.Child(el.Text(log.summary).MaxLines(4).TextColor(accessWarningColor()).Px(24))
		}
		if log.status == "ready" || log.status == "queued" {
			root.Child(el.Text("等待团队调度，开始执行后会自动显示对话。").TextColor(theme.Muted).Px(24).Py(8))
		}
		if log.status == "ready" {
			return root
		}
		return root.Child(a.teamFollowUp(cx, c.runID))
	}
	if c.task != nil {
		root.Child(el.Text(c.task.Title).Medium().MaxLines(1).Px(24).Py(8))
	}
	if c.errorText != "" {
		root.Child(c.errorBanner(cx))
	}
	if c.loading {
		return root.Child(el.Div().Grow().Center().Child(el.Text("正在读取对话…").TextColor(theme.Muted)))
	}
	if c.detail == nil {
		return root
	}
	root.Child(c.conversationScroll(cx))
	return root.Child(el.Text("旧版团队会话 · 只读").TextColor(theme.Muted).Px(24).Py(8))
}

type teamLog struct {
	offset, seq                 int64
	title, status, summary, err string
	reading                     bool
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
			changed = changed || l.err != "" || session.Status != l.status || l.summary != session.Summary
			l.err, l.title, l.status, l.summary, l.offset = "", session.Title, session.Status, session.Summary, next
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
