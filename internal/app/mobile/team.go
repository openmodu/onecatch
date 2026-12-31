package mobile

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/markdown"
	"github.com/openmodu/onecatch/internal/app/teamui"
	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/teamlog"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type teamPickerKind int

const (
	teamPickerNone teamPickerKind = iota
	teamPickerActions
	teamPickerSessionStatus
	teamPickerSessionActions
	teamPickerFinish
)

type teamSessionState struct {
	taskID      string
	jobID       string
	jobTitle    string
	fromJob     bool
	fromConsole bool
	session     teamlog.Session
	records     []teamlog.Record
	messages    []message
	scroll      *kit.MessageScrollerView
	nextOffset  int64
	cancel      context.CancelFunc
	poll        *time.Timer
	loading     bool
	err         string
	actionErr   string
}

type mobileTeamState struct {
	topicHistory     teamui.TopicHistory
	console          teamui.Console
	media            teamui.Media
	stream           teamui.Subscription
	reload           bool
	finishID         string
	finishAttempt    int
	draftTopic       string
	drafts           map[string]string
	pendingTopic     string
	view             string // "channel", "pending", "briefing", "activity", "topic", "job", "session"
	prevTab          string
	topicSlug        string
	jobID            string
	snapshot         worker.TeamSnapshot
	loaded           bool
	unsupported      bool
	inFlight         bool
	syncing          bool
	busy             bool
	chatting         bool
	err              string
	gen              uint64
	poll             *time.Timer
	chatDraft        string
	pendingChatText  string
	pendingChatAt    time.Time
	scrollVersion    int
	chatReplyTo      string
	decisionDrafts   map[string]*string
	jobFollowDrafts  map[string]*string
	jobPendingImages map[string][]pendingImage
	chatGrowth       replyGrowth
	phoneKeyboard    teamPhoneKeyboard
	followGrowth     replyGrowth
	docs             map[string]*markdown.Doc
	picker           teamPickerKind
	session          teamSessionState
}

func (s *mobileTeamState) hasOverlay() bool {
	return s.picker != teamPickerNone
}

func (a *client) inTeamMode() bool {
	return a.mode == "team"
}

func (a *client) dismissTeamOverlay() bool {
	if a.team.picker == teamPickerNone {
		return false
	}
	a.team.picker = teamPickerNone
	return true
}

func (a *client) teamCanGoBack() bool {
	switch a.team.view {
	case "session", "job", "topic", "console":
		return true
	case "pending", "briefing", "activity":
		return true
	default:
		return false
	}
}

func (a *client) teamBack() {
	switch a.team.view {
	case "console":
		if !a.team.console.Back() {
			a.team.console.Close()
			a.team.view = cmp.Or(a.team.prevTab, "channel")
		}
	case "session":
		a.closeQueuedMenu()
		a.team.session.stopPolling()
		if a.team.session.fromConsole {
			a.team.view = "console"
		} else if a.team.session.fromJob {
			a.team.view = "job"
		} else {
			a.team.view = cmp.Or(a.team.prevTab, "activity")
		}
	case "job", "topic":
		a.team.topicHistory.Close()
		a.team.view = cmp.Or(a.team.prevTab, "activity")
	case "pending", "briefing", "activity":
		a.team.view = "channel"
	default:
		a.team.view = "channel"
	}
}

func (a *client) switchMode(mode string) {
	if mode != "team" {
		mode = ""
	}
	if a.mode == mode && a.page != pairing && a.page != usage {
		return
	}
	if a.page == conversation {
		a.saveReplyDraft()
	}
	a.closeQueuedMenu()
	a.mode = mode
	a.prefs.Mode = mode
	a.savePrefs()
	if a.page == pairing || a.page == usage {
		a.page = inbox
	}
	if mode == "team" {
		if a.team.view == "" {
			a.team.view = "channel"
		}
		a.stopPoll()
		if a.service != nil && a.device.ID != "" {
			a.refreshTeam(false)
		}
	} else {
		a.stopTeamPoll()
		if a.service != nil && a.device.ID != "" && a.page == inbox {
			a.refresh()
		}
	}
}

func (a *client) resetTeamForHost(deviceID string) {
	a.stopTeamPoll()
	a.team.console.Close()
	if a.inTeamMode() {
		a.closeQueuedMenu()
		a.closeQueuedEdit()
		a.confirmRecallID, a.confirmRecallText = "", ""
	}
	view := cmp.Or(a.team.view, "channel")
	if view == "session" || view == "job" || view == "topic" || view == "console" {
		view = cmp.Or(a.team.prevTab, "channel")
	}
	a.team = mobileTeamState{
		view: view,
		gen:  a.team.gen + 1,
	}
	if a.service != nil && deviceID != "" {
		if cached, ok := a.service.CachedTeamSnapshot(deviceID); ok {
			a.team.snapshot = cached
			a.team.loaded = true
		}
	}
}

func (a *client) stopTeamPoll() {
	a.team.topicHistory.Close()
	a.team.media.Close()
	a.team.stream.Stop()
	a.team.reload = false
	a.team.session.stopPolling()
	a.stopTeamSnapshotTimer()
}

