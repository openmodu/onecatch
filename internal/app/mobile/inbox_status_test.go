package mobile

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/window"
	"github.com/openmodu/onecatch/internal/domain/workspaces"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func inboxStatusFixture() *client {
	a := &client{page: inbox, device: worker.Info{ID: "dev", Name: "Desktop"}}
	a.host.Projects = []worker.WorkspaceMapping{{ID: "ws-demo", Name: "onecatch", Path: "/work/onecatch"}}
	now := time.Now()
	for i, item := range []struct {
		title  string
		agent  agentrun.Runtime
		status string
	}{
		{"统一移动端和桌面端的会话权限", "codex", "running"},
		{"多项任务协助请求", "agy", "succeeded"},
		{"检查移动端列表的触控区域", "codex", "paused"},
		{"验证工作区的自动构建", "claude", "failed"},
		{"审查移动端 UI 设计问题", "agy", "interrupted"},
		{"修复 Keel 聊天界面左右边缘错位", "codex", "queued"},
		{"提交更新到本地仓库", "dsh", "succeeded"},
		{"优化用量页刷新逻辑", "codex", "succeeded"},
	} {
		run := mobile.RunView{ID: fmt.Sprint(i + 1), WorkspaceID: "ws-demo", Runtime: item.agent, Status: item.status, Title: item.title, StartedAt: now.Add(-time.Duration(i) * 55 * time.Minute)}
		if i == 3 || i == 4 || i == 6 {
			run.Worktree = &workspaces.Worktree{Branch: "fix/list"}
		}
		a.host.Runs = append(a.host.Runs, run)
	}
	return a
}

func TestInboxStatusPlacement(t *testing.T) {
	for _, tc := range []struct {
		width  int
		drawer bool
	}{
		{320, false},
		{390, false},
		{744, true},
		{1024, false},
	} {
		a := inboxStatusFixture()
		a.overlayDrawerOpen = tc.drawer
		root := el.Root(a)
		var router input.Router
		var ops op.Ops
		for range 2 {
			ops.Reset()
			root.Layout(layout.Context{Ops: &ops, Source: router.Source(), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(tc.width, 800))})
			router.Frame(&ops)
		}
		bounds := map[string]image.Rectangle{}
		var visit func(input.SemanticNode)
		visit = func(n input.SemanticNode) {
			if name := n.Desc.Label; name != "" && bounds[name].Empty() {
				bounds[name] = n.Desc.Bounds
			}
			for _, c := range n.Children {
				visit(c)
			}
		}
		for _, n := range router.AppendSemantics(nil) {
			visit(n)
		}
		for i, name := range []string{"运行中", "已完成", "已暂停", "失败", "已中断", "排队中"} {
			r := a.host.Runs[i]
			status := bounds[name]
			var row image.Rectangle
			for label, b := range bounds {
				if strings.HasPrefix(label, r.Title+" · ") && strings.HasSuffix(label, " · "+name) {
					row = b
				}
			}
			if status.Empty() || !status.In(row) || status.Max.X > row.Min.X+30 || status.Min.Y < row.Min.Y+row.Dy()/2 || status.Dx() != status.Dy() {
				t.Errorf("width %d: expected %s below agent, got %v in row %v", tc.width, name, status, row)
			}
		}
	}
}

func TestPreviewInboxStatuses(t *testing.T) {
	dir := os.Getenv("ONECATCH_PREVIEW")
	if dir == "" {
		t.Skip("set ONECATCH_PREVIEW to render session statuses")
	}
	defer applyTheme(ui.dark)
	for _, dark := range []bool{false, true} {
		a := inboxStatusFixture()
		applyTheme(dark)
		a.dark = dark
		name := "list-light.png"
		if dark {
			name = "list-dark.png"
		}
		if err := window.Screenshot(el.Root(a), 390, 720, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}
