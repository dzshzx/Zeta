# Claude Code 协议实测与终端交接参考

本文汇总 Zeta 在对接 Claude Code `stream-json`（2.1.327–2.1.333 实测，多由对应 ContractTest 测试锁定）及与终端交接会话时的协议细节。

## 1. 托管进程与终端交接

同一会话同一时刻只能由一个进程写入记录，因此终端中的 `claude` 与 Zeta 之间通过「一方退出、另一方 `--resume`」在轮次间隙交接。

- **识别归属**：以 `~/.claude/sessions` 登记进程的环境变量 `ZETA_HOST=<包>/<托管目录名>` 为准（host-run 起进程时设，见 `helper/host/env.go` 的 `buildChildEnv`；不看 `meta.json` 里的 `pid`：PATH 上的 `claude` 是包装脚本时那是外层进程）。因环境变量会继承给子进程，还须核对托管进程当前的会话（经 `host.sock` 取快照，连不上时看 `meta.json` 的 `session`）与登记会话一致（`helper/occupancy` 的 `HostDirOf`）。
- **本包多端共享**：同一包名的多个客户端（如正式版手机与 Windows 桌面版）续接同一会话时，若本包已有托管进程在运行，则直接附着复用（`host.Manager.Start` 按会话号找到它），不另起进程；各连接经 `host.sock` 各自从 `out.jsonl` 跟读输出，输入由 host-run 按整行排队写进 CLI 的标准输入；仅离开/断开自己不结束进程，没有连接接着且闲满闲置超时时 host-run 自行结束进程并退出。用户主动停止、删会话、换账号、删主机或改共享目录挂载时才执行真实 `stop`。
- **外部占用与接管**：
  - 会话正被本包之外的进程占用时，`host.Manager.Start` 不起进程，连接直接以 `reason=held_elsewhere` 结束，核心置位 `conv.state.blocked`，界面展示「别处运行」卡片（`ExternalSessionNotice.kt`）。
  - 外部进程空闲或等待确认时，用户点「接管会话」发送 `conv.handoff`，核心向该进程发 `SIGINT`（退出行为见下文「会话结束、插话与轮次边界」），待其退出后解除 `blocked`（轮询与状态机细节见 `docs/core.md`）。
  - 反向交接：终端侧在 `SessionStart` 的 `resume` 钩子中配置 `zeta-helper session-start`，Zeta 空闲托管进程自动释放（`reason=released`），未发送消息退回输入框。
- **tmux 窗口（`DeskWindows`）**：远程主机上的会话在 tmux 会话 `zeta` 中维护轻量提示窗口（生命周期见 `docs/core.md`）；外部调用统一经无版本号软链 `~/.cache/<ZETA_NAME>/bin/zeta-helper`。

## 2. `stream-json` 实测行为（2.1.327–2.1.333）

### 消息、回退与分支
- 标准输入的用户消息可携带 `uuid`，即该消息在会话记录中的 `uuid`；标准输出包含 `command_lifecycle`（`queued` / `started` / `completed` / `cancelled`）。
- 会话记录的 `parentUuid` 不是单链（并行工具调用会分叉），从末尾单向回溯会漏步骤。
- `rewind_conversation` 将会话截断到某条用户消息之前（`target_message_uuid`），会话 ID 不变，支持截断第一条。须携带 `last_seen_user_message_uuid`，否则目标之后有新轮次会返回 `stale_target`。截断失败也可能回 `success`，须检查 `rewound` 与 `reason`。记录文件只追加一行 `last-prompt`（`explicit`、`rewound`、`cutUuid`），旧内容仍在文件里，读历史时须据此裁剪。不使用隐藏参数 `--resume-session-at`（它不写裁剪标记）。
- `--resume <id> --fork-session` 的新会话在收到首条消息时才写入记录文件，`--name` 指定标题。

### 模型、权限模式与默认值（2.1.328–329）
- **续接模型**：`--resume`（含 `--fork-session`）不带 `--model` 时沿用记录里的模型；`--model default` 强制使用内置默认模型（覆盖 `settings.json` 与记录）；思考强度不自动恢复。记录里的模型下线时仍会尝试，API 拒绝后可用 `set_model` 切换（`helper/tests/contract/resume`）。终端里用 `/model` 切过的模型不会自动恢复，仅在记录中留下一句 `Set model to …`，核心读历史时（`helper/claudestore/timeline.go` 与 `helper/internal/sessions/history.go`）据此提取 `switched_model`，由 Zeta 启动进程时显式传入。
- **权限模式**：`set_permission_mode` 无需等待应答即可紧跟发消息，本轮即按新模式执行。启动进程若不带 `--allow-dangerously-skip-permissions` 则无法切入 `bypassPermissions`（报 `bypass_not_launched`），因此 Zeta 启动进程始终携带该参数（实测其本身不放行权限，也不改变发给模型的提示词与工具清单；`helper/tests/contract/unattended`）。
- **默认值**：不带 `--permission-mode`、`--model` 启动时读取 `settings.json` 的 `permissions.defaultMode` 与 `model`；`update_settings`（`source: userSettings`）把思考强度写入 `modelSettings.<完整模型 ID>.effortLevel`。使用已保存中转时，默认模型改写该中转配置。

