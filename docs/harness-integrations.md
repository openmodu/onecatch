# Harness integrations

OneCatch normalizes every coding harness behind `agentrun.Runner`. A runner may
use a child process (Codex app-server, Claude stream JSON, Modu CLI, Pi print
mode), a protocol client (Grok, DeepSeek Harness and Antigravity over ACP), or an
in-process SDK. Every form publishes the same `agentrun.Event` stream and returns
an `agentrun.Result`, so workflows do not depend on the transport.

| Runtime | Transport | Resume | Sandbox lever |
| --- | --- | --- | --- |
| `codex` | app-server JSON-RPC | `thread/resume` | `--sandbox` / `-c sandbox_mode` |
| `trae` | `traecli app-server --listen stdio://` JSON-RPC | `thread/resume` | thread sandbox policy |
| `claude` | `claude -p --output-format stream-json` | `--resume` | tool deny list |
| `modu` | native Go SDK, or `modu_code -p … -json` | `--resume` | n/a |
| `pi` | `pi -p --mode json` | `--session <id>` | `--tools` allowlist |
| `grok` | ACP over stdio (`grok agent … stdio`) | `session/load` | `GROK_SANDBOX` profile |
| `dsh` | Local DSH Web when authorized, otherwise `dsh acp` | Same session ID | Web permission preset or `DSH_PERMISSION_MODE` |
| `agy` | `agy acp` over stdio | `session/resume` | `--sandbox` or explicit full access |

## Follow-ups and session continuity

For an idle conversation the mobile client sends the runtime for validation.
When model, reasoning effort and service tier are all absent, the host skips
the profile override. A partial selection changes only the supplied fields.
The desktop sends the full selection, so clearing it restores defaults.
Queued turns and reopened conversations use the latest saved choices.

All eight registered harnesses support resumption. The scheduler keeps the
session ID across model, effort and Codex service tier changes. Switching
runtime or worker invalidates the step session. Explicit profile updates
also check for provider and environment allowlist changes.

Team routines keep separate dispatch records. A model change or a return
to the default model keeps the previous native session whenever the routine
is otherwise eligible for resumption.

Standalone read-only workers have no desktop run snapshot. The mobile
service looks up the latest saved native session for the same conversation,
worker, workspace and runtime. If it cannot find a match, the reply stays
unsent. This path requires an updated mobile client. Desktop-hosted
conversations get the fix on the host.

### Regression history

The desktop replay used a single Codex task with the default model, an
explicit `high` effort and an empty global effort. After each turn finished,
the test sent a follow-up with just the runtime and new text. The table counts
requests carrying the previous session ID across three follow-ups. The runner
was simulated. With no initial effort override, all revisions reused the ID
three times.

| Revision | Reused | What changed |
| --- | --- | --- |
| 2026-09-07 `2f579e0` | 2/3 | The shared host passed omitted fields through default resolution. The first reply lost the session and the task's effort. |
| 2026-10-08 `d74adc5` | 2/3 | Parent of the first revision that lost the ID repeatedly. |
| 2026-10-14 `71b9e3a` | 0/3 | Execution refresh restored the task's effort after each reset. |
| 2026-12-27 `d838ad3` | 0/3 | The native mobile client explicitly cleared model and effort on idle replies. |
| 2026-12-30 `1539202` | 0/3 | The unpatched main branch still reproduced the issue. |
| Host with the fix | 3/3 | An ordinary reply retains the session and effort. |

The reset rule dates to `5f82e4f` (2026-08-16). In the repeated failure,
`ResumeRunConfigured` filled in empty defaults, then `applyResumeProfile`
compared them with the saved `high` and deleted the step's session.
`resolveExecutionSettings` restored `high` from the task before dispatch.
The next reply therefore saw the same mismatch. Changing only the model
does not explain why the reset repeated.

Compare `sessionIdBefore` with the preceding `sessionIdAfter` for the same
run and step. An empty `sessionIdBefore` means the scheduler had no ID to
resume. Agy can still log `session/resume` after preallocating a new project
session. A nonempty ID followed by a different ID warrants a separate check
for runner behavior such as a Codex writer conflict.

