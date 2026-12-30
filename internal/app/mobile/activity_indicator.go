package mobile

import (
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/openmodu/onecatch/internal/app/keel/assets"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type agentActivity struct {
	icon  string
	label string
}

func extractShellCommandText(t message, body string) string {
	var args map[string]any
	if json.Unmarshal([]byte(body), &args) == nil && len(args) > 0 {
		for _, k := range []string{"command", "cmd", "CommandLine"} {
			if s, ok := args[k].(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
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
		return agentActivity{icon: "file-diff", label: "修改代码"}
	}
	switch icon {
	case "book-open":
		return agentActivity{icon: "book-open", label: "阅读代码"}
	case "file-diff":
		return agentActivity{icon: "file-diff", label: "修改代码"}
	case "search":
		return agentActivity{icon: "search", label: "检索代码"}
	case "globe":
		return agentActivity{icon: "search", label: "获取内容"}
	case "square-terminal":
		return classifyCommandActivity(extractShellCommandText(t, body))
	default:
		return agentActivity{icon: "wrench", label: "调用工具"}
	}
}

func activeProcessActivity(m message) agentActivity {
	// Prefer the most recent in-flight tool call if one is still running.
	for i := len(m.tools) - 1; i >= 0; i-- {
		t := m.tools[i]
		if t.kind == agentrun.KindToolUse && !t.settled && !t.failed {
			return classifyToolActivity(t)
		}
	}
	if len(m.tools) > 0 {
		return classifyToolActivity(m.tools[len(m.tools)-1])
	}
	if len(m.steps) > 0 {
		return agentActivity{icon: "list-tree", label: "执行步骤"}
	}
	return agentActivity{icon: "brain-circuit", label: "思考中"}
}

// agentActivityGlyph renders a compact 22x22dp orbital spinner with a centered
// semantic icon showing what the agent is actively doing (thinking, running
// unit tests, executing scripts, editing code, searching, etc.).
//
// Invalidation runs at ~15fps (66ms) ONLY while active && !ReducedMotion(),
// keeping the tiny 22dp ring smooth while halving full-window GPU/Glass passes
// on mobile GPUs and stopping completely with zero idle redraws once settled.
func agentActivityGlyph(cx *el.Context, innerIcon, label string, active bool) el.Element {
	if innerIcon == "" {
		innerIcon = "brain-circuit"
	}
	if label == "" {
		label = "处理中"
	}
	outer := el.Div().Size(el.Dp(22)).Center().Decorate(func(gtx core.C, draw func()) {
		if !active || el.ReducedMotion() {
			draw()
			return
		}
		if gtx.Enabled() {
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(66 * time.Millisecond)})
		}
		size := gtx.Constraints.Max
		center := f32.Pt(float32(size.X)*0.5, float32(size.Y)*0.5)
		angle := float32(math.Mod(float64(gtx.Now.UnixNano())/1e9*2*math.Pi*0.95, 2*math.Pi))
		t := op.Affine(f32.Affine2D{}.Rotate(center, angle)).Push(gtx.Ops)
		draw()
		t.Pop()
	}).Child(assets.Lucide(cx, "loader-circle", 22, ui.accent))

	inner := el.Div().Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().
		Child(assets.Lucide(cx, innerIcon, 11, ui.accentInk))

	return el.Div().Name(label).Size(el.Dp(22)).Rounded(11).Bg(ui.accentSoft).NoShrink().Center().
		Child(outer, inner)
}
