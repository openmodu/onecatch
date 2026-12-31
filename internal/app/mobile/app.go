// Package mobile is the Keel client for paired OneCatch desktops.
package mobile

import (
	"cmp"
	"context"
	"errors"
	"log"
	"net"
	"net/url"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/markdown"
	"github.com/dyike/keel/ui/window"
	accessui "github.com/openmodu/onecatch/internal/app/access"
	"github.com/openmodu/onecatch/internal/domain/harnesses"
	"github.com/openmodu/onecatch/internal/platform/landiscovery"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type screen int

const (
	pairing screen = iota
	inbox
	compose
	conversation
	usage
)

type runMenuMode int

const (
	runMenuActions runMenuMode = iota
	runMenuStatus
	runMenuAccess
	runMenuRename
	runMenuConfirmDelete
)

type runMenuState struct {
	open               bool
	run                mobile.RunView
	mode               runMenuMode
	titleDraft         string
	fromDetail         bool
	renameFocusPending bool
}

type queuedEditState struct {
	teamTaskID   string
	original     string
	open         bool
	id           string
	draft        string
	focusPending bool
}

type composePickerKind int

const (
	composePickerNone composePickerKind = iota
	composePickerProject
	composePickerAccess
	composePickerRunAccess
	composePickerRuntime
	composePickerAgent
	composePickerModel
	composePickerEffort
	composePickerWorktree
)

type client struct {
	sheet                   sheetMotion
	service                 *mobile.Service
	win                     *window.Window
	prefsPath               string
	prefs                   mobilePrefs
	nearby                  []landiscovery.Candidate
	searching               bool
	mode                    string // "", "team"
	modeSlide               el.AnimatedFloat
	modeSlideInit           bool
	modeTrackW              float32
	phoneNav                phoneNavigation
	page                    screen
	team                    mobileTeamState
	devices                 []worker.Info
	deviceStatuses          map[string]deviceStatus
	cancelChecks            context.CancelFunc
	device                  worker.Info
	host                    mobile.HostSnapshot
	address, code, problem  string
	busy, confirmStop       bool
	queuedMenuID            string
	confirmRecallID         string
	confirmRecallTaskID     string
	confirmRecallText       string
	stale, dark             bool
	composeSandbox          string
	accessRun               mobile.RunView
	project, harness, draft string
	model, reasoningEffort  string
	worktreeMode            string
	worktreeID              string
	worktreeBranch          string
	composeOpts             worker.ComposeOptions
	composeLoading          bool
	composeReqGen           uint64
	composePicker           composePickerKind
	composeProjectLocked    bool
	composeProjectPillW     float32
	composeRuntimePillW     float32
	composeLayoutW          float32
	composeFullH            float32
	composeEffortSlider     *kit.SliderView
	customModelDraft        string
	customModelOpen         bool
	customModelFocusPending bool
	collapsedProjects       map[string]bool
	projectLimits           map[string]int
	inboxPull               inboxPullGesture
	teamPull                inboxPullGesture
	inboxOffset             float32
	detailSlide             detailSlide
	replyGrowth             replyGrowth
	hideSidebar             bool
	overlayDrawerOpen       bool
	hostMenuOpen            bool
	drawer                  sidebarMotion
	sidebarSyncing          bool
	sidebarProblem          string
	sidebarGen              uint64
	replyDrafts             map[string]replyDraft
	pairInputFocused        bool
	pairScrollSeq           int
	lastViewportH           int
	run                     mobile.RunView
	replyProfile            *replyProfile
	messages                []message
	messageKeys             []string
	streamTrack             messageStreamTrack
	expanded                map[string]bool
	toolRowOpen             map[string]bool
	liveStepsCollapsed      map[string]bool
	stepsCollapsed          map[string]bool
	fullTools               map[string]bool
	toolDocs                map[string]*markdown.Doc
	taps                    map[string]*reliableTapState
	runMenu                 runMenuState
	queuedEdit              queuedEditState
	toast                   string
	toastTimer              *time.Timer
	opening                 bool
	pendingImages           []pendingImage
	remoteImages            map[string]*remoteImageState
	imagePreview            imagePreviewState
	usageItems              []agentrun.AccountUsage
	usageFilter             string
	usageRangeDays          int
	usageSelectedDay        string
	usageLoading            bool
	usageChecking           bool
	usageNextCheck          time.Time
	usageLoadedFor          string
	usageErr                string
	usageReqGen             uint64
	scroll                  *kit.MessageScrollerView
	poll                    *time.Timer
	stopStream              context.CancelFunc
	streamRetry             time.Time
	pollFailures            int
	unfocused               bool
	syncing                 bool
	inboxInFlight           bool
	generation              uint64
}

func Run(root string) {
	configureMobileMemoryBudget()
	syncLocalTimezone()
	s, err := mobile.NewService(root)
	if err != nil {
		log.Fatal(err)
	}
	locale.Apply(locale.Chinese())
	loadMobileFonts()
	el.SetScrollbarDefault(el.ScrollbarHover)
	prefs := loadMobilePrefs(root)
	dark := resolveDarkTheme(prefs.Theme, window.SystemAppearance() == window.AppearanceDark)
	applyTheme(dark)
	a := &client{
		service:           s,
		prefsPath:         mobilePrefsPath(root),
		prefs:             prefs,
		mode:              prefs.Mode,
		dark:              dark,
		collapsedProjects: prefs.CollapsedProjects,
	}
	a.devices, err = s.ListWorkers(context.Background())
	if err != nil {
		a.problem = "无法读取已配对的电脑"
	}
	if len(a.devices) > 0 {
		selected := a.devices[0]
		if prefs.LastDeviceID != "" {
			for _, d := range a.devices {
				if d.ID == prefs.LastDeviceID {
					selected = d
					break
				}
			}
		}
		a.selectHost(selected)
	}
	a.win = window.Open(window.Options{Title: "OneCatch", Width: 390, Height: 820, EdgeToEdge: true, Content: &mobileRoot{a, el.Root(a)}})
	syncSystemBars(a.win, ui.canvas)
	window.MainWithOptions(window.MainOptions{OnQuit: s.Close})
}

// Register Android Back only inside a detail screen. At the top level
// leave it to the OS, including its normal background/resume behavior.
type mobileRoot struct {
	client *client
	*el.RootWidget
}

func (m *mobileRoot) dismissTopmostOverlay() bool {
	a := m.client
	if m.RootWidget.HasTouchOverlay() {
		m.RootWidget.DismissTouchOverlay()
		return true
	}
	if a.imagePreview.open {
		a.closeImagePreview()
		return true
	}
	if a.composePicker != composePickerNone {
		a.composePicker = composePickerNone
		return true
	}
	if a.confirmRecallID != "" {
		a.confirmRecallID = ""
		a.confirmRecallText, a.confirmRecallTaskID = "", ""
		return true
	}
	if a.queuedEdit.open {
		a.closeQueuedEdit()
		return true
	}
	if a.runMenu.open {
		a.closeRunMenu()
		return true
	}
	if a.queuedMenuID != "" {
		a.queuedMenuID = ""
		return true
	}
	if a.confirmStop {
		a.confirmStop = false
		return true
	}
	if a.hostMenuOpen {
		a.closeHostMenu()
		return true
	}
	if a.dismissTeamOverlay() {
		return true
	}
	if a.overlayDrawerOpen {
		a.overlayDrawerOpen = false
		return true
	}
	return false
}

func (m *mobileRoot) hasModalOverlay() bool {
	return m.RootWidget.HasTouchOverlay() || m.client.hasSheetOrPreview()
}

func (a *client) hasSheetOrPreview() bool {
	return a.imagePreview.open ||
		a.composePicker != composePickerNone ||
		a.queuedEdit.open ||
		a.confirmRecallID != "" ||
		a.confirmStop ||
		a.runMenu.open ||
		a.hostMenuOpen ||
		a.team.hasOverlay()
}

func (m *mobileRoot) Layout(gtx core.C) core.D {
	a := m.client
	// Scale text once at the root, including Markdown, measurement and editors.
	// Keep the system's preferred text scaling and the original touch geometry.
	safe := a.safeInsets()
	usableW := float32(gtx.Constraints.Max.X)/max(1, gtx.Metric.PxPerDp) - safe.Left - safe.Right
	if sidebarWidth(usableW) > 0 {
		gtx.Metric.PxPerSp *= 17.0 / bodySize
	}
	if a.win != nil {
		a.setForeground(a.win.Focused())
	}
	hasOverlay := m.hasModalOverlay() || a.queuedMenuID != "" || a.confirmStop || a.overlayDrawerOpen
	teamCanBack := a.inTeamMode() && a.page != pairing && a.page != usage && a.teamCanGoBack()
	if hasOverlay || teamCanBack || a.page == conversation || a.page == compose || a.page == usage || a.page == pairing && a.device.ID != "" {
		if ev, ok := gtx.Event(key.Filter{Name: key.NameBack}); ok {
			if k, ok := ev.(key.Event); ok && k.State == key.Press {
				core.Call(gtx, func() {
					if m.dismissTopmostOverlay() {
						return
					}
					if a.inTeamMode() && a.page != pairing && a.page != usage {
						a.teamBack()
						return
					}
					if a.page == conversation {
						a.back()
					} else if !a.busy {
						a.finishBack()
					}
				})
			}
		}
	}
	// iPad hardware keyboard shortcuts: Escape closes modals/drawers, Cmd/Ctrl+Enter
	// submits drafts, Cmd+N starts/focuses a new task, and Cmd+\ toggles the sidebar.
	if hasOverlay {
		if ev, ok := gtx.Event(key.Filter{Name: key.NameEscape}); ok {
			if k, ok := ev.(key.Event); ok && k.State == key.Press {
				core.Call(gtx, func() { _ = m.dismissTopmostOverlay() })
			}
		}
	}
	if !m.hasModalOverlay() {
		if ev, ok := gtx.Event(
			key.Filter{Name: key.NameReturn, Required: key.ModCommand},
			key.Filter{Name: key.NameEnter, Required: key.ModCommand},
			key.Filter{Name: key.NameReturn, Required: key.ModCtrl},
			key.Filter{Name: key.NameEnter, Required: key.ModCtrl},
			key.Filter{Name: "N", Required: key.ModCommand},
			key.Filter{Name: "\\", Required: key.ModCommand},
		); ok {
			if k, ok := ev.(key.Event); ok && k.State == key.Press {
				core.Call(gtx, func() {
					switch k.Name {
					case key.NameReturn, key.NameEnter:
						inboxComposer := a.page == inbox && a.usesWorkspaceShell(usableW) && len(a.host.Projects) > 0
						canSend := !a.inTeamMode() && !a.busy && !a.stale && a.hasDraft() &&
							(a.page == conversation || a.page == compose || inboxComposer)
						if canSend {
							a.send()
						}
					case "N":
						if !a.busy && a.device.ID != "" && len(a.host.Projects) > 0 {
							a.openOrFocusCompose("")
						}
					case "\\":
						if a.usesWorkspaceShell(usableW) {
							a.toggleSidebar(usableW)
						}
					}
				})
			}
		}
	}
	return m.RootWidget.Layout(gtx)
}

// Work returns a commit that runs under Keel's frame lock. Capture all input
// before starting the goroutine. A navigation invalidates outstanding reads.
type commit func()

func (a *client) request(work func(context.Context) (commit, error)) {
	a.requestWithTimeout(20*time.Second, work)
}

func (a *client) requestWithTimeout(timeout time.Duration, work func(context.Context) (commit, error)) {
	if a.busy {
		return
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	a.stopPoll()
	a.busy = true
	a.problem = ""
	generation := a.generation
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		apply, err := work(ctx)
		core.UpdateIf(func() bool {
			if a.generation != generation {
				return false
			}
			a.busy = false
			if apply != nil {
				apply()
			}
			if err != nil {
				a.problem = err.Error()
			}
			return true
		})
	}()
}

func (a *client) stopPoll() {
	a.generation++
	if a.stopStream != nil {
		a.stopStream()
		a.stopStream = nil
	}
	a.pollFailures = 0
	a.syncing = false
	a.inboxInFlight = false
	if a.poll != nil {
		a.poll.Stop()
		a.poll = nil
	}
}

func (a *client) navigate(p screen) {
	a.stopPoll()
	if p == pairing || p == usage {
		a.stopTeamPoll()
	}
	a.detailSlide = detailSlide{}
	a.replyGrowth = replyGrowth{}
	if a.page == inbox && p == conversation && !el.ReducedMotion() {
		a.detailSlide.active = true
	}
	if a.page == conversation && p != conversation {
		a.saveReplyDraft()
	}
	if p == pairing && a.device.ID == "" {
		a.hideSidebar = false
	}
	a.overlayDrawerOpen = false
	a.hostMenuOpen = false
	a.page = p
	a.composeSandbox = ""
	a.accessRun = mobile.RunView{}
	a.checkDevices()
	a.inboxPull = inboxPullGesture{}
	a.replyProfile = nil
	a.busy = false
	a.problem = ""
	a.confirmStop = false
	a.queuedMenuID = ""
	a.confirmRecallID = ""
	a.confirmRecallText, a.confirmRecallTaskID = "", ""
	a.stale = false
	a.draft = ""
	a.pendingImages = nil
	a.composePicker = composePickerNone
	a.composeProjectLocked = false
	a.closeRunMenu()
	a.closeQueuedEdit()
	a.closeImagePreview()
	if p != conversation {
		a.scroll = nil
		a.run = mobile.RunView{}
		a.messages = nil
		a.remoteImages = nil
		a.expanded = nil
		a.toolRowOpen = nil
		a.liveStepsCollapsed = nil
		a.stepsCollapsed = nil
		a.fullTools = nil
		a.toolDocs = nil
		a.opening = false
	}
}

func endpoint(input string) (string, error) {
	raw := strings.TrimSpace(input)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("请输入电脑上的 HTTPS 地址和端口")
	}
	if u.Port() == "" {
		u.Host = net.JoinHostPort(u.Hostname(), "9232")
	}
	return "https://" + u.Host, nil
}

