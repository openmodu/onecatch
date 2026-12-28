package mobile

import (
	"testing"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"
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
	ui.Resize(680, 820)
	ui.Want("Second session")
	ui.Click("收起会话列表")
	ui.WantNot("Second session")
	ui.Click("展开会话列表")
	ui.Want("Second session")
	ui.Resize(1200, 800)
	ui.Want("切换电脑")
	ui.Want("用量")
	list, reply := ui.Find("Second session"), ui.Find("追加指令")
	if list.X+list.Width > reply.X {
		t.Fatal("sidebar overlaps the conversation editor")
	}
	ui.Want("Second session")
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
	// Default iPad landing opens directly onto the ready-to-type New Task canvas
	// alongside the persistent sidebar (no redundant empty splash screen).
	w.Want("Alpha session")
	w.Want("Beta session")
	w.Want("开始一个新任务")
	w.Want("任务内容")
	w.Want("开始任务")

	// Opening Compose stays inside split-view (sidebar remains visible and interactive).
	w.Click("新建任务")
	if a.page != compose {
		t.Fatalf("page = %v, want compose", a.page)
	}
	w.Want("Alpha session")
	w.Want("任务内容")
	w.Want("选择 Worktree 与分支")

	// Opening a picker on tablet renders a centered modal without the phone drag handle.
	w.Click("选择 Agent")
	w.WantNot("下拉关闭")
	// Tapping a non-interactive label inside the modal must not fall through to the backdrop.
	w.Click("claude")
	if a.harness != "claude" || a.composePicker != composePickerNone {
		t.Fatalf("harness=%q picker=%v", a.harness, a.composePicker)
	}
	w.Click("选择模型")
	w.Click("自定义模型 ID（可选）")
	if a.composePicker != composePickerModel {
		t.Fatalf("modal unexpectedly closed on interior click: picker=%v", a.composePicker)
	}
	w.Click("关闭")
	if a.composePicker != composePickerNone {
		t.Fatalf("modal did not close on close button: picker=%v", a.composePicker)
	}

	// Opening Usage stays inside split-view with sidebar intact.
	w.Click("用量")
	if a.page != usage {
		t.Fatalf("page = %v, want usage", a.page)
	}
	w.Want("Alpha session")
	w.Want("实时限额")
	w.Click("收起会话列表")
	w.WantNot("Alpha session")
	w.Click("展开会话列表")
	w.Want("Alpha session")

	// Opening Connected Devices stays inside split-view when already connected.
	w.Click("切换电脑")
	if a.page != pairing {
		t.Fatalf("page = %v, want pairing", a.page)
	}
	w.Want("Alpha session")
	w.Want("手动配对")

	// Sidebar session action menu stays accessible while viewing a conversation.
	a.page = conversation
	a.run = a.host.Runs[0]
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	w.Want("刷新")
	w.Click("更多操作 Beta session")
	w.Want("编辑标题")
	w.WantNot("下拉关闭")
}
