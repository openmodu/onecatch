// @bun
var __esm = (fn, res, err) => () => {
  if (fn)
    try {
      res = fn(fn = 0);
    } catch (e) {
      err = [e];
    }
  if (err)
    throw err[0];
  return res;
};

// backend/src/test-isolation.ts
var isolatedChild;
var init_test_isolation = __esm(() => {
  isolatedChild = process.env.NOOP_HOME && process.env.HUB_DATA && process.env.HUB_SYNC === "local";
  if (false) {}
});

// backend/cloud/src/budget.ts
var LAZY_PUSH_MS, GUEST_IDLE_MS;
var init_budget = __esm(() => {
  LAZY_PUSH_MS = 5 * 60000;
  GUEST_IDLE_MS = 5 * 60000;
});

// backend/src/machine.ts
import { hostname } from "os";
function pickMachineName(platform, localHostName, osHostname) {
  const local = platform === "darwin" ? localHostName?.trim() : "";
  return local || osHostname.split(".")[0];
}
function machineName() {
  if (cached)
    return cached;
  let local;
  if (process.platform === "darwin") {
    try {
      const r = Bun.spawnSync(["/usr/sbin/scutil", "--get", "LocalHostName"], { stderr: "ignore" });
      if (r.exitCode === 0)
        local = r.stdout.toString();
    } catch {}
  }
  return cached = pickMachineName(process.platform, local, hostname());
}
var cached;
var init_machine = () => {};

// backend/src/simulator.ts
import { mkdirSync, readFileSync, writeFileSync } from "fs";
import { join } from "path";
function state() {
  try {
    return JSON.parse(readFileSync(STATE(), "utf8")) ?? {};
  } catch {
    return {};
  }
}
var STATE = () => join(HOME_DIR, "simulator.json"), EVERY_MS, simulatorFault = () => String(state().fault ?? "");
var init_simulator = __esm(() => {
  init_core();
  EVERY_MS = 10 * 60000;
});

// backend/src/integrity.ts
var init_integrity = () => {};

// backend/src/sync.ts
import { chmodSync, existsSync, mkdirSync as mkdirSync2, readdirSync, readFileSync as readFileSync2, renameSync, rmdirSync, rmSync, statSync, writeFileSync as writeFileSync2 } from "fs";
import { dirname, join as join2 } from "path";
function setSyncData(dir, home = dirname(dir)) {
  dataDir = dir;
  homeDir = home;
  transport = undefined;
}
function readHubToml() {
  try {
    return existsSync(hubTomlPath()) ? Bun.TOML.parse(readFileSync2(hubTomlPath(), "utf8")) : {};
  } catch {
    return {};
  }
}
var dataDir = "", homeDir = "", HOME = () => homeDir, hubTomlPath = () => process.env.HUB_CONF || join2(HOME(), "noop.toml"), transport, lastPull, lastPush, lastPeriodic, lastPeriodicTry, damageSeen, skipSeen, dec;
var init_sync = __esm(() => {
  init_test_isolation();
  init_machine();
  init_budget();
  init_integrity();
  lastPull = new Map;
  lastPush = new Map;
  lastPeriodic = new Map;
  lastPeriodicTry = new Map;
  damageSeen = new Map;
  skipSeen = new Map;
  dec = new TextDecoder("utf-8", { fatal: true });
});

// backend/src/builtin-routines.ts
var SECURITY_ROUTINE, USAGE_ROUTINE, DIGEST_ROUTINE, BUILTIN_ROUTINES;
var init_builtin_routines = __esm(() => {
  SECURITY_ROUTINE = {
    name: "security-check",
    every: "weekly MON 09:00",
    scheduler: "each",
    agent: "ops-watcher",
    readonly: true,
    priority: "normal",
    desc: "\u6BCF\u5468\u4E00\u68C0\u67E5\u8FD9\u53F0\u7535\u8111\u7684\u5B89\u5168\u72B6\u51B5\u548C Noop \u90E8\u7F72\u7684\u5B89\u5168\u914D\u7F6E\uFF0C\u7ED3\u679C\u53D1\u7ED9\u4F60",
    prompt: `Weekly security check of THIS computer and of the Noop deployment. Read-only: observe and report, change nothing.
1. Run \`noop security\` and include its output as is (Worker: 2FA, sessions, OAuth clients, owner allow-list, mail, IP allow-list; this machine's Noop files and listening address).
2. Check this computer with read-only commands that fit its OS (skip what doesn't apply, never use sudo or anything that prompts):
   - OS and package updates pending (security ones first); last reboot if a kernel update is waiting
   - firewall on; listening sockets reachable beyond localhost (ss -ltnp / lsof -iTCP -sTCP:LISTEN) and what owns them
   - SSH server: running? PasswordAuthentication / PermitRootLogin; ~/.ssh keys and authorized_keys permissions
   - disk encryption (FileVault / LUKS), screen lock / auto-login
   - recent logins (last / log show) from unexpected places; new launch agents, systemd user units or cron jobs
   - secrets readable by others: ~/.noop, ~/.claude, ~/.codex, ~/.config/gh, ~/.aws, .env files in ~/work (permissions only, never print contents)
3. Write the full report to reports/security/<YYYY-MM-DD>-<host>.md: a verdict line, then findings by risk (high / medium / low), each with the evidence and the exact fix command.
4. Result summary for the owner: one verdict line (e.g. "This machine: 2 high-risk") plus the high-risk items and the report path. If anything is high risk, use needs_decision with options to fix now (as a gated follow-up) or accept; otherwise done.`
  };
  USAGE_ROUTINE = {
    name: "usage-report",
    kind: "usage-report",
    every: "weekly MON 09:00",
    scheduler: "primary",
    desc: "\u6BCF\u5468\u4E00\u6C47\u603B\u4E0A\u5468\u7684\u4F7F\u7528\u60C5\u51B5\uFF08\u4EFB\u52A1\u3001PR\u3001Agent \u65F6\u957F\u3001\u51B3\u7B56\u3001\u989D\u5EA6\uFF09\uFF0C\u548C\u524D\u4E00\u5468\u5BF9\u6BD4\uFF0C\u53D1\u5230\u4E3B\u4F1A\u8BDD"
  };
  DIGEST_ROUTINE = {
    name: "discord-digest",
    every: "daily 10:00",
    scheduler: "primary",
    only_if: "discord",
    agent: "lead",
    priority: "normal",
    signal: "noop discord size",
    desc: "\u6BCF\u5929 10:00 \u6C47\u603B Discord \u793E\u533A\u65B0\u6D88\u606F\uFF1A\u8BDD\u9898\u3001\u53CD\u9988\u3001\u672A\u56DE\u7B54\u7684\u95EE\u9898\u3001\u53EF\u80FD\u7684 Bug \u4E0E\u9700\u6C42\uFF0C\u53D1\u5230\u4E3B\u4F1A\u8BDD",
    prompt: `Daily Discord community digest. Run \`noop discord digest --mark\` once and work only from its output (messages since the last digest).
Write for the owner, in Chinese, short:
1. Topics people discussed (1 line each).
2. Feedback and feature requests, each with a matching GitHub issue link if one exists (gh search issues in longbridge/nsh, longbridge/gpui-kit), else "no issue".
3. Likely bugs, same format.
4. Questions still unanswered (not marked "Noop answered"), with the channel and message id, and anything about roadmap, dates, business or people that only the owner should answer.
Never repeat items from earlier digests (check the previous discord-digest task result). Do not reply on Discord from this task. If the output says there are no new messages, return done with "Discord: \u4ECA\u5929\u6CA1\u6709\u65B0\u6D88\u606F".`
  };
  BUILTIN_ROUTINES = [SECURITY_ROUTINE, USAGE_ROUTINE, DIGEST_ROUTINE];
});

// backend/src/core.ts
import { existsSync as existsSync2, mkdirSync as mkdirSync3, readdirSync as readdirSync2, readFileSync as readFileSync3, rmSync as rmSync2, unlinkSync, writeFileSync as writeFileSync3, appendFileSync } from "fs";
import { homedir, networkInterfaces } from "os";
import { basename, dirname as dirname2, join as join3, relative, resolve } from "path";
function homeDir2() {
  if (process.env.NOOP_HOME)
    return resolve(process.env.NOOP_HOME.replace(/^~/, homedir()));
  for (const d of [".noop", ".agent-hub"])
    if (existsSync2(join3(homedir(), d)))
      return join3(homedir(), d);
  return join3(homedir(), ".noop");
}
function merge(a, b) {
  const out = { ...a };
  for (const [k, v] of Object.entries(b ?? {}))
    out[k] = v && typeof v === "object" && !Array.isArray(v) && typeof out[k] === "object" ? merge(out[k], v) : v;
  return out;
}
function loadConfig() {
  const read = (f) => existsSync2(P(f)) ? Bun.TOML.parse(readFileSync3(P(f), "utf8")) : {};
  const ui = existsSync2(P("settings.json")) ? JSON.parse(readFileSync3(P("settings.json"), "utf8")) : {};
  const local = read("config.local.toml");
  const cfg = merge(merge(merge(readHubToml(), read("config.toml")), ui), local);
  cfg.routine = Array.isArray(cfg.routine) ? cfg.routine : [];
  for (const b of BUILTIN_ROUTINES)
    if (!cfg.routine.some((r) => r.name === b.name)) {
      const r = { ...b, builtin: true, enabled: false };
      if (r.agent && !existsSync2(P("agents", String(r.agent))))
        r.agent = "lead";
      cfg.routine.push(r);
    }
  for (const r of cfg.routine ?? [])
    Object.assign(r, ui.routines?.[r.name] ?? {});
  cfg.notify ??= {};
  if (cfg.cloud?.url) {
    cfg.server ??= {};
    if (!local.server?.url)
      cfg.server.url = cfg.cloud.url;
    if (!local.server?.public_url)
      cfg.server.public_url = cfg.cloud.url;
  }
  if (existsSync2(P("fleet", "hub.json")))
    try {
      const { url } = JSON.parse(readFileSync3(P("fleet", "hub.json"), "utf8"));
      cfg.server ??= {};
      if (url && !cfg.server.url)
        cfg.server.url = url;
      if (url && !cfg.server.public_url)
        cfg.server.public_url = url;
    } catch {}
  const envMap = {
    slack_bot_token: "HUB_SLACK_BOT_TOKEN",
    slack_channel: "HUB_SLACK_CHANNEL",
    slack_webhook: "HUB_SLACK_WEBHOOK",
    discord_bot_token: "HUB_DISCORD_BOT_TOKEN",
    discord_channel: "HUB_DISCORD_CHANNEL",
    discord_webhook: "HUB_DISCORD_WEBHOOK"
  };
  for (const [k, env] of Object.entries(envMap))
    if (process.env[env])
      cfg.notify[k] = process.env[env];
  return cfg;
}
function readDoc(path) {
  const text = readFileSync3(path, "utf8");
  const m = text.match(/^---\n([\s\S]*?)\n---\n?([\s\S]*)$/);
  if (!m)
    return { meta: {}, body: text };
  const meta = {};
  for (const line of m[1].split(`
`)) {
    const i = line.indexOf(":");
    if (i > 0)
      meta[line.slice(0, i).trim()] = line.slice(i + 1).trim();
  }
  return { meta, body: m[2] };
}
function writeDoc(path, meta, body) {
  mkdirSync3(dirname2(path), { recursive: true });
  const head = Object.entries(meta).filter(([, v]) => v !== undefined).map(([k, v]) => `${k}: ${String(v).replace(/\n/g, " ")}`).join(`
`);
  writeFileSync3(path, `---
${head}
---
${asText(body).trimEnd()}
`);
}
function nextId(prefix, dir) {
  let max = 0;
  const walk = (d) => {
    for (const e of readdirSync2(d, { withFileTypes: true })) {
      if (e.isDirectory())
        walk(join3(d, e.name));
      const m = e.name.match(new RegExp(`^${prefix}-${idTag}(\\d+)`));
      if (m)
        max = Math.max(max, +m[1]);
    }
  };
  if (existsSync2(dir))
    walk(dir);
  const taken = (id) => existsSync2(dir) && readdirSync2(dir, { withFileTypes: true }).some((e) => e.isDirectory() ? existsSync2(join3(dir, e.name, `${id}.md`)) : e.name === `${id}.md`);
  let n = max + 1;
  while (taken(`${prefix}-${idTag}${String(n).padStart(4, "0")}`))
    n++;
  return `${prefix}-${idTag}${String(n).padStart(4, "0")}`;
}
function isPrimary(cfg, host = hostName(cfg)) {
  if (cfg.fleet?.primary)
    return cfg.fleet.primary === host;
  return !list(P("fleet", "hosts"), /\.json$/).some((p) => basename(p, ".json") !== host);
}
function idTagFor(cfg, host) {
  if (isPrimary(cfg, host))
    return "";
  return String(cfg.host?.id_tag ?? (host.replace(/[^a-z]/gi, "").charAt(0) || "W")).toUpperCase();
}
function normalizeRequires(req) {
  return [...new Set((req ?? "").split(",").map((r) => r.trim()).filter(Boolean).map((r) => [...new Set(r.split("|").flatMap((x) => {
    const w = x.trim(), low = w.toLowerCase();
    return (TAG_ALIASES[low] ?? (w.startsWith("host:") ? w : low)).split("|");
  }))].join("|")))].join(",");
}
function detectedTags() {
  if (detected && Date.now() - detected.at < 600000)
    return detected.tags;
  const tags = [];
  try {
    const home = homedir();
    if (process.platform === "darwin" && Bun.which("xcodebuild") && existsSync2("/Applications/Xcode.app"))
      tags.push("xcode", "ios");
    const sdk = process.env.ANDROID_HOME || process.env.ANDROID_SDK_ROOT || [join3(home, "Library/Android/sdk"), join3(home, "Android/Sdk"), join3(home, "AppData/Local/Android/Sdk")].find(existsSync2);
    const avd = process.env.ANDROID_AVD_HOME || join3(home, ".android", "avd");
    if ((Bun.which("emulator") || sdk && existsSync2(join3(sdk, "emulator"))) && existsSync2(avd) && readdirSync2(avd).some((f) => f.endsWith(".avd")))
      tags.push("android");
    if (Bun.which("docker"))
      tags.push("docker");
  } catch {}
  detected = { at: Date.now(), tags };
  return tags;
}
function hostCaps(cfg) {
  const os = process.platform === "darwin" ? "macos" : process.platform === "win32" ? "windows" : "linux";
  const clis = [...AGENT_CLIS, "gh", "cargo", "bun", "node"].filter((c) => Bun.which(c)).map((c) => `cli:${c}`);
  const owner = ownerTags(cfg, hostName(cfg));
  const hidden = owner.filter((t) => t.startsWith("-")).map((t) => t.slice(1));
  if (simulatorFault())
    hidden.push("ios");
  const extra = [...detectedTags(), ...cfg.host?.caps ?? [], ...owner.filter((t) => !t.startsWith("-"))].filter((t) => !hidden.includes(t));
  return [...new Set([`os:${os}`, `host:${hostName(cfg)}`, `arch:${process.arch}`, ...clis, ...extra])];
}
function unrunnableReason(reqs, hostCapsList) {
  if (!hostCapsList.length)
    return "";
  const norm = normalizeRequires(reqs.join(",")).split(",").filter(Boolean);
  return norm.find((r) => !hostCapsList.some((caps) => capOk(r, caps))) ?? (hostCapsList.some((caps) => norm.every((r) => capOk(r, caps))) ? "" : norm.join("+"));
}
function repoRequires(repo) {
  if (!repo)
    return [];
  const dir = resolve(repo.replace(/^~/, homedir()));
  if (!existsSync2(dir))
    return [];
  const out = [];
  if (existsSync2(join3(dir, "Cargo.toml")))
    out.push("cli:cargo");
  if (existsSync2(join3(dir, "package.json")))
    out.push("cli:bun|cli:node");
  return out;
}
function newTask(title, body = "", o = {}) {
  title = asText(title);
  body = asText(body);
  const requires = normalizeRequires(optText(o.requires)), repo = optText(o.repo);
  const id = nextId("T", P("tasks"));
  const folder = o.extra?.origin !== "owner" && approvalGate(o.source ?? "owner") ? "proposed" : "inbox";
  writeDoc(P("tasks", folder, `${id}.md`), {
    id,
    title,
    agent: optText(o.agent) ?? "lead",
    cli: o.cli ?? "auto",
    host: optText(o.host) ?? "any",
    requires: [...new Set([...(requires ?? "").split(","), ...repoRequires(repo)].map((x) => x.trim()).filter(Boolean))].join(","),
    prefer: o.prefer ?? "",
    weight: o.weight ?? "normal",
    repo: repo ?? "",
    priority: optText(o.priority) ?? "normal",
    source: o.source ?? "owner",
    created: now(),
    ...o.extra ?? {}
  }, body || title);
  return id;
}
function allowedClis(meta, cfg) {
  const watch = watchOrder(meta, cfg);
  if (watch.length)
    return watch;
  if (meta.cli && meta.cli !== "auto")
    return [meta.cli];
  const own = cliPolicy(meta, cfg);
  if (own)
    return own;
  if (meta.cli_hint === "claude" || meta.cli_hint === "codex")
    return [meta.cli_hint];
  return ["claude", "codex"];
}
function watchOrder(meta, cfg) {
  const source = (meta.source ?? "").replace(/^approved:/, "");
  if (source === "routine:slack-watch")
    return watchClis(cfg.slack?.cli);
  if (source === "routine:discord-watch" || source === "routine:discord-digest")
    return watchClis(cfg.discord?.cli);
  return [];
}
function cliPolicy(meta, cfg) {
  const watch = watchOrder(meta, cfg);
  if (watch.length)
    return watch;
  const per = cfg.clis?.agents?.[meta.agent || "lead"];
  return Array.isArray(per) && per.length ? per : null;
}
function journal(host, line) {
  const f = P("journal", `${today()}.md`);
  if (!existsSync2(f))
    writeFileSync3(f, `# Journal ${today()}

`);
  appendFileSync(f, `- ${hhmm()} \`${host}\` ${line}
`);
}
function readTail(p, tail = 12000) {
  if (!existsSync2(p))
    return "";
  const s = readFileSync3(p, "utf8");
  if (s.length <= tail)
    return s;
  return `[\u2026 the first ${s.length - tail} of ${s.length} characters are cut; read ${p} for them]
${s.slice(-tail)}`;
}
function readAll(dir, tail = 12000, keep = []) {
  const rank = (name) => keep.indexOf(name);
  const skipped = [];
  const files = list(dir).filter((p) => {
    const name = basename(p);
    if (!keep.includes(name) && (MEMORY_LOGS.has(name) || isMemoryArchive(name))) {
      skipped.push(name);
      return false;
    }
    return true;
  });
  const parts = files.map((p) => ({ name: basename(p), text: `### ${basename(p)}
${readFileSync3(p, "utf8").trim()}` })).sort((a, b) => rank(a.name) - rank(b.name));
  const skipNote = skipped.length ? `[not inlined (logs and archives): ${skipped.join(", ")}; read them in ${dir}]
` : "";
  const joined = parts.map((x) => x.text).join(`

`);
  if (joined.length <= tail)
    return skipNote + joined;
  const cut = joined.length - tail;
  const gone = [];
  let partly = "";
  let shown = "";
  let at = 0;
  for (const x of parts) {
    const end = at + x.text.length;
    if (end <= cut)
      gone.push(x.name);
    else if (at < cut) {
      partly = x.name;
      const room = end - cut;
      if (keep.includes(x.name)) {
        const more = `
[\u2026 the rest of ${x.name} is cut; read ${join3(dir, x.name)}]`;
        const head = x.text.slice(0, Math.max(0, room - more.length));
        shown = head.slice(0, Math.max(head.lastIndexOf(`
`), 0)) + more;
      } else
        shown = x.text.slice(-room);
      shown += joined.slice(end, end + 2) + joined.slice(end + 2);
    }
    at = end + 2;
  }
  if (!partly)
    shown = joined.slice(-tail);
  const note = `[\u2026 cut to the last ${tail} of ${joined.length} characters; not shown: ${gone.join(", ") || "none"}${partly ? `; partly shown: ${partly}` : ""}; read them in ${dir}]`;
  return `${skipNote}${note}
${shown}`;
}
function precedents(n = 30) {
  const at = (m) => m.answered ?? m.created ?? "";
  return list(P("decisions", "closed")).map((p) => readDoc(p).meta).filter((m) => !m.superseded_by && m.answered_by !== "system").sort((a, b) => at(a) < at(b) ? -1 : at(a) > at(b) ? 1 : 0).slice(-n).map((meta) => `- ${meta.id} [${meta.agent}] Q: ${meta.question}
  \u2192 **${meta.answer}** (by ${meta.answered_by})`).join(`
`);
}
function modelLabel(model) {
  const m = model?.trim().match(/^claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?(?:-\d{8})?$/);
  if (m)
    return `${m[1][0].toUpperCase()}${m[1].slice(1)} ${m[2]}${m[3] ? `.${m[3]}` : ""}`;
  return model?.trim() || "AI agent";
}
function signature(agent, host, cfg, model) {
  const gh = (cfg.owner?.github ?? "").trim().replace(/^@/, "");
  const who = gh && gh !== TEMPLATE_GITHUB ? `@${gh}` : "its owner";
  return `\uD83E\uDD16 [Noop](https://huacnlee.github.io/noop) (${agent}) \xB7 ${modelLabel(model)} acting for ${who}`;
}
function agentName(agent) {
  const p = P("agents", agent, "profile.md");
  const m = existsSync2(p) ? readFileSync3(p, "utf8").match(/^Name:\s*(.+)$/m) : null;
  return m ? m[1].trim() : agent;
}
var CODE, HOME_DIR, DATA, ROOT, P = (...p) => join3(DATA, ...p), isEnglish = () => /^en/i.test(String(loadConfig().owner?.language ?? "")), L = (en, zh) => isEnglish() ? en : zh, hostName = (cfg) => process.env.HUB_HOST || cfg.host?.name || machineName(), now = () => new Date().toISOString().replace(/\.\d+Z$/, "Z"), today = () => new Date().toLocaleDateString("sv-SE"), hhmm = () => new Date().toLocaleTimeString("sv-SE").slice(0, 5), chain, asText = (v) => typeof v === "string" ? v : v === undefined || v === null ? "" : typeof v === "object" ? JSON.stringify(v) : String(v), list = (dir, re = /\.md$/) => existsSync2(dir) ? readdirSync2(dir).filter((f) => re.test(f)).sort().map((f) => join3(dir, f)) : [], fileId = (path) => (path.split(/[\\/]/).pop() ?? path).replace(/\.md$/, ""), idTag = "", setIdTag = (tag) => {
  idTag = tag;
}, TAG_ALIASES, tagWord = (t) => String(t ?? "").trim().toLowerCase().replace(/[^a-z0-9:._|-]/g, "").slice(0, 32), ownerTags = (cfg, host) => {
  const v = cfg.fleet?.host_tags?.[host];
  return (Array.isArray(v) ? v : typeof v === "string" ? v.split(/[\s,]+/) : []).map(tagWord).filter(Boolean);
}, detected = null, capOk = (req, caps) => req.split("|").some((r) => caps.includes(r.trim())), BRIEF_PAUSE_MS, approvalGate = () => false, setApprovalGate = (fn) => {
  approvalGate = fn;
}, optText = (v) => v === undefined || v === null ? undefined : Array.isArray(v) ? v.map(asText).join(",") : asText(v), AGENT_CLIS, cliOrder = (v) => Array.isArray(v) ? [...new Set(v.map((c) => String(c).trim()))].filter((c) => AGENT_CLIS.includes(c)) : [], watchClis = (v) => v === "codex" ? ["codex", "claude"] : cliOrder(typeof v === "string" ? [v] : v), agentActivity, STARTED, beatAccounts = null, setBeatAccounts = (fn) => {
  beatAccounts = fn;
}, knownHostCaps = () => knownHosts().map((h) => h.paused ? [...h.caps, ...Object.keys(h.paused)] : h.caps), knownHosts = () => list(P("fleet", "hosts"), /\.json$/).map((p) => ({ caps: [], ...JSON.parse(readFileSync3(p, "utf8")) })), atFollowupLimit = (meta, cfg) => Number(meta.depth ?? 0) + 1 > (cfg.fleet?.max_followup_depth ?? 4), readIf = (p, tail = 12000) => existsSync2(p) ? readFileSync3(p, "utf8").slice(-tail) : "", MEMORY_KEEP, MEMORY_BUDGET = 16000, readMemory = () => readAll(P("memory"), MEMORY_BUDGET, MEMORY_KEEP), POLICY_KEEP, POLICY_BUDGET = 18000, readPolicies = () => readAll(P("policies"), POLICY_BUDGET, POLICY_KEEP), MEMORY_LOGS, isMemoryArchive = (name) => /archive/i.test(name), JOURNAL_DAY, recentJournal = (days = 2) => list(P("journal"), JOURNAL_DAY).slice(-days).map((p) => readFileSync3(p, "utf8").slice(-4000)).join(`
`), TEMPLATE_GITHUB = "your-github";
var init_core = __esm(() => {
  init_test_isolation();
  init_budget();
  init_machine();
  init_simulator();
  init_sync();
  init_integrity();
  init_builtin_routines();
  CODE = resolve(import.meta.dir, "../..");
  HOME_DIR = homeDir2();
  DATA = resolve((process.env.HUB_DATA || join3(HOME_DIR, "data")).replace(/^~/, homedir()));
  ROOT = DATA;
  setSyncData(DATA, process.env.HUB_DATA && !process.env.NOOP_HOME ? dirname2(DATA) : HOME_DIR);
  chain = Promise.resolve();
  TAG_ALIASES = {
    "os:android": "android",
    "android-emulator": "android",
    emulator: "android",
    "os:ios": "ios",
    "ios-simulator": "ios",
    simulator: "ios",
    "cli:xcodebuild": "xcode",
    windows: "os:windows|windows-vm",
    "os:windows": "os:windows|windows-vm",
    macos: "os:macos",
    mac: "os:macos",
    osx: "os:macos",
    darwin: "os:macos",
    "os:mac": "os:macos",
    "os:darwin": "os:macos",
    linux: "os:linux"
  };
  BRIEF_PAUSE_MS = 3 * 3600000;
  AGENT_CLIS = ["claude", "codex"];
  agentActivity = new Map;
  STARTED = Date.now();
  MEMORY_KEEP = ["focus.md", "owner.md", "principles.md"];
  POLICY_KEEP = ["autonomy.md"];
  MEMORY_LOGS = new Set(["lessons.md", "judge-feedback.md"]);
  JOURNAL_DAY = /^\d{4}-\d{2}-\d{2}\.md$/;
});

