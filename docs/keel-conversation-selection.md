# 对话选区与后台更新

后台某条回复更新时，不能清空其他回复中已经建立的选区。正文同步必须区分内容未变、末尾追加和全文修正。

这条经验来自 2026-10-13 的复制故障排查，依赖版本为 `github.com/dyike/keel v0.2.2`。升级 Keel 时应重新核对下面的行为。

## 已复现的原因

用户录屏显示：Agent 仍在运行，下面有工具调用；上面的多行中文回复拖选后，出现复制失败或内容不完整。

单独让工具结果逐帧更新，测试仍能完整复制正文。明确失败的场景是：选中一条已完成回复，再更新另一条没有 `streaming` 标记的消息快照，随后按 Cmd/Ctrl+C，剪贴板没有写入选中的文字。

旧的 `syncConversationSource` 只在消息正在流式输出时使用 `Doc.Append`。普通快照更新走 `Doc.SetSource`，而 Keel v0.2.2 的 `SetSource` 会清空该文档所属的整个 `SelectionGroup`。一条后台消息的更新因此影响了另一条回复的选区。

故障测试是 `TestConversationCopySurvivesUnrelatedMessageSnapshot`，修复前实际失败，修复后通过。它验证后台消息追加、全文修正、再次追加后，选中的回复身份不变，剪贴板文字与预期全文相等。

## 当前实现约定

正文统一通过 `internal/app/keel/conversation.go` 的 `app.conversationSource` 同步，普通回复、用户消息、工作流结果正文和可读摘要都使用这个入口。

- 内容未变：复用原文档。
- 新内容以前文为前缀：复用文档并调用 `Append`，包括没有流式标记的持久化快照。
- 内容被改写：为这一条消息创建新文档。随后由 `SelectionGroup.SetDocuments` 按文档身份保留其他回复中的选区。

已经加入对话 `SelectionGroup` 的文档不能直接用 `SetSource` 更新后台快照，否则会重新引入跨消息清空选区的问题。这条限制针对加入选区组的正文，不代表所有独立工具文档都禁止使用 `SetSource`。

如果被改写的是正在选中的文档，替换文档可能清除该选区；当前修复保证其他未改写回复的选区不受影响。文档身份变化后，检查当前的 `a.docs[key]`，不要拿已经被替换的旧文档判断折叠状态。

复制按钮仍从原始消息文档读取全文。拖选复制跟随实际显示的文字；工作流结果卡片的可读摘要与原始 JSON 分开保存，不能把显示摘要覆盖回原始内容。

## 验证方法

核心回归测试位于 `internal/app/keel/conversation_copy_regression_test.go`：

- `TestConversationCopySurvivesUnrelatedMessageSnapshot`：后台消息快照更新不清空另一条回复的选区。
- `TestConversationCopiesWrappedRepliesBetweenLiveTools`：用录屏中的两段回复和中间七条工具调用，逐帧刷新工具结果；在 1×、2× 下反复正向、反向及快速拖选，检查剪贴板全文相等。
- `TestConversationRepeatedDragCopyAfterScrolling`：滚动后反复拖选复制，包含从输入框切换焦点的情况。

同时检查工作流卡片选择复制、跨虚拟消息选择，以及长用户消息的展开、收起和完整复制。

```sh
go test ./internal/app/keel -run 'TestConversationCop|TestConversationRepeatedDrag|TestConversationSelection|TestWorkflowOutcome|TestLongUserMessageDisclosure' -count=1
go test ./internal/app/keel -count=1
git diff --check
```

2026-10-13 修复后，上述相关测试及界面包完整测试通过。录屏已检查，测试使用原生指针和键盘事件读取剪贴板；未在用户正在运行的客户端中重新操作验证。后续报告应分别说明这三类证据。

同日升级 Keel v0.2.3 时，重新核对了 `Doc.SetSource` 清空 `SelectionGroup` 的行为，仍需保留上述同步约定；复制相关回归与界面包完整测试再次通过。

## 并行任务固定视口与滚动位置（2026-10-14）

并行步骤的正文列现在固定为 420 dp，每列使用独立的 `MessageScroller`。内容在列内滚动，滚到底部时跟随新增输出，向上阅读时保留本列位置。步骤标题仍在正文区外；短列保留空白，不再由长列撑高。每列也按消息虚拟化，避免把整段并行历史全部构建为一行。相关实现位于 `conversation_lanes.go`。

外层并行行的高度不随正文变化，因此正文更新不再使外层高度缓存失效。展开工具等操作的失效请求转发给对应列。消息顺序没有变化时，外层和列内都不再调用 `SetKeys`；该调用会重建索引并设置阅读位置恢复标记。

另一个已在测试中复现的跳动来自可见长消息的 `Invalidate`：Keel v0.2.3 会先将其高度重置为 140 dp，再恢复锚点，消息内部的阅读偏移因此被截短。现在记录上一帧已挂载的消息，只对未挂载的变化消息主动失效；已挂载消息由 Keel 每帧自动测量。这里的“已挂载”包含预渲染区域，不仅是屏幕上可见的文字。

新增回归：

- `TestParallelLanesFixedHeightAndIndependentScrolling`：1×、2× 下两列等高，左列滚动不移动右列，右列追加不移动外层和左列阅读位置。
- `TestConversationGrowingVisibleReplyKeepsReadingPosition`：普通对话与并行列中，滚入长回复后追加正文，逐帧核对阅读标记。临时撤销高度保留修复后，两种场景均失败；普通对话的标记在第一帧下移 600 像素。恢复修复后通过。
- `TestParallelLaneCopySurvivesOtherLaneUpdate`：在一列拖选文字，另一列追加长内容后，剪贴板仍包含完整选区。

Apple M5 Pro、2× 布局下，`-benchtime=1s -count=3` 的平均耗时取三次中位数：

| 场景 | 修改前 | 修改后 |
| --- | ---: | ---: |
| 并行两列，每列 4 条消息 | 0.881 ms/帧 | 0.587 ms/帧 |
| 并行两列，每列 60 条消息 | 10.015 ms/帧 | 0.590 ms/帧 |
| 普通多消息滚动 | 0.632 ms/帧 | 0.650 ms/帧 |
| 单条超长回复滚动 | 4.297 ms/帧 | 4.443 ms/帧 |
| 单个流式增量 | 1.106 ms/次 | 1.117 ms/次 |
| 30 个增量合批 | 1.313 ms/次 | 1.339 ms/次 |

60 条消息的并行场景，每帧内存分配从约 6.20 MB 降到 0.44 MB。普通对话和单条超长回复未测到性能收益；不能将并行场景的提升推广到所有对话。这些基准测量布局与输入路由，不包含实际窗口的 GPU 呈现，也不代表客户端帧率或尾延迟。

```sh
go test ./internal/app/keel -count=1
go test ./internal/app/keel -run '^$' -bench 'BenchmarkConversation(ParallelScroll|Scroll|StreamToken|StreamBurst|IdleFrame)$' -benchtime=1s -count=3
ONECATCH_KEEL_PREVIEWS=/tmp/onecatch-parallel-preview go test ./internal/app/keel -run '^TestRenderFixedParallelLanes$' -count=1
```

界面包完整测试通过。独立渲染截图用于检查固定列布局；尚未在用户正在运行的客户端中操作验证，也没有新的用户录屏证据。

## 用户消息换行与 Markdown（2026-10-14）

用户气泡保留输入中的普通换行，同时继续渲染 Markdown 标题、列表、引用、加粗和代码块。Keel v0.2.3 默认把 Markdown 软换行转为空格，中文行尾则直接合并，因此原先气泡中的多行内容会连在一起。

`conversationSource` 在创建用户消息文档时安装局部 AST 转换器，将软换行转为硬换行。原始消息内容不变，复制按钮仍读取原文；助手回复保留默认 Markdown 换行规则。插件只在新文档创建时配置，追加继续使用 `Append`，全文修正继续替换文档，避免重设插件影响已有选区。

`TestUserMessageMarkdownPreservesLineBreaks` 覆盖普通及长文本换行、CRLF、Markdown 标记解析、消息追加和全文修正；`TestAssistantMessageKeepsMarkdownSoftBreaks` 检查助手回复仍使用默认软换行。界面包完整测试通过；新增长文本用例另行通过专项测试。尚未在实际运行的客户端中操作验证。

## 粘贴图片后的中文输入（2026-10-14）

用户反馈粘贴图片后，中文候选一闪即消失，输入变成英文。测试复现了两处会影响输入法的状态变化：附件栏插入后，无 ID 的主题容器按位置重新分配状态，内部编辑器丢失焦点；固定容器身份后，粘贴完成时排队的 `SelectInput` 仍会覆盖同一帧的拼音编辑，将 `ni` 后的光标拉回输入前的位置。Keel 的 macOS `shouldCancelComposition` 会在编辑器报告的选区与平台状态不一致时取消组合输入。

输入框主题容器现在固定为 `composer-editor`。粘贴完成后，已聚焦的输入框保留选区；失焦时通过文档选区和一次焦点请求恢复输入。只有编辑器尚未创建时才保留待处理请求，不再逐帧排队重设光标。

`TestPastedImageKeepsChineseComposition` 检查粘贴完成同一帧的拼音光标、候选区域及中文提交，修复前失败。必须检查第一帧，等待多帧后的正确状态会掩盖瞬间的选区错误。`TestAttachmentRowsPreserveActiveComposition` 检查组合输入期间附件加载、完成和移除；原有测试继续检查失焦恢复、重复粘贴和过期回调。界面包完整测试通过。这些测试注入输入法事件，不等同于真实 macOS 中文输入法的客户端验证。

2026-10-14 升级至 Keel 主分支固定提交 `74ea9c5` 后，界面包完整测试再次通过。分配量对比及真实客户端内存采样见 [Keel 内存排查](keel-memory.md)。

## Wayland 下粘贴截图没有附件