```sh
go test ./internal/service/desktop -run TestHostedFollowUpsKeepSessionAndProfile -count=1
go test ./internal/service/teamrun -run TestResumeRoutineAcrossDispatches -count=1
go test ./internal/service/mobile -run 'Test(FollowUpKeepsConversationID|StandaloneResumeScope)' -count=1
go test ./internal/usecase/workflows -run TestResumeProfileSeparatesExecutionEnvironments -count=1
EGL_PLATFORM=surfaceless go test ./internal/app/keel -run TestReopenDirectConversationUsesLatestProfile -count=1
```

## Codex session ownership

Codex app-server retains a thread's writer lease between turns. `CodexRunner`
caches completed processes for five minutes; a warm follow-up starts a new turn
on the loaded thread, while a cold follow-up uses `thread/resume` with
`excludeTurns: true`. The conversation context stays with Codex.

Saving desktop settings previously replaced `RuntimeRegistry.engine` even when
only preferences changed. The old runner still held its cached process, so the
new runner could fail with `thread already has an active writer`. The v0.5.5
fix covered changed process configuration within one runner, but did not cover
replacement of the runner itself.

`RuntimeRegistry.replace` now preserves the engine when its construction
configuration is unchanged, and closes the old engine before publishing a
replacement. `CodexRunner.Close` retires its cache: active turns finish normally
but stop their processes before returning instead of caching them again.
Both `ApplySettings` and the binary-path `Update` entry point use this path.

`TestRuntimeSettingsPreserveCodexConversation` reproduces the writer conflict
using an exclusive process-owned lock, covering preference saves, binary
changes, direct runtime updates and settings saved during a turn.
`TestCodexSettingsResumeConformance` exercises the installed CLI against a
local scripted model, including cold resumption after engine replacement.
It passed with Codex CLI 0.165.0 through the npm wrapper. This is CLI protocol
validation, not a test of the installed desktop client's existing conversation.

```sh
go test ./internal/service/desktop -run '^TestRuntimeSettingsPreserveCodexConversation$' -count=1
go test -tags conformance ./internal/service/desktop -run '^TestCodexSettingsResumeConformance$' -count=1
```

## Modu native SDK

Open **Settings → Harness**, expand **Modu Code**, and select **Native Go SDK**. The configuration
source can be either Modu's shared `~/.modu/config.toml` or an isolated file.
When the isolated path is empty, OneCatch uses
`<data-root>/harnesses/modu/config.toml` and keeps sessions and extensions in
the same directory. The first switch to this mode copies an existing shared
configuration with owner-only permissions; an explicitly configured path is
never created or overwritten. Prefer `apiKeyEnv` over an inline API key. CLI mode remains
available as a compatibility fallback and runs `modu_code -p ... -json`.

The embedded flow is equivalent to:

```go
model, getAPIKey, err := provider.ResolveConfigFile(configPath)
if err != nil {
    return err
}
session, err := coding_agent.NewCodingSession(coding_agent.CodingSessionOptions{
    Cwd:             workspace,
    AgentDir:        agentDir,
    Model:           model,
    GetAPIKey:       getAPIKey,
    ResumeSessionID: previousSessionID,
    ToolProvider:    tools.NewProvider(tools.ToolSetCoding),
})
if err != nil {
    return err
}
defer session.Close("host_complete")

unsubscribe := session.Subscribe(func(event types.Event) {
    // Convert Modu's semantic event to the host event model.
})
defer unsubscribe()

session.SetAskCallback(func(ctx context.Context, request coding_agent.AskRequest) (coding_agent.AskResult, error) {
    // Publish a durable user_input_request card and block until the host
    // returns its answers or dismisses it.
})

if err := session.Prompt(ctx, prompt); err != nil {
    return err
}
session.WaitForIdle()
```

