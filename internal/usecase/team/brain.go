package team

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	access "github.com/openmodu/onecatch/internal/domain/sandbox"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

const maxTeamFeedItems = 500
const maxBrainActions = 8

// BrainRunner runs a single read-only planning turn for the team chat brain.
type BrainRunner interface {
	Plan(ctx context.Context, prompt string) (string, error)
}

type brainPlan struct {
	Reply   string               `json:"reply"`
	Actions []domain.BrainAction `json:"actions"`
}

func (u *Usecase) appendFeed(s *domain.State, item domain.FeedItem) {
	if strings.TrimSpace(item.Text) == "" && len(item.Actions) == 0 && item.DecisionID == "" {
		return
	}
	if item.ID == "" {
		var b [10]byte
		_, _ = rand.Read(b[:])
		item.ID = "feed_" + hex.EncodeToString(b[:])
	}
	if item.At.IsZero() {
		item.At = u.now().UTC()
	}
	for _, existing := range s.Feed {
		if existing.ID == item.ID {
			return
		}
	}
	s.Feed = append(s.Feed, item)
	if len(s.Feed) > maxTeamFeedItems {
		s.Feed = s.Feed[len(s.Feed)-maxTeamFeedItems:]
	}
}

func (u *Usecase) recordOutcomeFeed(s *domain.State, j domain.Job, attention *domain.Attention) {
	summary := strings.TrimSpace(j.Summary)
	if summary == "" {
		summary = strings.TrimSpace(j.Error)
	}
	prefix := "已完成：" + j.Title
	if j.Delivery != nil {
		prefix = "交付进展：" + j.Title
	}
	if j.Status == "failed" {
		prefix = "需要关注（失败）：" + j.Title
	}
	text := prefix
	if summary != "" {
		text += "\n" + truncateFeedText(summary, 600)
	}
	brief := u.briefForOutcome(s, j, attention)
	u.appendFeed(s, domain.FeedItem{
		ID:          stableID("feed", fmt.Sprintf("outcome:%s:%s:%d:%s", j.ID, j.RunID, j.Runs, j.Status)),
		Kind:        "result",
		From:        j.MemberName(s.Members),
		Text:        text,
		Channels:    j.Channels,
		Brief:       brief,
		WorkspaceID: j.WorkspaceID,
		JobID:       j.ID,
		TaskID:      j.TaskID,
	})
}

func truncateFeedText(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit-1]) + "…"
}