// backend/src/bench.ts
var init_bench = __esm(() => {
  init_core();
});

// backend/src/scope.ts
var init_scope = __esm(() => {
  init_core();
});

// backend/src/tasktmp.ts
var usesTaskTmp = (platform = process.platform) => platform === "linux", closedAt;
var init_tasktmp = __esm(() => {
  init_core();
  closedAt = new Map;
});
// backend/src/briefing.ts
var FLAGS_PER_DAY = 2, DAY, REASONS;
var init_briefing = __esm(() => {
  init_core();
  DAY = 24 * 3600000;
  REASONS = new Set(["risk", "milestone", "blocker"]);
});
// backend/src/github.ts
import { join as join4 } from "path";
var CACHE;
var init_github = __esm(() => {
  init_core();
  CACHE = join4(HOME_DIR, "github-rate.json");
});

// backend/src/gates.ts
function defaultBranchPushGates(branches = PROTECTED_PUSH_BRANCHES) {
  const refs = (b) => [` ${b}`, ` +${b}`, `:${b}`, ` refs/heads/${b}`, ` +refs/heads/${b}`, `:refs/heads/${b}`];
  return ["git push *", "git -C * push *"].flatMap((push) => branches.flatMap((b) => refs(b).flatMap((r) => [`Bash(${push}${r})`, `Bash(${push}${r} *)`])));
}
var PROTECTED_PUSH_BRANCHES, RESTRICTED_PUSH_FLAGS, OTHER_APPROVABLE_GATES, APPROVABLE_GATES, ALWAYS_GATES, DEFAULT_GATES;
var init_gates = __esm(() => {
  init_github();
  PROTECTED_PUSH_BRANCHES = ["main", "master"];
  RESTRICTED_PUSH_FLAGS = ["--force", "-f", "--all", "--mirror"];
  OTHER_APPROVABLE_GATES = [
    "Bash(gh pr merge:*)",
    "Bash(gh pr review --approve:*)",
    "Bash(gh release create:*)",
    "Bash(gh repo edit:*)",
    "Bash(cargo publish:*)",
    "Bash(npm publish:*)",
    "Bash(bun publish:*)"
  ];
  APPROVABLE_GATES = [
    ...OTHER_APPROVABLE_GATES,
    ...defaultBranchPushGates(),
    ...RESTRICTED_PUSH_FLAGS.map((flag) => `Bash(git push ${flag}:*)`)
  ];
  ALWAYS_GATES = [
    "Bash(gh repo delete:*)",
    "Bash(gh secret:*)",
    "Bash(rm -rf /:*)",
    "Bash(rm -rf ~:*)",
    "Bash(pkill:*)",
    "Bash(killall:*)"
  ];
  DEFAULT_GATES = [...APPROVABLE_GATES, ...ALWAYS_GATES];
});

// backend/src/merge.ts
function mergePrompt(cfg) {
  const repos = repoList(cfg.gates?.agent_merge);
  const direct = directPushRepos(cfg);
  if (!repos.length && !direct.length)
    return "";
  const directText = direct.length ? `In ${direct.join(", ")} the owner wants no PRs: commit, \`git pull --rebase\` onto the default branch, then run \`noop push\` in the checkout (it pushes HEAD to the default branch; any \`git push\` to main or master stays denied). Their open PRs merge with \`noop pr merge\` without waiting for CI.

` : "";
  if (!repos.length)
    return `# Merging PRs
${directText}`;
  return `# Merging PRs
\`gh pr merge\` is denied to you unless an owner decision approved it. In ${repos.join(", ")} the owner lets agents merge green PRs: run \`noop pr merge <PR url>\` (add \`--method merge|rebase\` if the repo disallows squash). It merges only an open, non-draft PR without conflicts or requested changes whose CI checks all passed, pinned to the head it checked. If it refuses, do not work around it: wait for CI or ask the owner. Every other repo still needs the owner's decision.

${directText}`;
}
var repoList = (v) => [v ?? []].flat().map((r) => String(r).trim().toLowerCase()).filter(Boolean), directPushRepos = (cfg) => repoList(cfg.gates?.direct_push), GREEN;
var init_merge = __esm(() => {
  GREEN = new Set(["SUCCESS", "NEUTRAL", "SKIPPED"]);
});

// backend/cloud/src/tools.ts
function parseDoc(text) {
  const m = text.match(/^---\n([\s\S]*?)\n---\n?([\s\S]*)$/);
  if (!m)
    return { meta: {}, body: text };
  const meta = {};
  for (const line of m[1].split(`
`)) {
    const i = line.indexOf(":");
    if (i > 0)
      meta[line.slice(0, i).trim()] = line.slice(i + 1).trim();
  }
  return { meta, body: m[2] };
}
function parseChannel(path, text) {
  const slug = path.split("/").pop().replace(/\.md$/, "");
  if (!CHANNEL_SLUG.test(slug))
    return null;
  const { meta, body } = parseDoc(text);
  return { slug, name: meta.name || slug, goal: (meta.goal ?? body).trim(), status: meta.status === "archived" ? "archived" : "active", created: meta.created ?? "" };
}
var TASK_STATES, PRIORITIES, HISTORY_STATES, RO, RW, RW_IDEM, DESTRUCTIVE, str = (description, extra = {}) => ({ type: "string", description, ...extra }), int = (description, extra = {}) => ({ type: "integer", description, ...extra }), obj = (properties, required = []) => ({ type: "object", properties, required, additionalProperties: false }), TOOLS, toolsFor = (where) => TOOLS.filter((t) => !t.only || t.only === where), CHANNEL_SLUG;
var init_tools = __esm(() => {
  TASK_STATES = ["inbox", "active", "waiting", "blocked", "failed", "done"];
  PRIORITIES = ["urgent", "high", "normal", "low"];
  HISTORY_STATES = [...TASK_STATES, "rejected"];
  RO = { readOnlyHint: true, openWorldHint: false };
  RW = { readOnlyHint: false, destructiveHint: false, idempotentHint: false, openWorldHint: false };
  RW_IDEM = { ...RW, idempotentHint: true };
  DESTRUCTIVE = { readOnlyHint: false, destructiveHint: true, idempotentHint: true, openWorldHint: false };
  TOOLS = [
    {
      name: "get_status",
      title: "Fleet status",
      annotations: RO,
      inputSchema: obj({}),
      description: "Current state of the Noop fleet: online machines, running tasks with their latest activity, task counts per state, and decisions waiting for the owner."
    },
    {
      name: "list_tasks",
      title: "List tasks",
      annotations: RO,
      inputSchema: obj({
        state: str("Which tasks: open (default: queued, running, waiting, blocked), all, or one state", { enum: ["open", "all", ...TASK_STATES] }),
        query: str("Case-insensitive filter on id, title, repo, agent"),
        limit: int("Max rows (default 50, max 200)", { minimum: 1, maximum: 200 }),
        offset: int("Rows to skip, to read further pages", { minimum: 0 })
      }),
      description: "List the fleet's tasks (id, title, state, agent, host, repo), newest first."
    },
    {
      name: "get_task",
      title: "Get task",
      annotations: RO,
      inputSchema: obj({ id: str("Task id, e.g. T-0184") }, ["id"]),
      description: "One task in full: its metadata, its description/result notes, the recent feed events about it and, while it runs, its agent's latest activity (when and what step)."
    },
    {
      name: "list_decisions",
      title: "Open decisions",
      annotations: RO,
      inputSchema: obj({ which: str("open (default) or closed", { enum: ["open", "closed"] }), limit: int("Max rows (default 30)", { minimum: 1, maximum: 100 }) }),
      description: "Decision cards waiting for the owner (question, options, recommendation, context). Answer one with answer_decision."
    },
    {
      name: "get_feed",
      title: "Read the feed",
      annotations: RO,
      inputSchema: obj({ cursor: int("Return events after this cursor (from a previous call); omit for the latest ones"), limit: int("Max events (default 50, max 300)", { minimum: 1, maximum: 300 }) }),
      description: "The chat/activity feed the owner sees in the Noop app: agent reports, decisions, owner messages, system notices. Returns {cursor, events}; pass cursor back to get only newer events."
    },
    {
      name: "wait_for_events",
      title: "Wait for new events",
      annotations: RO,
      only: "mcp",
      inputSchema: obj({ cursor: int("Cursor from get_feed / a previous wait"), timeout_seconds: int("How long to wait (default 30, max 50)", { minimum: 1, maximum: 50 }) }, ["cursor"]),
      description: "Blocks until the fleet emits new events after `cursor` (or the timeout passes) and returns them. For clients that do not receive MCP notifications."
    },
    {
      name: "list_agents",
      title: "List agents",
      annotations: RO,
      inputSchema: obj({}),
      description: "The agent roster: each agent's name, what it is for, and how much memory it keeps. Use the names with create_task/reassign_task."
    },
    {
      name: "list_routines",
      title: "List routines",
      annotations: RO,
      inputSchema: obj({}),
      description: "The fleet's recurring routines (name, schedule, agent, enabled, what it does)."
    },
    {
      name: "read_memory",
      title: "Read memory",
      annotations: RO,
      inputSchema: obj({
        file: str("Optional: memory/<name>.md, agents/<name>/memory.md, agents/<name>/profile.md or policies/<name>.md; omit to list memory files"),
        query: str("Optional: only lines containing this text (case-insensitive)")
      }),
      description: "The fleet's durable memory: the owner's preferences, principles, taste, projects (memory/*.md) and each agent's own memory. Without `file`, lists the files (with matching lines when `query` is given)."
    },
    {
      name: "search_journal",
      title: "Search the journal",
      annotations: RO,
      inputSchema: obj({ query: str("Words that must all appear in the line"), days: int("How many recent days (default 14, max 60)", { minimum: 1, maximum: 60 }) }, ["query"]),
      description: "Search the fleet's daily journal (what every machine did: tasks started/finished, decisions, deploys), newest first."
    },
    {
      name: "search",
      title: "Search",
      annotations: RO,
      inputSchema: obj({ query: str("What to look for") }, ["query"]),
      description: "Search Noop tasks and decisions. Returns {results:[{id, title, url}]}; use fetch with an id for the full text."
    },
    {
      name: "fetch",
      title: "Fetch",
      annotations: RO,
      inputSchema: obj({ id: str("An id from search: a task (T-\u2026) or decision (D-\u2026)") }, ["id"]),
      description: "Full text of a task or decision found by search. Returns {id, title, text, url, metadata}."
    },
    {
      name: "github_status",
      title: "GitHub PR/issue state",
      annotations: RO,
      only: "brain",
      inputSchema: obj({ ref: str("A PR or issue: URL, owner/repo#123, or #123 with repo"), repo: str("owner/repo when ref is only a number") }, ["ref"]),
      description: "Live state of a GitHub PR or issue (state, merged, review decision, checks, last commits/comments). Use it for any status question about a PR or issue."
    },
    {
      name: "send_message",
      title: "Message the fleet",
      annotations: RW,
      write: true,
      only: "mcp",
      inputSchema: obj({ text: str("The message, as the owner would type it in chat"), reply_to: str("Optional: task id (T-\u2026) or event id this replies to") }, ["text"]),
      description: "Send a chat message to the fleet as the owner (same as typing in the Noop app). The chat brain answers it and acts on it."
    },
    {
      name: "create_task",
      title: "Create a task",
      annotations: RW,
      write: true,
      inputSchema: obj({
        title: str("Short imperative title"),
        details: str("Goal, context and acceptance criteria \u2014 everything the agent needs, in the owner's words"),
        repo: str("Optional repo, e.g. longbridge/nsh"),
        agent: str("Optional agent name from list_agents (default: lead, who plans and delegates)"),
        channels: { type: "array", description: "Work topics matched by goal: existing slugs, or {name, goal} for a new channel; empty for none", items: { anyOf: [{ type: "string" }, { type: "object", properties: { name: { type: "string" }, goal: { type: "string" } }, required: ["name", "goal"], additionalProperties: false }] }, maxItems: 3 },
        follows: str("Optional: the task (T-\u2026) this continues or corrects; the new task reads its result"),
        new_work: { type: "boolean", description: "Set only when an open task about the same project/PR exists and this is clearly separate work, not a step of it" }
      }, ["title"]),
      description: "Hand a piece of work to the fleet. An agent picks it up, does it and reports back in the feed. Use for anything that takes more than a quick answer (code, reviews, releases, research)."
    },
    {
      name: "amend_task",
      title: "Add to a task",
      annotations: RW,
      write: true,
      inputSchema: obj({ id: str("A task, open or finished, e.g. T-0184"), text: str("What to add or change, in the owner's words") }, ["id", "text"]),
      description: "Add the owner's follow-up to a task: an extra requirement, a correction, more context. A running task gets it only when its current run ends (it then reruns with it), so it cannot make a run report sooner; a waiting task is woken; a finished task reopens under the same id; a task waiting on a decision card takes it as the answer."
    },
    {
      name: "cancel_task",
      title: "Cancel a task",
      annotations: DESTRUCTIVE,
      write: true,
      inputSchema: obj({ id: str("Task id, e.g. T-0184") }, ["id"]),
      description: "Cancel a task (queued, waiting, blocked or running; its sub-tasks too). Only when the owner clearly asks to stop or drop it."
    },
    {
      name: "set_priority",
      title: "Reprioritise a task",
      annotations: RW_IDEM,
      write: true,
      inputSchema: obj({ id: str("Task id"), priority: str("New priority", { enum: [...PRIORITIES] }) }, ["id", "priority"]),
      description: "Change an open task's priority (urgent, high, normal, low); the scheduler picks higher priority first."
    },
    {
      name: "reassign_task",
      title: "Reassign a task",
      annotations: RW_IDEM,
      write: true,
      inputSchema: obj({
        id: str("A queued, waiting or blocked task"),
        agent: str("Agent name from list_agents; leave out to keep the agent"),
        host: str('Machine the task must run on, when the owner names one (from get_status); "any" lets every machine take it again')
      }, ["id"]),
      description: "Give a task that has not started yet (or is parked) to a different agent, or to a machine the owner names. A machine only mentioned in the task's text does not move it: pass host."
    },
    {
      name: "remember",
      title: "Remember",
      annotations: RW,
      write: true,
      inputSchema: obj({
        text: str("The rule or fact, one or two sentences, phrased so it is useful later (who/what it applies to, and why)"),
        file: str("memory/owner.md (who the owner is), memory/principles.md (how to work), memory/taste.md (UI/code taste), memory/projects.md, or agents/<name>/memory.md for one agent's know-how")
      }, ["text", "file"]),
      description: "Write a durable memory the whole fleet reads from now on: the owner's preference, a rule ('always do this'), a fact about a project."
    },
    {
      name: "edit_memory",
      title: "Edit or delete a memory",
      annotations: DESTRUCTIVE,
      write: true,
      inputSchema: obj({
        file: str("The memory file, as listed by read_memory"),
        match: str("Text copied from the entry, enough to pick exactly one line (find it with read_memory first)"),
        text: str("The whole corrected entry, replacing the old one. Omit to delete the entry")
      }, ["file", "match"]),
      description: "Correct or delete one existing memory entry, when the owner says it is wrong, outdated or should go. New facts go in remember."
    },
    {
      name: "answer_decision",
      title: "Answer a decision",
      annotations: RW,
      write: true,
      inputSchema: obj({ id: str("Decision id, e.g. D-0025"), answer: str("An option letter (A, B, \u2026) or a free-text answer") }, ["id", "answer"]),
      description: `Answer a decision card (or change the answer the owner gave minutes ago), exactly like tapping an option in the Noop app. For a proposals card (P-\u2026) the answer must start with the item numbers to do, all or none, then a colon and the owner's words: "1,3: skip the rest", "2: not 1".`
    }
  ];
  CHANNEL_SLUG = /^[a-z0-9][a-z0-9-]{0,47}$/;
});

