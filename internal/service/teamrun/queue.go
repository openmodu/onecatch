package teamrun

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	access "github.com/openmodu/onecatch/internal/domain/sandbox"
	"github.com/openmodu/onecatch/internal/domain/team"
	repoteam "github.com/openmodu/onecatch/internal/repo/team"
	"github.com/openmodu/onecatch/internal/repo/workspacelock"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
	"github.com/openmodu/onecatch/pkg/localfile"
)

type Queue struct {
	root                 string
	ctx                  context.Context
	engine               Engine
	config, transactions *repoteam.Store
	leases               *workspacelock.Manager
	capacity             func(int) int
	mu                   sync.Mutex
	closed               bool
	wg                   sync.WaitGroup
	// Registered at admission and removed at completion, both under locked.
	running map[string]activeTurn
}

type activeTurn struct {
	stop       context.CancelFunc
	fullAccess chan struct{}
}

func New(ctx context.Context, root string, engine Engine, capacity func(int) int) *Queue {
	dir := filepath.Join(root, "team")
	return &Queue{
		root: dir, ctx: ctx, engine: engine, capacity: capacity,
		config: repoteam.New(root), transactions: repoteam.New(dir),
		leases:  workspacelock.New(filepath.Join(dir, "leases")),
		running: make(map[string]activeTurn),
	}
}

func (q *Queue) Close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.wg.Wait()
}

func IsSession(id string) bool { return strings.HasPrefix(id, "ts_") && localfile.ValidID(id) }

const projectSessionPrefix = "ts_p_"

// Only the project ID is indexed globally. Old sessions and team-wide tasks
// retain their flat paths. A missing project index never falls back to them.
func (q *Queue) projectIndex(id string) string {
	return filepath.Join(q.root, "session-index", id+".json")
}

func (q *Queue) sessionBase(id string) (base, project string, err error) {
	if !IsSession(id) {
		return "", "", errors.New("无效的团队会话")
	}
	if !strings.HasPrefix(id, projectSessionPrefix) {
		return filepath.Join(q.root, "sessions", id), "", nil
	}
	if err := localfile.ReadJSON(q.projectIndex(id), &project); err != nil {
		return "", "", err
	}
	if !localfile.ValidID(project) {
		return "", "", errors.New("无效的团队项目")
	}
	return filepath.Join(q.root, "projects", project, "sessions", id), project, nil
}

func (q *Queue) marker(id string) string { return filepath.Join(q.root, "pending", id) }

func (q *Queue) Read(id string) (Session, error) {
	var s Session
	base, project, err := q.sessionBase(id)
	if err != nil {
		return s, err
	}
	if err := localfile.ReadJSON(base+".json", &s); err != nil {
		return s, err
	}
	if s.ID != id || project != "" && project != s.WorkspaceID {
		return Session{}, errors.New("团队会话标识不匹配")
	}
	return s, nil
}

func (q *Queue) save(s Session) error {
	s.Updated = time.Now().UTC()
	base, _, err := q.sessionBase(s.ID)
	if err != nil {
		return err
	}
	return localfile.WriteJSONAtomic(base+".json", s)
}

