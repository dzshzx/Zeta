package com.dzshzx.zeta.ui.overlay

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.BridgeFocus
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.shots.Fixtures
import java.time.Duration
import kotlinx.serialization.json.JsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 主屏边缘流光只在胶囊上的那个最近一次动手在主屏上时亮（[EdgeGlowHost.glowPhase]）：外部客户端经手机工具在主屏上点按时亮，在后台屏幕上点按、
 * 只看屏幕时不亮，暂停着照亮，收起后灭。原先由设备脚本 bridge-capsule.sh 看测试屏上有没有 ZetaEdgeGlow 窗口核对；窗口真的挂上、收起留在 devicetest 的
 * BridgeCapsuleTest 里。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class EdgeGlowFocusTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun idle(ms: Long = 0) = shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(ms))

    @After
    fun tearDown() {
        ZetaRuntime.ifCreated()?.host?.shutdown()
        ZetaRuntime.setForTest(null)
    }

    @Test
    fun glowsOnlyWhileActingOnTheMainScreen() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.platform.phoneHost.openBridged("workstation") { false }
        val client = runtime.platform.bridgeFoci.single { it.key == "workstation" }
        val phone = client.phone
        fun glow() = EdgeGlowHost.glowPhase(runtime.platform.alerts.overlayFocus)

        assertNull("没有胶囊：不亮", glow())
        runtime.platform.phoneHost.onBridgeCall("workstation", started = true)
        assertNull("还没动手：不亮", glow())

        phone.reportCall(null, "tap", JsonObject(emptyMap()))
        idle()
        assertEquals("在主屏上点按：亮", OverlayPhase.RUNNING, glow())

        phone.reportCall(null, "screen", JsonObject(emptyMap()))
        idle()
        assertEquals("只看屏幕不改：还是上一下动手的那块屏", OverlayPhase.RUNNING, glow())

        phone.onAgentDisplay = true
        phone.reportCall(null, "tap", JsonObject(emptyMap()))
        idle()
        assertNull("在后台屏幕上点按：不亮", glow())

        phone.onAgentDisplay = false
        phone.reportCall(null, "swipe", JsonObject(emptyMap()))
        idle()
        client.pause()
        assertEquals("暂停着：照亮", OverlayPhase.PAUSED, glow())
        client.resume()

        runtime.platform.phoneHost.onBridgeCall("workstation", started = false)
        idle(BridgeFocus.LINGER_MS + 1_000)
        assertNull("胶囊收起：灭", glow())
    }
}
