# Claude Code `stream-json` 实测怪癖与未入契约边界

基础协议行为多已由 `helper/tests/contract/` 锁定；禁用 `--resume-session-at` 已由 `scripts/source-rules.sh` 守门。本文只记代码和契约测试里尚未覆盖的外部 CLI 实测事实（基于 2.1.327–2.1.333）。

## 托管进程与终端交接

- **归属识别看环境变量不看 PID**：PATH 上的 `claude` 可能是包装脚本，`meta.json` 的 `pid` 只是外层进程；识别归属以进程环境 `ZETA_HOST=<包>/<托管目录名>` 加核对当前会话一致为准（`helper/occupancy`）。
- **外部调用入口**：终端 `SessionStart` hook 等外部调用统一走无版本号软链 `~/.cache/<ZETA_NAME>/bin/zeta-helper`。
- **交互式终端退出信号**：终端 `claude` 收 `SIGINT` 等同 `/exit`（退出码 0）；`-p` 模式不认 `/exit`，须发 `end_session`（`host-run` 依次 `end_session` → `SIGTERM` → `SIGKILL`）。

## `stream-json` 关键边界

- **`parentUuid` 非单链**：并行工具调用会分叉，从末尾单向回溯会漏步骤。
- **`rewind_conversation`**：必须带 `last_seen_user_message_uuid` 防 `stale_target`；失败也可能回 `success`，须检查 `rewound` 与 `reason`。记录文件只追加 `last-prompt` 标记，读历史时据此裁剪。
- **轮次边界**：`result` 行 JSON 键序不固定，其后仍可能跟 `command_lifecycle`、`task_notification`、`background_tasks_changed`；判轮次起止看最后一个起止事件，不看最后一行。后台任务结束会无前置用户消息主动开启新一轮。
- **后台任务与子代理**：`background_tasks_changed` 先于 `task_started` 到达；`stop_task` 对未知 ID 也回 `success`；Monitor 的 `task_type` 也是 `local_bash` 需按发起工具区分；子代理 `finished` 与 `task_notification` 乱序，以 `task_notification` 为准且需等记录停止增长。
- **`--allow-dangerously-skip-permissions`**：启动时必须始终携带（否则切不进 `bypassPermissions`），它本身不放行权限也不改提示词。

## SessionStart hook 附加上下文（5 项尚未入契约测试的边界）

基础路径见 `helper/tests/contract/hookcontext`；以下 5 项为隔离 `HOME` 实测结论：
1. **纯文本输出**：只进 `hook_success`，不进 `hook_additional_context`；`systemMessage` 另成 `hook_system_message`。
2. **非零退出码**：退出码非 0 的 hook 若输出了 `hookSpecificOutput.additionalContext` 照样收录。
3. **超长截断**：超过 10000 字符的段写成 `<persisted-output>` 预览，原文存 `tool-results/`。
4. **去重范围**：最后一次压缩之后出现过的段按段去重（含被 `rewind_conversation` 剪掉的轮次）；压缩前出现过的会重写；`--fork-session` 继承原会话已写段。
5. **`/clear`**：`/clear` 之前尚未随用户消息写下的附加上下文不带入新会话。

## 会话互通（2.1.341 实测）

隔离 `HOME` 与 `XDG_RUNTIME_DIR` 实测 `-p --input-format stream-json --output-format stream-json --verbose`：

- **默认注册**：启动即监听 `$XDG_RUNTIME_DIR/cc-socks/<pid>.sock` 并在 `~/.claude/sessions/<pid>.json` 登记 `kind: "interactive"`、`entrypoint: "sdk-cli"`、`peerProtocol: 1`、`messagingSocketPath` 与 `name`。
- **`set_peer_delivery`**：发送 `{"shows_held_messages":true}`（可选带 `"session":{"session_id":...,"scope":...,"made_in":...}`），应答返回 `{"always_deliver":{"session":...,"account":false}}`。
- **`system/peer_message_hold`**：扣留时带 `state:"held"`、`hold_id`、`message_uuid`、`from`（`uds:...`）、`from_name`、`cause`、`can_deliver`、`always_scope`、`session_class`、`verified_pid`、`preview:{text,total_chars,other_blocks,is_whole}`；后续状态变化（如过期 `outcome:"expired"`）同 `hold_id` 再发一帧撤回。
- **`decide_held_peer_message`**：发 `hold_id`、`decision`（`"deliver"` | `"drop"`）及可选 `always:{scope,made_in}`。
- **跨会话与子代理区分**：会话记录里跨会话与子代理交回都是 `queued_command` + `origin.kind == "peer"`，跨会话的 `origin.from` 以 `uds:` 开头或带 `<cross-session-message>` 外壳；子代理交回带 `handback:true` 与 `<agent-message>` 外壳。

## Ultracode（2.1.345 实测）

开关、状态、`/effort ultracode on|off` 与进程结束后 `--resume` 不恢复，已由 `helper/tests/contract/ultracode` 锁定。契约外的一条：提示词里写关键词 `ultracode` 只在终端交互输入框里触发，`-p --input-format stream-json` 下即使设置了 `workflowKeywordTriggerEnabled: true` 也不触发（发给模型的请求里没有确认提醒），所以 Zeta 只给会话开关，不识别关键词。

## 后台 MCP 工具（2.1.346 实测）

- `task_started` 的 `task_type` 为 `mcp_task`。转入后台时，工具结果里有任务号。结束时 `task_notification` 只有摘要，`output_file` 指向的文件可能不存在，`get_task_output` 也不接受这类任务。
- 正文在会话记录里，`turnOrigin` 为 `task_notification` 的用户消息用 `<task-id>` 标识任务。核心把 `<result>` 归回原工具步骤。超过 50,000 字符时正文通常只剩预览和文件路径，工具可通过 `_meta["anthropic/maxResultSizeChars"]` 提高上限。
- `result_in_detail` 为真时，展开后用 `conv.tool_detail` 的完整详情替换预览。详情只读本会话 `tool-results` 下的普通文本文件，超过 4 MiB、文件失效、路径不符或遇到符号链接时保留预览和原路径。
