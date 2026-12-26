# 思维链流式分段翻译与思考强度调节

目标：根治超长思维链（实测 18,240 字符 / 49 段）一次性非流式翻译超时与静默截断失败，与 [FastGUI 任务](26-12-26-fastgui-phone-use.md) 共享 **`Protocol = 11`**，为思维链翻译补齐厂商中立强类型 `reasoning_effort` 手动思考强度调节，并将双端交互升级为**展开态默认段级流式分段翻译**（同时覆盖运行中实时分段翻译与已完成超长块渐进翻译、折叠态零请求、标题行严格单按钮）。

## 第一性原理、实测基线与明确不做

- **实测样本与三重根因**：
  - 实测失败样本为纯英文技术思考，长达 **18,240 字符 / 49 段**（单段最长 532 字符、0 个围栏代码块）；近 80 个 Antigravity 会话共 1,689 个思考块长度分布为 p50=354、p90=2,534、p95=4,033、p99=10,359、max=20,043 字符（>4k 86 条、>8k 20 条、>12k 10 条）。
  - 根因叠加：①`helper/thinktranslate/service.go` 固定 `ReasoningEffort: ""`（而阿里云 Token Plan 与百炼按量端点上的 `qwen4-35b-a3b` 省略该字段时默认 `high` 档思考，且原生支持标准 OpenAI `reasoning_effort`：`none` / `low` / `medium` / `high` / `xhigh`）；②非流式整块单次调用受 `25s / 30s / 35s` 超时与 `MaxTokens = 8192` 夹击，且未校验 `resp.FinishReason == "length"`（半截译文被静默写入缓存）、`Probe` 仅给 `MaxTokens = 32` 易被思考 token 吃空；③Android（`ThinkingDetail.kt`）与 Windows（`thinking_translate.go`）在 `step.running == true` 时直接短路，等整段思考结束才一次性翻译，首段等待长且极易失败。
- **明确不做（避免过度兜底与过度设计）**：
  - **不做 HTTP 400/422 自动剥离降级状态机或自由 JSON `extra_body`**：保持 100% 厂商中立与显式可控，直接提供标准强类型 `reasoning_effort` 枚举供用户按端点能力手动调节（阿里云 Token Plan 与百炼按量均原生支持标准 `reasoning_effort`，不引入厂商私有 `enable_thinking` / `thinking_budget`）。
  - **不做 `serve[bulk]` 逐字 SSE 流式推送改造**：采用**段级流式**复用现有 `serve[bulk]` 一问一答 RPC，换取零新增流式传输帧、天然段级缓存复用与单段超时可控。
  - **不做折叠态预览翻译**：Android `ThinkingTailPreview` 与 Windows `collapsedThinkingPreview` / 折叠态 `LivePreview()` 严格维持纯原文、零翻译请求，防止列表滚动或未展开思考块后台烧 token。
  - **不做标题行多按钮或失败 Toast**：思考块标题行严格保留单个轻量文字按钮按优先级互斥切换；失败静默回退原文，脱敏诊断记入主机 `core.log`。
- **与 FastGUI（`Protocol = 11`）的协调与复用**：
  - 与 `docs/task/26-12-26-fastgui-phone-use.md` 共享同一发版目标 **`Protocol = 11`**（遵循 `docs/core.md`「同一版只递增一次 `Protocol`」原则：先合入一方升 `11`，后合入一方基于 `master` 的 `11` 直接增量补齐字段，不再二次升 `12`）。
  - 复用 `task/fastgui-phone-use` 已确立的强类型思考强度集合（`"" | "none" | "low" | "medium" | "high" | "xhigh"`，剔除 `"max"`）、`CoreSettings.Equal`/`Clone`、Android `CoreSettingsWire` / `DeviceSettingsStore` 统一写护栏 / `FastGuiEffortLevels`、Windows `labels.go` 强度选项函数及 JSON 错误脱敏提取策略；代码层 `ThinkingTranslateReasoningEffort` 零值保持 `""`（跟随端点默认，零破坏存量配置与不支持该字段的端点），允许用户手动调整，开源代码与 UI 保持 100% 厂商中立。

