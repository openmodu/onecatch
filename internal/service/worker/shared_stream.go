package worker

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type sharedRunWatcher interface {
	WatchRun(id string, changed chan<- struct{}, text chan<- agentrun.Event) func()
	CheckRunAccess(context.Context, string) error
}

// CloseRunStreams is called once when ServeTLS exits. HTTP shutdown does not
// close connections that have been upgraded to WebSockets.
func (s *Server) CloseRunStreams() { close(s.streamsDone) }

const streamHeartbeat = 15 * time.Second

// A plain WebSocket still carries full pages for older phones. Negotiated
// connections can also append text to the current page between snapshots.
const textStreamProtocol = "onecatch.text.v1"

type sharedRunFrame struct {
	SharedRun
	TextDelta *agentrun.Event `json:"textDelta,omitempty"`
}

// Only extend the live tail. A different stream, changed order or missed
// revision requires a full page from the host. Keep prior UI views immutable.
func appendSharedText(view SharedRun, delta agentrun.Event) (SharedRun, bool) {
	if len(view.Events) == 0 || delta.Phase != agentrun.StreamDelta ||
		(delta.Kind != agentrun.KindMessage && delta.Kind != agentrun.KindReasoning) {
		return view, false
	}
	i := len(view.Events) - 1
	last := view.Events[i]
	if last.StreamID == "" || last.StreamID != delta.StreamID || last.Kind != delta.Kind ||
		last.Phase != agentrun.StreamSnapshot || last.Revision+1 != delta.Revision {
		return view, false
	}
	last.Text += delta.Text
	last.Revision, last.At = delta.Revision, delta.At
	view.Events = slices.Clone(view.Events)
	view.Events[i] = last
	if delta.At.After(view.UpdatedAt) {
		view.UpdatedAt = delta.At
	}
	return view, true
}

func (s *Server) streamSharedRun(w http.ResponseWriter, r *http.Request) {
	source, ok := s.sharedRuns.(sharedRunWatcher)
	if !ok || r.TLS == nil || !websocket.IsWebSocketUpgrade(r) {
		writeError(w, http.StatusNotImplemented, "worker_unsupported", "secure run streaming is unavailable")
		return
	}
	id := r.PathValue("runID")
	changed := make(chan struct{}, 1)
	var text chan agentrun.Event
	if slices.Contains(websocket.Subprotocols(r), textStreamProtocol) {
		text = make(chan agentrun.Event, 8)
	}
	stop := source.WatchRun(id, changed, text)
	defer stop()
	// Subscribe before reading to cover changes during the initial snapshot.
	window := TranscriptWindow{Limit: 200}
	view, err := s.sharedRuns.Get(r.Context(), id, window)
	if err != nil {
		writeError(w, http.StatusForbidden, "shared_run_unavailable", "run unavailable")
		return
	}
	upgrader := websocket.Upgrader{Subprotocols: []string{textStreamProtocol}, EnableCompression: true, HandshakeTimeout: 5 * time.Second}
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
	write := func(frame any) bool {
		conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
		return conn.WriteJSON(frame) == nil
	}
	if !write(view) {
		return
	}
	for ctx.Err() == nil && view.Status == "running" {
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
		case delta := <-text:
			// A page fetched while deltas were queued may already include them.
			if n := len(view.Events); n > 0 && view.Events[n-1].StreamID == delta.StreamID && view.Events[n-1].Revision >= delta.Revision {
				continue
			}
			if next, ok := appendSharedText(view, delta); ok {
				if source.CheckRunAccess(ctx, id) != nil || !write(sharedRunFrame{SharedRun: SharedRun{ID: id}, TextDelta: &delta}) {
					return
				}
				view = next
				continue
			}
		case <-changed:
			// Coalesce structural changes. Text is already batched by the collector.
			select {
			case <-ctx.Done():
				return
			case <-s.streamsDone:
				return
			case <-time.After(100 * time.Millisecond):
			}
			select {
			case <-changed:
			default:
			}
		}
		next, err := s.sharedRuns.Get(ctx, id, window)
		if err != nil {
			return
		}
		if !reflect.DeepEqual(view, next) && !write(next) {
			return
		}
		view = next
	}
}

// WatchSharedRun uses the same paired certificate and bearer credential as
// HTTPS. Start with a complete recent page on every connection.
func (c *Client) WatchSharedRun(ctx context.Context, config Config, id string, receive func(SharedRun)) error {
	conn, err := c.dialStream(ctx, config, "/v1/shared-runs/"+url.PathEscape(id)+"/stream", textStreamProtocol)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetReadLimit(32 << 20)
	var view SharedRun
	for {
		conn.SetReadDeadline(time.Now().Add(3 * streamHeartbeat))
		var frame sharedRunFrame
		if err := conn.ReadJSON(&frame); err != nil {
			return err
		}
		if frame.ID != id {
			return errors.New("unexpected run in stream")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if frame.TextDelta != nil {
			next, ok := appendSharedText(view, *frame.TextDelta)
			if !ok || conn.Subprotocol() != textStreamProtocol {
				return errors.New("out-of-sequence run text")
			}
			view = next
		} else {
			view = frame.SharedRun
		}
		receive(view)
		if view.Status != "running" {
			return nil
		}
	}
}

func (c *Client) dialStream(ctx context.Context, config Config, path string, protocols ...string) (*websocket.Conn, error) {
	if !strings.HasPrefix(config.BaseURL, "https://") || config.ServerCertificateSHA256 == "" {
		return nil, errors.New("stream requires paired HTTPS")
	}
	client, err := c.httpClient(config)
	if err != nil {
		return nil, err
	}
	transport := client.Transport.(*http.Transport)
	tlsConfig := transport.TLSClientConfig.Clone()
	tlsConfig.NextProtos = []string{"http/1.1"}
	dialer := websocket.Dialer{Subprotocols: protocols, TLSClientConfig: tlsConfig, Proxy: transport.Proxy, HandshakeTimeout: 8 * time.Second, EnableCompression: true}
	address := "wss://" + strings.TrimPrefix(endpoint(config, path), "https://")
	conn, response, err := dialer.DialContext(ctx, address, http.Header{"Authorization": {"Bearer " + config.Token}})
	if err != nil {
		if response != nil {
			defer response.Body.Close()
			return nil, decodeRemoteError(response)
		}
		return nil, err
	}
	pong := conn.PingHandler()
	conn.SetPingHandler(func(data string) error {
		conn.SetReadDeadline(time.Now().Add(3 * streamHeartbeat))
		return pong(data)
	})

	return conn, nil
}
