// The pinned service expects a handle per invocation. Let each CLI use its
// normal environment and config. Never enumerate identities or initiate login.
import { type Cfg, AGENT_CLIS, allowedClis, journal, which } from "./core";
import { cachedSecrets } from "./secrets";
import { notify } from "./notify";

type Tool = { cli: string; name: string };
const local = (cli: string): Tool => ({ cli, name: "local" });
const retryAfter = new Map<string, number>();

export function usable(tool: Tool) {
  return AGENT_CLIS.includes(tool.cli) && which(tool.cli) && (retryAfter.get(tool.cli) ?? 0) <= Date.now();
}
export function pickAccount(_cfg: Cfg, wanted: string[]) {
  return wanted.map(local).find(usable) ?? null;
}
export function taskAccount(cfg: Cfg, meta: Record<string, string>) {
  return pickAccount(cfg, allowedClis(meta, cfg));
}
export function failoverAccount(cfg: Cfg, failed: Tool, wanted: string[]) {
  return pickAccount(cfg, wanted.slice(wanted.indexOf(failed.cli) + 1));
}

// Only an actual execution error can temporarily back off a tool. Bound
// retries when the queue contains tasks no other host can take.
export function reportFailure(tool: Tool, kind: Failure) {
  if (kind) retryAfter.set(tool.cli, Date.now() + 5 * 60_000);
}
// AGY reports these as ACP errors on session/new and session/prompt. The
// caller only classifies failed runs without a structured task response.
export function classifyFor(tool: Tool, output: string): Failure {
  const kind = classify(output);
  if (kind || tool.cli !== "agy" || networkBlocked(output)) return kind;
  const tail = output.slice(-4000);
  if (/\b(authentication required|unauthenticated)\b/i.test(tail)) return "auth";
  if (/\bresource_exhausted\b/i.test(tail)) return "quota";
  return null;
}

// Preserve explicitly supplied Claude environment variables without inspecting
// credential files, other profiles, or the system keychain.
export function accountEnv(tool: Pick<Tool, "cli">): Record<string, string> {
  if (tool.cli !== "claude") return {};
  const keys = ["ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "CLAUDE_CODE_OAUTH_TOKEN"];
  const shared = cachedSecrets();
  return Object.fromEntries(keys.filter(k => shared[k]).map(k => [k, shared[k]]));
}
export const claudeAuthArgs = (_env: Record<string, string>) => [];

let lastNotice = 0;
export async function reportNetworkBlock(cfg: Cfg, host: string) {
  if (Date.now() - lastNotice < 6 * 3600_000) return;
  lastNotice = Date.now();
  const message = host + " 无法连接模型服务，请检查网络或代理设置";
  journal(host, message);
  await notify(message, cfg, {kind: "notice"});
}
