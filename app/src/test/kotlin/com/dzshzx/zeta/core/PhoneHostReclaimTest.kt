package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubEvent
import com.dzshzx.zeta.core.hub.HubPhoneBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.phone.FakeAgentDisplay
import com.dzshzx.zeta.phone.MainThread
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.phone.RecordingShell
import com.dzshzx.zeta.phone.mcpToolCall
import com.dzshzx.zeta.phone.testPhoneTools
import com.dzshzx.zeta.phone.toolIsError
import com.dzshzx.zeta.phone.toolTextOf
import java.time.Duration
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread
import kotlin.concurrent.withLock
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** [PhoneHost] 什么时候收掉没人用的手机工具和它的后台屏幕。屏是假的，时钟由测试拨。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class PhoneHostReclaimTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private var now = 1_000_000L
    private val screens = AtomicInteger(10)
    private val opened = CopyOnWriteArrayList<FakeAgentDisplay>()
    private val shell = RecordingShell()
    private val transport = InMemoryHubTransport().installDefaultConvHandlers()

    /** 建过的手机工具，按先后。 */
    private val created = CopyOnWriteArrayList<PhoneTools>()
    private val host =
        PhoneHost(app, Settings.of(app), { rt.conversations }) {
            backend,
            beforeCreate,
            onScreenGone,
            isBusy,
            onChanged,
            _ ->
            testPhoneTools(
                    context = app,
                    backend = backend,
                    clock = { now },
                    main = MainThread.android(),
                    beforeCreate = beforeCreate,
                    onScreenGone = onScreenGone,
                    isBusy = isBusy,
                    onChanged = onChanged,
                    shell = shell,
                    createDisplay = {
                        FakeAgentDisplay(displayId = screens.incrementAndGet()).also {
                            opened += it
                        }
                    },
                )
                .also { created += it }
        }
    private val rt: ZetaRuntime =
        testRuntime(app, transport, syncInitialSnapshot = false, phoneRegistry = host)

    /** 首份快照会清理已删除的主机、用到 [rt]，所以等它赋好值再连。 */
    @Before
    fun setUp() {
        rt.bridge.start()
        rt.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
    }

    @After
    fun tearDown() {
        rt.host.shutdown()
    }

    private val bridgeKeys: List<String>
        get() = host.bridgeFoci.map { it.key }

    /** 建好后台屏幕，再用它调一次工具。 */
    private fun PhoneTools.openScreen(): FakeAgentDisplay {
        val screen = synchronized(lock) { slot.ensure { null } }
        onAgentDisplay = true
        val reply = handle(mcpToolCall("screen"))
        assertFalse(toolTextOf(reply), toolIsError(reply))
        assertEquals(now, slot.lastUse)
        settle()
        return screen as FakeAgentDisplay
    }

    private fun settle() {
        listOf("zeta-phone-detach", "zeta-phone-idle", "zeta-phone-stop").forEach {
            joinThreadsNamed(it)
        }
        shadowOf(Looper.getMainLooper()).idle()
    }

    /** 过去 [ms] 毫秒：到点的主线程任务随之执行。 */
    private fun pass(ms: Long) {
        now += ms
        shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(ms))
        settle()
    }

    private fun parked(session: String, backend: String): Conversation =
        Conversation(
                store = rt.conversations,
                cwd = "/w",
                sessionId = session,
                title = session,
                backend = backend,
                harness = Harnesses.AGY,
            )
            .also {
                it.core { state -> state.copy(session = session, busy = true) }
                rt.conversations.park(it)
                assertTrue(it in rt.conversations.liveConversations)
            }

    @Test
    fun unheldScreenIsDestroyedAtTheLimitWhileTheHeldOneStays() {
        val held = rt.conversations.current.phone
        val heldScreen = held.openScreen()
        val orphan = host.phoneFor("s-gone", "r-1")
        val orphanScreen = orphan.openScreen()

        host.prune()
        pass(LIMIT - 1_000)
        assertTrue("没到点：重开会话还能接着用", orphanScreen.alive)
        assertSame(orphan, host.phoneFor("s-gone", "r-1"))

        pass(1_000)
        assertEquals("到点自己收掉，不等别的对话变化", 1, orphanScreen.closeCalls)
        assertNotSame("登记也丢掉了", orphan, host.phoneFor("s-gone", "r-1"))
        assertTrue("当前对话的屏不管多久没用都留着", heldScreen.alive)
        pass(3 * LIMIT)
        assertTrue(heldScreen.alive)
    }

    @Test
    fun screenOfAConversationStillHostedRemotelyStaysUntilItIsLetGo() {
        val hosted = parked("s-hosted", "r-1")
        val screen = hosted.phone.openScreen()
        host.prune()
        pass(3 * LIMIT)
        assertTrue("对话还在远程主机上跑：手机上没人看着它也不能收", screen.alive)

        rt.conversations.releaseHost("r-1")
        settle()
        assertFalse(hosted in rt.conversations.liveConversations)
        assertEquals("放开以后按最后一次使用算，早就到点了", 1, screen.closeCalls)
    }

    @Test
    fun screenLeftWithoutAnyNoticeIsStillReclaimed() {
        val hosted = parked("s-dropped", "r-1")
        val screen = hosted.phone.openScreen()
        rt.conversations.unpark(hosted)
        assertFalse(hosted in rt.conversations.liveConversations)

        pass(2 * LIMIT)
        assertEquals("没人通知登记处，也会到点复查", 1, screen.closeCalls)
    }

    @Test
    fun callInProgressIsNotReclaimedAndTheLimitCountsFromItsEnd() {
        val orphan = host.phoneFor("s-gone", "r-1")
        val screen = orphan.openScreen()
        orphan.pauseByUser()
        val waiting = thread(name = "test-paused-call") { orphan.handle(mcpToolCall("screen")) }
        assertTrue(waitUntil { orphan.inCall })

        host.prune()
        pass(2 * LIMIT)
        assertTrue("调用还在闸门前等着", orphan.inCall)
        assertTrue(screen.alive)

        orphan.resumeByUser()
        waiting.join(5_000)
        assertFalse(orphan.inCall)
        pass(LIMIT - 1_000)
        assertTrue("从调用结束算起", screen.alive)
        pass(1_000)
        assertEquals(1, screen.closeCalls)
    }

    @Test
    fun silentRemoteClientIsForgottenAtTheLimitWhileTheLocalOneStays() {
        val remote = host.openBridged("term-1", "r-1") { false }
        val local = host.openLocalBridged("term-1") { false }
        val remoteScreen = remote.openScreen()
        val localScreen = local.openScreen()

        pass(LIMIT - 1_000)
        assertTrue(remoteScreen.alive)
        assertEquals(2, bridgeKeys.size)

        pass(1_000)
        assertEquals("关闭通知丢了也会到点收掉", 1, remoteScreen.closeCalls)
        assertEquals(listOf(PhoneHost.localBridgeKey("term-1")), bridgeKeys)
        assertTrue("本机客户端一次调用连一次，标识不变，随时会再来", localScreen.alive)
        assertSame(local, host.localBridgeSession("term-1"))
    }

    @Test
    fun modelComingBackAfterTheReclaimIsToldInsteadOfTappingTheMainScreen() {
        host.phoneFor("s-gone", "r-1").openScreen()
        host.openBridged("term-1", "r-1") { false }.openScreen()
        pass(LIMIT)
        assertEquals("两块都到点收掉了", listOf(1, 1), opened.map { it.closeCalls })

        val tap =
            mcpToolCall(
                "tap",
                buildJsonObject {
                    put("x", 100)
                    put("y", 200)
                    put("coordinate_space", "screen")
                },
            )
        for (phone in
            listOf(
                host.phoneFor("s-gone", "r-1"),
                host.openBridged("term-1", "r-1") { false },
            )) {
            shell.commands.clear()
            val reply = phone.handle(tap)
            assertTrue(toolTextOf(reply), toolIsError(reply))
            assertTrue(toolTextOf(reply), "后台屏幕已经关掉了" in toolTextOf(reply))
            assertTrue("没点到主屏上：${shell.commands}", shell.commands.none { "input" in it })
        }

        val fresh = host.phoneFor("s-fresh", "r-1")
        assertFalse("没用过后台屏幕的会话照常从主屏开始", fresh.onAgentDisplay)
    }

    @Test
    fun closedRemoteClientIsDroppedAtOnceWhileTheLocalOneStays() {
        val remoteScreen = host.openBridged("term-1", "r-1") { false }.openScreen()
        val otherScreen = host.openBridged("term-1", "r-2") { false }.openScreen()
        val localScreen = host.openLocalBridged("term-1") { false }.openScreen()

        host.onBridgeClosed("term-1", "r-1")
        host.onLocalBridgeClosed()
        settle()
        assertEquals(1, remoteScreen.closeCalls)
        assertEquals(
            listOf(
                PhoneHost.remoteBridgeKey("r-2", "term-1"),
                PhoneHost.localBridgeKey("term-1"),
            ),
            bridgeKeys,
        )
        assertTrue("别的主机上同名的客户端不受影响", otherScreen.alive)
        assertTrue(localScreen.alive)
    }

    @Test
    fun closedRemoteClientIsDroppedAfterItsLastCall() {
        var inFlight = 2
        val remote = host.openBridged("term-1", "r-1") { inFlight > 0 }
        val screen = remote.openScreen()
        repeat(2) { host.onBridgeCall("term-1", started = true, backend = "r-1") }

        host.onBridgeClosed("term-1", "r-1")
        inFlight = 1
        host.onBridgeCall("term-1", started = false, backend = "r-1")
        settle()
        assertTrue("还有一个调用在处理", screen.alive)
        assertSame(remote, host.bridgeSession("term-1", "r-1"))

        inFlight = 0
        host.onBridgeCall("term-1", started = false, backend = "r-1")
        settle()
        assertEquals(1, screen.closeCalls)
        assertTrue(bridgeKeys.isEmpty())
    }

    /** 中枢的事件经它进来，找不到手上的对话。 */
    private fun hubBridge(onReply: () -> Unit = {}) =
        HubPhoneBridge(
            phoneToolsEnabled = { true },
            phoneRegistry = host,
            main = MainHandler(),
            resolveConversation = { null },
            sendMcpReply = { _, _, _ -> onReply() },
        )

    private fun rekeyEvent(from: String, to: String) =
        HubEvent(
            type = "conv_rekey",
            convId = "c-1",
            backend = "r-1",
            sessionId = to,
            fromKey = from,
            toKey = to,
            raw = buildJsonObject {},
        )

    @Test
    fun rekeyOfAnUnknownConversationLeavesThePhoneUnderTheNewKeyAlone() {
        val phone = host.phoneFor("s-new", "r-1")
        val screen = phone.openScreen()

        hubBridge().handleEvent(rekeyEvent(from = "k-old", to = "s-new"))
        settle()
        assertEquals("旧号下没有登记：没什么可换的", 0, screen.closeCalls)
        assertSame(phone, host.phoneFor("s-new", "r-1"))
    }

    @Test
    fun rekeyOfAConversationLetGoMovesItsPhone() {
        val phone = host.phoneFor("k-old", "r-1")
        val screen = phone.openScreen()

        hubBridge().handleEvent(rekeyEvent(from = "k-old", to = "s-new"))
        settle()
        assertTrue(screen.alive)
        assertSame("重开会话要用新号找回原来那块屏", phone, host.phoneFor("s-new", "r-1"))
        assertNotSame(phone, host.phoneFor("k-old", "r-1"))
    }

    @Test
    fun closeNoticeDuringACallFromTheHubWaitsForItsReply() {
        val replies = AtomicInteger()
        val bridge = hubBridge { replies.incrementAndGet() }
        fun event(type: String, payload: JsonObjectBuilder.() -> Unit) =
            HubEvent(
                type = type,
                convId = "",
                backend = "r-1",
                raw = buildJsonObject { putJsonObject("payload", payload) },
            )
        fun call(id: String) =
            event("phone.call") {
                put("request_id", id)
                put("client_key", "term-1")
                put("message", mcpToolCall("screen"))
            }

        bridge.handleEvent(call("req-1"))
        awaitMain { replies.get() == 1 }
        val remote = host.bridgeSession("term-1", "r-1") as PhoneTools
        val screen = remote.openScreen()

        remote.pauseByUser()
        bridge.handleEvent(call("req-2"))
        awaitMain { remote.inCall }
        bridge.handleEvent(event("phone.client_closed") { put("client_key", "term-1") })
        settle()
        assertTrue("调用还在闸门前等着，先不收", screen.alive)
        assertSame(remote, host.bridgeSession("term-1", "r-1"))

        remote.resumeByUser()
        awaitMain { replies.get() == 2 && bridgeKeys.isEmpty() }
        settle()
        assertEquals("应答交回去以后收掉", 1, screen.closeCalls)
    }

    @Test
    fun lastBridgeCallSchedulesSleepWithoutWaitingForTheCloseNotice() {
        val remoteScreen = host.openBridged("term-1", "r-1") { false }.openScreen()
        val localScreen = host.openLocalBridged("term-1") { false }.openScreen()
        host.onBridgeCall("term-1", started = true, backend = "r-1")
        host.onBridgeCall("term-1", started = false, backend = "r-1")
        host.onLocalBridgeCall("term-1", started = true)
        host.onLocalBridgeCall("term-1", started = false)
        assertFalse(remoteScreen.asleep.value)
        assertFalse(localScreen.asleep.value)

        pass(IDLE_SLEEP)
        assertTrue("远程客户端的屏闲置后睡下", remoteScreen.asleep.value)
        assertTrue("本机客户端的屏闲置后睡下", localScreen.asleep.value)
        assertTrue(remoteScreen.alive && localScreen.alive)
    }

    @Test
    fun removingAHostDestroysOnlyTheScreensOfItsConversations() {
        val goneScreen = parked("s-gone", "r-1").phone.openScreen()
        val keptScreen = parked("s-kept", "r-2").phone.openScreen()

        rt.conversations.removeHostsNotIn(setOf("r-2", rt.conversations.current.backend))
        settle()
        assertEquals("主机删了，上面的会话再也打不开", 1, goneScreen.closeCalls)
        assertTrue(keptScreen.alive)
        assertFalse(keptScreen.asleep.value)
    }

    /** 从当前对话分叉，返回（源对话，子对话的手机工具）。 */
    private fun branch(): Pair<Conversation, PhoneTools> {
        val source = rt.conversations.current
        source.core { it.copy(session = "s-src") }
        val before = created.size
        rt.conversations.branch("a1")
        assertEquals("子对话一建好就登记了手机工具", before + 1, created.size)
        return source to created.last()
    }

    private fun assertDestroyed(phone: PhoneTools) {
        val error =
            assertThrows(IllegalStateException::class.java) {
                phone.lock.withLock { phone.slot.ensure { null } }
            }
        assertEquals("这个会话已经结束", error.message)
    }

    @Test
    fun pruneDuringAForkLeavesThePhoneOfTheChildUsable() {
        val entered = CountDownLatch(1)
        val gate = CountDownLatch(1)
        transport.onCall("fork") {
            entered.countDown()
            gate.await(10, TimeUnit.SECONDS)
            buildJsonObject { put("conv_id", "c-fork") }
        }
        val (source, phone) = branch()
        assertTrue("fork 应已到达中枢", entered.await(10, TimeUnit.SECONDS))
        assertSame("中枢还没答，子对话还没接手", source, rt.conversations.current)

        host.prune()
        gate.countDown()
        awaitMain { rt.conversations.current !== source }
        val child = rt.conversations.current
        assertSame(phone, child.phone)
        assertTrue(phone.openScreen().alive)
        assertSame("登记还在", phone, host.phoneFor(child.openKey, child.backend))
    }

    @Test
    fun failedForkLetsGoOfThePhoneOfTheChild() {
        transport.onCall("fork") { error("不让分叉") }
        val (source, phone) = branch()
        awaitMain { source.items.any { it is NoticeItem } }

        host.prune()
        assertDestroyed(phone)
        assertSame(source, rt.conversations.current)
    }

    @Test
    fun forkAbandonedBeforeItStartsLetsGoOfThePhoneOfTheChild() {
        val entered = CountDownLatch(1)
        val gate = CountDownLatch(1)
        transport.onCall("refresh") {
            entered.countDown()
            gate.await(10, TimeUnit.SECONDS)
            InMemoryHubTransport.OK_REPLY
        }
        rt.bridge.sessions.refresh()
        assertTrue("控制队列要先占住", entered.await(10, TimeUnit.SECONDS))
        val (source, phone) = branch()
        rt.conversations.startNew()
        assertNotSame(source, rt.conversations.current)

        gate.countDown()
        rt.bridge.flush()
        settle()
        assertTrue("切走了就不分叉", transport.calls("fork").isEmpty())
        host.prune()
        assertDestroyed(phone)
        assertTrue("作废不算出错", source.items.none { it is NoticeItem })
    }

    private companion object {
        const val LIMIT = PhoneHost.UNHELD_LIMIT_MS
        const val IDLE_SLEEP = 10 * 60_000L
    }
}
