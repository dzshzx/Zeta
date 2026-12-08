# 多代理执行树底座与 Antigravity `/boost` 可视化

目标：建立跨引擎复用的多代理执行树底座（节点树、代理间消息流、通用子代理直开与去重活跃计数），并在此之上为 Antigravity `/boost` 提供对标 `/swarm` 看板的三端可视化与历史复盘体验；保留现有 `conv.swarm` 协议与三端协同工作板不动。

> 顺序约束：按阶段 1 → 2 → 3 → 4 顺序推进。进入阶段 3 改界面前，先出整屏示意图与维护者确认聊天条入口归并（单会话同时出现 `/swarm` 与 `/boost`/多层子代理时的展示方式）和看板版式。

## 进度

- [ ] 抽离 `agystore` 缓存尾读与 `AgentTreeReader`，替换 `agybridge` 无缓存轮询并泛化 `conv.subagent` 直开（见「内核底座收敛与直开解耦」）
- [ ] 新增通用 `conv.agent_tree` 订阅、`conv.state.agent_tree` 摘要、去重活跃计数与中枢 `/boost` 流水线投影（见「通用协议与中枢语义投影」）
- [ ] Android、Windows 与 iOS 三端落地 `/boost` 流水线看板、阶段汇报流、聊天条入口与历史复盘（见「三端原生可视化首期」）
- [ ] 收编 `agystore` 存量遍历与状态判定，并为 Claude Code / Codex 接入同一 `AgentTree` 读口（见「存量收编与跨引擎扩展」）

## 前置核实结论（`agy 1.5.25`）

以下事实均基于本机 `agy 1.5.25` 实盘样本与二进制调用链核实，直接决定底座约束：

1. **统一注册表与消息目录**：Antigravity 的普通子代理、`/boost`（`DeepCoder` / `DeepInvestigator` 及各层 worker）与 `/swarm` worker（除协调者外）全部统一登记在 `brain/<父会话>/.system_generated/subagents/<子会话ID>.json`（字段含 `conversationId`、`subagentDescriptor.{typeName, role}`、`state`、`spawnStepIndex`、`workspaceUris`）；跨代理委派、阶段汇报与系统报错通知落在 `brain/<会话>/.system_generated/messages/<消息ID>.json`（`sourceMetadata.rootConversationId` 指向根会话，同目录 `read.json` 记录已读位；`sender == "system"` 的报错通知不带 `sourceMetadata`，被报错子代理 UUID 在 `content` 文本中）。
2. **`state` 仅表示可唤醒生命周期**：`subagents/*.json` 的 `state` 只有 `SUBAGENT_STATE_ALIVE` 与 `SUBAGENT_STATE_KILLED` 两种取值。正常完成与上游报错（如 429）的节点均保持 `ALIVE`；SQLite `conversation_summaries.db` 在子节点运行期间也常报 `CASCADE_RUN_STATUS_IDLE` 且 `not_fully_idle=0`。因此节点状态必须综合「注册表与终止信号 + 增量尾部 `transcript.jsonl` / 实时流 + `messages/*.json` 报错与汇报」三方信号判定。
3. **级联终止存在异步落盘窗口**：`agy 1.5.25` 的 `CascadeManager.KillAgent` 先同步调用 `ForceStopTree` 停止整棵子树并收集全部后代，再为每个节点分别启后台异步任务（`detach.Go`）先清理 workspace/worktree，最后才调用 `SubagentHub.MarkKilled` 更新 `<parent>/.system_generated/subagents/<id>.json` 并写 SQLite `killed=1`。因此在终止刚完成或清理失败/进程退出时，可能出现父节点已 `killed` 而子节点文件仍为 `ALIVE` 的窗口；读取器必须保留「祖先 `killed` 则后代一律推导为已终止」的级联规则。
4. **`/boost` 支持多轮重入**：`/boost` 不是一次性线性管道；实盘存在同一 `DeepCoder` 协调者在跑完 `WorkerL0` 与 `ImprovementWorker` 并汇报后，再次被父会话 `send_message` 唤醒并追加新一轮 worker 的场景。数据模型必须以任意深度的有向树 + 消息流为基础，阶段流水线只作为中枢层的无状态投影。
5. **三家工具均已具备多层树基础**：除 Antigravity 外，Claude Code 的 `subagents/agent-*.meta.json` 已携带 `parentAgentId` 与 `spawnDepth`（实盘已出现两层嵌套），Codex 的 `spawn_agent` / `send_input` 同样构成节点树与消息边。

## 内核底座收敛与直开解耦

