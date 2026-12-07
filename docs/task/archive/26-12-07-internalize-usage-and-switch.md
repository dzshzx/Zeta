# 将用量统计与多工具账号切换内化进 zeta-helper

目标：停止将 `agent-usage` 与 `claude-switch` 作为独立命令行工具分发，把两者的能力（并扩展到 Claude Code、Codex、Antigravity 三家工具）统一收口进 `zeta-helper`，采用单套「订阅等值美元」口径实现跨周期、跨工具可比的用量与额度估算，由 Zeta 统一构建、发版与部署。

## 进度

- [x] 阶段一：基础缺陷修复与底座对齐（见「基础缺陷修复与底座对齐」）
- [x] 阶段二：收口进 `zeta-helper` 与统一多工具账号切换（见「子命令收口与统一多工具账号切换」）
- [x] 阶段三：多工具用量统计与单套订阅等值美元计价（见「多工具用量统计与单套订阅等值美元计价」）
- [x] 阶段四：切换调用方并清理独立分发与文档（见「清理独立分发与文档」）

## 基础缺陷修复与底座对齐

> 并行协调：`helper/codexbridge/stream.go` 与 `docs/task/26-12-07-codex-fixes.md` 触碰同一文件；`helper/accounts/slotstore/store.go` 与 `docs/task/26-12-07-agy-switch-cache-check.md` 触碰同一文件（均须错开修改）。

- **现状**：
  - `helper/accounts/slotstore/store.go` 与 `quota.go` 以整个凭据文件的 SHA-256（`FileFingerprint`）匹配归档槽位并作为 `ds.Plans` 与额度缓存键；且 `Spec.InspectCred` 仅接收 `home` 读取活跃凭据、无法直接识别归档槽位文件的账号身份。`agy` 与 `codex` 后台刷新 OAuth access token 时文件内容变化，导致 `~/.cache/zeta-quota/<prefix>-<fp>.json` 不断产生孤立缓存文件、`ds.Plans` 丢失，在未走刷新回写路径时也会与归档槽位失配，且无法为跨机同步提供稳定账号标识。
  - `cmd/agent-usage/reports.go` 的 `cycleQuota.reference()` 只校验 `*q.used >= referenceMinUsedPercent`，未校验实际参与估算的观测跨度（且 `splitSegments` 首段 `base` 为零值，使 `ratio` 口径算出的 `used` 实为末条读数而非区间跨度），周期中途才开始记录读数时（如 75% → 80% 仅观测 5%）会被误纳入近期参考中位数。
  - `cmd/agent-usage/reading/reading.go` 与 `helper/accounts/quota.go` 解析 Claude `get_usage` 时只读 1% 整数的 `seven_day.utilization`（`accounts.ParseUsage` 也未优先取 `percent_precise`），忽略了 0.1% 精度的 `seven_day.utilization_precise`；同时 `helper/accounts/agy/quota.go`（`bucketToOutRow`）、`helper/accounts/codex/quota.go`（`windowToOutRow`）与 `reading.go`（`roundPercent`）都会将百分比四舍五入到 `0.01%`，从而截断 Antigravity 连续浮点 `remaining_fraction` 的精度，且 `agy/quota.go` 与 `codex/quota.go` 重复定义了 `outUsageRow` 构造与序列化逻辑。
  - `helper/accounts/codex/quota.go` 只解析 `rateLimits.primary` / `secondary`，未解析 `rateLimitsByLimitId`（如 Spark 模型的独立额度桶 `codex_bengalfox`），且缺少按桶区分窗口的 `Scope`；`helper/codexbridge/stream.go` 的 `handleServerNotify` 未处理 `account/rateLimits/updated` 实时推送，`accounts.ApplyEvent` 与 `mergeWindow` 也尚未按桶兼容多窗口及空外层 `status` 更新。
