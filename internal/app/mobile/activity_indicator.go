package mobile

import (
	"encoding/json"
	"image"
	"image/color"
	"math"
	"path"
	"strings"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/kballard/go-shellquote"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type agentActivity struct {
	icon  string
	label string
	until time.Time
}

func extractShellCommandText(t message, body string) string {
	parseJSON := func(raw string) string {
		s := strings.TrimSpace(raw)
		if start := strings.Index(s, " {"); start > 0 {
			s = s[start+1:]
		}
		var args map[string]any
		if json.Unmarshal([]byte(s), &args) == nil && len(args) > 0 {
			for _, k := range []string{"command", "cmd", "CommandLine"} {
				if v, ok := args[k].(string); ok && strings.TrimSpace(v) != "" {
					return v
				}
			}
		}
		return ""
	}
	if cmd := parseJSON(body); cmd != "" {
		return cmd
	}
	if cmd := parseJSON(t.body); cmd != "" {
		return cmd
	}
	if strings.TrimSpace(body) != "" {
		return body
	}
	return t.body
}

// classifyCommandActivity distinguishes unit tests, builds, git commands,
// scripts, and general shell commands so the active orbital badge immediately
// communicates what the agent is running.
func classifyCommandActivity(cmd string) agentActivity {
	lower := strings.ToLower(strings.TrimSpace(cmd))
	// Codex reports the login shell as part of commandExecution. Classify
	// the command inside it, including searches for strings like "go test".
	name, _, _ := strings.Cut(lower, " ")
	switch path.Base(name) {
	case "bash", "sh", "zsh", "fish":
		if words, err := shellquote.Split(lower); err == nil && len(words) >= 3 && (words[1] == "-lc" || words[1] == "-c") {
			lower = strings.TrimSpace(words[2])
			name, _, _ = strings.Cut(lower, " ")
		}
	}
	switch path.Base(name) {
	case "rg", "grep", "find", "fd", "ls":
		return agentActivity{icon: "search", label: "搜索"}
	case "cat", "head", "tail", "less", "nl":
		return agentActivity{icon: "book-open", label: "读取文件"}
	case "sed":
		if strings.HasPrefix(lower, "sed -n ") {
			return agentActivity{icon: "book-open", label: "读取文件"}
		}
	}
	switch {
	case containsAny(lower,
		"go test", "pytest", "py.test", "vitest", "jest", "cargo test",
		"npm test", "npm run test", "pnpm test", "yarn test", "bun test",
		"flutter test", "xcodebuild test", "dotnet test", "mvn test",
		"gradle test", "gradlew test", "rspec", "phpunit", "ctest", "unittest",
	):
		return agentActivity{icon: "flask-conical", label: "运行单元测试"}
	case containsAny(lower,
		"go build", "go vet", "keel build", "cargo build", "cargo check",
		"npm run build", "pnpm build", "yarn build", "vite build", "tsc ",
		"cmake", "adb install", "docker build", "xcodebuild",
	) || strings.HasPrefix(lower, "make ") || lower == "make":
		return agentActivity{icon: "zap", label: "构建编译"}
	case containsAny(lower,
		"git status", "git diff", "git log", "git commit", "git push",
		"git pull", "git fetch", "git merge", "git rebase", "git checkout",
		"git switch", "git branch", "git add", "git worktree", "gh pr", "gh issue",
	) || strings.HasPrefix(lower, "git "):
		return agentActivity{icon: "git-branch", label: "执行 Git 操作"}
	case containsAny(lower,
		".sh", ".py", ".js", ".ts", "bash ", "sh ", "python", "node ", "ruby ", "perl ",
	):
		return agentActivity{icon: "terminal", label: "执行脚本"}
	default:
		return agentActivity{icon: "terminal", label: "执行命令"}
	}
}

