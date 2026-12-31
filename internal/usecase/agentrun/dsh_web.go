package agentrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/openmodu/onecatch/pkg/localfile"
)

// Web and ACP are alternative owners of the same Dsh session log. Bind
// authorization to a single local listener and never follow redirects.
type dshWeb struct {
	Origin string
	Cookie string
}

var dshHTTP = &http.Client{
	Transport:     &http.Transport{DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext, IdleConnTimeout: 30 * time.Second},
	Timeout:       12 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func dshWebFile(home string) string { return filepath.Join(home, ".onecatch", "dsh-web.json") }

func dshLocalURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("请使用 DSH Web 启动时输出的本机链接（127.0.0.1 或 [::1]）")
	}
	return u, nil
}

// ConnectDshWeb exchanges a launch URL once. Never persist the launch token,
// include it in errors, or pass Web credentials to a child process.
func ConnectDshWeb(ctx context.Context, link string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	u, err := dshLocalURL(link)
	if err != nil {
		return err
	}
	if u.Query().Get("token") == "" {
		return errors.New("请复制 DSH Web 启动时包含 token 的完整链接")
	}
	web := dshWeb{Origin: u.Scheme + "://" + u.Host}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, web.Origin+"/?token="+url.QueryEscape(u.Query().Get("token")), nil)
	if err != nil {
		return errors.New("DSH Web 启动链接无效")
	}
	resp, err := dshHTTP.Do(req)
	if err != nil {
		return errors.New("无法连接本机 DSH Web")
	}
	defer resp.Body.Close()
	for _, c := range resp.Cookies() {
		if strings.HasPrefix(c.Name, "dsh-auth-") && c.Value != "" {
			web.Cookie = c.Name + "=" + c.Value
		}
	}
	if web.Cookie == "" {
		return errors.New("DSH Web 授权失败，请使用当前进程的启动链接")
	}
	if err := web.probe(ctx); err != nil {
		return err
	}
	return localfile.WriteJSONAtomic(dshWebFile(home), web)
}

func DisconnectDshWeb() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	err = os.Remove(dshWebFile(home))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func localDshWeb(ctx context.Context, req Request) (*dshWeb, error) {
	if req.Ephemeral || req.Remote != nil || req.SkipProjectRegistration || req.Workspace == "" {
		return nil, nil
	}
	home := usageHome(req.Environment)
	if !filepath.IsAbs(home) {
		return nil, nil
	}
	web, err := savedDshWeb(home)
	if err != nil || web == nil {
		return nil, err
	}
	// Only a refused connection before any mutation is an offline signal.
	if err = web.probe(ctx); errors.Is(err, syscall.ECONNREFUSED) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return web, nil
}

func savedDshWeb(home string) (*dshWeb, error) {
	var web dshWeb
	raw, err := os.ReadFile(dshWebFile(home))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(raw, &web) != nil || web.Cookie == "" {
		return nil, errors.New("DSH Web 配置无效，请重新连接")
	}
	u, err := dshLocalURL(web.Origin)
	if err != nil || u.RawQuery != "" {
		return nil, errors.New("DSH Web 本机地址无效")
	}
	return &web, nil
}

// DshWebStatus checks the saved authorization without acquiring a session.
func DshWebStatus(ctx context.Context) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	web, err := savedDshWeb(home)
	if err != nil {
		return "", err
	}
	if web == nil {
		return "未授权，当前使用 ACP", nil
	}
	if err := web.probe(ctx); errors.Is(err, syscall.ECONNREFUSED) {
		return "已保存授权，Web 离线，当前使用 ACP", nil
	} else if err != nil {
		return "", err
	}
	return "已连接 " + web.Origin + "，当前使用 Web", nil
}

