package team

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
)

func (u *Usecase) audit(s *domain.State, kind, ref, text string) {
	if s.Daily == nil {
		s.Daily = map[string]map[string]int{}
		for _, old := range s.Audit {
			recordTeamDay(s, old.At, old.Kind)
		}
	}
	recordTeamDay(s, u.now(), kind)
	s.Audit = append(s.Audit, domain.Audit{At: u.now().UTC(), Kind: kind, Ref: ref, Text: text})
	if len(s.Audit) > 500 {
		s.Audit = s.Audit[len(s.Audit)-500:]
	}
}
func stableID(prefix, value string) string {
	return fmt.Sprintf("%s_%x", prefix, sha256.Sum256([]byte(value)))[:len(prefix)+25]
}
func (u *Usecase) Configure(ctx context.Context, autonomy string, maxActive int) error {
	return u.UpdatePolicy(ctx, PolicyPatch{Autonomy: &autonomy, MaxActive: &maxActive})
}

// PolicyPatch leaves omitted settings untouched, even when another process updates the team.
type PolicyPatch struct {
	Autonomy                        *string
	MaxActive                       *int
	Judge, AutoBriefing             *bool
	DeliveryProject                 string
	DeliveryGlobal, InheritDelivery bool
	Proactive, AutoPR               *bool
}

func (u *Usecase) updateDeliveryPolicy(s *domain.State, p PolicyPatch) error {
	id := p.DeliveryProject
	hasValues := p.Proactive != nil || p.AutoPR != nil
	if !p.DeliveryGlobal && id == "" && !hasValues && !p.InheritDelivery {
		return nil
	}
	if p.DeliveryGlobal == (id != "") || id == domain.RoutineWorkspace || id != strings.TrimSpace(id) {
		return errors.New("请选择全局默认或一个本地项目")
	}
	if p.InheritDelivery {
		if hasValues || p.DeliveryGlobal {
			return errors.New("恢复跟随全局时只能指定项目")
		}
		delete(s.DeliveryPolicies, id)
		u.audit(s, "delivery.inherit", id, "跟随全局")
		return nil
	}
	if !hasValues {
		return errors.New("请指定要更新的交付设置")
	}
	policy := s.DeliveryDefaults
	if !p.DeliveryGlobal {
		policy = s.DeliveryPolicyFor(id)
	}
	if p.Proactive != nil {
		policy.Proactive = *p.Proactive
	}
	if p.AutoPR != nil {
		policy.AutoPR = *p.AutoPR
	}
	if p.DeliveryGlobal {
		s.DeliveryDefaults = policy
		id = "team"
	} else {
		if s.DeliveryPolicies == nil {
			s.DeliveryPolicies = make(map[string]domain.DeliveryPolicy)
		}
		s.DeliveryPolicies[id] = policy
	}
	u.audit(s, "delivery.policy", id, fmt.Sprintf("proactive=%v autoPR=%v", policy.Proactive, policy.AutoPR))
	return nil
}

func (u *Usecase) UpdatePolicy(ctx context.Context, p PolicyPatch) error {
	if p.Autonomy != nil && !slices.Contains([]string{"onboarding", "assisted", "autonomous"}, *p.Autonomy) ||
		p.MaxActive != nil && (*p.MaxActive < 1 || *p.MaxActive > 16) {
		return errors.New("无效的自主等级或并发上限")
	}
	return u.change(ctx, func(s *domain.State) error {
		if err := u.updateDeliveryPolicy(s, p); err != nil {
			return err
		}
		if p.Autonomy != nil {
			s.Autonomy = *p.Autonomy
		}
		if p.MaxActive != nil {
			s.MaxActive = *p.MaxActive
		}
		if p.Autonomy != nil || p.MaxActive != nil {
			u.audit(s, "policy", "team", fmt.Sprintf("autonomy=%s maxActive=%d", s.Autonomy, s.MaxActive))
		}
		if p.Judge != nil {
			s.JudgeEnabled = *p.Judge
			u.audit(s, "judge.settings", "team", fmt.Sprint(s.JudgeEnabled))
		}
		if p.AutoBriefing != nil {
			s.AutoBriefing = *p.AutoBriefing
			u.audit(s, "briefing.policy", "team", map[bool]string{true: "enabled", false: "disabled"}[s.AutoBriefing])
		}
		return nil
	})
}

