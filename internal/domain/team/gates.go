package team

import (
	"slices"
	"strings"
)

// Approvable hard gates that stay locked by default for autonomous team runs
// until the owner explicitly approves a decision for that specific task.
const (
	GatePush    = "push"
	GateMerge   = "merge"
	GateRelease = "release"
	GatePublish = "publish"
)

// PermanentDisallowedTools are never unlocked for autonomous team tasks, even
// under an approved gate override (aligned with Noop ALWAYS_GATES).
var PermanentDisallowedTools = []string{
	"Bash(rm -rf /:*)",
	"Bash(rm -rf ~:*)",
	"Bash(gh repo delete:*)",
	"Bash(gh secret:*)",
	"Bash(pkill:*)",
	"Bash(killall:*)",
}

var protectedPushBranches = []string{"main", "master"}
var restrictedPushFlags = []string{"--force", "-f", "--all", "--mirror"}

// DefaultBranchPushGates blocks explicit pushes to protected branches across
// refspec forms (`origin main`, `+main`, `HEAD:main`, `refs/heads/main`,
// `git -C dir push ...`) while still allowing feature branches like `agent/fix-main`.
func DefaultBranchPushGates(branches ...string) []string {
	if len(branches) == 0 {
		branches = protectedPushBranches
	}
	var rules []string
	for _, push := range []string{"git push *", "git -C * push *"} {
		for _, b := range branches {
			refs := []string{" " + b, " +" + b, ":" + b, " refs/heads/" + b, " +refs/heads/" + b, ":refs/heads/" + b}
			for _, r := range refs {
				rules = append(rules, "Bash("+push+r+")", "Bash("+push+r+" *)")
			}
		}
	}
	return rules
}

var approvableGateTools = map[string][]string{
	GatePush: nil, // populated dynamically from DefaultBranchPushGates + restrictedPushFlags
	GateMerge: {
		"Bash(gh pr merge:*)",
		"Bash(gh pr review --approve:*)",
	},
	GateRelease: {
		"Bash(gh release create:*)",
		"Bash(gh release delete:*)",
		"Bash(gh repo edit:*)",
	},
	GatePublish: {
		"Bash(npm publish:*)",
		"Bash(cargo publish:*)",
		"Bash(pnpm publish:*)",
		"Bash(bun publish:*)",
	},
}

func pushGateTools() []string {
	out := DefaultBranchPushGates()
	for _, flag := range restrictedPushFlags {
		out = append(out, "Bash(git push "+flag+":*)")
	}
	return out
}

// DisallowedTools returns the full Claude Code --disallowedTools rule list
// for a team run. When override is true (owner approved a decision for this run),
// approvable gates are relaxed until the run finishes or pauses for a new
// decision; PermanentDisallowedTools and owner-configured extra rules stay locked.
func DisallowedTools(override bool, extra []string) []string {
	tools := append([]string(nil), PermanentDisallowedTools...)
	if !override {
		tools = append(tools, pushGateTools()...)
		for _, gate := range []string{GateMerge, GateRelease, GatePublish} {
			tools = append(tools, approvableGateTools[gate]...)
		}
	}
	for _, rule := range extra {
		if trimmed := strings.TrimSpace(rule); trimmed != "" && !slices.Contains(tools, trimmed) {
			tools = append(tools, trimmed)
		}
	}
	return tools
}

// DisallowedToolsForGates returns the Claude Code --disallowedTools entries
// excluding explicitly named gates.
func DisallowedToolsForGates(unlocked []string) []string {
	tools := append([]string(nil), PermanentDisallowedTools...)
	if !slices.Contains(unlocked, GatePush) {
		tools = append(tools, pushGateTools()...)
	}
	for _, gate := range []string{GateMerge, GateRelease, GatePublish} {
		if slices.Contains(unlocked, gate) {
			continue
		}
		tools = append(tools, approvableGateTools[gate]...)
	}
	return tools
}

// HardGatePromptNote tells every runtime (including Codex/Modu) which actions
// are hard-gated so the agent turns them into structured ask_human decisions
// instead of failing mid-run or bypassing owner intent.
func HardGatePromptNote(unlocked []string) string {
	var locked []string
	labels := map[string]string{
		GatePush:    "向 main/master 推送或强推",
		GateMerge:   "合并或批准 PR",
		GateRelease: "创建/删除 Release 或修改仓库设置",
		GatePublish: "发布公开包（npm/cargo/pnpm/bun）",
	}
	for _, gate := range []string{GatePush, GateMerge, GateRelease, GatePublish} {
		if !slices.Contains(unlocked, gate) {
			locked = append(locked, labels[gate])
		}
	}
	var b strings.Builder
	b.WriteString("\n## 硬门控（Hard Gates）\n")
	b.WriteString("- 永久禁止：删除仓库、修改仓库密钥、`rm -rf /` 或 `~`、`pkill` / `killall`（只按精确 PID 终止自己启动的进程）。\n")
	if len(locked) > 0 {
		b.WriteString("- 未经老板本轮明确批准，禁止执行：" + strings.Join(locked, "、") + "。\n")
		b.WriteString("- 当任务推进到需要上述动作时，先完成所有本地验证并附上证据，返回 `ask_human` 决策卡（给出 2–3 个选项并将推荐项放第一位）请老板一键确认；批准后仅对本次运行临时解锁。\n")
	}
	return b.String()
}

// IsTeamWorkflow reports whether a workflow definition belongs to autonomous
// team execution and should carry team contracts and hard gates.
func IsTeamWorkflow(id string) bool {
	return id == "team_goal" ||
		id == "team_lead" ||
		id == "team_chief_of_staff" ||
		id == "team_judge" ||
		strings.HasPrefix(id, "team-goal-") ||
		strings.HasPrefix(id, "team-lead-") ||
		strings.HasPrefix(id, "team-cos-")
}
