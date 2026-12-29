package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/pkg/localfile"
)

// CPU availability bounds admissions on all platforms. Linux also exposes
// the current load and available memory without starting a sampling process.
func (e teamExecutor) Capacity(limit int) int {
	n := runtime.GOMAXPROCS(0)
	limit = min(n, limit)
	if runtime.GOOS != "linux" {
		return limit
	}
	if data, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 0 {
			load, err := strconv.ParseFloat(fields[0], 64)
			if err == nil && load > float64(n) {
				limit = 1
			}
		}
	}
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		for line := range strings.SplitSeq(string(data), "\n") {
			var kb int
			if _, err := fmt.Sscanf(line, "MemAvailable: %d kB", &kb); err == nil {
				return min(limit, max(0, kb/(512*1024)))
			}
		}
	}
	return limit
}

func (a *Service) SyncTeamRules(ctx context.Context, id string) error {
	w, err := a.GetWorkspace(ctx, id)
	if err != nil {
		return err
	}
	if w.RemoteFS != nil {
		return errors.New("请选择本地项目")
	}
	s, err := a.TeamSnapshot(ctx)
	if err != nil {
		return err
	}
	const begin = "<!-- onecatch:team-rules -->"
	const end = "<!-- /onecatch:team-rules -->"
	var rules strings.Builder
	for _, m := range s.Memories {
		if !m.Approved || (m.WorkspaceID != "" && m.WorkspaceID != id) {
			continue
		}
		if m.MemberID != "" && domain.NormalizeMemoryCategory(m.Category) != domain.MemoryLessons {
			continue
		}
		if strings.Contains(m.Text, begin) || strings.Contains(m.Text, end) {
			return errors.New("记忆包含保留标记")
		}
		rules.WriteString("- " + m.Text + "\n")
	}
	block := begin + "\n## 已确认的团队偏好\n\n" + rules.String() + end
	// Only update rule files that already exist in the repository; if neither
	// AGENTS.md nor CLAUDE.md exists yet, create AGENTS.md only so we never
	// leave an unwanted untracked CLAUDE.md behind.
	var targets []string
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		path := filepath.Join(w.Path, name)
		if _, err := os.Lstat(path); err == nil {
			targets = append(targets, name)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if len(targets) == 0 {
		targets = []string{"AGENTS.md"}
	}
	for _, name := range targets {
		path := filepath.Join(w.Path, name)
		info, err := os.Lstat(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if info != nil && (!info.Mode().IsRegular() || info.Size() > 2<<20) {
			return fmt.Errorf("不能更新 %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		old := string(data)
		start := strings.Index(old, begin)
		stop := strings.Index(old, end)
		var next string
		switch {
		case start < 0 && stop < 0:
			next = old + "\n" + block + "\n"
		case start >= 0 && stop > start && strings.Count(old, begin) == 1 && strings.Count(old, end) == 1:
			next = old[:start] + block + old[stop+len(end):]
		default:
			return fmt.Errorf("%s 中团队段落标记不完整", path)
		}
		if old != next {
			if err := localfile.WriteTextAtomic(path, next); err != nil {
				return err
			}
			if info != nil {
				if err := os.Chmod(path, info.Mode().Perm()); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Explicit repairs can run even when automatic scheduling is paused.
func (a *Service) RepairTeamGoal(ctx context.Context, id string) error {
	return a.team.RequestRepair(ctx, id)
}
func (a *Service) SetTeamAutoRepair(ctx context.Context, on bool) error {
	return a.team.SetAutoRepair(ctx, on)
}
func (e teamExecutor) PrepareRepair(ctx context.Context, j domain.Job) (string, error) {
	prompt := fmt.Sprintf("诊断这个项目中的失败任务，检查可复现的根因，在当前工作区内修复并验证。若故障属于系统安装、登录或服务配置，说明具体人工处理步骤。\n目标：%s\n任务 ID：%s\n故障：%s\n运行摘要：%s", j.Title, j.TaskID, j.Error, j.Summary)
	j.Title = "故障诊修 · " + j.Title
	j.Prompt = prompt
	j.WorkflowID = "single_agent"
	j.Context = domain.HardGatePromptNote(nil)
	return e.prepare(ctx, j, true)
}
func (e teamExecutor) StartRepair(ctx context.Context, id string) error { return e.Dispatch(ctx, id) }
