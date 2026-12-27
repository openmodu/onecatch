package mobile

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/gio/text"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/markdown"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	gmtext "github.com/yuin/goldmark/text"
	"golang.org/x/image/math/fixed"
)

const longPressDuration = 350 * time.Millisecond

type longPressRecognizer struct {
	mu         sync.Mutex
	active     bool
	fired      bool
	wantGrab   bool
	id         pointer.ID
	origin     f32.Point
	lastOrigin image.Point
	timer      *time.Timer
	onStart    func(localPos, rootPos f32.Point)
	onDrag     func(localPos, rootPos f32.Point)
	onEnd      func()
}

func (r *longPressRecognizer) cancelLocked() {
	r.active = false
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

func (r *longPressRecognizer) decorate(
	cx *el.Context,
	onStart func(localPos, rootPos f32.Point),
	onDrag func(localPos, rootPos f32.Point),
	onEnd func(),
) func(core.C, func()) {
	r.onStart = onStart
	r.onDrag = onDrag
	r.onEnd = onEnd
	return func(gtx core.C, draw func()) {
		origin := image.Point{}
		if cx != nil {
			origin, _ = cx.PaintGeometry()
		}
		inputOrigin := r.lastOrigin
		if gtx.Enabled() {
			r.lastOrigin = origin
		}
		bounds := image.Rectangle{Max: gtx.Constraints.Max}
		if bounds.Empty() {
			draw()
			return
		}
		// Wrap children so normal taps still reach links/copy buttons and normal
		// swipes still scroll, while a 350ms hold activates selection and grabs
		// the active finger for seamless long-press-and-drag!
		area := clip.Rect(bounds).Push(gtx.Ops)
		event.Op(gtx.Ops, r)
		draw()
		area.Pop()

		if !gtx.Enabled() {
			return
		}

		r.mu.Lock()
		if r.wantGrab && r.fired {
			r.wantGrab = false
			grabID := r.id
			r.mu.Unlock()
			gtx.Execute(pointer.GrabCmd{Tag: r, ID: grabID})
		} else {
			r.mu.Unlock()
		}

		slop := float32(gtx.Dp(10))
		for {
			ev, ok := gtx.Event(pointer.Filter{
				Target: r,
				Kinds:  pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel,
			})
			if !ok {
				break
			}
			pe, ok := ev.(pointer.Event)
			if !ok {
				continue
			}
			rootPt := f32.Pt(pe.Position.X+float32(inputOrigin.X), pe.Position.Y+float32(inputOrigin.Y))
			localPt := f32.Pt(rootPt.X-float32(origin.X), rootPt.Y-float32(origin.Y))
			switch pe.Kind {
			case pointer.Press:
				r.mu.Lock()
				r.cancelLocked()
				r.active = true
				r.fired = false
				r.wantGrab = false
				r.id = pe.PointerID
				r.origin = pe.Position
				posLocal := localPt
				posRoot := rootPt
				cb := r.onStart
				r.timer = time.AfterFunc(longPressDuration, func() {
					r.mu.Lock()
					if !r.active {
						r.mu.Unlock()
						return
					}
					r.active = false
					r.fired = true
					r.wantGrab = true
					r.timer = nil
					r.mu.Unlock()
					core.Update(func() {
						window.TriggerHaptic(window.HapticLight)
						if cb != nil {
							cb(posLocal, posRoot)
						}
					})
				})
				r.mu.Unlock()
			case pointer.Drag:
				r.mu.Lock()
				if r.fired && pe.PointerID == r.id {
					cb := r.onDrag
					r.mu.Unlock()
					if cb != nil {
						core.Call(gtx, func() { cb(localPt, rootPt) })
					}
					continue
				}
				if r.active && pe.PointerID == r.id {
					dx := pe.Position.X - r.origin.X
					dy := pe.Position.Y - r.origin.Y
					if dx*dx+dy*dy > slop*slop {
						r.cancelLocked()
					}
				}
				r.mu.Unlock()
			case pointer.Release, pointer.Cancel:
				r.mu.Lock()
				wasFired := r.fired && pe.PointerID == r.id
				if pe.PointerID == r.id {
					r.cancelLocked()
					r.fired = false
					r.wantGrab = false
				}
				cb := r.onEnd
				r.mu.Unlock()
				if wasFired && cb != nil {
					core.Call(gtx, cb)
				}
			}
		}
	}
}

// dismissTapRecognizer dismisses active text selection on a quick tap outside
// the handles while allowing vertical scrolling untouched.
type dismissTapRecognizer struct {
	tag     struct{}
	down    bool
	moved   bool
	id      pointer.ID
	pressPt f32.Point
}

func (d *dismissTapRecognizer) decorate(active func() bool, onDismiss func()) func(core.C, func()) {
	return func(gtx core.C, draw func()) {
		bounds := image.Rectangle{Max: gtx.Constraints.Max}
		if bounds.Empty() || !active() {
			draw()
			return
		}
		area := clip.Rect(bounds).Push(gtx.Ops)
		event.Op(gtx.Ops, &d.tag)
		draw()
		area.Pop()

		if !gtx.Enabled() {
			return
		}
		slop := float32(gtx.Dp(10))
		slop2 := slop * slop
		for {
			ev, ok := gtx.Event(pointer.Filter{
				Target: &d.tag,
				Kinds:  pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel,
			})
			if !ok {
				break
			}
			pe, ok := ev.(pointer.Event)
			if !ok {
				continue
			}
			switch pe.Kind {
			case pointer.Press:
				d.down = true
				d.moved = false
				d.id = pe.PointerID
				d.pressPt = pe.Position
			case pointer.Drag:
				if d.down && pe.PointerID == d.id {
					if dist2(pe.Position, d.pressPt) > slop2 {
						d.moved = true
					}
				}
			case pointer.Release:
				if d.down && pe.PointerID == d.id {
					wasTap := !d.moved
					d.down = false
					if wasTap && active() && onDismiss != nil {
						core.Call(gtx, onDismiss)
					}
				}
			case pointer.Cancel:
				if pe.PointerID == d.id {
					d.down = false
				}
			}
		}
	}
}

type touchSelectionState struct {
	active       bool
	key          string
	doc          *markdown.Doc
	text         string
	runes        []rune
	start        int
	end          int
	textClr      color.NRGBA
	selBgClr     color.NRGBA
	handleClr    color.NRGBA
	sizeSp       float32
	pendingPress bool
	pressPos     f32.Point
	startedAt    time.Time
	drag         int // 0=none, 1=start handle, 2=end handle, 3=long-press sweep
	anchorStart  int
	anchorEnd    int
	ptrID        pointer.ID
	pointerRoot  f32.Point
	lastOrigin   image.Point
	lastScroll   time.Time
	scrollCarry  float64
	docGeom      docGeometry
	docCacheKey  docGeomCacheKey
	plainLayout  shapedLayout
	// Selection rectangle in scroll-viewport pixel coordinates, used to float
	// the Android ActionMode pill and magnifier loupe directly in the viewport
	// layer so they are never clipped by individual message rows.
	selViewRect       image.Rectangle
	viewSize          image.Point
	hasSelRect        bool
	activeCaret       int
	activeCaretViewPt image.Point
	hasActiveCaretPt  bool
	tag               struct{}
}

type docGeomCacheKey struct {
	text       string
	width      int
	height     int
	blockCount int
}

type docBlockGeom struct {
	rect      image.Rectangle
	runeStart int
	runeEnd   int
	layout    shapedLayout
}

type docGeometry struct {
	blocks []docBlockGeom
}

type shapedCluster struct {
	runeStart int
	runeEnd   int
	x0, x1    float32
	yTop      float32
	yBottom   float32
	line      int
}

type shapedLine struct {
	yBaseline int32
	yTop      float32
	yBottom   float32
	glyphs    []text.Glyph
}

type shapedLayout struct {
	lines    []shapedLine
	clusters []shapedCluster
	height   int
}

func activeFace() font.Typeface {
	if theme.Material != nil && theme.Material.Face != "" {
		return theme.Material.Face
	}
	return theme.Face
}

func selectionBgColor() color.NRGBA {
	if markdown.SelectionBg.A != 0 {
		return markdown.SelectionBg
	}
	return ui.accentSoft
}

func layoutTouchText(gtx core.C, str string, sizeSp float32, maxWidth int) shapedLayout {
	return layoutTouchTextStyled(gtx, str, activeFace(), font.Normal, sizeSp, 1.48, maxWidth)
}

func layoutTouchTextStyled(gtx core.C, str string, face font.Typeface, weight font.Weight, sizeSp float32, lineHeightMul float64, maxWidth int) shapedLayout {
	sh := theme.Material.Shaper
	if sh == nil || maxWidth <= 0 || str == "" {
		return shapedLayout{}
	}
	pxSize := fixed.I(gtx.Sp(unit.Sp(sizeSp)))
	lineHeight := fixed.I(int(math.Round(float64(gtx.Sp(unit.Sp(sizeSp))) * lineHeightMul)))
	params := text.Parameters{
		Font:            font.Font{Typeface: face, Weight: weight},
		PxPerEm:         pxSize,
		MaxWidth:        maxWidth,
		MinWidth:        0,
		LineHeight:      lineHeight,
		LineHeightScale: 1,
	}
	sh.LayoutString(params, str)

	var out shapedLayout
	var lineGlyphs []text.Glyph
	var lineAscent, lineDescent fixed.Int26_6
	var lineY int32
	hasLine := false

	runeCursor := 0
	var clusterStartX fixed.Int26_6
	var clusterAdvance fixed.Int26_6
	clusterOpen := false

	flushLine := func() {
		if !hasLine {
			return
		}
		yTop := float32(lineY) - float32(lineAscent)/64.0
		yBot := float32(lineY) + float32(lineDescent)/64.0
		if yBot <= yTop {
			yBot = yTop + float32(gtx.Sp(unit.Sp(sizeSp)))
		}
		lineIdx := len(out.lines)
		out.lines = append(out.lines, shapedLine{
			yBaseline: lineY,
			yTop:      yTop,
			yBottom:   yBot,
			glyphs:    append([]text.Glyph(nil), lineGlyphs...),
		})
		for i := len(out.clusters) - 1; i >= 0 && out.clusters[i].line == lineIdx; i-- {
			out.clusters[i].yTop = yTop
			out.clusters[i].yBottom = yBot
		}
		if int(math.Ceil(float64(yBot))) > out.height {
			out.height = int(math.Ceil(float64(yBot)))
		}
		lineGlyphs = lineGlyphs[:0]
		lineAscent, lineDescent = 0, 0
		hasLine = false
	}

	for {
		g, ok := sh.NextGlyph()
		if !ok {
			break
		}
		if hasLine && g.Y != lineY {
			flushLine()
		}
		if !hasLine {
			hasLine = true
			lineY = g.Y
		}
		if g.Ascent > lineAscent {
			lineAscent = g.Ascent
		}
		if g.Descent > lineDescent {
			lineDescent = g.Descent
		}
		lineGlyphs = append(lineGlyphs, g)

		if !clusterOpen {
			clusterStartX = g.X
			clusterAdvance = 0
			clusterOpen = true
		}
		clusterAdvance += g.Advance
		if g.Flags&text.FlagClusterBreak != 0 {
			nRunes := int(g.Runes)
			if nRunes > 0 {
				x0 := float32(clusterStartX) / 64.0
				x1 := float32(clusterStartX+clusterAdvance) / 64.0
				if x1 < x0 {
					x0, x1 = x1, x0
				}
				out.clusters = append(out.clusters, shapedCluster{
					runeStart: runeCursor,
					runeEnd:   runeCursor + nRunes,
					x0:        x0,
					x1:        x1,
					line:      len(out.lines),
				})
				runeCursor += nRunes
			}
			clusterOpen = false
		}
	}
	flushLine()
	if len(out.lines) > 0 && out.lines[0].yTop < 0 {
		shift := -out.lines[0].yTop
		shiftInt := int32(math.Ceil(float64(shift)))
		for i := range out.lines {
			out.lines[i].yBaseline += shiftInt
			out.lines[i].yTop += float32(shiftInt)
			out.lines[i].yBottom += float32(shiftInt)
			for j := range out.lines[i].glyphs {
				out.lines[i].glyphs[j].Y += shiftInt
			}
		}
		for i := range out.clusters {
			out.clusters[i].yTop += float32(shiftInt)
			out.clusters[i].yBottom += float32(shiftInt)
		}
		out.height += int(shiftInt)
	}
	return out
}

// mdSpan represents a styled inline segment parsed from Markdown source so our
// caret/handle measurement matches bold, inline-code, and heading glyph widths.
type mdSpan struct {
	text string
	bold bool
	mono bool
}

type mdBlockStyle struct {
	plain  string
	spans  []mdSpan
	sizeSp float32
	bold   bool
	isCode bool
}

var mdParser = goldmark.New(goldmark.WithExtensions(extension.GFM))

func parseMarkdownBlockStyles(source string) []mdBlockStyle {
	if strings.TrimSpace(source) == "" {
		return nil
	}
	src := []byte(source)
	root := mdParser.Parser().Parse(gmtext.NewReader(src))
	headingSizes := [...]float32{bodySize, 24, 20, 17, 15, 15, 15}
	var out []mdBlockStyle

	var collectInline func(n ast.Node, bold bool, spans *[]mdSpan)
	collectInline = func(n ast.Node, bold bool, spans *[]mdSpan) {
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			switch node := c.(type) {
			case *ast.Text:
				seg := string(node.Segment.Value(src))
				if seg != "" {
					*spans = append(*spans, mdSpan{text: seg, bold: bold})
				}
				if node.HardLineBreak() {
					*spans = append(*spans, mdSpan{text: "\n", bold: bold})
				} else if node.SoftLineBreak() {
					*spans = append(*spans, mdSpan{text: " ", bold: bold})
				}
			case *ast.String:
				if len(node.Value) > 0 {
					*spans = append(*spans, mdSpan{text: string(node.Value), bold: bold})
				}
			case *ast.CodeSpan:
				var b strings.Builder
				for cc := node.FirstChild(); cc != nil; cc = cc.NextSibling() {
					if t, ok := cc.(*ast.Text); ok {
						b.Write(t.Segment.Value(src))
					}
				}
				if b.Len() > 0 {
					*spans = append(*spans, mdSpan{text: b.String(), mono: true})
				}
			case *ast.Emphasis:
				collectInline(node, bold || node.Level >= 2, spans)
			case *ast.Image:
				var alt []mdSpan
				collectInline(node, bold, &alt)
				*spans = append(*spans, alt...)
			default:
				collectInline(node, bold, spans)
			}
		}
	}

	var walk func(n ast.Node)
	walk = func(n ast.Node) {
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			switch node := c.(type) {
			case *ast.Heading:
				var spans []mdSpan
				collectInline(node, true, &spans)
				sz := headingSizes[min(node.Level, 6)]
				out = append(out, mdBlockStyle{plain: joinSpans(spans), spans: spans, sizeSp: sz, bold: true})
			case *ast.Paragraph, *ast.TextBlock:
				var spans []mdSpan
				collectInline(node, false, &spans)
				if p := joinSpans(spans); p != "" {
					out = append(out, mdBlockStyle{plain: p, spans: spans, sizeSp: bodySize})
				}
			case *ast.FencedCodeBlock:
				var b strings.Builder
				lines := node.Lines()
				for i := 0; i < lines.Len(); i++ {
					seg := lines.At(i)
					b.Write(seg.Value(src))
				}
				code := strings.TrimRight(b.String(), "\n")
				out = append(out, mdBlockStyle{plain: code, spans: []mdSpan{{text: code, mono: true}}, sizeSp: 13, isCode: true})
			case *ast.CodeBlock:
				var b strings.Builder
				lines := node.Lines()
				for i := 0; i < lines.Len(); i++ {
					seg := lines.At(i)
					b.Write(seg.Value(src))
				}
				code := strings.TrimRight(b.String(), "\n")
				out = append(out, mdBlockStyle{plain: code, spans: []mdSpan{{text: code, mono: true}}, sizeSp: 13, isCode: true})
			default:
				walk(node)
			}
		}
	}
	walk(root)
	return out
}

