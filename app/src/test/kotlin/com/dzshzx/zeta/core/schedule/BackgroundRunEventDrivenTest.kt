package com.dzshzx.zeta.core.schedule

import android.Manifest
import android.app.Application
import android.app.Notification
import android.app.NotificationManager
import android.content.Context
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.assistant.AssistantChat
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.Notifier
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.hub.HubEvent
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.HubPhoneBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.ZetaHubProtocol
import com.dzshzx.zeta.core.joinThreadsNamed
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.notify.NotifyTriggers
import com.dzshzx.zeta.core.notify.PostedNotification
import com.dzshzx.zeta.core.testRuntime
import com.dzshzx.zeta.core.updateRemoteHosts
import com.dzshzx.zeta.core.useHost
import com.dzshzx.zeta.i18n.Strings
import java.time.Duration
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class BackgroundRunEventDrivenTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val runtimes = mutableListOf<ZetaRuntime>()
    private val latches = mutableListOf<CountDownLatch>()

    @Before
    fun setUp() {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        ScheduleStore().update(app) { emptyList() }
        NotifyRuleStore().update(app) { emptyList() }
        app.getSystemService(NotificationManager::class.java).cancelAll()
    }

    @After
    fun tearDown() {
        latches.forEach { it.countDown() }
        latches.clear()
        runtimes.forEach { runCatching { it.host.shutdown() } }
        runtimes.clear()
    }

    private class MemoryRecords(private val taskName: String = "后台巡检") : RunRecords {
        var record = RunRecord(lastRun = null, skips = 0, lastSkip = null, sessionId = null)
        override val kind = "test"
        override val fallbackName = "测试任务"

        override fun name(context: Context, id: String) = taskName

        override fun update(context: Context, id: String, change: (RunRecord) -> RunRecord) {
            record = change(record)
        }
    }

    private val testHostId = "r-00000001"

    private inner class ControlledBgEnv(
        val runtime: ZetaRuntime,
        val transport: InMemoryHubTransport,
        private val gateRef: AtomicReference<Pair<CountDownLatch, CountDownLatch>?>,
        private val nextReply: AtomicReference<() -> JsonObject>,
    ) {
        fun pauseNextBgOpen(): CountDownLatch {
            val entered = CountDownLatch(1)
            val release = CountDownLatch(1).also(latches::add)
            gateRef.set(entered to release)
            return entered
        }

        fun setNextBgReply(
            convId: String = "c-bg-1",
            backend: String = testHostId,
            sessionId: String? = "s-bg",
            busy: Boolean = true,
        ) {
            nextReply.set {
                buildJsonObject {
                    put("conv_id", convId)
                    put("backend", backend)
                    put("session_id", sessionId.orEmpty())
                    put("key", "k-1")
                    put("title", "后台巡检")
                    put("cwd", "/workspace/claude")
                    put("harness", Harnesses.AGY)
                    put("busy", busy)
                }
            }
        }

        fun setNextBgFailure(error: String) {
            nextReply.set { throw HubException(error) }
        }

        fun releaseBgOpen() {
            gateRef.getAndSet(null)?.second?.countDown()
            runtime.bridge.flush()
            idle()
        }

        fun drain() {
            runtime.bridge.flush()
            idle()
        }
    }

    private fun setupEnv(): ControlledBgEnv {
        val gateRef = AtomicReference<Pair<CountDownLatch, CountDownLatch>?>(null)
        val nextReply =
            AtomicReference<() -> JsonObject> {
                buildJsonObject {
                    put("conv_id", "c-bg-1")
                    put("backend", testHostId)
                    put("session_id", "s-bg")
                    put("key", "k-1")
                    put("title", "后台巡检")
                    put("cwd", "/workspace/claude")
                    put("harness", Harnesses.AGY)
                    put("busy", true)
                }
            }
        val transport =
            InMemoryHubTransport().apply {
                onCall("bg.open_and_send") {
                    val gate = gateRef.get()
                    if (gate != null) {
                        gate.first.countDown()
                        gate.second.await(5, TimeUnit.SECONDS)
                    }
                    nextReply.get().invoke()
                }
            }
        val runtime = testRuntime(app, transport = transport).also(runtimes::add)
        runtime.deviceSettings.useHost()
        runtime.conversations.renewBlank()
        return ControlledBgEnv(runtime, transport, gateRef, nextReply)
    }

    private fun runnerOf(
        runtime: ZetaRuntime,
        nowMs: () -> Long,
        runTimeoutMs: Long = ScheduleRunner.DEFAULT_RUN_TIMEOUT_MS,
    ): ScheduleRunner =
        ScheduleRunner(
            app = app,
            deviceSettings = runtime.deviceSettings,
            conversations = runtime.conversations,
            sessionList = runtime.sessionList,
            showedResultCard = runtime.platform.alerts::showedResultCard,
            bridgeProvider = { runtime.host.hubBridge },
            nowMs = nowMs,
            runTimeoutMs = runTimeoutMs,
        )

    private fun spec(
        id: String = "t1",
        backend: String = testHostId,
        newSession: Boolean = false,
        sessionId: String? = null,
    ) =
        RunSpec(
            id = id,
            name = "后台巡检",
            prompt = "检查状态",
            backend = backend,
            cwd = null,
            model = null,
            permissionMode = "default",
            newSession = newSession,
            sessionId = sessionId,
            hint = "",
        )

    private fun scheduleNotification(tag: String = "test:t1"): Notification? =
        shadowOf(app.getSystemService(NotificationManager::class.java))
            .getNotification(tag, Notifier.ID_SCHEDULE)

    private fun idle() = shadowOf(Looper.getMainLooper()).idle()

    private fun advanceMs(ms: Long) =
        shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(ms))

    private fun permissionPromptJson(id: String) = buildJsonObject {
        put("kind", "permission")
        put("request_id", id)
        put("tool_name", "Bash")
        put("notice", "Claude 想执行命令 $id")
        putJsonObject("look") {
            put("icon", "terminal")
            put("title", "执行 $id")
        }
    }

    @Test
    fun turnFinishedAndRekeySettleUnwatchedBackgroundRunImmediately() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 1_000L })
        val records = MemoryRecords()
        env.setNextBgReply(convId = "c-bg-1", sessionId = null, busy = true)

        assertNull(runner.start(records, spec(), manual = false))
        val conv = env.runtime.conversations.parkedConversations.last()
        assertTrue(runner.isRunning(records, "t1"))
        env.drain()
        assertNull(records.record.sessionId)

        env.transport.pushEvent(
            buildJsonObject {
                put("type", "conv_rekey")
                put("conv_id", "c-bg-1")
                put("backend", testHostId)
                put("session_id", "s-rekey-1")
                put("key", "k-1")
                put("from_key", conv.openKey)
                put("to_key", "s-rekey-1")
                put("title", "后台巡检")
            },
            eventSeq = env.transport.nextSeq(),
        )
        idle()
        assertEquals("s-rekey-1", records.record.sessionId)
        assertEquals("s-rekey-1", records.record.lastRun?.sessionId)

        env.transport.pushEvent(
            buildJsonObject {
                put("type", "turnFinished")
                put("conv_id", "c-bg-1")
                put("backend", testHostId)
                put("outcome", "done")
                put("text", "已完成")
                put("answer", "一切正常")
            },
            eventSeq = env.transport.nextSeq(),
        )
        idle()

        assertFalse(runner.isRunning(records, "t1"))
        assertNull(conv.unattended)
        assertEquals(RunOutcome.Done, records.record.lastRun?.outcome)
        assertEquals("一切正常", records.record.lastRun?.summary)
        assertNotNull(scheduleNotification())
    }

    @Test
    fun applyHubClosedConvergesRunningTaskImmediately() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 2_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = env.runtime.conversations.parkedConversations.last()
        env.drain()
        assertTrue(conv.busy)
        assertTrue(runner.isRunning(records, "t1"))

        env.transport.pushEvent(
            buildJsonObject {
                put("type", "conv_closed")
                put("conv_id", "c-bg-1")
                put("backend", testHostId)
            },
            eventSeq = env.transport.nextSeq(),
        )
        idle()

        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertNull(conv.unattended)
        assertEquals(RunOutcome.Failed, records.record.lastRun?.outcome)
        assertEquals(Strings.coreConvHostLost(), records.record.lastRun?.summary)
    }

    @Test
    fun remoteHostDisconnectDetachesAndConvergesRunImmediately() {
        val env = setupEnv()
        val host =
            RemoteHost(
                id = "r-00001234",
                customName = "工作站",
                target = "dev@box",
                home = "/home/dev",
                defaultCwd = "/home/dev/work",
                connected = true,
            )
        env.runtime.deviceSettings.updateRemoteHosts(listOf(host))
        env.setNextBgReply(convId = "c-bg-1", backend = host.id, busy = true)
        val runner = runnerOf(env.runtime, nowMs = { 3_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(backend = host.id), manual = false))
        val conv = env.runtime.conversations.parkedConversations.last()
        env.drain()
        assertTrue(runner.isRunning(records, "t1"))

        env.runtime.deviceSettings.setConnected(host.id, false)

        assertTrue(conv.isReleased)
        assertFalse(runner.isRunning(records, "t1"))
        assertNull(conv.unattended)
        assertEquals(RunOutcome.Failed, records.record.lastRun?.outcome)
    }

    @Test
    fun environmentSwitchDropConversationsConvergesRunImmediately() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 4_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = env.runtime.conversations.parkedConversations.last()
        env.drain()
        assertTrue(runner.isRunning(records, "t1"))

        env.runtime.conversations.releaseHost(testHostId)

        assertTrue(conv.isReleased)
        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertNull(conv.unattended)
        assertEquals(RunOutcome.Failed, records.record.lastRun?.outcome)
    }

    @Test
    fun reconnectProjectionDroppingBusyToFalseConvergesWithoutTurnFinished() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 5_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = env.runtime.conversations.parkedConversations.last()
        env.drain()

        env.transport.pushConversationsDelta(
            listOf(
                ZetaHubProtocol.parseObject(
                    """{"conv_id":"c-bg-1","backend":"$testHostId","connected":false,"problem":"network lost","session":"s-bg","busy":true}""",
                ),
            ),
        )
        idle()
        assertTrue("临时断线重连期间保持运行态", runner.isRunning(records, "t1"))

        env.transport.pushConversationsDelta(
            listOf(
                ZetaHubProtocol.parseObject(
                    """{"conv_id":"c-bg-1","backend":"$testHostId","connected":true,"session":"s-bg","busy":false,"items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"user","id":"u1","text":"检查状态"},{"kind":"answer","id":"a1","text":"重连后读到结果","streaming":false}]}]}""",
                ),
            ),
        )
        idle()

        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertEquals(RunOutcome.Done, records.record.lastRun?.outcome)
        assertEquals("重连后读到结果", records.record.lastRun?.summary)
    }

    @Test
    fun lateApplyHubBackgroundInfoDoesNotReviveBusyAfterTurnFinished() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 6_000L })
        val records = MemoryRecords()
        env.setNextBgReply(convId = "c-bg-1", sessionId = "s-late", busy = true)
        val entered = env.pauseNextBgOpen()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = env.runtime.conversations.parkedConversations.last()
        assertTrue("bg.open_and_send 应已进入在途", entered.await(5, TimeUnit.SECONDS))

        conv.applyHubTurnFinished(stopped = false, text = "已完成", answer = "秒回完成")
        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertEquals(RunOutcome.Done, records.record.lastRun?.outcome)
        assertEquals("秒回完成", records.record.lastRun?.summary)

        env.releaseBgOpen()

        assertFalse("晚到快照不得将已结束的 busy 覆写回 true", conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertEquals(RunOutcome.Done, records.record.lastRun?.outcome)
        assertEquals("秒回完成", records.record.lastRun?.summary)
        assertEquals("s-late", conv.sessionId)
    }

    @Test
    fun lateApplyHubBackgroundInfoDoesNotReviveReleasedConversation() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 7_000L })
        val records = MemoryRecords()
        val entered = env.pauseNextBgOpen()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = env.runtime.conversations.parkedConversations.last()
        assertTrue("bg.open_and_send 应已进入在途", entered.await(5, TimeUnit.SECONDS))

        env.runtime.conversations.releaseHost(testHostId)
        assertTrue(conv.isReleased)
        assertFalse(runner.isRunning(records, "t1"))

        env.releaseBgOpen()

        assertTrue("晚到快照不得清除 released 状态", conv.isReleased)
        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
    }

    @Test
    fun openBackgroundAndSendReturningIdleConvergesInCompletionCallback() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 8_000L })
        val records = MemoryRecords()
        env.setNextBgReply(convId = "c-bg-1", sessionId = "s-fast", busy = false)
        val entered = env.pauseNextBgOpen()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = env.runtime.conversations.parkedConversations.last()
        assertTrue("发送在途时应视为忙碌并保活", conv.busy)
        assertTrue(entered.await(5, TimeUnit.SECONDS))

        env.releaseBgOpen()

        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertEquals("s-fast", records.record.sessionId)
        assertNotNull(records.record.lastRun)
        assertTrue(records.record.lastRun!!.outcome != RunOutcome.Running)
    }

    @Test
    fun pendingChangedNotifiesOncePerRequestAndFinishesWhenClearedWhileIdle() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 9_000L })
        val records = MemoryRecords("确认测试")
        env.setNextBgReply(convId = "c-bg-2", sessionId = "s-p2", busy = true)

        assertNull(runner.start(records, spec(id = "t2"), manual = false))
        env.drain()
        assertEquals("s-p2", records.record.sessionId)

        fun pushPending(vararg ids: String) {
            env.transport.pushEvent(
                buildJsonObject {
                    put("type", "pendingChanged")
                    put("conv_id", "c-bg-2")
                    put("backend", testHostId)
                    put("prompts", buildJsonArray { ids.forEach { add(permissionPromptJson(it)) } })
                },
                eventSeq = env.transport.nextSeq(),
            )
            idle()
        }

        pushPending("req-1")
        assertNotNull("首次确认请求应立刻发提醒", scheduleNotification("test:t2"))

        app.getSystemService(NotificationManager::class.java).cancelAll()
        pushPending("req-1")
        assertNull("相同请求号不得重复提醒", scheduleNotification("test:t2"))

        pushPending("req-2")
        assertNotNull("新请求号应再次提醒", scheduleNotification("test:t2"))

        env.transport.pushEvent(
            buildJsonObject {
                put("type", "turnFinished")
                put("conv_id", "c-bg-2")
                put("backend", testHostId)
                put("outcome", "done")
                put("text", "已完成")
                put("answer", "操作完成")
            },
            eventSeq = env.transport.nextSeq(),
        )
        idle()
        assertTrue("仍在等待确认时暂不收尾", runner.isRunning(records, "t2"))

        pushPending()
        assertFalse("确认清空后立刻收尾", runner.isRunning(records, "t2"))
        assertEquals(RunOutcome.Done, records.record.lastRun?.outcome)
        assertEquals("操作完成", records.record.lastRun?.summary)
    }

    @Test
    fun singleShotTimeoutPreventsStuckRunningAndCancelsOnNormalFinish() {
        val env = setupEnv()
        var clock = 10_000L
        val runner = runnerOf(env.runtime, nowMs = { clock }, runTimeoutMs = 60_000L)
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(), manual = false))
        val conv1 = env.runtime.conversations.parkedConversations.last()
        env.drain()
        env.transport.pushConversationsDelta(
            listOf(
                ZetaHubProtocol.parseObject(
                    """{"conv_id":"c-bg-1","backend":"$testHostId","connected":false,"problem":"timeout","session":"s-bg","busy":true}""",
                ),
            ),
        )
        idle()

        advanceMs(59_000L)
        assertTrue("未到超时上限前保持运行", runner.isRunning(records, "t1"))

        advanceMs(1_500L)
        assertFalse("到达单次超时兜底后自动收敛", runner.isRunning(records, "t1"))
        assertNull(conv1.unattended)
        assertEquals(RunOutcome.Failed, records.record.lastRun?.outcome)

        clock = 80_000L
        env.setNextBgReply(convId = "c-bg-2", sessionId = "s-2", busy = true)
        assertNull(runner.start(records, spec(newSession = true), manual = false))
        env.drain()
        advanceMs(30_000L)
        env.transport.pushEvent(
            buildJsonObject {
                put("type", "turnFinished")
                put("conv_id", "c-bg-2")
                put("backend", testHostId)
                put("outcome", "done")
                put("text", "已完成")
                put("answer", "正常完成")
            },
            eventSeq = env.transport.nextSeq(),
        )
        idle()
        assertFalse(runner.isRunning(records, "t1"))
        assertEquals(RunOutcome.Done, records.record.lastRun?.outcome)

        clock = 110_000L
        env.setNextBgReply(convId = "c-bg-3", sessionId = "s-3", busy = true)
        assertNull(runner.start(records, spec(newSession = true), manual = false))
        env.drain()
        advanceMs(35_000L)
        assertTrue("已撤销的旧超时不得误杀新一次运行", runner.isRunning(records, "t1"))
    }

    @Test
    fun notifyTriggersAndAssistantChatShareUnifiedBackgroundRun() {
        val env = setupEnv()
        val runtime = env.runtime

        val runner = runnerOf(runtime, nowMs = { 20_000L })
        runtime.notifyRules.update(app) {
            listOf(
                NotifyRule(
                    id = "n1",
                    name = "快递提醒",
                    packageName = "com.example.mail",
                    appLabel = "邮件",
                    prompt = "处理通知：{text}",
                    backend = testHostId,
                ),
            )
        }
        env.setNextBgReply(convId = "c-n1", sessionId = "s-n1", busy = true)
        NotifyTriggers.onPosted(
            app,
            PostedNotification(
                key = "k-mail-1",
                postTime = 20_000L,
                packageName = "com.example.mail",
                title = "新快递",
                text = "已到驿站",
            ),
            runner = runner,
            store = runtime.notifyRules,
        )
        val notifyConv = runtime.conversations.parkedConversations.last()
        assertTrue(notifyConv in runtime.conversations.parkedConversations)
        env.drain()
        env.transport.pushEvent(
            buildJsonObject {
                put("type", "turnFinished")
                put("conv_id", "c-n1")
                put("backend", testHostId)
                put("outcome", "done")
                put("text", "已完成")
                put("answer", "已记录快递")
            },
            eventSeq = env.transport.nextSeq(),
        )
        idle()
        assertEquals(RunOutcome.Done, runtime.notifyRules.find(app, "n1")?.lastRun?.outcome)
        assertEquals("已记录快递", runtime.notifyRules.find(app, "n1")?.lastRun?.summary)

        val currentBefore = runtime.conversations.current
        runtime.settings.assistantBackend = testHostId
        env.setNextBgReply(convId = "c-asst-1", sessionId = "s-asst-1", busy = true)
        val chat =
            AssistantChat(
                runtime.settings,
                runtime.deviceSettings,
                runtime.conversations,
                capture = null,
            )
        runBlocking { chat.send("帮我查一下", this) }
        env.drain()
        val assistantConv = chat.conversation
        assertNotNull(assistantConv)
        assertSame(currentBefore, runtime.conversations.current)
        assertTrue(assistantConv in runtime.conversations.parkedConversations)
        assertTrue(runtime.bridge.conversations.isWatchingLive)
        assertTrue(
            env.transport.calls("away").any {
                (it.params["watching"] as? JsonPrimitive)?.boolean == true
            },
        )

        chat.close()
        env.drain()
        assertFalse(runtime.bridge.conversations.isWatchingLive)
        assertEquals(
            false,
            (env.transport.calls("away").last().params["watching"] as? JsonPrimitive)?.boolean,
        )
    }

    @Test
    fun theAssistantWaitsForTheDeviceListInsteadOfAskingToPickOne() {
        val transport = InMemoryHubTransport().setPendingSnapshot().installDefaultConvHandlers()
        val runtime = testRuntime(app, transport = transport, syncInitialSnapshot = false)
        try {
            runtime.settings.assistantBackend = testHostId
            val chat =
                AssistantChat(
                    runtime.settings,
                    runtime.deviceSettings,
                    runtime.conversations,
                    capture = null,
                )
            val scope = CoroutineScope(Dispatchers.Main)
            chat.send("帮我查一下", scope)
            idle()
            assertNull(chat.problem)
            assertTrue(chat.sending)

            runtime.deviceSettings.useHost()
            awaitMain { chat.conversation != null }
            transport.awaitCall("bg.open_and_send")
            assertNull(chat.problem)
            chat.close()

            runtime.settings.assistantBackend = "r-gone"
            val unbound =
                AssistantChat(
                    runtime.settings,
                    runtime.deviceSettings,
                    runtime.conversations,
                    capture = null,
                )
            unbound.send("帮我查一下", scope)
            idle()
            assertEquals(Strings.assistantNoEnv(), unbound.problem)
        } finally {
            runtime.host.shutdown()
        }
    }

    @Test
    fun hubPhoneBridgeRekeyAndClosedDriveBackgroundRun() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 30_000L })
        val records = MemoryRecords()
        env.setNextBgReply(convId = "c-bg-1", sessionId = null, busy = true)

        assertNull(runner.start(records, spec(), manual = false))
        val conv = env.runtime.conversations.parkedConversations.last()
        env.drain()

        var closedId: String? = null
        val phoneBridge =
            HubPhoneBridge(
                phoneToolsEnabled = { env.runtime.settings.phoneTools },
                phoneRegistry = env.runtime.platform.phoneRegistry,
                main = MainHandler(),
                resolveConversation = { if (it.convId == "c-bg-1") conv else null },
                sendMcpReply = { _, _, _ -> },
                onConvClosed = { closedId = it },
            )

        assertTrue(
            phoneBridge.handleEvent(
                HubEvent(
                    type = "conv_rekey",
                    convId = "c-bg-1",
                    backend = testHostId,
                    sessionId = "s-bridge-rekey",
                    key = "k-1",
                    fromKey = conv.openKey,
                    toKey = "s-bridge-rekey",
                    title = "后台巡检",
                    raw = JsonObject(emptyMap()),
                ),
            ),
        )
        idle()
        assertEquals("s-bridge-rekey", conv.sessionId)
        assertEquals("s-bridge-rekey", records.record.sessionId)
        assertTrue(runner.isRunning(records, "t1"))

        assertTrue(
            phoneBridge.handleEvent(
                HubEvent(
                    type = "conv_closed",
                    convId = "c-bg-1",
                    backend = testHostId,
                    raw = JsonObject(emptyMap()),
                ),
            ),
        )
        idle()
        assertEquals("c-bg-1", closedId)
        assertFalse(runner.isRunning(records, "t1"))
        assertEquals(RunOutcome.Failed, records.record.lastRun?.outcome)
        assertEquals("s-bridge-rekey", records.record.lastRun?.sessionId)
    }

    @Test
    fun backgroundSendFailurePreservesRealErrorBeforeStateChanged() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 12_000L })
        val records = MemoryRecords("发错保真")

        val existing = env.runtime.conversations.current
        existing.applyHubSession("s-keep")
        existing.applyHubTurnFinished(stopped = false, text = "完成", answer = "上一轮旧回答")

        env.setNextBgFailure("远端认证已失效")
        assertNull(
            runner.start(records, spec(newSession = false, sessionId = "s-keep"), manual = false),
        )
        env.drain()

        assertFalse(runner.isRunning(records, "t1"))
        assertEquals(RunOutcome.Failed, records.record.lastRun?.outcome)
        assertEquals("远端认证已失效", records.record.lastRun?.summary)
    }

    @Test
    fun dispatchStartSkipsReleasedCurrentConversation() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 13_000L })
        val records = MemoryRecords("不复用已释放")

        val retired = env.runtime.conversations.current
        retired.applyHubSession("s-retired")
        retired.detachLocally()
        assertTrue(retired.isReleased)

        assertNull(
            runner.start(
                records,
                spec(newSession = false, sessionId = "s-retired"),
                manual = false,
            ),
        )
        joinThreadsNamed("zeta-schedule")
        idle()
        assertTrue(
            "命中已释放 current 时不应直接复用它发起后台发送",
            env.transport.calls("bg.open_and_send").isEmpty(),
        )
    }
}