- **现状**：
  - 子代理追踪分散在 `host-run`（`helper/agybridge/subagent_tasks.go` 每 1.5 秒无缓存轮询 `agystore.InspectSubagentProgress`）与 `core`（`helper/agystore/subagent.go`、`swarm.go`、`subagent_ends.go`、`usage.go`）两进程共 5 套实现，且未读取 `.system_generated/subagents/*.json` 与 `.system_generated/messages/*.json`。
  - `helper/conv/subagent.go` 的 `resolveSwarmSubagent` 仅允许按会话号直开当前 swarm 名册成员，拒绝直开 `/boost` 的 L2/L3 或普通嵌套子代理；`outcomeAndRunning` 对非 swarm 子代理在无结局时直接按主会话 `hasProc && (busy || bgTasks > 0)` 判为运行中；`helper/agystore/subagent.go` 的 `subagentFromID` 在 `!running` 时无条件置 `meta.Finished = true`，未保留 `killed` / `failed` 终态。
- **做法**：
  - 将 `helper/agystore/swarm_cache.go` 中已成熟的 `smallFileCache` 与增量尾部 `transcriptSummary` 提取为 `agystore` 公共缓存组件。
  - 新增并发安全的 `AgentTreeReader`：优先按 `.system_generated/subagents/*.json` 建树并取 `KILLED` 权威态（缺目录时退回 `transcript.jsonl` + SQLite），结合公共尾读获取步数、当前活动、模型、token 与回合终态，增量读取 `.system_generated/messages/*.json` + `read.json` 产出结构化跨代理消息流与系统报错，并保留祖先 `killed` 向下级联推导。
  - 节点状态拆为两个正交维度：`Lifecycle`（`alive` / `killed`）与 `ActivityState`（`running` / `waiting` / `completed` / `failed` / `stopped`），附带可选等待原因与错误分类（`error` / `quota` / `stuck`）。
  - 让 `helper/agybridge/subagent_tasks.go` 改用 `AgentTreeReader`，消除无缓存 1.5 秒全量遍历。
  - 在 `helper/conv/deps.go` 的 `Harness` 接口增加可选读口 `AgentTree func(session string) *sessionproto.AgentTreeSnapshot` 并由 `helper/internal/harness/agy.go` 接入。
  - 将 `helper/conv/subagent.go` 的 `resolveSwarmSubagent` 泛化为 `resolveDescendant`（统一核对当前会话含 `pastSessions` 的执行树与 swarm 名册归属）；修正 `outcomeAndRunning` 与 `subagentFromID`，使任意层级节点的运行态、`killed`/`failed` 终态以执行树节点为准，并承接 `subagent_events.go` 已有的 `parent_tool_use_id == uuid` 实时工具流。
- **验收**：
  - `AgentTreeReader` 单测覆盖：常规 `/boost`（`DeepCoder` / `DeepInvestigator`）、多轮重入、L1 `killed` 但 L2 尚未异步落盘的级联推导、429/报错通知提取、旧版无 `subagents/` 目录回退与 stat 缓存命中。
  - `conv.subagent` 可按 UUID 直开 L2/L3 节点，实时工具事件正常落入该节点视图，且不会把已终止或已报错节点误判为 `running` 或 `completed`。
  - 相关包通过 `go test -race`。

## 通用协议与中枢语义投影

- **现状**：
  - `conv.state` 仅有 `swarm` 慢变摘要，`/boost` 仅挂在运行时 `tasks` 中，结束后或重开历史会话即丢失入口。
  - `helper/conv/activity.go`、`helper/conv/manager.go`（空闲回收判断）与 `helper/conv/live_usage.go` 均直接计算 `c.backgroundTasks + c.swarm.workingCount()`；若直接叠加执行树在跑数，会导致同时存在于 `tasks.Board` 与 `AgentTree` 的 `/boost` 根节点被双倍计数。
  - `hub/chat` 与 `hub/mobile` 尚无多代理执行树及 `/boost` 流水线的视图模型、订阅与文案。
