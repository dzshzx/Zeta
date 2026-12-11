# 同机对话互通（同工具与跨工具）

目标：同一台主机上由 Zeta 托管的对话能互相发消息，既覆盖同一工具内（Claude Code、Antigravity、Codex 各自之间），也覆盖跨工具。工具原生已有的互通只做 Zeta 层适配（审批、实时展示、卡片跳转），原生缺失与跨工具的部分由 Go 核心统一实现；不修改任何上游 CLI，协议只做加法。

> 实施顺序：先完成「前置实测」，其结论决定 Antigravity 走哪条分支与实时识别的写法；「核心互通通道」与「协议、中枢与两端界面」的细节在前置实测结论回写本文后再锁定。`Zeta` 为公开仓，文档与提交说明不写私有路径或主机名。

## 进度

- [ ] 阶段零：前置实测（见「前置实测」）
- [ ] 阶段一：Claude Code 原生互通适配（见「Claude Code 原生互通适配」）
- [ ] 阶段二：核心互通通道与 `zeta-peers` MCP（见「核心互通通道与 zeta-peers」）
- [ ] 阶段三：Antigravity 分流落地、中枢与两端界面（见「Antigravity 分流」「协议、中枢与两端界面」）

## 分流总览

| 场景 | 原生现状 | 处理 |
|---|---|---|
| Claude Code ↔ Claude Code（含同机纯终端） | `claude 2.1.341` 在 `-p --input-format stream-json` 下默认开启：监听 `$XDG_RUNTIME_DIR/cc-socks/<pid>.sock`，在 `~/.claude/sessions/<pid>.json` 登记 `name`、`messagingSocketPath`、`peerProtocol`，模型可用 `ListAgents` 与 `SendMessage`，自带防自动循环（连续自动答复其他会话时暂停发信，直到用户下一次输入）。Zeta 未接入扣留审批与实时展示。 | 只做适配，不另造通道。 |
| Antigravity ↔ Antigravity | `agy 1.5.28` 有 `agy agentapi send-message <recipient_id> <content>`（`--as-user` 仅限 sidecar）。Zeta 每条对话一个 `agy acp --process-per-session` 进程（`helper/agybridge/acp.go`），可带 `--sandbox`；跨独立进程能否投递并唤醒未实测。 | 按前置实测结论分流。 |
| Codex ↔ Codex | `codex 0.177.1` 的 `multi_agent` 已弃用，`multi_agent_v2` 稳定但默认关闭且只管单会话内的代理树；`agent_message_board`、`wake_on_agent_messages` 开发中且默认关闭；`codex queue --thread` 面向外层宿主，不是模型可用的对等工具。 | 走核心通道。 |
| 跨工具 | 无原生能力。 | 走核心通道。 |

## 前置实测

- **现状**：
  - Claude Code 二进制内可见控制请求 `set_peer_delivery`（含 `shows_held_messages`）、`decide_held_peer_message` 与输出帧 `system/peer_message_hold`，均标注 `@internal`；真实线上帧形态未取样。
  - 已放行的对等消息在标准输出上是什么帧未知：`helper/conv/events.go` 的 `handleUser` 只处理普通用户消息与 `isReplay` 的 `!` 命令回放。
  - 会话记录里对等消息是 `queued_command` 附件，`origin.kind == "peer"`；跨会话消息的 `origin.from` 为 `uds:` 地址并带 `msg_id`、`verifiedPeerPid`、`verifiedPeerProcStart`，`origin` 的键在小版本之间有增减（如 `hopChain`）。子代理交回的消息同样是 `origin.kind == "peer"`，但外壳是 `<agent-message>`、`from` 为代理编号、带 `handback`。
