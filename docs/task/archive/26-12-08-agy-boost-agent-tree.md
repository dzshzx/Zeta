# 通用多代理执行树与 Antigravity `/boost` 可视化

目标：建立跨引擎复用的多代理执行树模型（节点树、代理间消息流、通用子代理直开与统一活跃计数），并在此之上为 Antigravity `/boost` 提供对标 `/swarm` 看板的三端可视化与历史复盘体验；保留现有 `conv.swarm` 协议与三端协同工作板不动。

> 顺序约束：按阶段 1 → 2 → 3 → 4 顺序推进。进入阶段 3 改界面前，先出整屏示意图与维护者确认聊天条入口归并（单会话同时出现 `/swarm` 与 `/boost`/多层子代理时的展示方式）和看板版式。

## 进度

- [x] 建立 `agystore` 缓存层与 `AgentTreeReader`，替换 `agybridge` 全部无缓存遍历并与 `SwarmReader` 共用底层状态判定（见「内核缓存层与读取统一」）
- [x] 新增通用 `conv.agent_tree` 协议、泛化 `conv.subagent` 规范键直开、统一核心与中枢去重活跃计数及 `/boost` 流水线投影（见「通用协议、直开解耦与中枢投影」）
- [x] Android、Windows 与 iOS 三端复用现有看板骨架落地 `/boost` 流水线视图、汇报流与历史复盘入口（见「三端原生可视化首期」）
- [x] 收编 `agystore` 存量用量后代遍历，并为 Claude Code 与 Codex 接入同一 `AgentTree` 读口（见「存量收编与跨引擎扩展」）

## 前置核实结论（`agy 1.5.25`）

以下事实均基于本机 `agy 1.5.25` 实盘样本与二进制调用链核实，直接决定底层约束：

1. **统一注册表与消息目录**：Antigravity 的普通子代理、`/boost`（`DeepCoder` / `DeepInvestigator` 及各层 worker）与 `/swarm` worker（除协调者外）全部登记在 `brain/<父会话>/.system_generated/subagents/<子会话ID>.json`（字段含 `conversationId`、`subagentDescriptor.{typeName, role}`、`state`、`spawnStepIndex`、`workspaceUris`）；跨代理委派、阶段汇报与系统通知落在树内各收件节点的 `brain/<会话>/.system_generated/messages/<消息ID>.json`（同目录 `read.json` 原地覆写记录已读位）：
   - `sender == "system"` 且包含 `encountered an error` 的子代理报错通知携带 `sourceMetadata.conversationId`（被报错子代理 UUID）与 `sourceMetadata.rootConversationId`（缺失时再从 `content` 正则回退提取）；
   - `[Notice] All your subagents and background tasks have been stopped...` 等全量停止通知及部分 `[swarm]` 通知不带 `sourceMetadata`，且触发后全部 `subagents/*.json` 仍保持 `SUBAGENT_STATE_ALIVE`；
   - `messages/` 目录同时混杂 `*/task-*` 后台命令输出、仅带 `stepPayload` 的空正文用户记录、`[swarm] new board message #N` 广播及 `undelivered/` 子目录，读取时须白名单过滤。
