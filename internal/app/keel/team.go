package keeldesktop

import (
	"context"
	"fmt"
	"image/color"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/openmodu/onecatch/internal/service/teamengine"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/markdown"
	"github.com/dyike/keel/ui/theme"
	uiassets "github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/app/teamui"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

type teamState struct {
	topicHistory          teamui.TopicHistory
	console               teamui.Console
	media                 teamui.Media
	openMedia             func(string)
	stream                teamui.Subscription
	reload                bool
	lastRefresh           time.Time
	chatImages            map[string][]string
	draftTopic            string
	drafts                map[string]string
	pendingTopic          string
	activeStep            string
	log                   teamLog
	selection             markdown.SelectionGroup
	selectable            []*markdown.Doc
	copyActions           copyActions
	routines              map[string]*routineControls
	routineList           []teamengine.Routine
	routineLoading        bool
	routineError          string
	menu                  *kit.PopoverView
	jobID, focusID        string
	hideQueue, hideRecent bool
	pendingExpanded       bool
	jobOrigin             string
	overviewOpen          bool
	threads               map[string]*teamThread
	history               teamHistory
	scrollVersion         int
	docs                  map[string]*markdown.Doc
	views                 map[string]*conversationDocView
	manage                teamManagement
	member                *kit.SelectView
	loadErr               string
	snapshot              domain.State

	err                           string
	loading, busy, chatting, form bool
	detail                        *app
	view                          string
	topicSlug                     string
	title, prompt, filter         string
	chatDraft, chatReplyTo        string
	chatDocument                  el.InputDocument
	workspace                     *kit.SelectView
}

func teamSelect(value string, options ...kit.SelectOption) *kit.SelectView {
	v := kit.Select("").Appearance(false).Size(32)
	v.SetEntries(options...)
	v.SetValue(value)
	return v
}

func teamCard() *el.DivEl {
	return el.Div().Rounded(12).Bg(theme.Surface).Shadow(theme.ElevationSm)
}

func teamFieldBox(child el.Element) el.Element {
	return el.Div().H(el.Dp(34)).Justify(el.Center).Bg(theme.Subtle).Border(1, seamColor).Rounded(8).Px(6).Child(child)
}

func teamSegmentedBar() *el.DivEl {
	return el.Div().Row().Items(el.Center).Gap(2).P(3).Rounded(9).Bg(theme.Subtle).NoShrink()
}

func teamSegmentedTab(cx *el.Context, id, label string, selected bool, onClick func()) el.Element {
	fg, bg := theme.Muted, color.NRGBA{}
	if selected {
		fg, bg = theme.Text, theme.Surface
	}
	btn := el.Div().ID(id).Role("button").Name(uiText(label)).Selected(selected).Focusable(true).CursorPointer().
		Px(10).H(el.Dp(26)).Rounded(6).Bg(bg).Center().NoShrink().
		OnClick(onClick).
		Hover(func(s *el.Style) {
			if !selected {
				s.Bg(theme.SubtleHover)
			}
		}).FocusStyle(neutralFocus).
		Child(el.Text(uiText(label)).TextSize(12).Medium().TextColor(fg).MaxLines(1))
	return btn
}

func teamCadenceLabel(minutes int) string {
	switch minutes {
	case 0:
		return "执行一次"
	case 60:
		return "每小时"
	case 360:
		return "每 6 小时"
	case 1440:
		return "每天"
	case 10080:
		return "每周"
	default:
		if minutes%1440 == 0 {
			return fmt.Sprintf("每 %d 天", minutes/1440)
		}
		if minutes%60 == 0 {
			return fmt.Sprintf("每 %d 小时", minutes/60)
		}
		return fmt.Sprintf("每 %d 分钟", minutes)
	}
}

func teamTintedBg(tint color.NRGBA, alpha uint8) color.NRGBA {
	c := tint
	c.A = alpha
	return c
}

func teamStatusTone(j domain.Job) string {
	if teamNeedsAttention(j) {
		return "warn"
	}
	if teamActiveJob(j) || j.Status == "scheduled" {
		return "info"
	}
	if j.Status == "completed" {
		return "ok"
	}
	return "muted"
}

func teamStatusPill(label, tone string) el.Element {
	bg, fg := theme.Subtle, theme.Muted
	switch tone {
	case "warn":
		bg = teamTintedBg(accessWarningColor(), 24)
		fg = accessWarningColor()
	case "info":
		bg = teamTintedBg(theme.Info, 24)
		fg = theme.Info
	case "ok":
		bg = teamTintedBg(theme.Info, 18)
		fg = theme.Text
	}
	return el.Div().NoShrink().Px(8).Py(3).Rounded(6).Bg(bg).Child(
		el.Text(uiText(label)).TextSize(11).Medium().TextColor(fg).MaxLines(1),
	)
}

func teamActionBtn(label string, action func(), primary bool) *kit.ButtonView {
	variant := kit.ButtonSecondary
	if primary {
		variant = kit.ButtonPrimary
	}
	return button(label, action, variant).Compact(true).Size(28)
}

func teamPageHeader(title, subtitle string, dotColor *color.NRGBA, actions ...el.Element) el.Element {
	left := el.Div().Grow().W(el.Dp(0)).Gap(4).Child(
		el.Text(uiText(title)).TextSize(20).Medium(),
	)
	if subtitle != "" || dotColor != nil {
		subRow := el.Div().Row().Items(el.Center).Gap(6)
		if dotColor != nil {
			subRow.Child(el.Div().NoShrink().Size(el.Dp(7)).Rounded(4).Bg(*dotColor))
		}
		if subtitle != "" {
			subRow.Child(el.Text(subtitle).TextSize(12).TextColor(theme.Muted))
		}
		left.Child(subRow)
	}
	row := el.Div().WFull().MaxW(el.Dp(860)).Row().Wrap().Items(el.Center).Gap(8).Child(left)
	row.Child(actions...)
	return el.Div().NoShrink().WFull().Items(el.Center).Px(24).Pt(16).Pb(12).Child(
		row,
		el.Div().WFull().MaxW(el.Dp(860)).H(el.Dp(1)).Mt(12).Bg(seamColor),
	)
}

func (a *app) teamHeaderTitle() string {
	if a.team.detail != nil {
		return "完整对话"
	}
	switch a.team.view {
	case "console":
		return teamui.Title
	case "settings":
		return "团队设置"
	case "job":
		return "任务详情"
	case "pending":
		return "待你决定"
	case "briefing":
		return "简报"
	case "tasks":
		return "任务"
	case "routine":
		return "例行任务"
	case "topic":
		if name := a.teamChannelName(a.team.topicSlug); name != "" {
			return "# " + name
		}
		return "工作主题"
	default:
		return "主会话"
	}
}

func (a *app) initTeamUI() {
	a.team.snapshot.Engine = domain.HubEngine
	a.team.view = "channel"

	a.team.member = teamSelect("lead")
	a.team.workspace = teamSelect("").Hint("选择项目").RenderValue(func(cx *el.Context, entries []kit.SelectOption) el.Element {
		return el.Div().Row().Items(el.Center).Gap(6).H(el.Dp(24)).Child(
			uiassets.Lucide(cx, "folder", 15, theme.Muted),
			el.Text(entries[0].Label).TextSize(13).TextColor(theme.Text).MaxLines(1),
		)
	})
	a.loadTeam()
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-ticker.C:
				core.UpdateIf(func() bool {
					if !a.closed && a.teamWatching() && (!a.team.stream.Live || time.Since(a.team.lastRefresh) > 30*time.Second) {
						a.loadTeam()
						a.pollTeamConversation()
					}
					return false
				})
			}
		}
	}()
}

