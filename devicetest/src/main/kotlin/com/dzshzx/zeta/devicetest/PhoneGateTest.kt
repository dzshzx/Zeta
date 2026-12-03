package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.Nodes
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.ToolResults
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 后台屏幕的睡与醒（虚拟屏真的关掉、再打开）。假 Claude 在一个对话里跑两轮：
 * 1. 在后台屏幕上开系统设置，测试读到结果后放标记，Claude Code 进程随即意外退出：对话把后台屏幕留着、让它睡下（胶囊上显示「休眠中」）；
 * 2. 新进程接着会话再调 screen：后台屏幕被唤醒，结果里提一句「刚从休眠中唤醒」。
 *
 * 唤醒与那一句的判断、暂停与接管的闸门由单元测试覆盖（AgentDisplayWakeTest、ControlGateTest）。 假 Claude 不写会话记录，没有要删的测试会话。
 */
class PhoneGateTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun backgroundScreenSleepsWhenProcessExitsAndWakesOnNextUse() {
        try {
            sleepsAndWakes()
        } finally {
            // 收掉后台屏幕上开的设置
            Device.run("am force-stop $SETTINGS")
        }
    }

    private fun sleepsAndWakes() {
        FakeClaude.play(
            turn(
                "假 Claude · 后台屏幕睡下",
                Step.text("我在后台屏幕上打开系统设置。"),
                Step.phone("open_app", "app" to SETTINGS, "display" to "background"),
                // 测试读到工具结果再放标记，进程才退出：不和进程退出抢
                Step.wait("seen"),
                Step.exit(1),
            ),
            turn("假 Claude · 后台屏幕醒来", Step.phone("screen"), Step.text("后台屏幕醒了。")),
        )
        // 设置只留后台屏幕上这一个：下面按它的状态看后台屏幕是不是真的睡下、醒来
        Device.sh("am force-stop $SETTINGS")
        // 不要求冷启动：测试版没在跑时打开它，开着时拉到前台
        Zeta.launch()
        // 进程换了以后同一个对话的托管日志会重写：按调用号记下每次读到的工具结果
        val results = ToolResults()

        Zeta.send("gate-sleep")
        val opened = results.await(1, 30_000)
        assertFalse("open_app 出错：$opened", opened.error)
        FakeClaude.mark("seen")
        waitUntil("进程退出后后台屏幕睡下（胶囊上显示「休眠中」）", 30_000) {
            Nodes.matching("休眠中").isNotEmpty()
        }
        // 系统那边：虚拟屏摘下画面后变成 OFF，上面的应用像熄屏一样停到 STOPPED，任务和页面都留着
        waitUntil("后台屏幕睡下后，上面的设置停下（STOPPED）", 10_000) { settingsState() == "STOPPED" }

        Zeta.send("gate-wake")
        val woke = results.await(2, 30_000)
        assertTrue(
            "后台屏幕没有睡下再唤醒（接着会话后的 screen 结果里没有「刚从休眠中唤醒」）：$woke",
            !woke.error && woke.text.contains("刚从休眠中唤醒"),
        )
        waitUntil("唤醒后后台屏幕上的设置回到 RESUMED", 5_000) {
            settingsState() == "RESUMED"
        }
    }

    /** 系统设置那个 Activity 的状态（RESUMED、STOPPED 等）；没有时为 null。 */
    private fun settingsState(): String? =
        Device.sh(
                "dumpsys activity activities | grep -A40 'Hist.*$SETTINGS/' | grep -m1 -oE ' state=[A-Z_]+' || true",
            )
            .trim()
            .removePrefix("state=")
            .ifEmpty { null }

    private companion object {
        const val SETTINGS = "com.android.settings"
    }
}