2. **`state` 仅表示可唤醒生命周期**：`subagents/*.json` 的 `state` 只有 `SUBAGENT_STATE_ALIVE` 与 `SUBAGENT_STATE_KILLED` 两种取值。正常完成、用户强行取消停止与上游报错（如 429）的节点均保持 `ALIVE`；SQLite `conversation_summaries.db` 在子节点运行期间也常报 `CASCADE_RUN_STATUS_IDLE` 且 `not_fully_idle=0`。因此节点状态必须综合「注册表与终止信号 + 增量尾部 `transcript.jsonl` / 实时流 + `messages/*.json` 报错与全量停止通知 + DB 局部行变更」判定。
3. **级联终止存在异步写入窗口**：`agy 1.5.25` 的 `CascadeManager.KillAgent` 先同步调用 `ForceStopTree` 停止整棵子树并收集全部后代，再为每个节点分别启后台异步任务（`detach.Go`）先清理 workspace/worktree，最后才调用 `SubagentHub.MarkKilled` 更新 `<parent>/.system_generated/subagents/<id>.json` 并写 SQLite `killed=1`。因此在终止刚完成或清理失败/进程退出时，可能出现父节点已 `killed` 而子节点文件仍为 `ALIVE` 的窗口；读取器必须保留「祖先 `killed` 则后代一律推导为已终止」的级联规则。
4. **`/boost` 支持多轮重入**：`/boost` 不是一次性线性管道；实盘存在同一 `DeepCoder` 协调者在跑完 `WorkerL0` 与 `ImprovementWorker` 并汇报后，再次被父会话 `send_message` 唤醒并追加新一轮 worker 的场景。数据模型必须以任意深度的有向树 + 消息流为基础，阶段流水线只作为中枢层的无状态投影。
5. **三家工具均已具备多层树基础**：除 Antigravity 外，Claude Code 实盘的 `subagents/agent-*.meta.json` 已携带 `parentAgentId` 与 `spawnDepth`（存在两层嵌套），Codex 的 `spawn_agent` / `send_input` 同样构成节点树与消息边。

## 内核缓存层与读取统一

- **现状**：
  - 子代理追踪分散在 `host-run`（`helper/agybridge/subagent_tasks.go` 每 1.5 秒无缓存轮询 `agystore.InspectSubagentProgress`，另有 `reconcileActiveTasksAfterTurn`、`FindSubagentLabel`、`FindAncestorTask`、`FindChildSubagentMeta` 四处无缓存全树扫描）与 `core`（`helper/agystore/subagent.go`、`swarm.go`、`subagent_ends.go`、`usage.go`），且未读取 `.system_generated/subagents/*.json` 与 `.system_generated/messages/*.json`。
  - `helper/agystore/subagent.go` 的 `subagentFromID` 在 `!running` 时丢弃 `prog.Stopped` 并无条件置 `meta.Finished = true`，未保留 `killed` / `failed` 终态。