func joinSpans(spans []mdSpan) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.text)
	}
	return b.String()
}

// layoutMixedSpans shapes a block with mixed Normal/Bold/InlineCode runs so
// cluster X positions match Keel markdown's richText layout accurately.
func layoutMixedSpans(gtx core.C, spans []mdSpan, baseSp float32, maxWidth int) shapedLayout {
	sh := theme.Material.Shaper
	if sh == nil || maxWidth <= 0 || len(spans) == 0 {
		return shapedLayout{}
	}
	lineH := float32(math.Round(float64(gtx.Sp(unit.Sp(baseSp))) * 1.55))
	if lineH < 14 {
		lineH = 14
	}
	var out shapedLayout
	lineIdx := 0
	curX := float32(0)
	curY := float32(0)
	runeCursor := 0

	newLine := func() {
		out.lines = append(out.lines, shapedLine{
			yTop:    curY,
			yBottom: curY + lineH,
		})
		lineIdx = len(out.lines)
		curX = 0
		curY += lineH
	}

	monoFace := activeFace()
	if markdown.MonoFace != "" {
		monoFace = markdown.MonoFace
	}
	codePad := float32(gtx.Dp(2))

	for _, sp := range spans {
		if sp.text == "" {
			continue
		}
		face := activeFace()
		weight := font.Normal
		spSize := baseSp
		if sp.mono {
			face = monoFace
			spSize = baseSp * 0.9
		} else if sp.bold {
			weight = font.Bold
		}
		pxSize := fixed.I(gtx.Sp(unit.Sp(spSize)))

		if sp.mono && curX > 0 {
			curX += codePad
		}
		rem := sp.text
		for len(rem) > 0 {
			if rem[0] == '\n' {
				out.clusters = append(out.clusters, shapedCluster{
					runeStart: runeCursor,
					runeEnd:   runeCursor + 1,
					x0:        curX,
					x1:        curX,
					yTop:      curY,
					yBottom:   curY + lineH,
					line:      lineIdx,
				})
				runeCursor++
				rem = rem[1:]
				newLine()
				continue
			}
			avail := maxWidth - int(math.Ceil(float64(curX)))
			if avail < gtx.Sp(unit.Sp(spSize)) && curX > 0 {
				newLine()
				avail = maxWidth
			}
			sh.LayoutString(text.Parameters{
				Font:     font.Font{Typeface: face, Weight: weight},
				PxPerEm:  pxSize,
				MaxWidth: max(1, avail),
			}, rem)

			firstLineY := int32(0)
			hasFirst := false
			consumedRunes := 0
			var cStartX, cAdv fixed.Int26_6
			cOpen := false
			lineWidth := float32(0)
			for {
				g, ok := sh.NextGlyph()
				if !ok {
					break
				}
				if !hasFirst {
					hasFirst = true
					firstLineY = g.Y
				} else if g.Y != firstLineY {
					break
				}
				if !cOpen {
					cStartX = g.X
					cAdv = 0
					cOpen = true
				}
				cAdv += g.Advance
				if g.Flags&text.FlagClusterBreak != 0 {
					nR := int(g.Runes)
					if nR > 0 {
						x0 := curX + float32(cStartX)/64.0
						x1 := curX + float32(cStartX+cAdv)/64.0
						if x1 < x0 {
							x0, x1 = x1, x0
						}
						out.clusters = append(out.clusters, shapedCluster{
							runeStart: runeCursor,
							runeEnd:   runeCursor + nR,
							x0:        x0,
							x1:        x1,
							yTop:      curY,
							yBottom:   curY + lineH,
							line:      lineIdx,
						})
						runeCursor += nR
						consumedRunes += nR
						if x1-curX > lineWidth {
							lineWidth = x1 - curX
						}
					}
					cOpen = false
				}
			}
			if consumedRunes == 0 {
				// Advance at least 1 rune to guarantee termination.
				_, sz := utf8.DecodeRuneInString(rem)
				runeCursor++
				rem = rem[sz:]
				continue
			}
			byteCut := 0
			for r := 0; r < consumedRunes && byteCut < len(rem); r++ {
				_, sz := utf8.DecodeRuneInString(rem[byteCut:])
				byteCut += sz
			}
			rem = rem[byteCut:]
			curX += lineWidth
			if len(rem) > 0 {
				newLine()
			}
		}
		if sp.mono {
			curX += codePad
		}
	}
	out.lines = append(out.lines, shapedLine{yTop: curY, yBottom: curY + lineH})
	out.height = int(math.Ceil(float64(curY + lineH)))
	return out
}

