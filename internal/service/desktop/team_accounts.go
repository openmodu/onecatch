package desktop

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/openmodu/onecatch/internal/repo/workspacelock"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"github.com/openmodu/onecatch/pkg/localfile"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Each run stays on the same CLI profile so a resumed session can be found.
func (r *RuntimeRegistry) teamEnvironment(ctx context.Context, req agentrun.Request) ([]string, error) {
	key := "CODEX_HOME"
	if req.Runtime == agentrun.RuntimeClaude {
		key = "CLAUDE_CONFIG_DIR"
	} else if req.Runtime != agentrun.RuntimeCodex {
		return req.Environment, nil
	}
	if !localfile.ValidID(req.RunID) {
		return nil, errors.New("invalid run ID")
	}
	binding := filepath.Join(r.dataRoot, "team-account-runs", req.RunID+"-"+string(req.Runtime)+".json")
	var dir string
	withDir := func(dir string) []string {
		env := make([]string, 0, len(req.Environment)+1)
		for _, v := range req.Environment {
			if !strings.HasPrefix(v, key+"=") {
				env = append(env, v)
			}
		}
		return append(env, key+"="+dir)
	}
	if err := localfile.ReadJSON(binding, &dir); err == nil {
		return withDir(dir), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var profiles map[string][]string
	if err := localfile.ReadJSON(filepath.Join(r.dataRoot, "team-accounts.json"), &profiles); errors.Is(err, os.ErrNotExist) {
		return req.Environment, nil
	} else if err != nil {
		return nil, err
	}
	dirs := profiles[string(req.Runtime)]
	if len(dirs) == 0 || req.ResumeSessionID != "" {
		return req.Environment, nil
	}
	for _, dir = range dirs {
		if !filepath.IsAbs(dir) {
			return nil, fmt.Errorf("account profile must use an absolute path")
		}
		var until time.Time
		cool := r.teamCooldown(req.Runtime, dir)
		if err := localfile.ReadJSON(cool, &until); err == nil && until.After(time.Now()) {
			continue
		}
		env := withDir(dir)
		check, cancel := context.WithTimeout(ctx, 8*time.Second)
		usage, err := r.ReadAccountUsage(check, req.Runtime, req.Workspace, env)
		cancel()
		if err != nil {
			continue
		}
		available := true
		for _, limit := range usage.RateLimits {
			if limit.Primary != nil && limit.Primary.UsedPercent >= 100 || limit.Secondary != nil && limit.Secondary.UsedPercent >= 100 || limit.QuotaRemaining != nil && *limit.QuotaRemaining == 0 {
				available = false
				break
			}
		}
		if !available {
			continue
		}
		if err = localfile.WriteJSONExclusive(binding, dir); errors.Is(err, os.ErrExist) {
			if err = localfile.ReadJSON(binding, &dir); err != nil {
				return nil, err
			}
			return withDir(dir), nil
		} else if err != nil {
			return nil, err
		}
		return env, nil
	}
	return nil, errors.New("团队账号均不可用，请检查本地登录和额度")
}

func (a *Service) AddTeamAccount(ctx context.Context, harness, dir string) error {
	if harness != "codex" && harness != "claude" {
		return errors.New("请选择 Codex 或 Claude")
	}
	dir = filepath.Clean(strings.TrimSpace(dir))
	if !filepath.IsAbs(dir) {
		return errors.New("请输入账号配置目录的绝对路径")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("需要本地配置目录")
	}
	release, err := workspacelock.New(filepath.Join(a.DataRoot(), "locks")).Acquire(ctx, "team-accounts", a.DataRoot(), "configure")
	if err != nil {
		return err
	}
	defer release()
	path := filepath.Join(a.DataRoot(), "team-accounts.json")
	profiles := map[string][]string{}
	if err := localfile.ReadJSON(path, &profiles); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if profiles == nil {
		profiles = map[string][]string{}
	}
	if slices.Contains(profiles[harness], dir) {
		return nil
	}
	profiles[harness] = append(profiles[harness], dir)
	return localfile.WriteJSONAtomic(path, profiles)
}

func (r *RuntimeRegistry) teamCooldown(rt agentrun.Runtime, dir string) string {
	return filepath.Join(r.dataRoot, "team-account-cooldowns", fmt.Sprintf("%x.json", sha256.Sum256([]byte(string(rt)+"\x00"+dir))))
}
func (r *RuntimeRegistry) noteTeamAccountFailure(req agentrun.Request, err error) {
	if err == nil || !req.TeamProfile || !localfile.ValidID(req.RunID) {
		return
	}
	msg := strings.ToLower(err.Error())
	if !strings.Contains(msg, "rate_limit") && !strings.Contains(msg, "rate limit") && !strings.Contains(msg, "too many requests") && !strings.Contains(msg, "usage limit") {
		return
	}
	var dir string
	if localfile.ReadJSON(filepath.Join(r.dataRoot, "team-account-runs", req.RunID+"-"+string(req.Runtime)+".json"), &dir) == nil {
		_ = localfile.WriteJSONAtomic(r.teamCooldown(req.Runtime, dir), time.Now().UTC().Add(30*time.Minute))
	}
}
