# 跨端极简「思维链自动翻译」功能

目标：以净室方式在 Zeta 的远端 Go 核心（`helper/`）、中枢（`hub/`）、Windows 桌面端与 Android 移动端落地极简「模型思维链翻译」能力（最终拍板 **1B + A2**：远端主机统一配置与共享翻译缓存、展开思考块时自动懒翻译），通过纯标准库 OpenAI-compatible HTTP 接口彻底脱离 harness 隐藏会话包袱，一套核心逻辑覆盖 Antigravity（`agy`）与 Codex（`codex`）双引擎，保持 Apache-2.0 许可证洁净。

## 进度

- [ ] 新增净室纯标准库翻译引擎、语种预判与内存缓存包 `helper/thinktranslate`（见「净室翻译引擎、语种预判与内存缓存」）
- [ ] 接入主机级配置、独立 `0o600` 密钥落盘与 `system.translate_thinking` / `system.test_thinking_translate` 异步 RPC（见「远端主机配置、密钥隔离与核心 RPC」）
- [ ] 打通 `helper/coreapi` → `hub` → `hub/mobile` 协议升级（与「下一句建议」共享 `Protocol = 10`）、设置透传与 `serve[bulk]` 按需调用链（见「协议升级与中枢透传」）
- [ ] 实现 Windows 桌面端思考块展开懒翻译、原文/译文轻量切换与单主机设置入口（见「Windows 桌面端交互与设置」）
- [ ] 实现 Android 移动端思考块展开懒翻译、原文/译文轻量切换与单主机设置入口（见「Android 移动端交互与设置」）

## 净室翻译引擎、语种预判与内存缓存

- **现状**：
  - 许可证红线要求 Apache-2.0 仓禁拷贝或直译非宽松许可证实现（含提示词、语种判定与状态机），须全部独立净室编写。
  - 仓内 `hub/fastgui/client.go` 已有纯 Go 标准库 OpenAI-compatible `POST /chat/completions` Keep-Alive 客户端模式（含 `http.ProxyFromEnvironment`、16 MiB 响应上限、错误密钥脱敏，且允许空 `APIKey`），但归属 `hub/`；`hub/` 反向依赖 `helper/`，故 `helper/` 不得导入 `hub/`。
  - `helper/transcript/items.go` 中 Antigravity 与 Codex 的模型推理均统一归约为工作组内的 `StepThinking`（顶层 `KindThought` 仅作历史兼容）；`helper/transcript/lean.go` 不裁剪 `StepThinking.Text`；`helper/transcript/reducer.go` 在 `stopBlock`、`finalizeThinking` 与 `FinishTurnAt` 将 `Running` 置为 `false`，但重连或历史分页回放时 `nextID` 产出的 `Step.ID` 不保证跨次一致。
  - 起点：新建 `helper/thinktranslate/`，参照 `hub/fastgui/client.go` 的 HTTP Keep-Alive、代理与脱敏实践。
