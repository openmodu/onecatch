package agentrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/openmodu/onecatch/internal/platform/processexec"
)

// The Agent Client Protocol is a JSON-RPC 2.0 conversation over stdio in which
// the client drives the agent through `initialize` -> `session/new` ->
// `session/prompt`, and the agent streams `session/update` notifications back
// until the prompt response arrives.
//
// Unlike the per-runtime JSONL parsers, nothing here is harness-specific: an
// adapter supplies only the command to launch and how its flags express model,
// effort, and sandbox. Grok Build is the first ACP harness OneCatch drives;
// others plug in by filling out an [acpLaunch].
const (
	acpProtocolVersion = 1

	acpIDInitialize  = 1
	acpIDSession     = 2
	acpIDPrompt      = 3
	acpIDFirstOption = 4
)

// acpLaunch is everything the shared client needs to drive one harness. The
// adapter owns the command line; the client owns the protocol.
type acpLaunch struct {
	// An inspector consumes the configured session response instead of sending a prompt.
	inspect func(json.RawMessage) error
	// runtime and displayName identify the harness in events and errors.
	runtime     Runtime
	displayName string
	// binary is the executable to run.
	binary       string
	resumeMethod string // Defaults to session/load.
	// Some agents ask before leaving their sandbox. Only an explicit
	// approval or a full-access run may authorize that escalation.
	requireApproval bool
	// supportsUserInput enables ACP form elicitation (`elicitation/create`)
	// when the host supplies a UserInputHandler.
	supportsUserInput bool
	// contextWindow resolves the model's window from the initialize result.
	// Standard usage_update notifications may supply it later.
	contextWindow func(initializeResult json.RawMessage, model string) int
	// command builds the whole invocation for one request.
	//
	// It returns the complete argument vector rather than a suffix appended to
	// a fixed prefix: a harness whose subcommand takes no options needs its
	// model and effort flags placed before that subcommand, which a suffix
	// cannot express. It returns an error when the request asks for something
	// the harness cannot express, so a run fails before it starts rather than
	// silently dropping the constraint.
	command func(req Request) (acpCommand, error)
}

// acpCommand is one harness invocation.
type acpCommand struct {
	options []acpOption
	// args is the complete argument vector, subcommands included.
	args []string
	// environment is applied over the request's environment. Some harnesses
	// only expose a setting — a sandbox profile, for instance — as a variable
	// rather than as a flag on the subcommand being launched.
	environment []string
}

type acpOption struct{ id, value string }

func (cmd *acpCommand) setOption(id, value string) {
	if value != "" {
		cmd.options = append(cmd.options, acpOption{id, value})
	}
}

// acpClient holds the state of one ACP conversation.
type acpClient struct {
	launch  acpLaunch
	now     nowFunc
	encoder *json.Encoder
	remote  *acpRemoteBridge
	// writeMu guards stdin: notifications are answered from the read loop, but
	// a permission response may be written while a prompt request is in flight.
	writeMu sync.Mutex

	sessionID           string
	finalMessage        string
	messageStreamSeq    int
	messageStreamOpen   bool
	messageSegment      strings.Builder
	reasoningStreamSeq  int
	reasoningStreamOpen bool
	usage               Usage
	context             ContextUsage
	usageSeen           bool
	succeeded           bool
	completed           bool

	// Dsh sends only a toolCallId when requesting permission.
	tools       map[string]acpTool
	toolChanges map[string][]FileChange

	// The host cancels runCtx on interruption. turnCtx also closes during
	// normal elicitation cleanup, before we process the prompt response.
	runCtx          context.Context
	turnCtx         context.Context
	turnCancel      context.CancelFunc
	elicitationWG   sync.WaitGroup
	pendingFailures []Event
}

// acpEnvelope is one JSON-RPC frame in either direction.
type acpEnvelope struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

// acpUpdate is the payload of a session/update notification. Only the fields
// OneCatch renders are modelled; the rest survives in the event's Raw line.
type acpUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	Used          int    `json:"used"`
	Size          int    `json:"size"`
	// Content is left raw because ACP spells it two ways: a single content
	// block on message and thought chunks, and an array of tool-call content
	// on tool calls. A typed field for one shape fails the whole update on
	// the other, which would drop every tool call Grok reports.
	Content    json.RawMessage `json:"content,omitempty"`
	ToolCallID string          `json:"toolCallId,omitempty"`
	Title      string          `json:"title,omitempty"`
	Kind       string          `json:"kind,omitempty"`
	Status     string          `json:"status,omitempty"`
	RawInput   json.RawMessage `json:"rawInput,omitempty"`
	RawOutput  json.RawMessage `json:"rawOutput,omitempty"`
	Locations  []acpLocation   `json:"locations,omitempty"`
	Entries    []acpPlanEntry  `json:"entries,omitempty"`
	// StopReason and AgentResult appear on the harness's turn-completion
	// update. Grok spells them snake_case on its proprietary notification.
	StopReason  string `json:"stop_reason,omitempty"`
	AgentResult string `json:"agent_result,omitempty"`
	Message     string `json:"message,omitempty"`
}

type acpLocation struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
}

type acpPlanEntry struct {
	Content  string `json:"content"`
	Status   string `json:"status,omitempty"`
	Priority string `json:"priority,omitempty"`
}

type acpTool struct {
	ToolCallID string          `json:"toolCallId"`
	Title      string          `json:"title"`
	Kind       string          `json:"kind"`
	RawInput   json.RawMessage `json:"rawInput"`
	Locations  []acpLocation   `json:"locations,omitempty"`
	Output     string          `json:"-"`
}

