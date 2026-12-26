package agentrun

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func TestDshWebReasoningAndEdits(t *testing.T) {
	turn := webTurn{owned: true, requestID: "r"}
	var events []Event
	sink := func(e Event) { events = append(events, e) }
	turn.delta(webAssistantFrame{Type: "start", AttemptID: "a"}, sink)
	for i, kind := range []string{"reasoning-delta", "tool-call-delta", "text-delta"} {
		f := webAssistantFrame{Type: "chunk", AttemptID: "a", Index: i}
		f.Chunk.Type, f.Chunk.Text = kind, "partial"
		turn.delta(f, sink)
	}
	var result Result
	for i, line := range []string{
		`{"type":"assistant/message","data":{"message":{"content":[{"type":"reasoning","text":"thought"},{"type":"text","text":"reply"}]},"usage":{"inputTokens":3,"cacheReadTokens":5,"outputTokens":7,"reasoningTokens":4}}}`,
		`{"type":"tool/result","data":{"message":{"isError":true},"meta":{"diffs":[{"path":"bad","newText":"x"}]}}}`,
		`{"type":"tool/result","data":{"message":{"toolCallId":"id"},"meta":{"diffs":[{"path":"test.go","oldText":"a\nb","newText":"a\nx\nb"}]}}}`,
	} {
		var r webRecord
		if err := json.Unmarshal([]byte(line), &r.Event); err != nil {
			t.Fatal(err)
		}
		r.Event.Seq = i + 1
		if err := turn.consume(r, &result, sink); err != nil {
			t.Fatal(err)
		}
	}
	if len(events) != 8 || events[0].Kind != KindReasoning || events[0].StreamID == events[1].StreamID || events[2].Text != "thought" || result.FinalMessage != "reply" {
		t.Fatal(events)
	}
	for i := 0; i < 2; i++ {
		if events[i].Phase != StreamDelta || events[i+2].Phase != StreamEnd || events[i].StreamID != events[i+2].StreamID {
			t.Fatal(events)
		}
	}
	if result.Usage.InputTokens != 8 || result.Usage.OutputTokens != 7 || result.Usage.ReasoningOutputTokens != 4 {
		t.Fatal(result.Usage)
	}
	if e := events[7]; e.Kind != KindFileChange || e.Text != "test.go" || !strings.Contains(e.FileChanges[0].Diff, "\n+x\n") {
		t.Fatal(e)
	}
}

func TestDshHistoryCompletedTurns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DSH_HOME", home)
	const id = "048c9163-19cb-4b5f-8aa7-ee61a000aa01"
	dir := filepath.Join(home, "sessions", "workspace", id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	data := `{"type":"session","id":"` + id + `"}
{"type":"turn/start","time":100}
{"type":"assistant/message","time":110,"data":{"message":{"content":[{"type":"reasoning","text":"thought"}]},"usage":{"inputTokens":1,"cacheReadTokens":7,"outputTokens":2}}}
{"type":"tool/result","time":115,"data":{"meta":{"diffs":[{"path":"test.go","newText":"x"}]}}}
{"type":"assistant/message","time":120,"data":{"usage":{"inputTokens":4,"outputTokens":6}}}
{"type":"turn/end","time":130}
{"type":"turn/start","time":140}
`
	if err := os.WriteFile(filepath.Join(dir, "session.v4.jsonl.zstd"), enc.EncodeAll([]byte(data), nil), 0600); err != nil {
		t.Fatal(err)
	}
	h := ReadDshHistory(id)
	if len(h) != 1 || len(h[0].Events) != 2 || h[0].Usage.InputTokens != 12 || h[0].Usage.OutputTokens != 8 || h[0].Events[1].Text != "test.go" {
		t.Fatal(h)
	}
}
