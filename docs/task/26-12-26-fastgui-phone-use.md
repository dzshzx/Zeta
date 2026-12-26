# 视觉小模型高速手机操作（FastGUI）接入 `zeta-phone-use`

目标：将仓内独立视觉执行引擎 `hub/fastgui/` 下沉至 `helper/fastgui/` 并接入远端主机 `zeta-helper core` 的 `zeta-phone-use` 主链路，把高频「看屏→决策→操作」内环从重型主代理上下文与慢推理中剥离出来，由用户自配的 OpenAI-compatible 视觉模型消化多步长程真机操作，同时保留原子工具直调、过程可见性、双向请求级取消与长程抗遗忘收尾。

## 第一性原理与明确不做

- **真实瓶颈与拓扑**：Android 端 `run_steps`、`fast_vision` + 粘性视觉、`image_px`、特权注入与无动画虚拟屏已落地（单次视觉抓屏 ~100–180ms，Wi-Fi/局域网单张 1056px JPEG 跨机传输 ~10–30ms）；当前主瓶颈在重型主代理背负长上下文与 36 工具 schema（约 30.5 KB）的慢推理往返（4–15s/轮）。Zeta 手机端/桌面端内置对话以及外部 MCP 客户端底层均汇流至远端主机 `zeta-helper core -> zeta-phone-use`，因此把执行环托管在主机 `core` 可一套路径统一覆盖全部入口。
- **首版明确不做（防过度设计）**：
  - 不做 `core` 内持久化可续跑的 `fastgui` 消息栈（`task_id` / `resume` 插话续跑）：手机当前画面本身是活状态，无状态交还 + 已核实文字证据即可覆盖登录/授权后继续执行，避免状态机与画面漂移。
  - 不做异步三件套轮询（`start_gui_task` / `poll_gui_task` / `cancel_gui_task`）：轮询会迫使主大模型多烧慢推理轮次，直接违背提速初衷；改用同步调用 + MCP `notifications/progress` 续活 + Codex 宽松 `tool_timeout_sec`。
  - 不做日耗上限 / Token 预算 / 硬耗时费控：避免人为阉割长程真实任务，仅保留 `MaxTurns` 防死循环熔断丝与分级 `LoopGuard`。
  - 不做 `tool_profile` 抽象枚举：直接复用 `FilterTools` 既有能力，暴露正交参数 `extra_tools` + `allow_all_tools`。
  - 不做手机本机 `phone-mcp` 独立直连模式：`phone-mcp` 仅服务端侧无 SSH 仪器测试与离线压测，日常全部走跨机 `zeta-phone-use`；`helper/fastgui` 仍保持独立纯 Go 包与 `JSONRPCMCPClient` 供离线脚本按需复用。
  - 不把 `fastgui` 变成单步原子工具的强制入口：`shell`、`device_info`、`app_tools`、`open_app(uri)` 等一步直出工具由主代理直调更快更准，也保留主代理精准兜底能力。

## 未决策项（开工前拍板）

1. **首版交付切片**：先交后端（`helper/fastgui` + `phonehub`/`phoneuse` + `cancelRequest` + Codex 超时）并跑通长程真机基准验证，再补双端设置 UI；还是同批一次性带齐 Windows / Android 双端主机设置 UI？
2. **思考参数可选位**：配置中是先完全留空（不发送 `reasoning_effort` / `enable_thinking`，全跟端点默认），还是预留一个默认空、按需填写的可选透传位（如 `reasoning_effort` 或通用 `extra_body`）？
3. **`extra_tools` 默认策略**：保持「默认 13 个纯 GUI 工具 + 主代理调 `run_gui_task` 时按需传 `extra_tools` / `allow_all_tools`」，还是希望设置里支持配置一组常驻默认附带工具（如 `clipboard` / `app_tools`）？
4. **蜂窝弱网跨机图传取舍**：主机 `core` 托管在 Wi-Fi/局域网下图片传输耗时占比 <2%，但纯蜂窝弱网多一跳 SSH 上行延迟会更明显；确认首版统一走主机托管（弱网时可调低 `image_max_edge` 缓解）？
5. **协议号统筹**：按 `docs/core.md` 同一发版只递增一次 `helper/core.Protocol`；若 `v0.11.0` 尚未打 tag 发布，本次 `CoreSettings` 新字段、`system.test_fastgui` 与 `phone.cancel` 可选 `req_id` 可并入 `Protocol = 10`，已发版则升 `Protocol = 11`。

