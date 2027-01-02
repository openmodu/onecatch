package mobile

import (
	"bytes"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"
	"github.com/openmodu/onecatch/internal/app/tasklabels"
	"github.com/openmodu/onecatch/internal/domain/workspaces"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestFoldAndResizeConversation(t *testing.T) {
	a := &client{page: conversation, run: mobile.RunView{ID: "one", Title: "Current", Prompt: "hello", Status: "succeeded"}, draft: "unsent"}
	a.host.Runs = []mobile.RunView{a.run, {ID: "two", Title: "Second session"}}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	ui := windowtest.New(t, window.Options{Width: 320, Height: 780, Content: el.Root(a)})
	ui.WantNot("Second session")

	// Portrait / narrow split (680-899dp) uses an overlay drawer so the active
	// conversation keeps full width until the user opens the sidebar.
	ui.Resize(680, 820)
	ui.WantNot("Second session")
	ui.Click("展开会话列表")
	ui.Want("Second session")
	ui.Click("关闭会话列表")
	ui.WantNot("Second session")

	// Landscape also reveals the list behind the full-width conversation.
	ui.Resize(1200, 800)
	before := ui.Find("追加指令")
	ui.WantNot("Second session")
	ui.Click("展开会话列表")
	ui.Want("Second session")
	ui.Want("切换电脑")
	ui.Want("用量")
	ui.WantNot("追加指令")
	if x := ui.Find("关闭会话列表").X; x != int(sidebarWidth(1200)) {
		t.Fatalf("page offset = %d", x)
	}
	ui.Click("关闭会话列表")
	if after := ui.Find("追加指令"); after != before {
		t.Fatalf("editor moved: %v -> %v", before, after)
	}

	ui.Resize(800, 390)
	ui.Want("追加指令")
	ui.Resize(360, 740)
	ui.WantNot("Second session")
	ui.Want("追加指令")
	if a.run.ID != "one" || a.draft != "unsent" {
		t.Fatal("lost conversation or draft after resize")
	}
}

func TestConversationDraftIsolation(t *testing.T) {
	first := mobile.RunView{ID: "first", ConversationID: "alpha"}
	a := &client{page: conversation, run: first, draft: "first draft", pendingImages: []pendingImage{{Name: "pic.png"}}}
	a.navigate(inbox)
	a.restoreReplyDraft(mobile.RunView{ID: "second"})
	if a.draft != "" || len(a.pendingImages) > 0 {
		t.Fatal("another session received the draft")
	}
	a.restoreReplyDraft(mobile.RunView{ID: "next", ConversationID: "alpha"})
	if a.draft != "first draft" || len(a.pendingImages) != 1 || len(a.replyDrafts) != 0 {
		t.Fatal("failed to restore draft")
	}
}

func TestTabletPairingResize(t *testing.T) {
	a := &client{page: pairing}
	w := windowtest.New(t, window.Options{Width: 1133, Height: 699, Content: el.Root(a)})
	for _, width := range []int{1133, 744, 520, 1133} {
		w.Resize(width, 699)
		search, address := w.Find("查找附近的电脑"), w.Find("电脑地址")
		if (search.X+search.Width <= address.X) != (width >= pairSplitWidth) {
			t.Fatalf("misplaced pairing controls at width %d: %+v %+v", width, search, address)
		}
	}
	w.Click("电脑地址")
	w.Resize(1133, 340)
	w.Type("192.168.1.10")
	w.Click("一次性配对码")
	w.Type("12345678")
	w.Resize(520, 699)
	if a.address != "192.168.1.10" || a.code != "12345678" {
		t.Fatalf("lost edits: %q %q", a.address, a.code)
	}
	w.Want("配对并连接")
}

func TestTabletUnifiedWorkspaceNavigationAndModals(t *testing.T) {
	a := &client{
		page:   inbox,
		device: worker.Info{ID: "mac", Name: "MacBook Pro", BaseURL: "https://192.168.1.10:9232"},
		devices: []worker.Info{
			{ID: "mac", Name: "MacBook Pro", BaseURL: "https://192.168.1.10:9232"},
		},
		host: mobile.HostSnapshot{
			Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}, {ID: "p2", Name: "Keel"}},
			Runtimes: map[string]bool{"codex": true, "claude": true},
			Runs: []mobile.RunView{
				{ID: "r1", ConversationID: "c1", WorkspaceID: "p1", Title: "Alpha session", Status: "running", Runtime: "codex"},
				{ID: "r2", ConversationID: "c2", WorkspaceID: "p2", Title: "Beta session", Status: "succeeded", Runtime: "claude"},
			},
		},
		usageItems: []agentrun.AccountUsage{{
			Runtime: "codex",
			RateLimits: []agentrun.AccountRateLimit{{
				ID:      "codex",
				Primary: &agentrun.AccountRateLimitWindow{UsedPercent: 35, WindowDurationMins: 300},
			}},
		}},
		usageLoadedFor: "mac",
	}

	w := windowtest.New(t, window.Options{Width: 1200, Height: 800, Content: el.Root(a)})
	w.WantNot("Alpha session")
	w.WantNot("开始一个新任务")
	w.Want("选择项目")
	w.Want("选择会话权限")
	w.Want("任务内容")
	w.Want("开始任务")

	w.Click("展开会话列表")
	w.Want("Alpha session")
	w.Want("Beta session")
	w.Click("新建任务")
	if a.page != compose {
		t.Fatalf("page = %v, want compose", a.page)
	}
	w.WantNot("Alpha session")
	w.Want("任务内容")
	w.Want("选择 Worktree 与分支")

	// Agent and Model sit as separate desktop-style pills that open anchored
	// Liquid Glass dropdown lists beside their trigger pills.
	w.Click("选择 Agent")
	w.WantNot("下拉关闭")
	w.Click("claude")
	if a.harness != "claude" || a.composePicker != composePickerNone {
		t.Fatalf("harness=%q picker=%v, want claude with dropdown closed", a.harness, a.composePicker)
	}
	w.Click("选择模型")
	w.WantNot("下拉关闭")
	w.Click("自定义模型 ID")
	w.Click("自定义模型 ID（可选）")
	if a.composePicker != composePickerModel {
		t.Fatalf("popover unexpectedly closed on interior click: picker=%v", a.composePicker)
	}
	w.Click("关闭")
	if a.composePicker != composePickerNone {
		t.Fatalf("popover did not close on backdrop tap: picker=%v", a.composePicker)
	}
	// Project picker also opens as an anchored dropdown list and closes on outside tap.
	w.Click("选择项目")
	w.WantNot("下拉关闭")
	w.Click("关闭")
	if a.composePicker != composePickerNone {
		t.Fatalf("project dropdown did not close on outside tap: picker=%v", a.composePicker)
	}

	w.Click("展开会话列表")
	w.Click("用量")
	if a.page != usage {
		t.Fatalf("page = %v, want usage", a.page)
	}
	w.Want("使用限额")
	w.WantNot("Alpha session")
	w.Click("展开会话列表")
	w.Want("Alpha session")

	// Clicking the host switcher on tablet opens a compact popover list instead
	// of yanking the user away from their current screen, with an explicit
	// "添加新电脑" action that jumps to the pairing page.
	w.Click("切换电脑")
	if !a.hostMenuOpen || a.page != usage {
		t.Fatalf("hostMenuOpen=%v page=%v, want open popover on usage", a.hostMenuOpen, a.page)
	}
	w.Want("添加新电脑")
	w.Click("添加新电脑")
	if a.hostMenuOpen || a.page != pairing {
		t.Fatalf("hostMenuOpen=%v page=%v, want closed popover on pairing", a.hostMenuOpen, a.page)
	}
	w.WantNot("Alpha session")
	w.Want("手动配对")

	// Sidebar session action menu stays accessible while viewing a conversation.
	a.page = conversation
	a.run = a.host.Runs[0]
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	w.WantNot("刷新")
	w.Click("展开会话列表")
	w.Click("更多操作 Beta session")
	w.Want("编辑标题")
	w.Want("关闭")
	w.WantNot("下拉关闭")
}