func (a *client) discover() {
	if a.busy {
		return
	}
	a.searching = true
	a.nearby = nil
	a.request(func(ctx context.Context) (commit, error) {
		found, err := landiscovery.Browse(ctx)
		if err != nil || len(found) == 0 {
			err = errors.New("未发现电脑，请手动输入地址")
		}
		return func() { a.searching = false; a.nearby = found }, err
	})
}

func (a *client) pair() {
	if a.busy {
		return
	}
	addr, err := endpoint(a.address)
	if err != nil {
		a.problem = err.Error()
		return
	}
	code := strings.TrimSpace(a.code)
	if code == "" {
		a.problem = "请输入电脑上显示的配对码"
		return
	}
	a.request(func(ctx context.Context) (commit, error) {
		device, err := a.service.PairWorker(ctx, addr, code)
		if err != nil {
			return nil, errors.New("配对失败，请检查地址、网络和配对码是否有效")
		}
		return func() {
			a.code, a.address = "", ""
			a.nearby = nil
			a.devices = slices.DeleteFunc(a.devices, func(d worker.Info) bool { return d.ID == device.ID })
			a.devices = append(a.devices, device)
			a.selectHost(device)
		}, nil
	})
}

func (a *client) selectHost(device worker.Info) {
	a.navigate(inbox)
	a.device = device
	a.streamRetry = time.Time{}
	a.projectLimits = nil
	a.replyDrafts = nil
	a.inboxOffset = 0
	a.phoneNav = phoneNavigation{}
	a.sidebarSyncing = false
	a.sidebarProblem = ""
	a.sidebarGen++
	a.host = mobile.HostSnapshot{Runs: a.service.CachedHostRuns(device.ID)}
	a.usageItems = nil
	a.usageFilter = ""
	a.usageSelectedDay = ""
	a.usageLoadedFor = ""
	a.usageErr = ""
	a.usageLoading = false
	a.usageChecking = false
	a.usageNextCheck = time.Time{}
	a.usageReqGen++
	a.resetTeamForHost(device.ID)
	if device.ID != "" && a.prefs.LastDeviceID != device.ID {
		a.prefs.LastDeviceID = device.ID
		a.savePrefs()
	}
	a.refresh()
	if device.ID != "" && a.service != nil {
		a.refreshTeam(false)
	}
}

