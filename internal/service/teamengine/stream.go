package teamengine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
	"github.com/openmodu/onecatch/internal/service/worker"
)

// Watch uses Team Hub's v2 dashboard. Treat frames as invalidations so reconnects,
// local read receipts and the initial snapshot all use the same projection.
func (c Connection) Watch(ctx context.Context, changed func()) error {
	d := websocket.Dialer{HandshakeTimeout: 6 * time.Second}
	conn, resp, err := d.DialContext(ctx, fmt.Sprintf("ws://127.0.0.1:%d/api/stream?v=2", c.Port), http.Header{"Authorization": {"Bearer " + c.Token}})
	if err != nil {
		if resp != nil {
			resp.Body.Close()
		}
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetReadLimit(16 << 20)
	go func() {
		tick := time.NewTicker(20 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				if conn.WriteMessage(websocket.TextMessage, []byte("ping")) != nil {
					conn.Close()
					return
				}
			}
		}
	}()
	for {
		conn.SetReadDeadline(time.Now().Add(time.Minute))
		t, b, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		if t == websocket.TextMessage && !bytes.Equal(b, []byte("pong")) && json.Valid(b) && ctx.Err() == nil {
			changed()
		}
	}
}

func (c Connection) Media(ctx context.Context, ref string) ([]byte, error) {
	if !mediaPath.MatchString(ref) {
		return nil, errors.New("无效的团队附件路径")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL()+ref, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := localHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("无法读取附件 HTTP %d", resp.StatusCode)
	}
	const limit = worker.MaxSharedVideoBytes
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if len(b) > limit {
		return nil, errors.New("附件超过 50 MiB")
	}
	return b, err
}
