package team

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	domain "github.com/openmodu/onecatch/internal/domain/team"
)

type fakeBrainRunner struct {
	reply string
	err   error
	seen  string
}

func (f *fakeBrainRunner) Plan(_ context.Context, prompt string) (string, error) {
	f.seen = prompt
	return f.reply, f.err
}

type brainTestExecutor struct {
	seq      int
	observed map[string]Observation
}

func (e *brainTestExecutor) Validate(context.Context, domain.Job) error { return nil }
func (e *brainTestExecutor) Cancel(_ context.Context, id string, _ *int) error {
	e.observed[id] = Observation{Status: "cancelled", RunID: id}
	return nil
}
func (e *brainTestExecutor) Prepare(context.Context, domain.Job) (string, error) {
	e.seq++
	id := fmt.Sprintf("task_%d", e.seq)
	e.observed[id] = Observation{Status: "ready"}
	return id, nil
}
func (e *brainTestExecutor) Dispatch(_ context.Context, id string) error {
	e.observed[id] = Observation{Status: "queued"}
	return nil
}
func (e *brainTestExecutor) Inspect(_ context.Context, id string) (Observation, error) {
	return e.observed[id], nil
}
func (e *brainTestExecutor) Resume(_ context.Context, id, _ string) error {
	obs := e.observed[id]
	obs.Status = "running"
	e.observed[id] = obs
	return nil
}
func (e *brainTestExecutor) PollWait(context.Context, string) (bool, error) { return false, nil }

func TestBrainCreatesGoalAndSavesMemoryFromChat(t *testing.T) {
	repo := &memoryRepo{s: domain.State{Version: 1, Members: domain.DefaultMembers()}}
	exec := &brainTestExecutor{observed: map[string]Observation{}}
	u := New(repo, exec)
	brain := &fakeBrainRunner{
		reply: "```json\n{\"reply\":\"已安排协调员检查 CI，并记下了你的测试原则。\",\"actions\":[{\"type\":\"create_goal\",\"title\":\"排查 CI 失败\",\"prompt\":\"检查最近失败的 CI 日志并给出修复方案\",\"workspaceId\":\"ws1\",\"sandbox\":\"workspace-write\"},{\"type\":\"save_memory\",\"category\":\"principles\",\"text\":\"提交前先跑 go test -race\"}]}\n```",
	}

	reply, err := u.Chat(context.Background(), domain.BrainRequest{
		Text:        "帮我查下 CI 为啥挂了，顺便记住以后提交前都要跑 go test -race",
		WorkspaceID: "ws1",
		Sandbox:     "workspace-write",
		Workspaces:  []domain.BrainWorkspace{{ID: "ws1", Name: "OneCatch", Path: "/repo"}},
	}, brain)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reply.Reply, "已安排协调员") || len(reply.Actions) != 2 {
		t.Fatalf("unexpected reply: %+v", reply)
	}
	if !strings.Contains(brain.seen, "OneCatch") {
		t.Fatalf("brain prompt missing workspace context")
	}
	if len(repo.s.Jobs) != 1 || repo.s.Jobs[0].Title != "排查 CI 失败" || repo.s.Jobs[0].WorkflowID != "team_lead" {
		t.Fatalf("expected team_lead goal created, got: %+v", repo.s.Jobs)
	}
	if len(repo.s.Memories) != 1 || !repo.s.Memories[0].Approved || repo.s.Memories[0].Category != domain.MemoryPrinciples || repo.s.Memories[0].Text != "提交前先跑 go test -race" {
		t.Fatalf("expected approved principles memory saved, got: %+v", repo.s.Memories)
	}
	if len(repo.s.Feed) != 2 || repo.s.Feed[0].Kind != "owner" || repo.s.Feed[1].Kind != "brain" {
		t.Fatalf("expected owner + brain feed entries, got: %+v", repo.s.Feed)
	}
}

func TestBrainDirectDecisionReplySkipsModel(t *testing.T) {
	decision := domain.Decision{
		ID:        "decision_abc",
		ReportKey: "run1/step1/1",
		JobID:     "job1",
		TaskID:    "task1",
		RunID:     "run1",
		Question:  "是否保留旧版配置兼容？",
		Options:   []string{"A：保留一个版本", "B：直接删除"},
	}
	repo := &memoryRepo{s: domain.State{Version: 1, Decisions: []domain.Decision{decision}}}
	exec := &brainTestExecutor{observed: map[string]Observation{
		"task1": {
			Status: "paused",
			RunID:  "run1",
			Reports: []domain.ReportEvent{{
				Key:      "run1/step1/1",
				RunID:    "run1",
				Verdict:  "ask_human",
				Question: decision.Question,
			}},
		},
	}}
	u := New(repo, exec)
	brain := &fakeBrainRunner{err: errors.New("should not call model")}

	reply, err := u.Chat(context.Background(), domain.BrainRequest{Text: "A"}, brain)
	if err != nil {
		t.Fatal(err)
	}
	if brain.seen != "" {
		t.Fatal("bare decision shorthand should not invoke brain model")
	}
	if !repo.s.Decisions[0].Applied || repo.s.Decisions[0].Answer != "A：保留一个版本" {
		t.Fatalf("decision not applied: %+v", repo.s.Decisions[0])
	}
	if !strings.Contains(reply.Reply, "A：保留一个版本") {
		t.Fatalf("unexpected reply: %+v", reply)
	}
}

