# 自主团队模式

侧栏顶部「工作台 / 自主团队」切换两种工作方式。工作台保留项目、对话、文件、终端和工作流编辑；自主团队管理目标、例行任务、待处理事项和最近结果。切换不停止任务，工作台和团队新建表单各自保留草稿；模式选择保存到 `keel-ui.json`。

## 使用

1. 在工作台添加项目、配置 Harness，也可以从主会话的项目菜单添加项目，从侧栏底部进入设置。
2. 切换「自主团队」，从标题栏「…」选择「新建目标」，填写名称、任务说明、项目、执行策略、权限和频率。
3. 默认「协调执行」可以委派子任务。「独立执行与自检」由同一 Agent 规划、执行和复核。「直接执行」也接受普通文本结果。选定团队成员后使用该成员的 Agent 和模型，也可选择「手动选择 Agent」。工作台的 DAG、自定义模板和项目 YAML 不参与团队执行。
4. 从「自主团队」左侧栏的「例行任务」或右上角「… → 例行任务」进入，调整开关和运行时间。
5. 在「待处理」查看暂停、失败、派发错误和运行中的提问/审批；「处理 / 继续」打开原对话，通过已有提问卡或后续消息介入。也可在任务对话的授权卡片上直接选择「允许一次」或「拒绝」。
6. 「暂停调度」停止新增派发和 CI 自动检查，不取消已派发的任务；「停用」只停用对应目标的后续调度。「移除目标」不删除历史任务。最近 20 次派发关联保存在目标中，卡片展示最近 5 次入口，完整对话从团队页进入。
7. 在手机完整对话中点「中断」或「… → 取消任务」，也可以在电脑端任务卡片、任务概览或完整对话中点「取消任务」。运行中的任务在执行器退出后从「取消中」变为「已取消」。排队或等待中的任务可直接取消。取消会清空这次派发中已排队的追加指令，保留对话记录和未发送的草稿。可以在原对话中手动继续。其他任务、已独立派出的子任务和后续例行计划不受影响。取消不会撤销已经执行的操作。
8. 要修改单条待发送的追加指令，在手机上点消息气泡或旁边的未读圆圈，选择「编辑」「复制」或「撤回」。在电脑完整对话的「待发送队列」中也可以操作。编辑保留原有附件和顺序。撤回单条消息不会中断当前执行。已发送的消息在手机上可长按选中复制，修改要求请另发一条追加指令。初始目标、调度器唤醒和审批决定不提供队列编辑。

默认由桌面进程调度；有托盘时关闭窗口仍按原生命周期常驻，退出后可由已启用的独立服务继续调度。重开恢复例行计划和已持久化的 CI 等待。退出中断的 Agent 运行不会被悄悄重新执行，请先在团队详情核对结果。后台服务由用户按需安装。

## 在服务器配置团队并连接手机

服务器安装 Bun 和需要的 Agent CLI，用启动服务的系统账号完成登录。可在仓库根目录构建无界面版。以下命令使用同一数据目录，配置命令执行后退出，只有最后的 `serve` 会启动调度和手机服务。

```bash
go build -tags onecatch_headless,onecatch_worker -o onecatch ./cmd/app
DATA="$HOME/.onecatch-server"
./onecatch project add --data-dir "$DATA" /srv/my-project
./onecatch project list --data-dir "$DATA"
./onecatch team config --data-dir "$DATA" --autonomy onboarding --max-active 2
./onecatch team member list --data-dir "$DATA"
./onecatch team models --data-dir "$DATA" --harness trae
```

将下面的 `MODEL` 替换成上一步返回的 `models[].model`，将 `PROJECT` 替换为项目列表里的 ID。不同账号和版本的模型目录可能不同。成员配置允许手填模型 ID，保存时不会调用模型验证可用性。

```bash
MODEL='替换为模型 ID'
PROJECT='替换为项目 ID'
./onecatch team member set --data-dir "$DATA" --id lead --harness trae --model "$MODEL"
./onecatch team member add --data-dir "$DATA" --id quality --name 质量检查 \
  --profile '检查测试覆盖和回归风险，给出验证证据' --harness trae --model "$MODEL"
./onecatch team goal add --data-dir "$DATA" --project "$PROJECT" --member quality \
  --title '检查最近提交' --prompt '列出需要补充的测试' --sandbox read-only
./onecatch team routine add --data-dir "$DATA" --name 项目日报 --project "$PROJECT" \
  --every 'weekdays 18:00' --prompt '汇总当天的提交和待跟进问题' --harness trae --model "$MODEL"
./onecatch team routine list --data-dir "$DATA"
./onecatch serve --data-dir "$DATA" --pair
```