func (u *Usecase) SaveMember(ctx context.Context, m domain.Member) error {
	return u.saveMember(ctx, m, nil)
}

// SaveMemberIf checks the previous value inside the team transaction. A zero
// previous member means the ID must be new.
func (u *Usecase) SaveMemberIf(ctx context.Context, m, previous domain.Member) error {
	return u.saveMember(ctx, m, &previous)
}
func (u *Usecase) saveMember(ctx context.Context, m domain.Member, previous *domain.Member) error {
	m.Name = strings.TrimSpace(m.Name)
	m.Profile = strings.TrimSpace(m.Profile)
	if m.Name == "" || m.Harness == "" || len(m.Profile) > 16000 {
		return errors.New("成员需要名称、Harness，说明不能超过 16000 字节")
	}
	return u.change(ctx, func(s *domain.State) error {
		if m.ID == "" {
			m.ID = stableID("member", fmt.Sprint(u.now().UnixNano(), m.Name))
		}
		for i, old := range s.Members {
			if old.ID == m.ID {
				if previous != nil && old != *previous {
					return errors.New("成员已变更，请刷新后重试")
				}
				s.Members[i] = m
				u.audit(s, "member.updated", m.ID, m.Name)
				return nil
			}
		}
		if previous != nil && previous.ID != "" {
			return errors.New("成员已不存在")
		}
		if len(s.Members) >= 32 {
			return errors.New("成员数已达 32")
		}
		s.Members = append(s.Members, m)
		u.audit(s, "member.created", m.ID, m.Name)
		return nil
	})
}
func (u *Usecase) SaveMemory(ctx context.Context, m domain.Memory) error {
	m.Text = strings.TrimSpace(m.Text)
	if m.Text == "" || len(m.Text) > 16000 {
		return errors.New("记忆内容不能为空或超过 16000 字节")
	}
	m.Category = domain.NormalizeMemoryCategory(m.Category)
	return u.change(ctx, func(s *domain.State) error {
		m.Approved = true
		m.Source = "owner"
		m.UpdatedAt = u.now().UTC()
		if m.ID == "" {
			m.ID = stableID("memory", fmt.Sprint(u.now().UnixNano(), m.Text))
		}
		for i, old := range s.Memories {
			if old.ID == m.ID {
				u.audit(s, "memory.updated", m.ID, "之前："+old.Text+"\n现在："+m.Text)
				s.Memories[i] = m
				return nil
			}
		}
		if len(s.Memories) >= 200 {
			return errors.New("记忆已达 200 条，请先整理旧记录")
		}
		s.Memories = append(s.Memories, m)
		u.audit(s, "memory.created", m.ID, m.Text)
		return nil
	})
}
func (u *Usecase) MemoryAction(ctx context.Context, id, action string) error {
	return u.change(ctx, func(s *domain.State) error {
		for i := range s.Memories {
			m := &s.Memories[i]
			if m.ID != id {
				continue
			}
			switch action {
			case "approve":
				m.Approved = true
				m.UpdatedAt = u.now().UTC()
				u.audit(s, "memory.approved", id, m.Text)
			case "delete":
				u.audit(s, "memory.deleted", id, m.Text)
				s.Memories = append(s.Memories[:i], s.Memories[i+1:]...)
			default:
				return errors.New("invalid memory action")
			}
			return nil
		}
		return errors.New("记忆不存在")
	})
}
func (u *Usecase) ResolveDecision(ctx context.Context, id, answer string) error {
	return u.ResolveDecisionWithOptions(ctx, id, answer, false)
}

