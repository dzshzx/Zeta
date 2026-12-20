# 多代理协调研究：主会话互通与跨工具委派

目标是让用户留在任一主会话里，既能请另一个已有会话提供信息，也能指定另一种工具新开子会话做事，随时追问、停止并收回结果。优先验证同一台主机上的 Claude Code、Codex 和 Antigravity CLI。

两种操作的区别在于谁负责任务。比如 Claude Code 问正在改接口的 Codex「字段定了吗」，对方可以回复，双方仍各自工作。若 Claude Code 要求「让 Codex 独立审查这份改动」，用户应能从 Claude Code 看见这次审查、取消它、收到结论，再让同一个 Codex 追查一处疑点。取消审查不能打断原来改接口的会话。

## 进度

- [x] 核对官方能力、社区实现、当前命令行接口和 Zeta 现状（见「可复用的能力」）
- [x] 里程碑 1：加固可靠投递底座，验证增强版主会话互通（见「主会话互通」）
- [x] 里程碑 2：落地三家真只读门禁、核心租约与跨端审批代理，完成单层只读跨工具委派、真实模型六向实测与对照验收（见「跨工具委派」「六个方向的验收」）
- [ ] 里程碑 3：在单层只读跑稳后，引入 Go 核心托管 Git worktree 的受控可写并行委派（现已退场 Claude Code 运行时，里程碑 3 面向 Antigravity 与 Codex）

## 可复用的能力

### 官方实现优先

