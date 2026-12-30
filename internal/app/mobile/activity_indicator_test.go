package mobile

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/keel/ui/window/windowtest"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/teamrun"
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
			name:      "codex-search",
			msg:       message{kind: agentrun.KindToolUse, body: `/usr/bin/bash -lc 'rg "go test" app.py'`},
			wantIcon:  "search",
			wantLabel: "搜索",
		},
		{
			name:      "codex-read",
			msg:       message{kind: agentrun.KindToolUse, body: `/bin/zsh -lc 'head -40 build.sh'`},
			wantIcon:  "book-open",
			wantLabel: "读取文件",
		},
		{
			name:      "codex-test-package",
			msg:       message{kind: agentrun.KindToolUse, body: `/usr/bin/bash -lc 'go test ./internal/search'`},
			wantIcon:  "flask-conical",
			wantLabel: "运行单元测试",
		},
		{
			name:      "codex-command",
			msg:       message{kind: agentrun.KindToolUse, body: `/usr/bin/bash -lc 'pwd'`},
			wantIcon:  "terminal",
			wantLabel: "执行命令",
		},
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
			wantLabel: "修改文件",
		},
		{
			name:      "read-file",
			msg:       message{kind: agentrun.KindToolUse, body: `read_file {"path":"README.md"}`},
			wantIcon:  "book-open",
			wantLabel: "读取文件",
		},
		{
			name:      "search",
			msg:       message{kind: agentrun.KindToolUse, body: `grep {"query":"syncInbox"}`},
			wantIcon:  "search",
			wantLabel: "搜索",
		},
		{
			name:      "cmd-description-should-not-hijack-command-type",
			msg:       message{kind: agentrun.KindToolUse, body: `run_command {"CommandLine":"adb exec-out screencap -p","toolSummary":"Inspect scripts/test.sh mismatch"}`},
			wantIcon:  "terminal",
			wantLabel: "执行命令",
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

func TestCodexBatchedToolActivity(t *testing.T) {
	a := &client{page: conversation, run: mobile.RunView{
		ID: "r1", Runtime: "codex", Status: "running", Prompt: "检查项目",
		Events: []agentrun.Event{{Kind: agentrun.KindReasoning, Text: "看看项目结构"}},
	}}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()
	w := windowtest.New(t, window.Options{Width: 390, Height: 820, Content: el.Root(a)})
	title := w.Find("会话详情")
	glyph := func() []byte {
		img, err := png.Decode(bytes.NewReader(w.Screenshot()))
		if err != nil {
			t.Fatal(err)
		}
		var pixels []byte
		for y := title.Y + 15; y < title.Y+29; y++ {
			for x := title.X + title.Width - 29; x < title.X+title.Width-15; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				pixels = append(pixels, byte(r>>8), byte(g>>8), byte(b>>8))
			}
		}
		return pixels
	}
	thinking := glyph()
	// Both events can arrive in one shared page. Host and phone clocks may differ.
	start := time.Unix(12345, 0)
	a.run.Events = append(a.run.Events,
		agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "step:codex-tool-output-1", Text: `/usr/bin/bash -lc 'git status --short'`, At: start},
		agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "step:codex-tool-output-1", Phase: agentrun.StreamEnd, At: start.Add(time.Millisecond)},
	)
	a.setMessages()
	act, active := conversationActiveActivity(a.run.Status, "", a.messages)
	if !active || act.icon != "git-branch" || act.label != "已执行 Git 操作" {
		t.Fatalf("batched command lost in header: %+v", act)
	}
	w.Want("已执行 Git 操作 · 1 个工具")
	if bytes.Equal(thinking, glyph()) {
		t.Fatal("the title still shows the thinking glyph")
	}
	a.run.Events = append(a.run.Events, agentrun.Event{Kind: agentrun.KindMessage, Text: "没有改动", Phase: agentrun.StreamSnapshot})
	a.setMessages()
	if act, _ := conversationActiveActivity(a.run.Status, "", a.messages); act.label != "回复中" {
		t.Fatalf("tool masked reply: %+v", act)
	}
	w.WantNot("已执行 Git 操作")
}

func TestCodexToolActivityExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &client{run: mobile.RunView{ID: "r1", Runtime: "codex", Status: "running", Prompt: "检查"}}
		a.scroll = kit.MessageScroller(nil, 92, a.row)
		a.setMessages()
		a.run.Events = []agentrun.Event{
			{Kind: agentrun.KindToolUse, StreamID: "step:codex-tool-output-1", Text: "rg foo"},
			{Kind: agentrun.KindToolResult, StreamID: "step:codex-tool-output-1"},
		}
		a.setMessages()
		check := func(label string) {
			t.Helper()
			act, _ := conversationActiveActivity(a.run.Status, "", a.messages)
			if act.label != label || processSummary(a.messages[1]).activity != act {
				t.Fatalf("header and process should show %s, got %+v", label, act)
			}
		}
		time.Sleep(toolActivityDuration - time.Millisecond)
		check("已搜索")
		a.run.Queued = []worker.QueuedInstruction{{Text: "稍后处理"}}
		a.setMessages()
		time.Sleep(time.Millisecond)
		check("思考中")
		a.setMessages()
		check("思考中")

		a.run.Events = append(a.run.Events, agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "step:codex-tool-output-2", Text: "go test ./..."})
		a.setMessages()
		time.Sleep(10 * time.Second)
		check("运行单元测试")
		a.run.Events = append(a.run.Events, agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "step:codex-tool-output-2", Phase: agentrun.StreamEnd})
		a.setMessages()
		check("思考中")

		// A fast Codex tool followed immediately by reasoning in the same batch
		// must still surface brief tool feedback before retiring to thinking.
		a.run.Events = append(a.run.Events,
			agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "step:codex-tool-output-3", Text: `/usr/bin/bash -lc 'rg syncInbox'`},
			agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "step:codex-tool-output-3", Phase: agentrun.StreamEnd},
			agentrun.Event{Kind: agentrun.KindReasoning, StreamID: "step:codex-reasoning-3", Phase: agentrun.StreamSnapshot, Text: "已找到 syncInbox 定义，继续分析。"},
		)
		a.setMessages()
		check("已搜索")
		time.Sleep(toolActivityDuration)
		check("思考中")

		// An in-flight Codex fileChange (StreamSnapshot) must show live 修改文件
		// before settling to 已修改文件 on StreamEnd.
		a.run.Events = append(a.run.Events,
			agentrun.Event{Kind: agentrun.KindFileChange, StreamID: "step:codex-file-change-1", Phase: agentrun.StreamSnapshot, Revision: 1, Text: "internal/app/mobile/app.go"},
		)
		a.setMessages()
		check("修改文件")
		a.run.Events[len(a.run.Events)-1].Phase = agentrun.StreamEnd
		a.run.Events[len(a.run.Events)-1].Revision = 2
		a.setMessages()
		check("已修改文件")
	})
}

