# 多代理协调：主会话互通与跨工具委派

目标：让用户留在任一主会话里，既能请另一个已有会话提供信息，也能指定另一种工具新开独立子会话做事，随时追问、停止并收回结果。当前架构与后续里程碑 3 面向同一台主机上的 **Antigravity CLI** 与 **Codex CLI** 双引擎。

两种操作的区别在于谁负责任务。比如 Antigravity 问正在改接口的 Codex「字段定了吗」，对方可以回复，双方仍各自工作。若 Antigravity 要求「让 Codex 独立审查这份改动」，用户应能从 Antigravity 看见这次审查、取消它、收到结论，再让同一个 Codex 追查一处疑点；取消审查不能打断原来改接口的会话。

## 进度

- [x] 核对官方能力、社区实现、命令行接口与 Zeta 现状（见「历史调研与 2026-12-19 实测留档」）
- [x] 里程碑 1：加固可靠投递底座，完成主会话互通增强与回归（见「已落地基线（里程碑 1 & 2）」）
- [x] 里程碑 2：落地双引擎真只读门禁、核心租约与跨端审批代理，完成单层只读跨工具委派与实测验收（见「已落地基线（里程碑 1 & 2）」「历史调研与 2026-12-19 实测留档」）
- [ ] 里程碑 3：在单层只读跑稳后，引入 Go 核心托管 Git worktree 的受控可写并行委派（面向 Antigravity 与 Codex，见「里程碑 3：受控可写并行委派」）

## 已落地基线（里程碑 1 & 2）

里程碑 1 与 2 已于 `7ca7b8667` 落地，现收敛为 Antigravity + Codex 双引擎实现，统一复用 [内部总线协议（`bridgeproto` v2）](../bridge-protocol.md)、[Antigravity 桥接](../../helper/agybridge/turns.go)与 [Codex 桥接](../../helper/codexbridge/bridge.go)。

- **主会话互通（里程碑 1）**：
  - [工具定义](../../helper/internal/peerhub/catalog.go)与[路由器](../../helper/internal/peerhub/hub.go)面向 `zeta-peers` 暴露 `list_conversations`（返回 `state`、`blocked`、`scope`、Git `branch` 与简短工作摘要，并排除当前会话与委派子会话）及 `send_to_conversation`（忙时默认 `after_step` 随步注入、显式支持 `after_turn` 整轮后排队且严格拒绝 `interrupt`/非法值；支持 `msg_id`/`reply_to` 倒序关联、`idempotency_key` 去重与基于 `conv.activity` 的零开销 `notify_when_idle`，空闲通知自身保留 `after_turn`）。
  - [投递逻辑](../../helper/conv/peer.go)与[持久化台账](../../helper/conv/peerledger.go)已将审计台账与独立投递队列（`.queue.json`）拆分落盘，写盘错误显式上浮并回滚内存，支持按 `(from, to, idempotency_key)` 去重与 Peek→Deliver→Ack 两阶段投递；忙时 `after_step` 经桥接 `InputAck` 确认后标 `delivered`（不可单条撤回），停止或手动取消时同步更新台账为 `rejected` 且不退回输入框，断连与热交班仅重排未写入 stdin 的 `held` 项以守住 `at-most-once`。
  - [托管连接](../../helper/host/client.go)已补齐 `Link.Send` 关闭报错与 `SendTracked` / `InputAck` 可核验投递确认；无法确认时记为 `unverified` 待核实态。同时落实了 `waiting` 态（`len(c.prompts) > 0`）禁自动注入守卫、`c.blocked` 守卫（`blocked_elsewhere`）、8 跳自动触发防循环，以及热交班持久化 `coreHeldPeers`。