The embedded runner intentionally uses Modu's core coding tool provider without
the optional research/web provider or bundled extensions. OneCatch owns workflow
orchestration itself, and this keeps browser, HTML extraction, workflow VM, cron,
goal, and subagent dependencies out of the desktop binary. It still applies
model/provider overrides, maps token usage and streaming tool/message events,
and strictly filters the tool catalog for read-only workflow nodes. Use Modu CLI
mode when a task needs the full standalone `modu_code` extension set.

The native adapter also wires Modu's `ask_user_question` tool to OneCatch's
human-input cards. A request and its resolution are separate durable runtime
events, so reconnecting or reopening a task preserves both the question and the
answer. Cards may contain up to four questions, offer provider-authored choices,
accept a custom answer for each question, or be dismissed so Modu can continue
with its best judgment. CLI print mode remains headless and cannot host these
blocking questions.

The unified executable's `worker` command uses the Modu CLI adapter. The optional
`build:headless` task also sets `onecatch_worker` to omit the native Modu SDK,
along with `onecatch_headless` to omit desktop dependencies.

## Agent Client Protocol

`acp.go` is a harness-neutral ACP client: it drives `initialize` → `session/new`
(or `session/load` or `session/resume`) → `session/prompt` over stdio and translates `session/update`
notifications into the normalized event stream. An adapter supplies only an
`acpLaunch` — the command to run and how that harness spells model, effort, and
sandbox — so the protocol lives in one place.

An `acpLaunch` supplies the whole argument vector rather than a suffix, because
flag placement is harness-specific: `grok agent stdio` takes only debug and
socket options, so model and reasoning effort belong to the parent `agent`
command and must precede the subcommand. The sandbox has no flag on that path at
all and travels in `GROK_SANDBOX`, which Grok documents as the `--sandbox`
equivalent and which still refuses to start on a missing profile. Getting this
wrong is invisible to stub tests — a shell stub accepts any argv — so
`harness_launch_test.go` checks each adapter's argument vector against the real
CLI using something it can answer locally, with no credentials or quota.

Grok Build is the first harness on it. `grok agent stdio` is the surface xAI's
own SDKs target, and the only one carrying blocking `session/request_permission`
requests, which map onto the same approval card Claude Code raises. Its
`-p --output-format streaming-json` mode emits a flattened, vendor-named
projection of the same updates and is deliberately not used. The `initialize`
result also carries Grok's model catalog and reasoning-effort levels, so
`InspectConfiguration` reads them from a handshake that needs no credentials.

Resume is `session/load`, not the TUI's `grok --resume`. Its result carries no
session id of its own, so the requested one stands; sessions resolve relative to
`cwd`, which is why a resumed run has to reopen the same workspace.

### Reporting models

A harness that can list its models implements `agentrun.ConfigurationInspector`
and returns `HarnessConfiguration`. One `Engine.InspectConfiguration` entry
point, one service method, and one binding serve all of them, so a new adapter
needs none of its own. Codex and Claude Code predate this shape and keep their
bespoke pair; they work and are left alone.

Effort levels can belong to the model rather than to the harness — Grok offers
xhigh on 4.6 but not on 4.5 — so `HarnessModel` carries its own `Efforts`, and
the settings page narrows the choice to the selected model and drops a level the
new model does not offer. The catalog's `Efforts` remains the harness-wide
superset that settings validation checks without running anything.

### Tool approvals

A harness that can pause on a tool call and wait for a host decision implements
`agentrun.InteractivePermissionRunner`, and hosts ask
`Engine.SupportsInteractivePermissions(runtime, sandbox)` rather than testing the
runtime id. The answer depends on both:

- **Claude Code** can only ask in a **read-only** run. Its `can_use_tool` control
  channel arrives through `--input-format stream-json`, which changes the whole
  invocation, so a write-capable run passes `--dangerously-skip-permissions`
  instead. Widening this means reworking how the write path is launched.
- **Grok** can ask in **read-only and workspace-write**, because ACP carries
  permission requests in every mode. The sandbox is the backstop and the card is
  the first line. The full sandbox is excluded: choosing it is blanket consent
  for unattended automation, and nobody is watching to answer.

