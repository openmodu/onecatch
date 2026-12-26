package agentrun

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const testAgentPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

func testAgentImage(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	path := filepath.Join(t.TempDir(), "input image.png")
	b, err := base64.StdEncoding.DecodeString(testAgentPNG)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestACPImages(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	for _, rt := range []Runtime{RuntimeAgy, RuntimeDsh} {
		for _, support := range []string{"true", "false"} {
			t.Run(string(rt)+support, func(t *testing.T) {
				home := t.TempDir()
				image := testAgentImage(t)
				script := `#!/bin/sh
if [ "$1" = acp ] && [ "$2" = --patch ];then
 IFS= read -r patch < "$3" || exit 1
 printf '%s' "$patch" > "$HOME/patch"
fi
while IFS= read -r line;do
 case "$line" in
 *'"method":"initialize"'*) echo '{"id":1,"result":{"agentCapabilities":{"promptCapabilities":{"image":` + support + `}}}}';;
 *'"method":"session/new"'*|*'"method":"session/resume"'*) echo '{"id":2,"result":{"sessionId":"s"}}';;
 *'"method":"session/set_config_option"'*) echo '{"id":4,"result":{}}';;
 *'"method":"session/prompt"'*)
 printf '%s' "$line" > "$HOME/prompt"
 echo '{"method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"image","data":"` + testAgentPNG + `","mimeType":"image/png"}}}}'
 echo '{"method":"session/update","params":{"update":{"sessionUpdate":"tool_call_update","toolCallId":"tool","status":"completed","content":[{"type":"content","content":{"type":"image","data":"` + testAgentPNG + `","mimeType":"image/png"}}]}}}'
 echo '{"id":3,"result":{"stopReason":"end_turn"}}';;
 esac
done
`
				stub := filepath.Join(home, "agent")
				if err := os.WriteFile(stub, []byte(script), 0700); err != nil {
					t.Fatal(err)
				}
				runner := NewAgyRunner(stub)
				if rt == RuntimeDsh {
					runner = NewDshRunner(stub)
				}
				for _, session := range []string{"", "s"} {
					var received int
					req := Request{Workspace: home, Environment: []string{"HOME=" + home}, Runtime: rt, ResumeSessionID: session, Prompt: "compare", LocalImages: []string{image}}
					if rt == RuntimeDsh {
						req.Model = "vision"
						req.Provider = "mock"
					}
					result, err := runner.Run(t.Context(), req, func(e Event) {
						if strings.Contains(e.Raw+e.Text, testAgentPNG) {
							t.Error("base64 leaked")
						}
						if e.Kind == KindMessage && strings.Contains(e.Text, "file:///") {
							received++
						}
					})
					if err != nil || !result.Succeeded || received != 2 {
						t.Fatalf("%v %+v images=%d", err, result, received)
					}
					if rt == RuntimeDsh {
						patch, err := os.ReadFile(filepath.Join(home, "patch"))
						if err != nil || !strings.Contains(string(patch), `"provider":"mock"`) || !strings.Contains(string(patch), `"model":"vision"`) {
							t.Fatalf("startup patch %s: %v", patch, err)
						}
					}
					wire, err := os.ReadFile(filepath.Join(home, "prompt"))
					var frame struct {
						Params struct {
							Prompt []struct{ Type, Text, Data, MimeType string }
						}
					}
					if err != nil || json.Unmarshal(wire, &frame) != nil {
						t.Fatalf("%s %v", wire, err)
					}
					parts := frame.Params.Prompt
					if support == "true" {
						if len(parts) != 2 || parts[0].Text != "compare" || parts[1].Type != "image" || parts[1].MimeType != "image/png" || parts[1].Data != testAgentPNG {
							t.Fatal(string(wire))
						}
					} else if len(parts) != 1 || !strings.Contains(parts[0].Text, image) {
						t.Fatal(string(wire))
					}
				}
			})
		}
	}
}

func TestClaudeAndPiImageInput(t *testing.T) {
	path := testAgentImage(t)
	req := Request{Prompt: "check", LocalImages: []string{path}}
	msg, err := claudePrompt(req)
	if err != nil || len(msg.Message.Content) != 2 || msg.Message.Content[1].Source["media_type"] != "image/png" || msg.Message.Content[1].Source["data"] != testAgentPNG {
		t.Fatalf("%+v %v", msg, err)
	}
	args := piCommandArgs(req)
	if args[len(args)-2] != "@"+path || args[len(args)-1] != "check" {
		t.Fatal(args)
	}
}