在可信局域网或私有 VPN 内，用 OneCatch 手机客户端输入服务器的 HTTPS 地址，核对证书指纹并输入一次性配对码，切换到「自主团队」。`serve` 默认监听所有接口的 9232 端口，并共享该目录的全部可见项目和任务。应限制可访问该端口的设备。后续启动可省略 `--pair`，无需另启 `team-daemon`。长期运行时让进程管理器使用相同的账号、数据目录和 PATH，避免将配对码写入长期日志。

服务运行期间，可在服务器另一终端或 SSH 会话中设置同一个 `DATA` 后继续管理。手机可查看任务、发消息和处理审批。成员和规则配置使用服务器 CLI。

```bash
./onecatch team status --data-dir "$DATA"
./onecatch team config --data-dir "$DATA" --autonomy assisted --max-active 3 --judge=false --auto-briefing=false
./onecatch team member set --data-dir "$DATA" --id quality --enabled=false
./onecatch team member set --data-dir "$DATA" --id lead --model=
./onecatch team routine set --data-dir "$DATA" --name 项目日报 --every 'weekly FRI 17:00' --enabled=true
./onecatch team routine set --data-dir "$DATA" --name 项目日报 --enabled=false
./onecatch team goal list --data-dir "$DATA"
./onecatch team pause --data-dir "$DATA"
./onecatch team resume --data-dir "$DATA"
```

- 自主等级可选 `onboarding`（谨慎）、`assisted`（辅助）、`autonomous`（自主）。`pause` 停止新增派发，已运行任务继续执行。
- 指定成员的目标在派发时读取成员的 Harness 和模型。例行任务有独立的配置。新建规则默认沿用协调员的 Harness，模型默认由该 Harness 决定。成员和规则切换 Harness 时会清空旧模型，也可同时用 `--model` 指定新模型。用 `--model=` 恢复默认。
- `routine add` 新建并启用规则，省略项目时在团队目录执行。`routine set` 按名称更新，支持 `--prompt`、`--project`、`--harness`、`--model`、`--every` 和 `--enabled`。修改写入团队的 `settings.json`，保留原 TOML。规则按服务器本地时区执行。内置的用量统计等纯代码任务不会调用模型。
- 命令输出 JSON，使用 `onecatch team --help` 或 `onecatch team routine set --help` 查看选项。

## 例行任务

