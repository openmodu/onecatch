package mobile

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"
	domaintasks "github.com/openmodu/onecatch/internal/domain/tasks"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 15, G: 118, B: 110, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPreparePendingImageDownscalesAndValidates(t *testing.T) {
	raw := makeTestPNG(t, 600, 400)
	got, err := preparePendingImage(pickedImage{Name: "shot.png", MIMEType: "image/png", Data: raw})
	if err != nil {
		t.Fatalf("preparePendingImage failed: %v", err)
	}
	if got.Name != "shot.png" || got.MIMEType != "image/png" || got.Thumb == nil {
		t.Fatalf("unexpected pending image: %+v", got)
	}
	if _, err := preparePendingImage(pickedImage{Name: "bad.txt", Data: []byte("not an image")}); err == nil {
		t.Fatal("expected non-image data to be rejected")
	}
	scaled := downscaleImage(image.NewNRGBA(image.Rect(0, 0, 1200, 600)), 240)
	if b := scaled.Bounds(); b.Dx() != 240 || b.Dy() != 120 {
		t.Fatalf("downscaleImage = %dx%d, want 240x120", b.Dx(), b.Dy())
	}
}

func TestTranscriptPreservesUserAndQueuedAttachments(t *testing.T) {
	r := mobile.RunView{
		Prompt: "看下这两张截图",
		Attachments: []domaintasks.Attachment{
			{StoredPath: "/tmp/att/initial.png"},
		},
		Events: []agentrun.Event{
			{Kind: "user_message", Text: "补充一张", Attachments: []string{"/tmp/att/followup.png"}},
		},
		Queued: []worker.QueuedInstruction{
			{ID: "q1", Text: "排队图片", Attachments: []string{"/tmp/att/queued.png"}},
		},
	}
	msgs := transcript(r)
	if len(msgs) != 3 {
		t.Fatalf("transcript len = %d, want 3", len(msgs))
	}
	if len(msgs[0].attachments) != 1 || msgs[0].attachments[0] != "/tmp/att/initial.png" {
		t.Fatalf("prompt attachments = %+v", msgs[0].attachments)
	}
	if len(msgs[1].attachments) != 1 || msgs[1].attachments[0] != "/tmp/att/followup.png" {
		t.Fatalf("followup attachments = %+v", msgs[1].attachments)
	}
	if len(msgs[2].attachments) != 1 || msgs[2].attachments[0] != "/tmp/att/queued.png" {
		t.Fatalf("queued attachments = %+v", msgs[2].attachments)
	}
}

func TestAddingAndRemovingPendingImagesKeepsReplyInputFocused(t *testing.T) {
	a := &client{
		page:   conversation,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		run:    mobile.RunView{ID: "r1", Title: "Test", Status: "running", Runtime: "codex", WorkspaceID: "p1", Prompt: "hi"},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	root := el.Root(a)
	var router input.Router
	var ops op.Ops
	frame := func(h int) input.TextInputState {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(390, h)),
		}
		root.Layout(gtx)
		router.Frame(gtx.Ops)
		return router.TextInputState()
	}

	frame(812)
	tapPos, ok := findSemanticTextboxCenter(&router, "追加指令")
	if !ok {
		t.Fatal("reply textbox not found")
	}
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: tapPos})
	frame(812)
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: tapPos})
	if st := frame(812); st != input.TextInputOpen {
		t.Fatalf("expected TextInputOpen, got %v", st)
	}

	img, err := preparePendingImage(pickedImage{Name: "preview.png", MIMEType: "image/png", Data: makeTestPNG(t, 120, 120)})
	if err != nil {
		t.Fatal(err)
	}
	a.pendingImages = append(a.pendingImages, img)
	if st := frame(440); st == input.TextInputClose {
		t.Fatal("adding pending image unexpectedly closed reply IME")
	}
	if _, ok := findSemanticTextboxCenter(&router, "排队"); !ok {
		t.Fatal("image-only draft should show the queue button")
	}
	a.removePendingImage(0)
	if st := frame(440); st == input.TextInputClose {
		t.Fatal("removing pending image unexpectedly closed reply IME")
	}
	if _, ok := findSemanticTextboxCenter(&router, "中断"); !ok {
		t.Fatal("removing the last image should restore the stop button")
	}
}

