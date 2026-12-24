package com.dzshzx.zeta.devicetest

import android.os.SystemClock
import com.dzshzx.zeta.core.TestTimer
import com.dzshzx.zeta.devicetest.kit.BridgeClient
import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.SETTINGS_APP
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.ZetaWindows
import com.dzshzx.zeta.devicetest.kit.shortenTimers
import com.dzshzx.zeta.devicetest.kit.waitUntil
import com.dzshzx.zeta.devicetest.kit.within
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 外部客户端经外部入口（core/BridgeFocus.kt）用手机工具时：
 * - 在主屏上操作不得挂出任何主屏悬浮干扰窗（无 ZetaCapsule / ZetaEdgeGlow / ZetaGestureIndicator）；
 * - 在后台虚拟屏上操作时主屏挂出胶囊（ZetaCapsule），且无边缘流光，调用结束、停留过后收起。停留时长调短到 [LINGER_MS]（正式版 30 秒）。
 */
@ColdStart
class BridgeCapsuleTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun mainScreenShowsNoOverlayAndBackgroundShowsCapsuleUntilLingerEnds() {
        BridgeClient.install()
        shortenTimers(TestTimer.BridgeLinger to LINGER_MS)
        Zeta.coldStart()

        // 1. 主屏操作：严禁出现任何悬浮胶囊、边缘流光或手势波纹（覆盖手势执行中与等待期）
        val mainScreen =
            BridgeClient.talk("workstation", BridgeClient.call(2, "screen", "display" to "main"))
        assertTrue("主屏看屏没成功：$mainScreen", mainScreen.ok(2))
        val mainSwipe =
            BridgeClient.start(
                "workstation",
                BridgeClient.call(
                    3,
                    "swipe",
                    "x1" to 360,
                    "y1" to 900,
                    "x2" to 360,
                    "y2" to 1000,
                    "coordinate_space" to "screen",
                    "duration_ms" to 1_500,
                ),
            )
        var mainSeen: ZetaWindows? = null
        val mainSwipeQuiet: Boolean
        var swipeReply: BridgeClient.Replies? = null
        try {
            waitUntil("主屏 swipe 已连上", 10_000) { mainSwipe.answered() }
            mainSwipeQuiet =
                !within("检查主屏手势执行期间是否出现任何干扰浮窗", 1_200) {
                    ZetaWindows.now()
                        .also { mainSeen = it }
                        .overlays
                        .intersect(ZetaWindows.MAIN_NOISE_OVERLAYS)
                        .isNotEmpty()
                }
            swipeReply = mainSwipe.await()
        } finally {
            if (swipeReply == null) {
                try {
                    mainSwipe.await()
                } catch (_: Throwable) {}
            }
        }
        assertTrue("主屏手势执行期间不得出现任何干扰浮窗：$mainSeen", mainSwipeQuiet)
        assertTrue("在主屏上滑动没成功：$swipeReply", swipeReply.ok(3))

        val mainWait =
            BridgeClient.start(
                "workstation",
                BridgeClient.call(4, "wait", "duration_ms" to 1_500),
            )
        val mainQuiet: Boolean
        var mainWaited: BridgeClient.Replies? = null
        try {
            waitUntil("主屏 wait 已连上", 10_000) { mainWait.answered() }
            mainQuiet =
                !within("检查主屏等待期间是否出现任何干扰浮窗", 1_000) {
                    ZetaWindows.now()
                        .also { mainSeen = it }
                        .overlays
                        .intersect(ZetaWindows.MAIN_NOISE_OVERLAYS)
                        .isNotEmpty()
                }
            mainWaited = mainWait.await()
        } finally {
            if (mainWaited == null) {
                try {
                    mainWait.await()
                } catch (_: Throwable) {}
            }
        }
        assertTrue("主屏操作期间不得出现任何干扰浮窗：$mainSeen", mainQuiet)
        assertTrue("主屏上的等待没做完：$mainWaited", mainWaited.ok(4))

        // 2. 后台虚拟屏操作：主屏应挂出胶囊（且全程无边缘流光或手势波纹），停留结束后收起
        val bgOpen =
            BridgeClient.talk(
                "workstation",
                BridgeClient.call(
                    5,
                    "open_app",
                    "app" to SETTINGS_APP,
                    "display" to "background",
                ),
            )
        assertTrue("后台屏打开设置没成功：$bgOpen", bgOpen.ok(5))
        val bgLingerEnds = SystemClock.uptimeMillis() + LINGER_MS + 500

        val bgWait =
            BridgeClient.start(
                "workstation",
                BridgeClient.call(6, "wait", "duration_ms" to WAIT_MS),
            )
        var seen: ZetaWindows? = null
        val observedOverlays = LinkedHashSet<String>()
        val shown: Boolean
        val stillWaiting: Boolean
        var waited: BridgeClient.Replies? = null
        try {
            waitUntil("后台屏 wait 已连上", 10_000) { bgWait.answered() }
            shown =
                within("后台屏操作时主屏挂出胶囊", WAIT_MS - 1_000L) {
                    val now = ZetaWindows.now().also { seen = it }
                    observedOverlays += now.overlays
                    SystemClock.uptimeMillis() >= bgLingerEnds &&
                        now.overlays.contains("ZetaCapsule")
                }
            stillWaiting = bgWait.running
            waited = bgWait.await()
        } finally {
            if (waited == null) {
                try {
                    bgWait.await()
                } catch (_: Throwable) {}
            }
        }
        assertTrue("后台屏操作时的窗口：$seen，应有胶囊", shown)
        assertTrue(
            "后台屏操作期间不得出现边缘流光或手势波纹：$observedOverlays",
            observedOverlays.intersect(ZetaWindows.FORBIDDEN_OVERLAYS).isEmpty(),
        )
        assertTrue("后台屏等待结束前没看到胶囊（前一次停留过后）", stillWaiting)
        assertTrue("后台屏等待没做完：$waited", waited.ok(6))

        val gone =
            within("调用结束、停留过后胶囊收起", LINGER_MS + 10_000L) {
                ZetaWindows.now()
                    .also { seen = it }
                    .overlays
                    .intersect(ZetaWindows.MAIN_NOISE_OVERLAYS)
                    .isEmpty()
            }
        assertTrue("调用结束 ${LINGER_MS / 1000 + 10} 秒后还有：$seen", gone)
    }

    private companion object {
        const val LINGER_MS = 2_000

        const val WAIT_MS = 6_000
    }
}