func (a *client) openUsage() {
	if a.page == usage || a.busy {
		return
	}
	if a.page == inbox {
		// Usage is a sibling of the two home views. Keep their drafts and
		// attachments, and remember which view the system Back key returns to.
		a.stopPoll()
		a.stopTeamPoll()
		a.inboxPull = inboxPullGesture{}
		a.overlayDrawerOpen = false
		a.page = usage
	} else {
		a.navigate(usage)
	}
	if a.usageRangeDays != 30 {
		a.usageRangeDays = 14
	}
	if a.usageLoadedFor != a.device.ID && a.service != nil {
		a.usageItems = a.service.CachedAccountUsage(a.device.ID)
		a.usageLoadedFor = a.device.ID
	}
	if !time.Now().Before(a.usageNextCheck) {
		a.loadUsage(false)
	}
}

func (a *client) loadUsage(refresh bool) {
	if a.usageLoading || (a.usageChecking && !refresh) || a.service == nil || a.device.ID == "" {
		return
	}
	a.usageReqGen++
	gen := a.usageReqGen
	service, workerID := a.service, a.device.ID
	// A local snapshot is usable immediately. A silent check should never
	// disable the explicit refresh button or replace the board with a spinner.
	a.usageChecking = true
	a.usageLoading = refresh || len(a.usageItems) == 0
	a.usageErr = ""
	go func() {
		items, err := service.AccountUsage(workerID, refresh)
		core.UpdateIf(func() bool {
			if a.usageReqGen != gen || a.device.ID != workerID {
				return false
			}
			visible := a.page == usage
			loading := a.usageLoading
			a.usageLoading = false
			a.usageChecking = false
			if err != nil {
				if loading {
					a.usageErr = "用量刷新失败，请稍后重试"
				}
				return visible && loading
			}
			// Revisit the desktop cache on a later visit, without polling
			// or issuing requests on every tab switch.
			a.usageNextCheck = time.Now().Add(time.Minute)
			changed := loading || !reflect.DeepEqual(a.usageItems, items)
			a.usageItems = items
			a.usageLoadedFor = workerID
			return visible && changed
		})
	}()
}

func (a *client) refresh() {
	if a.busy || a.syncing || a.inboxInFlight {
		return
	}
	a.stopPoll()
	a.problem = ""
	a.sidebarProblem = ""
	a.syncInbox(true)
}

// refreshSidebar updates the session/project sidebar without interrupting an
// active conversation stream, usage fetch, or compose draft on iPad split view.
func (a *client) refreshSidebar() {
	if a.page == inbox {
		a.refresh()
		return
	}
	if a.sidebarSyncing || a.service == nil || a.device.ID == "" {
		return
	}
	a.sidebarGen++
	gen := a.sidebarGen
	id := a.device.ID
	a.sidebarSyncing = true
	a.sidebarProblem = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		host, err := a.service.RefreshHost(ctx, id)
		for i, run := range host.Runs {
			host.Runs[i].Category = sessionCategory(run)
		}
		core.UpdateIf(func() bool {
			if gen != a.sidebarGen || a.device.ID != id {
				return false
			}
			a.sidebarSyncing = false
			if err != nil {
				var remote worker.RemoteError
				if errors.As(err, &remote) && remote.Code == "worker_unauthorized" {
					a.sidebarProblem = accessDeniedNotice
				} else if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &remote) && remote.Code == "worker_unavailable") {
					a.sidebarProblem = reconnectNotice
				} else {
					a.sidebarProblem = syncErrorNotice
				}
				return true
			}
			a.sidebarProblem = ""
			a.host = host
			if a.runMenu.open || a.composePicker == composePickerRunAccess {
				for i := range host.Runs {
					a.syncRunActions(&host.Runs[i])
				}
			}
			a.rememberProjectNames()
			return true
		})
	}()
}

