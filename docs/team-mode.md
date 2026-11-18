# 自主团队模式

侧栏顶部「工作台 / 自主团队」切换两种工作方式。工作台保留项目、对话、文件、终端和工作流编辑；自主团队管理目标、例行任务、待处理事项和最近结果。切换不停止任务，工作台和团队新建表单各自保留草稿；模式选择保存到 `keel-ui.json`。

## 使用

1. 在工作台添加项目、配置 Harness，也可以从团队首页的「添加项目」「设置」进入。
2. 切换「自主团队」，新建目标，填写名称、任务说明、项目、工作流、权限和频率。
3. 默认「自主团队：规划、执行与复核」工作流使用三个 Codex 节点，先规划，再执行，最后独立复核，不通过沿返工边回到执行。可以在工作流设置中更换各节点的 Harness、模型和说明。表单中的 Agent 选择只作用于「单 Agent 完成」。选择具体团队成员后，默认团队工作流的节点使用该成员的 Harness 和模型；使用自定义工作流时保留节点配置。
4. 保存后开始调度。一次性目标只执行一轮；例行任务支持每小时、每 6 小时、每天、每周，从实际派发时间计算下一轮。只有上一轮完成才创建下一轮，错过多个周期只补一轮。
5. 在「待处理」查看暂停、失败、派发错误和运行中的提问/审批；「处理 / 继续」打开原对话，通过已有提问卡或后续消息介入。审批不自动作答。
6. 「暂停调度」停止新增派发和 CI 自动检查，不取消已派发的任务；「停用」只停用对应目标的后续调度。「移除目标」不删除历史任务。最近 20 次派发关联保存在目标中，卡片展示最近 5 次入口，完整对话仍在工作台。

默认由桌面进程调度；有托盘时关闭窗口仍按原生命周期常驻，退出后可由已启用的独立服务继续调度。重开恢复例行计划和已持久化的 CI 等待。退出中断的 Agent 运行不会被悄悄重新执行，仍需按现有工作台流程检查和恢复。后台服务由用户按需安装。

## 等待 GitHub Actions

非「单 Agent 完成」工作流的节点可以返回：

```json
{"verdict":"wait","summary":"实现已完成，等待 CI 后继续检查结果","wait":{"kind":"github-actions","url":"https://github.com/OWNER/REPO/actions/runs/123"}}
```

等待条件随运行节点保存，运行暂停，Agent 当前轮次结束。团队调度通过本机 `gh api --hostname github.com` 查询状态，检查间隔为 5、10、20、40 分钟并封顶。第一次进入等待立即检查；检查不调用模型。需要本机安装并登录 `gh`，且账号有目标仓库读取权限。错误保留在卡片，不当作 CI 通过。

CI 状态 `completed` 只表示结束，不表示成功。恢复消息明确要求原会话读取结论和日志，失败时继续修复。检查只接受固定格式的 Actions、PR 或部署 URL，通过参数数组执行固定命令，不执行 Agent 返回的任意 shell。PR 关闭（含合并）或部署进入终态时同样恢复，恢复后仍须核对实际结果。

人工决定使用原有 `ask_human`；人工卡片不能由 CI 完成替代。普通工作台中的 `wait` 保存为暂停状态，只有关联自主团队的任务才由团队调度自动恢复。同项目仍串行执行：已停止的 CI 等待和委派父任务会让出队列，允许后续任务或子任务执行；恢复前检查同项目活跃任务。人工暂停继续阻塞普通排队任务，团队的人工决定仅允许只读影子裁决任务先执行。


## 本地团队协作

侧栏提供总览、待处理、例行任务、结果、决策收件箱、团队成员、长期记忆、活动与审计、自主等级与调度。所有团队状态存入本机 `team.json`，不依赖远端控制服务。模型是否联网取决于所选 Harness；“本地优先”不表示模型推理必然离线。

