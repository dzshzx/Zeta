# Hook 附加上下文实时与历史一致性

目标：补齐 Antigravity 在实时对话中的 SessionStart hook 附加上下文展示，并与重开历史记录后的展示与指纹去重保持一致（原 Claude Code / `claudestore` 专属子项已随 `8885194b6` 移除 Claude 运行时删除）。

> 本文档处于排队阶段，开工前按当前上游版本复核并补充具体做法。

## 进度

- [ ] Antigravity 对话进行中实时显示 SessionStart hook 注入内容，并与历史记录去重一致（见「Antigravity 实时显示 SessionStart hook」）

## Antigravity 实时显示 SessionStart hook

- **现状**：
  - **历史解析现状**：`helper/agystore/transcript.go` 的 `parseHookStep` 已将 `SYSTEM_SDK` 类型的 `injectSteps` 系统消息（`injected by a SessionStart hook:\n`）解析为 `hook_context` 事件供历史时间线展示；但其 `timelineBuilder` 仅按整段 `st.Content` 做单轮内去重（与 `conv.HookContextKey(body)` 口径不一致），且 `helper/internal/harness/agy.go` 的 `ReadTimeline` 尚未填充 `Timeline.HookSeen`。
  - **实时链路缺口**：agy 1.5.21 实测显示，SessionStart hook 的 `injectSteps` 会在回答首段到达前写入会话记录且仅在新会话首轮出现（恢复已有会话时不再运行），但 ACP 的 `session/update` 不含这一步，导致实时对话看不到、重开历史后才出现；当前 `helper/bridgeproto`（`bus_protocol: 2`）与 `helper/agybridge` 也尚无 hook 上下文帧透传。当前 Zeta 最低要求已升至 `agy >= 1.5.32`（见 `helper/agybridge/acp.go` 的 `minAgyVersion`），开工前须按当前实装版本复核 ACP 输出与落盘时机。
  - **核心去重底座**：`helper/conv/hookcontext.go` 仍保留 `HookContextKey`、`collectHookContext`、`showHookContext` 及 `c.hookSeen` 跨历史/分叉去重链路（`helper/conv/events.go`、`helper/conv/history.go`、`helper/conv/fork.go` 仍有挂接），但自 `8885194b6` 移除 Claude 运行时后 `collectHookContext` 目前已无生产调用方（仅由 `helper/conv/hookcontext_test.go` 覆盖，且文件内残留两处旧 Claude Code 注释）。
  - **起点**：`helper/agybridge/`、`helper/agystore/transcript.go`（`parseHookStep`）、`helper/internal/harness/agy.go`、`helper/bridgeproto/`、`helper/conv/hookcontext.go`。
- **验收**：Antigravity 新会话首轮进行中即可看到 SessionStart hook 注入提示，重开历史记录及分页/分叉后不重复出现；单元测试覆盖历史 `HookSeen` 回填、指纹一致去重以及首段读到与轮尾补读路径。