## 进度

- [ ] 下沉 `hub/fastgui` 至 `helper/fastgui` 并补齐长程无工具合成兜底、分级 `LoopGuard`、`show_to_user` 早停与 `release_gui` 可选控制（见「引擎下沉与长程可靠性增强」）
- [ ] 接入主机级 `FastGUI` 配置、独立 `0o600` 密钥隔离、托管 runner 生命周期与 `system.test_fastgui` 试连 RPC（见「主机配置、密钥隔离与热更新生命周期」）
- [ ] 打通 `phonehub` 托管执行、同槽位互斥、`phoneuse` 读取侧动态合成、`notifications/progress` 进度透传、Codex 超时配置与卡片呈现（见「`phonehub` 与 `zeta-phone-use` 接入及可观测性」）
- [ ] 补齐 `phone.cancel` 携带可选 `req_id` → Android `HubPhoneBridge` 请求级 `cancelRequest` 双向取消穿透（见「跨端请求级取消穿透」）
- [ ] 落地中枢单通道只读投影、Windows 与 Android 主机设置入口，并完成长程真机端到端验收（见「跨端主机设置与端到端验收」）

## 引擎下沉与长程可靠性增强

- **现状**：
  - `hub/fastgui/` 已实现纯 Go 标准库视觉执行循环、高水位图片/思考裁剪（`prune.go`）、死循环检测（`guard.go`）、13 工具精简集与 `FilterTools`（`mcp.go`）及 `JSONRPCMCPClient`（`mcp_rpc.go`），且 HTTP 传输层已复用 `helper/openaiclient/`；全仓当前 0 处业务代码导入 `hub/fastgui/`。
  - `scripts/check.sh` 严格禁止 `helper/` 导入 `hub/`。
  - `hub/fastgui/executor.go` 存在三处长程真机缺口：①命中 `MaxTurns` 时仅在末轮恰好调用 `release_gui` 才触发无工具合成回合（`SynthesisPrompt`），翻页至满轮直接丢失前序逐屏核实数据；②`LoopGuard` 仅注入文本提醒，黑屏/ANR 死屏场景仍会盲跑完 45 轮；③遇 `show_to_user` 不早停，且无 `SkipReleaseOnSuccess` 供主代理正常结束后无缝接手。
  - 起点：`hub/fastgui/`、`helper/openaiclient/`、`scripts/check.sh`。
- **做法**：
  - **直接迁移**：将 `hub/fastgui/` 整体迁至 `helper/fastgui/`（全仓无业务调用方，不留薄别名空壳），保持零第三方依赖与 `helper/openaiclient` 复用。
  - **统一无工具合成兜底**：修改 `Executor.Run` 收尾路径——只要因 `MaxTurns` 或 `blocked` 非正常结束且 `ctx.Err() == nil`，在释放控制权后一律补跑 1 轮纯文本无工具合成回合（`ToolChoice: "none"`），汇总历史各轮已核实的文字证据与当前页面摘要，防止长程翻页功亏一篑。
  - **分级 `LoopGuard`**：保留软异常（重复动作、震荡、wait 空转）仅注入提示引导换路；对硬不可恢复异常（黑屏/防截屏或 ANR 弹窗在首次告警提醒后仍连续无进展）主动早停返回 `status: "blocked"`，交回主代理/用户接管。
  - **`show_to_user` 早停与 `release_gui` 控权**：
    - 当小模型成功调用 `show_to_user`（登录、密码、支付、验证码等需用户介入）时，立刻早停循环、调用 `release_gui(close_background: false)` 隐藏胶囊但不关停主屏应用，并返回 `status: "needs_user"`；
    - 新增配置项 `SkipReleaseOnSuccess bool`（对应调用参数 `release_gui: false`）：仅在任务正常完成且未触发 `show_to_user` 时跳过末尾 `release_gui`；若因取消、致命错误、`MaxTurns`、`blocked` 或 `needs_user` 退出，仍强制兜底 `release_gui(close_background: false)` 防止孤儿胶囊常驻。
  - **结构化回交契约**：`RunResult` 增加清晰终态分类 `Status`（`completed | needs_user | blocked | max_turns | cancelled | error`）、`LastObservation`（非完成态下的末屏简短文字线索）及脱敏告警/错误摘要；不做整轮自动重试；`MaxTurns` 定位为防死循环熔断丝（默认 `45`，允许配置或单次入参覆写）。
