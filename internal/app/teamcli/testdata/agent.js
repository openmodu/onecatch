#!/usr/bin/env bun
// Offline command fixtures. Unexpected launches, including login probes, fail
// the invocation trace even if the caller ignores the child exit code.
import { appendFileSync, existsSync, readFileSync } from "node:fs";
import { basename } from "node:path";
import { createInterface } from "node:readline";

const bin = basename(process.argv[1]);
const args = process.argv.slice(2);
const env = process.env;
const trace = text => appendFileSync(env.TRACE, text + "\n");
if (bin === "dsh" && args[0] === "--help") {
  console.log(env.SCENARIO === "acp" ? "Commands: acp" : "dsh --profile headless");
  process.exit(0);
}
const assistant = basename(process.cwd()).startsWith("onecatch-assistant-");
trace(assistant ? "assistant-" + bin : bin);
if (bin === "agy" && (args[0] !== "acp" || !args.includes("--sandbox") || args.includes("--dangerously-skip-permissions"))) {
  trace("unexpected-transport");
  process.exit(1);
}
const options = {};
let answer = JSON.stringify({status: "done", summary: "finished with " + bin});
const emit = value => console.log(JSON.stringify(value));
function check(prompt) {
  if (env.SCENARIO === "loop") {
    if (assistant) {
      if (!prompt.startsWith("Goal Loop review") || !prompt.includes("verification output")) throw Error("missing review data");
      if (prompt.includes("slow-review")) {
        trace("review-started");
        Bun.sleepSync(1500);
      }
      const pass = prompt.includes('"round":"2"') && prompt.includes("check case B");
      answer = prompt.includes("invalid-review") ? "OK" : JSON.stringify({verdict:pass ? "pass" : "retry",reason:pass ? "verified both" : "check case B"});
    } else {
      prompt = prompt.slice(prompt.lastIndexOf("# Task T-"));
      if (!prompt.includes("# Goal Loop") || !prompt.includes("验收条件")) throw Error("missing loop instructions");
      const second = prompt.includes("check case B") && prompt.includes("verification output");
      if (prompt.includes("verify-worktree")) {
        if (!existsSync(".git") || !basename(process.cwd()).startsWith("sample-T-")) throw Error("missing task worktree");
        if (second && readFileSync("progress", "utf8") !== "first") throw Error("lost first round");
        if (!second) appendFileSync("progress", "first");
      }
      if (prompt.includes("approval-needed")) {
        answer = JSON.stringify({status:"needs_decision", question:"使用哪组数据？", options:["A: 一月","B: 二月"], summary:"请先选择月份。"});
        return;
      }
      answer = JSON.stringify({status:"done", summary:second ? "cases A+B" : "case A",evidence:prompt.includes("no-proof") ? "" : "verification output",
        followups:[{title:"unbounded child"}]});
    }
    return;
  }
  if (assistant) {
    if (process.cwd() === env.EXPECT_DIR || !prompt.includes("unique-" + env.PROOF)) throw Error("missing assistant context");
    if (bin === "pi" && !args.includes("read,grep,find,ls")) throw Error("Pi must be read-only");
    if (bin === "modu_code" && args.includes("--no-approve")) throw Error("Modu enabled writes");
    if (bin === "claude" && (!args.includes("--tools") || !args.includes("--strict-mcp-config"))) throw Error("Claude tools enabled");
    if (bin === "codex" && !args.includes("read-only")) throw Error("Codex enabled writes");
    if (prompt.includes("You place tasks")) {
      answer = JSON.stringify({[env.PROOF]:{difficulty:"normal",requires:"",channels:[]}});
    } else if (prompt.includes("owner's JUDGE")) {
      answer = JSON.stringify({verdict:"hold", reason:"test-" + bin, answer:"A"});
    } else {
      if (!prompt.includes("personal assistant in OneCatch")) throw Error("no system prompt");
      if (bin === "agy" && (options.model !== "test-model" || options.thought_level !== "high")) throw Error("missing workbench defaults");
      if (prompt.includes("unique-personal trigger-quota")) {
        if (!prompt.includes("inside the channel #TestRoom") || prompt.includes("unique-personal codex")) throw Error("incorrect channel history");
        answer = JSON.stringify({calls:[],reply:"backup-answer-" + bin});
      } else if (bin === "agy" && !prompt.includes("Tool results:")) {
        answer = JSON.stringify({calls:[{tool:"get_status",args:{}}], reply:""});
      } else {
        if (bin === "agy" && !prompt.includes("get_status({}) → {")) throw Error("missing tool result");
        answer = bin === "pi" ? "personal-answer-pi" : JSON.stringify({calls:[],reply:"personal-answer-" + bin});
      }
    }
    return;
  }
  if (!prompt.includes("unique-" + env.PROOF) || process.cwd() !== env.EXPECT_DIR) {
    throw Error("missing prompt or wrong working directory");
  }
}
if (bin === "dsh" && args[0] === "--profile" && args[1] === "headless") {
  check(args[2]);
  if (env.SCENARIO === "auth") {
    console.error("not logged in");
    process.exit(1);
  }
  if (env.SCENARIO === "quota") {
    console.error("usage limit reached");
    process.exit(1);
  }
  console.log(env.SCENARIO === "failure" ? '{"status":"failed","summary":"build failed testing the 401 quota handler"}' : answer);
} else if (bin === "pi" || bin === "modu_code") {
  check(bin === "pi" ? args.at(-1) : args[args.indexOf("-p") + 1]);
  if (bin === "pi") emit({type: "session", id: "s"});
  emit({type: "message_end", message: {role: "assistant", stopReason: "stop", content: [{type: "text", text: answer}]}});
  emit({type: bin === "pi" ? "agent_end" : "session_end"});
} else if (bin === "claude" || bin === "codex") {
  check(await Bun.stdin.text());
  if (assistant) console.log(answer);
  else if (bin === "claude") emit({type: "result", result: answer});
  else emit({type: "item.completed", item: {type: "agent_message", text: answer}});
} else {
  const threadId = "th", turnId = "turn";
  for await (const line of createInterface({input: process.stdin})) {
    const {id, method, params} = JSON.parse(line);
    const reply = result => emit({jsonrpc: "2.0", id, result});
    switch (method) {
      case "initialize": reply({protocolVersion: 1, userAgent: "test"}); break;
      case "initialized": break;
      case "session/new":
        if (bin === "agy" && env.SCENARIO === "agy-auth") {
          emit({jsonrpc: "2.0", id, error: {code: -32603, message: "Authentication required"}});
        } else {
          reply({sessionId: "s"});
        }
        break;
      case "session/set_config_option": options[params.configId] = params.value; reply({configOptions: []}); break;
      case "session/prompt":
        check(params.prompt[0].text);
        if (bin === "agy" && (env.SCENARIO === "agy-quota" || params.prompt[0].text.includes("unique-personal trigger-quota"))) {
          emit({jsonrpc: "2.0", id, error: {code: -32603, message: "RESOURCE_EXHAUSTED"}});
          break;
        }
        if (bin === "agy" && env.SCENARIO === "agy-auth") throw Error("sent a prompt after rejected session");
        emit({method: "session/update", params: {sessionId:"s", update:{sessionUpdate:"agent_message_chunk",content:{type:"text",text:answer}}}});
        reply({stopReason: "end_turn"});
        break;
      case "skills/list": reply({data:[]}); break;
      case "thread/start": reply({thread:{id: threadId}}); break;
      case "turn/start":
        check(line);
        reply({turn:{id:turnId, status:"inProgress"}});
        emit({method:"item/completed",params:{threadId,turnId,item:{id:"m",type:"agentMessage",text:answer}}});
        emit({method:"turn/completed",params:{threadId,turn:{id:turnId,status:"completed"}}});
        break;
      default:
        trace("unexpected: " + method);
        throw Error(method);
    }
  }
}
