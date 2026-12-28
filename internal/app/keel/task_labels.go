package keeldesktop

import (
	"github.com/dyike/keel/ui/kit"
	"github.com/openmodu/onecatch/internal/app/tasklabels"
	"github.com/openmodu/onecatch/internal/domain/tasks"
)

func taskCategory(t tasks.Task) string { return tasklabels.Resolve(t) }

func categoryLabel(id string) string { return uiText(tasklabels.Label(id)) }

func categorySelect() *kit.SelectView {
	opts := []kit.SelectOption{{Value: "auto", Label: uiText("自动识别")}}
	for _, c := range tasklabels.Categories {
		opts = append(opts, kit.SelectOption{Value: c.ID, Label: uiText(c.Label)})
	}
	v := kit.Select("").Size(32)
	v.SetEntries(opts...)
	return v
}

func taskLocation(t tasks.Task) (string, string) {
	switch {
	case t.WorkerID != "" && t.WorkerID != "local":
		return "monitor", "Worker"
	case t.Worktree == nil:
		return "folder", uiText("项目目录")
	case t.Worktree.Unavailable:
		return "git-fork", uiText("已清理")
	case t.Worktree.Main:
		return "folder", uiText("主工作目录")
	default:
		return "git-fork", "Worktree"
	}
}