先区分剪贴板读取失败和添加附件后失焦。原生测试窗口注入 Ctrl+V 时，输入框触发了 `readClipboard`，但 `readRichClipboard` 返回空内容且没有错误。同一时刻 `wl-paste --list-types` 提供 `image/png`，直接读取能拿到完整图片。原来的文本读取分支遇到图片就交回原生路径，因此只测 `applyPastedAttachments` 无法覆盖这次故障。

现在 `waylandClipboardData` 直接按所提供的 MIME 读取图片，优先 PNG，保留同时提供的文本。文件列表、缺少 wl-paste 或读取图片失败时仍走原生读取。图片继续经过已有的大小、像素和附件暂存检查。

`TestWaylandPasteTextAndRichFallback` 覆盖二进制原样读取、图文混合、文件和失败回退。原生测试窗口使用真实 Wayland 剪贴板和模拟按键，验证 360,574 字节 PNG 生成 96×77 缩略图，原草稿保留且可继续输入。未验证已安装客户端或真实输入法候选操作。

## 空输入框光标不可见与首次聚焦（2026-10-19）

用户反馈输入框再次没有光标，首次找不到焦点。在发布依赖 Keel v0.3.3 上，测试分别复现了两个问题：启动后直接输入没有接收者；点击空输入框后，焦点已在 `prompt`，但像素中没有光标，不能把后者认定为失焦。

调用路径是 `views.go:composer` → Keel `el` 输入绘制 → `editorstyle.Caret.LayoutDecorated`。空编辑器把光标放在提示文字前 2dp，光标宽 1.5dp；输入框原来只有 2dp 左内边距，光标完全落在控件裁剪范围外。现在左右内边距为 4dp，容纳提示文字前的光标。启动和显式新建对话各请求一次焦点，在首次绘制后生效；后续重绘不重复抢焦点。编辑器创建前已有粘贴请求时，优先走粘贴的选区恢复路径，避免提前聚焦使草稿末尾定位被跳过。

`TestComposerInitiallyAcceptsTyping` 检查启动直接输入、新建对话恢复输入，以及切换到其他输入框后重绘不抢焦点。`TestEmptyComposerFirstClickPaintsCaret` 在浅色/深色、1×/2× 下检查第一次点击后的实际光标像素和文字输入；修复前四组均已聚焦但像素变化为零，修复后通过。原有粘贴恢复、中文组合输入和主题表面测试也通过；主题表面测试显式关闭启动聚焦，以继续比较失焦与聚焦两种外观。

`go test ./internal/app/keel ./cmd/app -count=1`、这两个包的 `go vet`、macOS 构建和 `git diff --check` 均通过。

原生候选客户端使用 `/tmp/onecatch-composer-focus/data` 独立目录，已检查首次打开后无需点击即可输入，以及清空文字后提示文字前的光标可见。未发送消息或执行工具；没有替换用户正在运行的安装客户端。该窗口检查不等同于真实中文输入法验证，组合输入的证据仍来自事件注入测试。文档记录与本轮构建使用 go.mod 中的 v0.3.3，没有本地 go.work 或 replace。

本轮追加检查见 [桌面更新与官网下载](desktop-updates.md)：独立候选客户端再次确认无需点击即可输入、清空后光标可见。发布 v0.5.2 的下载包与签名均可验证；官网链接和客户端更新提示的缺失是另外两条路径，不能据此认定光标修复未进入发布包。用户正在运行的安装客户端没有被替换或重启。

## macOS 系统字体统一（2026-10-14）

界面与 Markdown 正文统一使用 `theme.Material.Face`；代码保留等宽字体。此前正文直接使用 `theme.Face`，没有跟随 OneCatch 的界面字体设置。底层 Markdown 的块缓存同时纳入正文和代码字体，避免字体切换后仍使用旧的换行与测量结果；不重写文档内容。

本机探测发现 SFNS.ttf 的 OpenType 字体族为 `System Font`，旧配置中的 `SF Pro Text`、`SF Pro` 和 `.AppleSystemUIFont` 均未命中。macOS 的苹方位于 `FontServices.framework/Resources/Reserved/PingFangUI.ttc`，不在原字体扫描目录中。加入系统目录后确认苹方能够命中。直接使用 SFNS 的 `System Font` 在本机像素测试中出现英文缺字，因此普通文本采用系统自带的 Helvetica Neue，中文采用苹方，代码保留系统等宽字体；不将当前引擎的 SF 可变字体支持描述为已完成，也不等同于使用 AppKit 完整排版。

底层变更暂通过本机忽略的 `go.work` 接入相邻 Keel 仓库，尚未包含在已发布的 v0.2.4 中。

## 文件链接分流（2026-10-14）

用户点击 Markdown 中的本地 `.app` 路径时，原处理器统一调用 `core.OpenURL`，报 `unsupported scheme ""`。现在 `conversation_links.go` 区分网页链接与文件路径：HTTP、HTTPS、mailto 保留原处理器；本地文件、目录和应用通过系统文件处理器打开。相对路径按当前任务 worktree 或工作区解析，`~/` 展开为用户目录，支持 `file://` 和编码后的空格。远端工作区的相对路径不会交给本机打开。

打开前检查文件存在；优先保留完整文件名，找不到时再识别 `:行号[:列号]` 或 `#L行号` 后缀。这些后缀目前只用于定位文件，不表示编辑器行列跳转。传给系统的是独立路径参数，不经 shell 拼接。

`TestConversationFileLinkClick` 通过指针点击带空格的 `.app` 链接，验证进入文件处理器；`TestConversationFileLinkResolution` 覆盖工作区、worktree、文件 URI、中文与空格、行号、缺失文件及启动失败。已有网页链接点击和拖选复制回归继续通过。测试替换了系统启动函数，未实际启动附件应用。

## 重试分组与叠页（2026-10-14）

用户截图显示六个狭窄并排列，而设置中的并发上限为 4。核对本机对应工作流的 91 次步骤执行记录，配置确为 4，执行时间的重叠峰值为 2。截图中的六列是两个步骤交错失败、重试产生的六次执行；不能据此认定调度器启动了六个并发任务。

`buildWorkflowTimeline` 原先把时间区间间接重叠的所有执行都分配为独立列。现在按开始时间分配空闲执行位置：前一次结束后，后一次可以复用该位置，页面数对应实际重叠峰值。后续执行在正文中保留步骤名、执行次数和状态，历史输出不会丢失。`TestWorkflowTimelineRetriesReuseConcurrentLanes` 用六次执行、峰值为二的区间复现并验证这一修复。调度器逻辑未改；`TestDAGSixRootsRespectFourConcurrentSteps` 阻塞前四个任务，确认第五个不能提前启动，释放后六个任务均完成。

并行区域改为水平方向错开 36 dp 的叠页，上下对齐；数字标签位于各页露出的左右边缘，点击切换前后页；正文固定 420 dp，每页独立滚动。页头和正文通过稳定的 `pageGroup` 共享当前页。每页除保留 `MessageScroller` 外，还保留独立的嵌入视图根，否则卸载再挂载会丢失底层滚动状态。嵌入根使用固定尺寸容器和 `LayoutIn`，保留父级滚动坐标与选择上下文。删除整个区域时一起释放页码和视图状态。

`TestParallelLanesFixedHeightAndIndependentScrolling` 在 1×、2× 下点击数字标签，检查固定高度、切页返回后的阅读位置，以及隐藏页追加时当前页不移动。原有正文追加和拖选复制测试继续覆盖叠页。界面包（含独立渲染截图）和工作流用例包完整测试通过；本次测试使用当前本机 `go.work` 依赖。截图用于检查布局，尚未在实际运行的客户端中操作验证。

## 字体集合与原生字重错配（2026-10-14）

用户截图显示统一字体后的中文明显偏细。进一步核对实际字体身份：本机 `PingFangUI.ttc` 的 sfnt 第 20 个字体是 `PingFangSC-Medium`，CoreText 描述符第 20 项却是 `.PingFangUITextHK-Thin`。CoreText 展开可变字体的命名实例，不能把两个数组的位置视为相同编号。此前只验证字体族解析和布局，未检查原生绘制字体身份，遗漏了这个故障。

Keel 现在读取所选 sfnt 字体的 PostScript 名称，在相同文件的 CoreText 描述符中精确匹配，并再次核对创建结果；没有精确匹配时使用轮廓回退。新增原生测试检查实际创建的苹方简体 Medium 与 SF Regular 对象，而不只检查请求的字体名称。保留 OneCatch 的 Helvetica Neue + 苹方配置，没有全局加粗。随后确认正文请求 Normal（400）仍会选到文件默认的 Medium（500）：字体扫描没有收录 `fvar` 命名字重，且解析器误把轴数量当成实例记录步长。Keel 现已修复记录解析、收录其他轴保持默认值的命名字重、应用实例坐标，并将实例身份传递到 CoreText。字体缓存版本升级后会自动重建。原生回归测试验证正文实际创建 `PingFangSC-Regular`，较重字重创建 `PingFangSC-Semibold`。这不代表支持任意可变字体轴，也不能替代实际客户端验证。

Regular 修复的离屏 Metal 截图已检查：正文与 Markdown 加粗可区分。流式渐显像素测试同时暴露空格前的裁剪边界会切掉前一个字形的外伸笔画，Keel 已把边界移到空格内部。消息气泡的自然宽度测量也跟随 `theme.Material.Face`。这些检查与原生字体身份测试均不等同于正在运行的客户端验证。

## 无变化轮询与重绘（2026-10-14）

项目工作流每两秒调用 `core.Update`，即使签名未改变，也请求整窗绘制；工作区 Git 检查也会因无变化结果重绘。本次改为 `core.UpdateIf`，后台仍在同一帧锁下读写状态，只有可见结果改变才请求绘制。运行状态灯改为静态绿点，状态切换仍更新。

这修复的是无变化轮询带来的绘制和内存回收延迟，不能据此认定所有后台重绘都会破坏选区。工作流文件变更仍应及时显示；签名不变时保留文档、滚动与选区。现有对话选区测试通过，真实客户端另行验证滚动后内容和回收情况，见 `keel-memory.md`。