- **做法**：
  - 统一 `helper/agystore` 缓存与状态判定原语（阶段 1 即让 `AgentTreeReader` 与 `SwarmReader` 共用，避免先分叉再合并）：
    - 复用并整理 `helper/agystore/swarm_cache.go` 的 `fileStat` / `readSmallFileCached` / 增量尾部 `transcriptSummary` 与 `helper/agystore/usage.go` 的 `readCachedByStat`，将其封装为带独立叶子锁的并发安全缓存组件（磁盘 I/O 期间不持锁，避免 `SwarmReader` 与 `AgentTreeReader` 并发读写同一缓存引发竞态）。
    - 为 `.system_generated/subagents` 与 `.system_generated/messages` 目录增加目录 `mtime` 剪枝，**仅用于跳过 `os.ReadDir` 枚举文件名列表**；对可能原地覆写的 `subagents/*.json` 与 `messages/read.json` 每次仍做文件级 `stat` 核对，仅对一次写入不变的 `messages/<msgId>.json` 按已知文件名增量读取新增文件，解析并截断正文预览后只缓存轻量结构体并按会话 `Forget` 淘汰（避免沿用 512 项整清缓存大段原始 `[]byte`）。
    - 将 `helper/agystore/swarm.go` 的 `swarmQuotaRe` / 失败与卡顿告警判定（`classifySwarmFailure` / `memberAlertOf` / `resolveMemberFailure`）与 `helper/agystore/subagent_ends.go` 的 `resolveSubagentStop` 抽为公共函数供 `AgentTreeReader` 与 `SwarmReader` 共用。
  - 实现并发安全的 `AgentTreeReader`：
    - 优先按 `.system_generated/subagents/*.json` 建树并取 `KILLED` 权威态；复用 `helper/agystore/store.go` 的 `SummaryRowStamps` 对树内节点对应的 DB 行做局部行级比对（隔离无关会话对 `-wal` 的写入，同时不漏检异步 `killed=1`）；缺 `subagents/` 目录的回退路径改为按偏移增量扫描 `invoke_subagent`（参照 `subagent_ends.go` 的 `endsScan`）结合公共尾读，替代无缓存全量 `scanTranscriptNode`。
    - 尾读提取最新模型、步数、当前活动与回合终态，**不在尾读里累加单步 token**（如需节点累计 token，直接复用 `helper/agystore/usage.go` 基于字节偏移的 `TranscriptUsageState`）；`ToolUses` 改按文件偏移增量累加（或显式约定 `agybridge` 改按 `Steps` 与 ACP 本地增量计数推进，确保 `task_progress` 单调不倒退）。
    - 遍历树内**全部节点**的 `.system_generated/messages/*.json` 与 `read.json`（按消息 ID 去重），按白名单只采集树内节点间消息、`encountered an error` 报错（优先取 `sourceMetadata.conversationId`，缺失再正则提取）与 `[Notice] All your subagents...` 全量停止通知，过滤 `*/task-*`、仅 `stepPayload` 的空正文、`[swarm]` 广播与 `undelivered/`；保留祖先 `killed` 向下级联推导；提供不读消息正文的轻量摘要读口，供未打开看板时使用。
    - 节点状态采用一维 `Status`（`running` / `waiting` / `completed` / `failed` / `stopped` / `killed`：`stopped` 表示被中断/全量停止/宿主退出且未完成、仍可唤醒，`killed` 表示不可唤醒终止），附可选 `WaitReason` 与 `Killed` 标记（使已完成节点随协调者被级联清理时保留原完成结论、不丢失复盘结果）；失败详情 `Failure.Kind` 仅含 `error` | `quota`，`stuck` 保持为仅对 `running` 节点衍生的告警。
  - 在 `helper/agybridge` 的 `bridge` 构造时初始化复用的 `AgentTreeReader` 实例（不沿用无锁懒初始化，避免后台轮询与主事件循环竞态），将 `helper/agybridge/subagent_tasks.go` 中的 `InspectSubagentProgress`、`reconcileActiveTasksAfterTurn`、`FindSubagentLabel`、`FindAncestorTask` 与 `FindChildSubagentMeta` 全部切到缓存查询；`pollAsyncTasks` 每轮只读一次树供全部 `activeTasks` 复用，并对持续收到 ACP 子代理工具更新的任务仅延长进度刷新间隔、不跳过终止/报错检查（保留 `host.Tracker` 的进程保活与交班接管判定）。
  - 修正 `helper/agystore/subagent.go` 的 `subagentFromID`，将 `killed` / `failed` 终态准确写入 `conv.SubagentMeta`，不再一律标为 `Finished = true`。
- **验收**：
  - `AgentTreeReader` 单元测试覆盖常规 `/boost`（`DeepCoder` / `DeepInvestigator`）、多轮重入、树内多层节点消息白名单过滤与去重、`read.json` / `subagents/*.json` 原地覆写检出、L1 `killed` 但 L2 尚未异步写入磁盘的级联推导、`[Notice]` 全量停止与 `sourceMetadata.conversationId` 报错提取、旧版无 `subagents/` 增量回退及 DB 局部行级失效隔离。
  - `helper/agybridge` 与 `helper/agystore` 相关包通过 `go test -race`。

## 通用协议、直开解耦与中枢投影

- **现状**：
  - `conv.state` 仅有 `swarm` 慢变摘要，`/boost` 仅挂在运行时 `tasks` 中，结束后或重开历史会话即丢失入口。
  - `helper/conv/subagent.go` 的 `resolveSwarmSubagent` 仅允许按会话号直开当前 swarm 名册成员；`s.logs` 以入口参数 `toolUseID` 为键，导致聊天步骤（`callID`）与看板（`UUID`）无法共享同一查看页状态或承接 `parent_tool_use_id == uuid` 实时事件流；`outcomeAndRunning` 对非 swarm 节点按主会话 `busy || bgTasks > 0` 猜运行态；`SwarmStatus` 特判穿透 5 层。
  - 活跃计数口径分散：`helper/conv`（`activity.go`、`manager.go`、`live_usage.go`）直接相加 `backgroundTasks + swarm.workingCount()`；`hub/chat/conv.go` 分别比较两者推进 `StateUrgent`；`hub/sessionrow.go`、`hub/open.go`、`hub/events.go`、`hub/remote.go` 与 iOS `SessionListView.swift` 仅读 `RunningTasks`；Android `BackgroundTasksScreen.kt` 与 Windows `alltasks.go` 各自本地相加。