func (a *app) teamHome() bool { return a.ui.Preferences.Mode == "team" }

func (a *app) switchMode(mode string) {
	a.closeTeamTask()
	a.ui.Preferences.Mode = mode
	if mode != "team" {
		if a.team.view == "console" {
			a.team.console.Close()
			a.team.view = "channel"
		}
		a.team.topicHistory.Close()
	}
	if !a.teamWatching() {
		a.team.stream.Stop()
	}
	if mode == "team" {
		if a.team.view == "" {
			a.team.view = "channel"
		}
		a.syncTeamPickers()
		if a.team.view == "routine" {
			a.loadRoutines()
		}
		a.loadTeam()
	}
	a.saveUIPreferences()
}

func (a *app) modeSwitcher(cx *el.Context) el.Element {
	bar := el.Div().ID("mode-switcher").WFull().Row().Items(el.Center).Gap(4).P(4).Rounded(11).Bg(theme.Subtle).NoShrink()
	for _, option := range []struct{ id, label, icon string }{{"workbench", "工作台", "monitor"}, {"team", "自主团队", "users-round"}} {
		selected := (option.id == "team") == (a.ui.Preferences.Mode == "team")
		fg := theme.Muted
		if selected {
			fg = theme.PrimaryText
		}
		segment := button(option.label, func() { a.switchMode(option.id) }, kit.ButtonGhost).ID("mode-" + option.id).Selected(selected).Compact(true).Size(34).Content(el.ViewFunc(func(cx *el.Context) el.Element {
			size, gap, labelSize := float32(16), float32(6), float32(13)
			if a.sidebarWidth(cx) < 210 {
				size, gap, labelSize = 14, 3, 12
			}
			return el.Div().Row().Gap(gap).Items(el.Center).Child(
				el.Div().NoShrink().Size(el.Dp(size)).Center().Child(uiassets.Lucide(cx, option.icon, size, fg)),
				el.Text(uiText(option.label)).TextSize(labelSize).Medium().MaxLines(1).TextColor(fg))
		})).Render(cx).(*el.DivEl).Grow().W(el.Dp(0)).Px(2).Rounded(7)
		if selected {
			segment.Bg(mixColor(theme.Primary, theme.Surface, .07)).Shadow(theme.ElevationSm)
		}
		bar.Child(segment)
	}
	return bar
}

func (a *app) loadTeam() {
	if a.closed || a.team.loading {
		a.team.reload = !a.closed
		return
	}
	a.team.loading = true
	a.team.lastRefresh = time.Now()
	go func() {
		snapshot, err := a.backend.service.TeamSnapshot(a.ctx)

		message := ""
		if err != nil {
			message = err.Error()
		}
		core.UpdateIf(func() bool {
			a.team.loading = false
			if a.closed {
				return false
			}
			changed := !reflect.DeepEqual(a.team.snapshot, snapshot) || a.team.loadErr != message
			if changed {
				a.team.pruneTeamDocs(snapshot)
			}
			if changed && a.ui.Preferences.TeamNotifications {
				if title := snapshot.NoticeSince(a.team.snapshot, time.Now()); title != "" {
					go teamSystemNotice(a.ctx, title)
				}
			}
			a.team.snapshot = snapshot
			if a.teamHome() && a.team.view == "topic" && snapshot.Connected {
				a.team.topicHistory.Load(a.team.topicSlug, snapshot.Channels, a.backend.service.TeamConsole)
			}
			if a.teamWatching() && snapshot.Connected {
				a.team.stream.Start(a.ctx, a.backend.service.WatchTeam, func() {
					if a.closed || !a.teamWatching() {
						a.team.stream.Stop()
						return
					}
					a.loadTeam()
					if a.team.view == "console" {
						a.team.console.Changed()
					}
					if a.team.log.reading {
						a.team.log.refreshPending = true
					} else {
						a.pollTeamConversation()
					}
				})
			} else {
				a.team.stream.Stop()
			}
			if a.team.reload {
				a.team.reload = false
				a.loadTeam()
			}
			// Team turns can be enqueued without changing the job snapshot.
			if a.teamHome() && a.team.view == "job" && a.team.detail == nil {
				a.loadTeamHistory(false)
			}

			a.team.loadErr = message
			return changed && (a.teamHome() || (a.settingsPanel != nil && isTeamSettingsSection(a.settingsPanel.section)))
		})
	}()
}

func (a *app) teamAction(action func(context.Context) error, onSuccess ...func()) {
	if a.team.busy {
		return
	}
	a.team.busy = true
	go func() {
		err := action(a.ctx)
		core.Update(func() {
			if a.closed {
				return
			}
			a.team.busy = false
			if err != nil {
				a.team.err = err.Error()
			} else {
				a.team.err = ""
				for _, done := range onSuccess {
					done()
				}
			}
			a.loadTeam()
		})
	}()
}

func (a *app) sendTeamChat() {
	if a.team.chatting {
		return
	}
	text := strings.TrimSpace(a.team.chatDraft)
	images := slices.Clone(a.team.chatImages[a.team.draftTopic])
	if text == "" && len(images) > 0 {
		text = "请查看附件"
	}
	if text == "" {
		return
	}
	slug := ""
	if a.team.view == "topic" {
		slug = a.team.topicSlug
	}
	a.team.pendingTopic = slug
	replyTo := a.team.chatReplyTo
	a.team.chatting = true
	a.team.scrollVersion++
	a.team.err = ""
	a.team.chatDraft = ""
	_ = a.team.chatDocument.SetText("")
	// Optimistically echo the owner's message so it stays visible while the brain responds.
	a.team.snapshot.Feed = append(a.team.snapshot.Feed, domain.FeedItem{
		ID: fmt.Sprintf("pending_%d", time.Now().UnixNano()), Topic: slug, Channels: domain.BrainRequest{ChannelSlug: slug}.Channels(),
		Kind: "owner",
		From: "owner",
		Text: text,
		Read: true,
		At:   time.Now().UTC(),
	})
	go func() {
		_, err := a.backend.service.TeamChat(a.ctx, domain.BrainRequest{Images: images,
			ChannelSlug: slug, ReplyTo: replyTo,
			Text: text,
		})
		core.Update(func() {
			if a.closed {
				return
			}
			a.team.chatting = false
			if err == nil {
				delete(a.team.chatImages, slug)
			}
			if err == nil && a.team.draftTopic == slug && a.team.chatReplyTo == replyTo {
				a.team.chatReplyTo = ""
			}
			if err != nil {
				a.team.err = err.Error()
				if a.team.draftTopic != slug {
					if a.team.drafts[slug] == "" {
						a.team.drafts[slug] = text
					}
				} else if a.team.chatDraft == "" {
					a.team.chatDraft = text
				}
			}
			a.loadTeam()
		})
	}()
}