// Chat handles an owner message in the main team channel.
// It persists the owner message, resolves bare decision replies immediately,
// and otherwise invokes the chat brain to answer or perform validated team actions.
func (u *Usecase) Chat(ctx context.Context, req domain.BrainRequest, runner BrainRunner) (domain.BrainReply, error) {
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return domain.BrainReply{}, errors.New("请输入要告诉团队的内容")
	}
	if len(text) > 16000 {
		return domain.BrainReply{}, errors.New("消息过长，请控制在 16000 字节以内")
	}

	var snapshot domain.State
	if err := u.change(ctx, func(s *domain.State) error {
		u.appendFeed(s, domain.FeedItem{
			Kind:        "owner",
			From:        "owner",
			Text:        text,
			Read:        true,
			WorkspaceID: req.WorkspaceID,
		})
		snapshot = *s
		return nil
	}); err != nil {
		return domain.BrainReply{}, err
	}

	// Fast path: direct decision reply ("<decision_id> <answer>" or option shorthand when only one decision is open).
	if decisionID, answer, ok := matchDirectDecisionReply(snapshot.Decisions, text); ok {
		if err := u.ResolveDecision(ctx, decisionID, answer); err != nil {
			reply := domain.BrainReply{Reply: "提交决定失败：" + err.Error()}
			_ = u.appendBrainFeed(ctx, req.WorkspaceID, reply)
			return reply, nil
		}
		reply := domain.BrainReply{
			Reply:   "已按你的决定继续推进：" + answer,
			Actions: []string{"回答决定：" + answer},
		}
		_ = u.appendBrainFeed(ctx, req.WorkspaceID, reply)
		return reply, nil
	}

	if runner == nil {
		reply := domain.BrainReply{Reply: "当前没有可用的本机模型来理解对话，请先在「设置」中启用并登录 Codex 或 Claude，或点击右上角「手动新建」直接创建目标。"}
		_ = u.appendBrainFeed(ctx, req.WorkspaceID, reply)
		return reply, nil
	}

	prompt := buildBrainPrompt(snapshot, req)
	raw, err := runner.Plan(ctx, prompt)
	if err != nil {
		reply := domain.BrainReply{Reply: "团队主脑暂时无法响应：" + err.Error()}
		_ = u.appendBrainFeed(ctx, req.WorkspaceID, reply)
		return reply, nil
	}

	plan, parsed := parseBrainPlan(raw)
	if !parsed {
		plain := strings.TrimSpace(raw)
		if plain == "" {
			return domain.BrainReply{}, nil
		}
		reply := domain.BrainReply{Reply: truncateFeedText(plain, 2000)}
		_ = u.appendBrainFeed(ctx, req.WorkspaceID, reply)
		return reply, nil
	}

	summaries, failures := u.executeBrainActions(ctx, snapshot, req, plan.Actions)
	replyText := strings.TrimSpace(plan.Reply)
	if len(failures) > 0 {
		note := "部分操作未完成：" + strings.Join(failures, "；")
		if replyText != "" {
			replyText += "\n" + note
		} else {
			replyText = note
		}
	}
	if replyText == "" && len(summaries) > 0 {
		replyText = "已处理。"
	}
	reply := domain.BrainReply{Reply: replyText, Actions: summaries}
	if reply.Reply != "" || len(reply.Actions) > 0 {
		_ = u.appendBrainFeed(ctx, req.WorkspaceID, reply)
	}
	return reply, nil
}

func (u *Usecase) appendBrainFeed(ctx context.Context, workspaceID string, reply domain.BrainReply) error {
	return u.change(ctx, func(s *domain.State) error {
		u.appendFeed(s, domain.FeedItem{
			Kind:        "brain",
			From:        "团队助手",
			Text:        reply.Reply,
			Actions:     reply.Actions,
			WorkspaceID: workspaceID,
		})
		return nil
	})
}

func matchDirectDecisionReply(decisions []domain.Decision, text string) (string, string, bool) {
	open := make([]domain.Decision, 0, len(decisions))
	for _, d := range decisions {
		if !d.Applied && !d.Closed {
			open = append(open, d)
		}
	}
	if len(open) == 0 {
		return "", "", false
	}

	trimmed := strings.TrimSpace(text)
	fields := strings.Fields(trimmed)
	if len(fields) >= 2 {
		for _, d := range open {
			if strings.EqualFold(fields[0], d.ID) {
				rawAnswer := strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]))
				return d.ID, resolveDecisionOption(d, rawAnswer), true
			}
		}
	}

	if len(open) == 1 {
		d := open[0]
		if matched, ok := matchSingleDecisionOption(d, trimmed); ok {
			return d.ID, matched, true
		}
	}
	return "", "", false
}

func resolveDecisionOption(d domain.Decision, raw string) string {
	if matched, ok := matchSingleDecisionOption(d, raw); ok {
		return matched
	}
	return strings.TrimSpace(raw)
}

func matchSingleDecisionOption(d domain.Decision, input string) (string, bool) {
	input = strings.TrimSpace(input)
	if input == "" || len(d.Options) == 0 {
		return "", false
	}
	for _, opt := range d.Options {
		if strings.EqualFold(strings.TrimSpace(opt), input) {
			return opt, true
		}
	}
	upper := strings.ToUpper(strings.TrimRight(input, ":：.)、"))
	if len(upper) == 1 && upper[0] >= 'A' && upper[0] <= 'Z' {
		idx := int(upper[0] - 'A')
		if idx >= 0 && idx < len(d.Options) {
			return d.Options[idx], true
		}
	}
	if len(upper) == 1 && upper[0] >= '1' && upper[0] <= '9' {
		idx := int(upper[0] - '1')
		if idx >= 0 && idx < len(d.Options) {
			return d.Options[idx], true
		}
	}
	return "", false
}

