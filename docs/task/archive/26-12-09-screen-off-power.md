# Android 息屏与后台省电优化

目标：在保持「不区分发起端、所有关注中的远端对话在等待确认与轮次结束时正常提醒」的前提下，消除桌面端与手机端同时连接时的息屏高频推送、跨会话杂包唤醒、息屏通知轮询及后台连接滞留，使远程长任务期间手机息屏收包与唤醒接近空闲水平。

## 进度

- [x] 核心按单客户端拆分亮屏退后台与息屏静默推送，并收紧 Swarm 空闲轮询（见「核心单客户端静默分流与 Swarm 轮询」）
- [x] 收口 `phone.reply_started` 跨会话广播与额度推送级联唤醒（见「跨会话推送与额度收口」）
- [x] Android 息屏冻结超级岛进度并停掉 5 秒轮询（见「Android 息屏焦点与通知冻结」）
- [x] 详情页改用生命周期感知订阅且保留本地缓存（见「详情页生命周期订阅」）
- [x] 修复后台对话滞留、选项覆写竞态与 `retireWhenIdle` 误杀（见「对话回收与选项并发竞态」）
- [x] SSH 保活按最近收包时刻动态顺延并消除空闲空转（见「SSH 传输保活收紧」）

## 核心单客户端静默分流与 Swarm 轮询

- **现状**：
  - `helper/conv/conv.go` 的 `allHoldersAway()` 要求全部持有者均为 `Away=true` 才把推送周期从 `100 ms` 放宽到 `2 s`，且 `broadcastState`/`broadcastItems` 无差别广播给全部持有者；桌面版不调用 `SetAway`（`hub/away.go`），与手机同持同一远程对话时手机息屏仍持续收到 `100 ms` 级增量（含每秒变化的 `last_activity`、每次 `task_progress` 整份重发的 `tasks` 数组与 `liveUsage` 2 秒轮询）。
  - `Options.Away` 同时覆盖「亮屏切到其他应用看超级岛进度」和「息屏无人观看」两种场景，无法在息屏时进一步停发 `conv.items` 流式增量而不影响亮屏超级岛。
  - `helper/conv/swarm.go` 的 `pollInterval()` 在无 watcher 路径未检查 `allHoldersAway()`，全员退后台且已无活跃成员时仍每 3 秒或 10 秒持续读盘；`helper/conv/manager.go`（`conv.options`）与 `helper/conv/conv.go`（`Hold`）也未联动唤醒 `swarm`。
  - `hub/events.go` 先于 `state.delta` 向管道写入 `turnFinished` 事件，`ZetaHubClient.kt` 的 `dispatchNextQueuedEvent()` 在 `latestChangedSeq == syncedSeq` 时可能先派发事件，息屏停流后会导致 `TurnAlerts.autoRead` 或复用会话的 `ScheduleRunner` 读到旧回答。
- **做法**：
  - 区分「亮屏退后台（`Away=true`）」与「息屏静默（新增独立选项字段如 `Silent`，由 Android 端平台交互态经 `hub` 传入）」：
    - 亮屏退后台按单个客户端独立以 `2 s` 节流推送，不受桌面端 `Away=false` 拖累，保留亮屏超级岛实时步骤；
    - 息屏静默对单个客户端暂停推送 `conv.items` 流式增量与非紧急 `conv.state`（`last_activity`、`tasks` 细碎进度、`usage` 等），仅即时放行关键字段（`prompts`、`blocked`、`session`、`title`、`process`、活跃后台计数在 `>0` 与 `0` 之间切换、错误、`turnFinished`）。
  - 保留单一共享 `lastState`/`published`，在 `Conversation` 中新增受单 goroutine 保护的 `awayResync map[int]bool`（在 `New` 初始化，在 `Hold` 与 `Manager.release` 清理）：
    - 仅当对静默客户端实际跳过推送时置 `awayResync[client] = true`；
    - `turnFinished` 对静默客户端不推送全量 `conv.items`，仅推送关键状态与附带本轮最终回答的 `conv.turn(finished)`，同时修正 `ZetaHubClient.kt` 事件与 `state.delta` 派发顺序，并让 `TurnAlerts.autoRead` 优先或回退读取 `event.answer`；
    - 客户端切回非静默时（按单客户端 `prevSilent && !nextSilent` 判断，不看 `allHoldersAway()`），先冲刷共享状态（期间跳过 `awayResync` 客户端），再从 `Hold()` 抽出的 `sendFullSnapshot`（`c.lastState == nil` 时回退 `c.stateFields()`）补齐并清掉标记。
  - `helper/conv/swarm.go` 的 `pollInterval()` 仅在 `!busy && s.workingCount() == 0 && allHoldersAway()` 时返回 `(0, false)`（`workingCount() > 0` 保留低频轮询以感知成员结束，守住 `TestAgySwarmActivePreventsReleaseAndCountsActivity`）；在 `conv.options` 与 `Hold` 补齐 `c.swarm.syncPoll()` 和异步 `c.swarm.wakeFromAway()`。
  - 同步更新 `docs/core.md` 协议描述并执行 `hub/scripts/assets.sh` 刷新内嵌产物。