func (u *Usecase) ResolveDecisionWithOptions(ctx context.Context, id, answer string, unlockGates bool) error {
	answer = strings.TrimSpace(answer)
	if answer == "" || len(answer) > 16000 {
		return errors.New("请填写有效回答")
	}
	release, err := u.repo.Lock(ctx)
	if err != nil {
		return err
	}
	defer release()
	s, err := u.repo.Load()
	if err != nil {
		return err
	}
	for i := range s.Decisions {
		d := &s.Decisions[i]
		if d.ID != id {
			continue
		}
		return u.applyDecision(ctx, &s, d, answer, false, unlockGates)
	}
	return errors.New("决定不存在")
}

func (u *Usecase) applyDecision(ctx context.Context, s *domain.State, d *domain.Decision, answer string, automatic, unlockGates bool) error {
	if d.Applied || d.Closed {
		return errors.New("该决定已经提交")
	}
	observed, err := u.executor.Inspect(ctx, d.TaskID)
	if err != nil {
		return err
	}
	if observed.RunID != d.RunID || observed.Status != "paused" {
		return errors.New("对应运行已变化，请打开对话查看，旧决定不能发送到新轮次")
	}
	if !slices.ContainsFunc(observed.Reports, func(r domain.ReportEvent) bool { return r.Key == d.ReportKey && r.Verdict == "ask_human" }) {
		return errors.New("问题所属轮次已结束，请打开当前对话")
	}
	d.Automatic = automatic
	d.Answer = answer
	d.AnsweredAt = u.now().UTC()
	d.GateOverride = unlockGates && !automatic
	d.Error = ""
	if err := u.repo.Save(*s); err != nil {
		return err
	}
	source := "用户决定"
	if automatic {
		source = "按用户授权复用历史决定"
	}
	instruction := source + "：「" + d.Question + "」：" + answer
	// Noop closes the original card and appends the selected option text itself.
	for _, j := range s.Jobs {
		if j.ID == d.JobID && j.WorkspaceID == domain.RoutineWorkspace && (j.Source == domain.WorkflowCoachSource || j.Source == "owner@chat") {
			instruction = answer
			break
		}
	}
	if d.GateOverride {
		instruction += "\n（老板已明确批准本轮临时解锁可批准硬门控，仅对本次运行有效。）"
	}
	if resumer, ok := u.executor.(gateOverrideResumer); ok {
		err = resumer.ResumeWithGateOverride(ctx, d.TaskID, instruction, d.GateOverride, append([]string(nil), s.ExtraGates...))
	} else {
		err = u.executor.Resume(ctx, d.TaskID, instruction)
	}
	if err != nil {
		d.Error = err.Error()
	} else {
		d.Applied = true
		if d.ShadowAnswer != "" {
			agree := choice(d.ShadowAnswer) == choice(answer)
			d.ShadowAgreed = &agree
		}
		u.audit(s, "decision.answered", d.ID, d.Question+"\n"+answer)
	}
	if saveErr := u.repo.Save(*s); saveErr != nil {
		return saveErr
	}
	return err
}

func (u *Usecase) RepeatDecision(ctx context.Context, id string, on bool) error {
	return u.change(ctx, func(s *domain.State) error {
		for i := range s.Decisions {
			d := &s.Decisions[i]
			if d.ID == id && d.Applied && !d.Automatic {
				d.Repeat = on
				u.audit(s, "decision.rule", id, fmt.Sprint(on))
				return nil
			}
		}
		return errors.New("只能授权已由本人回答的问题")
	})
}

func (u *Usecase) repeatDecisions(ctx context.Context, s *domain.State) error {
	if s.Paused || s.Autonomy != "autonomous" {
		return nil
	}
	for i := range s.Decisions {
		d := &s.Decisions[i]
		if d.Closed || d.Applied || d.Answer != "" || d.ShadowAnswer == "" {
			continue
		}
		for k := i - 1; k >= 0; k-- {
			old := s.Decisions[k]
			if old.JobID != d.JobID || old.Question != d.Question || !slices.Equal(old.Options, d.Options) || old.Automatic || !old.Applied {
				continue
			}
			if old.Repeat && old.Answer == d.ShadowAnswer {
				if err := u.applyDecision(ctx, s, d, old.Answer, true, false); err != nil {
					return err
				}
			}
			break
		}
	}
	return nil
}