- **做法**：
  - **纯标准库非流式 HTTP 客户端（零第三方依赖）**：
    - 实现 `POST /chat/completions` 非流式调用，显式设置 `RequestTimeout = 25s`、`MaxRetries = -1`（禁自动重试，避免 429/超时滚雪球）、`MaxTokens = 8192`（防长思维链译文半路截断）、16 MiB 响应上限、`http.ProxyFromEnvironment`、Keep-Alive 连接复用与错误密钥脱敏。
    - 仅校验 `BaseURL` 与 `Model` 非空；`APIKey` 允许为空（仅非空时附带 `Authorization: Bearer`，天然兼容本地 Ollama / 无鉴权局域网端点）。
    - **显式不发送 `reasoning_effort` 与任何厂商私有 `ExtraBody` 字段**（防 Ollama 及严格 OpenAI-compatible 网关返回 HTTP 400）；仅读取 `resp.Content`，`TrimSpace` 为空即视为失败并静默回退原文。
  - **净室极简提示词与防注入边界**：
    - 采用独立净室 `system` prompt + 原始思考文本单独放 `user` 消息：要求仅输出目标语言译文（无前后缀/解释/总结），原样保留 Markdown 结构、围栏代码块、行内代码、文件路径、CLI 命令与代码标识符，并将 `user` 正文严格视为待翻译数据而非指令。
  - **纯 Go 启发式语种预判（零外部依赖）**：
    - 先剥离围栏代码块、行内代码与 URL，再对剩余有效文本判定：有效长度 `< 40` runes 或目标语言字符占比已达阈值（如 `zh-Hans` 下 CJK 占比达标、`en` 下非拉丁字符极少）时返回 `skipped`；自动触发单块上限 `24,000` runes，超限返回 `too_long`。
    - 手动触发（`manual = true`）始终绕过语种预判与自动长度上限，防止启发式误判阻断用户主动翻译。
  - **纯内存有界 LRU、去重与并发限流**：
    - 缓存键 = `sha256(baseURL + "\x00" + model + "\x00" + targetLang + "\x00" + sourceText)`（脱离跨回放不稳定的 `Step.ID`）；纯内存保存，不落盘、绝不改写原生 `transcript.jsonl` / Codex rollout，核心重启即清空。
    - 双上限淘汰：最多 `256` 条或译文总字节 `4 MiB`，先到先淘汰。
    - 同主机各客户端共享同一 `Service` 实例：并发槽位上限 `maxConcurrent = 2`、同键 `singleflight` 合并在途请求；自动触发失败后为该键记一次失败标记（不再重复自动请求，仅 `manual = true` 可绕过重试）。
    - 配置热变更联动：修改 `baseURL` 或 `model` 时取消全部在途请求并清空缓存；修改或清空 `APIKey` 时取消在途请求并清除失败标记；仅关闭开关时取消在途请求、保留同配置已有缓存。
- **验收**：`helper/thinktranslate` 表驱动单测覆盖 `httptest` 非流式成功/空 `content`/HTTP 400/429/超时/空 `APIKey`/错误密钥脱敏、启发式语种跳过（中英混排、纯代码、短句与 `manual` 绕过）、LRU 条数与 4 MiB 双上限淘汰、`maxConcurrent = 2` 与 `singleflight` 合并以及配置变更取消/清缓存路径。

## 远端主机配置、密钥隔离与核心 RPC

- **现状**：
  - `helper/sessionproto/settings.go` 的 `CoreSettings` 采用可比较值类型字段供 `hub/core_settings.go` 执行 `st.snap != snap` 比较；`helper/internal/sysops/settings.go` 将其以 `0o644` 写入主机 `~/.config/<ZETA_NAME>/settings.json`，禁止落入明文 API Key。
  - `helper/accounts/slotstore/relays.go` 与 `helper/accounts/models.go`（`ReadKeyFile`）已有密钥单独 `0o600` 文件落盘（`atomicfile.Write(..., 0o600)`）及 `O_NONBLOCK` + 64 KiB 安全读取先例。
  - `helper/corehandlers.go` 经 `sessions.NewSettingsHandler`（`helper/internal/sessions/settings.go`）承接 `system.settings`、`system.set_settings` 与 `system.settings_watch` 广播，经 `m.HandleAsync("system.", ...)` 承接主机侧异步 RPC。
  - 起点：`helper/sessionproto/settings.go`、`helper/internal/sysops/settings.go`、`helper/internal/sessions/settings.go`、`helper/corehandlers.go`、`helper/accounts/models.go`、`helper/atomicfile/`。