- **验收**：
  - 新增 `helper/conv` 与 `hub` 并发单元测试（含 `-race`）：桌面端前台 100 ms 流式输出期间，息屏静默客户端收到的过程帧数为 0，`prompts` 与 `turnFinished` 即时送达且附带最终回答，亮屏退出静默后条目与状态 100% 对齐；亮屏退后台客户端保持 2 s 级更新，`TestAwayThrottlesStreamingChangedButNotCriticalOrWatching`、`TestAgySwarmActivePreventsReleaseAndCountsActivity` 与 `TestMethodsMatchTheDocs` 全通过。
  - 真机实测：桌面端持续跑 3～5 分钟长对话（含工具调用与子代理）时，息屏手机的 Zeta 收包量与 Wi-Fi 唤醒次数降至仅剩心跳与结束/确认包，亮屏回到应用后内容完整无缺失。

## 跨会话推送与额度收口

- **现状**：
  - `helper/conv/events.go` 在 `if fromSubagent` 之前调用 `c.replyStarted(...)`（子代理调用手机工具同样依赖 `PhoneTools.onReply` 轮换控件表），导致远程主机上任意普通对话及其全部子代理的每轮模型回复都会经 `helper/internal/phonehub/hub.go` 跨 SSH 推送 `phone.reply_started`，且走事件通道绕过 `awayWakeDigest` 唤醒 Android 主线程。
  - `hub/chat.go` 的 `runConnected` 无条件对全部内置工具订阅 `quota.watch`，`quotaUpdater` 每次收到 `quota.snapshot` 递增 `h.accountsSeq`，既穿透 `hub/mobile/mobile.go` 的 `awayWakeDigest()`，又触发 `hub/mobile/delta.go` 将所有活跃对话标为 `composerDirty`；且 `helper/corehandlers.go` 的 `quota.watch` 走 `HandleAsync`，存在乱序与客户端断连后写回 `b.clients` 泄漏风险。
- **做法**：
  - 保留 `helper/conv/events.go` 中 `c.replyStarted` 位于 `if fromSubagent` 之前的行为，改在 `helper/internal/phonehub/hub.go` 收口：受 `h.mu` 保护维护 `usedHosts map[string]map[string]struct{}`（按 `hostKey -> clientKey` 集合追踪，空 `clientKey` 用哨兵键），仅在 `handleCall` 的 `prov.Send(push)` 成功后登记、`handleClientClosed` 删除对应 `clientKey`（集合为空才删 `hostKey`），并在托管进程退出时清理、`core.handover` 时随 `Hosted` 交接；`OnReplyStarted` 仅对登记中的 `hostKey` 转发，同步更新 `TestPhoneHubHostEventsDeliveredWithoutHoldingConv`。
  - 将 `helper/corehandlers.go` 的 `quota.watch` 改为同步 `m.Handle`。
  - 在 `hub` 中拆分 `quotaSeq`（供 `quotaUpdater` 触发 `AccountsChanged`，不进 `awayWakeDigest()` 也不标 `composerDirty`）与 `accountsSeq`（保留账号与中转切换对前台输入栏模型菜单的 `composerDirty` 驱动）。
  - 在 `chatConn` 记录 `quotaWatched` 状态，复用现有 `WatchQuota(ctx, false/true)` 保持新旧 `zeta-helper` 兼容：息屏静默且不处于 OAuth 登录中（`!loginActive`，避免丢失 `QuotaPush.Login` 回调）时暂停或延迟订阅，退出息屏静默时按 `quotaWatched` 补订。
- **验收**：
  - 单元测试验证：未调用过 `phone.call` 的对话及其子代理不产生 `phone.reply_started` 推送；调用过手机工具的主代理与子代理（含 `core.handover` 后）控件表轮换正常；`quota.snapshot` 推送不再唤醒后台或触发无关 `composerDirty`；切账号/切中转后模型菜单刷新与浏览器 OAuth 登录收尾测试全通过。

## Android 息屏焦点与通知冻结