## 混合字体标签末字缺失（2026-10-14）

用户截图中“运行了 1 个工具”只显示到“工”。本机用 Helvetica Neue + PingFang SC、13sp 复现：排版器拿不到苹方的轮廓尺寸，`GlyphExtents` 返回失败，而 `trimTrailingWhitespace` 把零墨迹宽度当成空白，将“具”的前进宽度清零。2× 时标签自然宽度仅 164px，绘制末字超出控件宽度后被裁掉；语义标签仍保留完整字符串，因此只检查文本或点击不能发现。

Keel 的行尾裁剪现在核对源字簇，只有全为空白时才允许清零；多字体单行快速路径与普通换行路径都应用这个条件。没有修改 Regular 字重或给具体标签硬加宽度。`TestMixedLabelNaturalWidth` 覆盖 1×、1.5×、2× 下中文、英文、数字混排，检查非零前进宽度及自然宽度与宽画布的原生渲染像素一致。临时撤销补丁后该回归失败。合成测试另覆盖 LTR、RTL、纵排、真正空白和含组合标记的字簇。

Keel 的 `TestDefaultInputTokenCentersInkWithLineLeading` 在补丁前后均有垂直居中失败，不能报告整个 el 包通过。当前补丁通过本地 `go.work` 接入，尚未发布；离屏验证不能代替用户正在运行的客户端验证。