func (a *client) stopTeamSnapshotTimer() {
	if a.team.poll != nil {
		a.team.poll.Stop()
		a.team.poll = nil
	}
}

func (a *client) scheduleTeamPoll(delay time.Duration) {
	a.stopTeamSnapshotTimer()
	if !a.teamVisible() || a.service == nil || a.device.ID == "" || a.team.unsupported {
		return
	}
	gen := a.team.gen
	deviceID := a.device.ID
	a.team.poll = time.AfterFunc(delay, func() {
		core.UpdateIf(func() bool {
			if a.team.gen != gen || a.device.ID != deviceID || !a.teamVisible() {
				return false
			}
			a.team.poll = nil
			a.refreshTeam(false)
			return false
		})
	})
}

func (a *client) teamVisible() bool {
	return a.inTeamMode() && !a.unfocused && a.page != pairing && a.page != usage
}

func (a *client) refreshTeam(manual bool) {
	if a.service == nil || a.device.ID == "" {
		return
	}
	// Inactive sessions follow the slower team refresh. An active session
	// reads its log independently, even if the snapshot request is slow.
	if manual || a.team.session.cancel == nil {
		a.loadTeamSession()
	}
	if a.team.inFlight {
		return
	}
	a.stopTeamSnapshotTimer()
	a.team.gen++
	gen := a.team.gen
	service, deviceID := a.service, a.device.ID
	a.team.inFlight = true
	a.team.syncing = manual || !a.team.loaded
	if manual {
		a.team.err = ""
		a.team.unsupported = false
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		snap, err := service.TeamSnapshot(ctx, deviceID)
		core.UpdateIf(func() bool {
			if a.team.gen != gen || a.device.ID != deviceID {
				return false
			}
			wasSyncing := a.team.syncing
			a.team.inFlight = false
			a.team.syncing = false
			if a.team.reload {
				a.team.reload = false
				if a.teamVisible() {
					defer a.refreshTeam(false)
				}
			}
			if err != nil {
				var remote worker.RemoteError
				if errors.As(err, &remote) && (remote.Code == "shared_team_unavailable" || remote.Code == "worker_unsupported" || remote.Code == "shared_team_not_found") {
					a.team.session.stopPolling()
					a.team.stream.Stop()
					a.team.unsupported = true
					a.team.err = ""
					return true
				}
				if manual || a.inTeamMode() {
					previous := a.team.err
					a.team.err = describeTeamError(err)
					a.scheduleTeamPoll(8 * time.Second)
					return wasSyncing || previous != a.team.err
				}
				return false
			}
			changed := wasSyncing || !a.team.loaded || a.team.unsupported || a.team.err != "" || !sameTeamSnapshot(a.team.snapshot, snap)
			wasLoaded := a.team.loaded
			a.team.loaded = true
			a.team.unsupported = false
			a.team.err = ""
			if changed && a.teamVisible() && wasLoaded {
				if title := snap.State.NoticeSince(a.team.snapshot.State, time.Now()); title != "" {
					a.showToast("自主团队 · " + title)
				}
			}
			a.team.snapshot = snap
			if a.teamVisible() && snap.State.Connected {
				if a.team.view == "topic" {
					a.loadTeamTopic()
				}
				a.team.stream.Start(context.Background(), func(ctx context.Context, changed func()) error { return service.WatchTeam(ctx, deviceID, changed) }, func() {
					if !a.teamVisible() || a.device.ID != deviceID {
						a.team.stream.Stop()
						return
					}
					if a.team.view == "console" {
						a.team.console.Changed()
					}
					if a.team.inFlight {
						a.team.reload = true
						return
					}
					a.refreshTeam(false)
				})
			} else {
				a.team.stream.Stop()
			}
			if !wasLoaded && len(snap.State.Feed) > 0 {
				a.team.scrollVersion++
			}
			a.scheduleTeamPoll(a.teamPollInterval())
			return changed
		})
	}()
}

func sameTeamSnapshot(left, right worker.TeamSnapshot) bool {
	left.ServerTime = right.ServerTime
	return reflect.DeepEqual(left, right)
}

func teamExecutionActive(status string) bool {
	switch status {
	case "ready", "queued", "dispatching", "running", "cancelling":
		return true
	}
	return false
}

func (a *client) teamPollInterval() time.Duration {
	if a.team.stream.Live {
		return 30 * time.Second
	}
	for _, j := range a.team.snapshot.State.Jobs {
		if teamExecutionActive(j.Status) {
			return 3 * time.Second
		}
	}
	return 8 * time.Second
}

