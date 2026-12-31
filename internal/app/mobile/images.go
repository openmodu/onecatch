package mobile

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/openmodu/onecatch/internal/app/teamui"
	domain "github.com/openmodu/onecatch/internal/domain/team"

	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	_ "github.com/dyike/keel/ui/netimage"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/service/worker"
	_ "golang.org/x/image/webp"
)

const maxPendingImages = 4

type pickedImage struct {
	Name     string
	MIMEType string
	Data     []byte
}

type pendingImage struct {
	Name     string
	MIMEType string
	Data     []byte
	Thumb    *kit.ImageView
	IsVideo  bool
	Size     int64
}

// remoteImageState tracks an on-demand lazy-loaded conversation image.
// Images are never fetched over Wi-Fi until the user taps the card.
type remoteImageState struct {
	loading bool
	errMsg  string
	inline  *kit.ImageView
	full    paint.ImageOp
	natW    int
	natH    int
}

type imagePreviewState struct {
	open    bool
	title   string
	view    paint.ImageOp
	gesture imageGesture
}

type mdSegment struct {
	isImage bool
	text    string
	alt     string
	src     string
}

// splitMarkdownImages splits a Markdown message into alternating prose and
// image segments while ignoring image syntax inside fenced code blocks.
// Returns nil when the message contains no images so callers keep zero overhead.
func splitMarkdownImages(body string) []mdSegment {
	if !strings.Contains(body, "![") {
		return nil
	}
	var out []mdSegment
	var textBuf strings.Builder
	flushText := func() {
		s := strings.TrimSpace(textBuf.String())
		textBuf.Reset()
		if s != "" {
			out = append(out, mdSegment{text: s})
		}
	}

	lines := strings.Split(body, "\n")
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	foundAny := false

	for li, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inFence {
			if ch, n, ok := openingFence(trimmed); ok {
				inFence, fenceChar, fenceLen = true, ch, n
				if textBuf.Len() > 0 {
					textBuf.WriteByte('\n')
				}
				textBuf.WriteString(line)
				continue
			}
		} else {
			if isClosingFence(trimmed, fenceChar, fenceLen) {
				inFence = false
			}
			if textBuf.Len() > 0 {
				textBuf.WriteByte('\n')
			}
			textBuf.WriteString(line)
			continue
		}

		if !strings.Contains(line, "![") {
			if li > 0 && textBuf.Len() > 0 {
				textBuf.WriteByte('\n')
			}
			textBuf.WriteString(line)
			continue
		}

		// Scan this line for one or more ![alt](src) occurrences, skipping
		// inline backtick code spans such as `![example](<file:///...>)`.
		pos := 0
		lineHadText := false
		for pos < len(line) {
			start := findNextMarkdownImageOutsideCode(line, pos)
			if start < 0 {
				rem := line[pos:]
				if rem != "" {
					if !lineHadText && textBuf.Len() > 0 {
						textBuf.WriteByte('\n')
					}
					textBuf.WriteString(rem)
				}
				break
			}
			alt, src, end, ok := parseMarkdownImageAt(line, start)
			if !ok {
				if !lineHadText && textBuf.Len() > 0 {
					textBuf.WriteByte('\n')
				}
				textBuf.WriteString(line[pos : start+2])
				lineHadText = true
				pos = start + 2
				continue
			}
			if before := line[pos:start]; strings.TrimSpace(before) != "" {
				if !lineHadText && textBuf.Len() > 0 {
					textBuf.WriteByte('\n')
				}
				textBuf.WriteString(before)
			}
			flushText()
			out = append(out, mdSegment{isImage: true, alt: strings.TrimSpace(alt), src: src})
			foundAny = true
			lineHadText = false
			pos = end
		}
	}
	if !foundAny {
		return nil
	}
	flushText()
	return out
}

// findNextMarkdownImageOutsideCode finds the next "![" at or after start on
// line while skipping inline CommonMark backtick code spans (`...`, “...“).
func findNextMarkdownImageOutsideCode(line string, start int) int {
	for i := start; i < len(line); {
		if line[i] == '\\' && i+1 < len(line) {
			i += 2
			continue
		}
		if line[i] == '`' {
			ticks := 0
			for i+ticks < len(line) && line[i+ticks] == '`' {
				ticks++
			}
			j := i + ticks
			closed := -1
			for j < len(line) {
				if line[j] == '`' {
					run := 0
					for j+run < len(line) && line[j+run] == '`' {
						run++
					}
					if run == ticks {
						closed = j + run
						break
					}
					j += run
					continue
				}
				j++
			}
			if closed > 0 {
				i = closed
				continue
			}
			i += ticks
			continue
		}
		if line[i] == '!' && i+1 < len(line) && line[i+1] == '[' {
			return i
		}
		i++
	}
	return -1
}