// reconcileReports only creates proposals inside the parent's workspace and
// permission ceiling. Stable report keys make repeated snapshots idempotent.
func (u *Usecase) reconcileReports(s *domain.State, index int, reports []domain.ReportEvent) bool {
	changed := false
	for _, event := range reports {
		j := &s.Jobs[index]
		if slices.Contains(j.ProcessedReports, event.Key) {
			continue
		}
		j.ProcessedReports = append(j.ProcessedReports, event.Key)
		changed = true
		if len(j.ProcessedReports) > 256 {
			j.ProcessedReports = j.ProcessedReports[len(j.ProcessedReports)-256:]
		}
		parent := *j
		if j.JudgeDecisionID != "" {
			for d := range s.Decisions {
				decision := &s.Decisions[d]
				if decision.ID != j.JudgeDecisionID {
					continue
				}
				decision.ShadowAnswer = event.Report.Recommendation
				decision.ShadowReason = event.Report.Reason
				if decision.Applied && decision.ShadowAnswer != "" {
					agree := choice(decision.Answer) == choice(decision.ShadowAnswer)
					decision.ShadowAgreed = &agree
				}
				u.audit(s, "judge.shadow", decision.ID, decision.ShadowAnswer)
			}
			continue
		}

		if len(event.Report.Channels) > 0 {
			resolved := resolveChannels(s, event.Report.Channels, u.now())
			j.Channels = mergeChannelSlugs(j.Channels, resolved)
			parent = *j
		}

		if event.Verdict == "ask_human" {
			kind := ""
			if j.Kind == "briefing" {
				kind = "menu"
			}
			// One task, one open card: refresh an existing open decision on the same task instead of stacking duplicates.
			var existing *domain.Decision
			for di := range s.Decisions {
				if s.Decisions[di].TaskID == j.TaskID && !s.Decisions[di].Applied && !s.Decisions[di].Closed {
					existing = &s.Decisions[di]
					break
				}
			}
			if existing != nil {
				existing.ReportKey = event.Key
				existing.RunID = event.RunID
				existing.Question = event.Question
				existing.Options = event.Report.Options
				existing.Recommendation = event.Report.Recommendation
				if kind != "" {
					existing.Kind = kind
				}
				u.audit(s, "decision.refreshed", existing.ID, event.Question)
			} else if len(s.Decisions) < 500 {
				id := stableID("decision", event.Key)
				s.Decisions = append(s.Decisions, domain.Decision{
					ID:             id,
					Kind:           kind,
					ReportKey:      event.Key,
					JobID:          j.ID,
					TaskID:         j.TaskID,
					RunID:          event.RunID,
					Question:       event.Question,
					Options:        event.Report.Options,
					Recommendation: event.Report.Recommendation,
					CreatedAt:      u.now().UTC(),
				})
				if kind == "menu" {
					u.supersedeOlderMenus(s, id, j.ID)
				}
				u.audit(s, "decision.opened", id, event.Question)
				u.appendFeed(s, domain.FeedItem{
					ID:          stableID("feed", "decision:"+id),
					Kind:        "decision",
					From:        j.MemberName(s.Members),
					Text:        event.Question,
					Channels:    j.Channels,
					Brief:       &domain.BriefTag{Tag: "decide", Agent: j.MemberID},
					WorkspaceID: j.WorkspaceID,
					JobID:       j.ID,
					TaskID:      j.TaskID,
					DecisionID:  id,
				})
				// Next-steps menus are always the owner's call; never run shadow judge on them.
				if kind != "menu" && s.JudgeEnabled && len(s.Jobs) < 2000 {
					judge := domain.Job{ID: stableID("judge", event.Key), JudgeDecisionID: id, Title: "影子裁决：" + j.Title, Prompt: "这是建议任务，不执行原任务，不代替用户批准。根据项目背景和已确认历史决定，独立判断下面的问题。给出最合适选项、原因以及不确定性。最后返回 {\"verdict\":\"pass\",\"summary\":\"简短理由\",\"team\":{\"recommendation\":\"选项或回答\",\"reason\":\"引用历史决定或说明依据不足\"}}。\n问题：" + event.Question + "\n选项：" + strings.Join(event.Report.Options, " | "), WorkspaceID: parent.WorkspaceID, WorkflowID: "team_judge", Harness: parent.Harness, Sandbox: "read-only", Enabled: true, Status: "scheduled", NextRun: u.now().UTC(), CreatedAt: u.now().UTC()}
					s.Jobs = append(s.Jobs, judge)
				}
			}
		}
		for n, lesson := range event.Report.Lessons {
			if n >= 8 || len(s.Memories) >= 200 {
				break
			}
			lesson = strings.TrimSpace(lesson)
			if lesson == "" || len(lesson) > 16000 {
				continue
			}
			if slices.ContainsFunc(s.Memories, func(m domain.Memory) bool { return m.Text == lesson && m.WorkspaceID == parent.WorkspaceID }) {
				continue
			}
			s.Memories = append(s.Memories, domain.Memory{ID: stableID("memory", event.Key+fmt.Sprint(n)), Category: domain.MemoryLessons, Text: lesson, WorkspaceID: parent.WorkspaceID, Source: parent.ID, UpdatedAt: u.now().UTC()})
			u.audit(s, "memory.proposed", parent.ID, lesson)
		}
		if j.Delivery != nil {
			continue
		}
		menuMembers := selectedMenuMembers(s, parent, event)
		for n, f := range event.Report.FollowUps {
			if n >= 8 || parent.Depth >= 4 || len(s.Jobs) >= 2000 {
				break
			}
			if strings.TrimSpace(f.Title) == "" || strings.TrimSpace(f.Prompt) == "" || len(f.Prompt) > 100000 {
				continue
			}
			memberID := strings.TrimSpace(f.MemberID)
			if memberID == "" && menuMembers != nil {
				memberID = menuMembers[n]
			}
			if memberID == "" {
				// Do not run anonymous children under the delegating agent's profile.
				memberID = "lead"
			}
			child := domain.Job{ID: stableID("team", event.Key+fmt.Sprint(n)), Source: "delegate", Channels: activeChannelsOnly(*s, parent.Channels), Title: f.Title, Prompt: f.Prompt, WorkspaceID: parent.WorkspaceID, WorkflowID: "team_goal", MemberID: memberID, Harness: memberHarness(*s, memberID), Sandbox: parent.Sandbox, ParentID: parent.ID, Depth: parent.Depth + 1, CreatedAt: u.now().UTC(), NextRun: u.now().UTC(), Status: "proposed", Enabled: true, ChildrenRound: parent.Runs}
			// A read-only scan cannot grant itself write access. Only a prior
			// owner opt-in for this project authorizes one bounded repair.
			if parent.Source == "autonomous-scan" {
				if n > 0 || event.Verdict != "delegate" || parent.WakeCount > 0 {
					break
				}
				if s.AutoBriefing && s.Autonomy == "autonomous" && s.DeliveryPolicyFor(parent.WorkspaceID).Proactive && parent.Enabled && parent.Kind == "briefing" {
					child.MemberID, child.Source, child.Sandbox = "engineer", "proactive", "workspace-write"
					child.Implementation = true
					child.Harness = memberHarness(*s, "engineer")
					for _, old := range s.Jobs {
						if old.WorkspaceID == child.WorkspaceID && old.Source == "proactive" && old.Title == child.Title && (domain.Busy(old.Status) || old.Status == "scheduled" || u.now().Sub(old.CreatedAt) < 24*time.Hour) {
							child.Status = "rejected"
							child.Enabled = false
							child.Summary = "相同事项已在处理或 24 小时内已派发"
							break
						}
					}
				}
			}
			if domain.Validate(child) != nil {
				continue
			}
			if child.Enabled && (s.Autonomy == "autonomous" || s.Autonomy == "assisted" && child.Sandbox == "read-only") {
				child.Status = "scheduled"
			}
			s.Jobs = append(s.Jobs, child)
			u.audit(s, "task.proposed", child.ID, child.Title)
		}
	}
	return changed
}
func (u *Usecase) childrenReady(s domain.State, parent domain.Job) (bool, string) {
	found := false
	lines := []string{}
	for _, j := range s.Jobs {
		if j.ParentID != parent.ID || j.ChildrenRound != parent.Runs {
			continue
		}
		found = true
		if j.Delivery != nil && pendingChildren(s, j) {
			return false, ""
		}
		if j.Status != "completed" && j.Status != "rejected" && j.Status != "cancelled" {
			return false, ""
		}
		summary := j.Summary
		if j.Status != "completed" {
			summary = "未执行：" + j.Status
		}
		lines = append(lines, j.Title+": "+summary)
	}
	if !found {
		return true, "未创建可执行的子任务：达到委派深度/任务数量限制或提案无效。请缩小范围，直接处理或请求人工决定，不能将此视为完成。"
	}
	return true, strings.Join(lines, "\n")
}
func (u *Usecase) EditGoal(ctx context.Context, input domain.Job) error {
	if err := domain.Validate(input); err != nil {
		return err
	}
	if err := u.executor.Validate(ctx, input); err != nil {
		return err
	}
	return u.change(ctx, func(s *domain.State) error {
		for i := range s.Jobs {
			j := &s.Jobs[i]
			if j.ID != input.ID {
				continue
			}
			if j.TaskID != "" {
				observed, err := u.executor.Inspect(ctx, j.TaskID)
				if err != nil {
					return err
				}
				if domain.Busy(observed.Status) {
					return errors.New("关联任务仍在运行，请先结束运行")
				}
			}
			if j.Delivery != nil && (j.Delivery.Stage != "develop" || pendingChildren(*s, *j)) {
				return errors.New("交付阶段请从原始目标管理")
			}
			if err := validateMember(*s, input); err != nil {
				return err
			}
			if domain.Busy(j.Status) {
				return errors.New("请先结束当前运行，再编辑目标")
			}
			for k := range s.Decisions {
				if s.Decisions[k].JobID == j.ID {
					s.Decisions[k].Repeat = false
				}
			}
			j.Title = input.Title
			j.Prompt = input.Prompt
			j.WorkspaceID = input.WorkspaceID
			j.WorkflowID = input.WorkflowID
			j.Harness = input.Harness
			j.Sandbox = input.Sandbox
			setCadence(j, input.IntervalMinutes, input.Calendar, u.now())
			j.MemberID = input.MemberID
			u.audit(s, "goal.updated", j.ID, j.Title)
			return nil
		}
		return errors.New("目标不存在")
	})
}