- **做法**：
  - 取样一律用临时 `HOME` **并同时**用临时 `XDG_RUNTIME_DIR`（互通套接字目录不在 `HOME` 下，只换 `HOME` 隔离不了用户真实会话）。
  - Claude Code：取两条权限模式不同的会话互发时的完整帧序列——`set_peer_delivery` 应答、`peer_message_hold` 各状态帧（`held` 及其后续 `waiting`、`denied`、`refused`、`dropped`、`expired`、`gone`、`not-decidable`）、`decide_held_peer_message` 应答；以及权限模式相同、直接送达时标准输出上的帧。
  - Antigravity：两条顶层会话各在独立 `agy acp --process-per-session` 进程下，分别在带与不带 `--sandbox` 时用 `agy agentapi send-message` 互发，记录是否送达、是否唤醒空闲的目标会话、ACP 标准输出发出什么事件、目标会话记录里落成什么。
  - 取到的样本脱敏后落入 `helper/testdata/` 与 `helper/tests/contract/fakeclaude`，作为后续阶段的测试输入；契约测试覆盖不到的实测事实记入 `docs/claude-protocol.md`。
- **验收**：上述帧序列与 Antigravity 结论回写本节；Antigravity 分支选定；「核心互通通道」中依赖实测的条目按结论修订。

## Claude Code 原生互通适配

- **现状**：
  - 历史、搜索与导出已识别对等消息（`helper/claudestore/text.go` 的 `PeerMessage`、`helper/transcript/items.go` 的 `Peer`），两端已有「来自对话」卡片（Android `ui/chat/ChatItems.kt`、Windows `windows/internal/ui/chatview/peer.go`），但卡片只在重读历史后出现，且不能跳转。
  - `PeerMessage` 只判断 `origin.kind == "peer"`，子代理交回的消息也会被当成来自其他会话。
  - `helper/occupancy/scan.go` 的 `parseClaudeRegistration` 读 `pid`、`procStart`、`sessionId`，不读互通相关字段。
  - Zeta 不发 `set_peer_delivery`，被扣留的消息对用户不可见。
- **做法**：
  - **区分两类来源**：`PeerMessage` 改为只认跨会话消息（`origin.from` 以 `uds:` 开头或外壳为 `<cross-session-message>`），子代理交回按原有子代理路径处理；实时识别用同一判定。
  - **扣留审批闭环**：`helper/conv/process.go` 在起进程与接回进程时发 `set_peer_delivery`（`shows_held_messages: true`）；`helper/conv/events.go` 解析 `system/peer_message_hold`，经现有 `prompts` 管道下发确认卡片，用户操作后回发 `decide_held_peer_message`。约束：
    - 决策只在用户亲手操作时回发，无人值守规则与后台运行不得代答；
    - 帧上 `can_deliver` 为假时只提供丢弃；
    - 同一 `hold_id` 的后续状态帧到达时撤掉卡片；
    - 「本对话始终放行」随会话号变化失效，由核心按会话持久化，并在进程重启、`/clear` 换号后重发 `set_peer_delivery`。
  - **预览是不可信文本**：扣留帧里的正文预览在放行前只进确认卡片，不进标题生成、摘要、搜索索引，也不经任何工具返回给模型。
  - **实时展示**：按前置实测得到的帧，在 `helper/conv/events.go` 识别送达的对等消息，`helper/transcript/reducer.go` 的 `AddUser` 路径带上 `Peer` 元数据，实时出卡片。
  - **跳转**：发信方按 `verifiedPeerPid` + `verifiedPeerProcStart` 对 `~/.claude/sessions/<pid>.json` 的 `pid` + `procStart` 取 `sessionId`（不按会话名，会话名多为自动派生且会变）；送达时把 `msg_id → 发信会话号` 记入核心的投递台账（见下节），发信进程退出后历史卡片仍可跳转，台账里没有的不提供跳转。
  - **版本兼容**：上述帧为内部协议，按 `claude` 版本与 `peerProtocol` 判断是否启用；未知状态与未知字段一律宽容忽略；`helper/tests/contract/fakeclaude` 增加扣留、放行、丢弃、过期的契约用例。