func TestTabletOfflineWorkspaceState(t *testing.T) {
	a := &client{
		page:         inbox,
		device:       worker.Info{ID: "mac", Name: "MacBook Pro"},
		problem:      reconnectNotice,
		pollFailures: 2,
	}
	w := windowtest.New(t, window.Options{Width: 1200, Height: 800, Content: el.Root(a)})
	w.Want("暂时无法连接到电脑")
	w.Want("立即重连")
	w.Want("管理电脑连接")
	w.WantNot("还没有共享项目")

	// Connecting state should show loading rather than "no projects".
	a.problem = ""
	a.pollFailures = 0
	a.syncing = true
	w.Want("正在连接 MacBook Pro…")
	w.WantNot("还没有共享项目")

	// Only a settled, healthy empty response reports no shared projects.
	a.syncing = false
	w.Want("还没有共享项目")
}

func TestTabletTaskInputGrowsAboveSettings(t *testing.T) {
	a := &client{page: compose, harness: "codex", project: "p1",
		host: mobile.HostSnapshot{Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}}}}
	w := windowtest.New(t, window.Options{Width: 834, Height: 1210, Content: &mobileRoot{a, el.Root(a)}})
	proj, field, clip, send := w.Find("选择项目"), w.Find("任务内容"), w.Find("添加图片"), w.Find("开始任务")
	if proj.Y+proj.Height > field.Y {
		t.Fatalf("top context bar overlaps task field: proj=%v field=%v", proj, field)
	}
	if field.Y < 160 {
		t.Fatalf("expected composer optically centered on tall tablet viewport, got field=%v", field)
	}
	if field.Height < 110 || clip.Y < field.Y+field.Height || send.Y < field.Y+field.Height || clip.X >= send.X {
		t.Fatalf("expected multi-line editor above embedded toolbar: field=%v clip=%v send=%v", field, clip, send)
	}
	// Focus and blur during keyboard shrink/expand must never shift field.Y.
	w.Click("任务内容")
	a.draft = "一\n二\n三\n四\n五\n六\n七"
	w.Resize(834, 740)
	grown := w.Find("任务内容")
	if grown.Y != field.Y || grown.Height <= field.Height+20 {
		t.Fatalf("task field should grow down without shifting Y: %v -> %v", field, grown)
	}
	if w.Find("开始任务").Y < grown.Y+grown.Height {
		t.Fatal("embedded toolbar overlaps the grown draft")
	}
	// Blurring while keyboard is still up must NOT jump Y either.
	w.Click("选择项目")
	w.Click("关闭")
	if blurred := w.Find("任务内容"); blurred.Y != field.Y {
		t.Fatalf("blurring while keyboard is open shifted Y: %d -> %d", field.Y, blurred.Y)
	}
	w.Resize(834, 1210)
	if restored := w.Find("任务内容"); restored.Y != field.Y {
		t.Fatalf("closing keyboard shifted Y: %d -> %d", field.Y, restored.Y)
	}
	// Landscape rotation updates orientation height cleanly without losing draft.
	w.Resize(1210, 380)
	tight := w.Find("任务内容")
	if tight.Y < proj.Y+proj.Height || a.draft != "一\n二\n三\n四\n五\n六\n七" {
		t.Fatalf("tight keyboard viewport obscured task field or lost draft: tight=%v", tight)
	}
}

