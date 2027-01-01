package teamui

import (
	"fmt"
	"strings"

	"github.com/dyike/keel/ui/el"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

func (s *Console) NewLoop() {
	s.formFor("新建目标 Loop", "写下目标和验收条件，默认最多 5 轮。每轮执行和验收都会使用 Agent 额度。\n示例  --max 3 核对周报 --until 每个数字都附上来源", Request{Op: "loop.start"}, true)
}

func loopDetail(j *domain.Job) string {
	l := j.Loop
	status := map[string]string{"queued": "排队中", "running": "执行中", "paused": "等待决策", "waiting": "等待下一轮", "blocked": "等待主机", "completed": "已完成", "failed": "未达标", "cancelled": "已停止"}[j.Status]
	if status == "" {
		status = j.Status
	}
	if l.Paused && j.Status == "running" {
		status = "本轮结束后暂停"
	} else if l.Paused && j.Status == "paused" {
		status = "已暂停"
	}
	lines := []string{fmt.Sprintf("%s · %d/%d 轮", status, l.Round, l.Max)}
	if l.Agent != "" && l.Agent != "auto" {
		lines = append(lines, l.Agent)
	} else if j.Harness != "" {
		lines = append(lines, j.Harness)
	}
	if l.Repo != "" {
		lines = append(lines, l.Repo)
	}
	if l.Every != "" {
		lines = append(lines, "间隔 "+l.Every)
	}
	if l.WakeAt != "" && !l.Paused && j.Status == "waiting" {
		lines = append(lines, "下轮 "+stamp(l.WakeAt))
	}
	return strings.TrimSpace(strings.Join(lines, " · ") + "\n" + l.Last)
}

func (s *Console) loops(list *el.DivEl) {
	list.Child(link("新建目标 Loop", "也可以在对话发送 /loop 目标 --until 验收条件", s.NewLoop))
	list.Child(note("首次立即排队，通过验收就结束。可在目标前加 --max 3、--agent agy、--repo owner/name 或 --every 10m。"))
	var rows []*domain.Job
	for _, j := range s.historyRows(s.client.Jobs()) {
		if j.Loop != nil {
			rows = append(rows, j)
		}
	}
	for _, j := range rows[:min(s.count, len(rows))] {
		id := j.TaskID
		title := id + "  " + j.Title
		box := card(title, loopDetail(j)).Child(link("查看执行记录", "", func() { s.client.Task(id) }))
		switch j.Status {
		case "completed", "failed", "cancelled":
		default:
			action, label := "pause", "暂停"
			if j.Loop.Paused {
				action, label = "resume", "恢复"
			}
			box.Child(link(label, "", func() {
				s.load(Request{Op: "loop", ID: id, Action: action}, true, false)
			}), link("停止循环", "", func() {
				s.formFor("停止循环", title+"\n停止后将取消任务，保留已有记录。", Request{Op: "loop", ID: id, Action: "stop"}, false)
			}))
		}
		list.Child(box)
	}
	s.more(list, len(rows))
}
