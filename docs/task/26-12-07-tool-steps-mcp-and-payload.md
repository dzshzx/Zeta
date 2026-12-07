# MCP 工具名解析、手机参数归一化与工具步骤推送精简

目标：统一 `call_mcp_tool` 在实时流与历史记录中的工具名及手机工具参数形态，补全插件与工作区 MCP 服务器切分清单，并在此基础上精简工具步骤推送数据量、改为按需拉取详情与单步粒度推送。

> 协同与顺序约束：前两项需先在真实 `agy` 上取样确认（可与 `docs/task/26-12-07-agy-subagent-and-swarm-sync.md` 及 `docs/task/26-12-07-conversation-links.md` 同次取样）；「`call_mcp_tool` 实时与历史工具名一致化」与「插件和工作区 MCP 服务器纳入切分清单」均涉及 `NormalizeMCPToolName`，修改时须错开；前三项共同作为「精简工具步骤推送数据量」的前置，避免并行修改 `helper/transcript/present.go`。

## 进度

- [ ] 核实并统一同一次 `call_mcp_tool` 调用实时与历史的工具名（见「call_mcp_tool 工具名一致化」）
- [ ] 核实并在 `agybridge` 解析字符串型手机工具 `Arguments`（见「手机工具 Arguments 归一化」）
- [ ] 将插件和工作区配置的 MCP 服务器纳入工具名切分清单（见「扩展 MCP 服务器切分清单」）
- [ ] 精简工具步骤推送数据量并改为单步推送与按需拉取详情（见「精简工具步骤推送数据量」）

## call_mcp_tool 工具名一致化

- **现状**：读取历史记录时，`helper/agystore` 的 `NormalizeToolName` 会按参数里的 `ServerName` 和 `ToolName` 统一转为 `mcp__<服务器>__<工具>`；但实时处理路径（`helper/agybridge/stream.go` 的 `inferToolName`）只要更新事件带了工具名，就只调用 `NormalizeMCPToolName`，不再读取参数。若实时更新传来的名称就是 `call_mcp_tool`，重开对话后工具步骤与确认请求上的名称会变化，按 `mcp__<服务器>__<工具>` 配置的拒绝规则也无法匹配此次实时确认。
- **做法**：先在真实 ACP 更新事件里确认是否带名称及具体取值，再统一 `inferToolName` 与历史路径的规范化规则。
- **验收**：同一次 `call_mcp_tool` 调用在实时确认、实时步骤与重读历史记录时工具名完全一致，且按 `mcp__<服务器>__<工具>` 配置的拒绝规则可正确命中。

## 手机工具 Arguments 归一化

- **现状**：`helper/transcript/present.go` 的 `presentPhoneTool` 只识别 `Arguments` 为 JSON 对象的情况；读取历史记录时，`DecodeToolArgs` 会把序列化成字符串的那一层解析为对象，而实时收到的 `rawInput` 没有这一步。当 `Arguments` 是字符串时，缺少 `phone_args`，图标和详情会退回按外层参数提取（例如 `shell` 详情为空，`open_app` 带 `uri` 时图标不显示为链接）。
- **做法**：先在真实的实时调用中确认 `Arguments` 的实际类型；若确为字符串，在 `agybridge` 输出参数前先解析为 JSON 对象。
- **验收**：实时经 `call_mcp_tool` 调用手机工具时正确生成 `phone_args`，`shell` 详情与 `open_app` 链接图标在实时与历史视图一致。

## 扩展 MCP 服务器切分清单

- **现状**：Antigravity 直接调用的 MCP 工具名格式为 `mcp_<服务器>_<工具>`，服务器名原样拼入。目前 `helper/agystore/transcript.go` 的 `NormalizeMCPToolName` 只按 `helper/agystore/mcpnames.go` 从用户级配置 `~/.gemini/config/mcp_config.json` 读取的服务器名（外加 `phone`）切分，无法匹配插件（`~/.gemini/config/plugins/*/mcp_config.json`，需跳过停用列表）和工作区（`.agents/plugins/*/mcp_config.json`）配置的服务器。一旦服务器名或工具名含下划线，工具名会原样保留、展示时整段当标题（`helper/transcript/present.go` 的 `presentMcpOrGenericTool`），且以 `phone_` 开头的服务器会被误判为手机工具。
- **做法**：读取清单与停用列表的逻辑现位于 `helper/claudecfg/agymcp.go` 的 `scanAgyMcp`，因它依赖 `agystore`，`agystore` 不能反向引用；将读取服务器清单与停用列表的逻辑抽至公共包供两处共用，并接入 `NormalizeMCPToolName`。
- **验收**：插件与工作区配置的含下划线 MCP 服务器（含 `phone_` 前缀服务器）工具名切分准确，停用插件不被纳入，单测覆盖用户级、插件级、工作区级与停用过滤。

## 精简工具步骤推送数据量

- **现状**：修改文件的步骤在推送中携带了两份内容：一份在参数 `input` 里，另一份在核心合成的对比 `diff` 里（`Write` 操作会把整份文件逐行编码，体积约为原文 1.8 倍）。此外，连续的工具步骤归属同一个工作组条目，组内任意一步变化都会整组重推（`helper/transcript/reducer.go` 的 `appendStep`、`helper/conv/state.go` 按条目修订号比对），步骤越多推送量越接近平方级增长。
- **做法**：
  - 推送里的 `input` 只保留简短摘要并标记是否包含详情，`tool.detail` 改为按对话和步骤号（或请求 ID）按需拉取，不再把完整参数回传。
  - Android（`ui/chat/ToolLooks.kt`）与 iOS（`PromptCard.swift`）按步骤号在会话层缓存详情（桌面端同步适配）。
  - 将工具步骤推送粒度细化到单步，消除整组重推。
- **验收**：长工具组场景下推送字节数与步骤数呈线性而非平方增长，展开单步详情可按需拉取并缓存，三端与核心单测全部通过。