- **做法**：
  - **接缝与协议（只做加法）**：
    - 在 `helper/conv/deps.go` 的 `conv.Harness` 结构体补充可选 `AgentTree` 读口，由 `helper/internal/harness/agy.go` 接入，并在 `core` 侧让 `AgentTreeReader` 与 `SwarmReader` 共享带独立叶子锁的底层缓存组件。
    - 在 `helper/sessionproto`、`helper/coreapi`、`helper/conv/manager.go`、`hub/chat/client.go`（`isConvPush` 放行 `"conv.agent_tree"`）与 `docs/core.md` 定义通用执行树协议：
      - `conv.state` 增加引擎无关的慢变摘要字段 `agent_tree`（仅含根节点摘要列表、总节点数、活跃数、告警数与活跃节点原始动作，不把 `/boost` 角色判断或展示模式放进核心）；`agentTreeObserver` 仅在摘要变更时预序列化并缓存 `json.RawMessage`，避免流式 `flush()` 每 100 ms 重复编码。
      - 从 `helper/conv/swarm.go` 抽出通用自适应轮询骨架供 `swarmObserver` 与 `agentTreeObserver` 复用：`conv.Hold` 不做同步全树盘扫，改为异步加载并与 `loadHistory` 去重；在 `!hasProc && len(watchers) == 0 && !c.loadingHistory` 且已完成至少一次异步读、同时非外部终端占用（`!c.blocked`）时停止定时轮询（外部占用且存在未 `Away` 持有者时维持低频闲置轮询）；`c.allHoldersAway() && len(watchers) == 0` 时暂停，并在 `helper/conv/manager.go` 的 `conv.options` 切回前台分支同步唤醒 `agentTreeObserver`。
      - 接入 `hub/chat/watch.go` 的 `Target` 与 `hub/mobile/tasks.go` 的 `watch` RPC（新增 `kind: "agent_tree"`），挂接 `docs/task/26-12-07-sidebar-and-background-tasks.md` 规划的 `Revs.Watched` 与 `StateDelta` 通知，并同步更新 `hub/mobile/state.go`（`OptionalField`）、`hub/mobile/delta.go`（`chatFieldMask` / `convCursor` / `ApplyDelta`）与 `hub/mobile/contract_test.go` 黄金样本。
      - `conv.agent_tree` 推送扁平 `nodes[]`、节点告警与轻量预览的 `messages[]`（单条正文预览截断 + `truncated` 标记；超条数上限时采用确定性裁剪，优先保留每节点首条委派与最新阶段汇报，不引入 `boardEpoch`/`omitted` 分页状态机）。
      - 配套按需取单条消息全文的 `conv.agent_tree_message`：按 `conv.state` 的 `key` 免持对话经大块通道调用（补齐 `helper/conv/manager.go`、`hub/` `bulkCall` 调用器与 `hub/mobile/routes.go` `forwardedExact`）；核心侧先复用 `AgentTree` 校验目标节点归属本会话树（含 `pastSessions` 与 `forkSource`），再做 `IsSessionID`、禁止路径分隔符的文件名校验与 `EvalSymlinks` 限定在 `brain/<nodeID>/.system_generated/messages/` 目录内有上限读取。
  - **泛化 `conv.subagent` 规范键直开与状态统一**：
    - 从 `subagentObserver.read` 抽出 `allSessions()` 拼接当前与 `pastSessions`，将 `resolveSwarmSubagent` 泛化为 `resolveDescendant`（统一核对执行树与 swarm 名册归属并映射到规范 `AgentID`），并增加 `resolveLog(id)` 别名查找以同步适配 `helper/conv/tooldetail.go`（`subagentToolDetail`）与退订 `watch(..., false)`。
    - 将 `subagentObserver` 内部状态索引到规范 `AgentID`：`subagentLog` 记录主列表发起 `callID`（供 `agentCallOf` / `skillOutcome`），每个 `subagentWatcher` 记各自订阅时的 `toolUseID` 回推；按 `callID` 早开但 `AgentID` 尚未解析时先暂存，待关联出 `AgentID` 后合并迁入规范 `subagentLog`；实时事件路由同时支持 Claude Code（`s.ids.get(ParentToolUseID)`）与 Antigravity（直接 `ParentToolUseID`）。
    - **保持 `agybridge` 实时流 `<subagentUUID>:<callID>` 线协议与 `prompts.go` 权限消解契约不动**，改为在 `subagentTranscript.index` / `uncovered` 中对已知 `AgentID` 剥离 `<agentID>:` 前缀做去重比对（并兼顾 `tc.ID == ""` 时的位置兜底）；参照 `syncSwarm` 推动已打开查看页随执行树更新刷新。
    - 阶段 2 核心内部采用统一一维 `Status`，在 `conv.subagent` 协议边缘保留 `loading`/`read_failed`/`missing`/`unfinished` 加载态、将 `killed` 映射为 `"stopped"`、继续按 `Swarm` 成员身份派生 `swarm_status` 兼容字段（含 `swarm` 报错成员仍兼容 `waiting` + `Failure`）且中枢对旧版远程 `helper` 自动回退映射；`outcomeAndRunning` 优先信任执行树/节点自身状态。
  - **去重活跃计数与中枢无状态投影**：
    - 在 `helper/conv` 统一计算按 `AgentID` 去重的活跃后台计数（非代理任务 + 去重后的在跑代理集合），统一喂给 `activity.go`、`manager.go` 与 `live_usage.go`；同步调整 `hub/chat/conv.go` 的 `StateUrgent` 判据、`hub/sessionrow.go` / `hub/open.go` / `hub/events.go` / `hub/remote.go` 的活跃保护与角标口径，并协同 `docs/task/26-12-07-sidebar-and-background-tasks.md` 的 `helper/tasks/labels.go` + `hub/mobile` 入口汇总口径，取代 Android、Windows 本地相加与 iOS `SessionListView.swift` 漏算。
    - 抽出 `hub/chat/swarm.go` 的告警严重度、短时间、提示文案与 `chat.ModelName` 为公共看板工具；在 `hub/chat`、`hub/mobile` 与 `hub/locales` 实现无状态投影：识别树中 `DeepCoder` / `DeepInvestigator` 节点并按协调者与重入轮次分组产出流水线阶段视图与副标题，非 `/boost` 树自动输出默认树视图，并参照 `hub/chat/subagent.go` 复用 `AgentTree` 为未加载节点垫底概要。
