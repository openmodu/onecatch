package agentrun

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/openmodu/onecatch/pkg/localfile"
)

const DefaultDshWebOrigin = "http://127.0.0.1:3080"

type dshPairReply struct {
	ID, Secret, Authority, Code, Status string
	ExpiresInMs, PollIntervalMs         int64
}

// PairDshWeb uses DSH's device approval flow. The ticket is memory-only.
// Only the approved cookie may be saved, after checking the RPC endpoint.
func PairDshWeb(ctx context.Context, origin string, showCode func(string)) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	u, err := dshLocalURL(origin)
	if err != nil || u.RawQuery != "" {
		return errors.New("本机配对只需要本机地址和端口")
	}
	web := dshWeb{Origin: u.Scheme + "://" + u.Host}
	var secret [32]byte
	if _, err = rand.Read(secret[:]); err != nil {
		return err
	}
	id, key := uuid.NewString(), base64.RawURLEncoding.EncodeToString(secret[:])
	body, _ := json.Marshal(map[string]string{"id": id, "secret": key})
	exchange := func(ctx context.Context, op string) (dshPairReply, error) {
		var reply dshPairReply
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, web.Origin+"/pairing/"+op, bytes.NewReader(body))
		if err != nil {
			return reply, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", web.Origin)
		req.Header.Set("User-Agent", "OneCatch")
		resp, err := dshHTTP.Do(req)
		if err != nil {
			return reply, errors.New("无法连接本机 DSH Web，请检查地址和端口")
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&reply) != nil {
			return reply, fmt.Errorf("DSH Web 配对失败（HTTP %d），可改用登录链接", resp.StatusCode)
		}
		if op == "status" && reply.Status == "completed" {
			for _, c := range resp.Cookies() {
				if strings.HasPrefix(c.Name, "dsh-remote-") && c.Value != "" {
					web.Cookie = c.Name + "=" + c.Value
				}
			}
		}
		return reply, nil
	}
	ticket, err := exchange(ctx, "request")
	if err != nil {
		return err
	}
	if ticket.ID != id || ticket.Secret != key || ticket.Authority != web.Origin || len(ticket.Code) != 8 || strings.Trim(ticket.Code, "23456789ABCDEFGHJKLMNPQRSTUVWXYZ") != "" || ticket.ExpiresInMs <= 0 || ticket.PollIntervalMs <= 0 || ticket.PollIntervalMs >= ticket.ExpiresInMs {
		return errors.New("DSH Web 配对请求无效")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(min(ticket.ExpiresInMs, 600000))*time.Millisecond)
	defer cancel()
	pending := true
	defer func() {
		if pending {
			cleanup, stop := context.WithTimeout(context.Background(), 2*time.Second)
			defer stop()
			_, _ = exchange(cleanup, "cancel")
		}
	}()
	showCode(ticket.Code[:4] + " " + ticket.Code[4:])
	interval := time.Duration(min(max(ticket.PollIntervalMs, 250), 600000)) * time.Millisecond
	for {
		select {
		case <-ctx.Done():
			return errors.New("配对已取消或超时")
		case <-time.After(interval):
		}
		reply, err := exchange(ctx, "status")
		if err != nil {
			return err
		}
		switch reply.Status {
		case "pending":
			continue
		case "completed":
			pending = false
			if web.Cookie == "" {
				return errors.New("DSH Web 未返回配对凭据")
			}
			if err = web.probe(ctx); err != nil {
				return err
			}
			return localfile.WriteJSONAtomic(dshWebFile(home), web)
		default:
			return errors.New("配对未获批准或已过期")
		}
	}
}
