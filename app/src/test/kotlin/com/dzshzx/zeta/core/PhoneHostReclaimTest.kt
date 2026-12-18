package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.phone.FakeAgentDisplay
import com.dzshzx.zeta.phone.MainThread
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.phone.mcpToolCall
import com.dzshzx.zeta.phone.testPhoneTools
import com.dzshzx.zeta.phone.toolIsError
import com.dzshzx.zeta.phone.toolTextOf
import java.time.Duration
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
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
                createDisplay = { FakeAgentDisplay(displayId = screens.incrementAndGet()) },
            )
        }
    private val rt: ZetaRuntime =
        testRuntime(app, syncInitialSnapshot = false, phoneRegistry = host)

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
                harness = Harnesses.CLAUDE,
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

    private companion object {
        const val LIMIT = PhoneHost.UNHELD_LIMIT_MS
    }
}