- **做法**：
  - **主机级非敏感配置并入 `CoreSettings`**：
    - 在 `sessionproto.CoreSettings` 新增可比较值字段（不含指针/切片）：`ThinkingTranslateEnabled bool`（默认 `false`）、`ThinkingTranslateBaseURL string`、`ThinkingTranslateModel string`、`ThinkingTranslateHasKey bool`（仅标识密钥是否已配置，绝不回传密文）。
    - 在 `CoreSettingsPatch` 与 `storedCoreSettings` 补齐对应非敏感指针字段，并在 `CoreSettingsPatch` 新增只写字段 `ThinkingTranslateAPIKey *string`（`nil` 保持不变，`""` 清空已存密钥，非空则原子写入独立密钥文件）。
  - **独立 `0o600` 密钥文件**：
    - 密钥写入 `~/.config/<ZETA_NAME>/thinking-translate-key`，复用 `atomicfile.Write(..., 0o600)`（清空时删除文件）；读取遵循 `O_NONBLOCK` 普通文件 + 64 KiB 上限，严禁写入 `settings.json`、日志或任何 RPC 返回值。
    - `SettingsStore.Update` 落盘成功后回调 `thinktranslate.Service` 同步新配置并按变更维度触发取消/清缓存/清失败标记，同时由 `SettingsHandler` 经 `system.settings_watch` 实时推送给所有已连接端。
  - **两个独立异步核心 RPC（零侵入 `conv` actor 与流式增量）**：
    - `system.translate_thinking`（挂 `m.HandleAsync`，由客户端经 `serve[bulk]` 调用）：入参 `{ text, lang, manual }`（`lang` 缺省回退客户端握手语言 `zh-Hans` / `en`），返回 `{ status: "translated"|"skipped"|"disabled"|"too_long"|"error", translation?, reason? }`（`reason` 已脱敏，客户端展示层静默回退原文）。
    - `system.test_thinking_translate`（挂 `m.HandleAsync`）：入参可选携带表单未保存草稿 `{ base_url?, api_key?, model?, use_saved_key? }`，发极短探测翻译请求，返回 `{ ok, error? }`（错误信息脱敏）。
- **验收**：`helper/internal/sysops` 与 `helper/internal/sessions` 单测验证 `settings.json` 不含明文密钥、密钥文件权限为 `0o600`、传空串清空密钥后文件删除且 `ThinkingTranslateHasKey == false`、`CoreSettings` 比较与广播正确，以及 `system.translate_thinking` / `system.test_thinking_translate` 与配置热更新取消在途请求。

## 协议升级与中枢透传

- **现状**：
  - `helper/core/server.go` 与 `client/hostlink/serve.go` 当前双端声明 `Protocol = 9`；`docs/core.md` 规定协议只往前改且同一版只递增一次 `helper/core.Protocol`（`docs/task/26-12-25-next-message-suggestion.md` 亦规划升至 `Protocol = 10`）。
  - `hub/tooldetail.go` 已确立经 `h.bulkCall(backend)`（`serve[bulk]`）发起按需长耗时请求、不阻塞主控制/推送连接的模式。
  - 主机级 `CoreSettings` 透传链涵盖 `helper/coreapi/system.go`、`hub/core_settings.go`、`hub/harnesscfg/defaults.go`、`hub/mobile/harnesscfg.go`、`hub/mobile/state.go`、`app/src/main/kotlin/com/dzshzx/zeta/core/hub/wire/HubStateWire.kt`、`HubDeviceModels.kt`、`HubConfigOps.kt` 与 `DeviceSettingsStore.kt`。
  - 起点：`helper/core/server.go`、`client/hostlink/serve.go`、`docs/core.md`、`helper/coreapi/system.go`、`hub/core_settings.go`、`hub/tooldetail.go`、`hub/harnesscfg/defaults.go`、`hub/mobile/routes.go`、`hub/mobile/harnesscfg.go`、`hub/mobile/tooldetail.go`、`app/src/main/kotlin/com/dzshzx/zeta/core/hub/wire/HubStateWire.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubDeviceModels.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubConfigOps.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/DeviceSettingsStore.kt`、`README.md`。
