# 自主团队模式

OneCatch 的自主团队使用 [团队服务 v1.3.6](https://api.github.com/repositories/1442620147/commits/64c66cf251202c676e61d1a1be79bad834735825)。桌面和配对手机共用同一个服务。它接收主会话、主题和任务线程里的消息，处理审批、分派工作并执行例行任务。工作台仍按原有方式运行自己的项目和工作流。

## 首次使用

1. 安装 Bun、Git 和 tar。进入「自主团队 → 主会话」，点「安装并启动团队服务」。首次安装从 GitHub 获取固定提交的源码。
2. 在主会话的「…」菜单点「个人助手」，然后点「选择 Agent」。也可以从「团队管理 → 个人助手与成员」进入。默认自动选择，优先用 AGY。切换助手对下一条消息生效，已运行的任务保留原来的执行工具。
3. 直接向助手提问、查进度或让它记住偏好。需要持续处理的工作可以交给成员，也可以在「全部任务 → 新建目标」指定成员和本机项目。打开任务可查看执行摘要、追加消息或取消任务。在主题里发送的消息留在对应主题。
4. 在「待你决定」答复团队的决定、菜单和提案。可用选项按钮，或按卡片提示填写自定义答案。已答或撤回的卡片会在刷新时移除。例行任务的开关和频率写入团队的设置。

「暂停调度」将团队的 `host.max_parallel` 设为零，停止领取新任务。已运行的任务可以单独取消。恢复会写回暂停前的并发设置。多机配置还受团队服务各主机的本地覆盖设置影响。

## 客户端与团队管理

桌面和平板从「自主团队」侧栏进入「团队管理」。手机在「自主团队」右上角点「…」，再选「团队管理」。请同时更新电脑和手机上的 OneCatch。

### 个人助手

个人助手负责主会话、主题对话、任务规划和已开启的自动裁决。助手和成员都能选择工作台支持的 AGY（Antigravity）、Codex、Claude、DSH（DeepSeek Harness）、Pi、Modu Code、Grok Build 和 TRAE。所有已配对设备共用这项设置。

- 选择一个首选 Agent，也可以加一个备用。选当前的备用作为首选会交换顺序，再点已选的备用可以取消备用。自动选择依次考虑 AGY、Claude、Codex 和其余可用工具，最多选两个。
- 成员默认跟随个人助手。已单独指定工具的成员保留原设置，点该成员的「执行工具 → 跟随个人助手」可恢复跟随。单次任务指定的工具优先于成员设置。Slack 和 Discord 也可以单独设置顺序。
- 例如首选 AGY、备用 Pi，主机找不到 AGY、AGY 已停用或执行时返回额度或登录错误，才会尝试 Pi。额度或登录错误会让本机暂停使用相应工具 5 分钟。普通执行失败不会自动换工具重跑。助手无法回答时，普通消息留在当前会话并提示重试。明确追加到任务的消息仍交给该任务。
- 团队服务启动时读取本机工作台的启用状态、工具路径和默认模型。修改这些本机设置后重启团队服务。未指定路径时通过主机的 `PATH` 查找工具。Modu Code 可使用工作台配置的 SDK 或命令行。独立部署且没有工作台设置时使用命令行。团队不检查登录状态、不轮换账号、不代为登录。
- 对话、规划和裁决使用单独的临时目录。AGY 以 `agy acp --sandbox` 启动，权限请求不会自动获批。DSH 使用 ACP，旧版使用 `--profile headless`。各工具的权限能力不同，工作台的项目范围和沙箱设置不会自动覆盖团队任务。团队共享的 MCP 启动参数仅传给执行任务的 Codex 和 Claude。调用模型可能消耗额度。

### 目标 Loop

适合有明确完成条件、可能需要多次修正的工作。桌面、手机和 iPad 都能从「团队操作 → 目标 Loop」或「团队管理 → 目标 Loop」新建和查看任务。也可以在主会话或主题里单独发送一条命令。

```text
/loop 核对这份周报 --until 每个数字都附有来源，无法核实的条目已单独列出
/loop --agent agy --repo owner/name --max 3 修复导出失败 --until 补上回归测试并给出实际测试结果
/loop --every 10m 检查指定构建的进度 --until 构建完成并给出结果链接
```

首轮立即排队。后续每轮沿用相同任务编号、记录和项目工作区。执行 Agent 提交结果和核验证据，个人助手在一次单独的调用中按目标和用户补充验收。验收通过就结束，未通过则带着意见继续。验收依据是 Agent 提交的材料，验收员不会自行重跑测试。执行和验收都可能消耗模型额度。

- `--max` 默认 5 轮，范围 1 到 20。领取任务时计入一轮，重启后保留计数。达到上限仍未通过会标为未达标。
- `--agent` 只指定执行工具，默认跟随个人助手。`--until` 可省略，直接在目标里写明完成条件即可。
- `--repo` 使用本机已检出的仓库名或 `owner/name`，各轮复用同一份 Git 工作树。服务默认在 `~/work` 及其下一层查找项目。项目放在其他位置时，在 `data/config.local.toml` 的 `[resources]` 下配置 `work_dirs`。
- `--every` 只在未达标后等待，支持 `m`、`h`、`d`，最短 1 分钟，最长 7 天。也可以写成 `/loop 10m 目标`。需要按日历长期执行的工作可使用「例行任务」。
- 遇到审批仍按团队的决策流程处理。验收响应无效、需要用户介入，或未指定间隔且连续两轮执行摘要、核验记录与验收意见都相同，会暂停等待处理。暂停运行中的循环会让当前轮收尾，停止则取消当前任务并保留记录。

发送 `/loop` 查看帮助，`/loop list` 查看循环列表。在对应任务线程中可以省略编号。

```text
/loop status T-0001
/loop pause T-0001
/loop resume T-0001
/loop stop T-0001
```

### 团队管理

- **会话与任务**。打开主题时补取较早的消息，实时连接断开时自动重连并定时刷新。主会话、主题和任务追加都能发送图片与视频。团队服务单张图片上限为 10 MiB，单个视频上限为 50 MiB，一次合计不超过 70 MiB。手机显示视频卡片，桌面可保存文件。
- **任务历史**。可按编号、标题或成员 ID 搜索，筛选状态，按更新时间或创建时间排列。详情展示团队服务返回的计划、步骤、讨论和执行摘要。「标记完成」会停止当前执行并关闭关联的子任务和决定，请先核对任务编号。
- **Pull Requests**。可查看检查、审查记录、讨论和关联任务。批准、要求修改、派发修复或合并前会要求确认。如果提交、目标分支或相关审查记录已变化，请刷新后重试。
- **规则与记忆**。可以查看规则、记忆、成员档案、已关闭的决定、报告和审查记录。「向团队提出修改」和「插入主会话草稿」都会保留已有草稿，等你确认后再发送。
- **团队配置**。可管理成员执行工具和自主等级、主机、例行任务、并发、裁决、附件保留时间、快捷指令、Slack、Discord 和 MCP。更改会影响共用该服务的设备。桌面端可编辑 MCP 定义，在「团队密钥」新增、替换或删除密钥。密钥值不会回显。配对手机只能开关已有的 MCP 服务，不能读写团队密钥。
- **提醒**。可设置提醒类型、免打扰时段和时区。macOS 和 Linux 桌面支持手动开启本机通知。手机在应用前台显示提醒，当前未接入系统后台推送。

## 启动与退出

- 仅打开工作台不会安装团队服务。完成配置后，桌面和 `serve` 启动时会尝试连接同一数据目录的服务。服务未运行时会尝试启动它。主动点「停止团队服务」会关闭自动启动，直到下次在桌面手动启动。
- 托盘常驻时，关闭主窗口会保留服务。退出进程会结束它启动的团队服务。单独从终端或后台服务启动的实例由其启动方管理。
- 同一数据目录只有一个进程可以持有服务锁。团队服务未配置或连接失败时，新消息和任务不会转交给工作台或旧队列。
- 旧的 `team.json`、`ts_` 会话和旧版工作台任务按只读历史处理。旧的待发送消息、决定、例行配置和计划不会迁移或重跑。需要继续时请先核对原结果，再明确给团队发消息。
- 团队接口已移除旧的队列编辑、沙箱切换和本地工具授权。旧版手机若还显示这些入口，请同步更新手机和电脑端。工作台的待发送消息和工具授权仍可使用。

## 在服务器配置团队并连接手机

首次初始化后，可以直接启用手机服务。

```sh
onecatch team setup
onecatch serve --pair
```

手机和平板通过 OneCatch 的配对接口访问团队服务。已经配对且有团队访问权限的设备可以下达任务。只应配对受信任的设备。

也可以用 `onecatch team start` 或 `onecatch team-daemon` 单独在前台运行团队服务。要保持后台运行，可将 `team-daemon` 交给系统服务管理器。已有后台实例时，桌面和 `serve` 会连接它。所有命令应使用相同的 `--data-dir`。从含有固定提交的本地 Git 仓库安装可用 `onecatch team setup --source /path/to/team-runtime --port 18787`。

服务运行后，可以在另一个终端查询或交办工作。

```sh
onecatch team status
onecatch team assistant
onecatch team assistant --harness agy --backup pi
onecatch team send "请整理本周进展"
onecatch team loop --max 3 --agent agy "整理周报" --until "列出已交付、风险和待确认项"
onecatch team loop list
onecatch team loop status T-0001
onecatch team tasks
onecatch team member list
onecatch team member set --id lead --follow
onecatch team routine list
onecatch team config
onecatch team-doctor
```

用 `onecatch team assistant --auto` 恢复自动选择。要让某个成员独立使用其他工具，可执行 `onecatch team member set --id lead --harness dsh --backup pi`。

`onecatch team run -- <子命令>` 在相同数据目录调用团队服务 CLI。`onecatch team-doctor` 用于检查服务依赖。

## 数据和排查

团队服务安装在 `<data-root>/team/engine`，数据位于其中的 `data`。默认只监听 `127.0.0.1:18787`，首次初始化关闭公网隧道、遥测、自动诊修、闲时巡检和预设例行任务。`connection.json` 和 `data/config.local.toml` 含有凭据，请勿共享。已有的受管安装沿用原目录。独立安装的数据不会自动合并。

无法连接时，先用 `onecatch team info` 核对配置位置和端口，再用 `onecatch team status` 检查服务。检查当前用户能否找到 Bun，确认同一数据目录是否已有实例。重新运行 setup 不会覆盖已有的连接配置。

## 回归验证

```sh
go test ./internal/service/teamlog ./internal/service/teamengine ./internal/app/teamcli ./internal/app/phonehost -count=1
go test ./internal/service/worker ./internal/usecase/workflows ./internal/domain/workflows -run 'Test(SharedTeam|ArchivedTeam|WorkbenchRejectsTeam)' -count=1
go test ./internal/app/teamui ./internal/app/keel ./internal/app/mobile -run 'Test(Hub|Team|ArchivedTeam|PhoneNavigation|PhoneTeam|AllMobileInputsLongPressAndCaretScrub|WorkbenchQueuedEditorKeyboardResize)' -count=1
ONECATCH_TEST_TEAM_SOURCE=/path/to/team-runtime go test ./internal/service/desktop ./internal/service/teamengine ./internal/app/teamcli -run '^TestHub' -count=1
```

最后一项在临时目录运行固定版本团队服务，通过离线命令模拟各 Agent，覆盖 8 种工具的对话和成员执行、切换助手、同一条消息的多轮查询、主题隔离、任务规划、裁决、配对、实时消息、图片与视频、配置、审批、任务创建、追问、取消、标记完成和停机。PR 操作通过本地模拟服务验证。界面回归为离屏测试，不能替代安装客户端或真实模型验收。