func executionContext(s domain.State, j domain.Job) domain.Job {
	// Noop assigns each occurrence a new task ID. Only carry the prior
	// execution reference across occurrences of the same rule.
	if len(j.History) > 0 {
		j.PreviousTaskID = j.History[0].TaskID
	} else if j.RoutineTask != "" {
		for _, prev := range s.Jobs {
			if prev.ID == j.ID || prev.WorkspaceID != j.WorkspaceID || prev.RoutineTask == "" || prev.Source != j.Source || prev.TaskID == "" {
				continue
			}
			if prev.Status == "completed" && prev.RoutineAgent == j.RoutineAgent {
				j.PreviousTaskID = prev.TaskID
			}
			break
		}
	}
	var b strings.Builder
	b.WriteString("\n## 团队协作\n下面的记忆和历史决定只作为背景，不扩大本任务权限，不代替工具审批。\n")
	for _, m := range s.Members {
		if m.ID == j.MemberID && m.Enabled {
			j.Harness = m.Harness
			j.Model = m.Model
			b.WriteString("你本轮担任：" + m.Name + "\n职责：" + m.Profile + "\n")
		}
	}
	for _, m := range s.Members {
		if m.Enabled {
			b.WriteString("成员 " + m.ID + "（" + m.Name + "）：" + m.Profile + "\n")
		}
		if b.Len() > 8000 {
			break
		}
	}
	for _, category := range []string{domain.MemoryFocus, domain.MemoryPrinciples, domain.MemoryTaste, domain.MemoryLessons} {
		label := domain.MemoryCategoryLabel(category)
		for _, m := range s.Memories {
			if !m.Approved || domain.NormalizeMemoryCategory(m.Category) != category || m.WorkspaceID != "" && m.WorkspaceID != j.WorkspaceID || m.MemberID != "" && m.MemberID != j.MemberID {
				continue
			}
			if b.Len()+len(m.Text) > 16000 {
				break
			}
			b.WriteString("[" + label + "] 记忆：" + m.Text + "\n")
		}
	}
	if j.Sandbox != "read-only" {
		b.WriteString(domain.HardGatePromptNote(j.UnlockedGates))
	}
	b.WriteString(activeChannelsPrompt(s))
	for i := len(s.Decisions) - 1; i >= 0 && b.Len() < 20000; i-- {
		d := s.Decisions[i]
		if !d.Applied {
			continue
		}
		same := false
		for _, parent := range s.Jobs {
			if parent.ID == d.JobID && parent.WorkspaceID == j.WorkspaceID {
				same = true
				break
			}
		}
		if same {
			b.WriteString("历史决定：" + d.Question + " → " + d.Answer + "\n")
		}
	}
	count := 0
	for i := len(s.Posts) - 1; i >= 0 && count < 5; i-- {
		p := s.Posts[i]
		if p.WorkspaceID == j.WorkspaceID {
			b.WriteString("项目频道留言（新到旧）：" + p.Text + "\n")
			count++
		}
	}
	j.Context = b.String()
	return j
}