缺字补丁现已通过 [Keel PR #25](https://github.com/dyike/keel/pull/25) 合入，并发布为 [v0.2.6](https://github.com/dyike/keel/releases/tag/v0.2.6)。OneCatch 的 go.mod/go.sum 已升级到该版本；发布依赖验证使用 `GOWORK=off`，不把相邻 Keel 工作区的其他改动算入本次发布。

## 工作流摘要右侧裁切（2026-10-15）

用户截图中，摘要每行的右端像被白色区域盖住。使用截图中的长中英混排摘要，在 Keel v0.2.8 原生离屏渲染中复现：部分行末字符被文档边界裁掉，原始消息和复制文本仍完整。

调用路径为 `views.go:messageEntry` → `conversation_outcomes.go:workflowOutcomeCard` → `conversation.go:conversationDocument` → Keel Markdown `shapeLine` → `typesetting/shaping.Output.advanceSpaceAware`。卡片的 16dp 内边距和正文约束正常；不是新增遮挡层，也不是摘要数据被截断。

之前的缺字补丁保护了**最终行尾裁剪**，但遗漏**候选换行宽度**。`advanceSpaceAware` 仍在行末字形 `Width == 0`（纵排为 `Height == 0`）时直接扣掉它的前进宽度，没有检查源字簇是否为空白。轮廓尺寸读取失败的可见字符因此被少算，换行时多放一个字符。诊断中，限制 1000px 的一行实际排到 1017px，原生绘制也超出边界；文档按正确宽度裁切，就出现用户看到的缺字。

底层修复为候选行宽度加入源字簇空白判定，与最终行尾裁剪共用 `glyphIsWhitespace`。只有真正的空白字簇才允许扣除零墨迹字形的前进宽度；非空白、含组合标记和无法确认的字簇保留宽度，字间距及反向 run 的规则保持。没有给摘要卡片硬加宽度、调整字号或修改原文。

新增回归：

- `TestConversationWrappedLinesRespectContentWidth`：直接使用 Markdown 的单行排版参数及不可见截断标记，逐行检查实际字形前进宽度。覆盖 4 种字号、1×/2×、340/700/860dp 内容宽度。`GOWORK=off` 的 v0.2.8 在全部 24 组中失败，接入补丁后通过。
- `TestWorkflowOutcomeSummaryWrapsInsideCard`：长中英混排与纯中文、440/800/1200dp 视口、1×/2× 下，核对卡片内容边界和独立约束文档的尺寸。这个边界测试在修复前也通过，说明**语义边界或全文复制正常不能证明行末字形完整**。
- `TestRenderLongWorkflowOutcomeSummary`：生成三种宽度的原生离屏截图；已检查修复前后的 800dp 截图，修复后行末文字在边界内换行。
- Keel `TestWrapMissingOutlineMetricsRespectsWidth`：合成零墨迹非空白字形，覆盖普通换行、截断和启用/禁用空白裁剪。修复前 16px 的行保留 32px 字形，四组均失败，修复后通过。其他合成测试覆盖 LTR/RTL/纵排、字间距、真正空白、组合标记及无效字簇范围。

验证命令：

```sh
go test ./internal/app/keel ./cmd/app -count=1
go vet ./internal/app/keel ./cmd/app
ONECATCH_KEEL_PREVIEWS=/tmp/onecatch-summary-after go test ./internal/app/keel -run '^TestRenderLongWorkflowOutcomeSummary$' -count=1
# 在 Keel 修复源码中：
GOWORK=off go test ./typesetting/... ./gio/text ./ui/markdown ./internal/deps -count=1
GOWORK=off go test -race ./typesetting/shaping -count=1
```

上述完整包测试、相关 race、vet、macOS 构建与两仓 `git diff --check` 通过。没有重新运行整个 Keel el 包；上节记录的既有输入垂直居中失败不属于本次修复。

**交付范围：补丁尚未提交或发布。** 底层源码保留在相邻的 `github.com/dyike/keel-summary-width` 独立工作区，基于 v0.2.8；本机忽略的 `go.work` 临时接入该目录。OneCatch 的 go.mod/go.sum 仍依赖发布版 v0.2.8，关闭工作区后新增排版回归仍会失败，不能把本地修复描述为 v0.2.8 已修好。截图证据在 `/tmp/onecatch-summary-before` 和 `/tmp/onecatch-summary-after`，候选构建为后者的 `onecatch`。发布底层补丁并升级依赖后，应删除本地 go.work，再用 `GOWORK=off` 验证。

没有替换或重启用户正在运行的安装客户端，也没有在真实窗口操作该工作流、缩放或拖选验证；原生离屏截图和测试通过不等同于客户端已修复。

## 思考与工具调用分组（2026-10-15）

用户截图中，“运行了 25 个工具”的卡片里混入多行思考预览，思考与命令交替出现。原因是 `buildConversationEntriesWith` 把同一步骤内相邻的所有过程记录合并为一组，思考记录也作为工具卡片的一行绘制。

现在同一步骤内，思考与工具分别成组：一个组只包含思考，或只包含工具调用、文件变更等记录；两者交替时按原顺序切分。工具组仍用带边框的卡片，计数只统计其中的工具；思考组标题为“思考过程”（运行中的最新组为“思考中…”），展开后直接显示正文，不再嵌套第二层展开。`processItem` 不再绘制思考行。

`TestReasoningSeparatesFromToolGroups` 检查分组形状、标题、展开后的工具卡片中不含思考行，并可通过 `ONECATCH_KEEL_PREVIEWS` 生成 `reasoning-groups.png`；`TestLiveReasoningGroupLabel` 检查思考组出现后，前面的工具组不再标为运行中。界面包完整测试通过，测试使用当前本机 `go.work`。离屏截图已检查；尚未在实际运行的客户端中操作验证。思考正文仍按纯文本显示，`**标题**` 标记原样保留，与修改前一致。

## 独立文件编辑卡片（2026-10-16）

用户截图中，文件修改混在工具组里，展开后只有路径代码块。文件变更现在在 `buildConversationEntriesWith` 中独立成行，由 `conversation_files.go` 渲染；普通工具与思考仍按原顺序分组。首版每个文件默认展示最多 8 行手工绘制的差异预览、旧新行号和增删数量，删除为红色，新增为绿色；展开切换到只读 `CodeEditor`，最大高度 300dp。复制按钮读取保存的完整差异，显示不改原文。预览和展开的样式随后统一，见下节。

`agentrun.FileChange` 在运行事件、历史视图和 transcript 间传递统一差异。Codex/TRAE 使用运行时提供的差异；Pi/DSH 和 ACP 可从编辑参数或前后内容生成片段，未知位置不编造行号。整文件写入只展示写入内容，并提示原内容未记录。ACP 后续更新复用文件事件身份，失败仍标为失败。单文件保存上限为 256 KiB，截断有提示并保持 UTF-8 完整。

旧记录优先从保存的原始运行事件恢复差异，只有路径的记录显示“未保存代码差异”。不得用当前工作区文件或当前 Git diff 推断历史编辑。预览解析及展开编辑器按内容缓存，内容不变不重建；编辑器不加入正文 `SelectionGroup`。

`TestFileChangeSeparateFromToolsAndRestored`、`TestFileChangeCardPreviewExpandCopy`、`TestFileChangeLegacyPaths` 以及服务和运行时测试覆盖分组、历史合并、1×/2× 展开收起、只读输入、包含屏外内容的选择复制、旧事件恢复和协议差异。界面、desktop、agentrun、cmd/app 完整包测试通过（本机 go.work）；新增专项、原有跨消息选区复制回归、相关包 vet 和 macOS 构建另在 `GOWORK=off` 的发布依赖 v0.2.10 下通过。`TestRenderFileChangeCards` 生成 840dp 和 360dp 离屏截图，已检查。尚未替换或重启用户正在运行的客户端，也未在真实窗口中操作验证。

## 文件编辑代码块样式统一（2026-10-16）

用户反馈文件卡片展开后样式不统一。首版收起时手工绘制旧新行号和差异行，展开时换成代码编辑器，并插入第二条完整路径；两套组件的字号、行号列和间距不同。

根据后续反馈，文件卡片的“收起”不是只剩标题，而是默认展示部分内容：每张卡片都保留文件图标、“编辑文件 · 路径”、增删数、复制和右箭头，并在下面露出最多约 8 行 diff。删除行使用淡红背景与红字，新增行使用淡绿背景与绿字。点击后仍使用同一个只读 `CodeEditor` 展示更多内容，最大 300dp，内容多时在内部纵向滚动；再次收起恢复部分预览。长行始终自动折行，不能用横向裁切隐藏行尾。两种状态共享完整差异文档、选区和滚动状态。行号是差异文档的行号；源文件坐标保留在原始 `@@` 段头中，不能把文档行号当成源文件行号。

差异标记解析按内容缓存，以 `CodeDecorationText` 立即为新增、删除及段头设置绿色、红色及弱化色，不依赖异步语法高亮完成。主题颜色变化时更新装饰，不替换文档或清空选区；未变的内容和主题不逐帧重建装饰。完整复制、只读和旧记录的缺失差异提示仍保留，编辑器不加入正文 `SelectionGroup`。

`TestFileChangeCodeStyleSurvivesCollapse` 覆盖浅色/深色、1×/2× 和 360/840dp：原生离屏像素检查代码块背景、首帧红绿文字和淡色行背景，以及从部分预览展开后段头、上下文、增删行和行号的像素一致。`TestFileChangeCardPreviewExpandCopy` 另检查每张卡片默认展示部分内容和增删元数据、展开视口有界、复制读取完整差异、编辑器只读，以及收起再展开保留文档和完整选区。

首版验证使用 `GOWORK=off`，当时的发布依赖为 `github.com/dyike/keel v0.3.1`，没有把本地 `go.work` 中的底层改动算入结果：

```sh
GOWORK=off go test ./internal/app/keel ./internal/service/desktop ./internal/usecase/agentrun ./cmd/app -count=1
GOWORK=off go vet ./internal/app/keel ./internal/service/desktop ./internal/usecase/agentrun ./cmd/app
ONECATCH_KEEL_PREVIEWS=/tmp/onecatch-file-code-style GOWORK=off go test ./internal/app/keel -run 'TestFile(Change|Diff)|TestRenderFileChangeCards' -count=1
GOWORK=off go build -o /tmp/onecatch-file-code-style/onecatch ./cmd/app
git diff --check
```

初版的完整包测试、专项像素与交互回归、vet 和 macOS 构建通过。恢复默认部分预览后，文件变更专项测试通过；重新检查了 840dp 与 360dp 离屏截图，两张卡片都默认露出 diff，增删背景可见，窄窗口标题路径会截断而代码长行会折行。当前工作区 `go.mod` 已并行改为 Keel v0.3.2，但 `go.sum` 仍只有 v0.3.1，故本轮使用本地 `go.work` 中的 Keel 源码验证，不能把结果描述为发布依赖 v0.3.2 已验证。没有替换、重启正在运行的安装客户端，也未在真实窗口操作验证；测试和截图不能代替客户端验证。

## 文件编辑卡片对齐参考图（2026-10-16）

后续对照参考图发现，通用 `CodeEditor` 虽然已经能显示 diff，但仍带有折叠箭头、差异文档自身的连续行号、内嵌圆角和常驻滚动条，与参考图不是同一种组件。文件头也把“编辑文件 · 完整路径”全部加粗，缺少参考图中“文件名加粗、动作和目录弱化”的层次。

文件卡片现在使用专用的 unified diff 表格：标题依次显示文件图标、文件名、动作、父目录、增删数量、复制按钮和展开箭头；不再显示工具调用时间。正文紧贴标题分隔线，hunk 段头保留原文，内容行分别显示旧文件行号、新文件行号和增删标记；新增、删除背景铺满整行。默认最多展示 8 行，长行在小卡片内省略，展开后仍使用同一套表格并在 300dp 内纵向滚动。底部展开按钮回到独立白色栏，不再嵌在第二层圆角代码块内。完整 diff 仍保存在 `fileChangeView` 中，复制按钮不受预览截断影响；这套专用表格不冒充可编辑器。

`TestFileDiffCountsIgnoreHeaders` 同时检查 hunk 坐标到双行号的映射；`TestFileChangeCardPreviewExpandCopy` 检查标题拆分、8 行预览、有界展开和完整复制；`TestFileChangeCodeStyleSurvivesCollapse` 继续在浅色/深色、1×/2×、360/840dp 下比较预览与展开的相同行像素，并检查红绿文字和整行背景。离屏结果已与参考图逐项对照；实际安装客户端仍需另行验证。

## 滚动后的反向回跳（2026-10-16）

用户 GIF 显示文件卡片滚上去后又向下回落。录屏本身约为 12fps，不能据此测客户端帧率；本次定位的是内容位置反向移动。

在发布依赖 Keel v0.3.2 上，以文件差异预览和折叠思考组交错组成历史列表，注入滚轮事件后逐帧检查同一卡片的坐标。`TestConversationScrollDoesNotBounceWhileMeasuringHistory` 在向上滚动的第 13 次输入后复现：没有新输入的下一帧，卡片从 y=78 移到 y=196，回落 118dp；2× 下从 157px 移到 393px。回归还检查实际经过至少 10 张卡片，避免空列表或未滚动时误通过。

调用路径为 `views.go:conversationScroll` → Keel `kit.MessageScroller` → `kit.VariableListView.Render`。列表用估计高度构建屏外占位，绘制后才读取新挂载行的实际高度，再把锚点恢复留到下一帧。新进入预渲染区域的短思考组和长 diff 卡片高度相差较大：当前帧内容先偏移，下一帧恢复位置，于是出现回落。消息数据不变也会触发，不能把这个故障归因于后台快照覆盖滚动状态。

底层补丁在布局完成、绘制开始前读取已挂载行的高度，用当前锚点计算本帧位置补偿；滚轮事件随后照常参与绘制，绘制后再记录新的阅读锚点和高度缓存。补偿按物理像素比较，避免小数 dp 的求和误差持续请求重绘。虚拟化、自动跟随底部和显式消息跳转仍保留。

回归与验证：

- OneCatch 新增测试覆盖 1×/2×、连续双向滚动、停止输入后的前三帧，以及期间内容不变的后台快照；原版失败，补丁版通过。
- Keel `TestVariableListHeightChangesPreserveAnchorBeforePaint` 覆盖横向/纵向、1×/1.5×/2×、前一行增长和缩短，以及高度变化同帧收到滚轮事件。检查第一帧及后续两帧，不能只等待位置稳定后断言。临时撤销底层补丁后六组均在第一帧失败，恢复后通过。
- OneCatch 界面包和入口包，Keel 的 kit、el、markdown、依赖边界完整测试，以及相关 vet、滚动和选区复制 race 测试通过。macOS 候选客户端构建通过。
- 另开原生候选客户端，使用“继续迁移工作”的已完成会话副本，在 2240×1520 像素窗口中操作短距离连续上滚、下滚和停止，检查文件预览及文字。该检查确认真实窗口加载与输入可用，未采集高帧率录屏或端到端帧率；逐帧回跳的定量证据来自上述测试。没有发送消息、执行会话工具或修改原会话数据，也未替换用户正在运行的安装客户端。

复验命令：

```sh
# 在 OneCatch，直接使用 go.mod 中的远端依赖：
GOWORK=off go test ./internal/app/keel ./cmd/app -count=1
GOWORK=off go vet ./internal/app/keel ./cmd/app
GOWORK=off go test -race ./internal/app/keel -run 'TestConversation(ScrollDoesNotBounce|GrowingVisible|CopySurvives|RepeatedDrag|SelectionAcrossVirtual)|TestParallelLane' -count=1
# 在 Keel 补丁源码中：
GOWORK=off go test ./ui/kit ./ui/el ./ui/markdown ./internal/deps -count=1
GOWORK=off go test -race ./ui/kit -run 'Test(VariableList|MessageScroller|VirtualLists)' -count=1
```

交付状态：底层修复已直接提交并推送到 Keel 的 `codex/scroll-anchor` 分支，提交为 `2024cc41edd76b6a6ad2a912f84476ae70b2bfcd`，见 [Keel PR #40](https://github.com/dyike/keel/pull/40)。OneCatch 的 go.mod/go.sum 已锁定远端版本 `v0.3.3-0.20261016113346-2024cc41edd7`。这是可下载的提交版本，尚未合入主分支或发布正式标签；不能归入原来的 v0.3.2。

本机 go.work/go.work.sum 已删除，不使用本地 replace 或手工修改模块缓存；临时补丁副本也已移除。关闭工作区后，已再次通过 OneCatch 界面包和入口包完整测试、相关 race、vet、macOS 构建和 go mod verify；确认下载的模块源码与 Keel 提交逐字节一致。后续构建直接读取 go.mod 中的远端版本。测试日志、隔离会话副本和候选客户端位于 `/tmp/onecatch-scroll-anchor`；临时目录不保证长期保留。

## 模型回复中的图片点击预览（2026-10-19）

用户反馈模型返回的图片不能点击放大。附件图片走 `conversationAttachments`，已有预览；模型回复中的 Markdown 图片走 `conversationDocument` → Keel Markdown，默认只有图片绘制，未链接的图片没有点击动作。这是两条不同的路径，不能用附件预览测试代表回复图片可用。另确认 HTTP(S) 图片需要显式链接 Keel 的 `ui/netimage`，本仓原先没有启用。

`conversation_images.go` 在创建文档时安装局部 AST 转换器，为未链接的 Markdown 图片添加内部预览动作。原始正文和图片排版不变；已有显式外链的图片保留原链接。插件只在新文档创建时安装，后续流式追加继续用 `Append`，不逐帧重设插件或正文。内部动作仅接受该文档登记过的图片，并使用固定长度摘要作为标识，避免把完整 data URL 复制进链接和语义树。

图片仍由 Markdown 异步加载，解码后在后台统一成原生绘图可直接使用的 RGBA，预览共享同一份像素，不再次读取文件或请求网络，也不在点击时重复转换解码器的像素格式。异步加载器与 UI 之间通过互斥锁交换像素引用，图片状态随文档生命周期释放；不是进程级图片缓存。预览挂在窗口根节点，不能放在 `el.Embed` 的文档根内，否则会被消息的裁剪和视口限制。弹窗沿用附件预览的等比尺寸与 Esc/关闭按钮行为。

新增 `TestConversationMarkdownImageClickPreviewsLoadedPixels`：1×、2× 下覆盖本地文件、HTTP、data URL 和空 alt，实际点击图片链接、检查预览绘制、按 Esc 关闭、流式追加后重新点击；HTTP 场景还检查始终只有一次请求。`TestConversationLinkedImagesKeepTheirDestination` 验证显式图片外链没有被改为预览。在隔离工作区临时撤销图片动作插件后，指针用例因图片不可点击而失败，恢复插件后通过。路由测试不启动原生事件循环，因此不声称其缩略图的异步完成已在窗口中显示。

界面包和入口包完整测试、相关 race、vet 与 `git diff --check` 通过。独立原生窗口使用一张真实界面截图作为 Markdown 图片，已看到加载后的缩略图，并通过鼠标点击打开未被消息区域裁剪的大图。没有操作用户正在运行的安装客户端，也没有发送消息或执行 Agent 工具。原生关闭检查因自动化连接超时未完成，Esc 关闭的验证来自指针/键盘路由回归。网络图片的证据来自本地 HTTP 测试，未额外访问第三方图片服务。

本轮仍使用 go.mod 中的 Keel v0.3.3，无本地 go.work、replace 或模块缓存改动。补丁尚未发布。复验：

```sh
go test ./internal/app/keel ./cmd/app -count=1
go test -race ./internal/app/keel -run 'TestConversationMarkdownImage|TestConversationLinkedImages|TestConversationCopySurvivesUnrelatedMessageSnapshot' -count=1
go vet ./internal/app/keel ./cmd/app
```

## 后续消息逐条发送与队列编辑（2026-10-19）

用户反馈单 Agent 空闲发送时待发区闪现、多条排队消息一起消失，以及队列消息无法编辑。代码中有两条对应路径：`SubmitRunMessage` 在空闲时也先写入 `pending`；调度器的 `ClaimInstructions` 则在步骤边界一次领取所有待执行消息。旧排序还在创建时间相同时按随机 ID 排序，不能保证入队顺序。

空闲发送现在先持久化为 `ready`，立即进入对话，随后恢复原运行；只有 `pending` 出现在待发区。`ready` 仍可在恢复校验失败后通过空指令恢复，保留已有的附件持久化和防重复机制。正文仍经 `conversationSource` 同步，没有修改选区组的文档更新规则。

普通后续消息只在上一轮完成、下一次恢复开始时领取一条，依次沿用原会话；初始任务、暂停恢复、步骤重试和中间步骤不顺带领取后续消息。循环工作流在新一轮开始时可领取一条。步骤定向指令仍按步骤边界投递。“调整方向”提升原消息，其他后续消息继续排队。相同创建时间保留持久化的插入顺序。

待发区增加编辑、保存和取消。编辑只改原记录的正文，保留 ID、创建时间、附件和执行方式；保存与领取共用仓库锁，消息已经领取或删除时拒绝保存，并在界面保留编辑内容。输入框里的另一份草稿及附件不受影响。

回归测试覆盖三条消息各自进入一轮且其余仍为待执行、首次步骤开始前入队仍等待下一轮、调整方向不取走其他消息、相同时间的 FIFO、重新读取存储后的编辑内容，以及领取后拒绝改写。原生指针和键盘路由测试检查点击编辑、修改、保存、取消及过期保存；附件恢复被拒绝的测试同时检查直接发送记录为 `ready`。`TestDirectInstructionIsVisibleBeforeDispatchClaimsIt` 检查该状态立即进入正文且领取后不重复。

```sh
go test ./internal/repo/workflows ./internal/usecase/workflows ./internal/service/desktop ./internal/app/keel ./cmd/app -count=1
go test -race ./internal/repo/workflows ./internal/usecase/workflows ./internal/service/desktop ./internal/app/keel -run 'Test(InstructionFollowUp|InstructionSteering|FollowUpWaits|FollowUpsRun|PendingInstruction|QueueFollowUp|SubmitRunMessage|AttachmentContinuation|DirectInstruction|ConversationCopySurvivesUnrelatedMessageSnapshot)' -count=1
go vet ./internal/repo/workflows ./internal/usecase/workflows ./internal/service/desktop ./internal/app/keel ./cmd/app
```

相关包完整测试、相关 race、vet 和 macOS 发布打包通过。本轮修复纳入 v0.5.4 发布。已检查 860dp、420dp 的队列与编辑状态离屏截图，位于 `/tmp/onecatch-message-queue`。使用 go.mod 中的 Keel v0.3.3，无本地 go.work 或 replace；未在用户正在运行的安装客户端中验证。测试和离屏截图不能代替真实窗口中的发送、编辑与队列切换验证。

## 弹窗淡入淡出与测试帧时钟（2026-11-12）

升级 Keel 到 v0.4.5（`6661a65 feat(motion): integrate element animations and transitions`）后，`TestConversationAttachmentImagesAndPendingMessages` 与 `TestAttachmentImagePreviewFitsContent` 的三个子用例失败。对照实验把变量锁定在这次升级上：在同一工作树把 Keel 单独降回 v0.4.3，四个用例全部通过；升回 v0.4.5 再次失败。TRAE 读取改动与图片预览无关，不是原因。

根因是 Keel v0.4.5 给 floating 层引入 160ms 的 presence 淡入淡出，`ui/kit/presence.go` 的 `floatingPresence` 由 `kit.Dialog` 自动采用，退场期间层保持挂载并置为 `Inert`，等动画结束才释放。存在两个失败面：

- 退场：Esc 后组件不会立即从语义树消失，需要真实时钟推进到动画结束。测试的 `frame()` 原先每帧传 `Now: time.Now()`，两次连续调用间隔只有微秒，160ms 的补间几乎不动，`Visible` 恒为 true，于是报 `Escape did not close the image preview`。
- 入场：点击后只渲染一帧就截图，入场动画的 pose 仍接近起始值，元素被缩放淡出，报 `preview viewport contains blank space`。

这是测试帧时钟的问题，不是 OneCatch 组件或 Keel 的缺陷：`ui/el/presence.go` 按帧时钟采样，`gtx.Enabled()` 在测试路由下为 true（`Source.r != nil`），状态会正常持久化并推进，只是没人推动时钟。

修复让布局帧使用受控递增时钟。`alignmentRouter` 的 `frame()` 每次 `clock = clock.Add(alignmentFrameStep)`，`alignmentFrameStep` 取 250ms，超过 OneCatch 打开的所有过渡，一帧即可到达静止姿态；`interactionPixelsScaled` 单独构造的截图帧同样加一个步长，保证截到的是静止姿态而不是入场首帧。这样 101 个调用点无需逐个修改，保留用户可见的淡入淡出，也不再依赖墙钟。

验证：`go test ./internal/app/keel -count=1` 整个界面包通过，`go test ./... -count=1` 全仓通过，`go vet ./internal/app/keel ./internal/usecase/agentrun ./cmd/app` 与 `git diff --check` 通过。改动仅限测试辅助与两个弹窗回归测试，未改生产代码。

由于无法在真实窗口观察，本次没有录制淡入淡出动画的实际观感，也未在用户正在运行的安装客户端中验证；测试通过只证明静止姿态下的语义、尺寸和像素正确，不能据此认定动画时长与缓动符合预期。

## 团队正文选区和工具调用复制

截图中深色主题的选区底色偏亮，拖选跨过工具组时只有前后正文出现高亮。仅凭截图无法判断剪贴板内容。深色主题现使用较深的选区背景。工作台、团队主会话和任务详情分别维护正文选区，复用 `syncMessageDocument` 同步文档。拖选正文仍跳过工具记录，避免无意带入日志。

工具行末尾可直接复制完整命令或参数。展开工具组后可按调用顺序批量复制，调用间用空行隔开，跳过审批、提问和结果。需要输出时，展开对应调用并使用结果区的复制按钮。行尾复制和展开使用独立的点击区域。

离屏回归 `TestToolSummaryCopiesWithoutOpening` 检查单条和整组复制的内容及折叠状态。`TestTeamCrossMessageSelectionAndFullCopy` 在 1× 和 2× 下验证跨消息拖选、其他消息改写后的选区以及整条消息复制。这些测试覆盖事件路由和应用发出的剪贴板写入请求，尚未在安装客户端中验证系统剪贴板或输入法。

## Wayland 输入框粘贴

输入框 Ctrl+V 走 `app.readClipboard`。Keel v0.6.10 的 `clipboard.Read` 需要当前焦点窗口的 Wayland 连接，未设置时可能回退到 X11。每次读取前传入当前窗口的 `WaylandDisplay()`，避免窗口重建后复用旧连接。终端中的 X11 报错本身不能证明对话选区丢失。

已在隔离的 Sway 会话中用 Keel 测试窗口和实际粘贴回调验证中英文文本、PNG 的 Ctrl+V。未在用户正在运行的 OneCatch 窗口验证。回归时还应检查切换焦点后从其他应用粘贴、图片附件预览和空剪贴板处理。

后续用户在加载上述改动后仍报告底部消息框 Ctrl+V 无效。Linux Wayland 下现优先用 `wl-paste` 异步读取纯文本，保留原始换行和空格。缺少命令、超时、读取失败或同时提供图片和文件格式时，回到 Keel 的富剪贴板读取。文本由 Keel 原有输入文档处理，沿用其选区和版本检查。

`TestWaylandPasteTextAndRichFallback` 用模拟命令验证文本保真和附件分流。在隔离的 Sway 原生窗口中，使用 OneCatch 的 `a.composer` 和暂停会话数据连续三次 Ctrl+V，每次追加一份中英文文本，另测 PNG 成功暂存一个附件。模拟键盘立即退出时曾漏掉按键，保持设备连接后空输入框也能接收粘贴。此现象不足以判定用户 Hyprland 环境的故障原因，仍未在该窗口实测。

## Codex app-server 图片输入与回复预览

本机 Codex CLI 0.180.0 的 `app-server generate-ts` 中，`v2/UserInput` 支持 `localImage`。首轮从任务已保存的附件取图，后续从本轮人工消息的附件取图。`composeStepInput` 将图片路径独立传给 `sendCodexTurnStart`，避免把用户正文中看起来像路径的文字误当成图片。普通文件仍保留文字说明。

原先 `item/completed` 未处理 `imageGeneration` 和 `imageView`，工具结果也只提取文本。现在将本地图片转为独立的 Markdown 图片消息，复用异步加载和点击预览。内嵌图片保存到用户缓存目录下的 `onecatch/agent-images`。清理缓存或移动原文件后，相应历史预览可能失效。只有 fileId 且没有本地路径或图片字节时，显示无法预览的提示。

验证覆盖 `TestCodexTurnAttachments`、`TestCodexNativeImageTurn`、`TestCodexImageNotifications`、`TestCodexInlineImages`，以及 `TestConversationMarkdownImageClickPreviewsLoadedPixels` 的 codex-file 分支。协议样例与离屏预览测试不代表已在安装客户端调用真实模型验证。

## 团队任务详情与只读归档（2026-12-31）

当前 `T-` 任务通过 `/api/tasks/get` 读取请求、执行摘要和事件。该接口只返回最近五轮摘要和有限的事件窗口。`threadRecordsSince` 使用事件时间和同毫秒内的顺序增量返回，避免窗口向前滑动后按数组长度漏读消息。后台刷新仍经 `pollTeamConversation` 和 `core.UpdateIf`，没有内容变化时保留已有文档。`ts_` 会话只从归档读记录，保留原有字节偏移方式，隐藏所有待发送操作。

`TestHubThreadRollingWindow` 覆盖窗口滑动和同毫秒事件，`TestTeamConversationHubFollowUp` 覆盖发送线程消息时已有读取请求仍在返回的情形。旧版排队、工作流和 DSH 描述仅用于追溯历史。这些是服务和离屏界面回归，不代表真实客户端的拖选、滚动或性能已经验证。

## 自主团队完整对话与工作台会话

截图显示排队任务打开“完整对话”时出现“任务列表尚未更新”。旧入口在工作台的 `a.tasks` 中查找任务，命中后调用 `openTask`，会替换工作台当前会话。截图无法确定当时任务未进入缓存的具体原因。

当前团队对话有独立的消息列表、选区、滚动位置和跟进输入框。打开 `T-` 任务时读取团队服务返回的记录。`internal/service/teamlog` 只保存对话数据类型和归档读取逻辑。打开旧的 `ts_` 会话时按文件偏移读取，状态固定为归档。后台读取通过 `core.UpdateIf` 应用，关闭页面后丢弃过期回调。参见[自主团队模式](team-mode.md)。

桌面离屏回归 `TestTeamFullConversationWithoutWorkbenchCache` 读取临时目录里的旧会话，检查返回后工作台草稿、工作流和消息记录保持不变。`TestReadProjectArchive` 检查项目索引、会话身份、偏移量和损坏的日志。`TestWorkbenchTasksExcludeTeamAndHistoricalRepairs` 覆盖旧团队任务和诊修记录。

旧版队列和工具审批已移除。桌面和手机通过团队服务卡片答复审批，历史工具请求只供查看。`TestArchivedTeamToolPromptIsReadOnly` 和 `TestTeamOldToolApprovalIsReadOnly` 覆盖这一点。工作台继续支持待发送消息编辑。`TestAllMobileInputsLongPressAndCaretScrub` 和 `TestWorkbenchQueuedEditorKeyboardResize` 检查手机和平板的触控编辑及键盘缩放。这些检查没有覆盖安装客户端。

## 重启后的待发送队列（2026-12-28）

截图中有三条待发消息，点击“调整方向”后出现 `run_invalid_state: run is not actively executing`。本机记录显示执行状态仍为 running，但工作目录锁指向已经退出的旧进程。普通输入框走 `SubmitRunMessage`，队列按钮走 `SteerInstruction`。原队列路径先记录 `instruction.steered`，再尝试中断当前客户端没有接管的执行，失败后回滚队列。因此单看这条事件无法证明消息已发送。

队列操作现在区分活动执行与中断恢复。活动时继续使用“调整方向”。未接管的 running 或因 interrupted 暂停时显示“恢复并发送”。对前者，服务在更改消息优先级前通过 `recoverBeforeSend` 检查同一执行的失效锁，并在恢复时重新取得工作目录锁。没有锁不能证明进程已退出。读取历史或打开队列不会自动发送消息。

`TestSteerInstructionAfterDesktopCrash` 修复前复现原始报错，修复后检查活锁拒绝、失败不记录成功事件，以及恢复后仅选中消息进入本轮，另两条仍在队列。`TestPendingInstructionDeleteThroughNativeControlKeepsDraft` 覆盖离屏按钮状态。实际任务已单独备份并恢复到暂停，队列文件与备份逐字节一致。未在安装客户端发送真实队列消息。

## 手机续发文字后桌面会话缺少用户消息（2026-12-28）

用户反馈手机发出的文字要退出桌面会话再进入才显示。已打开的窗口通过 `runstate.View.Instructions` 更新用户消息，重新打开则由 `GetRunDetail` 额外读取工作流事件。旧的 `hostedRuns.Start` 在续发纯文字时直接调用 `ResumeRunConfigured`，正文只进入 `run.resumed` 事件，实时推送里没有这条消息。

手机续发文字与附件现在统一走 `SubmitRunMessage`。空闲时写入 ready，领取后同一 ID 变为 applied，运行中仍按队列规则处理。保留历史 `run.resumed` 的读取逻辑。无需增加轮询或重新加载对话。

`TestHostedRunsShareDesktopExecutionAndSurvivePhoneDisconnect` 在模拟引擎仍阻塞时检查桌面推送，修复前失败，修复后通过，并检查重新读历史时正文只出现一次。`TestDirectInstructionIsVisibleBeforeDispatchClaimsIt` 覆盖桌面正文从 ready 到 applied 的去重。以上是自动化测试，尚未进行已安装客户端的手机和桌面联调。

## 手机查看 agy 会话时整段出字（2026-12-29）

用户反馈手机上看不到逐步输出。本机 OneCatch 事件记录中有多次增长的最终回答，也有只有一次可见增量的思考段。工作流会合并增量，落盘记录无法确定 ACP 原始分块数或手机实际绘制次数。

原先 `hostedRuns.WatchRun` 把所有变化转为通知，`streamSharedRun` 等 400 毫秒后重新读取会话并发送最近一页。手机的 `WatchRun` 在更新界面前可能同步重写全部历史缓存。两端协商 `onecatch.text.v1` 后，当前末条消息或思考的连续增量通过 WebSocket 直接发送，每次发送前检查会话访问权限。流切换、版本缺失或订阅积压时重新读取快照。旧版仍可使用整页快照。手机在内存里合并实时更新，订阅结束时保存缓存。

`TestMobileLiveAgyText` 修复前复现了思考内容增长未改变行签名，以及当前回答下方多出上一轮摘要。修复后检查正文原位追加和收尾去重。`TestHostedRunWatchStreamsOnlyProse` 检查事件筛选与慢订阅恢复，`TestWatchRunDeliversLiveTextBeforeCompletion` 通过配对 WebSocket 验证中间版本、重复版本及缺失版本恢复。以上测试不能确定用户设备上出现整段输出的唯一原因。复测时应同时检查手机是否回退到了 HTTPS 轮询。

补充验证使用 Linux 上的 agy 1.6.4、gemini-4-neon、high 和临时空目录。真实 ACP 事件经过工作流、桌面共享服务和本机配对 WebSocket 到达移动端服务。5 个思考块间隔约 4.4 至 5.6 秒，13 个回答块在约 1.37 秒内到达。移动端服务在结束前分别收到 5 次和 11 次文本增长，拼接的 384 字符回答与最终结果一致。`TestAgyACPStreamsBeforePromptResponse` 单独检查每个 ACP 通知到达时立即发出增量。

`TestMobileLiveAgyText` 还复现了正文末尾换行导致结束时另加一条相同摘要。工作流会去掉摘要两端的空白，手机现在只在比较时忽略首尾空白，保留正文原文。Pixel 8 上分别执行 Android 版 WebSocket 回归和离屏界面回归各三次，均通过。前者使用模拟服务，后者使用模拟事件，尚未在安装后的界面中联调真实模型。

## agy 的 ACP 分块与桌面回复段落重复排查（2026-12-29）

用户在 Mac 上看到同一条回复内有一段文字重复。Linux 本机使用 agy 1.6.4、gemini-4-neon、high，在空目录用普通中文问答测试。新会话直接读取 ACP，收到 5 个 `agent_thought_chunk` 和 12 个 `agent_message_chunk`。思考块间隔约 2.4 至 5.4 秒，404 字符的回答从第一块到最后一块约 1.2 秒。`session/prompt` 的结束响应只含停止原因和用量。分块大小与间隔是这次的观测值。

同一测试会话经 OneCatch 的 `session/resume` 续聊，收到 4 个思考块、8 个回答块。工作流默认在 80 毫秒内合并实时增量，本次分别推送 4 次和 7 次。落盘增量另有 500 毫秒合并窗口。`acpClient.finishTurn` 会把最后回答放入 `KindResult`，桌面 `transcript.visible` 过滤该事件。`StreamEnd` 的全文按流替换，不能把它和之前的增量直接拼接。

将续聊帧与重复投递、快照交错回放，1× 和 2× 离屏检查中，回答的文档原文和渲染文本均未出现额外段落。`TestAgyReplyDuringSnapshotReplay` 使用模拟帧逐次核对快照抢先到达、结束全文和结果事件，并保留不同版本中有意重复的文字。相同文本或相同 ACP `messageId` 都不足以判定某个块是重发。

尚未在用户的 Mac 上复现。再次出现时，对比同一时刻的截图和消息下方“复制消息”取得的原文。原文也重复时，核对同一步骤、同一 `streamId` 的增量与结束全文。只有画面重复时，检查 Markdown 渲染和窗口绘制。另记录生成结束和重开会话后是否仍然重复。

## Android 复制与粘贴回归（2026-12-29）

升级到 Keel v0.6.15 切用内置触控选区与长按菜单后，用户反馈 Android 端复制、粘贴再次失效。排查发现四处关联根因均在 Keel 底层：

- **Android 剪贴板写入/读取在无 Looper 的后台 JNI 线程执行**：`gio/app/os_android.go` 的 `WriteClipboard` 与 `ReadClipboard` 直接经 `runInJVM` 调用 `Gio.writeClipboard` / `Gio.readClipboard` 并传入 `android.appCtx`。Android 10-15 在无 Looper 线程调用 `ClipboardManager` 会抛异常并被 `WriteClipboard` 静默忽略，导致所有复制（Markdown 正文、气泡文本、输入框及复制按钮）和回退读取失效；`Gio.readClipboard` 对 `coerceToText(ctx)` 也缺少判空。现改为通过 `runOnMain` 在 Android 主 UI Looper 线程执行，并优先取当前 `GioView.getContext()`（前台 Activity 上下文），`Gio.java` 补充空指针保护。
- **底部输入框长按被键盘弹出与回复栏展开取消**：Keel v0.6.15 在 `ui/el/input_touch.go` 中用 `rootOrigin.Sub(touch.pressOrigin) > 3dp` 取消长按。OneCatch 对话底部回复栏 `replyDock` 在聚焦时会向上展开 40dp，且软键盘弹出还会将视口上推约 300dp，直接触发漂移取消，导致无法长按呼出“粘贴”浮窗。现改为比较祖先滚动容器的累计偏移 `scrollParentOffset()`，仅在实际滚动时取消长按，保留键盘/底栏位移场景下的长按，并在静止长按触发时沿用 `touch.pressLocal`。
- **保留帧 `repaint` 漏绘触控浮层与剪贴板刷新**：真实窗口启用 `RetainFrames()` 后，`ui/el/repaint.go` 的 `repaint()` 缺少 `beginTouchOverlay()`、`paintTouchOverlay()` 与 `flushClipboard()`，在长按激活帧伴随触控微抖动时会漏绘浮层或延迟写入剪贴板。现已补齐。
- **Markdown 浮动菜单未继承选区焦点**：`ui/el/touch_overlay.go` 的 `ShowTouchPill` 传 `keepFocus = nil`，现当存在活跃手柄时自动继承 `handleKeepFocus`，避免点击“全选/复制”时丢失选区焦点。
- **浮动菜单边角/分隔线漏点与输入框复制跨帧延迟（偶发复制不上）**：`paintTouchPill` 原先没有整条胶囊的底托命中区，且每个按钮命中区被 20dp 圆角和 4dp 外边距、1dp 分隔线裁切，拇指落在边角或分隔线会穿透到根背景触发 `blur`，弹窗直接消失但不写入剪贴板；此外点击“复制”未执行 `pointer.GrabCmd`，输入框“复制/剪切”还延迟到下一帧才读选区。现为整条胶囊添加命中底托并改为无缝矩形按钮命中区、按下时抓捕指针，输入框点击“复制/剪切”当帧立即调用 `WriteClipboard`。
- **会话底部回复框空光标与占位文字垂直/水平偏移**：`replyDock` 改用独立 `replyModelLabel` 绘制占位提示并给 `draftEditor` 传空字符串 `""` 后，`ui/internal/editorstyle/caret.go` 在 `style.Hint == ""` 时跳过 `hintBaseline` 对齐与 2dp 前置间距，导致空光标退回 Gio 空缓冲区基线（在 2.625× Pixel 8 布局下比占位文字高 8–10px、比首字高 9.5–12.5px），同时左半边被裁切并紧贴占位首字母；大字号下 `replyModelLabel` 固定 `H(size)` 也会和增高的输入框错位。现 `editorstyle/caret.go` 在空编辑器无可见提示时改用 `"国Ag"` 计算基线且不裁切左半边光标，`replyDock` 传入 `" "` 保留 2dp 光标前置间距并用 `max(size, line)` 对齐占位容器高度；离屏像素测试 `TestReplyDockFocusedCaretAlignsWithModelHint` 确认 1×/1.3× 字号与平板下光标与占位垂直中心误差 ≤ 1.5px、水平间距 ≥ 2dp。

回归与验证：

- Keel 新增 `TestInputTouchLongPressSurvivesKeyboardResizeAndCancelsOnScroll`、`TestEmptyCaretWithoutHintMatchesTypedBaseline`，覆盖底部输入框随键盘缩高保持长按粘贴、滚动取消长按、输入框复制即时写入剪贴板以及空编辑器无可见提示时的光标基线。
- OneCatch 新增 `internal/app/mobile/clipboard_touch_test.go` 与 `TestReplyDockFocusedCaretAlignsWithModelHint`：`TestAndroidReplyDockLongPressPasteAcrossKeyboardAndExpansion` 修复前复现底部回复栏展开加键盘缩高导致长按取消，修复后通过并验证点击“粘贴”写入草稿；`TestAndroidConversationMessageLongPressCopyWithRetainFrames` 在 `RetainFrames()` 与触控微抖动/边角点击下验证用户气泡和助手 Markdown 的长按、全选、复制。
- Keel 修复已合并至 `main`（提交 `1c0a7b4`）并发布正式标签与 GitHub Release [`v0.6.16`](https://github.com/dyike/keel/releases/tag/v0.6.16)。OneCatch 已移除本地 `go.work`/`go.work.sum` 与临时 Keel worktree，并将 `go.mod`/`go.sum` 锁定为 `github.com/dyike/keel v0.6.16`。
- 在 `GOWORK=off` 下复验通过：`go mod verify`、`EGL_PLATFORM=surfaceless go test ./internal/app/mobile ./internal/app/keel ./cmd/app -count=1`、`go vet ./internal/app/mobile ./internal/app/keel ./cmd/app` 与 `ANDROID_HOME=/home/ityike/Android/Sdk go tool keel build -target android -arch arm64`（产出 `dist/android/onecatch-keel.apk`）。

本机当前未连接 `adb` 真机，尚未在 Android 实体机上安装复测 `v0.6.16` 对应的最终 APK；测试与 APK 编译通过不等同于真机验收。

## 手机自主团队执行状态停在打开时（2026-12-30）

用户反馈手机查看自主团队任务时状态没有持续更新。移动端的 `refreshTeam` 原先只读团队快照。任务会话的标题、工具状态和中断按钮优先使用 `TeamSession`，这份数据只在打开、手动刷新或追加指令后读取。修复前，`TestTeamSessionPollFollowsExecution` 用本机配对的 HTTPS 测试服务模拟排队后开始执行，3 秒内只收到首次会话请求，手机仍显示排队。`TestTeamQueuedFollowUpDoesNotMaskTool` 另复现了没有工作台队列 ID 的待发指令让“读取文件”变成“思考中”。

现在可见的待运行、排队、派发和执行中会话每次读取完成后等 1 秒，按 `NextOffset` 读取新增记录。电脑端分开保存事件和会话状态，即使没有新增记录也要处理状态、待发队列和用量变化。任务结束或读取失败后，回到团队快照的刷新节奏。切换任务或离开页面时取消会话请求和计时器，返回前台时从原偏移量继续。任务列表按同一任务 ID 和电脑端时间采用较新的会话状态，保留调度器独有的计划、异常和待决策状态。

全仓测试和移动端相关竞态测试通过。Pixel 8 上独立运行 Android 测试程序两轮，覆盖上述故障、前后台切换、无新记录时完成、历史阅读位置、问答草稿和长按滑动光标。配对服务使用模拟任务，界面使用离屏窗口，尚未在安装客户端与真实电脑任务之间联调。

## 手机 Codex 执行动效只显示思考（2026-12-30）

用户反馈执行期间看不到工具调用。本机一段 Codex 团队记录中，119 次有结束事件的调用有 55 次耗时不足 100 毫秒。工作台合并推送或团队按偏移量读取时，可以一次收到调用和结果。修复前，`TestCodexBatchedToolActivity` 和 `TestCodexTeamToolActivity` 都复现了 `transcript` 配对结果后，`activeProcessActivity` 直接返回“思考中”。

工作台和团队会话在重建消息时通过 `trackToolActivity` 记录手机首次看到新工具的时间。执行中的工具优先。短调用在首次看到后的 1.5 秒内显示对应图标和完成或失败提示。新思考、回复、授权、问答或任务结束可提前切换。首次加载不回放历史，重复快照不延长提示，减少动态效果时只在到期时请求一帧。团队内同一轮、同一流的工具参数修订更新原调用。解析 Codex 的 `bash -lc` 等包装后再区分搜索、读文件、测试等操作。

`TestCodexToolActivityExpires` 用模拟时钟验证到期、重复刷新和长命令。按事件时间每秒分组离线回放上述记录，含调用的 118 批中，91 批显示执行中的工具，27 批显示短调用完成或失败。全仓测试、移动端相关竞态测试和 Pixel 8 上两轮独立 Android 测试通过。图标变化由离屏截图验证，尚未在已安装的客户端上观察真实 Codex 任务。

## 旧版记录 · 自主团队追加消息的待发送队列（2026-12-30）

执行期间，`teamrun.Queue` 会把追加消息写入会话的 `Pending`，直到开始下一轮才在事件日志中写入用户消息。因此即使日志偏移量和任务状态都没变，`pollTeamConversation` 也要比较等待中的消息。运行时第一项是当前轮，已排队但尚未执行时第一项仍在等待。桌面和手机通过 `Session.WaitingTurns` 使用同一规则。

桌面任务对话复用工作台的队列列表、附件预览和标题。展开和收起任务概览时保留同一个会话实例、输入框和队列。概览中的原始请求与最新进展使用团队页的选区，和对话正文的选区独立。发送完成时如果还有旧读取在途，等它返回后从原偏移量重新读取。仅队列变化时不重建对话文档。团队队列独立调度，不调用工作台的编辑、删除或调整方向接口。

`TestTeamConversationPendingQueue` 用临时团队队列和阻塞的测试引擎模拟连续追加消息、旧读取晚到、展开和收起概览、切换会话和依次开始执行。离屏测试已验证队列计数、顺序和草稿保留，尚未在安装客户端向真实团队任务发送消息。

### 桌面任务详情的队列宽度与底部留白（2026-12-31）

用户截图中，待发送队列横跨任务详情页，输入框居中，最后一条工具记录与队列之间有明显空白。修复前，`TestTeamConversationDockAlignment` 在 1900 dp 窗口测得队列列表宽 1565 dp，编辑框宽 858 dp。`teamConversation` 把列表直接挂到了页面根节点。同时，`message` 为最后一行保留了工作台悬浮输入框的高度，团队输入框已在正常布局中占位。

团队会话现在由 `teamFollowUp` 选择当前会话的可编辑队列或旧版只读列表，`teamInputWrap` 将队列和输入框放在同一个限宽列。`ts_` 会话的最后一行不再保留工作台的悬浮输入框间距。`TestTeamConversationDockAlignment` 检查 480、1100、1900 dp 下打开和收起任务概览时的列宽、居中和末条工具位置。短对话按正常顺序从顶部排版。

`TestTeamConversationCompactProcess` 检查执行中默认显示最新工具、折叠时仍能审批、展开能查看完整记录以及执行结束自动收起。以上为离屏回归，未用已安装客户端操作真实队列。

## 自主团队消息气泡与长消息预览（2026-12-30）

主会话直接渲染 Markdown，任务对话通过 `el.Embed` 布局。深青色气泡的文字配色需要在嵌入的渲染入口内应用，外层配色负责渐隐和展开按钮。两处都沿用原始文档、链接和复制逻辑。

在 Keel v0.6.22 离屏测试中，连续 28 行、行间没有空行的单段 Markdown 在工作台和团队对话中都会截断。文档的 `IsClamped()` 此时仍可能为假。共用的对话预览在布局高度达到预览上限时也显示「显示更多」。恰好等高时可能多显示一个展开入口。多段消息继续使用原有文档检测。

`TestTeamLongUserMessageDisclosureInConversationScroller` 覆盖单段消息的展开和收起，`TestLongUserMessageDisclosureReflowAndFullCopy` 覆盖多段消息与完整复制。离屏截图和测试未覆盖安装客户端中的真实输入。

## 自主团队对话字号（2026-12-30）

团队任务使用独立的对话实例。打开时要继承聊天字号，设置变化时同步到当前实例并使滚动列表重新测量。主会话和任务对话通过同一个 `chatDocument` 按聊天字号缩放，分别保留文档缓存与选区。清理时间线时同步清理对应的嵌入视图。

Keel v0.6.22 默认的 Markdown 一级和二级标题分别为 24sp、20sp，正文为 15sp。团队对话在解析时将一级标题映射到 17sp 的样式，其他标题使用正文大小的粗体，再按聊天字号等比缩放。原始 Markdown、代码块与 JSON 保持不变。

`TestTeamReportTypography` 在离屏布局中检查四档字号下主会话与任务结果正文的行高、标题层级及原文。跨消息选区和复制另由 `TestTeamCrossMessageSelectionAndFullCopy` 和 `TestTeamOutcomeCardRendersStructuredSectionsAndHidesRawJSON` 验证。尚未在安装客户端中验证。

## 自主团队取消请求和会话状态（2026-12-30）

手机「中断」和「取消任务」都会发送 `cancel`。修复前，`TestTeamCancelFromPhone` 在桌面直接运行和后台服务代跑两种情况下都收到 `unknown team action`。手机把拒绝原因写到团队页的错误字段，完整对话未显示。队列原先共用一个执行上下文，缺少停止单个会话的入口。

打开的会话会提交任务、会话和轮次标识。队列只向对应执行器发出取消信号，保留运行名额直到退出。手机在「取消中」继续读取会话，进入「已取消」后停止快速轮询。操作错误在会话内单独显示，避免被成功的后台读取覆盖。取消期间保留输入焦点和草稿，暂时禁用发送。

`TestTeamCancelButtons` 用配对测试服务验证两个入口、旧版电脑端提示和会话状态变化。`TestTeamCancelControlForActiveConversation` 检查桌面对话按钮。`TestCodexTeamCancelConformance` 使用本机 Codex CLI、隔离配置和本地模拟模型，核实取消后模型请求断开且原线程 ID 保留。全仓测试、相关竞态测试和 Pixel 8 上的独立 Android 测试通过，覆盖长按选区、滑动光标和键盘缩放。Pixel 8 已安装并核对安装包。电脑端只替换了程序文件，保留了原进程，未用已安装的两端取消真实任务。

## 旧版记录 · 自主团队完整对话中待发送消息没有操作菜单（2026-12-30）

手机的 `teamSessionToRunView` 只传文字、附件和时间。气泡收到空的 `queueID`，点击后不会打开菜单。修复前在 `TestTeamFeishuReadUnreadReceipts` 中点击未读气泡，找不到「编辑待发送消息」。电脑端的完整对话也只渲染已经写入日志的消息，缺少单条队列操作。

用户追加的待发消息现在有持久化 ID。旧记录用入队时间识别，有歧义时拒绝操作。队列修改与派发共用事务锁，同时核对会话、消息 ID 和原文。已被领取或被另一端修改时保留编辑稿供复制。手机复用工作台气泡菜单和编辑框，提交到团队会话。编辑框顶部固定，保留下拉关闭。电脑端复用待发送列表，队列变化可独立刷新，无需重建正文文档。

`TestTeamPendingMenuThroughPairedService` 通过配对测试服务读写临时队列，覆盖保存、撤回、冲突和草稿隔离。`TestTeamPendingAndSentMessageCopy` 检查待发送原文、已发送用户消息和 Markdown 回复的剪贴板内容。`TestTeamPendingConversationControls` 检查电脑端按钮和队列刷新。`TestTeamPendingEditRecallAndClaim` 验证同文消息、原附件、派发顺序和领取后的保护。全仓测试、相关竞态测试、静态检查和 Pixel 8 两轮独立 Android 测试通过。键盘缩放、长按、滑动光标和下拉关闭均有回归覆盖。电脑端保留正在运行的进程，未用已安装的两端操作用户的真实队列。

## agy 插入消息后显示运行出错（2026-12-31）

iPad 截图中，执行命令显示「工具未返回错误详情」，下方出现 `Antigravity CLI stopped: cancelled`。本机记录显示，12 月 30 日 23:39:38 先有 `instruction.steered`，随后是无输出的失败工具结果和 ACP 的 `stopReason: cancelled`。第 52 轮状态为 interrupted，约 0.8 秒后同一条指令被领取，第 53 轮沿用原会话并成功完成。原日志没有保存发给 AGY 的完整提示词。

`SteerInstruction` 会中断执行，再恢复原会话。修复前，`TestHostedAgySteerDuringTool` 用模拟 ACP 进程复现了两个错误提示，还在恢复请求中读到了上一条指令和插入指令拼接的正文。直接对话中，AGY 已开始输出正文、思考流或调用工具且能恢复会话时，调度器不再重发本轮已投递的文字和附件。单独收到 `KindStarted` 可能只是预分配会话，仍需保留未送达的指令。

ACP 客户端按调用方上下文判断中断。正常结束时也会关闭问答上下文，不能用它判断。只有主动中断后收到取消回执才省略失败事件。AGY 在中断后返回的无输出工具失败会等回执确认，再显示「已中断」。已有错误详情、先前失败或 AGY 自行取消仍按错误处理。历史读取仅在步骤中断且结尾匹配旧版取消事件时修正显示，工具还要有本步骤内先于失败的调整方向记录。原日志不改写。

`TestAgyInterruptedBeforePromptKeepsInbox`、`TestAgyInterruptionKeepsRealErrors` 和 `TestLegacyAgyInterruption` 覆盖投递前中断、真实错误和旧记录。用上述两轮日志的副本离线回放，桌面详情、完整历史和移动端对话均保留一条中断结果，移动端工具组失败数为零。全仓测试、三轮相关竞态测试、静态检查和 macOS 编译通过。尚未用已安装的 iPad 和电脑客户端联调真实 AGY。

## 旧版记录 · 自主团队对话内工具审批无效（2026-12-31）

用户反馈对话内点击授权无效，需切到待审批页操作。手机团队对话复用工作台消息卡片，原按钮调用 `control`，取的是工作台的 `a.run.ID`，待审批页则使用团队会话和请求 ID。现在团队消息绑定所属会话，在当前轮次通过 `RespondTeamPermission` 回答，成功后重新读取会话。电脑独立团队对话没有工作台的 `detail.Active`，从会话状态和轮次确定可操作的卡片。

运行中选择完全访问时，持有执行进程的队列先保存权限，再通知该轮次的工具审批处理器。跨进程操作通过团队后台服务转发。只读策略仍禁止升级。已启动进程不能直接更改沙箱，新的启动参数从下一轮生效。

手机 `TestTeamInlineToolApproval` 通过配对测试服务点击允许和拒绝，检查发送的会话、请求 ID 和授权卡片消失。电脑同名测试检查当前和过期轮次的按钮。`TestTeamGrantFullFromRunningConversation` 覆盖手机菜单，`TestTeamGrantFullDuringApproval` 用模拟执行器检查桌面和后台代跑时当前与后续审批均能放行。尚未用安装客户端操作真实任务。

## 过程中的工具报错与任务状态（2026-12-31）

截图中过程栏显示红色「1 失败」。对应的执行步骤最终为 `succeeded`，其中一条命令运行了修复前的回归测试并返回非零退出码。工具报错数只统计该组里的调用结果。不能根据后续命令成功推断前面的错误已解决，也不能据此判定整个任务失败。

桌面和手机的过程栏使用「1 次工具报错」，展开后仍显示失败标记和可用的错误详情。桌面端把带有用量信息的 `context_compaction` 显示为上下文压缩，保留原始详情，不计入工具调用数。`TestProcessToolErrorsAndContextCompaction` 和 `TestMobileCommandFailureVisibleWithoutOutput` 通过离屏界面验证了提示和展开行为，尚未在安装客户端验证。
