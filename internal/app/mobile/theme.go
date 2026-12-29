package mobile

import (
	"image/color"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/markdown"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
)

// Mobile type scale aligned with Keel's markdown BodySize (15sp) so user
// bubbles, assistant replies, and input fields share one coherent rhythm.
const (
	microSize     = 11
	captionSize   = 12
	subSize       = 13
	bodySize      = 15
	taskTitleSize = 15
	navTitleSize  = 16
	brandSize     = 18
	headingSize   = 22
)

type mobilePalette struct {
	dark          bool
	canvas        color.NRGBA
	surface       color.NRGBA
	subtle        color.NRGBA
	subtleHover   color.NRGBA
	seam          color.NRGBA
	border        color.NRGBA
	ink           color.NRGBA
	muted         color.NRGBA
	faint         color.NRGBA
	accent        color.NRGBA
	accentHover   color.NRGBA
	accentSoft    color.NRGBA
	accentBorder  color.NRGBA
	accentInk     color.NRGBA
	onAccent      color.NRGBA
	bubbleBg      color.NRGBA
	bubbleBorder  color.NRGBA
	bubbleInk     color.NRGBA
	bubbleSelBg   color.NRGBA
	bubbleHandle  color.NRGBA
	success       color.NRGBA
	successSoft   color.NRGBA
	warning       color.NRGBA
	warningSoft   color.NRGBA
	warningBorder color.NRGBA
	danger        color.NRGBA
	dangerHover   color.NRGBA
	dangerSoft    color.NRGBA
	dangerBorder  color.NRGBA
	codeBg        color.NRGBA
	codeBorder    color.NRGBA
}

var (
	lightPalette = mobilePalette{
		dark:          false,
		canvas:        theme.RGB(0xf6f5f2),
		surface:       theme.RGB(0xffffff),
		subtle:        theme.RGB(0xefeee9),
		subtleHover:   theme.RGB(0xe5e4de),
		seam:          theme.RGB(0xe5e4de),
		border:        theme.RGB(0xdad9d2),
		ink:           theme.RGB(0x18181b),
		muted:         theme.RGB(0x64635e),
		faint:         theme.RGB(0x8c8a83),
		accent:        theme.RGB(0x1f6362),
		accentHover:   theme.RGB(0x184f4e),
		accentSoft:    theme.RGB(0xe6f1f0),
		accentBorder:  theme.RGB(0xb3d3d1),
		accentInk:     theme.RGB(0x17504f),
		onAccent:      theme.RGB(0xffffff),
		bubbleBg:      theme.RGB(0x1f6362),
		bubbleBorder:  theme.RGB(0x195352),
		bubbleInk:     theme.RGB(0xffffff),
		bubbleSelBg:   color.NRGBA{R: 138, G: 214, B: 210, A: 145},
		bubbleHandle:  theme.RGB(0xcff0ee),
		success:       theme.RGB(0x157a3c),
		successSoft:   theme.RGB(0xe8f5ec),
		warning:       theme.RGB(0xa65008),
		warningSoft:   theme.RGB(0xfef8ee),
		warningBorder: theme.RGB(0xe8cba0),
		danger:        theme.RGB(0xc42f2f),
		dangerHover:   theme.RGB(0xa52323),
		dangerSoft:    theme.RGB(0xfdf0ef),
		dangerBorder:  theme.RGB(0xf1c7c5),
		codeBg:        theme.RGB(0xf3f2ed),
		codeBorder:    theme.RGB(0xe3e1d9),
	}

	darkPalette = mobilePalette{
		dark:          true,
		canvas:        theme.RGB(0x131518),
		surface:       theme.RGB(0x1b1f25),
		subtle:        theme.RGB(0x242931),
		subtleHover:   theme.RGB(0x2d343e),
		seam:          theme.RGB(0x2a303a),
		border:        theme.RGB(0x363e4b),
		ink:           theme.RGB(0xedeff4),
		muted:         theme.RGB(0x9ca4b3),
		faint:         theme.RGB(0x757e8e),
		accent:        theme.RGB(0x367d79),
		accentHover:   theme.RGB(0x41908b),
		accentSoft:    theme.RGB(0x1c3132),
		accentBorder:  theme.RGB(0x2f5957),
		accentInk:     theme.RGB(0x82cac6),
		onAccent:      theme.RGB(0xf5f9f9),
		bubbleBg:      theme.RGB(0x215b59),
		bubbleBorder:  theme.RGB(0x2e7572),
		bubbleInk:     theme.RGB(0xf4fafa),
		bubbleSelBg:   color.NRGBA{R: 112, G: 204, B: 199, A: 135},
		bubbleHandle:  theme.RGB(0x8be0db),
		success:       theme.RGB(0x4ade80),
		successSoft:   theme.RGB(0x173123),
		warning:       theme.RGB(0xf5b14c),
		warningSoft:   theme.RGB(0x2d2418),
		warningBorder: theme.RGB(0x5a4425),
		danger:        theme.RGB(0xf06565),
		dangerHover:   theme.RGB(0xdc4c4c),
		dangerSoft:    theme.RGB(0x331c1e),
		dangerBorder:  theme.RGB(0x632f33),
		codeBg:        theme.RGB(0x171b20),
		codeBorder:    theme.RGB(0x2a303a),
	}

	ui = lightPalette
)