- **做法**：
  - **稳定账号标识**：在 `slotstore.CredInfo` 中增加稳定身份字段 `AccountID`，并在 `slotstore.Spec` 增设基于凭据内容的解析回调（供活跃凭据与 `readSlots` 归档槽位共同调用）——Codex 复用 `helper/accounts/codex/auth.go` 的字节解析取 `tokens.account_id`（API Key 模式回退 key 哈希），Antigravity 在 `helper/accounts/agy/agy.go` 补上提取 `antigravity-oauth-token` 顶层字段 `id_token_email`（缺失时回退文件指纹）。`slotstore` 统一对 `AccountID` 做短哈希作为身份键（与文件变更检测用的 `FileFP` 分离，避免 `syncRefreshedCredLocked` 与 `archiveActiveCredLocked` 因身份键命中而跳过将刷新后的新令牌写回槽位），同时用于槽位匹配、`ds.Plans`（含 `SaveCurrentMeta` 写入路径）、额度缓存键与跨机同步账号 ID；升级切换键名时，先按归档槽位与当前凭据将旧 `FileFingerprint` 键下的 `ds.Plans` 与缓存文件（含 `cachedQuota.Account`）迁至新 `AccountID` 键，再清理历史孤立的 `<prefix>-<fp>.json` 缓存文件。
  - **修复 `reports.go` 观测跨度校验**：`QuotaEstimate` 按首尾实际观测区间记录观测跨度（不能复用 `s.last.used - s.base.used`），`reference()` 改为校验有效观测跨度（`delta` 看 `tickUsed`，`ratio` 看实际观测跨度）不低于阈值。（显式读数精度步长与移除 `allIntegers()` 涉及数据库与同步协议，随阶段三一次落地。）
  - **保留高精度额度读数**：`reading.Parse` 与 `accounts.ParseUsage` 优先读取 `seven_day.utilization_precise` / `percent_precise`；抽取 `agy/quota.go` 与 `codex/quota.go` 共用的额度行构造，去除两处 `0.01%` 截断以保留 `remaining_fraction` 换算后的完整浮点精度（`reading.go` 过渡期内对 `unifiedWindows` 比例换算仍清理二进制浮点尾差，对 `rate_limits.limits` / 精确读数不截断，彻底消除 `allIntegers()` 猜精度留待阶段三）。
  - **补齐 Codex 多桶与实时推送**：`helper/accounts/codex/quota.go` 按确定键序解析 `rateLimitsByLimitId`（含 `codex_bengalfox`），为非默认桶使用 `session_scoped` / `weekly_scoped` 与对应 `Scope` 避免与默认桶互覆或误占 `Headline()`；`helper/codexbridge/stream.go` 收到 `account/rateLimits/updated` 后转译为统一的 `rate_limit_event` 经 `b.Emit` 发出，扩展 `accounts.ApplyEvent`、`mergeWindow` 与 `slotstore.QuotaStore.Event` 支持多桶载荷与有效窗口变更更新，使缓存更新与客户端实时推送沿现有 `conv` → `QuotaSink` → `QuotaStore` → `QuotaWatch` 链路统一完成。
- **验收**：
  - `slotstore` 在 OAuth access token 刷新后仍能将新令牌写回槽位、自动迁移旧 `plan` 与额度缓存、不产生孤立缓存文件，且跨机账号 ID 保持稳定。
  - `reports.go` 确定性单测覆盖「高 `used_percent` 但小观测跨度（含 `ratio` 末条读数高但首尾跨度小）不进参考」。
  - `reading.Parse` / `accounts.ParseUsage` 优先取精确读数、`agy`/`codex` 保留原始精度、Codex `rateLimitsByLimitId` 与 `account/rateLimits/updated` 经 `rate_limit_event` 驱动多桶 `QuotaStore`（不互相覆盖）和 `QuotaWatch` 均通过单测。

## 子命令收口与统一多工具账号切换

> 并行协调：阶段二会触碰 `helper/internal/acctrpc/accounts.go`（与 `docs/task/26-12-07-codex-device-auth.md` 协调，不改动其登录方法签名）及 `helper/internal/harness/codex.go`（与 `docs/task/26-12-07-codex-fixes.md` 错开）；变更 `Zeta/AGENTS.md` 第 8 行红线描述前先征得维护者确认。

