# 用量计价口径、官方价格来源与订阅倍率依据

`helper/usage` 提供跨周期、跨工具可比的统一计价基础，采用单套「订阅等值美元」口径：以官方 API 基础单价乘以各工具的订阅倍率与免除规则，一步折算每次请求的等值美元；各周期「每美元对应百分点」由周期实测金额与有效观测跨度现算，不在代码里写死汇率。

## 统一计价原则

- **单套订阅等值美元**：不再维护「API 原价」与「订阅折算价」双层金额，所有报表、按日趋势、分段统计与额度估算共用同一套订阅等值美元。各模型基础单价、额度池归属与订阅倍率见 `helper/usage/prices.go`、`helper/usage/subscription.go`，下文只记代码里读不出的来源与实测依据。
- **倍率取同窗口成对对比**：不同模型在官方 API 单价之外的订阅消耗比例（如 Antigravity Carbon）只在同周期、同窗口内成对实测比较后定案，用于对齐同一订阅池内的相对消耗权重。

---

## Antigravity (`agy`)

### 实测依据

- 在干净无杂波窗口内按连续 `remaining_fraction` 成对实测：`Neon` 对照一致（约 `0.0417` 百分点/美元），定为基准 `×1`；`Helium`（含 `gemini-helium-tiered`，官方 API 单价与 Hydrogen 相同，见 `helper/usage/prices.go`）在主导区间内实测每美元扣额约 `0.040 ～ 0.045` 百分点，同按 `×1` 计；`Hydrogen`（含 `hydrogen-tiered`）实测同为 `×1`；`flash-worker`（`gemini-flash-worker-agy`）在 Orchestrator 连续 4 小时窗口（48 个读数区间、合计扣额 `20.58%`）内实测与 Hydrogen `×1` 一致（约 `0.95×`），独立按 Hydrogen 基础单价与 `×1` 计价，不并入规划器；`Carbon`（含 `Orchestrator (Carbon)` 规划步骤）自 `2026-12-01` 起调整为 `×3`（`2026-11-30` 及之前按 `×1.5`）。
- 在 Antigravity 中选用 Claude / GPT 系列模型时，归入 `agy` 的 `claude_gpt` 额度池，基础单价直接查 `helper/usage/prices.go` 的静态价格表。

---

## Codex (`codex`)

### 已定案订阅规则

- **基础单价**：标准速度的 credit 单价与 API 基础单价成比例，折算相对用量时约去共同的 25 倍系数。除下列 Astra 模型外，模型倍率为 `1×`。
- **仅 ChatGPT 订阅归入槽位与订阅倍率**：用官方 API Key 登录（或切到指向官方地址的中转）时归入 `@target:codex`，会话与明细按 OpenAI 官方 API 标价及 API 速度档倍率计费（不套用订阅模型倍率，保留 >272K 长上下文加价、写缓存费与自动审批计费）；走第三方中转地址或自定义 `model_provider` 时同样归入 `@target:codex`，仅统计 token 不估算美元。

### 速度档倍率

相对同一模型的标准速度，取[官方价格页](https://learn.chatgpt.com/docs/pricing.md)「Speed multipliers」里订阅内额度（Included usage）一栏：

| 模型 | Fast（`priority`） | Ultrafast（`ultrafast`） |
|---|---|---|
| GPT-6.3 Astra | 2× | 不支持 |
| GPT-6.2 Astra、GPT-6.2 Sol | 2× | 6× |
| GPT-6.1 Sol、GPT-6 Astra | 2.5× | 8× |
| GPT-6.1 Terra、GPT-6 Sol、GPT-6 Luna | 2.5× | 不支持 |

- **不支持的按 1× 计**：模型不支持用户设的那一档时，Codex 实际按标准速度跑，会话记录里仍写着那一档。
- **不按套餐写死能用哪档**：服务端给的模型清单（`model/list` 的 `serviceTiers`、`models_cache.json` 的 `service_tiers`）已按当前账号的套餐筛过。
- **不区分的两种情况**：额度用完后改扣另购 credit 时倍率不同（Fast 都是 2×；Ultrafast 在 GPT-6.2 上到 2027-02-28 为 3×，其余 6×）；ChatGPT Business 的 Fast 到 2026-12-31 按标准速度计。两种都照上表计。

### Astra 订阅倍率估算

以 `gpt-6-astra` 的 `1×` 为基准，`gpt-6.2-astra` 取 `1.5×`，`gpt-6.3-astra` 取 `0.55×`。所有 ChatGPT 订阅共用这组估值。调整倍率时，历史报表和实时会话一并采用新口径。

校准时先按各模型的 API 基础单价和订阅速度倍率计算每个周额度百分点对应的金额，不套用待估的模型倍率。Pro 200 跨月样本中，基准模型与 6.3 的金额之比约为 `0.54`。在假设套餐基础额度稳定的前提下，按 `0.05` 的步长将 6.3 的倍率取为 `0.55×`。Pro 500 样本中，6.3 Fast 和 6.2 Ultrafast 折回标准速度后的可用量之比约为 `2.7`，由此估得 6.2 约为 `1.5×`。跨月额度变化、速度档位和混用模型都会影响估算，仍需同周期、同档位样本复核。

---

## Anthropic `claude-*` 静态价格表

`helper/usage/prices.go` 保留 **Anthropic `claude-*` 静态官方基础价格表**，供 Antigravity 侧选用 Claude 模型（归入 `agy` 的 `claude_gpt` 池）时查询基础单价。
