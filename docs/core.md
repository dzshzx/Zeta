# Go 核心约束与非显性边界

RPC 方法、参数结构与状态机以源码为准（`helper/corehandlers.go`、`helper/conv/manager.go`、`helper/coreapi/`、`helper/sessionproto/`、`hub/mobile/`）；本文只记源码中读不出的架构边界、跨端兼容与生命周期约束。

## 支持的工具与核心模块边界

- **AGY-first & Codex 双引擎**：核心仅支持 **Antigravity CLI（`agy`，新建默认首选）** 与 **Codex CLI（`codex`）**。`harnessdef.Lookup` 与 `sessionproto.ParseHarness` 严格 fail-closed 校验 `"agy"` / `"codex"`，缺失或传入不支持的引擎名一律报错；新建默认引擎经 `harnessdef.DefaultNew()` 取 `agy`，不作旧数据静默回退。
- **核心包职责**：
  - `helper/harnesscfg`：管理 Antigravity 与 Codex 的配置、权限、MCP、插件、技能与默认项；其叶子包 `helper/harnesscfg/agyparse` 仅依赖本仓底层无状态/文件安全叶子包（`atomicfile`、`filelock`、`internal/fsutil`、`sessionproto`），隔离 Antigravity 路径、Git 工作区、MCP、模型与配置解析。
  - `helper/sessionstore`：提供与具体工具无关的会话存储中性类型与通用读取/导出辅助，具体会话记录读写分别由 `helper/agystore` 与 `helper/codexstore` 提供。
  - `helper/switchcli`：提供 `zeta-helper switch` 统一多工具（`agy` / `codex`）账号与中转冷切换入口。
  - `helper/bridgeproto`：核心/托管进程与 `agybridge` / `codexbridge` 之间的强类型中性 NDJSON 总线协议（`bus_protocol: 2`），详述见 [总线协议](bridge-protocol.md)。

## 协议兼容性

- **协议只往前改（Core v11 / AndroidBridge v2 / Bus v2）**：允许删除或改变字段和语义，不保留只为旧版本服务的分支。破坏性更新须在提交和发版说明中显式标明，同一版只递增一次 `helper/core.Protocol`（现为 `11`，`helper/serve.go` 的 `serveProtocol` 与 `client/hostlink/serve.go` 的 `Protocol` 同源对齐）。核心在 `core_hello` 报协议号，客户端必须先完成 `core.client` 握手并显式携带一致协议号，未握手或版本不一致时返回 `code: "protocol_mismatch"` 终态拒连并提示更新。Android 端与中枢 `hub/androidbridge` 同样执行双向 **Protocol v2** 握手（`hello` 与 `init` 均须携带 `protocol: 2`，失配返回 `code: "protocol_mismatch"`）。用户数据通过显式版本迁移完整承接。
- **公共协议类型放 `helper/sessionproto`**：只放类型、常量与纯函数，不依赖核心其余包，供核心与 Go 客户端共用，不各写一份。
- **回复中发送与排队元数据（`conv.send` / `conv.state`）**：
  - `conv.send` 的 `busy_mode` 可选值：`after_step`（默认，当前步骤完成后发送）、`interrupt`（立即打断当前轮并重开新轮）、`after_turn`（暂扣在核心会话层，整轮 `result` 后再开启新轮）。
  - `conv.interrupt` 只停核心已经收到的：客户端在消息还没送到时点停止，要在那条消息送到后再停一次。停止和消息一起到达命令行工具时，这一轮不会开始，也没有 `result`，只有这条消息的 `cancelled`；核心把它放回输入框，按已停止结束。
  - `conv.state` 的 `queued[]` 各项携带 `wait_mode`（`after_step` / `interrupt` / `after_turn`）与 `can_cancel`（布尔值，缺失按 `true`）：声明 `step_inject_non_cancellable_v1` 能力的引擎（Antigravity、Codex）在 `after_step` 提前递入子进程后标 `can_cancel: false`，两端据此隐藏/禁用单条撤回与删除入口，仅保留 `conv.steer`（立即打断并发送）。
