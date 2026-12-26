package agentrun

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/openmodu/onecatch/internal/platform/processexec"
)

// ReadAccountUsage implements AccountUsageReader for ACP-backed harnesses.
// Antigravity CLI combines live quota from `agy usage --json` with local
// transcript token history; DeepSeek Harness scans its local zstd session logs.
func (r *ACPRunner) ReadAccountUsage(ctx context.Context, cwd string, environment []string) (AccountUsage, error) {
	now := time.Now()
	switch r.launch.runtime {
	case RuntimeAgy:
		return r.readAgyAccountUsage(ctx, cwd, environment, now)
	case RuntimeDsh:
		return readDshLocalUsage(ctx, environment, now)
	default:
		return AccountUsage{}, fmt.Errorf("agentrun: runtime %q cannot report account usage", r.launch.runtime)
	}
}

func (r *ACPRunner) readAgyAccountUsage(ctx context.Context, cwd string, environment []string, now time.Time) (AccountUsage, error) {
	local, err := readAgyLocalUsage(ctx, environment, now)
	if err != nil {
		return AccountUsage{}, err
	}
	quota, qErr := r.readAgyQuota(ctx, cwd, environment, now)
	if qErr != nil {
		if ctx.Err() != nil {
			return AccountUsage{}, ctx.Err()
		}
		local.Warning = qErr.Error()
		return local, nil
	}
	local.Scope = AccountUsageScopeMixed
	local.DailyUsageScope = AccountUsageScopeDevice
	local.Source = "local-sessions + agy usage"
	local.RateLimits = quota.RateLimits
	return local, nil
}

func (r *ACPRunner) readAgyQuota(ctx context.Context, cwd string, environment []string, now time.Time) (AccountUsage, error) {
	cmd := processexec.CommandContext(ctx, r.launch.binary, "usage", "--json")
	if cwd != "" {
		cmd.Dir = cwd
	}
	if len(environment) > 0 {
		cmd.Env = environment
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return AccountUsage{}, fmt.Errorf("read Antigravity usage: %w (%s)", err, msg)
		}
		return AccountUsage{}, fmt.Errorf("read Antigravity usage: %w", err)
	}
	return decodeAgyAccountUsage(out, now)
}

