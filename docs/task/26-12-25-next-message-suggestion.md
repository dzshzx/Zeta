# 跨端「下一句建议」功能

目标：以净室方式在 Zeta 的 Go 核心、Windows 桌面端与 Android 移动端落地「回合结束后在空输入框内联提示下一句建议」能力，一套核心逻辑覆盖 Claude Code、Codex 与 Antigravity，保持零额外模型请求开销与 Apache-2.0 许可证洁净。

## 进度

- [ ] 新增净室流式剥离与清洗包 `helper/nextsuggest`（见「净室剥离器与清洗规则」）
- [ ] 在 `helper/conv` 接入三引擎提示词注入、流式拦截、历史回放清洗与全局开关（见「核心接入与三引擎覆盖」）
- [ ] 打通 `helper` → `client` → `hub` / `hub/mobile` 协议与状态透传（见「协议与中枢透传」）
- [ ] 实现 Windows 桌面端空框内联展示、`Tab` 填入与 `Esc` 忽略（见「Windows 桌面端交互」）
- [ ] 实现 Android 移动端空框内联展示、轻点/长按分流与发送键联动（见「Android 移动端交互」）

## 开工前待拍板

1. **Android 空框轻点行为**：未聚焦时轻点建议文案直接填入输入框并聚焦（高频一键），还是轻点输入框照常空白弹键盘、仅点建议尾标或发送键才采纳（防劫持打字）。
2. **Android 空态发送键动作**：输入框为空且有建议时，点发送按钮直接发出该建议，还是仅填入输入框（长按直发）。
3. **协议版本号**：`next_suggestion` 作为纯可选字段沿用当前 `Protocol = 9`，还是按显式演进同步升至 `10`（`helper/core` 与 `client/hostlink/serve.go` 双端同步声明）。

## 净室剥离器与清洗规则

- **现状**：
  - 许可证红线要求 Apache-2.0 仓禁拷贝或直译非宽松许可证实现，标记名、系统提示词与解析状态机须全部独立净室编写。
  - 起点：新建 `helper/nextsuggest/`。
