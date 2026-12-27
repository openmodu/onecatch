package team

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
)

const (
	defaultTickInterval   = 5 * time.Second
	defaultStallThreshold = 45 * time.Minute
	maxActiveChannels     = 40
)

type gateOverrideResumer interface {
	ResumeWithGateOverride(ctx context.Context, taskID, instruction string, gateOverride bool, extraGates []string) error
}

// resolveChannels matches existing active channels by slug or name, or creates
// a new channel when a goal is supplied. Archived channels never receive new work.
func resolveChannels(s *domain.State, picks []domain.ChannelPick, now time.Time) []string {
	if len(picks) == 0 {
		return nil
	}
	var out []string
	for _, pick := range picks {
		if len(out) >= 3 {
			break
		}
		name := strings.TrimSpace(pick.Name)
		if name == "" {
			continue
		}
		slug := domain.SlugifyChannel(name)
		matched := false
		for i := range s.Channels {
			ch := &s.Channels[i]
			if strings.EqualFold(ch.Slug, name) || (slug != "" && ch.Slug == slug) || strings.EqualFold(ch.Name, name) {
				matched = true
				if !ch.Archived && !slices.Contains(out, ch.Slug) {
					ch.LastActivityAt = now.UTC()
					out = append(out, ch.Slug)
				}
				break
			}
		}
		if matched || slug == "" || len(s.Channels) >= maxActiveChannels {
			continue
		}
		goal := strings.TrimSpace(pick.Goal)
		if goal == "" {
			continue // require an explicit goal so typos don't spawn orphan channels
		}
		ch := domain.Channel{
			Slug:           slug,
			Name:           truncateFeedText(name, 48),
			Goal:           truncateFeedText(goal, 300),
			CreatedAt:      now.UTC(),
			LastActivityAt: now.UTC(),
		}
		s.Channels = append(s.Channels, ch)
		out = append(out, ch.Slug)
	}
	return out
}

func activeChannelsOnly(s domain.State, slugs []string) []string {
	var out []string
	for _, slug := range slugs {
		for _, ch := range s.Channels {
			if ch.Slug == slug && !ch.Archived && !slices.Contains(out, slug) {
				out = append(out, slug)
				break
			}
		}
	}
	return out
}

func mergeChannelSlugs(existing, added []string) []string {
	out := append([]string(nil), existing...)
	for _, slug := range added {
		if slug != "" && !slices.Contains(out, slug) {
			out = append(out, slug)
		}
	}
	return out
}

