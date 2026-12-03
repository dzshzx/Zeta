package com.dzshzx.zeta.devicetest

import android.os.SystemClock
import com.dzshzx.zeta.devicetest.kit.BridgeClient
import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.TestTimer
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
 * 外部客户端经外部入口（core/BridgeFocus.kt）在主屏上用手机工具时，顶部胶囊和主屏边缘流光的窗口（ZetaCapsule、ZetaEdgeGlow）真的挂出来，
 * 调用结束、停留过后都收起。悬浮窗挂在无障碍服务上，原生 Android 就能代表。停留时长调短到 [LINGER_MS]（正式版 30 秒）。 流光只在主屏动手时亮由
 * EdgeGlowFocusTest 管，停留多久由 BridgeFocusTest 管。
 */
@ColdStart
class BridgeCapsuleTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun capsuleAndGlowShowWhileCallingAndHideAfterLinger() {
        BridgeClient.install()
        shortenTimers(TestTimer.BridgeLinger to LINGER_MS)
        Zeta.coldStart()

        // 在主屏上滑一下聊天区的空白处
        val swipe =
            BridgeClient.talk(
                "workstation",
                BridgeClient.call(2, "screen", "display" to "main"),
                BridgeClient.call(
                    3,
                    "swipe",
                    "x1" to 360,
                    "y1" to 900,
                    "x2" to 360,
                    "y2" to 1000,
                    "duration_ms" to 300,
                ),
            )
        assertTrue("在主屏上滑动没成功：$swipe", swipe.ok(3))
        // 滑动这次调用的停留到这时为止：之后还挂着的窗口才是下面这次等待撑着的
        val swipeLingerEnds = SystemClock.uptimeMillis() + LINGER_MS + 500

        // 再让主屏上等一阵：等待期间两个窗口都在
        val wait =
            BridgeClient.start(
                "workstation",
                BridgeClient.call(4, "wait", "duration_ms" to WAIT_MS),
            )
        waitUntil("外部入口答了这次连接的 initialize", 10_000) { wait.answered() }
        var seen: ZetaWindows? = null
        val both =
            within("主屏上动手时胶囊和边缘流光的窗口都挂出来", WAIT_MS - 1_000L) {
                ZetaWindows.now().also { seen = it }.overlays.containsAll(OVERLAYS) &&
                    SystemClock.uptimeMillis() >= swipeLingerEnds
            }
        val stillWaiting = wait.running
        val waited = wait.await()
        assertTrue("主屏上动手时的窗口：$seen，应有胶囊和边缘流光", both)
        assertTrue("主屏上的等待结束前没看到两个窗口（滑动那次的停留过后）", stillWaiting)
        assertTrue("主屏上的等待没做完：$waited", waited.ok(4))

        // 最后一个调用结束：停留过后两个窗口都收起
        val gone =
            within("调用结束、停留过后胶囊和边缘流光都收起", LINGER_MS + 10_000L) {
                ZetaWindows.now().also { seen = it }.overlays.intersect(OVERLAYS).isEmpty()
            }
        assertTrue("调用结束 ${LINGER_MS / 1000 + 10} 秒后还有：$seen", gone)
    }

    private companion object {
        /** 外部入口的胶囊在最后一个调用结束后停留多久（调短后）。 */
        const val LINGER_MS = 2_000

        /** 主屏上等多久：在这期间查两个窗口。 */
        const val WAIT_MS = 6_000

        val OVERLAYS = setOf("ZetaCapsule", "ZetaEdgeGlow")
    }
}