- **验收**：`go test -race ./helper/fastgui/...` 全绿，覆盖 `MaxTurns` 未调 `release_gui` 仍触发无工具合成、黑屏/ANR 分级早停、`show_to_user` 早停与 `needs_user` 状态、`SkipReleaseOnSuccess` 仅正常完成生效、取消/错误必走 `defer` 释放、`FilterTools` 扩展组合与防递归排除，以及 `scripts/check.sh` 依赖方向门禁通过。

## 主机配置、密钥隔离与热更新生命周期

- **现状**：
  - `docs/task/26-12-25-thinking-translation.md` 已确立单主机 OpenAI-compatible 模型配置的标准范式：`helper/sessionproto/settings.go` 的值类型 `CoreSettings` + 只写 `CoreSettingsPatch`、`helper/internal/sysops/settings.go` 独立 `0o600` 密钥文件与 `fsutil.ReadRegularFileLimit` 64 KiB 上限、`openaiclient.SameOrigin` 换源禁沿用旧密钥、「先密钥后配置」双写与回滚，以及 `helper/corehandlers.go` 的 `m.HandleAsync` + `core.ContextHandler` + `core.Drainer`。
  - 思维链翻译偏向纯文本轻量非推理模型，FastGUI 需要多模态视觉 + tool-calling 模型，两者选型天然分离。
  - 起点：`helper/sessionproto/settings.go`、`helper/internal/sysops/settings.go`、`helper/internal/sessions/settings.go`、`helper/corehandlers.go`、`helper/coreapi/system.go`、`helper/coreapi/methods_test.go`。
- **做法**：
  - **独立 `CoreSettings` 字段与密钥文件**：
    - 在 `sessionproto.CoreSettings` 新增可比较值字段：`FastGUIEnabled bool`（默认 `false`）、`FastGUIBaseURL string`、`FastGUIModel string`、`FastGUIHasKey bool`、`FastGUIKeyRev uint64`、`FastGUIMaxTurns int`（`0` 使用引擎默认 `45`），以及按「未决策项 2/3」拍板决定是否追加的可选思考透传位/默认附带工具字段；提供纯方法 `FastGUIReady() bool` 统一判定可用性。
    - 密钥独立以 `0o600` 落盘至 `~/.config/<ZETA_NAME>/fastgui-key`（绝不写入 `settings.json`、日志、备份或任何 RPC 响应），完整复用 `SameOrigin` 换源防泄密、`ReadRegularFileLimit`、「先密钥后配置」双写与 `FastGUIKeyRev` 变更递增。
  - **托管 Runner 与生命周期**：
    - 在 `helper/fastgui` 或 `phonehub` 旁实现对齐 `thinktranslate.Service` 的托管 runner：受互斥锁保护的 `gen uint64` 代次，配置/密钥/开关变更时递增 `gen` 并对旧 `*openaiclient.Client` 调用 `CloseIdleConnections()`；实现 `core.Drainer`，在 `core.handover` / 核心退出时取消在途 `Executor.Run` 并等待其 `defer` 释放屏幕后退出。
  - **试连 RPC**：
    - 在 `helper/corehandlers.go` 挂载异步 `system.test_fastgui`（复用 `system.test_thinking_translate` 三态 `api_key?: string | null`、`SameOrigin` 校验、临时探测客户端 `defer CloseIdleConnections()` 与错误脱敏），同步在 `helper/coreapi/system.go` 补齐 `SetSettings` 与 `TestFastGUI` 封装。
