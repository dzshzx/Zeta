# 用量计价口径、官方价格来源与订阅倍率依据

`helper/usage` 提供跨周期、跨工具可比的统一计价基础，采用单套「订阅等值美元」口径：以官方 API 基础单价乘以各工具的订阅倍率与免除规则，一步折算每次请求的等值美元；各周期「每美元对应百分点」由周期实测金额与有效观测跨度现算，不在代码里写死汇率。

## 统一计价原则

- **5 类正交 token**：请求统一拆分为 `fresh_input_tokens`、`cached_input_tokens`、`cache_write_5m_tokens`、`cache_write_1h_tokens` 与 `output_tokens` 五项互不重叠的计价 token；`reasoning_tokens`（思考 token）仅作辅助展示，不与 `output_tokens` 重复计价。
- **单套订阅等值美元**：不再维护「API 原价」与「订阅折算价」双层金额，所有报表、按日趋势、分段统计与额度估算共用同一套订阅等值美元，由 `helper/usage` 导出模型名归一、基础单价查询、额度池归属与订阅折算规则（详见 `helper/usage/prices.go` 与 `helper/usage/subscription.go`）。
- **倍率取同窗口成对对比**：不同模型在官方 API 单价之外的订阅消耗比例（如 Claude Sonnet 5.5、Fable 5.2 或 Antigravity Carbon）只在同周期、同窗口内成对实测比较后定案，用于对齐同一订阅池内的相对消耗权重。

---

## Claude Code (`claude`)

### 官方价格来源与基础单价

- **来源**：Anthropic 官方定价页 `https://platform.claude.com/docs/en/about-claude/pricing.md`（标准价格表与 Fast mode 表）。
- **缓存写入**：5 分钟缓存写为输入价 `1.25×`，1 小时缓存写为输入价 `2×`。
- **缓存读取**：`Opus 5.5` / `Sonnet 5.5` 官方 API 为 `0.05×` 输入价，`Fable 5.2` / `Mythos 5.2` / `Fable 5.1` / `Mythos 5.1` 为 `0.025×`，其余旧系（如 `4.x` / `5.0`）为 `0.1×`。
- **长上下文**：`Claude 4.6` 及以上模型（`Haiku 5.5` 除外）全上下文按标准价；`Haiku 5.5` 总输入超过 `100,000` tokens 时按高档单价（`$0.50 / $0.05 / $2.50`）。

| 模型（归一 ID） | 输入（$/MTok） | 缓存读（$/MTok） | 5m 写 / 1h 写（$/MTok） | 输出（$/MTok） |
|---|---:|---:|---:|---:|
| `claude-fable-5-2` / `claude-mythos-5-2` | 8.00 | 0.20 | 10.00 / 16.00 | 40.00 |
| `claude-fable-5-1` / `claude-mythos-5-1` | 10.00 | 0.25 | 12.50 / 20.00 | 50.00 |
| `claude-fable-5` / `claude-mythos-5` | 10.00 | 1.00 | 12.50 / 20.00 | 50.00 |
| `claude-opus-5-5` | 4.00 | 0.20 | 5.00 / 8.00 | 20.00 |
| `claude-opus-5` / `4-8` / `4-7` / `4-6` / `4-5` | 5.00 | 0.50 | 6.25 / 10.00 | 25.00 |
| `claude-opus-4-1` / `claude-opus-4` | 15.00 | 1.50 | 18.75 / 30.00 | 75.00 |
| `claude-sonnet-5-5` | 2.00 | 0.10 | 2.50 / 4.00 | 10.00 |
| `claude-sonnet-5` | 2.00 | 0.20 | 2.50 / 4.00 | 10.00 |
| `claude-sonnet-4-6` / `4-5` / `4` | 3.00 | 0.30 | 3.75 / 6.00 | 15.00 |
| `claude-haiku-5-5`（≤100K / >100K） | 0.10 / 0.50 | 0.01 / 0.05 | 0.125 / 0.20 · 0.625 / 1.00 | 0.50 / 2.50 |
| `claude-haiku-4-5` | 1.00 | 0.10 | 1.25 / 2.00 | 5.00 |

### 已定案订阅倍率与实测依据

