package teamengine

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamlog"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

// PolicyPatch contains the settings exposed by OneCatch. Omitted values
// are left unchanged by the Team Hub settings API.
type PolicyPatch struct {
	Autonomy  *string
	MaxActive *int
	Judge     *bool
}

type Routine = domain.Routine

var interval = regexp.MustCompile(`^(hourly|[1-9][0-9]*[mhd])$`)

func ValidateEvery(every string) error {
	if !interval.MatchString(every) && domain.CalendarMinutes(every) == 0 {
		return errors.New("请使用支持的间隔或计划时间，如 30m、daily 09:00")
	}
	return nil
}

type Settings struct {
	Effective domain.Options
	Current   struct {
		Judge    struct{ Enabled *bool }
		Notify   domain.NotificationOptions `json:"notify_prefs"`
		MCP      []json.RawMessage          `json:"mcp_servers"`
		Commands []domain.Shortcut
	}
}

func (c Connection) Settings(ctx context.Context) (Settings, error) {
	var cfg Settings
	err := c.request(ctx, "settings", "", nil, &cfg)
	return cfg, err
}
func (c Connection) SaveSettings(ctx context.Context, patch map[string]any) error {
	body, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	var reply json.RawMessage
	return c.do(ctx, http.MethodPut, "settings", "application/json", bytes.NewReader(body), &reply)
}

type task struct {
	Loop                                                      *domain.GoalLoop
	ID, Title, Agent, Host, State, Needs, CLI, Model, Summary string
	Attempt                                                   string
	Created, Updated                                          string
	Request                                                   string
	Events                                                    []Event
	Runs                                                      []struct{ TS, Host, CLI, Status, Summary string }
}

func timestamp(s string) time.Time { t, _ := time.Parse(time.RFC3339Nano, s); return t }
func (v task) job() domain.Job {
	status := map[string]string{"inbox": "queued", "active": "running", "waiting": "delegated", "parked": "waiting", "blocked": "paused", "nohost": "blocked", "done": "completed", "failed": "failed", "cancelled": "cancelled"}[v.State]
	if status == "" {
		status = v.State
	}
	attempt, _ := strconv.Atoi(v.Attempt)
	if v.Loop != nil {
		attempt = v.Loop.Round
		if v.Loop.Paused && (v.State == "inbox" || v.State == "nohost" || v.State == "parked") {
			status = "paused"
		}
	}
	return domain.Job{ID: v.ID, TaskID: v.ID, RunID: v.ID, Title: v.Title, Prompt: v.Request, MemberID: v.Agent, Host: v.Host, Requires: v.Needs, Harness: v.CLI, Model: v.Model, Summary: v.Summary, Status: status, CreatedAt: timestamp(v.Created), LastActivityAt: timestamp(v.Updated), Runs: attempt, Loop: v.Loop, Source: domain.HubEngine, Enabled: true}
}

// The hub owns every task and channel. Never persist this view in team.json.
func (e Engine) Project(ctx context.Context, s *domain.State) error {
	c, err := e.Connection()
	if err != nil {
		return err
	}
	var feed struct{ Events []Event }
	if err = c.request(ctx, "feed", "", nil, &feed); err != nil {
		return err
	}
	var status dashboard
	if err = c.request(ctx, "status", "", nil, &status); err != nil {
		return err
	}
	var channels struct {
		Channels []struct {
			Slug, Name, Goal, Created string
			Last                      string `json:"last_activity"`
			Refs                      []string
			Archived                  bool
		}
	}
	if err = c.request(ctx, "channels", "", nil, &channels); err != nil {
		return err
	}
	refs := map[string][]string{}
	for _, ch := range channels.Channels {
		s.Channels = append(s.Channels, domain.Channel{Slug: ch.Slug, Name: ch.Name, Goal: ch.Goal, CreatedAt: timestamp(ch.Created), LastActivityAt: timestamp(ch.Last), Archived: ch.Archived})
		for _, ref := range ch.Refs {
			refs[ref] = append(refs[ref], ch.Slug)
		}
	}
	e.projectFeed(s, feed.Events, status.pending(feed.Events), refs)
	live := make(map[string]domain.Job)
	for _, t := range append(status.Recent, status.Active...) {
		live[t.ID] = domain.Job{Activity: t.Activity, Steps: t.Steps}
	}
	seen := map[string]bool{}
	for offset := 0; ; {
		var page struct {
			Tasks []task
			Total int
		}
		if err = c.request(ctx, fmt.Sprintf("tasks?limit=200&offset=%d", offset), "", nil, &page); err != nil {
			return err
		}
		for _, v := range page.Tasks {
			if !domain.IsHubTask(v.ID) || seen[v.ID] {
				continue
			}
			seen[v.ID] = true
			j := v.job()
			j.Channels = refs[j.ID]
			j.Activity, j.Steps = live[j.ID].Activity, live[j.ID].Steps
			s.Jobs = append(s.Jobs, j)
		}
		offset += len(page.Tasks)
		if offset >= page.Total || len(page.Tasks) == 0 {
			break
		}
	}
	cfg, err := c.Settings(ctx)
	if err != nil {
		return err
	}
	s.Notify, s.Commands = cfg.Current.Notify, cfg.Current.Commands
	s.Autonomy = cfg.Effective.Autonomy
	s.Assistant = cfg.Effective.Assistant
	s.JudgeEnabled = cfg.Current.Judge.Enabled == nil || *cfg.Current.Judge.Enabled
	if n := cfg.Effective.MaxParallel; n != nil {
		s.MaxActive = *n
		s.Paused = *n == 0
	}
	for _, agent := range cfg.Effective.Agents {
		m := domain.Member{FollowsPersonal: agent.FollowsPersonal, CLIs: agent.CLIs, Autonomy: agent.Autonomy, ID: agent.ID, Name: agent.Title, Profile: agent.About, Enabled: true}
		if m.Name == "" {
			m.Name = m.ID
		}
		if len(agent.CLIs) > 0 {
			m.Harness = agent.CLIs[0]
		}
		s.Members = append(s.Members, m)
	}
	s.Connected = true
	return nil
}

