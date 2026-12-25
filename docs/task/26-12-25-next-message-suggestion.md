# 跨端「下一句建议」功能

目标：以净室方式在 Zeta 的 Go 核心、Windows 桌面端与 Android 移动端落地「回合结束后在空输入框内联提示下一句建议」能力，一套核心逻辑覆盖现行双引擎 Antigravity（`agy`）与 Codex（`codex`），保持零额外模型请求开销与 Apache-2.0 许可证洁净。

## 进度

- [ ] 新增净室流式剥离与清洗包 `helper/nextsuggest`（见「净室剥离器与清洗规则」）
- [ ] 在 `helper/conv` 与 `helper/internal/sessions` 接入双引擎提示词注入、全路径剥离、实时结算与主机开关（见「核心接入与双引擎覆盖」）
- [ ] 打通 `helper/conv` → `hub/chat` → `hub/mobile` 协议升级（`Protocol = 10`）、`next_suggestion` 增量透传与主机设置链路（见「协议与中枢透传」）
- [ ] 实现 Windows 桌面端空框淡色内联、`Tab` 填入、`Esc` 局部隐藏与单设备设置开关（见「Windows 桌面端交互」）
- [ ] 实现 Android 移动端空框淡色内联、`SendButton` 先填后发与单设备设置开关（见「Android 移动端交互」）

## 净室剥离器与清洗规则

- **现状**：
  - 许可证红线要求 Apache-2.0 仓禁拷贝或直译非宽松许可证实现，标记名、系统提示词与解析状态机须全部独立净室编写。
  - `transcript.Reducer` 流式增量只能单调追加（否则破坏 `helper/conv/state.go` `tryItemAppend` 前缀判定），且单轮回答可包含多段由工具调用分隔的 `text` 块（按 `message_id:block_index` 建项）。
  - 起点：新建 `helper/nextsuggest/`。