- **验收**：`helper/internal/sysops`、`helper/internal/sessions`、`helper/coreapi` 与托管 runner 单测（含 `-race`）覆盖密钥权限 `0o600`、换源省略密钥拒沿用旧密钥、密钥轮换递增 `FastGUIKeyRev`、`settings.json` 无密文、`gen` 热更新释放旧连接池、`Drain()` 等待在途 `release_gui` 退出，以及 `system.test_fastgui` 脱敏探测。

## `phonehub` 与 `zeta-phone-use` 接入及可观测性

- **现状**：
  - `helper/internal/phoneuse/phoneuse.go` 为保证零阻塞启动，直接按 `mtime+size` 读磁盘 `phone-tools-cache.json` / 分设备分槽缓存应答 `initialize` 与 `tools/list`；`tools/call` 短连 `core.sock` 发 `phone.call` 并循环读行至 `zeta_reply`。
  - `helper/internal/phonehub/hub.go` 负责设备注册、唤醒与 `phone.call` 转发，且 `dispatchCallForWaiter` 在转发每条调用前实时执行 `binding.IsDenied(toolName)`；`Hub.Idle()` 依据活跃挂起调用判断核心空闲状态。
  - `helper/harnesscfg/phonemcp.go` 当前为 Codex 安装 `zeta-phone-use` 时未写 `tool_timeout_sec`（Codex 默认 60s 强杀，无法覆盖长程真机任务与 600s `shell`）。
  - `helper/transcript/present.go` 维护手机工具的卡片标题、图标与动作归类。
  - 起点：`helper/internal/phoneuse/phoneuse.go`、`helper/internal/phonehub/hub.go`、`helper/harnesscfg/phonemcp.go`、`helper/transcript/present.go`、`helper/transcript/fileactivity_test.go`。
