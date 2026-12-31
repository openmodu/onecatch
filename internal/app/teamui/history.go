package teamui

import (
	"slices"
	"strings"
	"time"

	"github.com/dyike/keel/ui/el"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

// The shared snapshot has already paged through /api/tasks. Filter the same
// rows locally so a phone can search its cached team while disconnected.
func (s *Console) historyRows(jobs []domain.Job) []*domain.Job {
	var rows []*domain.Job
	for i := range jobs {
		j := &jobs[i]
		if !domain.IsHubTask(j.TaskID) || !s.match(j.TaskID+" "+j.Title+" "+j.MemberID) {
			continue
		}
		if s.filter != "" && taskGroup(j.Status) != s.filter {
			continue
		}
		rows = append(rows, j)
	}
	when := func(j *domain.Job) time.Time {
		if s.created && !j.CreatedAt.IsZero() {
			return j.CreatedAt
		}
		return j.LastActivityAt
	}
	slices.SortStableFunc(rows, func(a, b *domain.Job) int { return when(b).Compare(when(a)) })
	return rows
}

func taskGroup(status string) string {
	switch status {
	case "queued", "delegated", "waiting", "blocked":
		return "waiting"
	case "failed", "cancelled":
		return "failed"
	}
	return status
}

func (s *Console) tasks(cx *el.Context, list *el.DivEl) {
	if s.client.Jobs == nil {
		return
	}
	s.search(cx, list)
	filters := el.Div().Row().Wrap().Gap(7)
	for _, f := range []choice{{"", "全部"}, {"running", "执行中"}, {"waiting", "等待中"}, {"paused", "受阻"}, {"completed", "已完成"}, {"failed", "失败或取消"}} {
		label := f.label
		if s.filter == f.value {
			label = "✓ " + label
		}
		filters.Child(action(cx, label, func() { s.filter = f.value; s.count = 50 }))
	}
	order := "按最近更新"
	if s.created {
		order = "按新建时间"
	}
	list.Child(filters.Child(action(cx, order, func() { s.created = !s.created; s.count = 50 })))
	rows := s.historyRows(s.client.Jobs())
	for _, j := range rows[:min(s.count, len(rows))] {
		at := j.LastActivityAt
		if s.created && !j.CreatedAt.IsZero() {
			at = j.CreatedAt
		}
		title := strings.TrimSpace(j.TaskID + "  " + j.Title)
		detail := strings.TrimSpace(j.Status + "  " + j.MemberID + "  " + j.Host)
		if !at.IsZero() {
			detail += "  " + at.Local().Format("01-02 15:04")
		}
		if j.Summary != "" {
			detail += "\n" + j.Summary
		}
		list.Child(link(title, detail, func() { s.client.Task(j.TaskID) }))
	}
	s.more(list, len(rows))
}