func openingFence(trimmed string) (byte, int, bool) {
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	return ch, n, true
}

func isClosingFence(trimmed string, ch byte, minLen int) bool {
	if len(trimmed) < minLen {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != ch {
			return false
		}
	}
	return true
}

func parseMarkdownImageAt(s string, start int) (alt, src string, end int, ok bool) {
	if start+2 >= len(s) || s[start] != '!' || s[start+1] != '[' {
		return "", "", 0, false
	}
	closeBracket := -1
	depth := 0
	for i := start + 2; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if s[i] == '[' {
			depth++
		} else if s[i] == ']' {
			if depth == 0 {
				closeBracket = i
				break
			}
			depth--
		}
	}
	if closeBracket < 0 || closeBracket+1 >= len(s) || s[closeBracket+1] != '(' {
		return "", "", 0, false
	}
	alt = s[start+2 : closeBracket]
	i := closeBracket + 2
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i >= len(s) {
		return "", "", 0, false
	}
	if s[i] == '<' {
		closeAngle := strings.IndexByte(s[i+1:], '>')
		if closeAngle < 0 {
			return "", "", 0, false
		}
		src = strings.TrimSpace(s[i+1 : i+1+closeAngle])
		j := i + 1 + closeAngle + 1
		closeParen := strings.IndexByte(s[j:], ')')
		if closeParen < 0 {
			return "", "", 0, false
		}
		end = j + closeParen + 1
	} else {
		pDepth := 0
		closeParen := -1
		for j := i; j < len(s); j++ {
			if s[j] == '\\' && j+1 < len(s) {
				j++
				continue
			}
			if s[j] == '(' {
				pDepth++
			} else if s[j] == ')' {
				if pDepth == 0 {
					closeParen = j
					break
				}
				pDepth--
			}
		}
		if closeParen < 0 {
			return "", "", 0, false
		}
		rawDest := strings.TrimSpace(s[i:closeParen])
		// Strip optional markdown title: ![alt](url "title")
		if q := strings.IndexAny(rawDest, "\"'"); q > 0 && rawDest[q-1] == ' ' {
			rawDest = strings.TrimSpace(rawDest[:q])
		}
		src = rawDest
		end = closeParen + 1
	}
	if src == "" {
		return "", "", 0, false
	}
	return alt, src, end, true
}

func imageDisplayName(alt, src string) string {
	if cleanAlt := strings.TrimSpace(cleanDisplayText(alt)); cleanAlt != "" && cleanAlt != "image" {
		return cleanAlt
	}
	cleanSrc := strings.TrimSpace(strings.Trim(src, "<>"))
	if strings.HasPrefix(cleanSrc, "file:") || strings.HasPrefix(cleanSrc, "sandbox:") {
		if u, err := url.Parse(cleanSrc); err == nil {
			if u.Path != "" {
				cleanSrc = u.Path
			} else if u.Opaque != "" {
				cleanSrc = u.Opaque
			}
		}
	} else if strings.HasPrefix(cleanSrc, "http://") || strings.HasPrefix(cleanSrc, "https://") {
		if u, err := url.Parse(cleanSrc); err == nil && u.Path != "" {
			cleanSrc = u.Path
		}
	} else if strings.HasPrefix(cleanSrc, "data:") {
		return "内嵌图片"
	}
	base := strings.TrimSpace(filepath.Base(cleanSrc))
	if base != "" && base != "." && base != "/" {
		return base
	}
	return "返回的图片"
}