func (l shapedLayout) hitIndex(pt f32.Point, totalRunes int) int {
	if len(l.clusters) == 0 {
		return 0
	}
	bestLine := 0
	bestLineDist := float32(math.MaxFloat32)
	for i, ln := range l.lines {
		var d float32
		if pt.Y < ln.yTop {
			d = ln.yTop - pt.Y
		} else if pt.Y > ln.yBottom {
			d = pt.Y - ln.yBottom
		}
		if d < bestLineDist {
			bestLineDist = d
			bestLine = i
		}
	}
	lastOnLine := -1
	for i, c := range l.clusters {
		if c.line != bestLine {
			continue
		}
		lastOnLine = i
		mid := (c.x0 + c.x1) * 0.5
		if pt.X <= mid {
			return c.runeStart
		}
	}
	if lastOnLine >= 0 {
		return min(l.clusters[lastOnLine].runeEnd, totalRunes)
	}
	return totalRunes
}

func (l shapedLayout) caretPoint(idx int) (x, yTop, yBot float32, ok bool) {
	if len(l.clusters) == 0 {
		return 0, 0, 0, false
	}
	for _, c := range l.clusters {
		if idx <= c.runeStart {
			return c.x0, c.yTop, c.yBottom, true
		}
		if idx < c.runeEnd {
			frac := float32(idx-c.runeStart) / float32(c.runeEnd-c.runeStart)
			return c.x0 + (c.x1-c.x0)*frac, c.yTop, c.yBottom, true
		}
	}
	last := l.clusters[len(l.clusters)-1]
	return last.x1, last.yTop, last.yBottom, true
}

func (g docGeometry) hitIndex(pt f32.Point, totalRunes int) int {
	if len(g.blocks) == 0 {
		return 0
	}
	bestIdx := 0
	bestDist := float64(math.MaxFloat64)
	px, py := float64(pt.X), float64(pt.Y)
	top := float64(g.blocks[0].rect.Min.Y)
	bottom := float64(g.blocks[0].rect.Max.Y)
	for i, b := range g.blocks {
		if float64(b.rect.Min.Y) < top {
			top = float64(b.rect.Min.Y)
		}
		if float64(b.rect.Max.Y) > bottom {
			bottom = float64(b.rect.Max.Y)
		}
		dx := math.Max(0, math.Max(float64(b.rect.Min.X)-px, px-float64(b.rect.Max.X)))
		dy := math.Max(0, math.Max(float64(b.rect.Min.Y)-py, py-float64(b.rect.Max.Y)))
		d := dx*dx + dy*dy
		if d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	if py < top-8 {
		return 0
	}
	if py > bottom+8 {
		return totalRunes
	}
	b := g.blocks[bestIdx]
	localLen := b.runeEnd - b.runeStart
	if len(b.layout.clusters) == 0 {
		if px <= float64(b.rect.Min.X) {
			return b.runeStart
		}
		return min(b.runeEnd, totalRunes)
	}
	localIdx := b.layout.hitIndex(pt, localLen)
	return min(b.runeStart+localIdx, totalRunes)
}

func (g docGeometry) caretPoint(idx int) (x, yTop, yBot float32, ok bool) {
	if len(g.blocks) == 0 {
		return 0, 0, 0, false
	}
	for i, b := range g.blocks {
		if idx < b.runeStart {
			if cx, cy0, cy1, cok := b.layout.caretPoint(0); cok {
				return cx, cy0, cy1, true
			}
			return float32(b.rect.Min.X), float32(b.rect.Min.Y), float32(b.rect.Max.Y), true
		}
		if idx <= b.runeEnd || i == len(g.blocks)-1 {
			local := max(0, min(idx-b.runeStart, b.runeEnd-b.runeStart))
			if cx, cy0, cy1, cok := b.layout.caretPoint(local); cok {
				return cx, cy0, cy1, true
			}
			if local == 0 {
				return float32(b.rect.Min.X), float32(b.rect.Min.Y), float32(b.rect.Max.Y), true
			}
			return float32(b.rect.Max.X), float32(b.rect.Min.Y), float32(b.rect.Max.Y), true
		}
	}
	last := g.blocks[len(g.blocks)-1]
	return float32(last.rect.Max.X), float32(last.rect.Min.Y), float32(last.rect.Max.Y), true
}

func initialSelectionBounds(runes []rune, at int) (int, int) {
	n := len(runes)
	if n == 0 {
		return 0, 0
	}
	if at < 0 {
		at = 0
	}
	if at >= n {
		at = n - 1
	}
	isBreak := func(r rune) bool {
		return r == '\n' || r == '。' || r == '！' || r == '？' || r == '，' || r == '；' || r == '：' || r == '.' || r == '!' || r == '?' || r == ',' || r == ';' || r == ':'
	}
	if isWordRune(runes[at]) {
		s, e := at, at+1
		for s > 0 && isWordRune(runes[s-1]) {
			s--
		}
		for e < n && isWordRune(runes[e]) {
			e++
		}
		if e-s >= 2 {
			return s, e
		}
	}
	// On CJK text, select a natural short clause (~4-10 chars) like Android ICU word break.
	s, e := at, at+1
	for s > 0 && !isBreak(runes[s-1]) && !unicode.IsSpace(runes[s-1]) && at-s < 4 {
		s--
	}
	for e < n && !isBreak(runes[e]) && !unicode.IsSpace(runes[e]) && e-at < 5 {
		e++
	}
	for s < e && unicode.IsSpace(runes[s]) {
		s++
	}
	for e > s && unicode.IsSpace(runes[e-1]) {
		e--
	}
	if s == e {
		return 0, n
	}
	return s, e
}

func isWordRune(r rune) bool {
	return r <= 127 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '/' || r == '.')
}

