# 独立手机工具 MCP（zeta-phone-use）与退役对话级注入

目标：将手机操作能力重构为独立 MCP 服务器 `zeta-phone-use`，作为 Zeta 的可选功能安装到远程主机与手机本体 Debian 上各 Agent 工具（Antigravity、Claude Code、Codex）的原生用户级配置，使 Antigravity 默认按需加载手机工具，同时经 `zeta-helper core` 反向中转服务所有接入 Zeta 的 Agent 工具并保留会话级绑定，整套退役旧的对话级动态注入通道。

> 实施顺序：前置实测已全部完成，按阶段二至阶段五推进。改动 `helper/transcript/present.go`、`helper/agystore/mcpnames.go` 与 `helper/claudecfg/` 时注意与同期任务错开；`Zeta` 为公开仓，文档与提交说明不写私有路径或主机名。

## 进度

- [x] 阶段一：补完三家工具前置实测（`agy` 按需加载与透传、Claude `apply_flag_settings` 规则联动、Codex 真实回合连字符命名）（见「前置实测」）
- [ ] 阶段二：在 `zeta-helper core` 与独立入口落地 `zeta-phone-use` 反向中转与本地缓存（见「核心反向中转与独立 MCP 入口」）
- [ ] 阶段三：补齐固定路径部署与三家工具原生用户级配置安装（见「固定路径部署与三家原生配置安装」）
- [ ] 阶段四：接入 Android 手机工具提供端、会话级关联与无人值守规则拦截（见「手机端提供端、会话绑定与后台运行」）
- [ ] 阶段五：退役旧对话级注入通道，完成卡片兼容、权限页切换与三端同步（见「退役旧通道、兼容展示与三端适配」）

## 前置实测

- **现状与实测结论（已全部完成）**：
  - **Antigravity (`agy` 1.5.25)**：
    - 经 `helper/agybridge/bridge.go`（`mcpServersParam`）通过 ACP `session/new` 传入的 `mcpServers` 会被 `agy` 的 `acp/mcp.FromConfig` 硬编码为 `ForceAllToolsEager = true`，导致全部手机工具被预声明进上下文。
    - 带登录态实测 `agy acp --process-per-session` 加载 `mcp_config.json` 中的假 stdio MCP `zeta-phone-use`：默认走按需加载（模型先 `read_file` 读取 `~/.gemini/antigravity-cli/mcp/<server>/<tool>.json`，再经 `call_mcp_tool` 调用）；在 `initialize` 前发送 `server/discover`（回 `-32601 Method not found` 后正常退回 `initialize` → `notifications/initialized` → `tools/list`）；完整透传父进程 `ZETA_HOST`、`ZETA_NAME`、`ZETA_CORE_DIR`；双会话 `session/prompt` 实测在各自首轮 `prompt` 时独立拉起不同 PID 的 MCP 子进程，且 `tools/call` 的 `_meta` 附带 `antigravity.google/conversation_id`。
    - 用户级 `~/.gemini/config/mcp_config.json` 中的含连字符服务器名在 schema 目录、`call_mcp_tool.ServerName` 与 `settings.json` 权限规则 `mcp(<server>/*)` 中均原样保留连字符；工作区插件下的服务器会被加上 `<plugin>_` 前缀，因此必须安装到用户级 `~/.gemini/config/mcp_config.json`。
  - **Claude Code 2.1.337**：
    - `claude mcp add-json -s user` 同名已存在时直接退出（exit 1：`already exists in user config`），幂等覆盖须先删再加并失败回滚；`claude -p --input-format stream-json` 启动 stdio MCP 时会完整透传父进程的 `ZETA_HOST`、`ZETA_NAME`、`ZETA_CORE_DIR`，并在 `initialize` 前发送 `server/discover`（回 `-32601` 即可）。
    - 真实回合实测 `apply_flag_settings` 对含连字符的 `mcp__zeta-phone-use__*` 生效：`deny` 规则直接将该工具从模型可见工具表隐藏；`allow` 规则免弹 `can_use_tool` 确认直接放行执行；撤掉 `allow` 后正常触发 `control_request.can_use_tool`（`tool_name: "mcp__zeta-phone-use__<tool>"`）。
  - **Codex CLI 0.174.0**：
    - `[mcp_servers.zeta-phone-use]` 未配置 `env_vars` 时会清空自定义环境变量；补上 `env_vars = ["ZETA_HOST", "ZETA_NAME", "ZETA_CORE_DIR"]` 后三项全部透传；`codex app-server` 先发 `server/discover`，并在 `tools/list` 后请求 `resources/list` 与 `resources/templates/list`（均回 `-32601` 即可）。
    - 真实回合实测命名分化：`mcpServerStatus/list`、实时 `mcpToolCall` 事件的 `server` 字段与 rollout 中 `item_completed` 均原样保留连字符 `"zeta-phone-use"`，但 Codex 暴露给模型的函数名（如 `exec` / 直接 `function_call` 中的 `mcp__zeta_phone_use__<tool>`）会把连字符转写为下划线 `"zeta_phone_use"`；此外 `approvalPolicy: "never"` 下未标注免批的 MCP 工具会被拒执行。