// acpPermissionOption is one choice the agent offers for a blocked tool call.
type acpPermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

// runACPSession drives one prompt to completion over ACP.
func runACPSession(ctx context.Context, launch acpLaunch, req Request, sink Sink, now nowFunc) (Result, error) {
	if now == nil {
		now = time.Now
	}
	if sink == nil {
		sink = func(Event) {}
	}
	var sinkMu sync.Mutex
	rawSink := sink
	sink = func(e Event) {
		sinkMu.Lock()
		defer sinkMu.Unlock()
		rawSink(e)
	}
	command, err := launch.command(req)
	if err != nil {
		return Result{}, err
	}

	var remote *acpRemoteBridge
	if req.Remote != nil {
		req, err = prepareRemoteRequest(req)
		if err != nil {
			return Result{}, err
		}
		remote, err = newACPRemoteBridge(ctx, *req.Remote, req.Sandbox)
		if err != nil {
			return Result{}, fmt.Errorf("open %s remote workspace: %w", launch.displayName, err)
		}
		defer remote.Close()
	}

	if launch.runtime == RuntimeDsh && len(req.LocalImages) > 0 {
		patch, err := dshImagePatch(command.options)
		if err != nil {
			return Result{}, err
		}
		if patch != "" {
			defer os.Remove(patch)
			command.args = append(command.args, "--patch", patch)
		}
	}
	cmd := processexec.CommandContext(ctx, launch.binary, command.args...)
	cmd.Dir = req.Workspace
	cmd.Env = req.Environment
	if len(command.environment) > 0 {
		cmd.Env = append([]string{}, cmd.Environ()...)
	}
	for _, entry := range command.environment {
		key, value, found := strings.Cut(entry, "=")
		if !found {
			continue
		}
		cmd.Env = setEnvironmentValue(cmd.Env, key, value)
	}
	if req.InterruptGrace > 0 {
		cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
		cmd.WaitDelay = req.InterruptGrace
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return Result{}, fmt.Errorf("%s stdin: %w", launch.displayName, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, fmt.Errorf("%s stdout: %w", launch.displayName, err)
	}
	var stderr lineCapture
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("start %s: %w", launch.displayName, err)
	}
	defer stopACPServer(cmd, stdin)

	turnCtx, turnCancel := context.WithCancel(ctx)
	client := &acpClient{
		launch:     launch,
		now:        now,
		encoder:    json.NewEncoder(stdin),
		remote:     remote,
		tools:      make(map[string]acpTool),
		runCtx:     ctx,
		turnCtx:    turnCtx,
		turnCancel: turnCancel,
	}
	defer client.closePendingElicitations()
	defer client.flushPendingFailures(false, sink)
	cancelDone := make(chan struct{})
	defer close(cancelDone)
	go func() {
		select {
		case <-ctx.Done():
			client.sendCancel()
		case <-cancelDone:
		}
	}()
	capabilities := map[string]any{
		"fs":       map[string]bool{"readTextFile": false, "writeTextFile": false},
		"terminal": false,
	}
	if remote != nil {
		capabilities = remote.capabilities()
	}
	if launch.supportsUserInput && req.UserInputHandler != nil {
		capabilities["elicitation"] = map[string]any{"form": map[string]any{}}
	}
	if err := client.send(map[string]any{
		"jsonrpc": "2.0", "id": acpIDInitialize, "method": "initialize",
		"params": map[string]any{
			"protocolVersion": acpProtocolVersion,
			"clientInfo":      map[string]string{"name": "onecatch", "title": "OneCatch", "version": "0.1.0"},
			// A local harness already runs inside its requested sandbox and must
			// not get a second, unsandboxed I/O path. For a remote run the bridge
			// is that sandbox boundary: its advertised operations are redirected
			// to the selected target and never touch the local harness workspace.
			"clientCapabilities": capabilities,
		},
	}); err != nil {
		return Result{}, fmt.Errorf("initialize %s: %w", launch.displayName, err)
	}

	sessionOpened := false
	var initCaps struct {
		AgentCapabilities struct{ PromptCapabilities struct{ Image bool } }
	}
	// Apply options serially. Changing the model can replace the effort menu.
	nextOption := 0
	advance := func(config json.RawMessage) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if nextOption < len(command.options) {
			opt := command.options[nextOption]
			if launch.runtime == RuntimeDsh && opt.id == "reasoning_effort" {
				opt.value = dshEffortValue(config, opt.value)
			}
			id := acpIDFirstOption + nextOption
			nextOption++
			return client.send(map[string]any{
				"jsonrpc": "2.0", "id": id, "method": "session/set_config_option",
				"params": map[string]string{"sessionId": client.sessionID, "configId": opt.id, "value": opt.value},
			})
		}
		sessionOpened = true
		prompt := req.Prompt
		paths := req.LocalImages
		if len(paths) > 0 && !initCaps.AgentCapabilities.PromptCapabilities.Image {
			if remote != nil {
				return fmt.Errorf("%s 未启用原生图片输入，远程工作区不能读取本地图片", launch.displayName)
			}
			prompt = imagePathPrompt(prompt, paths)
			paths = nil
			sink(Event{Kind: KindMessage, Text: launch.displayName + " 未启用 ACP 图片输入，已改为提供附件路径。模型可能无法查看图片。", At: now()})
		}
		if remote != nil {
			prompt = remote.prompt(prompt)
		}
		blocks, err := imagePromptBlocks(prompt, paths, "mimeType")
		if err != nil {
			return err
		}
		return client.send(map[string]any{
			"jsonrpc": "2.0", "id": acpIDPrompt, "method": "session/prompt",
			"params": map[string]any{
				"sessionId": client.sessionID,
				"prompt":    blocks,
			},
		})
	}
	scanner := newJSONLineScanner(stdout)
	// ACP can carry a full base64 image in a single notification.
	scanner.Buffer(make([]byte, 0, 64<<10), 32<<20)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		var envelope acpEnvelope
		if err := json.Unmarshal([]byte(line), &envelope); err != nil {
			// A non-JSON line is harness chatter, not protocol. Keep it as
			// reasoning rather than failing the run over it.
			sink(Event{Kind: KindReasoning, Text: strings.TrimSpace(line), Raw: line, At: now()})
			continue
		}
		// A frame with both a method and an id is a request *from* the agent.
		if envelope.Method != "" && len(envelope.ID) > 0 {
			client.handleRequest(ctx, envelope, req, line, sink)
			continue
		}
		if envelope.Method != "" {
			// session/load replays the saved transcript before acknowledging the
			// session. Those notifications belong to earlier turns; recording
			// them again makes every resumed Grok reply contain all prior prose
			// and tools. The current turn cannot emit until its prompt is sent,
			// which happens only after the session response below.
			if !sessionOpened {
				continue
			}
			client.handleNotification(envelope, line, sink)
			continue
		}
		id := acpResponseID(envelope.ID)
		if !sessionOpened && nextOption > 0 && id == acpIDFirstOption+nextOption-1 {
			if len(envelope.Error) > 0 {
				return client.result(), fmt.Errorf("configure %s %s: %s", launch.displayName, command.options[nextOption-1].id, acpErrorText(envelope.Error))
			}
			if launch.inspect != nil && nextOption == len(command.options) {
				return Result{}, launch.inspect(envelope.Result)
			}
			if err := advance(envelope.Result); err != nil {
				return client.result(), err
			}
			continue
		}
		switch id {
		case acpIDInitialize:
			_ = json.Unmarshal(envelope.Result, &initCaps)
			if len(envelope.Error) > 0 {
				return Result{}, fmt.Errorf("initialize %s: %s", launch.displayName, envelope.Error)
			}
			if launch.contextWindow != nil {
				client.context.Window = launch.contextWindow(envelope.Result, req.Model)
			}
			cwd := req.Workspace
			if remote != nil {
				cwd = remote.root
			}
			method, params := "session/new", map[string]any{"cwd": cwd, "mcpServers": []any{}}
			if req.ResumeSessionID != "" {
				method = launch.resumeMethod
				if method == "" {
					method = "session/load"
				}
				params["sessionId"] = req.ResumeSessionID
			}
			if err := client.send(map[string]any{"jsonrpc": "2.0", "id": acpIDSession, "method": method, "params": params}); err != nil {
				return Result{}, err
			}
		case acpIDSession:
			if sessionOpened || client.sessionID != "" {
				// A late duplicate response must never authorize a second prompt
				// or be mistaken for a pre-delivery rejection.
				continue
			}
			if len(envelope.Error) > 0 {
				if launch.runtime == RuntimeDsh && req.ResumeSessionID != "" && DshSessionBusy(string(envelope.Error)) {
					// A write conflict happens before session/prompt. Never fork
					// the user's history or send a prompt to another session.
					return Result{}, fmt.Errorf("%w: %s", ErrDshSessionBusy, req.ResumeSessionID)
				}
				return Result{}, fmt.Errorf("open %s session: %s", launch.displayName, envelope.Error)
			}
			var response struct {
				SessionID     string `json:"sessionId"`
				ConfigOptions []struct {
					ID           string          `json:"id"`
					CurrentValue json.RawMessage `json:"currentValue"`
				} `json:"configOptions"`
			}
			if err := json.Unmarshal(envelope.Result, &response); err != nil {
				return Result{}, fmt.Errorf("decode %s session: %w", launch.displayName, err)
			}
			// session/load replays an existing session and may answer without
			// echoing the id back; the requested one is still authoritative.
			if response.SessionID == "" {
				response.SessionID = req.ResumeSessionID
			}
			if response.SessionID == "" {
				return Result{}, fmt.Errorf("decode %s session: missing session id", launch.displayName)
			}
			if launch.runtime == RuntimeDsh && req.ResumeSessionID != "" && response.SessionID != req.ResumeSessionID {
				return Result{}, errors.New("DSH 返回了不同的会话，消息未发送")
			}
			// Re-selecting an unchanged model can reset its reasoning level
			// (dsh switches back to off). Keep the resumed selection intact.
			if req.ResumeSessionID != "" && len(command.options) > 0 && command.options[0].id == "model" {
				for _, option := range response.ConfigOptions {
					var current string
					if option.ID == "model" && json.Unmarshal(option.CurrentValue, &current) == nil && current == command.options[0].value {
						command.options = command.options[1:]
						break
					}
				}
			}
			client.writeMu.Lock()
			client.sessionID = response.SessionID
			client.writeMu.Unlock()
			if req.dshWorkspaceFile != "" {
				if err := updateDshProject(req.dshWorkspaceFile, req.Workspace, response.SessionID); err != nil {
					return client.result(), fmt.Errorf("attach dsh session to workspace: %w", err)
				}
			}
			sink(Event{Kind: KindStarted, Text: response.SessionID, Raw: line, At: now()})
			if launch.inspect != nil && nextOption == len(command.options) {
				return Result{}, launch.inspect(envelope.Result)
			}
			if err := advance(envelope.Result); err != nil {
				return client.result(), err
			}
		case acpIDPrompt:
			client.closePendingElicitations()
			if len(envelope.Error) > 0 {
				client.markCompleted()
				client.succeeded = false
				sink(Event{Kind: KindError, Text: acpErrorText(envelope.Error), Raw: line, At: now()})
				return client.result(), nil
			}
			var response struct {
				StopReason string          `json:"stopReason"`
				Meta       json.RawMessage `json:"_meta,omitempty"`
			}
			_ = json.Unmarshal(envelope.Result, &response)
			// Grok publishes the authoritative turn usage on the prompt
			// response, not on a standard session/update notification. Record it
			// before the result so both the terminal event and returned Result
			// carry the same totals.
			if launch.runtime != RuntimeAgy || !client.recordAgyUsage(line, sink) {
				client.recordUsage(response.Meta, line, sink)
			}
			client.finishTurn(response.StopReason, "", line, sink)
			return client.result(), ctx.Err()
		}
	}

	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return client.result(), fmt.Errorf("read %s: %w", launch.displayName, err)
	}
	if ctx.Err() != nil {
		return client.result(), ctx.Err()
	}
	if !sessionOpened {
		return client.result(), fmt.Errorf("%s ended before its session opened%s", launch.displayName, stderr.tail())
	}
	return client.result(), fmt.Errorf("%s ended before the turn completed%s", launch.displayName, stderr.tail())
}