func buildBrainPrompt(s domain.State, req domain.BrainRequest) string {
	var b strings.Builder
	b.WriteString("你是 OneCatch 自主团队的主脑（类似 Noop 的 Chat Brain），负责把老板的一句话真正落地成行动。\n")
	b.WriteString("核心行为准则（非常重要）：\n")
	b.WriteString("1. 主动干活，绝不敷衍：你本身无法读取代码库。只要老板的问题涉及代码改动、审查、测试、Bug、CI、仓库现状或任何需要查证/动手的事项（例如“当前的应用改动 ok 吗”“帮我看看测试过没过”“修一下登录问题”），绝对不要只回答“目前没有记录/无法确认”！必须立刻通过 create_goal 派发对应任务：若当前默认权限为 workspace-write，需要运行测试/构建的审查任务可直接沿用 workspace-write（并在 prompt 明确要求“只做审查与运行测试验证，不要修改源码”）以免被只读沙箱阻断构建缓存；若默认权限为 read-only 则保持 read-only。派发后在 reply 中简明告知已派谁去查、完成后会汇报。\n")
	b.WriteString("2. 只有当老板纯粹在问下方团队面板中已有的信息（例如“现在有几个任务在跑”“我的记忆有哪些”“有哪些例行任务”）时，才直接据实回答而不建新任务。\n")
	b.WriteString("3. 比例原则：小事或明确检查/修改用 workflowId=\"team_lead\" 一步闭环；只有需要规划、执行和自检的大任务再用 workflowId=\"team_goal\"。\n")
	b.WriteString("4. 不调用任何文件或 shell 工具，仅根据下方团队状态返回严格 JSON。\n")
	if req.WorkspaceID == "" {
		fmt.Fprintf(&b, "5. 当前为全局主会话，没有默认项目。结合用户指示、项目列表和已有任务，按项目分别派发 create_goal 或 request_briefing，每个操作必须填写项目列表中的一个 workspaceId。跨项目任务要在本轮分别派单，不能让一个项目的 Agent 进入其他仓库。用户要求全部项目时逐项目处理，每轮最多 %d 个操作，说明剩余范围。不要默认选择首个项目。多个项目无法判断目标时先询问，不要猜测或批量修改。回复按项目列出安排。\n", maxBrainActions)
	} else {
		b.WriteString("5. 创建目标时必须指定 workspaceId（优先使用用户提到的项目，否则用默认项目）。\n")
	}
	b.WriteString("6. 如果用户问“接下来该做什么 / 帮我巡检项目 / 有什么待办建议”，直接用 request_briefing 唤起幕僚长只读巡检给出候选菜单。\n")
	b.WriteString("7. 简明安静：回复像靠谱的幕僚长，直接说结论和已安排的行动，不寒暄，不编造不存在的状态。\n")
	b.WriteString("8. 创建或更改例行任务属于团队配置工作。用 create_goal 派发一次配置任务，workspaceId 为 noop:team，原样引用老板请求，要求 Agent 在团队目录按现有格式维护 config.toml 的 [[routine]]。不得把定时工作派发到项目里立即执行。已经有相关决定时用 answer_decision。只报告实际派发状态，不能声称已创建规则。\n")
	b.WriteString("代码实现、修复和重构使用 engineer 并设置 implementation=true，提示词保留用户的范围和验收要求。纯问答、调查、只读检查和单独 Review 不设置此字段。不得自行扩大权限或承诺已发布。\n")
	b.WriteString("9. 仅处理老板本轮最新消息。以本轮团队状态和权限为准，历史对话只用于理解上下文，不重复派发已执行的动作。\n")
	b.WriteString("\n只返回一个 JSON 对象，不要包含额外解释：\n")
	b.WriteString("{\"reply\":\"给老板的简洁中文回复\",\"actions\":[...]}\n")
	b.WriteString("支持的 action type：\n")
	b.WriteString("- create_goal: {\"type\":\"create_goal\",\"title\":\"简短标题\",\"prompt\":\"清晰可执行的目标和验收标准\",\"workspaceId\":\"项目ID\",\"workflowId\":\"team_lead或team_goal\",\"implementation\":false,\"memberId\":\"成员ID如lead/engineer/reviewer/researcher\",\"sandbox\":\"沿用当前默认权限（full、workspace-write 或 read-only），省略此字段即可继承\",\"channels\":[\"已有频道slug或对象\"]}\n")
	b.WriteString("- request_briefing: {\"type\":\"request_briefing\",\"workspaceId\":\"项目ID\"}\n")
	b.WriteString("- manage_channel: {\"type\":\"manage_channel\",\"channelSlug\":\"留空新建\",\"channelName\":\"主题名\",\"channelGoal\":\"一句话主题目标\",\"archived\":false}\n")
	b.WriteString("- update_goal: {\"type\":\"update_goal\",\"jobId\":\"目标ID\",\"title\":\"...\",\"prompt\":\"...\",\"sandbox\":\"...\"}\n")
	b.WriteString("- goal_action: {\"type\":\"goal_action\",\"jobId\":\"目标ID\",\"action\":\"run|disable|enable|approve|reject|delete\"}\n")
	b.WriteString("- pause_team: {\"type\":\"pause_team\",\"paused\":true}\n")
	b.WriteString("- answer_decision: {\"type\":\"answer_decision\",\"decisionId\":\"决定ID\",\"answer\":\"选项或回答\"}\n")
	b.WriteString("- save_memory: {\"type\":\"save_memory\",\"category\":\"focus|principles|taste|lessons\",\"text\":\"要长期记住的规则或偏好\",\"workspaceId\":\"留空表示全局\"}\n")
	b.WriteString("- delete_memory: {\"type\":\"delete_memory\",\"memoryId\":\"记忆ID\"}\n")

	b.WriteString("\n## 当前团队状态\n")
	schedStatus := "运行中（新创建的任务会立即自动派发执行）"
	if s.Paused {
		schedStatus = "已暂停（新任务会排队等待老板恢复调度）"
	}
	b.WriteString(fmt.Sprintf("团队调度状态：%s | 自主等级：%s | 最大并发：%d\n", schedStatus, s.Autonomy, max(1, s.MaxActive)))
	if req.WorkspaceID != "" {
		b.WriteString("当前默认项目 ID：" + req.WorkspaceID + "\n")
	}
	if req.Sandbox != "" {
		b.WriteString("当前默认权限：" + req.Sandbox + "\n")
	}
	if req.RoutineContext != "" {
		b.WriteString("\n### 例行任务\n" + req.RoutineContext)
	}
	b.WriteString("\n### 项目列表\n")
	if len(req.Workspaces) == 0 {
		b.WriteString("（暂无已添加项目）\n")
	} else {
		for _, w := range req.Workspaces {
			b.WriteString(fmt.Sprintf("- id=%s name=%s path=%s\n", w.ID, w.Name, w.Path))
		}
	}

	b.WriteString("\n### 团队成员\n")
	for _, m := range s.Members {
		if m.Enabled {
			b.WriteString(fmt.Sprintf("- id=%s name=%s harness=%s profile=%s\n", m.ID, m.Name, m.Harness, truncateFeedText(m.Profile, 120)))
		}
	}

	b.WriteString("\n### 待处理决定\n")
	openCount := 0
	for _, d := range s.Decisions {
		if d.Applied || d.Closed {
			continue
		}
		openCount++
		b.WriteString(fmt.Sprintf("- id=%s jobId=%s question=%q options=%q rec=%q\n", d.ID, d.JobID, d.Question, strings.Join(d.Options, " | "), d.Recommendation))
	}
	if openCount == 0 {
		b.WriteString("（无）\n")
	}

	b.WriteString("\n### 最近目标与任务（最多 15 条）\n")
	for i, j := range s.Jobs {
		if i >= 15 {
			break
		}
		b.WriteString(fmt.Sprintf("- id=%s status=%s enabled=%v interval=%dm workspace=%s workflow=%s member=%s title=%q summary=%q\n",
			j.ID, j.Status, j.Enabled, j.IntervalMinutes, j.WorkspaceID, j.WorkflowID, j.MemberID, j.Title, truncateFeedText(j.Summary, 140)))
	}
	if len(s.Jobs) == 0 {
		b.WriteString("（暂无目标）\n")
	}

	b.WriteString("\n### 已确认记忆（最多 20 条）\n")
	memCount := 0
	for _, m := range s.Memories {
		if !m.Approved {
			continue
		}
		if memCount >= 20 {
			break
		}
		memCount++
		b.WriteString(fmt.Sprintf("- id=%s category=%s workspace=%s text=%q\n", m.ID, domain.NormalizeMemoryCategory(m.Category), m.WorkspaceID, truncateFeedText(m.Text, 160)))
	}
	if memCount == 0 {
		b.WriteString("（无）\n")
	}

	b.WriteString(activeChannelsPrompt(s))
	b.WriteString("\n### 最近频道对话\n")
	start := max(0, len(s.Feed)-10)
	for _, item := range s.Feed[start:] {
		b.WriteString(fmt.Sprintf("- [%s] workspace=%q %s: %s\n", item.Kind, item.WorkspaceID, item.From, truncateFeedText(item.Text, 200)))
	}

	b.WriteString("\n## 老板最新消息\n")
	b.WriteString(strings.TrimSpace(req.Text))
	b.WriteString("\n")
	return b.String()
}

