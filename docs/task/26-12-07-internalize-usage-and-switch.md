# 将用量统计与多工具账号切换内化进 zeta-helper

目标：停止将 `agent-usage` 与 `claude-switch` 作为独立命令行工具分发，把两者的能力（并扩展到 Claude Code、Codex、Antigravity 三家工具）统一收口进 `zeta-helper`，采用单套「订阅等值美元」口径实现跨周期、跨工具可比的用量与额度估算，由 Zeta 统一构建、发版与部署。

## 进度

- [ ] 阶段一：基础缺陷修复与底座对齐（见「基础缺陷修复与底座对齐」）
- [ ] 阶段二：收口进 `zeta-helper` 与统一多工具账号切换（见「子命令收口与统一多工具账号切换」）
- [ ] 阶段三：多工具用量统计与单套订阅等值美元计价（见「多工具用量统计与单套订阅等值美元计价」）
- [ ] 阶段四：切换外部调用方并清理独立分发与文档（见「清理独立分发与文档」）

## 基础缺陷修复与底座对齐

> 本阶段无实验阻塞，可立即开工。仅 `codexbridge/stream.go` 一处与 `docs/task/26-12-07-codex-fixes.md` 触碰同一文件，修改时错开即可；`26-12-07-codex-fixes.md` 不再作为本任务的整体前置。

- **现状**：
  - `helper/accounts/slotstore/store.go` 与 `quota.go` 以整个凭据文件的 SHA-256（`FileFingerprint`）作为槽位与额度缓存键。`agy` 与 `codex` 后台刷新 OAuth access token 时文件内容变化，导致 `~/.cache/zeta-quota/<prefix>-<fp>.json` 不断生成孤立缓存文件（实测本机已累积 60 份 `agy-<fp>.json` + 1 份 `agy.json`，共 61 份）、`ds.Plans` 丢失，也无法为跨机 `usage sync` 提供稳定的账号编号。
  - `cmd/agent-usage/reports.go` 存在两个现成缺陷：
    1. `cycleQuota.reference()` 只校验 `*q.used >= referenceMinUsedPercent`，未校验实际参与估算的观测跨度（`delta` 口径的 `tickUsed` 或 `ratio` 口径的段内总增量），周期中途才开始记录读数时（如 75% → 80% 仅观测 5%）会被误纳入近期参考中位数。
    2. `allIntegers()` 靠读数是否恰为整数来猜测读数精度，对 `0.1%` 精度的 Claude `utilization_precise` 或连续小数的 `agy` `remaining_fraction`，只要读数恰好落在整数值上就会误判为 1% 取整并生成错误的 `[used, used+1)` `RatioRange`。
  - `cmd/agent-usage/reading/reading.go` 解析 Claude `get_usage` 时先读 1% 整数的 `seven_day.utilization`，完全忽略了 0.1% 精度的 `seven_day.utilization_precise`；同时 `reading.go` 的 `roundPercent` 与 `helper/accounts/agy/quota.go` 的 `bucketToOutRow` 都会把百分比四舍五入到 `0.01%`（2 位小数），会截断 Antigravity 连续浮点 `remaining_fraction` 的精度并导致 `reading.Next` 漏记 `< 0.005%` 的单次变化；且 `reading` 包写死单窗口 `seven_day` 与 `claude-switch` 账号，无法承接 Codex 与 Antigravity 的多额度池读数。
  - `helper/accounts/codex/quota.go` 只解析 `rateLimits.primary` / `secondary`，未解析 `rateLimitsByLimitId`（如 Spark 模型的独立额度桶 `codex_bengalfox`）；`helper/codexbridge/stream.go` 的 `handleServerNotify` 未处理 `account/rateLimits/updated` 实时推送。