// downscaleImage shrinks large bitmaps using crisp box-filtered averaging so
// mobile thumbnails never keep multi-megapixel camera bitmaps resident in RAM.
func downscaleImage(src image.Image, maxSide int) image.Image {
	if src == nil || maxSide <= 0 {
		return src
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || (sw <= maxSide && sh <= maxSide) {
		return src
	}
	var dw, dh int
	if sw >= sh {
		dw = maxSide
		dh = max(1, sh*maxSide/sw)
	} else {
		dh = maxSide
		dw = max(1, sw*maxSide/sh)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		y0 := b.Min.Y + y*sh/dh
		y1 := b.Min.Y + max(y*sh/dh+1, (y+1)*sh/dh)
		if y1 > b.Max.Y {
			y1 = b.Max.Y
		}
		for x := 0; x < dw; x++ {
			x0 := b.Min.X + x*sw/dw
			x1 := b.Min.X + max(x*sw/dw+1, (x+1)*sw/dw)
			if x1 > b.Max.X {
				x1 = b.Max.X
			}
			var rSum, gSum, bSum, aSum, cnt uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					c := color.NRGBAModel.Convert(src.At(sx, sy)).(color.NRGBA)
					rSum += uint64(c.R)
					gSum += uint64(c.G)
					bSum += uint64(c.B)
					aSum += uint64(c.A)
					cnt++
				}
			}
			if cnt == 0 {
				continue
			}
			off := dst.PixOffset(x, y)
			dst.Pix[off] = uint8(rSum / cnt)
			dst.Pix[off+1] = uint8(gSum / cnt)
			dst.Pix[off+2] = uint8(bSum / cnt)
			dst.Pix[off+3] = uint8(aSum / cnt)
		}
	}
	return dst
}

func preparePendingImage(p pickedImage) (pendingImage, error) {
	if len(p.Data) == 0 {
		return pendingImage{}, errors.New("附件内容为空")
	}
	mime := worker.DetectMediaMIME(p.Data, p.Name)
	if !worker.IsSupportedUploadMedia(mime) {
		return pendingImage{}, errors.New("仅支持 PNG、JPEG、WEBP、GIF 图片或 MP4、MOV、WEBM、MKV 视频")
	}
	maxBytes := worker.MaxMediaBytesForMIME(mime)
	if len(p.Data) > maxBytes {
		if worker.IsVideoMIME(mime) {
			return pendingImage{}, errors.New("视频超过 50MB 限制")
		}
		return pendingImage{}, errors.New("图片超过 20MB 限制")
	}
	if worker.IsVideoMIME(mime) {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = "video" + worker.MediaExtension(mime)
		} else if filepath.Ext(name) == "" {
			name += worker.MediaExtension(mime)
		}
		return pendingImage{
			Name:     name,
			MIMEType: mime,
			Data:     p.Data,
			IsVideo:  true,
			Size:     int64(len(p.Data)),
		}, nil
	}
	img, err := core.DecodeImageBytes(p.Data)
	if err != nil {
		return pendingImage{}, errors.New("无法解析所选图片")
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = "image"
	}
	thumb := downscaleImage(img, 240)
	view := kit.Image(thumb, name).Size(58, 58).Fit(kit.ImageCover).Rounded(10)
	return pendingImage{
		Name:     name,
		MIMEType: mime,
		Data:     p.Data,
		Thumb:    view,
		Size:     int64(len(p.Data)),
	}, nil
}

func defaultPendingAttachmentPrompt(items []pendingImage) string {
	hasImage, hasVideo := false, false
	for _, item := range items {
		if item.IsVideo || worker.IsVideoMIME(item.MIMEType) || worker.IsVideoExt(item.Name) {
			hasVideo = true
		} else {
			hasImage = true
		}
	}
	switch {
	case hasVideo && hasImage:
		return "请查看附件"
	case hasVideo:
		return "请查看附件视频"
	default:
		return "请查看附件图片"
	}
}

func formatCompactMediaSize(size int64) string {
	if size <= 0 {
		return "视频"
	}
	const mb = 1 << 20
	const kb = 1 << 10
	if size >= mb {
		return fmt.Sprintf("%.1fM", float64(size)/float64(mb))
	}
	if size >= kb {
		return fmt.Sprintf("%dK", max(1, size/kb))
	}
	return fmt.Sprintf("%dB", size)
}

func (a *client) pendingUploadImages() []worker.UploadedImage {
	if len(a.pendingImages) == 0 {
		return nil
	}
	out := make([]worker.UploadedImage, 0, len(a.pendingImages))
	for _, img := range a.pendingImages {
		out = append(out, worker.UploadedImage{
			Name:     img.Name,
			MIMEType: img.MIMEType,
			Data:     img.Data,
		})
	}
	return out
}