- **现状**：
  - `HubHost.kt` 的 `registerScreenOffReceiver` 仅监听 `ACTION_SCREEN_OFF` 未监听 `ACTION_SCREEN_ON`，且未把屏幕交互态传入焦点归约。
  - `FocusCoordinator.kt` 与 `TurnAlerts.kt` 不区分亮屏退后台与息屏，只要有远端对话在跑就每 5 秒执行 `liveTick` 轮询，并在步骤变化时通过 `startForeground` 重发带小米焦点通知与超级岛参数的通知；若息屏时让 `resolveProgress` 返回 `null`，则会把 `ID_STATUS` 通知在 `CHANNEL_ALERT` 与 `CHANNEL_SERVICE` 间来回切换闪烁、抹掉 AOD 焦点并清空 `lastProgress`。
- **做法**：
  - 扩展 `HubHost.kt` 同时监听 `ACTION_SCREEN_OFF` 与 `ACTION_SCREEN_ON` 并通知 `TurnAlerts.activityChanged()` 及同步平台交互态给 `hub`。
  - 在 `TurnAlerts.snapshot()` 中直接读取 `PowerManager.isInteractive`（不依赖仅在无障碍开启时挂载的 `ScreenLock`）写入 `FocusSnapshot.interactive`（默认值 `true`）。
  - 在 `FocusCoordinator` 中：当 `!snapshot.interactive` 时保持当前 `AgentFocus.Progress` 与 `lastProgress`/`progressThrottle` 冻结不变（不切换通知渠道，保留 `Waiting` 与完成通知），并在 `liveTickDelay` 顶部优先判断 `if (!hasAnswering || !snapshot.interactive) return null`（排在 `capsuleVisible` 之前），同时置 `progressFlushDelayMs = null`；亮屏收到 `ACTION_SCREEN_ON` 后立即重算恢复。
- **验收**：
  - 纯 JVM 单元测试覆盖 `FocusCoordinator` 在 `interactive=false/true` 切换时不切换渠道、不丢 `lastProgress`、`liveTickDelayMs` 与 `progressFlushDelayMs` 归零、等待确认与完成通知正常触发。
  - 按 `tools/acceptance` 命中的真机手动验项核对 `island-waiting`、`notice-card`、`island-progress`、`capsule-island` 与亮灭屏无闪烁。

## 详情页生命周期订阅

- **现状**：
  - `AgentTreeBoardScreen.kt`、`SwarmBoardScreen.kt`、`BackgroundTasksScreen.kt`（`TaskDetail`）与 `SubagentScreen.kt` 均通过 `DisposableEffect` 订阅远端实时推送，停在这些页面息屏或切后台时不会退订；且 `Conversation.kt` 的 `watchSubagent`/`watchSwarm`/`watchAgentTree(..., false)` 会同步清空本地缓存与筛选器，`BackgroundTasksScreen.kt` 与 `SubagentScreen.kt` 各有一处 UI 读取漏用 `whileStarted`。
- **做法**：
  - 在 `app/src/main/kotlin/com/dzshzx/zeta/ui/components/Remembered.kt` 新增 `@Composable fun WatchWhileStarted(vararg keys: Any?, onStart: () -> Unit, onStop: () -> Unit)`，使用 `rememberUpdatedState` 包装回调并在 `repeatOnLifecycle(Lifecycle.State.STARTED)` 内配对 `currentOnStart(); try { awaitCancellation() } finally { currentOnStop() }`。
  - 将「生命周期暂停/恢复远端推送」与「离页 `onDispose` 清理本地缓存和筛选器」拆开：`ON_STOP` 仅发 `watch=false` 停掉核心轮询，不清空 `swarmBoard`/`agentTreeBoard`/`subagents` 与当前筛选词，`ON_START` 按最新筛选词恢复订阅。
  - 补全 `BackgroundTasksScreen.kt` 与 `SubagentScreen.kt` 两处漏用的 `whileStarted`。
- **验收**：
  - Robolectric 生命周期测试（标注 `@Category(RobolectricTests::class)`）验证 `ON_STOP -> ON_START` 配对停/启远端订阅、不清空本地缓存且保留最新筛选词，离页销毁时正常清理缓存。

## 对话回收与选项并发竞态

- **现状**：
  - `hub/open.go` 的 `syncOpenedConvConfig` 与 `hub/away.go` 的 `syncOneConvAway` 重复；`refreshOpenedOptions`（`hub/open.go`）与 `ApplyOptions`（`hub/remote.go`）在异步协程里调用整份覆写的 `conv.SetOptions`，会与并发切换的 `SetDesiredAway` 竞态并覆盖 `Away`。
  - `hub/open.go` 的 `finishOpening` 在 `h.activityInProgress` 刚结束瞬间可能把 `openRunningFromActivity` 的条目留在 `hub.convs` 且 `closeWhenIdle=false`，Kotlin 侧 `shouldLazyCreate` 为假不建对象、永不发 `bg.leave`，导致幽灵条目永久锁死 `chatConn`。
  - `ConversationStore.kt` 的 `retireWhenIdle` 每次直接 `postDelayed` 不取消同一对话旧任务，`onPendingChanged` 未调用 `retireWhenIdle`，且切后台时对闲置 `current` 对话或正在展示胶囊/结果卡片/详情页的对话存在误释放风险。