- **现状**：
  - `cmd/agent-usage` 与 `cmd/claude-switch` 作为仓根下的两个独立命令行工具维护，安装包不自带；`helper/` 已直接链接 `cmd/agent-usage/reading` 与 `cmd/claude-switch/claudeswitch`，`zeta-helper` 已有 `session-start` 等终端子命令（见 `helper/main.go`）。
  - 命令行侧 `claude-switch` 仅支持 Claude Code；Codex 与 Antigravity 的多账号冷切换、进程占用检查与中转配置已在 `helper/accounts/slotstore`、`codex`、`agy` 中实现并统一收口到 `helper/internal/acctrpc` 的 `Host` 接口，但尚缺终端入口与统一账号切换/会话归属记录。
  - 依赖与体积实测：`helper/go-deps-allowlist.txt` 已含 `github.com/klauspost/compress`，尚未包含 `modernc.org/sqlite` 及其 7 个传递模块（均已在 `cmd/agent-usage/go-deps-allowlist.txt` 中）。实测 `-ldflags="-s -w"` 下当前 `zeta-helper`（`linux/amd64`）为 14 MB（gzip 约 6 MB）、`agent-usage` 为 12 MB（gzip 5.3 MB）；并入纯 Go SQLite 后预计每个架构增加约 3.5～4 MB gzip（APK / MSI / IPA 内嵌双架构合计约 7～8 MB）。
- **做法**：
  - 在 `helper/main.go` 为 `zeta-helper` 增加统一子命令入口：
    - `zeta-helper usage [...]`：承接原 `agent-usage` 用量统计与同步子命令（`status`、`history`、`daily`、`prices`、`segments`、`time`、`sync`、`export`、`import`、`record`、`peer`）。
    - `zeta-helper switch [...]`：统一支持 `claude`、`codex`、`agy` 三家工具的列表、切号、增删号、切中转与 `--json` 输出。
  - 将原 `agent-usage hook session-start` 的账号登记逻辑合并进 `helper/internal/sessions/oneshots.go` 的 `CmdSessionStart`，统一覆盖三家工具：`claudeHarness`、`codexHarness` 与 `agyHarness` 的 `SessionStart` 均取消非 `resume` 过滤（改为在 `SessionStartInfo` 携带 `Release bool` 仅 `source == "resume"` 时释放 Zeta 托管进程），登记失败沿用只写 `stderr`、不污染 `stdout`、退出码保持 `0` 的约定；同步评估移除 `app/src/main/assets/zeta_setup_debian.sh` 与 `README.md` 中的 `"matcher": "resume"` 限制，确保 `startup`/`resume`/`clear`/`compact` 都能登记会话归属。
  - `zeta-helper switch` 复用 `helper/internal/acctrpc` 的 `Host` 接口（或下沉统一 `Host` 接口，保持登录签名不动）驱动 `helper/accounts`、`codex`、`agy` 的同一套状态机、锁机制与状态目录，确保终端切号与 Zeta 客户端账号页行为一致；统一记录三家工具的账号切换与会话归属日志，供多工具用量统计读取。
  - **包落点、去重与构建隔离**：将 `cmd/agent-usage` 与 `cmd/claude-switch` 的实现迁入 `helper/` 下的独立非 `internal` 子包（保持 `helper/usage` 轻量、不引入 SQLite，避免拖累链接它的 `hub/` 与 `windows/`）。迁移时对确实可复用的辅助功能做收口（如由 `helper/atomicfile` 补齐父目录 `syncDir` 替代 `safefile` 与 `reading.writeFileAtomic`），但保留与 `helper/internal/fsutil` 语义不同的严格 `*lineError` 校验、`orderedObject`（`jsonval.go`）及支持可注入 `proc` 根目录与 `exe`/`comm` 识别的进程扫描逻辑（`procs.go`）。阶段四前将 `cmd/agent-usage` 与 `cmd/claude-switch` 缩为保留兼容路由的薄壳：`cmd/agent-usage` 保留 `hook session-start` 与 `version`（保留 `cmd/internal/buildver`）及 `AGENT_USAGE_REMOTE_COMMAND` 过渡兼容；`cmd/claude-switch` 薄壳仅调用迁入的纯标准库 Claude 切号包及 `cmd/internal/buildver`（维持 `cmd/claude-switch/go-deps-allowlist.txt` 零外部依赖）；同步移除 `scripts/check.sh` 中 `helper` 对 `cmd/*` 的反向依赖声明。经维护者确认后同步更新 `AGENTS.md` 第 8 行与 `docs/architecture.md` 的包归属说明。
  - **依赖清单与构建缓存同步**：阶段二更新 `helper/go-deps-allowlist.txt`（补全 `modernc.org/sqlite` 及其 7 个传递模块含 `golang.org/x/sys`）时，同步在 `app/src/main/kotlin/com/dzshzx/zeta/core/about/ThirdParty.kt` 为 8 个 MIT/BSD 模块补全 `copyright`、在 `app/src/main/locales/{zh-Hans,en}.json` 补充 `note` 文案并重跑 `go run ./helper/cmd/ktlocales`、更新 `ThirdParty.kt` 注释与 `THIRD_PARTY.md`（满足 `ThirdPartyTest`；并核查 `hub/scripts/assets.sh` 的许可收集是否需兼容 `LICENSE-3RD-PARTY*`）。在 `app/build.gradle.kts` 的 `configureZetaHub` 中按 `go list -deps ./hub/...` 精确排除 `helper/internal/**` 及 `hub/` 未引用的纯宿主包（保留 `hub`/`client`/`windows` 依赖的共享包），避免阶段三改动触发无关的 `zeta-hub` 交叉编译；实测确认 `zeta-helper` gzip 产物体积增幅在预期范围内。