func (c *acpClient) send(payload any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.encoder.Encode(payload)
}

func (c *acpClient) sendCancel() {
	c.writeMu.Lock()
	sessionID, completed := c.sessionID, c.completed
	if sessionID == "" || completed {
		c.writeMu.Unlock()
		return
	}
	_ = c.encoder.Encode(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/cancel",
		"params":  map[string]string{"sessionId": sessionID},
	})
	c.writeMu.Unlock()
}

// Synchronize the terminal transition with the cancellation writer.
func (c *acpClient) markCompleted() bool {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.completed {
		return false
	}
	c.completed = true
	return true
}

func (c *acpClient) hostInterrupted() bool {
	return c.runCtx != nil && c.runCtx.Err() == context.Canceled
}

func (c *acpClient) flushPendingFailures(interrupted bool, sink Sink) {
	for _, e := range c.pendingFailures {
		if interrupted {
			e.Failed = false
			if e.Kind == KindToolResult {
				e.Text = "已中断"
			}
		}
		sink(e)
	}
	c.pendingFailures = nil
}

// handleNotification translates one agent-initiated notification. Methods
// outside the protocol — the `_`-prefixed vendor extensions harnesses layer on
// top — are ignored rather than surfaced, since the standard session/update
// already carries the same content.
func (c *acpClient) handleNotification(envelope acpEnvelope, line string, sink Sink) {
	if envelope.Method != "session/update" {
		return
	}
	var params struct {
		SessionID string          `json:"sessionId"`
		Update    acpUpdate       `json:"update"`
		Meta      json.RawMessage `json:"_meta,omitempty"`
	}
	if err := json.Unmarshal(envelope.Params, &params); err != nil {
		sink(Event{Kind: KindError, Text: fmt.Sprintf("decode %s update: %v", c.launch.displayName, err), Raw: line, At: c.now()})
		return
	}
	update := params.Update
	at := c.now()
	switch update.SessionUpdate {
	case "agent_message_chunk":
		c.closeReasoningStream(at, sink)
		if emitImageBlocks(update.Content, at, sink) {
			c.closeMessageStream(at, sink)
			line = ""
		}
		text := acpContentText(update)
		if text == "" {
			return
		}
		if !c.messageStreamOpen {
			c.messageStreamSeq++
			c.messageStreamOpen = true
			c.messageSegment.Reset()
		}
		c.messageSegment.WriteString(text)
		if strings.TrimSpace(c.messageSegment.String()) != "" {
			c.finalMessage = c.messageSegment.String()
		}
		sink(Event{Kind: KindMessage, Text: text, StreamID: c.messageStreamID(), Phase: StreamDelta, Raw: line, At: at})
	case "agent_thought_chunk":
		c.closeMessageStream(at, sink)
		text := acpContentText(update)
		if text == "" {
			return
		}
		if !c.reasoningStreamOpen {
			c.reasoningStreamSeq++
			c.reasoningStreamOpen = true
		}
		sink(Event{Kind: KindReasoning, Text: text, StreamID: c.reasoningStreamID(), Phase: StreamDelta, Raw: line, At: at})
	case "tool_call":
		c.closeMessageStream(at, sink)
		c.closeReasoningStream(at, sink)
		if emitImageBlocks(update.Content, at, sink) {
			line = ""
		}
		title := strings.TrimSpace(update.Title)
		if title == "" {
			title = update.Kind
		}
		tool := acpTool{
			ToolCallID: update.ToolCallID,
			Title:      title,
			Kind:       update.Kind,
			RawInput:   update.RawInput,
			Locations:  update.Locations,
			Output:     acpContentText(update),
		}
		if update.ToolCallID != "" {
			c.tools[update.ToolCallID] = tool
		}
		sink(Event{Kind: KindToolUse, Text: acpToolText(tool.Kind, tool.Title, tool.RawInput, tool.Locations), StreamID: c.streamID("tool-" + update.ToolCallID), Raw: line, At: at})
		c.emitFileChanges(update, line, at, sink)
	case "tool_call_update":
		if emitImageBlocks(update.Content, at, sink) {
			line = ""
		}
		tool, active := c.tools[update.ToolCallID]
		if t := strings.TrimSpace(update.Title); t != "" {
			tool.Title = t
		}
		if update.Kind != "" {
			tool.Kind = update.Kind
		}
		if len(bytes.TrimSpace(update.RawInput)) > 0 {
			tool.RawInput = update.RawInput
		}
		if len(update.Locations) > 0 {
			tool.Locations = update.Locations
		}
		if chunk := acpContentText(update); chunk != "" {
			tool.Output = acpMergeToolOutput(tool.Output, chunk)
		}
		if update.ToolCallID != "" {
			c.tools[update.ToolCallID] = tool
		}
		// Only a settled tool call is a result; in-progress updates are just
		// the same call moving along and would double every entry.
		if update.Status != "completed" && update.Status != "failed" {
			c.emitFileChanges(update, line, at, sink)
			return
		}
		resultText := strings.TrimSpace(tool.Output)
		if resultText == "" {
			resultText = acpRawOutputText(update.RawOutput)
		}
		// Agy marks in-flight tools failed without output on session/cancel.
		// Wait for the prompt acknowledgement before changing that verdict.
		if c.launch.runtime == RuntimeAgy && active && update.Status == "failed" && resultText == "" && c.hostInterrupted() {
			sink = func(e Event) { c.pendingFailures = append(c.pendingFailures, e) }
		}
		c.emitFileChanges(update, line, at, sink)
		delete(c.tools, update.ToolCallID)
		sink(Event{
			Kind:     KindToolResult,
			Text:     resultText,
			StreamID: c.streamID("tool-" + update.ToolCallID),
			Failed:   update.Status == "failed",
			Raw:      line, At: at,
		})
	case "usage_update":
		hasContext := update.Size > 0 && update.Used >= 0
		if hasContext {
			c.context = ContextUsage{Window: update.Size, Tokens: update.Used}
		}
		if c.launch.runtime == RuntimeAgy && c.recordAgyUsage(line, sink) {
			return
		}
		if hasContext {
			snapshot := c.context
			sink(Event{Kind: KindUsage, Context: &snapshot, Raw: line, At: at})
		}
	case "plan":
		c.closeMessageStream(at, sink)
		c.closeReasoningStream(at, sink)
		text := acpPlanText(update.Entries)
		if text == "" {
			text = acpRawText(envelope.Params)
		}
		if text != "" {
			sink(Event{Kind: KindReasoning, Text: text, Raw: line, At: at})
		}
	case "turn_completed":
		c.finishTurn(update.StopReason, update.AgentResult, line, sink)
	case "retry_state":
		c.closeMessageStream(at, sink)
		c.closeReasoningStream(at, sink)
		if update.Message != "" {
			sink(Event{Kind: KindError, Text: update.Message, Raw: line, At: at})
		}
	}
	c.recordUsage(params.Meta, line, sink)
}