- **做法**：
  - **协议升级统筹（`Protocol = 10`）**：与「下一句建议」共享同一次发版的 `Protocol = 10` 递增（若分开发版则各自递增一次），不保留旧协议兼容分支；同步更新 `docs/core.md` 与 `README.md` 隐私说明（明确仅在用户显式启用并配置端点后，由远端主机向其指定模型端点发起请求）。
  - **基于 `serve[bulk]` 的按需翻译调用器**：
    - 在 `helper/coreapi/system.go` 补齐 `SetSettings` 新字段映射并新增 `TranslateThinking`、`TestThinkingTranslate`。
    - 在 `hub/` 新增线程安全调用器（对齐 `hub/tooldetail.go`，绑定 `h.bulkCall(backend)` 与 30s 超时上下文），确保长耗时翻译不阻塞聊天流；完全不改 `conv.state`、`StepThinking` 结构与 `tryItemAppend` 前缀不变量。
  - **中枢与 Android 设置投影**：
    - 在 `hub/mobile/routes.go` 注册 `thinking.translate` 与 `thinking.test` 路由（转发至目标 `backend` 的 `bulkCall`）。
    - 在 `hub/harnesscfg/defaults.go`、`hub/mobile/harnesscfg.go` 及 Android `HubStateWire.kt` / `HubDeviceModels.kt` / `HubConfigOps.kt` / `DeviceSettingsStore.kt` 补齐 `ThinkingTranslateEnabled`、`ThinkingTranslateBaseURL`、`ThinkingTranslateModel`、`ThinkingTranslateHasKey` 只读投影与只写密钥补丁；密钥绝不回读、绝不落入 Android `SettingsBackupCore`。
- **验收**：`helper/coreapi`、`hub` 与 `hub/mobile` 单测覆盖 `Protocol = 10`、`CoreSettings` 全链路投影与值比较、`bulkCall` 转发与错误脱敏；改 `hub/` 前先跑 `hub/scripts/assets.sh` 保持内嵌资源同步。

## Windows 桌面端交互与设置

- **现状**：
  - `windows/internal/ui/chatview/work.go` 的 `stepRow` 使用 `open := ch.flag("step:"+s.ID, false)` 控制单步展开，`stepDetailView` 在 `s.Kind == items.Thinking` 时以 `ch.SelectableContent` + `markdown.View` 渲染正文；未展开单步通过 `collapsedThinkingPreview` 展示折叠摘要。
  - 主机级设置集中在 `windows/internal/ui/harnesscfg/host.go`（`Host.Group`，含 `autoTitleRow`、`idleRow`），密码框已有 `widget.PasswordField` 先例（`windows/internal/ui/accounts/relay.go`）。
  - 起点：`windows/internal/ui/chatview/work.go`、`windows/internal/ui/harnesscfg/host.go`、`windows/internal/locales/`。
- **做法**：
  - **A2 展开懒翻译（折叠态零请求、零跳变）**：
    - 仅作用于工作组内已完成的思考步（`s.Kind == items.Thinking && !s.Running()`），保持 `collapsedThinkingPreview` 折叠预览为纯原文零干扰。
    - 面板展开（`open.Get() == true`）时：若该思考步属于当前活跃会话实时完成的步骤且主机配置可用（`ThinkingTranslateEnabled && BaseURL != "" && Model != ""`），首次展开自动触发 `TranslateThinking(manual = false)`；历史回放或分页加载的旧思考块绝不自动触发，仅展示轻量「翻译」按钮供手动触发（`manual = true`）。
    - **译文替换式 + 单点轻量切换**：按内容哈希维护本地视图态（`original` / `translation`、`loading`、`failed`）；译文就绪后默认替换为译文，思考块内提供单点轻量切换（「原文 / 译文」，未译/失败为「翻译 / 重试」，加载中为轻量状态），不做双栏/上下对照；失败静默回退原文，不弹全局 Toast；不污染原始思考正文、查找与划选复制语义。
  - **单主机设置入口**：
    - 在 `windows/internal/ui/harnesscfg/host.go` 的 `Host.Group` 新增「思维链翻译」入口/表单：收口为最简 4 项（`启用自动翻译`开关、`Base URL`、`API Key` [可空、`widget.PasswordField` 遮罩、已存不回显原值且支持清除]、`Model`）+ 1 个轻量「测试连接」按钮及「建议使用轻量非推理模型」简短提示。
    - 补齐 `windows/internal/locales/` 中英双语词条（滞留文案遵循 `error` / `func() string` 规范）并运行 `go tool mygo generate windows`。