func runeRangeToBytes(s string, loRune, hiRune int) (int, int) {
	if loRune > hiRune {
		loRune, hiRune = hiRune, loRune
	}
	if loRune < 0 {
		loRune = 0
	}
	if hiRune < 0 {
		hiRune = 0
	}
	startByte, endByte := len(s), len(s)
	rIdx := 0
	for i := range s {
		if rIdx == loRune {
			startByte = i
		}
		if rIdx == hiRune {
			endByte = i
			return startByte, endByte
		}
		rIdx++
	}
	if rIdx <= loRune {
		startByte = len(s)
	}
	return startByte, endByte
}

func (s *touchSelectionState) startAt(key, raw string, textClr color.NRGBA, sizeSp float32, pressPos f32.Point, hasPress bool) {
	s.startAtStyled(key, raw, textClr, color.NRGBA{}, color.NRGBA{}, sizeSp, pressPos, hasPress)
}

func (s *touchSelectionState) startAtStyled(key, raw string, textClr, selBgClr, handleClr color.NRGBA, sizeSp float32, pressPos f32.Point, hasPress bool) {
	if s.doc != nil {
		s.doc.SetRangeHighlights(nil)
	}
	clean := cleanDisplayText(raw)
	runes := []rune(clean)
	s.active = true
	s.key = key
	s.doc = nil
	s.text = clean
	s.runes = runes
	s.start = 0
	s.end = len(runes)
	s.textClr = textClr
	s.selBgClr = selBgClr
	s.handleClr = handleClr
	s.sizeSp = sizeSp
	s.pendingPress = hasPress
	s.pressPos = pressPos
	s.startedAt = time.Now()
	s.drag = 0
	s.lastScroll = time.Time{}
	s.scrollCarry = 0
	s.docGeom = docGeometry{}
	s.docCacheKey = docGeomCacheKey{}
	s.hasSelRect = false
}

func (s *touchSelectionState) startDoc(key string, doc *markdown.Doc, pressPos f32.Point, hasPress bool) {
	if s.doc != nil && s.doc != doc {
		s.doc.SetRangeHighlights(nil)
	}
	rendered := ""
	if doc != nil {
		rendered = doc.RenderedText()
	}
	runes := []rune(rendered)
	s.active = true
	s.key = key
	s.doc = doc
	s.text = rendered
	s.runes = runes
	s.start = 0
	s.end = len(runes)
	s.pendingPress = hasPress
	s.pressPos = pressPos
	s.startedAt = time.Now()
	s.drag = 0
	s.lastScroll = time.Time{}
	s.scrollCarry = 0
	s.docGeom = docGeometry{}
	s.docCacheKey = docGeomCacheKey{}
	s.hasSelRect = false
	s.applyDocHighlight()
}

func (s *touchSelectionState) beginLongPressSweep(localPos, rootPos f32.Point) {
	s.pointerRoot = rootPos
	s.drag = 3
	s.lastScroll = time.Time{}
	s.scrollCarry = 0
	if s.doc != nil && len(s.docGeom.blocks) > 0 && len(s.runes) > 0 {
		idx := s.docGeom.hitIndex(localPos, len(s.runes))
		s.start, s.end = initialSelectionBounds(s.runes, idx)
		s.anchorStart, s.anchorEnd = s.start, s.end
		s.activeCaret = s.end
		s.pendingPress = false
		s.applyDocHighlight()
	} else if s.doc == nil && len(s.plainLayout.clusters) > 0 && len(s.runes) > 0 {
		idx := s.plainLayout.hitIndex(localPos, len(s.runes))
		s.start, s.end = initialSelectionBounds(s.runes, idx)
		s.anchorStart, s.anchorEnd = s.start, s.end
		s.activeCaret = s.end
		s.pendingPress = false
	}
}

func (s *touchSelectionState) dragLongPressSweep(localPos, rootPos f32.Point) {
	if !s.active || s.drag != 3 || len(s.runes) == 0 {
		return
	}
	s.pointerRoot = rootPos
	var idx int
	if s.doc != nil && len(s.docGeom.blocks) > 0 {
		idx = s.docGeom.hitIndex(localPos, len(s.runes))
	} else if s.doc == nil && len(s.plainLayout.clusters) > 0 {
		idx = s.plainLayout.hitIndex(localPos, len(s.runes))
	} else {
		return
	}
	if idx < s.anchorStart {
		s.start, s.end = idx, s.anchorEnd
	} else if idx > s.anchorEnd {
		s.start, s.end = s.anchorStart, idx
	} else {
		s.start, s.end = s.anchorStart, s.anchorEnd
	}
	s.activeCaret = idx
	s.applyDocHighlight()
}

func (s *touchSelectionState) endLongPressSweep() {
	if s.drag == 3 {
		s.drag = 0
		s.lastScroll = time.Time{}
		s.scrollCarry = 0
		s.startedAt = time.Now()
	}
}

func (s *touchSelectionState) syncDocText(doc *markdown.Doc) bool {
	if doc == nil {
		return false
	}
	rendered := doc.RenderedText()
	if rendered == s.text {
		return false
	}
	s.text = rendered
	s.runes = []rune(rendered)
	s.start = min(s.start, len(s.runes))
	s.end = min(s.end, len(s.runes))
	if s.start == 0 && s.end == 0 && len(s.runes) > 0 && !s.pendingPress {
		s.end = len(s.runes)
	}
	return true
}

func (s *touchSelectionState) applyDocHighlight() {
	if s.doc == nil {
		return
	}
	if !s.active {
		s.doc.SetRangeHighlights(nil)
		return
	}
	lo, hi := s.normalized()
	if lo >= hi || s.text == "" {
		s.doc.SetRangeHighlights(nil)
		return
	}
	b0, b1 := runeRangeToBytes(s.text, lo, hi)
	if b0 >= b1 {
		s.doc.SetRangeHighlights(nil)
		return
	}
	s.doc.SetRangeHighlights([]markdown.RangeHighlight{{
		Range:      markdown.TextRange{Start: b0, End: b1},
		Background: selectionBgColor(),
	}})
}

func (s *touchSelectionState) selectAll() {
	s.pendingPress = false
	s.drag = 0
	s.start = 0
	s.end = len(s.runes)
	s.applyDocHighlight()
}

func (s *touchSelectionState) clear() {
	if s.doc != nil {
		s.doc.SetRangeHighlights(nil)
	}
	*s = touchSelectionState{}
}

func (s *touchSelectionState) selectedText() string {
	lo, hi := s.normalized()
	if lo >= hi || hi > len(s.runes) {
		return ""
	}
	return string(s.runes[lo:hi])
}

func (s *touchSelectionState) normalized() (int, int) {
	lo, hi := s.start, s.end
	if lo > hi {
		lo, hi = hi, lo
	}
	lo = max(0, min(lo, len(s.runes)))
	hi = max(0, min(hi, len(s.runes)))
	return lo, hi
}

func (s *touchSelectionState) autoScroll(gtx core.C, cx *el.Context, viewport image.Rectangle) {
	if cx == nil {
		return
	}
	if scroll := cx.ScrollViewport(); !scroll.Empty() {
		viewport = scroll
	}
	if viewport.Empty() {
		return
	}
	zone := min(gtx.Dp(54), viewport.Dy()/4)
	y := int(math.Round(float64(s.pointerRoot.Y)))
	speed := 0
	if y < viewport.Min.Y+zone {
		speed = -min(gtx.Dp(640), gtx.Dp(150)+(viewport.Min.Y+zone-y)*12)
	}
	if y > viewport.Max.Y-zone {
		speed = min(gtx.Dp(640), gtx.Dp(150)+(y-viewport.Max.Y+zone)*12)
	}
	if speed == 0 {
		s.lastScroll = time.Time{}
		s.scrollCarry = 0
		return
	}
	dt := time.Second / 60
	if !s.lastScroll.IsZero() {
		dt = max(0, min(gtx.Now.Sub(s.lastScroll), 50*time.Millisecond))
	}
	s.lastScroll = gtx.Now
	s.scrollCarry += float64(speed) * dt.Seconds()
	delta := int(s.scrollCarry)
	s.scrollCarry -= float64(delta)
	if delta == 0 {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second / 60)})
		return
	}
	if cx.ScrollBy(delta) != 0 {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second / 60)})
	}
}

// teardropCenter returns the center of Android's angled waterdrop handle so
// start leans bottom-left and end leans bottom-right without ever colliding.
func teardropCenter(x, yBot, r float32, isStart bool) f32.Point {
	dx := r * 0.72
	if isStart {
		return f32.Pt(x-dx, yBot+r*0.92)
	}
	return f32.Pt(x+dx, yBot+r*0.92)
}