func (a *client) inboxPollInterval() time.Duration {
	for _, r := range a.host.Runs {
		if r.Status == "running" || r.Status == "queued" || r.Status == "dispatching" {
			return 3 * time.Second
		}
	}
	return 8 * time.Second
}

func sameHostSnapshot(left, right mobile.HostSnapshot) bool {
	if left.DefaultRuntime != right.DefaultRuntime ||
		left.DefaultSandbox != right.DefaultSandbox ||
		left.TeamSupported != right.TeamSupported ||
		len(left.Projects) != len(right.Projects) ||
		len(left.Runtimes) != len(right.Runtimes) ||
		len(left.Runs) != len(right.Runs) {
		return false
	}
	for k, v := range left.Runtimes {
		if right.Runtimes[k] != v {
			return false
		}
	}
	for i := range left.Projects {
		if left.Projects[i] != right.Projects[i] {
			return false
		}
	}
	for i := range left.Runs {
		a, b := left.Runs[i], right.Runs[i]
		sameWT := (a.Worktree == nil && b.Worktree == nil) ||
			(a.Worktree != nil && b.Worktree != nil && *a.Worktree == *b.Worktree)
		if a.ID != b.ID || a.ConversationID != b.ConversationID ||
			a.WorkspaceID != b.WorkspaceID || a.Runtime != b.Runtime ||
			a.Title != b.Title || a.Category != b.Category ||
			a.Status != b.Status || a.Sandbox != b.Sandbox ||
			a.Model != b.Model || a.ReasoningEffort != b.ReasoningEffort ||
			a.Branch != b.Branch || !sameWT || a.TurnCount != b.TurnCount ||
			a.Error != b.Error || len(a.Queued) != len(b.Queued) ||
			!a.UpdatedAt.Equal(b.UpdatedAt) {
			return false
		}
	}
	return true
}

func (a *client) syncInbox(showBusy bool) {
	if a.service == nil || a.device.ID == "" || a.inboxInFlight {
		return
	}
	id, generation := a.device.ID, a.generation
	a.inboxInFlight = true
	if showBusy {
		a.syncing = true
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		host, err := a.service.RefreshHost(ctx, id)
		for i, run := range host.Runs {
			host.Runs[i].Category = sessionCategory(run)
		}
		core.UpdateIf(func() bool {
			if generation != a.generation {
				return false
			}
			a.inboxInFlight = false
			wasSyncing := a.syncing
			a.syncing = false
			if err != nil {
				var remote worker.RemoteError
				if errors.As(err, &remote) && remote.Code == "worker_unauthorized" {
					host.Projects = nil
					a.host = host
				} else {
					// Preserve previously loaded projects/runtimes across transient
					// disconnects so the workspace doesn't falsely claim no projects exist.
					if len(host.Projects) == 0 && len(a.host.Projects) > 0 {
						host.Projects = a.host.Projects
					}
					if len(host.Runtimes) == 0 && len(a.host.Runtimes) > 0 {
						host.Runtimes = a.host.Runtimes
					}
					a.host = host
				}
				return a.syncFailed(err) || wasSyncing
			}
			changed := wasSyncing || a.sidebarProblem != "" || a.problem != "" || !sameHostSnapshot(a.host, host)
			a.sidebarProblem = ""
			a.host = host
			if a.runMenu.open || a.composePicker == composePickerRunAccess {
				for i := range host.Runs {
					a.syncRunActions(&host.Runs[i])
				}
			}
			a.syncRecovered()
			a.rememberProjectNames()
			a.ensureDefaultCompose()
			a.syncComposeWorktree()
			if a.page == inbox && !a.inTeamMode() && !a.unfocused && a.device.ID != "" {
				a.scheduleSync(a.inboxPollInterval())
			}
			return changed
		})
	}()
}

func (a *client) back() {
	if a.page == conversation && !el.ReducedMotion() {
		if !a.detailSlide.back {
			a.stopPoll()
			a.detailSlide.reverse()
		}
		return
	}
	a.finishBack()
}

func (a *client) finishBack() {
	if a.page == usage {
		a.switchMode(a.mode)
		return
	}
	a.navigate(inbox)
	if a.device.ID != "" {
		if a.inTeamMode() {
			a.refreshTeam(false)
		} else {
			a.refresh()
		}
	}
}

func (a *client) toggleTheme() {
	a.dark = !a.dark
	if a.dark {
		a.prefs.Theme = "dark"
	} else {
		a.prefs.Theme = "light"
	}
	a.savePrefs()
	applyTheme(a.dark)
	syncSystemBars(a.win, ui.canvas)
}

func (a *client) open(run mobile.RunView) {
	a.navigate(conversation)
	a.scroll = kit.MessageScroller(nil, 92, a.row).LatestLabel("回到底部").
		LatestRenderer(func(button *kit.ButtonView) *kit.ButtonView {
			return button.Variant(kit.ButtonPrimary)
		})
	a.expanded = make(map[string]bool)
	a.opening = true
	a.messages = nil
	a.messageKeys = nil
	a.streamTrack = messageStreamTrack{}
	a.run = run
	a.restoreReplyDraft(run)
	a.read(false)
}

func (a *client) read(earlier bool) {
	if !earlier && a.replyProfile != nil && a.replyProfile.failed {
		a.replyProfile = nil
	}
	id := a.run.ID
	a.request(func(context.Context) (commit, error) {
		load := a.service.GetRun
		if earlier {
			load = a.service.LoadEarlierRun
		}
		view, err := load(id)
		if err != nil {
			return func() {
				a.stale = true
				a.opening = false
				if view.ID == id && view.WorkerID == a.device.ID {
					a.run = view
					a.setMessages()
				}
				a.syncFailed(err)
			}, nil
		}
		return func() { a.show(view) }, nil
	})
}

// Inherited settings are display-only. Keep them separate from the run so
// polling does not erase them or turn them into explicit overrides.
type replyProfile struct {
	workerID, workspaceID, runtime string
	model, effort                  string
	failed                         bool
}