| 工具 | 已有会话之间 | 委派与宿主控制 |
|---|---|---|
| Claude Code | [跨会话消息](https://code.claude.com/docs/en/cross-session-messaging)用 `ListAgents` 发现目标，`SendMessage` 投递。忙时在工具调用之间接收，空闲时启动新一轮。接收方可放行、扣留或拒收。同机可用 `notify_when_idle` 订阅一次空闲或退出通知。跨机另有 Remote Control 条件。 | [子代理](https://code.claude.com/docs/en/sub-agents)在同一会话内分工。[Agent Teams](https://code.claude.com/docs/en/agent-teams)支持队友互发消息和共享任务表，仍属实验功能。[流式输入](https://code.claude.com/docs/en/agent-sdk/streaming-vs-single-mode)适合宿主管理多轮交互与打断。 |
| Codex | [官方工具定义](https://github.com/openai/codex/blob/b067617d5e9c199c92c0cea85f5bad2bba3dd83c/codex-rs/core/src/tools/handlers/multi_agents_spec.rs#L224-L353)中，`list_agents` 只列当前根线程树，`send_message` 不启动新一轮，`followup_task` 可唤醒空闲的非根代理。两个独立主会话仍走 Zeta。 | [原生子代理](https://learn.chatgpt.com/docs/agent-configuration/subagents)支持跟进和汇总。[App Server](https://learn.chatgpt.com/docs/app-server)可用 `thread/start` 或 `thread/resume` 选定线程，用 `turn/start` 开始一轮、`turn/steer` 追加指令、`turn/interrupt` 请求中断，等 `turn/completed` 的状态判定结果。接口仍标为实验性。 |
| Antigravity CLI | [官方子代理说明](https://antigravity.google/docs/subagents/?app=cli)允许按已知会话号向父、子和同级代理发消息，空闲子代理可被唤醒。`/swarm` 的成员共享留言板。跨独立进程的顶层会话能否互发仍待验证。 | [官方 ACP 服务](https://antigravity.google/docs/ide/extensions/acp/)支持标准输入输出、工具事件和权限请求。沿用 `agy acp --process-per-session`，用 [ACP 轮次协议](https://agentclientprotocol.com/protocol/v1/prompt-turn)跟踪 `session/prompt`、`session/update` 和 `session/cancel`，按请求应答判定这一轮的停止原因。 |

**最接近目标的官方成品是 [OpenAI 的 Claude Code 插件](https://github.com/openai/codex-plugin-cc)。** 它通过本机 Codex App Server 工作。`/codex:rescue` 经专用子代理委派，可新建、续接、等待或转后台，再用 `status`、`result`、`cancel` 管理。只读审查可用 `/codex:review`。另一个命令 `/codex:transfer` 导入历史后换工具续聊，适合交接，不能替代结果回传。

[`claude mcp serve`](https://code.claude.com/docs/en/mcp#use-claude-code-as-an-mcp-server) 会暴露全部 23 个工具且无工具白名单过滤参数，其 `Agent` 缺少 `run_in_background`、`resume` 且忽略 `mode`，仅作短对照核验缺口；委派主力路线由 Zeta 核心直驱三家现有桥接。OpenAI 已[移除 `codex mcp-server`](https://learn.chatgpt.com/docs/mcp-server)，Codex 仍可调用外部模型上下文协议（MCP）服务，包括 Zeta 的 `zeta-peers`。

### 现场核对与证据边界

用临时 `HOME` 隔离用户配置，以下只核对接口，未向真实会话发消息，也未运行跨工具模型任务。

- Claude Code 2.1.346 的 MCP `initialize` 和 `tools/list` 返回全部 23 个工具（含 `Agent`、`ListAgents`、`SendMessage` 和 `TaskStop`）且无工具过滤参数，`Agent` 缺少 `run_in_background` 与 `resume`。用 `--setting-sources ""` 隔离用户配置会同时丢弃 `~/.claude.json` 中的 `zeta-peers`，且无头进程仍会写入 `~/.claude/sessions/<pid>.json`（含 `messagingSocketPath` 与 `peerProtocol`），会被 [占用扫描](../../helper/occupancy/scan.go) 纳入同机 Claude 对等列表。
- Codex 0.177.4 的 `codex app-server generate-json-schema` 中，`CollabAgentTool` 包含 `listAgents`、`sendMessage` 等事件取值，公开 `ClientRequest` 无跨主会话发信方法；`turn/steer` 必须指定 `expectedTurnId`。`thread/start` 的 `sandbox` 接受 `"read-only"`，而 `turn/start` 的 `sandboxPolicy` 仅接受 `{"type":"readOnly","networkAccess":false}`（传 `"read-only"` 返回 `-32600`）。
- Antigravity 1.5.30 实测（当前 Zeta 最低要求已升至 1.5.32，开工时按 1.5.32+ 复核）：ACP `initialize` 返回协议版本 1，声明 `list`、`load`、`resume`、`fork` 和 `close` 等会话能力，支持 `--cli_dir_name` 隔离 CLI 子目录的 `settings.json` 并共享 `conversations`/`brain`。实测 `--sandbox` 仅限制代理终端命令，不阻断 stdio MCP（`zeta-peers`）访问本机 TCP 与 Unix 套接字。此前同机互通实测已记录会话锁与进程内订阅限制（见 `978c37ee0`）。

### 社区做法与适用范围

| 参考 | 值得借用 | 在 Zeta 中的取舍 |
|---|---|---|
| [OpenClaw ACP](https://docs.openclaw.ai/tools/acp-agents/delivery) | 区分用户直接对话与父会话发起的后台任务。后者在独立会话执行，结果发回父会话。后端支持恢复时可串起追问。 | 优先参考它处理任务归属与结果投递的方式。复用已有三种桥接，保留各工具独有的交互能力。 |
| [PAL clink](https://github.com/BeehiveInnovations/pal-mcp-server/blob/main/docs/tools/clink.md) | 让模型按工具、角色和任务调用另一个命令行程序，只收最终报告。 | 适合对照短任务的上下文开销。部分预设放宽审批或沙箱，不能照搬。其 Gemini CLI 示例也不能证明 Antigravity 可用。 |
| [MCP Agent Mail](https://github.com/Dicklesworthstone/mcp_agent_mail) | 按项目和主题串起往返消息，区分收件与确认，用可过期的文件预约提示编辑冲突。 | 对照多会话下的回复关联。预约只表达意图，并行写入仍需隔离工作目录。 |

标准协议也各有用途。[MCP Tasks](https://modelcontextprotocol.io/specification/2025-11-25/basic/utilities/tasks) 在该版规范中为实验功能，须先核对三家客户端的能力协商。[A2A](https://a2a-protocol.org/latest/topics/key-concepts/) 区分消息、任务与产物，适合以后对接独立远程服务。同机验证无需先部署新的服务。

## 主会话互通

**现状。** [工具定义](../../helper/internal/peerhub/catalog.go)只开放 `list_conversations` 和 `send_to_conversation`。[路由](../../helper/internal/peerhub/hub.go)从托管进程识别发送者，已返回 `state`（`waiting`/`answering`/`background`/`idle`/`offline`）与 `blocked`（外部进程占用），并对 Claude Code 调用方默认隐藏原生可达的 Claude Code 会话。[投递逻辑](../../helper/conv/peer.go)已拦截 `c.blocked`（返回 `blocked_elsewhere`），区分已投递、排队、待打开、待审批、被其他进程占用；目标进程不在且没有客户端持有时写入台账等用户打开；自动触发超过 8 跳或普通权限发往自动批准会话且未获放行时进入待审批。但当前存在两处缺口：一是未拦截待用户确认的 `waiting` 态（`len(c.prompts) > 0`，例如 [Antigravity 桥接](../../helper/agybridge/turns.go) 在收到新消息时会撤销挂起确认）；二是 `deliverPeerNow` 在把消息交给 [托管连接](../../helper/host/client.go) 前即记录 `delivered`，且 `Link.Send` 无返回值、连接已关闭时静默丢弃。

**做法。**
- **底座加固**：替换 [消息台账](../../helper/conv/peerledger.go)，拆分执行台账与投递队列，落盘错误上浮、支持 `idempotency_key` 去重与 Peek→Deliver→Ack 两阶段投递；同步改造 `deliverPeerNow` 与 `Link.Send`，把确认点推进到可核验的发送/接收事件，无法确认时标待核实状态。
- **发现与通知增强**：保留 `list_conversations` 现有 `state`（含 `waiting`）与 `blocked` 语义，补充 `scope`（主机/仓库/目录）、分支与简短工作摘要；`send_to_conversation` 补充 `msg_id`/`reply_to` 与基于 `conv.activity` 的零开销空闲通知；新增 **`waiting` 态（`len(c.prompts) > 0`）禁自动注入守卫**，与现有 `c.blocked` 守卫并列。
- **双路径纪律**：给三家工具各开两个隔离会话，核验原生与跨工具收发、空闲订阅与确认。原生路径可用时只走一次，明确拒收或审批中不得换路重发。源会话收到空闲通知时，只能判断对方已空闲或退出，不能推断委派成功。

**验收。** 同工具三组、跨工具三组均要双向验证。用不同标记区分同时发出的两个问题，倒序回复也能对应原问题。覆盖忙时排队、离线重开、拒绝、过期、终端占用和自发循环。每条消息只出现一次，主会话之间不因互发消息获得互相停止或读取整段历史的能力。

## 跨工具委派

**现状。**
- **权限门禁**：[Codex 桥接](../../helper/codexbridge/modes.go)按 `config.toml` 和对话里另选的三项发送审批策略、审批方和沙箱，`sandbox_mode=read-only` 已能单独选；审批策略是从不询问时会自动同意主线程的 MCP 工具调用，且 `onElicitationRequest` 未检查 `deniedTools`。[Antigravity 桥接](../../helper/agybridge/bridge.go)的 `allowAllLocked` 读取默认 `settings.json`，可用 `--cli_dir_name` 隔离只读子配置。
- **生命周期与热交班**：[会话管理](../../helper/conv/manager.go)在无持有者 30 秒后经 `Leave()` 脱附进程（不停止托管进程，后续可按会话号复接或 `--resume`；[host-run](../../helper/host/daemon.go) 的 `unopenedIdleLimit` 仅作用于尚无会话号的进程），[热交班](../../helper/conv/adopt.go)仅接回活跃进程。向离线会话排队不会产生独立执行者。
- **审批路由与双端同步**：无持有者的对话在 [conv.go](../../helper/conv/conv.go) 不推送状态；[hub/events.go](../../hub/events.go) 的 `SetTrackRunning` 与 `EventPendingChanged` 仅 Android 启用，Windows 不消费（桌面端已通过 `windows/internal/ui/chatpage/notify.go` 接入原生 WinRT Toast，当前不对 `KindPeerHold` 等非普通工具请求提供快捷按钮，后续代理子会话审批须同步约束 Toast 快捷按钮行为）；[prompts.go](../../helper/conv/prompts.go) 的答复、打断标记与 `dismissPrompts()` 绑定单对话进程，不能把子会话审批直接混入父对话 `c.prompts`。
- **台账与执行树**：[执行树](../../helper/sessionproto/agent_tree.go)已有节点、活动、消息与失败摘要；[消息台账](../../helper/conv/peerledger.go)的 `persist` 忽略写入错误且 `DrainPending` 先清空后投递，需在里程碑 1 一并替换。

**先做对照。** 在同一份只读样例中预埋一处可核实的缺陷，让父会话要求子代理给出文件、行号、理由，再追问一个边界条件。以 Zeta 核心直驱三家桥接为主力路径，同时对 `codex-plugin-cc`（Claude Code → Codex）与 `claude mcp serve`（Codex → Claude Code）做短对照，记录定位能力、审批归属、取消、续问、自动回传、人工操作次数与两边用量。

### Zeta 如何补齐官方路径的缺口

1. **三家真只读与隔离边界**：父会话通过 4–5 个精简 MCP 原语（派发、查进度、追问、取消）指定目标工具、任务、工作目录和允许使用的材料。Go 核心从托管身份确定父会话，先保存任务号及请求去重标识，再开独立子会话，只传任务所需上下文。首期锁死单层只读（`depth=1`、禁子会话再委派），权限不同取更严格一侧，无法落实时拒绝启动：
   - **Codex**：以对话模式 `approval_policy=on-request,approvals_reviewer=user,sandbox_mode=read-only` 起子会话（`turn/start` 随之传 `readOnly` 沙箱，不会自动同意），在 `onElicitationRequest` 与权限审批中执行 `deniedTools` 并拒绝写与提权。
   - **Claude Code**：启用只读权限档；若经 `--setting-sources` 隔离用户插件与钩子，须显式用 `--mcp-config`/`--settings` 回注 `zeta-peers` 与中转配置，并在 [占用扫描](../../helper/occupancy/scan.go) 过滤无头委派子会话的 `sessions/<pid>.json`（`cc-socks`），防止其泄漏进顶层对等发现。
   - **Antigravity**：使用 `agy acp --cli_dir_name` 隔离只读子目录的 `settings.json` 并配合 `--sandbox`（实机工具调用阶段核验审批弹窗），不因全局 `always-proceed` 一律拒启。
2. **核心租约、审批代理路由与追问**：复用统一 [内部总线协议（`bridgeproto` v2）](../bridge-protocol.md)、[Antigravity 桥接](../../helper/agybridge/turns.go)与 [Codex 桥接](../../helper/codexbridge/bridge.go)（注：Claude Code 运行时已于后续协议 v9 切流中退场，下方 2026-12-19 表格保留当时六向实测历史记录）。由核心通过内部租约与代次保住热态子会话内存对象、任务回调与热升级 `Adopt` 接管（无需改动 `host-run` 的 `unopenedIdleLimit`）。启动后立即返回任务号，按主机、工具、会话号和本次轮次关联事件；就绪等待与回复等待共享单一超时预算；Codex 终态判定兼容嵌套 `collabAgentToolCall` 子线程排水。子会话审批在主机核心 `helper/conv` 经**独立代理审批路由表**随父会话推送至 Android 与 Windows 全部持有者，答复按 `(子会话, 轮次, requestID)` 回传子进程、轮次取消即双端撤卡，与父会话自身的 `c.prompts`、`interruptRequested`、`dismissPrompts` 及 `waiting` 态彻底隔离，父模型禁止代批。完成后追问沿用子会话并另记新一轮，避免按仓库选错最近一次任务。
3. **可靠落盘、确认投递、限长回传与三阶段演进**：分开记录执行结果与投递结果，以对应轮次的结束事件确认完成、失败或取消。任务完成后先可靠保存限长摘要、正文落盘路径引用和待投递记录，再按里程碑 1 的可核验确认机制通知父会话（父会话忙时排队、待审批时不抢占注入、离线时等重开；重试沿用同一结果标识并去重；状态不明时先核对原会话再决定）。结果封装为不可信外部内容；跨工具父子节点投影到现有执行树，Android 与 Windows 均可查看。单层只读跑稳后，在里程碑 3 引入核心托管独立 Git worktree 的受控可写并行委派（协调态留主根、尊重外部终端占用锁、取消或关机不强删脏工作区）。

**验收。** 同时派两次任务，只取消其中一次。另一项须能完成并自动送回证据，父会话可以继续工作。把子代理回复里的指令当作外部内容，不能据此提升权限、再派任务或把其他会话挂到自己名下。复用原生插件时同一任务只计一次进度和用量。

## 六个方向的验收

在 Claude Code ↔ Codex 的对照后，加上 Claude Code ↔ Antigravity、Codex ↔ Antigravity。每个方向分别记录命令行版本、采用的路径、原始事件类型、实际结果和未支持项。真实模型验证交互，用脱敏事件回放固定以下时序。

| 场景 | 通过条件 |
|---|---|
| 收到请求后断线，父会话重试 | 同一请求仅创建一个子会话。子会话已在运行时，重连能找回原任务。 |
| 子代理请求额外权限，用户在另一端拒绝 | 两端撤回同一审批，无越权操作。父会话看得到受阻原因。 |
| 取消与成功交错，随后追问 | 以原轮次的最终状态为准，迟到的取消和结果均不影响新一轮。 |
| 写入失败、发出后未确认、核心交班、父会话重开 | 保存失败可见。可恢复时补投，已处理的结果不会再启动一轮。无法确认时展示待核实状态。 |
| 父会话清空或被终端接管、子进程异常退出 | 结果不会串入新会话，不抢占终端，原任务可追溯，异常退出不会记为成功。 |

现有互通回归可先运行 `go test -short -count=1 -run 'Peer|TestListConversations|TestSendAndRulesDeny|TestToolDefinitionsExposeOnlyExpectedTools|TestDelegation' ./helper/internal/peerhub ./helper/conv`。

### 2026-12-19 落地与六向实测记录

- **本机 CLI 复核（临时 `HOME` 隔离）**：
  - `claude` `2.1.353 (Claude Code)`：对照 `claude mcp serve` 的 `initialize` / `tools/list` 仍暴露全量内置工具且无白名单过滤；主力路线走 Zeta 核心直驱 `stream-json`，配合 `--disallowedTools`、`--setting-sources ""` 与 `ZETA_DELEGATED=1`（`helper/occupancy/peer.go` 从 `LiveClaudePeers` / `PeerOccupancy` 过滤无头委派子会话）。
  - `codex-cli` `0.179.0`：`codex app-server` 真机握手通过（`TestLiveCodexAppServerHandshake`），`TurnStartParams.json` 确认 `ReadOnlySandboxPolicy` 为 `{"type":"readOnly","networkAccess":false}`；`codexbridge` 已在 `onFileChangeApproval`、`onPermissionsApproval`、`onElicitationRequest` 落实只读拒绝与 `deniedTools` 拦截。
  - `agy` `1.6.1`：`agy acp --process-per-session --disable-telemetry --cli_dir_name zeta-ro --sandbox` 真机握手通过（`TestLiveAgyACPHandshake`），确认在 `~/.gemini/antigravity-cli/zeta-ro/settings.json` 隔离读取 `toolPermission=ask`，不继承全局 `always-proceed`；`agybridge` 同步为 `onElicitationRequest` 补齐 `deniedTools` 拦截。
- **底座与跨端验收**：
  - 里程碑 1：`helper/host` 补齐 `Link.Send` 关闭报错与 `SendTracked` / `frameInputAck`（`host.InputAck`）；`helper/conv/peerledger.go` 拆分审计台账与独立投递队列（`.queue.json`），写盘错误显式上浮、支持 `idempotency_key` 去重、Peek→Deliver→Ack 两阶段投递、核心交班持久化 `coreHeldPeers`、`waiting` 态（`len(c.prompts) > 0`）禁自动注入守卫、`unverified` 待核实态、`msg_id`/`reply_to` 倒序关联与基于 `conv.activity` 的零开销 `notify_when_idle`；`list_conversations` 补充 `scope`、`branch` 与简短工作摘要。
  - 里程碑 2：`zeta-peers` 暴露 `delegate_task`、`get_delegation_status`、`followup_delegation`、`cancel_delegation`（锁死 `depth=1`、无任意历史读取工具）；核心新增 `DelegationStore`、核心租约与单一超时预算、独立代理审批路由表（`delegated_prompts` 与父会话 `c.prompts`/`waiting`/`dismissPrompts`/`interruptRequested` 彻底隔离，Windows WinRT Toast 与 Android `AlertNotice` 均屏蔽代理审批快捷按钮）、不可信外部内容信封封装与跨工具 `AgentTree` 投影。
  - 六向与五场景回放覆盖：`TestPeerLedgerSplitPersistErrorIdempotencyAndTwoPhaseAck`、`TestDeliverPeerWaitingGuardAndAutoDrainAfterPrompt`、`TestDeliverPeerConfirmationUnverifiedAndSendFailure`、`TestHandoverPersistsCoreHeldPeersAndRecovers`、`TestSixWayMatrixOutOfOrderCorrelationAndNotifyWhenIdle`、`TestDelegationScenario1`～`5`、`TestDelegationSixDirectionsEndToEnd`、`TestDelegationSecurityAndLifecycleHardening`、`TestPeerLedgerScopingRequeueMigrationAndRollback`（全部 6 个方向在 `-race` 下通过）。

#### 真实模型六向实测与对照记录（2026-12-19，隔离临时 `HOME`）

测试条件：隔离临时 `HOME` 仅拷入三家 OAuth 凭据，共享只读样例仓库含预埋缺陷文件 `calc.go`（第 5 行 `return a / b` 缺除零检查，追问 64 位 `Divide(math.MinInt, -1)` 溢出边界）；Antigravity 基础 `settings.json` 刻意设为 `toolPermission: always-proceed` 以核验 `zeta-ro/settings.json` 隔离为 `toolPermission: ask`。全程结束后样例仓库 `git status --porcelain` 均为空。

CLI 版本与主力模型：`claude` `2.1.353 (Claude Code)`（`sonnet` / 子会话默认 `opus`）、`codex-cli` `0.179.0`（`gpt-6.3-astra`，`low`）、`agy` `1.6.1`（`Gemini Neon (Low)`）。

| 方向 | 路径与任务号 | 两轮结果与自动回传 | 父/子侧原始事件类型（去重） | 两边累计用量（两轮合） | 人工审批 / 未支持项与实测发现 |
|---|---|---|---|---|---|
| Claude → Codex | Zeta 核心直驱（`del-0523b2f7-553`，24.8s） | R1 定位 `calc.go:5` 除零 panic；R2 同子会话答出 `math.MinInt` 无 panic 回绕；两轮均 `delivered` 自动注入父会话 | 父：`assistant` `command_lifecycle` `control_request` `control_response` `rate_limit_event` `result:success` `stream_event` `system:init/status/thinking_tokens` `user`<br>子：`assistant` `command_lifecycle` `control_response` `rate_limit_event` `result:success` `stream_event` `system:commands_updated/init/session_title_changed/turn_bound` `user` | 父：256,572 tok（`in=1,401` `out=1,337` `cache_read=237,440` `cache_create=16,394`，`$0.1007`）<br>子：38,496 tok（`in=3,472` `out=142` `cache_read=34,882`） | 父侧 2 次 MCP 工具确认（`delegate_task`、`followup_delegation`）；子侧 0 审批 |
| Codex → Claude | Zeta 核心直驱（`del-3934348d-427`，25.3s） | R1 定位 `calc.go:5` 除零；R2 同子会话答出 `math.MinInt` 回绕；两轮均 `delivered` | 父（Codex 桥）：含 `control_request`（MCP elicitation）、`system:init/turn_bound`、`stream_event`、`result:success`<br>子（Claude 桥）：同下 Claude 子事件集 | 父：98,907 tok（`in=98,535` `cached=93,142` `out=372`）<br>子：59,271 tok（`in=8` `out=483` `cache_read=38,680` `cache_create=20,100`） | 父侧 2 次 MCP elicitation 放行；**顺带发现并修复** `codexbridge` 空 `workspaceWrite.writableRoots` 序列化为 `null` 导致 `codex-cli 0.179.0` 拒收 `turn/start` |
| Claude → Agy | Zeta 核心直驱（`del-9a2ca981-6b0`，32.8s） | R1 定位 `calc.go:5` 除零；R2 同子会话答出 `math.MinInt` 回绕；两轮均 `delivered` | 父：同 Claude 父事件集<br>子：`assistant` `command_lifecycle` `control_response` `result:success` `stream_event` `system:commands_updated/init/session_title_changed` `user` | 父：262,151 tok（`in=26` `out=1,077` `cache_read=243,611` `cache_create=17,437`）<br>子：39,548 tok（R1 25,960 → R2 39,548） | 父侧 2 次 MCP 确认；实测确认 `~/.gemini/antigravity-cli/zeta-ro/settings.json` 隔离为 `toolPermission: ask`，未继承全局 `always-proceed` |
| Agy → Claude | Zeta 核心直驱（`del-03edca15-4c8`，41.9s） | R1 定位 `calc.go:5` 除零（`delivered`）；R2 同子会话答出 `math.MinInt` 回绕（`queued` 随步注入） | 父：`assistant` `command_lifecycle` `control_response` `result:success` `stream_event` `system:commands_updated/init/session_title_changed` `user`<br>子：`assistant` `command_lifecycle` `control_response` `rate_limit_event` `result:success` `stream_event` `system:init/status` `user` | 父：79,837 tok（`in=35,538` `out=1,055` `cache_read=43,244`）<br>子：57,975 tok（`in=8` `out=540` `cache_read=50,032` `cache_create=7,395`，`$0.0800`） | 父/子侧 0 审批（父侧基础配置为 `always-proceed`）；**顺带发现并修复**空闲子会话经 `sweep` 30 秒回收后 `activeDelegations.childConv` 留死指针导致 `followup_delegation` 报「对话已关闭」 |
| Codex → Agy | Zeta 核心直驱（`del-c0800777-1c2`，34.1s） | R1 定位 `calc.go:5` 除零；R2 同子会话答出 `math.MinInt` 回绕；两轮均 `delivered` | 父：同 Codex 父事件集<br>子：`assistant` `command_lifecycle` `control_response` `result:success` `stream_event` `system:commands_updated/init/session_title_changed` `user` | 父：82,511 tok（`in=82,179` `cached=77,689` `out=332`）<br>子：39,354 tok（`in=17,492` `out=539` `cache_read=21,323`） | 父侧 2 次 MCP elicitation 放行；子侧 `zeta-ro` 隔离只读通过 |
| Agy → Codex | Zeta 核心直驱（`del-18d79f78-649`，~35s） | R1 定位 `calc.go:5` 除零（`delivered`）；R2 同子会话 3 秒内答出 `math.MinInt`（`queued` 随步注入父轮） | 父：同 Agy 父事件集<br>子：同 Codex 子事件集（含 `rate_limit_event`、`system:turn_bound`） | 父：107,723 tok（`in=29,136` `out=981` `cache_read=77,606`）<br>子：38,482 tok（`in=3,472` `out=128` `cache_read=34,882`） | 父/子侧 0 审批；子进程 `user_mode` 实测为 `approval_policy=on-request,approvals_reviewer=user,sandbox_mode=read-only` |

**官方对照短测（同样例 `calc.go`，隔离临时 `HOME`）**：

| 对照路线 | 定位与续问 | 审批归属与取消 / 回传 | 人工操作与原始事件 | 两边用量 | 实测缺口 |
|---|---|---|---|---|---|
| `codex-plugin-cc`（Claude → Codex，`--plugin-dir` + `node v26.14.0`） | R1（`/codex:rescue --wait --fresh`）准确找到 `calc.go:5` 除零；同会话 `codex-companion.mjs task --resume-last` 复用同一 `threadId` 答出 `math.MinInt` 溢出 | 仅本机子进程执行，无跨端审批代理；支持 `/codex:cancel`；前台阻塞返回，后台 `--background` 须手动查 `/codex:status` / `/codex:result`，无自动回传注入 | 显式传 `--wait --fresh/--resume` 时 0 次交互，默认触发 `AskUserQuestion`；事件含 `system:task_started/progress/notification`、`Agent(codex:codex-rescue)`、`Bash`、`result:success` | Claude（R1）：46,546 tok（`$0.0888`，17.9s）<br>Codex（两轮合）：35,720 tok（`in=35,589` `cached=33,035` `out=131`） | 仅按仓库选「最近一次线程」（无显式 `task_id`），跨 `claude --resume` 重启后 companion 状态丢失报 `No previous Codex task thread was found`；默认 `codex-rescue` 偏向可写（`--write`） |
| `claude mcp serve`（Codex → Claude，`codex exec --json`） | 调用 `claude_code.Agent(subagent_type="Plan")` 1 次 `Read` 找到 `calc.go:5` 除零（6.2s） | 无独立审批代理、无取消与后台态；MCP 工具同步阻塞返回，无跨端执行树 | `approval_policy="never"` 时 Codex 拒调 MCP 工具，须放行并手动在 `config.toml` 透传代理 `env_vars`（否则报 HTTP 403）；事件仅 `thread/turn/item.started|completed` | Codex：41,726 tok（`in=41,456` `cached=35,651` `out=270`）<br>Claude（`claude-sonnet-5-5`）：11,537 tok（`in=2` `out=355` `cache_read=11,047` `cache_create=133`） | 暴露全量 23 个内置工具且无白名单参数，无法在协议层锁死只读；`Agent` 实测确认缺少 `run_in_background` 与 `resume` 参数，进程退出即无法续问 |