// drawTeardropHandle paints an authentic Android Material 3 angled waterdrop
// selection handle + crisp 2dp caret stem.
func drawTeardropHandle(gtx core.C, x, yTop, yBot, radius float32, isStart bool) {
	drawTeardropHandleColored(gtx, x, yTop, yBot, radius, isStart, ui.accent)
}

func drawTeardropHandleColored(gtx core.C, x, yTop, yBot, radius float32, isStart bool, accent color.NRGBA) {
	if accent.A == 0 {
		accent = ui.accent
	}
	stemW := max(2, gtx.Dp(2))
	ix := int(math.Round(float64(x)))
	y0 := int(math.Floor(float64(yTop)))
	y1 := int(math.Ceil(float64(yBot)))
	if y1 <= y0 {
		y1 = y0 + gtx.Dp(16)
	}
	stem := image.Rect(ix-stemW/2, y0, ix+stemW/2+stemW%2, y1)
	paint.FillShape(gtx.Ops, accent, clip.Rect(stem).Op())

	center := teardropCenter(x, yBot, radius, isStart)
	r := int(math.Round(float64(radius)))
	cx := int(math.Round(float64(center.X)))
	cy := int(math.Round(float64(center.Y)))

	// Subtle soft elevation shadow beneath the waterdrop.
	shadowClr := color.NRGBA{A: 36}
	shadowRect := image.Rect(cx-r, cy-r+gtx.Dp(1), cx+r, cy+r+gtx.Dp(2))
	paint.FillShape(gtx.Ops, shadowClr, clip.Ellipse(shadowRect).Op(gtx.Ops))

	// Draw the waterdrop body (circle + pointed corner bridging cleanly to (ix, y1)).
	dotRect := image.Rect(cx-r, cy-r, cx+r, cy+r)
	paint.FillShape(gtx.Ops, accent, clip.Ellipse(dotRect).Op(gtx.Ops))

	var tip clip.Path
	tip.Begin(gtx.Ops)
	if isStart {
		tip.MoveTo(f32.Pt(float32(ix), float32(y1)))
		tip.LineTo(f32.Pt(center.X-radius*0.18, center.Y-radius*0.92))
		tip.LineTo(f32.Pt(center.X+radius*0.96, center.Y+radius*0.14))
		tip.Close()
	} else {
		tip.MoveTo(f32.Pt(float32(ix), float32(y1)))
		tip.LineTo(f32.Pt(center.X+radius*0.18, center.Y-radius*0.92))
		tip.LineTo(f32.Pt(center.X-radius*0.96, center.Y+radius*0.14))
		tip.Close()
	}
	paint.FillShape(gtx.Ops, accent, clip.Outline{Path: tip.End()}.Op())
}

type rawDocWidget struct {
	rect   image.Rectangle
	isCode bool
}

func collectDocWidgets(root el.Element, gtx core.C) []rawDocWidget {
	var raw []rawDocWidget
	el.VisitWidgets(root, gtx.Metric, func(w core.Widget, rect image.Rectangle) {
		if rect.Empty() {
			return
		}
		switch fmt.Sprintf("%T", w) {
		case "*markdown.richBlock":
			raw = append(raw, rawDocWidget{rect: rect})
		case "*markdown.codeBody":
			raw = append(raw, rawDocWidget{rect: rect, isCode: true})
		}
	})
	markerMaxW := gtx.Dp(24)
	markerMaxGap := gtx.Dp(14)
	out := make([]rawDocWidget, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		cur := raw[i]
		if !cur.isCode && i+1 < len(raw) {
			next := raw[i+1]
			gap := next.rect.Min.X - cur.rect.Max.X
			sameBand := next.rect.Min.Y <= cur.rect.Max.Y && cur.rect.Min.Y <= next.rect.Max.Y
			if cur.rect.Dx() <= markerMaxW && gap >= 0 && gap <= markerMaxGap && sameBand {
				continue
			}
		}
		out = append(out, cur)
	}
	return out
}

func extractFencedCodeBodies(src string) []string {
	var bodies []string
	var cur strings.Builder
	fence := ""
	for _, line := range strings.SplitAfter(src, "\n") {
		trim := strings.TrimSpace(line)
		if fence == "" {
			for _, ch := range []string{"`", "~"} {
				n := len(trim) - len(strings.TrimLeft(trim, ch))
				if n >= 3 {
					fence = strings.Repeat(ch, n)
					cur.Reset()
					break
				}
			}
			continue
		}
		if strings.HasPrefix(trim, fence) && strings.TrimLeft(trim, fence[:1]) == "" {
			bodies = append(bodies, strings.TrimRight(cur.String(), "\n"))
			fence = ""
			continue
		}
		cur.WriteString(line)
	}
	if fence != "" {
		bodies = append(bodies, strings.TrimRight(cur.String(), "\n"))
	}
	return bodies
}

func splitNonCodeRanges(rendered string, byteStart, byteEnd int, widgets []rawDocWidget) [][2]int {
	count := len(widgets)
	if count == 0 {
		return nil
	}
	if count == 1 {
		return [][2]int{{byteStart, byteEnd}}
	}
	sub := rendered[byteStart:byteEnd]
	seps := make([]string, count)
	for i := 1; i < count; i++ {
		prev, cur := widgets[i-1].rect, widgets[i].rect
		sameRow := cur.Min.X > prev.Max.X && cur.Min.Y < prev.Max.Y && prev.Min.Y < cur.Max.Y
		if sameRow {
			seps[i] = "\t"
		} else if i > 1 && seps[i-1] == "\t" {
			seps[i] = "\n"
		} else if i+1 < count && widgets[i+1].rect.Min.X > cur.Max.X && widgets[i+1].rect.Min.Y < cur.Max.Y && cur.Min.Y < widgets[i+1].rect.Max.Y {
			seps[i] = "\n"
		} else {
			seps[i] = "\n\n"
		}
	}
	ranges := make([][2]int, 0, count)
	cursor := 0
	matched := true
	for i := 0; i < count-1; i++ {
		sep := seps[i+1]
		idx := strings.Index(sub[cursor:], sep)
		if idx < 0 && sep != "\n\n" {
			idx = strings.Index(sub[cursor:], "\n\n")
			sep = "\n\n"
		}
		if idx < 0 {
			matched = false
			break
		}
		ranges = append(ranges, [2]int{byteStart + cursor, byteStart + cursor + idx})
		cursor += idx + len(sep)
	}
	if matched {
		ranges = append(ranges, [2]int{byteStart + cursor, byteEnd})
		return ranges
	}
	totalH := 0
	for _, w := range widgets {
		totalH += max(1, w.rect.Dy())
	}
	runes := []rune(sub)
	ranges = ranges[:0]
	rPos := 0
	bPos := byteStart
	for i, w := range widgets {
		if i == count-1 {
			ranges = append(ranges, [2]int{bPos, byteEnd})
			break
		}
		share := max(1, len(runes)*max(1, w.rect.Dy())/totalH)
		nextR := min(len(runes), rPos+share)
		nextB := byteStart + len(string(runes[:nextR]))
		ranges = append(ranges, [2]int{bPos, nextB})
		rPos, bPos = nextR, nextB
	}
	return ranges
}