func (a *app) syncTeamPickers() {
	var members []kit.SelectOption
	for _, m := range a.team.snapshot.Members {
		if m.Enabled {
			members = append(members, kit.SelectOption{Value: m.ID, Label: m.Name})
		}
	}
	a.team.member.SetEntries(members...)
	if a.team.member.Value() == "" {
		a.team.member.SetValue("lead")
	}
	ws := []kit.SelectOption{}
	for _, w := range a.workspaces {
		if !w.Hidden && w.RemoteFS == nil {
			ws = append(ws, kit.SelectOption{Value: w.ID, Label: w.Name})
		}
	}
	ws = append(ws, kit.SelectOption{Value: domain.GeneralWorkspace, Label: "团队级 · 独立目录"})
	a.team.workspace.SetEntries(ws...)
	if a.team.workspace.Value() == "" && len(ws) > 0 {
		a.team.workspace.SetValue(ws[0].Value)
	}
}
func (a *app) createTeamGoal() {
	if a.team.busy {
		return
	}
	j := domain.Job{MemberID: a.team.member.Value(), Title: a.team.title, Prompt: a.team.prompt, WorkspaceID: a.team.workspace.Value()}
	a.team.busy = true
	go func() {
		_, err := a.backend.service.CreateTeamGoal(a.ctx, j)
		core.Update(func() {
			if a.closed {
				return
			}
			a.team.busy = false
			if err != nil {
				a.team.err = err.Error()
				return
			}
			a.team.err = ""

			a.team.title = ""
			a.team.prompt = ""

			a.team.form = false
			a.loadTeam()
		})
	}()
}

func teamNeedsAttention(j domain.Job) bool {
	return j.Status == "proposed" || j.Error != "" || j.Status == "input" || j.Status == "paused" || j.Status == "failed" || j.Status == "attention"
}

func teamActiveJob(j domain.Job) bool {
	return j.Status == "blocked" || j.Status == "delegated" || j.Status == "running" || j.Status == "cancelling" || j.Status == "queued" || j.Status == "waiting" || j.Status == "dispatching"
}

func (a *app) teamCancelButton(cx *el.Context, jobID, taskID string, attempt *int) el.Element {
	if attempt == nil {
		for _, j := range a.team.snapshot.Jobs {
			if j.ID == jobID {
				n := j.Runs
				attempt = &n
				break
			}
		}
	}
	buttons := el.Div().Row().Items(el.Center).Gap(4)
	if domain.IsHubTask(taskID) {
		buttons.Child(teamActionBtn("标记完成", func() {
			a.confirmation.ConfirmDanger("将 "+taskID+" 标记完成？", teamui.FinishNotice, "标记完成", func() {
				a.teamAction(func(ctx context.Context) error {
					return a.backend.service.CloseTeamJob(ctx, jobID, taskID, attempt, true)
				}, a.pollTeamConversation)
			})
		}, false).Loading(a.team.busy).Render(cx))
	}
	return buttons.Child(teamActionBtn("取消任务", func() {
		a.teamAction(func(ctx context.Context) error {
			return a.backend.service.CancelTeamJob(ctx, jobID, taskID, attempt)
		}, a.pollTeamConversation)
	}, false).Loading(a.team.busy).Render(cx))
}

func teamStatus(j domain.Job) string {
	switch j.Status {
	case "archived":
		return "已归档"
	case "proposed":
		return "等待批准"
	case "rejected":
		return "已拒绝"
	case "delegated":
		return "等待子任务"
	case "blocked":
		return "等待设备"
	case "waiting":
		return "等待 CI"
	case "scheduled":
		if !j.Enabled {
			return "已停用"
		}
		return "待执行"
	case "dispatching":
		return "正在派发"
	case "attention":
		return "需要处理"
	case "input":
		return "等待回答"
	case "paused":
		return "等待介入"
	case "completed":
		return "已完成"
	case "queued":
		return "排队中"
	case "ready":
		return "准备就绪"
	case "running":
		return "执行中"
	case "cancelling":
		return "取消中"
	case "failed":
		return "执行失败"
	case "cancelled":
		return "已取消"
	}
	if !j.Enabled {
		return "已停用"
	}
	return j.Status
}

func (a *app) teamCounts() (active, attention, openDecisions, routine int) {
	for _, j := range a.team.snapshot.Jobs {
		if j.JudgeDecisionID != "" {
			continue
		}
		if teamActiveJob(j) {
			active++
		}
		if teamNeedsAttention(j) {
			attention++
		}
		if j.IntervalMinutes > 0 {
			routine++
		}
	}
	for _, d := range a.team.snapshot.Decisions {
		if !d.Applied && !d.Closed {
			openDecisions++
		}
	}
	return active, attention, openDecisions, routine
}

func (a *app) teamUnreadCount(channelSlug string) int {
	n := 0
	for _, item := range a.team.snapshot.Feed {
		if item.Read || item.Kind == "owner" {
			continue
		}
		if channelSlug == "" || slices.Contains(item.Channels, channelSlug) {
			n++
		}
	}
	return n
}

func (a *app) teamBriefingCount() int {
	n := 0
	for _, item := range a.team.snapshot.Feed {
		if item.Brief != nil && !item.Read {
			n++
		}
	}
	for _, d := range a.team.snapshot.Decisions {
		if !d.Applied && !d.Closed {
			n++
		}
	}
	return n
}

func (a *app) teamWorkspaceName(id string) string {
	if domain.TeamWide(id) {
		return "团队级"
	}
	for _, w := range a.workspaces {
		if w.ID == id {
			return w.Name
		}
	}
	return id
}

func (a *app) teamChannelName(slug string) string {
	for _, ch := range a.team.snapshot.Channels {
		if ch.Slug == slug {
			return ch.Name
		}
	}
	return slug
}

func (a *app) teamPage(cx *el.Context) el.Element {
	a.team.switchChatDraft()
	clear(a.team.selectable)
	a.team.selectable = a.team.selectable[:0]
	if a.team.detail != nil {
		return a.teamConversationPage(cx)
	}
	if a.team.view != "channel" && a.team.view != "job" {
		a.team.selection.SetDocuments()
	}
	if a.team.view == "" {
		a.team.view = "channel"
	}
	switch a.team.view {
	case "console":
		return a.team.console.Render(cx, 20)
	case "job":
		return a.teamJobPage(cx)
	case "pending":
		return a.teamPendingPage(cx)
	case "tasks":
		return a.teamTasksPage(cx)
	case "routine":
		return a.teamRoutinesPage(cx)
	case "briefing":
		return a.teamBriefingPage(cx)
	case "topic":
		return a.teamTopicPage(cx)
	default:
		return a.teamChannelPage(cx)
	}
}