func (a *client) pickImages() {
	if a.busy {
		return
	}
	remaining := maxPendingImages - len(a.pendingImages)
	if remaining <= 0 {
		a.showToast("最多可添加 4 个附件")
		return
	}
	page := a.page
	runID := a.run.ID
	pickPlatformImages(a.win, remaining, func(picked []pickedImage, errMsg string) {
		if len(picked) == 0 && errMsg == "" {
			return
		}
		var ready []pendingImage
		for _, item := range picked {
			p, err := preparePendingImage(item)
			if err != nil {
				if errMsg == "" {
					errMsg = err.Error()
				}
				continue
			}
			ready = append(ready, p)
		}
		core.UpdateIf(func() bool {
			if a.page != page || (page == conversation && a.run.ID != runID) {
				return false
			}
			if len(ready) > 0 {
				room := maxPendingImages - len(a.pendingImages)
				if room > 0 {
					if len(ready) > room {
						ready = ready[:room]
					}
					a.pendingImages = append(a.pendingImages, ready...)
				}
				a.problem = ""
				return true
			}
			if errMsg != "" {
				a.problem = errMsg
				return true
			}
			return false
		})
	})
}

func (a *client) removePendingImage(idx int) {
	if idx < 0 || idx >= len(a.pendingImages) {
		return
	}
	a.pendingImages = append(a.pendingImages[:idx], a.pendingImages[idx+1:]...)
}

func (a *client) renderPendingMediaTile(cx *el.Context, item pendingImage, target float32, onRemove func()) el.Element {
	rmLabel := "移除图片"
	if item.IsVideo {
		rmLabel = "移除视频"
	}
	rmBtn := el.Div().Absolute().Top(-5).Right(-5).Size(el.Dp(target)).Items(el.End).
		Name(rmLabel).OnClick(onRemove).
		Child(el.Div().Size(el.Dp(20)).Rounded(10).Center().Bg(ui.ink).Border(1.5, ui.surface).
			Child(assets.Lucide(cx, "x", 11, ui.surface)))
	if item.IsVideo || item.Thumb == nil {
		badge := formatCompactMediaSize(item.Size)
		tileBg := ui.accentSoft
		iconBg := ui.accent
		if ui.dark {
			tileBg = ui.subtle
		}
		return el.Div().W(el.Dp(58)).H(el.Dp(58)).NoShrink().Rounded(10).
			Bg(tileBg).Border(1, ui.accentBorder).Child(
			el.Div().WFull().HFull().Center().Gap(3).Name("视频附件 "+item.Name).Child(
				el.Div().Size(el.Dp(24)).Rounded(12).Bg(iconBg).Center().Child(
					assets.Lucide(cx, "play", 11, ui.onAccent),
				),
				el.Text(badge).TextSize(10).Medium().TextColor(ui.accentInk).MaxLines(1),
			),
			rmBtn,
		)
	}
	return el.Div().W(el.Dp(58)).H(el.Dp(58)).NoShrink().Rounded(10).
		Bg(ui.subtle).Border(1, ui.seam).Child(
		item.Thumb.Render(cx),
		rmBtn,
	)
}

func (a *client) renderPendingImagesStrip(cx *el.Context) el.Element {
	if len(a.pendingImages) == 0 {
		return nil
	}
	strip := row().Wrap().Gap(8)
	width, _ := a.usableSize(cx)
	target := float32(20)
	if a.usesWorkspaceShell(width) {
		target = 44
	}
	for i := range a.pendingImages {
		idx := i
		item := a.pendingImages[i]
		strip.Child(a.renderPendingMediaTile(cx, item, target, func() { a.removePendingImage(idx) }))
	}
	return strip
}

