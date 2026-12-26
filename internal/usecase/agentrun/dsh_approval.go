package agentrun

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type webToolCall struct {
	name string
	args json.RawMessage
}

type webEventFrame struct {
	Type, StreamID string
	Value          struct {
		Type, ClientID, Event, EventID, AgentID string
		Request                                 struct{ ToolName, CallID, Reason string }
	}
}

// The Host replays outstanding approvals to new event subscribers. Subscribe
// only while blocked, and never answer another session's or turn's events.
func (w *dshWeb) approve(ctx context.Context, session string, turn *webTurn, req Request, sink Sink) (bool, error) {
	dialer := websocket.Dialer{HandshakeTimeout: 4 * time.Second}
	socket, _, err := dialer.DialContext(ctx, "ws"+strings.TrimPrefix(w.Origin, "http")+"/api/remote.mux", http.Header{"Origin": {w.Origin}, "Cookie": {w.Cookie}})
	if err != nil {
		return false, err
	}
	defer socket.Close()
	stop := context.AfterFunc(ctx, func() { socket.Close() })
	defer stop()
	socket.SetReadLimit(4 << 20)
	stream := uuid.NewString()
	socket.SetReadDeadline(time.Now().Add(4 * time.Second))
	if err = socket.WriteJSON(dshArgs{"type": "open", "streamId": stream, "endpoint": "$events", "payload": dshArgs{"args": dshArgs{}}}); err != nil {
		return false, err
	}
	var client string
	for {
		var frame webEventFrame
		if err = socket.ReadJSON(&frame); err != nil {
			return false, err
		}
		if frame.Type != "item" || frame.StreamID != stream {
			return false, errors.New("DSH Web 未开启审批事件流")
		}
		event := frame.Value
		if event.Type == "ready" {
			client = event.ClientID
			continue
		}
		if client == "" || event.Type != "waterfall" || event.Event != "approval/request" || event.AgentID != session || event.EventID == "" {
			continue
		}
		r := event.Request
		call, ok := turn.calls[r.CallID]
		if !ok || call.name != r.ToolName {
			continue
		}
		input := call.args
		var encoded string
		if json.Unmarshal(input, &encoded) == nil {
			input = []byte(encoded)
		}
		card := PermissionRequest{
			ID: "dsh-web-" + event.EventID, ToolUseID: r.CallID,
			ToolName: r.ToolName, Title: r.ToolName, Description: r.Reason,
			SuppressAlwaysAllow: true, RequiresUserInteraction: true,
		}
		if json.Unmarshal(input, &card.Input) != nil || card.Input == nil {
			return false, errors.New("缺少工具参数")
		}
		command, _ := card.Input["command"].(string)
		if dir, _ := card.Input["workdir"].(string); dir != "" {
			card.Description += "\n工作目录：" + dir
		}

		// Keep servicing heartbeats. A decision in another client dismisses the
		// desktop card without submitting a second response.
		socket.SetReadDeadline(time.Time{})
		pending, cancel := context.WithCancel(ctx)
		defer cancel()
		go func() {
			defer cancel()
			for {
				var next webEventFrame
				if socket.ReadJSON(&next) != nil || next.Type != "item" || next.Value.Type == "cancel" && next.Value.EventID == event.EventID {
					return
				}
			}
		}()
		sink(Event{Kind: KindPermissionRequest, Text: command, Permission: &card, At: time.Now()})
		behavior := ""
		defer func() {
			sink(Event{Kind: KindPermissionResolved, Permission: &card, PermissionDecision: behavior, At: time.Now()})
		}()
		decision, err := req.PermissionHandler(pending, card)
		if pending.Err() != nil {
			return true, ctx.Err()
		}
		if err != nil {
			return false, err
		}
		outcome := "rejected"
		if decision.Behavior == "allow" {
			outcome = "allowed-once"
		} else if decision.Behavior != "deny" {
			return false, errors.New("无效的审批结果")
		}
		err = w.rpc(ctx, "$events/result", dshArgs{"clientId": client, "eventId": event.EventID, "outcome": dshArgs{"kind": "result", "value": outcome}}, nil)
		if err != nil {
			return false, err
		}
		behavior = decision.Behavior
		return true, nil
	}
}