func (w *dshWeb) probe(ctx context.Context) error {
	var catalog struct{ Options []struct{ Value string } }
	err := w.call(ctx, "permissionPresets/catalog", nil, &catalog)
	// A connection pooled before DSH stopped can return EOF on reuse.
	// Retry only this read-only probe, never a session mutation.
	if errors.Is(err, io.EOF) && ctx.Err() == nil {
		err = w.call(ctx, "permissionPresets/catalog", nil, &catalog)
	}
	if err != nil {
		return err
	}
	if len(catalog.Options) == 0 {
		return errors.New("DSH Web 未提供权限配置")
	}
	return nil
}

type dshArgs map[string]any

func (w *dshWeb) call(ctx context.Context, method string, input dshArgs, out any) error {
	args := dshArgs{}
	if input != nil {
		args["request"] = input
	}
	return w.rpc(ctx, method, args, out)
}

func (w *dshWeb) rpc(ctx context.Context, method string, args dshArgs, out any) error {
	id := uuid.NewString()
	body, err := json.Marshal(dshArgs{"type": "client-request", "rpcId": id, "method": method, "payload": dshArgs{"args": args}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.Origin+"/api/"+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", w.Cookie)
	resp, err := dshHTTP.Do(req)
	if err != nil {
		return fmt.Errorf("DSH Web %s: %w", method, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return errors.New("DSH Web 授权已失效，请在设置 → Harness → DeepSeek Harness 中重新连接")
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("DSH Web %s: HTTP %d", method, resp.StatusCode)
	}
	var frame struct {
		Type, RPCID string
		Result      struct {
			OK    bool
			Value json.RawMessage
			Error struct{ Code, Message string }
		}
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&frame); err != nil || frame.Type != "server-response" || frame.RPCID != id {
		return fmt.Errorf("DSH Web %s: 无效的响应", method)
	}
	if !frame.Result.OK {
		return fmt.Errorf("DSH Web %s: %s %s", method, frame.Result.Error.Code, frame.Result.Error.Message)
	}
	if out != nil {
		return json.Unmarshal(frame.Result.Value, out)
	}
	return nil
}

type webSessionState struct {
	Cursor              int
	Active, Running     bool
	Queue, PendingInput []json.RawMessage
}

func (w *dshWeb) run(ctx context.Context, req Request, sink Sink) (result Result, err error) {
	if sink == nil {
		sink = func(Event) {}
	}
	defer func() {
		if err != nil && ctx.Err() == nil {
			sink(Event{Kind: KindError, Text: err.Error(), At: time.Now()})
		}
	}()
	preset, model, effort, err := dshRunSettings(req)
	if err != nil {
		return result, err
	}
	id := req.ResumeSessionID
	if id == "" {
		var project struct {
			Workspace struct{ WorkspaceID, Path string }
		}
		if err = w.call(ctx, "workspace/create", dshArgs{"path": req.Workspace}, &project); err != nil {
			return result, err
		}
		if project.Workspace.WorkspaceID == "" || !sameProject(req.Workspace, project.Workspace.Path) {
			return result, errors.New("DSH Web 工作区不匹配")
		}
		var created struct{ SessionID string }
		if err = w.call(ctx, "session/create", dshArgs{"workspaceId": project.Workspace.WorkspaceID}, &created); err != nil {
			return result, err
		}
		id = created.SessionID
		if id == "" {
			return result, errors.New("DSH Web 缺少会话 ID")
		}
	}
	result.SessionID = id
	target := dshArgs{"sessionId": id}
	var state webSessionState
	if err = w.call(ctx, "session/state", target, &state); err != nil {
		return result, err
	}
	if state.Running || len(state.Queue) > 0 || len(state.PendingInput) > 0 {
		return result, errors.New("DSH Web 会话正在执行或等待输入，请结束当前任务后重试")
	}
	var projection struct {
		Values struct {
			WorkingDirectory string
			ModelSelection   struct{ Next dshSelection }
			Permissions      struct{ CurrentValue string }
		}
	}
	if err = w.call(ctx, "session/projections", target, &projection); err != nil {
		return result, err
	}
	if !sameProject(req.Workspace, projection.Values.WorkingDirectory) {
		return result, errors.New("DSH Web 会话工作目录不匹配，消息未发送")
	}
	current := projection.Values.ModelSelection.Next
	desired := current
	if model != "" {
		var pair []string
		if json.Unmarshal([]byte(model), &pair) != nil || len(pair) != 2 {
			return result, errors.New("DSH Web 模型配置无效")
		}
		desired.Provider, desired.Model = pair[0], pair[1]
	}
	if effort != "" {
		desired.ReasoningEffort = effort
	}
	// selectModel also activates a persisted session. The preset API needs
	// an active session, and must acknowledge the requested policy before input.
	if desired != current || !state.Active && projection.Values.Permissions.CurrentValue != preset {
		if desired.Model == "" || desired.Provider == "" {
			return result, errors.New("请先选择 DSH 模型")
		}
		selection := dshArgs{"sessionId": id, "model": desired.Model, "provider": desired.Provider}
		if desired.ReasoningEffort != "" {
			selection["reasoningEffort"] = desired.ReasoningEffort
		}
		var ack struct{ Selected dshSelection }
		if err = w.call(ctx, "session/selectModel", selection, &ack); err != nil {
			return result, err
		}
		if ack.Selected.Model != desired.Model || ack.Selected.Provider != desired.Provider || desired.ReasoningEffort != "" && ack.Selected.ReasoningEffort != desired.ReasoningEffort {
			return result, errors.New("DSH Web 未确认模型或推理等级")
		}
	}
	if projection.Values.Permissions.CurrentValue != preset {
		var ack struct{ CurrentValue string }
		if err = w.call(ctx, "permissionPresets/set", dshArgs{"sessionId": id, "preset": preset}, &ack); err != nil {
			return result, err
		}
		if ack.CurrentValue != preset {
			return result, errors.New("DSH Web 未确认请求的权限，消息未发送")
		}
	}
	sink(Event{Kind: KindStarted, Text: id, At: time.Now()})
	requestID := uuid.NewString()
	// Subscribe before prompting so even the first delta belongs to the live stream.
	live := w.follow(ctx, id, state.Cursor)
	if live != nil {
		// Permission and model changes may have committed records since session/state.
		state.Cursor = live.cursor
		defer live.close()
	}
	content, err := imagePromptBlocks(req.Prompt, req.LocalImages, "mediaType")
	if err != nil {
		return result, err
	}
	var receipt struct{ Accepted bool }
	if err = w.call(ctx, "session/prompt", dshArgs{"sessionId": id, "requestId": requestID, "mode": "queue", "content": content}, &receipt); err != nil {
		return result, err
	}
	if !receipt.Accepted {
		return result, errors.New("DSH Web 未确认接收消息")
	}
	turn := webTurn{requestID: requestID, cursor: state.Cursor}
	turn.readImage = func(ref json.RawMessage) (string, error) {
		var image struct{ Data string }
		err := w.call(ctx, "session/attachment", dshArgs{"sessionId": id, "attachment": ref}, &image)
		return image.Data, err
	}
	defer func() {
		if ctx.Err() != nil && turn.owned && !result.Succeeded {
			cancelCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = w.call(cancelCtx, "session/cancel", target, nil)
		}
	}()
	for {
		var wait struct {
			Reason string
			State  webSessionState
		}
		if live != nil {
			live.idle.Reset(2 * time.Second)
			select {
			case <-ctx.Done():
				return result, ctx.Err()
			case item, ok := <-live.items:
				if ok && item.Type == "assistant-stream" {
					turn.delta(item.Frame, sink)
					continue
				}
				if ok && item.Type == "event" && item.Event.Seq == turn.cursor+1 {
					if err = turn.consume(item.webRecord, &result, sink); err != nil || result.Succeeded {
						return result, err
					}
					if item.Event.Type != "approval/asked" {
						continue
					}
				} else {
					// Resume from the last durable event. Never resend the prompt.
					live.close()
					live = nil
				}
			case <-live.idle.C:
				// Detect pending input and idle sessions without racing the
				// ordered WebSocket frames during normal generation.
				var status webSessionState
				if err = w.call(ctx, "session/state", target, &status); err != nil {
					return result, err
				}
				if status.Running && status.Cursor == turn.cursor && len(status.PendingInput) == 0 {
					continue
				}
			}
		}
		err = w.call(ctx, "session/wait", dshArgs{"sessionId": id, "afterSeq": turn.cursor, "timeoutMs": 1000, "maxMessages": 1}, &wait)
		if err != nil {
			return result, err
		}
		if wait.State.Cursor > turn.cursor {
			if live != nil {
				live.close()
				live = nil
			}
			if err = turn.read(ctx, w, &result, sink, wait.State.Cursor); err != nil {
				return result, err
			}
			if result.Succeeded {
				return result, nil
			}
		}
		switch wait.Reason {
		case "idle":
			return result, errors.New("DSH Web 已停止，未找到本次消息的完成记录，请检查原会话")
		case "input-required":
			if turn.owned && req.PermissionHandler != nil && len(turn.calls) > 0 && !turn.notified &&
				slices.ContainsFunc(wait.State.PendingInput, func(raw json.RawMessage) bool { return string(raw) == `"approval"` }) {
				if handled, approvalErr := w.approve(ctx, id, &turn, req, sink); approvalErr != nil {
					if ctx.Err() != nil {
						return result, ctx.Err()
					}
					sink(Event{Kind: KindMessage, Text: "OneCatch 无法同步审批，请在 DSH Web 核对本次操作。" + approvalErr.Error(), At: time.Now()})
					turn.notified = true
				} else if handled {
					continue
				}
			}
			if !turn.notified {
				sink(Event{Kind: KindMessage, Text: "请在 DSH Web 中处理待确认的操作。", At: time.Now()})
				turn.notified = true
			}
			select {
			case <-ctx.Done():
				return result, ctx.Err()
			case <-time.After(time.Second):
			}
		case "timeout":
			turn.notified = false
		default:
			return result, errors.New("DSH Web 返回未知运行状态")
		}
	}
}

type webTurn struct {
	readImage                func(json.RawMessage) (string, error)
	requestID                string
	cursor                   int
	owned, notified          bool
	calls                    map[string]webToolCall
	attempt, stream, thought string
	nextChunk                int
}
type webRecord struct {
	Event struct {
		Seq  int
		Type string
		Data json.RawMessage
	}
}

// Read only the new interval. Web pages are chronological but paginated
// backwards. Match the user receipt before forwarding any assistant output.
func (t *webTurn) read(ctx context.Context, w *dshWeb, result *Result, sink Sink, cut int) error {
	args := dshArgs{"address": dshArgs{"kind": "session", "sessionId": result.SessionID}, "throughSeq": cut, "maxMessages": 8}
	var pages [][]webRecord
	for {
		var page struct {
			Records []webRecord
			HasMore bool
		}
		if err := w.call(ctx, "session/events", args, &page); err != nil {
			return err
		}
		if len(page.Records) == 0 {
			break
		}
		pages = append(pages, page.Records)
		first := page.Records[0].Event.Seq
		if first <= t.cursor+1 || !page.HasMore {
			break
		}
		if before, ok := args["beforeSeq"].(int); ok && first >= before {
			return errors.New("DSH Web 会话分页未前进")
		}
		args["beforeSeq"] = first
	}
	for i := len(pages) - 1; i >= 0; i-- {
		for _, record := range pages[i] {
			e := record.Event
			if e.Seq <= t.cursor || e.Seq > cut {
				continue
			}
			if err := t.consume(record, result, sink); err != nil || result.Succeeded {
				return err
			}
		}
	}
	return nil
}

func (t *webTurn) consume(record webRecord, result *Result, sink Sink) error {
	e := record.Event
	t.cursor = e.Seq
	var data dshEventData
	switch e.Type {
	case "user/message", "assistant/message", "turn/end", "tool/call", "tool/result":
	default:
		return nil
	}
	if err := json.Unmarshal(e.Data, &data); err != nil {
		return err
	}
	if e.Type == "user/message" && data.Source.RPCID == t.requestID {
		t.owned = true
	}
	if !t.owned {
		return nil
	}
	emit := func(kind EventKind, text string) { sink(Event{Kind: kind, Text: text, At: time.Now()}) }
	switch e.Type {
	case "tool/call":
		if data.CallID != "" {
			if t.calls == nil {
				t.calls = make(map[string]webToolCall)
			}
			t.calls[data.CallID] = webToolCall{data.Name, data.Arguments}
			t.notified = false
		}
		emit(KindToolUse, data.Name+" "+string(data.Arguments))
	case "assistant/message", "tool/result":
		for _, part := range data.Message.Content {
			if part.Type != "image" {
				continue
			}
			encoded := part.Data
			if encoded == "" && len(part.Attachment) > 0 && t.readImage != nil {
				var err error
				encoded, err = t.readImage(part.Attachment)
				if err != nil {
					emit(KindToolResult, "DSH 图片读取失败："+err.Error())
					continue
				}
			}
			if encoded != "" {
				emitInlineImage(encoded, time.Now(), sink)
			}
		}
		if e.Type == "tool/result" {
			delete(t.calls, data.CallID)
			delete(t.calls, data.Message.ToolCallID)
			emit(KindToolResult, data.content("text"))
			if change, ok := data.fileEvent(); ok {
				change.At = time.Now()
				sink(change)
			}
			return nil
		}
		finish := func(kind EventKind, stream, text string) {
			if stream != "" {
				sink(Event{Kind: kind, StreamID: stream, Phase: StreamEnd, Text: text, At: time.Now()})
			} else if text != "" {
				emit(kind, text)
			}
		}
		finish(KindReasoning, t.thought, data.content("reasoning"))
		text := data.content("text")
		if text != "" {
			result.FinalMessage = text
		}
		finish(KindMessage, t.stream, text)
		t.stream, t.thought, t.attempt = "", "", ""
		data.addUsage(&result.Usage)
		usage := result.Usage
		sink(Event{Kind: KindUsage, Usage: &usage, At: time.Now()})
	case "turn/end":
		t.owned = false
		if data.Reason.Kind != "completed" {
			return fmt.Errorf("DSH Web 本轮未完成 (%s) %s", data.Reason.Kind, data.Reason.Message)
		}
		result.Succeeded = true
		emit(KindResult, result.FinalMessage)
		return nil
	}
	return nil
}

type dshEventData struct {
	Name, CallID string
	Arguments    json.RawMessage
	Source       struct{ RPCID string }
	Meta         struct {
		Diffs []struct{ Path, OldText, NewText string }
	}
	Message struct {
		ToolCallID string
		IsError    bool
		Content    []struct {
			Type, Text, Data string
			Attachment       json.RawMessage
		}
	}
	Reason struct {
		Kind    string
		Message string
	}
	Usage struct{ InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens, ReasoningTokens, ReasoningOutputTokens int }
}

func (d dshEventData) content(kind string) string {
	var b strings.Builder
	for _, part := range d.Message.Content {
		if part.Type == kind {
			b.WriteString(part.Text)
		}
	}
	return b.String()
}

func (d dshEventData) addUsage(total *Usage) {
	u := d.Usage
	total.InputTokens += u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens
	total.CachedInputTokens += u.CacheReadTokens
	total.CacheCreationInputTokens += u.CacheWriteTokens
	total.OutputTokens += u.OutputTokens
	total.ReasoningOutputTokens += max(u.ReasoningTokens, u.ReasoningOutputTokens)
}

func (d dshEventData) fileEvent() (Event, bool) {
	var changes []FileChange
	if !d.Message.IsError {
		for _, diff := range d.Meta.Diffs {
			if diff.Path != "" && diff.OldText != diff.NewText {
				changes = append(changes, NewFileChange(diff.Path, "update", "", replacementHunk(diff.OldText, diff.NewText)))
			}
		}
	}
	return Event{Kind: KindFileChange, Text: FileChangePaths(changes), FileChanges: changes}, len(changes) > 0
}