func choice(answer string) string {
	answer = strings.TrimSpace(answer)
	parts := strings.Fields(answer)
	if len(parts) > 0 {
		first := strings.TrimRight(parts[0], ":：.)、")
		if len(first) == 1 && ((first[0] >= 'A' && first[0] <= 'Z') || (first[0] >= '1' && first[0] <= '9')) {
			return first
		}
	}
	return strings.ToLower(answer)
}
func (u *Usecase) SetJudge(ctx context.Context, enabled bool) error {
	return u.UpdatePolicy(ctx, PolicyPatch{Judge: &enabled})
}

func validateMember(s domain.State, j domain.Job) error {
	if j.MemberID == "" {
		return nil
	}
	for _, m := range s.Members {
		if m.ID == j.MemberID && m.Enabled {
			return nil
		}
	}
	return errors.New("指定成员不存在或已停用，请编辑目标或启用成员")
}
func pendingChildren(s domain.State, parent domain.Job) bool {
	for _, j := range s.Jobs {
		if j.ParentID == parent.ID && j.ChildrenRound == parent.Runs && j.Status != "completed" && j.Status != "rejected" && j.Status != "cancelled" {
			return true
		}
	}
	return false
}

func recordTeamDay(s *domain.State, at time.Time, kind string) {
	day := at.UTC().Format("2006-01-02")
	if s.Daily[day] == nil {
		s.Daily[day] = map[string]int{}
		cutoff := at.UTC().AddDate(0, 0, -365).Format("2006-01-02")
		for key := range s.Daily {
			if key < cutoff {
				delete(s.Daily, key)
			}
		}
	}
	s.Daily[day][kind]++
}
func (u *Usecase) Post(ctx context.Context, workspace, text string) error {
	text = strings.TrimSpace(text)
	if workspace == "" || text == "" || len(text) > 4000 {
		return errors.New("请选择项目并填写 4000 字节以内的留言")
	}
	return u.change(ctx, func(s *domain.State) error {
		s.Posts = append(s.Posts, domain.ChannelPost{WorkspaceID: workspace, Text: text, At: u.now().UTC()})
		if len(s.Posts) > 500 {
			s.Posts = s.Posts[len(s.Posts)-500:]
		}
		return nil
	})
}