func TestCodexTeamToolActivity(t *testing.T) {
	a := teamTestClient(t)
	a.mode, a.team.view, a.team.jobID = "team", "session", "j1"
	s := &a.team.session
	s.taskID, s.jobID = "ts_1", "j1"
	session := teamrun.Session{ID: s.taskID, JobID: s.jobID, Harness: "codex", Status: "running"}
	update := func(events ...agentrun.Event) {
		view := worker.TeamSessionView{Session: session, NextOffset: s.nextOffset + int64(len(events))}
		for _, event := range events {
			view.Records = append(view.Records, teamrun.Record{Turn: 1, Event: event})
		}
		a.applyTeamSession(view, s.nextOffset)
	}
	check := func(icon, label string) {
		t.Helper()
		got, active := conversationActiveActivity(s.session.Status, "", s.messages)
		if !active || got.icon != icon || got.label != label {
			t.Fatalf("want %s %s, got %+v", icon, label, got)
		}
	}
	// Opening a running session must not replay completed history.
	update(agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "codex-tool-output-old", Text: "git log"},
		agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "codex-tool-output-old"})
	check("brain-circuit", "思考中")
	update(agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "codex-tool-output-1", Text: `/usr/bin/bash -lc 'cat README.md'`},
		agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "codex-tool-output-1", Text: "hello"})
	check("book-open", "已读取文件")
	update(agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "codex-tool-output-mcp", Text: "search", Revision: 1})
	check("search", "搜索")
	update(agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "codex-tool-output-mcp", Text: `search {"query":"test"}`, Revision: 2},
		agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "codex-tool-output-mcp", Failed: true})
	check("search", "工具调用失败")
	if got := processSummary(s.messages[0]); got.tools != 3 || got.failed != 1 {
		t.Fatalf("revised call counted twice: %+v", got)
	}
	update(agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "codex-tool-output-2", Text: `/usr/bin/bash -lc 'go test ./...'`},
		agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "codex-tool-output-2", Phase: agentrun.StreamStart})
	check("flask-conical", "运行单元测试")
	update(agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "codex-tool-output-2", Phase: agentrun.StreamDelta, Text: "ok"},
		agentrun.Event{Kind: agentrun.KindToolUse, StreamID: "codex-tool-output-3", Text: "git log"},
		agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "codex-tool-output-3"})
	check("flask-conical", "运行单元测试")
	update(agentrun.Event{Kind: agentrun.KindToolResult, StreamID: "codex-tool-output-2", Phase: agentrun.StreamEnd},
		agentrun.Event{Kind: agentrun.KindFileChange, Text: "README.md"})
	check("file-diff", "已修改文件")
	session.Status = "completed"
	update()
	if act, active := conversationActiveActivity(s.session.Status, "", s.messages); active || act.label != "" {
		t.Fatalf("terminal status masked by tool: %+v", act)
	}
}

func TestConversationActiveActivityStates(t *testing.T) {
	act, ok := conversationActiveActivity("completed", "", nil)
	if ok || act.icon != "" {
		t.Fatalf("completed run should not be active: got %+v, %v", act, ok)
	}
	act, ok = conversationActiveActivity("running", "network error", nil)
	if ok {
		t.Fatalf("errored run should not be active: got %+v", act)
	}
	act, ok = conversationActiveActivity("running", "", nil)
	if !ok || act.icon != "brain-circuit" || act.label != "思考中" {
		t.Fatalf("running empty transcript = %+v, %v; want thinking", act, ok)
	}
	act, ok = conversationActiveActivity("running", "", []message{{streaming: true}})
	if !ok || act.icon != "sparkles" || act.label != "回复中" {
		t.Fatalf("streaming reply = %+v, %v; want replying", act, ok)
	}
	act, ok = conversationActiveActivity("queued", "", nil)
	if !ok || act.icon != "clock" || act.label != "排队中" {
		t.Fatalf("queued run = %+v, %v; want queued", act, ok)
	}
	// Once all tools in the active process group settle, header must switch back
	// to thinking instead of staying stuck on the finished tool.
	settledGroup := message{
		activeProcess: true,
		tools: []message{
			{kind: agentrun.KindToolUse, body: `run_command {"CommandLine":"go test ./..."}`, settled: true},
		},
	}
	act, ok = conversationActiveActivity("running", "", []message{settledGroup})
	if !ok || act.icon != "brain-circuit" || act.label != "思考中" {
		t.Fatalf("settled tools should switch back to thinking: got %+v, %v", act, ok)
	}
	// Newer reasoning after an unsettled tool must show thinking, not the stale tool.
	reasoningAfterTool := message{
		activeProcess: true,
		tools: []message{
			{kind: agentrun.KindToolUse, body: `run_command {"CommandLine":"go test ./..."}`, settled: false},
			{kind: agentrun.KindReasoning, body: "正在整理结论"},
		},
	}
	act, ok = conversationActiveActivity("running", "", []message{reasoningAfterTool})
	if !ok || act.icon != "brain-circuit" || act.label != "思考中" {
		t.Fatalf("reasoning after tool must show thinking: got %+v, %v", act, ok)
	}
	// Waiting for user permission must display label without spinning.
	act, ok = conversationActiveActivity("running", "", []message{{permission: "perm-1"}})
	if ok || act.label != "等待授权" {
		t.Fatalf("permission wait = %+v, %v; want label=等待授权 spinning=false", act, ok)
	}
	// Queued follow-up must not mask the active process immediately before it.
	inFlightGroup := message{
		activeProcess: true,
		tools: []message{
			{kind: agentrun.KindToolUse, body: `read_file {"path":"app.go"}`, settled: false},
		},
	}
	act, ok = conversationActiveActivity("running", "", []message{inFlightGroup, {queueID: "q1", label: "待发送"}})
	if !ok || act.icon != "book-open" || act.label != "读取文件" {
		t.Fatalf("queued tail should preserve preceding active tool: got %+v, %v", act, ok)
	}
}