// loadRemoteImage lazily fetches an image from the paired desktop (or HTTPS
// URL) only when the user explicitly taps the image placeholder card.
func (a *client) loadRemoteImage(src, alt string) {
	src = strings.TrimSpace(src)
	if src == "" {
		return
	}
	if a.remoteImages == nil {
		a.remoteImages = map[string]*remoteImageState{}
	}
	st := a.remoteImages[src]
	if st != nil && (st.loading || st.inline != nil) {
		return
	}
	if st == nil {
		st = &remoteImageState{}
		a.remoteImages[src] = st
	}
	st.loading = true
	st.errMsg = ""

	service := a.service
	runID := a.run.ID
	generation := a.generation
	label := imageDisplayName(alt, src)
	isDirect := strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "data:")

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var decoded image.Image
		var err error
		if isDirect {
			decoded, err = core.DecodeImage(ctx, src)
		} else if service == nil || runID == "" {
			err = errors.New("当前未连接电脑")
		} else {
			var data []byte
			data, _, err = service.ReadConversationImage(ctx, runID, src)
			if err == nil {
				decoded, err = core.DecodeImageBytes(data)
			}
		}
		var inlineImg, fullImg image.Image
		var natW, natH int
		if err == nil && decoded != nil {
			b := decoded.Bounds()
			natW, natH = b.Dx(), b.Dy()
			inlineImg = downscaleImage(decoded, 720)
			fullImg = downscaleImage(decoded, 1600)
		}
		core.UpdateIf(func() bool {
			if a.generation != generation || a.run.ID != runID {
				return false
			}
			cur := a.remoteImages[src]
			if cur == nil {
				return false
			}
			cur.loading = false
			if err != nil || inlineImg == nil {
				cur.errMsg = describeImageLoadError(err)
				return true
			}
			cur.natW, cur.natH = natW, natH
			cur.inline = kit.Image(inlineImg, label).Fit(kit.ImageContain).Rounded(10)
			cur.full = paint.NewImageOp(fullImg)
			return true
		})
	}()
}

func describeImageLoadError(err error) string {
	if err == nil {
		return "加载图片失败，点击重试"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "图片加载超时，点击重试"
	}
	var remoteErr worker.RemoteError
	if errors.As(err, &remoteErr) {
		switch remoteErr.Code {
		case "image_missing":
			return "电脑端图片文件已不存在"
		case "image_too_large":
			return "图片超过 20MB 预览限制"
		case "image_unsupported":
			return "不支持该图片格式"
		case "image_unavailable":
			return "图片不在当前会话允许访问范围内"
		case "images_unavailable":
			return "电脑端暂不支持图片读取，请更新桌面端"
		case "mobile_run_not_found":
			return "会话尚未同步，请返回刷新"
		}
	}
	return "加载图片失败，点击重试"
}

func (a *client) openImagePreview(title string, view paint.ImageOp) {
	if view.Size().X == 0 {
		return
	}
	a.imagePreview = imagePreviewState{
		open:    true,
		title:   cmp.Or(strings.TrimSpace(title), "图片预览"),
		view:    view,
		gesture: imageGesture{zoom: 1},
	}
}

func (a *client) closeImagePreview() {
	a.imagePreview = imagePreviewState{}
}