- **额度池拆分**：标准请求归入订阅池 `seven_day`（`InSubscriptionPool = true`）；`tier = "fast"` 模式走额外用量，归非订阅池 `extra_usage`（`InSubscriptionPool = false`），按官方 API fast `2×` 计美元，计入日报、分段统计与跨机同步，但不进入订阅池周期额度估算。
- **社区对照参考**：社区测算 Fable 5.2 约 `1.75×`、Sonnet 5.5 约 `1.38×`，缓存读权重约 `0.031`。
- **跳格边界分段法实测**（跨度 `0.2%`、0 缓存条件下测得单格等值消耗）：
  - `Opus 5.5`：`$1.636 / 0.1%`（基准 `×1`）；重新测试中曾测得 `$1.233 / 0.1%`（疑似受时段费率切换影响）。
  - `Sonnet 5.5`：`$1.211 / 0.1%`（相对 Opus 5.5 约 `1.35×`）。
  - `Fable 5.2`：`$1.013 / 0.1%`（相对 Opus 5.5 约 `1.62×`；结合社区参考与实测区间定案为 `1.75×`）。
  - **入口差异验证**：`cli` 与 `sdk-cli` 不存在传闻的 `1.25×` 加成（实测比值 `0.96 ～ 0.98`），两者按同一口径计价。
- **已定案倍率**（以 `Opus 5.5 = 1` 为基准）：
  - `claude-opus-5-5`：`×1`
  - `claude-sonnet-5-5`：`×1.35`
  - `claude-fable-5-2`：`×1.75`
  - 其余模型默认：`×1`
- **待实测项（缓存读权重）**：
  - 真实会话中缓存读通常占总输入 token 的 `80% ～ 95%`，对总额度敏感度高。目前暂沿用官方 API 缓存读口径（`5.5` 系 `0.05×`、`5.2` 系 `0.025×`、旧 `4.x` 系保留 `0.1×`），`SubscriptionRule.CachedInputFactor` 已独立可配，待后续基于真实多轮长会话实测后更新系数。

---

## Codex (`codex`)

### 官方价格来源与基础单价

- **来源**：OpenAI 官方定价页 `https://developers.openai.com/api/docs/pricing.md`。
- **模型下架与单价修正**：
  - `gpt-5.6-sol` 已于 `2026-12-02` 下架；下架前价格按实测修正为 **`5 / 0.5 / 30`**（输入 / 缓存读 / 输出，美元/百万 token，非早期促销价 `4 / 0.4 / 20`）。
  - `gpt-5.2-codex`、`gpt-5.1-codex`、`gpt-5-codex` 沿用同代 `gpt-5.2`、`gpt-5.1`、`gpt-5` 公开单价；`codex-auto-review` 归一至 `gpt-5.4`。
  - `gpt-5.3-codex-spark`（`codex_bengalfox` 独立桶）在官方 API 价目表无公开单价，暂保留空单价不强行估算。

| 模型（归一 ID） | 输入（$/MTok） | 缓存读（$/MTok） | 输出（$/MTok） |
|---|---:|---:|---:|
| `gpt-6.2-astra` | 8.00 | 0.40 | 40.00 |
| `gpt-6.2-sol` | 2.00 | 0.10 | 10.00 |
| `gpt-6.1-sol` | 2.00 | 0.10 | 10.00 |
| `gpt-6.1-terra` | 1.00 | 0.05 | 5.00 |
| `gpt-6-astra` | 10.00 | 1.00 | 50.00 |
| `gpt-6-sol` | 2.00 | 0.20 | 10.00 |
| `gpt-6-luna` | 0.10 | 0.01 | 0.50 |
| `gpt-6-cyber` | 20.00 | 2.00 | 100.00 |
| `gpt-5.6-sol`（2026-12-02 下架前） | 5.00 | 0.50 | 30.00 |
| `gpt-5.6-terra` | 2.00 | 0.20 | 12.00 |
| `gpt-5.6-luna` | 0.20 | 0.02 | 1.20 |
| `gpt-5.6-cyber` / `gpt-5.5-cyber` | 12.50 | 1.25 | 75.00 |
| `gpt-5.5` | 5.00 | 0.50 | 30.00 |
| `gpt-5.4` | 2.50 | 0.25 | 15.00 |
| `gpt-5.4-mini` | 0.75 | 0.075 | 4.50 |
| `gpt-5.4-nano` | 0.20 | 0.02 | 1.25 |
| `gpt-5.3-codex` / `gpt-5.2-codex` / `gpt-5.2` | 1.75 | 0.175 | 14.00 |
| `gpt-5.1` / `gpt-5.1-codex` / `gpt-5` / `gpt-5-codex` | 1.25 | 0.125 | 10.00 |
| `gpt-5-mini` | 0.25 | 0.025 | 2.00 |
| `gpt-5-nano` | 0.05 | 0.005 | 0.40 |
| `gpt-4.1` / `o3` | 2.00 | 0.50 | 8.00 |
| `o4-mini` | 1.10 | 0.275 | 4.40 |