func TestSplitMarkdownImagesRespectsCodeFencesAndAngleURLs(t *testing.T) {
	if segs := splitMarkdownImages("纯文本没有图片"); segs != nil {
		t.Fatalf("expected nil fast-path, got %+v", segs)
	}
	inFence := "代码示例：\n```markdown\n![ignore](file:///tmp/ignore.png)\n```\n后面继续"
	if segs := splitMarkdownImages(inFence); segs != nil {
		t.Fatalf("code fence image should be ignored, got %+v", segs)
	}
	inlineCode := "支持 `![返回的图片](<file:///...>)` 和 ``![example](sandbox:/tmp/a.png)`` 语法"
	if segs := splitMarkdownImages(inlineCode); segs != nil {
		t.Fatalf("inline code image syntax should be ignored, got %+v", segs)
	}
	inlineThenReal := "示例 `![ignore](<file:///...>)` 后看真图 ![侧栏](sandbox:/tmp/oc1716side.png)"
	segsInline := splitMarkdownImages(inlineThenReal)
	if len(segsInline) != 2 || segsInline[0].isImage || !segsInline[1].isImage || segsInline[1].src != "sandbox:/tmp/oc1716side.png" {
		t.Fatalf("inlineThenReal = %+v", segsInline)
	}
	if name := imageDisplayName("", "sandbox:/tmp/oc1716side.png"); name != "oc1716side.png" {
		t.Fatalf("imageDisplayName(sandbox) = %q, want oc1716side.png", name)
	}
	mixed := "这是结果：\n\n![返回的图片](<file:///tmp/dir with space/shot.png>)\n\n再看第二张 ![架构图](docs/arch.png \"title\")\n完结"
	segs := splitMarkdownImages(mixed)
	if len(segs) != 5 {
		t.Fatalf("expected 5 segments, got %d: %+v", len(segs), segs)
	}
	if segs[0].isImage || segs[0].text != "这是结果：" {
		t.Fatalf("seg[0] = %+v", segs[0])
	}
	if !segs[1].isImage || segs[1].alt != "返回的图片" || segs[1].src != "file:///tmp/dir with space/shot.png" {
		t.Fatalf("seg[1] = %+v", segs[1])
	}
	if segs[2].isImage || segs[2].text != "再看第二张" {
		t.Fatalf("seg[2] = %+v", segs[2])
	}
	if !segs[3].isImage || segs[3].alt != "架构图" || segs[3].src != "docs/arch.png" {
		t.Fatalf("seg[3] = %+v", segs[3])
	}
	if segs[4].isImage || segs[4].text != "完结" {
		t.Fatalf("seg[4] = %+v", segs[4])
	}
}

func TestLazyImageDoesNotFetchUntilTapped(t *testing.T) {
	a := &client{
		page:   conversation,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		run: mobile.RunView{
			ID: "r1", Title: "Image test", Status: "succeeded", Runtime: "codex", WorkspaceID: "p1",
			Prompt: "截个图",
			Events: []agentrun.Event{
				{Kind: agentrun.KindMessage, Text: "已完成截图：\n\n![首页预览](<file:///tmp/home.png>)"},
			},
		},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	root := el.Root(a)
	var router input.Router
	var ops op.Ops
	ops.Reset()
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(390, 812)),
	}
	root.Layout(gtx)
	router.Frame(gtx.Ops)

	// Opening and rendering the conversation must not trigger any eager remote fetch.
	if len(a.remoteImages) != 0 {
		t.Fatalf("expected zero eager remote fetches on render, got %d", len(a.remoteImages))
	}
	if _, ok := findSemanticTextboxCenter(&router, "加载图片 首页预览"); !ok {
		t.Fatal("expected lazy image trigger card in semantic tree")
	}
}

func TestPrepareAndRenderPendingAndSentVideoAttachments(t *testing.T) {
	mp4 := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0x00, 0x00, 0x02, 0x00}
	mov := []byte{0x00, 0x00, 0x00, 0x14, 'f', 't', 'y', 'p', 'q', 't', ' ', ' ', 0x00, 0x00, 0x00, 0x00}

	vid, err := preparePendingImage(pickedImage{Name: "demo.mp4", MIMEType: "video/mp4", Data: mp4})
	if err != nil {
		t.Fatalf("preparePendingImage(mp4) failed: %v", err)
	}
	if !vid.IsVideo || vid.MIMEType != "video/mp4" || vid.Thumb != nil || vid.Name != "demo.mp4" {
		t.Fatalf("unexpected pending mp4: %+v", vid)
	}
	vidMov, err := preparePendingImage(pickedImage{Name: "recording", Data: mov})
	if err != nil {
		t.Fatalf("preparePendingImage(mov) failed: %v", err)
	}
	if !vidMov.IsVideo || vidMov.MIMEType != "video/quicktime" || vidMov.Name != "recording.mov" {
		t.Fatalf("unexpected pending mov: %+v", vidMov)
	}
	if got := defaultPendingAttachmentPrompt([]pendingImage{vid}); got != "请查看附件视频" {
		t.Fatalf("defaultPendingAttachmentPrompt(video) = %q", got)
	}

	// Render a conversation containing both a sent video attachment card and a
	// pending video tile in the composer dock (must not nil-deref Thumb and must
	// not render a broken image-load card for the video).
	a := &client{
		page:          conversation,
		device:        worker.Info{ID: "mac", Name: "MacBook Pro"},
		pendingImages: []pendingImage{vid},
		run: mobile.RunView{
			ID: "r-vid", Title: "Video test", Status: "succeeded", Runtime: "agy", WorkspaceID: "p1",
			Prompt: "看看这个录屏",
			Attachments: []domaintasks.Attachment{
				{StoredPath: "/tmp/att/attachment_123-screen.mov"},
			},
		},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	w := windowtest.New(t, window.Options{Width: 390, Height: 812, Content: el.Root(a)})
	w.Want("移除视频")
	w.Want("视频附件 · 已发送到电脑 screen.mov")
	w.WantNot("加载图片 screen.mov")
	w.Click("移除视频")
	if len(a.pendingImages) != 0 {
		t.Fatalf("expected pending video removed on click, got %d", len(a.pendingImages))
	}
}