- **验收**：
  - `TestMethodsMatchTheDocs`、`helper/conv`、`hub/chat` 与 `hub/mobile` 契约测试（含 `contract_test.go` 黄金样本）全部通过；单元测试覆盖按 `AgentID` 去重活跃计数、按 UUID 直开 L2/L3 后代节点且不把已终止或已报错节点误判为 `running`/`completed`、按 `callID` 与 `UUID` 同开/早开合并共享实时流与工具去重、`conv.tool_detail` 按 `callID` 正常命中、`conv.agent_tree_message` 越权节点与路径穿越拦截、历史会话无进程停轮询与切回前台唤醒，以及 `/boost` 多轮重入投影。

## 三端原生可视化首期

- **现状**：Android（`app/src/main/kotlin/com/dzshzx/zeta/ui/tasks/`）、Windows（`windows/internal/ui/chatpage/`）与 iOS（`ios/Zeta/Views/Tasks/`）均只有协同工作板看板，`/boost` 运行中只显示单行后台任务条且点进协调者原始步骤页，结束后无复盘入口；三端 `SubagentState` 尚未识别通用 `waiting`/`killed` 展示，仍依赖 `swarm_status` 分支。
- **做法**：
  - 改界面前先出 Android 与 Windows 整屏示意图确认：聊天条在单会话同时存在 `/swarm`、`/boost` 与普通后台任务时的入口排布，以及看板双页签版式。
  - 三端复用现有 `SwarmBoard` 交互与订阅骨架（Android 复用 `SegmentedTabs` / `SwarmFeedEffects` / `alertSeverityTone` / `SlideInPage`，Windows 接入 `subpage.watching()` 并复用 `swarmTabBar` / `swarmAlertsCard`，iOS 复用 `TaskPage` 与滚动跟随封装），新增执行树/流水线看板页：
    - **总览与阶段**页签：展示任务标题、委托类型（编码/调查）、告警横幅、按轮次分组的阶段卡片（显示各阶段状态、当前动作、模型、步数与耗时），点击任意阶段按 UUID 一步直达现有子代理详情页（`SubagentScreen` / `openSubagent` / `SubagentView`）；非 `/boost` 树复用同页渲染缩进节点列表。
    - **汇报与交接**页签：按时间线展示代理间委派、L0 初始报告、改进审查报告与最终汇总报告（支持按节点筛选、跟随最新与点击展开经 `conv.agent_tree_message` 拉取全文）。
  - 聊天输入栏状态条与后台任务页接入中枢统一下发的 `agent_tree` 入口：运行中显示当前阶段与告警，结束后与重新打开历史会话时保留复盘入口；同步在三端详情页补齐通用 `waiting`/`stopped`/`killed` 状态展示并更新相关契约测试（同时兼容旧版远程 `helper` 的 `swarm_status`）。
  - 更新三端本地化文案表（`app/src/main/locales/`、`windows/internal/locales/`、`hub/locales/`、`ios/`），并执行 `go generate` 与 `hub/scripts/assets.sh` 重新生成文案代码与内嵌资源。
