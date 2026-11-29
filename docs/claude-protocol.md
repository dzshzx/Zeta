# Claude Code 协议实测与终端交接参考

本文汇总 Zeta 在对接 Claude Code `stream-json`（2.1.327–2.1.332 实测，多由对应 ContractTest 测试锁定）及与终端交接会话时的协议细节。

## 1. 托管进程与终端交接

同一会话同一时刻只能由一个进程写入记录，因此终端中的 `claude` 与 Zeta 之间通过「一方退出、另一方 `--resume`」在轮次间隙交接。

- **识别归属**：以 `~/.claude/sessions` 登记进程的环境变量 `ZETA_HOST=<包>/<托管目录名>` 为准（不看托管目录 pid 文件，避免登录脚本包装 `claude` 时记成外层 shell pid）。因环境变量会继承给子进程，还须核对托管目录输出中最新会话（尚无输出时看 `session` 文件）与登记会话一致。
- **本包多端共享**：同一包名的多个客户端（如正式版手机与 Windows 桌面版）续接同一会话时，若本包已有托管进程在运行，则直接附着复用，不另起进程；输出各自跟读，输入持锁按整行写入同一 FIFO；仅离开/断开自己不结束进程，最后离开且满闲置超时由看门狗退出。用户主动停止、删会话、换账号、删主机或改共享目录挂载时才执行真实 `stop`。
- **外部占用与接管**：
  - 会话正被 Zeta 之外的进程占用时，托管脚本拒绝启动并返回 `zeta_exit`（`reason=held_elsewhere`），核心置位 `conv.state.blocked`，界面展示「别处运行」卡片（`ExternalSessionNotice.kt`）。
  - `blocked` 期间核心每 3 秒检查 `~/.claude/sessions` 中的 `status`；外部进程空闲或等待确认时，用户点「接管会话」发送 `conv.handoff`，核心向该进程发 `SIGINT`（效果等同终端 `/exit`，退出码 0 并打印 `claude --resume` 提示），待其退出后解除 `blocked`。
  - 反向交接：终端侧在 `SessionStart` 的 `resume` 钩子中配置 `zeta-helper session-start`，Zeta 空闲托管进程自动释放（`reason=released`），未发送消息退回输入框。
- **tmux 窗口（`DeskWindows`）**：远程主机上 Zeta 运行的会话会在 tmux 会话 `zeta` 中对应维护一个轻量提示窗口（`zeta-helper desk-open` / `desk-close`），不常驻 `claude`，按回车先让 Zeta 断开连接再执行 `claude --resume`；会话记录删除或 7 天无活动时自动关闭。外部调用统一走无版本号软链 `~/.cache/<ZETA_NAME>/bin/zeta-helper`。

## 2. `stream-json` 实测行为（2.1.327–2.1.332）

### 消息、回退与分支
- 标准输入的用户消息可携带 `uuid`，即该消息在会话记录中的 `uuid`；标准输出包含 `command_lifecycle`（`queued` / `started` / `completed` / `cancelled`）。
- 会话记录的 `parentUuid` 不是单链（并行工具调用会分叉），从末尾单向回溯会漏步骤。
- `rewind_conversation` 将会话截断到某条用户消息之前（`target_message_uuid`），会话 ID 不变，支持截断第一条。须携带 `last_seen_user_message_uuid`，否则目标之后有新轮次会返回 `stale_target`。截断失败也可能回 `success`，须检查 `rewound` 与 `reason`。记录文件只追加一行 `last-prompt`（`explicit`、`rewound`、`cutUuid`），旧内容仍在文件里，读历史时须据此裁剪。不使用隐藏参数 `--resume-session-at`（它不写裁剪标记）。
- `--resume <id> --fork-session` 的新会话在收到首条消息时才落盘记录，`--name` 指定标题。

### 模型、权限模式与默认值（2.1.328–329）
- **续接模型**：`--resume`（含 `--fork-session`）不带 `--model` 时沿用记录里的模型；`--model default` 强制使用内置默认模型（覆盖 `settings.json` 与记录）；思考强度不自动恢复。记录里的模型下线时仍会尝试，API 拒绝后可用 `set_model` 切换（`ClaudeResumeContractTest`）。终端里用 `/model` 切过的模型不会自动恢复，仅在记录中留下一句 `Set model to …`，`zeta-helper history` 据此提取 `switched_model`，由 Zeta 启动进程时显式传入。
- **权限模式**：`set_permission_mode` 无需等待应答即可紧跟发消息，本轮即按新模式执行。启动进程若不带 `--allow-dangerously-skip-permissions` 则无法切入 `bypassPermissions`（报 `bypass_not_launched`），因此 Zeta 启动进程始终携带该参数（实测其本身不放行权限，也不改变发给模型的提示词与工具清单；`UnattendedRulesContractTest`）。
- **默认值**：不带 `--permission-mode`、`--model` 启动时读取 `settings.json` 的 `permissions.defaultMode` 与 `model`；`update_settings`（`source: userSettings`）把思考强度写入 `modelSettings.<完整模型 ID>.effortLevel`。使用已保存中转时，默认模型改写该中转配置。

