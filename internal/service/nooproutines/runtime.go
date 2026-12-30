// Package nooproutines runs the pinned Noop routine generator in a separate home.
// Only its inbox crosses into the OneCatch agent queue.
package nooproutines

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/repo/workspacelock"
	"github.com/openmodu/onecatch/pkg/localfile"
)

//go:embed templates routines.js
var assets embed.FS

type Rule struct {
	Name, Desc, Every, Agent, WorkspaceID, Harness, Model string
	Enabled                                               bool
}
type Task struct {
	ID, Title, Agent, Source, Prompt, WorkspaceID, Model string
	CLIs                                                 []string
	Created                                              time.Time
	Proposed, Readonly                                   bool
}
type Result struct {
	Rows       []Rule
	Tasks      []Task
	Superseded []string
	Notices    []struct {
		ID, Text, From string
		TS             time.Time
	}
}
type Progress struct {
	Folder   string `json:"folder"`
	Started  string `json:"started,omitempty"`
	Finished string `json:"finished,omitempty"`
	Summary  string `json:"summary,omitempty"`
}
type Runtime struct {
	mu   sync.Mutex
	home string
}

func New(root string) *Runtime  { return &Runtime{home: filepath.Join(root, "team", "noop")} }
func (r *Runtime) Data() string { return filepath.Join(r.home, "data") }

func (r *Runtime) Environment(base []string) []string {
	return append(base, "NOOP_HOME="+r.home, "HUB_DATA="+r.Data(), "HUB_SYNC=local", "HUB_CONF="+filepath.Join(r.home, "noop.toml"))
}

func (r *Runtime) initialize() error {
	if _, err := os.Stat(filepath.Join(r.home, "initialized")); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Join(r.Data(), "journal"), 0700); err != nil {
		return err
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	err = fs.WalkDir(assets, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		dst := filepath.Join(r.Data(), filepath.FromSlash(strings.TrimPrefix(path, "templates/")))
		if _, err := os.Stat(dst); err == nil {
			return nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		b, err := assets.ReadFile(path)
		if err != nil {
			return err
		}
		return localfile.WriteTextAtomic(dst, strings.ReplaceAll(string(b), "__PRIMARY__", host))
	})
	if err != nil {
		return err
	}
	return localfile.WriteTextAtomic(filepath.Join(r.home, "initialized"), "1")
}

type Turn struct {
	ID     string  `json:"id"`
	Title  string  `json:"title,omitempty"`
	Goal   string  `json:"goal,omitempty"`
	Answer string  `json:"answer,omitempty"`
	Output *string `json:"output,omitempty"`
}

func (r *Runtime) ConfigurationTurn(ctx context.Context, t Turn) (string, error) {
	b, err := r.invoke(ctx, map[string]any{"turn": t}, true)
	if err != nil {
		return "", err
	}
	if t.Output != nil {
		return string(b), nil
	}
	var reply struct{ Prompt string }
	if err = json.Unmarshal(b, &reply); err != nil {
		return "", err
	}
	if reply.Prompt == "" {
		return "", errors.New("Noop 任务提示为空")
	}
	return reply.Prompt, nil
}

func (r *Runtime) Run(ctx context.Context, jobs map[string]Progress) (Result, error) {
	var out Result
	data, err := r.invoke(ctx, map[string]any{"tick": jobs != nil, "jobs": jobs}, jobs != nil)
	if err == nil {
		err = json.Unmarshal(data, &out)
	}
	return out, err
}

func (r *Runtime) invoke(ctx context.Context, operation any, write bool) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := r.initialize(); err != nil {
		return nil, err
	}
	if write {
		release, err := workspacelock.New(filepath.Join(r.home, "locks")).Acquire(ctx, "routines", r.home, "tick")
		if err != nil {
			return nil, err
		}
		defer release()
	}
	input, err := json.Marshal(operation)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "onecatch-routines-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	script, err := assets.ReadFile("routines.js")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "routines.js")
	if err = os.WriteFile(path, script, 0600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	bun, err := exec.LookPath("bun")
	if err != nil {
		home, _ := os.UserHomeDir()
		bun, err = exec.LookPath(filepath.Join(home, ".bun", "bin", "bun"))
		if err != nil {
			return nil, errors.New("Noop 例行任务需要 Bun，请安装 Bun 并重启 OneCatch")
		}
	}
	cmd := exec.CommandContext(ctx, bun, "--no-env-file", path)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(input)
	host, _ := os.Hostname()
	cmd.Env = append(r.Environment(os.Environ()), "HUB_HOST="+host)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("Noop 例行任务运行失败：%w %s", err, strings.TrimSpace(stderr.String()))
	}
	return b, nil
}