func (c *acpClient) recordAgyUsage(line string, sink Sink) bool {
	usage, ok := AgyUsageFromRaw(line)
	if !ok {
		return false
	}
	// A turn can span many prompts. Keep the separate usage_update occupancy.
	c.usage, c.usageSeen = usage, true
	context := c.context
	sink(Event{Kind: KindUsage, Usage: &usage, Context: &context, Raw: line, At: c.now()})
	return true
}

func (c *acpClient) recordUsage(raw json.RawMessage, line string, sink Sink) {
	usage, ok := acpUsage(raw)
	if !ok {
		return
	}
	c.usage = usage
	c.usageSeen = true
	// Occupancy is the prompt behind this accounting — a cached prefix still
	// occupies the window — and it replaces rather than accumulates.
	c.context.Tokens = usage.InputTokens
	context := c.context
	sink(Event{Kind: KindUsage, Usage: &usage, Context: &context, Raw: line, At: c.now()})
}

// handleRequest answers a request the agent sent us. Every request must get a
// response or the agent blocks forever, so the default branch replies with a
// method-not-found error rather than dropping the frame.
func (c *acpClient) handleRequest(ctx context.Context, envelope acpEnvelope, req Request, line string, sink Sink) {
	if envelope.Method == "session/request_permission" {
		c.handlePermission(ctx, envelope, req, line, sink)
		return
	}
	if envelope.Method == "elicitation/create" {
		c.handleElicitation(ctx, envelope, req, line, sink)
		return
	}
	if c.remote != nil && c.remote.supports(envelope.Method) {
		// terminal/wait_for_exit is intentionally blocking. Dispatch remote
		// client requests away from the read loop so the agent can continue to
		// send notifications and independent requests while a command runs.
		go c.handleRemoteRequest(ctx, envelope)
		return
	}
	_ = c.send(map[string]any{
		"jsonrpc": "2.0", "id": json.RawMessage(envelope.ID),
		"error": map[string]any{"code": -32601, "message": "method not supported by OneCatch"},
	})
}