- **验收**：Go 单测与契约测试覆盖：子代理交回不再显示为「来自对话」；扣留 → 放行 / 始终放行 / 丢弃 / 过期的帧往返；`can_deliver` 为假时无放行项；进程重启与 `/clear` 后始终放行的重发与失效；实时与重读历史得到同一条 `Peer` 条目；发信进程退出后按台账跳转。

## Antigravity 分流

- **现状**：见「分流总览」与「前置实测」。
- **做法**：
  - 原生可稳定跨独立进程投递并唤醒：只在 `helper/agybridge` 与 `helper/agystore` 适配对等消息的实时事件、历史还原与卡片跳转，核心通道的 `list_conversations` 对 Antigravity 调用方隐去原生可达的同工具对话。
  - 不可通：保留每会话独立进程与沙箱，Antigravity ↔ Antigravity 直接走核心通道。
- **验收**：选定分支的实时、历史、跳转用例通过；另一分支不留代码。

## 核心互通通道与 zeta-peers

沿用 `docs/task/archive/26-12-07-zeta-phone-use-mcp.md` 已锁定的接入模式：独立 stdio MCP 入口 + `core.sock` 反向路由，安装到三家原生用户级配置。

- **现状**：
  - `helper/main.go` 已按 `argv[0]` 分发 `zeta-phone-use`；`client/hostlink/program.go` 原子维护 `~/.cache/<ZETA_NAME>/bin/` 下的软链接；`helper/claudecfg`（`mcp.go`、`agymcp.go`、`codexmcp.go`、`phonemcp.go`）已封装三家用户级 MCP 的幂等安装；`conv.Manager.LookupByHostKey` 可按 `ZETA_HOST` 反查发信对话。
  - 核心里的对话依附于客户端：起进程的选项取自持有它的客户端（`launchOptions`），确认卡片只推给持有者，无人持有又不活跃的对话 30 秒后从核心清掉（`releaseAfter`）；托管进程闲置回收时长读 `~/.config/<ZETA_NAME>/idle-minutes`（默认 10）。核心没有「无客户端时自己起一条对话」的路径，也没有按会话持久化的权限模式。
  - `conv.send` 的 `rules` 拒绝表当前只解析手机工具（`helper/conv/phone.go`）。