func buildDocGeometry(root el.Element, gtx core.C, source, rendered string) docGeometry {
	widgets := collectDocWidgets(root, gtx)
	if len(widgets) == 0 || rendered == "" {
		return docGeometry{}
	}
	fenced := extractFencedCodeBodies(source)
	codeByteRanges := make(map[int][2]int)
	searchPos := 0
	fencedIdx := 0
	for i, w := range widgets {
		if !w.isCode || fencedIdx >= len(fenced) {
			continue
		}
		candidate := fenced[fencedIdx]
		fencedIdx++
		for _, variant := range []string{candidate, strings.ReplaceAll(candidate, "\t", "    ")} {
			if variant == "" {
				continue
			}
			if idx := strings.Index(rendered[searchPos:], variant); idx >= 0 {
				b0 := searchPos + idx
				b1 := b0 + len(variant)
				codeByteRanges[i] = [2]int{b0, b1}
				searchPos = b1
				break
			}
		}
	}

	byteRanges := make([][2]int, len(widgets))
	segStartWidget := 0
	segStartByte := 0
	for i := 0; i <= len(widgets); i++ {
		if i < len(widgets) {
			if cr, ok := codeByteRanges[i]; ok {
				if i > segStartWidget {
					endByte := cr[0]
					if endByte >= segStartByte+2 && rendered[endByte-2:endByte] == "\n\n" {
						endByte -= 2
					}
					subRanges := splitNonCodeRanges(rendered, segStartByte, max(segStartByte, endByte), widgets[segStartWidget:i])
					copy(byteRanges[segStartWidget:i], subRanges)
				}
				byteRanges[i] = cr
				segStartWidget = i + 1
				segStartByte = cr[1]
				if segStartByte+2 <= len(rendered) && rendered[segStartByte:segStartByte+2] == "\n\n" {
					segStartByte += 2
				}
			}
			continue
		}
		if segStartWidget < len(widgets) {
			subRanges := splitNonCodeRanges(rendered, segStartByte, len(rendered), widgets[segStartWidget:])
			copy(byteRanges[segStartWidget:], subRanges)
		}
	}

	styledBlocks := parseMarkdownBlockStyles(source)
	styleByPlain := make(map[string]mdBlockStyle, len(styledBlocks))
	for _, sb := range styledBlocks {
		if sb.plain != "" {
			if _, exists := styleByPlain[sb.plain]; !exists {
				styleByPlain[sb.plain] = sb
			}
		}
	}

	blocks := make([]docBlockGeom, 0, len(widgets))
	pxPerSp := gtx.Metric.PxPerSp
	if pxPerSp <= 0 {
		pxPerSp = 1
	}
	for i, w := range widgets {
		b0, b1 := byteRanges[i][0], byteRanges[i][1]
		b0 = max(0, min(b0, len(rendered)))
		b1 = max(b0, min(b1, len(rendered)))
		rStart := utf8.RuneCountInString(rendered[:b0])
		sliceText := rendered[b0:b1]
		rLen := utf8.RuneCountInString(sliceText)

		var laid shapedLayout
		if sb, ok := styleByPlain[sliceText]; ok && !w.isCode && len(sb.spans) > 0 {
			hasMixed := false
			for _, sp := range sb.spans {
				if sp.bold || sp.mono {
					hasMixed = true
					break
				}
			}
			if hasMixed {
				laid = layoutMixedSpans(gtx, sb.spans, sb.sizeSp, max(1, w.rect.Dx()))
			} else {
				laid = layoutTouchTextStyled(gtx, sliceText, activeFace(), font.Normal, sb.sizeSp, 1.55, max(1, w.rect.Dx()))
			}
		}
		if len(laid.clusters) == 0 {
			face := activeFace()
			weight := font.Normal
			sizeSp := float32(bodySize)
			lineMul := 1.55
			if w.isCode {
				if markdown.MonoFace != "" {
					face = markdown.MonoFace
				}
				sizeSp = 13
				lineMul = 1.5
			} else if !strings.Contains(sliceText, "\n") && rLen > 0 && rLen < 42 {
				estSp := float32(w.rect.Dy()) / (1.5 * pxPerSp)
				if estSp > float32(bodySize)+2.5 {
					sizeSp = min(24, estSp)
					weight = font.Bold
				}
			}
			laid = layoutTouchTextStyled(gtx, sliceText, face, weight, sizeSp, lineMul, max(1, w.rect.Dx()))
		}

		scaleY := float32(1)
		if laid.height > 0 && w.rect.Dy() > 0 {
			scaleY = float32(w.rect.Dy()) / float32(laid.height)
		}
		minX := float32(w.rect.Min.X)
		maxX := float32(w.rect.Max.X)
		minY := float32(w.rect.Min.Y)
		for li := range laid.lines {
			laid.lines[li].yTop = minY + laid.lines[li].yTop*scaleY
			laid.lines[li].yBottom = minY + laid.lines[li].yBottom*scaleY
		}
		for ci := range laid.clusters {
			laid.clusters[ci].x0 = min(maxX, minX+laid.clusters[ci].x0)
			laid.clusters[ci].x1 = min(maxX, minX+laid.clusters[ci].x1)
			laid.clusters[ci].yTop = minY + laid.clusters[ci].yTop*scaleY
			laid.clusters[ci].yBottom = minY + laid.clusters[ci].yBottom*scaleY
		}

		blocks = append(blocks, docBlockGeom{
			rect:      w.rect,
			runeStart: rStart,
			runeEnd:   rStart + rLen,
			layout:    laid,
		})
	}
	return docGeometry{blocks: blocks}
}

func (s *touchSelectionState) recordSelectionViewportRect(gtx core.C, cx *el.Context, origin image.Point, viewport image.Rectangle, sx, syTop, ex, eyBot, ax, ayTop float32, hasCaret bool) {
	if cx != nil {
		if sv := cx.ScrollViewport(); !sv.Empty() {
			viewport = sv
		}
	}
	if viewport.Empty() {
		s.hasSelRect = false
		s.hasActiveCaretPt = false
		return
	}
	x0 := int(math.Round(float64(sx))) + origin.X - viewport.Min.X
	y0 := int(math.Round(float64(syTop))) + origin.Y - viewport.Min.Y
	x1 := int(math.Round(float64(ex))) + origin.X - viewport.Min.X
	y1 := int(math.Round(float64(eyBot))) + origin.Y - viewport.Min.Y
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	nextRect := image.Rect(x0, y0, x1, y1)
	nextCaret := image.Pt(
		int(math.Round(float64(ax)))+origin.X-viewport.Min.X,
		int(math.Round(float64(ayTop)))+origin.Y-viewport.Min.Y,
	)
	changed := !s.hasSelRect || s.selViewRect != nextRect || (hasCaret && (!s.hasActiveCaretPt || s.activeCaretViewPt != nextCaret))
	s.selViewRect = nextRect
	s.viewSize = viewport.Size()
	s.hasSelRect = true
	s.activeCaretViewPt = nextCaret
	s.hasActiveCaretPt = hasCaret
	if changed {
		gtx.Execute(op.InvalidateCmd{})
	}
}

// magnifierOverlay renders the Android floating pill magnifier in the scroll
// viewport layer so it is never clipped by a message row's bounds.
func (s *touchSelectionState) magnifierOverlay() el.Element {
	if !s.active || s.drag == 0 || !s.hasActiveCaretPt || len(s.runes) == 0 {
		return nil
	}
	return el.Div().Absolute().Top(0).Left(0).Right(0).Bottom(0).Child(
		el.Widget(touchSelectWidget(func(gtx core.C) core.D {
			maxW := gtx.Constraints.Max.X
			maxH := gtx.Constraints.Max.Y
			if maxW <= 0 || maxH <= 0 {
				return core.D{}
			}
			s.drawMagnifierInViewport(gtx, float32(s.activeCaretViewPt.X), float32(s.activeCaretViewPt.Y), maxW, maxH)
			return core.D{Size: image.Pt(maxW, maxH)}
		})),
	)
}

func (s *touchSelectionState) drawMagnifierInViewport(gtx core.C, caretX, caretYTop float32, maxW, maxH int) {
	loupeW := gtx.Dp(172)
	loupeH := gtx.Dp(46)
	loupeR := loupeH / 2
	gapAbove := gtx.Dp(48)

	lx := int(math.Round(float64(caretX))) - loupeW/2
	if lx < gtx.Dp(8) {
		lx = gtx.Dp(8)
	}
	if lx+loupeW > maxW-gtx.Dp(8) {
		lx = max(gtx.Dp(8), maxW-loupeW-gtx.Dp(8))
	}
	ly := int(math.Round(float64(caretYTop))) - gapAbove - loupeH
	if ly < gtx.Dp(8) {
		ly = gtx.Dp(8)
	}
	if ly+loupeH > maxH-gtx.Dp(8) {
		ly = max(gtx.Dp(8), maxH-loupeH-gtx.Dp(8))
	}
	rect := image.Rect(lx, ly, lx+loupeW, ly+loupeH)

	idx := max(0, min(s.activeCaret, len(s.runes)))
	lineStart := idx
	for lineStart > 0 && s.runes[lineStart-1] != '\n' && idx-lineStart < 14 {
		lineStart--
	}
	lineEnd := idx
	for lineEnd < len(s.runes) && s.runes[lineEnd] != '\n' && lineEnd-idx < 14 {
		lineEnd++
	}
	snippet := string(s.runes[lineStart:lineEnd])
	localCaret := idx - lineStart

	zoomSp := float32(bodySize) * 1.28
	laid := layoutTouchTextStyled(gtx, snippet, activeFace(), font.Normal, zoomSp, 1.2, 1<<20)
	caretLocalX, _, _, _ := laid.caretPoint(localCaret)

	for _, sh := range []struct {
		dy, spread int
		alpha      uint8
	}{
		{gtx.Dp(4), gtx.Dp(3), 24},
		{gtx.Dp(2), gtx.Dp(1), 32},
	} {
		sr := image.Rect(rect.Min.X-sh.spread, rect.Min.Y+sh.dy-sh.spread, rect.Max.X+sh.spread, rect.Max.Y+sh.dy+sh.spread)
		paint.FillShape(gtx.Ops, color.NRGBA{A: sh.alpha}, clip.UniformRRect(sr, loupeR+sh.spread).Op(gtx.Ops))
	}

	paint.FillShape(gtx.Ops, ui.surface, clip.UniformRRect(rect, loupeR).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, ui.border, clip.Stroke{
		Path:  clip.UniformRRect(rect, loupeR).Path(gtx.Ops),
		Width: float32(max(1, gtx.Dp(1.2))),
	}.Op())

	innerClip := clip.UniformRRect(rect.Inset(gtx.Dp(2)), max(4, loupeR-gtx.Dp(2))).Push(gtx.Ops)
	centerX := float32(rect.Min.X + loupeW/2)
	textX := centerX - caretLocalX
	textY := float32(rect.Min.Y) + (float32(loupeH)-float32(laid.height))*0.5

	lo, hi := s.normalized()
	selLo := max(0, lo-lineStart)
	selHi := min(lineEnd-lineStart, hi-lineStart)
	if selLo < selHi && len(laid.clusters) > 0 {
		sx0, _, _, _ := laid.caretPoint(selLo)
		sx1, _, _, _ := laid.caretPoint(selHi)
		hr := image.Rect(
			int(math.Floor(float64(textX+sx0))),
			rect.Min.Y+gtx.Dp(7),
			int(math.Ceil(float64(textX+sx1))),
			rect.Max.Y-gtx.Dp(7),
		)
		if hr.Dx() > 0 {
			paint.FillShape(gtx.Ops, selectionBgColor(), clip.UniformRRect(hr, gtx.Dp(4)).Op(gtx.Ops))
		}
	}

	for _, ln := range laid.lines {
		if len(ln.glyphs) == 0 {
			continue
		}
		originPt := f32.Pt(textX+float32(ln.glyphs[0].X)/64, textY+float32(ln.glyphs[0].Y))
		theme.PaintGlyphs(gtx.Ops, theme.Material.Shaper, ln.glyphs, ui.ink, originPt)
	}

	cw := max(2, gtx.Dp(2))
	cx := int(math.Round(float64(centerX)))
	paint.FillShape(gtx.Ops, ui.accent, clip.Rect(image.Rect(cx-cw/2, rect.Min.Y+gtx.Dp(8), cx+cw/2+cw%2, rect.Max.Y-gtx.Dp(8))).Op())
	innerClip.Pop()
}

