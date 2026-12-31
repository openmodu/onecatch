package assets

import (
	"bytes"
	"embed"
	"image"
	"image/color"
	"image/png"
	"strings"
	"sync"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
)

// Rendered at 3x from Jason Lee’s team portraits. See portraits/LICENSE.
//
//go:embed portraits/*.png
var teamAvatarFS embed.FS

var teamAvatarImages = sync.OnceValue(func() map[string]image.Image {
	out := map[string]image.Image{}
	for _, id := range []string{"kai", "hermes", "argus", "sentinel", "scribe", "ferris"} {
		data, err := teamAvatarFS.ReadFile("portraits/" + id + ".png")
		if err != nil {
			continue
		}
		if img, err := png.Decode(bytes.NewReader(data)); err == nil {
			out[id] = img
		}
	}
	return out
})

type teamAvatarKey struct {
	id   string
	size float32
}

var teamAvatarCache = make(map[teamAvatarKey]*kit.ImageView)

// resolveTeamAvatarID maps built-in Chinese role names, member IDs, and
// common aliases onto the bundled team portraits.
func resolveTeamAvatarID(name string) string {
	key := strings.ToLower(strings.TrimSpace(name))
	switch key {
	case "协调员", "lead", "coordinator", "kai":
		return "kai"
	case "幕僚长", "chief-of-staff", "chief_of_staff", "chief", "hermes":
		return "hermes"
	case "工程师", "engineer", "argus":
		return "argus"
	case "审查员", "reviewer", "sentinel":
		return "sentinel"
	case "研究员", "researcher", "scribe":
		return "scribe"
	case "团队助手", "自主团队", "主脑", "团队主脑", "team", "brain", "assistant", "ferris", "":
		return "ferris"
	}
	switch {
	case strings.Contains(key, "协调"), strings.Contains(key, "lead"):
		return "kai"
	case strings.Contains(key, "幕僚"), strings.Contains(key, "chief"):
		return "hermes"
	case strings.Contains(key, "工程"), strings.Contains(key, "开发"), strings.Contains(key, "eng"):
		return "argus"
	case strings.Contains(key, "审查"), strings.Contains(key, "review"):
		return "sentinel"
	case strings.Contains(key, "研究"), strings.Contains(key, "调研"), strings.Contains(key, "research"):
		return "scribe"
	default:
		return ""
	}
}

// TeamAvatar renders a circular role portrait for built-in autonomous team
// members, or a calm initial badge for custom members. Must run under Keel's
// frame lock.
func TeamAvatar(cx *el.Context, name string, size float32) el.Element {
	if size <= 0 {
		size = 32
	}
	radius := size / 2
	if name == "未指定成员" {
		return el.Div().Size(el.Dp(size)).NoShrink().Rounded(radius).Bg(theme.Subtle).Center().Child(
			Lucide(cx, "users-round", size*.55, theme.Muted))
	}
	if id := resolveTeamAvatarID(name); id != "" {
		if img := teamAvatarImages()[id]; img != nil {
			k := teamAvatarKey{id: id, size: size}
			view := teamAvatarCache[k]
			if view == nil {
				view = kit.Image(img, name).Size(size, size).Rounded(radius)
				teamAvatarCache[k] = view
			}
			return el.Div().Size(el.Dp(size)).NoShrink().Rounded(radius).Child(view.Render(cx))
		}
	}
	initial := "团"
	for _, r := range strings.TrimSpace(name) {
		initial = strings.ToUpper(string(r))
		break
	}
	bg := color.NRGBA{R: theme.Info.R, G: theme.Info.G, B: theme.Info.B, A: 36}
	fontSize := max(float32(10), size*0.44)
	return el.Div().Size(el.Dp(size)).NoShrink().Rounded(radius).Center().Bg(bg).Child(
		el.Text(initial).TextSize(fontSize).Medium().TextColor(theme.Text),
	)
}
