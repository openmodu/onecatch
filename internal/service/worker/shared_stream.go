package worker

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type sharedRunWatcher interface {
	WatchRun(id string, changed chan<- struct{}) func()
}

// CloseRunStreams is called once when ServeTLS exits. HTTP shutdown does not
// close connections that have been upgraded to WebSockets.
func (s *Server) CloseRunStreams() { close(s.streamsDone) }

const streamHeartbeat = 15 * time.Second

func (s *Server) streamSharedRun(w http.ResponseWriter, r *http.Request) {
	source, ok := s.sharedRuns.(sharedRunWatcher)
	if !ok || r.TLS == nil || !websocket.IsWebSocketUpgrade(r) {
		writeError(w, http.StatusNotImplemented, "worker_unsupported", "secure run streaming is unavailable")
		return
	}
	id := r.PathValue("runID")
	changed := make(chan struct{}, 1)
	stop := source.WatchRun(id, changed)
	defer stop()
	// Subscribe before reading to cover changes during the initial snapshot.
	window := TranscriptWindow{Limit: 200}
	view, err := s.sharedRuns.Get(r.Context(), id, window)
	if err != nil {
		writeError(w, http.StatusForbidden, "shared_run_unavailable", "run unavailable")
		return
	}
	upgrader := websocket.Upgrader{EnableCompression: true, HandshakeTimeout: 5 * time.Second}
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
	go func() {
		// Only control frames are accepted from this read-only subscriber.
		_, _, _ = conn.NextReader()
		cancel()
	}()

	tick := time.NewTicker(streamHeartbeat)
	defer tick.Stop()
	var previous *SharedRun
	for {
		if ctx.Err() != nil {
			return
		}
		if previous == nil || !reflect.DeepEqual(*previous, view) {
			conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
			if conn.WriteJSON(view) != nil || view.Status != "running" {
				return
			}
			last := view
			previous = &last
		}
		select {
		case <-ctx.Done():
			return
		case <-s.streamsDone:
			return
		case <-tick.C:
			if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
				return
			}
			// Reconcile even when a best-effort event was missed.
		case <-changed:
			// Batch token bursts without postponing delivery indefinitely.
			select {
			case <-ctx.Done():
				return
			case <-s.streamsDone:
				return
			case <-time.After(400 * time.Millisecond):
			}
			select {
			case <-changed:
			default:
			}
		}
		view, err = s.sharedRuns.Get(ctx, id, window)
		if err != nil {
			return
		}
	}
}

// WatchSharedRun uses the same paired certificate and bearer credential as
// HTTPS. Each frame is a complete recent page, including after reconnecting.
func (c *Client) WatchSharedRun(ctx context.Context, config Config, id string, receive func(SharedRun)) error {
	if !strings.HasPrefix(config.BaseURL, "https://") || config.ServerCertificateSHA256 == "" {
		return errors.New("run stream requires paired HTTPS")
	}
	client, err := c.httpClient(config)
	if err != nil {
		return err
	}
	transport := client.Transport.(*http.Transport)
	tlsConfig := transport.TLSClientConfig.Clone()
	tlsConfig.NextProtos = []string{"http/1.1"}
	dialer := websocket.Dialer{TLSClientConfig: tlsConfig, Proxy: transport.Proxy, HandshakeTimeout: 8 * time.Second, EnableCompression: true}
	address := "wss://" + strings.TrimPrefix(endpoint(config, "/v1/shared-runs/"+url.PathEscape(id)+"/stream"), "https://")
	conn, response, err := dialer.DialContext(ctx, address, http.Header{"Authorization": {"Bearer " + config.Token}})
	if err != nil {
		if response != nil {
			defer response.Body.Close()
			return decodeRemoteError(response)
		}
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetReadLimit(32 << 20)
	pong := conn.PingHandler()
	conn.SetPingHandler(func(data string) error {
		conn.SetReadDeadline(time.Now().Add(3 * streamHeartbeat))
		return pong(data)
	})
	for {
		conn.SetReadDeadline(time.Now().Add(3 * streamHeartbeat))
		var view SharedRun
		if err := conn.ReadJSON(&view); err != nil {
			return err
		}
		if view.ID != id {
			return errors.New("unexpected run in stream")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		receive(view)
		if view.Status != "running" {
			return nil
		}
	}
}