- **已锁定的兼容与配置规则**：
  - 三家工具的本地握手均须对 `server/discover`、`resources/list`、`resources/templates/list` 返回 `-32601`。
  - `agy` 安装到用户级 `~/.gemini/config/mcp_config.json`，权限规则直接用 `mcp(zeta-phone-use/*)`；Codex 必须写入 `env_vars = ["ZETA_HOST", "ZETA_NAME", "ZETA_CORE_DIR"]`。
  - `helper/transcript/present.go` 与 `helper/codexstore/transcript.go` 确定同时兼容 `"zeta-phone-use"`、`"zeta_phone_use"` 与旧历史 `"phone"`。
- **验收**：三家 CLI 实测均已取得真实样本，上述配置字段与名称兼容规则已锁定。

## 核心反向中转与独立 MCP 入口

- **现状**：
  - 手机本机 Debian（`client/hostlink/debian.go`）与远程主机（`client/hostlink/serve.go`）均运行同一套 `zeta-helper core`（`helper/core/server.go`），监听 `~/.cache/<ZETA_NAME>/core/core.sock`（测试可用 `ZETA_CORE_DIR` 覆盖），闲置 60 秒后（`len(s.clients) == 0 && h.Idle()`）自动退出；升级或切换挂载时经 `core.handover` 断开全部连接并交班。
  - `helper/main.go` 仅按 `os.Args[1]` 分发子命令（尚无按 `argv[0]` 多入口分发），`helper/corehandlers.go` 尚未挂载独立的 `phone.*` 反向中转处理器；`helper/coreapi` 新增方法须同步更新 `docs/core.md`（受 `TestMethodsMatchTheDocs` 校验）。
  - 手机工具定义与使用说明当前只在 Android 端 `PhoneToolCatalog.kt` 中维护，主机侧没有离线缓存。
