# Hook 附加上下文实时与历史一致性

目标：补齐 Antigravity 在实时对话中的 SessionStart hook 附加上下文展示，并与重开历史记录后的展示与指纹去重保持一致（原 Claude Code / `claudestore` 专属子项已随 Claude 运行时退场移除）。

> 本文档处于排队阶段，开工前按当前上游版本复核并补充具体做法。

## 进度

- [ ] Antigravity 对话进行中实时显示 SessionStart hook 注入内容（见「Antigravity 实时显示 SessionStart hook」）

## Antigravity 实时显示 SessionStart hook

- **现状**：agy 1.5.21 实测（当前 Zeta 最低要求已升至 1.5.32，开工前按 1.5.32+ 复核）：hook 输出的 `injectSteps` 会写成会话记录中的一步，读取历史记录时可正常显示（`helper/agystore/transcript.go` 的 `parseHookStep`）；但 ACP 的 `session/update` 不包含这一步，导致对话进行中看不到、重开对话后才出现。该步在回答第一段内容到达前已写入记录，且只在新会话第一轮出现（恢复已有会话时 hook 不再运行）。起点：`helper/agybridge`、`helper/conv/hookcontext.go`。
- **验收**：Antigravity 新会话首轮进行中即可看到 SessionStart hook 注入提示，重开历史后不重复出现，单元测试覆盖首段读到与轮尾补读两条路径。