- **验收**：
  - 在临时 `HOME` 隔离环境下，`zeta-helper usage`、`zeta-helper switch`（三家工具）与 `zeta-helper session-start`（含三家 `startup`/`resume`/`clear`/`compact`）覆盖全部核心场景；原 Go 单测（含 `testdata/`）迁入 `helper/` 对应子包并与 `cmd/internal/buildver`、薄壳兼容测试及 `bash scripts/check.sh`（含 `ThirdPartyTest`）全部通过。
  - 三家工具终端切号与 Zeta 客户端账号页结果一致；存在活跃会话进程时的冷切换拒绝规则通过单测覆盖。

## 多工具用量统计与单套订阅等值美元计价

> 各家订阅倍率均已定案可直接推进；Claude 缓存读暂沿用官方 API 0.05，待后续实测后再调整系数。

- **现状**：
  - 现有统计写死 Claude Code 的 7 天窗口与单一主号假设；`events` 表与 `Event.InputTokens` 按「含缓存总输入」存储，迫使入库预加、计价与传输再扣减；`reports.go` 的 `allIntegers()` 靠读数恰为整数猜测精度，对 `0.1%` 或连续浮点读数在整数点会误出 1% `RatioRange`。
  - 现有 `prices.go` 仅按官方 API 单价计算单层成本，未含订阅倍率与生效期覆盖，且与 `helper/usage/prices.go` 分处两套价目表；Codex 与 Antigravity 的会话日志读取、多额度池建模与多账号归属尚未实现。
  - 跨机同步协议（`transfer.go` 的 `syncVersion = 4`）写死 `limit_id = 'seven_day'`，未传输 `limit_id`、`window_minutes`、读数精度以及多工具账号表，且同步 SQL 按 `limit_id` 过滤请求行。