- **做法**：
  - **稳定账号标识**：改造 `slotstore`，按各工具实测已核实的稳定身份字段生成账号标识——Codex 取 `~/.codex/auth.json` 的 `tokens.account_id`（API Key 模式退回 key 哈希），Antigravity 取 `~/.gemini/antigravity-cli/antigravity-oauth-token` 的顶层字段 `id_token_email`——替代易变的整文件哈希作为额度缓存键、`ds.Plans` 键与跨机同步账号 ID，并清理历史孤立的 `<prefix>-<fp>.json` 缓存文件。
  - **修复 `reports.go` 估算缺陷**：
    - `QuotaEstimate` 记录实际观测跨度，`reference()` 改为校验有效观测跨度（`delta` 看 `tickUsed`，`ratio` 看各段增量之和）不低于阈值。
    - 读数模型显式携带精度/步长（如 1%、0.1%、连续浮点 `0`），移除 `allIntegers()` 猜精度逻辑，仅在步长 > 0 时按 `[used, used+step)` 计算 `RatioRange`。
  - **扩展 `reading` 包并保留连续精度**：Claude `get_usage` 解析改为优先读取 `seven_day.utilization_precise`；`helper/accounts/agy/quota.go` 保留 `remaining_fraction` 换算后的完整浮点精度（避免提前四舍五入到 `0.01%`），`reading.go` 不再对连续浮点读数做 `roundPercent` 两位小数截断；解除 `seven_day` 与 `claude-switch` 硬编码，支持 `(工具, 账号, limit_id, window_minutes, 精度)`，并接入 `agy.QueryUsageJSON` 与 Codex 读数写入。
  - **补齐 Codex 多桶与实时推送**：`helper/accounts/codex/quota.go` 解析 `rateLimitsByLimitId`（含 `codex_bengalfox`）；`helper/codexbridge/stream.go` 处理 `account/rateLimits/updated` 并同步更新额度缓存与读数日志。
- **验收**：
  - `slotstore` 在 OAuth access token 刷新后不产生新缓存文件、不丢失 `plan`，且跨机账号 ID 保持稳定。
  - `reports.go` 补充确定性单测覆盖「高 `used_percent` 但小 `tickUsed` 不进参考」「0.1%/连续精度恰为整数时不误出 1% `RatioRange`」。
  - `reading.Parse` 优先取 `utilization_precise` 及多工具多池读写通过单测；Codex `rateLimitsByLimitId` 与 `account/rateLimits/updated` 通过模拟推送单测。

## 子命令收口与统一多工具账号切换

> 本阶段可与阶段一完成后立即推进，无实验阻塞。

- **现状**：
  - `cmd/agent-usage` 与 `cmd/claude-switch` 当前作为仓根下的两个独立命令行工具维护，安装包不自带，需外部单独编译与分发；`helper/` 已直接链接 `cmd/agent-usage/reading` 与 `cmd/claude-switch/claudeswitch`，`zeta-helper` 也已有 `session-start` 等终端子命令（见 `helper/main.go`）。
  - 命令行侧 `claude-switch` 仅支持 Claude Code；Codex 与 Antigravity 的多账号冷切换、进程占用检查与中转配置已在 `helper/accounts/slotstore`、`codex`、`agy` 中实现，但仅暴露给客户端 RPC，缺少终端入口与统一账号切换/会话归属记录。
  - 依赖与体积实测：`helper/go-deps-allowlist.txt` 已含 `github.com/klauspost/compress`，尚未包含 `modernc.org/sqlite` 及其 7 个传递模块（均已在 `cmd/agent-usage/go-deps-allowlist.txt` 中）。实测 `-ldflags="-s -w"` 下当前 `zeta-helper` 为 14 MB（gzip 6.05 MB）、`agent-usage` 为 12 MB（gzip 5.30 MB）；并入纯 Go SQLite 后预计每个架构增加约 3.5～4 MB gzip（APK/MSI 内嵌双架构合计约 7～8 MB）。