- **做法**：
  - **独立 MCP 入口**：在 `helper/main.go` 识别 `filepath.Base(os.Args[0]) == "zeta-phone-use"`（同时保留显式子命令如 `zeta-helper phone-use` 便于调试与单测）。解析核心套接字时按 `ZETA_CORE_DIR` → `ZETA_NAME`（或 `ZETA_HOST` 的 `<name>/` 前缀）→ 自身可执行文件/软链接所在目录推导出的 `<ZETA_NAME>` 依次回退，确保同机并存正式版 `zeta` 与测试版 `zeta-dev` 时各自路由到对应核心。
  - **无阻塞握手与本地缓存**：
    - 在 `zeta-phone-use` 进程本地直接应答 `initialize`、`tools/list`、`ping`，对未实现方法（如已实测三家会发的 `server/discover`、`resources/list`、`resources/templates/list`）统一返回 `-32601 Method not found`（承接原 `helper/bridgekit/mcpsock.go` 拦截逻辑），忽略无 `id` 的 JSON-RPC 通知。
    - 工具清单与 `instructions` 从 `~/.cache/<ZETA_NAME>/core/phone-tools-cache.json` 读取（Android 提供端注册时推送最新快照并原子落盘；首次尚未落盘且核心在线时短超时拉取一次并落盘，均不可用时返回空清单或内置最小兜底并在 `tools/call` 给出明确提示）。手机离线或 `core` 未运行时 `initialize` / `tools/list` 立即返回，不阻塞任何 Agent 启动，也不调用 `core.Connect` 拉起孤立的 `core` 进程。
  - **`core.sock` 反向中转协议（`helper/internal/phonehub`、`helper/corehandlers.go`、`helper/coreapi` 与 `docs/core.md`）**：
    - 手机提供端经既有 `serve` 连接向 `core` 发送 `phone.register`（附带当前工具清单、`instructions` 快照与设备标识）与 `phone.unregister`；多提供端接入策略明确为单活跃提供端（后注册接管），提供端断开（`Gone(c)`）时立即以明确错误结束全部在途 `phone.call`。
    - `zeta-phone-use` 在 `tools/call` 时按需直连 `core.sock`（读掉 `core_hello` 后发 `phone.call`，不长期占着空闲连接阻止 `core` 60 秒闲置退出）；进程退出（`stdin` EOF）时若曾作为外部客户端调用过，发一次短连接 `phone.client_closed` 通知手机端回收外部客户端状态。
    - **`core.handover` 重连边界**：仅在 `phone.call` 发出**之前**（建连或 `core_hello` 握手阶段）遇短暂断连时允许短退避重试一次；一旦 `phone.call` 已发出并在途遇 `core.handover` 或断连，**禁止自动重发**（`tap`、`type_text`、`shell`、`create_scheduled_task` 等操作非幂等），必须向本次 `tools/call` 返回明确错误，仅对后续新调用重新建连。
    - `core` 的 `phone.call` 处理器返回 `core.Later` 异步等待手机端 `phone.reply`，不设短固定超时（兼容 `wait`、`screen_record` 与人工暂停/接管等待），但响应 MCP 客户端断开或 `notifications/cancelled` 取消等待；手机端未注册或 `core` 未运行时，返回清晰的 JSON-RPC / `isError` 文本说明。
    - **核心侧会话解析与无人值守规则拦截**：`phone.call` 携带客户端身份（来自环境变量的 `ZETA_HOST`，无则为进程级外部标识），由 `core` 动态反查当前持有该 `host_key` 的活跃 `Conversation`，补齐 `{conv_key, host_key, session_id, harness}` 及可选的 `conv`（仅当提供端连接同时持有该对话时填充）转发给提供端。同时在 `core` 侧记录该对话最近一次 `conv.send` 下发的 `rules` 拒绝表，在 `phone.call` 入口实时拦截被禁用的手机工具——不做启动期 `tools/list` 过滤（因为 `tools/list` 发生在 `apply_flag_settings` 之前，且 `new_session = false` 会跨普通回合与定时回合复用同一 MCP 进程），从而统一覆盖 Claude Code（自带 `apply_flag_settings` 隐藏）、`agy`（含 `allow_all` / `auto`）与 Codex（含 `full-auto` / `danger-full-access`）。
    - **主机级手机事件推送（替代 `c.holders` 广播）**：修改 `helper/conv/events.go`（`replyStarted`）与 `helper/conv/input.go`（`cancelPhone`），不再依赖 `options.Phone` 与 `c.holders` 过滤，而是经 `phonehub` 将主机级事件 `phone.reply_started` / `phone.cancel` 直接推给已注册的手机提供端连接（附带 `{conv_key, host_key, session_id, harness}` 与可选 `conv`），确保 Windows/iOS 端在远程主机发起的对话（Android 未 `conv.open` 持有）同样能正确推进控件编号与取消等待。
