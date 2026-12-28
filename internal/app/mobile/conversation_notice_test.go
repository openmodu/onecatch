package mobile

import (
	"strings"
	"testing"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/kit"
)

func TestConversationNoticeKeepsHeaderAndDraft(t *testing.T) {
	a := &client{page: conversation, draft: "草稿"}
	a.run.ID = "run"
	a.run.Status = "running"
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	router, frame := focusTouchInput(t, "notice", "追加指令", a)
	frame(420)
	back, ok := findSemanticTextboxCenter(router, "返回")
	if !ok {
		t.Fatal("missing back button")
	}
	editor, _ := findSemanticTextboxCenter(router, "追加指令")
	a.problem = strings.Repeat("消息发送失败，请检查电脑连接。", 16)
	if frame(420) == input.TextInputClose {
		t.Fatal("notice closed the keyboard")
	}
	closeAt, ok := findSemanticTextboxCenter(router, "关闭提示")
	if !ok || closeAt.Y >= editor.Y || closeAt.Y < editor.Y-96 {
		t.Fatalf("notice %v editor %v", closeAt, editor)
	}
	if after, _ := findSemanticTextboxCenter(router, "返回"); after != back {
		t.Fatalf("header moved: %v -> %v", back, after)
	}
	for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
		router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 1, Position: closeAt})
		frame(420)
	}
	if a.problem != "" || a.draft != "草稿" {
		t.Fatal("dismiss should only clear the notice")
	}
	a.stale, a.problem = true, reconnectNotice
	frame(420)
	if retry, ok := findSemanticTextboxCenter(router, "重新同步"); !ok || retry.Y < 340 {
		t.Fatalf("retry not at bottom: %v", retry)
	}
	a.syncRecovered()
	frame(420)
	if _, ok := findSemanticTextboxCenter(router, "重新同步"); ok {
		t.Fatal("retry remained after reconnect")
	}
}
