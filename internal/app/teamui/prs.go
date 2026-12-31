package teamui

import (
	"fmt"
	"strings"

	"github.com/dyike/keel/ui/el"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

func (s *Console) pulls(cx *el.Context, list *el.DivEl) {
	p := s.data.Pulls
	if p == nil {
		return
	}
	list.Child(note("最近同步  "+stamp(p.UpdatedAt)), note(p.Error))
	if p.Refreshing {
		list.Child(note("正在同步 GitHub…"))
	}
	list.Child(el.Div().Row().Wrap().Gap(8).Child(
		action(cx, "同步 GitHub", func() { s.load(Request{Op: "prs.refresh"}, false, false) }),
		action(cx, "仓库设置", func() { s.section("github") })))
	for _, op := range p.Ops {
		if op.State == "running" || op.State == "error" {
			list.Child(note(op.PrID + " · " + op.State + " " + op.Message))
		}
	}
	s.search(cx, list)
	filters := el.Div().Row().Wrap().Gap(7)
	for _, f := range []choice{{"", "全部"}, {"mine", "与我有关"}, {"approved", "已通过"}, {"pending", "待审"}, {"changes_requested", "需修改"}, {"conflict", "冲突"}, {"queue", "合并中"}} {
		label := f.label
		if f.value == s.filter {
			label = "✓ " + label
		}
		filters.Child(action(cx, label, func() { s.filter = f.value; s.count = 50 }))
	}
	list.Child(filters)
	count := 0
	for _, pr := range p.Items {
		label := fmt.Sprintf("%s #%d", pr.Repo, pr.Number)
		if !s.match(label + " " + pr.Title + " " + pr.Author) {
			continue
		}
		switch s.filter {
		case "mine":
			if !pr.InvolvesMe {
				continue
			}
		case "queue":
			if pr.Merge == nil {
				continue
			}
		case "conflict":
			if pr.Mergeable != "CONFLICTING" {
				continue
			}
		case "":
		default:
			if pr.ReviewStatus != s.filter {
				continue
			}
		}
		count++
		if count > s.count {
			break
		}
		list.Child(link(pr.Title, label+" · "+pr.Author+"\n"+pullStatus(pr), func() { s.push("pr", Request{Op: "pr", ID: pr.Repo, Number: pr.Number}) }))
	}
	s.more(list, count)
}

func pullStatus(p domain.PullRequest) string {
	parts := []string{p.ReviewStatus, "CI " + p.CI.State, p.Mergeable}
	if p.IsDraft {
		parts = append(parts, "草稿")
	}
	if p.ReviewStale {
		parts = append(parts, "审查已过期")
	}
	if p.LabelUnverified {
		parts = append(parts, "标签未经核实")
	}
	if p.Merge != nil {
		parts = append(parts, "队列 "+p.Merge.State+" "+p.Merge.Note)
	}
	return strings.Join(parts, " · ")
}
func (s *Console) pull(list *el.DivEl, p domain.PullRequest) {
	details := fmt.Sprintf("%s #%d · %s → %s\n%s", p.Repo, p.Number, p.HeadRef, p.BaseRef, p.HeadSha)
	box := card(p.Title, details)
	box.Child(note(pullStatus(p)), note(fmt.Sprintf("%s · %d 个文件 · +%d  −%d · %d 个未解决讨论", p.Author, p.ChangedFiles, p.Additions, p.Deletions, p.UnresolvedThreads)),
		prose(p.Body))
	list.Child(box)
	risks := p.Risks
	if risks.APIChange || risks.PerfRegression || risks.Security != "" {
		box.Child(note("风险提示  " + risks.APISummary + " " + risks.PerfSummary + " " + risks.Security))
	}
	controls := card("PR 操作", "请核对提交和目标分支。操作可能触发远程变更或派发团队任务。")
	command := func(label, op, kind string, edit bool) {
		q := Request{Op: op, Action: kind, ID: p.Repo, Number: p.Number, Head: p.HeadSha, Base: p.BaseRef, Ledger: p.Seen()}
		hint := details
		if op == "pr.title" {
			q.Value, q.Previous = p.Title, p.Title
		}
		if op == "pr.review" {
			hint += "\n填写审核理由。此操作会提交审核决定。"
		}
		if op == "pr.action" && edit {
			hint += "\n填写任务说明。"
		}
		if op == "pr.merge" || kind == "resolve_conflict_and_merge" {
			hint += "\n确认后将提交合并请求，可能直接合入目标分支。"
		}
		controls.Child(link(label, "", func() { s.formFor("确认"+label, hint, q, edit) }))
	}
	if !p.IsDraft && (p.Merge == nil || p.Merge.State == "held") {
		for _, method := range p.AllowedMethods {
			command("合并 · "+method, "pr.merge", method, false)
		}
	}
	if p.Merge != nil {
		command("取消合并", "pr.action", "cancel_merge", false)
	}
	command("修改标题", "pr.title", "", true)
	command("批准", "pr.review", "approved", true)
	command("要求修改", "pr.review", "changes_requested", true)
	command("派发审查", "pr.action", "review", false)
	if p.CI.State == "failed" {
		command("修复 CI", "pr.action", "fix_ci", false)
	}
	if p.Mergeable == "CONFLICTING" {
		command("解决冲突", "pr.action", "resolve_conflict", false)
		if !p.IsDraft && p.Merge == nil {
			command("解决冲突并合并", "pr.action", "resolve_conflict_and_merge", false)
		}
	}
	if p.ReviewStatus == "changes_requested" {
		command("跟进审查", "pr.action", "followup_stale", false)
		command("按审查意见修复", "pr.action", "fix_review", true)
		command("撰写审查回复", "pr.action", "write_review", true)
	}
	command("派发自定义任务", "pr.action", "custom", true)
	if len(p.CI.Checks) > 0 {
		checks := card("持续集成", p.CI.State)
		for _, c := range p.CI.Checks {
			checks.Child(note(c.Status + "  " + c.Name))
		}
		list.Child(checks)
	}
	for _, r := range p.LedgerRounds {
		list.Child(card("内部审查 · "+r.Verdict, stamp(r.Date)).Child(prose(r.Summary)))
	}
	for _, t := range p.LinkedTasks {
		list.Child(link(t.ID+" · "+t.Title, t.State+"  "+t.Step+"\n"+t.Summary, func() { s.client.Task(t.ID) }))
	}
	for _, r := range p.PrivateReports {
		list.Child(link(r.Name, r.Path, func() {
			if r.Kind == "media" {
				s.client.Media(r.Path)
			} else {
				s.push("file", Request{Op: "file", ID: r.Path})
			}
		}))
	}
	if len(p.Story) > 0 {
		history := card("处理经过", "")
		for _, line := range p.Story {
			history.Child(note(stamp(line.At) + " · " + line.Agent + "  " + line.Text))
		}
		list.Child(history)
	}
	for _, d := range p.Discussions {
		list.Child(card(d.Author+" · "+stamp(d.At), strings.TrimSpace(d.State+" "+d.Path)).Child(prose(d.Body)))
	}
	list.Child(controls)
}