// teamChannelPage is the default Team Hub-style main channel: quiet timeline of
// owner messages, brain replies, embedded one-tap decision cards, and outcomes.
func (a *app) teamChannelPage(cx *el.Context) el.Element {
	s := &a.team
	if s.snapshot.Engine == domain.HubEngine && !s.snapshot.Connected {
		return el.Div().Grow().ScrollY().Items(el.Center).P(24).Child(el.Div().WFull().MaxW(el.Dp(680)).Gap(14).Child(el.Text("启动自主团队").TextSize(20).Medium(), a.teamServiceSettings(cx)))
	}
	bottomInset := a.teamComposerHeight
	if bottomInset <= 0 {
		bottomInset = 88
	}
	stream := el.Div().WFull().MaxW(el.Dp(860)).Gap(18).Pt(16).Pb(bottomInset + 16)
	if s.loadErr != "" {
		stream.Child(el.Text(s.loadErr).TextSize(13).TextColor(accessWarningColor()))
	}
	if s.err != "" {
		stream.Child(el.Div().ID("team-error").P(12).Rounded(10).Bg(teamTintedBg(accessWarningColor(), 20)).Border(1, mixColor(accessWarningColor(), seamColor, 0.4)).Child(el.Text(s.err).TextColor(accessWarningColor()).TextSize(13)))
	}

	requests := a.teamRequests()
	root := el.Div().Grow().H(el.Dp(0))
	open := make(map[string]bool, len(requests))
	if len(requests) > 0 {
		root.Child(a.teamRequestBar(cx, requests))
		for _, req := range requests {
			open[req.id] = true
		}
	} else {
		s.pendingExpanded = false
	}
	feed := s.snapshot.MainFeed()
	for _, item := range feed {
		if item.Kind == "decision" && open["decision/"+item.DecisionID] {
			continue
		}
		stream.Child(a.teamFeedRow(cx, item))
	}
	if s.chatting {
		stream.Child(a.teamFeedRow(cx, domain.FeedItem{Kind: "notice", Text: "正在思考…"}))
	}
	if len(feed) == 0 && len(requests) == 0 && !s.chatting {
		stream.Child(a.teamChannelEmptyState(cx))
	}
	timeline := el.Div().ID("team-channel-feed").Grow().H(el.Dp(0)).ScrollY().StickToBottom().ScrollToEndOn(s.scrollVersion).Px(24).Child(el.Div().WFull().Items(el.Center).Child(stream))
	composerOverlay := el.Div().ID("team-composer-dock").Absolute().Left(0).Right(14).Bottom(0).Bg(theme.Bg).
		Decorate(func(gtx core.C, draw func()) {
			if gtx.Enabled() {
				scale := gtx.Metric.PxPerDp
				if scale <= 0 {
					scale = 1
				}
				if h := float32(gtx.Constraints.Max.Y) / scale; h > 0 {
					a.teamComposerHeight = h
				}
			}
			draw()
		}).Child(a.teamChatComposer(cx))
	return root.Child(s.selectableTimeline(cx, timeline), composerOverlay)
}

// teamLiveWorkSection shows currently scheduled, running, waiting, or failing
// jobs right inside the main channel so the owner immediately sees the team
// working instead of staring at an empty timeline.
func (a *app) teamLiveWorkSection(cx *el.Context) el.Element {
	var live []domain.Job
	for _, j := range a.team.snapshot.Jobs {
		if j.JudgeDecisionID != "" {
			continue
		}
		if j.Status == "scheduled" || teamActiveJob(j) || j.Status == "attention" || j.Status == "failed" {
			live = append(live, j)
		}
	}
	if len(live) == 0 {
		return nil
	}
	box := el.Div().ID("team-live-work").Gap(8).Child(
		el.Div().Row().Items(el.Center).Gap(6).Child(
			uiassets.Lucide(cx, "zap", 13, theme.Info),
			el.Text(uiText("正在推进")).TextSize(12).Medium().TextColor(theme.Muted),
		),
	)
	for i, j := range live {
		if i >= 5 {
			break
		}
		job := j
		row := teamCard().Px(14).Py(11).Row().Items(el.Center).Gap(10).Child(
			teamStatusPill(teamStatus(job), teamStatusTone(job)),
			el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
				el.Text(job.Title).TextSize(13).Medium().MaxLines(1),
				el.Text(liveJobDetail(a.teamWorkspaceName(job.WorkspaceID), job)).TextSize(11).TextColor(theme.Muted).MaxLines(1),
			),
		)
		if job.TaskID != "" {
			row.Child(teamActionBtn("查看实况", func() { a.openTeamTask(job.TaskID) }, false).Render(cx))
		}
		box.Child(row)
	}
	return box
}

func liveJobDetail(workspaceName string, j domain.Job) string {
	if strings.TrimSpace(j.Error) != "" {
		return workspaceName + " · " + j.Error
	}
	if strings.TrimSpace(j.Summary) != "" {
		return workspaceName + " · " + j.Summary
	}
	if j.Status == "scheduled" {
		return workspaceName + " · 即将派发"
	}
	return workspaceName
}

// teamBriefingPage is Team Hub's high-signal Briefing view: only owner-requested
// conclusions, open decisions, and agent-flagged blockers/milestones/risks.
func (a *app) teamBriefingPage(cx *el.Context) el.Element {
	s := &a.team
	header := teamPageHeader(
		"简报",
		"只收拢你亲自交代的结论、待处理决定，以及成员主动标记的重点事项。",
		nil,
		teamActionBtn("全部已读", func() {
			a.teamAction(func(ctx context.Context) error { return a.backend.service.MarkTeamFeedRead(ctx, "") })
		}, false).Loading(s.busy).Render(cx),
	)
	stream := el.Div().WFull().MaxW(el.Dp(860)).Gap(14).Pt(6).Pb(24)
	if attentionBox := a.teamAttentionSection(cx, ""); attentionBox != nil {
		stream.Child(attentionBox)
	}
	if activeBox := a.teamLiveWorkSection(cx); activeBox != nil {
		stream.Child(activeBox)
	}
	shown := 0
	for i := len(s.snapshot.Feed) - 1; i >= 0; i-- {
		item := s.snapshot.Feed[i]
		if item.Brief == nil || item.Kind == "decision" {
			continue
		}
		shown++
		stream.Child(a.teamFeedRow(cx, item))
	}
	if shown == 0 {
		stream.Child(teamCard().P(24).Gap(8).Child(
			el.Div().Row().Items(el.Center).Gap(8).Child(
				el.Div().Size(el.Dp(28)).Rounded(8).Bg(theme.Subtle).Center().Child(uiassets.Lucide(cx, "circle-check", 15, theme.Muted)),
				el.Text("此刻很安静，没有需要阅读的新简报").TextSize(15).Medium(),
			),
			el.Text("在「主会话」交代目标或等待例行任务回报重点事项，结果会自动汇总到这里。").TextSize(13).TextColor(theme.Muted).LineHeight(1.5),
		))
	}
	return el.Div().Grow().H(el.Dp(0)).Child(
		header,
		el.Div().ID("team-page").Grow().H(el.Dp(0)).ScrollY().Px(24).Child(el.Div().WFull().Items(el.Center).Child(stream)),
	)
}

// teamTopicPage renders one Team Hub-style Work Channel (topic view, not repo view).
func (a *app) teamTopicPage(cx *el.Context) el.Element {
	s := &a.team
	var current *domain.Channel
	for i := range s.snapshot.Channels {
		if s.snapshot.Channels[i].Slug == s.topicSlug {
			current = &s.snapshot.Channels[i]
			break
		}
	}
	if current == nil {
		s.view = "channel"
		return a.teamChannelPage(cx)
	}
	ch := *current
	archiveLabel := "归档主题"
	if ch.Archived {
		archiveLabel = "恢复主题"
	}
	sub := ch.Goal
	if sub == "" {
		sub = "在本主题交办任务、查看进展和回答决定"
	}
	if ch.Idle(time.Now()) {
		sub += " · 已静默超过 7 天"
	}
	archiveButton := button(archiveLabel, func() {
		next := !ch.Archived
		a.teamAction(func(ctx context.Context) error { return a.backend.service.ArchiveTeamChannel(ctx, ch.Slug, next) }, func() {
			if next {
				s.view = "channel"
			}
		})
	}, kit.ButtonGhost)
	title := "# " + ch.Name
	header := teamPageHeader(
		title,
		sub,
		nil,
		teamActionBtn("本主题已读", func() {
			a.teamAction(func(ctx context.Context) error { return a.backend.service.MarkTeamFeedRead(ctx, ch.Slug) })
		}, false).Render(cx),
		archiveButton.Compact(true).Size(28).Render(cx),
	)
	stream := el.Div().WFull().MaxW(el.Dp(860)).Gap(14).Pt(6).Pb(24)
	if banner := a.teamSettingsErrorBanner(); banner != nil {
		stream.Child(banner)
	}
	if attentionBox := a.teamAttentionSection(cx, ch.Slug); attentionBox != nil {
		stream.Child(attentionBox)
	}
	count := 0
	items := s.topicHistory.Feed(ch.Slug, s.snapshot.Feed)
	for i := len(items) - 1; i >= 0; i-- {
		item := items[i]
		count++
		stream.Child(a.teamFeedRow(cx, item))
	}
	for _, j := range s.snapshot.Jobs {
		if slices.Contains(j.Channels, ch.Slug) {
			count++
			stream.Child(a.teamJobCard(cx, j))
		}
	}
	if count == 0 {
		hint := "在下方输入目标，团队会在这个主题里跟进。"
		stream.Child(teamCard().P(24).Gap(6).Child(
			el.Text("该主题下暂无记录").TextSize(15).Medium(),
			el.Text(hint).TextSize(13).TextColor(theme.Muted).LineHeight(1.5),
		))
	}
	root := el.Div().Grow().H(el.Dp(0)).Child(
		header,
		el.Div().ID("team-topic/"+ch.Slug).Grow().H(el.Dp(0)).ScrollY().Px(24).Child(el.Div().WFull().Items(el.Center).Child(stream)),
	)
	if !ch.Archived {
		root.Child(a.teamChatComposer(cx))
	}
	return root
}

