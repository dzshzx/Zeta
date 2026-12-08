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
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.Notifier
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.ZetaRuntime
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
import com.dzshzx.zeta.i18n.Strings
import java.time.Duration
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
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

/**
 * 后台对话运行全事件化收尾的确定性单元测试（无轮询、不等真实秒数），覆盖全部 5 条路径与 6 类场景：
 * - ① `turnFinished` 正常收尾与未订阅后台对话的 `conv_rekey`（`applyHubSession`）；
 * - ② 断连（`applyHubClosed`、远程主机开关断开）、切环境释放（`dropConversations` ->
 *   `detachLocally`）、重连快照落回（`applyHubProjection`）；
 * - ③ `openBackgroundAndSend` 完成回调与 `applyHubBackgroundInfo` 晚到竞态；
 * - ④ `pendingChanged` 与 `sessionChanged` 实时响应；
 * - ⑤ 单次超时兜底（防止远端断网永久挂死在 `Running`）以及正常收尾取消超时；
 * - ⑥ `ConversationStore.runInBackground` 统一承载 `ScheduleRunner`、`NotifyTriggers` 与 `AssistantChat`。
 */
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
        ScheduleStore.update(app) { emptyList() }
        NotifyRuleStore.update(app) { emptyList() }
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

    /** 经 [InMemoryHubTransport] 精确控制 `bg.open_and_send` 完成时机，用于复现异步竞态与断连场景。 */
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
            backend: String = Backends.LOCAL,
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
                    put("harness", Harnesses.CLAUDE)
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
        Settings.of(app).env =
            LinuxEnvConfig(
                rootfs = "/data/local/zeta/debian/rootfs",
                user = "dzshzx",
                uid = 5000,
                gid = 5000,
                home = "/home/dzshzx",
                defaultCwd = "/workspace/claude",
            )
        val gateRef = AtomicReference<Pair<CountDownLatch, CountDownLatch>?>(null)
        val nextReply =
            AtomicReference<() -> JsonObject> {
                buildJsonObject {
                    put("conv_id", "c-bg-1")
                    put("backend", Backends.LOCAL)
                    put("session_id", "s-bg")
                    put("key", "k-1")
                    put("title", "后台巡检")
                    put("cwd", "/workspace/claude")
                    put("harness", Harnesses.CLAUDE)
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
        runtime.platform.environment.setup = SetupState.Ready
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
            whenLocalChecked = runtime.platform::whenLocalChecked,
            showedResultCard = runtime.platform.alerts::showedResultCard,
            bridgeProvider = { runtime.host.hubBridge },
            nowMs = nowMs,
            runTimeoutMs = runTimeoutMs,
        )

    private fun spec(
        id: String = "t1",
        backend: String = Backends.LOCAL,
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

    /** 路径 ① + ④：未订阅后台对话经 `conv_rekey` 立即落库会话号，再经 `turnFinished` 立即收尾并记下回答。 */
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

        // 模拟中枢推送 conv_rekey：经 HubPhoneBridge 同步会话号并立刻落库，不等任何轮询
        env.transport.pushEvent(
            buildJsonObject {
                put("type", "conv_rekey")
                put("conv_id", "c-bg-1")
                put("backend", Backends.LOCAL)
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

        // 模拟未订阅后台对话收到 turnFinished（列表里没有 UserItem，只有事件附带 answer）
        env.transport.pushEvent(
            buildJsonObject {
                put("type", "turnFinished")
                put("conv_id", "c-bg-1")
                put("backend", Backends.LOCAL)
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

    /** 路径 ②（断连）：`conv_closed` -> `applyHubClosed()` 立即收敛运行状态并记为未完成，不永久停在 `Running`。 */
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
                put("backend", Backends.LOCAL)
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

    /** 路径 ②（断连）：关闭远程主机连接开关触发 `releaseHost` -> `detachLocally()`，立即收敛后台运行。 */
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
                via = RemoteHost.Via.Direct,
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

    /** 路径 ②（切环境释放）：`dropConversations()` 触发 `detachLocally()`，立即收敛依赖 Debian 的后台运行。 */
    @Test
    fun environmentSwitchDropConversationsConvergesRunImmediately() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 4_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = env.runtime.conversations.parkedConversations.last()
        env.drain()
        assertTrue(runner.isRunning(records, "t1"))

        env.runtime.conversations.dropConversations()

        assertTrue(conv.isReleased)
        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertNull(conv.unattended)
        assertEquals(RunOutcome.Failed, records.record.lastRun?.outcome)
    }

    /** 路径 ②（重连快照落回）：断线期间错过 `turnFinished`，重连后 `state.delta` 将 `busy` 落回 `false` 时立即收尾。 */
    @Test
    fun reconnectProjectionDroppingBusyToFalseConvergesWithoutTurnFinished() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 5_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = env.runtime.conversations.parkedConversations.last()
        env.drain()

        // 先模拟临时断线（connected=false, busy=true）：等待重连，不提前判失败
        env.transport.pushConversationsDelta(
            listOf(
                ZetaHubProtocol.parseObject(
                    """{"conv_id":"c-bg-1","backend":"local","connected":false,"problem":"network lost","session":"s-bg","busy":true}""",
                ),
            ),
        )
        idle()
        assertTrue("临时断线重连期间保持运行态", runner.isRunning(records, "t1"))

        // 随后重连快照推来：busy 已落回 false 且带回完整结果（没有收到 turnFinished 事件）
        env.transport.pushConversationsDelta(
            listOf(
                ZetaHubProtocol.parseObject(
                    """{"conv_id":"c-bg-1","backend":"local","connected":true,"session":"s-bg","busy":false,"items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"user","id":"u1","text":"检查状态"},{"kind":"answer","id":"a1","text":"重连后读到结果","streaming":false}]}]}""",
                ),
            ),
        )
        idle()

        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertEquals(RunOutcome.Done, records.record.lastRun?.outcome)
        assertEquals("重连后读到结果", records.record.lastRun?.summary)
    }

    /**
     * 路径 ③（竞态）：`turnFinished` 先于晚到的 `applyHubBackgroundInfo(busy=true)` 到达，晚到快照不得把 `busy` 覆写回
     * `true`。
     */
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

        // 极快完成的轮次：turnFinished 先到达主线程
        conv.applyHubTurnFinished(stopped = false, text = "已完成", answer = "秒回完成")
        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertEquals(RunOutcome.Done, records.record.lastRun?.outcome)
        assertEquals("秒回完成", records.record.lastRun?.summary)

        // 随后 bg.open_and_send 的旧快照（busy=true）与完成回调晚到：不得覆写 busy 回 true 或重开运行
        env.releaseBgOpen()

        assertFalse("晚到快照不得将已结束的 busy 覆写回 true", conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertEquals(RunOutcome.Done, records.record.lastRun?.outcome)
        assertEquals("秒回完成", records.record.lastRun?.summary)
        assertEquals("s-late", conv.sessionId)
    }

    /** 路径 ③（竞态）：`detachLocally()` 先于晚到的 `applyHubBackgroundInfo(busy=true)` 到达，不得复活已释放的对话。 */
    @Test
    fun lateApplyHubBackgroundInfoDoesNotReviveReleasedConversation() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 7_000L })
        val records = MemoryRecords()
        val entered = env.pauseNextBgOpen()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = env.runtime.conversations.parkedConversations.last()
        assertTrue("bg.open_and_send 应已进入在途", entered.await(5, TimeUnit.SECONDS))

        env.runtime.conversations.dropConversations()
        assertTrue(conv.isReleased)
        assertFalse(runner.isRunning(records, "t1"))

        env.releaseBgOpen()

        assertTrue("晚到快照不得清除 released 状态", conv.isReleased)
        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
    }

    /** 路径 ③：`openBackgroundAndSend` 返回时对话已不忙（`info.busy=false`），完成回调立刻收敛运行。 */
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

    /** 路径 ④：`pendingChanged` 实时发一次确认提醒并去重，确认清空且不忙时立刻收尾。 */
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
                    put("backend", Backends.LOCAL)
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

        // 先收到 turnFinished（此时还有 pending，暂不收尾），随后 pending 清空立刻收尾
        env.transport.pushEvent(
            buildJsonObject {
                put("type", "turnFinished")
                put("conv_id", "c-bg-2")
                put("backend", Backends.LOCAL)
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

    /** 路径 ⑤：远端静默断网无任何后续事件时，单次超时兜底自动将任务收敛出 `Running`；正常结束则取消超时不影响下次运行。 */
    @Test
    fun singleShotTimeoutPreventsStuckRunningAndCancelsOnNormalFinish() {
        val env = setupEnv()
        var clock = 10_000L
        val runner = runnerOf(env.runtime, nowMs = { clock }, runTimeoutMs = 60_000L)
        val records = MemoryRecords()

        // 第一次：远端静默离线挂起
        assertNull(runner.start(records, spec(), manual = false))
        val conv1 = env.runtime.conversations.parkedConversations.last()
        env.drain()
        env.transport.pushConversationsDelta(
            listOf(
                ZetaHubProtocol.parseObject(
                    """{"conv_id":"c-bg-1","backend":"local","connected":false,"problem":"timeout","session":"s-bg","busy":true}""",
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

        // 第二次：正常提前完成，超时回调被撤销，随后立刻再跑第三次并跨过旧超时点不受误杀
        clock = 80_000L
        env.setNextBgReply(convId = "c-bg-2", sessionId = "s-2", busy = true)
        assertNull(runner.start(records, spec(newSession = true), manual = false))
        env.drain()
        advanceMs(30_000L)
        env.transport.pushEvent(
            buildJsonObject {
                put("type", "turnFinished")
                put("conv_id", "c-bg-2")
                put("backend", Backends.LOCAL)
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
        // 跨过第二次原本 30 秒后到期的旧超时点：第三次仍在运行（还有 25 秒才到期）
        advanceMs(35_000L)
        assertTrue("已撤销的旧超时不得误杀新一次运行", runner.isRunning(records, "t1"))
    }

    /**
     * 统一入口验收：`NotifyTriggers` 与 `AssistantChat` 共用 `ConversationStore.runInBackground` 的停放、订阅与事件收尾。
     */
    @Test
    fun notifyTriggersAndAssistantChatShareUnifiedBackgroundRun() {
        val env = setupEnv()
        val runtime = env.runtime

        // 1. NotifyTriggers 经注入的 ScheduleRunner -> ConversationStore.runInBackground 运行并事件收尾
        val runner = runnerOf(runtime, nowMs = { 20_000L })
        NotifyRuleStore.update(app) {
            listOf(
                NotifyRule(
                    id = "n1",
                    name = "快递提醒",
                    packageName = "com.example.mail",
                    appLabel = "邮件",
                    prompt = "处理通知：{text}",
                    backend = Backends.LOCAL,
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
        )
        val notifyConv = runtime.conversations.parkedConversations.last()
        assertTrue(notifyConv in runtime.conversations.parkedConversations)
        env.drain()
        env.transport.pushEvent(
            buildJsonObject {
                put("type", "turnFinished")
                put("conv_id", "c-n1")
                put("backend", Backends.LOCAL)
                put("outcome", "done")
                put("text", "已完成")
                put("answer", "已记录快递")
            },
            eventSeq = env.transport.nextSeq(),
        )
        idle()
        assertEquals(RunOutcome.Done, NotifyRuleStore.find(app, "n1")?.lastRun?.outcome)
        assertEquals("已记录快递", NotifyRuleStore.find(app, "n1")?.lastRun?.summary)

        // 2. AssistantChat 经 ConversationStore.runInBackground 停放、开启实时订阅并保持当前对话不变
        val currentBefore = runtime.conversations.current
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

    /** `HubPhoneBridge` 的 `conv_rekey` 与 `conv_closed` 事件直接驱动后台运行落库会话号与断连收尾。 */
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
                    backend = Backends.LOCAL,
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
                    backend = Backends.LOCAL,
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

    /** 回归：后台发送失败时，观测器的 `onSendDone(error)` 须先于状态收敛回调执行，保留真实失败原因且不误判成功。 */
    @Test
    fun backgroundSendFailurePreservesRealErrorBeforeStateChanged() {
        val env = setupEnv()
        val runner = runnerOf(env.runtime, nowMs = { 12_000L })
        val records = MemoryRecords("发错保真")

        // 先放一个带历史回答的已连接对话在 conversations.current（模拟复用现有对话）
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

    /**
     * 回归：`conversations.current` 被 `retireWhenIdle` 释放后留在 `current` 槽位时，`ScheduleRunner`
     * 不得复用该已释放对象。
     */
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