// backend/src/channels.ts
import { existsSync as existsSync3, readFileSync as readFileSync4 } from "fs";
function channels() {
  return list(P("channels")).map((f) => parseChannel(`channels/${f.split(/[\\/]/).pop()}`, readFileSync4(f, "utf8"))).filter((c) => !!c);
}
function channelPrompt() {
  const act = channels().filter((c) => c.status === "active");
  const lines = act.map((c) => `- \`${c.slug}\` ${c.name}: ${c.goal}`).join(`
`);
  return `# Channels (work topics the owner can drill into)
${lines || "(none yet)"}
In the result JSON, set "channels" to the topics this task's work belongs to: existing slugs from the list, or {"name": "...", "goal": "one sentence: what this channel is for"} to open a new one when no goal fits. A channel is a topic like a team in a company (e.g. "NSH i18n", "Omamail", "GPUI Kit releases"), not one per repo. Zero to three; [] for fleet-internal chores. When a run covers several projects (PR review, CI sweeps), write the summary as one short line per project, each starting with the project name, so nothing is buried.`;
}
var init_channels = __esm(() => {
  init_core();
  init_tools();
});

// src/state/mcp-servers.ts
var init_mcp_servers = () => {};

// backend/cloud/src/uploads.ts
var MAX_UPLOAD;
var init_uploads = __esm(() => {
  MAX_UPLOAD = 10 * 1024 * 1024;
});

// backend/cloud/src/files.ts
var init_files = __esm(() => {
  init_budget();
});

// backend/cloud/src/secrets.ts
var enc;
var init_secrets = __esm(() => {
  enc = new TextEncoder;
});

// backend/src/secrets.ts
var cache, cachedSecrets = () => cache.values;
var init_secrets2 = __esm(() => {
  init_secrets();
  init_core();
  cache = { at: 0, values: {} };
});

// backend/src/brain.ts
import { join as join5, relative as relative2 } from "path";
var BRAIN_DIR, BRAIN_TOOLS;
var init_brain = __esm(() => {
  init_accounts();
  init_secrets2();
  init_channels();
  init_core();
  init_tools();
  BRAIN_DIR = join5(HOME_DIR, "brain");
  BRAIN_TOOLS = toolsFor("brain");
});

// backend/src/webclient.ts
import { join as join6 } from "path";
var WEB_DIR;
var init_webclient = __esm(() => {
  WEB_DIR = join6(import.meta.dir, "../..", "dist", "web");
});

// backend/src/slack.ts
var COMMIT_RE, OPTION_FORM = `option A, the only one that sends, starts with "\u7531 Noop \u53D1\u9001" or "Noop sends it"`, CARD_FORM, POST_FORM, unnamed;
var init_slack = __esm(() => {
  init_core();
  init_secrets2();
  COMMIT_RE = new RegExp([
    "\u540C\u610F",
    "\u7B54\u5E94",
    "\u6279\u51C6",
    "\u6CA1\u95EE\u9898",
    "\u53EF\u4EE5\u7684",
    "\u6211\u4F1A",
    "\u4FDD\u8BC1",
    "\u627F\u8BFA",
    "\u6211\u6765",
    "\u5B89\u6392",
    "\u5B9A\u4E86",
    "\\bI(?:'ll| will)\\b",
    "\\bwe(?:'ll| will)\\b",
    "\\bapprov",
    "\\bagree",
    "\\bpromise",
    "\\bcommit to\\b",
    "\\bsounds good\\b",
    "\\bdeal\\b",
    "\u660E\u5929",
    "\u540E\u5929",
    "\u4E0B\u5468",
    "\u5468[\u4E00\u4E8C\u4E09\u56DB\u4E94\u516D\u65E5\u5929]\u524D?",
    "\\d+\\s*\u6708\\s*\\d+\\s*[\u65E5\u53F7]",
    "\\btomorrow\\b",
    "\\bnext (?:week|month)\\b",
    "\\bby (?:mon|tues|wednes|thurs|fri|satur|sun)day\\b",
    "\\bdeadline\\b",
    "[$\xA5\uFFE5\u20AC]\\s*\\d",
    "\\d+\\s*(?:\u5143|\u5757|\u4E07|\u7F8E\u5143|USD|RMB|CNY)"
  ].join("|"), "i");
  CARD_FORM = `the summary holds the thread's link (\u2026/archives/<channel>/p<thread without the dot>) and the exact reply as a paragraph of its own, and ${OPTION_FORM}`;
  POST_FORM = `the summary has the line "\u6536\u4EF6\u9891\u9053\uFF1A#<name>" or "Channel: #<name>" and the exact text as a paragraph of its own, the image is the card's only attachment, and ${OPTION_FORM}`;
  unnamed = new Map;
});

// backend/src/discord.ts
var SUPPRESS_EMBEDS, INTENTS, DISCORD_PERMISSIONS, guilds;
var init_discord = __esm(() => {
  init_core();
  init_secrets2();
  init_slack();
  SUPPRESS_EMBEDS = 1 << 2;
  INTENTS = 1 << 0 | 1 << 9 | 1 << 15;
  DISCORD_PERMISSIONS = (1n << 10n | 1n << 11n | 1n << 16n | 1n << 38n).toString();
  guilds = new Map;
});