func (a *app) teamAttentionSection(cx *el.Context, topicSlug string) el.Element {
	s := &a.team
	jobInTopic := func(jobID string) bool {
		if topicSlug == "" {
			return true
		}
		for _, j := range s.snapshot.Jobs {
			if j.ID == jobID {
				return slices.Contains(j.Channels, topicSlug)
			}
		}
		return false
	}
	var openList []domain.Decision
	for i := len(s.snapshot.Decisions) - 1; i >= 0; i-- {
		d := s.snapshot.Decisions[i]
		if !d.Applied && !d.Closed && (jobInTopic(d.JobID) || d.Kind == domain.HubEngine && slices.ContainsFunc(s.snapshot.Feed, func(item domain.FeedItem) bool {
			return item.DecisionID == d.ID && slices.Contains(item.Channels, topicSlug)
		})) {
			openList = append(openList, d)
		}
	}
	if len(openList) == 0 {
		return nil
	}
	attentionBox := el.Div().Gap(10).Child(
		el.Div().Row().Items(el.Center).Gap(6).Child(
			uiassets.Lucide(cx, "triangle-alert", 13, accessWarningColor()),
			el.Text(uiText("需要你决定")).TextSize(12).Medium().TextColor(accessWarningColor()),
		),
	)
	for _, d := range openList {
		attentionBox.Child(a.teamDecisionCard(cx, d))
	}
	return attentionBox
}

func (a *app) teamChannelEmptyState(cx *el.Context) el.Element {
	prompts := []string{
		"让幕僚长巡检一下，给我列接下来最值得做的事项",
		"现在有哪些任务在推进？",
		"记住当前重心：本周先把团队模式打磨顺手",
	}
	chips := el.Div().Gap(8)
	for _, sample := range prompts {
		text := sample
		chipBtn := button(text, func() {
			a.team.chatDraft = text
			_ = a.team.chatDocument.SetText(text)
			cx.Focus("team-chat-input")
		}, kit.ButtonGhost).Compact(true).Size(36).Content(el.ViewFunc(func(cx *el.Context) el.Element {
			return el.Div().WFull().Row().Items(el.Center).Gap(8).Child(
				uiassets.Lucide(cx, "arrow-right", 14, theme.Muted),
				el.Text(text).TextSize(13).TextColor(theme.Text).Grow().W(el.Dp(0)).MaxLines(1),
			)
		})).Render(cx)
		if box, ok := chipBtn.(*el.DivEl); ok {
			box.WFull().Px(12).Rounded(10).Justify(el.Start)
		}
		chips.Child(chipBtn)
	}
	return el.Div().P(14).Gap(14).Child(
		el.Div().Row().Items(el.Center).Gap(10).Child(
			el.Div().Size(el.Dp(32)).Rounded(9).Bg(theme.Surface).Border(1, seamColor).Center().Child(
				uiassets.Lucide(cx, "sparkles", 16, theme.Info),
			),
			el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
				el.Text(uiText("直接告诉团队你想推进什么")).TextSize(16).Medium(),
				el.Text(uiText("不用填复杂表单。交代任务、询问进度、调整例行频率，或直接回复 A / B 处理待决策事项。")).TextSize(12).TextColor(theme.Muted).LineHeight(1.45),
			),
		),
		chips,
	)
}