- **验收**：Go 单测（含 `-race`）覆盖离线/无 `core` 本地缓存应答、`server/discover` 与 `resources/list` 返回 `-32601`、`phone.register` → `phone.call` → `phone.reply` 往返、提供端断连即时失败、建连期 `core.handover` 重连与在途断连不重发、`core` 闲置退出不被空闲 MCP 阻断、`ZETA_HOST` 跨新会话/`/clear`/接管解析、`core` 侧无人值守规则按回合动态拦截、跨端非持有对话的 `phone.reply_started` / `phone.cancel` 投递，以及 `TestMethodsMatchTheDocs`。

## 固定路径部署与三家原生配置安装

- **现状**：
  - `client/hostlink/program.go`（`installScript`）部署 `zeta-helper` 时已原子维护不含版本哈希的软链接 `~/.cache/<ZETA_NAME>/bin/zeta-helper -> zeta-helper-<version>`（格式由 `client/hostlink/testdata/install-command.txt` 固定），但尚无 `zeta-phone-use` 软链接；且 `Ensure` 在目标版本二进制已存在时会跳过 `installScript`。
  - `helper/claudecfg` 已封装三家工具的用户级 MCP 读写：`agymcp.go` 直接原子读写 `~/.gemini/config/mcp_config.json`，`codexmcp.go` 直接原子读写 `~/.codex/config.toml`（`addCodexMcpJSON` 可直接序列化字符串切片，只需写入 `env_vars`），`mcp.go` 则经 `claude mcp add-json -s user <name> -` / `claude mcp remove` 修改 `~/.claude.json`；现有 `AddStdioServer` 在同名已存在时直接报 `cfgMcpExists`，某台主机未装 `claude` CLI 时调用会失败。
- **做法**：
  - **固定路径软链接**：在 `client/hostlink/program.go` 的 `installScript` 中为 `ZetaHelper` 同步原子维护第二条软链接 `~/.cache/<ZETA_NAME>/bin/zeta-phone-use -> zeta-helper-<version>`（同步更新 `client/hostlink/testdata/install-command.txt` 与对应单测）；手机本体 Debian 经 `local.ensure_helper`（`LocalHelper`）走同一套 `hostlink.Program.Ensure`，自动获得一致路径。主机侧安装 RPC 执行时也先防御性原子确保 `zeta-phone-use -> <当前 zeta-helper 可执行文件>` 软链接存在，兼容已部署旧二进制或手工放置环境。
  - **配置安装逻辑收口在 Go 层**：
    - 在 `helper/claudecfg` 与 `helper/internal/configrpc` 新增主机级手机 MCP 管理接口（查询各工具安装状态、按所选或全部已安装工具幂等安装、卸载），并在 `helper/coreapi`、`docs/core.md` 与 `hub/` 暴露强类型调用。
    - 写入配置的 `command` 一律展开为绝对路径（`<home>/.cache/<ZETA_NAME>/bin/zeta-phone-use`，不写字面量 `~`）：
      - **Antigravity**：原子写入 `~/.gemini/config/mcp_config.json`（不含 `type` 字段）。
      - **Claude Code**：沿用 `claudeSetMcpToken` 的先删再加并在重加失败时回滚原配置的模式，经 `claude mcp` 幂等覆盖 `~/.claude.json` 用户级条目；未安装 `claude` 时按跳过处理并回报分工具状态，不阻断其他工具。
      - **Codex**：原子写入 `~/.codex/config.toml` 的 `[mcp_servers.zeta-phone-use]`，并写入 `env_vars = ["ZETA_HOST", "ZETA_NAME", "ZETA_CORE_DIR"]`。
    - 说明配置健康检查口径：`claudecfg.McpStatus` 与 `claudecfg.McpTools` 探测的是本地 stdio 进程存活与缓存工具清单（因本地缓存即时应答，不会阻塞）；手机提供端是否在线以 `core` 注册态为准。
    - 同步考虑历史权限规则提示或一次性迁移引导（用户已在 `settings.json` 配过 `mcp__phone*` / `mcp(phone/*)` 的场景）。
