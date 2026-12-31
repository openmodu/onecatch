package teamengine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	domain "github.com/openmodu/onecatch/internal/domain/team"
)

var secretName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,63}$`)

// The client only needs names and the last update time. No reveal request is
// required to replace a value. Empty submissions must never delete a key.
func (c Connection) localKeys(ctx context.Context, r domain.ConsoleRequest) (domain.ConsoleResult, error) {
	var out domain.ConsoleResult
	var listed struct{ Secrets []domain.SecretInfo }
	if err := c.request(ctx, "secrets", "", nil, &listed); err != nil {
		return out, err
	}
	if r.Op == "keys" {
		out.Keys = listed.Secrets
		return out, nil
	}
	if !secretName.MatchString(r.ID) {
		return out, errors.New("名称应由字母、数字和下划线组成，最长 64 个字符，不能以数字开头")
	}
	exists := false
	for _, k := range listed.Secrets {
		if k.Name != r.ID {
			continue
		}
		exists = true
		if r.Previous == "" || r.Previous != k.Updated {
			return out, errChanged
		}
	}
	if !exists && (r.Previous != "" || r.Op == "key.remove") {
		return out, errChanged
	}
	switch r.Op {
	case "key.remove":
		if r.Value != "" {
			return out, errControl
		}
	case "key.put":
		if strings.TrimSpace(r.Value) == "" || len(r.Value) > 8192 {
			return out, errors.New("请填写密钥值，最大 8192 字节")
		}
	default:
		return out, errControl
	}
	payload, err := json.Marshal(map[string]string{"name": r.ID, "value": r.Value})
	if err != nil {
		return out, err
	}
	defer clear(payload)
	if err = c.do(ctx, http.MethodPut, "secrets", "application/json", bytes.NewReader(payload), &listed); err != nil {
		return out, errors.New("无法更新密钥，请检查团队服务连接和密钥格式")
	}
	out.Message = "密钥已更新"
	return out, nil
}