func (a *app) teamFeedRow(cx *el.Context, item domain.FeedItem) el.Element {
	row := a.teamFeedContent(cx, item)
	if len(item.Attachments) == 0 {
		return row
	}
	col := el.Div().WFull().Gap(4)
	if item.Kind == "owner" {
		col.Items(el.End)
	} else {
		col.Pl(38)
	}
	return el.Div().WFull().Gap(4).Child(row, col.Child(a.teamMedia(item.Attachments)))
}
func (a *app) teamFeedContent(cx *el.Context, item domain.FeedItem) el.Element {
	ts := ""
	if !item.At.IsZero() {
		ts = item.At.Local().Format("15:04")
		if item.At.Local().Format(time.DateOnly) != time.Now().Format(time.DateOnly) {
			ts = item.At.Local().Format("01-02 15:04")
		}
	}
	switch item.Kind {
	case "owner":
		meta := el.Div().Row().Items(el.Center).Justify(el.End).Gap(5).Child(el.Text(ts).TextSize(11).TextColor(theme.Muted), a.teamCopy(cx, item.ID, item.Text))
		bubble := el.Div().MaxW(el.Dp(620)).Px(16).Py(11).Rounded(18).Bg(teamBubbleColor).Child(
			a.teamMessageBody(cx, item.ID, item.Text, true),
		)
		return el.Div().WFull().Items(el.End).Gap(4).Child(bubble, meta)

	case "decision":
		for _, d := range a.team.snapshot.Decisions {
			if d.ID == item.DecisionID {
				if !d.Applied && !d.Closed {
					if a.team.view == "topic" {
						return el.Div()
					}
					return a.teamDecisionCard(cx, d)
				}
				return a.teamAnsweredDecisionRow(cx, d, ts)
			}
		}
		return teamCard().P(14).Gap(6).Child(
			el.Text(item.Text).TextSize(13).LineHeight(1.5),
		)

	case "result":
		item.From = a.team.snapshot.FeedSender(item)
		if a.team.view == "channel" || a.team.view == "job" {
			sender := item.From
			meta := el.Div().Row().Items(el.Center).Gap(8).Child(el.Text(sender).TextSize(13).Medium(), el.Text(ts).TextSize(11).TextColor(theme.Muted), a.teamCopy(cx, item.ID, item.Text))
			if project := a.teamWorkspaceName(item.WorkspaceID); project != "" {
				meta.Child(el.Text(project).TextSize(11).TextColor(theme.Muted).MaxLines(1))
			}
			body := el.Div().Grow().W(el.Dp(0)).Gap(7).Child(meta, a.teamBody(cx, item.ID, item.Text))
			if a.team.view == "channel" && item.TaskID != "" {
				open := button("查看对话", func() {
					for _, j := range a.team.snapshot.Jobs {
						if j.TaskID == item.TaskID {
							a.openTeamJob(j)
							return
						}
					}
					a.openTeamTask(item.TaskID)
				}, kit.ButtonSecondary).Compact(true).Size(28).Content(el.ViewFunc(func(cx *el.Context) el.Element {
					return el.Div().Row().Items(el.Center).Gap(6).Child(el.Text("查看对话").TextSize(12).Medium().TextColor(theme.PrimaryText), uiassets.Lucide(cx, "chevron-right", 13, theme.PrimaryText))
				}))
				actions := el.Div().Row().Gap(8).Child(open.Render(cx).(*el.DivEl).Rounded(14).Px(12))
				if a.team.snapshot.ReplyTitle(item.TaskID) != "" {
					reply := teamActionBtn("在此追加", func() {
						a.team.chatReplyTo = item.TaskID
						cx.Focus("team-chat-input")
					}, false).Content(el.ViewFunc(func(cx *el.Context) el.Element {
						return el.Text("在此追加").TextSize(12).Medium().TextColor(theme.PrimaryText)
					}))
					actions.Child(reply.Render(cx).(*el.DivEl).Rounded(14).Px(12))
				}
				body.Child(actions)
			}
			return el.Div().Row().Items(el.Start).Gap(12).Child(teamSenderBadge(cx, sender, false), body)
		}
		metaRow := el.Div().Row().Wrap().Items(el.Center).Gap(8).Child(
			el.Text(item.From).TextSize(13).Medium(), el.Text(ts).TextSize(11).TextColor(theme.Muted), a.teamCopy(cx, item.ID, item.Text),
		)
		if wsName := a.teamWorkspaceName(item.WorkspaceID); wsName != "" {
			metaRow.Child(el.Div().Px(7).Py(2).Rounded(5).Bg(theme.Subtle).Child(
				el.Text(wsName).TextSize(11).TextColor(theme.Muted),
			))
		}
		if item.Brief != nil && item.Brief.Tag == "flag" && item.Brief.Reason != "" {
			metaRow.Child(teamStatusPill("重点 · "+item.Brief.Reason, "warn"))
		}
		for _, slug := range item.Channels {
			s := slug
			metaRow.Child(button("#"+a.teamChannelName(s), func() {
				a.selectTeamPage("topic/" + s)
			}, kit.ButtonSecondary).Compact(true).Size(24).Render(cx))
		}
		card := el.Div().Grow().W(el.Dp(0)).Gap(6).Child(metaRow, a.teamBody(cx, item.ID, item.Text))
		if item.Brief != nil && item.Brief.Why != "" {
			card.Child(el.Div().Px(10).Py(7).Rounded(8).Bg(theme.Subtle).Child(
				el.Text("标记理由：" + item.Brief.Why).TextSize(12).TextColor(theme.Muted).LineHeight(1.45),
			))
		}
		footer := el.Div().Row().Wrap().Items(el.Center).Gap(8)
		if item.TaskID != "" {
			footer.Child(teamActionBtn("查看对话", func() { a.openTeamTask(item.TaskID) }, false).Render(cx))
		}
		if item.Brief != nil && item.Brief.Tag == "flag" {
			id := item.ID
			footer.Child(
				teamActionBtn("有帮助", func() {
					a.teamAction(func(ctx context.Context) error { return a.backend.service.TeamBriefingFeedback(ctx, id, true) })
				}, false).Selected(item.Brief.Feedback == "useful").Render(cx),
				teamActionBtn("不重要", func() {
					a.teamAction(func(ctx context.Context) error { return a.backend.service.TeamBriefingFeedback(ctx, id, false) })
				}, false).Selected(item.Brief.Feedback == "noise").Render(cx),
			)
		}
		if item.TaskID != "" || (item.Brief != nil && item.Brief.Tag == "flag") {
			card.Child(footer)
		}
		return el.Div().Row().Items(el.Start).Gap(12).Child(teamSenderBadge(cx, item.From, false), card)
	default:
		sender := item.From
		if sender == "" {
			sender = "团队助手"
		}
		card := el.Div().Grow().W(el.Dp(0)).Gap(6).Child(el.Div().Row().Items(el.Center).Gap(8).Child(el.Text(sender).TextSize(13).Medium(), el.Text(ts).TextSize(11).TextColor(theme.Muted), a.teamCopy(cx, item.ID, item.Text)))
		if item.Text != "" {
			card.Child(a.teamBody(cx, item.ID, item.Text))
		}
		if len(item.Actions) > 0 {
			tags := el.Div().Row().Wrap().Gap(6)
			for _, act := range item.Actions {
				tags.Child(el.Div().Row().Items(el.Center).Gap(5).Px(9).Py(4).Rounded(6).Bg(theme.Subtle).Border(1, seamColor).Child(
					uiassets.Lucide(cx, "check", 12, theme.Info),
					el.Text(act).TextSize(11).TextColor(theme.Muted),
				))
			}
			card.Child(tags)
		}
		return el.Div().Row().Items(el.Start).Gap(12).Child(teamSenderBadge(cx, sender, true), card)
	}
}

func (a *app) teamDecisionCard(cx *el.Context, d domain.Decision) el.Element {
	m := &a.team.manage
	if m.answers == nil {
		m.answers = map[string]string{}
	}
	card := el.Div().ID("team-decision-card/" + d.ID).Bg(theme.Surface).P(16).Gap(10).Child(
		el.Div().Row().Items(el.Center).Gap(8).Child(
			el.Text(d.Question).TextSize(15).Medium().LineHeight(1.4).Grow().W(el.Dp(0)),
			teamStatusPill("团队审批", "warn"),
		),
	)
	if d.Recommendation != "" {
		card.Child(el.Text("建议：" + d.Recommendation).TextSize(12).TextColor(theme.Muted).LineHeight(1.45))
	}
	if len(d.Options) > 0 {
		optRow := el.Div().Row().Wrap().Gap(8)
		for _, option := range d.Options {
			opt := option
			isPrimary := d.Recommendation != "" && strings.EqualFold(strings.TrimSpace(opt), strings.TrimSpace(d.Recommendation))
			optRow.Child(teamActionBtn(opt, func() {
				a.teamAction(func(ctx context.Context) error {
					return a.backend.service.AnswerTeamDecision(ctx, d.ID, opt)
				})
			}, isPrimary).Loading(a.team.busy).Render(cx))
		}
		card.Child(optRow)
	}
	if d.Error != "" {
		card.Child(el.Text(d.Error).TextSize(12).TextColor(accessWarningColor()))
	}
	customRow := el.Div().Row().Items(el.Center).Gap(8).Child(
		textInput(cx, "team-decision/"+d.ID, "自定义决定", false).Value(m.answers[d.ID]).OnChange(func(value string) { m.answers[d.ID] = value }).Placeholder("或输入其他决定…").Grow().W(el.Dp(0)).Py(6),
		teamActionBtn("提交", func() {
			answer := m.answers[d.ID]
			a.teamAction(func(ctx context.Context) error {
				return a.backend.service.AnswerTeamDecision(ctx, d.ID, answer)
			}, func() {
				delete(m.answers, d.ID)
			})
		}, false).Loading(a.team.busy).Render(cx),
	)
	if d.TaskID != "" {
		customRow.Child(button("查看对话", func() { a.openTeamTask(d.TaskID) }, kit.ButtonGhost).Compact(true).Size(28).Render(cx))

	}
	card.Child(customRow)
	return cardRing(mixColor(accessWarningColor(), cardBorderColor, 0.55), 12, card)
}