- **做法**：
  - **纯缓存 + `phoneuse` 读取侧动态合成**：
    - `phone-tools-cache.json` 与分设备分槽缓存保持纯手机端 `phone.register` 原始清单（不修改 Android `PhoneToolCatalog.kt`，避免多设备写盘竞态与缓存漂移）。
    - `phoneuse` 在应答 `initialize` / `tools/list` 时只读主机 `settings.json` 非敏感字段（按 `mtime+size` 缓存，零 `core.sock` 阻塞、绝不碰密钥文件，同时保持 `ZETA_CORE_DIR` 测试覆盖场景下路径解析一致）：当且仅当手机缓存含基础 GUI 工具且 `FastGUIReady()` 为真时，动态追加 `run_gui_task` 定义与 1–2 句极简委派边界说明（多步纯 GUI/视觉翻页优先委派；`shell`/`app_tools`/一步直达操作仍直调原子工具）。
  - **`run_gui_task` 工具入参契约**：
    - `task`（string，必填）：操作目标与需核实返回的信息；
    - `display`（`"auto" | "main"`，可选，默认 `"auto"` 后台虚拟屏）；
    - `release_gui`（bool，可选，默认 `true`）；
    - `max_turns`（int，可选，覆写防死循环上限）；
    - `extra_tools`（`string[]`，可选，按需在 13 个纯 GUI 工具基础上附加其他手机工具，如 `["shell", "app_tools", "clipboard"]`）；
    - `allow_all_tools`（bool，可选，开放除禁令与 `run_gui_task` 外的全部工具）。
  - **`phonehub` 托管执行、权限底线与并发互斥**：
    - 拦截 `tools/call("run_gui_task")`：先做实时 `FastGUIReady()` fail-closed 复核与入口 `binding.IsDenied("run_gui_task")` 校验；
    - 内部 `phonehubMCPCaller` 复用原调用方 `(host, client_key, device_id)` 经 `phonehub` 转发子步，实现两条硬底线：①永远从 `ListTools` 与执行白名单中排除 `run_gui_task` 自身防递归；②schema 过滤与每步子调用均实时遵守 `binding.IsDenied(...)`；
    - **同槽位互斥与核心保活**：按 `(device_id, sessionKey)` 加互斥锁，复用 `helper/fastgui.GUIEngagingTools`（加 `release_gui`）判定冲突——在途 `run_gui_task` 期间，同槽位外部并发的第二个 `run_gui_task` 或 GUI 原子工具立即快速失败，非 GUI 工具（如 `shell`、`device_info`）放行；内部子调用携带内部令牌绕过外层槽位互斥避免自死锁，同时保持外层挂起调用记录令 `Hub.Idle()` 为假、避免空闲退出与过早释放唤醒租约。
  - **过程可观测性、Codex 超时与卡片呈现**：
    - `Executor` 的 `OnStep` 经 `core.sock` 向调用连接发送轻量进度帧（如 `type: "zeta_progress"`，携带轮次与简洁中文动作摘要），`phoneuse` 在原请求包含 `_meta.progressToken` 时将其转译为标准 MCP `notifications/progress` 通知（兼顾客户端保活与过程可见性）；后台屏沿用手机端胶囊实时动作标题，前台屏保持零额外视觉干扰。
    - 在 `helper/harnesscfg/phonemcp.go` 为 Codex 安装/校验 `zeta-phone-use` 时写入宽松 `tool_timeout_sec = 600`（与现有 `shell` 最大超时一致，并更新 `phoneMcpEntryUpToDate` 判断）。
    - 在 `helper/transcript/present.go` 补齐 `run_gui_task` 的卡片标题、图标与动作归类，并补中英文展示单测。
- **验收**：`helper/internal/phoneuse`、`helper/internal/phonehub`、`helper/harnesscfg` 与 `helper/transcript` 单测（含 `-race`）覆盖未启用隐藏工具、启用后读取侧动态注入、中途关闭 fail-closed 拦截、`extra_tools` / `allow_all_tools` + `binding.IsDenied` + 防递归、同槽位互斥快速失败与内部子调用不自死锁、`Hub.Idle()` 保活、`notifications/progress` 透传、Codex `tool_timeout_sec = 600` 写入及卡片标题用例。

## 跨端请求级取消穿透

- **现状**：
  - `PhoneBridge.kt` 已接通 `notifications/cancelled` → `PhoneTools.cancelRequest(requestId, reason, cancelScope)` 与工作线程中断，而跨机主链中 `phonehub.Gone` 推给提供端的 `phone.cancel` 当前不带 `req_id`，Android `app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubPhoneBridge.kt` 的 `handleCancel` 仅调 `session?.cancelWaiting()`，无法立即中止手机端在途的慢 `wait` / `run_steps` / 抓屏与 `PhoneTools.lock`。
  - 起点：`helper/internal/phonehub/hub.go`、`hub/events.go`、`hub/mobile/events.go`、`app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubPhoneBridge.kt`、`app/src/main/kotlin/com/dzshzx/zeta/phone/PhoneTools.kt`。
- **做法**：
  - `phonehub` 在向提供端推送 `phone.cancel` 时附带可选字段 `req_id`（对应原 `phone.call` 的 `ph-<seq>`）；`hub/events.go` 与 `hub/mobile/events.go` 透传该字段。
  - `HubPhoneBridge.kt` 为每个在途 `zeta-hub-phone` 调用登记 `req_id -> ActiveHubCall(session, jsonRpcId, cancelScope, workerThread)`；收到带 `req_id` 的 `phone.cancel` 时，精确调用 `phone.cancelRequest(jsonRpcId, reason, cancelScope)` 并中断对应工作线程（防止写回过时 `phone.reply`），未带 `req_id` 时保留原有 `session?.cancelWaiting()` 回退语义。
  - 取消 `run_gui_task` 时，`phonehub` 取消 `Executor.Run` 的 `ctx`，同步触发当前在途子步的 `phone.cancel(req_id)`，随即经 `defer` 走无取消上下文补发 `release_gui`。