- **做法**：
  - **统一读数分层与显式精度**：在 `accounts.Window` 补齐 `WindowMinutes`、`LimitID` 与精度步长（如 `1`、`0.1`、连续浮点 `0`）；将 `reading` 收口为纯结构化读数记录器（接收 `(工具, 账号, limit_id, window_minutes, used_percent, resets_at, step)`，按 `(工具, 账号, limit_id, window_minutes)` 拆分 `.state` 并兼容缺省字段的历史 `rate-limits*.jsonl` 行），由 `accounts.QuotaStore` 与 `slotstore.QuotaStore` 在 `Usage` / `Event` 保存快照时统一写入读数日志；CLI `usage record` 保留外层 `rate_limit_event` 解包与 `ErrNotReading` 校验，再复用 `accounts.ParseUsage` / `ApplyEvent` 交 `reading` 落盘，消除多套额度解析器。由于同一 `limit_id`（如 `codex`、`claude_gpt`）下含 `5h` 与 `weekly` 窗口，而 `CycleIndex` 按 `(source, limit_id, resets_at)` 归并周期，因此读数入库仅记周限周期（或将不同窗口粒度拆分为独立 `limit_id` 避免污染周期）。读数表与 `reports.go` 显式携带步长，移除 `allIntegers()` 猜精度逻辑，仅在步长 > 0 时按 `[used, used+step)` 计算 `RatioRange`。
  - **多工具多池与正交 token 模型**：解除 `discoverAccounts` 对 `seven_day` 与 `claude-switch` 账号名的硬编码，明确不会与 Claude 账号名（如允许命名为 `codex`/`agy`）及 `account.Valid` 字符集冲突，在跨机同步中以 `(tool, AccountID)` 稳定账号标识映射本地槽位，按 `(工具, 账号, limit_id)` 组织周期与额度估算（Claude `seven_day`、Codex `codex` 与 `codex_bengalfox`、Antigravity `gemini` 与 `claude_gpt`）。将 `events` 表与 `Event` 结构体直接对齐为 5 类正交 token（`fresh_input_tokens`、`cached_input_tokens`、`cache_write_5m_tokens`、`cache_write_1h_tokens`、`output_tokens` 及作辅助展示的 `reasoning_tokens`——与 `agystore`/`codexstore`/`helper/usage` 口径一致：其中 `agystore` 的 `OutputTokens` 已包含 `ThoughtTokens`，仅在为 0 时回退取 `ThoughtTokens`，`reasoning_tokens` 不与 `output_tokens` 重复计价），长上下文阈值与上下文分桶通过 `Event.TotalInputTokens()` 派生，消除全链路加减往返。
  - **单套订阅等值美元计价**：抽离共享的模型名归一与基础单价/倍率定义（不引入 SQLite/zstd，保留在 `configureZetaHub` 编译输入内），供 `helper/usage/prices.go` 与统计包统一共用；按 5 类正交 token 乘以「带生效日期的官方单价 × 订阅倍率/覆盖表」一步算出订阅等值美元，直接用于跨周期、跨工具对比与额度估算：
    - **Antigravity**：Gemini 组 Neon ×1、Hydrogen ×1（含 `hydrogen-tiered`；`flash-worker` 未测暂按 ×1）、Carbon ×3（2026-12-01 起，此前 ×1.5）；Claude/GPT 组独立额度池。
    - **Codex**：standard 档各模型按官方 API 价 ×1（订阅 credit 25× 全局缩放约去）；订阅免长上下文加价（`LongContextPremium = false`）与缓存写入费（`cache_write = 0`）；ChatGPT 登录下自动审批免费；6/6.1 代模型 `fast` 档按 ×2.5 计；Spark 模型归独立桶 `codex_bengalfox`。
    - **Claude Code**：模型倍率以 Opus 5.5 ×1 为基准定为 **Opus 5.5 ×1、Sonnet 5.5 ×1.35、Fable 5.2 ×1.75**；缓存读系数暂按官方 API 0.05（社区反馈约 0.031 vs API 0.05，真实会话中缓存读占输入 80%～95%，后续实测后通过 `cached_input` 系数项更新）。区分「请求记账/跨机同步」与「订阅额度池统计」两层：`tier = "fast"` 正常入库 `events` 并全量同步（保留日报、分段统计与价格），额度池维度显式标记为非订阅池（如 `extra_usage`），周期报告与额度估算仅聚合订阅池。
    - 在仓内文档完整记录各家价格页来源、订阅倍率实测依据与生效日期（并标明 Claude 缓存读权重待实测）。
  - **按顺序接入日志与账号归属**：
    1. Codex 日志读取：导出或封装复用 `helper/codexstore` 的 `ListedTranscriptFiles`、`ParseTranscriptPath`、`openRollout`（支持 `.jsonl` 与 `.jsonl.zst`；对不可 `Seek` 的 `.zst` 采用解压行位点或全量扫描）、`normalizeCodexTokens` 与 `tokenDelta`，补充 `archived_sessions` 扫描、`thread_settings_applied` 的 `service_tier` 提取、消息去重键与 `reasoning_tokens` 归集。
    2. Antigravity 日志读取：在 `helper/agystore` 导出覆盖顶层与 `invoke_subagent` / `/swarm` 后代会话的步骤迭代器，复用 `readSteps`、`NormalizeUsage`、`isInternalWorkerModel` 与 `ReadZetaMeta` 归因逻辑并接入多额度池。
    3. 接入 Codex 与 Antigravity 的多账号归属（读取阶段二统一的切换与会话归属日志）。
  - **旧库处理与同步协议升级**：
    - 升级数据库 `PRAGMA user_version` / schema 版本时直接删除旧 `usage.db`（含 `-wal`/`-shm`）并从本地日志与读数文件重建，不维护旧口径迁移分支；新库生成空版本向量，下次 `sync` 会自动从对端补拉远端历史。
    - 跨机同步协议 `syncVersion` 从 `4` 升至 `5`，在传输帧中携带 `limit_id`、`window_minutes`、读数精度步长、多工具稳定账号 ID 映射与全量请求（不再按 `limit_id` 过滤），避免与旧版混传。