func (a *app) teamAnsweredDecisionRow(cx *el.Context, d domain.Decision, ts string) el.Element {
	answer := d.Answer
	if answer == "" {
		answer = "原问题已结束"
	}
	statusText := "选择：" + answer
	row := teamCard().P(14).Gap(8).Child(
		el.Div().Row().Items(el.Center).Gap(8).Child(
			teamStatusPill("已决定", "ok"),
			el.Text(d.Question).TextSize(13).Medium().Grow().W(el.Dp(0)),
			el.Text(ts).TextSize(11).TextColor(theme.Muted),
		),
		el.Text(statusText).TextSize(13).TextColor(theme.Muted).LineHeight(1.45),
	)
	return row
}

func (a *app) teamChatComposer(cx *el.Context) el.Element {
	if a.team.chatDocument.Content().Text() != a.team.chatDraft {
		_ = a.team.chatDocument.SetText(a.team.chatDraft)
	}
	a.syncTeamPickers()
	input := messageInput(cx, "team-chat-input", "团队频道输入", "给团队下指令，或询问进度…", 1, 6, a.sendTeamChat, nil).Document(&a.team.chatDocument).OnChange(func(text string) { a.team.chatDraft = text }).WFull()
	send := sendButton(cx, "team-chat-send", "发送", a.sendTeamChat, a.team.chatting, a.team.chatting || strings.TrimSpace(a.team.chatDraft) == "" && len(a.team.chatImages[a.team.draftTopic]) == 0)
	controls := el.Div().WFull().Row().Items(el.Center).Gap(8)
	if a.team.chatReplyTo == "" {
		controls.Child(el.Text("使用团队仓库和权限设置").TextSize(12).TextColor(theme.Muted).Grow())
	} else if id := a.team.chatReplyTo; id != "" {
		title := a.team.snapshot.ReplyTitle(id)
		if title == "" {
			title = "原会话已变化"
		}
		controls.Child(el.Text("追加到 · "+title).TextSize(12).TextColor(theme.PrimaryText).MaxLines(1).Grow().W(el.Dp(0)), teamActionBtn("取消追加", func() { a.team.chatReplyTo = "" }, false).Render(cx))
	}
	slug := a.team.draftTopic
	a.teamAttachmentControls(cx, controls, "team-chat-images", len(a.team.chatImages[slug]), &a.team.chatting, func(paths []string) {
		if paths == nil {
			delete(a.team.chatImages, slug)
			return
		}
		if a.team.chatImages == nil {
			a.team.chatImages = map[string][]string{}
		}
		a.team.chatImages[slug] = append(a.team.chatImages[slug], paths...)
	})
	controls.Child(send)
	box := messageBox("team-composer").Child(messageEditor(cx, input).WFull(), controls)
	return teamInputWrap(box)
}

func (a *app) teamTasksPage(cx *el.Context) el.Element {
	s := &a.team
	pauseLabel := "暂停调度"
	if s.snapshot.Paused {
		pauseLabel = "恢复调度"
	}
	body := el.Div().WFull().MaxW(el.Dp(860)).Gap(14).Pt(16).Pb(24)

	active, attention, _, _ := a.teamCounts()
	tabs := teamSegmentedBar()
	for _, tab := range []struct{ id, label string }{
		{"", "全部"},
		{"attention", fmt.Sprintf("待处理 (%d)", attention)},
		{"active", fmt.Sprintf("推进中 (%d)", active)},
		{"completed", "已完成"},
	} {
		id := tab.id
		tabs.Child(teamSegmentedTab(cx, "team-filter/"+id, tab.label, s.filter == id, func() { s.filter = id }))
	}
	topRow := el.Div().Row().Wrap().Items(el.Center).Gap(10).Child(
		tabs,
		el.Div().Grow(),
		button(pauseLabel, func() {
			paused := !s.snapshot.Paused
			a.teamAction(func(ctx context.Context) error { return a.backend.service.PauseTeam(ctx, paused) })
		}, kit.ButtonGhost).ID("team-pause").Loading(s.busy).Compact(true).Size(28).Render(cx),
		teamActionBtn("新建目标", func() {

			a.syncTeamPickers()

			s.form = !s.form
		}, true).ID("team-new").Render(cx),
	)
	if s.snapshot.Engine == domain.HubEngine && !s.snapshot.Connected {
		body.Child(tabs, a.teamServiceSettings(cx))
	} else {
		body.Child(topRow)
	}
	if s.loadErr != "" {
		body.Child(el.Text(s.loadErr).TextSize(13).TextColor(accessWarningColor()))
	}
	if s.err != "" {
		errColor := accessWarningColor()
		body.Child(cardRing(mixColor(errColor, cardBorderColor, 0.5), 10, el.Div().ID("team-error").P(12).Bg(mixColor(errColor, theme.Surface, 0.08)).Child(el.Text(s.err).TextColor(errColor).TextSize(13))))
	}
	if s.form && (s.snapshot.Engine != domain.HubEngine || s.snapshot.Connected) {
		body.Child(a.teamForm(cx))
	}

	count := 0
	for _, j := range s.snapshot.Jobs {
		if j.JudgeDecisionID != "" {
			continue
		}
		if s.filter == "attention" && !teamNeedsAttention(j) ||
			s.filter == "active" && !teamActiveJob(j) ||
			s.filter == "completed" && j.Status != "completed" {
			continue
		}
		count++
		body.Child(a.teamJobCard(cx, j))
	}
	if count == 0 {
		emptyTitle := "这里还没有任务"
		emptyDesc := "在「主会话」直接说一句话就能让团队开始干活，或点击右上角「新建目标」。"
		body.Child(cardRing(cardBorderColor, 12, teamCard().P(24).Gap(8).Child(
			el.Text(emptyTitle).TextSize(15).Medium(),
			el.Text(emptyDesc).TextSize(13).TextColor(theme.Muted).LineHeight(1.5),
		)))
	}
	return el.Div().Grow().H(el.Dp(0)).Child(
		el.Div().ID("team-page").Grow().H(el.Dp(0)).ScrollY().Px(24).Child(el.Div().WFull().Items(el.Center).Child(body)),
	)
}

func (a *app) teamForm(cx *el.Context) el.Element {
	s := &a.team
	form := teamCard().ID("team-form").P(20).Gap(14)
	heading, saveLabel := "新建目标", "创建任务"
	form.Child(
		el.Text(heading).TextSize(16).Medium(),
		field(cx, "team-title", "目标名称", &s.title).WFull().Border(1, seamColor).ReadOnly(s.busy),
		textArea(cx, "team-prompt", "团队任务说明", &s.prompt, 3, 8).ReadOnly(s.busy).Placeholder("希望达成什么？有哪些约束和验收标准？").WFull(),
	)
	cols := 2
	if width, _ := cx.ViewportSize(); width > 0 && width < 550 {
		cols = 1
	}
	grid := el.Div().Grid(cols).Gap(12).Items(el.Stretch)
	for _, p := range []struct {
		label      string
		selectView *kit.SelectView
	}{{"项目", s.workspace}, {"负责人", s.member}} {
		p.selectView.SetDisabled(s.busy)
		grid.Child(el.Div().Gap(5).Items(el.Stretch).Child(
			el.Text(p.label).TextSize(12).TextColor(theme.Muted),
			teamFieldBox(p.selectView.Render(cx)),
		))
	}
	form.Child(
		grid,
		el.Text("由团队成员接收任务并安排执行。").TextSize(12).TextColor(theme.Muted),
		el.Div().Row().Gap(8).Child(
			teamActionBtn(saveLabel, a.createTeamGoal, true).ID("team-create").Loading(s.busy).Render(cx),
			teamActionBtn("取消", func() { s.form = false }, false).Loading(s.busy).Render(cx),
		),
	)
	return form
}

