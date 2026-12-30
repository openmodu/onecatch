package agentrun

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCodexParallelToolsRetainArgumentsAndIdentity(t *testing.T) {
	state := newCodexAppState()
	var events []Event
	sink := func(e Event) { events = append(events, e) }
	notifications := []struct{ method, params string }{
		{"item/started", `{"item":{"id":"shell-a","type":"commandExecution","command":"go test ./...","status":"inProgress"}}`},
		{"item/started", `{"item":{"id":"read-b","type":"mcpToolCall","server":"files","tool":"Read","arguments":{"file_path":"/repo/a.go","offset":65}}}`},
		{"item/commandExecution/outputDelta", `{"itemId":"shell-a","delta":"ok\n"}`},
		{"item/completed", `{"item":{"id":"read-b","type":"mcpToolCall","status":"completed","result":{"content":[{"type":"text","text":"65 func example()"}]}}}`},
		{"item/completed", `{"item":{"id":"shell-a","type":"commandExecution","command":"go test ./...","status":"completed","aggregatedOutput":"ok\n","exitCode":0}}`},
		{"item/started", `{"item":{"id":"dynamic-c","type":"dynamicToolCall","tool":"Read","arguments":{"path":"/repo/b.go"}}}`},
		{"item/completed", `{"item":{"id":"dynamic-c","type":"dynamicToolCall","status":"completed","contentItems":[{"type":"inputText","text":"missing file"}],"success":false}}`},
	}
	for i, n := range notifications {
		state.handleNotification(n.method, json.RawMessage(n.params), n.params, time.Unix(int64(i), 0), sink)
	}
	calls := map[string]Event{}
	returns := map[string]Event{}
	for _, e := range events {
		if e.Kind == KindToolUse {
			if _, exists := calls[e.StreamID]; exists {
				t.Fatalf("duplicate call: %+v", e)
			}
			calls[e.StreamID] = e
		}
		if e.Kind == KindToolResult && (e.Phase == StreamEnd || e.Phase == "") {
			returns[e.StreamID] = e
		}
	}
	if len(calls) != 3 || len(returns) != 3 {
		t.Fatalf("lost parallel tools: %+v", events)
	}
	for id := range returns {
		if calls[id].StreamID == "" {
			t.Fatalf("unpaired return: %q", id)
		}
	}
	if calls[codexToolID("shell-a")].Text != "go test ./..." || returns[codexToolID("shell-a")].Text != "ok\n" {
		t.Fatal("lost command or streamed output")
	}
	if !strings.Contains(calls[codexToolID("read-b")].Text, `"offset":65`) || returns[codexToolID("read-b")].Text != "65 func example()" {
		t.Fatal("lost read parameters or readable result")
	}
	if !returns[codexToolID("dynamic-c")].Failed || returns[codexToolID("dynamic-c")].Text != "missing file" {
		t.Fatal("lost dynamic tool failure/content")
	}
}

func TestCodexToolCompletionRecoversLateArguments(t *testing.T) {
	state := newCodexAppState()
	var calls []Event
	sink := func(e Event) {
		if e.Kind == KindToolUse {
			calls = append(calls, e)
		}
	}
	state.handleNotification("item/started", json.RawMessage(`{"item":{"id":"read","type":"dynamicToolCall","tool":"Read"}}`), "", time.Now(), sink)
	state.handleNotification("item/completed", json.RawMessage(`{"item":{"id":"read","type":"dynamicToolCall","tool":"Read","arguments":{"file_path":"README.md"},"result":"ok"}}`), "", time.Now(), sink)
	if len(calls) != 2 || calls[1].Revision <= calls[0].Revision || !strings.Contains(calls[1].Text, "README.md") {
		t.Fatalf("late arguments not updated: %+v", calls)
	}
}