func (c *acpClient) handleRemoteRequest(ctx context.Context, envelope acpEnvelope) {
	result, rpcErr := c.remote.handle(ctx, envelope.Method, envelope.Params)
	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      json.RawMessage(envelope.ID),
	}
	if rpcErr != nil {
		payload["error"] = rpcErr
	} else {
		payload["result"] = result
	}
	_ = c.send(payload)
}

// handlePermission bridges the agent's blocking approval request to the host's
// permission handler, mapping ACP's option list onto OneCatch's allow/deny
// decision. Without a handler the run is non-interactive, so the request is
// resolved from the sandbox: a read-only run must never auto-approve.
func (c *acpClient) handlePermission(ctx context.Context, envelope acpEnvelope, req Request, line string, sink Sink) {
	var params struct {
		SessionID string                `json:"sessionId"`
		ToolCall  acpTool               `json:"toolCall"`
		Options   []acpPermissionOption `json:"options"`
	}
	if err := json.Unmarshal(envelope.Params, &params); err != nil {
		_ = c.send(map[string]any{
			"jsonrpc": "2.0", "id": json.RawMessage(envelope.ID),
			"error": map[string]any{"code": -32602, "message": "invalid permission request"},
		})
		return
	}

	if tool, ok := c.tools[params.ToolCall.ToolCallID]; ok {
		if params.ToolCall.Title == "" {
			params.ToolCall.Title = tool.Title
		}
		if params.ToolCall.Kind == "" {
			params.ToolCall.Kind = tool.Kind
		}
		if len(params.ToolCall.RawInput) == 0 {
			params.ToolCall.RawInput = tool.RawInput
		}
	}
	allowOnce := acpOptionID(params.Options, "allow_once", "allow_always")
	allowAlways := acpOptionID(params.Options, "allow_always")
	rejectOnce := acpOptionID(params.Options, "reject_once", "reject_always")

	rawID := strings.Trim(string(envelope.ID), `"`)
	requestID := fmt.Sprintf("%s-%s", c.launch.runtime, rawID)
	if stepID := strings.TrimSpace(req.StepRunID); stepID != "" {
		requestID = fmt.Sprintf("%s-%s-%s", c.launch.runtime, stepID, rawID)
	}

	request := PermissionRequest{
		ID:          requestID,
		ToolUseID:   params.ToolCall.ToolCallID,
		ToolName:    params.ToolCall.Title,
		Title:       params.ToolCall.Title,
		DisplayName: params.ToolCall.Title,
		Description: params.ToolCall.Kind,
		// ACP offers no rule payload to persist, so "always allow" can only be
		// offered when the agent itself listed that option — and what it then
		// remembers, and for how long, is the agent's business, not ours.
		SuppressAlwaysAllow: allowAlways == "",
	}
	if len(params.ToolCall.RawInput) > 0 {
		_ = json.Unmarshal(params.ToolCall.RawInput, &request.Input)
	}

	decision := PermissionDecision{Behavior: "deny", Message: "Permission denied"}
	if req.PermissionHandler != nil {
		at := c.now()
		c.closeMessageStream(at, sink)
		c.closeReasoningStream(at, sink)
		sink(Event{Kind: KindPermissionRequest, Text: request.Title, Permission: &request, Raw: line, At: at})
		if resolved, err := req.PermissionHandler(ctx, request); err == nil {
			decision = resolved
		}
	} else if req.Sandbox == SandboxFull || (req.Sandbox != SandboxReadOnly && !c.launch.requireApproval) {
		decision = PermissionDecision{Behavior: "allow", DecisionClassification: "auto_workspace"}
	}

	optionID := rejectOnce
	if decision.Behavior == "allow" {
		optionID = allowOnce
		if decision.DecisionClassification == "user_permanent" && allowAlways != "" {
			optionID = allowAlways
		}
	}
	if optionID == "" {
		// The agent offered nothing matching the decision; cancelling is the
		// only honest answer and leaves the tool call unexecuted.
		_ = c.send(map[string]any{
			"jsonrpc": "2.0", "id": json.RawMessage(envelope.ID),
			"result": map[string]any{"outcome": map[string]any{"outcome": "cancelled"}},
		})
		return
	}
	if req.PermissionHandler != nil {
		sink(Event{
			Kind: KindPermissionResolved, Text: request.Title, Permission: &request,
			PermissionDecision: decision.Behavior, Raw: line, At: c.now(),
		})
	}
	_ = c.send(map[string]any{
		"jsonrpc": "2.0", "id": json.RawMessage(envelope.ID),
		"result": map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": optionID}},
	})
}