func TestTabletComposePreservesDraftOnProjectSwitch(t *testing.T) {
	a := &client{
		page:   inbox,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		host: mobile.HostSnapshot{
			Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}, {ID: "p2", Name: "Keel"}},
			Runtimes: map[string]bool{"codex": true},
			Runs: []mobile.RunView{
				{ID: "r1", WorkspaceID: "p1", Title: "First", Runtime: "codex", Status: "succeeded"},
				{ID: "r2", WorkspaceID: "p2", Title: "Second", Runtime: "codex", Status: "succeeded"},
			},
		},
		project: "p1",
		harness: "codex",
		draft:   "不要清空我的草稿",
	}
	w := windowtest.New(t, window.Options{Width: 1200, Height: 800, Content: el.Root(a)})
	w.Click("展开会话列表")
	w.Click("新建任务")
	if a.draft != "不要清空我的草稿" || a.composeProjectLocked {
		t.Fatalf("draft wiped or project unexpectedly locked by generic New Task: draft=%q locked=%v", a.draft, a.composeProjectLocked)
	}
	w.Want("选择项目")
	w.Click("展开会话列表")
	w.Click("在 Keel 新建任务")
	if a.project != "p2" || a.draft != "不要清空我的草稿" || !a.composeProjectLocked {
		t.Fatalf("project=%q draft=%q locked=%v, want p2, preserved draft, and locked project", a.project, a.draft, a.composeProjectLocked)
	}
	w.WantNot("选择项目")
	// Returning via the generic New Task button unlocks project selection again.
	w.Click("展开会话列表")
	w.Click("新建任务")
	if a.composeProjectLocked {
		t.Fatal("generic New Task should unlock project selection")
	}
	w.Want("选择项目")
}