func activeChannelsPrompt(s domain.State) string {
	var lines []string
	for _, ch := range s.Channels {
		if ch.Archived {
			continue
		}
		line := "- `" + ch.Slug + "` " + ch.Name
		if ch.Goal != "" {
			line += "：" + ch.Goal
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return "\n## 工作主题频道\n当前暂无主题频道。可在结果 JSON 的 `team.channels` 中传入 `[{\"name\":\"主题名\",\"goal\":\"一句话说明该主题目标\"}]` 按工作主题归类（0–3 个，不要机械按仓库名建频道）。\n"
	}
	return "\n## 工作主题频道\n" + strings.Join(lines, "\n") + "\n可在结果 JSON 的 `team.channels` 中选择已有 slug，或用 `{\"name\":\"...\",\"goal\":\"...\"}` 开启新主题（0–3 个）。\n"
}

func (u *Usecase) SaveChannel(ctx context.Context, input domain.Channel) (domain.Channel, error) {
	name := strings.TrimSpace(input.Name)
	goal := strings.TrimSpace(input.Goal)
	rawSlug := strings.TrimSpace(input.Slug)
	var slug string
	if rawSlug != "" {
		slug = domain.SlugifyChannel(rawSlug)
		if slug == "" || slug != strings.ToLower(rawSlug) {
			return domain.Channel{}, errors.New("主题频道标识包含非法字符")
		}
	} else {
		slug = domain.SlugifyChannel(name)
	}
	if slug == "" || name == "" {
		return domain.Channel{}, errors.New("请填写主题频道名称")
	}
	var saved domain.Channel
	err := u.change(ctx, func(s *domain.State) error {
		now := u.now().UTC()
		for i := range s.Channels {
			if s.Channels[i].Slug == slug {
				s.Channels[i].Name = truncateFeedText(name, 48)
				s.Channels[i].Goal = truncateFeedText(goal, 300)
				saved = s.Channels[i]
				u.audit(s, "channel.updated", slug, saved.Name)
				return nil
			}
		}
		if len(s.Channels) >= maxActiveChannels {
			return errors.New("主题频道数量已达上限，请先归档旧频道")
		}
		saved = domain.Channel{
			Slug:           slug,
			Name:           truncateFeedText(name, 48),
			Goal:           truncateFeedText(goal, 300),
			CreatedAt:      now,
			LastActivityAt: now,
		}
		s.Channels = append(s.Channels, saved)
		u.audit(s, "channel.created", slug, saved.Name)
		return nil
	})
	return saved, err
}

func (u *Usecase) ArchiveChannel(ctx context.Context, slug string, archived bool) error {
	slug = strings.TrimSpace(slug)
	return u.change(ctx, func(s *domain.State) error {
		for i := range s.Channels {
			if s.Channels[i].Slug == slug {
				s.Channels[i].Archived = archived
				if archived {
					s.Channels[i].ArchivedAt = u.now().UTC()
				} else {
					s.Channels[i].ArchivedAt = time.Time{}
				}
				u.audit(s, "channel.archived", slug, fmt.Sprint(archived))
				return nil
			}
		}
		return errors.New("主题频道不存在")
	})
}

func (u *Usecase) SetExtraGates(ctx context.Context, rules []string) error {
	cleaned := make([]string, 0, len(rules))
	for _, r := range rules {
		if trimmed := strings.TrimSpace(r); trimmed != "" && !slices.Contains(cleaned, trimmed) {
			cleaned = append(cleaned, trimmed)
		}
		if len(cleaned) >= 32 {
			break
		}
	}
	return u.change(ctx, func(s *domain.State) error {
		s.ExtraGates = cleaned
		u.audit(s, "gates.updated", "team", strings.Join(cleaned, ", "))
		return nil
	})
}

func (u *Usecase) MarkFeedRead(ctx context.Context, channelSlug string) error {
	channelSlug = strings.TrimSpace(channelSlug)
	return u.change(ctx, func(s *domain.State) error {
		changed := false
		for i := range s.Feed {
			if s.Feed[i].Read {
				continue
			}
			if channelSlug == "" || slices.Contains(s.Feed[i].Channels, channelSlug) {
				s.Feed[i].Read = true
				changed = true
			}
		}
		if !changed {
			return nil
		}
		return nil
	})
}

func (u *Usecase) BriefingFeedback(ctx context.Context, feedID string, useful bool) error {
	feedID = strings.TrimSpace(feedID)
	if feedID == "" {
		return errors.New("缺少简报条目 ID")
	}
	return u.change(ctx, func(s *domain.State) error {
		for i := range s.Feed {
			item := &s.Feed[i]
			if item.ID != feedID {
				continue
			}
			if item.Brief == nil {
				return errors.New("该条目不属于简报")
			}
			agent := item.Brief.Agent
			if agent == "" {
				agent = item.From
			}
			s.Attention.RecordFeedback(agent, useful, u.now())
			if useful {
				item.Brief.Feedback = "useful"
			} else {
				item.Brief.Feedback = "noise"
			}
			item.Read = true
			u.audit(s, "briefing.feedback", feedID, agent+":"+item.Brief.Feedback)
			return nil
		}
		return errors.New("未找到对应简报条目")
	})
}

func ownerAskedJob(j domain.Job) bool {
	if j.ParentID != "" {
		return false
	}
	if j.IntervalMinutes > 0 || j.Source == "routine" || j.RoutineTask != "" || j.Kind == "briefing" {
		return false
	}
	return j.Source == "" || j.Source == "owner" || j.Source == "owner@chat"
}

func (u *Usecase) briefForOutcome(s *domain.State, j domain.Job, attention *domain.Attention) *domain.BriefTag {
	if ownerAskedJob(j) {
		return &domain.BriefTag{Tag: "asked", Agent: j.MemberID}
	}
	valid := domain.ValidAttention(attention)
	if valid == nil {
		return nil
	}
	isRoutine := j.IntervalMinutes > 0 || j.Source == "routine" || j.RoutineTask != ""
	if isRoutine && valid.Reason != "blocker" {
		return nil
	}
	agent := j.MemberID
	if agent == "" {
		agent = "lead"
	}
	now := u.now()
	if s.Attention.FlagsLeft(agent, now) <= 0 {
		return nil
	}
	s.Attention.RecordFlag(agent, now)
	return &domain.BriefTag{
		Tag:    "flag",
		Reason: valid.Reason,
		Why:    valid.Why,
		Agent:  agent,
	}
}

// supersedeOlderMenus closes stale unanswered Chief of Staff menus when a newer
// menu arrives, matching Noop's supersedeOlderMenus so blocked menus never pile up.
func (u *Usecase) supersedeOlderMenus(s *domain.State, keepDecisionID, keepJobID string) {
	now := u.now().UTC()
	for i := range s.Decisions {
		d := &s.Decisions[i]
		if d.Kind != "menu" || d.ID == keepDecisionID || d.Applied || d.Closed {
			continue
		}
		d.Closed = true
		d.SupersededBy = keepDecisionID
		d.Answer = "已由新版巡检菜单替代"
		d.AnsweredAt = now
		u.audit(s, "decision.superseded", d.ID, "replaced by "+keepDecisionID)
		for k := range s.Jobs {
			if s.Jobs[k].ID == d.JobID && s.Jobs[k].ID != keepJobID && domain.Busy(s.Jobs[k].Status) {
				s.Jobs[k].Status = "cancelled"
				s.Jobs[k].Enabled = false
				s.Jobs[k].Summary = "已由新版幕僚长巡检替代"
			}
		}
	}
}

// checkStalledJobs implements Noop's sleep-compensated stall watchdog:
// if the wall-clock gap between ticks exceeds 3x the tick interval (host slept),
// the sleep duration is credited back to active jobs' LastActivityAt so waking
// a laptop never falsely flags running agents as stalled.
func (u *Usecase) checkStalledJobs(s *domain.State, tickInterval, stallThreshold time.Duration) bool {
	now := u.now().UTC()
	if tickInterval <= 0 {
		tickInterval = defaultTickInterval
	}
	if stallThreshold <= 0 {
		stallThreshold = defaultStallThreshold
	}
	dirty := false
	sleepCredit := time.Duration(0)
	if !s.LastTickAt.IsZero() {
		if gap := now.Sub(s.LastTickAt); gap > tickInterval*3 {
			sleepCredit = gap - tickInterval
		}
	}
	s.LastTickAt = now

	for i := range s.Jobs {
		j := &s.Jobs[i]
		if j.Status != "running" && j.Status != "queued" {
			continue
		}
		if j.LastActivityAt.IsZero() {
			j.LastActivityAt = now
			dirty = true
			continue
		}
		if sleepCredit > 0 {
			j.LastActivityAt = j.LastActivityAt.Add(sleepCredit)
			dirty = true
		}
		if !j.StallNotified && now.Sub(j.LastActivityAt) >= stallThreshold {
			j.StallNotified = true
			dirty = true
			u.audit(s, "task.stalled", j.ID, j.Title)
			u.appendFeed(s, domain.FeedItem{
				ID:          stableID("feed", fmt.Sprintf("stall:%s:%d", j.ID, j.Runs)),
				Kind:        "notice",
				From:        "守护进程",
				Text:        fmt.Sprintf("任务「%s」已超过 %d 分钟无新进展，可打开对话检查或中断重试。", j.Title, int(stallThreshold.Minutes())),
				Channels:    j.Channels,
				WorkspaceID: j.WorkspaceID,
				JobID:       j.ID,
				TaskID:      j.TaskID,
				Brief: &domain.BriefTag{
					Tag:    "flag",
					Reason: "blocker",
					Why:    "长时间无新进展",
					Agent:  "watchdog",
				},
			})
		}
	}
	return dirty
}