func containsAny(s string, patterns ...string) bool {
	for _, p := range patterns {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func classifyToolActivity(t message) agentActivity {
	return cachedToolDisplay(t).activity
}

func computeToolActivity(t message, body, icon string) agentActivity {
	switch t.kind {
	case agentrun.KindReasoning:
		return agentActivity{icon: "brain-circuit", label: "思考中"}
	case agentrun.KindFileChange:
		return agentActivity{icon: "file-diff", label: "修改文件"}
	}
	switch icon {
	case "book-open":
		return agentActivity{icon: "book-open", label: "读取文件"}
	case "file-diff":
		return agentActivity{icon: "file-diff", label: "修改文件"}
	case "search":
		return agentActivity{icon: "search", label: "搜索"}
	case "globe":
		return agentActivity{icon: "search", label: "获取内容"}
	case "square-terminal":
		return classifyCommandActivity(extractShellCommandText(t, body))
	default:
		return agentActivity{icon: "wrench", label: "调用工具"}
	}
}

// A whole command can fit between two shared pages or team log reads. Give
// the newest call a minimum display time from first observation on the phone.
// The opening page is history. Refreshes must not restart the interval.
const toolActivityDuration = 1500 * time.Millisecond

func isActivityTool(t *message) bool {
	return t.kind == agentrun.KindToolUse || (t.kind == agentrun.KindFileChange && !t.editPreview)
}

func latestActivityToolIn(tools []message) *message {
	for j := len(tools) - 1; j >= 0; j-- {
		t := &tools[j]
		if isActivityTool(t) {
			return t
		}
	}
	return nil
}

func latestTool(messages []message) *message {
	for i := len(messages) - 1; i >= 0; i-- {
		if t := latestActivityToolIn(messages[i].tools); t != nil {
			return t
		}
	}
	return nil
}

func trackToolActivity(previous, next []message) {
	if previous == nil {
		return
	}
	m := currentMessage(next)
	if m == nil || !m.activeProcess || len(m.tools) == 0 {
		return
	}
	// Track the newest activity tool even when Codex also emits a follow-up
	// reasoning delta inside the same 90ms stream coalesce or 1s team poll.
	t := latestActivityToolIn(m.tools)
	if t == nil {
		return
	}
	if old := latestTool(previous); old != nil && old.kind == t.kind && old.streamID == t.streamID &&
		(t.streamID != "" || old.key == t.key) {
		t.toolVisibleUntil = old.toolVisibleUntil
		return
	}
	t.toolVisibleUntil = time.Now().Add(toolActivityDuration)
}

// A running tool takes precedence over a quick parallel call. Only show
// completion feedback while the group would otherwise say "thinking".
func activeProcessActivity(m message) agentActivity {
	for i := len(m.tools) - 1; i >= 0; i-- {
		t := &m.tools[i]
		if t.kind == agentrun.KindReasoning {
			break
		}
		if (t.kind == agentrun.KindToolUse || (t.kind == agentrun.KindFileChange && !t.editPreview && t.streaming)) && !t.settled && !t.failed {
			return classifyToolActivity(*t)
		}
	}
	if last := latestActivityToolIn(m.tools); last != nil {
		if !last.toolVisibleUntil.IsZero() && time.Now().Before(last.toolVisibleUntil) {
			act := classifyToolActivity(*last)
			act.label = "已" + act.label
			if last.failed {
				act.label = "工具调用失败"
			}
			act.until = last.toolVisibleUntil
			return act
		}
	} else if len(m.tools) == 0 && len(m.steps) > 0 {
		return agentActivity{icon: "list-tree", label: "执行步骤"}
	}
	return agentActivity{icon: "brain-circuit", label: "思考中"}
}

func currentMessage(messages []message) *message {
	for i := len(messages) - 1; i >= 0; i-- {
		m := &messages[i]
		// Team follow-ups have no editable workbench queue ID.
		if m.queueID == "" && m.label != "待发送" {
			return m
		}
	}
	return nil
}

// conversationActiveActivity derives the current semantic activity from the
// latest non-queued item in a live conversation (workbench run, team session,
// or team job). The boolean reports whether the top title orbital indicator
// should actively spin; waiting-for-user states (permission/question) return a
// semantic label with spinning=false so the header matches the stream without
// falsely spinning while blocked.
func conversationActiveActivity(status, errMsg string, messages []message) (agentActivity, bool) {
	if strings.TrimSpace(errMsg) != "" {
		return agentActivity{}, false
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running", "dispatching", "in_progress":
		if m := currentMessage(messages); m != nil {
			if m.permission != "" {
				return agentActivity{icon: "shield-alert", label: "等待授权"}, false
			}
			if m.question != nil {
				return agentActivity{icon: "message-square", label: "等待回答"}, false
			}
			if m.activeProcess {
				return activeProcessActivity(*m), true
			}
			if m.streaming || (m.assistant && strings.TrimSpace(m.body) != "") {
				return agentActivity{icon: "sparkles", label: "回复中"}, true
			}
		}
		return agentActivity{icon: "brain-circuit", label: "思考中"}, true
	case "queued", "pending":
		return agentActivity{icon: "clock", label: "排队中"}, true
	default:
		return agentActivity{}, false
	}
}

// agentActivityGlyph renders a compact 24x24dp high-contrast orbital spinner
// with a centered semantic icon showing what the agent is actively doing.
func agentActivityGlyph(cx *el.Context, innerIcon, label string, active bool) el.Element {
	return agentActivityGlyphSized(cx, agentActivity{icon: innerIcon, label: label}, 24, active)
}

// titleActivityGlyph renders a 28x28dp concentric orbital activity indicator
// sized to sit flush on the right side of the 44dp (R=22) floating top title
// capsule (8dp top/bottom/right inset: 14dp inner radius + 8dp = 22dp).
func titleActivityGlyph(cx *el.Context, act agentActivity) el.Element {
	return agentActivityGlyphSized(cx, act, 28, true)
}

func activityRingColors() (bg, track, arc, head, icon color.NRGBA) {
	if ui.dark {
		return color.NRGBA{R: 0x18, G: 0x3b, B: 0x3c, A: 240},
			color.NRGBA{R: 0x5e, G: 0xd6, B: 0xcf, A: 72},
			color.NRGBA{R: 0x45, G: 0xd1, B: 0xc9, A: 255},
			color.NRGBA{R: 0x9b, G: 0xf5, B: 0xf0, A: 255},
			color.NRGBA{R: 0xa6, G: 0xf0, B: 0xeb, A: 255}
	}
	return color.NRGBA{R: 0xd5, G: 0xeb, B: 0xe9, A: 245},
		color.NRGBA{R: 0x10, G: 0x54, B: 0x52, A: 64},
		color.NRGBA{R: 0x0d, G: 0x5c, B: 0x59, A: 255},
		color.NRGBA{R: 0x08, G: 0x42, B: 0x40, A: 255},
		color.NRGBA{R: 0x0b, G: 0x47, B: 0x45, A: 255}
}

func fillDot(ops *op.Ops, center f32.Point, radius float32, clr color.NRGBA) {
	r := int(math.Ceil(float64(radius)))
	if r < 1 {
		r = 1
	}
	cx := int(math.Round(float64(center.X)))
	cy := int(math.Round(float64(center.Y)))
	paint.FillShape(ops, clr, clip.Ellipse(image.Rect(cx-r, cy-r, cx+r, cy+r)).Op(ops))
}

// agentActivityGlyphSized renders a size x size high-contrast vector orbital
// spinner (full subtle track + bold 145-degree rotating arc with rounded head)
// framing a centered semantic icon. Invalidation runs at ~30fps (33ms) ONLY
// while active && !ReducedMotion(), stopping completely once settled.
func agentActivityGlyphSized(cx *el.Context, act agentActivity, sizeDp float32, active bool) el.Element {
	innerIcon, label := act.icon, act.label
	if innerIcon == "" {
		innerIcon = "brain-circuit"
	}
	if label == "" {
		label = "处理中"
	}
	if sizeDp <= 0 {
		sizeDp = 24
	}
	bgClr, trackClr, arcClr, headClr, iconClr := activityRingColors()
	innerSize := sizeDp * 0.50

	ring := el.Div().Absolute().Left(0).Top(0).Right(0).Bottom(0).Decorate(func(gtx core.C, draw func()) {
		draw()
		size := gtx.Constraints.Max
		if size.X <= 0 || size.Y <= 0 {
			return
		}
		center := f32.Pt(float32(size.X)*0.5, float32(size.Y)*0.5)
		strokeW := float32(gtx.Dp(2.6))
		if strokeW < 2.5 {
			strokeW = 2.5
		}
		radius := min(center.X, center.Y) - strokeW*0.5 - 0.5
		if radius <= 2 {
			return
		}

		// Full circular track anchors the ring clearly against Liquid Glass.
		var trackPath clip.Path
		trackPath.Begin(gtx.Ops)
		trackPath.MoveTo(f32.Pt(center.X+radius, center.Y))
		trackPath.ArcTo(center, center, math.Pi)
		trackPath.ArcTo(center, center, math.Pi)
		paint.FillShape(gtx.Ops, trackClr, clip.Stroke{Path: trackPath.End(), Width: strokeW}.Op())

		angle := float32(-math.Pi / 2)
		if active && !el.ReducedMotion() {
			if gtx.Enabled() {
				gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(33 * time.Millisecond)})
			}
			angle = float32(math.Mod(float64(gtx.Now.UnixNano())/1e9*2*math.Pi*1.15, 2*math.Pi))
		} else if !act.until.IsZero() && gtx.Enabled() {
			// Reduced motion still needs a single frame to retire feedback.
			gtx.Execute(op.InvalidateCmd{At: act.until})
		}
		const sweep = float32(2.53) // ~145 degrees: unmistakable rotating gap
		sx := center.X + radius*float32(math.Cos(float64(angle)))
		sy := center.Y + radius*float32(math.Sin(float64(angle)))
		ex := center.X + radius*float32(math.Cos(float64(angle+sweep)))
		ey := center.Y + radius*float32(math.Sin(float64(angle+sweep)))

		var arcPath clip.Path
		arcPath.Begin(gtx.Ops)
		arcPath.MoveTo(f32.Pt(sx, sy))
		arcPath.ArcTo(center, center, sweep)
		paint.FillShape(gtx.Ops, arcClr, clip.Stroke{Path: arcPath.End(), Width: strokeW}.Op())

		// Rounded tail cap and crisp highlighted head dot for immediate motion tracking.
		fillDot(gtx.Ops, f32.Pt(sx, sy), strokeW*0.48, arcClr)
		fillDot(gtx.Ops, f32.Pt(ex, ey), strokeW*0.58, headClr)
	})

	inner := el.Div().Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().
		Child(assets.Lucide(cx, innerIcon, innerSize, iconClr))

	return el.Div().Name(label).Size(el.Dp(sizeDp)).Rounded(sizeDp/2).Bg(bgClr).NoShrink().Center().
		Child(ring, inner)
}
