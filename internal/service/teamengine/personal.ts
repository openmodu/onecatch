// Appended to the service runner. The service still owns memory, tools,
// approvals and the task queue. Harness processes only return a turn of text.
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { loadConfig, personalOrder, agentBinary, agentModel } from "./core";
import { classifyFor, pickAccount, reportFailure } from "./accounts";
import type { Model } from "./brain";

type Purpose = "chat" | "plan" | "judge";

function assistantCommand(cfg: Cfg, cli: string, model?: string): string[] {
  const flag = model ? ["--model", String(model)] : [];
  if (cli === "claude") return [agentBinary(cli), "-p", "--output-format", "text",
    "--tools", "", "--strict-mcp-config", "--no-session-persistence", ...flag];
  if (cli === "codex") return [agentBinary(cli), "exec", "--skip-git-repo-check",
    "--sandbox", "read-only", "--ephemeral", ...flag, "-"];
  return [...cliCommand(cli, cfg), "--assistant"];
}

function startAssistant(cfg: Cfg, cli: string, purpose: Purpose, prompt: string, cwd: string) {
  const section = purpose === "judge" ? cfg.judge : cfg.router;
  const model = (section?.cli === cli && section.model) || agentModel(cfg, cli);
  const input = promptStdin(prompt);
  try {
    return Bun.spawn(unshim(assistantCommand(cfg, cli, model)), {
      cwd, stdin: input.stdin, stdout: "pipe", stderr: "pipe",
      env: { ...process.env, ...accountEnv({cli}), ONECATCH_TEAM_MODEL: model ?? "" },
    });
  } finally {
    input.done();
  }
}

async function assistantTurn(cfg: Cfg, purpose: Purpose, prompt: string, onFail?: (text: string) => void, signal?: AbortSignal) {
  const limit = purpose === "judge" ? (cfg.judge?.timeout_minutes ?? 10) * 60000
    : (cfg.router?.timeout_seconds ?? 90) * 1000;
  await sharedSecrets(cfg).catch(() => {});
  const order = personalOrder(cfg);
  for (const cli of order) {
    if (signal?.aborted) return null;
    const tool = pickAccount(cfg, [cli]);
    if (!tool) continue;
    const dir = mkdtempSync(join(tmpdir(), "onecatch-assistant-"));
    try {
      const proc = startAssistant(cfg, cli, purpose, prompt, dir);
      const stop = () => proc.kill("SIGTERM");
      signal?.addEventListener("abort", stop, {once:true});
      const timer = setTimeout(() => proc.kill("SIGTERM"), limit);
      const kill = setTimeout(() => proc.kill("SIGKILL"), limit + 3000);
      try {
        const [out, err, code] = await Promise.all([
          new Response(proc.stdout).text(), new Response(proc.stderr).text(), proc.exited,
        ]);
        if (code === 0 && out.trim()) return { cli, text: out.trim() };
        const failure = out + "\n" + err;
        onFail?.(failure);
        const kind = classifyFor(tool, failure);
        if (!kind) break;
        reportFailure(tool, kind);
      } finally {
        clearTimeout(timer);
        clearTimeout(kill);
        signal?.removeEventListener("abort", stop);
      }
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  }
  return null;
}

// One config snapshot per owner message. Replaying the local transcript lets
// one-shot transports see tool results without persisting a second session.
export const personalModel: Model = {
  async open(system) {
    const cfg = loadConfig();
    const history: {role: string, content: string}[] = [];
    return {
      async send(text) {
        history.push({role: "user", content: text});
        const prompt = system + "\n\nUse only the listed JSON calls. Do not run external tools. " +
          "Reply to the last turn in this transcript.\n" + JSON.stringify(history);
        const answer = await assistantTurn(cfg, "chat", prompt);
        if (!answer) throw new Error("个人助手暂不可用，请检查 " + (personalOrder(cfg).join(" / ") || "本机 Agent"));
        // Some transports return a plain conversational answer. Only a
        // structured turn can request a tool or mutate the team store.
        const reply = /[{}]/.test(answer.text) ? answer.text : JSON.stringify({calls: [], reply: answer.text});
        history.push({role: "assistant", content: reply});
        return reply;
      },
      close() { history.length = 0; },
    };
  },
};

async function structuredTurn(purpose: Purpose, prompt: string, cfg: Cfg, logFile: string, onFail?: (text: string) => void, signal?: AbortSignal) {
  try {
    const answer = await assistantTurn(cfg, purpose, prompt, onFail, signal);
    if (!answer) return null;
    mkdirSync(dirname(logFile), { recursive: true });
    writeFileSync(logFile, answer.cli + "\n" + answer.text, {mode: 0o600});
    const fenced = [...answer.text.matchAll(/```(?:json)?\s*(\{[\s\S]*?\})\s*```/gi)].pop();
    const json = fenced?.[1] ?? answer.text.match(/\{[\s\S]*\}/)?.[0];
    return json ? JSON.parse(json) : null;
  } catch {
    // The service leaves unplanned work in the queue and asks the owner for
    // decisions that could not be evaluated.
    return null;
  }
}

export function quickAsk(prompt: string, cfg: Cfg, logFile: string, onFail?: (text: string) => void) {
  return structuredTurn("plan", prompt, cfg, logFile, onFail);
}

export function ask(prompt: string, cfg: Cfg, logFile: string, signal?: AbortSignal) {
  return structuredTurn("judge", prompt, cfg, logFile, undefined, signal);
}