func (a *client) loadReplyProfile() {
	r := a.run
	if a.service == nil || r.WorkerID == "" || r.WorkspaceID == "" || r.Runtime == "" {
		a.replyProfile = nil
		return
	}
	if p := a.replyProfile; p != nil && p.workerID == r.WorkerID && p.workspaceID == r.WorkspaceID && p.runtime == string(r.Runtime) {
		return
	}
	a.replyProfile = nil
	if r.Model != "" && r.ReasoningEffort != "" && r.ReasoningEffort != "default" {
		return
	}
	p := &replyProfile{workerID: r.WorkerID, workspaceID: r.WorkspaceID, runtime: string(r.Runtime)}
	a.replyProfile = p
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		opts, err := a.service.ComposeOptions(ctx, p.workerID, p.workspaceID, p.runtime)
		core.UpdateIf(func() bool {
			if a.replyProfile != p {
				return false
			}
			if err != nil {
				p.failed = true
				return false
			}
			before := a.replyHint()
			p.model, p.effort = opts.DefaultModel, opts.DefaultEffort
			return before != a.replyHint()
		})
	}()
}

// sameRunStreamView compares two RunView snapshots without reflection-heavy
// DeepEqual allocations on 200-event streaming transcripts.
func sameRunStreamView(left, right mobile.RunView) bool {
	if left.ID != right.ID || left.Status != right.Status || left.Title != right.Title ||
		left.Error != right.Error || left.Sandbox != right.Sandbox ||
		left.Model != right.Model || left.ReasoningEffort != right.ReasoningEffort ||
		left.Branch != right.Branch || left.EventsOffset != right.EventsOffset ||
		left.EventsTotal != right.EventsTotal ||
		!left.UpdatedAt.Equal(right.UpdatedAt) ||
		len(left.Events) != len(right.Events) || len(left.Queued) != len(right.Queued) {
		return false
	}
	if (left.Result == nil) != (right.Result == nil) {
		return false
	}
	if left.Result != nil && *left.Result != *right.Result {
		return false
	}
	for i := range left.Queued {
		if left.Queued[i].ID != right.Queued[i].ID ||
			left.Queued[i].Text != right.Queued[i].Text ||
			left.Queued[i].CanSteer != right.Queued[i].CanSteer {
			return false
		}
	}
	for i := range left.Events {
		a, b := left.Events[i], right.Events[i]
		if a.Kind != b.Kind || a.StreamID != b.StreamID || a.Phase != b.Phase ||
			a.Revision != b.Revision || a.Failed != b.Failed || a.Text != b.Text {
			return false
		}
	}
	return true
}

func (a *client) show(view mobile.RunView) {
	a.stale = false
	a.pollFailures = 0
	a.run = view
	// Mirror live conversation state back into the inbox/sidebar list immediately
	// so status badges stay fresh without waiting for the next RefreshHost round trip.
	convKey := conversationKey(view)
	for i := range a.host.Runs {
		if a.host.Runs[i].ID == view.ID || (convKey != "" && conversationKey(a.host.Runs[i]) == convKey) {
			a.host.Runs[i].Status = view.Status
			if view.Title != "" {
				a.host.Runs[i].Title = view.Title
			}
			if !view.UpdatedAt.IsZero() {
				a.host.Runs[i].UpdatedAt = view.UpdatedAt
			}
			if view.TurnCount > 0 {
				a.host.Runs[i].TurnCount = view.TurnCount
			}
			a.host.Runs[i].Error = view.Error
			if view.Sandbox != "" {
				a.host.Runs[i].Sandbox = view.Sandbox
			}
			if view.Model != "" {
				a.host.Runs[i].Model = view.Model
			}
			if view.Branch != "" {
				a.host.Runs[i].Branch = view.Branch
			}
			if view.Worktree != nil {
				a.host.Runs[i].Worktree = view.Worktree
			}
			a.host.Runs[i].Queued = view.Queued
			a.host.Runs[i].Category = sessionCategory(a.host.Runs[i])
			break
		}
	}
	a.syncRunActions(&view)
	if a.queuedMenuID != "" {
		stillQueued := false
		for _, q := range view.Queued {
			if q.ID == a.queuedMenuID {
				stillQueued = true
				break
			}
		}
		if !stillQueued {
			a.queuedMenuID = ""
		}
	}
	a.loadReplyProfile()
	a.setMessages()
	if a.opening {
		a.opening = false
		a.scroll.ScrollToEnd()
	}
	if a.poll != nil {
		a.poll.Stop()
		a.poll = nil
	}
	a.followRun()
}

