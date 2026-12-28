package mobile

import (
	"testing"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"
	"github.com/openmodu/onecatch/internal/service/mobile"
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