"Always allow" means different things and each adapter folds that into
`PermissionRequest.SuppressAlwaysAllow`, which is the single flag the host and
the card read. Claude persists the provider-authored rules in `Suggestions`, so
a request without them suppresses the option rather than degrading it to a
one-shot allow. ACP has no rule payload at all: the agent simply offers an
`allow_always` option and keeps whatever memory it likes, unobservable to
OneCatch — so the card labels it as the harness's own memory.

`PermissionRequest.RequiresUserInteraction` is Claude's escape hatch for a
request that cannot be answered from the card at all; the UI hides its buttons
and points at Claude's own interface. No other adapter should set it.

## Pi

`pi -p --mode json` writes a session header followed by Pi's own event union
(`agent_start`, `message_update` with an `assistantMessageEvent` delta,
`tool_execution_*`, `agent_end`). Pi has no OS sandbox: its permission model is
the tool catalog, so a read-only run passes a `--tools` allowlist rather than a
sandbox flag. `--list-models` prints a padded table used for model discovery.

## DeepSeek Harness and Antigravity CLI

For local interactive Dsh runs, leave `dsh web` running. In **设置 → Harness →
DeepSeek Harness**, click **本机配对**. The default is `http://127.0.0.1:3080`.
For a custom port, enter the local origin first. Verify the displayed code
in the signed-in DSH Web **设置 → 远程连接** page and approve the matching
request. Closing OneCatch settings withdraws a pending request. Alternatively,
paste the full local login link (including `?token=…`) and click **连接**.
**检查连接** tests authorization without opening a session. OneCatch stores
the origin and cookie in `~/.onecatch/dsh-web.json` (0600 on Unix). **断开**
removes the local credential. Reconnect after a port change or expiration.
Use the same Dsh home and profile for the Web service and CLI.

Before each turn, a refused connection to the configured listener selects
ACP. If a new Web process takes the lock before ACP resumes the session,
OneCatch checks for authorized Web access once more, only after an explicit
busy response to `session/resume` and before any prompt. Once Web responds, authentication failures, busy sessions, mismatched
working directories and ambiguous delivery errors stop the turn without
replay. New sessions use the project's workspace ID. Both paths resume
the stored Dsh session ID. Before submitting a prompt, OneCatch opens
`session/follow` with `assistantStream` enabled. Text and reasoning deltas start
after the matching user receipt, with a separate stream ID for each.
The committed message replaces each live block. Successful tool results
supply file cards from `meta.diffs`, even after a commit clears the Git diff. If the socket closes or misses an event,
OneCatch reads from the last committed cursor without resending the prompt. OneCatch shows tool approvals in the conversation.
It matches the Web event to the current session and tool call, then sends
only a one-time approval or denial. Answering in Web dismisses the local
card. Other input prompts and unavailable event streams still require Web.
Selecting a model via Web can update Dsh's own default selection.
The Web RPC format was tested with Dsh 0.3.0-rc.4.

Both use the same ACP client as Grok. Before sending the prompt the client
waits for each `session/set_config_option` acknowledgement. Dsh uses a JSON
provider/model pair for `model` and accepts `reasoning_effort`. Agy uses a
model ID and `thought_level`. Both report `configOptions` on session creation.
Inspection stops before the prompt. A temporary persistence root keeps dsh
inspection sessions out of the user's history.

Dsh's bundled ACP plugin can pin `deepseek-official` even when the user has
configured another route. A menu selection keeps the exact ACP provider/model
value. With no selected model, an explicit `acp` route in the user's
`profiles/acp/cordis.patch.yml` takes precedence over `agent-default-model`.
With neither override, the server chooses its own default.

To use an existing ArkCLI Agent Plan route over ACP, select
`arkcli-agent-plan` as the DeepSeek Harness provider and enter a model ID
offered by that route in Default Model (for example, `deepseek-v4.1-flash-1214`).
Leaving the model blank lets Dsh choose its default route as described above.
This setup requires no Dsh Web pairing.