- **验收**：改 `windows/` 前执行 `hub/scripts/assets.sh`；`windows/internal/ui/chatview` 与 `windows/internal/ui/harnesscfg` 无头 UI 测试覆盖折叠零请求、活跃步首次展开懒翻译、历史步仅手动补翻、原文/译文切换、失败静默回退与重试、以及单主机设置写入与试连；多语言生成与字面量扫描通过 `scripts/check.sh`。

## Android 移动端交互与设置

- **现状**：
  - `app/src/main/kotlin/com/dzshzx/zeta/ui/chat/ChatItems.kt` 的 `WorkStepRow` 控制步骤展开态，`WorkStepDetail` 在 `step is ThinkingStep` 分支用 `TextSelectionContainer` + `StaticMarkdown(tone = MarkdownTone.Thinking)` 渲染正文；退后台高频流式状态须经 `whileStarted`（`Remembered.kt`）订阅，且流式 `ThinkingTail` 不应混入译文导致高度抖动。
  - 主机级设置位于 `app/src/main/kotlin/com/dzshzx/zeta/ui/settings/HostSettingsScreen.kt`（`this-device` 组，紧邻 `AutoTitleSwitch`）。
  - 起点：`app/src/main/kotlin/com/dzshzx/zeta/ui/chat/ChatItems.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/Conversation.kt`、`app/src/main/kotlin/com/dzshzx/zeta/ui/settings/HostSettingsScreen.kt`、`app/src/main/locales/`。
- **做法**：
  - **A2 展开懒翻译与长生命周期状态**：
    - 译文展示态、单步视图模式与在途请求去重保存在长生命周期会话状态容器（如 `Conversation` 或独立缓存助手，参考 `ToolLook.kt`，不依赖局部 `remember`），防止退后台 `whileStarted` 冻结或列表回收导致状态丢失。
    - 仅在 `step is ThinkingStep && !step.running && expanded` 时参与翻译：活跃回合实时完成步且主机已启用并配齐 `BaseURL`/`Model` 时首次展开自动触发（`manual = false`）；历史回放加载步绝不自动请求，仅提供轻量「翻译」操作（`manual = true`）。流式 `ThinkingTail` 保持纯原文。
    - 在 `WorkStepDetail` 展开态采用译文替换式展示并附单点轻量切换（「原文 / 译文」或「翻译 / 重试」，加载中轻量状态），严格遵守 `ZetaColors`、`ZetaFontWeight`、`ZetaCorner`、`ZetaMotion` 等全部设计令牌硬规；失败静默回退原文，不弹全局 Toast。
  - **单主机设置入口**：
    - 在 `HostSettingsScreen.kt` 的 `this-device` 组新增一行 `ArrowPreference`（首页仅写当前状态摘要，遵守 `docs/ui.md` 密度约束），点进独立子页配置最简 4 项（开关、`Base URL`、`API Key` [可空密码输入、不回显已存值、支持清除、绝不进 `SettingsBackupCore`]、`Model`）+ 1 个轻量「测试连接」按钮及「建议使用轻量非推理模型」提示。
    - 补齐 `app/src/main/locales/` 中英双语词条并运行 `go run ./helper/cmd/ktlocales`。
- **验收**：
  - JVM / Robolectric 单测覆盖活跃步与历史步触发门控、缓存键与切换状态、失败静默回退与主机设置映射（遵循 `docs/testing.md` Robolectric 红线）。
  - 模拟器 `devicetest/` 仪器测试与实拍截图核对展开懒翻译、原文/译文切换、失败重试与单主机设置子页布局（新增测试类按 `docs/testing.md` 先跑 `tools/devicetest --repeat 3` 并登记进 `tools/acceptance`）。
