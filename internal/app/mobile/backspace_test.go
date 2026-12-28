package mobile

import (
	"testing"

	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/ui/kit"
	"github.com/openmodu/onecatch/internal/service/mobile"
)

func TestReplyRepeatedBackspace(t *testing.T) {
	for _, kind := range []string{"key", "ime"} {
		t.Run(kind, func(t *testing.T) {
			a := &client{page: conversation, run: mobile.RunView{ID: "r1", Title: "test", Status: "running", Runtime: "codex", WorkspaceID: "p1", Prompt: "hi"}}
			a.scroll = kit.MessageScroller(nil, 92, a.row)
			a.setMessages()
			router, frame := focusTouchInput(t, "chat-dock", "追加指令", a)
			text := []rune("前缀测试中文\n🙂123456后缀")
			end := len(text) - 2
			router.Queue(key.EditEvent{Text: string(text)}, key.SelectionEvent{Start: end, End: end}, key.SnippetEvent{Start: 0, End: len(text)})
			frame(420)
			frame(420)
			for _, count := range []int{1, 1, 3, 4, 1, 1, 1, 2} {
				for range count {
					if kind == "key" {
						router.Queue(key.Event{Name: key.NameDeleteBackward, State: key.Press})
					} else {
						router.Queue(key.EditEvent{Range: key.Range{Start: end - 1, End: end}})
					}
					end--
				}
				frame(420)
				want := string(text[:end]) + "后缀"
				if got := router.EditorState().Snippet.Text; got != want {
					t.Fatalf("keyboard context = %q, want %q", got, want)
				}
				if a.draft != want {
					t.Fatalf("after %d repeats got %q want %q", count, a.draft, want)
				}
			}
			router.Queue(key.Event{Name: key.NameDeleteBackward, State: key.Press}, key.Event{Name: key.NameDeleteBackward, State: key.Release})
			frame(420)
			frame(420)
			if got := a.draft; got != "后缀" {
				t.Fatalf("backspace at start: %q", got)
			}
		})
	}
}
