package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.phone.FakeAgentDisplay
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.ui.Fixtures
import java.time.Duration
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class BridgeFocusTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private var activeRuntime: ZetaRuntime? = null
    private val cleanups = mutableListOf<() -> Unit>()

    @After
    fun tearDown() {
        cleanups.asReversed().forEach { runCatching(it) }
        cleanups.clear()
        activeRuntime?.host?.shutdown()
        activeRuntime = null
    }

    private fun attachFakeDisplay(phone: PhoneTools) {
        phone.slot.setDisplayForTest(FakeAgentDisplay())
        cleanups += { phone.slot.setDisplayForTest(null) }
    }

    private fun newRuntime(): ZetaRuntime {
        return testRuntime(
                app,
                transport = InMemoryHubTransport(),
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
            .also {
                it.deviceSettings.useHost(Fixtures.workstation)
                it.conversations.renewBlank()
                activeRuntime = it
            }
    }

    private fun idle(ms: Long) = shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(ms))

    private fun ZetaRuntime.client(
        key: String = "workstation",
        withVirtualDisplay: Boolean = true,
    ): BridgeFocus {
        platform.phoneHost.openLocalBridged(key) { false }
        return platform.bridgeFoci
            .single { it.key == PhoneHost.localBridgeKey(key) }
            .also {
                if (withVirtualDisplay && !it.phone.agentDisplayAlive) attachFakeDisplay(it.phone)
            }
    }

    @Test
    fun hidesCapsuleWithoutBackgroundDisplayOrWhenActingOnMain() {
        val rt = newRuntime()
        val client = rt.client(withVirtualDisplay = false)
        rt.platform.phoneHost.onLocalBridgeCall("workstation", started = true)
        assertFalse("无后台虚拟屏（主屏操作）不显示外部胶囊", client.shown)
        assertNull("主屏操作不得弹出胶囊", rt.platform.alerts.overlayFocus)

        attachFakeDisplay(client.phone)
        assertSame("拥有后台虚拟屏且在后台操作时显示胶囊", client, rt.platform.alerts.overlayFocus)

        client.phone.actingOnMain = true
        assertFalse("切回主屏操作时隐藏胶囊", client.shown)
        assertNull("切回主屏操作时焦点清空", rt.platform.alerts.overlayFocus)

        client.phone.actingOnMain = false
        assertSame("回到后台屏操作时恢复胶囊", client, rt.platform.alerts.overlayFocus)
    }

    @Test
    fun showsWhileCallingThenLingers() {
        val rt = newRuntime()
        val client = rt.client()
        assertNull("连上还没调用：不显示", rt.platform.alerts.overlayFocus)
        rt.platform.phoneHost.onLocalBridgeCall("workstation", started = true)
        val focus = rt.platform.alerts.overlayFocus
        assertSame(client, focus)
        focus!!
        assertEquals("电脑正在操作", focus.title)
        assertEquals("电脑正在操作", focus.thought)
        assertEquals(OverlayPhase.RUNNING, focus.phase)
        assertFalse("外部客户端不能补充、不能在 Zeta 里打开", focus.inZeta)
        rt.platform.phoneHost.onLocalBridgeCall("workstation", started = false)
        assertSame("调用之间的空档里还在", client, rt.platform.alerts.overlayFocus)
        assertEquals("等待下一步", focus.step)
        idle(BridgeFocus.LINGER_MS - 1_000)
        assertSame(client, rt.platform.alerts.overlayFocus)
        idle(2_000)
        assertNull("停留满了收起", rt.platform.alerts.overlayFocus)
    }

    @Test
    fun newCallRestartsTheLinger() {
        val rt = newRuntime()
        val client = rt.client()
        rt.platform.phoneHost.onLocalBridgeCall("workstation", true)
        rt.platform.phoneHost.onLocalBridgeCall("workstation", false)
        idle(20_000)
        rt.platform.phoneHost.onLocalBridgeCall("workstation", true)
        rt.platform.phoneHost.onLocalBridgeCall("workstation", false)
        idle(20_000)
        assertSame("从最后一个调用结束算", client, rt.platform.alerts.overlayFocus)
        idle(11_000)
        assertNull(rt.platform.alerts.overlayFocus)
    }

    @Test
    fun twoCallsAtOnceLingerAfterTheLast() {
        val rt = newRuntime()
        val client = rt.client()
        rt.platform.phoneHost.onLocalBridgeCall("workstation", true)
        rt.platform.phoneHost.onLocalBridgeCall("workstation", true)
        rt.platform.phoneHost.onLocalBridgeCall("workstation", false)
        idle(BridgeFocus.LINGER_MS + 1_000)
        assertSame("还有一个在处理", client, rt.platform.alerts.overlayFocus)
        rt.platform.phoneHost.onLocalBridgeCall("workstation", false)
        idle(BridgeFocus.LINGER_MS + 1_000)
        assertNull(rt.platform.alerts.overlayFocus)
    }

    @Test
    fun pausedStaysUntilResumedOrStopped() {
        val rt = newRuntime()
        val client = rt.client()
        rt.platform.phoneHost.onLocalBridgeCall("workstation", true)
        client.pause()
        rt.platform.phoneHost.onLocalBridgeCall("workstation", false)
        idle(BridgeFocus.LINGER_MS + 1_000)
        assertSame("暂停着：下一个调用会卡在闸门前，要一直看得到", client, rt.platform.alerts.overlayFocus)
        assertEquals(OverlayPhase.PAUSED, client.phase)
        assertEquals("已暂停", client.step)
        client.resume()
        assertNull("继续了、又没有调用：收起", rt.platform.alerts.overlayFocus)

        rt.platform.phoneHost.onLocalBridgeCall("workstation", true)
        rt.platform.phoneHost.onLocalBridgeCall("workstation", false)
        client.pause()
        client.stop()
        assertNull("停止：暂停解除、不再停留", rt.platform.alerts.overlayFocus)
        assertFalse(client.phase.held)
    }

    @Test
    fun sharesTheCapsuleWithConversations() {
        val rt = newRuntime()
        rt.conversations.foreground = false
        val client = rt.client()
        attachFakeDisplay(rt.conversations.current.phone)
        rt.conversations.current.phone.pauseByUser()
        assertSame(rt.conversations.current.overlay, rt.platform.alerts.overlayFocus)
        rt.platform.phoneHost.onLocalBridgeCall("workstation", true)
        assertSame(
            "PAUSED 高于 RUNNING：对话暂停中不被外部客户端新调用抢占",
            rt.conversations.current.overlay,
            rt.platform.alerts.overlayFocus,
        )
        rt.platform.phoneHost.onLocalBridgeCall("workstation", false)
        rt.conversations.current.phone.resumeByUser()
        assertSame("对话解除暂停后，仍在停留期内的外部客户端接管胶囊", client, rt.platform.alerts.overlayFocus)
        idle(BridgeFocus.LINGER_MS + 1_000)
        assertNull(rt.platform.alerts.overlayFocus)
    }

    @Test
    fun eachClientHasItsOwnFocus() {
        val rt = newRuntime()
        val a = rt.client("a")
        val b = rt.client("b")
        rt.client("a")
        assertEquals("同一个标识重连不另建", 2, rt.platform.bridgeFoci.size)
        a.clock = { 1_000L }
        b.clock = { 2_000L }
        rt.platform.phoneHost.onLocalBridgeCall("a", true)
        assertSame(a, rt.platform.alerts.overlayFocus)
        rt.platform.phoneHost.onLocalBridgeCall("b", true)
        assertSame("最近调用的那个", b, rt.platform.alerts.overlayFocus)
        a.clock = { 3_000L }
        rt.platform.phoneHost.onLocalBridgeCall("a", true)
        assertSame("按调用的时刻挑，不按连上的先后", a, rt.platform.alerts.overlayFocus)
        rt.platform.phoneHost.onLocalBridgeCall("unknown", true)
        assertSame("没连过的标识不算", a, rt.platform.alerts.overlayFocus)
    }

    @Test
    fun choosePrefersControllingThenRecent() {
        val rt = newRuntime()
        val older = rt.conversations.current.overlay!!
        val newer = rt.client()
        fun choose(older: OverlayFocus) =
            TurnAlerts.choose(
                listOf(TurnAlerts.FocusCandidate(older, 1), TurnAlerts.FocusCandidate(newer, 2)),
            )
        assertNull(TurnAlerts.choose(emptyList()))
        assertSame(newer, choose(older))
        val controlling =
            object : OverlayFocus by older {
                override val userControlling = true
            }
        assertSame("接管着的优先", controlling, choose(controlling))
    }

    @Test
    fun isolatesSameKeyAcrossBackendsInCapsule() {
        val rt = newRuntime()
        val localPhone = rt.platform.phoneHost.openLocalBridged("shared") { false }
        val remotePhone = rt.platform.phoneHost.openBridged("shared", "r-1") { false }
        assertEquals(PhoneHost.LOCAL_BRIDGE_BACKEND, localPhone.backend)
        assertEquals("r-1", remotePhone.backend)
        assertEquals(
            listOf(
                PhoneHost.localBridgeKey("shared"),
                PhoneHost.remoteBridgeKey("r-1", "shared"),
            ),
            rt.platform.bridgeFoci.map { it.key },
        )

        val localFocus =
            rt.platform.bridgeFoci.single { it.key == PhoneHost.localBridgeKey("shared") }
        val remoteFocus =
            rt.platform.bridgeFoci.single { it.key == PhoneHost.remoteBridgeKey("r-1", "shared") }
        attachFakeDisplay(localPhone)
        attachFakeDisplay(remotePhone)
        rt.platform.phoneHost.onBridgeCall("shared", started = true, backend = "r-1")
        assertFalse(localFocus.shown)
        assertSame("仅远程主机对应的外部胶囊被驱动", remoteFocus, rt.platform.alerts.overlayFocus)

        rt.platform.phoneHost.onBridgeCall("shared", started = false, backend = "r-1")
        idle(BridgeFocus.LINGER_MS + 1_000)
        assertNull(rt.platform.alerts.overlayFocus)
    }

    @Test
    fun releaseGuiClearsExternalCapsuleImmediatelyWithoutLinger() {
        val rt = newRuntime()
        val client = rt.client("workstation")
        rt.platform.phoneHost.onLocalBridgeCall("workstation", started = true)
        assertSame(client, rt.platform.alerts.overlayFocus)

        // release_gui 结束周期：直接收起胶囊且不触发 30 秒停留
        rt.platform.phoneHost.onLocalBridgeCall(
            "workstation",
            started = true,
            callKind = PhoneCallKind.RELEASE_GUI,
        )
        client.releaseGui()
        rt.platform.phoneHost.onLocalBridgeCall(
            "workstation",
            started = false,
            callKind = PhoneCallKind.RELEASE_GUI,
        )
        rt.platform.phoneHost.onLocalBridgeCall("workstation", started = false)
        assertFalse("release_gui 后外部胶囊必须立刻收起", client.shown)
        assertNull(rt.platform.alerts.overlayFocus)

        // 之后的普通调用应恢复正常的显示与停留
        rt.platform.phoneHost.onLocalBridgeCall("workstation", started = true)
        assertSame(client, rt.platform.alerts.overlayFocus)
        rt.platform.phoneHost.onLocalBridgeCall("workstation", started = false)
        assertSame("新一轮普通调用结束后仍正常停留", client, rt.platform.alerts.overlayFocus)
        idle(BridgeFocus.LINGER_MS + 1_000)
        assertNull(rt.platform.alerts.overlayFocus)
    }

    @Test
    fun pausedOrControllingStaysVisibleEvenWhenDisplayDiesOrActingOnMain() {
        val rt = newRuntime()
        val client = rt.client("workstation")
        rt.platform.phoneHost.onLocalBridgeCall("workstation", started = true)
        client.pause()
        rt.platform.phoneHost.onLocalBridgeCall("workstation", started = false)

        // 后台虚拟屏失联或被淘汰关闭：胶囊仍须保持可见以提供恢复/停止入口，避免 gate.await() 永久死锁
        client.phone.slot.setDisplayForTest(null)
        assertTrue("暂停态失屏后 BridgeFocus.shown 必须保持 true", client.shown)
        assertSame("暂停态失屏后胶囊焦点必须保持可见", client, rt.platform.alerts.overlayFocus)

        // 主屏动作标记在暂停后落地：同样不得隐藏胶囊
        client.phone.actingOnMain = true
        assertTrue("暂停态叠 actingOnMain 时 BridgeFocus.shown 必须保持 true", client.shown)
        assertSame("暂停态叠 actingOnMain 时胶囊焦点必须保持可见", client, rt.platform.alerts.overlayFocus)

        client.resume()
        assertFalse("解除暂停且无后台屏时立即隐藏", client.shown)
        assertNull(rt.platform.alerts.overlayFocus)
    }
}
