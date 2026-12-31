package keeldesktop

import (
	"context"
	"fmt"
	"image/color"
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
	"github.com/openmodu/onecatch/internal/service/nooproutines"
	"github.com/openmodu/onecatch/internal/service/teamrun"
)

type teamState struct {
	activeStep                                      string
	pending                                         *teamPendingList
	log                                             teamLog
	selection                                       markdown.SelectionGroup
	selectable                                      []*markdown.Doc
	copyActions                                     copyActions
	routines                                        map[string]*routineControls
	routineList                                     []nooproutines.Rule
	routineDraft                                    *routineDraft
	routineLoading                                  bool
	routineError                                    string
	menu                                            *kit.PopoverView
	settings                                        *kit.SettingsView
	settingsTab                                     string
	jobID, focusID                                  string
	hideQueue, hideRecent                           bool
	pendingExpanded                                 bool
	expandedJobID                                   string
	jobOrigin                                       string
	overviewOpen                                    bool
	threads                                         map[string]*teamThread
	history                                         teamHistory
	scrollVersion                                   int
	docs                                            map[string]*markdown.Doc
	views                                           map[string]*conversationDocView
	manage                                          teamManagement
	member                                          *kit.SelectView
	loadErr                                         string
	snapshot                                        domain.State
	livePerms                                       []desktopservice.TeamLivePermission
	err                                             string
	loading, busy, chatting, form                   bool
	detail                                          *app
	view                                            string
	topicSlug                                       string
	title, prompt, filter                           string
	chatDraft, chatSandbox, chatWorkspaceID         string
	chatDocument                                    el.InputDocument
	unlockGate                                      map[string]bool
	workspace, workflow, harness, access, frequency *kit.SelectView
	chatWorkspacePop, chatAccessPop                 *kit.PopoverView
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

func teamAttentionCard() *el.DivEl {
	return el.Div().Rounded(12).Bg(teamTintedBg(accessWarningColor(), 10)).Shadow(theme.ElevationSm)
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
	case "settings":
		return "团队设置"
	case "memory":
		return "记忆"
	case "activity":
		return "周报与审计"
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
	a.team.view = "channel"

	a.team.unlockGate = map[string]bool{}
	a.team.member = teamSelect("workflow-default")
	a.team.workspace = teamSelect("").Hint("选择项目").RenderValue(func(cx *el.Context, entries []kit.SelectOption) el.Element {
		return el.Div().Row().Items(el.Center).Gap(6).H(el.Dp(24)).Child(
			uiassets.Lucide(cx, "folder", 15, theme.Muted),
			el.Text(entries[0].Label).TextSize(13).TextColor(theme.Text).MaxLines(1),
		)
	})
	a.team.workflow = teamSelect("team_lead").Hint("执行策略")
	a.team.harness = teamSelect("").Hint("选择 Agent")
	a.team.chatSandbox = "workspace-write"
	a.team.access = newAccessSelect()
	a.team.access.SetValue("workspace-write")
	a.team.frequency = teamSelect("0", cadenceOptions(0, true)...)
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
					if !a.closed && a.ui.Preferences.Mode == "team" {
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
		return
	}
	a.team.loading = true
	go func() {
		snapshot, err := a.backend.service.TeamSnapshot(a.ctx)
		perms, _ := a.backend.service.ListTeamLivePermissions(a.ctx)
		message := ""
		if err != nil {
			message = err.Error()
		}
		core.UpdateIf(func() bool {
			a.team.loading = false
			if a.closed {
				return false
			}
			changed := !reflect.DeepEqual(a.team.snapshot, snapshot) || !reflect.DeepEqual(a.team.livePerms, perms) || a.team.loadErr != message
			if changed {
				if a.teamHome() && a.team.view == "routine" && routineConfigFinished(a.team.snapshot.Jobs, snapshot.Jobs) {
					a.loadRoutines()
				}
				a.team.pruneTeamDocs(snapshot)
			}
			a.team.snapshot = snapshot
			// Team turns can be enqueued without changing the job snapshot.
			if a.teamHome() && a.team.view == "job" && a.team.detail == nil {
				a.loadTeamHistory(false)
			}
			a.team.livePerms = perms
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
	if text == "" {
		return
	}
	wsID := a.team.chatWorkspaceID
	if wsID != "" && !a.teamChatProjectAvailable(wsID) {
		a.team.err = "所选项目已不可用，请重新选择项目或切换到全局"
		return
	}
	sandbox := a.team.chatSandbox
	if sandbox == "" {
		sandbox = "workspace-write"
	}
	a.team.chatting = true
	a.team.scrollVersion++
	a.team.err = ""
	a.team.chatDraft = ""
	_ = a.team.chatDocument.SetText("")
	// Optimistically echo the owner's message so it stays visible while the brain responds.
	a.team.snapshot.Feed = append(a.team.snapshot.Feed, domain.FeedItem{
		ID:          fmt.Sprintf("pending_%d", time.Now().UnixNano()),
		Kind:        "owner",
		From:        "owner",
		Text:        text,
		Read:        true,
		WorkspaceID: wsID,
		At:          time.Now().UTC(),
	})
	go func() {
		_, err := a.backend.service.TeamChat(a.ctx, domain.BrainRequest{
			Text:        text,
			WorkspaceID: wsID,
			Sandbox:     sandbox,
		})
		core.Update(func() {
			if a.closed {
				return
			}
			a.team.chatting = false
			if err != nil {
				a.team.err = err.Error()
				if a.team.chatDraft == "" {
					a.team.chatDraft = text
				}
			}
			a.loadTeam()
		})
	}()
}

func (a *app) syncTeamPickers() {
	members := []kit.SelectOption{{Value: "workflow-default", Label: "手动选择 Agent"}}
	for _, m := range a.team.snapshot.Members {
		if m.Enabled {
			members = append(members, kit.SelectOption{Value: m.ID, Label: m.Name})
		}
	}
	a.team.member.SetEntries(members...)
	ws := []kit.SelectOption{}
	for _, w := range a.workspaces {
		if !w.Hidden && w.RemoteFS == nil {
			ws = append(ws, kit.SelectOption{Value: w.ID, Label: w.Name})
		}
	}
	a.team.workspace.SetEntries(ws...)
	if a.team.workspace.Value() == "" && len(ws) > 0 {
		a.team.workspace.SetValue(ws[0].Value)
	}
	flows := []kit.SelectOption{}
	selectedOK := false
	for _, d := range teamrun.Policies() {
		if d.ReadOnly {
			continue
		}
		flows = append(flows, kit.SelectOption{Value: d.ID, Label: d.Name})
		if d.ID == a.team.workflow.Value() {
			selectedOK = true
		}
	}
	a.team.workflow.SetEntries(flows...)
	if !selectedOK && len(flows) > 0 {
		a.team.workflow.SetValue(flows[0].Value)
	}
	agents := []kit.SelectOption{}
	for _, r := range a.runtimes {
		agents = append(agents, kit.SelectOption{Value: r.ID, Label: r.Name, Disabled: !r.Enabled || !r.Available})
		if a.team.harness.Value() == "" && r.Enabled && r.Available {
			a.team.harness.SetValue(r.ID)
		}
	}
	a.team.harness.SetEntries(agents...)
}

func (a *app) createTeamGoal() {
	if a.team.busy {
		return
	}
	interval, calendar := 0, ""
	if a.team.manage.editing != "" {
		interval, calendar = parseCadence(a.team.frequency.Value())
	}
	j := domain.Job{
		ID:              a.team.manage.editing,
		MemberID:        teamMemberValue(a.team.member.Value()),
		Title:           a.team.title,
		Prompt:          a.team.prompt,
		WorkspaceID:     a.team.workspace.Value(),
		WorkflowID:      a.team.workflow.Value(),
		Harness:         a.team.harness.Value(),
		Sandbox:         a.team.access.Value(),
		IntervalMinutes: interval,
		Calendar:        calendar,
	}
	a.team.busy = true
	go func() {
		var err error
		if j.ID != "" {
			err = a.backend.service.EditTeamGoal(a.ctx, j)
		} else {
			_, err = a.backend.service.CreateTeamGoal(a.ctx, j)
		}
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
			a.team.manage.editing = ""
			a.team.title = ""
			a.team.prompt = ""
			a.team.frequency.SetEntries(cadenceOptions(0, true)...)
			a.team.frequency.SetValue("0")

			a.team.form = false
			a.loadTeam()
		})
	}()
}

func teamNeedsAttention(j domain.Job) bool {
	return j.Status == "proposed" || j.Error != "" || j.Status == "input" || j.Status == "paused" || j.Status == "failed" || j.Status == "attention"
}

func teamActiveJob(j domain.Job) bool {
	return j.Status == "delegated" || j.Status == "running" || j.Status == "cancelling" || j.Status == "queued" || j.Status == "waiting" || j.Status == "dispatching"
}

func (a *app) teamCancelButton(cx *el.Context, jobID, taskID string, attempt *int) el.Element {
	return teamActionBtn("取消任务", func() {
		a.teamAction(func(ctx context.Context) error {
			return a.backend.service.CancelTeamJob(ctx, jobID, taskID, attempt)
		}, a.pollTeamConversation)
	}, false).Loading(a.team.busy).Render(cx)
}

func teamStatus(j domain.Job) string {
	switch j.Status {
	case "proposed":
		return "等待批准"
	case "rejected":
		return "已拒绝"
	case "delegated":
		return "等待子任务"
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
	if id == domain.RoutineWorkspace {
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
	case "job":
		return a.teamJobPage(cx)
	case "memory":
		return a.teamMemoryPage(cx)
	case "activity":
		return a.teamActivityPage(cx)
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

// teamChannelPage is the default Noop-style main channel: quiet timeline of
// owner messages, brain replies, embedded one-tap decision cards, and outcomes.
func (a *app) teamChannelPage(cx *el.Context) el.Element {
	s := &a.team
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
	for _, item := range s.snapshot.Feed {
		if item.Kind == "decision" && open["decision/"+item.DecisionID] {
			continue
		}
		stream.Child(a.teamFeedRow(cx, item))
	}
	if s.chatting {
		stream.Child(a.teamFeedRow(cx, domain.FeedItem{Kind: "notice", Text: "正在思考…"}))
	}
	if len(s.snapshot.Feed) == 0 && len(requests) == 0 && !s.chatting {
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
		} else if job.Status == "attention" || job.Status == "failed" {
			row.Child(teamActionBtn("重试", func() {
				a.teamAction(func(ctx context.Context) error { return a.backend.service.TeamGoalAction(ctx, job.ID, "run") })
			}, false).Render(cx))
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

// teamBriefingPage is Noop's high-signal Briefing view: only owner-requested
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

// teamTopicPage renders one Noop-style Work Channel (topic view, not repo view).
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
		sub = "按工作主题聚合的只读视图 · 仅展示归属本主题的决策、结果与任务"
	}
	if ch.Idle(time.Now()) {
		sub += " · 已静默超过 7 天"
	}
	header := teamPageHeader(
		"# "+ch.Name,
		sub,
		nil,
		teamActionBtn("本主题已读", func() {
			a.teamAction(func(ctx context.Context) error { return a.backend.service.MarkTeamFeedRead(ctx, ch.Slug) })
		}, false).Render(cx),
		button(archiveLabel, func() {
			next := !ch.Archived
			a.teamAction(func(ctx context.Context) error { return a.backend.service.ArchiveTeamChannel(ctx, ch.Slug, next) }, func() {
				if next {
					s.view = "channel"
				}
			})
		}, kit.ButtonGhost).Compact(true).Size(28).Render(cx),
	)
	stream := el.Div().WFull().MaxW(el.Dp(860)).Gap(14).Pt(6).Pb(24)
	if attentionBox := a.teamAttentionSection(cx, ch.Slug); attentionBox != nil {
		stream.Child(attentionBox)
	}
	count := 0
	for i := len(s.snapshot.Feed) - 1; i >= 0; i-- {
		item := s.snapshot.Feed[i]
		if !slices.Contains(item.Channels, ch.Slug) {
			continue
		}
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
		stream.Child(teamCard().P(24).Gap(6).Child(
			el.Text("该主题下暂无记录").TextSize(15).Medium(),
			el.Text("在主会话交代相关工作时，主脑与 Agent 会自动归类到此主题。").TextSize(13).TextColor(theme.Muted).LineHeight(1.5),
		))
	}
	return el.Div().Grow().H(el.Dp(0)).Child(
		header,
		el.Div().ID("team-page").Grow().H(el.Dp(0)).ScrollY().Px(24).Child(el.Div().WFull().Items(el.Center).Child(stream)),
	)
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
		if !d.Applied && !d.Closed && jobInTopic(d.JobID) {
			openList = append(openList, d)
		}
	}
	var proposedJobs []domain.Job
	for _, j := range s.snapshot.Jobs {
		if j.Status == "proposed" && (topicSlug == "" || slices.Contains(j.Channels, topicSlug)) {
			proposedJobs = append(proposedJobs, j)
		}
	}
	var livePerms []desktopservice.TeamLivePermission
	for _, p := range s.livePerms {
		if jobInTopic(p.JobID) {
			livePerms = append(livePerms, p)
		}
	}
	if len(openList) == 0 && len(proposedJobs) == 0 && len(livePerms) == 0 {
		return nil
	}
	attentionBox := el.Div().Gap(10).Child(
		el.Div().Row().Items(el.Center).Gap(6).Child(
			uiassets.Lucide(cx, "triangle-alert", 13, accessWarningColor()),
			el.Text(uiText("需要你决定")).TextSize(12).Medium().TextColor(accessWarningColor()),
		),
	)
	for _, p := range livePerms {
		attentionBox.Child(a.teamLivePermissionCard(cx, p))
	}
	for _, d := range openList {
		attentionBox.Child(a.teamDecisionCard(cx, d))
	}
	for _, j := range proposedJobs {
		attentionBox.Child(a.teamProposalCard(cx, j))
	}
	return attentionBox
}

func (a *app) teamLivePermissionCard(cx *el.Context, p desktopservice.TeamLivePermission) el.Element {
	cmd := strings.TrimSpace(p.Title)
	if cmd == "" {
		cmd = p.ToolName
	}
	card := teamAttentionCard().ID("team-perm-card/" + p.RequestID).P(16).Gap(10).Child(
		el.Div().Row().Items(el.Center).Gap(8).Child(
			uiassets.Lucide(cx, "shield-alert", 16, accessWarningColor()),
			el.Text("权限请求 · "+p.JobTitle).TextSize(14).Medium().Grow().W(el.Dp(0)),
			teamStatusPill("等待审批", "warn"),
		),
	)
	if strings.TrimSpace(p.Detail) != "" {
		card.Child(el.Text(strings.TrimSpace(p.Detail)).TextSize(13).TextColor(theme.Text).LineHeight(1.5).MaxLines(4))
	}
	if cmd != "" {
		card.Child(el.Div().Px(12).Py(9).Rounded(8).Bg(theme.Subtle).Border(1, seamColor).Child(
			el.Text(cmd).Mono().TextSize(12).TextColor(theme.Muted).LineHeight(1.45).MaxLines(4),
		))
	}
	respond := func(decision string) {
		in := desktopservice.PermissionDecisionInput{RunID: p.RunID, RequestID: p.RequestID, Decision: decision}
		a.teamAction(func(context.Context) error { return a.backend.service.RespondPermission(in) })
	}
	card.Child(el.Div().Row().Wrap().Items(el.Center).Gap(8).Child(
		teamActionBtn("允许一次", func() { respond("allow_once") }, true).Loading(a.team.busy).Render(cx),
		teamActionBtn("拒绝", func() { respond("deny") }, false).Loading(a.team.busy).Render(cx),
		button("查看实况", func() { a.openTeamTask(p.TaskID) }, kit.ButtonGhost).Compact(true).Size(28).Render(cx),
	))
	return card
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
				body.Child(el.Div().Row().Child(open.Render(cx).(*el.DivEl).Rounded(14).Px(12)))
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
				a.team.topicSlug = s
				a.team.view = "topic"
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
	if a.team.unlockGate == nil {
		a.team.unlockGate = map[string]bool{}
	}
	badge := "待决定"
	if d.Kind == "menu" {
		badge = "幕僚长菜单"
	}
	card := el.Div().ID("team-decision-card/" + d.ID).Bg(theme.Surface).P(16).Gap(10).Child(
		el.Div().Row().Items(el.Center).Gap(8).Child(
			el.Text(d.Question).TextSize(15).Medium().LineHeight(1.4).Grow().W(el.Dp(0)),
			teamStatusPill(badge, "warn"),
		),
	)
	if d.Recommendation != "" {
		card.Child(el.Text("建议：" + d.Recommendation).TextSize(12).TextColor(theme.Muted).LineHeight(1.45))
	}
	if d.ShadowAnswer != "" {
		card.Child(el.Text("影子裁决：" + d.ShadowAnswer + " · " + d.ShadowReason).TextSize(12).TextColor(theme.Muted).LineHeight(1.45))
	}
	if len(d.Options) > 0 {
		optRow := el.Div().Row().Wrap().Gap(8)
		for _, option := range d.Options {
			opt := option
			isPrimary := d.Recommendation != "" && strings.EqualFold(strings.TrimSpace(opt), strings.TrimSpace(d.Recommendation))
			optRow.Child(teamActionBtn(opt, func() {
				unlock := a.team.unlockGate[d.ID]
				a.teamAction(func(ctx context.Context) error {
					return a.backend.service.AnswerTeamDecisionWithOptions(ctx, d.ID, opt, unlock)
				}, func() { delete(a.team.unlockGate, d.ID) })
			}, isPrimary).Loading(a.team.busy).Render(cx))
		}
		card.Child(optRow)
	}
	if d.Kind != "menu" {
		unlocked := a.team.unlockGate[d.ID]
		warnColor := accessWarningColor()
		var box el.Element
		if unlocked {
			box = el.Div().Size(el.Dp(16)).Rounded(4).Bg(theme.Danger).Center().NoShrink().Child(
				uiassets.Lucide(cx, "check", 11, theme.OnColor),
			)
		} else {
			box = el.Div().Size(el.Dp(16)).P(1).Rounded(4).Bg(mixColor(theme.Muted, cardBorderColor, 0.72)).NoShrink().Child(
				el.Div().WFull().HFull().Rounded(3).Bg(theme.Bg),
			)
		}
		stateText, stateBg, stateFg := "未开启 · 仅提交决定", theme.Subtle, theme.Muted
		rowBg := theme.Subtle
		labelText := "同时临时解锁本次硬门控（合并/推送/发布）"
		if unlocked {
			stateText, stateBg, stateFg = "已开启临时授权", mixColor(warnColor, theme.Surface, 0.16), warnColor
			rowBg = mixColor(warnColor, theme.Surface, 0.08)
			labelText = "提交决定时将附带本次临时硬门控解锁（合并/推送/发布）"
		}
		toggleRow := el.Div().ID("team-decision-unlock/"+d.ID).Role("checkbox").Name(labelText).Selected(unlocked).Focusable(true).CursorPointer().
			Row().Wrap().Items(el.Center).Gap(8).Px(10).Py(7).Rounded(8).Bg(rowBg).
			OnClick(func() { a.team.unlockGate[d.ID] = !unlocked }).
			Hover(func(st *el.Style) { st.Bg(theme.SubtleHover) }).FocusStyle(neutralFocus).
			Child(
				box,
				el.Text(labelText).TextSize(12).Medium().TextColor(theme.Text).Grow(),
				el.Div().Px(7).Py(2).Rounded(6).Bg(stateBg).NoShrink().Child(
					el.Text(stateText).TextSize(11).Medium().TextColor(stateFg),
				),
			)
		card.Child(toggleRow)
	}
	if d.Error != "" {
		card.Child(el.Text(d.Error).TextSize(12).TextColor(accessWarningColor()))
	}
	customRow := el.Div().Row().Items(el.Center).Gap(8).Child(
		textInput(cx, "team-decision/"+d.ID, "自定义决定", false).Value(m.answers[d.ID]).OnChange(func(value string) { m.answers[d.ID] = value }).Placeholder("或输入其他决定…").Grow().W(el.Dp(0)).Py(6),
		teamActionBtn("提交", func() {
			answer := m.answers[d.ID]
			unlock := a.team.unlockGate[d.ID]
			a.teamAction(func(ctx context.Context) error {
				return a.backend.service.AnswerTeamDecisionWithOptions(ctx, d.ID, answer, unlock)
			}, func() {
				delete(m.answers, d.ID)
				delete(a.team.unlockGate, d.ID)
			})
		}, false).Loading(a.team.busy).Render(cx),
		button("查看对话", func() { a.openTeamTask(d.TaskID) }, kit.ButtonGhost).Compact(true).Size(28).Render(cx),
	)
	card.Child(customRow)
	return cardRing(mixColor(accessWarningColor(), cardBorderColor, 0.55), 12, card)
}

func (a *app) teamAnsweredDecisionRow(cx *el.Context, d domain.Decision, ts string) el.Element {
	answer := d.Answer
	if answer == "" {
		answer = "原问题已结束"
	}
	statusText := "选择：" + answer
	if d.GateOverride {
		statusText += " · 已临时解锁硬门控"
	}
	row := teamCard().P(14).Gap(8).Child(
		el.Div().Row().Items(el.Center).Gap(8).Child(
			teamStatusPill("已决定", "ok"),
			el.Text(d.Question).TextSize(13).Medium().Grow().W(el.Dp(0)),
			el.Text(ts).TextSize(11).TextColor(theme.Muted),
		),
		el.Text(statusText).TextSize(13).TextColor(theme.Muted).LineHeight(1.45),
	)
	if d.Applied && !d.Automatic && d.Kind != "menu" {
		label := "授权自主模式复用"
		if d.Repeat {
			label = "撤销复用授权"
		}
		row.Child(el.Div().Row().Gap(8).Child(
			teamActionBtn(label, func() {
				a.teamAction(func(ctx context.Context) error { return a.backend.service.RepeatTeamDecision(ctx, d.ID, !d.Repeat) })
			}, false).Render(cx),
		))
	} else if d.Automatic {
		row.Child(el.Text("已按历史授权自动继续").TextSize(11).TextColor(theme.Muted))
	}
	return row
}

func (a *app) teamProposalCard(cx *el.Context, j domain.Job) el.Element {
	action := func(name string) {
		a.teamAction(func(ctx context.Context) error { return a.backend.service.TeamGoalAction(ctx, j.ID, name) })
	}
	return teamAttentionCard().P(16).Gap(10).Child(
		el.Div().Row().Items(el.Center).Gap(8).Child(
			teamStatusPill("待批准提案", "warn"),
			el.Text(j.Title).TextSize(14).Medium().Grow().W(el.Dp(0)),
			el.Text(a.teamWorkspaceName(j.WorkspaceID)).TextSize(11).TextColor(theme.Muted),
		),
		el.Text(j.Prompt).TextSize(13).TextColor(theme.Muted).LineHeight(1.5).MaxLines(3),
		el.Div().Row().Gap(8).Child(
			teamActionBtn("批准执行", func() { action("approve") }, true).Loading(a.team.busy).Render(cx),
			teamActionBtn("拒绝提案", func() { action("reject") }, false).Loading(a.team.busy).Render(cx),
		),
	)
}

func (a *app) teamChatComposer(cx *el.Context) el.Element {
	if a.team.chatDocument.Content().Text() != a.team.chatDraft {
		_ = a.team.chatDocument.SetText(a.team.chatDraft)
	}
	a.syncTeamPickers()
	input := messageInput(cx, "team-chat-input", "团队频道输入", "给团队下指令，或询问进度…", 1, 6, a.sendTeamChat, nil).Document(&a.team.chatDocument).OnChange(func(text string) { a.team.chatDraft = text }).WFull()
	send := sendButton(cx, "team-chat-send", "发送", a.sendTeamChat, a.team.chatting, a.team.chatting || strings.TrimSpace(a.team.chatDraft) == "")
	controls := el.Div().WFull().Row().Items(el.Center).Gap(8).Child(
		a.teamComposerWorkspacePicker(cx), a.teamComposerAccessPicker(cx), el.Div().Grow(), send)
	box := messageBox("team-composer").Child(messageEditor(cx, input).WFull(), controls)
	return teamInputWrap(box)
}

func (a *app) teamChatProjectAvailable(id string) bool {
	for _, w := range a.workspaces {
		if w.ID == id && !w.Hidden && w.RemoteFS == nil {
			return true
		}
	}
	return false
}

func (a *app) teamComposerWorkspacePicker(cx *el.Context) el.Element {
	if a.team.chatWorkspacePop == nil {
		pop := kit.Popover(el.ViewFunc(func(cx *el.Context) el.Element {
			col := el.Div().ID("team-composer-workspace-options").Gap(2).MaxH(el.Dp(280)).ScrollY()
			col.Child(el.Text(uiText("主会话范围")).TextSize(11).TextColor(theme.Muted).Px(8).Py(4))
			choose := func(id string) {
				a.team.chatWorkspaceID = id
				a.team.chatWorkspacePop.SetValue(false)
			}
			col.Child(listOption(cx, "team-ws-global", "全局 · 跨项目管理", uiassets.Lucide(cx, "blocks", 15, theme.Muted),
				func() { choose("") }, a.team.chatWorkspaceID == "", false))
			count := 0
			for _, w := range a.workspaces {
				if w.Hidden || w.RemoteFS != nil {
					continue
				}
				count++
				col.Child(listOption(cx, "team-ws/"+w.ID, w.Name, uiassets.Lucide(cx, "folder", 15, theme.Muted),
					func() { choose(w.ID) }, a.team.chatWorkspaceID == w.ID, false))
			}
			if count == 0 {
				col.Child(el.Text(uiText("暂无可用项目")).TextSize(12).TextColor(theme.Muted).Px(8).Py(6))
			}
			col.Child(listOption(cx, "team-add-project", "添加项目", uiassets.Lucide(cx, "plus", 15, theme.Text), func() { a.team.chatWorkspacePop.SetValue(false); a.newProject() }, false, false))
			return col
		})).Width(240).Placement(el.Top, el.Start).PanelStyle(func(panel *el.DivEl) {
			panel.P(6).Rounded(12).Name("选择项目")
		})
		pop.Trigger(el.ViewFunc(func(cx *el.Context) el.Element {
			label, icon := "全局", "blocks"
			if id := a.team.chatWorkspaceID; id != "" {
				label, icon = a.teamWorkspaceName(id), "folder"
				if !a.teamChatProjectAvailable(id) {
					label = "项目不可用"
				}
			}
			row := el.Div().ID("team-composer-workspace").Name(label).Role("button").Focusable(true).Row().Items(el.Center).Gap(4).H(el.Dp(30)).Px(7).Rounded(12).CursorPointer().Hover(func(s *el.Style) { s.Bg(theme.SubtleHover) }).FocusStyle(neutralFocus).OnClick(func() { a.team.chatWorkspacePop.Toggle() }).Child(
				uiassets.Lucide(cx, icon, 15, theme.Muted),
				el.Text(label).TextSize(12).TextColor(theme.Text).MaxW(el.Dp(85)).MaxLines(1),
				uiassets.Lucide(cx, "chevron-down", 12, theme.Muted))
			return row
		}))
		a.team.chatWorkspacePop = pop
	}
	return a.team.chatWorkspacePop.Render(cx)
}

func (a *app) teamComposerAccessPicker(cx *el.Context) el.Element {
	if a.team.chatAccessPop == nil {
		pop := kit.Popover(el.ViewFunc(func(cx *el.Context) el.Element {
			col := el.Div().ID("team-composer-access-options").Gap(2)
			col.Child(el.Text(uiText("执行权限")).TextSize(11).TextColor(theme.Muted).Px(8).Py(4))
			for _, o := range accessui.Options() {
				tint := theme.Text
				if o.Value == "full" {
					tint = accessWarningColor()
				}
				col.Child(listOption(cx, "team-access/"+o.Value, o.Label, uiassets.Lucide(cx, o.Icon, 15, tint), func() {
					a.team.chatSandbox = o.Value
					a.team.chatAccessPop.SetValue(false)
				}, a.team.chatSandbox == o.Value, false))
			}
			return col
		})).Width(210).Placement(el.Top, el.Start).PanelStyle(func(panel *el.DivEl) {
			panel.P(6).Rounded(12).Name("执行权限")
		})
		pop.Trigger(el.ViewFunc(func(cx *el.Context) el.Element {
			opt := accessui.For(a.team.chatSandbox)
			return el.Div().ID("team-composer-access").Name(opt.Label).Role("button").Focusable(true).
				Row().Items(el.Center).H(el.Dp(30)).Px(9).Rounded(8).CursorPointer().
				Hover(func(s *el.Style) { s.Bg(theme.SubtleHover) }).FocusStyle(neutralFocus).
				OnClick(func() { a.team.chatAccessPop.Toggle() }).
				Child(accessValue(cx, opt.Value, opt.Label))
		}))
		a.team.chatAccessPop = pop
	}
	return a.team.chatAccessPop.Render(cx)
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
			s.manage.editing = ""
			s.access.SetValue(s.chatSandbox)
			a.syncTeamPickers()
			s.frequency.SetEntries(cadenceOptions(0, true)...)
			s.form = !s.form
		}, true).ID("team-new").Render(cx),
	)
	body.Child(topRow)
	if s.loadErr != "" {
		body.Child(el.Text(s.loadErr).TextSize(13).TextColor(accessWarningColor()))
	}
	if s.err != "" {
		errColor := accessWarningColor()
		body.Child(cardRing(mixColor(errColor, cardBorderColor, 0.5), 10, el.Div().ID("team-error").P(12).Bg(mixColor(errColor, theme.Surface, 0.08)).Child(el.Text(s.err).TextColor(errColor).TextSize(13))))
	}
	if s.form {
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
	heading, saveLabel := "新建目标", "保存并启用"
	if s.manage.editing != "" {
		heading, saveLabel = "编辑目标", "保存修改"
	}
	form.Child(
		el.Text(heading).TextSize(16).Medium(),
		field(cx, "team-title", "目标名称", &s.title).WFull().Border(1, seamColor).ReadOnly(s.busy),
		textArea(cx, "team-prompt", "团队任务说明", &s.prompt, 3, 8).ReadOnly(s.busy).Placeholder("希望达成什么？有哪些约束和验收标准？").WFull(),
	)
	cols := 3
	if width, _ := cx.ViewportSize(); width > 0 && width < 760 {
		cols = 2
	}
	grid := el.Div().Grid(cols).Gap(12).Items(el.Stretch)
	for _, p := range []struct {
		label      string
		selectView *kit.SelectView
	}{{"项目", s.workspace}, {"负责人", s.member}, {"执行策略", s.workflow}, {"Agent", s.harness}, {"权限", s.access}, {"频率", s.frequency}} {
		if p.selectView == s.frequency && (s.manage.editing == "" || s.frequency.Value() == "0") {
			continue
		}
		p.selectView.SetDisabled(s.busy || p.selectView == s.harness && teamMemberValue(s.member.Value()) != "")
		grid.Child(el.Div().Gap(5).Items(el.Stretch).Child(
			el.Text(p.label).TextSize(12).TextColor(theme.Muted),
			teamFieldBox(p.selectView.Render(cx)),
		))
	}
	form.Child(
		grid,
		el.Text("推荐使用「自主团队：协调执行（比例原则）」，小事一步闭环，复杂事按需拆子任务。").TextSize(12).TextColor(theme.Muted),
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
		if teamrun.IsSession(j.TaskID) && domain.CanCancel(j.Status) {
			controls.Child(a.teamCancelButton(cx, j.ID, j.TaskID, nil))
		}
	} else {
		controls.Child(teamActionBtn("任务详情", func() { a.openTeamJob(j) }, false).Render(cx))
	}
	action := func(name string) {
		a.teamAction(func(ctx context.Context) error { return a.backend.service.TeamGoalAction(ctx, j.ID, name) })
	}
	if j.RepairTaskID != "" {
		controls.Child(teamActionBtn("查看诊修任务", func() { a.openTeamTask(j.RepairTaskID) }, false).Render(cx))
	} else if j.Status == "failed" || j.Status == "attention" {
		controls.Child(teamActionBtn("诊断并修复", func() {
			a.teamAction(func(ctx context.Context) error { return a.backend.service.RepairTeamGoal(ctx, j.ID) })
		}, false).Loading(a.team.busy).Render(cx))
	}
	if j.Status == "proposed" {
		controls.Child(
			teamActionBtn("批准执行", func() { action("approve") }, true).Loading(a.team.busy).Render(cx),
			teamActionBtn("拒绝提案", func() { action("reject") }, false).Loading(a.team.busy).Render(cx),
		)
	}
	card.Child(controls)
	canToggle := j.IntervalMinutes > 0 || j.Status == "scheduled" || j.Status == "waiting"
	if !domain.Busy(j.Status) || canToggle {
		expanded := a.team.expandedJobID == j.ID
		label := "更多"
		if expanded {
			label = "收起"
		}
		controls.Child(button(label, func() {
			if expanded {
				a.team.expandedJobID = ""
			} else {
				a.team.expandedJobID = j.ID
			}
		}, kit.ButtonGhost).ID("team-job-actions/" + j.ID).Compact(true).Size(28).Render(cx))
		if expanded {
			card.Child(a.teamJobManagement(cx, j, canToggle, action))
		}
	}
	if len(j.History) > 1 {
		history := el.Div().Row().Wrap().Items(el.Center).Gap(6).Child(el.Text("最近运行").TextSize(12).TextColor(theme.Muted))
		for _, h := range j.History[:min(5, len(j.History))] {
			history.Child(teamActionBtn(h.StartedAt.Local().Format("01-02 15:04"), func() { a.openTeamTask(h.TaskID) }, false).Render(cx))
		}
		card.Child(history)
	}
	return el.Div().Gap(6).Child(card, el.Div().H(el.Dp(1)).Bg(seamColor))
}

func (a *app) teamJobManagement(cx *el.Context, j domain.Job, canToggle bool, action func(string)) el.Element {
	controls := el.Div().Row().Wrap().Items(el.Center).Gap(6)
	if !domain.Busy(j.Status) && j.RoutineTask == "" {
		controls.Child(teamActionBtn("编辑目标", func() {
			a.syncTeamPickers()
			a.team.manage.editing = j.ID
			a.team.title = j.Title
			a.team.prompt = j.Prompt
			a.team.workspace.SetValue(j.WorkspaceID)
			a.team.workflow.SetValue(j.WorkflowID)
			a.team.harness.SetValue(j.Harness)
			value := j.MemberID
			if value == "" {
				value = "workflow-default"
			}
			a.team.member.SetValue(value)
			a.team.access.SetValue(j.Sandbox)
			entries := cadenceOptions(j.IntervalMinutes, true)
			if j.Calendar != "" && !slices.ContainsFunc(entries, func(o kit.SelectOption) bool { return o.Value == j.Calendar }) {
				entries = append(entries, kit.SelectOption{Value: j.Calendar, Label: cadenceLabel(j)})
			}
			a.team.frequency.SetEntries(entries...)
			a.team.frequency.SetValue(cadenceValue(j))
			a.team.form = true
		}, false).Render(cx))
	}
	if !domain.Busy(j.Status) && j.Status != "failed" && j.Status != "proposed" {
		controls.Child(teamActionBtn("再运行一次", func() { action("run") }, false).Loading(a.team.busy).Render(cx))
	}
	if canToggle {
		label, op := "停用", "disable"
		if !j.Enabled {
			label, op = "启用", "enable"
		}
		controls.Child(button(label, func() { action(op) }, kit.ButtonGhost).Loading(a.team.busy).Compact(true).Size(28).Render(cx))
	}
	if !domain.Busy(j.Status) {
		removeBtn := button("移除目标", func() { action("delete") }, kit.ButtonGhost).Loading(a.team.busy).Compact(true).Size(28).
			Content(el.ViewFunc(func(*el.Context) el.Element {
				return el.Text("移除目标").TextSize(12).TextColor(accessWarningColor())
			}))
		controls.Child(removeBtn.Render(cx))
	}
	return controls
}

func teamMemberValue(value string) string {
	if value == "workflow-default" {
		return ""
	}
	return value
}

func (a *app) selectTeamPage(id string) {
	a.team.expandedJobID = ""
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
	case "memory":
		a.team.view = "memory"
		a.team.manage.policy = nil
		a.syncTeamPickers()
	case "activity":
		a.team.view = "activity"
		a.team.form = false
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