- **Codex 异步提问**：`prompts[].async_question` 为真时仍可发消息，同步审批优先。按 `questions[].answer_key` 关联同名问题，`conv.answer` 只交回实际作答的项，全部跳过时只收起请求。非空回答随原提问的控制应答提交，桥接只向当前轮次插话，先于等整轮结束的消息送达。原轮已结束或插话失败时退回输入栏。同组部分问题已答时，沿用原请求号更新剩余问题。另一端已答的题和本轮结束时的待答提醒会撤回，未发送的文字留给用户自行发送。
- **会话标题**：`conv.state.title` 只传正式标题，`preview` 单独传首句。界面显示时才用首句补空标题，重新打开会话时两者分别传回。
- **本轮开始时刻（`conv.state.turn_started_at`）**：核心在每轮开始时（发出消息、引擎自行起轮、排队消息接着开始）按主机时钟记下，在忙时下发，闲着为 0。中枢拿它与执行树根节点的 `startedAt`（同一台主机的时钟，取自工具记录）比较，判定本轮派出的子代理，按秒取整（Antigravity 记录只精确到秒），只认核心报的忙碌。核心接回托管进程时不知道本轮何时开始，下发 0，此时只按在跑的节点算。
- **工作流（Workflow）与协同队伍（Antigravity swarm）不混进执行树**：`conv.agent_tree` 推送仍带工作流的节点，`sessionproto.SplitWorkflowNodes` 把它们分出来，`AgentTreeState.Workflows` 单独给每次运行的进度，`Roots` 与各计数只管其余的。在跑时以后台任务的进度为准（有没开始的阶段和排队的），结束后以磁盘上的整份结果为准。
- **协同成员的身份取自协调者交办的原话**（`helper/agystore/swarm_identity.go`）：`identity` 原样下发，`kind` 只决定头像画哪种；读不出时身份留空、按普通成员画，不按名字猜。
- **主机级配置（`system.settings` / `system.set_settings` / `system.settings_watch`）、思维链翻译与 FastGUI 多端点（`system.save_fastgui_endpoint` / `system.delete_fastgui_endpoint` / `system.test_fastgui`）**：归属某台主机的配置（`default_harness`、`auto_title`、`next_suggestion`、`default_cwd`、`idle_minutes`、思维链翻译非敏感配置及 FastGUI 多端点非敏感列表/激活项/最大轮数）统一存放在该主机 `~/.config/<ZETA_NAME>/settings.json`，由核心在起进程、生成标题、下一句建议、按需翻译与视觉手机操作时直接生效并经 `system.settings_watch` 实时推送给所有已连接端；修改时支持 `if_unset` 仅填未显式设过项（用于旧客户端首次上迁）。思维链翻译与 FastGUI 均默认关闭：思维链翻译 API Key 以 `0o600` 单独存放在 `~/.config/<ZETA_NAME>/thinking-translate-key`，FastGUI 各端点 API Key 以不可变版本文件 `0o600` 存放在 `~/.config/<ZETA_NAME>/fastgui-keys/<endpoint_id>-v<key_rev>`（目录 `0o700`，绝不写入 `settings.json`、日志或任何 RPC 响应），仅在用户显式启用并配置端点后由远端主机向指定 OpenAI-compatible 端点发起请求；中枢与客户端经 `serve[bulk]` 按需调用试连与翻译，不阻塞主会话流。所有 FastGUI 端点管理与试连 RPC 顶层入参统一使用 `endpoint_id`（不与请求帧顶层 `id` 冲突）。Codex 自动压缩上限归各自 `config.toml` 经 `harnesscfg` 管理。
- **下一句建议（`conv.state.next_suggestion`）**：主会话在回合正常结束后于 `conv.state` 无条件输出 `"next_suggestion"`（清空时显式发出 `""`，不省略键）；仅在实时回合结束时生成，历史回放与搜索/导出路径只剥离隐藏标记、不恢复旧建议。
- **工具描述排序唯一来源**：`helper/harnessdef.Infos` 按 `names.title` 字母序排列并经 `system.harnesses` 下发，两端照此顺序展示；`harnessdef.All` 按默认推荐序（Antigravity 优先、Codex 次之）排列。
- **用量计时、账本与提示种类码**：`agybridge` 与 `codexbridge` 经 `bridgeproto` 上报步级计时（`StepTiming`）与独立 `thought_tokens`；Antigravity 的轮次与费用以磁盘 `transcript.jsonl` + `conv.db` + 后代子会话的 `SessionLedger` 为单一真相源（与实时上下文仪表解耦，统一走订阅等值计价并纳入 `CHECKPOINT`）。核心协议 `conv.state.usage`（`helper/usage.Usage`）下发全量 `turns`（含真实 1-based `number`、`turn_id`、`in_flight` 与原始 `StepTiming`）、跨多轮后台协同成员 `background` 及显式缺漏标记 `incomplete`（与消息分页 `earlier` 解耦）；中枢面向移动端的投影 `hub/mobile.UsageView` 将 `incomplete` 映射为 `earlier`，在 `turn_stats` 按稳定 `turn_id`（Antigravity 为 `step-<N>`）下发全量已完成轮次（排除 `in_flight && busy` 当前轮）的预格式化读数，并将 `turns` 截断保留最近 50 轮结构化明细（`n`/`turn_id`/`in_flight`/`ttft`/`speed`/`thought_tokens`），客户端查不到对应 `turns` 项时回退展示 `turn_stats` 文本。`NoticeItem` 种类码（如 `noticeCompacted*`、`noticeHookContext`）在核心侧与 `core/ChatModels.kt` 的 `NoticeCode` 集中定义，UI 层不裸写字符串。