func (a *app) teamJobCard(cx *el.Context, j domain.Job) el.Element {
	card := el.Div().ID("team-job/" + j.ID).Gap(9).Py(10)
	member := a.teamJobMember(j)
	parts := []string{member}
	if j.Host != "" {
		parts = append(parts, "设备 "+j.Host)
	}
	if ws := strings.TrimSpace(a.teamWorkspaceName(j.WorkspaceID)); ws != "" {
		parts = append(parts, ws)
	}
	parts = append(parts, cadenceLabel(j))
	if j.Runs > 0 {
		parts = append(parts, fmt.Sprintf("已派发 %d 轮", j.Runs))
	}
	if j.Enabled && !j.NextRun.IsZero() && (j.Status == "scheduled" || j.Status == "completed" && j.IntervalMinutes > 0) {
		parts = append(parts, "下次执行 "+j.NextRun.Local().Format("01-02 15:04"))
	}
	card.Child(el.Div().Row().Items(el.Center).Gap(10).Child(
		uiassets.TeamAvatar(cx, member, 32),
		el.Div().Grow().W(el.Dp(0)).Gap(4).Child(
			el.Text(j.Title).TextSize(15).Medium(),
			el.Text(strings.Join(parts, " · ")).TextSize(12).TextColor(theme.Muted),
		),
		teamStatusPill(teamStatus(j), teamStatusTone(j)),
	))
	text := formatTeamDisplayText(j.Summary)
	if text == "" {
		text = strings.TrimSpace(j.Prompt)
	}
	if text != "" {
		card.Child(el.Text(text).MaxLines(3).TextSize(13).LineHeight(1.5))
	}
	if j.Error != "" {
		errColor := accessWarningColor()
		card.Child(cardRing(mixColor(errColor, cardBorderColor, 0.45), 8, el.Div().Row().Items(el.Center).Gap(7).Px(10).Py(7).Bg(mixColor(errColor, theme.Surface, 0.08)).Child(
			kit.Icon(kit.IconWarning).Color(errColor).Size(14).Render(cx),
			el.Text(j.Error).Mono().TextSize(11.5).TextColor(errColor).LineHeight(1.4).Grow().W(el.Dp(0)),
		)))
	}
	if j.ParentID != "" {
		card.Child(el.Text("子任务 · " + j.ParentID).TextSize(11).TextColor(theme.Muted))
	}
	controls := el.Div().Row().Wrap().Items(el.Center).Gap(6)
	if j.TaskID != "" || j.RunID != "" {
		label := "查看对话"
		if teamNeedsAttention(j) {
			label = "处理 / 继续"
		}
		controls.Child(teamActionBtn(label, func() { a.openTeamJob(j) }, true).Render(cx))
		controls.Child(button("任务概览", func() { a.openTeamJob(j); a.team.overviewOpen = true }, kit.ButtonGhost).Compact(true).Size(28).Render(cx))
		if isTeamConversation(j.TaskID) && domain.CanCancel(j.Status) {
			controls.Child(a.teamCancelButton(cx, j.ID, j.TaskID, nil))
		}
	} else {
		controls.Child(teamActionBtn("任务详情", func() { a.openTeamJob(j) }, false).Render(cx))
	}
	card.Child(controls)
	for _, h := range j.History {
		if h.TaskID != "" && h.TaskID != j.TaskID {
			card.Child(teamActionBtn(h.StartedAt.Local().Format("01-02 15:04"), func() { a.openTeamTask(h.TaskID) }, false).Render(cx))
		}
	}
	return el.Div().Gap(6).Child(card, el.Div().H(el.Dp(1)).Bg(seamColor))
}

func (a *app) openTeamConsole(page string) {
	a.closeSettings()
	if !a.teamHome() {
		a.switchMode("team")
	}
	a.closeTeamTask()
	a.ui.SidebarPeek = false
	a.team.view = "console"
	a.team.form = false
	var systemNotice func() bool
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		systemNotice = func() bool { return a.ui.Preferences.TeamNotifications }
	}
	a.team.console.Open(teamui.Client{
		SystemNotice: systemNotice, ToggleNotice: func() {
			a.ui.Preferences.TeamNotifications = !a.ui.Preferences.TeamNotifications
			a.saveUIPreferences()
		},
		Local:   true,
		Call:    a.backend.service.TeamConsole,
		Jobs:    func() []domain.Job { return a.team.snapshot.Jobs },
		Refresh: a.loadTeam,
		Editor: func(cx *el.Context, id, label string, draft *string) el.Element {
			return textArea(cx, id, label, draft, 2, 9).Px(12).Py(10).WFull().Bg(theme.Subtle).Rounded(9)
		},
		Password: func(cx *el.Context, id, label string, draft *string) el.Element {
			return field(cx, id, label, draft).Password().Px(12).Py(10).WFull().Bg(theme.Subtle).Rounded(9)
		},
		Media: a.openTeamMedia,
		Task: func(id string) {
			if domain.IsHubTask(id) {
				a.openTeamTask(id)
			}
		},
		Draft: func(v string) {
			a.selectTeamPage("channel")
			a.team.switchChatDraft()
			a.team.chatReplyTo = ""
			if a.team.chatDraft != "" {
				a.team.chatDraft += "\n"
			}
			a.team.chatDraft += v
		},
	}, page)
}
func (a *app) selectTeamPage(id string) {
	a.team.topicHistory.Close()
	if id == "console" || id == "prs" || id == "library" {
		if id == "console" {
			id = "home"
		}
		a.openTeamConsole(id)
		return
	}
	a.team.console.Close()
	a.team.pendingExpanded = false
	a.ui.SidebarPeek = false
	a.ui.SidebarPeekBlocked = true
	a.closeTeamTask()
	if strings.HasPrefix(id, "topic/") {
		a.team.view = "topic"
		a.team.topicSlug = strings.TrimPrefix(id, "topic/")
		a.loadTeam()
		return
	}
	switch id {
	case "project":
		a.newProject()
		return
	case "channel":
		a.team.scrollVersion++
		a.team.view = "channel"
		a.team.form = false
	case "briefing":
		a.team.view = "briefing"
		a.team.form = false
	case "tasks":
		a.team.form = false
		a.team.view = "tasks"
		a.team.filter = ""
	case "routine":
		a.team.view = "routine"
		a.team.form = false
		a.loadRoutines()
	case "settings":
		a.openSettingsSection("team-members")
		return
	case "job", "pending":
		a.team.view = id
		if id == "job" {
			a.loadTeamHistory(true)
		}
	default:
		a.team.view = "channel"
	}
	a.loadTeam()
}

func (s *teamState) switchChatDraft() {
	slug := ""
	if s.view == "topic" {
		slug = s.topicSlug
	}
	if s.draftTopic == slug {
		return
	}
	if s.drafts == nil {
		s.drafts = map[string]string{}
	}
	s.drafts[s.draftTopic] = s.chatDraft
	s.chatDraft, s.chatReplyTo, s.draftTopic = s.drafts[slug], "", slug
	delete(s.drafts, slug)
}