- **验收**：
  - 三家工具（含 `agy` 子代理与 `codex` `.jsonl.zst`）日志入库、5 类正交 token 存储、单套订阅等值美元折算（含 Codex 免长上下文/免写缓存/fast 2.5×、Claude 已定案模型倍率与暂定 0.05 缓存读及 `fast` 非订阅池隔离、agy Carbon 3×）、显式步长读数（0.1%/连续精度恰为整数时不误出 1% `RatioRange`）、多额度池周期估算、多账号拆分（含同名槽位跨机对齐）与 `syncVersion = 5` 跨机增量同步均通过确定性单测；JSON 与 `--text` 报表口径一致。
  - 各家价格来源、生效日期、已定案倍率实测依据与 Claude 缓存读待实测状态完整写入仓内文档。

## 清理独立分发与文档

- **现状**：仓根保留 `cmd/agent-usage`、`cmd/claude-switch`（阶段二后仅作薄壳）与 `cmd/internal/buildver`，`scripts/check.sh` 含对应目录检查与依赖白名单，`build.gradle.kts`、`app/build.gradle.kts` 与 `hub/scripts/assets.sh` 仍引用 `cmd` 路径，`tools/acceptance`、`hub/claudecfg/cfgtest/cfgtest.go`、`client/hostlink/main_test.go`、`windows/internal/ui/about/about_test.go` 仍校验或遍历 `cmd/`；`README.md`、`AGENTS.md`、`docs/architecture.md`、`docs/core.md`、`docs/claude-protocol.md` 及部分源码注释仍按两个独立命令行工具编写；外部调用方（终端 `SessionStart` hook、状态栏读数上报、定时同步任务与 `sync` 默认对端命令）仍指向旧入口。
- **做法**：
  - 将外部调用方（shell hook、状态栏读数上报、定时同步任务、`sync` 对端命令切至 `~/.cache/<ZETA_NAME>/bin/zeta-helper-<版本>` 与 `usage peer`，以及远程主机与手机端入口）全部切换为 `zeta-helper`（或由常驻 `zeta-helper` 托管）。
  - 确认全仓及各运行环境无旧入口引用后，删除 `cmd/agent-usage`、`cmd/claude-switch`、`cmd/internal/buildver`；同步移除 `scripts/check.sh`（`main_dirs`/`main_pkgs` 与依赖检查）、`build.gradle.kts`（`helperBuild` 路径）、`hub/scripts/assets.sh`（`cmd` 路径与注释）、`app/build.gradle.kts`（`cmdDir` 与 `zetaHelper` 源码输入）、`tools/acceptance`（`cmd/*` 规则）、`.gitignore` 对应构建产物规则，以及 `hub/claudecfg/cfgtest/cfgtest.go`、`client/hostlink/main_test.go`、`windows/internal/ui/about/about_test.go` 中读取 `cmd/` 目录的 `testinput.Tree` 调用。
  - 同步更新 `README.md`、`AGENTS.md`、`docs/architecture.md`、`docs/core.md`、`docs/claude-protocol.md` 及相关过时注释，移除独立 `cmd/` 分发说明。
- **验收**：`bash scripts/check.sh` 全部通过；仓内不再存在独立 `cmd/` 分发入口与过时文档引用；主机与手机侧仅部署 `zeta-helper` 即可提供完整的账号切换、用量统计与跨机同步能力。
