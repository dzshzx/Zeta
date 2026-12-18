package com.dzshzx.zeta.ui.overlay

import android.os.Looper
import android.view.View
import android.view.WindowManager
import android.view.inspector.WindowInspector
import com.dzshzx.zeta.core.BridgeFocus
import com.dzshzx.zeta.core.PhoneHost
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.diag.DiagLevel
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import java.time.Duration
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.robolectric.Robolectric
import org.robolectric.Shadows.shadowOf

/**
 * 胶囊窗口的寿命，看 WindowManager 里还有没有它：退场时 `OverlayBridge.capsuleBounds` 马上就是 null，窗口漏着也看不出来。
 *
 * 主线程的时间（[idle]）和 Compose 的时钟（[animate]）各走各的：只推前者，就是退场动画一直没有回报的样子。
 */
class OverlayHostTest : ComposeUiTest(motionScale = 1f) {
    private lateinit var runtime: ZetaRuntime
    private lateinit var client: BridgeFocus

    @Before
    fun setUp() {
        compose.mainClock.autoAdvance = false
        runtime = Fixtures.readyRuntime(app)
        runtime.platform.phoneHost.openLocalBridged(CLIENT) { false }
        client = runtime.platform.bridgeFoci.single { it.key == PhoneHost.localBridgeKey(CLIENT) }
        SnapshotNotifier.ensureStarted()
        OverlayHost.attach(Robolectric.buildService(ZetaAccessibilityService::class.java).get())
    }

    @After fun tearDown() = OverlayHost.detach()

    private fun idle(ms: Long = 0) = shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(ms))

    private fun animate() = advanceUi(600)

    private fun capsuleWindows(): List<View> =
        WindowInspector.getGlobalWindowViews().filter {
            (it.layoutParams as? WindowManager.LayoutParams)?.title == "ZetaCapsule"
        }

    private fun warnings(part: String): List<String> =
        DiagLog.entries()
            .filter { it.level == DiagLevel.Warn && part in it.message }
            .map { it.message }

    private fun callPhone() {
        runtime.platform.phoneHost.onLocalBridgeCall(CLIENT, started = true)
        runtime.platform.phoneHost.onLocalBridgeCall(CLIENT, started = false)
        idle()
        animate()
        assertSame("刚调用过：胶囊该显示它", client, runtime.platform.alerts.overlayFocus)
        assertEquals("胶囊窗口挂上", 1, capsuleWindows().size)
    }

    private fun stopClient() {
        client.stop()
        assertNull("停止后焦点没了", runtime.platform.alerts.overlayFocus)
        idle()
    }

    @Test
    fun windowGoesAwayEvenIfTheExitAnimationNeverReports() {
        val before = warnings(FALLBACK).size
        callPhone()
        stopClient()
        idle(900)
        assertEquals("先等退场动画", 1, capsuleWindows().size)
        idle(200)
        assertEquals("动画没有回报也收掉窗口", emptyList<View>(), capsuleWindows())
        val logged = warnings(FALLBACK).drop(before)
        assertEquals("记一条，复现时据此分清是窗口层还是状态层", 1, logged.size)
        assertTrue(logged.single(), "materializing=false" in logged.single())
    }

    @Test
    fun focusComingBackCancelsThePendingRemoval() {
        val before = warnings(FALLBACK).size
        callPhone()
        stopClient()
        idle(500)
        callPhone()
        idle(700)
        assertEquals("又有焦点了：窗口留着", 1, capsuleWindows().size)
        assertEquals("上一次的时限作废", before, warnings(FALLBACK).size)
        stopClient()
        idle(900)
        assertEquals("时限从这一次算起", 1, capsuleWindows().size)
        idle(200)
        assertEquals(emptyList<View>(), capsuleWindows())
    }

    @Test
    fun finishedExitAnimationRemovesTheWindowBeforeTheFallback() {
        val before = warnings(FALLBACK).size
        callPhone()
        stopClient()
        animate()
        assertEquals("退场动画放完就收掉，不等时限", emptyList<View>(), capsuleWindows())
        idle(1_100)
        assertEquals("动画报过了：时限不再响", before, warnings(FALLBACK).size)
    }

    @Test
    fun failedWindowRemovalIsLogged() {
        val before = warnings(REMOVE_FAILED).size
        callPhone()
        app.getSystemService(WindowManager::class.java)
            .removeViewImmediate(capsuleWindows().single())
        OverlayHost.detach()
        val logged = warnings(REMOVE_FAILED).drop(before)
        assertEquals("系统里移不掉要留下记录", 1, logged.size)
        assertTrue(logged.single(), "ZetaCapsule" in logged.single())
    }

    private companion object {
        const val CLIENT = "workstation"
        const val FALLBACK = "退场动画没有回报"
        const val REMOVE_FAILED = "移除悬浮窗口"
    }
}
