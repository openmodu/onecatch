package mobile

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestClassifyToolActivitySemantics(t *testing.T) {
	cases := []struct {
		name      string
		msg       message
		wantIcon  string
		wantLabel string
	}{
		{
			name:      "reasoning",
			msg:       message{kind: agentrun.KindReasoning, body: "分析架构"},
			wantIcon:  "brain-circuit",
			wantLabel: "思考中",
		},
		{
			name:      "go-test",
			msg:       message{kind: agentrun.KindToolUse, body: `run_command {"CommandLine":"EGL_PLATFORM=surfaceless go test ./internal/app/mobile -count=1"}`},
			wantIcon:  "flask-conical",
			wantLabel: "运行单元测试",
		},
		{
			name:      "pytest",
			msg:       message{kind: agentrun.KindToolUse, body: `bash {"command":"pytest tests/test_api.py"}`},
			wantIcon:  "flask-conical",
			wantLabel: "运行单元测试",
		},
		{
			name:      "script",
			msg:       message{kind: agentrun.KindToolUse, body: `bash {"command":"bash scripts/deploy.sh"}`},
			wantIcon:  "terminal",
			wantLabel: "执行脚本",
		},
		{
			name:      "build",
			msg:       message{kind: agentrun.KindToolUse, body: `run_command {"CommandLine":"go tool keel build -target android -arch arm64"}`},
			wantIcon:  "zap",
			wantLabel: "构建编译",
		},
		{
			name:      "git",
			msg:       message{kind: agentrun.KindToolUse, body: `bash {"command":"git status --short"}`},
			wantIcon:  "git-branch",
			wantLabel: "执行 Git 操作",
		},
		{
			name:      "edit-file",
			msg:       message{kind: agentrun.KindToolUse, body: `edit_file {"path":"internal/app/mobile/app.go"}`},
			wantIcon:  "file-diff",
			wantLabel: "修改代码",
		},
		{
			name:      "read-file",
			msg:       message{kind: agentrun.KindToolUse, body: `read_file {"path":"README.md"}`},
			wantIcon:  "book-open",
			wantLabel: "阅读代码",
		},
		{
			name:      "search",
			msg:       message{kind: agentrun.KindToolUse, body: `grep {"query":"syncInbox"}`},
			wantIcon:  "search",
			wantLabel: "检索代码",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyToolActivity(tc.msg)
			if got.icon != tc.wantIcon || got.label != tc.wantLabel {
				t.Fatalf("classifyToolActivity(%s) = %+v, want icon=%q label=%q", tc.name, got, tc.wantIcon, tc.wantLabel)
			}
		})
	}
}

func TestActiveProcessOrbitalActivityIndicator(t *testing.T) {
	now := time.Now()
	a := &client{
		page:   conversation,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		host: mobile.HostSnapshot{
			Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}},
			Runtimes: map[string]bool{"codex": true},
		},
		run: mobile.RunView{
			ID:          "r-activity",
			WorkspaceID: "p1",
			Runtime:     "codex",
			Title:       "运行移动端回归测试",
			Status:      "running",
			Prompt:      "帮我跑一下移动端单元测试并检查脚本",
			Events: []agentrun.Event{
				{Kind: agentrun.KindReasoning, Text: "先定位移动端测试包，然后执行回归。", At: now.Add(-6 * time.Second)},
				{Kind: agentrun.KindToolUse, StreamID: "t1", Text: `bash {"command":"bash scripts/check-env.sh","description":"检查构建环境脚本"}`, At: now.Add(-4 * time.Second)},
				{Kind: agentrun.KindToolResult, StreamID: "t1", Text: "ok", Phase: agentrun.StreamEnd, At: now.Add(-3 * time.Second)},
				{Kind: agentrun.KindToolUse, StreamID: "t2", Text: `run_command {"CommandLine":"go test ./internal/app/mobile -count=1","description":"运行移动端单元测试"}`, At: now.Add(-1 * time.Second)},
			},
		},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	w := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
	w.Want("运行单元测试 · 2 个工具")
	w.Want("运行单元测试")

	if dir := os.Getenv("ONECATCH_ACTIVITY_PREVIEW"); dir != "" {
		_ = os.MkdirAll(dir, 0o755)
		applyTheme(false)
		_ = window.Screenshot(el.Root(a), 390, 820, filepath.Join(dir, "activity_light.png"))
		applyTheme(true)
		a.dark = true
		_ = window.Screenshot(el.Root(a), 390, 820, filepath.Join(dir, "activity_dark.png"))
		applyTheme(false)
	}
}