// backend/src/server.ts
import { appendFileSync as appendFileSync2, existsSync as existsSync4, mkdirSync as mkdirSync4, readFileSync as readFileSync5, readdirSync as readdirSync3, rmSync as rmSync3, statSync as statSync2, writeFileSync as writeFileSync4 } from "fs";
import { basename as basename2, dirname as dirname3, join as join7 } from "path";
function appendEvent(e, opts = {}) {
  mkdirSync4(FEED_DIR, { recursive: true });
  const ev = { id: crypto.randomUUID(), ts: new Date().toISOString(), ...e };
  if (opts.mirror !== false)
    mirror?.(ev);
  appendFileSync2(join7(FEED_DIR, `${today2()}.jsonl`), JSON.stringify(ev) + `
`);
  for (const ws of sockets)
    ws.send(JSON.stringify(ev));
  return ev;
}
function feed(since, limit = 300) {
  if (!existsSync4(FEED_DIR))
    return [];
  const files = readdirSync3(FEED_DIR).sort().slice(-7);
  const evs = files.flatMap((f) => readFileSync5(join7(FEED_DIR, f), "utf8").split(`
`).filter(Boolean).map((l) => JSON.parse(l)));
  return evs.filter((e) => !since || e.ts > since).slice(-limit);
}
function storeMedia(path) {
  mkdirSync4(MEDIA, { recursive: true });
  const name = `${Date.now()}-${basename2(path).replace(/[^\w.\-]/g, "_")}`;
  writeFileSync4(join7(MEDIA, name), readFileSync5(path));
  return `/media/${name}`;
}
async function uploadMedia(path, cfg) {
  const url = cfg.server?.url;
  if (!url)
    return null;
  const fd = new FormData;
  fd.append("file", Bun.file(path), basename2(path));
  try {
    const r = await fetch(`${url.replace(/\/$/, "")}/api/media`, { method: "POST", body: fd, headers: { Authorization: `Bearer ${cfg.server?.token}` } });
    if (!r.ok) {
      console.error(`uploadMedia ${url}: HTTP ${r.status}`);
      return null;
    }
    return (await r.json()).url;
  } catch (e) {
    console.error(`uploadMedia ${url}: ${e}`);
    return null;
  }
}
async function forwardEvent(e, cfg) {
  const url = cfg.server?.url;
  if (!url)
    return false;
  try {
    const r = await fetch(`${url.replace(/\/$/, "")}/api/events`, {
      method: "POST",
      body: JSON.stringify(e),
      headers: { Authorization: `Bearer ${cfg.server?.token}`, "Content-Type": "application/json" }
    });
    if (!r.ok) {
      console.error(`forwardEvent ${url}: HTTP ${r.status}`);
      return false;
    }
    return true;
  } catch (e) {
    console.error(`forwardEvent ${url}: ${e}`);
    return false;
  }
}
function agentRole(agent) {
  const p = P("agents", agent, "profile.md");
  const head = existsSync4(p) ? readFileSync5(p, "utf8").split(`
`).find((l) => l.startsWith("# ")) ?? "" : "";
  const m = head.match(/^#\s+(.+?)\s*(?:\(([^)]+)\))?\s*(?:[\u2014\u2013-]+\s*(.+))?$/);
  const zh = ROLE_ZH[agent];
  const title = m ? (m[2] ?? m[1]).trim() : undefined;
  const about = m?.[3]?.trim();
  if (isEnglish())
    return { title: m?.[1]?.trim(), about };
  return {
    title: hasHan(title) ? title : zh?.title ?? title,
    about: hasHan(about) ? about : zh?.about ?? about
  };
}
var MEDIA, NSH_WEB, FEED_DIR, sockets, INBOUND, today2 = () => new Date().toLocaleDateString("sv-SE"), mirror = null, ROLE_ZH, hasHan = (s) => !!s && /\p{Script=Han}/u.test(s), ROUTINE_DESC, routineDesc = (r) => String((isEnglish() ? r.builtin ? undefined : r.desc : r.desc ?? ROUTINE_DESC[r.name]) ?? String(r.prompt ?? "").split(/(?<=[.\u3002])\s/)[0].slice(0, 120)).trim() || undefined, AMEND_MS, ATTACH_DIR;
var init_server = __esm(() => {
  init_accounts();
  init_runner();
  init_core();
  init_uploads();
  init_files();
  init_tools();
  init_channels();
  init_brain();
  init_briefing();
  init_webclient();
  init_secrets2();
  init_slack();
  init_discord();
  init_mcp_servers();
  MEDIA = join7(DATA, "..", "media");
  NSH_WEB = join7(import.meta.dir, "../..", "dist", "web", "noop");
  FEED_DIR = join7(DATA, "..", "feed");
  sockets = new Set;
  INBOUND = join7(DATA, "..", "inbound.json");
  ROLE_ZH = {
    apprentice: { title: "\u5B66\u5F92", about: "\u4ECE\u4F60\u81EA\u5DF1\u7684 AI \u4F1A\u8BDD\u91CC\u5B66\u4E60\u4F60\u600E\u4E48\u505A\u4E8B\u3001\u600E\u4E48\u5224\u65AD\u3001\u504F\u597D\u4EC0\u4E48" },
    architect: { title: "\u56E2\u961F\u67B6\u6784\u5E08", about: "\u6301\u7EED\u8C03\u6574\u8FD9\u4E2A\u56E2\u961F\u7684\u89C4\u5219\u3001\u63D0\u793A\u8BCD\u3001\u8BB0\u5FC6\u548C\u89D2\u8272\uFF0C\u8D34\u5408\u4F60\u771F\u5B9E\u7684\u5DE5\u4F5C" },
    "chief-of-staff": { title: "\u5E55\u50DA\u957F", about: "\u56E2\u961F\u7A7A\u95F2\u65F6\u7ED9\u4F60\u5217\u51FA\u53EF\u4EE5\u76F4\u63A5\u5F00\u5E72\u7684\u4E0B\u4E00\u6B65\u9009\u9879" },
    planner: { title: "\u89C4\u5212", about: "\u6309\u56E2\u961F OKR \u4E3B\u52A8\u627E\u4E8B\u3001\u6D3E\u63A2\u7D22\u4EFB\u52A1\uFF0C\u5E26\u7740\u9A8C\u8BC1\u8FC7\u7684\u65B9\u6848\u6765\u627E\u4F60" },
    dispatcher: { title: "\u5206\u8BCA\u8C03\u5EA6", about: "\u626B\u63CF\u6240\u6709\u8FDB\u6765\u7684\u4FE1\u53F7\uFF0C\u62C6\u6210\u4EFB\u52A1\u4EA4\u7ED9\u5BF9\u5E94\u6210\u5458" },
    lead: { title: "\u8D1F\u8D23\u4EBA", about: "\u4EFB\u52A1\u7684\u9ED8\u8BA4\u8D1F\u8D23\u4EBA\uFF0C\u51B3\u5B9A\u4E00\u4EF6\u4E8B\u9700\u8981\u8D70\u591A\u5C11\u6D41\u7A0B" },
    "ops-watcher": { title: "\u7EBF\u4E0A\u503C\u5B88", about: "\u76EF\u7EBF\u4E0A\u544A\u8B66\u548C CI \u5065\u5EB7" },
    "oss-triage": { title: "\u5F00\u6E90\u793E\u533A", about: "\u5904\u7406\u4F60\u7684\u5F00\u6E90\u9879\u76EE\u91CC\u7684 issue" },
    "release-manager": { title: "\u53D1\u5E03", about: "\u7248\u672C\u53F7\u3001CHANGELOG\u3001Homebrew \u548C\u8F6F\u4EF6\u5305\u53D1\u5E03" },
    reporter: { title: "\u65E5\u62A5 / \u5468\u62A5", about: "\u6839\u636E\u65E5\u5FD7\u3001\u63D0\u4EA4\u548C GitHub \u52A8\u6001\u5199\u65E5\u62A5\u3001\u5468\u62A5\u548C OKR \u8FDB\u5C55" },
    reviewer: { title: "PR \u5BA1\u67E5", about: "\u4ED4\u7EC6\u5BA1\u67E5\u5E76\u5B9E\u9645\u9A8C\u8BC1\u4F60\u9879\u76EE\u4E0A\u7684 PR\uFF0C\u5C24\u5176\u662F\u522B\u4EBA\u63D0\u7684" },
    "rust-maintainer": { title: "Rust / GPUI \u7EF4\u62A4", about: "\u7EF4\u62A4 nsh\u3001gpui-kit\u3001gpui-fast \u7B49 Rust \u9879\u76EE" }
  };
  ROUTINE_DESC = {
    "triage-inbound": "\u626B\u63CF GitHub \u901A\u77E5\u3001\u5F85\u4F60\u5BA1\u7684 PR\u3001\u6307\u6D3E\u7ED9\u4F60\u7684 issue \u548C CI \u5931\u8D25\uFF0C\u62C6\u6210\u4EFB\u52A1\u4EA4\u7ED9\u5BF9\u5E94\u6210\u5458",
    "uptime-watch": "\u67E5\u770B\u7EBF\u4E0A\u53EF\u7528\u6027\u544A\u8B66\uFF0C\u6309\u5347\u7EA7\u89C4\u5219\u5904\u7406",
    "pr-review": "\u5BA1\u67E5 Core \u4ED3\u5E93\u91CC\u8FD8\u6CA1\u5BA1\u8FC7\u7684 PR\uFF0C\u6BCF\u6B21\u6700\u591A 3 \u4E2A",
    "own-prs-ci": "\u8BA9\u4F60\u81EA\u5DF1\u7684 PR \u4FDD\u6301\u53EF\u5408\u5E76\uFF1A\u89E3\u51B2\u7A81\u3001\u4FEE CI\u3001\u6539\u6389\u660E\u663E\u7684\u8BC4\u5BA1\u610F\u89C1",
    "nightly-health": "\u5728\u6700\u65B0 main \u4E0A\u8DD1 cargo check / test\uFF0C\u53D1\u73B0\u56DE\u5F52\u5C31\u5EFA\u4EFB\u52A1",
    "macos-check": "\u5728 macOS \u4E0A\u6784\u5EFA\u5E76\u6D4B\u8BD5 Core \u4ED3\u5E93\uFF0C\u62A5\u544A\u5E73\u53F0\u76F8\u5173\u7684\u5931\u8D25",
    "daily-report": "\u6839\u636E\u65E5\u5FD7\u3001\u63D0\u4EA4\u548C GitHub \u52A8\u6001\u5199\u5F53\u5929\u7684\u65E5\u62A5",
    "weekly-report": "\u6309 OKR \u8D77\u8349\u672C\u5468\u5468\u62A5\uFF0C\u6B63\u5F0F\u63D0\u4EA4\u524D\u5148\u95EE\u4F60",
    "focus-check": "\u6838\u5BF9\u4F60\u7684\u5173\u6CE8\u70B9\uFF1A\u54EA\u4E9B\u7EE7\u7EED\u3001\u54EA\u4E9B\u5DF2\u5B8C\u6210\u3001\u54EA\u4E9B\u8BE5\u65B0\u589E",
    "learn-ceo": "\u6BCF\u53F0\u673A\u5668\u4ECE\u672C\u673A\u7684 Claude / Codex \u4F1A\u8BDD\u91CC\u5B66\u4E60\u4F60\u7684\u505A\u4E8B\u65B9\u5F0F\u548C\u5224\u65AD",
    evolve: "\u56DE\u987E\u6700\u8FD1 7 \u5929\uFF0C\u8C03\u6574\u56E2\u961F\u7684\u89C4\u5219\u3001\u63D0\u793A\u8BCD\u548C\u8BB0\u5FC6",
    "evolve-deep": "\u56DE\u987E\u6700\u8FD1 30 \u5929\uFF0C\u91CD\u5199\u5404\u6210\u5458\u7684\u8BBE\u5B9A\uFF0C\u63D0\u8BAE\u65B0\u89D2\u8272",
    "release-monday": "\u5468\u4E00\u53D1\u5E03\uFF1A\u6309 runbook \u53D1 gpui-fast / gpui-kit\uFF0C\u6BCF\u4E2A\u5173\u53E3\u627E\u4F60\u786E\u8BA4",
    "release-wednesday": "\u5468\u4E09\u53D1\u5E03 NSH\uFF1A\u51C6\u5907\u597D\u4E00\u5207\uFF0C\u53D1\u5E03\u524D\u95EE\u4F60\u4E00\u6B21"
  };
  AMEND_MS = 5 * 60000;
  ATTACH_DIR = join7(DATA, "..", "attachments");
});

// backend/src/notify.ts
import { existsSync as existsSync5 } from "fs";
import { basename as basename3 } from "path";
async function slackUpload(n, file, thread) {
  const f = Bun.file(file);
  const h = { Authorization: `Bearer ${n.slack_bot_token}` };
  const u = await (await fetch(`https://slack.com/api/files.getUploadURLExternal?filename=${encodeURIComponent(basename3(file))}&length=${f.size}`, { headers: h })).json();
  if (!u.ok)
    return;
  await fetch(u.upload_url, { method: "POST", body: f });
  await fetch("https://slack.com/api/files.completeUploadExternal", {
    method: "POST",
    headers: { ...h, "Content-Type": "application/json" },
    body: JSON.stringify({ files: [{ id: u.file_id }], channel_id: n.slack_channel, thread_ts: thread })
  });
}
async function post(url, body, headers = {}) {
  const r = await fetch(url, {
    method: "POST",
    headers: { "Content-Type": "application/json; charset=utf-8", ...headers },
    body: JSON.stringify(body)
  });
  const t = await r.text();
  try {
    return JSON.parse(t || "{}");
  } catch {
    return {};
  }
}
async function notify(text, cfg, o = {}) {
  const n = cfg.notify ?? {};
  const ids = [];
  const files = (o.attachments ?? []).filter((f) => existsSync5(f));
  const ev = { from: o.from ?? `hub@${hostName(cfg)}`, kind: o.kind ?? "notice", text, ref: o.ref, options: o.options, ...o.brief ? { brief: o.brief } : {}, ...o.withdrawn ? { withdrawn: o.withdrawn } : {} };
  if (isPrimary(cfg)) {
    appendEvent({ ...ev, attachments: files.map(storeMedia) });
    ids.push("hub");
  } else {
    const urls = (await Promise.all(files.map((f) => uploadMedia(f, cfg)))).filter(Boolean);
    if (await forwardEvent({ ...ev, attachments: urls }, cfg))
      ids.push("hub");
  }
  if (o.quiet)
    return ids;
  try {
    if (n.ntfy_url)
      await fetch(n.ntfy_url, {
        method: "POST",
        body: text.replace(/\*/g, "").slice(0, 3000),
        headers: { Title: "Noop", ...cfg.server?.public_url ? { Click: cfg.server.public_url } : {}, ...n.ntfy_token ? { Authorization: `Bearer ${n.ntfy_token}` } : {} }
      });
  } catch (e) {
    console.error("ntfy failed", e);
  }
  try {
    if (n.slack_bot_token && n.slack_channel) {
      const r = await post("https://slack.com/api/chat.postMessage", { channel: n.slack_channel, text }, { Authorization: `Bearer ${n.slack_bot_token}` });
      if (r.ok) {
        ids.push(`slack:${r.ts}`);
        for (const f of files)
          await slackUpload(n, f, r.ts).catch(() => {});
      } else
        console.error("slack:", r.error);
    } else if (n.slack_webhook) {
      await post(n.slack_webhook, { text });
      ids.push("slack:webhook");
    }
  } catch (e) {
    console.error("slack notify failed", e);
  }
  try {
    const content = text.replace(/\*/g, "**").slice(0, 1900);
    if (n.discord_bot_token && n.discord_channel) {
      const fd = new FormData;
      fd.append("payload_json", JSON.stringify({ content }));
      files.slice(0, 10).forEach((f, i) => fd.append(`files[${i}]`, Bun.file(f), basename3(f)));
      const r = await (await fetch(`https://discord.com/api/v10/channels/${n.discord_channel}/messages`, { method: "POST", body: fd, headers: discordHeaders(n) })).json();
      if (r.id)
        ids.push(`discord:${r.id}`);
      else
        console.error("discord:", r.message);
    } else if (n.discord_webhook) {
      await post(n.discord_webhook, { content });
      ids.push("discord:webhook");
    }
  } catch (e) {
    console.error("discord notify failed", e);
  }
  if (ids.length <= 1)
    console.log(`[notify]
${text}`);
  return ids;
}
var discordHeaders = (n) => ({ Authorization: `Bot ${n.discord_bot_token}`, "User-Agent": "noop (1.0)" });
var init_notify = __esm(() => {
  init_core();
  init_server();
});

// backend/src/accounts.ts
import { existsSync as existsSync6, statSync as statSync3, mkdirSync as mkdirSync5, readFileSync as readFileSync6, writeFileSync as writeFileSync5 } from "fs";
import { homedir as homedir2 } from "os";
import { join as join8 } from "path";
function authModes() {
  try {
    return JSON.parse(readFileSync6(AUTH_FILE(), "utf8")) ?? {};
  } catch {
    return {};
  }
}
function authMode(cfg, cli, all = authModes()) {
  const m = all[hostName(cfg)]?.[cli];
  return validMode(m) ? m : "auto";
}
function applyMode(list, mode) {
  if (mode === "auto")
    return list;
  const kept = AUTH_MODES.includes(mode) ? list.filter((a) => (a.auth ?? "oauth") === mode) : list.filter((a) => a.name === mode);
  return kept.length ? kept : list;
}
function accounts(cfg, cli) {
  const mode = authMode(cfg, cli);
  const s = load();
  if ((s.modes?.[cli] ?? "auto") !== mode) {
    (s.modes ??= {})[cli] = mode;
    save(s);
    clearCooldown(cfg, cli, mode);
    journal(hostName(cfg), `\uD83D\uDD10 ${cli} sign-in switched to ${mode} by the owner`);
  }
  return applyMode(allAccounts(cfg, cli).filter((a) => enabled(a, cfg)), mode);
}
function allAccounts(cfg, cli) {
  return cli === "claude" ? byPriority([...baseAccounts(cfg, cli), ...namedAccounts()], cfg) : byPriority(baseAccounts(cfg, cli), cfg);
}
function accountPrefs(cfg) {
  const t = cfg.claude_accounts;
  return t && typeof t === "object" && !Array.isArray(t) ? t : {};
}
function byPriority(list, cfg) {
  const prefs = accountPrefs(cfg);
  const prio = (a) => {
    const p = Number(prefs[prefKey(a)]?.priority);
    return Number.isFinite(p) ? p : 0;
  };
  const api = (a) => a.auth === "api" || a.auth === undefined && usesGateway(a) ? 1 : 0;
  return list.map((a, i) => ({ a, i })).sort((x, y) => prio(y.a) - prio(x.a) || api(x.a) - api(y.a) || x.i - y.i).map((x) => x.a);
}
function sharedValue(shared, name) {
  if (shared[name])
    return shared[name];
  const re = new RegExp(`^${name}_([2-9]|[1-9]\\d)$`);
  const legacy = Object.keys(shared).flatMap((k) => {
    const m = k.match(re);
    return m && shared[k] ? [{ n: +m[1], v: shared[k] }] : [];
  });
  return legacy.sort((x, y) => x.n - y.n)[0]?.v ?? "";
}
function namedAccounts(shared = cachedSecrets()) {
  const names = new Map;
  for (const k of Object.keys(shared)) {
    const m = k.match(NAMED);
    if (!m || !shared[k])
      continue;
    if (m[2] === "TOKEN" && !m[3])
      names.set(m[1], "oauth");
    else if (m[2] === "API_KEY" && !names.has(m[1]))
      names.set(m[1], "api");
  }
  return [...names].sort(([a], [b]) => a.localeCompare(b)).map(([n, auth]) => ({ cli: "claude", name: n.toLowerCase(), dir: "", default: true, auth, shared: n }));
}
function baseAccounts(cfg, cli) {
  const list = (cfg.accounts ?? []).filter((a) => a.cli === cli).map((a) => ({ ...a, dir: (a.dir ?? join8(HOME2, `${a.cli}-${a.name}`)).replace(/^~/, homedir2()) }));
  if (list.length)
    return list;
  const primary = { cli, name: "default", dir: "", default: true };
  const api = cli === "claude" ? claudeApiEnv() : {};
  if (api.ANTHROPIC_API_KEY || api.ANTHROPIC_AUTH_TOKEN)
    return [
      { ...primary, auth: "oauth" },
      { ...primary, name: "api", auth: "api" }
    ];
  return [primary];
}
function claudeApiEnv(dir = join8(homedir2(), ".claude"), shared = cachedSecrets()) {
  const key = sharedValue(shared, "ANTHROPIC_API_KEY"), base = sharedValue(shared, "ANTHROPIC_BASE_URL");
  if (key)
    return Object.fromEntries([["ANTHROPIC_API_KEY", key], ...base ? [["ANTHROPIC_BASE_URL", base]] : []]);
  try {
    const env = JSON.parse(readFileSync6(join8(dir, "settings.json"), "utf8"))?.env ?? {};
    return Object.fromEntries(["ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL"].map((key) => [key, env[key] || env[`_${key}`]]).filter(([, value]) => typeof value === "string" && value.length));
  } catch {
    return {};
  }
}
function gatewayAuth(dir, env = process.env) {
  let fileEnv = {};
  try {
    const parsed = JSON.parse(readFileSync6(join8(dir, "settings.json"), "utf8"))?.env;
    if (parsed && typeof parsed === "object")
      fileEnv = Object.fromEntries(Object.entries(parsed).filter(([, v]) => typeof v === "string"));
  } catch {}
  const merged = { ...fileEnv, ...env };
  if (merged.ANTHROPIC_AUTH_TOKEN)
    return "auth-token";
  if (merged.ANTHROPIC_API_KEY)
    return "api-key";
  const base = merged.ANTHROPIC_BASE_URL;
  return base && !/^https?:\/\/api\.anthropic\.com(\/|$)/.test(base) ? "base-url" : null;
}
function codexGatewayAuth(dir) {
  let conf;
  try {
    conf = Bun.TOML.parse(readFileSync6(join8(dir, "config.toml"), "utf8"));
  } catch {
    return null;
  }
  const id = conf.model_provider;
  if (!id || id === "openai")
    return null;
  const p = conf.model_providers?.[id];
  if (!p)
    return null;
  if (p.experimental_bearer_token || p.env_key)
    return "api-key";
  const base = typeof p.base_url === "string" ? p.base_url : "";
  return base && !/^https?:\/\/api\.openai\.com(\/|$)/.test(base) ? "base-url" : null;
}
function usesGateway(a) {
  if (a.auth)
    return a.auth === "api";
  const dir = a.default ? join8(homedir2(), a.cli === "claude" ? ".claude" : ".codex") : a.dir;
  if (a.cli === "claude")
    return !!gatewayAuth(dir);
  if (a.cli === "codex")
    return !!codexGatewayAuth(dir);
  return false;
}
function credStamp(a) {
  const dir = a.default ? join8(homedir2(), a.cli === "claude" ? ".claude" : ".codex") : a.dir;
  const f = join8(dir, a.cli === "claude" ? ".credentials.json" : "auth.json");
  try {
    return statSync3(f).mtimeMs;
  } catch {}
  if (a.cli === "claude" && a.default && process.platform === "darwin")
    return keychainStamp("Claude Code-credentials");
  return 0;
}
function keychainStamp(service) {
  try {
    const r = Bun.spawnSync(["security", "find-generic-password", "-s", service], { stdout: "pipe", stderr: "pipe" });
    return r.exitCode === 0 ? parseKeychainMdat(r.stdout.toString()) : 0;
  } catch {
    return 0;
  }
}
function parseKeychainMdat(out) {
  const m = out.match(/"mdat"<timedate>=\S*\s+"(\d{4})(\d{2})(\d{2})(\d{2})(\d{2})(\d{2})Z/);
  return m ? Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5], +m[6]) : 0;
}
function sharedKeyId(a, shared = cachedSecrets()) {
  if (a.cli !== "claude")
    return "";
  const v = a.shared ? a.auth === "api" ? sharedValue(shared, `CLAUDE_ACCOUNT_${a.shared}_API_KEY`) : shared[`CLAUDE_ACCOUNT_${a.shared}_TOKEN`] : a.auth === "api" ? sharedValue(shared, "ANTHROPIC_API_KEY") : shared.CLAUDE_CODE_OAUTH_TOKEN;
  return v ? Bun.hash(v).toString(36) : "";
}
function usable(a) {
  const all = load();
  const s = all.accounts[key(a)] ?? {};
  if ((s.needs_login || s.cooldown_until) && (s.key ?? "") !== sharedKeyId(a)) {
    all.accounts[key(a)] = { ...s, needs_login: false, cooldown_until: undefined, cred: undefined, told: undefined, login_fails: undefined, key: undefined };
    save(all);
    return true;
  }
  if (s.cooldown_until && !s.needs_login && s.last_error && /API Error: 50[234]\b/.test(s.last_error) && classify(s.last_error) === null) {
    all.accounts[key(a)] = { ...s, cooldown_until: undefined, told: undefined };
    save(all);
    return true;
  }
  if ((s.needs_login || s.cooldown_until) && s.cred !== undefined && credStamp(a) > s.cred) {
    all.accounts[key(a)] = { ...s, needs_login: false, cooldown_until: undefined, cred: undefined, told: undefined };
    save(all);
    return true;
  }
  if (s.needs_login)
    return false;
  return !s.cooldown_until || Date.parse(s.cooldown_until) < Date.now();
}
function classify(output) {
  const tail = output.slice(-4000);
  if (NETWORK.test(tail))
    return null;
  if (AUTH.test(tail))
    return "auth";
  if (QUOTA.test(tail))
    return "quota";
  return null;
}
function accountIdentity(a, shared = cachedSecrets()) {
  const dir = a.default ? homedir2() : a.dir;
  if (a.shared) {
    const base = sharedValue(shared, `CLAUDE_ACCOUNT_${a.shared}_BASE_URL`);
    return a.auth === "api" ? base ? (() => {
      try {
        return new URL(base).host;
      } catch {
        return base;
      }
    })() : "api.anthropic.com" : L("Subscription token", "\u8BA2\u9605\u4EE4\u724C");
  }
  if (a.cli === "claude" && a.auth === "api") {
    const env = claudeApiEnv(a.default ? undefined : a.dir, shared);
    const base = env.ANTHROPIC_BASE_URL;
    const where = base ? (() => {
      try {
        return new URL(base).host;
      } catch {
        return base;
      }
    })() : "api.anthropic.com";
    return where;
  }
  if (a.cli === "claude") {
    if (shared.CLAUDE_CODE_OAUTH_TOKEN)
      return L("Subscription token", "\u8BA2\u9605\u4EE4\u724C");
    try {
      const j = JSON.parse(readFileSync6(join8(a.default ? dir : a.dir, ".claude.json"), "utf8"));
      return j?.oauthAccount?.emailAddress || undefined;
    } catch {
      return;
    }
  }
  if (a.cli === "codex") {
    try {
      const tok = JSON.parse(readFileSync6(join8(a.default ? join8(dir, ".codex") : a.dir, "auth.json"), "utf8"))?.tokens?.id_token;
      const claims = tok ? JSON.parse(Buffer.from(String(tok).split(".")[1], "base64url").toString()) : null;
      return claims?.email || undefined;
    } catch {
      return;
    }
  }
  return;
}
function accountsInfo(cfg) {
  const s = load();
  const modes = authModes();
  return AGENT_CLIS.filter((c) => Bun.which(c)).flatMap((c) => {
    const mode = authMode(cfg, c, modes);
    const using = accounts(cfg, c).find(usable);
    return allAccounts(cfg, c).map((a) => {
      const st = s.accounts[key(a)] ?? {};
      const cool = !!st.cooldown_until && Date.parse(st.cooldown_until) > Date.now();
      const pref = accountPrefs(cfg)[prefKey(a)];
      return {
        cli: a.cli,
        name: a.name,
        label: pref?.label || undefined,
        priority: pref?.priority,
        auth: a.auth ?? (usesGateway(a) ? "api" : "oauth"),
        mode,
        identity: accountIdentity(a),
        active: !!using && key(using) === key(a),
        state: !enabled(a, cfg) ? "off" : st.needs_login ? "login" : cool ? "cooldown" : "ok",
        until: cool ? st.cooldown_until : undefined
      };
    });
  });
}
function clearCooldown(cfg, cli, mode) {
  const s = load();
  for (const a of applyMode(allAccounts(cfg, cli), mode)) {
    const st = s.accounts[key(a)];
    if (st?.cooldown_until && mode !== "auto")
      s.accounts[key(a)] = { ...st, cooldown_until: undefined, told: undefined };
  }
  save(s);
}
var HOME2, STATE2, load = () => existsSync6(STATE2) ? JSON.parse(readFileSync6(STATE2, "utf8")) : { accounts: {}, seq: 0 }, save = (s) => {
  mkdirSync5(HOME2, { recursive: true });
  writeFileSync5(STATE2, JSON.stringify(s, null, 2), { mode: 384 });
}, key = (a) => `${a.cli}-${a.name}`, AUTH_MODES, validMode = (m) => typeof m === "string" && /^[\w.-]{1,40}$/.test(m), AUTH_FILE = () => P("fleet", "auth.json"), enabled = (a, cfg) => accountPrefs(cfg)[prefKey(a)]?.enabled !== false, prefKey = (a) => a.cli === "claude" ? a.name : `${a.cli}.${a.name}`, NAMED, QUOTA, AUTH, NETWORK, pending;
var init_accounts = __esm(() => {
  init_core();
  init_notify();
  init_secrets2();
  HOME2 = join8(HOME_DIR, "accounts");
  STATE2 = join8(HOME2, "state.json");
  AUTH_MODES = ["auto", "oauth", "api"];
  NAMED = /^CLAUDE_ACCOUNT_([A-Z0-9]+(?:_[A-Z0-9]+)*?)_(TOKEN|API_KEY|BASE_URL)(?:_([2-9]|[1-9]\d))?$/;
  QUOTA = /usage limit|rate[ -]?limit|limit reached|quota|credit balance is too low|no credits remaining|insufficient credits|purchase more credits|out of credits|\b402\b|add credits to continue|payment is past due|too many requests|\b429\b|overloaded|hit your .*limit|try again (at|in)(?! (?:a|a few|some) (?:moments?|bit|while|seconds?|minutes?)\b)/i;
  AUTH = /not logged in|please run \/login|invalid api key|authentication[_ ]error|\b401\b|oauth (token|session) (has )?expired|login reached its time limit|login required|unauthorized|codex login|no valid authentication found|please sign in|matches no signed-in account/i;
  NETWORK = /blocked before it reached [^.\n]*API|network this request came from isn't allowed|supported-countries|not currently available in your location|a web page, not an API reply[^\n]*?(?:Unable to load site|using a VPN)|Unable to load site[^\n]*?using a VPN/i;
  pending = new Map;
  setBeatAccounts(accountsInfo);
});

