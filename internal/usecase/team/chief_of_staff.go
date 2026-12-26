package team

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
)

const autoBriefingCooldown = 12 * time.Hour

const chiefOfStaffBriefingPrompt = `执行一次只读项目巡检，为老板整理一份具体、可立即执行的候选行动菜单（参照 Chief of Staff 规则）：
1. 核对当前重心（Focus 记忆）、未完成或失败的团队任务、工作区 git status / 近期提交；如本机已登录 gh，可只读查看近期 Open PR、Issue 和失败 CI。
2. 绝不问开放问题（不要问“接下来想做什么？”）。
3. 只挑选 1–5 条有新证据、高价值的候选行动，按优先级排序，每条格式：
   N. [角色] 标题 — 预期产出 / 为什么现在做
4. 若存在值得老板选定推进的事项，返回 verdict="ask_human"：
   - summary 简明列出候选清单和依据；
   - team.options 给出 2–4 个一键选项（例如推荐组合 "1, 2（推荐）"、单项选项、以及 "暂不执行"），把推荐项放第一位；
   - team.recommendation 填推荐选项原文。
5. 若项目状态干净且没有值得打扰的新事项，直接返回 verdict="pass"，用一句话说明“当前无须介入的新事项”，不要发决策卡。
6. 老板在决策卡回复所选编号后，在恢复轮次中直接返回 verdict="delegate" 并在 team.followups 为每个选中项创建自包含子任务（指定合适的 memberId，如 lead / engineer / reviewer / researcher），不做额外实现。`

func (u *Usecase) SetAutoBriefing(ctx context.Context, on bool) error {
	return u.change(ctx, func(s *domain.State) error {
		s.AutoBriefing = on
		u.audit(s, "briefing.policy", "team", strings.TrimSpace(map[bool]string{true: "enabled", false: "disabled"}[on]))
		return nil
	})
}

// RequestBriefing queues an on-demand read-only Chief of Staff scan for the given workspace.
func (u *Usecase) RequestBriefing(ctx context.Context, workspaceID string) (domain.Job, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return domain.Job{}, errors.New("请先选择一个项目再启动幕僚长巡检")
	}
	var created domain.Job
	err := u.change(ctx, func(s *domain.State) error {
		if hasOpenBriefing(*s, workspaceID) {
			return errors.New("该项目已有进行中的幕僚长巡检或待回复菜单，请先处理")
		}
		if len(s.Jobs) >= 2000 {
			return errors.New("目标已达 2000 条，请整理历史目标")
		}
		job, err := u.buildBriefingJob(*s, workspaceID)
		if err != nil {
			return err
		}
		if err := u.executor.Validate(ctx, job); err != nil {
			return err
		}
		s.Jobs = append([]domain.Job{job}, s.Jobs...)
		s.LastBriefingAt = u.now().UTC()
		u.audit(s, "briefing.requested", job.ID, job.Title)
		created = job
		return nil
	})
	return created, err
}

func (u *Usecase) buildBriefingJob(s domain.State, workspaceID string) (domain.Job, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return domain.Job{}, err
	}
	memberID := ""
	harness := "codex"
	for _, m := range s.Members {
		if m.ID == "chief-of-staff" && m.Enabled {
			memberID = m.ID
			if strings.TrimSpace(m.Harness) != "" {
				harness = m.Harness
			}
			break
		}
	}
	if memberID == "" {
		memberID = defaultLeadMember(s)
		harness = memberHarness(s, memberID)
	}
	now := u.now().UTC()
	return domain.Job{
		ID:          "team_" + hex.EncodeToString(b[:]),
		Kind:        "briefing",
		Title:       "幕僚长项目巡检",
		Prompt:      chiefOfStaffBriefingPrompt,
		WorkspaceID: workspaceID,
		WorkflowID:  "team_chief_of_staff",
		MemberID:    memberID,
		Harness:     harness,
		Sandbox:     "read-only",
		Enabled:     true,
		NextRun:     now,
		CreatedAt:   now,
		Status:      "scheduled",
	}, nil
}

func hasOpenBriefing(s domain.State, workspaceID string) bool {
	briefingJobs := map[string]bool{}
	for _, j := range s.Jobs {
		if j.Kind != "briefing" {
			continue
		}
		if workspaceID != "" && j.WorkspaceID != workspaceID {
			continue
		}
		briefingJobs[j.ID] = true
		if j.Status == "scheduled" || domain.Busy(j.Status) {
			return true
		}
	}
	for _, d := range s.Decisions {
		if !d.Applied && !d.Closed && briefingJobs[d.JobID] {
			return true
		}
	}
	return false
}

// maybeScheduleAutoBriefing triggers one idle read-only Chief of Staff scan when
// auto-briefing is enabled, the fleet is idle, no briefing menu is already open,
// and the 12-hour cooldown has elapsed.
func (u *Usecase) maybeScheduleAutoBriefing(ctx context.Context, s *domain.State) bool {
	if s.Paused || !s.AutoBriefing || len(s.Jobs) >= 2000 {
		return false
	}
	now := u.now().UTC()
	if !s.LastBriefingAt.IsZero() && now.Sub(s.LastBriefingAt) < autoBriefingCooldown {
		return false
	}
	for _, j := range s.Jobs {
		if domain.Busy(j.Status) || j.Status == "scheduled" {
			return false
		}
	}
	if hasOpenBriefing(*s, "") {
		return false
	}
	workspaceID := ""
	for _, j := range s.Jobs {
		if j.WorkspaceID != "" {
			workspaceID = j.WorkspaceID
			break
		}
	}
	if workspaceID == "" {
		return false
	}
	job, err := u.buildBriefingJob(*s, workspaceID)
	if err != nil {
		return false
	}
	if err := u.executor.Validate(ctx, job); err != nil {
		return false
	}
	s.Jobs = append([]domain.Job{job}, s.Jobs...)
	s.LastBriefingAt = now
	u.audit(s, "briefing.auto", job.ID, job.Title)
	return true
}