func decodeAgyAccountUsage(raw []byte, now time.Time) (AccountUsage, error) {
	var resp struct {
		Status  string `json:"status"`
		Command struct {
			Data struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						ID                string  `json:"id"`
						Name              string  `json:"name"`
						Window            string  `json:"window"`
						RemainingFraction float64 `json:"remaining_fraction"`
						ResetTime         string  `json:"reset_time"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return AccountUsage{}, fmt.Errorf("decode Antigravity usage: %w", err)
	}
	if resp.Status != "" && !strings.EqualFold(resp.Status, "SUCCESS") {
		return AccountUsage{}, fmt.Errorf("Antigravity usage returned status %q", resp.Status)
	}
	limits := make([]AccountRateLimit, 0, len(resp.Command.Data.Groups))
	for i, group := range resp.Command.Data.Groups {
		id := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(group.Name), " ", "_"))
		if id == "" {
			id = fmt.Sprintf("agy_group_%d", i+1)
		}
		limit := AccountRateLimit{ID: id, Name: group.Name}
		for _, bucket := range group.Buckets {
			used := int(math.Round((1 - bucket.RemainingFraction) * 100))
			used = max(0, min(100, used))
			var resetsAt int64
			if bucket.ResetTime != "" {
				if parsed, err := time.Parse(time.RFC3339, bucket.ResetTime); err == nil {
					resetsAt = parsed.Unix()
				}
			}
			var durationMins int64
			switch strings.ToLower(strings.TrimSpace(bucket.Window)) {
			case "5h":
				durationMins = 5 * 60
			case "weekly", "7d":
				durationMins = 7 * 24 * 60
			}
			window := &AccountRateLimitWindow{
				UsedPercent:        used,
				WindowDurationMins: durationMins,
				ResetsAt:           resetsAt,
			}
			if durationMins == 5*60 || limit.Primary == nil {
				if durationMins == 5*60 && limit.Primary != nil && limit.Secondary == nil {
					limit.Secondary = limit.Primary
					limit.Primary = window
				} else if limit.Primary == nil {
					limit.Primary = window
				} else {
					limit.Secondary = window
				}
			} else {
				limit.Secondary = window
			}
		}
		if limit.Primary != nil || limit.Secondary != nil {
			limits = append(limits, limit)
		}
	}
	return AccountUsage{
		Runtime:    RuntimeAgy,
		Scope:      AccountUsageScopeAccount,
		Source:     "agy usage",
		FetchedAt:  now,
		RateLimits: limits,
		DailyUsage: []AccountDailyUsage{},
	}, nil
}

func readAgyLocalUsage(ctx context.Context, environment []string, now time.Time) (AccountUsage, error) {
	home := usageHome(environment)
	roots := []string{
		filepath.Join(home, ".gemini", "antigravity-cli", "brain"),
		filepath.Join(home, ".gemini", "antigravity", "brain"),
	}
	collector := newLocalUsageCollector()
	visitLine := func(path, line string) {
		if !strings.Contains(line, "PLANNER_RESPONSE") {
			return
		}
		var entry struct {
			StepIndex       int    `json:"step_index"`
			Type            string `json:"type"`
			CreatedAt       string `json:"created_at"`
			InputTokens     int64  `json:"input_tokens"`
			CacheReadTokens int64  `json:"cache_read_tokens"`
			OutputTokens    int64  `json:"output_tokens"`
			ThinkingTokens  int64  `json:"thinking_tokens"`
			TotalTokens     int64  `json:"total_tokens"`
		}
		if json.Unmarshal([]byte(line), &entry) != nil || entry.Type != "PLANNER_RESPONSE" {
			return
		}
		at, err := time.Parse(time.RFC3339Nano, entry.CreatedAt)
		if err != nil {
			return
		}
		tokens := localUsageTokens(entry.TotalTokens, entry.InputTokens, entry.OutputTokens, entry.CacheReadTokens, 0)
		collector.add(fmt.Sprintf("agy:%s:%d", path, entry.StepIndex), at, tokens)
	}
	for _, root := range roots {
		if _, err := os.Stat(root); err == nil {
			err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || entry.Name() != "transcript.jsonl" {
					return nil
				}
				return scanPlainUsageJSONLFile(ctx, path, visitLine)
			})
			if err != nil {
				return AccountUsage{}, fmt.Errorf("read Antigravity local usage: %w", err)
			}
		} else if !os.IsNotExist(err) {
			return AccountUsage{}, fmt.Errorf("read Antigravity local usage: %w", err)
		}
	}
	usage := localAccountUsage(RuntimeAgy, "local-sessions", now, collector.days)
	usage.DailyUsageScope = AccountUsageScopeDevice
	return usage, nil
}

func readDshLocalUsage(ctx context.Context, environment []string, now time.Time) (AccountUsage, error) {
	home := usageHome(environment)
	dshHome := expandUsagePath(usageEnvironmentValue(environment, "DSH_HOME"), home)
	if dshHome == "" {
		dshHome = filepath.Join(home, ".dsh")
	}
	root := filepath.Join(dshHome, "sessions")
	collector := newLocalUsageCollector()
	visitLine := func(path, line string) {
		var entry struct {
			Type string `json:"type"`
			Seq  int64  `json:"seq"`
			Time int64  `json:"time"`
			Data struct {
				Message struct {
					ID string `json:"id"`
				} `json:"message"`
				Usage struct {
					InputTokens      int64 `json:"inputTokens"`
					OutputTokens     int64 `json:"outputTokens"`
					CacheReadTokens  int64 `json:"cacheReadTokens"`
					CacheWriteTokens int64 `json:"cacheWriteTokens"`
					TotalTokens      int64 `json:"totalTokens"`
				} `json:"usage"`
			} `json:"data"`
		}
		if json.Unmarshal([]byte(line), &entry) != nil || entry.Type != "assistant/message" || entry.Time <= 0 {
			return
		}
		at := time.UnixMilli(entry.Time)
		u := entry.Data.Usage
		tokens := localUsageTokens(u.TotalTokens, u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheWriteTokens)
		id := entry.Data.Message.ID
		if id == "" {
			id = fmt.Sprintf("seq:%d", entry.Seq)
		}
		collector.add("dsh:"+path+":"+id, at, tokens)
	}
	if _, err := os.Stat(root); err == nil {
		err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				return nil
			}
			name := entry.Name()
			switch {
			case strings.HasSuffix(name, ".jsonl.zstd"):
				return scanZstdUsageJSONLFile(ctx, path, visitLine)
			case filepath.Ext(name) == ".jsonl":
				return scanPlainUsageJSONLFile(ctx, path, visitLine)
			default:
				return nil
			}
		})
		if err != nil {
			return AccountUsage{}, fmt.Errorf("read DeepSeek Harness local usage: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return AccountUsage{}, fmt.Errorf("read DeepSeek Harness local usage: %w", err)
	}
	usage := localAccountUsage(RuntimeDsh, "local-sessions", now, collector.days)
	usage.DailyUsageScope = AccountUsageScopeDevice
	return usage, nil
}

func scanZstdUsageJSONLFile(ctx context.Context, path string, visit func(path, line string)) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	dec, err := zstd.NewReader(file)
	if err != nil {
		return nil // skip corrupted zstd archive rather than hiding all sessions
	}
	defer dec.Close()
	return readJSONLLines(ctx, path, dec, visit)
}

func scanPlainUsageJSONLFile(ctx context.Context, path string, visit func(path, line string)) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return readJSONLLines(ctx, path, file, visit)
}

func readJSONLLines(ctx context.Context, path string, r io.Reader, visit func(path, line string)) error {
	reader := bufio.NewReaderSize(r, 64<<10)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, err := reader.ReadString('\n')
		if len(line) > 0 && len(line) <= maxLocalUsageLineBytes {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" {
				visit(path, trimmed)
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			// Truncated/corrupt tail in one session should not hide other sessions.
			return nil
		}
	}
}