func (a *client) renderLazyImageCard(cx *el.Context, src, alt string, onBubble bool) el.Element {
	label := imageDisplayName(alt, src)
	var st *remoteImageState
	if a.remoteImages != nil {
		st = a.remoteImages[src]
	}

	// Loaded state: display crisp inline image; tap opens mobile full-screen lightbox.
	if st != nil && st.inline != nil {
		boxBg := ui.surface
		boxBorder := ui.seam
		metaColor := ui.muted
		if onBubble {
			boxBg = color.NRGBA{R: 255, G: 255, B: 255, A: 26}
			boxBorder = color.NRGBA{R: 255, G: 255, B: 255, A: 48}
			metaColor = ui.bubbleInk
		}
		maxW := float32(320)
		if onBubble {
			maxW = 220
		}
		// Keep tall phone screenshots compact inline (tap opens full-screen lightbox).
		dispW, dispH := maxW, float32(200)
		if st.natW > 0 && st.natH > 0 {
			ratio := float32(st.natH) / float32(st.natW)
			dispH = dispW * ratio
			maxH := float32(280)
			if onBubble {
				maxH = 200
			}
			if dispH > maxH {
				dispH = maxH
				dispW = max(96, dispH/ratio)
			}
			if dispH < 72 {
				dispH = 72
			}
		}
		fullView := st.full
		inlineCopy := *st.inline
		inlineCopy.Size(dispW, dispH)
		sizeHint := ""
		if st.natW > 0 && st.natH > 0 {
			sizeHint = fmt.Sprintf("%d×%d", st.natW, st.natH)
		}
		cardEl := el.Div().Rounded(12).Bg(boxBg).Border(1, boxBorder).P(6).Gap(6).
			Active(func(s *el.Style) { s.Bg(ui.subtle) }).
			OnClick(func() { a.openImagePreview(label, fullView) }).
			Child(
				el.Div().W(el.Dp(dispW)).H(el.Dp(dispH)).Rounded(10).Center().Child(inlineCopy.Render(cx)),
				row().Gap(6).Px(4).Child(
					el.Text(label).TextSize(microSize).TextColor(metaColor).MaxLines(1).Grow().W(el.Dp(0)),
					el.Text(sizeHint).Mono().TextSize(microSize).TextColor(metaColor).NoShrink(),
					assets.Lucide(cx, "maximize-2", 12, metaColor),
				),
			)
		if !onBubble {
			cardEl.MaxW(el.Dp(maxW + 14))
		}
		return cardEl
	}

	// Idle / Loading / Error lazy placeholder card — zero remote fetch until tapped.
	cardBg, cardBorder := ui.surface, ui.seam
	iconBg, iconFg := ui.accentSoft, ui.accentInk
	titleClr, subClr := ui.ink, ui.muted
	pillBg, pillFg := ui.accentSoft, ui.accentInk
	if onBubble {
		cardBg = color.NRGBA{R: 255, G: 255, B: 255, A: 28}
		cardBorder = color.NRGBA{R: 255, G: 255, B: 255, A: 54}
		iconBg = color.NRGBA{R: 255, G: 255, B: 255, A: 40}
		iconFg = ui.bubbleInk
		titleClr = ui.bubbleInk
		subClr = color.NRGBA{R: 255, G: 255, B: 255, A: 210}
		pillBg = color.NRGBA{R: 255, G: 255, B: 255, A: 44}
		pillFg = ui.bubbleInk
	}

	subtitle := "点击从电脑加载图片"
	if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
		subtitle = "点击加载远端图片"
	}
	actionText := "加载"
	iconName := "picture-in-picture-2"
	isLoading := st != nil && st.loading
	if isLoading {
		subtitle = "正在从远端拉取图片…"
		actionText = "加载中"
		iconName = "loader-circle"
	} else if st != nil && st.errMsg != "" {
		subtitle = st.errMsg
		actionText = "重试"
		iconName = "refresh-cw"
		if !onBubble {
			cardBg, cardBorder = ui.dangerSoft, ui.dangerBorder
			iconBg, iconFg = ui.surface, ui.danger
			pillBg, pillFg = ui.surface, ui.danger
		}
	}

	cardEl := row().Name("加载图片 "+label).Gap(10).Px(11).Py(9).Rounded(12).
		Bg(cardBg).Border(1, cardBorder).
		Child(
			el.Div().W(el.Dp(34)).H(el.Dp(34)).NoShrink().Rounded(9).Bg(iconBg).Center().Child(
				assets.Lucide(cx, iconName, 16, iconFg),
			),
			el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
				el.Text(label).TextSize(subSize).Medium().TextColor(titleClr).MaxLines(1),
				el.Text(subtitle).TextSize(microSize).TextColor(subClr).MaxLines(1),
			),
			el.Div().Px(9).Py(4).Rounded(9).Bg(pillBg).NoShrink().Child(
				el.Text(actionText).TextSize(microSize).Medium().TextColor(pillFg),
			),
		)
	if !isLoading {
		s, l := src, alt
		cardEl.Active(func(st *el.Style) { st.Bg(ui.subtle) }).OnClick(func() {
			a.loadRemoteImage(s, l)
		})
	}
	if !onBubble {
		cardEl.WFull()
	}
	return cardEl
}

func attachmentDisplayName(path string) string {
	name := strings.TrimSpace(filepath.Base(strings.TrimSpace(path)))
	if strings.HasPrefix(name, "attachment_") {
		if _, original, ok := strings.Cut(name, "-"); ok && original != "" {
			name = original
		}
	}
	if name == "" || name == "." || name == "/" {
		return "附件"
	}
	return name
}

func isLikelyImageAttachmentPath(path string) bool {
	p := strings.TrimSpace(path)
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") || strings.HasPrefix(p, "data:") {
		return true
	}
	switch strings.ToLower(filepath.Ext(p)) {
	case "", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".tif", ".tiff":
		return true
	}
	return false
}

