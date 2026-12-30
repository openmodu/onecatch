package mobile

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func mobileConversationBenchClient(running bool, toolCount int) (*client, func()) {
	now := time.Now()
	events := make([]agentrun.Event, 0, toolCount*2+6)
	for i := 0; i < 4; i++ {
		events = append(events,
			agentrun.Event{Kind: "user_message", Text: fmt.Sprintf("第 %d 轮：请检查移动端性能和渲染开销", i+1), At: now.Add(time.Duration(i) * time.Minute)},
			agentrun.Event{Kind: agentrun.KindMessage, StreamID: fmt.Sprintf("m%d", i), Phase: agentrun.StreamEnd, Text: "我检查了 **conversation.go** 和 `app.go`，整理了三项优化：\n\n1. 缓存工具解析结果\n2. 避免每帧重复 JSON 反序列化与正则清洗\n3. 减少流式更新分配\n\n```go\nfunc fastPath(s string) string {\n\treturn s\n}\n```", At: now.Add(time.Duration(i)*time.Minute + 2*time.Second)},
		)
	}
	events = append(events, agentrun.Event{Kind: agentrun.KindReasoning, StreamID: "r-live", Text: strings.Repeat("正在分析移动端 CPU、内存与帧提交耗时，核对工具调用与渲染链路。", 4), At: now})
	for i := 0; i < toolCount; i++ {
		sid := fmt.Sprintf("tool-%d", i)
		events = append(events, agentrun.Event{
			Kind:     agentrun.KindToolUse,
			StreamID: sid,
			Text:     fmt.Sprintf(`run_command {"CommandLine":"EGL_PLATFORM=surfaceless go test ./internal/app/mobile -run TestBench%d -count=1","description":"运行单元测试 #%d"}`, i, i),
			At:       now.Add(time.Duration(i) * time.Second),
		})
		if i < toolCount-1 || !running {
			events = append(events, agentrun.Event{
				Kind:     agentrun.KindToolResult,
				StreamID: sid,
				Phase:    agentrun.StreamEnd,
				Text:     strings.Repeat("ok  \tgithub.com/openmodu/onecatch/internal/app/mobile\t0.812s\n", 40),
				At:       now.Add(time.Duration(i)*time.Second + 500*time.Millisecond),
			})
		}
	}
	status := "succeeded"
	if running {
		status = "running"
	}
	a := &client{
		page:   conversation,
		device: worker.Info{ID: "mac", Name: "MacBook Pro"},
		host: mobile.HostSnapshot{
			Projects: []worker.WorkspaceMapping{{ID: "p1", Name: "OneCatch"}},
			Runtimes: map[string]bool{"codex": true},
		},
		run: mobile.RunView{
			ID: "bench-run", WorkspaceID: "p1", Runtime: "codex",
			Title: "移动端性能排查", Status: status, Model: "gpt-5.4", ReasoningEffort: "high",
			Prompt: "排查移动端 CPU 与内存消耗",
			Events: events,
		},
	}
	a.scroll = kit.MessageScroller(nil, 92, a.row)
	a.setMessages()

	root := el.Root(a)
	var router input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		root.Layout(layout.Context{
			Ops:         &ops,
			Now:         time.Now(),
			Source:      router.Source(),
			Constraints: layout.Exact(image.Pt(1080, 2400)),
			Metric:      unit.Metric{PxPerDp: 2.625, PxPerSp: 2.625},
		})
		router.Frame(&ops)
	}
	a.scroll.ScrollToEnd()
	for range 3 {
		frame()
	}
	return a, frame
}

func BenchmarkMobileConversationActiveFrame(b *testing.B) {
	_, frame := mobileConversationBenchClient(true, 15)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		frame()
	}
}

func BenchmarkMobileConversationIdleFrame(b *testing.B) {
	_, frame := mobileConversationBenchClient(false, 15)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		frame()
	}
}

func BenchmarkMobileConversationStreamDelta(b *testing.B) {
	a, frame := mobileConversationBenchClient(true, 15)
	a.run.Events = append(a.run.Events, agentrun.Event{
		Kind:     agentrun.KindMessage,
		StreamID: "live-msg",
		Phase:    agentrun.StreamSnapshot,
		Text:     "开始输出流式排查结论：",
	})
	a.setMessages()
	frame()
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		last := &a.run.Events[len(a.run.Events)-1]
		last.Text += "这是一段流式增量。"
		last.Revision = uint64(i + 1)
		a.setMessages()
		frame()
	}
}

func TestSetMessagesStreamingFastPath(t *testing.T) {
	a, _ := mobileConversationBenchClient(true, 3)
	a.run.Events = append(a.run.Events, agentrun.Event{
		Kind:     agentrun.KindMessage,
		StreamID: "live-msg",
		Phase:    agentrun.StreamSnapshot,
		Text:     "第一段结论。",
	})
	a.setMessages()
	if a.streamTrack.lastStreamID != "live-msg" {
		t.Fatalf("expected streamTrack to arm on trailing streaming message, got %+v", a.streamTrack)
	}
	// Trigger O(1) trailing streaming update.
	lastIdx := len(a.run.Events) - 1
	a.run.Events[lastIdx].Text = "第一段结论。继续追加增量。"
	if !a.tryFastUpdateStreamingTail() {
		t.Fatalf("expected trailing streaming text delta to take O(1) fast path")
	}
	got := a.messages[len(a.messages)-1]
	if got.body != "第一段结论。继续追加增量。" {
		t.Fatalf("fast path body = %q, want updated streaming text", got.body)
	}
	// Status transition must fall back to full rebuild so read receipts & completion settle.
	a.run.Status = "succeeded"
	if a.tryFastUpdateStreamingTail() {
		t.Fatalf("status change must bypass streaming fast path")
	}
	a.setMessages()
	if a.streamTrack.runID != "" {
		t.Fatalf("completed run should disarm streamTrack, got %+v", a.streamTrack)
	}
}