### 会话结束、插话与轮次边界（2.1.329–330）
- `-p` 模式不识别 `/exit`，须发控制请求 `end_session`：返回 `success`，进行中的轮次按打断收尾，正常触发 `SessionEnd` hook（`reason=other`），即使输入管道未关也会自行退出（空闲退出码 0，中途停止退出码 1）。`host-run` 先发 `end_session`，超时未退再依次 `SIGTERM`、`SIGKILL`（`helper/tests/contract/code`）。
- 交互式终端中的 `claude` 收到 `SIGINT` 行为等同 `/exit`（退出码 0，打印 `claude --resume <id>`；`SIGTERM`/`SIGHUP` 退出码分别为 143/129）。`~/.claude/sessions/<pid>.json` 的 `status` 包括 `idle`、`busy`、`shell`（跑 `!` 命令）、`waiting`（带 `waitingFor`）。
- 轮次进行中发来的消息会触发 `command_lifecycle started` 并在下一个工具边界并入当前轮次，两条消息只产出一个 `result`。`interrupt` 回应包含 `still_queued`；`cancel_async_message` 可撤回排队消息。在 `initialize` 中声明 `perTaskStopAffordance` 后，`interrupt` 只停当前轮次，不连带杀掉后台子代理（`helper/tests/contract/task`）。
- `result` 行 JSON 键序不固定，且其后仍可能出现 `command_lifecycle`、`task_notification`、`background_tasks_changed`；判断轮次起止看最后一个开始/结束事件，不看最后一行。后台任务结束时 Claude Code 会主动发起新一轮（无前置用户消息的 `system init`）。

### 后台任务、交互确认与子代理（2.1.328–332）
- **后台任务**：`background_tasks_changed` 给出在跑全量清单且先于 `task_started` 到达；结束事件为 `task_updated`（`patch.status`）与 `task_notification`。`get_task_output` 读取后台命令/监视器最后 8 KiB 输出（子代理返回 error）；`stop_task` 对未知 ID 也回 `success`，须以后续事件为准。停止后台命令不另起一轮，子代理结束会另起一轮。Monitor 的 `task_type` 同样为 `local_bash`，需按发起工具区分。
- **交互确认**（`helper/tests/contract/interaction/interaction_test.go`）：发给 Zeta 的仅含 `can_use_tool`（工具确认、`ExitPlanMode`、`AskUserQuestion`）与 `elicitation`（MCP 表单/网址）。主对话与后台子代理确认可并行挂起（子代理带 `agent_id`）；重新 `initialize` 的 `pending_permission_requests` 返回全部未答确认（不含 `elicitation`）。多端同时答同一确认时以先到为准，另一端看到同 `tool_use_id` 的工具结果即自动收起确认框。「以后不再问」将 `permission_suggestions` 原样回传 `updatedPermissions`；拒绝带 `interrupt` 等同 Esc（`aborted_tools`），不带则把 `message` 交给模型。
- **内置命令与文件快照**：`{"type":"bash_command","uuid","command"}` 对应终端 `!`，直接执行并回放 `<bash-input>`/`<bash-stdout>`，无 `result` 且不请求模型、不写会话记录。带 `"shouldQuery": false` 的用户消息只写入上下文与记录，不请求模型。文件快照需启动时设 `CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING=1`，`rewind_files`（`user_message_id`、`dry_run`）跨进程 `--resume` 仍有效。
- **子代理**：默认后台运行，前台需 `run_in_background: false`。记录位于 `<项目>/<会话 id>/subagents/agent-<id>.jsonl`，配套 `agent-<id>.meta.json` 含 `toolUseId`、`finished`、`stoppedByUser`。前台子代理在主输出流中不送文本，子代理查看页统一由核心按偏移增量读取记录文件（`helper/claudestore/subagent.go` 与 `helper/internal/sessions/subagent.go`）。`finished` 与 `task_notification` 到达顺序不固定，结局以 `task_notification` 为准，结束后需等记录不再增长再停止读取。

### SessionStart hook 的附加上下文（2.1.333）
以下基础路径由 `helper/tests/contract/hookcontext` 锁定；纯文本输出、非零退出码、超长 `<persisted-output>`、`/clear` 与 `--fork-session` 这 5 项边界为隔离 `HOME` 实测结论，尚未纳入该契约测试。
- **输出里**：进程刚起来（`SessionStart:startup`、`resume`、`fork`）、`/clear` 的 `conversation_reset` 之后（`SessionStart:clear`）和压缩时（`SessionStart:compact`）各跑一次 SessionStart hook，每个 hook 一行 `system`/`hook_started` 和一行 `hook_response`（`hook_event`、`hook_name`、`stdout`、`stderr`、`exit_code`、`outcome`），都排在下一轮的 `init` 之前；压缩时的还排在 `compact_boundary` 之前。`stdout` 是 hook 输出的原文。别的 hook 事件默认不出现在输出里。
- **记录里**：hook 输出的 JSON 里的 `hookSpecificOutput.additionalContext` 写成 `hook_additional_context` 附件，几个 hook 的合成一条、按跑完的先后排，空的不收，几个 hook 给了同样的一段各写一遍，退出码不为 0 的 hook 给的也收；超过 10000 个字符的一段写成 `<persisted-output>` 开头的预览（原文另存在会话目录的 `tool-results/` 里）。纯文本输出只进 `hook_success`，`systemMessage` 另成 `hook_system_message`，都不在这个附件里。进程刚起来的那次等下一条用户消息才写（排在那条消息前面），压缩时的在压缩那一轮里写（排在压缩标记之后）。
- **不重复**：最后一次压缩之后记录里有过的一段不再写，按段比对、不只比最近一次；被剪掉的那几轮（`rewind_conversation`）里有过的也算；`--fork-session` 复制出的会话带着原会话的各段。压缩之前有过的会重新写。`/clear` 之前还没写下的不带到新会话。
- Zeta 两处都照这个显示成一条提示，排在之后的下一条用户消息后面：读历史时读附件（`helper/claudestore/timeline.go` 的 `hookContext`），进程在跑时从 `hook_response` 得出（`helper/conv/hookcontext.go`）。