var mediaPath = regexp.MustCompile(`^/media/[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,254}$`)
var attached = regexp.MustCompile(`\n*Attached images from the owner \(absolute paths[^\n]*\n(?:- [^\n]*(?:\n|$))+`)

func mediaRefs(refs []string) []string {
	var out []string
	for _, ref := range refs {
		if mediaPath.MatchString(ref) && !slices.Contains(out, ref) {
			out = append(out, ref)
		}
	}
	return out
}

func requestAttachments(request string) (string, []string) {
	loc := attached.FindStringIndex(request)
	if loc == nil {
		return request, nil
	}
	var refs []string
	for _, line := range strings.Split(request[loc[0]:loc[1]], "\n") {
		if strings.HasPrefix(line, "- /") {
			refs = append(refs, "/media/"+path.Base(strings.TrimSpace(line)))
		}
	}
	return strings.TrimSpace(request[:loc[0]] + "\n\n" + request[loc[1]:]), mediaRefs(refs)
}

func (c Connection) Task(ctx context.Context, id string) (teamlog.Session, []teamlog.Record, error) {
	var result teamlog.Session
	if !domain.IsHubTask(id) {
		return result, nil, errors.New("无效的团队任务编号")
	}
	var v task
	if err := c.request(ctx, "tasks/get?id="+id, "", nil, &v); err != nil {
		return result, nil, err
	}
	if v.ID != id {
		return result, nil, errors.New("团队任务编号不匹配")
	}
	j := v.job()
	request, attachments := requestAttachments(v.Request)
	result = teamlog.Session{ID: id, JobID: id, Title: v.Title, Goal: request, Host: v.Host, Harness: v.CLI, Model: v.Model, Status: j.Status, Summary: j.Summary, Attempt: j.Runs, Created: j.CreatedAt, Updated: j.LastActivityAt}
	var records []teamlog.Record
	add := func(text string, owner bool, at time.Time, refs []string) {
		if strings.TrimSpace(text) == "" && len(refs) == 0 {
			return
		}
		records = append(records, teamlog.Record{Owner: owner, Event: agentrun.Event{Attachments: refs, Kind: agentrun.KindMessage, Text: text, At: at}})
	}
	if !slices.ContainsFunc(v.Events, func(ev Event) bool {
		return ev.Kind == "owner" && strings.TrimSpace(ev.Text) == strings.TrimSpace(request) && (len(attachments) == 0 || slices.Equal(attachments, ev.Attachments))
	}) {
		add(request, true, j.CreatedAt, attachments)
	}
	for _, ev := range v.Events {
		if ev.Kind == "owner" && ev.Text == v.Request && request != v.Request {
			continue
		}
		text := ev.Text
		if ev.Withdrawn != "" {
			text += "\n已撤回 " + ev.Withdrawn
		} else if len(ev.Options) > 0 {
			text += "\n" + strings.Join(ev.Options, " · ")
		}
		add(text, ev.Kind == "owner", ev.At, mediaRefs(ev.Attachments))
	}
	for _, r := range v.Runs {
		summary := strings.TrimSpace(r.Summary)
		if summary != "" && !slices.ContainsFunc(records, func(line teamlog.Record) bool { return strings.Contains(line.Event.Text, summary) }) {
			add(r.Summary, false, timestamp(r.TS), nil)
		}
	}
	slices.SortStableFunc(records, func(a, b teamlog.Record) int { return a.Event.At.Compare(b.Event.At) })
	for i := range records {
		records[i].Turn = i + 1
	}
	return result, records, nil
}

func (c Connection) FollowUp(ctx context.Context, id, text string, paths []string) error {
	if !domain.IsHubTask(id) {
		return errors.New("旧版任务已归档，无法继续执行")
	}
	_, err := c.send(ctx, text, id, "", paths, rand.Text(), true)
	return err
}
func (c Connection) post(ctx context.Context, path string, body any, dst any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return c.request(ctx, path, "application/json", bytes.NewReader(raw), dst)
}
func (c Connection) Cancel(ctx context.Context, id string) error { return c.CloseTask(ctx, id, false) }
func (c Connection) CloseTask(ctx context.Context, id string, done bool) error {
	if !domain.IsHubTask(id) {
		return errors.New("无效的团队任务编号")
	}
	var reply struct {
		OK     bool
		Result string
	}
	if err := c.post(ctx, "tasks/cancel", map[string]any{"id": id, "done": done}, &reply); err != nil {
		return err
	}
	want := "cancelled"
	if done {
		want = "done"
	}
	if !reply.OK || reply.Result != want {
		return fmt.Errorf("团队服务未关闭任务 %s (%s)", id, reply.Result)
	}
	return nil
}
func (c Connection) UpdateChannel(ctx context.Context, ch domain.Channel, archive *bool) error {
	patch := map[string]any{"slug": ch.Slug}
	if archive != nil {
		patch["archived"] = *archive
	} else {
		patch["name"] = ch.Name
		patch["goal"] = ch.Goal
	}
	var reply json.RawMessage
	return c.post(ctx, "channels", patch, &reply)
}
func (c Connection) Feedback(ctx context.Context, agent string, useful bool) error {
	var reply json.RawMessage
	return c.post(ctx, "briefing/feedback", map[string]any{"agent": agent, "useful": useful}, &reply)
}
