# 内部总线协议（`bridgeproto` v3）与桥接边界

核心（`helper/conv` / `helper/host`）与各 CLI 桥接进程（`helper/agybridge`、`helper/codexbridge`）之间统一使用强类型中性 NDJSON 总线协议 `helper/bridgeproto`（`bus_protocol: 3`）。本包仅依赖 Go 标准库，零依赖具体 CLI 桥接、存储或迁移实现；完整帧结构见 `helper/bridgeproto/protocol.go`、`types.go`、`frames.go`，行为由 `helper/bridgeproto/bridgeproto_test.go` 与 `helper/tests/contract/` 锁定。本文只记协议契约要点、7 项原生能力映射与进程归属边界。

## 总线契约（`bus_protocol: 3`）

- **强制帧头与 fail-closed 校验**：每条 NDJSON 帧顶层为扁平 `Header` + `payload`，强制携带 `bus_protocol: 3`、显式 `harness`（仅认 `"agy"` / `"codex"`，空值或未知工具立即报错，不做静默回退）与强类型 `kind`；支持 `out.jsonl` 持久化落盘、按 `seq` 续接以及崩溃截断尾行恢复。
- **扁平观测摘要**：`Header` 直接同步 `session_id`、`turn_id`、`parent_agent_id`、`request_id`、`command_uuid`、`lifecycle_state`、`context_note`、`mode`、`task_id`、`tool_call_id`、`task_count`、`cancel_reason`、`prompt_agent_id`、`mcp_server` 等轻量字段。`host.Tracker` 通过 `ParseHeader` 零开销观测会话号、忙闲边界、模式、待确认请求与后台任务计数，直接跳过高频 `content_delta`，无需解码大体积 `payload`。
- **入站帧（`host/conv -> bridge`）**：`user_prompt`、`bash_command`、`control_request`、`permission_response`、`elicitation_response`。
- **出站帧（`bridge -> host/conv`）**：
  - 会话与动态配置：`session_init`、`config_options_updated`、`commands_updated`、`session_title_changed`、`conversation_reset`、`compact_boundary`、`notice`。
  - 轮次与流式正文：`status_update`、`command_lifecycle`、`turn_bound`、`message_start`、`content_delta`、`content_block_stop`、`assistant_message`、`user_replay`、`turn_result`。
  - 工具与计划：`tool_call`、`tool_update`、`tool_result`、`plan_update`。
  - 用量与限流：`usage_update`、`rate_limit`（v3 起改为强类型 `windows`/`extra`/`plan`/`blocked`/`blocked_until` 字段；`control_request(get_usage)` 应答直接携带强类型额度 `Snapshot`，不再经假 JSON 往返）。
  - 交互审批与征询：`permission_request`、`elicitation_request`、`elicitation_complete`、`prompt_cancel`、`control_response`。
  - 子代理与后台任务：`task_started`、`task_progress`、`task_completed`、`background_tasks_changed`。

## 无损承载的 7 项 Antigravity 原生能力（兼顾 Codex 全语义）

1. **动态 `configOptions[]` 与无损模式映射**：透传 `model`、`thought_level`、`mode` 及任意扩展配置项；`ACPModeToCanonical` / `CanonicalModeToACP` 仅规整 `accept-edits` ↔ `acceptEdits`，其余原生及未来新增模式名原样保留。
2. **独立思考用量与计时统计**：`TokenUsage` / `ModelUsageEntry` 显式拆分 `thought_tokens` 与 `output_includes_thought`，辅以 `StepTiming`（`ttft_ms`、`duration_ms`、`tokens_per_sec`），确保实时流与磁盘账本口径一致。
3. **富工具内容与实时态**：`ToolStatus` 区分 `pending` / `in_progress` / `completed` / `failed` / `cancelled`；单次工具调用支持多份 `ToolDiff`、`ToolTerminalBlock`（含 `output_delta`、截断标记、退出码与信号）及完整 `ToolLocation[]`（路径与 1-based 行号）。
4. **6 态计划与优先级**：`PlanEntry` 无损保留 `priority`（`high` / `medium` / `low`）及完整 6 态（`pending` / `in_progress` / `completed` / `failed` / `cancelled` / `skipped`），不再将失败、取消或跳过压扁为完成。
5. **动态多选项权限审批**：`permission_request` / `permission_response` 透传 ACP 动态 `PermissionOption[]`（`option_id`、`name`、`kind`：`allow_once` / `allow_always` / `reject_once` / `reject_always`），应答按原始 `option_id` 回传。
6. **结构化 JSON-Schema 征询（Elicitation）**：支持 `elicitation_request` / `elicitation_response` / `elicitation_complete`（`accept` / `decline` / `cancel`）与 MCP 表单/URL 征询，并在桥接层执行 `deniedTools` 与只读拦截。
7. **子代理与后台任务控制面**：`control_request` 的 `subagent_control` 支持 `query` / `send` / `stop` / `kill` / `kill_all` / `list`，统一管理 `local_agent`、`local_bash`、`workflow` 与 `swarm_member`。

## 托管进程、退出信号与轮次边界

- **归属识别看环境变量不看 PID**：PATH 上的 CLI 可能是包装脚本，`meta.json` 的 `pid` 只是外层进程；识别归属以进程环境 `ZETA_HOST=<包>/<托管目录名>` 加核对当前会话一致为准（`helper/occupancy`）。
- **外部调用入口**：终端 `SessionStart` hook 等外部调用统一走无版本号软链 `~/.cache/<ZETA_NAME>/bin/zeta-helper`。
- **退出序列**：`host-run` 结束托管桥接进程时依次发送 `control_request(end_session)` → `SIGTERM` → `SIGKILL`。
- **轮次边界与旁注**：`StartsTurn`（`session_init`、`command_lifecycle:started`、`status_update:running`）与 `EndsTurn`（`turn_result`）均跳过 `context_note: true` 的旁注帧，旁注不开启也不结束正式轮次。