func (q *Queue) Prepare(j team.Job, path string, repair bool) (string, error) {
	if _, err := Lookup(j.WorkflowID); err != nil {
		return "", err
	}
	if err := team.Validate(j); err != nil {
		return "", err
	}
	if j.Harness == "" {
		j.Harness = "codex"
	}
	if !agentrun.Runtime(j.Harness).Valid() || path == "" {
		return "", errors.New("团队 Agent 或工作目录无效")
	}
	prefix := "ts_"
	if j.WorkspaceID != team.RoutineWorkspace {
		if !localfile.ValidID(j.WorkspaceID) {
			return "", errors.New("无效的团队项目")
		}
		prefix = projectSessionPrefix
	}
	now := time.Now().UTC()
	s := Session{ProactiveScan: j.Source == "autonomous-scan", Delivery: j.Delivery, ID: prefix + rand.Text(), JobID: j.ID, Title: j.Title, Goal: j.Prompt, WorkspaceID: j.WorkspaceID, Path: path, Policy: j.WorkflowID, Harness: j.Harness, Model: j.Model, Sandbox: j.Sandbox, Context: j.Context, Status: "ready", Created: now, Updated: now, Pending: []Turn{{Instruction: j.Prompt, At: now}}, Repair: repair}
	// Keep separate dispatch logs while resuming the native Agent thread.
	// The next model can use that thread within the same runtime and permissions.
	if !repair && j.Delivery == nil && IsSession(j.PreviousTaskID) {
		prev, err := q.Read(j.PreviousTaskID)
		sameRule := j.RoutineTask != "" && j.Source != "" && (prev.RoutineSource == j.Source || prev.RoutineSource == "" && j.WorkspaceID == team.RoutineWorkspace)
		if err == nil && !prev.Repair && prev.Status == "completed" && len(prev.Pending) == 0 &&
			prev.Path == s.Path && prev.WorkspaceID == s.WorkspaceID && prev.Policy == s.Policy &&
			prev.Harness == s.Harness && prev.Sandbox == s.Sandbox &&
			(prev.JobID == s.JobID || sameRule) {
			s.AgentSession = prev.AgentSession
		}
	}
	if j.WorkspaceID == team.RoutineWorkspace {
		if j.Source == team.WorkflowCoachSource {
			s.ConfigurationTask = j.RoutineTask
		}
		if j.Source == "owner@chat" {
			s.ConfigurationTask = j.ID
		}
	}
	if j.RoutineTask != "" {
		s.RoutineSource = j.Source
	}
	if prefix == projectSessionPrefix {
		if err := localfile.WriteJSONExclusive(q.projectIndex(s.ID), j.WorkspaceID); err != nil {
			return "", err
		}
	}
	base, _, err := q.sessionBase(s.ID)
	if err == nil {
		err = localfile.WriteJSONExclusive(base+".json", s)
	}
	if err != nil && prefix == projectSessionPrefix {
		_ = os.Remove(q.projectIndex(s.ID))
	}
	return s.ID, err
}

// The transaction covers metadata only. An agent holds a session lease, never
// a project lock. Markers bound each scan to queued and running sessions.
func (q *Queue) locked(ctx context.Context, fn func() error) error {
	for {
		release, err := q.transactions.Lock(ctx)
		if err == nil {
			defer release()
			return fn()
		}
		if !errors.Is(err, workspacelock.ErrLocked) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(15 * time.Millisecond):
		}
	}
}

func (q *Queue) Enqueue(ctx context.Context, id, instruction string, override bool) error {
	return q.EnqueueWithAttachments(ctx, id, instruction, nil, override)
}

func (q *Queue) EnqueueSystem(ctx context.Context, id, instruction string, override bool) error {
	// Scheduler wake-ups and approval decisions are not editable user messages.
	return q.enqueue(ctx, id, instruction, nil, override, true)
}

func (q *Queue) EnqueueWithAttachments(ctx context.Context, id, instruction string, attachments []string, override bool) error {
	return q.enqueue(ctx, id, instruction, attachments, override, false)
}