func TestTabletModalCenteredOverDetailPane(t *testing.T) {
	a := &client{
		page:   compose,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		host: mobile.HostSnapshot{
			Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}},
			Runtimes: map[string]bool{"codex": true},
		},
		project:       "p1",
		harness:       "codex",
		composePicker: composePickerRunAccess,
	}
	w := windowtest.New(t, window.Options{Width: 1200, Height: 800, Content: el.Root(a)})
	closeBtn := w.Find("关闭")
	if closeBtn.Height < 44 || closeBtn.Width < 44 {
		t.Fatalf("small modal close target: %v", closeBtn)
	}
	// Close sits near the right edge of a centered 480dp dialog.
	if closeBtn.X < 600+160 || closeBtn.X+closeBtn.Width > 600+240 {
		t.Fatalf("modal not centered over the full page: %v", closeBtn)
	}
}

func TestTabletHardwareKeyboardShortcuts(t *testing.T) {
	a := &client{
		page:   compose,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		host: mobile.HostSnapshot{
			Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}},
			Runtimes: map[string]bool{"codex": true},
		},
		project:       "p1",
		harness:       "codex",
		composePicker: composePickerRunAccess,
	}
	root := &mobileRoot{a, el.Root(a)}
	var router input.Router
	var ops op.Ops
	frame := func(w, h int) {
		ops.Reset()
		root.Layout(layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Now:         time.Now(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		})
		router.Frame(&ops)
	}
	frame(1200, 800)
	// Escape closes the open compose picker modal.
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	frame(1200, 800)
	frame(1200, 800)
	if a.composePicker != composePickerNone {
		t.Fatalf("Escape did not close modal: picker=%v", a.composePicker)
	}
	// Cmd+\ toggles the sidebar.
	router.Queue(key.Event{Name: "\\", Modifiers: key.ModCommand, State: key.Press})
	frame(1200, 800)
	frame(1200, 800)
	if !a.overlayDrawerOpen {
		t.Fatal("Cmd+\\ did not open sidebar")
	}
	router.Queue(key.Event{Name: "\\", Modifiers: key.ModCommand, State: key.Press})
	frame(1200, 800)
	frame(1200, 800)
	if a.overlayDrawerOpen {
		t.Fatal("Cmd+\\ did not close sidebar")
	}
}