- **做法**：
  - 自定义行尾隐藏标记 `<!--zeta-next: MESSAGE-->`，要求主会话在每轮最终回复末尾、所有代码块之外单行输出；无合适后续时省略。
  - 实现纯 Go、无第三方依赖的 `Stream` 流式状态机与整段 `Strip(markdown) (clean, suggestion)`：
    - 跨任意 chunk 边界追踪 CommonMark 围栏代码块（`` ``` `` 与 `~~~`、0–3 空格缩进、列表项及引用块前缀）与行内反引号，代码块内出现的同名注释原样放行。
    - 仅在行尾疑似出现标记前缀时做最小有界暂扣（正常正文零延迟；围栏内前瞻与未闭合标记体均设长度上限防内存增长）。
    - 命中完整合法注释后从正文流中静默剥离，对抽取的 `MESSAGE` 执行清洗：取首行、去首尾引号与 `User:`/`建议:` 等标签、按 rune 限长（如 200–300 字）、忽略 `NONE` 及内部提示词复读。
- **验收**：`helper/nextsuggest` 表驱动与任意字节/UTF-8 随机切片流式单测全绿，证明流式输出与整段 `Strip` 逐字节等价，覆盖围栏嵌套、未闭合围栏、行内代码、半截注释与多语言文本。

## 核心接入与三引擎覆盖

- **现状**：
  - `helper/harnessdef/harnessdef.go` 与 `helper/conv/process.go` 已将 `SystemPrompt` 统一透传至 Claude Code（`--append-system-prompt`）、Codex（`helper/codexbridge/bridge.go`）与 Antigravity（`helper/agybridge/bridge.go` 的 `_meta.antigravity.systemPrompt.append`）。
  - 主对话流式回答与历史回放均经 `helper/conv/events.go`、`helper/conv/history.go` 与 `transcript.Reducer` 汇总。
  - 跨端持久化开关由 `sessionproto.CoreSettings`（`hub/core_settings.go`）托管。
  - 起点：`helper/conv/process.go`、`helper/conv/events.go`、`helper/conv/history.go`、`helper/conv/state.go`、`helper/harnessdef/harnessdef.go`、`hub/core_settings.go`。
- **做法**：
  - 在 `sessionproto.CoreSettings` 新增 `NextSuggestion *bool`（默认开启）。
  - 仅在主会话、开关开启、非 Plan 模式、非子代理、非 `/compact` 压缩轮次时，经 `SystemPrompt` 追加精简净室指令。
  - 主对话回答流进入 `transcript.Reducer` 前经 `nextsuggest.Stream` 过滤；仅在回合正常结束（非报错/取消、无未决权限审批或提问卡片）时将提取结果写入会话状态 `NextSuggestion`。
  - 用户新发消息、开启新轮次、切入 Plan 模式或清空会话时立即重置 `NextSuggestion`。
  - 历史回放读取三家引擎 `KindAnswer` 条目时统一调用 `nextsuggest.Strip`，确保重开会话与跨端同步不暴露原始注释，并视末条已定稿回答按需恢复建议。
- **验收**：`helper/conv` 单测覆盖三家引擎流式剥离、历史回放清洗、Plan/子代理/压缩回合/关开关禁发，以及新发消息自动清空。

## 协议与中枢透传

- **现状**：
  - `client/hostlink/serve.go` 与 `helper/core` 当前双端声明 `Protocol = 9`。
  - `hub/chat.go`、`hub/mobile/composer.go`、`hub/mobile/delta.go` 负责将 `coreapi.ConvState` 投影至桌面端与 Android `ConvState.kt`。
  - 起点：`helper/coreapi/conv.go`、`helper/serve.go`、`client/hostlink/serve.go`、`hub/chat.go`、`hub/mobile/composer.go`、`hub/mobile/delta.go`、`app/src/main/kotlin/com/dzshzx/zeta/core/conv/ConvState.kt`。
- **做法**：
  - 在 `coreapi.ConvState` 增加 `NextSuggestion string`（`json:"next_suggestion,omitempty"`），经 `client/hostlink`、`hub/chat` 与 `hub/mobile` 增量投影透传给两端。
  - 「忽略建议」采用零 RPC 的本地忽略策略：客户端仅记录绑定当前 `turn_end` 的 `dismissedTurnEnd`，离线也可即时关闭，下一轮结束自动恢复展示。
- **验收**：`client/hostlink`、`hub` 与 `hub/mobile` 契约/增量单测验证 `next_suggestion` 完整透传与清空；改动 `hub/` 前后执行 `hub/scripts/assets.sh` 保持内嵌资源一致。

## Windows 桌面端交互

- **现状**：
  - `windows/internal/ui/chatpage/drafteditor.go` 已通过 `Absolute` 定位的 `ui.Text(hint)` 在空 `richtext.EditorBase` 上绘制占位文本，并在 `handleDraftKey` 统一处理编辑区按键。
  - 起点：`windows/internal/ui/chatpage/drafteditor.go`、`windows/internal/ui/chatpage/composer.go`、`windows/internal/locales/`。
- **做法**：
  - 当输入框为空、非 IME 组词、非忙碌、无待发附件且存在未忽略的 `NextSuggestion` 时，空态占位层改为「淡色建议文本 + 末尾 `Tab` 键帽徽章」（限制行数省略，不额外增高输入框）。
  - 在 `handleDraftKey`（`mods == 0` 且未打开 `@`/`/` 补全菜单）中：按 `Tab` 将建议写入 `p.input.doc` 并将光标置尾；按 `Esc` 写入本地 `dismissedTurnEnd` 退回默认占位。
  - 在桌面端设置页新增开关，并补齐中英双语词条（`windows/internal/locales/`）。
- **验收**：`windows/internal/ui/chatpage` 无头 UI 测试覆盖空态展示、`Tab` 上屏、`Esc` 忽略、IME 组词隐藏与附件态回退默认占位；多语言字面量扫描门禁通过。

## Android 移动端交互

- **现状**：
  - `app/src/main/kotlin/com/dzshzx/zeta/ui/chat/Composer.kt` 已在空态 `Box` 中叠加 `Text(hint)` 与 `BasicTextField`，并具备带状态动画的 `SendButton`。
  - 起点：`app/src/main/kotlin/com/dzshzx/zeta/ui/chat/Composer.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/conv/ConvState.kt`、`app/src/main/locales/`。
- **做法**：
  - 高频状态订阅遵循 `whileStarted`（`Remembered.kt`）。
  - 当 `state.text.isEmpty() && !busy && enabled && attachments/files 为空 && activeSuggestion != null` 时，在空框占位区直接内联渲染建议文案（最多 2–3 行省略，零额外高度，补齐读屏无障碍描述）。
  - 按「开工前待拍板」确定后的触屏策略实现轻点填入输入框、长按呼出操作菜单（直接发送 / 忽略建议）及 `SendButton` 空态联动，并在开始打字、发送或开启新回合时立即收起。
  - 在 Android 设置页新增开关并同步 `app/src/main/locales/` 中英词条。
- **验收**：Compose / Robolectric 单测覆盖空框内联展示、点击填入、长按忽略/直发、发送键联动与打字收起；完成后在真机或模拟器执行 `tools/acceptance` 验收并记录命中验项。
