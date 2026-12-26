package agentrun

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCodexNativeImageTurn(t *testing.T) {
	var wire bytes.Buffer
	req := Request{Prompt: "compare", LocalImages: []string{"a.png", "b.jpg"}}
	if err := sendCodexTurnStart(json.NewEncoder(&wire), req, "thread", nil); err != nil {
		t.Fatal(err)
	}
	var frame struct {
		Params struct {
			Input []struct{ Type, Text, Path string }
		}
	}
	if err := json.Unmarshal(wire.Bytes(), &frame); err != nil {
		t.Fatal(err)
	}
	items := frame.Params.Input
	if len(items) != 3 || items[0].Text != "compare" || items[1].Type != "localImage" || items[1].Path != "a.png" || items[2].Path != "b.jpg" {
		t.Fatal(wire.String())
	}
}

func TestCodexImageNotifications(t *testing.T) {
	state := newCodexAppState()
	state.workspace = t.TempDir()
	var events []Event
	send := func(item codexAppItem) {
		raw, _ := json.Marshal(codexAppParams{Item: item})
		state.handleNotification("item/completed", raw, string(raw), time.Now(), func(e Event) { events = append(events, e) })
	}
	send(codexAppItem{Type: "imageView", Path: "input #1.png"})
	send(codexAppItem{Type: "imageGeneration", SavedPath: filepath.Join(state.workspace, "out (2).png"), Status: "completed"})
	send(codexAppItem{Type: "agentMessage", Text: "done"})
	if len(events) != 3 || events[0].Kind != KindMessage || !strings.Contains(events[0].Text, "input%20%231.png") || !strings.Contains(events[1].Text, "file:///") || state.final != "done" {
		t.Fatalf("%+v", events)
	}
	state.remote = true
	send(codexAppItem{Type: "imageView", Path: "remote.png"})
	if len(events) != 3 {
		t.Fatal("remote image treated as local")
	}
}

func TestCodexInlineImages(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	for _, item := range []codexAppItem{
		{Type: "imageGeneration", Result: json.RawMessage(`"` + png + `"`)},
		{Type: "mcpToolCall", Tool: "shot", Result: json.RawMessage(`{"content":[{"type":"image","data":"` + png + `"}]}`)},
		{Type: "dynamicToolCall", Tool: "shot", ContentItems: json.RawMessage(`[{"type":"inputText","text":"ok"},{"type":"inputImage","imageUrl":"data:image/png;base64,` + png + `"}]`)},
	} {
		var got int
		newCodexAppState().handleItemCompleted(item, "raw "+png, time.Now(), func(e Event) {
			if strings.Contains(e.Text+e.Raw, png) {
				t.Fatal("base64 leaked into transcript")
			}
			if e.Kind == KindMessage && strings.Contains(e.Text, "file:///") {
				got++
			}
		})
		if got != 1 {
			t.Fatalf("%s: got %d images", item.Type, got)
		}
	}
}
