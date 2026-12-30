package mobile

import (
	"bytes"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"unicode"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/font/opentype"
	gotext "github.com/dyike/keel/typesetting/font"
	ot "github.com/dyike/keel/typesetting/font/opentype"
	"github.com/dyike/keel/ui/theme"
)

var ansiEscapePattern = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

// mobileFontBytes exposes Bytes() so Keel's typesetting package reads OpenType
// tables directly from mmap'd system font files without copying into Go heap.
type mobileFontBytes struct {
	*bytes.Reader
	data []byte
}

func (f mobileFontBytes) Bytes() []byte { return f.data }

type lazyFontHolder struct {
	once   sync.Once
	loader *ot.Loader
	shared *gotext.Font
}

func (h *lazyFontHolder) font() *gotext.Font {
	h.once.Do(func() {
		if h.loader != nil {
			h.shared, _ = gotext.NewFont(h.loader)
		}
	})
	return h.shared
}

type variableFontFace struct {
	holder *lazyFontHolder
	wght   float32
}

// Face returns an independent gotext.Face instance with its own variable-axis
// coordinates while lazily parsing and sharing immutable OpenType tables.
func (v *variableFontFace) Face() *gotext.Face {
	shared := v.holder.font()
	if shared == nil {
		return nil
	}
	face := gotext.NewFace(shared)
	if v.wght > 0 {
		face.SetVariations([]gotext.Variation{{Tag: ot.MustNewTag("wght"), Value: v.wght}})
	}
	return face
}

type staticFontFace struct {
	holder *lazyFontHolder
}

func (s *staticFontFace) Face() *gotext.Face {
	shared := s.holder.font()
	if shared == nil {
		return nil
	}
	return gotext.NewFace(shared)
}

func loadVariableFamily(path string, family font.Typeface, style font.Style) []font.FontFace {
	data, err := mapMobileFontFile(path)
	if err != nil {
		return nil
	}
	ld, err := ot.NewLoader(mobileFontBytes{bytes.NewReader(data), data})
	if err != nil {
		return nil
	}
	holder := &lazyFontHolder{loader: ld}
	weights := []struct {
		weight font.Weight
		wght   float32
	}{
		{font.Normal, 400},
		{font.Medium, 500},
		{font.SemiBold, 600},
		{font.Bold, 700},
	}
	out := make([]font.FontFace, 0, len(weights))
	for _, w := range weights {
		out = append(out, font.FontFace{
			Font: font.Font{Typeface: family, Style: style, Weight: w.weight},
			Face: &variableFontFace{holder: holder, wght: w.wght},
		})
	}
	return out
}

func loadStaticFaces(path string, aliases ...font.Typeface) []font.FontFace {
	data, err := mapMobileFontFile(path)
	if err != nil {
		return nil
	}
	lds, err := ot.NewLoaders(mobileFontBytes{bytes.NewReader(data), data})
	if err != nil {
		return nil
	}
	var out []font.FontFace
	var buf []byte
	for _, ld := range lds {
		var desc gotext.Description
		desc, buf = gotext.Describe(ld, buf)
		f := opentype.DescriptionToFont(desc)
		holder := &lazyFontHolder{loader: ld}
		if len(aliases) == 0 {
			out = append(out, font.FontFace{Font: f, Face: &staticFontFace{holder: holder}})
			continue
		}
		for _, alias := range aliases {
			fa := f
			fa.Typeface = alias
			out = append(out, font.FontFace{Font: fa, Face: &staticFontFace{holder: holder}})
		}
	}
	return out
}

// loadMobileFonts instantiates full weight families (400/500/600/700) from the
// phone's native variable system fonts (Google Sans on Pixel, Roboto on all
// Android devices) plus system monospace and symbol fallbacks.
func loadMobileFonts() {
	if platformIsPad() {
		// Use the installed sans-serif face for Latin letters and numbers.
		// The toolkit's fallback list starts with PingFang SC for Chinese.
		theme.Material.Face = "Helvetica Neue, " + theme.Face
		return
	}
	if runtime.GOOS != "android" {
		return
	}
	var extra []font.FontFace
	var families []string

	if gs := loadVariableFamily("/product/fonts/GoogleSans-Regular.ttf", "Google Sans", font.Regular); len(gs) > 0 {
		extra = append(extra, gs...)
		if gsi := loadVariableFamily("/product/fonts/GoogleSans-Italic.ttf", "Google Sans", font.Italic); len(gsi) > 0 {
			extra = append(extra, gsi...)
		}
		families = append(families, "Google Sans")
	}

	if len(families) == 0 {
		if roboto := loadVariableFamily("/system/fonts/Roboto-Regular.ttf", "Roboto", font.Regular); len(roboto) > 0 {
			extra = append(extra, roboto...)
			families = append(families, "Roboto")
		}
	}

	// Alias Android's native monospace font to the first MonoFace slot so code
	// blocks use crisp Droid Sans Mono instead of Go Mono.
	if mono := loadStaticFaces("/system/fonts/DroidSansMono.ttf", "Droid Sans Mono", "SF Mono"); len(mono) > 0 {
		extra = append(extra, mono...)
	}

	for _, symPath := range []string{
		"/system/fonts/NotoSansSymbols-Regular-Subsetted.ttf",
		"/system/fonts/NotoSansSymbols-Regular-Subsetted2.ttf",
	} {
		extra = append(extra, loadStaticFaces(symPath)...)
	}

	if len(extra) > 0 {
		theme.Material.Shaper = theme.NewShaper(extra...)
	}
	if len(families) > 0 {
		theme.Material.Face = font.Typeface(strings.Join(families, ", ") + ", Noto Sans CJK SC, Noto Sans SC, " + string(theme.Face))
	}
}

// cleanDisplayText strips ANSI escape codes, expands tabs, normalizes line
// endings, and drops non-printable control runes that render as tofu boxes.
func cleanDisplayText(s string) string {
	if s == "" {
		return ""
	}
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	// Fast zero-allocation path for already-clean text (the common case for
	// agent prose, user prompts, and structured tool payloads).
	needsClean := false
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if c < 0x20 && c != '\n' || c == 0x7f {
			needsClean = true
			break
		}
		if c >= 0x80 {
			for _, r := range trimmed[i:] {
				if r == '\t' || r == '\r' || r == 0xfe0f || r == 0xfe0e ||
					r == 0x200b || r == 0x200c || r == 0x200d || r == 0xfeff ||
					(r != '\n' && unicode.IsControl(r)) {
					needsClean = true
					break
				}
			}
			break
		}
	}
	if !needsClean {
		return trimmed
	}
	if strings.IndexByte(trimmed, 0x1b) >= 0 {
		trimmed = ansiEscapePattern.ReplaceAllString(trimmed, "")
	}
	if strings.IndexByte(trimmed, '\r') >= 0 {
		trimmed = strings.ReplaceAll(trimmed, "\r\n", "\n")
		trimmed = strings.ReplaceAll(trimmed, "\r", "\n")
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		switch {
		case r == '\t':
			b.WriteString("  ")
		case r == '\n':
			b.WriteByte('\n')
		case r == 0xfe0f || r == 0xfe0e || r == 0x200b || r == 0x200c || r == 0x200d || r == 0xfeff:
			// Variation selectors / zero-width joiners often render as tofu in bitmap-free shapers.
			continue
		case unicode.IsControl(r):
			continue
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}