- **单层只读跨工具委派（里程碑 2）**：
  - [委派路由](../../helper/internal/peerhub/delegation.go)暴露 `delegate_task`、`get_delegation_status`、`followup_delegation`、`cancel_delegation`，并强制锁定 `depth=1`（委派子会话禁止再委派或跨对话发信，且不提供任意历史读取工具）。
  - [委派核心](../../helper/conv/delegation.go)的 `prepareReadOnlyProfile` 为两家引擎构建真只读隔离档，无法落实时拒绝启动：
    - **Codex**：对话模式 `approval_policy=on-request,approvals_reviewer=user,sandbox_mode=read-only`（`turn/start` 传 `{"type":"readOnly","networkAccess":false}`），[Codex 审批门禁](../../helper/codexbridge/prompts.go)在 `onFileChangeApproval`、`onPermissionsApproval`、`onElicitationRequest` 执行只读拒绝与 `deniedTools` 拦截。
    - **Antigravity**：最低要求 `agy >= 1.6.2`（见 [`acp.go`](../../helper/agybridge/acp.go) 的 `minAgyVersion`），启动 `agy acp --cli_dir_name zeta-ro --sandbox` 隔离 `~/.gemini/antigravity-cli/zeta-ro/settings.json`（`toolPermission=ask`，不继承全局 `always-proceed`），[Antigravity 审批门禁](../../helper/agybridge/prompts.go)同步落实写工具与 `onElicitationRequest` 的 `deniedTools` 拦截。
  - [委派台账](../../helper/conv/delegation_store.go)分开记录执行态（`ExecStatus` / 限长摘要 / 正文落盘 `OutputPath`）与回传态（`DeliveryStatus`）；核心租约与单一超时预算保住热态子会话并支持热交班 [Adopt](../../helper/conv/adopt.go) 接管；Codex 终态判定兼容嵌套 `collabAgentToolCall` 子线程排水。
  - [代理审批路由](../../helper/conv/delegation_proxy.go)按 `(子会话, 轮次, requestID)` 将子会话审批推送至父会话全部持有者，与父会话自身 `c.prompts`、`waiting`、`dismissPrompts`、`interruptRequested` 彻底隔离，父模型禁止代批；Windows [通知处理](../../windows/internal/ui/chatpage/notify.go)与 Android [通知构造](../../app/src/main/kotlin/com/dzshzx/zeta/core/AlertNotice.kt)均屏蔽委派子会话审批的快捷按钮。
  - 结果经不可信外部内容信封按 `after_step` 随步回传父会话并投影至 [执行树](../../helper/sessionproto/agent_tree.go)（父向子派发轮次仍保持 `after_turn` 以守住代际隔离）；无头委派子会话携带 `ZETA_DELEGATED=1` 并在 [占用模型](../../helper/occupancy/occupancy.go) 标记 `Delegated`，不泄漏进顶层对等发现。
- **既有回归与核心场景验收**：
  - 互通与委派回归命令：`go test -short -count=1 -run 'Peer|TestListConversations|TestSendAndRulesDeny|TestToolDefinitionsExposeOnlyExpectedTools|TestDelegation' ./helper/internal/peerhub ./helper/conv`。
  - 关键测试覆盖：`TestPeerLedgerSplitPersistErrorIdempotencyAndTwoPhaseAck`、`TestDeliverPeerWaitingGuardAndAutoDrainAfterPrompt`、`TestDeliverPeerConfirmationUnverifiedAndSendFailure`、`TestHandoverPersistsCoreHeldPeersAndRecovers`、`TestSixWayMatrixOutOfOrderCorrelationAndNotifyWhenIdle`、`TestDelegationScenario1`～`5`、`TestDelegationCrossHarnessDirectionsEndToEnd`（Codex ↔ Antigravity 双向）、`TestDelegationSecurityAndLifecycleHardening`、`TestDelegationSubagentWatchLifecycleAndIsolation`、`TestPeerLedgerScopingRequeueMigrationAndRollback`、`TestLiveCodexAppServerHandshake`、`TestLiveAgyACPHandshake`。