- **成员**：预置负责人、工程师、审查员、研究员；可编辑名称、职责、Harness、模型和启用状态。新任务注入成员与已确认记忆，运行中的会话不改配置。
- **子任务**：团队工作流返回 `delegate` 和 `team.followups` 后暂停父节点，子任务沿用同一项目和权限上限。完成或拒绝后，结果汇总回原父会话。失败/暂停的子任务需要先处理；不会当作成功。每条报告最多 8 个子任务、嵌套最多 4 层、总目标最多 2000 个；重复读取报告不会重复创建。
- **例行任务**：可编辑已结束目标；上一轮的子任务尚未处理完时，不开启下一周期。间隔按实际派发时间计算，不逐个补齐离线期间的所有周期。
- **自主等级**：谨慎模式要求确认所有 Agent 提案；辅助模式自动执行只读提案；自主模式自动执行目标范围内的提案。默认谨慎，并发派发上限默认 2，可设 1–16。等级不会提升沙箱或替代工具审批。排队任务也占派发名额。
- **记忆**：Agent 的 `team.lessons` 先成为待确认提案；确认后按项目、成员范围注入后续任务。可手工添加、编辑、删除，审计保存变更。最多 200 条；审计保留最近 500 条。
- **决策**：`ask_human` 可以带选项和建议，在收件箱回答并恢复原暂停轮次。过期问题不能回答后来的暂停；工具审批继续由原对话处理。已回答决定作为同项目后续任务的背景。
- **影子裁决**：在调度设置中可选开启，额外运行一次只读 Agent，参考项目和已确认的历史决定给出建议，并统计与人工回答的一致性。默认关闭。可以授权自主模式复用特定答案；晋级须由用户决定。

示例：

```json
{"verdict":"delegate","summary":"先独立检查测试与文档","team":{"followups":[{"title":"检查测试","prompt":"检查当前变更的测试覆盖并报告缺口，不重复实现主任务","memberId":"reviewer"}],"lessons":["项目测试需要使用固定测试数据库"]}}
```

单 Agent 工作流的普通文本回复不会解析为团队报告；需要动态协作时使用默认团队工作流。团队工作当前在本机派发。

## 本机运行与管理

- 在「项目频道」选择项目和权限，可以发送目标、留言及打开成员任务。最近五条同项目留言会作为新任务背景。「团队周报」按 UTC 自然日统计近两周的派发、完成、失败和决定，可从该页配置每周只读项目巡检。
- 在长期记忆页选择项目，点击同步会更新项目根目录 `AGENTS.md` 和 `CLAUDE.md` 中的 OneCatch 标记段。仅同步适用于该项目、已确认且未绑定特定成员的记忆；其他段落保留。
- 在决策收件箱对已由本人回答的问题授权复用。自主模式下，同一目标的问题、选项和影子建议与授权记录匹配后可自动继续。修改目标清除其复用授权。此功能仅处理工作流决定。工具审批沿用原对话。
- 调度设置支持添加已登录的 Codex、Claude 配置目录。也可在数据目录的 `team-accounts.json` 中维护按优先级排列的绝对路径数组，例如 `{"codex":["/absolute/profile-a","/absolute/profile-b"]}`。新运行读取额度选择可用目录，配置文件仅保存路径；同一运行保持账号绑定以恢复原会话。
- 系统按可用 CPU 数限制新派发。在 Linux 额外检查负载和可用内存，低内存时暂缓派发。对失败任务可直接启动项目诊修，设置页可开启每轮失败后自动诊修一次，使用原目标的沙箱权限。
- 独立运行使用 `onecatch team-daemon --data-dir /path/to/data`，应与桌面使用同一数据目录。支持 Linux 用户 systemd 和 macOS LaunchAgent：`python3 build/team/install-service.py install --binary /absolute/path/to/onecatch`，自定义数据目录时追加 `--data-dir`；卸载使用 `python3 build/team/install-service.py remove`。运行期间由后台服务优先调度，通过带令牌的本机回环连接处理后台 Agent 的交互回复。停止服务后桌面恢复调度。
- 团队工作流可返回 `github-pull`，URL 为 `https://github.com/OWNER/REPO/pull/ID`，或 `github-deployment`，URL 为 `https://api.github.com/repos/OWNER/REPO/deployments/ID`。检查使用本机已有的 gh 登录权限。

## 实现边界