- **验收**：`client/hostlink`、`helper/claudecfg` 与 `helper/internal/configrpc` 单测覆盖原子双软链接与安装 RPC 防御性补链、三家工具幂等安装/重复安装/卸载、缺失某家 CLI 时的部分成功汇报，以及 Codex `env_vars` 读写保留原文件其他键不损坏。

## 手机端提供端、会话绑定与后台运行

- **现状**：
  - 手机端现有两套独立通道：对话内经 `core/hub/HubPhoneBridge.kt` 处理 `conv.mcp` / `conv.reply` / `conv.phone_cancel`，通过 `core/PhoneHost.kt` 的 `phones` 绑定会话级 `PhoneTools`（含 `unattended`、`AgentDisplaySlot` 后台屏与 `ConversationFocus`）；外部客户端经 root 抽象套接字 `phone/PhoneBridge.kt`（`@<package>.phone` + `PhoneBridgeReceiver` 唤醒广播 + `helper/internal/phonemcp/phonemcp.go`）接入 `PhoneHost.bridgeFoci`（`BridgeFocus` 外部胶囊），且 `PhoneHost.openBridged` 当前将外部客户端的 `backend` 硬编码为 `Backends.LOCAL`。
  - `hub/chat.go` 的 `chatConn` 按需懒连接，且 `hub/away.go`（`closeIdleConnsIfAway`）在 Android 退到后台时会主动关掉没有活跃对话或核心 RPC 的 `chatConn`。
  - `phone/PhoneTools.kt` 目前只在 `initialize` 中触发 `AccessibilityGuard.checkSoon`；`phone/tools/ScheduleTools.kt` 依赖 `Harnesses.ALL` 动态生成 `harness` 与 `permission_mode` 说明。
- **做法**：
  - **提供端注册与连接保活边界**：
    - 在 `hub/chat.go`（`runConnected`）与 `hub/events.go` 中，当 Android 端启用手机工具（`settings.phoneTools`）并连上某台主机的 `core` 时自动发送 `phone.register`（携带 `PhoneToolCatalog.definitions` 与 `INSTRUCTIONS`，在 `Harnesses` 就绪后推送并在工具定义变化时更新），开关关闭时发 `phone.unregister`。
    - 明确区分两类场景的连接生命周期：Zeta 内对话（含定时任务与通知触发后台运行）已有活跃对话保活 `chatConn`；针对远程主机或本机 Debian 上「无 Zeta 对话打开的独立终端 Agent」，评估并在 `hub/away.go` 落地按主机可选的「保持手机工具在线」保活策略（或明确仅在 Zeta 与该主机保持连接期间提供服务）。
    - 明确既有 root 入口 `PhoneBridge`（`@<package>.phone`、`PhoneBridgeReceiver` 与 `helper/internal/phonemcp`）的定位：手机本机 Debian 若 Zeta 已被系统冻结或杀死，`core.sock` 无在线提供端，评估保留该 root 入口作为本机冷唤醒退路或按统一方案收敛。
  - **复用 `PhoneHost` 统一路由（而非仅 `PhoneBridge`）**：
    - `helper/host/daemon.go` 与 `helper/host/client.go` 已为 `claude`、`agybridge`、`codexbridge` 注入 `ZETA_HOST=<name>/<host_key>` 与 `ZETA_NAME=<name>`（且退出时按 `signalMarked` 清理带同一 `ZETA_HOST` 的子进程，可顺带回收孤儿 `zeta-phone-use`）；`core` 按 `host_key` 动态定位对话，支持尚未拿到 `session_id` 的新对话、`/clear` 换号与 `core.handover` 进程接管。
    - `core/hub/HubPhoneBridge.kt` 收到主机级 `phone.call` 后：
      - 若命中 Android 当前已打开或跟踪的 Zeta 对话（`resolveConversation`）→ 路由到 `conv.phoneSession`，完整保留 `conv.unattended`、`report_scheduled_run`、对话顶部后台屏跟随、`ConversationFocus`、`onReply`、`cancelWaiting`、`conv_rekey`、`onTurnEnded`、`detach` 与 `call.backend`/`call.harness`。
      - 若未命中 Android 本地对话（包括独立终端 Agent，以及 Windows/iOS 端在远程主机发起、Android 未持有的对话）→ 统一路由到 `PhoneHost.openBridged`（不再落入无胶囊的 `resolvePhoneFallback` / `PhoneHost.phones`），按 `(backend, externalKey)` 隔离并传入真实 `backend`（修正 `Backends.LOCAL` 硬编码，使远程终端调用 `create_scheduled_task` 正确落到对应远程主机），呈现 `BridgeFocus` 外部胶囊；同时把 `phone.reply_started` / `phone.cancel` 路由到这两类 `PhoneSession`，收到 `phone.client_closed` 时触发 `onBridgeClosed`。
    - 在 `phone/PhoneTools.kt` 的首次屏幕类 `tools/call` 补上 `AccessibilityGuard.checkSoon` 调用，避免 `initialize` 走本地缓存后漏检无障碍服务。
    - `PhoneTools.SERVER` 切换为 `"zeta-phone-use"`，使 `ScheduleTools.unattendedRules` 与 `ScheduleTools.refusal` 自动对齐新服务器名。