- **做法**：
  - 在 `helper/sessionproto`、`helper/coreapi` 与 `docs/core.md` 增量定义通用执行树协议（协议只做加法）：
    - `conv.state` 增加慢变摘要字段 `agent_tree`（节点数、活跃数、告警数、展示模式提示如 `pipeline` / `tree`、标题与当前阶段简述），供输入栏状态条、后台任务页与历史会话复盘入口使用。
    - 参照 `helper/conv/swarm.go` 的三档自适应轮询与 `hub/chat/watch.go` 的 `Target` 机制，新增 `conv.agent_tree` 订阅推送（扁平 `nodes[]` 含 `parentId` 与正交状态、截窗 `messages[]`、节点告警与元信息），关闭页面自动停轮询。
  - 在 `helper/conv` 收口统一活跃后台计数方法（如 `activeBackgroundCount()`）：将非代理任务（`bash` / `monitor`）与按 `AgentID` 去重后的在跑代理集合（`tasks` 代理项 + `swarm` 在跑成员 + `agentTree` 在跑节点）合并统计，统一喂给 `activity.go`、`manager.go` 与 `live_usage.go`。
  - 在 `hub/chat`、`hub/mobile` 与 `hub/locales` 实现无状态的薄语义投影：
    - 识别树中的 `DeepCoder` / `DeepInvestigator` 节点，按协调者与执行轮次分组（支持多轮重入），产出流水线阶段视图（协调者 → L0 初始阶段 → 改进轮次 → 最终回传）、阶段汇报时间线、耗时/步数汇总与本地化文案；
    - 非 `/boost` 的普通多层子代理自动按默认树状结构投影，不把上游角色名写死进底层存储或鉴权。
- **验收**：
  - `TestMethodsMatchTheDocs`、`helper/conv`、`hub/chat` 与 `hub/mobile` 契约测试全部通过；单测覆盖活跃计数按 `AgentID` 去重、增量/全量订阅推送、历史会话重启后仍产出 `agent_tree` 摘要与 `/boost` 多轮重入分组。

## 三端原生可视化首期

- **现状**：Android（`app/src/main/kotlin/com/dzshzx/zeta/ui/tasks/`）、Windows（`windows/internal/ui/chatpage/`）与 iOS（`ios/Zeta/Views/Tasks/`）均只有协同工作板看板，`/boost` 运行中只显示单行后台任务条且点进协调者原始步骤页，结束后无复盘入口。
- **做法**：
  - 改界面前先出 Android 与 Windows 整屏示意图确认：聊天条在单会话同时存在 `/swarm`、`/boost` 与普通后台任务时的入口排布，以及看板双页签版式。
  - 三端同步新增执行树/流水线看板页（遵循各端原生样式，风格与 `SwarmBoard` 对齐）：
    - **总览与阶段**页签：展示任务标题、委托类型（编码/调查）、告警横幅、按轮次分组的阶段卡片（显示各阶段状态、当前动作、模型、步数与耗时），点击任意阶段按 UUID 一步直达现有子代理详情页（`SubagentScreen` / `subagentPage` / `SubagentView`）；非 `/boost` 树复用同页渲染缩进节点列表。
    - **汇报与交接**页签：按时间线展示代理间委派、L0 初始报告、改进审查报告与最终汇总报告（支持按节点筛选与跟随最新）。
  - 聊天输入栏状态条与后台任务页接入 `agent_tree` 入口：运行中显示当前阶段与告警，结束后与重新打开历史会话时保留复盘入口。
  - 更新 `hub/scripts/assets.sh` 及三端本地化文案表（`app/src/main/locales/`、`windows/internal/locales/`、`hub/locales/`、`ios/`）。
- **验收**：
  - Android 补齐 Robolectric 界面与截图测试（`tools/shots` 检查排版、对齐、长文本截断与主题对比），Windows 补齐 `chatpage` 视图单测，iOS 同步更新代码并过 `SwiftLint --strict`；全仓 `bash scripts/check.sh` 通过。

## 存量收编与跨引擎扩展

- **现状**：`helper/agystore/usage.go`、`swarm.go`、`subagent_ends.go` 仍有各自独立的后代遍历与状态判定逻辑；Claude Code 与 Codex 的多层子代理尚未接入 `Harness.AgentTree`。
- **做法**：
  - 将 `agystore` 中 `UsageReader` / `BuildSessionGraph` 的后代发现与 `SwarmReader` 的成员尾读、终止与报错判定逐步收口到阶段 1 的公共底座，消除重复维护。
  - 利用实盘已有的 `parentAgentId` / `spawnDepth`（Claude Code `agent-*.meta.json` + `PeerMessage`）与 `spawn_agent` / `send_input`（Codex），为 `helper/claudestore` 与 `helper/codexstore` 接入同一 `Harness.AgentTree` 读口，使三家工具共享同一套执行树可视化与直开能力。
- **验收**：
  - 收编后现有 `agystore` 用量、协同工作板与子代理测试无回归；`claudestore` 与 `codexstore` 补齐多层子代理树单测，三端可查看 Claude Code 与 Codex 的嵌套子代理执行树。