For image turns Dsh 0.3.0-rc.4 decides `promptCapabilities.image` at
initialization. A later model selection alone cannot enable image input.
OneCatch supplies the selected provider/model to the ACP plugin through a
temporary `--patch` file and removes it when the process exits. The regular
session option checks still apply. A direct Dsh turn consumes only the
attachments of its selected inbox message, even after a failed launch.

Agy, Dsh and Grok use ACP image blocks with `mimeType` and base64 `data`
when advertised. Local text-only routes get a visible notice and managed
attachment paths. Dsh Web uses `mediaType` on `session/prompt` and reads
returned attachment references through `session/attachment` for the same
session. A Web rejection never triggers an automatic second submission.

The desktop loads returned image blocks from private files under
`onecatch/agent-images` in the user cache. Removing the files removes
those previews. Codex uses `localImage`, Claude uses stream-json image
sources, Pi uses positional `@file` arguments and Modu SDK uses
`PromptWithImages`. TRAE and the standalone Modu CLI retain path inputs.

Keel remembers explicit dsh thinking choices per worker and provider/model
in `keel-ui.json`, including an explicit `off`. Opening a conversation restores
its run profile first. Dsh model and effort changes keep the session. Reapplying
the same model on `session/resume` resets the effort in dsh 0.3.0-rc.4, so
OneCatch skips that option when the returned model already matches.

Direct Dsh tasks send one user message per ACP prompt. Queued instructions
run in order, each on the same session. A failed turn pauses instead of
automatically replaying a potentially recorded action. A new follow-up
does not prepend the original task even if launch failed before session creation.

The status panel for direct Dsh tasks counts OneCatch turns in the current
session. Input includes cache reads and writes. Reasoning is part of output
and shows a dash when no separate count is available. To restore older
turns, the desktop service reads local Dsh v4 compressed logs under
`DSH_HOME/sessions` (default `~/.dsh/sessions`). A completed turn must match
the session ID and fit inside the execution interval. This only enriches the
display, leaving both stores unchanged. Missing logs fall back to recorded
OneCatch events.

Dsh now owns session persistence. Old headless logs remain on disk and are
not imported into ACP.

Dsh maps the three sandbox levels to `read-only`, `workspace-write` and
`danger-full-access`. Agy uses `--sandbox` with default permissions for
workspace runs. Unattended approval requests are denied unless full access
was selected. Agy's plan mode cannot enforce a read-only filesystem, so
read-only runs return an error.

For interactive Agy runs (`UserInputHandler` set), OneCatch advertises ACP
`elicitation.form` in `initialize` and bridges `elicitation/create` requests
to OneCatch's interactive question cards (including single-select, multi-select,
and paired `*_other` custom answers), replying with `action: "accept"` or
`action: "cancel"`. Validated against `agy 1.6.4`.

## Local project registration

The engine resolves the local directory before running a task. Remote FS
staging paths and ephemeral helpers are skipped. No trust grants are added.

* Codex app-server lists projects by page and imports a missing root with a
  stable idempotency key before starting a thread. Older servers without
  project methods use cwd.
* OneCatch supports versions 2 and 3 of `DSH_HOME/storages/workspace.json`.
  Version 2 stores the path on the workspace. Version 3 uses the first
  directory resource of the workspace's default environment. OneCatch
  preserves the existing version and creates both records for a new v3
  workspace.
  Antigravity uses `~/.gemini/config/projects` and matches both plain folder
  and Git resources, including multi-root projects. These are local file
  formats checked against dsh 0.3.0-rc.4, 0.3.0-rc.5 and agy 1.6.4. An incompatible dsh
  registry stops registration so existing data stays intact. After Dsh opens
  or resumes a local session, OneCatch adds its ID to the matching workspace's
  `sessionIds` once, preserving existing order and user assignments. For new
  non-ephemeral local Antigravity runs, OneCatch resolves the matching project
  ID idempotently, allocates an empty project-bound conversation via
  `agy --project <id> --input-format stream-json --output-format stream-json`
  with EOF stdin (zero model turns), immediately records the session ID for
  idempotent retries/recovery, and runs the turn via `agy acp` `session/resume`.
  Subsequent turns and retries resume that session directly without creating a
  second conversation. ACP receives the working directory independently of
  project display names.