// backend/src/runner.ts
import { appendFileSync as appendFileSync3, existsSync as existsSync7, mkdirSync as mkdirSync6, readdirSync as readdirSync4, readFileSync as readFileSync7, realpathSync, rmSync as rmSync4, statSync as statSync4, writeFileSync as writeFileSync6 } from "fs";
import { homedir as homedir3 } from "os";
import { basename as basename4, dirname as dirname4, join as join9, resolve as resolve2 } from "path";
function runLimits(cfg, started = Date.now()) {
  const totalMinutes = Math.max(1, Number(cfg.clis?.timeout_minutes) || 60);
  const configured = Number(cfg.clis?.checkpoint_minutes);
  const requested = Number.isFinite(configured) ? Math.max(0, configured) : totalMinutes >= 30 ? 10 : 0;
  const checkpointMinutes = Math.min(Math.max(0, totalMinutes - 5), requested);
  const workMinutes = totalMinutes - checkpointMinutes;
  return {
    totalMinutes,
    workMinutes,
    checkpointMinutes,
    checkpointAt: new Date(started + workMinutes * 60000).toISOString(),
    hardAt: new Date(started + totalMinutes * 60000).toISOString()
  };
}
function deadlinePrompt(limits) {
  const reserve = limits.checkpointMinutes ? `The final ${limits.checkpointMinutes} minutes are reserved for emergency checkpoint recovery; the process is stopped at ${limits.hardAt}.` : `The process is stopped at ${limits.hardAt}.`;
  return `The task has a ${limits.totalMinutes}-minute hard limit. Finish normally or return a structured result before ${limits.checkpointAt}.
If work may outlive that checkpoint deadline, save durable progress first, then return \`waiting\` with a quick read-only \`wait_check\` whose exit code changes when the wait is over. ${reserve}`;
}
function buildPrompt(meta, body, cfg, resourceNote = "", limits = runLimits(cfg), skills = codexSkillNames(meta.workspace || ROOT)) {
  const agent = meta.agent || "lead";
  const host = meta.claimed_by || "?";
  const shared = `You are **${agentName(agent)}**, a permanent member of ${cfg.owner?.name ?? "the owner"}'s AI agent fleet, running headless on host \`${host}\`.
The fleet coordinates through the shared hub folder at ${ROOT} (tasks/, journal/, decisions/, agents/). Read it when you need context; you do not message other agents \u2014 you leave traces (commits in project repos, journal lines, follow-up tasks) that they pick up.
The hub folder is not a git repository: files you write there (reports/, memory) are synced to the cloud by the daemon after your run. Never git add/commit them, and never report a task as failed because the hub has no git metadata.

# Your profile
${readTail(P("agents", agent, "profile.md"))}

# Your memory
${readTail(P("agents", agent, "memory.md"), 8000) || "(empty)"}

# Fleet-wide policy
${readPolicies()}

# Owner profile & principles
${readMemory()}

# Owner decision precedents (follow them; never re-ask a decided question)
${precedents(25) || "(none yet)"}

# Recent fleet journal
${recentJournal() || "(empty)"}

# Fleet roster (for follow-up routing)
${rosterLine()}

# External signature (MANDATORY)
Anything you post outside the hub \u2014 GitHub PR/issue/review comments, PR descriptions, Slack, Discord, email, OKR entries \u2014 must end with this exact line, after a blank line:
${signature(agent, host, cfg, meta.model)}
Git commits you create must carry the trailer:  Agent: ${agent}
Outside the hub you are Noop: never use your agent name (${agentName(agent)}) or any other agent's name in GitHub text, commits or messages.

${mergePrompt(cfg)}# Resource budget
${resourceNote}

# Run deadline
${deadlinePrompt(limits)}

${channelPrompt()}

`;
  return `${unmentionSkills(shared, skills)}# Task ${meta.id}: ${meta.title}
Working directory: ${workspaceNote(meta, ROOT)}   Host capabilities: ${meta.host_caps ?? ""}
Priority: ${meta.priority}   Source: ${meta.source}

${body}

${RESULT_SPEC()}${atFollowupLimit(meta, cfg) ? FOLLOWUP_LIMIT_NOTE : ""}`;
}
function rosterLine() {
  return readdirSync4(P("agents"), { withFileTypes: true }).filter((d) => d.isDirectory()).map((d) => {
    const prof = readIf(P("agents", d.name, "profile.md"), 1e5);
    const first = prof.split(`
`).find((l) => l.startsWith("# ")) ?? d.name;
    return `- \`${d.name}\` ${agentName(d.name)}: ${first.replace(/^# /, "")}`;
  }).join(`
`) + "\n- `medic` Qianli \u5343\u91CC\u773C (system role, not routable): host self-repair \u2014 wakes when install, self-update or the daemon breaks, fixes it and opens a framework PR (backend/src/medic.ts)";
}
function unmentionSkills(text, skills) {
  for (let prev = "";prev !== text; )
    [prev, text] = [text, text.replace(/\$+([A-Za-z0-9_:-]+)/g, (m, name) => skills.has(name) ? name : m)];
  return text;
}
function codexSkillNames(cwd, codexHome = process.env.CODEX_HOME ?? join9(homedir3(), ".codex"), home = homedir3()) {
  const names = new Set;
  const ls = (dir) => {
    try {
      return readdirSync4(dir, { withFileTypes: true });
    } catch {
      return [];
    }
  };
  const walk = (dir, depth, prefix = "") => {
    for (const e of ls(dir)) {
      const p = join9(dir, e.name);
      if (e.name === "SKILL.md") {
        let md = "";
        try {
          md = readFileSync7(p, "utf8");
        } catch {}
        const front = md.match(/^---\r?\n([\s\S]*?)\r?\n---/)?.[1] ?? "";
        names.add(prefix + (front.match(/^name:[ \t]*["']?([A-Za-z0-9_:-]+)["']?[ \t]*$/m)?.[1] ?? basename4(dir)));
      } else if (depth > 0 && (e.isDirectory() || e.isSymbolicLink()))
        walk(p, depth - 1, prefix);
    }
  };
  const roots = [join9(codexHome, "skills"), join9(home, ".agents", "skills"), "/etc/codex/skills"];
  for (let d = resolve2(cwd);; d = dirname4(d)) {
    roots.push(join9(d, ".agents", "skills"), join9(d, ".codex", "skills"));
    if (d === dirname4(d))
      break;
  }
  for (const r of roots)
    walk(r, 3);
  const cache = join9(codexHome, "plugins", "cache");
  for (const m of ls(cache))
    for (const p of ls(join9(cache, m.name)))
      walk(join9(cache, m.name, p.name), 5, `${p.name}:`);
  return names;
}
function workspaceNote(meta, root = ROOT, platform = process.platform) {
  const ws = meta.workspace || root;
  const repoLine = !meta.repo || !meta.workspace ? ws : !statSync4(join9(ws, ".git"), { throwIfNoEntry: false })?.isFile() ? `${ws} \u2014 a folder for this task; Noop made no git worktree of ${meta.repo} in it. If you need the code and it is not there yet, clone it into this folder.` : `${ws} \u2014 your own git worktree of ${meta.repo}, made by Noop for this task (detached at the remote's default branch: fetch and create your branch here). The owner has their own checkout of it: never switch its branch, write files in it, or create worktrees or folders inside it or next to it (no \`../<repo>-x\`).`;
  return `${repoLine}   Scratch space (more checkouts, worktrees, logs, build targets): ~/.noop/work only \u2014 never the owner's source folders, never inside the hub folder ${root}, which syncs to the cloud. Name anything you add there after the task (e.g. ~/.noop/work/<repo>-${meta.id}, ~/.noop/work/${meta.id}-logs); if you need a second worktree, \`git worktree add ~/.noop/work/<repo>-${meta.id}-2\`. Remove extra worktrees (\`git worktree remove\`) once their branch is pushed and you return done; Noop removes the task's own workspace after the task closes.` + (usesTaskTmp(platform) ? ` Temporary files go in $TMPDIR (this task's own folder, removed after the task closes; \`mktemp\` uses it), never in /tmp: it is a small memory disk shared by every agent here, and once it is full their commands lose all output. Tell subagents the same.` : "");
}
function parseResult(out) {
  const blocks = [...out.matchAll(/```json\s*(\{[\s\S]*?\})\s*```/g)].map((m) => m[1]).reverse();
  for (const b of blocks) {
    for (const text of [b, repairJson(b)]) {
      const r = parsed(text);
      if (r)
        return r;
    }
  }
  const bare = out.match(/\{[\s\S]*\}/);
  if (bare) {
    const r = parsed(bare[0]) ?? parsed(repairJson(bare[0]));
    if (r)
      return r;
  }
  return { status: "failed", summary: `agent returned no result block. tail: ${out.slice(-300)}` };
}
function parsed(text) {
  try {
    const r = JSON.parse(text);
    if (typeof r?.status !== "string" || !RESULT_STATUSES.has(r.status))
      return null;
    if (typeof r.summary !== "string" || !r.summary.trim()) {
      const titles = Array.isArray(r.followups) ? r.followups.map((f) => f?.title).filter(Boolean) : [];
      r.summary = titles.length ? `Dispatched ${titles.length}: ${titles.join("; ")}` : `(${r.status}, no summary)`;
    }
    return r;
  } catch {
    return null;
  }
}
function repairJson(json) {
  let out = "", inString = false, escaped = false;
  for (let i = 0;i < json.length; i++) {
    const c = json[i];
    if (escaped) {
      out += c;
      escaped = false;
      continue;
    }
    if (c === "\\") {
      if (inString && !/["\\/bfnrtu]/.test(json[i + 1] ?? "")) {
        out += "\\\\";
        continue;
      }
      out += c;
      escaped = true;
      continue;
    }
    if (c === '"') {
      if (!inString) {
        inString = true;
        out += c;
        continue;
      }
      let j = i + 1;
      while (j < json.length && /\s/.test(json[j]))
        j++;
      const next = json[j] ?? "";
      if (next === "" || next === "," || next === ":" || next === "}" || next === "]") {
        inString = false;
        out += c;
      } else
        out += "\\\"";
      continue;
    }
    if (!inString && /[A-Za-z_]/.test(c)) {
      const word = /^[A-Za-z_]+/.exec(json.slice(i))[0];
      if (/^(true|false|null)$/.test(word) || /[\d.]$/.test(out))
        out += word;
      i += word.length - 1;
      continue;
    }
    if (inString && c === `
`)
      out += "\\n";
    else if (inString && c === "\r")
      out += "\\r";
    else if (inString && c === "\t")
      out += "\\t";
    else
      out += c;
  }
  return out;
}
var RESULT_SPEC = () => `Finish the work, then end your final reply with EXACTLY one fenced \`\`\`json block:
{
  "status": "done" | "needs_decision" | "failed" | "delegated" | "waiting",   // delegated = you split the work into followups and want to be woken up to consolidate when they finish; waiting = see below
  "waiting_on": "waiting only: what you wait for and how to check it, e.g. CI run https://github.com/o/r/actions/runs/123 (gh run view 123)",
  "wait_kind": "waiting only: human when it waits on a person (the owner merging, publishing, answering) \u2014 then it wakes only on an event, never on a timer; ci for machines (CI, deploys); event for days-long external events (a stable release, someone else merging) \u2014 wakes when wait_check changes, else once a day or at wait_until",
  "wait_until": "event only, optional: ISO date the event is expected (e.g. the next release day); the latest fallback wake-up",
  "wait_minutes": 15,   // waiting only: latest time to wake you to check again (5-120)
  "wait_check": "waiting only: a quick read-only shell command whose exit code changes when the wait is over, e.g. gh pr checks 123 -R o/r (exits 8 while pending); the daemon runs it every few minutes and wakes you as soon as it changes",
  "summary": "1-3 sentences: what you did / found (links to PRs, commits, files). For needs_decision this is all the owner reads before choosing: say what the PR / change does and what is at stake, the facts they need to choose (not why it needs them, they know)",
  "question": "needs_decision only: one short sentence (under 30 characters) naming what to decide, e.g. Merge gpui-fast #97 now?; name PRs/issues with their full URL in summary and options",
  "options": ["A: <recommended> \u2014 consequence", "B: ... \u2014 consequence"],
  "recommendation": "A",
  "lessons": ["durable lesson for your own memory (optional)"],
  "attachments": ["/abs/path/screenshot.png", "/abs/path/recording.mp4", "/abs/path/report.md"],   // optional: shown to the owner with the message; a long report goes as a .md file the owner opens in the chat, never as "see file"
  "attention": {"reason": "risk" | "milestone" | "blocker", "why": "one sentence"},   // optional, rare: see # Briefing below
  "channels": ["existing-slug", {"name": "New topic", "goal": "what it is for"}],   // see # Channels; [] when none fits
  "followups": [{"title": "...", "body": "...", "agent": "<agent id>", "priority": "normal", "difficulty": "hard if it needs deep engineering/design work", "requires": "a capability tag only when it cannot run elsewhere: os:macos (macOS), ios (iOS simulator), android (Android emulator), os:windows|windows-vm (Windows), bench (benchmarks). Use only these words, and one machine must have all of them; a need without a tag (a real phone) goes in the body; omit otherwise"}]
}
Write summary, question, options in the owner's language (${L("English", "Simplified Chinese")} unless the owner writes otherwise), plain text, no emoji; keep identifiers, links and code as they are.
Only use needs_decision after doing all preparation that does not depend on the answer.
When what you did makes an open card pointless (yours or another agent's: you closed, merged or replaced the PR it asks about), withdraw it so the owner does not answer it for nothing: \`noop withdraw D-0001 "<one-line reason in the owner's language>"\`. It approves nothing and wakes the task that asked.
A verification gap another machine can close (macOS real window, iOS/Android emulator, Windows): add that check as a followup with its \`requires\` tag and a definition of done, and name the open check in one short clause of the summary.
If this task is a followup of a task that is still open (source followup:<id>) and you find a code change is needed, do not open a parallel PR for the same change: check gh pr list --author @me for the parent's open PR, push to that branch or report the needed change in your summary; the parent may already be fixing it (T-13646: Noop #567 and #568 were the same commit from parent and followup).
Never sit idle waiting on something slow (GitHub Actions/CI, a release, a review, a deploy): if the next step needs it, return "waiting" with waiting_on, wait_minutes and wait_check. If the PR's workflow runs are held for "Approve and run" (gh run list shows status waiting / action_required, gh pr checks shows nothing), CI will never start by itself: return wait_kind "human" and say in waiting_on that the owner must approve the run, with the PR link. Once the PR this task exists for is merged, the task is done: never return waiting for extra verification and never add post-merge verification followups (screenshots, device checks, re-measurements of a merged PR); name any unverified part in the summary and return done.
The run ends as soon as your own turn ends with none of your own background tasks left: a sub-agent's background commands do not keep it alive and are killed then (T-14139 lost a whole review this way). Have sub-agents run builds and tests in the foreground and report only once they have the result, and never end a turn "waiting for" a sub-agent's background command without the json block.
Before returning "waiting", do every part of the task that does not depend on the condition (other platforms, docs, tests, screenshots, the next PR): implement and let CI verify rather than wait for a host. Waiting on another PR to merge is not a reason to stop: build on its branch or merge it locally, and note the dependency.
The machine then runs other work and wakes you later with your notes; check the condition first, then continue from where you left off.

# Briefing
The owner reads a short Briefing of conclusions in order. Tasks the owner started and decision cards enter it automatically; do not set "attention" for them. Set "attention" only when the owner must know this result even though nobody asked: "risk" (something is about to break, be lost or cost money), "milestone" (a goal the owner set is reached) or "blocker" (work is stuck on something only the owner can clear). Each agent gets ${FLAGS_PER_DAY} flags per 24 hours, routine tasks may only flag a blocker, and a flag over the allowance arrives as a normal message. The owner can mark a flag "not important", which takes one flag off your next day: flagging ordinary progress wastes the owner's attention and lowers the owner's trust in every flag you raise.`, FOLLOWUP_LIMIT_NOTE = `

# Follow-up limit
This task is at the fleet's follow-up depth limit: followups you return (verification checks included) are not created, and "delegated" has nothing to wait for. Finish the work in this run. Name anything left that needs its own task in the summary instead of returning it as a followup, and never tell anyone a follow-up task was created.`, agentProcs, RESULT_STATUSES;
var init_runner = __esm(() => {
  init_bench();
  init_scope();
  init_tasktmp();
  init_briefing();
  init_core();
  init_gates();
  init_merge();
  init_channels();
  init_mcp_servers();
  init_accounts();
  init_secrets2();
  init_slack();
  init_discord();
  agentProcs = new Map;
  RESULT_STATUSES = new Set(["done", "needs_decision", "failed", "delegated", "waiting"]);
});

// backend/src/telemetry.ts
var init_telemetry = __esm(() => {
  init_core();
});

// backend/src/shell.ts
import { existsSync as existsSync14 } from "fs";
function pickBash(opts = {}) {
  if ((opts.platform ?? process.platform) !== "win32")
    return "bash";
  const env = opts.env ?? process.env;
  const exists = opts.exists ?? existsSync14;
  if (env.NOOP_BASH && exists(env.NOOP_BASH))
    return env.NOOP_BASH;
  const gitRoots = [];
  for (const entry of (opts.path ?? env.PATH ?? env.Path ?? "").split(";")) {
    const dir = entry.trim().replace(/^"|"$/g, "").replace(/[\\/]+$/, "");
    if (!dir || WSL_LAUNCHER_DIR.test(dir.replace(/\//g, "\\")))
      continue;
    const candidate = `${dir}\\bash.exe`;
    if (exists(candidate))
      return candidate;
    const git = dir.match(/^(.*)[\\/]cmd$/i);
    if (git && exists(`${dir}\\git.exe`))
      gitRoots.push(git[1]);
  }
  for (const base of [env.ProgramFiles, env["ProgramFiles(x86)"], env.LOCALAPPDATA && `${env.LOCALAPPDATA}\\Programs`])
    if (base)
      gitRoots.push(`${base}\\Git`);
  for (const root of gitRoots)
    if (exists(`${root}\\bin\\bash.exe`))
      return `${root}\\bin\\bash.exe`;
  return "bash";
}
var WSL_LAUNCHER_DIR, picked, shellBash = () => picked ??= pickBash();
var init_shell = __esm(() => {
  WSL_LAUNCHER_DIR = /\\(windows\\(system32|sysnative)|microsoft\\windowsapps)$/i;
});

// backend/src/medic.ts
import { join as join13 } from "path";
var STATE4, LOGDIR;
var init_medic = __esm(() => {
  init_core();
  init_shell();
  STATE4 = join13(HOME_DIR, "medic.json");
  LOGDIR = join13(HOME_DIR, "medic");
});

// backend/cloud/src/push.ts
var te;
var init_push = __esm(() => {
  te = new TextEncoder;
});
// backend/src/cloud.ts
var init_cloud = __esm(() => {
  init_push();
  init_core();
  init_channels();
  init_briefing();
  init_sync();
  init_telemetry();
  init_webclient();
  init_slack();
  init_discord();
  init_server();
});

// backend/src/adapter.ts
init_runner();

// backend/src/decisions.ts
init_core();
init_notify();
init_server();
init_runner();
import { existsSync as existsSync9, unlinkSync as unlinkSync3, appendFileSync as appendFileSync4, writeFileSync as writeFileSync7 } from "fs";

// backend/src/autonomy.ts
init_core();
init_notify();
import { existsSync as existsSync8, unlinkSync as unlinkSync2 } from "fs";
var level = (cfg, agent) => agent && cfg.autonomy?.agents?.[agent] || cfg.autonomy?.level || "onboarding";
function needsApproval(cfg, source) {
  if (/^owner|^override|^approved|^decision/.test(source))
    return false;
  const l = level(cfg);
  if (l === "autonomous")
    return false;
  if (l === "assisted")
    return /^followup/.test(source) && cfg.autonomy?.assisted_approve_followups === true;
  const rn = source.match(/^routine:(.+)$/)?.[1];
  if (rn && ((cfg.autonomy?.auto_routines ?? []).includes(rn) || (cfg.routine ?? []).some((r) => r.name === rn && r.readonly === true)))
    return false;
  return !/^(?:idle|routine:(?:evolve|evolve-deep|triage-inbound|daily-report|learn))$/.test(source);
}
var QUEUED = ["inbox", "active", "waiting", "blocked"];
var isRoutine = (m, name) => (m.source ?? "").replace(/^approved:/, "") === `routine:${name}`;
var isCheckpointWait = (m) => m.wait_kind === "ci" && (m.waiting_on ?? "").startsWith("checkpoint saved after the work limit");
function routineQueued(name, host) {
  for (const s of QUEUED)
    for (const p of list(P("tasks", s), /^T-.*\.md$/)) {
      const m = readDoc(p).meta;
      if (!isRoutine(m, name) || host && m.host !== host)
        continue;
      if ((s === "waiting" || s === "blocked") && !isCheckpointWait(m))
        continue;
      return m.id;
    }
  return "";
}
function routineParkedOnDecision(name, host) {
  const open = (id) => /^D-\d+$/.test(id) && existsSync8(P("decisions", "open", `${id}.md`));
  for (const p of list(P("tasks", "waiting"), /^T-.*\.md$/)) {
    const m = readDoc(p).meta;
    if (!isRoutine(m, name) || host && m.host !== host)
      continue;
    if ((m.wait_kind ?? "human") !== "human")
      continue;
    const id = (m.waiting_on ?? "").match(/decisions\/open\/(D-\d+)\.md/)?.[1];
    if (id && open(id))
      return m.id;
  }
  for (const p of list(P("tasks", "blocked"), /^T-.*\.md$/)) {
    const m = readDoc(p).meta;
    if (!isRoutine(m, name) || host && m.host !== host)
      continue;
    if (open(m.decision ?? ""))
      return m.id;
  }
  return "";
}
function noteStuckRoutine(cfg, name, id, state) {
  const key = `${name}#stuck`, f = P("tasks", "inbox", `${id}.md`);
  if (state[key] === id || !existsSync8(f))
    return;
  const m = readDoc(f).meta;
  const mins = Math.floor((Date.now() - Date.parse(m.parked ?? "")) / 60000);
  if (!(mins >= 30))
    return;
  state[key] = id;
  notify(`\u4F8B\u884C\u4EFB\u52A1 ${name} \u5DF2\u7ECF ${mins} \u5206\u949F\u6CA1\u6709\u65B0\u7684\u4E00\u8F6E\uFF1A\u4E0A\u4E00\u6B21\u7684 ${id} \u5728\u7B49\u4E00\u53F0\u6EE1\u8DB3 ${m.requires} \u7684\u5728\u7EBF\u4E3B\u673A\uFF0C\u4E4B\u540E\u6BCF\u8F6E\u90FD\u88AB\u8DF3\u8FC7\u3002`, cfg, { kind: "notice", ref: id });
}
function retireUnrunnableProposed(name, missing) {
  const out = [];
  for (const p of list(P("tasks", "proposed"), /^T-.*\.md$/)) {
    const { meta, body } = readDoc(p);
    if (!isRoutine(meta, name) || meta.id !== fileId(p))
      continue;
    const pin = meta.host && meta.host !== "any" ? `host:${meta.host}` : "";
    const why = missing([...(meta.requires ?? "").split(","), pin].map((s) => s.trim()).filter(Boolean));
    if (!why)
      continue;
    writeDoc(P("tasks", "rejected", `${meta.id}.md`), { ...meta, approval: "superseded:unrunnable" }, body + `

## Note
no known host has ${why}
`);
    unlinkSync2(p);
    out.push({ id: meta.id, why });
  }
  return out;
}
function supersedeProposed(name, newId, host) {
  const out = [];
  for (const p of list(P("tasks", "proposed"), /^T-.*\.md$/)) {
    const { meta, body } = readDoc(p);
    if (meta.id === newId || !isRoutine(meta, name) || host && meta.host !== host)
      continue;
    writeDoc(P("tasks", "rejected", `${meta.id}.md`), { ...meta, approval: `superseded:${newId}` }, body + `

## Note
superseded by ${newId}
`);
    unlinkSync2(p);
    out.push(meta.id);
  }
  return out;
}
function retireParkedCopy(path, newerId) {
  const { meta, body } = readDoc(path);
  writeDoc(P("tasks", "rejected", `${meta.id}.md`), { ...meta, status: undefined, wake_at: undefined, approval: `superseded:${newerId}` }, body + `

## Note
superseded by ${newerId}, which waits on the same ${meta.waiting_on}
`);
  unlinkSync2(path);
}
function retireUnrunnableCopy(id, missing) {
  const f = P("tasks", "inbox", `${id}.md`);
  if (!existsSync8(f))
    return "";
  const { meta, body } = readDoc(f);
  const pin = meta.host && meta.host !== "any" ? `host:${meta.host}` : "";
  const why = missing([...(meta.requires ?? "").split(","), pin].map((s) => s.trim()).filter(Boolean));
  if (!why)
    return "";
  writeDoc(P("tasks", "rejected", `${id}.md`), { ...meta, approval: "superseded:unrunnable" }, body + `

## Note
no known host has ${why}
`);
  unlinkSync2(f);
  return why;
}

// backend/src/waits.ts
init_core();
var EVENT_FALLBACK_MIN = 24 * 60;

// backend/src/decisions.ts
function supersedeOlderMenus(newTaskId, keep) {
  for (const p of list(P("decisions", "open"))) {
    const { meta, body } = readDoc(p);
    if (meta.kind !== "menu" || meta.id === keep)
      continue;
    writeDoc(P("decisions", "closed", `${meta.id}.md`), { ...meta, answer: "superseded (refreshed)", answered_by: "system", answered: now(), superseded_by: keep }, `${body}
## Answer (system)
superseded (refreshed): replaced by ${keep}, the menu ${newTaskId} raises; its options are stale.
`);
    unlinkSync3(p);
    for (const old of cardTasks(meta)) {
      const t = P("tasks", "blocked", `${old}.md`);
      if (old === newTaskId || !existsSync9(t))
        continue;
      const { meta: tm, body: tb } = readDoc(t);
      writeDoc(P("tasks", "rejected", `${old}.md`), { ...tm, approval: `superseded:${newTaskId}`, claimed_by: undefined }, `${tb}

## Note
superseded by ${newTaskId}: a newer next-steps menu replaced this one.
`);
      unlinkSync3(t);
    }
  }
}
var questionKey = (s) => (s ?? "").replace(/\s+/g, "").replace(/[?\uFF1F!\uFF01\u3002.]+$/, "");
var taskSource = (task) => {
  if (!task)
    return "";
  for (const state of ["inbox", "active", "waiting", "blocked", "proposed", "done", "rejected"]) {
    const p = P("tasks", state, `${task}.md`);
    if (existsSync9(p))
      return readDoc(p).meta.source ?? "";
  }
  return "";
};
function openDecision(task, res, host) {
  const opts = res.options?.length ? res.options : ["A: approve", "B: reject"];
  const open = list(P("decisions", "open")).map((p) => readDoc(p).meta);
  const prior = open.find((m) => m.task && m.task === task.id) ?? (task.kind || !(task.source ?? "").startsWith("routine:") ? undefined : open.find((m) => !m.kind && m.agent === task.agent && questionKey(m.question) !== "" && questionKey(m.question) === questionKey(res.question) && (m.source || taskSource(m.task)) === task.source));
  const id = prior?.id ?? nextId("D", P("decisions"));
  if (task.kind === "menu")
    supersedeOlderMenus(task.id, id);
  const tasks = prior ? [...new Set([...cardTasks(prior), task.id])] : [];
  writeDoc(P("decisions", "open", `${id}.md`), {
    id,
    task: task.id,
    tasks: tasks.length > 1 ? tasks.join(",") : undefined,
    agent: task.agent,
    host,
    created: prior?.created ?? now(),
    source: task.source,
    question: res.question ?? "",
    recommendation: res.recommendation ?? "",
    options: opts.join(" | "),
    attachments: (res.attachments ?? []).join(" | ") || undefined,
    kind: task.kind === "menu" ? "menu" : undefined
  }, `## Context
${res.summary}

## Options
${opts.map((o) => `- ${o}`).join(`
`)}
`);
  return id;
}
function choice(s) {
  const t = (s ?? "").trim();
  const m = t.match(/^([A-Za-z]|\d+(?:\s*[,\uFF0C]\s*\d+)*)(?=$|[\s:\uFF1A.)\u3001,\uFF0C])/);
  return m ? m[1].replace(/\s/g, "").replace(/\uFF0C/g, ",").toUpperCase() : t.toLowerCase();
}
function learn(meta, answer, by) {
  if (!/^owner/.test(by))
    return {};
  const extra = {};
  if (meta.shadow_verdict && meta.shadow_answer)
    extra.shadow_agree = choice(meta.shadow_answer) === choice(answer) ? "yes" : "no";
  if (meta.recommendation && meta.kind !== "proposals" && choice(meta.recommendation) !== choice(answer)) {
    extra.overrode_recommendation = "yes";
    const f = P("memory", "lessons.md");
    if (!existsSync9(f))
      writeFileSync7(f, `# Lessons learned (auto-appended by agents)

`);
    appendFileSync4(f, `- ${today()} ${meta.id} [${meta.agent}] Q\u300C${meta.question}\u300D: agent recommended\u300C${meta.recommendation}\u300D, owner chose **${answer}**` + `${meta.shadow_answer ? ` (judge would have said\u300C${meta.shadow_answer}\u300D)` : ""}
`);
  }
  return extra;
}
function chosenOptions(options, answer) {
  const opts = (options ?? "").split(" | ").filter(Boolean);
  const picks = choice(answer).split(",").filter(Boolean);
  const lines = picks.map((p) => opts.find((o) => choice(o) === p)).filter((o) => !!o);
  if (!lines.length)
    return "";
  return `Chosen option (act on this text, not on the letter or the question's wording; re-read it before any ` + `approve, request-changes, merge, close or publish):
${lines.map((l) => `> ${l}`).join(`
`)}
`;
}
var cardTasks = (meta) => (meta.tasks || meta.task || "").split(",").filter(Boolean);
function duplicateSupervisorWaits(card) {
  const duplicates = new Map;
  if (!card.supervisor_cause || !card.tasks)
    return duplicates;
  const groups = new Map;
  for (const id of new Set(cardTasks(card))) {
    const path = P("tasks", "blocked", `${id}.md`);
    let doc;
    try {
      doc = readDoc(path);
    } catch (error) {
      if (error.code === "ENOENT")
        continue;
      throw error;
    }
    const { meta, body } = doc;
    if (meta.decision !== card.id || !meta.source?.startsWith("routine:") || meta.wait_kind !== "human" || !meta.waiting_on || meta.origin || meta.parent || meta.children || meta.kind || meta.approval || meta.resumes || meta.gate_override || !meta.finished || !meta.claimed_by || !meta.cli_used)
      continue;
    const runHeader = `

## Run ${meta.finished} \xB7 ${meta.claimed_by} \xB7 ${meta.cli_used}
**waiting** \u2014 `;
    const runStart = body.lastIndexOf(runHeader);
    if (runStart < 0)
      continue;
    const key = JSON.stringify([
      meta.source,
      meta.agent,
      meta.host,
      meta.claimed_by,
      meta.requires || "",
      meta.prefer,
      meta.cli,
      meta.repo,
      meta.waiting_on,
      meta.wait_check,
      meta.wait_check_base,
      body.slice(0, runStart).trim()
    ]);
    const group = groups.get(key) ?? [];
    group.push({ id, created: meta.created ?? "" });
    groups.set(key, group);
  }
  for (const group of groups.values()) {
    if (group.length < 2)
      continue;
    const keep = group.find(({ id }) => id === card.task) ?? group.sort((a, b) => b.created.localeCompare(a.created) || b.id.localeCompare(a.id))[0];
    for (const task of group)
      if (task !== keep)
        duplicates.set(task.id, keep.id);
  }
  return duplicates;
}
function retireDuplicateWait(path, keep) {
  if (!keep)
    return false;
  try {
    retireParkedCopy(path, keep);
    return true;
  } catch {
    return false;
  }
}
function closeDecision(id, answer, by, note = "") {
  const src = P("decisions", "open", `${id}.md`);
  if (!existsSync9(src))
    return false;
  const { meta, body } = readDoc(src);
  const duplicates = duplicateSupervisorWaits(meta);
  writeDoc(P("decisions", "closed", `${id}.md`), { ...meta, answer, answered_by: by, answered: now(), ...learn(meta, answer, by) }, `${body}
## Answer (${by})
${answer}
${note}`);
  unlinkSync3(src);
  for (const task of cardTasks(meta)) {
    const t = P("tasks", "blocked", `${task}.md`);
    if (existsSync9(t)) {
      if (retireDuplicateWait(t, duplicates.get(task)))
        continue;
      const { meta: tm, body: tb } = readDoc(t);
      const gated = /^owner/.test(by) && !meta.supervisor_cause;
      writeDoc(P("tasks", "inbox", `${task}.md`), { ...tm, claimed_by: undefined, status: undefined, resumes: id, gate_override: gated ? id : undefined }, `${tb}

## Decision ${id} (${by})
Q: ${meta.question}
A: **${answer}**
${chosenOptions(meta.options, answer)}Continue the task accordingly.
`);
      unlinkSync3(t);
    }
  }
  return true;
}

// backend/src/adapter.ts
init_core();

// backend/src/scheduler.ts
init_telemetry();

// backend/src/guest.ts
init_budget();

// backend/src/scheduler.ts
import { existsSync as existsSync15, readFileSync as readFileSync12, unlinkSync as unlinkSync5, writeFileSync as writeFileSync12, mkdirSync as mkdirSync11 } from "fs";
init_core();
init_notify();
init_briefing();
init_scope();
init_tasktmp();
init_runner();

// backend/src/rules.ts
init_core();
import { join as join10 } from "path";
var RULES_FILE = join10(HOME_DIR, "rules.md");
var COOLDOWN = 24 * 3600000;

// backend/src/scheduler.ts
init_bench();

// backend/src/resources.ts
import { existsSync as existsSync10, lstatSync, mkdirSync as mkdirSync7, readFileSync as readFileSync8, readdirSync as readdirSync5, renameSync as renameSync2, rmSync as rmSync5, statSync as statSync5, statfsSync, writeFileSync as writeFileSync8 } from "fs";
import { availableParallelism, cpus, freemem, homedir as homedir4, loadavg, tmpdir, totalmem } from "os";
init_core();
init_simulator();
function procStatTicks() {
  if (process.platform !== "linux")
    return null;
  try {
    const f = readFileSync8("/proc/stat", "utf8").split(`
`, 1)[0].trim().split(/\s+/).slice(1, 8).map(Number);
    if (f.length < 4 || f.some(Number.isNaN))
      return null;
    return { idle: f[3] + (f[4] ?? 0), total: f.reduce((a, b) => a + b, 0) };
  } catch {
    return null;
  }
}
var snapCpu = () => procStatTicks() ?? cpus().reduce((a, c) => {
  a.idle += c.times.idle;
  a.total += c.times.user + c.times.nice + c.times.sys + c.times.idle + c.times.irq;
  return a;
}, { idle: 0, total: 0 });
var cpuPrev = { at: Date.now(), ...snapCpu() };
var SKIP_TREE = new Set(["node_modules", "target", ".git", "dist", "build"]);

// backend/src/setup.ts
init_core();
init_machine();
import { cpSync, existsSync as existsSync11, mkdirSync as mkdirSync8, readFileSync as readFileSync9, readdirSync as readdirSync6, unlinkSync as unlinkSync4, writeFileSync as writeFileSync9 } from "fs";
import { homedir as homedir5 } from "os";
import { join as join11, win32 } from "path";
var SERVICE = existsSync11(join11(homedir5(), ".config/systemd/user/agent-hub.service")) || existsSync11(join11(homedir5(), "Library/LaunchAgents/com.agent-hub.daemon.plist")) ? "agent-hub" : "noop";
// backend/src/metrics.ts
init_core();

// backend/src/usage-report.ts
init_core();
import { existsSync as existsSync12, mkdirSync as mkdirSync9, readFileSync as readFileSync10, writeFileSync as writeFileSync10 } from "fs";
var FOLDERS = ["done", "failed", "blocked", "rejected", "waiting", "active", "inbox", "proposed"];
var FINISHED = new Set(["done", "failed", "blocked"]);
var PR = /https:\/\/github\.com\/([\w.-]+\/[\w.-]+)\/pull\/(\d+)/g;
var empty = () => ({
  created: 0,
  finished: 0,
  done: 0,
  failed: 0,
  blocked: 0,
  hours: 0,
  fromOwner: 0,
  fromRoutines: 0,
  agents: {},
  hosts: {},
  models: {},
  channels: {},
  prs: new Set,
  decisions: 0,
  byOwner: 0,
  byJudge: 0,
  quotaHits: 0
});
var bump = (o, k) => {
  if (k)
    o[k] = (o[k] ?? 0) + 1;
};
function usageWindow(from, to) {
  const w = empty();
  const inside = (t) => {
    const n = Date.parse(t ?? "");
    return n >= from && n < to;
  };
  for (const folder of FOLDERS)
    for (const p of list(P("tasks", folder), /^T-.*\.md$/)) {
      const { meta: m, body } = readDoc(p);
      if (inside(m.created)) {
        w.created++;
        if (/^owner/.test(m.source ?? ""))
          w.fromOwner++;
        else if (/^routine:/.test(m.source ?? ""))
          w.fromRoutines++;
      }
      if (!FINISHED.has(folder) || !inside(m.finished))
        continue;
      w.finished++;
      w[folder]++;
      if (m.started && m.finished)
        w.hours += Math.max(0, Date.parse(m.finished) - Date.parse(m.started)) / 3600000;
      bump(w.agents, m.agent || "lead");
      bump(w.hosts, m.claimed_by);
      bump(w.models, m.model || m.cli_used);
      for (const c of (m.channels ?? "").split(",").map((s) => s.trim()).filter(Boolean))
        bump(w.channels, c);
      for (const x of body.matchAll(PR))
        w.prs.add(`${x[1]}#${x[2]}`);
    }
  for (const p of list(P("decisions", "closed"))) {
    const m = readDoc(p).meta;
    if (!inside(m.answered))
      continue;
    w.decisions++;
    if (/^owner/.test(m.answered_by ?? ""))
      w.byOwner++;
    else if (/^judge/.test(m.answered_by ?? ""))
      w.byJudge++;
  }
  for (let t = from;t < to; t += 86400000) {
    const f = P("journal", `${new Date(t).toLocaleDateString("sv-SE")}.md`);
    if (existsSync12(f))
      w.quotaHits += (readFileSync10(f, "utf8").match(/hit usage limit/g) ?? []).length;
  }
  return w;
}
var delta = (now, before) => {
  if (!before)
    return now ? "new" : "\u2013";
  const d = Math.round((now - before) / before * 100);
  return d === 0 ? "\xB10%" : `${d > 0 ? "+" : ""}${d}%`;
};
var top = (o, n = 6) => Object.entries(o).sort((a, b) => b[1] - a[1]).slice(0, n);
var fmt = (n) => Number.isInteger(n) ? String(n) : n.toFixed(1);
function usageReport(end = Date.now()) {
  const week = 7 * 86400000;
  const now = usageWindow(end - week, end), prev = usageWindow(end - 2 * week, end - week);
  const day = (t) => new Date(t).toLocaleDateString("sv-SE");
  const rate = (w) => w.finished ? Math.round(w.done / w.finished * 100) : 0;
  const row = (label, a, b, suffix = "") => `| ${label} | ${fmt(a)}${suffix} | ${fmt(b)}${suffix} | ${delta(a, b)} |`;
  const lines = [
    `# Noop weekly usage \xB7 ${day(end - week)} \u2192 ${day(end - 1)}`,
    "",
    `**${now.done}** tasks done, **${now.prs.size}** pull requests touched, **${fmt(now.hours)} h** of agent time. Success rate ${rate(now)}% (previous week ${rate(prev)}%).`,
    "",
    "| Metric | This week | Previous week | Change |",
    "|---|---|---|---|",
    row("Tasks created", now.created, prev.created),
    row("\xB7 from the owner", now.fromOwner, prev.fromOwner),
    row("\xB7 from routines", now.fromRoutines, prev.fromRoutines),
    row("Tasks finished", now.finished, prev.finished),
    row("\xB7 done", now.done, prev.done),
    row("\xB7 failed", now.failed, prev.failed),
    row("\xB7 blocked", now.blocked, prev.blocked),
    row("Agent time", now.hours, prev.hours, " h"),
    row("Pull requests touched", now.prs.size, prev.prs.size),
    row("Decisions answered", now.decisions, prev.decisions),
    row("\xB7 by the owner", now.byOwner, prev.byOwner),
    row("\xB7 by the judge", now.byJudge, prev.byJudge),
    row("Model quota hits", now.quotaHits, prev.quotaHits)
  ];
  const section = (title, o) => {
    const t = top(o);
    if (t.length)
      lines.push("", `**${title}**: ${t.map(([k, v]) => `${k} ${v}`).join(" \xB7 ")}`);
  };
  section("By agent", now.agents);
  section("By machine", now.hosts);
  section("By model", now.models);
  section("By channel", now.channels);
  return { markdown: lines.join(`
`) + `
`, now, prev, file: `reports/usage/${day(end)}.md` };
}
function writeUsageReport(end = Date.now()) {
  const r = usageReport(end);
  mkdirSync9(P("reports", "usage"), { recursive: true });
  writeFileSync10(P(r.file), r.markdown);
  return r;
}

// backend/src/supervisor.ts
init_core();
var RELEASE_PARKED_MS = 30 * 60000;

// backend/src/sessions.ts
init_core();
init_server();
import { existsSync as existsSync13, mkdirSync as mkdirSync10, readFileSync as readFileSync11, readdirSync as readdirSync7, statSync as statSync6, writeFileSync as writeFileSync11 } from "fs";
import { homedir as homedir6 } from "os";
import { basename as basename5, join as join12 } from "path";
function hubInteractions(since) {
  const out = [];
  for (const e of feed(since, 2000))
    if (e.kind === "owner")
      out.push(`- [${e.ts.slice(0, 16)} hub-chat${e.ref ? " \u21B3" + e.ref : ""}] ${redact(e.text)}`);
  for (const p of list(P("decisions", "closed"))) {
    const m = readDoc(p).meta;
    if (!m.answered || m.answered < since || !/^owner/.test(m.answered_by ?? ""))
      continue;
    const shadow = m.shadow_verdict ? ` \xB7 judge would have: ${m.shadow_verdict} "${m.shadow_answer ?? ""}"` : "";
    const over = m.overridden_judge ? ` \xB7 OVERRODE judge's "${m.overridden_judge}"` : "";
    out.push(`- [${m.answered.slice(0, 16)} hub-decision ${m.id} \xB7 ${m.agent ?? m.kind}] Q: ${redact(m.question ?? "")} \xB7 options: ${redact(m.options ?? m.items ?? "")} \xB7 recommended: ${m.recommendation ?? "-"} \u2192 owner: **${redact(m.answer ?? "")}**${shadow}${over}`);
  }
  for (const p of list(P("tasks", "rejected"), /^T-.*\.md$/)) {
    const m = readDoc(p).meta;
    if ((m.created ?? "") >= since)
      out.push(`- [hub-rejected] owner declined proposed task: ${redact(m.title ?? "")} (${m.agent})`);
  }
  return out.join(`
`);
}
var STATE3 = join12(HOME_DIR, "learn", "state.json");
var OUT = join12(HOME_DIR, "learn");
var SECRET = [
  /\b(sk-(?:ant|proj|live|test)?-?[\w-]{16,})/g,
  /\b(gh[pousr]_[A-Za-z0-9]{20,})/g,
  /\b(xox[abpr]-[\w-]{10,})/g,
  /\b(github_pat_\w{20,})/g,
  /\b(glpat-[\w-]{15,})/g,
  /\b(npm_[A-Za-z0-9]{30,})/g,
  /\b(hf_[A-Za-z0-9]{25,})/g,
  /\b([rs]k_(?:live|test)_\w{10,})/g,
  /\b(AIza[\w-]{30,})/g,
  /\b(AQ\.[\w.-]{20,})/g,
  /\b(ya29\.[\w.-]{20,})/g,
  /\b(GOCSPX-[\w-]{15,})/g,
  /\b((?:AKIA|ASIA)[0-9A-Z]{16})\b/g,
  /\b(eyJ[\w-]{10,}\.[\w-]{10,}\.[\w-]{10,})/g,
  /-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----/g,
  /\bBearer\s+[\w.~+\/-]{16,}=*/g,
  /\b[a-z][a-z0-9+.-]*:\/\/[^\s:\/@]+:[^\s\/@]+@/gi,
  /((?:password|passwd|secret|token|api[_-]?key|access[_-]?key)["']?\s*[:=\uFF1A]\s*)(?:"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|\S+)/gi,
  /\b[0-9a-f]{32,}\b/gi
];
function redact(s) {
  let out = s.replace(/[\w.+-]{2000,}/g, "[REDACTED]");
  out = out.replace(/(\bhttps?:\/\/(?:[\w.-]+|\[[\da-f:.]+\])(?::\d+)?\/login\?)([^\s"'`<>()[\]#*]+)/gi, (_url, endpoint, query) => endpoint + query.replace(/(^|&)(cli=)[^&]+?(?=&|[.,;:!?]{0,3}$)/gi, "$1$2[REDACTED]"));
  for (const re of SECRET)
    out = out.replace(re, (_m, g1) => typeof g1 === "string" && /[:=\uFF1A]\s*$/.test(g1) ? `${g1}[REDACTED]` : "[REDACTED]");
  return out.replace(/[\w.+-]+@[\w-]+\.[\w.]+/g, "[email]");
}
var FLEET_PROMPT = /^You are \*\*[^*]+\*\*, a permanent member|You are the owner's JUDGE|^\[SYSTEM NOTIFICATION|^You place tasks for an AI agent fleet|^You are the Noop MEDIC/;
var INJECTED = /^(<environment_context>|<user_instructions>|# AGENTS\.md|<permissions instructions>|<local-command|<command-name>|<command-message>|<task-notification>|<bash-|<agent-message|Caveat:|\[Request interrupted|This session is being continued|<artifact-content-authored-by-others|<turn_aborted>|<external_codex_apps_open_page|The following is the Codex agent history)/;
function clean(text) {
  return text.replace(/<system-reminder>[\s\S]*?<\/system-reminder>/g, "").replace(/<in-app-browser-context[\s\S]*?<\/in-app-browser-context>/g, "").replace(/<pasted_content[\s\S]*?<\/pasted_content[^>]*>/g, "[pasted]").replace(/^\s*# Files mentioned by the user:[\s\S]*?^## My request[^\n]*\n/m, "").replace(/```[\s\S]{600,}?```/g, "[long code block]").trim();
}
function ownerText(raw) {
  if (!raw || FLEET_PROMPT.test(raw) || INJECTED.test(raw.trim()))
    return null;
  const t = redact(clean(raw));
  if (t.length < 4 || /^\[pasted\]$/.test(t) || /^\[Image #\d+\]$/.test(t))
    return null;
  return t.length > 1500 ? t.slice(0, 1500) + " \u2026" : t;
}
function readClaude(file, project) {
  const out = [];
  let lastAssistant = "";
  let fleet = false;
  for (const line of readFileSync11(file, "utf8").split(`
`)) {
    if (!line)
      continue;
    let l;
    try {
      l = JSON.parse(line);
    } catch {
      continue;
    }
    if (l.type === "assistant") {
      const c = l.message?.content;
      const txt = Array.isArray(c) ? c.filter((x) => x.type === "text").map((x) => x.text).join(" ") : String(c ?? "");
      if (txt)
        lastAssistant = txt;
      continue;
    }
    if (l.type !== "user" || l.isMeta || l.isSidechain)
      continue;
    const c = l.message?.content;
    const raw = typeof c === "string" ? c : Array.isArray(c) ? c.filter((x) => x.type === "text").map((x) => x.text).join(`
`) : "";
    if (FLEET_PROMPT.test(raw)) {
      fleet = true;
      break;
    }
    const t = ownerText(raw);
    if (t)
      out.push({ ts: l.timestamp ?? "", project, tool: "claude", text: t, prev: redact(lastAssistant).slice(-400) });
  }
  return fleet ? [] : out;
}
function readCodex(file) {
  const out = [];
  let project = "codex", lastAssistant = "";
  for (const line of readFileSync11(file, "utf8").split(`
`)) {
    if (!line)
      continue;
    let l;
    try {
      l = JSON.parse(line);
    } catch {
      continue;
    }
    const p = l.payload ?? {};
    if (l.type === "session_meta" && p.cwd)
      project = basename5(p.cwd);
    if (l.type === "turn_context" && p.cwd)
      project = basename5(p.cwd);
    if (l.type !== "response_item" || p.type !== "message")
      continue;
    const txt = (p.content ?? []).map((x) => x.text ?? "").join(`
`);
    if (p.role === "assistant") {
      lastAssistant = txt;
      continue;
    }
    if (p.role !== "user")
      continue;
    if (FLEET_PROMPT.test(txt))
      return [];
    const t = ownerText(txt);
    if (t)
      out.push({ ts: l.timestamp ?? "", project, tool: "codex", text: t, prev: redact(lastAssistant).slice(-400) });
  }
  return out;
}
function walk(dir, re, acc = []) {
  if (!existsSync13(dir))
    return acc;
  for (const e of readdirSync7(dir, { withFileTypes: true })) {
    const p = join12(dir, e.name);
    if (e.isDirectory())
      walk(p, re, acc);
    else if (re.test(e.name))
      acc.push(p);
  }
  return acc;
}
function collect(cfg, opts = {}) {
  mkdirSync10(OUT, { recursive: true });
  const state = !opts.full && existsSync13(STATE3) ? JSON.parse(readFileSync11(STATE3, "utf8")) : {};
  const roots = cfg.learn ?? {};
  const claudeDir = (roots.claude_dir ?? join12(homedir6(), ".claude", "projects")).replace(/^~/, homedir6());
  const codexDir = (roots.codex_dir ?? join12(homedir6(), ".codex", "sessions")).replace(/^~/, homedir6());
  const files = [...walk(claudeDir, /\.jsonl$/).map((f) => ["claude", f]), ...walk(codexDir, /\.jsonl$/).map((f) => ["codex", f])];
  const turns = [];
  let sessions = 0;
  for (const [tool, f] of files) {
    const m = statSync6(f).mtimeMs;
    const seen = typeof state[f] === "number" ? state[f] : 0;
    if (seen >= m)
      continue;
    if (Date.now() - m < 10 * 60000)
      continue;
    const project = tool === "claude" ? basename5(join12(f, "..")).replace(/^-(home|Users)-[^-]+-/, "").replace(/^work-/, "").replace(/--claude-worktrees-.*$/, "") : "";
    const t = (tool === "claude" ? readClaude(f, project) : readCodex(f)).filter((x) => !seen || Date.parse(x.ts) > seen);
    state[f] = m;
    if (t.length) {
      sessions++;
      turns.push(...t);
    }
  }
  const hubSince = opts.full ? "" : state.__hub_since ?? "";
  const hub = existsSync13(P("decisions")) ? hubInteractions(hubSince) : "";
  state.__hub_since = new Date().toISOString();
  writeFileSync11(STATE3, JSON.stringify(state));
  if (!turns.length && !hub)
    return { file: null, turns: 0, sessions };
  turns.sort((a, b) => a.ts.localeCompare(b.ts));
  const max = opts.maxChars ?? cfg.learn?.max_digest_chars ?? 400000;
  const byProject = new Map;
  for (const t of turns)
    byProject.set(t.project, [...byProject.get(t.project) ?? [], t]);
  let body = "";
  for (const [proj, ts] of byProject) {
    body += `

## ${proj}
`;
    for (const t of ts) {
      const ctx = t.prev ? `  \u21B3 (after AI said: ${t.prev.replace(/\s+/g, " ").slice(0, 220)})
` : "";
      body += `
- [${t.ts.slice(0, 16)} ${t.tool}] ${t.text.replace(/\n/g, `
  `)}
${ctx}`;
    }
  }
  if (body.length > max)
    body = body.slice(-max);
  const file = join12(OUT, `digest-${new Date().toISOString().slice(0, 16).replace(/[:T]/g, "-")}.md`);
  const hubPart = hub ? `

## Noop (decisions & chat \u2014 how the owner judges the fleet's questions)
${hub}
` : "";
  writeFileSync11(file, `# Owner's own words from ${sessions} sessions (${turns.length} turns, redacted)
${hubPart}${body}
`, { mode: 384 });
  return { file, turns: turns.length, sessions };
}
var LEARN_PROMPT = (digest) => `Learn the CEO. Read the redacted digest of the owner's own messages to AI coding agents at:
${digest}
(local to this machine; never copy raw text or the file into the hub repo, never quote anything that looks like a secret or a private person's data).

Distill durable, actionable knowledge \u2014 how the owner works, judges and decides \u2014 and update the hub's memory:
1. memory/taste.md \u2014 the owner's taste as concrete rules with an example each: UI/UX/visual ("too slow, not delightful"), code
   ("delete this path", naming, API shape), product calls, quality bar, what they reject and why, phrases they use when unhappy.
2. memory/principles.md \u2014 decision principles (what they approve/decline, trade-offs they repeatedly pick, risk appetite, when they
   want to be asked vs. not). Each entry: the rule, evidence count, latest date, source "session:<project>/<date>".
3. memory/focus.md \u2014 only if the digest clearly shows a shift in what they work on now (dated).
4. memory/projects.md / memory/release-cadence.md / memory/owner.md \u2014 correct facts (repos, cadences, tools, people roles) the digest reveals.
5. agents/<id>/memory.md \u2014 role-specific lessons (e.g. reviewer: what the owner checks in PRs; maintainer: build/test habits).

6. From the Noop section: for each agent/decision category, how often did the owner pick the recommendation, override the
   judge, or reject proposals? Record per-category rules in memory/principles.md so the judge can decide them next time, and note in
   your summary which agents look ready for more autonomy (the architect proposes graduation; you never change config).

Rules: merge with existing entries (strengthen counts/dates) instead of appending duplicates; keep each file < 200 lines; date everything;
prefer patterns seen \u2265 2 times; mark single-observation items "(weak)". Owner's corrections of AI ("\u4E0D\u5BF9", "\u4E0D\u8981", "revert", "\u592A\u6162") are the
most valuable signal \u2014 capture what was wrong and what they wanted instead. Summary: top 5 new or strengthened insights.`;

// backend/src/scheduler.ts
init_medic();
init_github();
init_merge();
init_secrets2();

// backend/src/visual.ts
init_core();
import { join as join14 } from "path";
var BASE = join14(HOME_DIR, "visual");

// backend/src/scheduler.ts
init_server();
init_brain();
init_tools();
init_cloud();
init_sync();
init_core();
init_accounts();
init_channels();
init_shell();
init_simulator();
init_slack();
init_discord();
init_core();
var STATE5 = P("logs", "routine-state.json");
var CLOCK_WARN_MS = 5 * 60000;
function intervalMinutes(every) {
  const s = every.trim();
  if (s === "hourly")
    return 60;
  const m = s.match(/^(\d+)(m|h|d)$/);
  return m ? parseInt(m[1]) * { m: 1, h: 60, d: 1440 }[m[2]] : undefined;
}
function validEvery(every) {
  if (!every)
    return false;
  if (intervalMinutes(every) !== undefined)
    return true;
  const parts = every.trim().split(/\s+/);
  const clock = /^([01]?\d|2[0-3]):[0-5]\d$/.test(parts.at(-1));
  if (parts.length === 2)
    return clock && (parts[0] === "daily" || parts[0] === "weekdays");
  if (parts.length === 3)
    return clock && parts[0] === "weekly" && /^(SUN|MON|TUE|WED|THU|FRI|SAT)/i.test(parts[1]);
  return false;
}
function due(every, last, t = new Date) {
  const parts = every.trim().split(/\s+/);
  const lastT = last ? new Date(last) : null;
  const mins = intervalMinutes(every);
  if (mins !== undefined)
    return !lastT || +t - +lastT >= mins * 60000;
  if (!validEvery(every))
    return false;
  const [h, m] = parts.at(-1).split(":").map(Number);
  let target = new Date(t);
  target.setHours(h, m, 0, 0);
  if (t < target)
    target = new Date(+target - 24 * 60 * 60000);
  const onSchedule = (d) => {
    if (parts[0] === "weekdays")
      return d.getDay() !== 0 && d.getDay() !== 6;
    if (parts[0] === "weekly")
      return ["SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"][d.getDay()] === parts[1].toUpperCase().slice(0, 3);
    return true;
  };
  for (let i = 0;i < 7 && !onSchedule(target); i++)
    target = new Date(+target - 24 * 60 * 60000);
  if (!lastT)
    return +t - +target < 60 * 60000;
  return lastT < target;
}
function signalChanged(r, state) {
  const key = `${r.name}#signal`;
  const res = Bun.spawnSync([shellBash(), "-c", r.signal], { cwd: existsSync15(ROOT) ? ROOT : undefined, stdout: "pipe", stderr: "pipe", timeout: 60000 });
  if (res.exitCode !== 0)
    return true;
  const hash = new Bun.CryptoHasher("sha1").update(res.stdout).digest("hex");
  if (state[key] === hash)
    return false;
  state[key] = hash;
  return true;
}
function runRoutines(cfg, host, primary) {
  const state = existsSync15(STATE5) ? JSON.parse(readFileSync12(STATE5, "utf8")) : {};
  maybeProposeNext(cfg, host, state);
  for (const r of cfg.routine ?? []) {
    if (r.enabled === false)
      continue;
    const owner = r.scheduler ?? (r.kind === "learn" ? "each" : "primary");
    if (owner === "primary" ? !primary : owner !== "each" && owner !== host)
      continue;
    if (!validEvery(r.every)) {
      const key = `${r.name}#invalid`;
      if (state[key] !== r.every) {
        state[key] = r.every;
        journal(host, `\u26A0\uFE0F routine \`${r.name}\` has an unknown schedule "${r.every}" and will not run; use 15m, 2h, 1d, hourly, daily HH:MM, weekdays HH:MM or weekly MON HH:MM`);
      }
      continue;
    }
    delete state[`${r.name}#invalid`];
    if (!due(r.every, state[r.name]))
      continue;
    if (r.kind === "learn") {
      state[r.name] = new Date().toISOString();
      const d = collect(cfg);
      if (!d.file) {
        journal(host, `\uD83D\uDCDA learn: no new sessions`);
        continue;
      }
      const id = newTask(`learn the CEO \xB7 ${host} \xB7 ${d.sessions} sessions`, LEARN_PROMPT(d.file), { agent: "apprentice", host, source: `routine:learn`, priority: "normal" });
      journal(host, `\uD83D\uDCDA learn: ${d.turns} owner turns from ${d.sessions} sessions \u2192 ${id}`);
      continue;
    }
    if (r.kind === "usage-report") {
      state[r.name] = new Date().toISOString();
      try {
        const rep = writeUsageReport();
        appendEvent({ from: "hub", kind: "notice", text: rep.markdown });
        journal(host, `\uD83D\uDCCA usage report \u2192 ${rep.file}`);
      } catch (e) {
        journal(host, `\uD83D\uDCCA usage report failed: ${e.message}`);
      }
      continue;
    }
    const pin = owner === "each" || r.only_if === "discord" ? host : undefined;
    let queued = routineQueued(r.name, pin);
    const gone = queued && retireUnrunnableCopy(queued, (reqs) => unrunnableReason(reqs, [hostCaps(cfg), ...knownHostCaps()]));
    if (gone) {
      journal(host, `\u23F0 routine \`${r.name}\`: retired ${queued}, no known host has ${gone}`);
      queued = "";
    }
    if (queued) {
      state[r.name] = new Date().toISOString();
      journal(host, `\u23F0 routine \`${r.name}\` skipped: ${queued} still queued/running`);
      noteStuckRoutine(cfg, r.name, queued, state);
      continue;
    }
    const parked = r.skip_while_decision_open ? routineParkedOnDecision(r.name, pin) : "";
    if (parked) {
      state[r.name] = new Date().toISOString();
      const key = `${r.name}#parked`;
      if (state[key] !== parked) {
        state[key] = parked;
        journal(host, `\u23F0 routine \`${r.name}\` skipped: ${parked} waits on the owner's answer`);
      }
      continue;
    }
    const fit = unrunnableReason([r.requires ?? "", pin ? `host:${pin}` : ""].join(",").split(",").map((s) => s.trim()).filter(Boolean), [hostCaps(cfg), ...knownHostCaps()]);
    if (fit) {
      const dead = retireUnrunnableProposed(r.name, (reqs) => unrunnableReason(reqs, [hostCaps(cfg), ...knownHostCaps()]));
      if (dead.length)
        journal(host, `\u23F0 routine \`${r.name}\`: retired ${dead.map((d) => d.id).join(", ")} from proposed, no known host has ${dead[0].why}`);
      state[r.name] = new Date().toISOString();
      const key = `${r.name}#unrunnable`;
      if (state[key] !== fit) {
        state[key] = fit;
        journal(host, `\u23F0 routine \`${r.name}\` skipped: no known host has ${fit}`);
      }
      continue;
    }
    if (r.only_if === "discord" && cfg.discord?.enabled !== true) {
      state[r.name] = new Date().toISOString();
      continue;
    }
    if (r.signal && !signalChanged(r, state)) {
      state[r.name] = new Date().toISOString();
      continue;
    }
    const prompt2 = r.readonly ? `${r.prompt}

Read-only routine: observe and report only. Do not change code, PRs, issues or settings; propose any change as a follow-up.` : r.prompt;
    const id = newTask(`${r.name}${pin ? ` \xB7 ${pin}` : ""} \xB7 ${new Date().toLocaleString("sv-SE").slice(0, 16)}`, prompt2, {
      agent: r.agent,
      cli: r.cli,
      requires: r.requires,
      prefer: r.prefer,
      weight: r.weight,
      repo: r.repo,
      priority: r.priority,
      source: `routine:${r.name}`,
      ...pin ? { host: pin } : {}
    });
    const old = supersedeProposed(r.name, id, pin);
    if (old.length)
      journal(host, `\u23F0 routine \`${r.name}\`: ${id} supersedes ${old.join(", ")}`);
    state[r.name] = new Date().toISOString();
    journal(host, `\u23F0 routine \`${r.name}\` \u2192 ${id} (${r.agent})`);
  }
  mkdirSync11(P("logs"), { recursive: true });
  writeFileSync12(STATE5, JSON.stringify(state, null, 2));
}
var cancelled = new Set;
var UNSERVABLE_MS = 10 * 60000;
var running = 0;
var inflight = new Set;
var GH_HEAVY = new Set(["dispatcher", "reviewer", "ops-watcher", "oss-triage", "release-manager"]);
var runningIds = new Set;
var runStarted = new Map;
var waitChecks = new Map;
var inQuietHours = (cfg) => {
  const q = cfg.idle?.quiet_hours;
  if (!q)
    return false;
  const [a, b] = q.split("-");
  const cur = new Date().toTimeString().slice(0, 5);
  return a < b ? cur >= a && cur < b : cur >= a || cur < b;
};
var raisedDecision = (taskId) => ["open", "closed"].some((dir) => list(P("decisions", dir)).some((p) => readDoc(p).meta.task === taskId));
var ownerAsked = (m) => m.origin === "owner" || /^owner/.test(m.source ?? "");
function maybeProposeNext(cfg, host, state) {
  if (cfg.idle?.enabled === false || inQuietHours(cfg))
    return;
  const queued = ["inbox", "active"].flatMap((f) => list(P("tasks", f), /^T-.*\.md$/)).map((p) => readDoc(p).meta).filter((m) => !m.parked);
  if (queued.length || running > 0) {
    delete state.idle_since;
    if (queued.some(ownerAsked))
      delete state.idle_empty;
    return;
  }
  state.idle_since ??= new Date().toISOString();
  const idleMin = (Date.now() - Date.parse(state.idle_since)) / 60000;
  if (idleMin < (cfg.idle?.after_minutes ?? 20))
    return;
  const maxOpen = cfg.idle?.max_open_cards ?? 0;
  if (maxOpen > 0 && list(P("decisions", "open"), /^[DP]-.*\.md$/).length >= maxOpen)
    return;
  const pendingMenu = list(P("decisions", "open")).map((p) => readDoc(p).meta).filter((m) => m.kind === "menu").sort((a, b) => Date.parse(b.created) - Date.parse(a.created))[0];
  const cooldown = (cfg.idle?.cooldown_minutes ?? 180) * 60000;
  if (pendingMenu && Date.now() - Date.parse(pendingMenu.created) < cooldown)
    return;
  const sinceLast = state.last_menu ? Date.now() - Date.parse(state.last_menu) : Infinity;
  if (sinceLast < 900000)
    return;
  const empty = !!state.last_idle_task && !raisedDecision(state.last_idle_task);
  const streak = Number(state.idle_empty ?? 0) || 0;
  const day = 86400000;
  if (empty && sinceLast < Math.min(cooldown * 2 ** streak, Math.max(cooldown, day)))
    return;
  if (cfg.idle?.mode === "explore") {
    const agent = cfg.idle?.agent ?? "planner";
    const id = newTask("Plan and dispatch self-driven work (fleet idle)", `The fleet has been idle for ${Math.round(idleMin)} minutes.
Follow your profile: read memory/okr.md, memory/focus.md and the open work of each channel, pick the 1-4 highest-value items
that need no owner decision, and return them as followups (each with goal, acceptance criteria and evidence to bring back).
Do not send a menu. If nothing qualifies, return done with one line saying why.`, { agent, priority: "normal", source: "idle", extra: { kind: "explore" } });
    state.last_menu = new Date().toISOString();
    state.last_idle_task = id;
    state.idle_empty = "0";
    journal(host, `\uD83D\uDCA4 fleet idle ${Math.round(idleMin)}m \u2192 ${id} ${agent} planning self-driven work`);
    return;
  }
  const id = newTask("Propose next actions (fleet idle)", `The fleet has been idle for ${Math.round(idleMin)} minutes.
Build the owner's next-action menu per your profile. Return needs_decision only for candidates with new evidence or a prepared result that changes the owner's decision. If none qualify, return done with a brief no-change summary and no question, options, or followups; leave pending decisions unanswered.${pendingMenu ? `
An earlier menu ${pendingMenu.id} is still unanswered \u2014 assess what changed before offering a refresh.` : ""}`, { agent: "chief-of-staff", priority: "high", source: "idle", extra: { kind: "menu" } });
  state.last_menu = new Date().toISOString();
  state.last_idle_task = id;
  state.idle_empty = String(empty ? streak + 1 : 0);
  journal(host, `\uD83D\uDCA4 fleet idle ${Math.round(idleMin)}m \u2192 ${id} chief-of-staff drafting a next-steps menu`);
}
var colorOn = () => !!process.stdout.isTTY && !process.env.NO_COLOR;
var paint = (code) => (s) => colorOn() ? `\x1B[${code}m${s}\x1B[0m` : String(s);
var C = { bold: paint("1"), dim: paint("2"), red: paint("31"), green: paint("32"), yellow: paint("33"), cyan: paint("36") };

// backend/src/adapter.ts
init_server();
import { existsSync as existsSync16, renameSync as renameSync3, readFileSync as readFileSync13, writeFileSync as writeFileSync13, rmSync as rmSync6, mkdirSync as mkdirSync12 } from "fs";
import { basename as basename6 } from "path";
var input = await Bun.stdin.json();
var cfg = loadConfig();
var host = hostName(cfg);
function appendRule({ name, every, prompt: prompt2, cli, model, workspaceID }) {
  const path = P("config.toml");
  const original = readFileSync13(path, "utf8");
  const settings = P("settings.json");
  const overrides = existsSync16(settings) ? JSON.parse(readFileSync13(settings, "utf8")).routines : {};
  if (cfg.routine.some((r) => r.name === name) || Object.hasOwn(overrides ?? {}, name))
    return "\u8BE5\u540D\u79F0\u5DF2\u88AB\u4F7F\u7528\uFF0C\u8BF7\u6362\u4E00\u4E2A\u540D\u79F0";
  const local = P("config.local.toml");
  if (existsSync16(local) && Bun.TOML.parse(readFileSync13(local, "utf8")).routine)
    return "config.local.toml \u5DF2\u8986\u76D6\u4F8B\u884C\u4EFB\u52A1\u5217\u8868\uFF0C\u8BF7\u5148\u68C0\u67E5\u672C\u5730\u914D\u7F6E";
  const fields = { name, every, agent: "lead", cli, prompt: prompt2, ...model ? { model } : {}, ...workspaceID ? { repo: workspaceID } : {} };
  const block = Object.entries(fields).map(([key, value]) => key + " = " + JSON.stringify(value)).join(`
`);
  const next = original + `
[[routine]]
` + block + `
`;
  const parsed = Bun.TOML.parse(next).routine;
  if (parsed.at(-1)?.prompt !== prompt2)
    return "\u4EFB\u52A1\u5185\u5BB9\u65E0\u6CD5\u4FDD\u5B58\uFF0C\u8BF7\u68C0\u67E5\u8F93\u5165";
  const tmp = path + "." + crypto.randomUUID() + ".tmp";
  try {
    writeFileSync13(tmp, next, { flag: "wx", mode: 384 });
    if (readFileSync13(path, "utf8") !== original)
      return "\u914D\u7F6E\u521A\u521A\u53D1\u751F\u53D8\u5316\uFF0C\u8BF7\u91CD\u65B0\u4FDD\u5B58";
    renameSync3(tmp, path);
  } finally {
    rmSync6(tmp, { force: true });
  }
  return "";
}
if (input.create) {
  const error = appendRule(input.create);
  if (error) {
    console.log(JSON.stringify({ error }));
    process.exit(0);
  }
  cfg.routine = loadConfig().routine;
}
var rows = cfg.routine.map((r) => ({
  name: r.name,
  workspaceID: r.repo,
  harness: r.cli,
  model: r.model,
  desc: routineDesc(r),
  every: r.every,
  enabled: r.enabled !== false,
  agent: r.agent && (agentRole(r.agent).title ?? r.agent)
}));
var tasks = [];
var superseded = [];
var folders = ["inbox", "proposed", "active", "blocked", "waiting", "done", "failed", "rejected"];
function configurationTurn(turn) {
  const { id, answer, output } = turn;
  if (!/^(T-[\w-]+|team_[a-f0-9]+)$/.test(id))
    throw new Error("Invalid task id");
  const file = (folder) => P("tasks", folder, id + ".md");
  const active = file("active");
  let path = folders.map(file).find((p) => existsSync16(p));
  if (!path) {
    if (!id.startsWith("team_"))
      throw new Error("Noop task missing: " + id);
    writeDoc(active, { id, title: turn.title, source: "owner", agent: "lead", created: now() }, turn.goal);
    path = active;
  }
  const move = (to) => {
    if (path === file(to))
      return;
    mkdirSync12(P("tasks", to), { recursive: true });
    renameSync3(path, file(to));
    path = file(to);
  };
  let { meta, body } = readDoc(path);
  if (meta.id !== id || !/^[\w-]+$/.test(meta.agent))
    throw new Error("Invalid task metadata");
  if (output !== undefined) {
    const res = parseResult(output);
    const note = `

## Run ` + now() + `
` + res.summary + `
`;
    if (res.status === "needs_decision") {
      const decision = openDecision(meta, res, host);
      move("blocked");
      writeDoc(path, { ...meta, decision }, body + note);
      const card = readDoc(P("decisions", "open", decision + ".md")).meta;
      return {
        verdict: "ask_human",
        summary: [res.summary, card.question].filter(Boolean).join(`
`),
        team: { options: card.options.split(" | "), recommendation: card.recommendation }
      };
    }
    const done = res.status === "done";
    move(done ? "done" : "failed");
    writeDoc(path, { ...meta, finished: now() }, body + note);
    return { verdict: done ? "pass" : "fail", summary: res.summary };
  }
  if (meta.decision && meta.resumes !== meta.decision) {
    if (!/^D-[\w-]+$/.test(meta.decision) || !answer)
      throw new Error("Missing owner answer");
    move("blocked");
    if (!closeDecision(meta.decision, answer, "owner"))
      throw new Error("Decision no longer open");
    path = file("inbox");
    ({ meta, body } = readDoc(path));
  } else if (answer) {
    body += `

` + answer;
  }
  move("active");
  meta = { ...meta, claimed_by: host, started: now() };
  writeDoc(active, meta, body);
  return { prompt: buildPrompt(meta, body, cfg) };
}
if (input.turn) {
  console.log(JSON.stringify(configurationTurn(input.turn)));
  process.exit(0);
}
if (input.tick) {
  for (const [id, j] of Object.entries(input.jobs ?? {})) {
    if (!/^T-[\w-]+$/.test(id) || !folders.includes(j.folder))
      continue;
    const old = folders.map((f) => P("tasks", f, id + ".md")).find((p) => existsSync16(p));
    if (!old)
      continue;
    const dest = P("tasks", j.folder, id + ".md");
    if (dest !== old) {
      mkdirSync12(P("tasks", j.folder), { recursive: true });
      renameSync3(old, dest);
    }
    const doc = readDoc(dest);
    if (j.finished && !doc.meta.finished)
      writeDoc(dest, { ...doc.meta, started: j.started, finished: j.finished }, doc.body + `

` + j.summary);
  }
  setApprovalGate((s) => needsApproval(cfg, s));
  setIdTag(idTagFor(cfg, host));
  runRoutines({ ...cfg, idle: { enabled: false } }, host, isPrimary(cfg, host));
  for (const folder of ["inbox", "proposed", "rejected"]) {
    for (const path of list(P("tasks", folder), /^T-[\w-]+\.md$/)) {
      const { meta: m, body } = readDoc(path);
      if (!m.source?.startsWith("routine:") || basename6(path) !== m.id + ".md")
        continue;
      if (folder === "rejected") {
        if (input.jobs?.[m.id]?.folder === "proposed")
          superseded.push(m.id);
        continue;
      }
      if (input.jobs?.[m.id])
        continue;
      const rule = cfg.routine.find((r) => "routine:" + r.name === m.source);
      tasks.push({
        id: m.id,
        workspaceID: m.repo,
        model: rule?.model,
        title: m.title,
        agent: m.agent,
        clis: allowedClis(m, cfg),
        source: m.source,
        created: m.created,
        prompt: body,
        proposed: folder === "proposed",
        readonly: !!rule?.readonly
      });
    }
  }
}
console.log(JSON.stringify({ rows, tasks, superseded, notices: input.tick ? feed().filter((e) => e.kind === "notice") : [] }));