例行任务使用 [Noop e58cbdf](https://github.com/huacnlee/noop/tree/e58cbdf130dfb0d5e63db6e87ff0f2d2f0f5b2b8) 的模板和调度代码。需要本机 Bun，应用会查找 PATH 和 `~/.bun/bin/bun`。首次打开例行任务页面或后台调度时，在 OneCatch 数据目录的 `team/noop/data` 初始化独立配置。不会导入或改写 `~/.noop`。旧版周期目标继续由原团队调度器管理，可在「全部任务」查看和停用。

新安装包含 7 条配置规则和 3 条内置规则，默认均关闭。列表显示规则名、角色、说明、运行时间和开关。时间下拉包含 15 分钟、30 分钟、1 小时、2 小时、6 小时、每天，以及当前配置的特殊时间。修改立即保存至 `settings.json`，按名称覆盖 `config.toml`。未显式设置 `enabled = false` 的规则默认启用。固定时间按本机时钟计算，首次仅在计划时间后的一小时内触发，之后按上次执行时间判断补跑。

**启动前请了解默认行为。** 规则可能调用已配置的模型并消耗额度。`learn-ceo` 每天 04:00 扫描本机 Claude 和 Codex 历史，在 `team/noop/learn` 生成脱敏摘要交给学徒，脱敏无法保证去除所有隐私内容。`security-check` 每周检查本机，`usage-report` 由代码计算并发到主会话，`discord-digest` 仅在 Discord 已启用且有变化时触发。需要原版 CLI 的命令仍须本机有对应工具。

### 创建自定义例行任务

在「自主团队 → 例行任务」点击「添加例行任务」，填写名称和任务内容，选择执行项目和运行时间，点击「保存并启用」。默认每天 09:00，可以改为工作日、每周指定一天或固定间隔。Harness 默认选中团队协调员当前使用的运行环境，也可单独选择。切换 Harness 后会重新读取模型列表并重置为「默认模型」。保存时将所选 Harness 写入团队目录的 `config.toml`，手动指定模型时才写入模型 ID。留在「默认模型」时按该 Harness 的默认设置执行。按间隔运行的规则可能在下次调度检查时立即生成任务。任务仍遵循团队审批策略。

「执行项目」默认是「团队级（不指定项目）」，工作目录为团队数据目录。选择本地项目时，规则的 `repo` 保存项目 ID。自主团队在该目录执行，最多使用工作区访问。默认访问权限为只读或规则指定只读时，任务以只读方式运行。项目或目录不可用时会停止派发，避免误用其他目录。

项目会话和日志保存在 OneCatch 数据目录的 `team/projects/<项目 ID>/sessions/` 下，`team/session-index/` 只记录项目归属。团队级会话及旧版会话保留在 `team/sessions/`。工作台的任务、队列和工作流不参与执行。

也可以在对话中创建。

- 在「自主团队 → 主会话」直接说「每周三 15 点帮我整理团队日志中仍未解决的客户反馈，列出待跟进事项」。主会话派发一次配置任务，由 Agent 在团队目录的 `config.toml` 中添加 `[[routine]]`。需要写入权限。保存后由 Noop 调度器执行后续计划。
- 也可以等 `workflow-coach` 主动建议。它默认在工作日 10 点运行，资料不足时会先询问你的工作习惯。首次批准运行教练和同意某条具体建议是两次独立的决定。收到建议后，选择同意或「暂时不需要」，原任务会带着你的回答继续。教练按原版提示在你同意后写入规则。

在「自主团队 → 例行任务」查看结果、调整时间或关闭规则。配置任务结束后，已打开的列表会刷新。关闭开关不会中断已派发的任务。

同一例行任务按项目、规则名和执行成员匹配上次运行。每次触发都有独立的 Noop 任务编号和执行记录。上次成功结束且没有待发消息，工作目录、执行策略、Agent 和权限也保持一致时，OneCatch 会复用上次的原生会话 ID。切换模型或恢复默认模型都沿用该会话。创建规则时的配置会话与实际执行会话分开。这个跨周期复用行为由 OneCatch 提供。

也可以手动编辑同一份 `config.toml`，重新进入页面查看。下面的规则每 30 分钟检查一次。

```toml
[[routine]]
name = "review-open-items"
agent = "lead"
every = "30m"
readonly = true
prompt = "阅读团队日志，汇总尚未解决的待办。"
```

`signal` 会以本机用户身份执行 shell 命令，只使用可信的配置。规则生成的任务通过 OneCatch 团队队列执行，使用 OneCatch 的权限、会话与工具审批机制。原版的空闲建议由已有的团队逻辑处理。这里没有启动 Noop 云同步或外部常驻进程。使用报告统计独立目录中的任务记录，不包含工作台历史。

源码位于 `internal/service/nooproutines`，保留上游 MIT 许可。在该目录运行 `sh generate.sh /path/to/noop` 可以从固定提交重新生成嵌入脚本和模板。测试使用隔离的临时目录与合成会话，执行 `go test ./internal/service/nooproutines ./internal/service/desktop ./internal/usecase/team ./internal/app/keel -run 'TestOriginalRules|TestLearnWithSyntheticHistory|TestNoopRoutineQueue|TestNoopCoachCreation|TestBrainSchedule|TestRoutineRefresh|TestTeamRoutineControls' -v`，没有 Bun 时相关测试跳过。

## 等待 GitHub Actions

团队 Agent 可以返回以下等待条件。

```json
{"verdict":"wait","summary":"实现已完成，等待 CI 后继续检查结果","wait":{"kind":"github-actions","url":"https://github.com/OWNER/REPO/actions/runs/123"}}
```

等待条件随团队会话保存，运行暂停，Agent 当前轮次结束。团队调度通过本机 `gh api --hostname github.com` 查询状态，检查间隔为 5、10、20、40 分钟并封顶。第一次进入等待立即检查；检查不调用模型。需要本机安装并登录 `gh`，且账号有目标仓库读取权限。错误保留在卡片，不当作 CI 通过。

CI 状态 `completed` 只表示结束，不表示成功。恢复消息明确要求原会话读取结论和日志，失败时继续修复。检查只接受固定格式的 Actions、PR 或部署 URL，通过参数数组执行固定命令，不执行 Agent 返回的任意 shell。PR 关闭（含合并）或部署进入终态时同样恢复，恢复后仍须核对实际结果。

人工决定使用 `ask_human`，CI 完成不能代替用户回答。等待 CI、委派子任务和等待决策时，已结束的 Agent 轮次会释放团队并发名额。工作台的等待仍由用户手动恢复。


## 全局主会话与自主交付

桌面主会话默认显示「全局」。主脑可以看到已添加、未隐藏的本地项目。试着输入「对照 Alpha 服务和 Beta 客户端，分别检查接口兼容性，按项目汇报」。主脑可一次派发多个任务，每个任务只绑定一个项目。单轮最多处理 8 个操作。目标不明确时应先询问，只有一个可用项目时可直接使用。选择具体项目会设置默认项目，消息中明确点名的其他项目仍可单独派单。手动新建目标的项目选择不会改变主会话范围。

在全局主会话的「…」菜单中选择「巡检全部本地项目」可以立即逐项目发起只读检查。已在巡检或等待答复的项目会提示跳过。远端文件系统项目和隐藏项目不参与全局派单。服务器上的仓库需要先添加到运行调度器的服务器。

### 开启项目交付

1. 进入「设置 → 自主团队 → 成员」，确认工程师和审查员都已启用，且各自的 Agent、模型和登录状态可用。
2. 在「自主与调度」将自主等级选为「自主」。通过主会话交代明确的开发目标，选择「工作区访问」即可。普通问答、只读检查和单独要求 Review 不会自动发布已有改动。
3. 在同页「项目交付 → 适用范围」保留「全局默认」，只需设置一次。两个开关初始均关闭，开启后适用于当前和以后添加、未隐藏的本地项目。主会话中选中的项目不会改变这里的设置范围。
4. 只有需要例外的项目才要单独选择。首次修改时，项目会复制两项全局值，再应用本次修改。之后两项均独立保存，包括显式关闭。已有项目配置也按例外保留。选择该项目并点击「恢复跟随全局」可移除例外，立即采用当前全局设置。

| 开关 | 开启后的行为 |
| --- | --- |
| 巡检后主动修复 | 还需启用「闲时幕僚长巡检」。空闲时每隔至少 12 小时轮换巡检一个本地项目。幕僚长只读查证，按提示选择至多一个有证据、可复现的低风险问题交给工程师。工程师获得工作区读写权限。24 小时内同项目同标题的重复修复会被跳过。是否低风险由模型判断，请只对可信项目开启。 |
| 自动创建 GitHub PR | 新派发的开发任务使用独立 Git 工作树。审查通过后由调度器提交、推送功能分支、创建 PR 并跟踪 CI。不会自动批准或合并。 |

服务器 CLI 使用同一个数据目录。以下示例为所有跟随全局的本地项目启用主动修复，保留人工发布。若只想为某个项目授权，将 `--global` 换成 `--project "$PROJECT_ID"`，项目 ID 可通过 `onecatch project list` 查看。

```bash
./onecatch team config --data-dir "$DATA" --autonomy autonomous --auto-briefing=true
./onecatch team config --data-dir "$DATA" --global --proactive=true --auto-pr=false
./onecatch team status --data-dir "$DATA"
```

确认允许自动推送时，可用 `--global --auto-pr=true` 开启全局 GitHub PR。调度器在派发新开发任务时检查本机的 Git 推送地址。未识别出单一 GitHub.com `origin` 的项目跟随全局时在原工作区开发和审查，不自动创建 PR 或 GitLab MR。项目单独开启 PR 时仍严格检查远端，配置不符会停止。已有本地任务不会因后来开启 PR 而自动发布。

可用以下命令单独关闭某项目的两个开关，或恢复跟随全局。`team status` 的 `deliveryDefaults` 显示全局设置，`deliveryPolicies` 只列项目例外。空对象表示两项均关闭。

```bash
# 单独关闭
./onecatch team config --data-dir "$DATA" --project "$PROJECT_ID" --proactive=false --auto-pr=false

# 恢复跟随全局
./onecatch team config --data-dir "$DATA" --project "$PROJECT_ID" --inherit-delivery
```

指定其他成员实现功能时，`team goal add` 可加 `--implementation --sandbox workspace-write`。调度器需要由桌面客户端、`serve` 或 `team-daemon` 持续运行。

### 审查、返修与 CI

- 工程师的单次可写开发任务，以及主脑标记为 `implementation` 的单次可写任务，在完成后派发独立的只读审查会话。审查员需要明确返回 `team.review` 为 `approved` 或 `changes_requested`。缺少明确结论会停止交付。普通会话事后报告 `team.changed=true` 可触发本地审查，不能补授自动发布权限。
- 独立审查只读检查本地差异和已有测试证据，不重跑测试或构建。超出只读权限的工具请求会直接拒绝，不弹出审批。缺少关键证据、无法判断时，审查员仍需说明问题并请求人工判断。开发和返修阶段保留原有审批流程。
- 审查发现问题或 CI 失败时，工程师获取原目标和反馈，修复后再次独立审查。每次交付最多自动返修 3 轮。暂停、权限变化、缺少成员、工具执行失败或达到上限时，请在主会话和任务列表查看进展。单独开启「失败后自动诊修」不代替此流程。
- 启用 PR 前请确认存在单一 GitHub.com `origin`，拉取与推送地址相同，已登录 `gh`，Git 凭据、提交身份、仓库钩子均可用。基线使用本机 `origin/HEAD`，请保持远端跟踪引用为最新。独立工作树在 `<data-root>/team/delivery/` 下，不带入原工作区未提交的改动。未启用 PR 时直接在项目工作区开发。
- 仅提交工程师已暂存且通过审查的变更。存在未暂存或未跟踪文件、分支变化、审查后的内容变化等情况时不会推送。交付分支为 `onecatch/delivery_…`，返修沿用同一分支和 PR。首次检查约在 1 分钟后，随后每隔 5 分钟检查一次，每轮最多 12 次。无检查结果不会当作 CI 通过。已关闭或更换提交的 PR 停止跟踪。工作树保留供核对，使用完可以按常规 Git 工作树流程清理。


## 本地团队协作

团队模式默认打开「主会话」。左侧栏按「待你决定」「进行中」「排队」「最近」列出请求和任务，排队和最近可以折叠，最近展示六项。点击请求可单独审批。已有对话的任务直接打开对话，尚未创建会话的任务先显示任务详情。点击左上角返回箭头可回到打开任务前的页面。比如从「全部任务」进入对话，返回时仍保留原来的筛选条件。

点击对话右上角的「任务概览」可查看原始请求、调度信息和最新进展。宽窗口在右侧显示概览，窄窗口在对话上方显示。点击「收起概览」或面板的关闭按钮即可收起，草稿和队列会保留。

「全部任务」列表优先展示最新进展，在「更多」中可根据任务状态编辑、重新运行、停用或移除目标。主会话和不同执行的追问草稿各自保留。标题栏「…」还提供例行任务、添加项目、跳到最新、全部已读、幕僚长巡检、暂停或恢复调度。团队设置在主区域内打开，成员行上的模型按钮可编辑成员配置。

任务执行时追加的消息会显示在对话输入框上方的「待发送队列」中。队列按等待顺序显示消息和附件，每条消息开始执行时移入对话记录。左侧栏的「排队」统计等待调度的任务，不包含任务内的追加消息。

团队目标、成员、决策和频道时间线存入本机 `team.json`。独立执行记录存放在 `team/sessions/`。模型是否联网取决于所选 Agent。

- **主会话与对话主脑（Team Brain）**：默认首页为安静的团队时间线，只呈现你的消息、团队助手回复、任务完成/失败结果简报。点击顶部「待你决定」提醒可展开权限请求、团队决定和待批准提案。直接在底部输入框说话即可交代目标、询问进度、调整例行任务、触发幕僚长巡检、管理工作主题频道或分类保存记忆；存在唯一待处理决定时，直接回复 `A` / `B`（或 `<决定ID> <回答>`）可跳过模型秒级提交并恢复原任务。侧栏展示简报和工作主题的未读数与待决定数量，支持一键「全部已读」。
- **简报（Briefing）与噪声反馈**：侧栏「简报」页只汇总老板亲自交代的结果、待处理决策以及成员主动标记的重点（`risk` / `milestone` / `blocker`，每成员每天最多 2 次，例行任务仅允许 `blocker`）。老板对重点标记点击「不重要」会自动扣减该成员次日提醒配额，点击「有帮助」则恢复配额。
- **工作主题频道（Work Channels）**：按工作主题而非仓库名聚合任务、结果和决策卡，支持主脑/Agent 自动归类、编辑主题目标、归档/恢复、7 天无活动静默标记，并自动镜像为 `<data-root>/team/channels/<slug>.md`。
- **比例原则、幕僚长与决策去重**：默认策略「协调执行（`team_lead`）」遵循比例原则——小事一步闭环，复杂任务按需 `delegate` 拆子任务并行；内置只读「幕僚长巡检（`team_chief_of_staff`）」支持手动一键或闲时（无活跃任务且满 12 小时）扫描项目现状、失败任务与 PR/CI，整理 1–5 项候选菜单发到频道决策卡，勾选后自动派发。同一任务重问刷新原卡片不叠多卡；新幕僚长菜单自动覆盖关闭过期旧菜单，且影子 Judge 永远不介入菜单卡。
- **分层记忆与每日快照**：记忆分为「当前重心（Focus）」「工作原则（Principles）」「品味偏好（Taste）」「经验教训（Lessons）」四层按优先级注入任务与主脑；已确认记忆自动原子镜像到 `<data-root>/team/memory/{focus,principles,taste,lessons}.md`，并保留最近 14 天的每日快照。
- **硬门控（Hard Gates）与决策临时解锁**：自主团队写权限任务默认锁定删库、密钥修改、`pkill` / `killall`、`rm -rf /` 或 `~`、`git push --force`、推送 `main/master`（全 refspec 变体）、合并/批准 PR、创建 Release 与发包动作（Claude Code 通过 `--disallowedTools` 物理限制，支持在设置中追加永久自定义禁令）。决策卡支持勾选「同时临时解锁本次硬门控」，仅对本次答复紧接的一个 Agent 轮次放松可批准门控，永久禁令与自定义禁令永不解锁。
- **休眠补偿卡死守护**：团队调度在每次 Tick 检测运行中任务停滞时间时自动补偿宿主机合盖休眠时钟跳变，避免唤醒误报；真正超过 45 分钟无进展的活跃任务会在频道和简报发出一次安静提醒。
- **成员**：预置协调员、幕僚长、工程师、审查员、研究员；可在「团队设置 › 成员」编辑名称、职责、Harness、模型和启用状态。新任务注入成员与已确认记忆，运行中的会话不改配置。
- **委派归属** 优先使用子任务的 `memberId`。幕僚长巡检菜单应按 `1. [engineer] 修复问题` 的格式列出候选项。收到 `1（推荐）` 或 `1, 3（推荐）` 等答复后，按所选编号的顺序返回子任务。若漏填成员，调度器只在紧接该次决策、选项和任务数量相符且成员信息不冲突时，使用菜单中对应的成员。其余没有指定成员的普通委派交给协调员。成员停用或不存在时，任务会停下来等待处理，子任务不会因此扩大权限。
- **历史署名** 主会话、任务侧栏和详情使用同一份成员记录。历史完成通知中只有“团队”时，客户端按同一任务和会话的成员信息显示。没有明确记录的任务显示“未指定成员”，不改写历史数据。

- **子任务**：团队 Agent 返回 `delegate` 和 `team.followups` 后暂停父会话，子任务沿用同一项目和权限上限。完成或拒绝后，结果汇总回原父会话。失败/暂停的子任务需要先处理；不会当作成功。每条报告最多 8 个子任务、嵌套最多 4 层、总目标最多 2000 个；重复读取报告不会重复创建。
- **自主等级**：谨慎模式要求确认所有 Agent 提案；辅助模式自动执行只读提案；自主模式自动执行目标范围内的提案。默认谨慎，并发派发上限默认 2，可设 1–16。等级不会提升沙箱或替代工具审批。排队任务也占派发名额。
- **记忆**：Agent 的 `team.lessons` 先成为待确认提案；确认后按项目、成员范围注入后续任务。可手工添加、编辑、删除，审计保存变更。最多 200 条；审计保留最近 500 条。
- **决策**：`ask_human` 可以带选项和建议，在收件箱回答并恢复原暂停轮次。过期问题不能回答后来的暂停；工具审批继续由原对话处理。已回答决定作为同项目后续任务的背景。
- **影子裁决**：在调度设置中可选开启，额外运行一次只读 Agent，参考项目和已确认的历史决定给出建议，并统计与人工回答的一致性。默认关闭。可以授权自主模式复用特定答案；晋级须由用户决定。

示例：

```json
{"verdict":"delegate","summary":"先独立检查测试与文档","team":{"followups":[{"title":"检查测试","prompt":"检查当前变更的测试覆盖并报告缺口，不重复实现主任务","memberId":"reviewer"}],"lessons":["项目测试需要使用固定测试数据库"]}}
```

「直接执行」接受普通文本结果。需要动态协作时使用「协调执行」。团队任务仅在本机派发。

## 本机运行与管理

- 在「项目频道」选择项目和权限，可以发送目标、留言及打开成员任务。最近五条同项目留言会作为新任务背景。「团队周报」按 UTC 自然日统计近两周的派发、完成、失败和决定，可从该页配置每周只读项目巡检。
- 在「自主团队 → 记忆」选择项目，点击「同步偏好到 AGENTS.md / CLAUDE.md」会更新项目根目录已有的 `AGENTS.md` / `CLAUDE.md`（均不存在时仅新建 `AGENTS.md`）中的 OneCatch 标记段。同步内容包括适用于该项目的已确认全局记忆、项目级记忆及项目经验教训；其他段落保留。
- 在决策收件箱对已由本人回答的问题授权复用。自主模式下，同一目标的问题、选项和影子建议与授权记录匹配后可自动继续。修改目标清除其复用授权。此功能仅处理团队决定。工具审批沿用原对话。
- 系统按可用 CPU 数限制新派发。在 Linux 额外检查负载和可用内存，低内存时暂缓派发。对失败任务可直接启动项目诊修，设置页可开启每轮失败后自动诊修一次，使用原目标的沙箱权限。
- 独立运行使用 `onecatch team-daemon --data-dir /path/to/data`，应与桌面使用同一数据目录。支持 Linux 用户 systemd 和 macOS LaunchAgent：`python3 build/team/install-service.py install --binary /absolute/path/to/onecatch`，自定义数据目录时追加 `--data-dir`；卸载使用 `python3 build/team/install-service.py remove`。运行期间由后台服务优先调度，通过带令牌的本机回环连接处理后台 Agent 的交互回复。停止服务后桌面恢复调度。
- 团队 Agent 可返回 `github-pull`，URL 为 `https://github.com/OWNER/REPO/pull/ID`，或 `github-deployment`，URL 为 `https://api.github.com/repos/OWNER/REPO/deployments/ID`。检查使用本机已有的 gh 登录权限。

## 实现边界

- `internal/domain/team`：目标、周期、执行关联和校验。
- `internal/usecase/team`：调度、去重、暂停、等待退避；通过 Repository / Executor 接口工作。
- `internal/repo/team`：`<data-root>/team.json` 原子写入，复用进程锁保护读改写与跨客户端派发。
- `internal/service/teamrun` 管理团队策略、持久化队列、会话和事件日志。`team/pending/` 只索引待执行和执行中的会话。`team/leases/` 下的进程锁防止桌面与后台服务重复执行同一会话。
- `internal/service/desktop/team.go` 负责本地项目与 Agent 权限复核、下发 Agent 请求、收集团队结果和检查 CI。
- `internal/app/keel/team.go`：模式切换、团队列表、表单和异步刷新。

派发前先保存 reservation，再创建任务、保存任务关联，最后入队。创建和入队不是跨仓库事务：如果在其中崩溃，显示需要检查的派发记录，不盲目重试以免重复执行。重新执行失败任务前，先处理或取消已有运行。

在主会话的权限菜单或新建目标时选择「完全访问」，可让执行任务的 Agent 联网、修改工作区外的文件，并跳过常规工具审批。只对可信任务开启。图形界面默认仍为「工作区访问」。命令行 `team goal add` 默认只读，可用 `--sandbox full` 开启完全访问。主脑不能自行提升权限，幕僚长巡检和影子裁决保持只读，团队硬门控仍生效。

已有任务可以在电脑完整对话或手机「会话权限」里切换。运行中开启「完全访问」会立即放行该会话正在等待和后续的常规工具审批。已启动进程的沙箱参数在下一轮更新。收紧权限需等本轮结束。正在取消时无法切换。运行中或暂停时切换只影响当前会话，不会修改原目标的权限。

团队执行前重新检查本地目录、已启用的 Agent 和权限上限。团队仅支持本地项目。团队保留旧的 `workflowId` 字段以兼容目标数据，只在自己的策略表里解析。新会话以 `ts_` 开头，不生成工作台任务、工作流定义或运行记录。

两边可以同时操作同一项目，互不占用对方的队列和并发名额。项目目录仍是共享的，同一文件上的并发写入可能冲突。需要文件级隔离时可使用不同的检出目录。

升级后，旧版团队对话只读。原来处于执行、等待或失败状态的旧任务会提示核查，确认旧执行已停止后可在团队里重新运行。旧版自定义工作流不能直接用于新团队执行，请先在团队目标中选择执行策略。旧文件留在原处，不自动迁移或重放。

UI 通过 `core.UpdateIf` 在帧锁内处理更新，未变化的快照不请求重绘。完整对话增量读取日志，返回时保留原工作台会话。

## 主会话与任务续聊

桌面和移动端共用宿主的主会话。主脑只读，按项目、工作目录、Harness 和运行环境在 `team/brain/` 保存原生会话 ID。修改模型、恢复默认模型或重启宿主都可以继续。未选项目时单独保存，不把 OneCatch 数据目录注册为原生项目。另一端正在处理同一会话时会提示稍后重试。主脑每轮仍接收最新团队状态和最近消息，以反映任务结果及直接提交的决定。

主脑从 `59c91cd`（2026-12-26）起曾使用临时会话，每次只附带最近 10 条频道消息，每条至多 200 字。升级后第一次调用会建立持久会话，旧临时会话无法按 ID 接续。只读限制保持不变，例如不支持只读的 Agy ACP 可用于工作区读写的成员任务。

新目标、独立委派和自动修复各自执行。要延续某个成员看到的完整上下文，在该任务中追加指令。用户决定、子任务汇总和等待唤醒都回到对应任务。主脑和成员任务收到 `started` 即保存原生 ID，即使本轮中断也能在下次手动追问时使用。不会自动重放被中断的指令。

### DSH 会话被占用

其他进程持有 DSH 会话的写锁时，ACP 会拒绝 `session/resume`。团队任务只有在确认本轮尚未发出提示词时才会自动重试。原指令和附件留在队首，恢复时沿用原会话和轮次。等待期间不启动 Agent，任务仍计入排队数。调度器依次至少等待 5、15、30、60、120 秒，仍被占用就暂停。取消任务会停止重试。

在其他窗口结束对同一会话的操作后，在电脑端任务对话点击「重试原消息」。旧版已报 `dsh_session_busy` 的任务也可手动恢复。恢复旧记录前会核对原会话、轮次和日志，保留原文和附件，不推断旧日志没有记录的临时授权。如果日志不完整或已有本轮执行记录，请先核对 DSH 中的实际进展。不要删除锁文件或把同一条指令另发到新会话。

## 验证

### DSH 恢复回归（2026-12-31）

幕僚长巡检截图同时出现只读策略提示和会话占用。团队日志的第 8 轮只有汇总指令，14:42 恢复失败。DSH 本地记录有 7 次完整的开轮和结束，没有第 8 轮。当时的持锁进程未能确认。用本机 DSH 的两个独立 ACP 进程在临时目录复现写锁冲突，释放后可以恢复同一会话，未发送模型请求。

`TestDshResumeAfterLeaseRelease` 用模拟 ACP 验证队列重启后两次恢复只发出一次提示词。`TestDshResumeStopsAndRetriesManually`、`TestDshResumeSafety` 和 `TestLegacyDshRetryRequiresUndeliveredTurn` 覆盖退避上限、手动恢复、取消、执行中崩溃和拒绝重放。`TestDshResumeResponseIdentity` 检查错误会话 ID 和迟到的重复回执。`TestTeamDshRecoveryBanner` 检查桌面提示和按钮。另用该会话副本在暂停调度的离屏桌面测试中点击重试，确认第 8 轮原文重新入队且草稿保留。未在安装客户端重发真实任务。

### 团队模式通用回归

```sh
go test ./internal/domain/team ./internal/service/teamrun ./internal/domain/workflows ./internal/usecase/workflows ./internal/usecase/team ./internal/repo/team ./internal/service/desktop
go test -race ./internal/service/teamrun ./internal/usecase/team ./internal/repo/team ./internal/service/desktop -run 'TestQueueRecovery|TestInterruptedSession|TestTeam|TestWait|TestRecurring|TestOneShot|TestDispatch|TestInterruptedDispatch|TestReservation|TestConcurrentSchedulers|TestStoreReopen|TestRunAndDelete'
go test ./internal/app/keel -run 'TestTeam|TestDesktopHeaderNativeDragHitRegion'
ONECATCH_KEEL_PREVIEWS=/tmp/onecatch-team-preview go test ./internal/app/keel -run TestRenderTeamPreview
```

使用临时项目与测试 Agent 验证工作台和团队同时运行、队列推进、决策恢复、等待检查、历史归档过滤、进程锁和中断恢复。离屏测试覆盖团队页切换、归属和草稿隔离。尚未验证真实安装客户端和远端 GitHub CI。

### 主脑和成员任务回归

```sh
go test ./internal/service/desktop ./internal/service/teamrun -run 'TestTeamBrainResumes|TestTeamSessionPersistsStarted|TestResumeRoutineAcrossDispatches' -count=1
go test -tags=conformance ./internal/service/desktop -run '^TestCodexSettingsResumeConformance$' -v -count=1
```

第一条用模拟运行器检查 8 个 Harness 的请求参数和中断恢复。第二条使用本机 Codex CLI 和本地模拟模型，验证主脑与工作台隔离，以及主脑切换模型、恢复默认模型时的原生 ID。未安装 Codex 时跳过。

### 真实 Agent 续聊与隔离验证

默认跳过。显式开启会使用本机 CLI 登录凭据并消耗模型额度，CLI 可能保留会话和临时项目记录。测试要求 Agent 不调用工具、不修改文件。Codex 和 DSH 使用只读模式，Agy 的 ACP 接口不支持只读，使用临时项目的工作区写权限。

```sh
ONECATCH_LIVE_TEAM=codex,agy,dsh go test ./internal/service/desktop -run '^TestLiveTeamHarnesses$' -v -count=1 -timeout=4m
```

本次使用 Codex 0.180.0、Agy 1.6.4 和 DSH 0.3.0-rc.4 在同一临时项目创建三个团队目标。第一轮各自记住不同的随机标记，第二轮不再提供标记，要求取回并追加 -OK。六次调用全部通过，共 28.09 秒。三个团队会话 ID 各不相同，各自续聊时原生会话 ID 保持一致。临时工作台的任务、工作流定义和排队项均为 0。此次未同时运行真实工作台任务，也未验证文件写入。

## 运行与排查

单轮任务的 CI 恢复与子任务汇总合计最多自动唤醒 6 次，防止 Agent 反复等待同一个已结束的 CI 而无限续跑。达到上限后显示待处理事项；停用目标后重新启用可显式重置次数。

若本机 Claude 模型配置影响 `TestClaudeRunnerInspectsModelOptions`，可仅为测试进程指定空的 `CLAUDE_CONFIG_DIR`。

桌面和任务队列都无法打开时，可直接运行 `onecatch team-doctor --project /path/to/project`。命令独立检查本机工具和团队状态，调用本机 Codex 只读诊断。添加 `--repair` 允许在所选项目内修复并验证。Linux 服务受 systemd 监管，macOS 受 launchd 监管。工具返回限流错误时，后续新任务会跳过对应配置目录 30 分钟；Claude 的本地历史用量不包含实时额度。运行中的任务不自动换账号重放。

后台服务为子进程分配独立的临时目录。正常退出时清理本次目录，启动时回收超过七天且无活跃租约的旧服务临时目录。Linux 服务降低 CPU 竞争权重，macOS 服务降低调度优先级。每个 Agent 的 CPU 时间还取决于操作系统调度。人工决定未处理满 24 小时会在收件箱和审计记录中提示，周一首次调度时会记录上周汇总。