- **验收**：
  - Android 补齐 Robolectric 界面与截图测试（`tools/shots` 检查排版、对齐、长文本截断与主题对比），Windows 补齐 `chatpage` 视图单元测试，iOS 同步更新代码并过 `SwiftLint --strict`；全仓 `bash scripts/check.sh` 通过。

## 存量收编与跨引擎扩展

- **现状**：`helper/agystore/usage.go` 的 `UsageReader` / `BuildSessionGraph` 仍有独立的后代遍历逻辑；`helper/codexstore` 仅解析 `spawn_agent` / `spawnAgent` 且 `FindSubagent` 仅查顶层调用，尚未解析 `send_input` 或递归多层后代；`helper/claudestore` 尚未读取 `spawnDepth`；两者均未接入 `conv.Harness.AgentTree`。
- **做法**：
  - 将 `helper/agystore/usage.go` 中 `UsageReader` / `BuildSessionGraph` 的后代发现统一改由阶段 1 的 `AgentTreeReader` 公共读取器承担，消除重复遍历。
  - 为 `helper/claudestore` 补齐 `parentAgentId` + `spawnDepth` 多层树读取与 `PeerMessage` 聚合，为 `helper/codexstore` 补齐 `send_input` / `sendInput` 解析与多层递归发现，并在 `helper/internal/harness/claude.go` 与 `codex.go` 接上 `conv.Harness.AgentTree`（同步补全 `claudeHarness.FindSubagent` / `codexHarness.FindSubagent` 的后代查找），使三家工具共享同一套执行树可视化与直开能力。
- **验收**：
  - 收编后现有 `agystore` 用量、协同工作板与子代理测试无回归；`claudestore` 与 `codexstore` 补齐多层子代理树单元测试，三端可查看 Claude Code 与 Codex 的嵌套子代理执行树。
