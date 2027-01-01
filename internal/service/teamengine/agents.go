package teamengine

import (
	_ "embed"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const toolExport = "OneCatch team tools v4"

//go:embed personal.ts
var personalModel string

//go:embed tools.ts
var localTools string

// A direct CLI invocation may share a running daemon's export. Avoid taking
// its lifetime lock when no migration is needed.
func needsTools(code string) bool {
	src, err := os.ReadFile(filepath.Join(code, "backend/src/core.ts"))
	return err == nil && !strings.HasPrefix(string(src), "// "+toolExport+"\n")
}

// Apply the same transition to fresh installations and cached API-only exports.
// The backend keeps its queue, leases, worktrees, gate, result parser, and
// native Claude/Codex transports. Additional transports run a single adapter
// in this executable. No command line or executable path comes from a client.
func prepareExport(code string) error {
	if err := prepareAPIOnly(code); err != nil {
		return err
	}
	root, err := os.OpenRoot(code)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := root.Lstat(".git"); !os.IsNotExist(err) {
		return errors.New("团队服务目录包含 Git 仓库，未修改源码")
	}
	if _, err := root.Stat("backend/src/core.ts"); os.IsNotExist(err) {
		return nil // A CLI-only package has no embedded task runner.
	}
	return adaptSources(root, slices.Concat(policySources, agentSources), toolExport)
}

// Older exports already contain the base transport edits. Match by digest and
// path, so an offline upgrade never applies a patch to a locally modified file.
var cachedTools = map[string]string{
	"97be9b580a742ea4e96b2e0e440eee481ee2918d4421107be6ce7e46991771a3": "backend/src/core.ts",
	"0607614b79ffdd6c37e2e0bc696870a62d9d51a7220fcbf0d7e9f86e09003d77": "backend/src/core.ts",
	"36bbda8d41da3b6ee3cc4c72c1f1dc8b187d704b7f15dc1d02965e5a92c03e4c": "backend/src/core.ts",
	"71e7a2f84216f2682fd46a64890067edacddfeeaf7d2ac4fe244e4e936c1ee88": "backend/src/accounts.ts",
	"b096998b44a1788b561fe064a37752108e6c0d3caf5524ab46df3fceac457b09": "backend/src/accounts.ts",
	"b1eb4c1d3a63c6aa80e6bb9629047ec663c25e94c70a1407b34069007cfc18d7": "backend/src/cli.ts",
	"6e60fa9f8351f8aada9590f2cfcc6b17893a77bf17a530a0605f0f759f9e1980": "backend/src/runner.ts",
	"b49ba30a3637fe1aa43941281ec3c8f6195eaf25d84fe57bdc770df91c263a0b": "backend/src/server.ts",
	"3da227ee7c8d4465b7f839e2254c063a61a3c1706c0b67511ca263298e268609": "backend/src/brain.ts",
	"4e671bde9628df32b615222d333cfa5240b31ff8ce04edc689f08fb22be6428b": "backend/src/visual.ts",
	"0444b1dbe52a60f1ce7703628673b5a125e14753d942a0faffe750827d13af89": "backend/src/cloud.ts",
}

var policySources = []managedSource{
	{"backend/src/core.ts", "1dd1d6ecbc299bf57172ed4d9e40c391137d922e9030bcf50d0cd87da1554e21", []sourceEdit{
		{`export const AGENT_CLIS =`, "\n", `const commands: Record<string, string> = JSON.parse(process.env.ONECATCH_TEAM_COMMANDS ?? '{"claude":"claude","codex":"codex"}');
export const AGENT_CLIS = Object.keys(commands);`},
		{`.filter((c) => Bun.which(c)).map((c)`, " =>", `.filter(which).map((c)`},
		{`  return allowedClis(meta, cfg).find(which)`, "\n", `  return allowedClis(meta, cfg).find(c => AGENT_CLIS.includes(c) && which(c)) ?? null;`},
	}},
	{"backend/src/accounts.ts", "0762f241cee21ebef44648b6061bc23c6cc9e9aced17d042886446fcf3eea4e3", []sourceEdit{
		// Retain the service's error classification for completed attempts.
		{"/** A bare ", "", ""},
	}},
}

var agentSources = []managedSource{
	{"backend/cloud/src/tools.ts", "f16f12a9a548600afcbfdedd25c5c886b65fd82411828f1605109a5c3c66b595", nil},
	{"backend/src/visual.ts", "de33fc9d82cff9547d9cd21b7336395e3c1d262b54f28499c82f4c6a4881bc7a", []sourceEdit{
		{`, ["claude", "agent"]`, "\n", `];
  const agents = Object.values(JSON.parse(process.env.ONECATCH_TEAM_COMMANDS ?? "{}")) as string[];
  for (const bin of agents) need.push([bin, "agent"]);`},
		{`, ["script", "headless login"]`, ");", ""},
		{`!["claude", "codex", "bun"]`, ".includes(m)", `![...agents, "bun"]`},
	}},
	{"backend/src/brain.ts", "08c59330e4822e56b086f96afc8bfb648096193840d480bb9f310994db4e3f08", nil},
	{"backend/src/runner.ts", "07bb9bcac37efbaade20f72f0634ba33ba643203e2f537530108ada94f3fec2f", []sourceEdit{
		{`import { accountEnv,`, "claudeAuthArgs,", "import { AGENT_CLIS } from \"./core\";\nimport { accountEnv, "},
		{`  const c = cfg.clis?.[cli] ?? {};`, "\n", `  if (!AGENT_CLIS.includes(cli)) throw new Error("unknown agent");
  if (cli !== "claude" && cli !== "codex") {
    if (!process.env.ONECATCH_TEAM_BIN) throw new Error("missing team agent launcher");
    return [process.env.ONECATCH_TEAM_BIN, "team-agent", cli];
  }
  const c = cfg.clis?.[cli] ?? {};`},
		{`  if (Array.isArray(cfg.clis?.[cli]?.command)) return`, " { args:", `  if ((cli !== "codex" && cli !== "claude") || Array.isArray(cfg.clis?.[cli]?.command)) return`},
	}},
	{"backend/src/cli.ts", "3076c3b052ae3c690d05ad2ecca8a659cffb8a1b145dc919e884d3e537f47689", []sourceEdit{
		{`import { accountEnv, accountsStatus,`, "\n", `import { AGENT_CLIS } from "./core";
import { accountEnv, classify, classifyFor, failoverAccount, networkBlocked, pickAccount, reportFailure, reportNetworkBlock, taskAccount } from "./accounts";`},
		{`  const installed = (c: string) => !!Bun.which(c);`, "  const agent = meta.agent", `  await sharedSecrets(cfg);
  const first = taskAccount(cfg, meta);
`},
		{"  if (queuedNow) await sharedSecrets(cfg, fetch,", "\n", ""},
		{"meta.account = acct.name;", "\n", "delete meta.account;"},
		// A structured task failure may itself discuss a quota or a 401.
		// Never replay a completed tool response based on its subject matter.
		{`    const failure = res.status === "failed" ? classifyFor`, "\n", `    const failure = res.status === "failed" && res.summary?.startsWith("agent returned no result block.") ? classifyFor(acct, out) : null;`},
		{"    const next: typeof first | null = hop", "\n", "    const next = failoverAccount(cfg, acct, wanted);"},
		{"      const was = ", "        await _commitPush(`[", `      await locked(async () => {
        await _pull();
        journal(host, meta.id + " " + cli + " (" + failure + ") 改用 " + next.cli);
`},
		{", ...pendingLoginIds()", "]", ""},
		{`    if (r.id.startsWith("L-")) {`, `    if (r.source === "chat-amend")`, ""},
		{"  await retryLogins(cfg);", " await handleReplies(cfg, host);", "  if (primary)"},
		{`    if (!pickAccount(cfg, ["claude", "codex"]`, "\n", `    if (!pickAccount(cfg, AGENT_CLIS)) { stall = L("no available agent", "本机暂无可用执行工具"); break; }`},
		{`stall = L("no usable AI account for`, "\n", `stall = L("no available agent for the queued tasks", "排队任务指定的执行工具暂不可用"); break; }`},

		{"  const accts = accountsStatus(cfg);", "  console.log(C.dim(", ""},
	}},
	// These modules are already the API-only variants at this point.
	{"backend/src/cloud.ts", "c4adda218fbb09113db2b16d8fef003c77ed2c4719c7b99df5a29a196cac2589", []sourceEdit{
		{", setHostAuth", ", updateFleet", ""},
		{`    } else if (it.type === "auth")`, `    } else if (it.type === "brief"`, ""},
	}},
	{"backend/src/server.ts", "0a0eaf2befa606e14ab8ce5fe9e1b5a00cda22c4041910da3ac99dd405d576b7", []sourceEdit{
		{"import { type AccountInfo,", "\n", `import { AGENT_CLIS, cliOrder } from "./core";`},
		{`    clis: h.caps.filter(`, "    running: active.filter(", `    clis: cliOrder(h.caps.map(c => c.startsWith("cli:") ? c.slice(4) : "")),
`},
		{`, "claude_accounts", "github"`, "]", `, "github"`},
		{`options: { clis: [["claude"]`, ", autonomy:", `options: { clis: AGENT_CLIS.flatMap(a => [[a], ...AGENT_CLIS.filter(b => b !== a).map(b => [a, b])])`},
		{"/** Only a short label, a bounded integer priority", "export async function saveSettings", ""},
		{"/** The owner pins how a machine signs in", "const AMEND_MS", ""},
		{`      if (url.pathname === "/api/fleet/auth"`, `      if (url.pathname === "/api/media"`, ""},
	}},
}

// Apply the same preferences to fresh installs and the earlier tool adapters.
// A message retains its selection across tool rounds. Explicit task, watch and
// member settings take precedence over the personal default.
var personalEdits = map[string][]sourceEdit{
	"backend/src/accounts.ts": {
		{"", "const QUOTA =", localTools + "\n"},
	},
	"backend/src/core.ts": {
		{`export const which =`, "\n", `export const agentBinary = (id: string) => Object.hasOwn(commands, id) ? commands[id] : id;
export const which = (bin: string) => !!agentBinary(bin) && Bun.which(agentBinary(bin)) !== null;
const runtimes = JSON.parse(process.env.ONECATCH_TEAM_RUNTIMES ?? "{}");
export const agentModel = (cfg: Cfg, id: string) => cfg.clis?.[id]?.model || runtimes[id]?.defaultModel;`},
		{`  if (meta.cli_hint ===`, "\n}", `  if (AGENT_CLIS.includes(meta.cli_hint)) return [meta.cli_hint];
  return personalOrder(cfg);`},
		{`  const per = cfg.clis?.agents?.[`, "/** What the planner", `  const per = cliOrder(cfg.clis?.agents?.[meta.agent || "lead"]);
  if (per.length) return per;
  const personal = cliOrder(cfg.clis?.personal);
  if (personal.length) return personal;
  return process.env.HUB_SYNC === "local" ? personalOrder(cfg) : null;
}

export function personalOrder(cfg: Cfg): string[] {
  const selected = cliOrder(cfg.clis?.personal);
  if (selected.length) return selected;
  return cliOrder(["agy", "claude", "codex", ...AGENT_CLIS]).filter(which).slice(0, 2);
}

`},
		{`  const hint = suggestion ===`, "\n", `  const hint = typeof suggestion === "string" && AGENT_CLIS.includes(suggestion) ? suggestion : "";`},
		{`(cfg.fleet?.plan_wait_minutes ??`, " * 60_000)", `(cfg.fleet?.plan_wait_minutes ?? (process.env.HUB_SYNC === "local" ? 0 : 3))`},
	},
	"backend/src/visual.ts": {
		{`for (const bin of agents) need.push`, "\n", `for (const bin of agents) if (bin) need.push([bin, "agent"]);`},
	},
	"backend/src/brain.ts": {
		{"", "import { appendFileSync,", ""},
		{` from "node:fs";`, `import { channelPrompt }`, " from \"node:fs\";\n"},
		{`import { homedir }`, "\n", ""},
		{"// ---------------------------------------------------------------- the model", "export interface Model", ""},
		{"const BRAIN_DIR =", "const BRAIN_TOOLS =", ""},
		{"export const systemPrompt =", "The owner (", "export const systemPrompt = () => `You are the owner's personal assistant in OneCatch. Answer directly when possible and coordinate team members when useful. "},
		// An unavailable assistant must not turn an everyday message into
		// a job for an unrelated member. Preserve explicit task replies.
		{"  const silent = /no answer/", "export function logBrain", `  return { ok: false, amended: false, why, note: L(
    "Your message is saved in this conversation. Check your personal assistant and try again.",
    "个人助手暂时无法回答，消息已保留在当前会话。请检查助手设置后重试。") };
}

`},
		{"export function claudeSettingsPath", "", ""},
	},
	"backend/src/runner.ts": {
		{`import { accountEnv, claudeAuthArgs,`, "\n", `import { accountEnv, claudeAuthArgs } from "./accounts";`},
		{`    const cmd = ["claude", "-p"`, ", \"--output-format\"", `    const cmd = [agentBinary(cli), "-p"`},
		{`    cmd.push("--model", c.model ??`, "\n", `    cmd.push("--model", agentModel(cfg, cli) ?? DEFAULT_CLAUDE_MODEL);`},
		{`    const cmd = ["codex", "exec"`, ", \"--json\"", `    const cmd = [agentBinary(cli), "exec"`},
		{`    if (c.model) cmd.push("-m", c.model);`, "\n", `    if (agentModel(cfg, cli)) cmd.push("-m", agentModel(cfg, cli));`},
		{`...mcp.env, ...extraEnv, HUB_DATA: ROOT`, " },", `...mcp.env, ...extraEnv, HUB_DATA: ROOT, ONECATCH_TEAM_MODEL: agentModel(cfg, cli) ?? ""`},
		{"/** The models that route each owner message", "", personalModel},
	},
	"backend/src/cli.ts": {
		{`type BrainOut, ClaudeModel, FallbackModel,`, " systemPrompt", "type BrainOut,"},
		{`import { KILLED,`, " RUN_LIMIT", "import { personalModel, KILLED,"},
		{`import { AGENT_CLIS }`, " from", "import { agentModel, AGENT_CLIS }"},
		{`    const model = cfg.clis?.[cli]?.model`, " ??", "    const model = agentModel(cfg, cli)"},
		{"  planning ??= planNow(cfg, host)", ".finally(", "  planning ??= planNow(loadConfig(), host)"},
		{"  // the chat model, then fallbacks", "  if (isPrimary(cfg, host)) startServer", "  const model = personalModel;\n"},
		{"      // out of rounds with no reply", "      if (!out.reply", ""},
		{"      // no model (CLI missing", "      console.error(", ""},
		{"        journal(host, L(`⚠️ chat assistant unavailable", "\n", "        journal(host, `个人助手暂不可用（${routed.why}）`);"},
		{`- cli: "claude" for engineering`, "\n", `- cli: optionally suggest one available agent for the task.`},
		{`"cli": "claude" or omitted`, ", \"difficulty\"", `"cli": "<installed agent>" or omitted`},
		{`      const hint = v.cli ===`, "\n", `      const hint = AGENT_CLIS.includes(v.cli) ? v.cli : "";`},
		{"--cli claude|codex", "]", "--cli AGENT"},
	},
	"backend/src/server.ts": {
		{`import { AGENT_CLIS, cliOrder }`, " from", "import { AGENT_CLIS, cliOrder, personalOrder }"},
		{`      agents: agents.map((a) => ({ id: a,`, " ...agentRole", `      personal: cliOrder(cfg.clis?.personal), assistant: personalOrder(cfg),
      agents: agents.map((a) => ({ id: a, followsPersonal: !cliOrder(cfg.clis?.agents?.[a]).length,`},
		{`  if ("discord" in clean) clean.discord = discordRules(clean.discord);`, `  if ("github" in clean)`, `  if ("discord" in clean) clean.discord = discordRules(clean.discord);
  if ("clis" in clean) {
    const {agents, personal} = (clean.clis ?? {}) as any;
    const valid = (v: unknown) => Array.isArray(v) && v.length <= 2 && cliOrder(v).length === v.length
      && v.every((c) => typeof c === "string" && AGENT_CLIS.includes(c));
    clean.clis = {
      ...(valid(personal) ? { personal } : {}),
      agents: Object.fromEntries(Object.entries(agents ?? {}).filter(([id, v]) =>
        /^[a-zA-Z0-9_-]+$/.test(id) && id !== "__proto__" && valid(v))),
    };
  }
`},
	},
}