- **验收**：Android 单元测试（`HubPhoneBridgeTest`、`BackgroundRunEventDrivenTest`、`PhoneHost` 与 `ScheduleTools` 测试）与中枢集成测试覆盖：新对话/已有对话/定时任务 `report_scheduled_run` 绑定与管理类定时工具双层拦截、跨端未持有对话与远程终端外部客户端胶囊及正确 `backend` 归属、对话停止/插话 `phone.cancel` 与 `phone.reply_started` 控件编号切换、以及首次 `tools/call` 触发无障碍检查。

## 退役旧通道、兼容展示与三端适配

- **现状**：
  - 旧对话级动态注入链路横跨 `helper/harnessdef/harnessdef.go`（`Launch.Phone`/`MCPConfig`、`--mcp-config`、`--phone-mcp`）、`helper/bridgekit/options.go` 与 `mcpsock.go`（`RunMCPSock`/`MCPRelay`/`ExtractDeniedPhoneTools`）、`helper/main.go`（`mcp-sock`）、`helper/agybridge/`（`MCPRelay`、`mcpServersParam`）、`helper/codexbridge/`（`MCPRelay`、`-c mcp_servers.phone.*`、`extractDeniedNonPhoneTools`）、`helper/conv/`（`Options.MCPConfig`/`Phone`、`pendingMCP`、`conv.mcp`/`conv.mcp_reply`）、`helper/coreapi/conv.go`、`hub/chat/phone.go`、`hub/events.go`、`hub/open.go`、`hub/remote.go`、`hub/mobile/phone.go`、`hub/androidbridge/bridge.go` 以及 Android `PhoneTools.MCP_CONFIG`、`core/hub/HubPhoneBridge.kt`、`core/hub/HubConversationOps.kt`、`core/HubHost.kt`、`HubProcessWire.kt`。
  - 展示与规范化仅识别 `"phone"`：`helper/transcript/present.go`（`PhoneToolSuffix`、`presentCallMcpTool` 与 `lean_steps` 用的 `hasDetailFor`）、`helper/agystore/mcpnames.go`（`phoneServer`）、`helper/agystore/transcript.go`（`phone:` 前缀）、`helper/codexstore/transcript.go`、`helper/conv/mcp.go`（`parseMCPStatus` 仅在 `transport == "sdk" && name == "phone"` 时显示 `mcpRowPhone`）以及 `helper/testdata/unattended-rules.json`。
  - 权限页 `app/.../ui/setup/ToolPermissionsScreen.kt` 同时渲染 `PhoneToolsGroup`（`view.Focus`）与 `McpServersGroup`（`view.Servers`）；此前 `phone` 经 `--mcp-config` 注入不在配置文件中，迁入用户级配置文件后 `helper/claudecfg/permview.go` 的 `view.Servers` 也会包含 `zeta-phone-use`。Windows（`windows/`）与 iOS（`ios/`）无独立 `PhoneToolsGroup`，直接通过 `hub/` 消费 MCP 列表、权限页 `view.Servers`、对话 MCP 面板与工具卡片。
