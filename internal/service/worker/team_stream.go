package worker

import (
	"context"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

type teamWatcher interface {
	WatchTeam(context.Context, func()) error
}

// Never relay the hub token or raw dashboard (including host accounts).
func (s *Server) streamTeam(w http.ResponseWriter, r *http.Request) {
	source, ok := s.sharedTeam.(teamWatcher)
	if !ok || r.TLS == nil || !websocket.IsWebSocketUpgrade(r) {
		writeError(w, http.StatusNotImplemented, "worker_unsupported", "secure team streaming is unavailable")
		return
	}
	upgrader := websocket.Upgrader{HandshakeTimeout: 5 * time.Second}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	conn.SetReadLimit(1024)
	conn.SetReadDeadline(time.Now().Add(3 * streamHeartbeat))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(3 * streamHeartbeat)) })
	go func() { _, _, _ = conn.NextReader(); cancel() }()
	changed := make(chan struct{}, 1)
	go func() {
		defer cancel()
		_ = source.WatchTeam(ctx, func() {
			select {
			case changed <- struct{}{}:
			default:
			}
		})
	}()
	tick := time.NewTicker(streamHeartbeat)
	defer tick.Stop()
	for {
		select {
		case <-s.streamsDone:
			return
		case <-ctx.Done():
			return
		case <-tick.C:
			if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
				return
			}
		case <-changed:
			conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if conn.WriteMessage(websocket.TextMessage, []byte("changed")) != nil {
				return
			}
		}
	}
}

func (c *Client) WatchTeam(ctx context.Context, config Config, changed func()) error {
	conn, err := c.dialStream(ctx, config, "/v1/team/stream")
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetReadLimit(1024)
	for {
		conn.SetReadDeadline(time.Now().Add(3 * streamHeartbeat))
		_, b, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		if string(b) == "changed" && ctx.Err() == nil {
			changed()
		}
	}
}