- **做法**：
  - **入口与安装**：新增多入口软链接 `zeta-peers -> zeta-helper-<version>`，经 `client/hostlink` 原子维护，由 `helper/claudecfg` 幂等安装到 `~/.claude.json`、`~/.gemini/config/mcp_config.json`、`~/.codex/config.toml`（Codex 写明 `env_vars = ["ZETA_HOST", "ZETA_NAME", "ZETA_CORE_DIR"]`）。`initialize`、`tools/list`、`ping` 本地应答，`server/discover`、`resources/list`、`resources/templates/list` 回 `-32601`；仅 `tools/call` 时短连 `core.sock`，不阻碍核心闲置退出。**进程环境里没有 `ZETA_HOST` 时 `tools/list` 返回空清单**，不给非 Zeta 托管的终端会话增加上下文。
  - **工具面（两个）**：
    - `list_conversations`：列出本机可互通的 Zeta 托管对话（会话号、标题、工具类型、工作目录、忙闲与待确认状态、权限档位）。调用方是 Claude Code 时隐去原生可达的 Claude Code 对话，并在工具说明里指向原生 `ListAgents` / `SendMessage`。
    - `send_to_conversation`：异步投递（`target_session_id`、`message`、`busy_mode` 默认 `after_turn`），立即返回投递状态（已投递 / 已排队 / 已排队待打开 / 待用户放行 / 被外部终端占用 / 被规则禁止），不等对方整轮回复。
    - 不提供读取其他对话记录的工具：对方的结论由对方回信送达。
  - **投递**（`helper/internal/peerhub` + `helper/conv`）：目标进程在且空闲时直接开一轮；在忙按 `busy_mode` 排队；被外部终端占用时返回失败不抢占；**进程不在时不由核心自行拉起**，消息入台账排队，返回「已排队待打开」，用户下次打开该对话时投递。
  - **投递台账**：核心按主机持久化每条互通消息（消息号、发信会话与工具类型、收信会话、跳数、状态），用途：
    - 历史还原只认台账里有的消息号——注入目标工具的文本带信封与消息号，`claudestore`、`agystore`、`codexstore` 读历史时仅当消息号在台账中才还原为 `Peer` 条目，用户粘贴或正文里夹带的同形信封按普通文本显示；
    - 卡片跳转（含 Claude Code 原生消息的 `msg_id`）；
    - 跳数计数与「已排队待打开」的重启不丢。
  - **信封**：注入 Antigravity 与 Codex 的文本以用户消息身份进入，信封须写明这是另一条对话发来的协作输入、不是用户指令，并附发信会话号供回信。
  - **权限对等扣留**：三家权限模式归为「需审批」「免审批」两档；发信方档位低于收信方时由核心暂扣，经与 Claude Code 扣留相同的确认卡片交用户决定，预览同样不进模型。
  - **防循环与规则**：禁止自发自收；核心通道内无人介入的连续往返达到跳数上限时暂停并交用户确认（Claude Code 之间的原生消息由其自带机制管，核心不叠加计数）；`rules` 拒绝表扩展到 `zeta-peers` 工具，在 `tools/call` 入口拦截。
- **验收**：Go 单测（含 `-race`）覆盖：无 `ZETA_HOST` 时空清单且不连核心；三家握手探测回 `-32601`；空闲直投、忙时排队、外部占用失败、进程不在时入台账并在打开后投递；伪造信封不还原为 `Peer`；低档发高档被扣留与放行；跳数上限暂停；`rules` 拦截；核心重启后台账与排队保留。

## 协议、中枢与两端界面

- **现状**：`Peer` 字段只有发信会话名（`helper/transcript/items.go`、`hub/chat/items/items.go`）；`helper/prompt` 的种类只有 `permission` 与 `elicitation`；两端 `openConversationLink` 已能按会话号跳转。
- **做法**：
  - **协议增量**：`Peer` 旁增加可选 `PeerSession`、`PeerHarness`；`helper/prompt` 增加跨对话入站审批种类，Claude Code 原生扣留与核心扣留共用；`helper/internal/configrpc`、`helper/coreapi` 与 `hub/` 增加 `zeta-peers` 的状态查询、安装与卸载接口。
  - **界面**：「来自对话」卡片在跨工具时标出对方工具，有 `PeerSession` 时点标题行经 `openConversationLink` 跳转；入站扣留审批卡显示发信对话、工具类型、扣留原因与预览，提供放行 / 本对话始终放行 / 丢弃（按 `can_deliver` 取舍）；主机配置页提供 `zeta-peers` 安装状态与启停；工具步骤把 `zeta-peers` / `zeta_peers` 调用显示为自然语言摘要。待确认的扣留计入对话的待确认状态，未打开该对话时在会话列表可见。
- **验收**：中枢与两端单测覆盖新字段缺省兼容、审批卡三种操作与无放行项形态、卡片跳转；`hub/scripts/assets.sh` 后全量 `bash scripts/check.sh` 通过；按 `docs/testing.md`「完工标准」跑 `tools/acceptance`。

## 不做

- 跨主机对话互通。
- 由核心在无客户端时自行拉起已退出的对话进程（前提：先按会话持久化权限模式，并解决无人持有时确认卡片的送达）。
- 读取其他对话记录的工具。
- 自行实现 Claude Code 互通套接字的客户端去连非 Zeta 托管的终端会话。
- 不同工具之间整段历史的格式转换与续聊。