| 已固化场景 | 通过条件 |
|---|---|
| 收到请求后断线，父会话重试 | 同一幂等键仅创建一个子会话；子会话已在运行时，重连能找回原任务。 |
| 子代理请求额外权限，用户在另一端拒绝 | 两端撤回同一审批，无越权操作，父会话可见受阻原因。 |
| 取消与成功交错，随后追问 | 以原轮次终态为准，迟到的取消和结果均不影响新一轮。 |
| 写入失败、发出后未确认、核心交班、父会话重开 | 保存失败可见；可恢复时补投，已处理结果不重复开轮；无法确认时标 `unverified`。 |
| 父会话清空或被终端接管、子进程异常退出 | 结果不串入新会话、不抢占终端，原任务可追溯，异常退出绝不记为成功。 |

## 里程碑 3：受控可写并行委派

- **现状**：
  - 当前跨工具委派（[delegation.go](../../helper/conv/delegation.go)）强制锁定只读启动档（`prepareReadOnlyProfile`）并在父会话原工作目录运行，尚不支持由 Go 核心为并行可写子任务托管独立 Git worktree。
  - 关联依赖与边界起点：[delegation_store.go](../../helper/conv/delegation_store.go)（任务与轮次台账）、[delegation_proxy.go](../../helper/conv/delegation_proxy.go)（独立代理审批与权限守卫）、[adopt.go](../../helper/conv/adopt.go)（核心热交班接管）、[scan.go](../../helper/occupancy/scan.go)（外部终端与共享服务占用锁）、[codexbridge/modes.go](../../helper/codexbridge/modes.go) / [agybridge/bridge.go](../../helper/agybridge/bridge.go)（双引擎写权限与隔离目录配置）。
  - 另有两项并行待办与可写审批安全相关（见 `TODO.md`）：[codexbridge/prompts.go](../../helper/codexbridge/prompts.go) 的 `isElicitationDenied` 规则收口，以及 [hub/chat/state.go](../../hub/chat/state.go) 的 `EffectivePrompts` 单轨投影收口。
- **做法**：
  1. **显式写模式与单层边界**：在 `zeta-peers` 委派协议与 `helper/conv` 中显式区分只读与受控可写模式，默认仍为只读；可写模式继续锁定单层委派（`depth=1`）、请求去重、核心租约、独立代理审批（父模型禁止代批）与不可信结果信封，非 Git 仓库或无法建立隔离 worktree 时 fail-closed 拒绝启动。
  2. **Go 核心托管独立 Git worktree**：由核心在受控目录为每个可写子任务创建独立 Git worktree（面向 Antigravity 与 Codex），将协调台账与元数据留在主根之外或核心存储，不污染子 worktree 的 Git 状态；创建前校验分支与外部终端/共享服务占用（[scan.go](../../helper/occupancy/scan.go)），避免与主工作区或其他活跃会话冲突。
  3. **受限于 worktree 的双引擎权限档**：为可写子会话生成限定在该 worktree 根目录内的写权限配置（Codex 采用限定 `workspace-write` 根的沙箱与用户审批策略；Antigravity 使用隔离 `--cli_dir_name` 配置与 `--sandbox`，禁用对主工作区及越界路径的静默写入），跨端审批卡片明确标注目标 worktree 与变更范围。
  4. **脏工作区保留与回收纪律**：在 [delegation_store.go](../../helper/conv/delegation_store.go) 记录 worktree 路径、基线提交/分支及变更摘要；任务取消、超时、子进程崩溃、核心交班或关机时**绝不强删脏 worktree**，保留现场供父会话与用户审阅、收回改动或显式清理。
- **验收**：
  - 同一仓库并行派发两个可写子任务（覆盖 Antigravity ↔ Codex 双向与同工具并行），各自在独立 worktree 修改互不干扰；取消其中一项不影响另一项与主工作区。
  - 取消、超时、子进程异常退出与核心热交班后，脏 worktree 均完整保留且在台账、执行树与两端界面可追溯，不误删未提交改动。
  - 可写子会话仍无法再委派、越权写入主工作区或由父模型代批权限；回放单测（`-race`）与真实模型双引擎验收通过。

## 历史调研与 2026-12-19 实测留档

