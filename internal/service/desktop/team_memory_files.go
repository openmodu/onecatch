package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/pkg/localfile"
)

const maxTeamMemorySnapshotDays = 14

// syncTeamMemoryArchive mirrors approved team memories into human-readable
// layered Markdown files (<data-root>/team/memory/{focus,taste,principles,lessons}.md)
// and keeps one immutable daily snapshot per day for up to 14 days.
func (a *Service) syncTeamMemoryArchive(state domain.State) error {
	root := a.DataRoot()
	if strings.TrimSpace(root) == "" {
		return nil
	}
	return writeTeamMemoryArchive(root, state, time.Now().UTC())
}

func writeTeamMemoryArchive(root string, state domain.State, now time.Time) error {
	memDir := filepath.Join(root, "team", "memory")
	if err := os.MkdirAll(memDir, 0700); err != nil {
		return err
	}
	categories := []struct {
		key   string
		title string
		hint  string
	}{
		{domain.MemoryFocus, "当前重心（Focus）", "近期目标、优先级和正在推进的主线。"},
		{domain.MemoryPrinciples, "工作原则（Principles）", "工程底线、架构约束与不可妥协的红线。"},
		{domain.MemoryTaste, "审美与品味（Taste）", "代码风格、产品交互品味与汇报偏好。"},
		{domain.MemoryLessons, "经验与踩坑（Lessons）", "已验证的仓库经验、工具坑点与排障记录。"},
	}

	rendered := make(map[string]string, len(categories))
	for _, c := range categories {
		var b strings.Builder
		b.WriteString("# " + c.title + "\n\n")
		b.WriteString("> " + c.hint + "\n\n")
		count := 0
		for _, m := range state.Memories {
			if !m.Approved || domain.NormalizeMemoryCategory(m.Category) != c.key {
				continue
			}
			count++
			scope := ""
			if m.WorkspaceID != "" || m.MemberID != "" {
				parts := []string{}
				if m.WorkspaceID != "" {
					parts = append(parts, "project:"+m.WorkspaceID)
				}
				if m.MemberID != "" {
					parts = append(parts, "member:"+m.MemberID)
				}
				scope = fmt.Sprintf(" `[%s]`", strings.Join(parts, " "))
			}
			b.WriteString("- " + strings.ReplaceAll(strings.TrimSpace(m.Text), "\n", " ") + scope + "\n")
		}
		if count == 0 {
			b.WriteString("（暂无已确认条目）\n")
		}
		content := b.String()
		rendered[c.key] = content
		if err := localfile.WriteTextAtomic(filepath.Join(memDir, c.key+".md"), content); err != nil {
			return err
		}
	}

	// Keep one daily snapshot for audit/rollback (up to 14 days).
	snapRoot := filepath.Join(root, "team", "memory-snapshots")
	todayDir := filepath.Join(snapRoot, now.UTC().Format("2006-01-02"))
	if _, err := os.Stat(todayDir); os.IsNotExist(err) {
		if err := os.MkdirAll(todayDir, 0700); err == nil {
			for key, content := range rendered {
				_ = localfile.WriteTextAtomic(filepath.Join(todayDir, key+".md"), content)
			}
			pruneOldMemorySnapshots(snapRoot, maxTeamMemorySnapshotDays)
		}
	}
	// Mirror topic channels into <data-root>/team/channels/<slug>.md (aligned with Noop channels/<slug>.md).
	if len(state.Channels) > 0 {
		chDir := filepath.Join(root, "team", "channels")
		if err := os.MkdirAll(chDir, 0700); err == nil {
			for _, ch := range state.Channels {
				slug := domain.SlugifyChannel(ch.Slug)
				if slug == "" || slug != strings.ToLower(strings.TrimSpace(ch.Slug)) || strings.ContainsAny(slug, `/\`) {
					continue
				}
				status := "active"
				if ch.Archived {
					status = "archived"
				}
				var cb strings.Builder
				cb.WriteString("---\n")
				cb.WriteString("slug: " + slug + "\n")
				cb.WriteString("name: " + ch.Name + "\n")
				cb.WriteString("status: " + status + "\n")
				if ch.Goal != "" {
					cb.WriteString("goal: " + ch.Goal + "\n")
				}
				cb.WriteString("---\n\n")
				cb.WriteString("# " + ch.Name + "\n\n")
				if ch.Goal != "" {
					cb.WriteString(ch.Goal + "\n")
				}
				_ = localfile.WriteTextAtomic(filepath.Join(chDir, slug+".md"), cb.String())
			}
		}
	}

	return nil
}

func pruneOldMemorySnapshots(snapRoot string, keep int) {
	entries, err := os.ReadDir(snapRoot)
	if err != nil {
		return
	}
	var days []string
	for _, e := range entries {
		if e.IsDir() {
			days = append(days, e.Name())
		}
	}
	slices.Sort(days)
	if len(days) <= keep {
		return
	}
	for _, old := range days[:len(days)-keep] {
		_ = os.RemoveAll(filepath.Join(snapRoot, old))
	}
}