- **验收**：Go 侧 `phonehub` / `hub` 单测与 Android `HubPhoneBridgeTest.kt` 验证 `req_id` 透传、精确中断在途 `PhoneTools` 阻塞步骤且不回写过时应答，以及无 `req_id` 兼容回退。

## 跨端主机设置与端到端验收

- **现状**：
  - 同为单主机配置的 `IdleMinutes` 与 `ThinkingTranslate` 已确立最简单通道投影链：`CoreSettings` → `hub/mobile/state.go:Device` → `HubStateWire.kt` → `HubDeviceModels.kt` → `DeviceSettingsStore.kt`（不穿透 `hub/harnesscfg` 工具默认层）；写路径直调 `system.set_settings`，试连走 `hub/mobile/routes.go` `serve[bulk]` 独立 30s 超时通道。
  - Windows 主机设置位于 `windows/internal/ui/harnesscfg/host.go`（`Host.Group`），Android 位于 `app/src/main/kotlin/com/dzshzx/zeta/ui/settings/HostSettingsScreen.kt`（`this-device` 组）。
  - 起点：`hub/bulk.go`、`hub/mobile/routes.go`、`hub/mobile/state.go`、`hub/mobile/testdata/state_android.json`、`windows/internal/ui/harnesscfg/host.go`、`windows/internal/locales/`、`app/src/main/kotlin/com/dzshzx/zeta/ui/settings/HostSettingsScreen.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/DeviceSettingsStore.kt`、`app/src/main/locales/`、`docs/core.md`、`README.md`。
- **做法**：
  - **中枢投影与 `serve[bulk]` 路由**（按「未决策项 1」决定随首版或第二批落位）：
    - 在 `hub/mobile/state.go:Device` 与 Android `HubStateWire.kt` / `HubDeviceModels.kt` / `DeviceSettingsStore.kt` 投影 `FastGUI*` 只读字段并同步契约夹具 `hub/mobile/testdata/`；
    - 在 `hub/` 新增桌面端 `FastGUITestCaller`（走 `BulkCaller` + 30s 超时），在 `hub/mobile/routes.go` 对 `system.test_fastgui` 走 `forwardBulk`（不混入 `slowMethods`）；同步更新 `docs/core.md` 与 `README.md` 隐私说明。
  - **双端主机设置 UI**：
    - Windows `harnesscfg/host.go` 新增「手机快速操作（FastGUI）」入口行与设置弹窗，Android `HostSettingsScreen.kt` 新增对应子页入口（对齐 `ThinkingTranslateScreen.kt`：开关、`Base URL`、`API Key` [遮罩只写、不回显、不进备份、改源站强制重填或清空]、`Model`、可选 `MaxTurns`、测试连接按钮，以及按「未决策项 2/3」拍板追加的字段）。
    - 补齐双端中英文词条（Android 跑 `go run ./helper/cmd/ktlocales`，Windows 跑 `go tool mygo generate windows`），改 `hub/` 或 `windows/` 前先跑 `hub/scripts/assets.sh`。
- **验收**：
  - 全仓 `scripts/check.sh` 与 Go `-race` 测试、Windows 无头 UI 测试、Android JVM/Robolectric 单测全部通过；
  - 模拟器/真机端到端验收覆盖：①多步长程翻页与数据汇总（含触顶合成不丢数）；②`extra_tools` 混合调用（GUI + 非 GUI 权限工具）；③`notifications/progress` 与后台胶囊实时进度可见性；④中途取消秒级停手释锁；⑤`show_to_user` 早停后主屏应用不被关闭或遮挡；⑥关闭开关后工具隐藏与 fail-closed 拦截。