// Use the existing HTTPS read loop on older hosts and during reconnects.
// Only the visible running conversation owns a socket.
func (a *client) followRun() {
	if a.run.Status != "running" || a.unfocused || a.stopStream != nil {
		return
	}
	if !a.run.Shared || a.service == nil || a.run.WorkerID == "" || time.Now().Before(a.streamRetry) {
		a.scheduleSync(1500 * time.Millisecond)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.stopStream = cancel
	generation, workerID, id := a.generation, a.run.WorkerID, a.run.ID
	go func() {
		// Coalesce bursty streaming deltas to ~90ms so Markdown shaping and
		// transcript rebuilds run at ~11 Hz instead of 40-60 Hz on mobile CPUs,
		// while delivering the first update and terminal status changes immediately.
		const streamCoalesce = 90 * time.Millisecond
		var (
			mu        sync.Mutex
			pending   mobile.RunView
			hasPend   bool
			lastFlush time.Time
			timer     *time.Timer
		)
		flush := func() {
			mu.Lock()
			if !hasPend {
				mu.Unlock()
				return
			}
			view := pending
			hasPend = false
			lastFlush = time.Now()
			if timer != nil {
				timer.Stop()
				timer = nil
			}
			mu.Unlock()
			core.UpdateIf(func() bool {
				if generation != a.generation || sameRunStreamView(a.run, view) {
					return false
				}
				a.show(view)
				return true
			})
		}
		err := a.service.WatchRun(ctx, workerID, id, func(view mobile.RunView) {
			mu.Lock()
			pending = view
			hasPend = true
			elapsed := time.Since(lastFlush)
			if view.Status != "running" || lastFlush.IsZero() || elapsed >= streamCoalesce {
				mu.Unlock()
				flush()
				return
			}
			if timer == nil {
				timer = time.AfterFunc(streamCoalesce-elapsed, flush)
			}
			mu.Unlock()
		})
		flush()
		core.UpdateIf(func() bool {
			if generation != a.generation {
				return false
			}
			cancel()
			a.stopStream = nil
			if err != nil && a.run.Status == "running" {
				a.streamRetry = time.Now().Add(30 * time.Second)
				a.scheduleSync(1500 * time.Millisecond)
			}
			return false
		})
	}()
}

const (
	reconnectNotice    = "连接中断，正在自动重连…"
	accessDeniedNotice = "电脑已拒绝访问，请检查配对授权"
	syncErrorNotice    = "同步失败，请检查电脑上的共享设置"
)

func (a *client) syncFailed(err error) bool {
	var remote worker.RemoteError
	transient := errors.Is(err, context.DeadlineExceeded) || errors.As(err, &remote) && remote.Code == "worker_unavailable"
	if !transient {
		a.pollFailures = 0
		if remote.Code == "worker_unauthorized" {
			a.problem = accessDeniedNotice
		} else {
			a.problem = syncErrorNotice
		}
		a.stale = a.page == conversation
		return true
	}
	a.pollFailures++
	a.scheduleSync(min(30*time.Second, time.Second<<min(5, a.pollFailures)))
	if a.page == conversation && !a.stale && a.pollFailures == 1 {
		return false
	}
	if a.pollFailures > 1 && (a.page == inbox || a.stale) {
		return false
	}
	a.stale = a.page == conversation
	a.problem = reconnectNotice
	return true
}

func (a *client) syncRecovered() {
	a.pollFailures = 0
	a.stale = false
	switch a.problem {
	case reconnectNotice, accessDeniedNotice, syncErrorNotice:
		a.problem = ""
	}
}

func (a *client) toggleHostMenu() {
	if a.busy {
		return
	}
	if len(a.devices) == 0 {
		a.navigate(pairing)
		return
	}
	if a.hostMenuOpen {
		a.closeHostMenu()
		return
	}
	a.hostMenuOpen = true
	a.checkDevices()
}

func (a *client) closeHostMenu() {
	if !a.hostMenuOpen {
		return
	}
	a.hostMenuOpen = false
	if a.page != pairing {
		a.stopDeviceChecks()
	}
}

func (a *client) setForeground(focused bool) {
	wasUnfocused := a.unfocused
	a.unfocused = !focused
	if (a.page == pairing || a.hostMenuOpen) && wasUnfocused != a.unfocused {
		a.checkDevices()
		if a.page == pairing {
			return
		}
	}
	if !focused {
		if a.stopStream != nil {
			a.stopPoll()
		} else if a.poll != nil {
			a.poll.Stop()
			a.poll = nil
		}
		a.stopTeamPoll()
		if !wasUnfocused {
			// Drop heavyweight decoded full-resolution images when backgrounded
			// and return freed Go heap pages to the OS so Android's lmkd does
			// not kill or recreate the Activity under memory pressure.
			if !a.imagePreview.open && len(a.remoteImages) > 0 {
				for _, st := range a.remoteImages {
					if st != nil {
						st.full = paint.ImageOp{}
					}
				}
			}
			go debug.FreeOSMemory()
		}
	}
	if !wasUnfocused || !focused {
		return
	}
	if a.teamVisible() {
		a.refreshTeam(false)
		return
	}
	if a.busy || a.syncing || a.device.ID == "" {
		return
	}
	if a.page == inbox || a.page == conversation && (!a.stale || a.pollFailures > 0) {
		a.stopPoll()
		a.scheduleSync(0)
	}
}

// Timer callbacks enter the frame lock before starting a read. A page change
// invalidates both queued timers and outstanding responses.
func (a *client) scheduleSync(delay time.Duration) {
	generation := a.generation
	a.poll = time.AfterFunc(delay, func() {
		core.UpdateIf(func() bool {
			if generation != a.generation {
				return false
			}
			a.poll = nil
			if a.unfocused || a.win != nil && !a.win.Focused() {
				a.unfocused = true
				return false
			}
			switch a.page {
			case inbox:
				a.syncInbox(false)
			case conversation:
				a.pollRun()
			}
			return false
		})
	})
}

func (a *client) pollRun() {
	id, generation := a.run.ID, a.generation
	a.syncing = true
	go func() {
		fresh, err := a.service.GetRun(id)
		core.UpdateIf(func() bool {
			if generation != a.generation {
				return false
			}
			a.syncing = false
			if err != nil {
				return a.syncFailed(err)
			}
			wasStale := a.stale
			a.syncRecovered()
			if !wasStale && sameRunStreamView(a.run, fresh) {
				a.followRun()
				return false
			}
			a.show(fresh)
			return true
		})
	}()
}

// describeActionError turns a host response into a clear user message and
// reports whether delivery was uncertain (network/timeout) and requires resync.
// Explicit HTTP 4xx policy rejections (e.g. phone_read_only) must surface
// their reason without locking the composer behind stale reconnect UI.
func describeActionError(err error, fallback string) (string, bool) {
	var remote worker.RemoteError
	if !errors.As(err, &remote) {
		return fallback, true
	}
	switch remote.Code {
	case "mobile_session_missing":
		return "找不到可恢复的原会话，消息未发送。请检查连接的电脑和项目。", false
	case "mobile_conversation_busy":
		return "请等待当前轮次结束后再发送", false
	case "phone_sandbox_unsupported":
		return "电脑端暂不支持自定义会话权限，请更新电脑端后重试", false
	case "worker_unauthorized":
		return accessDeniedNotice, false
	case "worker_runtime_unavailable":
		return "该 Agent 在电脑端不可用，请检查电脑端配置", false
	case "worker_unavailable":
		return fallback, true
	case "shared_run_failed":
		code, detail, ok := strings.Cut(strings.TrimSpace(remote.Message), ": ")
		detail = strings.TrimSpace(detail)
		if ok {
			switch code {
			case "remote_fs_full_sandbox_unsupported", "worker_full_sandbox_unsupported":
				return accessui.RemoteFullUnavailable, false
			case "run_invalid_state":
				return cmp.Or(detail, "请先等待当前轮次结束或中断后再操作"), false
			case "phone_read_only", "task_read_only":
				lower := strings.ToLower(detail)
				switch {
				case strings.Contains(lower, "worktree"):
					return "只读访问无法新建 Worktree", false
				case strings.Contains(lower, "branch"):
					return "只读访问无法切换分支", false
				}
				return cmp.Or(detail, "只读访问无法执行此操作"), false
			case "phone_sandbox_invalid":
				return "会话权限参数无效，请重新选择", false
			case "workspace_not_found":
				return "该项目已不在电脑端共享列表中，请刷新项目列表", false
			case "task_not_found", "run_not_found":
				return "电脑端未找到此会话，请刷新会话列表", false
			case "runtime_locked":
				return "此会话已绑定原有 Agent，无法切换", false
			}
		}
		return fallback, false
	}
	return fallback, false
}

func (a *client) send() {
	if a.busy {
		return
	}
	prompt := strings.TrimSpace(a.draft)
	images := a.pendingUploadImages()
	if prompt == "" && len(images) == 0 {
		a.problem = "请填写任务内容或添加附件"
		return
	}
	if prompt == "" && len(images) > 0 {
		prompt = defaultPendingAttachmentPrompt(a.pendingImages)
	}
	reqTimeout := 20 * time.Second
	if len(images) > 0 {
		reqTimeout = 90 * time.Second
	}
	input := mobile.StartRunInput{
		WorkerID:        a.device.ID,
		WorkspaceID:     a.project,
		Runtime:         a.harness,
		Prompt:          prompt,
		Images:          images,
		Model:           strings.TrimSpace(a.model),
		ReasoningEffort: strings.TrimSpace(a.reasoningEffort),
		WorktreeMode:    strings.TrimSpace(a.worktreeMode),
		WorktreeID:      strings.TrimSpace(a.worktreeID),
		Branch:          strings.TrimSpace(a.worktreeBranch),
	}
	// The desktop resolves its current default at creation. A cached default
	// must never override it or change an existing conversation on follow-up.
	if (a.page == compose || a.page == inbox) && a.composeSandbox != "" {
		input.Sandbox = a.effectiveComposeSandbox()
	}
	if a.page == conversation {
		run := a.run
		if run.Status == "running" {
			a.requestWithTimeout(reqTimeout, func(context.Context) (commit, error) {
				queue, err := a.service.QueueFollowUp(run.ID, prompt, images...)
				if err != nil {
					msg, stale := describeActionError(err, "未能确认入队，请刷新后检查待发消息")
					return func() {
						if stale {
							a.stale = true
						}
					}, errors.New(msg)
				}
				return func() {
					run.Queued = queue
					a.finishSend(run)
				}, nil
			})
			return
		}
		input.ConversationID = run.ConversationID
		input.Runtime = string(run.Runtime)
		input.WorkspaceID = run.WorkspaceID
		input.Model = ""
		input.ReasoningEffort = ""
		input.WorktreeMode = ""
		input.WorktreeID = ""
		input.Branch = ""
	}
	a.requestWithTimeout(reqTimeout, func(ctx context.Context) (commit, error) {
		view, err := a.service.StartRun(ctx, input)
		if err != nil {
			msg, _ := describeActionError(err, "未能确认任务启动，请刷新任务列表并检查电脑上的 Agent")
			return nil, errors.New(msg)
		}
		return func() {
			a.finishSend(view)
		}, nil
	})
}

// The shared host returns the updated transcript with a continuation.
// Reopening the same run would unmount the composer for a second fetch.
func (a *client) finishSend(view mobile.RunView) {
	if a.page == conversation && view.ID == a.run.ID && view.Shared {
		a.draft = ""
		a.pendingImages = nil
		a.show(view)
		a.scroll.ScrollToEnd()
		return
	}
	a.open(view)
}

func (a *client) openCompose(defaultProject string) {
	a.navigate(compose)
	a.initCompose(defaultProject)
}

// openOrFocusCompose switches to the New Task composer without discarding an
// in-progress draft when the user is already composing on iPad split view.
func (a *client) openOrFocusCompose(projectID string) {
	a.overlayDrawerOpen = false
	locked := projectID != "" && a.hasProject(projectID)
	a.composeProjectLocked = locked
	if a.page == compose || a.page == inbox {
		a.page = compose
		if locked {
			if a.project == "" || a.harness == "" {
				a.initCompose(projectID)
			} else if a.project != projectID {
				a.selectComposeProject(projectID)
			}
		} else {
			a.ensureDefaultCompose()
		}
		return
	}
	if projectID == "" {
		if projects := a.orderedProjects(); len(projects) > 0 {
			projectID = projects[0].ID
		}
	}
	a.openCompose(projectID)
	a.composeProjectLocked = locked
}

func (a *client) ensureDefaultCompose() {
	a.composeProjectLocked = false
	projects := a.orderedProjects()
	if len(projects) == 0 {
		return
	}
	if a.project == "" || !a.hasProject(a.project) || a.harness == "" {
		target := a.project
		if target == "" || !a.hasProject(target) {
			target = projects[0].ID
		}
		a.initCompose(target)
	}
}

func (a *client) initCompose(defaultProject string) {
	a.project = defaultProject
	a.composeSandbox = ""
	a.harness = ""
	if names := a.runtimes(); len(names) > 0 {
		a.harness = names[0]
		if slices.Contains(names, a.host.DefaultRuntime) {
			a.harness = a.host.DefaultRuntime
		} else if a.prefs.LastHarness != "" && slices.Contains(names, a.prefs.LastHarness) {
			a.harness = a.prefs.LastHarness
		}
	}
	a.model = ""
	a.reasoningEffort = ""
	a.worktreeMode = ""
	a.worktreeID = ""
	a.worktreeBranch = ""
	a.customModelDraft = ""
	a.customModelOpen = false
	a.customModelFocusPending = false
	a.composePicker = composePickerNone
	a.loadComposeOptions()
}

func (a *client) loadComposeOptions() {
	// Populate immediate built-in thinking/effort levels from the harness catalog
	// while live models, worktrees, and branches load from the paired desktop.
	a.composeOpts = worker.ComposeOptions{Runtime: a.harness}
	if cap, ok := harnesses.Find(a.harness); ok {
		a.composeOpts.Efforts = append([]string(nil), cap.Efforts...)
	}
	if a.service == nil || a.device.ID == "" || a.project == "" {
		a.composeLoading = false
		return
	}
	a.composeReqGen++
	gen := a.composeReqGen
	workerID, projectID, runtimeID := a.device.ID, a.project, a.harness
	a.composeLoading = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		opts, err := a.service.ComposeOptions(ctx, workerID, projectID, runtimeID)
		core.UpdateIf(func() bool {
			if a.composeReqGen != gen || a.device.ID != workerID || (a.page != compose && a.page != inbox) {
				return false
			}
			a.composeLoading = false
			if err == nil {
				a.composeOpts = opts
				a.applyComposeDefault(opts.DefaultSandbox)
				if a.reasoningEffort != "" && !slices.Contains(a.availableComposeEfforts(), a.reasoningEffort) {
					a.reasoningEffort = ""
				}
			}
			return true
		})
	}()
}