// decorateDoc overlays authentic Android selection handles, magnifier loupe,
// and in-place range highlights directly on top of a rendered markdown.Doc.
func (s *touchSelectionState) decorateDoc(cx *el.Context, key string, doc *markdown.Doc, docRoot el.Element) func(core.C, func()) {
	return func(gtx core.C, draw func()) {
		if !s.active || s.key != key || s.doc != doc {
			draw()
			return
		}
		handleRadius := float32(gtx.Dp(8.5))
		hitRadius := float32(gtx.Dp(36))

		origin, viewport := image.Point{}, image.Rectangle{}
		if cx != nil {
			origin, viewport = cx.PaintGeometry()
		}
		inputOrigin := s.lastOrigin
		movedOrigin := origin != inputOrigin
		if gtx.Enabled() {
			s.lastOrigin = origin
		}

		applyDragPos := func(localPos f32.Point) {
			probe := localPos
			if s.drag == 1 || s.drag == 2 {
				probe.Y -= handleRadius * 1.4
			}
			idx := s.docGeom.hitIndex(probe, len(s.runes))
			switch s.drag {
			case 1:
				s.start = idx
				s.activeCaret = idx
			case 2:
				s.end = idx
				s.activeCaret = idx
			case 3:
				if idx < s.anchorStart {
					s.start, s.end = idx, s.anchorEnd
				} else if idx > s.anchorEnd {
					s.start, s.end = s.anchorStart, idx
				} else {
					s.start, s.end = s.anchorStart, s.anchorEnd
				}
				s.activeCaret = idx
			}
		}

		if gtx.Enabled() {
			s.syncDocText(doc)
			if s.pendingPress && len(s.docGeom.blocks) > 0 && len(s.runes) > 0 {
				idx := s.docGeom.hitIndex(s.pressPos, len(s.runes))
				s.start, s.end = initialSelectionBounds(s.runes, idx)
				s.anchorStart, s.anchorEnd = s.start, s.end
				s.activeCaret = s.end
				s.pendingPress = false
			}

			lo, hi := s.normalized()
			sx, _, syBot, hasStart := s.docGeom.caretPoint(lo)
			ex, _, eyBot, hasEnd := s.docGeom.caretPoint(hi)
			startHandle := teardropCenter(sx, syBot, handleRadius, true)
			endHandle := teardropCenter(ex, eyBot, handleRadius, false)

			for {
				ev, ok := gtx.Event(pointer.Filter{
					Target: &s.tag,
					Kinds:  pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel,
				})
				if !ok {
					break
				}
				pe, ok := ev.(pointer.Event)
				if !ok {
					continue
				}
				rootPt := f32.Pt(pe.Position.X+float32(inputOrigin.X), pe.Position.Y+float32(inputOrigin.Y))
				localPt := f32.Pt(rootPt.X-float32(origin.X), rootPt.Y-float32(origin.Y))
				switch pe.Kind {
				case pointer.Press:
					dStart := dist2(localPt, startHandle)
					dEnd := dist2(localPt, endHandle)
					hr2 := hitRadius * hitRadius
					s.lastScroll = time.Time{}
					s.scrollCarry = 0
					s.pointerRoot = rootPt
					switch {
					case hasStart && dStart <= hr2 && (!hasEnd || dStart <= dEnd):
						s.drag = 1
						s.start, s.end = lo, hi
						s.activeCaret = lo
						s.ptrID = pe.PointerID
						gtx.Execute(pointer.GrabCmd{Tag: &s.tag, ID: pe.PointerID})
					case hasEnd && dEnd <= hr2:
						s.drag = 2
						s.start, s.end = lo, hi
						s.activeCaret = hi
						s.ptrID = pe.PointerID
						gtx.Execute(pointer.GrabCmd{Tag: &s.tag, ID: pe.PointerID})
					}
				case pointer.Drag:
					if (s.drag != 1 && s.drag != 2) || pe.PointerID != s.ptrID {
						break
					}
					s.pointerRoot = rootPt
					applyDragPos(localPt)
				case pointer.Release, pointer.Cancel:
					if (s.drag == 1 || s.drag == 2) && pe.PointerID == s.ptrID {
						s.drag = 0
						s.lastScroll = time.Time{}
						s.scrollCarry = 0
						s.startedAt = time.Now()
					}
				}
			}

			if s.drag != 0 {
				if movedOrigin {
					applyDragPos(f32.Pt(s.pointerRoot.X-float32(origin.X), s.pointerRoot.Y-float32(origin.Y)))
				}
				s.autoScroll(gtx, cx, viewport)
			}
			s.applyDocHighlight()
		}

		draw()

		if !gtx.Enabled() {
			return
		}

		textChanged := s.syncDocText(doc)
		size := gtx.Constraints.Max
		widgets := collectDocWidgets(docRoot, gtx)
		ck := docGeomCacheKey{text: s.text, width: size.X, height: size.Y, blockCount: len(widgets)}
		if ck != s.docCacheKey || len(s.docGeom.blocks) == 0 {
			s.docGeom = buildDocGeometry(docRoot, gtx, doc.Source(), s.text)
			s.docCacheKey = ck
		}
		if (textChanged || s.pendingPress) && len(s.runes) > 0 {
			if s.pendingPress && len(s.docGeom.blocks) > 0 {
				idx := s.docGeom.hitIndex(s.pressPos, len(s.runes))
				s.start, s.end = initialSelectionBounds(s.runes, idx)
				s.anchorStart, s.anchorEnd = s.start, s.end
				s.activeCaret = s.end
				s.pendingPress = false
			}
			s.applyDocHighlight()
			gtx.Execute(op.InvalidateCmd{})
		}

		lo, hi := s.normalized()
		sx, syTop, syBot, hasStart := s.docGeom.caretPoint(lo)
		ex, eyTop, eyBot, hasEnd := s.docGeom.caretPoint(hi)
		if lo < hi && hasStart && hasEnd {
			ax, ayTop, _, aok := s.docGeom.caretPoint(s.activeCaret)
			s.recordSelectionViewportRect(gtx, cx, origin, viewport, sx, syTop, ex, eyBot, ax, ayTop, aok)
			drawTeardropHandle(gtx, sx, syTop, syBot, handleRadius, true)
			drawTeardropHandle(gtx, ex, eyTop, eyBot, handleRadius, false)

			hr := int(math.Ceil(float64(hitRadius)))
			for _, h := range []f32.Point{
				teardropCenter(sx, syBot, handleRadius, true),
				teardropCenter(ex, eyBot, handleRadius, false),
			} {
				cxPt, cyPt := int(math.Round(float64(h.X))), int(math.Round(float64(h.Y)))
				box := image.Rect(cxPt-hr, cyPt-hr, cxPt+hr, cyPt+hr)
				area := clip.Rect(box).Push(gtx.Ops)
				event.Op(gtx.Ops, &s.tag)
				area.Pop()
			}
		}
	}
}

