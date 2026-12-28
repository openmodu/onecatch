// Package tasklabels shares session display categories between desktop and mobile.
package tasklabels

import (
	"regexp"
	"strings"

	"github.com/openmodu/onecatch/internal/domain/tasks"
)

type Category struct {
	ID, Label string
	rule      *regexp.Regexp
}

var Categories = []Category{
	{"fix", "修复", regexp.MustCompile(`(?i)修复|修正|报错|崩溃|排错|\b(fix|debug|bugfix|hotfix)\b`)},
	{"refactor", "重构", regexp.MustCompile(`(?i)重构|代码整理|\brefactor\b`)},
	{"perf", "性能", regexp.MustCompile(`(?i)性能|提速|卡顿|降低.{0,8}(延迟|内存|耗时)|\b(performance|latency|optimi[sz]e)\b`)},
	{"test", "测试", regexp.MustCompile(`(?i)测试|\btests?\b`)},
	{"docs", "文档", regexp.MustCompile(`(?i)文档|说明书|\b(documentation|readme|docs?)\b`)},
	{"research", "调研", regexp.MustCompile(`(?i)调研|研究|分析|解释|评估|审查|\b(research|investigate|explain|analy[sz]e|review)\b`)},
	{"chore", "维护", regexp.MustCompile(`(?i)依赖|构建|发布|升级|清理|安装|合并|\b(dependencies|release|upgrade|cleanup|merge)\b`)},
	{"feat", "功能", regexp.MustCompile(`(?i)新增|添加|增加|实现|支持|开发|接入|改进|优化|\b(add|implement|introduce|support|create)\b`)},
	{"other", "其他", nil},
}

var categoryPrefix = regexp.MustCompile(`(?i)^(?:(?:codex|onecatch)/)?(feat|fix|refactor|perf|docs|test|research|chore)(?:\([^)]*\))?!?[:/ -]`)

// Legacy sessions have no stored type. Infer a display label locally only.
func Resolve(t tasks.Task) string {
	if t.Category != "" && tasks.ValidCategory(t.Category) {
		return t.Category
	}
	first, _, _ := strings.Cut(t.Prompt, "\n")
	for _, text := range []string{t.Title, first[:min(len(first), 500)]} {
		if m := categoryPrefix.FindStringSubmatch(text); m != nil {
			return strings.ToLower(m[1])
		}
		for _, c := range Categories {
			if c.rule != nil && c.rule.MatchString(text) {
				return c.ID
			}
		}
	}
	if t.Worktree != nil {
		if m := categoryPrefix.FindStringSubmatch(t.Worktree.Branch); m != nil {
			return strings.ToLower(m[1])
		}
	}
	return "other"
}

func Label(id string) string {
	for _, c := range Categories {
		if c.ID == id {
			return c.Label
		}
	}
	return "其他"
}