func applyTheme(dark bool) {
	if dark {
		ui = darkPalette
	} else {
		ui = lightPalette
	}
	ui = platformPalette(ui)
	p := theme.Light()
	markdown.SelectionBg = theme.RGB(0xbce0de)
	if dark {
		p = theme.Dark()
		markdown.SelectionBg = theme.RGB(0x254b4d)
	}
	p.Bg = ui.canvas
	p.Surface = ui.surface
	p.Subtle = ui.subtle
	p.SubtleHover = ui.subtleHover
	p.Border = ui.seam
	p.Outline = ui.border
	p.Text = ui.ink
	p.Muted = ui.muted
	p.Primary = ui.accent
	p.PrimaryHover = ui.accentHover
	p.PrimaryText = ui.accentInk
	p.Info = ui.accentInk
	p.OnColor = ui.onAccent
	p.Success = ui.success
	p.Warning = ui.warning
	p.Danger = ui.danger
	p.DangerHover = ui.dangerHover
	p.DangerText = ui.danger
	p.CodeBg = ui.codeBg
	p.CodeText = ui.ink
	p.Highlight = ui.subtleHover
	p.Frameless = false
	p.Outline = color.NRGBA{}
	theme.Apply(p)
	appearance := window.AppearanceLight
	if dark {
		appearance = window.AppearanceDark
	}
	_ = window.SetNativeAppearance(appearance)
}

var (
	brandGlyphOnce *kit.IconView
	brandMarkSVG   = []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M12 15 L19 15 L34 30 L27 30 L16 19 L12 19 Z" fill="#F2F3EE"/><path d="M12 49 L19 49 L34 34 L27 34 L16 45 L12 45 Z" fill="#F2F3EE"/><path fill-rule="evenodd" d="M42 19 C49.18 19 55 24.82 55 32 C55 39.18 49.18 45 42 45 C36.98 45 32.63 42.15 30.46 37.98 L35.22 35.5 C36.53 38.01 39.08 39.7 42 39.7 C46.25 39.7 49.7 36.25 49.7 32 C49.7 27.75 46.25 24.3 42 24.3 C39.08 24.3 36.53 25.99 35.22 28.5 L30.46 26.02 C32.63 21.85 36.98 19 42 19 Z" fill="#F2F3EE"/><path fill-rule="evenodd" d="M42 26.5 C45.04 26.5 47.5 28.96 47.5 32 C47.5 35.04 45.04 37.5 42 37.5 C38.96 37.5 36.5 35.04 36.5 32 C36.5 28.96 38.96 26.5 42 26.5 Z M42 29.7 C40.73 29.7 39.7 30.73 39.7 32 C39.7 33.27 40.73 34.3 42 34.3 C43.27 34.3 44.3 33.27 44.3 32 C44.3 30.73 43.27 29.7 42 29.7 Z" fill="#2CCAD8"/></svg>`)
)

func brandBadge(cx *el.Context, size float32) el.Element {
	if brandGlyphOnce == nil {
		if v, err := kit.SVGIcon(brandMarkSVG); err == nil {
			v.OriginalColors(true)
			brandGlyphOnce = v
		}
	}
	radius := size * 0.28
	box := el.Div().W(el.Dp(size)).H(el.Dp(size)).NoShrink().Rounded(radius).Center().Bg(theme.RGB(0x101615))
	if brandGlyphOnce != nil {
		brandGlyphOnce.Size(size * 0.78)
		box.Child(brandGlyphOnce.Render(cx))
	} else {
		box.Child(assets.Lucide(cx, "blocks", size*0.56, theme.RGB(0x2ccad8)))
	}
	return box
}

func agentName(name string) string {
	switch name {
	case "codex":
		return "Codex"
	case "claude":
		return "Claude"
	case "agy":
		return "Antigravity"
	case "grok":
		return "Grok"
	case "dsh":
		return "DeepSeek"
	case "pi":
		return "Pi"
	case "modu", "modu-code":
		return "Modu Code"
	case "trae":
		return "Trae"
	}
	return name
}

func runtimeMark(cx *el.Context, id string, size float32) el.Element {
	switch id {
	case "modu", "modu-code":
		return assets.Raster(cx, "runtimeicons/modu-code.png", size, ui.ink)
	case "agy":
		return assets.Raster(cx, "runtimeicons/antigravity.png", size)
	case "trae":
		return assets.Raster(cx, "runtimeicons/trae.png", size)
	}
	names := map[string]string{
		"codex":  "codex.svg",
		"claude": "claude-code.svg",
		"pi":     "pi.svg",
		"grok":   "grok.svg",
		"dsh":    "deepseek.svg",
	}
	if name, ok := names[id]; ok {
		return assets.Icon(cx, "runtimeicons/"+name, size, ui.ink, id != "pi" && id != "grok")
	}
	return assets.Lucide(cx, "bot", size, ui.muted)
}

func agentIconBadge(cx *el.Context, id string, boxSize, iconSize float32) el.Element {
	return el.Div().W(el.Dp(boxSize)).H(el.Dp(boxSize)).NoShrink().Rounded(boxSize * 0.3).Bg(ui.subtle).Center().Child(runtimeMark(cx, id, iconSize))
}

func transparent() color.NRGBA { return color.NRGBA{} }
