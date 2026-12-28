package mobile

import (
	"testing"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/kit"

	"github.com/openmodu/onecatch/internal/service/mobile"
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