- **做法**：
  - 在 `helper/main.go` 为 `zeta-helper` 增加统一子命令入口：
    - `zeta-helper usage [...]`：承接原 `agent-usage` 全部子命令（`status`、`history`、`daily`、`prices`、`segments`、`time`、`sync`、`export`、`import`、`record`、`peer`）。
    - `zeta-helper switch [...]`：统一支持 `claude`、`codex`、`agy` 三家工具的列表、切号、增删号、切中转与 `--json` 输出。
  - 将原 `agent-usage hook session-start` 的账号登记逻辑合并进现有的 `zeta-helper session-start`，使终端 `SessionStart` hook 只需调用一个入口。
  - `zeta-helper switch` 直接复用 `helper/accounts`、`helper/accounts/codex`、`helper/accounts/agy` 的状态机、锁机制与状态目录，确保终端切号与 Zeta 客户端账号页读写完全同一份状态；统一记录三家工具的账号切换与会话归属日志，供多工具用量统计读取。
  - 将 `cmd/agent-usage` 与 `cmd/claude-switch` 的实现迁入 `helper/` 内部包，更新 `helper/go-deps-allowlist.txt` 并实测确认 `zeta-helper` gzip 产物体积增幅在可接受范围内。
- **验收**：
  - 在临时 `HOME` 隔离环境下，`zeta-helper usage`、`zeta-helper switch`（三家工具）与 `zeta-helper session-start` 覆盖原全部核心场景，原有 Go 单测全部迁移并通过。
  - 三家工具终端切号与 Zeta 客户端账号页结果完全一致；存在活跃会话进程时的冷切换拒绝规则通过单测覆盖。

## 多工具用量统计与单套订阅等值美元计价

> 代码框架、Codex、Antigravity 与 Claude 模型倍率（Opus 5.5 ×1、Sonnet 5.5 ×1.35、Fable 5.2 ×1.75）均已定案，可直接推进；Claude **缓存读权重**需另做一轮实测后再定稿（落表前先沿用官方 API 0.05 并在文档标明待实测）。

- **现状**：
  - 现有统计写死 Claude Code 的 7 天窗口与单一主号假设；Codex 与 Antigravity 的会话日志读取、多额度池建模与多账号归属尚未实现。
  - 跨机同步协议（`transfer.go` 的 `syncVersion = 4`）写死 `limit_id = 'seven_day'`，未传输 `limit_id`、`window_minutes`、读数精度以及多工具账号表。
  - 计价口径已由维护者确认收敛为**单套「订阅等值美元」计价**，不再拆分为「API 美元」与「订阅扣减」两层、也不引入独立的「基准模型」概念；历史旧库数据因旧口径本来不准，直接丢弃按新口径从日志重算。
