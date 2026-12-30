package mobile

import (
	"testing"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"

	"github.com/openmodu/onecatch/internal/domain/workspaces"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestSessionStatusUsage(t *testing.T) {
	if s := usageForSession(mobile.RunView{}); s.total != 0 || s.hitRate != "—" {
		t.Fatal(s)
	}
	for _, tc := range []struct {
		usage agentrun.Usage
		total int64
		rate  string
	}{
		{agentrun.Usage{InputTokens: 12000, CachedInputTokens: 9000, CacheCreationInputTokens: 1000, OutputTokens: 1800, ReasoningOutputTokens: 600}, 13800, "75.0%"},
		{agentrun.Usage{InputTokens: 100, CachedInputTokens: 700, CacheCreationInputTokens: 200, OutputTokens: 200}, 1200, "70.0%"},
		{agentrun.Usage{OutputTokens: 90}, 90, "—"},
		{agentrun.Usage{InputTokens: 20}, 20, "0.0%"},
	} {
		r := mobile.RunView{Result: &agentrun.Result{Usage: tc.usage}}
		if got := usageForSession(r); got.total != tc.total || got.hitRate != tc.rate || r.Result.Usage != tc.usage {
			t.Fatalf("usage %+v gave %+v", tc.usage, got)
		}
	}
}

func TestSessionStatusAboveFocusedReply(t *testing.T) {
	a := &client{page: conversation, run: mobile.RunView{ID: "r", Status: "running", Runtime: "codex"}, draft: "保留草稿"}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	router, frame := focusTouchInput(t, "usage", "追加指令", a)
	frame(420)
	before, _ := findSemanticTextboxCenter(router, "追加指令")
	if _, ok := findSemanticTextboxCenter(router, "查看会话状态"); ok {
		t.Fatal("empty usage should be hidden")
	}
	a.run.Result = &agentrun.Result{Usage: agentrun.Usage{InputTokens: 100, CachedInputTokens: 75}}
	if frame(420) == input.TextInputClose {
		t.Fatal("usage update closed keyboard")
	}
	pt, ok := findSemanticTextboxCenter(router, "查看会话状态")
	after, _ := findSemanticTextboxCenter(router, "追加指令")
	if !ok || pt.Y >= after.Y || before != after {
		t.Fatalf("status %v, input %v -> %v", pt, before, after)
	}
	for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
		router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 1, Position: pt})
		frame(420)
	}
	frame(420)
	if !a.runMenu.open || a.runMenu.mode != runMenuStatus || a.draft != "保留草稿" {
		t.Fatal("tap should show details and keep draft")
	}
}

