# Hook 附加上下文一致性与 Claude Code 事件边界修复

目标：统一 Antigravity 与 Claude Code 在实时对话与历史记录中的 hook 附加上下文展示及位置，并在真实 Claude Code 取样核实后修复 `!` 命令取消与 `/clear` 会话 ID 切换的边界问题。

> 错开约束：前三项均涉及 hook 附加上下文路径（`helper/conv/hookcontext.go`、`helper/claudestore/timeline.go`、`helper/agybridge`），请按顺序推进或避免并行修改同一文件。

## 进度

- [ ] Antigravity 对话进行中实时显示 SessionStart hook 注入内容（见「Antigravity 实时显示 SessionStart hook」）
- [ ] 统一超长（>1 万字）hook 附加上下文在实时与历史中的显示和指纹（见「超长 hook 附加上下文一致化」）
- [ ] 修正进程启动后首条消息为 `!` 命令时 hook 附加上下文提示的位置（见「首条为 ! 命令时 hook 提示位置」）
- [ ] 核实并修复 `!` 命令被取消且无后续回答时对话保持忙碌的问题（见「! 命令取消补发结束事件」）
- [ ] 核实 `/clear` 后会话 ID 与实际记录文件不一致的问题（见「/clear 会话 ID 切换时机」）

## Antigravity 实时显示 SessionStart hook

- **现状**：agy 1.5.21 实测：hook 输出的 `injectSteps` 会写成会话记录中的一步，读取历史记录时可正常显示（`helper/agystore/transcript.go` 的 `parseHookStep`）；但 ACP 的 `session/update` 不包含这一步，导致对话进行中看不到、重开对话后才出现。实测确认该步在回答第一段内容到达前已写入记录，且只在新会话第一轮出现（恢复已有会话时 hook 不再运行）。
- **做法**：`helper/agybridge` 在新会话第一轮收到第一段内容时读取一次记录，读到则发送 `system`/`hook_context` 事件，未读到则在整轮结束时补读一次；核心收到后参照 `helper/conv/hookcontext.go` 的 `addHookContext` 添加提示条目。
- **验收**：Antigravity 新会话首轮进行中即可看到 SessionStart hook 注入提示，重开历史后不重复出现，单测覆盖首段读到与轮尾补读两条路径。

## 超长 hook 附加上下文一致化

- **现状**：Claude Code 2.1.333 会在会话记录中将超过一万字的 hook 附加上下文存为 `<persisted-output>` 预览（约 2 KB 加文件路径），而对话进行中从 `hook_response` 收到的是全文。两边不仅显示内容不同，计算出的指纹也不一致，重开并继续会话时会把全文再显示一遍（相关代码见 `helper/conv/hookcontext.go`）。
- **做法**：先确定展示与去重策略（例如对话进行中也同步截短，或读取历史时按保存的原文文件计算指纹），再统一实时与历史两端的展示及指纹计算逻辑。
- **验收**：超长 hook 上下文在实时对话、重开历史及续聊时内容与指纹一致，不再重复展示。

## 首条为 ! 命令时 hook 提示位置

- **现状**：进程启动后第一条消息是 `!` 命令时，对话进行中 hook 附加上下文提示排在该命令之后；读取历史记录时，因 `helper/claudestore/timeline.go` 处理 `!` 命令的分支未挂载 hook 提示，提示会排到后面第一条普通消息之后。
- **做法**：调整 `helper/claudestore/timeline.go` 中 `!` 命令分支与 hook 提示的挂载时机，使实时与历史视图位置一致，同时注意不能把命令与其输出隔开。
- **验收**：首条消息为 `!` 命令的会话在实时与重读历史时，hook 提示位置完全一致且不拆散命令和输出。

## ! 命令取消补发结束事件

- **现状**：`helper/conv/events.go` 的 `finishShell` 清除了 `busy` 并调用了 `FinishTurnAt`，但未推送 `conv.turn` 的 `finished` 事件；命令正常完成时紧随其后的模型回答会补上 `finished`，但取消时不会。中枢依赖 `started`/`finished` 判断对话忙碌状态（`hub/chat`），导致中枢可能一直认为对话忙碌。目前仅根据代码推断，尚未实测取消 `!` 命令时 Claude Code 的实际输出事件。
- **做法**：先在真实 Claude Code 上实测取消 `!` 命令时的输出事件序列，再在 `finishShell` 中补发 `turnFinished` 结束事件（避免直接复用会清理后台任务的 `endTurnState`）。
- **验收**：取消 `!` 命令且无后续模型回答时，中枢与客户端正确退出忙碌状态，且不影响同会话已有后台任务。

## /clear 会话 ID 切换时机

- **现状**：在 Claude Code 2.1.333 上曾遇到一次：`conversation_reset` 中的 `new_conversation_id` 与随后 `init` 中的 `session_id` 不同，实际记录文件使用的是 `init` 的 ID；但 `helper/conv/events.go` 在收到 `conversation_reset` 时就调用了 `setSession`，导致中间一段时间内保存了一个无对应记录文件的会话 ID。
- **做法**：在真实 Claude Code 上多次复测 `/clear` 确认现象是否稳定复现，再决定是否将切换会话 ID 的时机推迟到收到下一次 `init` 时。
- **验收**：明确复现结论；若改动，`/clear` 后会话 ID 始终与实际落盘记录文件一致并通过单测。