## 进度

- [ ] 新增纯 Go 权威分段切分器、跨端共享 Golden 夹具并升级 `helper/thinktranslate` 引擎（见「纯 Go 权威切分器与翻译引擎升级」）
- [ ] 在 `Protocol = 11` 共享契约下补齐主机 `thinking_translate_reasoning_effort` 配置、核心 RPC、超时链与中枢投影（见「主机配置、核心 RPC 与中枢协议对齐」）
- [ ] 实现 Android 端 Kotlin 镜像切分器、段级流式调度、分段渲染、单按钮状态机与设置页思考强度选择（见「Android 端流式分段翻译与设置」）
- [ ] 实现 Windows 端复用 Go 切分器的段级流式调度、分段渲染、单按钮状态机与设置表单思考强度选择（见「Windows 端流式分段翻译与设置」）
- [ ] 完成跨端全量自动化测试、模拟器闭环验证与本机真实生产端点长思考实测（见「跨端测试与本机实测验收」）

## 纯 Go 权威切分器与翻译引擎升级

- **现状**：
  - `helper/thinktranslate/heuristic.go` 已实现纯 Go CommonMark 围栏代码块（```` ``` ```` / `~~~`）行级扫描逻辑，但仅用于语种预判剥离，尚未提供面向流式分段翻译的结构化切分器。
  - `helper/thinktranslate/service.go` 当前 `DefaultRequestTimeout = 25s`、`DefaultMaxConcurrent = 2`、`ReasoningEffort: ""`、`Probe` 仅 `MaxTokens: 32`，不检查 `resp.FinishReason == "length"`，失败不落 `core.log`；`cache.go` 的 `DefaultMaxCacheEntries = 256`、`DefaultMaxCacheBytes = 4 MiB`（分段后 1 条 18k 思考约占 12–15 条缓存槽位，256 条上限会远早于 4 MiB 触发过早淘汰）。
  - 起点：`helper/thinktranslate/{service,cache,heuristic,prompt,service_test}.go`、`helper/openaiclient/`、`helper/redact/`。
- **做法**：
  - **纯函数前缀确定性切分器（`helper/thinktranslate/segment.go`）**：
    - 定义结构化段输出：`ThinkingSegment{ Text string, Separator string, Passthrough bool, Open bool }`（`Text + Separator` 按序拼接严格还原原始输入，零字节丢失）。
    - **语法原子块**：按 CommonMark 空行与围栏代码块（前导缩进 ≤3、反引号 info string 禁含反引号、关闭围栏同字符且长度 ≥ 开围栏）切出原子块；`running == true` 时最后一块（或未闭合围栏代码块）标记为 `Open = true`（不送翻），`running == false` 时全部原子块闭合。
    - **前缀 100% 确定性合并（无时钟防抖）**：从左到右贪心合并已闭合正文块，保证 `running: true -> false` 转换时前序已封段字节级完全不变、缓存 100% 命中、零闪烁重翻：
      - 遇**纯围栏代码块原子块**：若前序正文缓冲非空则立即封段发出，围栏代码块自身输出为独立 `Passthrough = true` 段（原样渲染、免调上游），后续正文重新累积；
      - **首段抢跑**：首个非直通正文段累积达到 `>= 160` runes（即首个正常完整段落）立即封段，保障 1–2s 首段译文可见；
      - **后续段合并**：贪心累积连续闭合正文块至 `>= 1,000` runes 封段（软上限 `1,800` runes，若下一块并入会超出软上限且当前缓冲非空则先封当前段）；单个超长非围栏段（`> 1,800` runes）按「单换行 → 句末标点（`./!/?/。/！/？/;/；`）→ 空白 → rune 硬切」细分。实测 18,240 字符 / 49 段压至约 12–15 段。
    - **跨端共享 Golden 夹具**：新增 `helper/thinktranslate/testdata/segments_golden.json`，覆盖单段短文本、首段抢跑、多段合并、`running=true` 末段/未闭合围栏保护、`running: true -> false` 前缀字节一致、围栏代码块前后封段与直通、超长单段多级细分、中英混排等边界，由 Go 与 Kotlin 测试双向消费锁死 100% 一致。
  - **翻译核心、`Probe` 与缓存升级（`service.go`、`cache.go`）**：
    - `Config` 新增 `ReasoningEffort string`（规范化 `TrimSpace`），直接透传给 `openaiclient.ClientConfig.ReasoningEffort`（空串不发送该键）；`UpdateConfig` 将 `next.ReasoningEffort != old.ReasoningEffort` 纳入配置变更（递增 `gen`、取消在途、清空缓存与 `autoFailed`）。
    - 并发与超时：`DefaultMaxConcurrent` 由 `2` 提至 `3`（单条长思考并发 2 段时仍留 1 槽给其他短思考，控住 429 风险）；`DefaultRequestTimeout` 由 `25s` 提至 `40s`（关闭思考时仍 1–3s 返回无感，同时覆盖用户手动调至 `"low"`/`"medium"` 时的推理耗时）。
    - 缓存容量：`DefaultMaxCacheEntries` 由 `256` 提至 `2048`，维持 `DefaultMaxCacheBytes = 4 MiB` 内存硬上限不变；`cacheKey` 纳入 `reasoningEffort`（与配置热更新清缓存双保险）。
    - **截断硬校验**：`runFlight` 检查 `resp.FinishReason == "length"`，无论 `resp.Content` 是否为空一律返 `StatusError`（`Reason: "translation truncated"`），严禁写入缓存或标为 `StatusTranslated`。
    - **单行脱敏日志**：上游失败、空内容或截断时输出单行脱敏日志至核心日志（仅记录 `runes`、`elapsed_ms`、`finish_reason`、`prompt_tokens`/`completion_tokens`/`reasoning_tokens`、`reasoning_effort`、脱敏短因，严禁记录原文、译文与 API Key）。
    - **`Probe` 修复**：忠实透传 `cfg.ReasoningEffort`（如实反映端点对该档位的兼容性）；`MaxTokens` 从 `32` 放宽至 `1024`（当 `ReasoningEffort` 为 `"high"` / `"xhigh"` 时用 `2048`）；超时 `40s`；仍要求 `strings.TrimSpace(resp.Content) != ""` 为通过判据，遇 `resp.FinishReason == "length"` 且 `Content` 为空时返回明确脱敏提示（如「输出被截断：模型可能消耗过多思考 token，建议改为关闭思考或更低强度」）；HTTP 非 2xx 错误对齐 `fastgui.FormatAPIError` 仅提取脱敏 JSON `error.code`/`error.message`（丢弃非 JSON 代理页）。
- **验收**：`go test -race ./helper/thinktranslate/...` 全绿，覆盖 `segments_golden.json` 全部切分与还原不变量、`ReasoningEffort` 透传与热更新清缓存、`DefaultMaxConcurrent = 3`、`DefaultMaxCacheEntries = 2048` / `4 MiB` 双上限、`FinishReason == "length"` 拒缓存、脱敏失败日志不包含原文/译文/密钥，以及 `Probe` 在不同 `reasoning_effort` 与截断空正文场景下的诊断输出。

## 主机配置、核心 RPC 与中枢协议对齐

- **现状**：
  - `helper/sessionproto/settings.go` 的 `CoreSettings` 已有 5 个 `ThinkingTranslate*` 字段，缺思考强度字段；`task/fastgui-phone-use` 已将 `Protocol` 升至 `11`，并在 `helper/sessionproto/settings.go` 新增 `ValidFastGUIReasoningEffort`、`CoreSettings.Equal` / `Clone`，在 `hub/mobile/state.go`、`HubStateWire.kt`、`DeviceSettingsStore.kt` 完成统一投影与写护栏。
  - `helper/sessionproto/timeouts.go` 的 `ThinkingTranslateTimeout` 当前为 `30s`（供 `hub/thinking_translate.go` 与 `hub/mobile/routes.go` 的 `bulkMethodTimeouts` 共用，独立于 `slowMethods`）。
  - 起点：`helper/sessionproto/{settings,timeouts}.go`、`helper/internal/sysops/settings.go`、`helper/corehandlers.go`、`helper/coreapi/{system,methods_test}.go`、`helper/core/server.go`、`client/hostlink/serve.go`、`hub/thinking_translate.go`、`hub/mobile/{routes,state}.go`、`hub/mobile/testdata/state_android.json`、`docs/core.md`。
- **做法**：
  - **共享 `Protocol = 11` 与 `CoreSettings` 扩展**：
    - 与 `fastgui` 共享 `Protocol = 11`（若 `fastgui` 先合入则基于其 `Protocol = 11` 增量落盘；若本任务先合入则递增至 `11` 并由 `fastgui` 合入时对齐）。
    - 在 `helper/sessionproto/settings.go` 提炼/共享 `ValidOpenAIReasoningEffort(effort string) bool`（允许 `"" | "none" | "low" | "medium" | "high" | "xhigh"`，拒绝 `"max"`，与 `ValidFastGUIReasoningEffort` 同源）。
    - 在 `CoreSettings` 新增 `ThinkingTranslateReasoningEffort string`（`json:"thinking_translate_reasoning_effort,omitempty"`），在 `CoreSettingsPatch` 新增 `ThinkingTranslateReasoningEffort *string`，同步更新 `CoreSettings.Equal`（若有）与 `storedCoreSettings` / `validateCoreSettingsPatch` / `sanitizeStored` / `Update` / `snapshotLocked`。
    - 零值语义：缺失或空串默认 `""`（跟随模型端点默认），保证存量 `~/.config/<ZETA_NAME>/settings.json` 无缝升级。
  - **核心热更新、`system.test_thinking_translate` 与超时链**：
    - `helper/corehandlers.go`：`newThinkingTranslateService`、`syncThinkingTranslateService` 及 `coreSettings.OnChange` 变更判定补齐 `ThinkingTranslateReasoningEffort`；`handleTranslate` 保持入参 `{ text, lang?, manual }` 简洁不变（单段即一次调用，自然复用单飞与 `CheckHeuristic`）。
    - `helper/coreapi/system.go` 与 `helper/corehandlers.go`：`ThinkingTranslateTestRequest` 与 `handleTest` 新增可选 `reasoning_effort *string`（`nil` 时沿用已存配置，非 `nil` 含 `""` 时校验并按草稿探测）；`SetSettings` 与 `TestThinkingTranslate` 补齐字段映射并通过 `methods_test.go`。
    - `helper/sessionproto/timeouts.go`：将 `ThinkingTranslateTimeout` 从 `30s` 调整为 **`45 * time.Second`**（同步作用于 `hub/thinking_translate.go` 与 `hub/mobile/routes.go` 的 `bulkMethodTimeouts`，仍不混入 `slowMethods`，保持 `contract_test.go` 契约）。
    - `hub/mobile/state.go:Device` 与 `hub/mobile/testdata/state_android.json` 补齐 `thinking_translate_reasoning_effort` 只读投影。
- **验收**：`helper/sessionproto`、`helper/internal/sysops`、`helper/coreapi`、`hub` 与 `hub/mobile` 单测（含 `-race`）覆盖 `Protocol = 11`、`ThinkingTranslateReasoningEffort` 校验/拒绝 `"max"`/持久化/热更新/试连草稿透传（含显式 `""` 覆盖已存非空值）、`45s` `bulkMethodTimeouts` 与 `TestJSONContractFixtures` 夹具同步；改 `hub/` 前先跑 `hub/scripts/assets.sh`。

## Android 端流式分段翻译与设置

- **现状**：
  - `app/src/main/kotlin/com/dzshzx/zeta/ui/chat/ThinkingDetail.kt:61` 在 `step.running` 时直接短路，且 `ThinkingStepDetail` 对整块思考分别走单个 `StreamingMarkdown` 或 `StaticMarkdown`；`StreamingMarkdownState.kt:75` 的 `shouldPublish` 强依赖追加前缀不变量（`newer.content.startsWith(target.content)`），原地替换前段为中文会破坏增量解析。
  - `app/src/main/kotlin/com/dzshzx/zeta/core/ThinkingTranslation.kt` 的 `THINKING_TRANSLATE_TIMEOUT_MS = 35_000L`、`DEFAULT_MAX_ENTRIES = 256`、`ThinkingTranslationKey` 未含 `reasoningEffort`；`ThinkingTranslateScreen.kt` 暂无思考强度控件。
  - 起点：`app/src/main/kotlin/com/dzshzx/zeta/core/{ThinkingTranslation,CoreCalls,DeviceSettingsStore,EffortLevels}.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/hub/{HubDeviceModels,wire/HubStateWire}.kt`、`app/src/main/kotlin/com/dzshzx/zeta/ui/chat/{ThinkingDetail,ChatItems}.kt`、`app/src/main/kotlin/com/dzshzx/zeta/ui/settings/ThinkingTranslateScreen.kt`、`app/src/main/locales/`。
- **做法**：
  - **Kotlin 镜像切分器与契约锁死（`ThinkingSegmenter.kt`）**：
    - 按 `helper/thinktranslate/segment.go` 相同规则实现纯函数 `splitThinkingSegments(text: String, running: Boolean): List<ThinkingSegment>`，在 JVM 单测 `ThinkingSegmenterTest.kt` 直接加载 `helper/thinktranslate/testdata/segments_golden.json` 逐例断言每个 `Text` / `Separator` / `Passthrough` / `Open` 字节级完全一致。
  - **段级流式状态机与缓存升级（`ThinkingTranslation.kt`、`CoreCalls.kt`）**：
    - `THINKING_TRANSLATE_TIMEOUT_MS` 调整为 **`50_000L`**；`ThinkingTranslatePatch`、`ThinkingTranslateDraft`、`HubDeviceCoreSettings`、`CoreSettingsWire` / `DeviceWire` 补齐 `thinkingTranslateReasoningEffort`；`testThinkingTranslate` 透传 `reasoningEffort`。
    - `ThinkingTranslationStore`：`DEFAULT_MAX_ENTRIES` 由 `256` 提至 **`2048`**（保持 `DEFAULT_MAX_BYTES = 4 MiB`）；`ThinkingTranslationKey` 新增 `reasoningEffort: String`；`reconcileHostSettings` 监听 `reasoningEffort` 变化定向取消该主机在途请求并清陈旧缓存。
    - 围绕 `ThinkingTranslationStore` 封装单思考块**段级流式编排器**（复用每段独立的 LRU 缓存与单飞去重）：
      - **自上而下最多 2 并发**：对所有 `!open && !passthrough` 的闭合正文段按索引 `0, 1, 2...` 推进，同一思考块最多 `2` 段同时在途；
      - **自动翻译 24k 预算**：实时思考步（`step.live == true`，含 `step.running == true` 与结束后）在展开且 `ready` 时自动按序翻译，累计自动翻译正文字符上限维持 **`24,000` runes**，超出预算的后续段保持原文待手动续翻；历史回放步（`!step.live`）不自动发请求，点击「翻译」后走同一自上而下分段流式流程（`manual = true` 绕过 24k 自动上限）；
      - **生命周期取消**：折叠思考块、切走会话、页面遮挡（`occluded`）或退后台（`repeatOnLifecycle(STARTED)` 退出）立即停止派发后续未发出段队列（已译完段保留在 LRU，在途单段按单飞解耦）；
      - **部分失败与单步原文视图**：单段失败仅该段保留原文，已译段保持译文；步级 `showOriginal` 开关存在长生命周期状态中（随配置变更重置），切换可即时在整步「原文 / 已译段译文」间往返。
  - **分段渲染与严格单按钮状态机（`ThinkingDetail.kt`、`ChatItems.kt`）**：
    - 解除 `rememberThinkingTranslationPresentation` 对 `step.running` 的短路（运行中实时流文本经 `liveThinking` 传入）；**折叠态 `ThinkingTailPreview` 与折叠单行预览严格不动、零请求**。
    - `ThinkingStepDetail` 改为外层单个 `TextSelectionContainer` + `Column` 分段渲染：每个已闭合段（`!open`）以稳定 `key` 独立渲染 `StaticMarkdown(tone = MarkdownTone.Thinking)`（直通围栏块、原文模式、未译/失败段渲染原文，已译段渲染译文）；仅 `step.running == true` 时的末尾未闭合段（`open == true`）走 `StreamingMarkdown`，彻底规避追加前缀不变量冲突与全量重解析抖动。
    - **标题行严格单按钮互斥优先级**（从高到低，复用现有 `ThinkingTranslateControl`）：
      1. 存在在途翻译段 → `正在翻译…`（不可点）；
      2. 无在途且存在失败段 → `重试`（点击仅补翻失败段，已成功段直接复用缓存）；
      3. 无在途、无失败且存在超出 24k 自动预算的未翻剩余段 → `继续翻译`（点击以 `manual = true` 续翻剩余段）；
      4. 已有 ≥1 段译文 → `原文` / `译文` 视图切换；
      5. 其余（未译 / 历史回放 / 全跳过） → `翻译`（点击以 `manual = true` 触发分段流式翻译）。
  - **设置页思考强度调节（`ThinkingTranslateScreen.kt`）**：
    - 在「模型」下方新增「思考强度」选择项（复/共用过滤 `max` 的档位列表并前置 `""` 跟随默认，注明默认开启思考的模型可手动设为「关闭思考」或更低强度），遵守 `docs/ui.md` 设置子页信息密度与 `uidlint-budget.txt` 零增长约束；更新 `app/src/main/locales/` 并运行 `go run ./helper/cmd/ktlocales`。
- **验收**：JVM / Robolectric 单测（`ThinkingSegmenterTest`、`ThinkingTranslationTest`、`ThinkingTranslationUiTest`、`ThinkingTranslateSettingsTest`、`HubWireTest`）全绿，覆盖共享 golden 夹具一致性、运行中实时闭合段触发与 `running -> finished` 零重翻、最多 2 并发与 24k 预算截断、折叠/退后台取消队列、部分失败单段重试、单按钮 5 级互斥优先级、分段渲染不触发全量重建及思考强度保存/试连。

## Windows 端流式分段翻译与设置

- **现状**：
  - `windows/internal/ui/chatview/thinking_translate.go:592` 在 `running` 时短路；`ThinkingTranslateKey` 含 `(Backend, TargetLocale, BaseURL, Model, ContentHash)`（刻意不含 `KeyRev`）但未含 `ReasoningEffort`；本地缓存默认 `256` 条 / `4 MiB`。
  - `windows/internal/ui/harnesscfg/host.go` 的 `thinkingTranslateForm` 仅含 4 项（开关、Base URL、API Key、Model）+ 测试连接；`labels.go` 在 `fastgui` 分支已确立思考强度选项与标签函数。
  - 起点：`windows/internal/ui/chatview/{thinking_translate,thinking_translate_test,work}.go`、`windows/internal/ui/harnesscfg/{host,labels,thinking_translate_test}.go`、`windows/internal/locales/`。
- **做法**：
  - **直接复用 `helper/thinktranslate` 权威切分器**：零重复切分实现。
  - **段级流式调度、渲染与严格单按钮（`thinking_translate.go`、`work.go`）**：
    - `ThinkingTranslateConfig` 与 `ThinkingTranslateKey` 新增 `ReasoningEffort`（变更时取消在途并清该主机译文与尝试态；保持 `KeyRev` 仅清失败态不丢有效译文）；`DefaultMaxCacheEntries` 同步随 `thinktranslate.DefaultMaxCacheEntries` 升至 `2048`（保持 `4 MiB`）。
    - `thinkingStepPanel` 解除 `running` 短路，对展开态实时与已完成思考块均执行段级流式调度（自上而下最多 `2` 并发段、单思考块自动翻译 `24,000` runes 预算、会话切换/折叠经 `CancelThinkingTranslations()` 取消后续队列、部分失败仅重试失败段），按段装配 `stepDetailView` 避免整块 18k Markdown 全量重排；折叠态 `collapsedThinkingPreview` 与 `LivePreview()` 维持纯原文零请求。
    - `thinkingTranslateBar` 严格对齐与 Android 一致的**单按钮 5 级互斥优先级**（`正在翻译… > 重试 > 继续翻译 > 原文/译文 > 翻译`）。
  - **主机设置表单思考强度调节（`host.go`、`labels.go`）**：
    - `thinkingTranslateForm` 新增 `reasoningEffort` 字段与下拉选择器（共用 `labels.go` 的 `""` 跟随默认 + `"none".."xhigh"` 选项，剔除 `"max"`），接入 `saveThinkingTranslate` 与 `runThinkingTranslateTest`；补齐 `windows/internal/locales/` 并执行 `go tool mygo generate windows`（改 `hub/` / `windows/` 前先跑 `hub/scripts/assets.sh`）。
- **验收**：`windows/internal/ui/chatview` 与 `windows/internal/ui/harnesscfg` 无头 UI 单测（含 `-race`）覆盖运行中实时流式分段、已完成长块渐进分段、`running -> finished` 零重翻、折叠态零请求、最多 2 并发与 24k 预算、部分失败单段重试、单按钮 5 级优先级、思考强度配置变更定向失效与表单保存/试连，及字面量扫描通过。

## 跨端测试与本机实测验收

- **现状**：
  - 既有仪器测试 `devicetest/src/main/kotlin/com/dzshzx/zeta/devicetest/ThinkingTranslateTest.kt` 已接入 `tools/acceptance`；本机 `~/.config/zeta/settings.json` 现网配置为阿里云 Token Plan `qwen4-35b-a3b`。
  - 起点：`scripts/check.sh`、`devicetest/src/main/kotlin/com/dzshzx/zeta/devicetest/ThinkingTranslateTest.kt`、`tools/acceptance`。
- **做法**：
  - **自动化门禁**：执行 `hub/scripts/assets.sh`、双端词条生成与 `bash scripts/check.sh`（覆盖 Go `-race`、共享 golden 夹具双向测试、Windows 无头 UI 测试、Android JVM/Robolectric 与 `uidlint`）。
  - **模拟器仪器测试闭环**：扩展 `ThinkingTranslateTest.kt` 覆盖运行中流式分段翻译、超长多段渐进翻译、单段失败后单按钮「重试」仅补翻失败段、设置页思考强度选择保存与试连；跑 `tools/devicetest --repeat 3 ThinkingTranslateTest` 验证无抖动并更新 `tools/acceptance` 命中核对。
  - **本机真实生产端点实测（非代码变更）**：在本机 `~/.config/zeta/settings.json` 实测阿里云 Token Plan `qwen4-35b-a3b` 设为 `thinking_translate_reasoning_effort: "none"`（并抽验 `"low"` 与阿里云百炼按量端点探测），端到端复测 18,240 字符 / 49 段超长思维链流式分段翻译耗时、首段响应与完整度（密钥仅留本机 `0o600` 文件，绝不入库/日志）。
- **验收**：全部离线门禁、`ThinkingTranslateTest` 3 连跑与本机真实 18,240 字符样本实机验证全部通过，合入后按 `docs/task/README.md` 删除本文档与对应 `TODO.md` 指针。