// finishTurn records the terminal outcome once. The turn can be announced both
// by a turn_completed update and by the prompt response, and the first one wins
// so a later, less specific stop reason cannot overwrite it.
func (c *acpClient) finishTurn(stopReason, agentResult, line string, sink Sink) {
	if !c.markCompleted() {
		return
	}
	interrupted := stopReason == "cancelled" && c.hostInterrupted()
	c.flushPendingFailures(interrupted, sink)
	at := c.now()
	c.closeReasoningStream(at, sink)
	c.closeMessageStream(at, sink)
	if interrupted {
		// Like EOF after cancellation, leave the step interrupted. The
		// workflow owns the pause and any subsequent resume.
		return
	}
	// "end_turn" is ACP's clean finish; "cancelled", "refusal", "error", and
	// "max_tokens" all mean the agent stopped short of doing the work.
	c.succeeded = stopReason == "end_turn" || stopReason == ""
	if agentResult != "" && c.finalMessage == "" {
		c.finalMessage = agentResult
	}
	if !c.succeeded {
		text := agentResult
		if text == "" {
			text = fmt.Sprintf("%s stopped: %s", c.launch.displayName, stopReason)
		}
		sink(Event{Kind: KindError, Text: text, Raw: line, At: at})
	}
	event := Event{Kind: KindResult, Text: c.finalMessage, Failed: !c.succeeded, Raw: line, At: at}
	if c.usageSeen {
		usage := c.usage
		event.Usage = &usage
	}
	sink(event)
}

