# 多代理协调研究：主会话互通与跨工具委派

目标是让用户留在任一主会话里，既能请另一个已有会话提供信息，也能指定另一种工具新开子会话做事，随时追问、停止并收回结果。优先验证同一台主机上的 Claude Code、Codex 和 Antigravity CLI。

两种操作的区别在于谁负责任务。比如 Claude Code 问正在改接口的 Codex「字段定了吗」，对方可以回复，双方仍各自工作。若 Claude Code 要求「让 Codex 独立审查这份改动」，用户应能从 Claude Code 看见这次审查、取消它、收到结论，再让同一个 Codex 追查一处疑点。取消审查不能打断原来改接口的会话。

## 进度

- [x] 核对官方能力、社区实现、当前命令行接口和 Zeta 现状（见「可复用的能力」）
- [ ] 验证独立主会话的发现、双向回复和忙闲通知（见「主会话互通」）
- [ ] 对照官方实现，验证 Claude Code 与 Codex 双向委派（见「跨工具委派」）
- [ ] 补齐 Antigravity 双向委派，验证异常恢复和两端接续（见「六个方向的验收」）

## 可复用的能力

### 官方实现优先

| 工具 | 已有会话之间 | 委派与宿主控制 |
|---|---|---|
| Claude Code | [跨会话消息](https://code.claude.com/docs/en/cross-session-messaging)用 `ListAgents` 发现目标，`SendMessage` 投递。忙时在工具调用之间接收，空闲时启动新一轮。接收方可放行、扣留或拒收。同机可用 `notify_when_idle` 订阅一次空闲或退出通知。跨机另有 Remote Control 条件。 | [子代理](https://code.claude.com/docs/en/sub-agents)在同一会话内分工。[Agent Teams](https://code.claude.com/docs/en/agent-teams)支持队友互发消息和共享任务表，仍属实验功能。[流式输入](https://code.claude.com/docs/en/agent-sdk/streaming-vs-single-mode)适合宿主管理多轮交互与打断。 |
| Codex | [官方工具定义](https://github.com/openai/codex/blob/b067617d5e9c199c92c0cea85f5bad2bba3dd83c/codex-rs/core/src/tools/handlers/multi_agents_spec.rs#L224-L353)中，`list_agents` 只列当前根线程树，`send_message` 不启动新一轮，`followup_task` 可唤醒空闲的非根代理。两个独立主会话仍走 Zeta。 | [原生子代理](https://learn.chatgpt.com/docs/agent-configuration/subagents)支持跟进和汇总。[App Server](https://learn.chatgpt.com/docs/app-server)可用 `thread/start` 或 `thread/resume` 选定线程，用 `turn/start` 开始一轮、`turn/steer` 追加指令、`turn/interrupt` 请求中断，等 `turn/completed` 的状态判定结果。接口仍标为实验性。 |
| Antigravity CLI | [官方子代理说明](https://antigravity.google/docs/subagents/?app=cli)允许按已知会话号向父、子和同级代理发消息，空闲子代理可被唤醒。`/swarm` 的成员共享留言板。跨独立进程的顶层会话能否互发仍待验证。 | [官方 ACP 服务](https://antigravity.google/docs/ide/extensions/acp/)支持标准输入输出、工具事件和权限请求。沿用 `agy acp --process-per-session`，用 [ACP 轮次协议](https://agentclientprotocol.com/protocol/v1/prompt-turn)跟踪 `session/prompt`、`session/update` 和 `session/cancel`，按请求应答判定这一轮的停止原因。 |

**最接近目标的官方成品是 [OpenAI 的 Claude Code 插件](https://github.com/openai/codex-plugin-cc)。** 它通过本机 Codex App Server 工作。`/codex:rescue` 经专用子代理委派，可新建、续接、等待或转后台，再用 `status`、`result`、`cancel` 管理。只读审查可用 `/codex:review`。另一个命令 `/codex:transfer` 导入历史后换工具续聊，适合交接，不能替代结果回传。

反向优先验证 [`claude mcp serve`](https://code.claude.com/docs/en/mcp#use-claude-code-as-an-mcp-server) 的 `Agent`。只向调用方开放本次实验需要的工具，避免把整个工具集授给父会话。OpenAI 已[移除 `codex mcp-server`](https://learn.chatgpt.com/docs/mcp-server)，Codex 仍可调用外部模型上下文协议（MCP）服务，包括 Zeta 的 `zeta-peers`。

### 现场核对与证据边界

用临时 `HOME` 隔离用户配置，以下只核对接口，未向真实会话发消息，也未运行跨工具模型任务。

- Claude Code 2.1.346 的 MCP `initialize` 和 `tools/list` 返回了 `Agent`、`ListAgents`、`SendMessage` 和 `TaskStop`。`Agent` 必填 `description` 与 `prompt`，未列出 `run_in_background`。需实测能否拿到可追问的标识、转交审批和独立取消。
- Codex 0.177.4 的 `codex app-server generate-json-schema` 中，`CollabAgentTool` 包含 `listAgents`、`sendMessage` 等事件取值。公开的 `ClientRequest` 中未见对应的跨主会话发信方法。`turn/steer` 必须指定 `expectedTurnId`，可防止追问误入下一轮。
- Antigravity 1.5.30 的 ACP `initialize` 返回协议版本 1，声明 `list`、`load`、`resume`、`fork` 和 `close` 等会话能力。列出或恢复会话不能证明可以向另一个独立进程投递。已有[同机互通实测](archive/26-12-11-conversation-peers.md)记录了会话锁与进程内订阅的限制。

### 社区做法与适用范围

| 参考 | 值得借用 | 在 Zeta 中的取舍 |
|---|---|---|
| [OpenClaw ACP](https://docs.openclaw.ai/tools/acp-agents/delivery) | 区分用户直接对话与父会话发起的后台任务。后者在独立会话执行，结果发回父会话。后端支持恢复时可串起追问。 | 优先参考它处理任务归属与结果投递的方式。复用已有三种桥接，保留各工具独有的交互能力。 |
| [PAL clink](https://github.com/BeehiveInnovations/pal-mcp-server/blob/main/docs/tools/clink.md) | 让模型按工具、角色和任务调用另一个命令行程序，只收最终报告。 | 适合对照短任务的上下文开销。部分预设放宽审批或沙箱，不能照搬。其 Gemini CLI 示例也不能证明 Antigravity 可用。 |
| [MCP Agent Mail](https://github.com/Dicklesworthstone/mcp_agent_mail) | 按项目和主题串起往返消息，区分收件与确认，用可过期的文件预约提示编辑冲突。 | 对照多会话下的回复关联。预约只表达意图，并行写入仍需隔离工作目录。 |

标准协议也各有用途。[MCP Tasks](https://modelcontextprotocol.io/specification/2025-11-25/basic/utilities/tasks) 在该版规范中为实验功能，须先核对三家客户端的能力协商。[A2A](https://a2a-protocol.org/latest/topics/key-concepts/) 区分消息、任务与产物，适合以后对接独立远程服务。同机验证无需先部署新的服务。

## 主会话互通

**现状。** [工具定义](../../helper/internal/peerhub/catalog.go)只开放 `list_conversations` 和 `send_to_conversation`。[路由](../../helper/internal/peerhub/hub.go)从托管进程识别发送者，对 Claude Code 调用方默认隐藏原生可达的 Claude Code 会话。[投递逻辑](../../helper/conv/peer.go)区分已投递、排队、待打开、待审批、被其他进程占用。目标进程不在且没有客户端持有时等用户打开。跨会话的自动触发超过 8 跳，或普通权限发往自动批准会话且未获放行时，需等待审批。

**做法。** 给三家工具各开两个隔离会话。先在原生工具里用已知目标号验证收发，再试自动发现，分别记录能否回复、能否订阅空闲、收件方是否需要确认。特别验证两个独立 `agy acp` 进程，以及没有共同父线程的两个 Codex 会话。原生路径可用时只走一次，明确拒收或审批中不得换路重发。跨工具沿用 `zeta-peers`，按消息号关联回复。源会话收到空闲通知时，只能判断对方已空闲或退出，不能推断委派成功。

**验收。** 同工具三组、跨工具三组均要双向验证。用不同标记区分同时发出的两个问题，倒序回复也能对应原问题。覆盖忙时排队、离线重开、拒绝、过期、终端占用和自发循环。每条消息只出现一次，主会话之间不因互发消息获得互相停止或读取整段历史的能力。

## 跨工具委派

**现状。** [会话管理](../../helper/conv/manager.go)将打开和关闭关联到客户端，[执行树](../../helper/sessionproto/agent_tree.go)已有节点、活动、消息与失败摘要。向离线会话排队不会产生独立执行者。[消息台账](../../helper/conv/peerledger.go)的 `persist` 忽略写入错误，`DrainPending` 在投递前取出并清空队列。直接用它保存唯一一份子任务结果，写入失败或进程中断时可能丢失结果。

**先做对照。** 在同一份只读样例中预埋一处可核实的缺陷，让父会话要求子代理给出文件、行号、理由，再追问一个边界条件。分别试 Claude Code → Codex 官方插件、Codex → Claude Code 的 MCP `Agent`，与 Zeta 现有桥接驱动的独立会话对照。记录是否能定位到这次任务、审批由谁回答、取消是否生效、能否续问、结果是否自动返回、人工操作次数与两边用量。能满足这些条件的官方路径优先复用，按方向单独决定。

### Zeta 如何补齐官方路径的缺口

1. 父会话通过 MCP 指定目标工具、任务、工作目录和允许使用的材料。Go 核心从托管身份确定父会话，先保存任务号及请求去重标识，再开独立子会话。只传任务所需上下文。先验证单层只读委派，权限不同取更严格的一侧，无法落实时拒绝启动。子会话的确认请求交给用户，父模型不能替用户批准。
2. 复用 [Claude Code 流式协议](../claude-protocol.md)、[Codex 桥接](../../helper/codexbridge/bridge.go)和 [Antigravity 桥接](../../helper/agybridge/turns.go)。由核心持有任务，启动后立即返回任务号。按主机、工具、会话号和本次轮次关联事件。主会话可查进度、追问、请求取消。完成后追问沿用子会话，另记新一轮，避免按仓库选错最近一次任务。
3. 分开记录执行结果与投递结果。以对应轮次的结束事件确认完成、失败或取消。任务完成后先可靠保存摘要、证据位置和待投递记录，再通知父会话。父会话忙时排队，离线时等重开。重试沿用同一结果标识，收件方去重。状态不明时先核对原会话，避免重复执行。由 Go 中枢把父子关系投影到现有执行树，Android 与 Windows 均可查看。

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

现有互通回归可先运行 `go test -short -count=1 -run 'Peer|TestListConversations|TestSendAndRulesDeny|TestToolDefinitionsExposeOnlyTwoTools' ./helper/internal/peerhub ./helper/conv`。它只覆盖已有消息能力。六个方向的委派仍需逐一实测后再决定产品范围。