func (a *client) renderStaticAttachmentCard(cx *el.Context, path, iconName, subtitle, badge string, onBubble bool) el.Element {
	label := attachmentDisplayName(path)
	cardBg, cardBorder := ui.surface, ui.seam
	iconBg, iconFg := ui.accentSoft, ui.accentInk
	titleClr, subClr := ui.ink, ui.muted
	pillBg, pillFg := ui.accentSoft, ui.accentInk
	if onBubble {
		cardBg = color.NRGBA{R: 255, G: 255, B: 255, A: 28}
		cardBorder = color.NRGBA{R: 255, G: 255, B: 255, A: 54}
		iconBg = color.NRGBA{R: 255, G: 255, B: 255, A: 40}
		iconFg = ui.bubbleInk
		titleClr = ui.bubbleInk
		subClr = color.NRGBA{R: 255, G: 255, B: 255, A: 210}
		pillBg = color.NRGBA{R: 255, G: 255, B: 255, A: 44}
		pillFg = ui.bubbleInk
	}
	cardEl := row().Name(subtitle+" "+label).Gap(10).Px(11).Py(9).Rounded(12).
		Bg(cardBg).Border(1, cardBorder).
		Child(
			el.Div().W(el.Dp(34)).H(el.Dp(34)).NoShrink().Rounded(9).Bg(iconBg).Center().Child(
				assets.Lucide(cx, iconName, 16, iconFg),
			),
			el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
				el.Text(label).TextSize(subSize).Medium().TextColor(titleClr).MaxLines(1),
				el.Text(subtitle).TextSize(microSize).TextColor(subClr).MaxLines(1),
			),
			el.Div().Px(8).Py(4).Rounded(9).Bg(pillBg).NoShrink().Child(
				el.Text(badge).TextSize(microSize).Medium().TextColor(pillFg),
			),
		)
	if !onBubble {
		cardEl.WFull()
	}
	return cardEl
}

func (a *client) renderMessageAttachments(cx *el.Context, paths []string, onBubble bool) el.Element {
	teamMedia := a.inTeamMode() && a.team.view == "session" && domain.IsHubTask(a.team.session.taskID)
	return a.renderAttachmentCards(cx, paths, onBubble, teamMedia)
}

func (a *client) renderAttachmentCards(cx *el.Context, paths []string, onBubble, teamMedia bool) el.Element {
	if len(paths) == 0 {
		return nil
	}
	col := el.Div().Gap(6)
	for _, raw := range paths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		switch {
		case worker.IsVideoExt(p):
			badge := strings.ToUpper(strings.TrimPrefix(filepath.Ext(p), "."))
			if badge == "" {
				badge = "视频"
			}
			col.Child(a.renderStaticAttachmentCard(cx, p, "play", "视频附件 · 已发送到电脑", badge, onBubble))
		case teamMedia:
			col.Child(teamui.MediaLinks([]string{p}, a.openTeamMedia))
		case !isLikelyImageAttachmentPath(p):
			col.Child(a.renderStaticAttachmentCard(cx, p, "paperclip", "文件附件 · 已发送到电脑", "文件", onBubble))
		default:
			col.Child(a.renderLazyImageCard(cx, p, attachmentDisplayName(p), onBubble))
		}
	}
	return col
}

func (a *client) renderImagePreviewOverlay(cx *el.Context) el.Element {
	if !a.imagePreview.open {
		return nil
	}
	scrim := color.NRGBA{R: 10, G: 12, B: 16, A: 242}
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	pillBg := color.NRGBA{R: 255, G: 255, B: 255, A: 32}

	// The scrim covers the full window, but controls must stay below system bars.
	safe := a.safeInsets()
	topBar := row().Gap(10).Pl(14+safe.Left).Pr(14+safe.Right).Pt(12+safe.Top).Pb(8).NoShrink().Child(
		el.Text(a.imagePreview.title).TextSize(subSize).Medium().TextColor(white).MaxLines(1).Grow().W(el.Dp(0)),
		row().Name("关闭预览").Gap(4).Px(12).H(el.Dp(44)).Rounded(22).Bg(pillBg).
			OnClick(a.closeImagePreview).
			Child(
				assets.Lucide(cx, "x", 15, white),
				el.Text("关闭").TextSize(captionSize).Medium().TextColor(white),
			),
	)
	canvas := el.Widget(core.Func(a.layoutImagePreview)).Grow().WFull().H(el.Dp(0)).
		Role("image").Name(a.imagePreview.title)

	return el.Div().Absolute().Top(0).Bottom(0).Left(0).Right(0).Bg(scrim).Child(
		topBar,
		canvas,
	)
}