func (q *Queue) enqueue(ctx context.Context, id, instruction string, attachments []string, override, system bool) error {
	err := q.locked(ctx, func() error {
		s, err := q.Read(id)
		if err != nil {
			return err
		}
		if s.Status == "cancelling" {
			return errors.New("正在取消任务，请等任务停止后再追加指令")
		}
		if s.DshResume != nil && s.Status == "paused" {
			return errors.New("上一条消息未发送，请先恢复 DSH 会话或取消任务")
		}
		if s.Delivery != nil && (s.Delivery.Stage == "publish" || s.Delivery.Stage == "checks") && (instruction != "" || len(attachments) > 0) {
			return errors.New("系统交付步骤不接受追加消息，请打开开发任务")
		}
		if instruction == "" && len(attachments) == 0 {
			if s.Status != "ready" {
				return errors.New("任务已经派发")
			}
		} else {
			if strings.TrimSpace(instruction) == "" && len(attachments) > 0 {
				instruction = "请查看附件图片"
			}
			if strings.TrimSpace(instruction) == "" || len(instruction) > 100000 || s.Status == "ready" {
				return errors.New("无效的团队指令")
			}
			if override && s.Status != "paused" {
				return errors.New("决定已失效")
			}
			next := Turn{ID: rand.Text(), System: system, Instruction: instruction, Attachments: append([]string(nil), attachments...), Override: override, At: time.Now().UTC()}
			if s.Status == "running" || s.Status == "queued" {
				s.Pending = append(s.Pending, next)
			} else {
				// Resolve a pause before delivering messages queued during the preceding turn.
				s.BeforeQueue = s.Status
				s.Pending = append([]Turn{next}, s.Pending...)
			}
		}
		if s.Status != "running" {
			s.Status = "queued"
		}
		if err := localfile.WriteTextAtomic(q.marker(id), ""); err != nil {
			return err
		}
		return q.save(s)
	})
	if err != nil {
		return err
	}
	// The instruction is durable. A failed admission is retried on the next tick.
	_ = q.Pump(ctx)
	return nil
}

var ErrNotLocal = errors.New("当前进程未持有此团队任务，请检查团队后台服务")