func parseBrainPlan(raw string) (brainPlan, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return brainPlan{}, false
	}
	candidates := []string{trimmed}
	if start := strings.Index(trimmed, "```"); start >= 0 {
		rest := trimmed[start+3:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			rest = rest[nl+1:]
		}
		if end := strings.Index(rest, "```"); end >= 0 {
			candidates = append(candidates, strings.TrimSpace(rest[:end]))
		}
	}
	if start, end := strings.IndexByte(trimmed, '{'), strings.LastIndexByte(trimmed, '}'); start >= 0 && end > start {
		candidates = append(candidates, strings.TrimSpace(trimmed[start:end+1]))
	}
	for _, candidate := range candidates {
		var plan brainPlan
		if err := json.Unmarshal([]byte(candidate), &plan); err == nil {
			return plan, true
		}
	}
	return brainPlan{}, false
}

// Resolve each action independently. An empty chat scope has no implicit
// first project, even if a previous action already picked a project.
func brainProject(req domain.BrainRequest, id string) (domain.BrainWorkspace, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		id = req.WorkspaceID
	}
	if id == "" && len(req.Workspaces) == 1 {
		return req.Workspaces[0], nil
	}
	if id == "" {
		return domain.BrainWorkspace{}, errors.New("未指定目标项目，请说明要处理哪些本地项目")
	}
	for _, w := range req.Workspaces {
		if w.ID == id {
			return w, nil
		}
	}
	if id == req.WorkspaceID && len(req.Workspaces) == 0 {
		return domain.BrainWorkspace{ID: id}, nil
	}
	return domain.BrainWorkspace{}, fmt.Errorf("项目 %q 不在可用本地项目列表中", id)
}