> 以下为里程碑 1 & 2 调研与实测留档（早于 `8885194b6` 移除 Claude Code 运行时）；表中 Claude Code 相关条目与 `codex-plugin-cc` / `claude mcp serve` 对照仅作历史选型依据保留，现行代码仅维护 Antigravity CLI 与 Codex CLI 双引擎。

### 官方能力与社区参考

| 来源 | 关键能力 / 值得借用 | 在 Zeta 中的取舍 |
|---|---|---|
| Codex（[多代理规格](https://github.com/openai/codex/blob/b067617d5e9c199c92c0cea85f5bad2bba3dd83c/codex-rs/core/src/tools/handlers/multi_agents_spec.rs#L224-L353) / [子代理](https://learn.chatgpt.com/docs/agent-configuration/subagents) / [App Server](https://learn.chatgpt.com/docs/app-server)） | `list_agents` 仅列当前根线程树，`send_message` 不开新轮；App Server 通过 `thread/start`、`thread/resume`、`turn/start`、`turn/steer`（需 `expectedTurnId`）、`turn/interrupt` 控制轮次。OpenAI 已[移除 `codex mcp-server`](https://learn.chatgpt.com/docs/mcp-server)。 | 独立主会话互通与跨工具委派均走 Zeta 核心直驱 `codexbridge`；只读轮次 `turn/start` 传 `sandboxPolicy: {"type":"readOnly","networkAccess":false}`。 |
| Antigravity CLI（[子代理](https://antigravity.google/docs/subagents/?app=cli) / [ACP](https://antigravity.google/docs/ide/extensions/acp/) / [轮次协议](https://agentclientprotocol.com/protocol/v1/prompt-turn)） | 沿用 `agy acp --process-per-session`，支持 `session/prompt`、`session/update`、`session/cancel` 与 `--cli_dir_name` 配置隔离；实测 `--sandbox` 不阻断 stdio MCP（`zeta-peers`）访问本机套接字。 | 走 Zeta 核心直驱 `agybridge`；只读委派使用 `--cli_dir_name zeta-ro --sandbox` 隔离 `toolPermission=ask`。 |
| [OpenClaw ACP](https://docs.openclaw.ai/tools/acp-agents/delivery) | 区分用户直接对话与父会话后台任务，独立会话执行并回传结果，支持续问。 | 借鉴任务归属、独立子会话与结果回传模型，复用 Zeta 现有双桥接。 |
| [PAL clink](https://github.com/BeehiveInnovations/pal-mcp-server/blob/main/docs/tools/clink.md) / [MCP Agent Mail](https://github.com/Dicklesworthstone/mcp_agent_mail) | 短任务报告对照；按主题关联往返消息、区分收件与确认、文件预约提示冲突。 | 借用消息关联与确认思路；不照搬放宽沙箱预设，并行写入靠独立 Git worktree 而非软预约。 |
| [MCP Tasks](https://modelcontextprotocol.io/specification/2025-11-25/basic/utilities/tasks) / [A2A](https://a2a-protocol.org/latest/topics/key-concepts/) | 异步任务与跨服务任务/产物抽象标准。 | 同机双引擎协调无需另起服务，留作后续远端服务对接参考。 |
| Claude Code 历史对照（[跨会话消息](https://code.claude.com/docs/en/cross-session-messaging) / [codex-plugin-cc](https://github.com/openai/codex-plugin-cc) / [`claude mcp serve`](https://code.claude.com/docs/en/mcp#use-claude-code-as-an-mcp-server)） | `codex-plugin-cc` 仅按仓库选最近线程且无跨端审批代理与后台自动回传；`claude mcp serve` 暴露全部 23 个内置工具且无白名单参数、`Agent` 缺 `run_in_background`/`resume`。 | 证实需由 Zeta 核心直驱桥接并托管台账与跨端审批代理（Claude Code 运行时已于 `8885194b6` 退场）。 |

### 2026-12-19 真实模型六向实测与对照记录（历史留档，隔离临时 `HOME`）

测试条件：隔离临时 `HOME` 仅拷入三家凭据，共享只读样例仓库含预埋缺陷 `calc.go`（第 5 行 `return a / b` 缺除零检查，追问 64 位 `Divide(math.MinInt, -1)` 溢出边界）；Antigravity 基础 `settings.json` 刻意设为 `toolPermission: always-proceed` 以核验 `zeta-ro/settings.json` 隔离为 `toolPermission: ask`。全程结束后样例仓库 `git status --porcelain` 均为空。

CLI 版本与模型：`claude` `2.1.353`（历史对照）、`codex-cli` `0.179.0`（`gpt-6.3-astra`，`low`）、`agy` `1.6.1`（`Gemini Neon (Low)`）。

| 方向 | 路径与任务号 | 两轮结果与自动回传 | 两边累计用量（两轮合） | 实测发现与加固 |
|---|---|---|---|---|
| Codex → Agy | Zeta 核心直驱（`del-c0800777-1c2`，34.1s） | R1 定位 `calc.go:5` 除零；R2 同子会话答出 `math.MinInt` 回绕；两轮均 `delivered` | 父：82,511 tok<br>子：39,354 tok | 父侧 2 次 MCP elicitation 放行；子侧 `zeta-ro` 隔离只读通过（未继承 `always-proceed`） |
| Agy → Codex | Zeta 核心直驱（`del-18d79f78-649`，~35s） | R1 定位 `calc.go:5` 除零（`delivered`）；R2 3 秒内答出 `math.MinInt`（`queued` 随步注入） | 父：107,723 tok<br>子：38,482 tok | 子进程 `user_mode` 实测锁定 `approval_policy=on-request,approvals_reviewer=user,sandbox_mode=read-only` |
| Claude → Codex（历史） | Zeta 核心直驱（`del-0523b2f7-553`，24.8s） | R1 定位除零；R2 答出 `math.MinInt` 回绕；两轮均 `delivered` | 父：256,572 tok<br>子：38,496 tok | 父侧 2 次 MCP 工具确认；子侧 0 审批 |
| Codex → Claude（历史） | Zeta 核心直驱（`del-3934348d-427`，25.3s） | R1 定位除零；R2 答出 `math.MinInt` 回绕；两轮均 `delivered` | 父：98,907 tok<br>子：59,271 tok | 顺带发现并修复 `codexbridge` 空 `workspaceWrite.writableRoots` 序列化为 `null` 导致 `codex-cli 0.179.0` 拒收 `turn/start` |
| Claude → Agy（历史） | Zeta 核心直驱（`del-9a2ca981-6b0`，32.8s） | R1 定位除零；R2 答出 `math.MinInt` 回绕；两轮均 `delivered` | 父：262,151 tok<br>子：39,548 tok | 确认 `~/.gemini/antigravity-cli/zeta-ro/settings.json` 隔离为 `toolPermission: ask` |
| Agy → Claude（历史） | Zeta 核心直驱（`del-03edca15-4c8`，41.9s） | R1 定位除零（`delivered`）；R2 答出回绕（`queued` 随步注入） | 父：79,837 tok<br>子：57,975 tok | 顺带发现并修复空闲子会话经 `sweep` 30 秒回收后 `activeDelegations.childConv` 留死指针导致 `followup_delegation` 报「对话已关闭」 |
| `codex-plugin-cc` 对照（历史） | `--plugin-dir` + `node v26.14.0` | R1 与 `--resume-last` 定位准确，但后台无自动回传、无跨端审批代理 | Claude R1：46,546 tok<br>Codex 两轮：35,720 tok | 无显式 `task_id`，跨 `--resume` 重启后丢失线程状态；默认偏向 `--write` |
| `claude mcp serve` 对照（历史） | `codex exec --json` | R1 6.2s 定位除零，但同步阻塞、无取消与续问 | Codex：41,726 tok<br>Claude：11,537 tok | 暴露全部 23 个内置工具且无法协议层锁只读；`Agent` 缺 `run_in_background`/`resume` |