func (c *acpClient) result() Result {
	return Result{
		FinalMessage: strings.TrimSpace(c.finalMessage),
		Usage:        c.usage,
		Context:      c.context,
		SessionID:    c.sessionID,
		Succeeded:    c.succeeded,
	}
}

func (c *acpClient) streamID(suffix string) string {
	return string(c.launch.runtime) + "-" + suffix
}

func (c *acpClient) messageStreamID() string {
	return fmt.Sprintf("%s-message-%d", c.launch.runtime, c.messageStreamSeq)
}

func (c *acpClient) reasoningStreamID() string {
	return fmt.Sprintf("%s-reasoning-%d", c.launch.runtime, c.reasoningStreamSeq)
}

func (c *acpClient) closeMessageStream(at time.Time, sink Sink) {
	if !c.messageStreamOpen {
		return
	}
	c.messageStreamOpen = false
	c.messageSegment.Reset()
	sink(Event{Kind: KindMessage, StreamID: c.messageStreamID(), Phase: StreamEnd, At: at})
}

func (c *acpClient) closeReasoningStream(at time.Time, sink Sink) {
	if !c.reasoningStreamOpen {
		return
	}
	c.reasoningStreamOpen = false
	sink(Event{Kind: KindReasoning, StreamID: c.reasoningStreamID(), Phase: StreamEnd, At: at})
}

// acpOptionID returns the id of the first offered option whose kind matches one
// of kinds, in the order given, so a caller can express a preference and a
// fallback in one call.
func acpOptionID(options []acpPermissionOption, kinds ...string) string {
	for _, kind := range kinds {
		for _, option := range options {
			if option.Kind == kind {
				return option.OptionID
			}
		}
	}
	return ""
}

// acpContentText flattens an update's content into plain text, accepting both
// a lone content block and an array of them, and unwrapping the ToolCallContent
// envelope that nests the real block under its own `content` key.
func acpContentText(update acpUpdate) string {
	return acpBlockText(update.Content)
}

func acpBlockText(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return ""
	}
	if trimmed[0] == '[' {
		var blocks []json.RawMessage
		if err := json.Unmarshal(trimmed, &blocks); err != nil {
			return ""
		}
		var text strings.Builder
		for _, block := range blocks {
			text.WriteString(acpBlockText(block))
		}
		return text.String()
	}
	var block struct {
		Text    string          `json:"text"`
		Content json.RawMessage `json:"content,omitempty"`
	}
	if err := json.Unmarshal(trimmed, &block); err != nil {
		return ""
	}
	if block.Text != "" {
		return block.Text
	}
	return acpBlockText(block.Content)
}

func acpToolName(kind, title string, input map[string]any) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "read":
		return "Read"
	case "edit", "delete", "move":
		return "Edit"
	case "search":
		return "Search"
	case "execute":
		return "Bash"
	case "fetch":
		return "Fetch"
	case "think", "switch_mode", "other":
		return "Tool"
	}
	for _, key := range []string{"command", "cmd", "script", "CommandLine"} {
		if value, ok := input[key].(string); ok && strings.TrimSpace(value) != "" {
			return "Bash"
		}
	}
	lower := strings.ToLower(strings.TrimSpace(title))
	switch {
	case strings.HasPrefix(lower, "read "):
		return "Read"
	case strings.HasPrefix(lower, "write ") || strings.HasPrefix(lower, "edit "):
		return "Edit"
	case strings.HasPrefix(lower, "search "):
		return "Search"
	default:
		return "Tool"
	}
}

func acpToolText(kind, title string, rawInput json.RawMessage, locations []acpLocation) string {
	title = strings.TrimSpace(title)
	var input map[string]any
	if len(bytes.TrimSpace(rawInput)) > 0 {
		_ = json.Unmarshal(rawInput, &input)
	}
	toolName := acpToolName(kind, title, input)
	args := make(map[string]any, len(input)+2)
	for k, v := range input {
		if s, ok := v.(string); ok && len(s) > 4096 {
			v = s[:4096] + "…"
		}
		args[k] = v
	}
	if _, ok := args["command"]; !ok {
		if cmd, ok := args["CommandLine"].(string); ok && strings.TrimSpace(cmd) != "" {
			args["command"] = cmd
			delete(args, "CommandLine")
		}
	}
	if _, ok := args["path"]; !ok {
		if p, ok := args["Path"].(string); ok && strings.TrimSpace(p) != "" {
			args["path"] = p
			delete(args, "Path")
		} else if len(locations) > 0 && strings.TrimSpace(locations[0].Path) != "" {
			args["path"] = strings.TrimSpace(locations[0].Path)
		}
	}
	cleanTitle := title
	if (toolName == "Read" || toolName == "Edit") && strings.HasPrefix(cleanTitle, "File ") {
		rest := strings.TrimSpace(strings.TrimPrefix(cleanTitle, "File "))
		if rest != "" {
			cleanTitle = rest
			if _, ok := args["path"]; !ok {
				args["path"] = rest
			}
		}
	}
	if _, ok := args["description"]; !ok && cleanTitle != "" && !strings.EqualFold(cleanTitle, kind) && !strings.EqualFold(cleanTitle, toolName) {
		pathVal, _ := args["path"].(string)
		cmdVal, _ := args["command"].(string)
		if cleanTitle != pathVal && cleanTitle != cmdVal {
			args["description"] = cleanTitle
		}
	}
	if len(args) == 0 {
		if cleanTitle == "" {
			return toolName
		}
		args["description"] = cleanTitle
	}
	encoded, err := json.Marshal(args)
	if err != nil {
		if cleanTitle != "" {
			return cleanTitle
		}
		return toolName
	}
	return toolName + " " + string(encoded)
}

