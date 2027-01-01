package teamengine

import _ "embed"

//go:embed loop.ts
var loopService string

// The first two personal assistant exports used different ways to pass a model
// to the adapter. Both can upgrade offline. Only the runner tail differs.
var cachedPersonal = map[string]string{
	"2597ece45d67339128024a586e461ceeee2bc79bfb03bd8e579d2a58a4467e75": "backend/src/runner.ts",
	"dacb8ff804b87103a1d142e7e7435c3594c226d6cb51f4fcec3f267a59774ba8": "backend/src/runner.ts",
	"b6c45f722bec12a30ead9e65448b08ace28f50271e01c56595b47a3d1c0d92ca": "backend/src/core.ts",
	"04a3ae2eb5dddc37cea9cc99811364ac68fab41ea42c430ff6d281ef9fa548ac": "backend/src/cli.ts",
	"6afa21c75ba08ad529f2effcce9401640dc71d098a8b29e52a0144e27dbe2386": "backend/src/server.ts",
}

// Extend the service at the boundaries it already serializes: the owner's
// command, a claim, and the result of that claim. A loop is one task in the
// existing queue.
var loopEdits = map[string][]sourceEdit{
	"backend/src/core.ts": {
		{"export function cliPolicy(", "\n", `export function cliPolicy(meta: Record<string, string>, cfg: Cfg): string[] | null {
  if (meta.loop_max) return personalOrder(cfg);`},
		{`.filter(({ m }) => m.id && (m.planned`, " ||", `.filter(({ m }) => m.id && !m.loop_paused && (m.planned`},
		{`  const dest = P("tasks", "active",`, "\n", `  if (meta.loop_paused) return null;
  if (meta.loop_max) {
    // Reserve a round under the claim lock, including on crash recovery.
    const round = Number(meta.loop_round), max = Number(meta.loop_max);
    if (!Number.isInteger(round) || round < 0 || !Number.isInteger(max) || max < 1 || max > 20 || round >= max) {
      const why = "轮次无效或已达上限，停止执行";
      writeDoc(P("tasks", "failed", meta.id + ".md"), {...meta, status: "failed", finished: now(), loop_last: why}, body + "\n\n" + why);
      unlinkSync(path);
      journal(host, meta.id + " " + why);
      await _commitPush("[" + host + "] exhausted " + meta.id);
      return null;
    }
    meta.loop_round = String(round + 1);
  }
  const dest = P("tasks", "active", meta.id + ".md");`},
	},
	"backend/cloud/src/tools.ts": {
		{`    started: m.started, created: m.created, finished:`, " m.finished", `    loop: m.loop_max ? {round: Number(m.loop_round), max: Number(m.loop_max), paused: !!m.loop_paused, last: m.loop_last, every: m.loop_every, wakeAt: m.wake_at, agent: m.cli, repo: m.repo} : undefined,
    started: m.started, created: m.created, finished:`},
	},
	"backend/src/server.ts": {
		{`let cancelHook:`, " ((", `type LoopHook = (args: string, reply?: string, channel?: string, files?: string[]) => Promise<{text: string; id?: string; error?: boolean}>;
let loopHook: LoopHook | undefined;
export const setLoopHandler = (fn: LoopHook) => { loopHook = fn; };
let cancelHook:`},
		{`      if (url.pathname === "/api/messages" && req.method === "POST") {`, "\n", `      if (url.pathname === "/api/loop" && req.method === "POST") {
        const {args} = await req.json();
        if (!loopHook || typeof args !== "string") return json({error:"Loop unavailable"}, 400);
        return json(await loopHook(args.trim()));
      }
      if (url.pathname === "/api/messages" && req.method === "POST") {`},
		{`        await handleOwnerMessage(text, reply_to, false, { paths: files,`, " key:", `        if (/^\/loop(?:\s|$)/i.test(text.trim())) {
          const saved = files.length ? await saveAttachments(ev.id, files) : [];
          const loop = loopHook && files.length === saved.length
            ? await loopHook(text.trim().slice(5).trim(), reply_to, ev.channel, saved)
            : {text:"目标 Loop 未启动，请检查服务和附件。", error:true, id:undefined};
          appendEvent({from:"hub", kind:"notice", text:loop.text, ref:loop.id || reply_to, thread, channel:ev.channel});
          return json({...ev, loop});
        }
        await handleOwnerMessage(text, reply_to, false, { paths: files,`},
	},
	"backend/src/runner.ts": {
		{`  status: "done" | "needs_decision"`, " | ", `  evidence?: string;
  status: "done" | "needs_decision"`},
		{`${RESULT_SPEC()}`, "${atFollowupLimit", `${meta.loop_max ? RESULT_SPEC().replace('  "summary":', '  "evidence": "observed verification method and actual results, required for Goal Loop",\n  "summary":') : RESULT_SPEC()}`},
	},
	"backend/src/cli.ts": {
		{`import { ackInbound,`, " answerFromChat", `import { setLoopHandler, withAttachments, ackInbound,`},
		{`import { strayWorkspaces,`, " taskWorkspace", `import { localCheckout, strayWorkspaces,`},
		{`  setCancelTask((tid, done) => closeTask(host, tid, done));`, "\n", `  setCancelTask((tid, done) => closeTask(host, tid, done));
  setLoopHandler((args, reply, channel, files) => loopCommand(host, args, reply, channel, files));`},
		{`async function processTask(path:`, "\n", loopService + "\nasync function processTask(path: string, cfg: Cfg, host: string) {"},
		{`    const latest = file ? readDoc(file).body : body;`, "\n", `    const current = file ? readDoc(file) : undefined;
    if (meta.loop_max && current) meta.loop_paused = current.meta.loop_paused;
    const latest = current?.body ?? body;`},
		{` }, promptBody, cfg, b.note,`, " limits,", ` }, promptBody + loopInstructions(meta), cfg, b.note,`},
		{`    if (out.includes(RUN_LIMIT)) {`, "\n", `    if (meta.loop_max && (out.includes(RUN_LIMIT) || out.includes(STALLED))) {
      res = {status:"failed", summary:"本轮达到执行时限或长时间无响应，请检查已有进度。"};
      break;
    }
    if (out.includes(RUN_LIMIT)) {`},
		{`  await locked(async () => {
  await _pull();

  if (!holdsClaim(meta, host))`, " return void", `  const review = meta.loop_max ? await loopReview(meta, body, res, cfg) : undefined;
  await locked(async () => {
  await _pull();

  if (!holdsClaim(meta, host))`},
		{`  remember(agent, res.lessons, meta.id);`, "\n", `  if (meta.loop_max) {
    const extra = ownerAdded();
    if (review || extra) return settleLoop(meta, path, body, extra, res, review, cfg, host, cli);
    // A decision still uses the normal review and approval path.
    res.followups = [];
    meta.loop_last = "等待决策 · " + res.summary.slice(0, 400);
  }
  remember(agent, res.lessons, meta.id);`},
		{`    if (meta.wait_kind === "human" && !meta.wake_at) {`, " //", `    if (meta.loop_paused) continue;
    if (meta.wait_kind === "human" && !meta.wake_at) {`},
	},
}