### 会话结束、插话与轮次边界（2.1.329–330）
- `-p` 模式不识别 `/exit`，须发控制请求 `end_session`：返回 `success`，进行中的轮次按打断收尾，正常触发 `SessionEnd` hook（`reason=other`），即使输入管道未关也会自行退出（空闲退出码 0，中途停止退出码 1）。`zeta_host.sh` 先发 `end_session`，超时未退再依次 `SIGTERM`、`SIGKILL`（`ClaudeCodeContractTest`）。
- 交互式终端中的 `claude` 收到 `SIGINT` 行为等同 `/exit`（退出码 0，打印 `claude --resume <id>`；`SIGTERM`/`SIGHUP` 退出码分别为 143/129）。`~/.claude/sessions/<pid>.json` 的 `status` 包括 `idle`、`busy`、`shell`（跑 `!` 命令）、`waiting`（带 `waitingFor`）。
- 轮次进行中发来的消息会触发 `command_lifecycle started` 并在下一个工具边界并入当前轮次，两条消息只产出一个 `result`。`interrupt` 回应包含 `still_queued`；`cancel_async_message` 可撤回排队消息。在 `initialize` 中声明 `perTaskStopAffordance` 后，`interrupt` 只停当前轮次，不连带杀掉后台子代理（`ClaudeTaskContractTest`）。
- `result` 行 JSON 键序不固定，且其后仍可能出现 `command_lifecycle`、`task_notification`、`background_tasks_changed`；判断轮次起止看最后一个开始/结束事件，不看最后一行。后台任务结束时 Claude Code 会主动发起新一轮（无前置用户消息的 `system init`）。

### 后台任务、交互确认与子代理（2.1.328–332）
- **后台任务**：`background_tasks_changed` 给出在跑全量清单且先于 `task_started` 到达；结束事件为 `task_updated`（`patch.status`）与 `task_notification`。`get_task_output` 读取后台命令/监视器最后 8 KiB 输出（子代理返回 error）；`stop_task` 对未知 ID 也回 `success`，须以后续事件为准。停止后台命令不另起一轮，子代理结束会另起一轮。Monitor 的 `task_type` 同样为 `local_bash`，需按发起工具区分。
- **交互确认**（`ClaudeInteractionContractTest`）：发给 Zeta 的仅含 `can_use_tool`（工具确认、`ExitPlanMode`、`AskUserQuestion`）与 `elicitation`（MCP 表单/网址）。主对话与后台子代理确认可并行挂起（子代理带 `agent_id`）；重新 `initialize` 的 `pending_permission_requests` 返回全部未答确认（不含 `elicitation`）。多端同时答同一确认时以先到为准，另一端看到同 `tool_use_id` 的工具结果即自动收起确认框。「以后不再问」将 `permission_suggestions` 原样回传 `updatedPermissions`；拒绝带 `interrupt` 等同 Esc（`aborted_tools`），不带则把 `message` 交给模型。
- **内置命令与文件快照**：`{"type":"bash_command","uuid","command"}` 对应终端 `!`，直接执行并回放 `<bash-input>`/`<bash-stdout>`，无 `result` 且不请求模型、不写会话记录。带 `"shouldQuery": false` 的用户消息只写入上下文与记录，不请求模型。文件快照需启动时设 `CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING=1`，`rewind_files`（`user_message_id`、`dry_run`）跨进程 `--resume` 仍有效。
- **子代理**：默认后台运行，前台需 `run_in_background: false`。记录位于 `<项目>/<会话 id>/subagents/agent-<id>.jsonl`，配套 `agent-<id>.meta.json` 含 `toolUseId`、`finished`、`stoppedByUser`。前台子代理在主输出流中不送文本，子代理查看页统一经 `zeta-helper subagent` 按偏移增量读取记录文件。`finished` 与 `task_notification` 到达顺序不固定，结局以 `task_notification` 为准，结束后需等记录不再增长再停止读取。
