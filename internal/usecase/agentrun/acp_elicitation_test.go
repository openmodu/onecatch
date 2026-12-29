package agentrun

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const agyCapturedElicitationFrame = `{"jsonrpc":"2.0","method":"elicitation/create","params":{"sessionId":"a28cbe23-1040-4435-8417-a49248c91fa3","toolCallId":"call_14008603631803709761","mode":"form","message":"The agent has 3 questions.","requestedSchema":{"type":"object","properties":{"q1":{"type":"string","title":"Color?","oneOf":[{"const":"1","title":"Red"},{"const":"2","title":"Blue"}]},"q1_other":{"type":"string","title":"Other","description":"Optional free-form answer to: Color?"},"q2":{"type":"array","title":"Fruits?","items":{"anyOf":[{"const":"1","title":"Apple"},{"const":"2","title":"Banana"},{"const":"3","title":"Pear"}]}},"q2_other":{"type":"string","title":"Other","description":"Optional free-form answer to: Fruits?"},"q3":{"type":"string","title":"City?","oneOf":[{"const":"1","title":"Paris"},{"const":"2","title":"Tokyo"}]},"q3_other":{"type":"string","title":"Other","description":"Optional free-form answer to: City?"}}}},"id":"1"}`

func TestAgySupportsInteractiveUserInput(t *testing.T) {
	agy := NewAgyRunner("agy")
	if !agy.SupportsInteractiveUserInput() {
		t.Fatal("agy runner must support interactive user input")
	}
	if !NewEngineWithRunners(agy).SupportsInteractiveUserInput(RuntimeAgy) {
		t.Fatal("engine must report agy interactive user input support")
	}
	if NewDshRunner("dsh").SupportsInteractiveUserInput() {
		t.Fatal("dsh runner should not advertise interactive user input")
	}
	if NewEngineWithRunners(NewGrokRunner("grok")).SupportsInteractiveUserInput(RuntimeGrok) {
		t.Fatal("grok runner should not advertise interactive user input")
	}
}

