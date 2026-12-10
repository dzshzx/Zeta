# 执行树测试夹具

本目录每个 `<工具>-<情形>.json` 都是一个 `sessionproto.AgentTreeSnapshot`（JSON，缩进 2 空格），取自维护者本机的真实会话记录：先把会话及其子代理记录复制出来，只保留时间戳不晚于截取时刻 T 的行，再用对应 store 的执行树读取器以“当前时刻 = T”读出快照，最后脱敏。

## 脱敏规则

- 节点 ID 换成 `node-1`、`node-2`……（按快照中节点顺序编号，父子关系不变），会话 ID 换成 `session-1`。
- `label`、`role`、`activity`、`summary`、`failure.text`、告警的 `label` 与 `detail` 换成中性英文短句；同一原文映射到同一假文。失败文本按 `failure.kind` 选用措辞：`quota` 用 `Model quota exhausted (429)`，`error` 用 `Tool execution failed`，因此 `sessionproto.ClassifyAgentFailure` 重新归类后的结果与原来一致。
- `waitReason` 的取值 `subagent`、`board` 是枚举值，不含原文，保持不变。
- `typeName`、`status`、`killed`、`depth`、`steps`、`toolUses`、`spawnStepIndex`、`activityKind`、`failure.kind`、`model` 保持原值。
- 所有时间戳整体平移：快照（连同同名 `.turn.json` 里的本轮开始时刻）中最早的时间戳对齐到 `1767225600000`（2026-01-01T00:00:00Z），相对差值不变。
- `messages` 已清空，`totalMessages` 置 0。

## 文件清单

| 文件 | 来源工具 | 截取时刻（相对快照最早时间戳） | 覆盖情形 |
|---|---|---|---|
| `claude-parallel-running.json` | Claude Code | +15 秒，第 1 个子代理开始后 15 秒 | 同一轮并行派出 4 个子代理，4 个节点都是 `running`，`activeCount` 为 4 |
| `codex-parallel-running.json` | Codex | +15 秒 | 3 个子代理同时 `running` |
| `agy-parallel-running.json` | Antigravity | +15 秒 | 4 个子代理同一秒开始、同时 `running`（Antigravity 的记录时间戳精确到秒） |
| `claude-failed.json` | Claude Code | +223 秒，会话最后一条记录 | 4 个子代理中 1 个 `failed`（`failure.kind = error`），另外 3 个 `completed`，带 1 条告警 |
| `codex-failed.json` | Codex | 会话最后一条记录 | 6 个子代理中 1 个 `failed`（`failure.kind = quota`，原文是模型容量不足，按 `codex_error_info = server_overloaded` 归类），另外 5 个 `completed`，带 1 条告警。取自新格式记录 |
| `agy-failed.json` | Antigravity | +4769 秒，执行树最后一条记录 | 两层执行树：根节点与 1 个二级节点因配额 `failed`（`failure.kind = quota`），另外 2 个二级节点 `completed`，带 2 条告警 |
| `claude-earlier-turn.json` | Claude Code | +593 秒，本轮开始后 1 秒 | 上一轮派出 4 个子代理且都已 `completed`，本轮没有派出 |
| `codex-earlier-turn.json` | Codex | +214 秒，本轮开始后 60 秒 | 上一轮派出 2 个子代理且都已 `completed`，本轮没有派出 |
| `agy-earlier-turn.json` | Antigravity | +135 秒，本轮开始后 60 秒 | 上一轮派出 3 个子代理，本轮没有派出，但这 3 个节点在本轮仍是 `running`（上一轮派出、跨轮仍在运行） |

`<工具>-earlier-turn.turn.json` 记录与快照配套的轮次信息：

- `turnStartedAt`：本轮开始时刻（毫秒，已按同一规则平移），取主会话记录里本轮那条用户输入的时间戳：Claude Code 取开启新 `promptId` 的那条用户消息；Codex 取 `event_msg` 中 `item_completed` 且条目类型为 `UserMessage` 的记录；Antigravity 取 `USER_INPUT` 步骤的 `created_at`。
- `prevTurnRootIDs`：上一轮结束时已有的根节点 ID 列表（即派出调用出现在本轮开始之前的全部根节点）。

## 缺口

- Codex 的 `parallel-running` 与 `earlier-turn` 两个夹具取自旧格式记录（`spawn_agent` 输出带子会话 ID）；`codex-failed.json` 取自新格式记录（子会话 ID 只在 `SubAgentActivity` 条目里）。