func TestTabletHostSwitcherPopover(t *testing.T) {
	mac := worker.Info{ID: "mac", Name: "MacBook Pro", BaseURL: "https://192.168.1.10:9232"}
	office := worker.Info{ID: "office", Name: "办公室电脑", BaseURL: "https://192.168.1.11:9232"}
	a := &client{
		page:    conversation,
		device:  mac,
		devices: []worker.Info{mac, office},
		deviceStatuses: map[string]deviceStatus{
			"mac":    {label: "在线", latency: 12},
			"office": {label: "不可达"},
		},
		host: mobile.HostSnapshot{
			Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}},
			Runs:     []mobile.RunView{{ID: "r1", ConversationID: "c1", WorkspaceID: "p1", Title: "Alpha session", Status: "succeeded", Runtime: "codex"}},
		},
		run: mobile.RunView{ID: "r1", ConversationID: "c1", WorkspaceID: "p1", Title: "Alpha session", Status: "succeeded", Runtime: "codex", Prompt: "hello"},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	w := windowtest.New(t, window.Options{Width: 1200, Height: 800, Content: &mobileRoot{a, el.Root(a)}})
	w.Click("展开会话列表")
	w.Click("切换电脑")
	if !a.hostMenuOpen || a.page != conversation {
		t.Fatalf("expected popover open without leaving conversation: open=%v page=%v", a.hostMenuOpen, a.page)
	}
	w.Want("办公室电脑")
	w.Want("添加新电脑")
	// Render must keep a.sheet alive while hostMenuOpen is true; resetting
	// a.sheet each frame would pin enter=0 and hide the popover on device.
	if a.sheet.key != "host-menu" {
		t.Fatalf("sheet motion cleared while hostMenuOpen=true: key=%q", a.sheet.key)
	}
	// Tapping the current computer keeps the user in the active conversation and closes the popover.
	w.Click("MacBook Pro")
	if a.hostMenuOpen || a.page != conversation || a.device.ID != "mac" {
		t.Fatalf("tapping active host should only dismiss popover: open=%v page=%v dev=%q", a.hostMenuOpen, a.page, a.device.ID)
	}
	// Re-open and dismiss by tapping outside.
	w.Click("切换电脑")
	if !a.hostMenuOpen {
		t.Fatal("popover did not reopen")
	}
	w.Click("关闭切换电脑菜单")
	if a.hostMenuOpen {
		t.Fatal("backdrop tap did not dismiss popover")
	}
	// Re-open and jump to add new computer.
	w.Click("切换电脑")
	w.Click("添加新电脑")
	if a.hostMenuOpen || a.page != pairing {
		t.Fatalf("add computer did not navigate to pairing: open=%v page=%v", a.hostMenuOpen, a.page)
	}

	// Phone / narrow window also opens the anchored host switcher dropdown
	// directly below the top device pill instead of jumping straight to pairing.
	a.page = inbox
	w.Resize(390, 820)
	w.Click("切换电脑")
	if !a.hostMenuOpen || a.page != inbox {
		t.Fatalf("phone host switcher should open popover on inbox: open=%v page=%v", a.hostMenuOpen, a.page)
	}
	w.Want("办公室电脑")
	w.Want("添加新电脑")
	w.Click("添加新电脑")
	if a.hostMenuOpen || a.page != pairing {
		t.Fatalf("phone add computer did not navigate to pairing: open=%v page=%v", a.hostMenuOpen, a.page)
	}
}

func TestTabletSidebarShadowFollowsCorners(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			previous := ui.dark
			applyTheme(dark)
			defer applyTheme(previous)
			a := inboxStatusFixture()
			w := windowtest.New(t, window.Options{Width: 1200, Height: 800, Content: el.Root(a)})
			w.Click("展开会话列表")
			x := w.Find("关闭会话列表").X
			img, err := png.Decode(bytes.NewReader(w.Screenshot()))
			if err != nil {
				t.Fatal(err)
			}
			// Outside both arcs the shadow must cross the sidebar boundary smoothly.
			red := func(x, y int) int { r, _, _, _ := img.At(x, y).RGBA(); return int(r >> 8) }
			for y := 0; y < 12; y++ {
				bottom := img.Bounds().Max.Y - 1 - y
				for _, row := range []int{y, bottom} {
					if d := red(x, row) - red(x-1, row); d > 2 || d < -2 {
						t.Fatalf("vertical seam at (%d,%d): %d", x, row, d)
					}
				}
				if d := red(x, y) - red(x, bottom); d > 2 || d < -2 {
					t.Fatalf("shadow offset at y=%d: %d", y, d)
				}
			}
		})
	}
}

