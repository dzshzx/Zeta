package com.dzshzx.zeta.core

import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** [FocusCoordinator] 纯 JVM 单元测试：覆盖焦点优先级、胶囊与超级岛互斥、保活/唤醒锁与完成通知切换、 实例级响铃去重、工具详情补拉、进度节流与轮询间隔。 */
class FocusCoordinatorTest {
    private fun bashPrompt(id: String) =
        PermissionRequest(
            requestId = id,
            toolName = "Bash",
            input =
                buildJsonObject {
                    put("command", "ls -la")
                    put("description", "列出文件")
                },
            notice = "Claude 想用 Bash",
            look = ToolLook(icon = "terminal", title = "列出文件"),
        )

    private fun questionPrompt(id: String) =
        PermissionRequest(
            requestId = id,
            toolName = "AskUserQuestion",
            input = JsonObject(emptyMap()),
            questions =
                listOf(
                    Question(
                        "先改哪个？",
                        "顺序",
                        listOf(QuestionOption("界面", ""), QuestionOption("文档", "")),
                        multiSelect = false,
                    ),
                ),
            notice = "有问题需要你回答",
            asksInput = true,
        )

    private fun conv(
        key: String = "c1",
        title: String = "修 bug",
        backend: String = Backends.LOCAL,
        active: Boolean = true,
        busy: Boolean = true,
        backgroundTasks: Int = 0,
        offline: Boolean = false,
        quiet: Boolean = false,
        pending: UserPrompt? = null,
        step: Step = Step("正在思考", StepKind.THINKING),
        agentDisplayApp: String? = null,
    ) =
        ConversationStatus(
            key = key,
            title = title,
            backend = backend,
            active = active,
            busy = busy,
            backgroundTasks = backgroundTasks,
            offline = offline,
            quiet = quiet,
            pending = pending,
            step = step,
            agentDisplayApp = agentDisplayApp,
        )