func (a *client) control(request, decision string) {
	id := a.run.ID
	a.request(func(ctx context.Context) (commit, error) {
		var err error
		if request == "" {
			err = a.service.InterruptRun(ctx, id)
		} else {
			err = a.service.RespondPermission(ctx, mobile.PermissionDecisionInput{RunID: id, RequestID: request, Decision: decision})
		}
		if err != nil {
			msg, stale := describeActionError(err, "操作未确认，请刷新检查任务状态")
			return func() {
				if stale {
					a.stale = true
				}
			}, errors.New(msg)
		}
		return func() { a.confirmStop = false; a.read(false) }, nil
	})
}

func (a *client) showToast(msg string) {
	a.toast = msg
	if a.toastTimer != nil {
		a.toastTimer.Stop()
	}
	a.toastTimer = time.AfterFunc(1600*time.Millisecond, func() {
		core.UpdateIf(func() bool {
			if a.toast != msg {
				return false
			}
			a.toast = ""
			return true
		})
	})
}

func (a *client) openRunMenu(run mobile.RunView, fromDetail bool) {
	a.runMenu = runMenuState{
		open:       true,
		run:        run,
		mode:       runMenuActions,
		titleDraft: title(run),
		fromDetail: fromDetail,
	}
}

func (a *client) closeRunMenu() {
	a.runMenu = runMenuState{}
}