func TestStatusAndLatestDoNotOverlap(t *testing.T) {
	a := &client{page: conversation}
	a.run.ID = "r"
	a.run.Status = "running"
	a.run.Result = &agentrun.Result{Usage: agentrun.Usage{InputTokens: 200}}
	for range 40 {
		a.run.Events = append(a.run.Events, agentrun.Event{Kind: "user_message", Text: "测试消息"})
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.scroll.SetFollow(false)
	a.setMessages()
	a.scroll.ScrollToMessage("0")
	router, frame := mobileTestFrames(a)
	for range 6 {
		frame()
	}
	var latestBottom, pillTop int
	var visit func(input.SemanticNode)
	visit = func(n input.SemanticNode) {
		switch n.Desc.Label {
		case "查看会话状态":
			pillTop = n.Desc.Bounds.Min.Y
		case "回到底部":
			latestBottom = max(latestBottom, n.Desc.Bounds.Max.Y)
		}
		for _, c := range n.Children {
			visit(c)
		}
	}
	for _, n := range router.AppendSemantics(nil) {
		visit(n)
	}
	if latestBottom == 0 || latestBottom >= pillTop {
		t.Fatalf("latest bottom %d status top %d", latestBottom, pillTop)
	}
}

func TestConversationGlassHeaderUniformHeightAndSplitActions(t *testing.T) {
	a := &client{
		page:   conversation,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		host: mobile.HostSnapshot{
			Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}},
		},
		run: mobile.RunView{
			ID: "r1", ConversationID: "c1", WorkspaceID: "p1",
			Title: "统一玻璃顶栏高度", Status: "succeeded", Runtime: "codex",
			Model: "gpt-5.4", ReasoningEffort: "high", Sandbox: "workspace-write",
			Branch:   "feat/glass-header",
			Worktree: &workspaces.Worktree{Branch: "feat/glass-header", Path: "/tmp/wt/glass"},
			Result:   &agentrun.Result{Usage: agentrun.Usage{InputTokens: 1000, CachedInputTokens: 700, OutputTokens: 200}},
		},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	// Phone: back, title pill, and more button must share the exact 44dp height.
	phone := windowtest.New(t, window.Options{Width: 390, Height: 812, Content: el.Root(a)})
	for _, label := range []string{"返回", "会话详情", "会话操作"} {
		b := phone.Find(label)
		if b.Height != 44 {
			t.Fatalf("phone %s height = %d, want 44", label, b.Height)
		}
	}
	// Tapping title pill opens session status/details (not destructive actions).
	phone.Click("会话详情")
	if !a.runMenu.open || a.runMenu.mode != runMenuStatus {
		t.Fatalf("title pill opened mode=%v open=%v, want runMenuStatus", a.runMenu.mode, a.runMenu.open)
	}
	phone.Want("feat/glass-header")
	phone.Want("累计 Token")
	phone.WantNot("删除会话")
	phone.Click("关闭")

	// Tapping ellipsis opens top-right pull-down menu (not a bottom sheet) and
	// stays steady as ellipsis even while a send/sync marks a.busy.
	a.busy = true
	phone.Want("会话操作")
	phone.WantNot("同步中")
	a.busy = false
	phone.Click("会话操作")
	if !a.runMenu.open || a.runMenu.mode != runMenuActions {
		t.Fatalf("ellipsis opened mode=%v open=%v, want runMenuActions", a.runMenu.mode, a.runMenu.open)
	}
	phone.Want("编辑标题")
	phone.Want("删除会话")
	phone.WantNot("下拉关闭")
	if menu := phone.Find("编辑标题"); menu.Y > 140 {
		t.Fatalf("pull-down menu should anchor near top-right header, got Y=%d", menu.Y)
	}
	// Tapping 会话权限 flies out a cascading tree submenu to the LEFT of the primary menu.
	phone.Click("会话权限")
	if a.runMenu.mode != runMenuAccess {
		t.Fatalf("expected runMenuAccess cascading submenu, got %v", a.runMenu.mode)
	}
	phone.Want("只读访问")
	phone.Want("工作区访问")
	phone.Want("完全访问")
	phone.Want("编辑标题") // Parent menu stays visible on the right.
	phone.WantNot("下拉关闭")
	parentRow, subRow := phone.Find("会话权限"), phone.Find("只读访问")
	if subRow.X+subRow.Width > parentRow.X {
		t.Fatalf("cascading submenu should fly out to the left of primary menu: sub=%+v parent=%+v", subRow, parentRow)
	}
	// Selecting a permission option collapses only the left flyout while keeping
	// the primary top-right menu open.
	phone.Click("只读访问")
	if !a.runMenu.open || a.runMenu.mode != runMenuActions {
		t.Fatalf("expected only submenu to collapse keeping primary menu open: open=%v mode=%v", a.runMenu.open, a.runMenu.mode)
	}
	phone.Want("编辑标题")
	phone.WantNot("只读访问")
	// Tapping 编辑标题 opens centered native alert and cancel closes it cleanly.
	phone.Click("编辑标题")
	if a.runMenu.mode != runMenuRename {
		t.Fatalf("expected runMenuRename alert, got %v", a.runMenu.mode)
	}
	phone.Want("编辑会话标题")
	phone.WantNot("下拉关闭")
	phone.Click("取消")
	if a.runMenu.open {
		t.Fatal("cancel from detail rename alert should close overlay")
	}

	// iPad: sidebar toggle, title pill, token chip, and ellipsis all align at 44dp.
	pad := windowtest.New(t, window.Options{Width: 1200, Height: 800, Content: el.Root(a)})
	for _, label := range []string{"收起会话列表", "会话详情", "查看会话状态", "会话操作"} {
		b := pad.Find(label)
		if b.Height != 44 {
			t.Fatalf("iPad %s height = %d, want 44", label, b.Height)
		}
	}
	pad.Click("会话详情")
	if !a.runMenu.open || a.runMenu.mode != runMenuStatus {
		t.Fatalf("iPad title pill opened mode=%v, want runMenuStatus", a.runMenu.mode)
	}
	pad.Want("feat/glass-header")
	pad.WantNot("删除会话")
	pad.Click("关闭")
}