### 已定案订阅规则

- **25× credit 全局缩放约去**：订阅 credit 对 standard 档各模型等比缩放，取相对等值美元时约去全局常数，standard 档直接按官方 API 单价 `×1`。
- **免长上下文加价**：订阅扣减不受 `>272K` 长上下文加价影响（`LongContextPremium = false`），长会话一律按短上下文单价计。
- **免缓存写入费**：Codex 订阅对缓存写入不额外扣费（`CacheWriteFactor = 0`）。
- **ChatGPT 登录自动审批免费**：自动审批发起的请求在 `autoApproved = true` 时费用归零（`FreeWhenAutoApproved = true`）。
- **6 / 6.1 代 `fast` 档倍率**：`gpt-6*` / `gpt-6.1*` 在 `fast`（或 `priority`）档按 **`×2.5`** 计（官方 API 为 `2×`）；`gpt-5.5` fast 按 `2.5×`、`gpt-5-mini` fast 按 `1.8×`，其余 Codex 模型 fast 按 `2×`。
- **多额度桶**：Spark 模型（`gpt-5.3-codex-spark`）归独立额度桶 `codex_bengalfox`，其余模型归默认桶 `codex`。

---

## Antigravity (`agy`)

### 额度池与基础单价

- **双独立额度池**：Antigravity 将请求拆分为 `gemini`（Gemini 系列与 Orchestrator）和 `claude_gpt`（运行于 Antigravity 下的 Claude / GPT 模型）两个独立额度池，分开统计周期与估算总额度。
- **读数精度**：`agy usage --json` 返回连续浮点 `remaining_fraction`（步长 `Step = 0`），不触发整数取整区间。
- **Gemini 基础单价**：输出价已包含思考 token（`ThoughtTokens` 不与 `OutputTokens` 重复计价）；隐式缓存写入按输入价 `1.25×` 计。

| 模型（归一 ID） | 归属额度池 | 输入（$/MTok） | 缓存读（$/MTok） | 输出（$/MTok） | 订阅倍率与生效日期 |
|---|---|---:|---:|---:|---|
| `gemini-4-carbon` / `gemini-pro-orchestrator` | `gemini` | 4.00 | 0.20 | 20.00 | `2026-12-01`（UTC）起 **×3**；此前 **×1.5** |
| `gemini-4-argon` / `gemini-pro-orchestrator-argon` | `gemini` | 4.00 | 0.20 | 20.00 | ×1 |
| `gemini-4-neon` / `gemini-pro-orchestrator-neon` | `gemini` | 3.00 | 0.15 | 15.00 | ×1（干净窗口实测约 `0.0417` 百分点/美元） |
| `gemini-4-hydrogen` / `gemini-4-hydrogen-tiered` / `gemini-flash-worker-agy` | `gemini` | 1.50 | 0.075 | 7.50 | ×1（`hydrogen-tiered` 与 `flash-worker` 基础单价按 Hydrogen，其中 `flash-worker` 未测暂按 ×1） |
| `gemini-3.5-flash-lite` | `gemini` | 0.30 | 0.03 | 2.50 | ×1 |
| Antigravity 下运行的 Claude / GPT 模型 | `claude_gpt` | 同对应官方 API | 同对应官方 API | 同对应官方 API | ×1（独立池，不套用 Claude Code 倍率） |

### 实测依据

- 在干净无杂波窗口内按连续 `remaining_fraction` 成对实测：`Neon` 对照一致（约 `0.0417` 百分点/美元），定为基准 `×1`；`Hydrogen`（含 `hydrogen-tiered`）实测同为 `×1`；`flash-worker` 暂缺独立实测，按 Hydrogen 基础单价与 `×1` 计；`Carbon`（含 `Orchestrator (Carbon)`）自 `2026-12-01` 起调整为 `×3`（`2026-11-30` 及之前按 `×1.5`）。
