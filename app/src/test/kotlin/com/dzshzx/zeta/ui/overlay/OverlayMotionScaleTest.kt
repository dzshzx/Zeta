package com.dzshzx.zeta.ui.overlay

import android.os.Looper
import android.view.View
import android.view.WindowManager
import android.view.inspector.WindowInspector
import androidx.compose.runtime.snapshots.Snapshot
import com.dzshzx.zeta.core.BridgeFocus
import com.dzshzx.zeta.core.PhoneHost
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.components.platformMotionScaleOverride
import java.time.Duration
import kotlinx.serialization.json.JsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.robolectric.Robolectric
import org.robolectric.Shadows.shadowOf

class OverlayMotionScaleTest : ComposeUiTest(motionScale = 1f) {
    private lateinit var runtime: ZetaRuntime
    private lateinit var client: BridgeFocus
    private lateinit var service: ZetaAccessibilityService

    @Before
    fun setUp() {
        compose.mainClock.autoAdvance = false
        runtime = Fixtures.readyRuntime(app)
        runtime.platform.phoneHost.openLocalBridged(CLIENT) { false }
        client = runtime.platform.bridgeFoci.single { it.key == PhoneHost.localBridgeKey(CLIENT) }
        SnapshotNotifier.ensureStarted()
        service = Robolectric.buildService(ZetaAccessibilityService::class.java).get()
    }

    @After
    fun tearDown() {
        platformMotionScaleOverride = null
        OverlayHost.detach()
        EdgeGlowHost.detach()
    }

    private fun idle(ms: Long = 0) = shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(ms))

    private fun capsuleWindows(): List<View> =
        WindowInspector.getGlobalWindowViews().filter {
            (it.layoutParams as? WindowManager.LayoutParams)?.title == "ZetaCapsule"
        }

    private fun glowWindows(): List<View> =
        WindowInspector.getGlobalWindowViews().filter {
            (it.layoutParams as? WindowManager.LayoutParams)?.title == "ZetaEdgeGlow"
        }

    private fun params() = capsuleWindows().single().layoutParams as WindowManager.LayoutParams

    @Test
    fun windowSpringSnapsAtZeroScaleAndExtendsUnderFiveXScale() {
        OverlayHost.attach(service)
        runtime.platform.phoneHost.onLocalBridgeCall(CLIENT, started = true)
        runtime.platform.phoneHost.onLocalBridgeCall(CLIENT, started = false)
        idle()
        advanceUi(600)
        assertEquals(1, capsuleWindows().size)

        // 0x：WindowSpring 应直接落到目标位置并迅速收敛窗口，不卡死在中间态
        platformMotionScaleOverride = { 0f }
        val homeWidth = params().width
        OverlayHost.controls.moveTo(CapsuleSpot.docked(1f, 0.35f))
        idle(32)
        advanceUi(300)
        val dockedY = params().y
        assertTrue(
            "0x 动画缩放下胶囊应直接到位并收紧为 SideMini：${params().width} vs $homeWidth",
            params().width < homeWidth / 2,
        )
        assertTrue("0x 动画缩放下目标位置应在屏幕右半边", params().x > 0)

        // 回到 Home，切到 5x 慢放：仅推进主线程时钟 520ms（1x 时弹簧已结束），5x 时仍在中途未过早截断缩窗
        OverlayHost.controls.moveTo(CapsuleSpot.Home)
        idle(32)
        advanceUi(300)
        val homeY = params().y
        assertEquals(0, params().x)

        platformMotionScaleOverride = { 5f }
        OverlayHost.controls.moveTo(CapsuleSpot.docked(1f, 0.35f))
        idle(520)
        assertEquals(
            "5x 慢放 520ms 时 WindowSpring 尚未走完，不应提前截断缩窗",
            homeWidth,
            params().width,
        )
        assertTrue(
            "5x 慢放 520ms 时应处于起止点之间：homeY=$homeY nowY=${params().y} dockedY=$dockedY",
            params().y in (homeY + 1) until dockedY,
        )

        idle(2_400)
        advanceUi(400)
        assertTrue(
            "5x 慢放走完缩放后时长后应正常到位收紧：${params().width}",
            params().width < homeWidth / 2,
        )
        assertTrue(params().x > 0)

        platformMotionScaleOverride = { 0f }
        OverlayHost.controls.moveTo(CapsuleSpot.Home)
        idle(32)
        advanceUi(300)
    }

    @Test
    fun edgeGlowFadeRemovalHonorsZeroAndFiveXMotionScale() {
        EdgeGlowHost.attach(service)

        fun showGlow() {
            runtime.platform.phoneHost.onLocalBridgeCall(CLIENT, started = true)
            client.phone.reportCall(null, "tap", JsonObject(emptyMap()))
            runtime.platform.phoneHost.onLocalBridgeCall(CLIENT, started = false)
            Snapshot.sendApplyNotifications()
            idle(16)
            advanceUi(50)
            assertEquals(1, glowWindows().size)
            assertTrue(EdgeGlowHost.showing)
        }

        // 0x：焦点消失后无需干等 460ms，应立即移除光带窗口
        platformMotionScaleOverride = { 0f }
        showGlow()
        client.stop()
        Snapshot.sendApplyNotifications()
        idle(16)
        assertEquals("0x 动画缩放下 EdgeGlow 窗口应立即移除", emptyList<View>(), glowWindows())
        assertFalse(EdgeGlowHost.showing)

        // 5x：重新建立焦点后再停止，500ms 时窗口仍需保留供淡出动画完成，超过 5x 淡出窗口后移除
        runtime.platform.phoneHost.openLocalBridged(CLIENT) { false }
        client = runtime.platform.bridgeFoci.single { it.key == PhoneHost.localBridgeKey(CLIENT) }
        platformMotionScaleOverride = { 5f }
        showGlow()
        client.stop()
        Snapshot.sendApplyNotifications()
        idle(500)
        assertEquals("5x 慢放下 500ms 不应提前移除 EdgeGlow 窗口", 1, glowWindows().size)
        idle(2_200)
        assertEquals("5x 慢放淡出结束后应移除 EdgeGlow 窗口", emptyList<View>(), glowWindows())
        assertFalse(EdgeGlowHost.showing)
    }

    private companion object {
        const val CLIENT = "workstation"
    }
}