func acpMergeToolOutput(existing, chunk string) string {
	if chunk == "" {
		return existing
	}
	if existing == "" || strings.HasPrefix(chunk, existing) {
		return chunk
	}
	if strings.HasSuffix(existing, chunk) {
		return existing
	}
	return existing + "\n" + chunk
}

func acpRawOutputText(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" || string(trimmed) == "{}" || string(trimmed) == "[]" {
		return ""
	}
	var str string
	if json.Unmarshal(trimmed, &str) == nil {
		return strings.TrimSpace(str)
	}
	var obj map[string]any
	if json.Unmarshal(trimmed, &obj) == nil {
		var parts []string
		for _, key := range []string{"output", "stdout", "stderr", "result", "content", "text", "error", "message"} {
			if value, ok := obj[key].(string); ok && strings.TrimSpace(value) != "" {
				parts = append(parts, strings.TrimSpace(value))
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
		pretty, err := json.MarshalIndent(obj, "", "  ")
		if err == nil {
			return string(pretty)
		}
	}
	return string(trimmed)
}

func acpPlanText(entries []acpPlanEntry) string {
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	for _, entry := range entries {
		content := strings.TrimSpace(entry.Content)
		if content == "" {
			continue
		}
		mark := "[ ]"
		switch strings.ToLower(strings.TrimSpace(entry.Status)) {
		case "completed", "done", "complete", "finished":
			mark = "[x]"
		case "in_progress", "in-progress", "running", "active":
			mark = "[~]"
		case "failed", "error":
			mark = "[!]"
		case "skipped", "cancelled", "canceled":
			mark = "[-]"
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("- ")
		b.WriteString(mark)
		b.WriteByte(' ')
		b.WriteString(content)
	}
	return b.String()
}

func acpRawText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func acpErrorText(raw json.RawMessage) string {
	var failure struct {
		Message string `json:"message"`
		Data    struct {
			Message string `json:"message"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &failure); err != nil {
		return strings.TrimSpace(string(raw))
	}
	if failure.Data.Message != "" {
		return failure.Data.Message
	}
	if failure.Message != "" {
		return failure.Message
	}
	return strings.TrimSpace(string(raw))
}

// acpUsage reads token accounting out of an ACP `_meta` object. ACP itself does
// not standardize usage, so this accepts the field spellings harnesses actually
// use. Grok nests its final counters under `usage`; accepting direct counters as
// a fallback keeps the parser compatible with harness notifications too.
func acpUsage(raw json.RawMessage) (Usage, bool) {
	if len(raw) == 0 {
		return Usage{}, false
	}
	var container struct {
		Usage json.RawMessage `json:"usage"`
	}
	if err := json.Unmarshal(raw, &container); err != nil {
		return Usage{}, false
	}
	counters := raw
	if len(container.Usage) > 0 && string(container.Usage) != "null" {
		counters = container.Usage
	}
	var fields struct {
		InputTokens              int `json:"inputTokens"`
		PromptTokens             int `json:"promptTokens"`
		OutputTokens             int `json:"outputTokens"`
		CompletionTokens         int `json:"completionTokens"`
		CachedInputTokens        int `json:"cachedInputTokens"`
		CachedReadTokens         int `json:"cachedReadTokens"`
		CacheReadTokens          int `json:"cacheReadTokens"`
		CacheReadInputTokens     int `json:"cacheReadInputTokens"`
		CacheCreationTokens      int `json:"cacheCreationTokens"`
		CacheCreationInputTokens int `json:"cacheCreationInputTokens"`
		ReasoningTokens          int `json:"reasoningTokens"`
		ReasoningOutputTokens    int `json:"reasoningOutputTokens"`
	}
	if err := json.Unmarshal(counters, &fields); err != nil {
		return Usage{}, false
	}
	usage := Usage{
		InputTokens:       firstNonZero(fields.InputTokens, fields.PromptTokens),
		OutputTokens:      firstNonZero(fields.OutputTokens, fields.CompletionTokens),
		CachedInputTokens: firstNonZero(fields.CachedInputTokens, fields.CachedReadTokens, fields.CacheReadTokens, fields.CacheReadInputTokens),
		CacheCreationInputTokens: firstNonZero(
			fields.CacheCreationTokens, fields.CacheCreationInputTokens,
		),
		ReasoningOutputTokens: firstNonZero(fields.ReasoningTokens, fields.ReasoningOutputTokens),
	}
	if usage == (Usage{}) {
		return Usage{}, false
	}
	return usage, true
}

func firstNonZero(values ...int) int {
	for _, value := range values {
		if value != 0 {
			return value
		}
	}
	return 0
}

func acpResponseID(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	var id int
	if err := json.Unmarshal(raw, &id); err != nil {
		return 0
	}
	return id
}

// stopACPServer closes stdin so the agent can exit on its own, then kills it if
// it lingers. It mirrors the Codex app-server shutdown for the same reason: an
// ACP server that never sees EOF keeps its session resident.
func stopACPServer(cmd *exec.Cmd, stdin io.Closer) {
	_ = stdin.Close()
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
	}
}