- **做法**：
  - 删除 `syncOpenedConvConfig`，在 `finishOpening` 直接调用 `h.syncOneConvAway(conv)`；将非 `Away` 选项更新拆为 `SetBaseOptions`（在单次 `c.mu` 锁内保留现有 `c.spec.Options.Away` 并递增 `optSeq`，严格遵守 `optMu -> mu` 锁序后走统一 `FlushOptions`），供 `refreshOpenedOptions` 与 `ApplyOptions` 调用。
  - 保留 `hub/open.go:339` 的 `h.activityInProgress` 防刚打开误杀（守住 `TestTrackRunningOpensBackgroundFromActivity` 等 3 个测试），为 `openRunningFromActivity` 设 `closeWhenIdle: true` 且在 `reapIfIdle` 对 `trackRunning` 同步检查 `!h.activityInProgress`，由 `conv.activity` 变闲时触发幽灵条目回收；在 `reuseExisting` 命中 `req.foreground == true` 时重置 `e.closeWhenIdle = false`。
  - `ConversationStore.kt` 的 `retireWhenIdle` 按对话记录并 `removeCallbacks` 取消旧定时，在 `onPendingChanged` 补调用，同时收紧回收条件：不对普通闲置 `current` 仅因切后台就 `leave()`（由 `hub/away.go` 关闭空闲远端连接），并排除 `watchLive`、悬浮胶囊、结果卡片与活跃详情页中的对话。
- **验收**：
  - `hub` 与 Android 单元测试验证：并发 `ApplyOptions`/`refreshOpenedOptions` 与 `SetAway` 不覆盖 `Away`；`conv.activity` 变闲后幽灵条目可自动回收且原有 3 个 `trackRunning`/`reopen` 测试全绿；`retireWhenIdle` 不误杀前台切后台、胶囊或卡片展示中的对话。

## SSH 传输保活收紧

- **现状**：
  - `client/sshlink/links.go` 的 `keepalive` 循环使用固定 15 秒 `Ticker`，即使刚收到对端数据或 `lk.active == 0` 闲置等待期仍每 15 秒唤醒协程并无条件发送 `keepalive@openssh.com`。
- **做法**：
  - 直接复用已有的 `heardConn`（`line.heard()`）：发包前计算 `since := max(time.Since(line.heard()), 0)`（钳制防系统时间回拨），若 `since < pause` 则使用单次 `time.Timer`（直接调 Go 1.27 `timer.Reset(pause - since)`，不写旧式 drain）顺延等待，保持断连探测上界不超过 `pause + wait`。
  - `lk.active == 0` 时挂起等待每条连接独立的 `wake` 通道（持 `lk.mu` 且校验 `lk.conn == c` 时非阻塞发送，所有 `select` 监听 `<-stop`），不退出协程，并确保空闲重用连接进入 `lk.session(c)` 时受 `ctx` 或探活保护。
  - 将等待与探测拆分为辅助函数，保持认知复杂度 `gocognit ≤ 30`。
- **验收**：
  - `client/sshlink` 全量 `-race` 单元测试（含 `TestKeepaliveDropsSilentConnection`）通过，新增用例覆盖有持续回包时不发冗余 `keepalive@openssh.com`、`lk.active` `1 -> 0 -> 1` 复用不丢保活以及 `gocognit` 门禁通过。

## 暂不并入项（另行评估）

- `hostlink.Serve` 30 秒 JSON `ping` 与 `helper/serve.go` 90 秒 `serveIdle` 长周期协议协商（息屏停流后每分钟仅 2 个极小保活包，收益远低于主路径）。
- `hub/away.go` 退后台销毁 `WatchSessions` 增加 10～20 秒短宽限防抖（优化瞬切/瞥屏冷重建延迟）。
- `FocusCoordinator.kt` 本机对话等待确认且存在 `backgroundTasks > 0` 时的 `PARTIAL_WAKE_LOCK` 持有边界收敛。
- `PhoneScreen.kt` 700 ms 轮询改为 `ZetaAccessibilityService` 响应式状态（仅在设置二级页存在且读取内存单例，可随手单独清理）。