- **做法**：
  - 自定义行尾隐藏标记 `<!--zeta-next: MESSAGE-->`，要求主会话在每轮最终回复末尾、所有代码块之外单行输出；处于 Plan 模式、发起提问、执行压缩或无合适后续时省略。显式接受零额外请求方案的固有权衡：磁盘原生记录（`transcript.jsonl` / Codex rollout）与后续模型上下文会保留该注释，Zeta 侧全部展示、搜索、摘要与导出路径彻底剥离干净。
  - 实现纯 Go、无第三方依赖的 `Stream` 流式状态机与整段 `Strip(markdown) (clean, suggestion)`，并保证两者逐字节等价：
    - 跨任意 chunk 边界追踪 CommonMark 围栏代码块（`` ``` `` 与 `~~~`、0–3 空格缩进、列表项及引用块前缀）与行内反引号，代码块内出现的同名注释原样放行。
    - 正常正文字符零延迟吐出；仅对行尾连续 `\r?\n` 空白及行首疑似 `<!--zeta-next:` 前缀做最小有界暂扣（下一字节确认非标记前缀立即原样放出；围栏内前瞻与未闭合标记体设长度上限防内存增长）。命中完整合法注释行时连同紧邻前置换行一并静默剥离，从而与 `Strip` 严格逐字节等价。
    - 提供显式 `Flush()` 在内容块结束、回合收尾或流异常中断时把未成型的暂扣前缀原样刷出，防止正常字符（如 `<`、`<!--`）被吞。
    - 对抽取的 `MESSAGE` 执行清洗：取首行、去首尾引号与 `User:`/`建议:` 等标签、按 rune 限长（如 200–300 字）、忽略 `NONE` 及内部提示词复读。
- **验收**：`helper/nextsuggest` 表驱动与任意字节/UTF-8 随机切片流式单测全绿，证明 `Stream`（含 `Flush()`）与整段 `Strip` 逐字节等价，覆盖围栏嵌套、未闭合围栏、行内代码、尾随空行、半截注释、异常中断刷出与多语言文本。

## 核心接入与双引擎覆盖

- **现状**：
  - 仓内仅支持 `agy` 与 `codex` 两家引擎（`docs/core.md`、`helper/harnessdef/harnessdef.go`、`helper/sessionproto/settings.go` 对 `claude` 严格 fail-closed，且 `scripts/harness-count.sh` 门禁封顶非注释 Claude 引用行数）；`--append-system-prompt` 是 `helper/harnessdef` → `helper/bridgekit` 供 `agybridge` / `codexbridge` 共用的进程内启动参数。
  - `helper/conv/process.go` `ensureProcessFor` 复用已启动 `c.proc`，`helper/codexbridge/bridge.go`（`developerInstructions`）与 `helper/agybridge/bridge.go`（`_meta.antigravity.systemPrompt.append`）均仅在开会话（`thread/start|resume|fork`、`session/new|resume|fork`）注入一次 `SystemPrompt`，逐轮不重传。
  - 实时回答同时经过流式 `ContentDeltaBody` 与定稿 `AssistantMessageBody`（`finalizeText` 会用 `b.Text` 整块覆写 `lb.item.Text` 并按 `r.historyTexts[id][b.Text]` 去重）；历史回放经 `readHistoryWithLedger` 读取归约前的 `HistoryEvent{Type: "assistant"}`（由 `loadHistory`、`reloadHistory`、`applyEarlier` 三入口共用）；侧栏全文搜索（`helper/internal/sessions/search.go`）、导出（`helper/internal/sessions/export.go`）与会话列表/摘要读取直接读磁盘原记录。
  - `helper/conv/events.go` 中 `endTurn` 先调 `c.requestTitle()` 再调 `c.turnFinished(outcome)`。
  - 主机级设置 `sessionproto.CoreSettings` 定义在 `helper/sessionproto/settings.go`（采用可比较值字段 `bool` + `*Set bool`，供 `hub/core_settings.go` 做 `!=` 值比较），由 `helper/internal/sysops/settings.go` 落盘到每台主机的 `~/.config/<ZETA_NAME>/settings.json`；指针 `*bool` 仅用于 `CoreSettingsPatch` 与 `storedCoreSettings`。
  - 跨工具委派子代理是独立 `*Conversation`（`c.delegatedTaskID != ""`），其审批请求异步落在父会话独立的 `c.delegatedPrompts` 中。
  - 起点：`helper/conv/process.go`、`helper/conv/events.go`、`helper/conv/history.go`、`helper/conv/earlier.go`、`helper/conv/state.go`、`helper/conv/conv.go`、`helper/internal/sessions/search.go`、`helper/internal/sessions/export.go`、`helper/internal/sessions/history.go`、`helper/harnessdef/harnessdef.go`、`helper/sessionproto/settings.go`、`helper/internal/sysops/settings.go`、`helper/coreapi/system.go`、`hub/core_settings.go`。
- **做法**：
  - **主机级开关（与 `auto_title` 同构）**：在 `sessionproto.CoreSettings` 新增可比较值字段 `NextSuggestion bool` + `NextSuggestionSet bool`（`DefaultCoreSettings` 置 `true`），在 `CoreSettingsPatch`、`storedCoreSettings`（`helper/internal/sysops/settings.go`）与 `helper/coreapi/system.go`（`Client.SetSettings` 手写参数映射）同步补齐 `*bool` 字段，绝不在 `CoreSettings` 放 `*bool` 破坏 `hub/core_settings.go` 的 `!=` 比较。
  - **提示词注入、热切换与剥离解耦**：
    - 仅对主会话（`c.delegatedTaskID == ""`、非子代理）且当前开关开启时，在开会话启动进程时经 `SystemPrompt` 追加精简净室指令（不因起会话瞬间处于 Plan 模式而跳过注入，改由指令与核心门控共同抑制）。
    - 开关热切换**不主动杀死或回收已存活托管进程**：「开→关」即时清空并停发建议，「关→开」对新开/重连进程生效。
    - **剥离器无条件常驻主会话**（不随开关关闭、切 Plan 或 `/compact` 停用），彻底避免已注入进程残留原始注释泄漏到正文、通知预览（`turnPreviewOf`）、静默朗读（`turnAnswerOf`）或自动标题（`describeItemText`）。
  - **全路径剥离（历史与搜索只剥不恢复）**：
    - 在进入 `transcript.Reducer` 前，对实时 `ContentDeltaBody` 按 `message_id:block_index` 维护独立 `nextsuggest.Stream`（`ContentBlockStopBody`、`AssistantMessageBody` 与 `endTurn` / `FinishTurnAt` 前均先 `Flush()`），对实时 `AssistantMessageBody` 与 `readHistoryWithLedger` 中的 `HistoryEvent{Type: "assistant"}` 文本块统一执行 `nextsuggest.Strip`，确保 `finalizeText` 覆写、`r.historyTexts` 精确去重与 `tryItemAppend` 前缀追加完全一致。
    - 同步在 `helper/internal/sessions` 的正文搜索（`search.go`）、导出（`export.go`）及会话列表/摘要读取路径调用 `nextsuggest.Strip`，杜绝搜索命中或导出/预览露出原始注释。
    - 历史回放（`loadHistory` / `reloadHistory` / `applyEarlier`）**只剥离注释、不恢复建议**，建议仅在实时回合结束时生成，`reloadHistory` 直接清空旧建议。
  - **精确刷出顺序与全路径门控/重置**：
    - 将流式剥离器 `Flush()` 提前到 `endTurn` 入口（`c.requestTitle()` 之前），`turnFinished` 保留幂等兜底，确保首轮自动标题、通知预览与静默朗读均读到完整无截断正文。
    - 在 `turnFinished` 校验：`outcome == done`、主会话（`c.delegatedTaskID == ""` 且非子代理）、开关开启、非 Plan 模式、非 `/compact` 压缩轮、无未决主审批与委派审批（`len(c.prompts) == 0 && len(c.delegatedPrompts) == 0`）、无待跑排队轮次（`len(c.queued) == 0`），仅全部满足时取本轮最后一个非空 `text` 块抽取的建议写入 `c.nextSuggestion`（否则清空为 `""`）；随后再计算 `turnPreview` / `turnAnswerOf` 并执行 `c.flushSynced()` 与发 `conv.turn`。
    - 在用户新发消息、开启/续跑排队轮次、用户或子进程（`applyModeState`）切入 Plan 模式、委派审批异步到达（`refreshParentDelegatedPrompts` 变非空）、开关「开→关」、清空/重置会话（`handleConversationReset`）及 `reloadHistory` 时立即清空为 `""`。
- **验收**：`helper/conv`、`helper/internal/sessions` 与 `helper/internal/sysops` 单测覆盖 `agy` / `codex` 双引擎实时双通道剥离与 `r.historyTexts` 去重、`loadHistory`/`reloadHistory`/`applyEarlier`/搜索/导出清洗（且不恢复旧建议）、Plan/子代理/委派子会话/委派审批/排队/压缩/关开关门控、`endTurn` 先于 `requestTitle` 刷出顺序与 `CoreSettings` 值比较不误触重拉；`scripts/harness-count.sh` 门禁通过。

## 协议与中枢透传

- **现状**：
  - `helper/core/server.go` 与 `client/hostlink/serve.go` 当前双端声明 `Protocol = 9`（`helper/serve.go` 引用 `core.Protocol`）；`docs/core.md` 规定协议只往前改、不保留旧版本兼容回填分支。
  - `conv.state` 由 `helper/conv/state.go` `stateFields()` 产出 `map[string]json.RawMessage`，经 `client/hostlink/serve.go` 透明转发至 `hub/chat/state.go`（`chat.State`）与 `hub/chat/conv.go`（`bumpStateRevs`），再由 `hub/mobile/state.go` / `hub/mobile/delta.go` 投影至桌面端与 Android 四文件解码链（`HubChatWire.kt` → `HubChatDecoder.kt` → `ConvState.kt` → `Conversation.kt`）。
  - `helper/conv/conv.go` `stateDeltaFrom` 仅发送 `now` 中存在的变更键，`hub/chat/state.go` `statePush.applyTo` 仅覆写增量中出现的字段。
  - 起点：`helper/conv/state.go`、`helper/conv/conv.go`、`helper/core/server.go`、`client/hostlink/serve.go`、`docs/core.md`、`hub/chat/state.go`、`hub/chat/conv.go`、`hub/harnesscfg/defaults.go`、`hub/mobile/state.go`、`hub/mobile/delta.go`、`hub/mobile/harnesscfg.go`、`app/src/main/kotlin/com/dzshzx/zeta/core/hub/wire/HubChatWire.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubChatDecoder.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/conv/ConvState.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/Conversation.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/hub/wire/HubStateWire.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubDeviceModels.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubConfigOps.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/DeviceSettingsStore.kt`。
- **做法**：
  - **协议升级至 `Protocol = 10`**：同步递增 `helper/core/server.go` 与 `client/hostlink/serve.go` 至 `10` 并更新 `docs/core.md`（因 `CoreSettings` 新增默认 `true` 的布尔开关，避免旧核心缺键解码为零值 `false` 静默退化，不写 v9 兼容回填逻辑）。
  - **单字段极简透传（不引入 `next_suggestion_id`）**：在 `helper/conv/state.go` `stateFields()` 中**无条件输出** `"next_suggestion"`（**禁止 `omitempty` 或空串省略**，清空时显式发出 `""`，防止增量同步下旧建议永久残留），并在 `hub/chat/state.go`、`hub/chat/conv.go`（`bumpStateRevs` 对应 rev 登记）、`hub/mobile/state.go` / `hub/mobile/delta.go` 与 Android 四文件链完整透传。
  - **主机设置全链路手写映射**：同步补齐 `hub/harnesscfg/defaults.go`、`hub/mobile/state.go`、`hub/mobile/harnesscfg.go` 与 Android `HubStateWire.kt` / `HubDeviceModels.kt` / `HubConfigOps.kt` / `DeviceSettingsStore.kt`。
- **验收**：`helper/conv`、`hub/chat`、`hub/mobile` 契约与增量单测验证 `Protocol = 10`、`next_suggestion` 透传、由非空清空为 `""` 的增量覆写、`bumpStateRevs` 触发及 `CoreSettings` 端到端写入/投影；改动 `hub/` 或 `windows/` 前均先执行 `hub/scripts/assets.sh` 保持内嵌资源一致。

## Windows 桌面端交互

- **现状**：
  - `windows/internal/ui/chatpage/drafteditor.go` 通过 `Absolute` 定位的单 `ui.Text(hint)`（带 `MaxLines(composerMinLines)` 与 `Ellipsis("…")`）在空 `richtext.EditorBase` 上绘制占位文本，并在 `handleDraftKey` 统一处理编辑区按键；但 `composing` 目前是 `draftField` 闭包局部变量，`handleDraftKey` 无法直接读取。
  - 无补全菜单时 `handleDraftKey` 不拦截 `ui.KeyTab`，交由 `mygo` 做焦点遍历（`prompts_test.go` `TestAsyncQuestionCard` 依赖空框按 `Tab` 聚焦折叠条）；`ui.KeyEscape` 依次涉及 `p.editorExpanded`、权限卡、对话内查找栏（`find.go`）与侧栏（`sidebar.go`）。
  - 主机级 `CoreSettings` 开关位于 `windows/internal/ui/harnesscfg/host.go`。
  - 起点：`windows/internal/ui/chatpage/drafteditor.go`、`windows/internal/ui/chatpage/composer.go`、`windows/internal/ui/harnesscfg/host.go`、`windows/internal/locales/`。
- **做法**：
  - 将 `composing` 信号提升至 `draftEditor`（`p.input`），供 `draftField` 与 `handleDraftKey` 共用，防止 IME 组词期误拦 `Tab`/`Esc`。
  - 仅在普通底栏空态（`!p.editorExpanded`、空文本、非 IME 组词、非忙碌、非离线只读、无待发附件、无未决审批/提问折叠条 `EffectivePrompts`、且存在未被本 pane 隐藏的 `NextSuggestion`）展示建议：**直接复用现有单 `ui.Text` 占位层**渲染淡色建议文本并轻缀 ` · Tab`（不改造复杂 `Absolute` 组合胶囊容器），并同步更新 `EditorBase.Description(...)` 无障碍读屏文案。
  - 在 `handleDraftKey`（`mods == 0`、非 IME 组词、未打开 `@`/`/` 补全菜单且建议当前可见）中：按 `Tab` 将建议写入 `p.input.doc` 并将光标置尾；按 `Esc`（优先级排在 `p.editorExpanded` 折叠之后）以局部内存字段隐藏当前建议文本并返回 `true`（不进协议；隐藏后 `Tab` 恢复焦点遍历，其余场景 `Esc` 返回 `false` 放行上层快捷键）；不绑定 `Right` 方向键。
  - 在 `windows/internal/ui/harnesscfg/host.go` 新增单设备「下一句建议」开关及单行生效说明，补齐 `windows/internal/locales/` 中英双语词条后运行 `go tool mygo generate windows`。
- **验收**：改 `windows/` 前执行 `hub/scripts/assets.sh`；`windows/internal/ui/chatpage` 无头 UI 测试覆盖空态展示、`Tab` 上屏、`Esc` 局部隐藏与优先级、展开态隐藏、IME 组词隐藏、附件/离线/折叠条态回退默认占位以及既有 `prompts_test.go` 焦点遍历回归；多语言生成与字面量扫描门禁（`scripts/check.sh`）通过。

## Android 移动端交互

- **现状**：
  - `app/src/main/kotlin/com/dzshzx/zeta/ui/chat/Composer.kt` 在空态 `Box` 底层以 `.semantics { hideFromAccessibility() }` 渲染 `Text(hint)`，上层由全尺寸 `BasicTextField`（自带 `pointerInput` 与 `.semantics { contentDescription = hint }`）覆盖，并具 `SendButton` 与紧凑高度下的 `maxHeightInLines` 限制。
  - `ChatBottomBar.kt` 离线只读时传入 `enabled = true`、`sendEnabled = false` 与非空 `offlineHint`；外接物理键盘 `shortcuts.sendAction`（`Ctrl/Meta+Enter`）另有一套独立的 `canSendNow` 校验。
  - 主机级 `CoreSettings` 开关位于 `app/src/main/kotlin/com/dzshzx/zeta/ui/settings/HostSettingsScreen.kt`（如 `AutoTitleSwitch`）。
  - 起点：`app/src/main/kotlin/com/dzshzx/zeta/ui/chat/Composer.kt`、`app/src/main/kotlin/com/dzshzx/zeta/ui/chat/ChatBottomBar.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/conv/ConvState.kt`、`app/src/main/kotlin/com/dzshzx/zeta/ui/settings/HostSettingsScreen.kt`、`app/src/main/locales/`。
- **做法**：
  - 高频状态订阅遵循 `whileStarted`（`Remembered.kt`）。
  - 仅在普通底栏空态展示（`ComposerFullScreenEditor` 全屏态不展示）；显示门控须同时满足：`state.text.isEmpty() && !busy && enabled && sendEnabled && offlineHint == null && attachments/files 为空 && 无未决审批/提问 && activeSuggestion != null`（防止离线只读覆写 `chatOfflineReadOnlyHint`）。
  - **零新增控件、零长按、零冷却（2A 先填后发方案）**：
    - 在现有空框占位 `Text` 直接内联渲染淡色建议文案，最大行数受 `min(2..3, maxHeightInLines)` 约束确保紧凑高度下零额外增高；`BasicTextField` 保持 100% 原生点击空白打字（开始打字建议立即消失）与原生长按系统粘贴，不加右上尾标、不做任何长按忽略菜单。
    - 复用右下角 36dp `SendButton` 槽位（外接物理键盘 `Ctrl/Meta+Enter` 的 `shortcuts.sendAction` 共用同一逻辑，不新增独立 Android `Tab`/`Esc` 规则）：空框且有可采纳建议时按钮呈浅色区分态 + 填入图标（并同步更新读屏语义标签），**点第 1 下将建议填入输入框并将光标置尾聚焦**（按钮随即切回实心主色 `↑` 发送键），用户可直接改字再点发送，或同位置连点两下快速发送；回合刚结束误碰停止位仅填入输入框绝不误发，无需 500ms 冷却。
  - 在 `HostSettingsScreen.kt` 新增单设备「下一句建议」开关及单行生效说明（遵循 `docs/ui.md` 密度约束，副文归位至分组说明/单行摘要），补齐 `app/src/main/locales/` 中英词条后运行 `go run ./helper/cmd/ktlocales`。
- **验收**：
  - Robolectric / JVM 单测仅覆盖纯状态判定、显示门控（含 `sendEnabled`/`offlineHint`）、文案切换与 `SendButton` 填入态逻辑（遵循 `docs/testing.md` 红线，不用 Robolectric 伪造 IME 焦点、手势与视觉排版）。
  - 真实点击填入、弹键盘改字、同位二次点击发送、直接打字覆盖与多行省略/间距观感在**模拟器**上通过 `devicetest/` 仪器测试（新增测试类按 `docs/testing.md` 先跑 `tools/devicetest --repeat 3` 并核对 `tools/acceptance` 映射）及模拟器实拍截图核对，并仅在模拟器执行 `tools/acceptance` 记录命中验项。