// Patch only the changed field, preserving other local settings and TOML defaults.
func (r *Runtime) Patch(ctx context.Context, name, every string, on *bool) error {
	if name == "" || (on == nil) == (every == "") {
		return errors.New("无效的例行任务设置")
	}
	return r.Update(ctx, name, RulePatch{Every: every, Enabled: on})
}

// RulePatch applies settings.json overrides without rewriting the owner's TOML.
type RulePatch struct {
	Every               string
	Enabled             *bool
	Harness             string
	Model               *string
	Prompt, WorkspaceID *string
}

func (r *Runtime) Update(ctx context.Context, name string, p RulePatch) error {
	if name == "" || p == (RulePatch{}) {
		return errors.New("无效的例行任务设置")
	}
	if p.Prompt != nil && (strings.TrimSpace(*p.Prompt) == "" || len(*p.Prompt) > 90000) {
		return errors.New("请填写有效的任务内容，最多 90000 字节")
	}
	if p.Every != "" {
		if err := validateEvery(p.Every); err != nil {
			return err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.initialize(); err != nil {
		return err
	}
	release, err := workspacelock.New(filepath.Join(r.home, "locks")).Acquire(ctx, "settings", r.home, "save")
	if err != nil {
		return err
	}
	defer release()
	path := filepath.Join(r.Data(), "settings.json")
	obj := map[string]any{}
	if err := localfile.ReadJSON(path, &obj); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if obj == nil {
		return errors.New("settings.json 必须是对象")
	}
	routines, _ := obj["routines"].(map[string]any)
	if routines == nil {
		routines = map[string]any{}
		obj["routines"] = routines
	}
	row, _ := routines[name].(map[string]any)
	if row == nil {
		row = map[string]any{}
		routines[name] = row
	}
	if p.Enabled != nil {
		row["enabled"] = *p.Enabled
	}
	if p.Every != "" {
		row["every"] = p.Every
	}
	if p.Harness != "" {
		row["cli"] = p.Harness
	}
	if p.Model != nil {
		row["model"] = *p.Model
	}
	if p.Prompt != nil {
		row["prompt"] = strings.TrimSpace(*p.Prompt)
	}
	if p.WorkspaceID != nil {
		row["repo"] = *p.WorkspaceID
	}
	return localfile.WriteJSONAtomic(path, obj)
}

type CreateInput struct {
	Name        string `json:"name"`
	Prompt      string `json:"prompt"`
	Every       string `json:"every"`
	WorkspaceID string `json:"workspaceID,omitempty"`
	Harness     string `json:"cli"`
	Model       string `json:"model,omitempty"`
}

// Create holds the scheduler lock through duplicate detection and atomic replacement.
func (r *Runtime) Create(ctx context.Context, input CreateInput) ([]Rule, error) {
	input.Name, input.Prompt = strings.TrimSpace(input.Name), strings.TrimSpace(input.Prompt)
	input.Model = strings.TrimSpace(input.Model)
	name, prompt := input.Name, input.Prompt
	if name == "" || prompt == "" {
		return nil, errors.New("请填写任务名称和任务内容")
	}
	if len([]rune(name)) > 80 || strings.ContainsAny(name, "\n\r\t") || name == "__proto__" || name == "constructor" || name == "prototype" {
		return nil, errors.New("请使用 80 字以内的单行任务名称，避免保留名称")
	}
	if len(prompt) > 90000 {
		return nil, errors.New("任务内容过长，请缩短后重试")
	}
	if err := validateEvery(input.Every); err != nil {
		return nil, err
	}
	b, err := r.invoke(ctx, map[string]any{"create": input}, true)
	if err != nil {
		return nil, err
	}
	var out struct {
		Rows  []Rule
		Error string
	}
	if err = json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	if out.Error != "" {
		return nil, errors.New(out.Error)
	}
	return out.Rows, nil
}

func validateEvery(every string) error {
	switch every {
	case "15m", "30m", "1h", "2h", "6h", "1d":
	default:
		if team.CalendarMinutes(every) == 0 {
			return errors.New("请使用支持的间隔或计划时间，如 30m、daily 09:00")
		}
	}
	return nil
}