func conversationKey(r mobile.RunView) string {
	if s := strings.TrimSpace(r.ConversationID); s != "" {
		return s
	}
	return strings.TrimSpace(r.ID)
}

func (a *client) renameConversation() {
	if a.busy {
		return
	}
	newTitle := strings.TrimSpace(strings.Join(strings.Fields(a.runMenu.titleDraft), " "))
	if newTitle == "" {
		a.problem = "会话标题不能为空"
		return
	}
	if len([]rune(newTitle)) > 160 {
		a.problem = "会话标题不能超过 160 个字"
		return
	}
	target := a.runMenu.run
	convID := conversationKey(target)
	a.request(func(ctx context.Context) (commit, error) {
		if err := a.service.RenameConversation(ctx, convID, newTitle); err != nil {
			return nil, errors.New("修改标题失败，请检查电脑连接后重试")
		}
		return func() {
			for i := range a.host.Runs {
				if conversationKey(a.host.Runs[i]) == convID || a.host.Runs[i].ID == target.ID {
					a.host.Runs[i].Title = newTitle
				}
			}
			if a.page == conversation && (conversationKey(a.run) == convID || a.run.ID == target.ID) {
				a.run.Title = newTitle
			}
			a.closeRunMenu()
			a.showToast("已更新会话标题")
		}, nil
	})
}

func (a *client) deleteConversation() {
	if a.busy {
		return
	}
	target := a.runMenu.run
	if target.Status == "running" {
		a.problem = "运行中的会话无法直接删除，请先中断任务"
		a.closeRunMenu()
		return
	}
	convID := conversationKey(target)
	fromDetail := a.runMenu.fromDetail
	a.request(func(ctx context.Context) (commit, error) {
		if err := a.service.DeleteConversation(ctx, convID); err != nil {
			return nil, errors.New("删除会话失败，请检查电脑连接后重试")
		}
		return func() {
			a.host.Runs = slices.DeleteFunc(a.host.Runs, func(r mobile.RunView) bool {
				return conversationKey(r) == convID || r.ID == target.ID
			})
			a.closeRunMenu()
			if a.page == conversation && (fromDetail || conversationKey(a.run) == convID || a.run.ID == target.ID) {
				a.navigate(inbox)
			}
			delete(a.replyDrafts, convID)
			a.showToast("已删除会话")
		}, nil
	})
}

func (a *client) queuedBusy() bool {
	return a.busy || a.inTeamMode() && a.team.busy
}

func (a *client) closeQueuedMenu() {
	a.queuedMenuID = ""
}

func (a *client) openQueuedEdit(id, text string) {
	a.queuedMenuID = ""
	delete(a.taps, "queued-save")
	if a.queuedTeamTask() != "" {
		a.team.session.actionErr = ""
	}
	a.queuedEdit = queuedEditState{
		teamTaskID:   a.queuedTeamTask(),
		original:     text,
		open:         true,
		id:           id,
		draft:        text,
		focusPending: true,
	}
}

func (a *client) closeQueuedEdit() {
	a.queuedEdit = queuedEditState{}
}

func (a *client) saveQueuedEdit() {
	if a.queuedBusy() || !a.queuedEdit.open {
		return
	}
	text := strings.TrimSpace(a.queuedEdit.draft)
	if text == "" {
		a.problem = "待发送消息内容不能为空"
		return
	}
	if edit := a.queuedEdit; edit.teamTaskID != "" {
		a.changeTeamPending(edit.teamTaskID, edit.id, edit.original, text, false)
		return
	}
	run := a.run
	instructionID := a.queuedEdit.id
	a.request(func(context.Context) (commit, error) {
		queue, err := a.service.EditFollowUp(run.ID, instructionID, text)
		if err != nil {
			msg, _ := describeActionError(err, "修改待发送消息失败，消息可能已发送或连接断开")
			return func() { a.closeQueuedEdit() }, errors.New(msg)
		}
		return func() {
			run.Queued = queue
			a.closeQueuedEdit()
			a.show(run)
			a.showToast("已更新待发送消息")
		}, nil
	})
}

func (a *client) steerQueued(id string) {
	run := a.run
	a.request(func(ctx context.Context) (commit, error) {
		queue, err := a.service.SteerFollowUp(ctx, run.ID, id)
		if err != nil {
			msg, _ := describeActionError(err, "未能确认调整结果，请检查连接和队列状态")
			return func() { a.show(run) }, errors.New(msg)
		}
		return func() {
			run.Queued = queue
			a.show(run)
			a.showToast("已请求调整方向")
		}, nil
	})
}

func (a *client) removeQueuedEdit() {
	if a.queuedBusy() || !a.queuedEdit.open {
		return
	}
	if edit := a.queuedEdit; edit.teamTaskID != "" {
		a.confirmRecallID, a.confirmRecallText, a.confirmRecallTaskID = edit.id, edit.original, edit.teamTaskID
		return
	}
	a.recallQueuedByID(a.queuedEdit.id)
}

func (a *client) recallQueuedByID(instructionID string) {
	if a.queuedBusy() || strings.TrimSpace(instructionID) == "" {
		return
	}
	a.queuedMenuID = ""
	taskID, original := a.confirmRecallTaskID, a.confirmRecallText
	a.confirmRecallID, a.confirmRecallText, a.confirmRecallTaskID = "", "", ""
	if taskID != "" {
		a.changeTeamPending(taskID, instructionID, original, "", true)
		return
	}
	if a.service == nil {
		a.closeQueuedEdit()
		return
	}
	run := a.run
	a.request(func(context.Context) (commit, error) {
		queue, err := a.service.DequeueFollowUp(run.ID, instructionID)
		if err != nil {
			msg, stale := describeActionError(err, "撤回待发送消息失败，消息可能已发送或连接断开")
			return func() {
				a.closeQueuedEdit()
				if stale {
					a.stale = true
				}
			}, errors.New(msg)
		}
		return func() {
			run.Queued = queue
			a.closeQueuedEdit()
			a.show(run)
			a.showToast("已撤回待发送消息")
		}, nil
	})
}