// Cancel stops this dispatch, including any queued follow-ups. Only the
// lease owner may signal a running agent. Its lease still counts against
// capacity until Run returns, even if shutdown takes several seconds.
func (q *Queue) Cancel(ctx context.Context, id string, attempt int) error {
	return q.locked(ctx, func() error {
		s, err := q.Read(id)
		if err != nil {
			return err
		}
		if s.Attempt != attempt {
			return errors.New("任务轮次已变化，请刷新后再取消")
		}
		switch s.Status {
		case "cancelled", "cancelling":
			return nil
		case "running":
			stop := q.running[id].stop
			if stop == nil {
				return ErrNotLocal
			}
			s.Status, s.Summary = "cancelling", "正在取消任务"
			s.Pending = nil
			if err := q.save(s); err != nil {
				return err
			}
			stop()
			return nil
		case "ready", "queued", "waiting", "paused", "delegated":
			s.cancel()
			if err := q.save(s); err != nil {
				return err
			}
			if err := os.Remove(q.marker(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return nil
		default:
			return errors.New("任务已结束，无法取消")
		}
	})
}

func (q *Queue) SetSandbox(ctx context.Context, id, sandbox string) error {
	sandbox = strings.TrimSpace(sandbox)
	if !access.Valid(sandbox) {
		return errors.New("团队任务权限无效")
	}
	return q.locked(ctx, func() error {
		s, err := q.Read(id)
		if err != nil {
			return err
		}
		if s.Status == "cancelling" {
			return errors.New("正在取消任务，请稍后再切换权限")
		}
		if s.Sandbox == sandbox {
			return nil
		}
		policy, err := Lookup(s.Policy)
		if err != nil {
			return err
		}
		if s.Delivery.FixedSandbox() {
			return errors.New("交付步骤的权限已固定")
		}
		if policy.ReadOnly && sandbox != "read-only" {
			return errors.New("该执行策略仅允许只读访问")
		}
		var grant chan struct{}
		if s.Status == "running" {
			// The process sandbox cannot be tightened once launched.
			if sandbox != "full" {
				return errors.New("运行中只能开启完全访问，其他权限请在本轮结束后切换")
			}
			grant = q.running[id].fullAccess
			if grant == nil {
				return ErrNotLocal
			}
		}
		s.Sandbox = sandbox
		if err := q.save(s); err != nil {
			return err
		}
		// Publish only after persistence. The closed channel also covers
		// calls arriving between dispatch and the first permission prompt.
		if grant != nil {
			close(grant)
		}
		return nil
	})
}

func (q *Queue) Pump(ctx context.Context) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed || q.ctx.Err() != nil {
		return context.Canceled
	}
	return q.locked(ctx, func() error {
		entries, err := os.ReadDir(filepath.Join(q.root, "pending"))
		if errors.Is(err, os.ErrNotExist) || (len(entries) == 0 && err == nil) {
			return nil
		}
		if err != nil {
			return err
		}
		config, err := q.config.Load()
		if err != nil {
			return err
		}
		limit := config.MaxActive
		if limit < 1 {
			limit = 2
		}
		if q.capacity != nil {
			limit = q.capacity(limit)
		}
		var waiting []Session
		for _, entry := range entries {
			id := entry.Name()
			if !IsSession(id) {
				continue
			}
			s, err := q.Read(id)
			if err != nil {
				return err
			}
			switch s.Status {
			case "running", "cancelling":
				release, err := q.leases.Acquire(ctx, id, q.root, id)
				if errors.Is(err, workspacelock.ErrLocked) {
					limit--
					continue
				}
				if err != nil {
					return err
				}
				_ = release()
				// Replaying after a crash could repeat side effects.
				if s.Status == "cancelling" {
					s.cancel()
				} else {
					s.Status = "failed"
					s.DshResume = nil
					s.Summary = "执行被中断，请核对已有变更后再继续"
					if len(s.Pending) > 0 {
						s.Pending = s.Pending[1:]
					}
				}
				if err = q.save(s); err != nil {
					return err
				}
			case "queued":
				if len(s.Pending) == 0 {
					return errors.New("团队队列缺少指令")
				}
				if s.DshResume != nil && time.Now().Before(s.DshResume.Next) {
					continue
				}
				if !config.Paused || s.Repair {
					waiting = append(waiting, s)
				}
				continue
			}
			if err := os.Remove(q.marker(id)); err != nil {
				return err
			}
		}
		slices.SortStableFunc(waiting, func(a, b Session) int { return a.Pending[0].At.Compare(b.Pending[0].At) })
		for _, s := range waiting {
			if limit <= 0 {
				break
			}
			release, err := q.leases.Acquire(ctx, s.ID, q.root, s.ID)
			if err != nil {
				return err
			}
			s.Status = "running"
			s.BeforeQueue = ""
			if s.DshResume == nil {
				s.Attempt++
				if s.Attempt > 1 {
					s.History = append(s.History, team.FeedItem{ID: fmt.Sprintf("turn/%s/%d", s.ID, s.Attempt), Kind: "owner", Text: s.Pending[0].Instruction, At: s.Pending[0].At})
				}
			} else {
				s.Summary = ""
			}
			s.Reports = nil
			s.Wait = nil
			if err = q.save(s); err != nil {
				_ = release()
				return err
			}
			limit--
			runCtx, stop := context.WithCancel(q.ctx)
			grant := make(chan struct{})
			q.running[s.ID] = activeTurn{stop: stop, fullAccess: grant}
			q.wg.Add(1)
			go func() {
				defer q.wg.Done()
				defer release()
				defer stop()
				q.execute(runCtx, s, config.ExtraGates, grant)
			}()
		}
		return nil
	})
}

func (q *Queue) execute(ctx context.Context, s Session, extra []string, grant <-chan struct{}) {
	req, err := s.request(extra)
	req.FullAccessGranted = grant
	var result agentrun.Result
	var resumeRejected bool
	if err == nil {
		var f *os.File
		var base string
		base, _, err = q.sessionBase(s.ID)
		if err == nil {
			f, err = os.OpenFile(base+".jsonl", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		}
		if err == nil {
			var mu sync.Mutex
			var logErr error
			var hasMessage, agentEvent bool
			enc := json.NewEncoder(f)
			write := func(owner bool, e agentrun.Event) {
				mu.Lock()
				defer mu.Unlock()
				if logErr != nil {
					return
				}
				agentEvent = agentEvent || !owner
				if e.At.IsZero() {
					e.At = time.Now().UTC()
				}
				// An interrupted turn may never return a Result. Save the native
				// ID now, merging any messages queued since the turn began.
				if !owner && e.Kind == agentrun.KindStarted && e.Text != "" && e.Text != s.AgentSession {
					logErr = q.locked(context.Background(), func() error {
						current, err := q.Read(s.ID)
						if err != nil {
							return err
						}
						current.AgentSession = e.Text
						return q.save(current)
					})
					if logErr != nil {
						return
					}
					s.AgentSession = e.Text
				}
				if !owner && e.Kind == agentrun.KindMessage && e.Text != "" {
					hasMessage = true
				}
				e.Raw = ""
				if e.UserInputResponse != nil {
					response := *e.UserInputResponse
					response.Answers = map[string]string{}
					if e.UserInput != nil {
						for _, question := range e.UserInput.Questions {
							if !question.IsSecret {
								response.Answers[question.ID] = e.UserInputResponse.Answers[question.ID]
							}
						}
					}
					e.UserInputResponse = &response
				}
				logErr = enc.Encode(Record{s.Attempt, owner, e})
			}
			if s.DshResume == nil {
				write(true, agentrun.Event{Kind: agentrun.KindMessage, Text: s.Pending[0].Instruction, Attachments: s.Pending[0].Attachments, At: s.Pending[0].At})
			}
			if logErr == nil && ctx.Err() == nil {
				result, err = q.engine.Run(ctx, req, func(e agentrun.Event) { write(false, e) })
			}
			if ctx.Err() == nil && !hasMessage && result.FinalMessage != "" {
				write(false, agentrun.Event{Kind: agentrun.KindMessage, Text: result.FinalMessage})
			}
			closeErr := f.Close()
			resumeRejected = req.Runtime == agentrun.RuntimeDsh && req.ResumeSessionID != "" &&
				errors.Is(err, agentrun.ErrDshSessionBusy) && !agentEvent && !result.Succeeded &&
				result.SessionID == "" && logErr == nil && closeErr == nil
			err = errors.Join(err, logErr, closeErr)
		}
	}
	// New owner messages may have arrived while the agent was running.
	_ = q.locked(context.Background(), func() error {
		delete(q.running, s.ID)
		current, readErr := q.Read(s.ID)
		if readErr != nil {
			return readErr
		}
		if resumeRejected && current.Status == "running" && ctx.Err() == nil {
			current.deferDshResume(time.Now().UTC())
			if err := q.save(current); err != nil || current.Status == "queued" {
				return err
			}
			return os.Remove(q.marker(s.ID))
		}
		current.finish(result, err)
		if len(current.Pending) > 0 {
			current.Pending = current.Pending[1:]
			if len(current.Pending) > 0 && current.Status == "completed" {
				current.Status = "queued"
			}
		}
		current.History = append(current.History, team.FeedItem{ID: fmt.Sprintf("result/%s/%d", s.ID, s.Attempt), Kind: "result", Text: current.Summary, At: time.Now().UTC()})
		// Keep the task preview bounded. The event log retains every turn.
		if len(current.History) > 40 {
			current.History = current.History[len(current.History)-40:]
		}
		if saveErr := q.save(current); saveErr != nil {
			return saveErr
		}
		if current.Status != "queued" {
			return os.Remove(q.marker(s.ID))
		}
		return nil
	})
}

func (q *Queue) Records(id string, offset int64) ([]Record, int64, error) {
	if !IsSession(id) || offset < 0 {
		return nil, offset, errors.New("无效的团队记录")
	}
	base, _, err := q.sessionBase(id)
	if err != nil {
		return nil, offset, err
	}
	f, err := os.Open(base + ".jsonl")
	if errors.Is(err, os.ErrNotExist) {
		return nil, offset, nil
	}
	if err != nil {
		return nil, offset, err
	}
	defer f.Close()
	if _, err = f.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, err
	}
	r := bufio.NewReader(f)
	var records []Record
	for {
		line, err := r.ReadBytes('\n')
		if err == io.EOF {
			return records, offset, nil
		}
		if err != nil {
			return nil, offset, err
		}
		var rec Record
		if err = json.Unmarshal(line, &rec); err != nil {
			return nil, offset, fmt.Errorf("团队记录损坏: %w", err)
		}
		records = append(records, rec)
		offset += int64(len(line))
	}
}