type touchSelectWidget func(core.C) core.D

func (w touchSelectWidget) Layout(gtx core.C) core.D { return w(gtx) }

// widget renders in-place plain-text touch selection with Android waterdrop
// handles and magnifier loupe (for user bubbles, queued drafts, error cards).
func (s *touchSelectionState) widget(cx *el.Context) el.Element {
	return el.Widget(touchSelectWidget(func(gtx core.C) core.D {
		maxW := gtx.Constraints.Max.X
		if maxW <= 0 {
			return core.D{}
		}
		origin, viewport := image.Point{}, image.Rectangle{}
		if cx != nil {
			origin, viewport = cx.PaintGeometry()
		}
		movedOrigin := origin != s.lastOrigin
		inputOrigin := s.lastOrigin
		if gtx.Enabled() {
			s.lastOrigin = origin
		}

		handleRadius := float32(gtx.Dp(8.5))
		lineH := int(math.Round(float64(gtx.Sp(unit.Sp(s.sizeSp))) * 1.48))
		laid := layoutTouchText(gtx, s.text, s.sizeSp, maxW)
		s.plainLayout = laid
		naturalW := 0
		for _, c := range laid.clusters {
			if x1 := int(math.Ceil(float64(c.x1))); x1 > naturalW {
				naturalW = x1
			}
		}
		if naturalW <= 0 || naturalW > maxW {
			naturalW = maxW
		}
		if naturalW < gtx.Constraints.Min.X {
			naturalW = gtx.Constraints.Min.X
		}
		totalH := len(laid.lines) * lineH
		if totalH <= 0 {
			totalH = max(laid.height, lineH)
		}
		size := image.Pt(naturalW, totalH)

		if s.pendingPress && len(s.runes) > 0 && len(laid.clusters) > 0 {
			idx := laid.hitIndex(s.pressPos, len(s.runes))
			s.start, s.end = initialSelectionBounds(s.runes, idx)
			s.anchorStart, s.anchorEnd = s.start, s.end
			s.activeCaret = s.end
			s.pendingPress = false
		}

		lo, hi := s.normalized()
		sx, syTop, syBot, hasStart := laid.caretPoint(lo)
		ex, eyTop, eyBot, hasEnd := laid.caretPoint(hi)
		startHandle := teardropCenter(sx, syBot, handleRadius, true)
		endHandle := teardropCenter(ex, eyBot, handleRadius, false)
		hitRadius := float32(gtx.Dp(36))

		applyDragPos := func(localPos f32.Point) {
			probe := localPos
			if s.drag == 1 || s.drag == 2 {
				probe.Y -= handleRadius * 1.4
			}
			idx := laid.hitIndex(probe, len(s.runes))
			switch s.drag {
			case 1:
				s.start = idx
				s.activeCaret = idx
			case 2:
				s.end = idx
				s.activeCaret = idx
			case 3:
				if idx < s.anchorStart {
					s.start, s.end = idx, s.anchorEnd
				} else if idx > s.anchorEnd {
					s.start, s.end = s.anchorStart, idx
				} else {
					s.start, s.end = s.anchorStart, s.anchorEnd
				}
				s.activeCaret = idx
			}
		}

		for {
			ev, ok := gtx.Event(pointer.Filter{
				Target: &s.tag,
				Kinds:  pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel,
			})
			if !ok {
				break
			}
			pe, ok := ev.(pointer.Event)
			if !ok {
				continue
			}
			rootPt := f32.Pt(pe.Position.X+float32(inputOrigin.X), pe.Position.Y+float32(inputOrigin.Y))
			localPt := f32.Pt(rootPt.X-float32(origin.X), rootPt.Y-float32(origin.Y))
			switch pe.Kind {
			case pointer.Press:
				dStart := dist2(localPt, startHandle)
				dEnd := dist2(localPt, endHandle)
				hr2 := hitRadius * hitRadius
				s.lastScroll = time.Time{}
				s.scrollCarry = 0
				s.pointerRoot = rootPt
				switch {
				case hasStart && dStart <= hr2 && (!hasEnd || dStart <= dEnd):
					s.drag = 1
					s.start, s.end = lo, hi
					s.activeCaret = lo
					s.ptrID = pe.PointerID
					gtx.Execute(pointer.GrabCmd{Tag: &s.tag, ID: pe.PointerID})
				case hasEnd && dEnd <= hr2:
					s.drag = 2
					s.start, s.end = lo, hi
					s.activeCaret = hi
					s.ptrID = pe.PointerID
					gtx.Execute(pointer.GrabCmd{Tag: &s.tag, ID: pe.PointerID})
				}
			case pointer.Drag:
				if (s.drag != 1 && s.drag != 2) || pe.PointerID != s.ptrID {
					break
				}
				s.pointerRoot = rootPt
				applyDragPos(localPt)
			case pointer.Release, pointer.Cancel:
				if (s.drag == 1 || s.drag == 2) && pe.PointerID == s.ptrID {
					s.drag = 0
					s.lastScroll = time.Time{}
					s.scrollCarry = 0
					s.startedAt = time.Now()
				}
			}
		}

		if s.drag != 0 {
			if movedOrigin {
				applyDragPos(f32.Pt(s.pointerRoot.X-float32(origin.X), s.pointerRoot.Y-float32(origin.Y)))
			}
			s.autoScroll(gtx, cx, viewport)
		}

		lo, hi = s.normalized()
		sx, syTop, syBot, hasStart = laid.caretPoint(lo)
		ex, eyTop, eyBot, hasEnd = laid.caretPoint(hi)

		if lo < hi {
			selColor := selectionBgColor()
			if s.selBgClr.A != 0 {
				selColor = s.selBgClr
			}
			for lineIdx := range laid.lines {
				var minX, maxX, yTop, yBot float32
				found := false
				for _, c := range laid.clusters {
					if c.line != lineIdx || c.runeEnd <= lo || c.runeStart >= hi {
						continue
					}
					if !found {
						minX, maxX, yTop, yBot = c.x0, c.x1, c.yTop, c.yBottom
						found = true
					} else {
						if c.x0 < minX {
							minX = c.x0
						}
						if c.x1 > maxX {
							maxX = c.x1
						}
					}
				}
				if found && maxX > minX {
					r := image.Rect(int(math.Floor(float64(minX))), int(math.Floor(float64(yTop))), int(math.Ceil(float64(maxX))), int(math.Ceil(float64(yBot))))
					paint.FillShape(gtx.Ops, selColor, clip.UniformRRect(r, gtx.Dp(4)).Op(gtx.Ops))
				}
			}
		}

		for _, ln := range laid.lines {
			if len(ln.glyphs) == 0 {
				continue
			}
			glyphOrigin := f32.Pt(float32(ln.glyphs[0].X)/64, float32(ln.glyphs[0].Y))
			theme.PaintGlyphs(gtx.Ops, theme.Material.Shaper, ln.glyphs, s.textClr, glyphOrigin)
		}

		if lo < hi && hasStart && hasEnd {
			ax, ayTop, _, aok := laid.caretPoint(s.activeCaret)
			s.recordSelectionViewportRect(gtx, cx, origin, viewport, sx, syTop, ex, eyBot, ax, ayTop, aok)
			drawTeardropHandleColored(gtx, sx, syTop, syBot, handleRadius, true, s.handleClr)
			drawTeardropHandleColored(gtx, ex, eyTop, eyBot, handleRadius, false, s.handleClr)

			hr := int(math.Ceil(float64(hitRadius)))
			for _, h := range []f32.Point{
				teardropCenter(sx, syBot, handleRadius, true),
				teardropCenter(ex, eyBot, handleRadius, false),
			} {
				cxPt, cyPt := int(math.Round(float64(h.X))), int(math.Round(float64(h.Y)))
				box := image.Rect(cxPt-hr, cyPt-hr, cxPt+hr, cyPt+hr)
				area := clip.Rect(box).Push(gtx.Ops)
				event.Op(gtx.Ops, &s.tag)
				area.Pop()
			}
		}

		return core.D{Size: size}
	}))
}

func dist2(a, b f32.Point) float32 {
	dx, dy := a.X-b.X, a.Y-b.Y
	return dx*dx + dy*dy
}

func (a *client) longPress(cx *el.Context, key string, onStart func(localPos, rootPos f32.Point)) func(core.C, func()) {
	if a.pressers == nil {
		a.pressers = make(map[string]*longPressRecognizer)
	}
	r := a.pressers[key]
	if r == nil {
		r = &longPressRecognizer{}
		a.pressers[key] = r
	}
	return r.decorate(cx, onStart, a.selection.dragLongPressSweep, a.selection.endLongPressSweep)
}