func (u *Usecase) SetAutoRepair(ctx context.Context, on bool) error {
	return u.change(ctx, func(s *domain.State) error {
		s.AutoRepair = on
		u.audit(s, "repair.policy", "team", fmt.Sprint(on))
		return nil
	})
}
func (u *Usecase) RequestRepair(ctx context.Context, id string) error {
	return u.change(ctx, func(s *domain.State) error {
		for i, j := range s.Jobs {
			if j.ID == id {
				return u.repair(ctx, s, i)
			}
		}
		return errors.New("目标不存在")
	})
}
func (u *Usecase) repair(ctx context.Context, s *domain.State, index int) error {
	j := &s.Jobs[index]
	if j.Status != "attention" && j.Status != "failed" {
		return errors.New("目标没有待修复故障")
	}
	if j.RepairAttempt != "" {
		return errors.New("本轮已请求诊修，请先检查关联任务")
	}
	executor, ok := u.executor.(interface {
		PrepareRepair(context.Context, domain.Job) (string, error)
		StartRepair(context.Context, string) error
	})
	if !ok {
		return errors.New("当前执行器不支持诊修")
	}
	j.RepairAttempt = "reserved"
	if err := u.repo.Save(*s); err != nil {
		return err
	}
	id, err := executor.PrepareRepair(ctx, *j)
	if err != nil {
		return err
	}
	j.RepairTaskID = id
	u.audit(s, "repair.created", j.ID, id)
	if err := u.repo.Save(*s); err != nil {
		return err
	}
	return executor.StartRepair(ctx, id)
}

