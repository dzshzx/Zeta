# Hook 附加上下文实时与历史一致性

目标：统一 Antigravity 与 Claude Code 在实时对话与历史记录中的 hook 附加上下文展示、指纹去重与排布位置。

> 错开约束：三项均涉及 hook 附加上下文路径（`helper/conv/hookcontext.go`、`helper/claudestore/timeline.go`、`helper/agybridge`），请按顺序推进或避免并行修改同一文件。

## 进度

- [ ] Antigravity 对话进行中实时显示 SessionStart hook 注入内容（见「Antigravity 实时显示 SessionStart hook」）
- [ ] 统一超长（>1 万字）hook 附加上下文在实时与历史中的显示和指纹（见「超长 hook 附加上下文一致化」）
- [ ] 修正进程启动后首条消息为 `!` 命令时 hook 附加上下文提示的位置（见「首条为 ! 命令时 hook 提示位置」）

## Antigravity 实时显示 SessionStart hook

- **现状**：agy 1.5.21 实测（当前 Zeta 最低要求已升至 1.5.32，开工前按 1.5.32+ 复核）：hook 输出的 `injectSteps` 会写成会话记录中的一步，读取历史记录时可正常显示（`helper/agystore/transcript.go` 的 `parseHookStep`）；但 ACP 的 `session/update` 不包含这一步，导致对话进行中看不到、重开对话后才出现。实测确认该步在回答第一段内容到达前已写入记录，且只在新会话第一轮出现（恢复已有会话时 hook 不再运行）。
- **做法**：`helper/agybridge` 在新会话第一轮收到第一段内容时读取一次记录，读到则发送 `system`/`hook_context` 事件，未读到则在整轮结束时补读一次；核心收到后参照 `helper/conv/hookcontext.go` 的 `addHookContext` 添加提示条目。
- **验收**：Antigravity 新会话首轮进行中即可看到 SessionStart hook 注入提示，重开历史后不重复出现，单元测试覆盖首段读到与轮尾补读两条路径。

## 超长 hook 附加上下文一致化

- **现状**：Claude Code 2.1.333 会在会话记录中将超过一万字的 hook 附加上下文存为 `<persisted-output>` 预览（约 2 KB 加文件路径），而对话进行中从 `hook_response` 收到的是全文。两边不仅显示内容不同，计算出的指纹也不一致，重开并继续会话时会把全文再显示一遍（相关代码见 `helper/conv/hookcontext.go`）。
- **做法**：先确定展示与去重策略（例如对话进行中也同步截短，或读取历史时按保存的原文文件计算指纹），再统一实时与历史两端的展示及指纹计算逻辑。
- **验收**：超长 hook 上下文在实时对话、重开历史及续聊时内容与指纹一致，不再重复展示。

## 首条为 ! 命令时 hook 提示位置

- **现状**：进程启动后第一条消息是 `!` 命令时，对话进行中 hook 附加上下文提示排在该命令之后；读取历史记录时，因 `helper/claudestore/timeline.go` 处理 `!` 命令的分支未挂载 hook 提示，提示会排到后面第一条普通消息之后。
- **做法**：调整 `helper/claudestore/timeline.go` 中 `!` 命令分支与 hook 提示的挂载时机，使实时与历史视图位置一致，同时注意不能把命令与其输出隔开。
- **验收**：首条消息为 `!` 命令的会话在实时与重读历史时，hook 提示位置完全一致且不拆散命令和输出。