func TestBrainPlainTextAndOutcomeFeedQuietness(t *testing.T) {
	repo := &memoryRepo{s: domain.State{Version: 1, Members: domain.DefaultMembers()}}
	exec := &brainTestExecutor{observed: map[string]Observation{}}
	u := New(repo, exec)
	brain := &fakeBrainRunner{reply: "目前没有正在运行的任务。"}

	reply, err := u.Chat(context.Background(), domain.BrainRequest{Text: "现在有任务在跑吗？"}, brain)
	if err != nil {
		t.Fatal(err)
	}
	if reply.Reply != "目前没有正在运行的任务。" {
		t.Fatalf("expected plain text fallback, got: %+v", reply)
	}

	job, err := u.Add(context.Background(), domain.Job{
		Title:       "补全回归测试",
		Prompt:      "检查测试覆盖",
		WorkspaceID: "ws1",
		WorkflowID:  "single_agent",
		Harness:     "codex",
		Sandbox:     "workspace-write",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	taskID := repo.s.Jobs[0].TaskID
	exec.observed[taskID] = Observation{Status: "running", RunID: "r1"}
	if err := u.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, item := range repo.s.Feed {
		if item.Kind == "result" {
			t.Fatalf("running state should stay quiet, got feed item: %+v", item)
		}
	}
	exec.observed[taskID] = Observation{Status: "completed", RunID: "r1", Summary: "全部测试通过"}
	if err := u.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	results := 0
	for _, item := range repo.s.Feed {
		if item.Kind == "result" && item.JobID == job.ID && strings.Contains(item.Text, "全部测试通过") {
			results++
		}
	}
	if results != 1 {
		t.Fatalf("expected 1 quiet result item in feed, got %d (%+v)", results, repo.s.Feed)
	}
}

func TestBrainScheduleUsesOneConfigurationTask(t *testing.T) {
	for _, sandbox := range []string{"read-only", "workspace-write"} {
		repo := &memoryRepo{s: domain.State{Version: 1, Members: domain.DefaultMembers()}}
		u := New(repo, &brainTestExecutor{})
		brain := &fakeBrainRunner{reply: `{"actions":[{"type":"create_goal","intervalMinutes":30,"title":"检查项目","prompt":"定期检查项目","workspaceId":"project","sandbox":"workspace-write"}]}`}
		_, err := u.Chat(context.Background(), domain.BrainRequest{Text: "每半小时检查项目", Sandbox: sandbox}, brain)
		if err != nil {
			t.Fatal(err)
		}
		if sandbox == "read-only" {
			if len(repo.s.Jobs) != 0 {
				t.Fatal("read-only request escalated")
			}
			continue
		}
		if len(repo.s.Jobs) != 1 {
			t.Fatal("configuration not delegated")
		}
		j := repo.s.Jobs[0]
		if j.WorkspaceID != domain.RoutineWorkspace || j.IntervalMinutes != 0 || j.Source != "owner@chat" || !strings.Contains(j.Prompt, "每半小时检查项目") {
			t.Fatalf("wrong job: %+v", j)
		}
	}
}

func TestBrainGoalAccessCeiling(t *testing.T) {
	for _, tc := range []struct{ owner, plan, want string }{
		{"full", "", "full"},
		{"full", "full", "full"},
		{"full", "read-only", "read-only"},
		{"workspace-write", "full", "workspace-write"},
		{"read-only", "full", "read-only"},
		{"", "full", "workspace-write"},
	} {
		repo := &memoryRepo{s: domain.State{Version: 1, Members: domain.DefaultMembers()}}
		u := New(repo, &brainTestExecutor{observed: map[string]Observation{}})
		brain := &fakeBrainRunner{reply: fmt.Sprintf(`{"actions":[{"type":"create_goal","title":"test","prompt":"check","workspaceId":"ws","sandbox":%q}]}`, tc.plan)}
		_, err := u.Chat(context.Background(), domain.BrainRequest{Text: "check", WorkspaceID: "ws", Sandbox: tc.owner}, brain)
		if err != nil || len(repo.s.Jobs) != 1 || repo.s.Jobs[0].Sandbox != tc.want {
			t.Fatalf("owner=%q plan=%q want=%q jobs=%+v err=%v", tc.owner, tc.plan, tc.want, repo.s.Jobs, err)
		}
	}
}