func TestAgyElicitationSingleMultiAndWriteIn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	home, ws := t.TempDir(), t.TempDir()
	stub := filepath.Join(home, "agy-stub")
	script := `#!/bin/sh
while IFS= read -r frame; do
  printf '%s\n' "$frame" >> "$HOME/in.log"
  case "$frame" in
  *'"method":"initialize"'*)
    echo '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1}}'
    ;;
  *'"method":"session/new"'*|*'"method":"session/resume"'*)
    echo '{"jsonrpc":"2.0","id":2,"result":{"sessionId":"s-1"}}'
    ;;
  *'"method":"session/set_config_option"'*)
    echo '{"jsonrpc":"2.0","id":4,"result":{}}'
    ;;
  *'"method":"session/prompt"'*)
    printf '%s\n' '` + agyCapturedElicitationFrame + `'
    echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s-1","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"still streaming while waiting"}}}}'
    ;;
  *'"id":"1"'*)
    echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Received answers"}}}}'
    echo '{"jsonrpc":"2.0","id":3,"result":{"stopReason":"end_turn"}}'
    ;;
  esac
done
`
	if err := os.WriteFile(stub, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}

	thoughtWhileWaiting := make(chan struct{}, 1)
	var mu sync.Mutex
	var events []Event
	delivered := make(chan error, 1)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	var capturedReq UserInputRequest
	result, err := NewAgyRunner(stub).Run(ctx, Request{
		Runtime:     RuntimeAgy,
		Workspace:   ws,
		Environment: []string{"HOME=" + home},
		StepRunID:   "step-1",
		Prompt:      "ask me",
		UserInputHandler: func(ctx context.Context, input UserInputRequest) (UserInputResponse, error) {
			capturedReq = input
			// Verify the ACP read loop is not blocked while waiting for user input.
			select {
			case <-thoughtWhileWaiting:
			case <-time.After(2 * time.Second):
				t.Errorf("read loop blocked while waiting for user input")
			}
			return UserInputResponse{
				Answers: map[string]string{
					"q1": "Blue",
					"q2": "Apple\nPear\nMango",
					"q3": "Shanghai",
				},
				Delivered: delivered,
			}, nil
		},
	}, func(e Event) {
		mu.Lock()
		events = append(events, e)
		mu.Unlock()
		if e.Kind == KindReasoning && strings.Contains(e.Text, "still streaming while waiting") {
			select {
			case thoughtWhileWaiting <- struct{}{}:
			default:
			}
		}
	})
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if !result.Succeeded || result.FinalMessage != "Received answers" {
		t.Fatalf("unexpected result: %+v", result)
	}
	select {
	case err := <-delivered:
		if err != nil {
			t.Fatalf("delivery failed: %v", err)
		}
	default:
		t.Fatal("missing delivery acknowledgement")
	}

	if capturedReq.ID != "agy-input-step-1-call_14008603631803709761-1" || !capturedReq.WaitForDelivery {
		t.Fatalf("unexpected request metadata: %+v", capturedReq)
	}
	if len(capturedReq.Questions) != 3 {
		t.Fatalf("expected 3 questions, got %d: %+v", len(capturedReq.Questions), capturedReq.Questions)
	}
	if capturedReq.Questions[0].ID != "q1" || capturedReq.Questions[0].Question != "Color?" || capturedReq.Questions[0].MultiSelect || len(capturedReq.Questions[0].Options) != 2 {
		t.Fatalf("unexpected q1: %+v", capturedReq.Questions[0])
	}
	if capturedReq.Questions[1].ID != "q2" || capturedReq.Questions[1].Question != "Fruits?" || !capturedReq.Questions[1].MultiSelect || len(capturedReq.Questions[1].Options) != 3 {
		t.Fatalf("unexpected q2: %+v", capturedReq.Questions[1])
	}
	if capturedReq.Questions[2].ID != "q3" || capturedReq.Questions[2].Question != "City?" || capturedReq.Questions[2].MultiSelect {
		t.Fatalf("unexpected q3: %+v", capturedReq.Questions[2])
	}

	rawLog, err := os.ReadFile(filepath.Join(home, "in.log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawLog)), "\n")
	if !strings.Contains(lines[0], `"elicitation":{"form":{}}`) {
		t.Fatalf("initialize missing elicitation form capability: %s", lines[0])
	}

	var reply struct {
		ID     string `json:"id"`
		Result struct {
			Action  string         `json:"action"`
			Content map[string]any `json:"content"`
		} `json:"result"`
	}
	foundReply := false
	for _, line := range lines {
		if strings.Contains(line, `"id":"1"`) {
			if err := json.Unmarshal([]byte(line), &reply); err != nil {
				t.Fatalf("decode reply: %v (%s)", err, line)
			}
			foundReply = true
			break
		}
	}
	if !foundReply {
		t.Fatalf("missing elicitation reply in %s", string(rawLog))
	}
	if reply.Result.Action != "accept" {
		t.Fatalf("expected accept action, got %+v", reply.Result)
	}
	wantContent := map[string]any{
		"q1":       "2",
		"q2":       []any{"1", "3"},
		"q2_other": "Mango",
		"q3_other": "Shanghai",
	}
	if !reflect.DeepEqual(reply.Result.Content, wantContent) {
		t.Fatalf("unexpected elicitation content:\ngot:  %#v\nwant: %#v", reply.Result.Content, wantContent)
	}

	var sawRequest, sawResolved bool
	for _, e := range events {
		if e.Kind == KindUserInputRequest && e.UserInput != nil && e.UserInput.ID == capturedReq.ID {
			sawRequest = true
		}
		if e.Kind == KindUserInputResolved && e.UserInput != nil && e.UserInput.ID == capturedReq.ID {
			if e.UserInputResponse == nil || e.UserInputResponse.Cancelled || e.UserInputResponse.Closed || e.UserInputResponse.Answers["q2"] != "Apple\nPear\nMango" {
				t.Fatalf("unexpected resolved event: %+v", e.UserInputResponse)
			}
			sawResolved = true
		}
	}
	if !sawRequest || !sawResolved {
		t.Fatalf("missing events: request=%v resolved=%v", sawRequest, sawResolved)
	}
}

func TestAgyElicitationSkipCancelAndNonInteractiveCapability(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	home, ws := t.TempDir(), t.TempDir()
	stub := filepath.Join(home, "agy-stub")
	script := `#!/bin/sh
while IFS= read -r frame; do
  printf '%s\n' "$frame" >> "$HOME/in.log"
  case "$frame" in
  *'"method":"initialize"'*) echo '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1}}';;
  *'"method":"session/new"'*) echo '{"jsonrpc":"2.0","id":2,"result":{"sessionId":"s-2"}}';;
  *'"method":"session/set_config_option"'*) echo '{"jsonrpc":"2.0","id":4,"result":{}}';;
  *'"method":"session/prompt"'*)
    if grep -q '"elicitation"' "$HOME/in.log"; then
      printf '%s\n' '` + agyCapturedElicitationFrame + `'
    else
      echo '{"jsonrpc":"2.0","id":3,"result":{"stopReason":"end_turn"}}'
    fi
    ;;
  *'"id":"1"'*)
    echo '{"jsonrpc":"2.0","id":3,"result":{"stopReason":"end_turn"}}'
    ;;
  esac
done
`
	if err := os.WriteFile(stub, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	// Without UserInputHandler, initialize must not advertise form elicitation.
	if _, err := NewAgyRunner(stub).Run(ctx, Request{Runtime: RuntimeAgy, Workspace: ws, Environment: []string{"HOME=" + home}, Prompt: "headless"}, nil); err != nil {
		t.Fatalf("headless run failed: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(home, "in.log"))
	if strings.Contains(string(raw), `"elicitation"`) {
		t.Fatalf("headless run advertised elicitation: %s", raw)
	}
	_ = os.Remove(filepath.Join(home, "in.log"))

	// With UserInputHandler returning Cancelled, send action: "cancel".
	var resolved *UserInputResponse
	_, err := NewAgyRunner(stub).Run(ctx, Request{
		Runtime:     RuntimeAgy,
		Workspace:   ws,
		Environment: []string{"HOME=" + home},
		Prompt:      "cancel me",
		UserInputHandler: func(context.Context, UserInputRequest) (UserInputResponse, error) {
			return UserInputResponse{Cancelled: true}, nil
		},
	}, func(e Event) {
		if e.Kind == KindUserInputResolved {
			resolved = e.UserInputResponse
		}
	})
	if err != nil {
		t.Fatalf("cancel run failed: %v", err)
	}
	raw, _ = os.ReadFile(filepath.Join(home, "in.log"))
	if !strings.Contains(string(raw), `"action":"cancel"`) {
		t.Fatalf("expected cancel action, got: %s", raw)
	}
	if resolved == nil || !resolved.Cancelled || resolved.Closed {
		t.Fatalf("unexpected resolved state: %+v", resolved)
	}
}

func TestAgyElicitationTurnEndClosesPendingCard(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	home, ws := t.TempDir(), t.TempDir()
	stub := filepath.Join(home, "agy-stub")
	script := `#!/bin/sh
while IFS= read -r frame; do
  case "$frame" in
  *'"method":"initialize"'*) echo '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1}}';;
  *'"method":"session/new"'*) echo '{"jsonrpc":"2.0","id":2,"result":{"sessionId":"s-3"}}';;
  *'"method":"session/set_config_option"'*) echo '{"jsonrpc":"2.0","id":4,"result":{}}';;
  *'"method":"session/prompt"'*)
    printf '%s\n' '` + agyCapturedElicitationFrame + `'
    echo '{"jsonrpc":"2.0","id":3,"result":{"stopReason":"end_turn"}}'
    ;;
  esac
done
`
	if err := os.WriteFile(stub, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	var resolved *UserInputResponse
	_, err := NewAgyRunner(stub).Run(ctx, Request{
		Runtime:     RuntimeAgy,
		Workspace:   ws,
		Environment: []string{"HOME=" + home},
		Prompt:      "turn ends before answer",
		UserInputHandler: func(ctx context.Context, _ UserInputRequest) (UserInputResponse, error) {
			<-ctx.Done()
			return UserInputResponse{}, ctx.Err()
		},
	}, func(e Event) {
		if e.Kind == KindUserInputResolved {
			resolved = e.UserInputResponse
		}
	})
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if resolved == nil || !resolved.Closed || resolved.Cancelled {
		t.Fatalf("expected closed resolution on turn end, got %+v", resolved)
	}
}

func TestACPElicitationOrderingErrorsAndSecrets(t *testing.T) {
	// Numeric order for q1, q10, q2 when serialized alphabetically by Go servers.
	form, err := parseACPElicitationForm(acpElicitationParams{
		Mode: "form",
		RequestedSchema: json.RawMessage(`{
			"type":"object",
			"properties":{
				"q1":{"type":"string","title":"First?","oneOf":[{"const":"1","title":"A"}]},
				"q10":{"type":"string","title":"Tenth?","oneOf":[{"const":"1","title":"J"}]},
				"q2":{"type":"string","title":"Second?","oneOf":[{"const":"1","title":"B"}]}
			}
		}`),
	}, "req-1")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	gotIDs := []string{form.request.Questions[0].ID, form.request.Questions[1].ID, form.request.Questions[2].ID}
	if !reflect.DeepEqual(gotIDs, []string{"q1", "q2", "q10"}) {
		t.Fatalf("expected numeric order [q1 q2 q10], got %v", gotIDs)
	}

	// Unsupported mode ("url") and unsupported harness ("dsh") return JSON-RPC error.
	var out strings.Builder
	c := acpClient{launch: NewAgyRunner("").launch, encoder: json.NewEncoder(&out), now: time.Now}
	c.handleElicitation(t.Context(), acpEnvelope{
		ID:     json.RawMessage(`"9"`),
		Method: "elicitation/create",
		Params: json.RawMessage(`{"mode":"url","url":"https://example.com"}`),
	}, Request{}, "", func(Event) {})
	if !strings.Contains(out.String(), `"code":-32601`) {
		t.Fatalf("expected -32601 for url mode, got %s", out.String())
	}

	out.Reset()
	dsh := acpClient{launch: NewDshRunner("").launch, encoder: json.NewEncoder(&out), now: time.Now}
	dsh.handleElicitation(t.Context(), acpEnvelope{
		ID:     json.RawMessage(`"10"`),
		Method: "elicitation/create",
		Params: json.RawMessage(`{"mode":"form","requestedSchema":{"type":"object","properties":{"q1":{"type":"string","title":"Name?"}}}}`),
	}, Request{}, "", func(Event) {})
	if !strings.Contains(out.String(), `"code":-32601`) {
		t.Fatalf("expected -32601 for dsh, got %s", out.String())
	}

	// Password fields are delivered to the server but scrubbed from the resolved event.
	out.Reset()
	turnCtx, turnCancel := context.WithCancel(t.Context())
	defer turnCancel()
	secretClient := acpClient{
		launch:     NewAgyRunner("").launch,
		encoder:    json.NewEncoder(&out),
		now:        time.Now,
		turnCtx:    turnCtx,
		turnCancel: turnCancel,
	}
	var resolved *UserInputResponse
	secretClient.handleElicitation(t.Context(), acpEnvelope{
		ID:     json.RawMessage(`"11"`),
		Method: "elicitation/create",
		Params: json.RawMessage(`{"mode":"form","requestedSchema":{"type":"object","properties":{"token":{"type":"string","title":"API Token?","format":"password"}}}}`),
	}, Request{
		UserInputHandler: func(context.Context, UserInputRequest) (UserInputResponse, error) {
			return UserInputResponse{Answers: map[string]string{"token": "top-secret"}}, nil
		},
	}, "", func(e Event) {
		if e.Kind == KindUserInputResolved {
			resolved = e.UserInputResponse
		}
	})
	secretClient.elicitationWG.Wait()
	if !strings.Contains(out.String(), `"token":"top-secret"`) {
		t.Fatalf("secret answer not delivered: %s", out.String())
	}
	if resolved == nil || len(resolved.Answers) != 0 {
		t.Fatalf("secret answer leaked into transcript: %+v", resolved)
	}
}

func TestLiveAgyElicitation(t *testing.T) {
	if os.Getenv("ONECATCH_LIVE") != "1" {
		t.Skip("set ONECATCH_LIVE=1 to spend model quota")
	}
	runner := NewAgyRunner("")
	if !runner.Available() {
		t.Skip("agy binary not available")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	var sawRequest, sawResolved bool
	var asked UserInputRequest
	result, err := runner.Run(ctx, Request{
		Runtime:   RuntimeAgy,
		Workspace: t.TempDir(),
		Sandbox:   SandboxWorkspaceWrite,
		Ephemeral: true,
		Prompt:    "Immediately call ask_question with 2 questions: Q1 single-select 'Pick a color?' with options ['(Recommended) Red', 'Blue']; Q2 multi-select 'Pick fruits?' with options ['Apple', 'Banana', 'Pear']. After receiving the answers, reply with the exact answers you received.",
		UserInputHandler: func(ctx context.Context, input UserInputRequest) (UserInputResponse, error) {
			asked = input
			answers := map[string]string{}
			for _, q := range input.Questions {
				if q.MultiSelect && len(q.Options) >= 3 {
					answers[q.ID] = q.Options[0].Label + "\n" + q.Options[2].Label + "\nMango"
				} else if len(q.Options) >= 2 {
					answers[q.ID] = q.Options[1].Label
				} else {
					answers[q.ID] = "custom"
				}
			}
			return UserInputResponse{Answers: answers}, nil
		},
	}, func(e Event) {
		switch e.Kind {
		case KindUserInputRequest:
			sawRequest = true
		case KindUserInputResolved:
			sawResolved = true
		}
	})
	if err != nil {
		t.Fatalf("live agy run failed: %v", err)
	}
	if !sawRequest || !sawResolved {
		t.Fatalf("expected elicitation card lifecycle: request=%v resolved=%v, final=%q", sawRequest, sawResolved, result.FinalMessage)
	}
	if len(asked.Questions) != 2 || asked.Questions[0].MultiSelect || !asked.Questions[1].MultiSelect {
		t.Fatalf("unexpected asked questions: %+v", asked.Questions)
	}
	if !result.Succeeded || !strings.Contains(result.FinalMessage, "Blue") || !strings.Contains(result.FinalMessage, "Apple") || !strings.Contains(result.FinalMessage, "Pear") || !strings.Contains(result.FinalMessage, "Mango") {
		t.Fatalf("unexpected final message: %+v", result)
	}
}
