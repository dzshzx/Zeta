package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.core.TestTimer
import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.RemoteHost
import com.dzshzx.zeta.devicetest.kit.SETTINGS_APP
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.ToolResults
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.shortenTimers
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.json.JSONObject
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 后台屏幕的睡、醒与收掉（虚拟屏真的关掉、再打开、销毁）。假 Claude 先在后台屏幕上开系统设置，测试读到结果后放标记，Claude Code
 * 进程随即意外退出：对话把后台屏幕留着、让它睡下，上面应用的音频焦点还回去。接下来：
 * - 新进程接着会话再调 screen：后台屏幕被唤醒，结果里提一句「刚从休眠中唤醒」，音频焦点重新禁掉；
 * - 或者人离开这个对话不再回来：没有对话拿着的后台屏幕到点（[TestTimer.AgentDisplayUnheld]，正式版 30 分钟）收掉，设置随它关闭。
 *
 * 唤醒与那一句的判断、暂停与接管的闸门、哪些屏算没人用由单元测试覆盖（AgentDisplayWakeTest、ControlGateTest、PhoneHostReclaimTest）。 假
 * Claude 不写会话记录，没有要删的测试会话。
 */
class PhoneGateTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun backgroundScreenSleepsWhenProcessExitsAndWakesOnNextUse() = closingSettings {
        FakeClaude.play(
            OPEN_THEN_EXIT,
            turn("假 Claude · 后台屏幕醒来", Step.phone("screen"), Step.text("后台屏幕醒了。")),
        )
        Zeta.launch()
        val results = ToolResults()
        openOnScreenThatFallsAsleep(results)
        waitUntil("后台屏幕睡下后设置的音频焦点还回去", 10_000, seen = ::audioFocus) {
            !audioFocusIgnored()
        }

        Zeta.send("gate-wake")
        val woke = results.await(2, 30_000)
        assertTrue(
            "后台屏幕没有睡下再唤醒（接着会话后的 screen 结果里没有「刚从休眠中唤醒」）：$woke",
            !woke.error && woke.text.contains("刚从休眠中唤醒"),
        )
        assertTrue("后台屏幕醒来后设置的音频焦点没有重新禁掉：${audioFocus()}", audioFocusIgnored())
        waitUntil("唤醒后后台屏幕上的设置回到 RESUMED", 5_000) {
            Zeta.activityState("$SETTINGS/") == "RESUMED"
        }
    }

    @Test
    @ColdStart
    fun backgroundScreenNobodyHoldsIsReclaimedWithItsApps() = closingSettings {
        shortenTimers(TestTimer.AgentDisplayUnheld to 5_000)
        FakeClaude.play(OPEN_THEN_EXIT)
        Zeta.coldStart()
        RemoteHost.authorizeZetaKey()
        val screen = openOnScreenThatFallsAsleep(ToolResults())
        assertTrue("对话还开着，后台屏幕 $screen 就没了：屏 ${displays()}", screen in displays())

        Zeta.newChat()
        waitUntil("离开对话后没人用的后台屏幕 $screen 收掉", 20_000, seen = { "屏 ${displays()}" }) {
            screen !in displays()
        }
        waitUntil(
            "设置随后台屏幕关闭，没有跑到别的屏上",
            5_000,
            seen = { "设置在屏 ${Zeta.displaysWith("$SETTINGS/")}" },
        ) {
            Zeta.displaysWith("$SETTINGS/").isEmpty()
        }
    }

    /** 让假 Claude 在后台屏幕上打开设置再退出，等到后台屏幕睡下，返回它的屏号。 */
    private fun openOnScreenThatFallsAsleep(results: ToolResults): Int {
        Zeta.send("gate-sleep")
        val opened = results.await(1, 30_000)
        assertFalse("open_app 出错：$opened", opened.error)
        val on = Zeta.displaysWith("$SETTINGS/")
        assertTrue("设置没有只开在后台屏幕上：开在屏 $on", on.size == 1 && 0 !in on)
        assertTrue("设置在后台屏幕上，音频焦点没有禁掉：${audioFocus()}", audioFocusIgnored())
        FakeClaude.mark("seen")
        // 虚拟屏摘下画面后变成 OFF，上面的应用像熄屏一样停到 STOPPED，任务和页面都留着
        waitUntil("进程退出后后台屏幕睡下，上面的设置停下（STOPPED）", 30_000) {
            Zeta.activityState("$SETTINGS/") == "STOPPED"
        }
        return on.single()
    }

    private fun closingSettings(test: () -> Unit) {
        Device.sh("am force-stop $SETTINGS")
        try {
            test()
        } finally {
            Device.run("am force-stop $SETTINGS")
        }
    }

    private fun audioFocus(): String =
        Device.sh("cmd appops get --user 0 $SETTINGS TAKE_AUDIO_FOCUS").trim()

    private fun audioFocusIgnored(): Boolean = "TAKE_AUDIO_FOCUS: ignore" in audioFocus()

    /** 系统里现有的屏号。 */
    private fun displays(): Set<Int> =
        DISPLAY.findAll(Device.sh("dumpsys activity activities"))
            .map { it.groupValues[1].toInt() }
            .toSet()

    private companion object {
        const val SETTINGS = SETTINGS_APP
        val DISPLAY = Regex("""^\s*Display #(\d+)""", RegexOption.MULTILINE)
        val OPEN_THEN_EXIT: JSONObject =
            turn(
                "假 Claude · 后台屏幕睡下",
                Step.text("我在后台屏幕上打开系统设置。"),
                Step.phone("open_app", "app" to SETTINGS, "display" to "background"),
                Step.wait("seen"),
                Step.exit(1),
            )
    }
}
