package agentrun

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type webAssistantFrame struct {
	Type, AttemptID string
	Index           int
	Chunk           struct{ Type, Text string }
}

type webFollowItem struct {
	webRecord
	Type   string
	Cursor int
	Frame  webAssistantFrame
}

type webFollow struct {
	cursor int
	items  chan webFollowItem
	close  func()
	idle   *time.Timer
}

func (w *dshWeb) dialMux(ctx context.Context) (*websocket.Conn, error) {
	dialer := websocket.Dialer{HandshakeTimeout: 4 * time.Second}
	headers := http.Header{"Origin": {w.Origin}, "Cookie": {w.Cookie}}
	socket, _, err := dialer.DialContext(ctx, "ws"+strings.TrimPrefix(w.Origin, "http")+"/api/remote.mux", headers)
	return socket, err
}

// Follow carries both ordered durable records and transient model output.
// Servers without this capability continue through session/wait and events.
func (w *dshWeb) follow(ctx context.Context, id string, cursor int) *webFollow {
	socket, err := w.dialMux(ctx)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(ctx, func() { socket.Close() })
	live := &webFollow{items: make(chan webFollowItem, 32), idle: time.NewTimer(2 * time.Second)}
	live.close = sync.OnceFunc(func() { live.idle.Stop(); stop(); cancel(); socket.Close() })
	socket.SetReadLimit(32 << 20)
	stream := uuid.NewString()
	socket.SetReadDeadline(time.Now().Add(4 * time.Second))
	request := dshArgs{"address": dshArgs{"kind": "session", "sessionId": id}, "assistantStream": true, "maxMessages": 1}
	open := dshArgs{"type": "open", "streamId": stream, "endpoint": "session/follow", "payload": dshArgs{"args": dshArgs{"request": request}}}
	read := func() (webFollowItem, bool) {
		var packet struct {
			Type, StreamID string
			Value          webFollowItem
		}
		err := socket.ReadJSON(&packet)
		return packet.Value, err == nil && packet.Type == "item" && packet.StreamID == stream
	}
	if socket.WriteJSON(open) != nil {
		live.close()
		return nil
	}
	snapshot, ok := read()
	if !ok || snapshot.Type != "snapshot" || snapshot.Cursor < cursor {
		live.close()
		return nil
	}
	live.cursor = snapshot.Cursor
	socket.SetReadDeadline(time.Time{})
	go func() {
		defer close(live.items)
		for {
			item, ok := read()
			if !ok {
				return
			}
			select {
			case live.items <- item:
			case <-ctx.Done():
				return
			}
		}
	}()
	return live
}

func (t *webTurn) delta(frame webAssistantFrame, sink Sink) {
	if !t.owned || frame.AttemptID == "" {
		return
	}
	switch frame.Type {
	case "start":
		t.attempt = frame.AttemptID
		t.nextChunk = 0
	case "chunk":
		if frame.AttemptID != t.attempt || frame.Index != t.nextChunk {
			return
		}
		t.nextChunk++
		if frame.Chunk.Text == "" {
			return
		}
		kind, stream := KindMessage, &t.stream
		switch frame.Chunk.Type {
		case "reasoning-delta":
			kind, stream = KindReasoning, &t.thought
		case "text-delta":
		default:
			return
		}
		if *stream == "" {
			*stream = "dsh-" + t.requestID + "-" + frame.AttemptID + "-" + string(kind)
		}
		sink(Event{Kind: kind, Phase: StreamDelta, StreamID: *stream, Text: frame.Chunk.Text, At: time.Now()})
	}
}
