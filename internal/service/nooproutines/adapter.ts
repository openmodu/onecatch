// Source for routines.js. OneCatch owns agent execution.
import { buildPrompt, parseResult } from "./runner";
import { openDecision, closeDecision } from "./decisions";
import { now, allowedClis, hostName, isPrimary, loadConfig, setApprovalGate, setIdTag, idTagFor, P, list, readDoc, writeDoc } from "./core";
import { runRoutines } from "./scheduler";
import { needsApproval } from "./autonomy";
import { agentRole, routineDesc, feed } from "./server";
import { existsSync, renameSync, readFileSync, writeFileSync, rmSync, mkdirSync } from "node:fs";
import { basename } from "node:path";

const input = await Bun.stdin.json();
const cfg = loadConfig();
const settingsPath = P("settings.json");
const uiRoutines = existsSync(settingsPath) ? (JSON.parse(readFileSync(settingsPath, "utf8")).routines ?? {}) : {};
for (const r of cfg.routine ?? []) {
  if (r.builtin && !Object.hasOwn(uiRoutines[r.name] ?? {}, "enabled")) {
    r.enabled = false;
  }
}
const host = hostName(cfg);
// Use the same effective names (including built-ins) as the scheduler.
// Keep comments and formatting in the owner's existing TOML intact.
function appendRule({name, every, prompt, cli, model, workspaceID}: Record<string,string>) {
  const path = P("config.toml");
  const original = readFileSync(path, "utf8");
  const settings = P("settings.json");
  const overrides = existsSync(settings) ? JSON.parse(readFileSync(settings,"utf8")).routines : {};
  if (cfg.routine.some((r:any) => r.name === name) || Object.hasOwn(overrides ?? {}, name))
    return "该名称已被使用，请换一个名称";
  const local = P("config.local.toml");
  if (existsSync(local) && Bun.TOML.parse(readFileSync(local,"utf8")).routine)
    return "config.local.toml 已覆盖例行任务列表，请先检查本地配置";
  const fields = {name, every, agent:"lead", cli, prompt, ...(model ? {model} : {}), ...(workspaceID ? {repo:workspaceID} : {})};
  const block = Object.entries(fields).map(([key,value]) => key+" = "+JSON.stringify(value)).join("\n");
  const next = original+"\n[[routine]]\n"+block+"\n";
  const parsed = Bun.TOML.parse(next).routine as any[];
  if (parsed.at(-1)?.prompt !== prompt) return "任务内容无法保存，请检查输入";
  const tmp = path+"."+crypto.randomUUID()+".tmp";
  try {
    writeFileSync(tmp, next, {flag:"wx", mode:0o600});
    if (readFileSync(path,"utf8") !== original) return "配置刚刚发生变化，请重新保存";
    renameSync(tmp,path);
  } finally {
    rmSync(tmp,{force:true});
  }
  return "";
}
if (input.create) {
  const error = appendRule(input.create);
  if (error) { console.log(JSON.stringify({error})); process.exit(0); }
  cfg.routine = loadConfig().routine;
}
const rows = cfg.routine.map((r: any) => ({
  name: r.name, workspaceID:r.repo, harness:r.cli, model:r.model, desc: routineDesc(r), every: r.every, enabled: r.enabled !== false,
  agent: r.agent && (agentRole(r.agent).title ?? r.agent),
}));
const tasks = [];
const superseded = [];
const folders = ["inbox", "proposed", "active", "blocked", "waiting", "done", "failed", "rejected"];
// Keep Noop's task documents and owner decisions authoritative for the coach.
// The same code builds configuration tasks explicitly requested in team chat.
function configurationTurn(turn: any) {
  const {id, answer, output} = turn;
  if (!/^(T-[\w-]+|team_[a-f0-9]+)$/.test(id)) throw new Error("Invalid task id");
  const file = (folder: string) => P("tasks", folder, id+".md");
  const active = file("active");
  let path = folders.map(file).find(p => existsSync(p));
  if (!path) {
    if (!id.startsWith("team_")) throw new Error("Noop task missing: "+id);
    writeDoc(active, {id, title:turn.title, source:"owner", agent:"lead", created:now()}, turn.goal);
    path = active;
  }
  const move = (to: string) => {
    if (path === file(to)) return;
    mkdirSync(P("tasks",to), {recursive:true});
    renameSync(path!, file(to));
    path = file(to);
  };
  let {meta, body} = readDoc(path);
  if (meta.id !== id || !/^[\w-]+$/.test(meta.agent)) throw new Error("Invalid task metadata");
  if (output !== undefined) {
    const res = parseResult(output);
    const note = "\n\n## Run "+now()+"\n"+res.summary+"\n";
    if (res.status === "needs_decision") {
      const decision = openDecision(meta, res, host);
      move("blocked");
      writeDoc(path!, {...meta, decision}, body+note);
      const card = readDoc(P("decisions","open",decision+".md")).meta;
      return {verdict:"ask_human", summary:[res.summary, card.question].filter(Boolean).join("\n"),
        team:{options:card.options.split(" | "), recommendation:card.recommendation}};
    }
    const done = res.status === "done";
    move(done ? "done" : "failed");
    writeDoc(path!, {...meta, finished:now()}, body+note);
    return {verdict:done ? "pass" : "fail", summary:res.summary};
  }
  if (meta.decision && meta.resumes !== meta.decision) {
    if (!/^D-[\w-]+$/.test(meta.decision) || !answer) throw new Error("Missing owner answer");
    move("blocked");
    if (!closeDecision(meta.decision,answer,"owner")) throw new Error("Decision no longer open");
    path = file("inbox");
    ({meta,body} = readDoc(path));
  } else if (answer) {
    body += "\n\n"+answer;
  }
  move("active");
  meta = {...meta, claimed_by:host, started:now()};
  writeDoc(active,meta,body);
  return {prompt:buildPrompt(meta, body, cfg)};
}
if (input.turn) {
  console.log(JSON.stringify(configurationTurn(input.turn)));
  process.exit(0);
}
if (input.tick) {
  // Reconcile prior imports before Noop checks for duplicates or builds its weekly report.
  for (const [id, j] of Object.entries<any>(input.jobs ?? {})) {
    if (!/^T-[\w-]+$/.test(id) || !folders.includes(j.folder)) continue;
    const old = folders.map(f => P("tasks", f, id + ".md")).find(p => existsSync(p));
    if (!old) continue;
    const dest = P("tasks", j.folder, id + ".md");
    if (dest !== old) {
      mkdirSync(P("tasks", j.folder), {recursive:true});
      renameSync(old, dest);
    }
    const doc = readDoc(dest);
    if (j.finished && !doc.meta.finished)
      writeDoc(dest, {...doc.meta, started:j.started, finished:j.finished}, doc.body+"\n\n"+j.summary);
  }
  setApprovalGate(s => needsApproval(cfg, s));
  setIdTag(idTagFor(cfg,host));
  // The team's existing idle loop owns proactive suggestions.
  runRoutines({...cfg, idle:{enabled:false}}, host, isPrimary(cfg,host));
  for (const folder of ["inbox","proposed","rejected"]) {
    for (const path of list(P("tasks",folder), /^T-[\w-]+\.md$/)) {
      const {meta:m,body} = readDoc(path);
      if (!m.source?.startsWith("routine:") || basename(path)!==m.id+".md") continue;
      if (folder==="rejected") { if(input.jobs?.[m.id]?.folder==="proposed") superseded.push(m.id); continue; }
      if (input.jobs?.[m.id]) continue;
      const rule = cfg.routine.find((r:any)=>"routine:"+r.name===m.source);
      tasks.push({id:m.id, workspaceID:m.repo, model:rule?.model, title:m.title, agent:m.agent, clis:allowedClis(m,cfg), source:m.source, created:m.created,
        prompt:body, proposed:folder==="proposed", readonly:!!rule?.readonly});
    }
  }
}
console.log(JSON.stringify({rows,tasks,superseded,notices:input.tick ? feed().filter(e=>e.kind==="notice") : []}));
