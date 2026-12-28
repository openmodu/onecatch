package keeldesktop

import (
	"testing"

	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/ui/el"
)

func TestComposerRepeatedBackspace(t *testing.T) {
	for _, kind := range []string{"key", "ime"} {
		t.Run(kind, func(t *testing.T) {
			a := dagTestApp(t)
			root := el.Root(el.ViewFunc(func(cx *el.Context) el.Element { return el.Div().WFull().HFull().P(20).Child(a.composer(cx)) }))
			router, frame, _ := alignmentRouter(root, 800, 400, 1)
			text := []rune("前缀测试中文\n🙂123456后缀")
			end := len(text) - 2
			router.Queue(key.EditEvent{Text: string(text)}, key.SelectionEvent{Start: end, End: end})
			frame()
			frame()
			for _, count := range []int{1, 1, 3, 4, 1, 1, 1, 2} {
				for range count {
					if kind == "key" {
						router.Queue(key.Event{Name: key.NameDeleteBackward, State: key.Press})
					} else {
						router.Queue(key.EditEvent{Range: key.Range{Start: end - 1, End: end}})
					}
					end--
				}
				frame()
				want := string(text[:end]) + "后缀"
				if a.prompt != want {
					t.Fatalf("after %d repeats got %q want %q", count, a.prompt, want)
				}
			}
			router.Queue(key.Event{Name: key.NameDeleteBackward, State: key.Press}, key.Event{Name: key.NameDeleteBackward, State: key.Release})
			frame()
			frame()
			if got := a.prompt; got != "后缀" {
				t.Fatalf("backspace at start: %q", got)
			}
		})
	}
}