## D7 存储管理

- **D7 存储清理项（`helper/internal/harness/`）**：主机侧保留四类按工具归组的清理计划与对话项目汇总：
  - `agy-cache`：清理 `~/.gemini/antigravity-cli/{cache,scratch,crashes}` 中非符号链接旧条目（跳过 10 分钟内新鲜文件，严禁触碰 OAuth 凭据、`settings.json`、`mcp*`、`plugin_data` 与会话目录）。
  - `agy-orphan`：双向扫描 `conversations`/`annotations`/`presence` 缺少对应 `brain/<id>` 的文件，以及 `brain/<id>` 既无 `conversations/<id>.{pb,db}` 又无有效 `transcript.jsonl` 的孤立/空目录（跳过活跃会话、子代理与 10 分钟内新鲜文件，按子目录拆 `parts`）。
  - `agy-logs`：清理 `~/.gemini/antigravity-cli/log` 运行日志。
  - `codex-logs`：清理 Codex 运行日志。
  - 对话记录按 `__agy__`（合并 `brain/<id>`、`conversations/<id>.{db,db-wal,db-shm,pb,lock}` 及共享摘要索引 `Rest`）与 `__codex__` 汇总。

## 侧栏会话顺序

置顶和普通对话各自按 `rank` 降序排列，活跃与结束状态不参与比较。普通会话结束时保留原位。再次启动进程后，直到主线上出现新的有效输入或完整回复，才将它移到普通对话首位一次。空闲、查看、控制指令、重命名和工具进度都不触发移动。置顶或已归档期间观察到的事件不在离开分组时补发。

- `helper/internal/sessions/position.go` 把位置、记录读取进度和占用进程身份保存在主机的 `order` 文件，首次读取已有记录时只建立基线。手动拖拽和自动上浮共用文件锁和每条会话的 `rank_rev`。输入时间、完整回复时间来自工具记录，文件属性只用于判断是否重读。缺少创建时间的旧记录沿用首次列出时的时间兜底。
- 原生 Codex 从恢复列表或 `resume --last` 进入会话时，命令行里可能没有会话号，按持有 `thread-writer-locks/<id>.lock` 的进程认占用（锁文件已删掉的不算），服务释放写锁前会话可能仍显示活跃。自己持锁的终端是普通占用，可以结束；`app-server`（常驻后台服务、远程控制、IDE 起的）一个进程托管多个对话，算共享占用，不接管、不发信号，结束时报错说明。Zeta 托管的 Codex 进程由托管记录认，别的托管对话里或同托管对话内再起的独立 `codex`（含嵌套 `app-server`）照算别处占着。
- 主机先按位置选出普通对话、归档对话各前 100 条，另保留全部置顶项。搜索正文与侧栏订阅共用该范围。中枢合并各主机时沿用同一比较函数，跨主机事件的先后依赖主机时钟。
- 位置写入回执和列表推送可能先后颠倒。中枢按主机和会话号暂存本地拖拽位置，按版本保留最新已确认位置。拖拽失败时恢复该位置，其他字段继续接收推送。

## 托管进程与核心交班

- **进程不随核心重启而结束**：对话 CLI / 桥接由 `zeta-helper host-run` 托管，`serve` / `core` 重启、升级或崩溃不中断进行中的对话。`serve` 仅在自身构建序号严格新于运行中核心时触发 `core.handover`；新核心只接回活跃对话（回答中、待确认、有后台任务），闲置托管进程由看门狗按 `~/.config/<ZETA_NAME>/settings.json` 的 `idle_minutes` 回收。
- **Android 划掉重拉不启中枢**：HyperOS 划掉最近任务（`SwipeUpClean`）后约 1 秒会因无障碍绑定重拉进程，此时不主动拉起 `zeta-hub`（`core/SwipedAway.kt`），待用户打开界面或触发后台能力时再启。

## Antigravity 的额度和后台命令

- 额度窗口里，`remaining` 是剩余次数，零次也是有效读数。`unavailable` 表示缺少读数。这两种情况下 `used` 为 `null`，不画进度条，不向用量统计写入百分比。按次窗口到期后须重新查询才能知道余额。
- `manage_task` 调用成功只代表请求处理完毕。主动停止有明确的取消回执，跳过停止或只给出 `DONE` 与日志路径时，要等父会话的退出码才能区分执行成功与失败。
- ACP 的 `usage_update.used` 表示当前上下文占用。`_meta.antigravity.turnUsage` 为本轮累计用量，只有轮外回复取最后一次推送结算。普通轮次以 `session/prompt` 应答为准。