func (u *Usecase) reviewCalendar(s *domain.State) bool {
	if s.Paused || len(s.Jobs) == 0 {
		return false
	}
	now := u.now().UTC()
	dirty := false
	for i := range s.Decisions {
		d := &s.Decisions[i]
		if d.Applied || d.Closed || d.CreatedAt.IsZero() || now.Sub(d.CreatedAt) < 24*time.Hour || now.Sub(d.RemindedAt) < 24*time.Hour {
			continue
		}
		d.RemindedAt = now
		u.audit(s, "decision.reminder", d.ID, d.Question)
		dirty = true
	}
	monday := now.Truncate(24*time.Hour).AddDate(0, 0, -((int(now.Weekday()) + 6) % 7))
	key := monday.Format("2006-01-02")
	if s.ReportWeek != key {
		if s.ReportWeek != "" {
			counts := map[string]int{}
			for n := 1; n <= 7; n++ {
				for kind, v := range s.Daily[monday.AddDate(0, 0, -n).Format("2006-01-02")] {
					counts[kind] += v
				}
			}
			summary := fmt.Sprintf("上周派发 %d 次，完成 %d 次，失败 %d 次，已回答 %d 个决定。", counts["task.dispatched"], counts["task.completed"], counts["task.failed"], counts["decision.answered"])
			u.audit(s, "team.weekly", key, summary)
			u.appendFeed(s, domain.FeedItem{
				ID:   stableID("feed", "weekly:"+key),
				Kind: "notice",
				From: "团队周报",
				Text: summary,
			})
		}
		s.ReportWeek = key
		dirty = true
	}
	return dirty
}

// Changing the timer is allowed while the current execution is in flight.
// Never write an old UI snapshot over its task ID, permissions or status.
func (u *Usecase) SetRoutineCadence(ctx context.Context, id string, minutes int, calendar string) error {
	if err := domain.ValidateCadence(minutes, calendar); err != nil {
		return err
	}
	return u.change(ctx, func(s *domain.State) error {
		for i := range s.Jobs {
			j := &s.Jobs[i]
			if j.ID != id || j.IntervalMinutes == 0 {
				continue
			}
			setCadence(j, minutes, calendar, u.now())
			u.audit(s, "routine.updated", id, fmt.Sprintf("%d min %s", minutes, calendar))
			return nil
		}
		return errors.New("例行任务不存在")
	})
}

func setCadence(j *domain.Job, minutes int, calendar string, now time.Time) {
	if j.IntervalMinutes == minutes && j.Calendar == calendar {
		return
	}
	j.IntervalMinutes, j.Calendar = minutes, calendar
	if calendar != "" {
		j.NextRun = j.NextScheduledTime(now)
		return
	}
	if j.DispatchedAt.IsZero() {
		j.NextRun = now.UTC()
		return
	}
	j.NextRun = j.NextScheduledTime(j.DispatchedAt)
}