func describeTeamError(err error) string {
	var remote worker.RemoteError
	if errors.As(err, &remote) {
		switch remote.Code {
		case "worker_unauthorized":
			return accessDeniedNotice
		case "worker_unavailable":
			return reconnectNotice
		default:
			if strings.TrimSpace(remote.Message) != "" {
				return remote.Message
			}
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return reconnectNotice
	}
	return cmp.Or(strings.TrimSpace(err.Error()), "同步自主团队状态失败")
}

func (a *client) teamPendingCount() int {
	n := 0
	for _, d := range a.team.snapshot.State.Decisions {
		if !d.Applied && !d.Closed {
			n++
		}
	}
	return n
}

func (a *client) teamBriefingCount() int {
	n := 0
	for _, item := range a.team.snapshot.State.Feed {
		if item.Brief != nil && !item.Read {
			n++
		}
	}
	return n
}

func (a *client) teamChannelUnreadCount(slug string) int {
	n := 0
	for _, item := range a.team.snapshot.State.Feed {
		if !item.Read && slices.Contains(item.Channels, slug) {
			n++
		}
	}
	return n
}

func (a *client) openTeamView(view string) {
	if view != "topic" {
		a.team.topicHistory.Close()
	}
	if (a.team.view == "console" && view != "session" || a.team.view == "session" && a.team.session.fromConsole) && view != "console" {
		a.team.console.Close()
	}
	a.closeQueuedMenu()
	a.team.session.stopPolling()
	a.overlayDrawerOpen = false
	if a.page == pairing || a.page == usage {
		a.page = inbox
		a.scheduleTeamPoll(0)
	}
	if view == "channel" || view == "pending" || view == "briefing" || view == "activity" {
		a.team.prevTab = view
	}
	a.team.view = view
}

func (a *client) openTeamTopic(slug string) {
	if a.team.view == "channel" || a.team.view == "pending" || a.team.view == "briefing" || a.team.view == "activity" {
		a.team.prevTab = a.team.view
	}
	a.team.topicSlug = slug
	a.openTeamView("topic")
	a.loadTeamTopic()
}

func (a *client) loadTeamTopic() {
	service, id := a.service, a.device.ID
	if service == nil || id == "" {
		return
	}
	a.team.topicHistory.Load(a.team.topicSlug, a.team.snapshot.State.Channels, func(ctx context.Context, q domain.ConsoleRequest) (domain.ConsoleResult, error) {
		return service.TeamConsole(ctx, id, q)
	})
}

func (a *client) openTeamJob(jobID string) {
	a.overlayDrawerOpen = false
	if a.team.view == "channel" || a.team.view == "pending" || a.team.view == "briefing" || a.team.view == "activity" {
		a.team.prevTab = a.team.view
	}
	a.team.jobID = jobID
	if job, ok := a.findTeamJob(jobID); ok && strings.TrimSpace(job.TaskID) != "" {
		a.openTeamSession(job)
		a.team.session.fromJob = false
		return
	}
	a.openTeamView("job")
}

func (a *client) openTeamSession(job domain.Job) {
	if strings.TrimSpace(job.TaskID) == "" {
		return
	}
	fromJob := a.team.view == "job"
	fromConsole := a.team.view == "console"
	a.openTeamView("session")
	a.team.jobID = job.ID
	a.team.session = teamSessionState{
		taskID:      job.TaskID,
		jobID:       job.ID,
		jobTitle:    job.Title,
		fromJob:     fromJob,
		fromConsole: fromConsole,
		scroll: kit.MessageScroller(nil, 92, a.teamSessionRow).LatestLabel("回到底部").
			LatestRenderer(func(button *kit.ButtonView) *kit.ButtonView {
				return button.Variant(kit.ButtonPrimary)
			}),
	}
	a.loadTeamSession()
}

func (a *client) activeScroller() *kit.MessageScrollerView {
	if a.inTeamMode() && a.team.view == "session" {
		return a.team.session.scroll
	}
	return a.scroll
}

func (a *client) teamSessionRow(cx *el.Context, i int) el.Element {
	if i < 0 || i >= len(a.team.session.messages) {
		return el.Div()
	}
	content := a.messageRowFrom(cx, a.team.session.messages, i)
	width, _ := a.usableSize(cx)
	wide := a.usesWorkspaceShell(width)
	if wide {
		extraX := max(float32(0), a.detailInsetX(cx, conversationReadingMaxW, 24)-16)
		wrap := el.Div().WFull().Px(extraX).Child(content)
		if i == 0 {
			wrap.Pt(tabletHeaderHeight - 6)
		}
		if i == len(a.team.session.messages)-1 {
			wrap.Pb(14)
		}
		return wrap
	}
	if i == 0 {
		content = el.Div().WFull().Pt(conversationHeaderHeight - 10).Child(content)
	}
	if i == len(a.team.session.messages)-1 {
		content = el.Div().WFull().Pb(14).Child(content)
	}
	return content
}

func teamSessionToRunView(sess teamlog.Session, records []teamlog.Record) mobile.RunView {
	events := make([]agentrun.Event, 0, len(records))
	streamIdx := make(map[string]int)
	// Replaying a long stream on each log append must not copy the entire
	// accumulated reply once for every token.
	streamText := make(map[int]*strings.Builder)
	hasOwner := false
	for _, rec := range records {
		if rec.Owner {
			hasOwner = true
			events = append(events, agentrun.Event{
				Kind:        "user_message",
				Text:        rec.Event.Text,
				Attachments: rec.Event.Attachments,
				At:          rec.Event.At,
			})
			continue
		}
		e := rec.Event
		if e.Kind == agentrun.KindPermissionRequest && rec.Turn != sess.Attempt {
			continue // A previous turn's request ID may be reused after a restart.
		}
		if e.StreamID != "" {
			e.StreamID = fmt.Sprintf("t%d:%s", rec.Turn, e.StreamID)
		}
		if e.StreamID != "" && (e.Kind == agentrun.KindMessage || e.Kind == agentrun.KindReasoning || e.Kind == agentrun.KindToolUse || e.Kind == agentrun.KindFileChange) {
			key := e.StreamID + ":" + string(e.Kind)
			if idx, ok := streamIdx[key]; ok {
				// Codex can supply arguments or diffs only on completion. Revise the
				// original entry so its completion cannot leave a duplicate running.
				if e.Kind == agentrun.KindToolUse || e.Kind == agentrun.KindFileChange {
					e.At = events[idx].At
					if len(e.FileChanges) == 0 {
						e.FileChanges = events[idx].FileChanges
					}
					events[idx] = e
					continue
				}
				if e.Phase == agentrun.StreamDelta {
					buf := streamText[idx]
					if buf == nil {
						buf = new(strings.Builder)
						buf.WriteString(events[idx].Text)
						streamText[idx] = buf
					}
					buf.WriteString(e.Text)
					events[idx].Text = buf.String()
				} else if e.Text != "" {
					delete(streamText, idx)
					events[idx].Text = e.Text
				}
				events[idx].Phase = e.Phase
				if !e.At.IsZero() {
					events[idx].At = e.At
				}
				continue
			}
			streamIdx[key] = len(events)
		}
		events = append(events, e)
	}
	for i := range events {
		if events[i].Kind == agentrun.KindMessage {
			if formatted := formatTeamFeedDisplayText(events[i].Text); formatted != "" {
				events[i].Text = formatted
			}
		}
	}
	prompt := ""
	if !hasOwner {
		prompt = sess.Goal
	}
	return mobile.RunView{
		ID:          sess.ID,
		WorkspaceID: sess.WorkspaceID,
		Runtime:     agentrun.Runtime(sess.Harness),
		Model:       sess.Model,
		Sandbox:     sess.Sandbox,
		Title:       sess.Title,
		Prompt:      prompt,
		Status:      sess.Status,
		Events:      events,
	}
}

func (a *client) syncTeamSessionMessages(scrollToEnd bool) {
	s := &a.team.session
	if s.scroll == nil {
		s.scroll = kit.MessageScroller(nil, 92, a.teamSessionRow).LatestLabel("回到底部").
			LatestRenderer(func(button *kit.ButtonView) *kit.ButtonView {
				return button.Variant(kit.ButtonPrimary)
			})
	}
	previous := make(map[string]*message, len(s.messages))
	for i := range s.messages {
		previous[s.messages[i].key] = &s.messages[i]
	}
	runView := teamSessionToRunView(s.session, s.records)
	built := transcript(runView)
	prefix := "ts-" + cmp.Or(s.taskID, "log") + "-"
	keysChanged := len(s.messages) != len(built)
	var changed []string
	for i := range built {
		m := &built[i]
		m.key = prefix + m.key
		// Archived tool calls never target a workbench permission request.
		m.permission = ""
		keysChanged = keysChanged || s.messages[i].key != m.key
		prev := previous[m.key]
		if m.question != nil && prev != nil && prev.question != nil && reflect.DeepEqual(prev.question.request, m.question.request) {
			m.question = prev.question
		}
		for ti := range m.tools {
			m.tools[ti].key = prefix + m.tools[ti].key
		}
		if m.assistant && len(splitMarkdownImages(m.body)) == 0 {
			if prev != nil && prev.doc != nil {
				doc := prev.doc
				if doc.Source() != m.body {
					if rest, isPrefix := strings.CutPrefix(m.body, doc.Source()); isPrefix {
						doc.Append(rest)
					} else {
						doc = markdown.New(m.body).CodeBlockWrap(true)
					}
				}
				m.doc = doc
			} else {
				m.doc = markdown.New(m.body).CodeBlockWrap(true)
			}
		}
		m.sig = messageSignature(*m)
		if prev != nil && prev.sig != m.sig {
			changed = append(changed, m.key)
		}
	}
	trackToolActivity(s.messages, built)
	s.messages = built
	if a.queuedMenuID != "" && !slices.ContainsFunc(built, func(m message) bool { return m.queueID == a.queuedMenuID }) {
		a.closeQueuedMenu()
	}
	if keysChanged {
		keys := make([]string, len(built))
		for i := range built {
			keys[i] = built[i].key
		}
		s.scroll.SetKeys(keys)
	}
	if len(changed) > 0 {
		s.scroll.Invalidate(changed...)
	}
	if scrollToEnd && len(built) > 0 {
		s.scroll.ScrollToEnd()
	}
}

func (s *teamSessionState) stopPolling() {
	if s.poll != nil {
		s.poll.Stop()
		s.poll = nil
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.loading = false
}

func (a *client) loadTeamSession() {
	s := &a.team.session
	if !a.teamVisible() || a.team.view != "session" || a.team.unsupported || a.service == nil || a.device.ID == "" || s.taskID == "" {
		return
	}
	// A manual refresh or a new turn supersedes any outstanding read. The
	// context also invalidates callbacks already queued under the frame lock,
	// including when the same task is closed and reopened.
	s.stopPolling()
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.loading = s.session.ID == "" && s.err == ""
	a.readTeamSession(ctx)
}

func (a *client) readTeamSession(ctx context.Context) {
	s := &a.team.session
	if ctx.Err() != nil || !a.teamVisible() || a.team.view != "session" {
		return
	}
	service, deviceID, taskID := a.service, a.device.ID, s.taskID
	offset := s.nextOffset
	go func() {
		readCtx, finish := context.WithTimeout(ctx, 15*time.Second)
		defer finish()
		view, err := service.TeamSession(readCtx, deviceID, taskID, offset)
		core.UpdateIf(func() bool {
			if ctx.Err() != nil {
				return false
			}
			if !a.teamVisible() || a.team.view != "session" || a.device.ID != deviceID || s.taskID != taskID {
				s.stopPolling()
				return false
			}
			changed := s.loading
			s.loading = false
			if err != nil {
				s.stopPolling()
				previous := s.err
				s.err = describeTeamError(err)
				return changed || previous != s.err
			}
			updated := a.applyTeamSession(view, offset)
			if !a.team.stream.Live && teamExecutionActive(s.session.Status) {
				a.scheduleTeamSessionPoll(ctx)
			} else {
				s.stopPolling()
			}
			return changed || updated
		})
	}()
}

func (a *client) scheduleTeamSessionPoll(ctx context.Context) {
	a.team.session.poll = time.AfterFunc(time.Second, func() {
		core.UpdateIf(func() bool {
			if ctx.Err() == nil {
				a.team.session.poll = nil
				a.readTeamSession(ctx)
			}
			return false
		})
	})
}

func (a *client) applyTeamSession(view worker.TeamSessionView, offset int64) bool {
	s := &a.team.session
	if view.Session.Branch == "" && (s.session.ID == "" || s.session.ID == view.Session.ID) {
		// The host only looks up the branch on the first page.
		view.Session.Branch = s.session.Branch
	}
	prev, recovered := s.session, s.err != ""
	s.err = ""
	s.session = view.Session
	s.nextOffset = view.NextOffset
	if len(view.Records) == 0 && prev.Status == s.session.Status && prev.Goal == s.session.Goal &&
		prev.Harness == s.session.Harness {
		return recovered || !reflect.DeepEqual(prev, s.session)
	}
	first := len(s.messages) == 0
	if offset == 0 {
		s.records = view.Records
	} else {
		s.records = append(s.records, view.Records...)
	}
	a.syncTeamSessionMessages(first)
	return true
}

func (a *client) runTeamMutation(toast string, work func(ctx context.Context, deviceID string) error, after func()) {
	a.runTeamMutationWithTimeout(20*time.Second, toast, work, after)
}

func (a *client) runTeamMutationWithTimeout(timeout time.Duration, toast string, work func(ctx context.Context, deviceID string) error, after func()) {
	if a.service == nil || a.device.ID == "" || a.team.busy {
		return
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	deviceID := a.device.ID
	var taskID string
	if a.team.view == "session" {
		taskID = a.team.session.taskID
		a.team.session.actionErr = ""
	}
	a.team.busy = true
	a.team.err = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		err := work(ctx, deviceID)
		var snap worker.TeamSnapshot
		var snapErr error
		if err == nil {
			snap, snapErr = a.service.TeamSnapshot(ctx, deviceID)
		}
		core.UpdateIf(func() bool {
			if a.device.ID != deviceID {
				return false
			}
			a.team.busy = false
			if err != nil {
				if taskID != "" && a.team.view == "session" && a.team.session.taskID == taskID {
					// A successful background read must not hide a rejected action.
					a.team.session.actionErr = describeTeamError(err)
				} else {
					a.team.err = describeTeamError(err)
				}
				return true
			}
			if snapErr == nil {
				// A read begun before the action may still be in flight.
				a.team.gen++
				a.team.inFlight, a.team.syncing = false, false
				a.team.snapshot = snap
				a.team.loaded = true
			}
			if after != nil {
				after()
			}
			if toast != "" {
				a.showToast(toast)
			}
			a.scheduleTeamPoll(a.teamPollInterval())
			return true
		})
	}()
}

func (a *client) sendTeamChat() {
	text := strings.TrimSpace(a.team.chatDraft)
	imageKey := "chat/" + a.team.draftTopic
	var uploads []worker.UploadedImage
	for _, img := range a.team.jobPendingImages[imageKey] {
		uploads = append(uploads, worker.UploadedImage{Name: img.Name, MIMEType: img.MIMEType, Data: img.Data})
	}
	if text == "" && len(uploads) > 0 {
		text = defaultPendingAttachmentPrompt(a.team.jobPendingImages[imageKey])
	}
	if text == "" || a.team.chatting || a.team.busy || a.service == nil || a.device.ID == "" {
		return
	}
	deviceID := a.device.ID
	slug := ""
	if a.team.view == "topic" {
		slug = a.team.topicSlug
	}
	a.team.pendingTopic = slug
	replyTo := a.team.chatReplyTo
	a.team.chatDraft = ""
	a.team.pendingChatText = text
	a.team.pendingChatAt = time.Now()
	a.team.scrollVersion++
	a.team.chatting = true
	a.team.err = ""
	go func() {
		timeout := 50 * time.Second
		if len(uploads) > 0 {
			timeout = 90 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		_, err := a.service.TeamChat(ctx, deviceID, worker.TeamChatInput{Images: uploads,
			ChannelSlug: slug, ReplyTo: replyTo,
			Text: text,
		})
		var snap worker.TeamSnapshot
		var snapErr error
		if err == nil {
			snap, snapErr = a.service.TeamSnapshot(ctx, deviceID)
		}
		core.UpdateIf(func() bool {
			if a.device.ID != deviceID {
				return false
			}
			a.team.chatting = false
			if err == nil && a.team.draftTopic == slug && a.team.chatReplyTo == replyTo {
				a.team.chatReplyTo = ""
			}
			if err == nil {
				delete(a.team.jobPendingImages, imageKey)
			}
			a.team.pendingChatText = ""
			if err != nil {
				if a.team.draftTopic != slug {
					if a.team.drafts[slug] == "" {
						a.team.drafts[slug] = text
					}
				} else if a.team.chatDraft == "" {
					a.team.chatDraft = text
				}
				a.team.err = describeTeamError(err)
				return true
			}
			if snapErr == nil {
				a.team.snapshot = snap
				a.team.loaded = true
			}
			a.team.scrollVersion++
			a.scheduleTeamPoll(a.teamPollInterval())
			return true
		})
	}()
}

func (a *client) requestAnswerDecision(d domain.Decision, answer string) {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return
	}
	a.runTeamMutation("已提交决定", func(ctx context.Context, deviceID string) error {
		return a.service.AnswerTeamDecision(ctx, deviceID, d.ID, answer, false)
	}, func() {
		delete(a.team.decisionDrafts, d.ID)
		a.team.picker = teamPickerNone
	})
}

func (a *client) cancelTeamJob(jobID string) { a.closeTeamJob(jobID, false) }

func (a *client) confirmTeamFinish(job domain.Job) {
	a.team.finishID = job.ID
	a.team.finishAttempt = job.Runs
	if s := &a.team.session; a.team.view == "session" && s.session.ID == job.TaskID {
		a.team.finishAttempt = s.session.Attempt
	}
	a.team.picker = teamPickerFinish
}
func (a *client) closeTeamJob(jobID string, done bool) {
	input := worker.TeamJobActionInput{Action: "cancel"}
	if j, ok := a.findTeamJob(jobID); ok {
		input.TaskID = j.TaskID
	}
	if s := &a.team.session; a.team.view == "session" && s.jobID == jobID {
		input.TaskID = s.taskID
		if s.session.ID == s.taskID {
			attempt := s.session.Attempt
			input.Attempt = &attempt
		}
	}
	toast := "已提交取消请求"
	if done {
		toast = "任务已标记完成"
		n := a.team.finishAttempt
		input.Action, input.TaskID, input.Attempt = "done", jobID, &n
	}
	a.runTeamMutation(toast, func(ctx context.Context, deviceID string) error {
		err := a.service.TeamJobAction(ctx, deviceID, jobID, input)
		var remote worker.RemoteError
		if errors.As(err, &remote) && (remote.Message == "unknown team action" || strings.Contains(remote.Message, "unknown field")) {
			if done {
				return errors.New("电脑端暂不支持标记完成，请更新并重启电脑端 OneCatch")
			}
			return errors.New("电脑端暂不支持取消任务，请更新并重启电脑端 OneCatch")
		}
		return err
	}, func() {
		if a.team.session.taskID == input.TaskID {
			a.loadTeamSession()
		}
	})
}

func (a *client) teamDraftPtr(store *map[string]*string, id string) *string {
	if *store == nil {
		*store = make(map[string]*string)
	}
	if p := (*store)[id]; p != nil {
		return p
	}
	var s string
	(*store)[id] = &s
	return &s
}

func (a *client) pickTeamJobImages(jobID string) {
	if a.team.busy || jobID == "" {
		return
	}
	existing := a.team.jobPendingImages[jobID]
	remaining := maxPendingImages - len(existing)
	if remaining <= 0 {
		a.showToast("最多可添加 4 个附件")
		return
	}
	deviceID := a.device.ID
	pickPlatformImages(a.win, remaining, func(picked []pickedImage, errMsg string) {
		if len(picked) == 0 && errMsg == "" {
			return
		}
		var ready []pendingImage
		for _, item := range picked {
			p, err := preparePendingImage(item)
			if err != nil {
				if errMsg == "" {
					errMsg = err.Error()
				}
				continue
			}
			ready = append(ready, p)
		}
		core.UpdateIf(func() bool {
			if a.device.ID != deviceID {
				return false
			}
			if len(ready) > 0 {
				if a.team.jobPendingImages == nil {
					a.team.jobPendingImages = make(map[string][]pendingImage)
				}
				cur := a.team.jobPendingImages[jobID]
				room := maxPendingImages - len(cur)
				if room > 0 {
					if len(ready) > room {
						ready = ready[:room]
					}
					a.team.jobPendingImages[jobID] = append(cur, ready...)
				}
			}
			if errMsg != "" {
				a.showToast(errMsg)
			}
			return true
		})
	})
}

func (a *client) removeTeamJobImage(jobID string, idx int) {
	imgs := a.team.jobPendingImages[jobID]
	if idx < 0 || idx >= len(imgs) {
		return
	}
	next := append(imgs[:idx], imgs[idx+1:]...)
	if len(next) == 0 {
		delete(a.team.jobPendingImages, jobID)
	} else {
		a.team.jobPendingImages[jobID] = next
	}
}

func (a *client) sendTeamJobFollowUp(job domain.Job) {
	if strings.TrimSpace(job.TaskID) == "" {
		return
	}
	text := ""
	if ptr := a.team.jobFollowDrafts[job.ID]; ptr != nil {
		text = strings.TrimSpace(*ptr)
	}
	pendingImgs := a.team.jobPendingImages[job.ID]
	if text == "" {
		if len(pendingImgs) == 0 {
			return
		}
		text = defaultPendingAttachmentPrompt(pendingImgs)
	}
	uploads := make([]worker.UploadedImage, 0, len(pendingImgs))
	for _, img := range pendingImgs {
		uploads = append(uploads, worker.UploadedImage{
			Name:     img.Name,
			MIMEType: img.MIMEType,
			Data:     img.Data,
		})
	}
	timeout := 20 * time.Second
	if len(uploads) > 0 {
		timeout = 90 * time.Second
	}
	a.runTeamMutationWithTimeout(timeout, "已发送追加指令", func(ctx context.Context, deviceID string) error {
		return a.service.SubmitTeamJobMessage(ctx, deviceID, job.TaskID, text, uploads...)
	}, func() {
		delete(a.team.jobFollowDrafts, job.ID)
		delete(a.team.jobPendingImages, job.ID)
		if a.team.view == "session" && a.team.session.taskID == job.TaskID {
			a.loadTeamSession()
		}
	})
}

func (a *client) toggleTeamPause() {
	next := !a.team.snapshot.State.Paused
	toast := "已暂停团队调度"
	if !next {
		toast = "已恢复团队调度"
	}
	a.runTeamMutation(toast, func(ctx context.Context, deviceID string) error {
		return a.service.PauseTeam(ctx, deviceID, next)
	}, nil)
}

func (a *client) triggerTeamBriefing() {
	a.runTeamMutation("已请求团队简报", func(ctx context.Context, deviceID string) error {
		_, err := a.service.RequestTeamBriefing(ctx, deviceID, "")
		return err
	}, nil)
}

func (a *client) markTeamRead(channelSlug string) {
	toast := "已全部标记已读"
	if channelSlug != "" {
		toast = "已标记频道已读"
	}
	a.runTeamMutation(toast, func(ctx context.Context, deviceID string) error {
		return a.service.MarkTeamFeedRead(ctx, deviceID, channelSlug)
	}, nil)
}

func (a *client) sendBriefingFeedback(feedID string, useful bool) {
	toast := "已标记有帮助"
	if !useful {
		toast = "已标记不重要，将降低提醒频次"
	}
	a.runTeamMutation(toast, func(ctx context.Context, deviceID string) error {
		return a.service.TeamBriefingFeedback(ctx, deviceID, feedID, useful)
	}, nil)
}

func (a *client) teamMarkdownDoc(key, content string) *markdown.Doc {
	if a.team.docs == nil {
		a.team.docs = make(map[string]*markdown.Doc)
	}
	doc := a.team.docs[key]
	if doc == nil {
		doc = markdown.New(content).CodeBlockWrap(true)
		a.team.docs[key] = doc
		return doc
	}
	if doc.Source() != content {
		doc.SetSource(content)
	}
	return doc
}

// The scheduler reconciles jobs every few seconds. Show newer session state
// in the list and overview without mutating the service's cached snapshot.
func (a *client) teamJobForDisplay(j domain.Job) domain.Job {
	s := &a.team.session.session
	if s.ID == "" || s.ID != j.TaskID || !s.Updated.After(j.LastActivityAt) {
		return j
	}
	switch j.Status {
	case "scheduled", "attention", "input":
		// These are scheduler states that the session log cannot infer.
		return j
	}
	j.Status, j.Summary, j.LastActivityAt = s.Status, s.Summary, s.Updated
	return j
}

func (a *client) teamJobBuckets() (running, queued, recent []domain.Job) {
	for _, j := range a.team.snapshot.State.Jobs {
		j = a.teamJobForDisplay(j)
		if j.JudgeDecisionID != "" || j.Status == "proposed" {
			continue
		}
		if j.Status == "scheduled" && j.IntervalMinutes > 0 && (!j.Enabled || j.NextRun.After(time.Now())) {
			continue
		}
		switch j.Status {
		case "running", "dispatching", "cancelling":
			running = append(running, j)
		case "ready", "queued", "scheduled", "delegated", "waiting", "blocked":
			if j.Enabled || domain.Busy(j.Status) {
				queued = append(queued, j)
			} else {
				recent = append(recent, j)
			}
		default:
			recent = append(recent, j)
		}
	}
	slices.SortStableFunc(recent, func(a, b domain.Job) int {
		return teamJobActivityTime(b).Compare(teamJobActivityTime(a))
	})
	return running, queued, recent[:min(12, len(recent))]
}

func teamJobActivityTime(j domain.Job) time.Time {
	if !j.LastActivityAt.IsZero() {
		return j.LastActivityAt
	}
	return j.CreatedAt
}

func teamJobAge(j domain.Job) string {
	t := teamJobActivityTime(j)
	if t.IsZero() {
		return teamJobStatusLabel(j.Status)
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时", int(d.Hours()))
	default:
		return t.Local().Format("01-02")
	}
}

func teamJobStatusLabel(status string) string {
	if status == "archived" {
		return "已归档"
	}
	switch status {
	case "running":
		return "运行中"
	case "cancelling":
		return "取消中"
	case "dispatching":
		return "派发中"
	case "queued", "ready", "scheduled":
		return "排队中"
	case "delegated":
		return "等待子任务"
	case "blocked":
		return "等待设备"
	case "waiting":
		return "等待 CI"
	case "input":
		return "待决策"
	case "paused":
		return "已暂停"
	case "completed":
		return "已完成"
	case "failed":
		return "失败"
	case "cancelled":
		return "已取消"
	case "proposed":
		return "待批准"
	default:
		return cmp.Or(status, "未知")
	}
}

func (a *client) teamMembers() []domain.Member {
	if a.team.snapshot.State.Engine == domain.HubEngine || len(a.team.snapshot.State.Members) > 0 {
		return a.team.snapshot.State.Members
	}
	return domain.DefaultMembers()
}

func (a *client) teamMemberForJob(j domain.Job) string {
	return j.MemberName(a.teamMembers())
}

func (a *client) teamMemberForDecision(d domain.Decision) string {
	if d.Kind == "menu" {
		return "幕僚长"
	}
	if j, ok := a.findTeamJob(d.JobID); ok {
		return a.teamMemberForJob(j)
	}
	return "协调员"
}

func (a *client) teamMemberBusy(memberID string) bool {
	for _, j := range a.team.snapshot.State.Jobs {
		j = a.teamJobForDisplay(j)
		if j.Status != "running" && j.Status != "dispatching" {
			continue
		}
		if j.MemberID == memberID {
			return true
		}
	}
	return false
}

// formatTeamFeedDisplayText converts legacy/raw team JSON verdict dumps (such
// as historical "团队返回格式无效：... ```json {\"verdict\":...,\"summary\":...}"
// records, even when truncated mid-JSON) into clean human-readable prose, and
// closes any unclosed fenced code block so syntax highlighting never emits
// unreadable error tokens.
func formatTeamFeedDisplayText(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	body := strings.TrimSpace(strings.TrimPrefix(text, "团队返回格式无效："))
	if summary := extractReadableVerdictSummary(body); summary != "" {
		// Preserve any short human intro written before the fenced JSON block.
		if idx := strings.Index(body, "```"); idx > 0 {
			intro := strings.TrimSpace(body[:idx])
			if intro != "" && !strings.Contains(summary, intro) {
				return intro + "\n\n" + summary
			}
		}
		return summary
	}
	// If a fenced code block was truncated without a closing fence, neutralize
	// the language tag so chroma doesn't paint unclosed JSON strings white.
	if strings.Count(text, "```")%2 == 1 {
		if idx := strings.LastIndex(text, "```"); idx >= 0 {
			after := text[idx+3:]
			if nl := strings.IndexByte(after, '\n'); nl >= 0 {
				text = text[:idx+3] + after[nl:] + "\n```"
			} else {
				text += "\n```"
			}
		}
	}
	return text
}

func extractReadableVerdictSummary(body string) string {
	if !strings.Contains(body, `"verdict"`) || !strings.Contains(body, `"summary"`) {
		return ""
	}
	// Extract the JSON string value for "summary": "..." even if the tail of
	// the JSON object was truncated before its closing brace.
	key := `"summary"`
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
			return strings.TrimSpace(out.String())
		}
		out.WriteByte(ch)
	}
	// Even if truncated mid-summary, return the decoded prose rather than raw JSON.
	if s := strings.TrimSpace(out.String()); s != "" {
		return s + "…"
	}
	return ""
}

func (s *mobileTeamState) switchChatDraft() {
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