- `internal/domain/team`：目标、周期、执行关联和校验。
- `internal/usecase/team`：调度、去重、暂停、等待退避；通过 Repository / Executor 接口工作。
- `internal/repo/team`：`<data-root>/team.json` 原子写入，复用进程锁保护读改写与跨客户端派发。
- `internal/service/desktop/team.go`：桥接现有任务创建、项目队列、运行结果、提问状态和 CI 恢复。
- `internal/app/keel/team.go`：模式切换、团队列表、表单和异步刷新。

派发前先保存 reservation，再创建任务、保存任务关联，最后入队。创建和入队不是跨仓库事务：如果在其中崩溃，显示需要检查的派发记录，不盲目重试以免重复执行。重新执行失败任务前，先处理或取消已有运行。

执行前重新校验工作流，保留原有沙箱和审批检查。团队不接受完全访问、无限循环工作流或远端 Worker 节点。它复用已有 DAG 编排。此版本实现本机动态任务树和影子 Judge，但不包含多机任务抢占、自动学习提权、外部聊天渠道或 Cloudflare 中转。

UI 后台读取只在帧锁中应用结果；快照不变时 `core.UpdateIf` 返回 false。不触碰对话正文同步、选区和 GPU 回收策略。

## 验证

```sh
go test ./internal/domain/workflows ./internal/usecase/workflows ./internal/usecase/team ./internal/repo/team ./internal/service/desktop
go test -race ./internal/usecase/team ./internal/repo/team ./internal/service/desktop -run 'TestTeam|TestWait|TestRecurring|TestOneShot|TestDispatch|TestInterruptedDispatch|TestReservation|TestConcurrentSchedulers|TestStoreReopen|TestRunAndDelete'
go test ./internal/app/keel -run 'TestTeam|TestDesktopHeaderNativeDragHitRegion'
ONECATCH_KEEL_PREVIEWS=/tmp/onecatch-team-preview go test ./internal/app/keel -run TestRenderTeamPreview
```

本轮通过固定时钟测试覆盖周期去重、停用/暂停、派发中断、落盘失败、双调度器并发和 CI 检查退避；service 测试使用模拟 Agent 接通真实队列，验证目标持久化和同一运行的 CI 恢复。新增测试覆盖委派去重、审批分级、记忆确认、过期决定拒绝、影子裁决不代答、深度限制、周期与子任务互斥，以及真实存储队列的父任务让位和 Judge 例外。UI 使用原生输入路由验证侧栏顶部切换、管理页面导航、草稿保留和窄窗口按钮，并检查离屏截图。测试没有调用真实模型或远端 GitHub CI，离屏截图不能代替真实安装客户端验证。

单轮任务的 CI 恢复与子任务汇总合计最多自动唤醒 6 次，防止 Agent 反复等待同一个已结束的 CI 而无限续跑。达到上限后显示待处理事项；停用目标后重新启用可显式重置次数。

全仓测试还存在 6 组基线失败：混合文字 token 像素对齐、diff 展开像素、侧栏 hover、侧栏删除菜单、Git diff 路径前缀，以及本机 Claude 模型配置影响的模型目录断言。均已在未修改的 HEAD 副本复现；本次没有改动这些行为。新增专项、相关后端包完整测试、race、vet、桌面构建和发布脚本测试通过。测试命令在本机需显式 `GOROOT=/usr/lib/go`，避免系统 Go 命令与 mise GOROOT 版本混用；没有修改用户系统配置。

桌面和任务队列都无法打开时，可直接运行 `onecatch team-doctor --project /path/to/project`。命令独立检查本机工具和团队状态，调用本机 Codex 只读诊断。添加 `--repair` 允许在所选项目内修复并验证。Linux 服务受 systemd 监管，macOS 受 launchd 监管。工具返回限流错误时，后续新任务会跳过对应配置目录 30 分钟；Claude 的本地历史用量不包含实时额度。运行中的任务不自动换账号重放。

后台服务为子进程分配独立的临时目录。正常退出时清理本次目录，启动时回收超过七天且无活跃租约的旧服务临时目录。Linux 服务降低 CPU 竞争权重，macOS 服务降低调度优先级。每个 Agent 的 CPU 时间还取决于操作系统调度。人工决定未处理满 24 小时会在收件箱和审计记录中提示，周一首次调度时会记录上周汇总。
