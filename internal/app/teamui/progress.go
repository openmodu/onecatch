package teamui

import (
	"fmt"
	"strings"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

const FinishNotice = "团队服务会停止当前执行，同时结束子任务并关闭相关决定卡。"

func Latest(j domain.Job) string {
	a := j.Activity
	if a == nil {
		return ""
	}
	parts := []string{}
	if a.Model != "" {
		parts = append(parts, a.Model)
	}
	if a.Steps > 0 {
		parts = append(parts, fmt.Sprintf("第 %d 步", a.Steps))
	}
	if at, err := time.Parse(time.RFC3339Nano, a.At); err == nil {
		parts = append(parts, at.Local().Format("15:04:05"))
	}
	if a.Step != "" {
		parts = append(parts, a.Step)
	}
	return strings.Join(parts, " · ")
}
func Progress(j domain.Job) el.Element {
	if j.Activity == nil && len(j.Steps) == 0 {
		return nil
	}
	col := el.Div().WFull().Gap(6)
	if a := j.Activity; a != nil {
		col.Child(el.Text(Latest(j)).TextSize(13).Medium().TextColor(theme.Text))
		if len(a.Plan) > 0 {
			col.Child(el.Text("执行计划").TextSize(13).Medium().TextColor(theme.Text))
		}
		for _, p := range a.Plan {
			mark := "○"
			switch p.State {
			case "active":
				mark = "▶"
			case "done":
				mark = "✓"
			}
			col.Child(el.Text(mark + "  " + p.Text).TextSize(13).TextColor(theme.Text))
		}
	}
	if len(j.Steps) > 0 {
		col.Child(el.Text("最近步骤").TextSize(13).Medium().TextColor(theme.Text))
	}
	for _, v := range j.Steps {
		col.Child(el.Text(strings.TrimSpace(v.Day + " " + v.Time + " " + v.Host + "  " + v.Text)).TextSize(13).LineHeight(1.45).TextColor(theme.Muted))
	}
	return col
}
