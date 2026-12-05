package com.dzshzx.zeta.core.schedule

import android.Manifest
import android.app.Application
import android.app.Notification
import android.app.NotificationManager
import android.content.Context
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.assistant.AssistantChat
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.Notifier
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.ItemsChange
import com.dzshzx.zeta.core.hub.ConversationHubBridge
import com.dzshzx.zeta.core.hub.HubBackgroundInfo
import com.dzshzx.zeta.core.hub.HubBackgroundSendSpec
import com.dzshzx.zeta.core.hub.HubChatState
import com.dzshzx.zeta.core.hub.HubEvent
import com.dzshzx.zeta.core.hub.HubPhoneBridge
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.notify.NotifyTriggers
import com.dzshzx.zeta.core.notify.PostedNotification
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import java.time.Duration
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 后台对话运行全事件化收尾的确定性单测（无轮询、不等真实秒数），覆盖全部 5 条路径与 6 类场景：
 * - ① `turnFinished` 正常收尾与未订阅后台对话的 `conv_rekey`（`applyHubSession`）；
 * - ② 断连（`applyHubClosed`、远程主机开关断开）、切环境释放（`dropConversations` ->
 *   `detachLocally`）、重连快照落回（`applyHubProjection`）；
 * - ③ `openBackgroundAndSend` 完成回调与 `applyHubBackgroundInfo` 晚到竞态；
 * - ④ `pendingChanged` 与 `sessionChanged` 实时响应；
 * - ⑤ 单次超时兜底（防止远端断网永久挂死在 `Running`）以及正常收尾取消超时；
 * - ⑥ `ConversationHub.runInBackground` 统一承载 `ScheduleRunner`、`NotifyTriggers` 与 `AssistantChat`。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class BackgroundRunEventDrivenTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Before
    fun setUp() {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        ScheduleStore.update(app) { emptyList() }
        NotifyRuleStore.update(app) { emptyList() }
        app.getSystemService(NotificationManager::class.java).cancelAll()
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

    /** 可精确控制 `openBackgroundAndSend` 完成时机的可控桥接，用于复现异步竞态与断连场景。 */
    private class DeferredBackgroundBridge : ConversationHubBridge by FakeCore() {
        var lastConversation: Conversation? = null
        var lastSpec: HubBackgroundSendSpec? = null
        var lastOnDone: ((String?, String?) -> Unit)? = null
        var watchLiveCalls = mutableListOf<Pair<Conversation, Boolean>>()

        override fun openBackgroundAndSend(
            conversation: Conversation,
            spec: HubBackgroundSendSpec,
            onDone: (convId: String?, error: String?) -> Unit,
        ) {
            lastConversation = conversation
            lastSpec = spec
            lastOnDone = onDone
        }

        override fun watchLive(conversation: Conversation, watching: Boolean) {
            watchLiveCalls += conversation to watching
        }
    }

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

    private fun permissionRequest(id: String) =
        PermissionRequest(
            requestId = id,
            toolName = "Bash",
            input = JsonObject(emptyMap()),
            notice = "Claude 想执行命令 $id",
            look = ToolLook(icon = "terminal", title = "执行 $id"),
        )

    private fun bgInfo(
        convId: String = "c-bg-1",
        sessionId: String? = "s-bg",
        busy: Boolean = true,
        prompts: List<PermissionRequest> = emptyList(),
    ) =
        HubBackgroundInfo(
            convId = convId,
            backend = Backends.LOCAL,
            sessionId = sessionId,
            key = "k-1",
            title = "后台巡检",
            cwd = "/workspace/claude",
            harness = Harnesses.CLAUDE,
            busy = busy,
            prompts = prompts,
        )

    /** 路径 ① + ④：未订阅后台对话经 `applyHubSession` 立即落库会话号，再经 `turnFinished` 立即收尾并记下回答。 */
    @Test
    fun turnFinishedAndRekeySettleUnwatchedBackgroundRunImmediately() {
        val hub = Fixtures.readyHub(app)
        val bridge = DeferredBackgroundBridge()
        hub.attachConversationBridge(bridge)
        val runner = ScheduleRunner(app, hub, nowMs = { 1_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = bridge.lastConversation!!
        assertTrue(conv in hub.parkedConversations)
        assertTrue(runner.isRunning(records, "t1"))

        val epoch = conv.captureBackgroundEpoch()
        conv.applyHubBackgroundInfo(bgInfo(sessionId = null, busy = true), epoch)
        bridge.lastOnDone!!.invoke("c-bg-1", null)
        assertNull(records.record.sessionId)

        // 模拟 HubPhoneBridge 收到 conv_rekey 后同步会话号：立刻落库，不等任何轮询
        conv.applyHubSession(sessionId = "s-rekey-1", key = "k-1", title = "后台巡检")
        assertEquals("s-rekey-1", records.record.sessionId)
        assertEquals("s-rekey-1", records.record.lastRun?.sessionId)

        // 模拟未订阅后台对话收到 turnFinished（列表里没有 UserItem，只有事件附带 answer）
        conv.applyHubTurnFinished(stopped = false, text = "已完成", answer = "一切正常")

        assertFalse(runner.isRunning(records, "t1"))
        assertNull(conv.unattended)
        assertEquals(RunOutcome.Done, records.record.lastRun?.outcome)
        assertEquals("一切正常", records.record.lastRun?.summary)
        assertNotNull(scheduleNotification())
    }

    /** 路径 ②（断连）：`applyHubClosed()` 立即收敛运行状态并记为未完成，不永久停在 `Running`。 */
    @Test
    fun applyHubClosedConvergesRunningTaskImmediately() {
        val hub = Fixtures.readyHub(app)
        val bridge = DeferredBackgroundBridge()
        hub.attachConversationBridge(bridge)
        val runner = ScheduleRunner(app, hub, nowMs = { 2_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = bridge.lastConversation!!
        val epoch = conv.captureBackgroundEpoch()
        conv.applyHubBackgroundInfo(bgInfo(busy = true), epoch)
        bridge.lastOnDone!!.invoke("c-bg-1", null)
        assertTrue(conv.busy)
        assertTrue(runner.isRunning(records, "t1"))

        conv.applyHubClosed()

        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertNull(conv.unattended)
        assertEquals(RunOutcome.Failed, records.record.lastRun?.outcome)
        assertEquals(Strings.coreConvHostLost(), records.record.lastRun?.summary)
    }

    /** 路径 ②（断连）：关闭远程主机连接开关触发 `releaseHost` -> `detachLocally()`，立即收敛后台运行。 */
    @Test
    fun remoteHostDisconnectDetachesAndConvergesRunImmediately() {
        val hub = Fixtures.readyHub(app)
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
        hub.updateRemoteHosts(listOf(host))
        val bridge = DeferredBackgroundBridge()
        hub.attachConversationBridge(bridge)
        val runner = ScheduleRunner(app, hub, nowMs = { 3_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(backend = host.id), manual = false))
        val conv = bridge.lastConversation!!
        val epoch = conv.captureBackgroundEpoch()
        conv.applyHubBackgroundInfo(bgInfo(busy = true).copy(backend = host.id), epoch)
        bridge.lastOnDone!!.invoke("c-bg-1", null)
        assertTrue(runner.isRunning(records, "t1"))

        hub.setConnected(host.id, false)

        assertTrue(conv.isReleased)
        assertFalse(runner.isRunning(records, "t1"))
        assertNull(conv.unattended)
        assertEquals(RunOutcome.Failed, records.record.lastRun?.outcome)
    }

    /** 路径 ②（切环境释放）：`dropConversations()` 触发 `detachLocally()`，立即收敛依赖 Debian 的后台运行。 */
    @Test
    fun environmentSwitchDropConversationsConvergesRunImmediately() {
        val hub = Fixtures.readyHub(app)
        val bridge = DeferredBackgroundBridge()
        hub.attachConversationBridge(bridge)
        val runner = ScheduleRunner(app, hub, nowMs = { 4_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = bridge.lastConversation!!
        val epoch = conv.captureBackgroundEpoch()
        conv.applyHubBackgroundInfo(bgInfo(busy = true), epoch)
        bridge.lastOnDone!!.invoke("c-bg-1", null)
        assertTrue(runner.isRunning(records, "t1"))

        hub.dropConversations()

        assertTrue(conv.isReleased)
        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertNull(conv.unattended)
        assertEquals(RunOutcome.Failed, records.record.lastRun?.outcome)
    }

    /** 路径 ②（重连快照落回）：断线期间错过 `turnFinished`，重连后 `applyHubProjection` 将 `busy` 落回 `false` 时立即收尾。 */
    @Test
    fun reconnectProjectionDroppingBusyToFalseConvergesWithoutTurnFinished() {
        val hub = Fixtures.readyHub(app)
        val bridge = DeferredBackgroundBridge()
        hub.attachConversationBridge(bridge)
        val runner = ScheduleRunner(app, hub, nowMs = { 5_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = bridge.lastConversation!!
        val epoch = conv.captureBackgroundEpoch()
        conv.applyHubBackgroundInfo(bgInfo(busy = true), epoch)
        bridge.lastOnDone!!.invoke("c-bg-1", null)

        // 先模拟临时断线（connected=false, busy=true）：等待重连，不提前判失败
        conv.applyHubProjection(
            HubChatState(
                convId = "c-bg-1",
                backend = Backends.LOCAL,
                opening = false,
                connected = false,
                problem = "network lost",
                handing = false,
                handoffProblem = null,
                failed = null,
                state = ConvState(session = "s-bg", busy = true),
                itemChanges = emptyList(),
            ),
        )
        assertTrue("临时断线重连期间保持运行态", runner.isRunning(records, "t1"))

        // 随后重连快照推来：busy 已落回 false 且带回完整结果（没有收到 turnFinished 事件）
        conv.applyHubProjection(
            HubChatState(
                convId = "c-bg-1",
                backend = Backends.LOCAL,
                opening = false,
                connected = true,
                problem = null,
                handing = false,
                handoffProblem = null,
                failed = null,
                state = ConvState(session = "s-bg", busy = false),
                itemChanges =
                    listOf(
                        ItemsChange(
                            full = true,
                            at = 0,
                            remove = 0,
                            items =
                                listOf(
                                    UserItem("u1", "检查状态"),
                                    AnswerItem("a1", "重连后读到结果", streaming = false),
                                ),
                        ),
                    ),
            ),
        )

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
        val hub = Fixtures.readyHub(app)
        val bridge = DeferredBackgroundBridge()
        hub.attachConversationBridge(bridge)
        val runner = ScheduleRunner(app, hub, nowMs = { 6_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = bridge.lastConversation!!
        val sentEpoch = conv.captureBackgroundEpoch()

        // 极快完成的轮次：turnFinished 先到达主线程
        conv.applyHubTurnFinished(stopped = false, text = "已完成", answer = "秒回完成")
        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertEquals(RunOutcome.Done, records.record.lastRun?.outcome)
        assertEquals("秒回完成", records.record.lastRun?.summary)

        // 随后 bg.open_and_send 的旧快照（busy=true）与完成回调晚到：不得覆写 busy 回 true 或重开运行
        conv.applyHubBackgroundInfo(bgInfo(sessionId = "s-late", busy = true), sentEpoch)
        bridge.lastOnDone!!.invoke("c-bg-1", null)

        assertFalse("晚到快照不得将已结束的 busy 覆写回 true", conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertEquals(RunOutcome.Done, records.record.lastRun?.outcome)
        assertEquals("秒回完成", records.record.lastRun?.summary)
        assertEquals("s-late", conv.sessionId)
    }

    /** 路径 ③（竞态）：`detachLocally()` 先于晚到的 `applyHubBackgroundInfo(busy=true)` 到达，不得复活已释放的对话。 */
    @Test
    fun lateApplyHubBackgroundInfoDoesNotReviveReleasedConversation() {
        val hub = Fixtures.readyHub(app)
        val bridge = DeferredBackgroundBridge()
        hub.attachConversationBridge(bridge)
        val runner = ScheduleRunner(app, hub, nowMs = { 7_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = bridge.lastConversation!!
        val sentEpoch = conv.captureBackgroundEpoch()

        hub.dropConversations()
        assertTrue(conv.isReleased)
        assertFalse(runner.isRunning(records, "t1"))

        conv.applyHubBackgroundInfo(bgInfo(busy = true), sentEpoch)
        bridge.lastOnDone!!.invoke("c-bg-1", null)

        assertTrue("晚到快照不得清除 released 状态", conv.isReleased)
        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
    }

    /** 路径 ③：`openBackgroundAndSend` 返回时对话已不忙（`info.busy=false`），完成回调立刻收敛运行。 */
    @Test
    fun openBackgroundAndSendReturningIdleConvergesInCompletionCallback() {
        val hub = Fixtures.readyHub(app)
        val bridge = DeferredBackgroundBridge()
        hub.attachConversationBridge(bridge)
        val runner = ScheduleRunner(app, hub, nowMs = { 8_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = bridge.lastConversation!!
        val sentEpoch = conv.captureBackgroundEpoch()
        assertTrue("发送在途时应视为忙碌并保活", conv.busy)

        conv.applyHubBackgroundInfo(bgInfo(sessionId = "s-fast", busy = false), sentEpoch)
        bridge.lastOnDone!!.invoke("c-bg-1", null)

        assertFalse(conv.busy)
        assertFalse(runner.isRunning(records, "t1"))
        assertEquals("s-fast", records.record.sessionId)
        assertNotNull(records.record.lastRun)
        assertTrue(records.record.lastRun!!.outcome != RunOutcome.Running)
    }

    /** 路径 ④：`pendingChanged` 实时发一次确认提醒并去重，确认清空且不忙时立刻收尾。 */
    @Test
    fun pendingChangedNotifiesOncePerRequestAndFinishesWhenClearedWhileIdle() {
        val hub = Fixtures.readyHub(app)
        val bridge = DeferredBackgroundBridge()
        hub.attachConversationBridge(bridge)
        val runner = ScheduleRunner(app, hub, nowMs = { 9_000L })
        val records = MemoryRecords("确认测试")

        assertNull(runner.start(records, spec(id = "t2"), manual = false))
        val conv = bridge.lastConversation!!
        val epoch = conv.captureBackgroundEpoch()
        conv.applyHubBackgroundInfo(
            bgInfo(convId = "c-bg-2", sessionId = "s-p2", busy = true),
            epoch,
        )
        bridge.lastOnDone!!.invoke("c-bg-2", null)
        assertEquals("s-p2", records.record.sessionId)

        val req1 = permissionRequest("req-1")
        conv.applyHubPendingChanged(listOf(req1))
        assertNotNull("首次确认请求应立刻发提醒", scheduleNotification("test:t2"))

        app.getSystemService(NotificationManager::class.java).cancelAll()
        conv.applyHubPendingChanged(listOf(req1))
        assertNull("相同请求号不得重复提醒", scheduleNotification("test:t2"))

        val req2 = permissionRequest("req-2")
        conv.applyHubPendingChanged(listOf(req2))
        assertNotNull("新请求号应再次提醒", scheduleNotification("test:t2"))

        // 先收到 turnFinished（此时还有 pending，暂不收尾），随后 pending 清空立刻收尾
        conv.applyHubTurnFinished(stopped = false, text = "已完成", answer = "操作完成")
        assertTrue("仍在等待确认时暂不收尾", runner.isRunning(records, "t2"))

        conv.applyHubPendingChanged(emptyList())
        assertFalse("确认清空后立刻收尾", runner.isRunning(records, "t2"))
        assertEquals(RunOutcome.Done, records.record.lastRun?.outcome)
        assertEquals("操作完成", records.record.lastRun?.summary)
    }

    /** 路径 ⑤：远端静默断网无任何后续事件时，单次超时兜底自动将任务收敛出 `Running`；正常结束则取消超时不影响下次运行。 */
    @Test
    fun singleShotTimeoutPreventsStuckRunningAndCancelsOnNormalFinish() {
        val hub = Fixtures.readyHub(app)
        val bridge = DeferredBackgroundBridge()
        hub.attachConversationBridge(bridge)
        var clock = 10_000L
        val runner = ScheduleRunner(app, hub, nowMs = { clock }, runTimeoutMs = 60_000L)
        val records = MemoryRecords()

        // 第一次：远端静默离线挂起
        assertNull(runner.start(records, spec(), manual = false))
        val conv1 = bridge.lastConversation!!
        val epoch1 = conv1.captureBackgroundEpoch()
        conv1.applyHubBackgroundInfo(bgInfo(busy = true), epoch1)
        bridge.lastOnDone!!.invoke("c-bg-1", null)
        conv1.applyHubProjection(
            HubChatState(
                convId = "c-bg-1",
                backend = Backends.LOCAL,
                opening = false,
                connected = false,
                problem = "timeout",
                handing = false,
                handoffProblem = null,
                failed = null,
                state = ConvState(session = "s-bg", busy = true),
                itemChanges = emptyList(),
            ),
        )

        advanceMs(59_000L)
        assertTrue("未到超时上限前保持运行", runner.isRunning(records, "t1"))

        advanceMs(1_500L)
        assertFalse("到达单次超时兜底后自动收敛", runner.isRunning(records, "t1"))
        assertNull(conv1.unattended)
        assertEquals(RunOutcome.Failed, records.record.lastRun?.outcome)

        // 第二次：正常提前完成，超时回调被撤销，随后立刻再跑第三次并跨过旧超时点不受误杀
        clock = 80_000L
        assertNull(runner.start(records, spec(newSession = true), manual = false))
        val conv2 = bridge.lastConversation!!
        val epoch2 = conv2.captureBackgroundEpoch()
        conv2.applyHubBackgroundInfo(
            bgInfo(convId = "c-bg-2", sessionId = "s-2", busy = true),
            epoch2,
        )
        bridge.lastOnDone!!.invoke("c-bg-2", null)
        advanceMs(30_000L)
        conv2.applyHubTurnFinished(stopped = false, text = "已完成", answer = "正常完成")
        assertFalse(runner.isRunning(records, "t1"))
        assertEquals(RunOutcome.Done, records.record.lastRun?.outcome)

        clock = 110_000L
        assertNull(runner.start(records, spec(newSession = true), manual = false))
        val conv3 = bridge.lastConversation!!
        val epoch3 = conv3.captureBackgroundEpoch()
        conv3.applyHubBackgroundInfo(
            bgInfo(convId = "c-bg-3", sessionId = "s-3", busy = true),
            epoch3,
        )
        bridge.lastOnDone!!.invoke("c-bg-3", null)
        // 跨过第二次原本 30 秒后到期的旧超时点：第三次仍在运行（还有 25 秒才到期）
        advanceMs(35_000L)
        assertTrue("已撤销的旧超时不得误杀新一次运行", runner.isRunning(records, "t1"))
    }

    /**
     * 统一入口验收：`NotifyTriggers` 与 `AssistantChat` 共用 `ConversationHub.runInBackground` 的停放、订阅与事件收尾。
     */
    @Test
    fun notifyTriggersAndAssistantChatShareUnifiedBackgroundRun() {
        val hub = Fixtures.readyHub(app)
        val bridge = DeferredBackgroundBridge()
        hub.attachConversationBridge(bridge)

        // 1. NotifyTriggers 经注入的 ScheduleRunner -> ConversationHub.runInBackground 运行并事件收尾
        val runner = ScheduleRunner(app, hub, nowMs = { 20_000L })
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
        val notifyConv = bridge.lastConversation!!
        assertTrue(notifyConv in hub.parkedConversations)
        val epoch = notifyConv.captureBackgroundEpoch()
        notifyConv.applyHubBackgroundInfo(
            bgInfo(convId = "c-n1", sessionId = "s-n1", busy = true),
            epoch,
        )
        bridge.lastOnDone!!.invoke("c-n1", null)
        notifyConv.applyHubTurnFinished(stopped = false, text = "已完成", answer = "已记录快递")
        assertEquals(RunOutcome.Done, NotifyRuleStore.find(app, "n1")?.lastRun?.outcome)
        assertEquals("已记录快递", NotifyRuleStore.find(app, "n1")?.lastRun?.summary)

        // 2. AssistantChat 经 ConversationHub.runInBackground 停放、开启实时订阅并保持当前对话不变
        val currentBefore = hub.current
        val chat = AssistantChat(hub, capture = null)
        runBlocking { chat.send("帮我查一下", this) }
        idle()
        val assistantConv = chat.conversation
        assertNotNull(assistantConv)
        assertSame(currentBefore, hub.current)
        assertTrue(assistantConv in hub.parkedConversations)
        assertTrue(bridge.watchLiveCalls.any { it.first === assistantConv && it.second })

        chat.close()
        assertTrue(bridge.watchLiveCalls.any { it.first === assistantConv && !it.second })
    }

    /** `HubPhoneBridge` 的 `conv_rekey` 与 `conv_closed` 事件直接驱动后台运行落库会话号与断连收尾。 */
    @Test
    fun hubPhoneBridgeRekeyAndClosedDriveBackgroundRun() {
        val hub = Fixtures.readyHub(app)
        val bridge = DeferredBackgroundBridge()
        hub.attachConversationBridge(bridge)
        val runner = ScheduleRunner(app, hub, nowMs = { 30_000L })
        val records = MemoryRecords()

        assertNull(runner.start(records, spec(), manual = false))
        val conv = bridge.lastConversation!!
        val epoch = conv.captureBackgroundEpoch()
        conv.applyHubBackgroundInfo(bgInfo(sessionId = null, busy = true), epoch)
        bridge.lastOnDone!!.invoke("c-bg-1", null)

        var closedId: String? = null
        val phoneBridge =
            HubPhoneBridge(
                hub = hub,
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
        val hub = Fixtures.readyHub(app)
        val bridge = DeferredBackgroundBridge()
        hub.attachConversationBridge(bridge)
        val runner = ScheduleRunner(app, hub, nowMs = { 12_000L })
        val records = MemoryRecords("发错保真")

        // 先放一个带历史回答的已连接对话在 hub.current（模拟复用现有对话）
        val existing = hub.current
        existing.applyHubSession("s-keep")
        existing.applyHubTurnFinished(stopped = false, text = "完成", answer = "上一轮旧回答")

        assertNull(
            runner.start(records, spec(newSession = false, sessionId = "s-keep"), manual = false),
        )
        assertSame(existing, bridge.lastConversation)

        bridge.lastOnDone!!.invoke(null, "远端认证已失效")
        assertFalse(runner.isRunning(records, "t1"))
        assertEquals(RunOutcome.Failed, records.record.lastRun?.outcome)
        assertEquals("远端认证已失效", records.record.lastRun?.summary)
    }

    /** 回归：`hub.current` 被 `retireWhenIdle` 释放后留在 `current` 槽位时，`ScheduleRunner` 不得复用该已释放对象。 */
    @Test
    fun dispatchStartSkipsReleasedCurrentConversation() {
        val hub = Fixtures.readyHub(app)
        val bridge = DeferredBackgroundBridge()
        hub.attachConversationBridge(bridge)
        val runner = ScheduleRunner(app, hub, nowMs = { 13_000L })
        val records = MemoryRecords("不复用已释放")

        val retired = hub.current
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
        assertNull("命中已释放 current 时不应直接复用它发起后台发送", bridge.lastConversation)
    }
}
