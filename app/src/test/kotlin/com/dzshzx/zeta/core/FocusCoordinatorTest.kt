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
            notice = "代理想用 Bash",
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
        backend: String = "r-1",
        active: Boolean = true,
        busy: Boolean = true,
        backgroundTasks: Int = 0,
        offline: Boolean = false,
        quiet: Boolean = false,
        pending: UserPrompt? = null,
        step: Step = Step("正在思考", StepKind.THINKING),
        agentDisplayApp: String? = null,
        scheduleName: String? = null,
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
            scheduleName = scheduleName,
        )

    @Test
    fun focusPriorityWaitingBeatsProgressBeatsPlainKeepAlive() {
        val coordinator = FocusCoordinator()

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
        assertFalse(progress.service.wakeLock)
        assertNull("焦点态不构造普通保活 running 文案", progress.service.runningText)
        assertEquals(0, progress.service.runningCount)
        val live = (progress.service.focus as AgentFocus.Progress).live
        assertEquals("c1", live.key)
        assertEquals(2, live.runningCount)
        assertEquals(10_000L, live.startedAt)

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
        assertEquals("对话一 · 在后台操作设置", quietDecision.service.runningText)
        assertEquals(1, quietDecision.service.runningCount)

        val multiQuiet =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "c1",
                                title = "这是一段超过十六个字的很长很长的对话标题测试",
                                quiet = true,
                                agentDisplayApp = "高德地图",
                            ),
                            conv(key = "c2", title = "对话二", quiet = true),
                        ),
                    watchingKey = "c1",
                    monoNowMs = 4_000L,
                    wallNowMs = 13_000L,
                ),
            )
        assertNull(multiQuiet.service.focus)
        assertEquals(2, multiQuiet.service.runningCount)
        assertEquals(
            "这是一段超过十六个字的很长很长… · 在后台操作高德地图 · 共 2 个进行中",
            multiQuiet.service.runningText,
        )
    }

    @Test
    fun capsuleAndSuperIslandMutualExclusion() {
        val coordinator = FocusCoordinator()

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

        val bridgeIdle =
            coordinator.reconcile(
                FocusSnapshot(conversations = emptyList(), externalClientConnected = true),
            )
        assertTrue(bridgeIdle.service.active)
        assertFalse(bridgeIdle.service.busy)
        assertFalse(bridgeIdle.service.wakeLock)
        assertNull(bridgeIdle.service.focus)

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

        val offlineConv =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(active = true, busy = true, offline = true)),
                ),
            )
        assertTrue(offlineConv.service.active)
        assertFalse(offlineConv.service.busy)
        assertFalse(offlineConv.service.wakeLock)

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

        val remoteBgTasksOnly =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(active = true, busy = false, backgroundTasks = 1)),
                ),
            )
        assertTrue(remoteBgTasksOnly.service.active)
        assertTrue(remoteBgTasksOnly.service.busy)
        assertFalse(remoteBgTasksOnly.service.wakeLock)
        assertNull(remoteBgTasksOnly.liveTickDelayMs)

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

        val localAndRemote =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(key = "remote-1", backend = "r-1", active = true, busy = true),
                            conv(
                                key = "local-1",
                                backend = "r-1",
                                active = true,
                                busy = true,
                            ),
                        ),
                ),
            )
        assertFalse(localAndRemote.service.wakeLock)
    }

    @Test
    fun liveTickRunsOnlyWhenCapsuleOrProgressFocusVisible() {
        val coordinator = FocusCoordinator()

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

        val firstActive = coordinator.reconcile(FocusSnapshot(conversations = listOf(conv())))
        assertEquals(CompletedNoticeAction.Clear, firstActive.completed)

        val secondActive = coordinator.reconcile(FocusSnapshot(conversations = listOf(conv())))
        assertEquals(CompletedNoticeAction.Keep, secondActive.completed)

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

        coordinator.onSessionChanged("c1", "s-100")
        val watchedAfterRekey =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "s-100", active = false, busy = false)),
                    watchingKey = "s-100",
                ),
            )
        assertEquals(CompletedNoticeAction.Clear, watchedAfterRekey.completed)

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

        val whileWatching =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", quiet = true, pending = prompt)),
                    watchingKey = "c1",
                ),
            )
        assertNull(whileWatching.service.focus)

        val firstShow =
            coordinator.reconcile(
                FocusSnapshot(conversations = listOf(conv(key = "c1", pending = prompt))),
            )
        assertFalse((firstShow.service.focus as AgentFocus.Waiting).silent)

        val duplicate =
            coordinator.reconcile(
                FocusSnapshot(conversations = listOf(conv(key = "c1", pending = prompt))),
            )
        assertFalse((duplicate.service.focus as AgentFocus.Waiting).silent)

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

        val anotherCoordinator = FocusCoordinator()
        val isolated =
            anotherCoordinator.reconcile(
                FocusSnapshot(conversations = listOf(conv(key = "c1", pending = prompt))),
            )
        assertFalse((isolated.service.focus as AgentFocus.Waiting).silent)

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

        val progress =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", step = Step("运行中", StepKind.TOOL))),
                    monoNowMs = 1_000L,
                    wallNowMs = 5_000L,
                ),
            )
        assertTrue(progress.service.focus is AgentFocus.Progress)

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

    @Test
    fun runningTitleShowsConversationTitleAndMultiTaskShowsLeadWithCount() {
        val coordinator = FocusCoordinator()

        val single =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "c1",
                                title = "排查构建超时原因",
                                step = Step("正在思考", StepKind.THINKING),
                            ),
                        ),
                    monoNowMs = 1_000L,
                    wallNowMs = 10_000L,
                ),
            )
        val singleLive = (single.service.focus as AgentFocus.Progress).live
        assertEquals("单任务运行态标题应展示对话标题", "排查构建超时原因", singleLive.title)

        val scheduled =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "c-sch",
                                title = "自动会话标题",
                                scheduleName = "每日早报",
                                step = Step("正在思考", StepKind.THINKING),
                            ),
                        ),
                    monoNowMs = 1_500L,
                    wallNowMs = 10_500L,
                ),
            )
        assertEquals(
            "定时任务运行态标题优先任务名",
            "每日早报",
            (scheduled.service.focus as AgentFocus.Progress).live.title,
        )

        val multi =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "c1",
                                title = "修复通知脱敏",
                                step = Step("正在思考", StepKind.THINKING),
                            ),
                            conv(
                                key = "c2",
                                title = "整理周报",
                                step = Step("运行 ls", StepKind.TOOL),
                            ),
                        ),
                    monoNowMs = 2_000L,
                    wallNowMs = 11_000L,
                ),
            )
        val multiLive = (multi.service.focus as AgentFocus.Progress).live
        assertEquals("多任务主标题应保留主对话标题并附总数", "修复通知脱敏 · 共 2 个进行中", multiLive.title)
        assertEquals(2, multiLive.runningCount)

        val waiting =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "c1",
                                title = "删除生产数据库备份",
                                pending = questionPrompt("q-u7b"),
                            ),
                        ),
                    monoNowMs = 3_000L,
                    wallNowMs = 12_000L,
                ),
            )
        val waitingFocus = waiting.service.focus as AgentFocus.Waiting
        assertEquals("Waiting 审批态保留对话标题", "删除生产数据库备份", waitingFocus.title)
    }

    @Test
    fun releaseGuiReboundsIslandWithConversationTitleAndResultCardNeverSuppressesWaiting() {
        val coordinator = FocusCoordinator()

        // 1. 胶囊可见期间隐藏该对话的进行中超级岛
        val withCapsule =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "c1",
                                title = "整理截图",
                                step = Step("正在思考", StepKind.THINKING),
                            ),
                        ),
                    capsuleVisible = true,
                    capsuleConversationKey = "c1",
                    monoNowMs = 1_000L,
                    wallNowMs = 10_000L,
                ),
            )
        assertNull(withCapsule.service.focus)

        // 2. release_gui 收起胶囊后仍处于纯文本思考，回弹超级岛并展示对话标题与步骤
        val rebounded =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "c1",
                                title = "整理截图",
                                step = Step("正在思考", StepKind.THINKING),
                            ),
                        ),
                    capsuleVisible = false,
                    capsuleConversationKey = null,
                    monoNowMs = 2_000L,
                    wallNowMs = 11_000L,
                ),
            )
        val reboundedLive = (rebounded.service.focus as AgentFocus.Progress).live
        assertEquals("整理截图", reboundedLive.title)
        assertEquals("思考中", reboundedLive.short)
        assertEquals("正在思考", reboundedLive.text)

        // 3. ResultCard 显示期间屏蔽并发 Progress（防闪现），但不压高优 Waiting
        val cardVisible =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "c2",
                                title = "并发任务",
                                step = Step("编译中", StepKind.TOOL),
                            ),
                        ),
                    resultCardVisible = true,
                    monoNowMs = 3_000L,
                    wallNowMs = 12_000L,
                ),
            )
        assertNull("ResultCard 展示期间屏蔽并发 Progress 防闪现", cardVisible.service.focus)

        val waitingOverCard =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "c2",
                                title = "高危审批",
                                pending = questionPrompt("q-over-card"),
                            ),
                        ),
                    resultCardVisible = true,
                    monoNowMs = 4_000L,
                    wallNowMs = 13_000L,
                ),
            )
        assertTrue(
            "ResultCard 绝不压制高优 Waiting 审批",
            waitingOverCard.service.focus is AgentFocus.Waiting,
        )

        // 4. 关闭 ResultCard 后立即恢复并发任务超级岛
        val cardDismissed =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "c2",
                                title = "并发任务",
                                step = Step("编译中", StepKind.TOOL),
                            ),
                        ),
                    resultCardVisible = false,
                    monoNowMs = 5_000L,
                    wallNowMs = 14_000L,
                ),
            )
        val restored = (cardDismissed.service.focus as AgentFocus.Progress).live
        assertEquals("c2", restored.key)
        assertEquals("并发任务", restored.title)
    }

    @Test
    fun phoneKeepAliveKeepsServiceWithoutWakeLockAndNeverSwallowsCompletionNotice() {
        val coordinator = FocusCoordinator()

        val keepAliveIdle =
            FocusSnapshot(
                conversations = listOf(conv(key = "c1", active = false, busy = false)),
                phoneKeepAlive = true,
            )
        val decision = coordinator.reconcile(keepAliveIdle)
        assertTrue(decision.service.active)
        assertFalse(decision.service.busy)
        assertFalse(decision.service.wakeLock)
        assertTrue(decision.service.phoneKeepAlive)
        assertNull(decision.service.focus)
        assertNull(decision.service.runningText)
        assertEquals(0, decision.service.runningCount)

        val posted =
            coordinator.onTurnFinished(
                snapshot = keepAliveIdle,
                conversationKey = "c1",
                title = "任务完成",
                conversationActive = false,
                stopped = false,
                quiet = false,
                showedResultCard = false,
                text = "已完成",
                preview = "已处理完毕",
            )
        assertEquals(
            CompletedNoticeAction.Post(
                key = "c1",
                title = "任务完成",
                text = "已处理完毕",
                bigText = "已处理完毕",
                silent = false,
            ),
            posted,
        )

        // 随后再次 reconcile（未查看该对话）不得把刚发出的完成通知清掉
        val afterPost = coordinator.reconcile(keepAliveIdle.copy(watchingKey = "other"))
        assertTrue(afterPost.service.active)
        assertFalse(afterPost.service.wakeLock)
        assertEquals(CompletedNoticeAction.Keep, afterPost.completed)

        // 用户切到该对话后才清掉完成通知
        val watched = coordinator.reconcile(keepAliveIdle.copy(watchingKey = "c1"))
        assertEquals(CompletedNoticeAction.Clear, watched.completed)

        // 仅 phoneCallRunning 为 true 时才申请 WakeLock
        val calling = coordinator.reconcile(keepAliveIdle.copy(phoneCallRunning = true))
        assertTrue(calling.service.active)
        assertTrue(calling.service.wakeLock)

        // 关闭保活且无活跃工作时，即便 phoneCallRunning 为 true 也不应保持服务或申请 WakeLock
        val inactiveCalling =
            coordinator.reconcile(
                keepAliveIdle.copy(phoneKeepAlive = false, phoneCallRunning = true),
            )
        assertFalse(inactiveCalling.service.active)
        assertFalse(inactiveCalling.service.wakeLock)
        assertFalse(inactiveCalling.service.phoneKeepAlive)
    }

    @Test
    fun foregroundWatchingKeepsSilentIslandAndSuppressesAlertUntilLeaving() {
        val coordinator = FocusCoordinator()

        // 1. 前台正在查看运行中对话：保留静默 Progress 焦点（使 HyperOS 置于应用态，上滑回桌面直接上岛），且退后台时通知状态不变
        val watchingProgress =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(key = "c1", title = "代码审查", step = Step("读文件", StepKind.TOOL)),
                        ),
                    watchingKey = "c1",
                    monoNowMs = 1_000L,
                    wallNowMs = 10_000L,
                ),
            )
        val fgFocus = watchingProgress.service.focus as AgentFocus.Progress
        assertEquals("c1", fgFocus.key)
        assertTrue("前台常规运行保持静默", fgFocus.silent)
        assertEquals(FocusCoordinator.BACKGROUND_TICK_MS, watchingProgress.liveTickDelayMs)

        val leftProgress =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(key = "c1", title = "代码审查", step = Step("读文件", StepKind.TOOL)),
                        ),
                    watchingKey = null,
                    monoNowMs = 2_000L,
                    wallNowMs = 11_000L,
                ),
            )
        assertEquals(
            "退后台前后 StatusNotice 完全一致，不触发重复补发",
            watchingProgress.service,
            leftProgress.service,
        )

        // 2. 前台正在查看暂停态对话：静默不弹岛，离开前台后转为非静默弹岛
        val watchingPaused =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "c1",
                                title = "代码审查",
                                step = Step("已暂停", StepKind.PAUSED),
                            ),
                        ),
                    watchingKey = "c1",
                    monoNowMs = 3_000L,
                    wallNowMs = 12_000L,
                ),
            )
        assertTrue((watchingPaused.service.focus as AgentFocus.Progress).silent)

        val leftPaused =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(
                                key = "c1",
                                title = "代码审查",
                                step = Step("已暂停", StepKind.PAUSED),
                            ),
                        ),
                    watchingKey = null,
                    monoNowMs = 4_000L,
                    wallNowMs = 13_000L,
                ),
            )
        assertFalse((leftPaused.service.focus as AgentFocus.Progress).silent)

        // 3. 前台正在查看等待确认的对话：先静默挂岛不消费响铃配额；首次离开响铃弹岛；再次回来看再离开保持静默
        val prompt = questionPrompt("q-fg")
        val watchingWaiting =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", title = "代码审查", pending = prompt)),
                    watchingKey = "c1",
                    monoNowMs = 5_000L,
                    wallNowMs = 14_000L,
                ),
            )
        val fgWait = watchingWaiting.service.focus as AgentFocus.Waiting
        assertEquals("q-fg", fgWait.requestId)
        assertTrue("前台正看着该审批：静默不响不弹", fgWait.silent)

        val firstLeave =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", title = "代码审查", pending = prompt)),
                    watchingKey = null,
                    monoNowMs = 6_000L,
                    wallNowMs = 15_000L,
                ),
            )
        assertFalse("首次离开前台：响铃并展开超级岛", (firstLeave.service.focus as AgentFocus.Waiting).silent)

        val backAgain =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", title = "代码审查", pending = prompt)),
                    watchingKey = "c1",
                    monoNowMs = 7_000L,
                    wallNowMs = 16_000L,
                ),
            )
        assertTrue((backAgain.service.focus as AgentFocus.Waiting).silent)

        val secondLeave =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations = listOf(conv(key = "c1", title = "代码审查", pending = prompt)),
                    watchingKey = null,
                    monoNowMs = 8_000L,
                    wallNowMs = 17_000L,
                ),
            )
        assertTrue("同一请求已响过，再次离开保持静默", (secondLeave.service.focus as AgentFocus.Waiting).silent)

        // 4. 未观看的后台等待 / 暂停态优先于前台正看着的对话
        val bgWaitingWins =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(key = "c1", title = "前台对话", pending = prompt),
                            conv(key = "c2", title = "后台对话", pending = questionPrompt("q-bg")),
                        ),
                    watchingKey = "c1",
                    monoNowMs = 9_000L,
                    wallNowMs = 18_000L,
                ),
            )
        val bgWait = bgWaitingWins.service.focus as AgentFocus.Waiting
        assertEquals("c2", bgWait.key)
        assertFalse("后台未查看的审批优先并响铃", bgWait.silent)

        val bgPausedWins =
            coordinator.reconcile(
                FocusSnapshot(
                    conversations =
                        listOf(
                            conv(key = "c1", title = "前台对话", step = Step("读文件", StepKind.TOOL)),
                            conv(key = "c2", title = "后台对话", step = Step("已暂停", StepKind.PAUSED)),
                        ),
                    watchingKey = "c1",
                    monoNowMs = 10_000L,
                    wallNowMs = 19_000L,
                ),
            )
        val bgPaused = bgPausedWins.service.focus as AgentFocus.Progress
        assertEquals("c2", bgPaused.key)
        assertFalse("后台未查看的暂停态优先于前台常规进度", bgPaused.silent)
    }

    @Test
    fun sessionReadClearsOnlyMatchingCompletedNoticeWithoutTouchingWaitingOrProgress() {
        val coordinator = FocusCoordinator()
        val idle =
            FocusSnapshot(conversations = listOf(conv(key = "s-1", active = false, busy = false)))

        assertTrue(
            coordinator.onTurnFinished(
                snapshot = idle,
                conversationKey = "s-1",
                title = "会话一",
                conversationActive = false,
                stopped = false,
                quiet = false,
                showedResultCard = false,
                text = "已完成",
            ) is CompletedNoticeAction.Post,
        )
        assertEquals(CompletedNoticeAction.Keep, coordinator.onSessionRead(""))
        assertEquals(CompletedNoticeAction.Keep, coordinator.onSessionRead("s-other"))
        assertEquals(CompletedNoticeAction.Clear, coordinator.onSessionRead("s-1"))
        assertEquals(CompletedNoticeAction.Keep, coordinator.onSessionRead("s-1"))

        assertTrue(
            coordinator.onTurnFinished(
                snapshot = idle,
                conversationKey = "tmp-1",
                title = "新会话",
                conversationActive = false,
                stopped = false,
                quiet = false,
                showedResultCard = false,
                text = "已完成",
            ) is CompletedNoticeAction.Post,
        )
        coordinator.onSessionChanged("tmp-1", "s-rekeyed")
        assertEquals(CompletedNoticeAction.Keep, coordinator.onSessionRead("tmp-1"))
        assertEquals(CompletedNoticeAction.Clear, coordinator.onSessionRead("s-rekeyed"))

        // 活跃审批与进行中焦点绝不受 sessionRead 影响
        val waitingSnap =
            FocusSnapshot(
                conversations = listOf(conv(key = "s-1", pending = questionPrompt("q-stay"))),
                monoNowMs = 1_000L,
                wallNowMs = 10_000L,
            )
        val firstWaiting = coordinator.reconcile(waitingSnap)
        assertEquals("q-stay", (firstWaiting.service.focus as AgentFocus.Waiting).requestId)
        assertEquals(CompletedNoticeAction.Keep, coordinator.onSessionRead("s-1"))
        val afterWaitingRead = coordinator.reconcile(waitingSnap)
        val waitingFocus = afterWaitingRead.service.focus as AgentFocus.Waiting
        assertEquals("q-stay", waitingFocus.requestId)
        assertFalse(waitingFocus.silent)

        val progressSnap =
            FocusSnapshot(
                conversations = listOf(conv(key = "s-2", step = Step("跑测试", StepKind.TOOL))),
                monoNowMs = 2_000L,
                wallNowMs = 11_000L,
            )
        assertTrue(coordinator.reconcile(progressSnap).service.focus is AgentFocus.Progress)
        assertEquals(CompletedNoticeAction.Keep, coordinator.onSessionRead("s-2"))
        assertEquals(
            "s-2",
            (coordinator.reconcile(progressSnap).service.focus as AgentFocus.Progress).key,
        )
    }
}
