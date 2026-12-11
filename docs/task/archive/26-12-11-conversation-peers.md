# 同机对话互通（同工具与跨工具）

目标：同一台主机上由 Zeta 托管的对话能互相发消息，既覆盖同一工具内（Claude Code、Antigravity、Codex 各自之间），也覆盖跨工具。工具原生已有的互通只做 Zeta 层适配（审批、实时展示、卡片跳转），原生缺失与跨工具的部分由 Go 核心统一实现；不修改任何上游 CLI，协议只做加法。

## 进度

- [x] 阶段零：前置实测（隔离 `HOME` 与 `XDG_RUNTIME_DIR` 实测 `claude 2.1.341` `set_peer_delivery`、`peer_message_hold`、`decide_held_peer_message` 完整帧结构；核实 `agy 1.5.28` `agy acp --process-per-session` 按会话锁进程且 `--sandbox` 阻断本机端口，确认 Antigravity ↔ Antigravity 走核心通道）
- [x] 阶段一：Claude Code 原生互通适配（跨会话与子代理交回区分、扣留审批闭环、持久化 `always_deliver` 随重启重发与 `/clear` 失效、实时上屏与台账跳转）
- [x] 阶段二：核心互通通道与 `zeta-peers` MCP（多入口软链与三家安装、空 `ZETA_HOST` 返回空工具表、`list_conversations` + `send_to_conversation` 两工具、待打开持久化队列、防伪造台账、权限对等扣留、跳数上限与 `rules` 拒绝表）
- [x] 阶段三：Antigravity 分流落地、协议增量、中枢与两端界面（`PeerSession` / `PeerHarness`、`KindPeerHold` 审批卡、跨工具来源标签与点击跳转、主机配置页 `zeta-peers` 安装状态与启停、工具步骤自然语言摘要）

## 分流结论

| 场景 | 原生现状 | 落地方式 |
|---|---|---|
| Claude Code ↔ Claude Code（含同机纯终端） | `claude 2.1.341` 在 `-p --input-format stream-json` 下默认开启 `$XDG_RUNTIME_DIR/cc-socks/<pid>.sock` 与 `~/.claude/sessions/<pid>.json`（`peerProtocol: 1`），内置 `ListAgents` / `SendMessage` 与防自动循环。 | 仅在 Zeta 层适配扣留审批、实时展示与台账跳转；`zeta-peers` 默认对 Claude 调用方过滤原生可达的在线 Claude 会话。 |
| Antigravity ↔ Antigravity | Zeta 按会话运行独立 `agy acp --process-per-session` 进程，锁 `presence/<id>.lock` 且依赖进程内订阅表，同时支持 `--sandbox`。 | 保留每会话独立进程与沙箱，统一走核心通道 `zeta-peers`。 |
| Codex ↔ Codex | `codex 0.177.1` 无跨顶层对话的稳定对等消息工具。 | 走核心通道 `zeta-peers`。 |
| 跨工具 | 无原生能力。 | 走核心通道 `zeta-peers`。 |

## 实测与实现要点

- **Claude Code 原生互通**：`helper/claudestore/text.go` 的 `PeerMessage` 仅识别 `origin.from` 以 `uds:` 开头或 `<cross-session-message>` 外壳且无 `handback` 的跨会话消息，排除子代理交回；`helper/occupancy/peer.go` 按 `verifiedPeerPid` + `procStart` 或 `uds:` 套接字反查发信会话号；`helper/conv/peer.go` 在启动、接回与 `/clear` 后发 `set_peer_delivery` 并维护 `peer_message_hold` 审批与 `PeerLedger` 持久化；未入契约的实测细节见 `docs/claude-protocol.md`。
- **核心通道与 `zeta-peers`**：`client/hostlink` 维护 `zeta-peers` 软链，`helper/claudecfg/peermcp.go` 幂等安装到三家用户级配置；`helper/internal/peeruse` 在无 `ZETA_HOST` 时返回空工具清单；`helper/internal/peerhub` 仅暴露 `list_conversations` 与 `send_to_conversation`；目标进程不在时写入 `PeerLedger` 待打开队列返回 `queued_for_open`，用户下次打开对话时自动投递；历史还原以 `PeerLedger` 校验 `<zeta-peer-message msg-id="...">` 防用户粘贴伪造；低档发高档与达到 `MaxPeerAutoHops` 均触发 `KindPeerHold` 审批。
- **协议、中枢与两端**：`transcript.Item` 与 `hub/chat/items` 新增可选 `PeerSession` / `PeerHarness`；`prompt.KindPeerHold` 共用于 Claude 原生与核心扣留；Android（`PeerMcpScreen` / `HostSettingsScreen`）与 Windows（`claudecfg/host.go` / `device.go`）均提供主机级 `zeta-peers` 状态与启停入口。

## 明确不做

- 跨主机对话互通。
- 无客户端持有时由核心自行拉起已退出进程。
- 读取其他对话历史记录的工具。
- 自行实现 Claude Code 私有 `cc-socks` 客户端去连非 Zeta 终端。
- 跨工具整段历史格式转换与续聊。