    @Test
    fun focusPriorityWaitingBeatsProgressBeatsPlainKeepAlive() {
        val coordinator = FocusCoordinator()

        // 1. 进行中对话（未静默、无胶囊）-> Progress 焦点
        val progress =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(key = "c1", title = "对话一", step = Step("运行 ls", StepKind.TOOL)),
                            conv(key = "c2", title = "对话二", step = Step("正在思考", StepKind.THINKING)),
                        ),
                    monoNowMs = 1_000L,
                    wallNowMs = 10_000L,
                ),
            )
        assertTrue(progress.service.active)
        assertTrue(progress.service.busy)
        assertTrue(progress.service.wakeLock)
        assertEquals("焦点态不构造普通保活 running 列表", emptyList<String>(), progress.service.running)
        val live = (progress.service.focus as AgentFocus.Progress).live
        assertEquals("c1", live.key)
        assertEquals(2, live.runningCount)
        assertEquals(10_000L, live.startedAt)

        // 2. 第二个对话开始等用户回答 -> Waiting 抢占 Progress
        val waiting =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(key = "c1", title = "对话一", step = Step("运行 ls", StepKind.TOOL)),
                            conv(key = "c2", title = "对话二", pending = questionPrompt("q1")),
                        ),
                    monoNowMs = 2_000L,
                    wallNowMs = 11_000L,
                ),
            )
        val focus = waiting.service.focus as AgentFocus.Waiting
        assertEquals("c2", focus.key)
        assertEquals("q1", focus.requestId)
        assertFalse(focus.silent)

        // 3. 所有对话都静默（正看着或后台托管）-> 退回普通保活（focus = null，构造 running 列表）
        val quietDecision =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "c1",
                                title = "对话一",
                                quiet = true,
                                agentDisplayApp = "设置",
                            ),
                        ),
                    watchingKey = "c1",
                    monoNowMs = 3_000L,
                    wallNowMs = 12_000L,
                ),
            )
        assertTrue(quietDecision.service.active)
        assertNull(quietDecision.service.focus)
        assertEquals(listOf("对话一 · 在后台操作设置"), quietDecision.service.running)
    }

    @Test
    fun capsuleAndSuperIslandMutualExclusion() {
        val coordinator = FocusCoordinator()

        // 只有一个对话在忙且顶部胶囊正在显示它 -> 退回普通保活，不上超级岛
        val hiddenByCapsule =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", title = "操作手机")),
                    capsuleVisible = true,
                    capsuleConversationKey = "c1",
                    monoNowMs = 1_000L,
                    wallNowMs = 10_000L,
                ),
            )
        assertTrue(hiddenByCapsule.service.active)
        assertNull("胶囊占着该对话时不上超级岛", hiddenByCapsule.service.focus)
        assertEquals(FocusCoordinator.LIVE_TICK_MS, hiddenByCapsule.liveTickDelayMs)

        // 还有第二个对话也在忙 -> 超级岛承接第二个对话
        val secondShown =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(key = "c1", title = "操作手机"),
                            conv(key = "c2", title = "后台编译", step = Step("编译中", StepKind.TOOL)),
                        ),
                    capsuleVisible = true,
                    capsuleConversationKey = "c1",
                    monoNowMs = 2_000L,
                    wallNowMs = 11_000L,
                ),
            )
        val progress = secondShown.service.focus as AgentFocus.Progress
        assertEquals("c2", progress.key)
        assertEquals(1, progress.live.runningCount)

        // 胶囊退场 -> 第一个对话立刻恢复上岛
        val restored =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", title = "操作手机")),
                    capsuleVisible = false,
                    capsuleConversationKey = null,
                    monoNowMs = 3_000L,
                    wallNowMs = 12_000L,
                ),
            )
        assertEquals("c1", (restored.service.focus as AgentFocus.Progress).key)
        assertEquals(FocusCoordinator.BACKGROUND_TICK_MS, restored.liveTickDelayMs)

        // 等用户确认仍高于胶囊互斥：胶囊显示着该对话时，停下来等确认依然上岛
        val waitingWins =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(conv(key = "c1", title = "操作手机", pending = questionPrompt("q-cap"))),
                    capsuleVisible = true,
                    capsuleConversationKey = "c1",
                    monoNowMs = 4_000L,
                    wallNowMs = 13_000L,
                ),
            )
        assertEquals("q-cap", (waitingWins.service.focus as AgentFocus.Waiting).requestId)
    }

    @Test
    fun keepAliveAndWakeLockRules() {
        val coordinator = FocusCoordinator()

        // 仅外部客户端连着：保活、不标 busy、没有工具调用时不持唤醒锁
        val bridgeIdle =
            coordinator.reconcile(
                FocusSnapshot(conversations = emptyList(), externalClientConnected = true),
            )
        assertTrue(bridgeIdle.service.active)
        assertFalse(bridgeIdle.service.busy)
        assertFalse(bridgeIdle.service.wakeLock)
        assertNull(bridgeIdle.service.focus)

        // 外部客户端有手机工具调用在跑：持唤醒锁
        val bridgeCalling =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = emptyList(),
                    externalClientConnected = true,
                    phoneCallRunning = true,
                ),
            )
        assertTrue(bridgeCalling.service.active)
        assertTrue(bridgeCalling.service.wakeLock)

        // 本机环境维护中：保活、busy、持唤醒锁
        val envWorking =
            coordinator.reconcile(
                FocusSnapshot(conversations = emptyList(), environmentWorking = true),
            )
        assertTrue(envWorking.service.active)
        assertTrue(envWorking.service.busy)
        assertTrue(envWorking.service.wakeLock)

        // 对话离线重连中：保活、不标 busy、不持唤醒锁
        val offlineConv =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(active = true, busy = true, offline = true)),
                ),
            )
        assertTrue(offlineConv.service.active)
        assertFalse(offlineConv.service.busy)
        assertFalse(offlineConv.service.wakeLock)

        // 纯等用户确认：保活、busy、不持唤醒锁，无胶囊时不轮询
        val waitingOnly =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(conv(busy = true, pending = questionPrompt("q-no-lock"))),
                ),
            )
        assertTrue(waitingOnly.service.active)
        assertTrue(waitingOnly.service.busy)
        assertFalse(waitingOnly.service.wakeLock)
        assertNull(waitingOnly.liveTickDelayMs)

        // 本机仅剩后台任务（active = true、busy = false、backgroundTasks = 1）：保活且持有唤醒锁防 Doze 挂起 proot 子进程
        val localBgTasks =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(active = true, busy = false, backgroundTasks = 1)),
                ),
            )
        assertTrue(localBgTasks.service.active)
        assertTrue(localBgTasks.service.busy)
        assertTrue(localBgTasks.service.wakeLock)
        assertNull(localBgTasks.liveTickDelayMs)

        // 远程主机仅剩后台任务：照常保活但不持唤醒锁
        val remoteBgTasks =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "remote-bg",
                                backend = "r-1",
                                active = true,
                                busy = false,
                                backgroundTasks = 1,
                            ),
                        ),
                ),
            )
        assertTrue(remoteBgTasks.service.active)
        assertTrue(remoteBgTasks.service.busy)
        assertFalse(remoteBgTasks.service.wakeLock)
        assertNull(remoteBgTasks.liveTickDelayMs)

        // 远程主机对话正在回答：照常保活并展示进度焦点，但不持唤醒锁
        val remoteBusy =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "remote-1",
                                backend = "r-1",
                                active = true,
                                busy = true,
                            ),
                        ),
                ),
            )
        assertTrue(remoteBusy.service.active)
        assertTrue(remoteBusy.service.busy)
        assertFalse(remoteBusy.service.wakeLock)
        assertTrue(remoteBusy.service.focus is AgentFocus.Progress)

        // 远程主机对话叠加本机对话在回答：由本机对话持有唤醒锁
        val localAndRemote =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(key = "remote-1", backend = "r-1", active = true, busy = true),
                            conv(
                                key = "local-1",
                                backend = Backends.LOCAL,
                                active = true,
                                busy = true,
                            ),
                        ),
                ),
            )
        assertTrue(localAndRemote.service.wakeLock)
    }

    @Test
    fun liveTickRunsOnlyWhenCapsuleOrProgressFocusVisible() {
        val coordinator = FocusCoordinator()

        // 前台正在看当前对话（quiet = true，无焦点、无胶囊）：不轮询
        val watchingForeground =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", backend = "r-1", quiet = true)),
                    watchingKey = "c1",
                    capsuleVisible = false,
                ),
            )
        assertNull(watchingForeground.service.focus)
        assertNull(watchingForeground.liveTickDelayMs)

        // 退到后台由超级岛承接进度（无胶囊）：按对齐节流周期的 BACKGROUND_TICK_MS 轮询
        val backgroundProgress =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", backend = "r-1", quiet = false)),
                    capsuleVisible = false,
                ),
            )
        assertTrue(backgroundProgress.service.focus is AgentFocus.Progress)
        assertEquals(FocusCoordinator.BACKGROUND_TICK_MS, backgroundProgress.liveTickDelayMs)
        assertEquals(FocusCoordinator.LIVE_INTERVAL_MS, FocusCoordinator.BACKGROUND_TICK_MS)

        // 另一对话在回答但当前焦点是等确认（无胶囊）：不轮询隐藏的进度
        val waitingPreemptsProgress =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(key = "c1", backend = "r-1", quiet = false),
                            conv(
                                key = "c2",
                                backend = "r-1",
                                quiet = false,
                                pending = questionPrompt("q-wait"),
                            ),
                        ),
                    capsuleVisible = false,
                ),
            )
        assertTrue(waitingPreemptsProgress.service.focus is AgentFocus.Waiting)
        assertNull(waitingPreemptsProgress.liveTickDelayMs)
    }

    @Test
    fun keepAliveAndCompletedNoticeSwitching() {
        val coordinator = FocusCoordinator()

        // 首次激活自动清一次跨进程遗留的完成通知
        val firstActive = coordinator.reconcile(FocusSnapshot(conversations = listOf(conv())))
        assertEquals(CompletedNoticeAction.Clear, firstActive.completed)

        // 再次活跃同步不再重复清理
        val secondActive = coordinator.reconcile(FocusSnapshot(conversations = listOf(conv())))
        assertEquals(CompletedNoticeAction.Keep, secondActive.completed)

        // 仍有外部客户端或环境维护或后台任务时，一轮结束不另发完成通知
        val blockedByBridge =
            coordinator.onTurnFinished(
                snapshot =
                    FocusSnapshot(
                        conversations = listOf(conv(active = false, busy = false)),
                        externalClientConnected = true,
                    ),
                conversationKey = "c1",
                title = "对话一",
                conversationActive = false,
                stopped = false,
                quiet = false,
                showedResultCard = false,
                text = "已完成",
            )
        assertEquals(CompletedNoticeAction.Keep, blockedByBridge)

        // 全部空闲：停前台服务并发唯一一条普通完成通知（弹过结果卡片则静音）
        val idleSnapshot = FocusSnapshot(conversations = listOf(conv(active = false, busy = false)))
        val inactive = coordinator.reconcile(idleSnapshot)
        assertFalse(inactive.service.active)
        val posted =
            coordinator.onTurnFinished(
                snapshot = idleSnapshot,
                conversationKey = "c1",
                title = "",
                conversationActive = false,
                stopped = false,
                quiet = false,
                showedResultCard = true,
                text = "已完成",
            )
        assertEquals(
            CompletedNoticeAction.Post(key = "c1", title = "Zeta", text = "已完成", silent = true),
            posted,
        )

        // 拿到正式会话号后回到前台看着它：清掉完成通知
        coordinator.onSessionChanged("c1", "s-100")
        val watchedAfterRekey =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "s-100", active = false, busy = false)),
                    watchingKey = "s-100",
                ),
            )
        assertEquals(CompletedNoticeAction.Clear, watchedAfterRekey.completed)

        // 重新发一条完成通知，然后新对话启动 -> 激活时自动清掉旧完成通知，绝不并存 2 条
        assertTrue(
            coordinator.onTurnFinished(
                snapshot = idleSnapshot,
                conversationKey = "s-100",
                title = "对话一",
                conversationActive = false,
                stopped = false,
                quiet = false,
                showedResultCard = false,
                text = "已完成",
            ) is CompletedNoticeAction.Post,
        )
        val newTurn = coordinator.reconcile(FocusSnapshot(conversations = listOf(conv(key = "c2"))))
        assertEquals(CompletedNoticeAction.Clear, newTurn.completed)

        // 用户叫停已发过完成通知的对话时清除旧完成通知
        assertTrue(
            coordinator.onTurnFinished(
                snapshot = idleSnapshot,
                conversationKey = "c2",
                title = "对话二",
                conversationActive = false,
                stopped = false,
                quiet = false,
                showedResultCard = false,
                text = "已完成",
            ) is CompletedNoticeAction.Post,
        )
        val stoppedClear =
            coordinator.onTurnFinished(
                snapshot = idleSnapshot,
                conversationKey = "c2",
                title = "对话二",
                conversationActive = false,
                stopped = true,
                quiet = false,
                showedResultCard = false,
                text = "已中断",
            )
        assertEquals(CompletedNoticeAction.Clear, stoppedClear)
    }

    @Test
    fun completedNoticePrefersPreviewOverFallbackText() {
        val coordinator = FocusCoordinator()
        val idleSnapshot = FocusSnapshot(conversations = listOf(conv(active = false, busy = false)))
        val withPreview =
            coordinator.onTurnFinished(
                snapshot = idleSnapshot,
                conversationKey = "c1",
                title = "修复提醒文案",
                conversationActive = false,
                stopped = false,
                quiet = false,
                showedResultCard = false,
                text = "已完成",
                preview = "  已把完成通知改为展示本轮回复开头  ",
            )
        assertEquals(
            CompletedNoticeAction.Post(
                key = "c1",
                title = "修复提醒文案",
                text = "已把完成通知改为展示本轮回复开头",
                bigText = "已把完成通知改为展示本轮回复开头",
                silent = false,
            ),
            withPreview,
        )

        val fallback =
            coordinator.onTurnFinished(
                snapshot = idleSnapshot,
                conversationKey = "c1",
                title = "修复提醒文案",
                conversationActive = false,
                stopped = false,
                quiet = false,
                showedResultCard = false,
                text = "发生错误",
                preview = "   ",
            )
        assertEquals(
            CompletedNoticeAction.Post(
                key = "c1",
                title = "修复提醒文案",
                text = "发生错误",
                bigText = null,
                silent = false,
            ),
            fallback,
        )
    }

    @Test
    fun waitingRingDeduplicationIsPerCoordinatorInstance() {
        val coordinator = FocusCoordinator()
        val prompt = questionPrompt("req-1")

        // 1. 用户正看着时来请求：静默不发，不消耗首次响铃机会
        val whileWatching =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", quiet = true, pending = prompt)),
                    watchingKey = "c1",
                ),
            )
        assertNull(whileWatching.service.focus)

        // 2. 用户离开前台：首次真正发出 Waiting -> 响铃（silent = false）
        val firstShow =
            coordinator.reconcile(
                FocusSnapshot(conversations = listOf(conv(key = "c1", pending = prompt))),
            )
        assertFalse((firstShow.service.focus as AgentFocus.Waiting).silent)

        // 3. 完全相同的快照重复归约：沿用上次结果，不误覆盖为静音
        val duplicate =
            coordinator.reconcile(
                FocusSnapshot(conversations = listOf(conv(key = "c1", pending = prompt))),
            )
        assertFalse((duplicate.service.focus as AgentFocus.Waiting).silent)

        // 4. 后台拿到正式会话号或无关状态变化导致重刷：同一请求降为静音
        coordinator.onSessionChanged("c1", "s-1")
        val afterRekey =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(key = "s-1", pending = prompt),
                            conv(key = "c2", busy = true),
                        ),
                ),
            )
        val rekeyedWaiting = afterRekey.service.focus as AgentFocus.Waiting
        assertEquals("s-1", rekeyedWaiting.key)
        assertTrue(rekeyedWaiting.silent)

        // 5. 回来看一眼再离开：同一请求仍然静音
        coordinator.reconcile(
            FocusSnapshot(
                conversations = listOf(conv(key = "s-1", quiet = true, pending = prompt)),
                watchingKey = "s-1",
            ),
        )
        val leftAgain =
            coordinator.reconcile(
                FocusSnapshot(conversations = listOf(conv(key = "s-1", pending = prompt))),
            )
        assertTrue((leftAgain.service.focus as AgentFocus.Waiting).silent)

        // 6. 另一个独立的协调器实例不受影响（没有进程级静态单例）
        val anotherCoordinator = FocusCoordinator()
        val isolated =
            anotherCoordinator.reconcile(
                FocusSnapshot(conversations = listOf(conv(key = "c1", pending = prompt))),
            )
        assertFalse((isolated.service.focus as AgentFocus.Waiting).silent)

        // 7. 请求撤销后再来新请求：重新响铃
        coordinator.reconcile(
            FocusSnapshot(conversations = listOf(conv(key = "s-1", pending = null))),
        )
        val nextPrompt =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "s-1", pending = questionPrompt("req-2"))),
                ),
            )
        assertFalse((nextPrompt.service.focus as AgentFocus.Waiting).silent)
    }

    @Test
    fun toolDetailFetchHoldsPreviousProgressUntilResolved() {
        val coordinator = FocusCoordinator()

        // 先进入进行中状态
        val progress =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", step = Step("运行中", StepKind.TOOL))),
                    monoNowMs = 1_000L,
                    wallNowMs = 5_000L,
                ),
            )
        assertTrue(progress.service.focus is AgentFocus.Progress)

        // 切到需要补拉详情的 Bash 确认：先请求补拉，期间保持原进行中焦点，不重复触发补拉
        val bash = bashPrompt("bash-1")
        val fetching =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", pending = bash)),
                    monoNowMs = 2_000L,
                    wallNowMs = 6_000L,
                ),
            )
        val fetch = fetching.fetchToolDetail
        assertNotNull(fetch)
        assertEquals("bash-1", fetch!!.requestId)
        assertEquals("Bash", fetch.toolName)
        assertTrue("详情未到前暂留原进行中焦点", fetching.service.focus is AgentFocus.Progress)

        val stillFetching =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", pending = bash)),
                    monoNowMs = 2_500L,
                    wallNowMs = 6_500L,
                ),
            )
        assertNull("同一请求已在补拉中，不重复发起", stillFetching.fetchToolDetail)

        // 详情到达：发出带完整详情的 Waiting 焦点且首次响铃
        assertTrue(coordinator.onToolDetail("bash-1", "ls -la"))
        val ready =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", pending = bash)),
                    monoNowMs = 3_000L,
                    wallNowMs = 7_000L,
                ),
            )
        val waiting = ready.service.focus as AgentFocus.Waiting
        assertEquals("列出文件\nls -la", waiting.detail)
        assertFalse(waiting.silent)

        // 请求撤回后，迟到的详情回调返回 false 并被忽略
        coordinator.reconcile(
            FocusSnapshot(conversations = listOf(conv(key = "c1", pending = null))),
        )
        assertFalse(coordinator.onToolDetail("bash-1", "stale"))
    }

    @Test
    fun progressThrottlingAndSessionRekeyPreservesStartTime() {
        val coordinator = FocusCoordinator()

        val first =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(conv(key = "tmp-1", step = Step("正在思考", StepKind.THINKING))),
                    monoNowMs = 1_000L,
                    wallNowMs = 50_000L,
                ),
            )
        assertEquals("正在思考", (first.service.focus as AgentFocus.Progress).live.text)
        assertNull(first.progressFlushDelayMs)

        // 1 秒后的小步骤变化：被 5 秒节流挡住，告知 4 秒后冲刷
        val throttled =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "tmp-1", step = Step("读文件", StepKind.TOOL))),
                    monoNowMs = 2_000L,
                    wallNowMs = 51_000L,
                ),
            )
        assertEquals("正在思考", (throttled.service.focus as AgentFocus.Progress).live.text)
        assertEquals(4_000L, throttled.progressFlushDelayMs)

        // 满 5 秒后冲刷出最新步骤，且开始时间不变
        val flushed =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "tmp-1", step = Step("写文件", StepKind.TOOL))),
                    monoNowMs = 6_000L,
                    wallNowMs = 55_000L,
                ),
            )
        val flushedLive = (flushed.service.focus as AgentFocus.Progress).live
        assertEquals("写文件", flushedLive.text)
        assertEquals(50_000L, flushedLive.startedAt)
        assertNull(flushed.progressFlushDelayMs)

        // 新对话拿到正式会话号：立即绕过节流更新 key，但保留原开始时间不重置走秒
        coordinator.onSessionChanged("tmp-1", "session-9")
        val rekeyed =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(conv(key = "session-9", step = Step("写文件", StepKind.TOOL))),
                    monoNowMs = 6_500L,
                    wallNowMs = 55_500L,
                ),
            )
        val rekeyedLive = (rekeyed.service.focus as AgentFocus.Progress).live
        assertEquals("session-9", rekeyedLive.key)
        assertEquals(50_000L, rekeyedLive.startedAt)
    }

    @Test
    fun nonInteractiveFreezesProgressAndStopsTicksWithoutBreakingWaitingOrCompletion() {
        val coordinator = FocusCoordinator()

        // 亮屏退后台建立初始超级岛进度
        val awake =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", step = Step("读文件", StepKind.TOOL))),
                    interactive = true,
                    monoNowMs = 1_000L,
                    wallNowMs = 50_000L,
                ),
            )
        val initialProgress = awake.service.focus as AgentFocus.Progress
        assertEquals("读文件", initialProgress.live.text)
        assertEquals(FocusCoordinator.BACKGROUND_TICK_MS, awake.liveTickDelayMs)

        // 息屏（即使胶囊标志仍为真且步骤变化）：保持原 Progress 冻结，停掉 liveTick 与 progressFlush
        val screenOff =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", step = Step("改代码", StepKind.TOOL))),
                    capsuleVisible = true,
                    interactive = false,
                    monoNowMs = 10_000L,
                    wallNowMs = 59_000L,
                ),
            )
        assertEquals(initialProgress, screenOff.service.focus)
        assertNull(screenOff.liveTickDelayMs)
        assertNull(screenOff.progressFlushDelayMs)

        // 息屏期间到来等待确认：必须正常切换为 Waiting 且响铃，不滞留冻结进度
        val waitingWhileOff =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "c1",
                                step = Step("改代码", StepKind.TOOL),
                                pending = questionPrompt("q-off"),
                            ),
                        ),
                    interactive = false,
                    monoNowMs = 11_000L,
                    wallNowMs = 60_000L,
                ),
            )
        val waitingFocus = waitingWhileOff.service.focus as AgentFocus.Waiting
        assertEquals("q-off", waitingFocus.requestId)
        assertFalse(waitingFocus.silent)
        assertNull(waitingWhileOff.liveTickDelayMs)
        assertNull(waitingWhileOff.progressFlushDelayMs)

        // 确认处理完后亮屏：立即恢复最新步骤与后台轮询
        val woke =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", step = Step("跑测试", StepKind.TOOL))),
                    interactive = true,
                    monoNowMs = 12_000L,
                    wallNowMs = 61_000L,
                ),
            )
        val wokeProgress = woke.service.focus as AgentFocus.Progress
        assertEquals("跑测试", wokeProgress.live.text)
        assertEquals(FocusCoordinator.BACKGROUND_TICK_MS, woke.liveTickDelayMs)

        // 息屏期间轮次结束：正常发出完成通知
        val completed =
            coordinator.onTurnFinished(
                snapshot = FocusSnapshot(conversations = emptyList(), interactive = false),
                conversationKey = "c1",
                title = "任务",
                conversationActive = false,
                stopped = false,
                quiet = false,
                showedResultCard = false,
                text = "已完成",
                preview = "全部改完",
            )
        assertTrue(completed is CompletedNoticeAction.Post)
        assertEquals("全部改完", (completed as CompletedNoticeAction.Post).text)
    }
}