* Claude, Pi and Modu CLI store sessions under per-directory paths. OneCatch
  prepares those directories and leaves session creation to each CLI.
  Grok and TRAE receive the working directory when opening the session.
  Visibility in session-based lists depends on the CLI persisting a session.

## Adding another harness

Four edits, because everything else derives:

1. **`internal/domain/harnesses`** — one catalog entry: the harness's name,
   default command, effort and provider vocabularies, integrations, and whether
   it can resume. Task validation, settings validation, the engine's notion of a
   valid runtime, the desktop probe list, the worker's availability report and
   its `--<id>-binary` flag, and the whole settings UI all read this.
2. **`internal/usecase/agentrun/<name>.go`** — the adapter, implementing
   `agentrun.Runner`, or an `acpLaunch` if the harness speaks ACP. Register it
   in the `descriptors` table in `registry.go`.
3. **`internal/app/keel/assets/runtimeicons/<id>.svg`** — the mark. Register the icon in the native runtime icon loader and record provenance in `SOURCES.md`.
4. **`internal/app/keel/language.go`** — labels in both languages.

This shape exists because the earlier one failed. The same facts used to be
restated in task validation, settings validation, the engine registry, the
desktop probe list, and again in the frontend, and `grok` shipped registered in
the engine but missing from task validation — selectable in the picker, then
rejected with "task is invalid" the moment anyone used it.
`TestCatalogAndEngineAgree` now fails if a harness exists in one and not the
other, and the settings-page test fails if the UI special-cases a harness id
instead of reading its capabilities.

Process, protocol, and SDK details stay inside the adapter; orchestration,
persistence, remote execution, and the UI consume only normalized events.

Adapter tests replay captured harness output through the parser rather than
asserting against hand-written shapes. `ONECATCH_LIVE=1` runs the live smoke
tests, which spend real model quota and are excluded from the normal suite.

## TRAE CLI

Select **TRAE CLI** in **Settings → Harness**. The default executable is
`traecli`; an explicit binary path can be configured when it is not on PATH.
The adapter uses the CLI's existing login and configuration.

TRAE has an independent app-server transport, event decoder and approval handler,
validated against `traecli 0.207.1` protocol schemas. It supports streaming
messages, tool results, token usage, approvals and thread resume. Each turn owns
a fresh process and resumes explicitly; no Codex adapter code is used.
Model discovery uses TRAE's `model/list`, preserving `configName` as the value
passed back to the server (its `model` field can be a display alias). Reasoning
levels and context sizes are read per model. The model menu displays the load
snapshot and queue size when provided; missing queue size is not treated as zero.
During a turn, `queue/status` notifications update a visible timeline entry with
queued, waiting or ready state, optional queue position and backend message.
Notifications arriving before the turn/start response are retained and replayed.
Skill discovery uses `skills/list`.
Remote workspaces, service tiers and maximum-context overrides are not exposed
because their compatibility has not been established. Account usage uses TRAE's
`model/internalUsage/read`: weekly usage percentage, remaining/total basic quota,
exhaustion state and reset time. Daily token details are read independently from `~/.trae/cli/sessions` and
labeled as device history: input, output, cache read/write and reasoning.
Cumulative session counters are differenced by local calendar day; duplicate
snapshots and copied histories are excluded. Cache/reasoning subsets are not
added again to the total. If the quota endpoint fails, local history remains
available with a warning. Missing quota readings are never treated as zero.

`TestTraeRealAppServerCatalog` verifies the installed binary without starting a
model turn. `ONECATCH_LIVE=1 go test ./internal/usecase/agentrun -run TestLiveTraeAppServer -v`
checks a real read-only turn and a cold session resume, and consumes model quota.
Set `ONECATCH_TRAE_MODEL` to override the local default model for this test.