func (u *Usecase) executeBrainActions(ctx context.Context, s domain.State, req domain.BrainRequest, actions []domain.BrainAction) ([]string, []string) {
	var summaries []string
	var failures []string
	defaultSandbox := access.Resolve(req.Sandbox, "workspace-write", false)
	for i, act := range actions {
		if i >= maxBrainActions {
			failures = append(failures, fmt.Sprintf("本轮最多处理 %d 项操作，剩余 %d 项未执行", maxBrainActions, len(actions)-i))
			break
		}
		switch strings.TrimSpace(act.Type) {
		case "create_goal":
			wsID := strings.TrimSpace(act.WorkspaceID)
			var projectLabel string
			if act.IntervalMinutes <= 0 && wsID != domain.RoutineWorkspace {
				w, err := brainProject(req, wsID)
				if err != nil {
					failures = append(failures, err.Error())
					continue
				}
				wsID = w.ID
				if req.WorkspaceID == "" && w.Name != "" {
					projectLabel = w.Name + " · "
				}
			}
			wfID := strings.TrimSpace(act.WorkflowID)
			if wfID == "" {
				wfID = "team_lead"
			}
			sandbox := strings.TrimSpace(act.Sandbox)
			if !access.Valid(sandbox) {
				sandbox = defaultSandbox
			}
			// The planner can narrow access, never grant more than the owner selected.
			sandbox = access.Limit(sandbox, defaultSandbox)
			memberID := strings.TrimSpace(act.MemberID)
			if memberID == "" && act.Implementation {
				memberID = "engineer"
			}
			if memberID == "" {
				memberID = defaultLeadMember(s)
			}
			harness := strings.TrimSpace(act.Harness)
			if harness == "" {
				harness = memberHarness(s, memberID)
			}
			title := strings.TrimSpace(act.Title)
			prompt := strings.TrimSpace(act.Prompt)
			if title == "" && prompt != "" {
				title = truncateFeedText(prompt, 40)
			}
			var channelSlugs []string
			if len(act.Channels) > 0 {
				_ = u.change(ctx, func(st *domain.State) error {
					channelSlugs = resolveChannels(st, act.Channels, u.now())
					return nil
				})
			}
			// A request to change a schedule is one owner task. Only the Noop
			// scheduler creates subsequent runs, after the agent updates config.toml.
			if act.IntervalMinutes > 0 || wsID == domain.RoutineWorkspace {
				if sandbox == "read-only" {
					failures = append(failures, "只读权限不能修改团队例行任务配置")
					continue
				}
				wsID = domain.RoutineWorkspace
				wfID = "single_agent"
				prompt = "老板原始请求：" + req.Text + "\n在团队目录检查 config.toml 和 settings.json，按老板要求维护 [[routine]]，保留其他规则。需要决定时先提问。不要执行计划中的工作。\n" + prompt
			}
			created, err := u.Add(ctx, domain.Job{
				Source:         "owner@chat",
				Implementation: act.Implementation,
				Channels:       channelSlugs,
				Title:          title,
				Prompt:         prompt,
				WorkspaceID:    wsID,
				WorkflowID:     wfID,
				MemberID:       memberID,
				Harness:        harness,
				Sandbox:        sandbox,
			})
			if err != nil {
				failures = append(failures, projectLabel+"创建目标失败："+err.Error())
			} else {
				summaries = append(summaries, "已创建目标："+projectLabel+created.Title)
			}
		case "update_goal":
			existing, ok := findJobByID(s.Jobs, act.JobID)
			if !ok {
				failures = append(failures, "未找到目标 "+act.JobID)
				continue
			}
			if strings.TrimSpace(act.Title) != "" {
				existing.Title = strings.TrimSpace(act.Title)
			}
			if strings.TrimSpace(act.Prompt) != "" {
				existing.Prompt = strings.TrimSpace(act.Prompt)
			}
			if access.Valid(act.Sandbox) && access.Limit(act.Sandbox, defaultSandbox) == act.Sandbox {
				existing.Sandbox = act.Sandbox
			}
			if act.IntervalMinutes > 0 {
				if existing.IntervalMinutes == 0 {
					failures = append(failures, "新例行任务应由团队 Agent 写入 config.toml")
					continue
				}
				existing.IntervalMinutes = act.IntervalMinutes
				existing.Calendar = ""
			}
			if strings.TrimSpace(act.MemberID) != "" {
				existing.MemberID = strings.TrimSpace(act.MemberID)
			}
			if err := u.EditGoal(ctx, existing); err != nil {
				failures = append(failures, "更新目标失败："+err.Error())
			} else {
				summaries = append(summaries, "已更新目标："+existing.Title)
			}
		case "goal_action":
			if !slices.Contains([]string{"run", "disable", "enable", "approve", "reject", "delete"}, act.Action) {
				failures = append(failures, "不支持的目标操作："+act.Action)
				continue
			}
			if err := u.Action(ctx, act.JobID, act.Action); err != nil {
				failures = append(failures, "操作目标失败："+err.Error())
			} else {
				label := map[string]string{"run": "已重新运行", "disable": "已停用", "enable": "已启用", "approve": "已批准", "reject": "已拒绝", "delete": "已移除"}[act.Action]
				title := act.JobID
				if job, ok := findJobByID(s.Jobs, act.JobID); ok {
					title = job.Title
				}
				summaries = append(summaries, label+"："+title)
			}
		case "pause_team":
			if act.Paused == nil {
				continue
			}
			if err := u.Pause(ctx, *act.Paused); err != nil {
				failures = append(failures, "切换调度状态失败："+err.Error())
			} else if *act.Paused {
				summaries = append(summaries, "已暂停调度")
			} else {
				summaries = append(summaries, "已恢复调度")
			}
		case "answer_decision":
			if err := u.ResolveDecision(ctx, act.DecisionID, act.Answer); err != nil {
				failures = append(failures, "回答决定失败："+err.Error())
			} else {
				summaries = append(summaries, "已回答决定："+act.Answer)
			}
		case "manage_channel":
			if act.Archived != nil && strings.TrimSpace(act.ChannelSlug) != "" {
				if err := u.ArchiveChannel(ctx, act.ChannelSlug, *act.Archived); err != nil {
					failures = append(failures, "更新主题频道失败："+err.Error())
				} else if *act.Archived {
					summaries = append(summaries, "已归档主题频道："+act.ChannelSlug)
				} else {
					summaries = append(summaries, "已恢复主题频道："+act.ChannelSlug)
				}
				continue
			}
			saved, err := u.SaveChannel(ctx, domain.Channel{Slug: act.ChannelSlug, Name: act.ChannelName, Goal: act.ChannelGoal})
			if err != nil {
				failures = append(failures, "保存主题频道失败："+err.Error())
			} else {
				summaries = append(summaries, "已保存主题频道："+saved.Name)
			}
		case "request_briefing":
			w, err := brainProject(req, act.WorkspaceID)
			if err != nil {
				failures = append(failures, err.Error())
				continue
			}
			if _, err := u.RequestBriefing(ctx, w.ID); err != nil {
				failures = append(failures, w.Name+"启动幕僚长巡检失败："+err.Error())
			} else {
				summaries = append(summaries, "已安排幕僚长只读巡检："+w.Name)
			}
		case "save_memory":
			if err := u.SaveMemory(ctx, domain.Memory{Category: domain.NormalizeMemoryCategory(act.Category), Text: act.Text, WorkspaceID: strings.TrimSpace(act.WorkspaceID)}); err != nil {
				failures = append(failures, "保存记忆失败："+err.Error())
			} else {
				summaries = append(summaries, "已记住"+domain.MemoryCategoryLabel(act.Category))
			}
		case "delete_memory":
			if err := u.MemoryAction(ctx, act.MemoryID, "delete"); err != nil {
				failures = append(failures, "删除记忆失败："+err.Error())
			} else {
				summaries = append(summaries, "已删除记忆")
			}
		default:
			if strings.TrimSpace(act.Type) != "" {
				failures = append(failures, "忽略未知操作："+act.Type)
			}
		}
	}
	return summaries, failures
}

func defaultLeadMember(s domain.State) string {
	for _, m := range s.Members {
		if m.ID == "lead" && m.Enabled {
			return m.ID
		}
	}
	for _, m := range s.Members {
		if m.Enabled {
			return m.ID
		}
	}
	return ""
}

func memberHarness(s domain.State, memberID string) string {
	for _, m := range s.Members {
		if m.ID == memberID && m.Enabled && strings.TrimSpace(m.Harness) != "" {
			return m.Harness
		}
	}
	return "codex"
}

func findJobByID(jobs []domain.Job, id string) (domain.Job, bool) {
	for _, j := range jobs {
		if j.ID == id {
			return j, true
		}
	}
	return domain.Job{}, false
}