- **做法**：
  - **多工具多池建模**：解除 `discoverAccounts` 写死 `seven_day` 与 `claude-switch` 账号名规则的限制，按 `(工具, 账号, limit_id)` 组织周期与额度估算（如 Claude `seven_day`、Codex `codex` 与 `codex_bengalfox`、Antigravity `gemini` 与 `claude_gpt`）。
  - **单套订阅等值美元计价**：按 5 类 token（`fresh_input`、`cached_input`、`cache_write_5m`、`cache_write_1h`、`output`，其中推理 token 按各家规则归入 `output`）乘以「带生效日期的官方单价 × 订阅倍率/覆盖表」一步算出订阅等值美元，直接用于跨周期、跨工具对比与额度估算：
    - **Antigravity**：Gemini 组 Neon ×1、Hydrogen ×1（含 `hydrogen-tiered`；`flash-worker` 未测暂按 ×1）、Carbon ×3（2026-12-01 起，此前 ×1.5）；Claude/GPT 组独立额度池。已核实 `helper/agystore/transcript.go`（`NormalizeUsage`）中 `step.InputTokens` 为**已扣除 `CacheReadTokens` 的未缓存新输入**、`OutputTokens` 已包含 `ThoughtTokens`（为 0 时回退用 `ThoughtTokens`）；而 `prices.go` 的 `Event.InputTokens` 为总输入且会再扣减 `CachedInputTokens`，因此入库构造 `Event` 时必须将 `Event.InputTokens` 设为 `inTok + cacheRead`，避免重复扣减。
    - **Codex**：standard 档各模型按官方 API 价 ×1（订阅 credit 25× 缩放为全局常数，在美元估算中约去）；订阅免长上下文加价（`LongContextPremium = false`）与缓存写入费（`cache_write = 0`）；ChatGPT 登录下自动审批免费；6/6.1 代模型 `fast` 档按 ×2.5 计；Spark 模型归独立桶 `codex_bengalfox`。
    - **Claude Code**：`tier = "fast"` 不占订阅额度（走按量额外用量），在入库时不分配 `seven_day` `limit_id`（或直接从订阅额度统计中排除）；模型倍率已按纯新输入实测与社区数据综合定案（以 Opus 5.5 ×1 为基准）：**Opus 5.5 ×1、Sonnet 5.5 ×1.35、Fable 5.2 ×1.75**；**缓存读权重缺口**（社区反馈约 0.031 vs API 0.05，而真实会话缓存读占输入 80%～95%）单列后续实测，测完后通过 `cached_input` 系数项落表。
    - 在仓内文档完整记录各家价格页来源、订阅倍率实测依据与生效日期。
  - **按顺序接入日志与账号归属**：
    1. Codex 日志读取（参考历史 `toolbox` `82b1b51^` 实现，识别 `thread_settings_applied` 的 `service_tier` 与去重键）。
    2. Antigravity 日志读取（复用 `helper/agystore` 解析能力，接入多额度池）。
    3. 接入 Codex 与 Antigravity 的多账号归属（读取上一节统一的切换与会话归属日志）。
  - **旧库处理与同步协议升级**：
    - 升级数据库 `PRAGMA user_version` / schema 版本时直接删除旧 `usage.db`（含 `-wal`/`-shm`）并从本地日志与读数文件重建，不维护旧口径迁移分支；新库生成空版本向量，下次 `sync` 会自动从对端补拉远端历史。
    - 跨机同步协议 `syncVersion` 从 `4` 升至 `5`，在传输帧中携带 `limit_id`、`window_minutes`、读数精度及多工具稳定账号 ID 映射，避免与旧版混传。
- **验收**：
  - 三家工具的日志入库、单套订阅等值美元折算（含 Codex 免长上下文/免写缓存/fast 2.5×、Claude 排除 fast 且 Opus ×1 / Sonnet ×1.35 / Fable ×1.75、agy Carbon 3×）、多额度池周期估算、多账号拆分与 `syncVersion = 5` 跨机增量同步均通过确定性单测；JSON 与 `--text` 报表口径一致。
  - Claude 模型倍率（纯输入实测）与后续缓存读实测数据全部核对落表并在仓内文档留证。

## 清理独立分发与文档

- **现状**：仓根 `cmd/agent-usage`、`cmd/claude-switch`、`cmd/internal/buildver`、`scripts/check.sh` 中的独立依赖检查，以及 `README.md`、`AGENTS.md`、`docs/architecture.md`、`docs/core.md` 均按「两个可独立分发的命令行工具」编写；外部环境（终端 `SessionStart` hook、状态栏读数写入、定时同步任务、多机部署脚本）仍直接依赖独立二进制或 `go install` 路径。
- **做法**：
  - 将外部调用方（shell hook、状态栏读数上报、定时同步任务、远程主机与手机端部署脚本）全部切换为调用 `zeta-helper` 对应子命令（或由常驻 `zeta-helper` 托管）。
  - 确认 `~/workspace` 全仓及本机/远端环境无残留引用后，删除 `cmd/agent-usage`、`cmd/claude-switch`、`cmd/internal/buildver` 及 `scripts/check.sh` 中对应的独立构建与依赖检查项。
  - 同步更新 `README.md`、`AGENTS.md`、`docs/architecture.md`、`docs/core.md` 及第三方依赖清单（`core/about/ThirdParty.kt`、`THIRD_PARTY.md`）；归档原独立说明页仓库，不再保留独立分发说明。
- **验收**：`bash scripts/check.sh` 全部通过；仓内不再存在独立 `cmd/` 分发入口与过时文档引用；主机与手机侧只需部署 `zeta-helper` 即可提供完整的账号切换、用量统计与跨机同步能力。