func TestReadCodexToolHistoryIgnoresConversationAndKeepsNativeIDs(t *testing.T) {
	records := readCodexToolHistory(strings.NewReader(
		`{"type":"response_item","payload":{"type":"message","content":"not a tool"}}` + "\n" +
			`{"type":"event_msg","timestamp":"2026-10-13T07:31:01Z","payload":{"type":"item_completed","item":{"id":"exec-a","type":"CommandExecution","command":["/bin/zsh","-lc","echo 'hello'"],"aggregated_output":"hello\n","duration":{"secs":17,"nanos":500000000}}}}` + "\n" +
			`{"type":"event_msg","timestamp":"2026-10-13T07:31:02Z","payload":{"type":"item_completed","item":{"id":"mcp-b","type":"McpToolCall","server":"files","tool":"Read","arguments":{"path":"README.md"},"result":{"content":[{"text":"readme"}]}}}}`))
	if len(records) != 2 || records[0].ID != codexToolID("exec-a") || len(records[0].Command) != 3 || records[0].Output != "hello\n" || records[1].Output != "readme" || records[0].FinishedAt.Sub(records[0].At) != 17500*time.Millisecond {
		t.Fatalf("history mismatch: %+v", records)
	}
}

func TestCodexCommandFailureDetails(t *testing.T) {
	state := newCodexAppState()
	var results []Event
	sink := func(e Event) {
		if e.Kind == KindToolResult && (e.Phase == StreamEnd || e.Phase == "") {
			results = append(results, e)
		}
	}
	state.handleNotification("item/commandExecution/outputDelta", json.RawMessage(`{"itemId":"test","delta":"FAIL"}`), "", time.Now(), sink)
	for _, raw := range []string{
		`{"item":{"type":"commandExecution","id":"test","command":"go test","status":"failed","exitCode":1,"aggregatedOutput":"FAIL"}}`,
		`{"item":{"type":"commandExecution","id":"search","command":"rg missing","status":"completed","exitCode":1}}`,
		`{"item":{"type":"commandExecution","id":"blocked","command":"git add .","status":"declined"}}`,
		`{"item":{"type":"commandExecution","id":"ok","command":"true","status":"completed","exitCode":0}}`,
	} {
		state.handleNotification("item/completed", json.RawMessage(raw), raw, time.Now(), sink)
	}
	if len(results) != 4 || results[0].Phase != StreamEnd || results[0].Text != "FAIL" || results[1].Text != "" {
		t.Fatalf("outputs changed: %+v", results)
	}
	for _, e := range results[:2] {
		if !e.Failed || e.CommandFailure == nil || e.CommandFailure.ExitCode != 1 || e.CommandFailure.Declined {
			t.Fatalf("missing command exit: %+v", e)
		}
	}
	if !results[2].Failed || results[2].CommandFailure == nil || !results[2].CommandFailure.Declined || results[3].Failed || results[3].CommandFailure != nil {
		t.Fatalf("incorrect decline/success: %+v", results)
	}
}

func TestCodexFileChangeStartedAndCompleted(t *testing.T) {
	state := newCodexAppState()
	var events []Event
	sink := func(e Event) { events = append(events, e) }
	t0 := time.Unix(100, 0)
	state.handleNotification("item/started", json.RawMessage(`{"item":{"id":"fc-1","type":"fileChange","changes":[{"path":"internal/app/mobile/app.go","kind":{"type":"update"}}]}}`), "", t0, sink)
	state.handleNotification("item/completed", json.RawMessage(`{"item":{"id":"fc-1","type":"fileChange","status":"completed","changes":[{"path":"internal/app/mobile/app.go","kind":{"type":"update"},"diff":"@@ -1 +1 @@\n-a\n+b\n"}]}}`), "", t0.Add(time.Second), sink)
	if len(events) != 2 {
		t.Fatalf("expected started + completed fileChange events, got %+v", events)
	}
	if events[0].Kind != KindFileChange || events[0].Phase != StreamSnapshot || events[0].StreamID == "" || events[0].Text != "internal/app/mobile/app.go" {
		t.Fatalf("unexpected started fileChange event: %+v", events[0])
	}
	if events[1].Kind != KindFileChange || events[1].Phase != StreamEnd || events[1].StreamID != events[0].StreamID || events[1].Revision <= events[0].Revision {
		t.Fatalf("unexpected completed fileChange event: %+v", events[1])
	}
	if len(events[1].FileChanges) != 1 || !strings.Contains(events[1].FileChanges[0].Diff, "+b") {
		t.Fatalf("lost final diff on completed fileChange: %+v", events[1].FileChanges)
	}
}