func TestActiveProcessOrbitalActivityIndicator(t *testing.T) {
	now := time.Now()
	makeClient := func(status string) *client {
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
				Status:      status,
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
		return a
	}

	assertTitleRightGlyph := func(t *testing.T, width, height int, savePrefix string) {
		t.Helper()
		activeClient := makeClient("running")
		wActive := windowtest.New(t, window.Options{Width: width, Height: height, Content: el.Root(activeClient)})
		wActive.Want("运行单元测试 · 2 个工具")
		wActive.Want("会话详情")
		titleEl := wActive.Find("会话详情")
		if titleEl.Width <= 60 || titleEl.Height != 44 {
			t.Fatalf("unexpected title pill bounds: %+v", titleEl)
		}
		activePNG := wActive.Screenshot()

		// Tapping the title pill must still open the session status popover.
		wActive.Click("会话详情")
		if !activeClient.runMenu.open || activeClient.runMenu.mode != runMenuStatus {
			t.Fatalf("clicking title pill with activity glyph did not open status menu")
		}
		activeClient.runMenu.open = false

		idleClient := makeClient("completed")
		wIdle := windowtest.New(t, window.Options{Width: width, Height: height, Content: el.Root(idleClient)})
		wIdle.Want("会话详情")
		wIdle.WantNot("运行单元测试")
		idlePNG := wIdle.Screenshot()

		// Verify the orbital indicator actually renders in the right-aligned
		// concentric 24x24 slot inside the 44dp title pill when active.
		imgA, err := png.Decode(bytes.NewReader(activePNG))
		if err != nil {
			t.Fatalf("decode active png: %v", err)
		}
		imgB, err := png.Decode(bytes.NewReader(idlePNG))
		if err != nil {
			t.Fatalf("decode idle png: %v", err)
		}
		// Right 28x28 concentric slot: [maxX-36, maxX-8] x [minY+8, minY+36]
		diffPixels := 0
		for y := titleEl.Y + 8; y < titleEl.Y+36; y++ {
			for x := titleEl.X + titleEl.Width - 36; x < titleEl.X+titleEl.Width-8; x++ {
				if imgA.At(x, y) != imgB.At(x, y) {
					diffPixels++
				}
			}
		}
		if diffPixels < 120 {
			t.Fatalf("expected orbital glyph pixels in right side of title pill (%+v), got only %d changed pixels", titleEl, diffPixels)
		}

		if dir := os.Getenv("ONECATCH_ACTIVITY_PREVIEW"); dir != "" && savePrefix != "" {
			_ = os.MkdirAll(dir, 0o755)
			applyTheme(false)
			_ = window.Screenshot(el.Root(activeClient), width, height, filepath.Join(dir, savePrefix+"_light.png"))
			applyTheme(true)
			activeClient.dark = true
			_ = window.Screenshot(el.Root(activeClient), width, height, filepath.Join(dir, savePrefix+"_dark.png"))
			applyTheme(false)
		}
	}

	t.Run("phone-active", func(t *testing.T) {
		assertTitleRightGlyph(t, 390, 820, "title_activity_phone")
	})

	t.Run("ipad-active", func(t *testing.T) {
		assertTitleRightGlyph(t, 1024, 768, "title_activity_ipad")
	})
}