- **做法**：
  - **整套退役旧注入通道**：删除上述 `--phone-mcp`、`mcp-sock`、`MCPRelay`、ACP `session/new` `mcpServers` 注入（保持空数组 `[]any{}`）、Codex `-c mcp_servers.phone.*`、Claude `--mcp-config`、`PhoneTools.MCP_CONFIG` 与 `conv.mcp` / `conv.mcp_reply`；清理 `helper/codexbridge/bridge.go` 中 `extractDeniedNonPhoneTools` 对 `mcp__phone__` 的旧特判；按 `docs/core.md` 协议兼容性要求评估保留忽略旧字段或递增 `serveProtocol`，同步更新 `helper/testdata/unattended-rules.json`、`helper/tests/contract/unattended/unattended_test.go`、`helper/tests/contract/fakeclaude/fakeclaude_test.go` 与 `docs/core.md`。
  - **新旧工具名兼容展示与日志规范化**：
    - `helper/transcript/present.go`：`PhoneToolSuffix`、`presentCallMcpTool` 与 `hasDetailFor` 同时识别 `"zeta-phone-use"`、Codex 函数名转写后的 `"zeta_phone_use"` 与旧历史 `"phone"`，确保完整视图与 `lean_steps` 摘要视图一致。
    - `helper/agystore/mcpnames.go` 与 `transcript.go`：内置服务器名同时保留 `"zeta-phone-use"` 与 `"phone"`（即使已卸载配置，历史日志仍能正确切分），并兼容 `zeta-phone-use:` 与 `phone:` 前缀；`helper/codexstore/transcript.go` 同步兼容 `mcp__zeta_phone_use__` 与 `server: "zeta-phone-use"` 回读。
    - `helper/conv/mcp.go`：`parseMCPStatus` 对用户级 `stdio` 形态的 `zeta-phone-use` 提供清晰的手机工具说明并保留原生启停/重连操作（不再归入 `Builtin` 的 `sdk` 组），同步更新 `helper/conv/mcp_test.go`、Windows `mcp_test.go` 与 Android `McpPanelStateTest.kt`。
  - **权限页与三端同步**：
    - Android 权限页随 `PhoneTools.SERVER = "zeta-phone-use"` 切换到新服务器名，并从 `McpServersGroup` 中过滤掉 `PhoneTools.SERVER` 避免与 `PhoneToolsGroup` 重复展示；在主机配置 / 手机操作页提供按主机（含本机 Debian）安装、卸载与查看 `zeta-phone-use` 状态的可选功能入口。
    - Windows 与 iOS 同步 `hub/` / `hub/mobile/` 协议接口，权限页经 `view.Servers` 自然展示 `zeta-phone-use` 并可经 `McpTools` 离线读取缓存工具清单；更新相关 MCP 面板与工具卡片测试，同步维护 `ios/` 代码并通过 SwiftLint `--strict`。
- **验收**：全仓无旧 `--phone-mcp` / `mcp-sock` / `conv.mcp` 残留引用；新旧历史记录（`zeta-phone-use` 与 `phone`）在实时流、重读历史与 `lean_steps` 下均正确呈现手机工具图标与参数；Android 权限页不重复展示 `zeta-phone-use`；三端与核心测试（含 `bash scripts/check.sh` 与相关设备回归）全部通过。