func TestTabletModalPreservesBubbleInkAndBlocksBackground(t *testing.T) {
	prevDark := ui.dark
	applyTheme(false)
	defer applyTheme(prevDark)

	mac := worker.Info{ID: "mac", Name: "MacBook Pro", BaseURL: "https://192.168.1.10:9232"}
	office := worker.Info{ID: "office", Name: "workmuch", BaseURL: "https://192.168.1.11:9232"}
	a := &client{
		page:    conversation,
		device:  office,
		devices: []worker.Info{mac, office},
		host: mobile.HostSnapshot{
			Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "onecatch"}},
			Runs: []mobile.RunView{
				{ID: "r1", ConversationID: "c1", WorkspaceID: "p1", Title: "Current session", Status: "running", Runtime: "agy", Prompt: "Hello bubble ink"},
				{ID: "r2", ConversationID: "c2", WorkspaceID: "p1", Title: "Other session", Status: "succeeded", Runtime: "codex"},
			},
		},
		run: mobile.RunView{ID: "r1", ConversationID: "c1", WorkspaceID: "p1", Title: "Current session", Status: "running", Runtime: "agy", Prompt: "Hello bubble ink"},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	// Leave enough room to sample the translated bubble while the host menu is open.
	w := windowtest.New(t, window.Options{Width: 1600, Height: 900, Content: &mobileRoot{a, el.Root(a)}})
	bubbleBox := w.Find("Hello bubble ink")
	w.Click("展开会话列表")
	bubbleBox.X += w.Find("关闭会话列表").X
	w.Want("Other session")
	w.Click("切换电脑")
	if !a.hostMenuOpen {
		t.Fatal("expected host switcher popover open")
	}
	w.Want("MacBook Pro")
	w.Want("添加新电脑")
	// Both conversation stage and sidebar must be inert while
	// the modal popover is open so taps cannot leak through.
	w.WantNot("Other session")
	w.WantNot("Hello bubble ink")

	img, err := png.Decode(bytes.NewReader(w.Screenshot()))
	if err != nil {
		t.Fatalf("decode screenshot: %v", err)
	}
	b := img.Bounds()
	minX := max(b.Min.X, bubbleBox.X)
	maxX := min(b.Max.X, bubbleBox.X+bubbleBox.Width)
	minY := max(b.Min.Y, bubbleBox.Y)
	maxY := min(b.Max.Y, bubbleBox.Y+bubbleBox.Height)
	brightInk := 0
	var maxLum uint32
	for y := minY; y < maxY; y++ {
		for x := minX; x < maxX; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			lum := (r>>8)*299 + (g>>8)*587 + (bl>>8)*114
			lum /= 1000
			if lum > maxLum {
				maxLum = lum
			}
			// White ink remains bright through the canvas tint and popover scrim.
			if lum >= 230 {
				brightInk++
			}
		}
	}
	if brightInk == 0 {
		t.Fatalf("user bubble ink darkened under modal overlay: box=%+v maxLum=%d brightPixels=%d", bubbleBox, maxLum, brightInk)
	}
}

func TestTabletSidebarShowsConsistentRuntimeSubtitle(t *testing.T) {
	cases := []struct {
		name string
		run  mobile.RunView
		want string
	}{
		{
			name: "feature title keeps runtime name",
			run:  mobile.RunView{Title: "这个附件需要支持视频", Category: "feature", Runtime: "agy"},
			want: "Antigravity",
		},
		{
			name: "bugfix worktree keeps runtime name and worktree",
			run:  mobile.RunView{Title: "修复一下复制粘贴", Category: "bugfix", Runtime: "agy", Worktree: &workspaces.Worktree{Branch: "fix/copy"}},
			want: "Antigravity · Worktree",
		},
		{
			name: "other category shows runtime name",
			run:  mobile.RunView{Title: "检查代码状态", Category: "other", Runtime: "codex"},
			want: "Codex",
		},
		{
			name: "empty runtime falls back to category",
			run:  mobile.RunView{Title: "修复登录", Category: "bugfix"},
			want: "修复",
		},
	}
	for _, tc := range cases {
		_, loc := sessionLocation(tc.run)
		got := tabletSessionSubtitle(tc.run, tasklabels.Label(sessionCategory(tc.run)), loc)
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
