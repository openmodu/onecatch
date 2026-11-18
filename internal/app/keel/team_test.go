package keeldesktop

import (
	"bytes"
	"fmt"
	"github.com/dyike/keel/ui/kit"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/window"
	domain "github.com/openmodu/onecatch/internal/domain/team"
)

func TestTeamModeSwitchPreservesWorkbenchDraft(t *testing.T) {
	a := teamTestApp(t)
	a.page = ""
	a.prompt = "不要丢失的工作台草稿"
	a.ui.Preferences.Collapsed = false
	root := el.Root(a)
	router, frame, click := alignmentRouter(root, 1100, 800, 1)
	node, ok := alignmentButton(router.AppendSemantics(nil), "自主团队")
	if !ok {
		t.Fatal("mode switch missing")
	}
	if node.Bounds.Max.X > int(a.ui.Preferences.SidebarWidth) {
		t.Fatal("mode switch is not in sidebar")
	}
	click(node.Bounds)
	frame()
	if !a.teamHome() {
		t.Fatal("team mode did not open")
	}
	node, ok = alignmentButton(router.AppendSemantics(nil), "新建目标")
	if !ok {
		t.Fatal("team home missing")
	}
	click(node.Bounds)
	frame()
	if !a.team.form {
		t.Fatal("goal form did not open")
	}
	a.team.title = "团队草稿"
	node, ok = alignmentButton(router.AppendSemantics(nil), "工作台")
	if !ok {
		t.Fatal("workbench switch missing")
	}
	click(node.Bounds)
	frame()
	if a.teamHome() || a.prompt != "不要丢失的工作台草稿" || a.team.title != "团队草稿" {
		t.Fatal("switch lost draft")
	}
	prefs, err := loadUIPreferences(a.backend.service.DataRoot())
	if err != nil || prefs.Mode != "workbench" {
		t.Fatalf("mode not saved: %+v %v", prefs, err)
	}
}
func TestTeamHomeControlsFitNarrowWindow(t *testing.T) {
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.ui.Preferences.Collapsed = true
	for _, width := range []int{480, 1100} {
		router, _, _ := alignmentRouter(el.Root(a), width, 800, 1)
		for _, name := range []string{"新建目标", "暂停调度"} {
			n, ok := alignmentButton(router.AppendSemantics(nil), name)
			if !ok || n.Bounds.Min.X < 0 || n.Bounds.Max.X > width {
				t.Fatalf("width %d: %s offscreen %v", width, name, n.Bounds)
			}
		}
	}
}
func TestRenderTeamPreview(t *testing.T) {
	dir := os.Getenv("ONECATCH_KEEL_PREVIEWS")
	if dir == "" {
		t.Skip("set ONECATCH_KEEL_PREVIEWS")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.ui.Preferences.Collapsed = false
	a.team.snapshot = domain.State{Version: 1, Jobs: []domain.Job{
		{ID: "daily", Title: "每天检查项目 CI 与回归风险", Prompt: "检查近期失败的构建，定位原因并给出修复建议。", WorkspaceID: "OneCatch", Status: "waiting", Summary: "实现已完成，等待 GitHub Actions 结束后继续复核。", IntervalMinutes: 1440, Enabled: true, Runs: 3, TaskID: "task1"},
		{ID: "release", Title: "整理下一版本发布内容", Prompt: "汇总已完成的变更，准备发布说明和验收清单。", WorkspaceID: "OneCatch", Status: "paused", Summary: "发布说明已准备好。是否将这次接口调整标记为不兼容变更？建议标记，并附迁移说明。", Enabled: true, Runs: 1, TaskID: "task2"},
		{ID: "review", Title: "检查任务队列的并发安全", Prompt: "复核重复派发、重启恢复和取消时的状态。", WorkspaceID: "OneCatch", Status: "completed", Summary: "完成 4 项修复，相关回归测试通过。详细证据已保留在对话中。", Enabled: true, Runs: 1, TaskID: "task3", NextRun: time.Now()},
	}}
	for _, width := range []int{1100, 480} {
		if err := window.Screenshot(el.Root(a), width, 900, filepath.Join(dir, fmt.Sprintf("team-%d.png", width))); err != nil {
			t.Fatal(err)
		}
	}
	a.team.form = true
	a.syncTeamPickers()
	if err := window.Screenshot(el.Root(a), 1100, 1000, filepath.Join(dir, "team-form.png")); err != nil {
		t.Fatal(err)
	}
	a.team.form = false
	a.team.snapshot.Members = domain.DefaultMembers()
	a.team.snapshot.Memories = []domain.Memory{{ID: "memory", Text: "先复现错误，再用针对性测试验证修复。", Approved: true}}
	a.team.snapshot.Decisions = []domain.Decision{{ID: "decision", Question: "是否保留旧版配置格式的兼容读取？", Options: []string{"A：保留一个版本", "B：直接迁移"}, Recommendation: "A：保留一个版本"}}
	for _, section := range []string{"members", "memory", "decisions", "policy", "activity"} {
		a.team.manage.section = section
		if err := window.Screenshot(el.Root(a), 1100, 900, filepath.Join(dir, "team-"+section+".png")); err != nil {
			t.Fatal(err)
		}
	}

}

func teamTestApp(t *testing.T) *app {
	t.Helper()
	a := dagTestApp(t)
	icon, err := png.Decode(bytes.NewReader(appIcon))
	if err != nil {
		t.Fatal(err)
	}
	a.logo = kit.Image(icon, "OneCatch").Size(22, 22).Rounded(5)
	return a
}

func TestTeamManagementNavigationAndNewGoal(t *testing.T) {
	a := teamTestApp(t)
	a.ui.Preferences.Mode = "team"
	a.ui.Preferences.Collapsed = false
	router, frame, click := alignmentRouter(el.Root(a), 1100, 850, 1)
	for _, name := range []string{"团队成员", "长期记忆", "决策收件箱", "自主等级与调度", "活动与审计"} {
		node, ok := alignmentButton(router.AppendSemantics(nil), name)
		if !ok {
			t.Fatal(name)
		}
		click(node.Bounds)
		frame()
		if a.team.manage.section == "" {
			t.Fatal("management page not opened")
		}
	}
	node, ok := alignmentButton(router.AppendSemantics(nil), "新建目标")
	if !ok {
		t.Fatal("new goal missing")
	}
	click(node.Bounds)
	frame()
	if a.team.manage.section != "" || !a.team.form {
		t.Fatal("new goal hidden by management page")
	}
	if teamMemberValue(a.team.member.Value()) != "" {
		t.Fatal("default member submitted as member ID")
	}
}
