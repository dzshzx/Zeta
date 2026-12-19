package com.dzshzx.zeta.devicetest

import androidx.test.uiautomator.By
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.Keyboard
import com.dzshzx.zeta.devicetest.kit.RemoteHost
import com.dzshzx.zeta.devicetest.kit.SETTINGS_APP
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaPrefs
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.focusedWindow
import com.dzshzx.zeta.devicetest.kit.tap
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Rule
import org.junit.Test

/**
 * 数字助理的系统接线：ASSIST 在主屏上打开浮窗（预填问题），点发送后假 Claude 答的那句显示在面板上。 清单注册、设置里单独定的模型传进对话、面板流式出字和停止键、 「在 Zeta
 * 中继续」由 AssistantEntryTest 管；默认助理和长按电源键在手机上手动核对（docs/assistant.md「用户手动设置步骤」）。
 */
class AssistantTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun assistOpensPanelAndShowsReply() {
        // 改设置会停掉测试版：唤起时进程刚起来、设备清单还没同步，发出去的问题要等得到它
        ZetaPrefs.set("assistantBackend" to RemoteHost.DEFAULT_ID)
        FakeClaude.play(turn("假 Claude · 数字助理", Step.text("assistant-ok", chunk = 4, delay = 20)))
        openAssistant(query = "hello")
        waitUntil("问题预填进浮窗的输入框", 10_000) {
            Device.ui.hasObject(By.pkg(Zeta.PKG).text("hello"))
        }
        // 键盘还在顶起输入栏时按位置点会点空；键盘还没收完时返回键先归输入法
        waitUntil("输入法弹出来", 10_000) { Keyboard.visible() }
        var top: Int? = null
        waitUntil("输入栏被键盘顶稳", 10_000) {
            val now = sendKeyTop()
            (now != null && now == top).also { top = now }
        }
        waitFor("浮窗的发送键", 10_000) { Device.ui.findObject(By.pkg(Zeta.PKG).desc("发送")) }.tap("浮窗的发送")
        waitUntil("面板上显示假 Claude 的回答 assistant-ok", 20_000) {
            Device.ui.hasObject(By.pkg(Zeta.PKG).textContains("assistant-ok"))
        }
        waitUntil("发出去以后键盘收起", 10_000) { !Keyboard.visible() }
        backFromPanel()
        waitUntil("按返回键后浮窗收起", 10_000) { Zeta.resumedActivity() != PANEL }
    }

    private fun sendKeyTop(): Int? =
        Device.ui.findObject(By.pkg(Zeta.PKG).desc("发送"))?.visibleBounds?.top

    companion object {
        const val PANEL = "${Zeta.PKG}/com.dzshzx.zeta.assistant.AssistantActivity"

        /**
         * 像系统那样以 ACTION_ASSIST 在主屏上打开数字助理的浮窗（NEW_TASK | MULTIPLE_TASK |
         * EXCLUDE_FROM_RECENTS，不进最近任务）， [query] 不为 null 时带着它预填进输入框；等浮窗到前台才返回。
         */
        fun openAssistant(query: String? = null) {
            val extra = query?.let { " --es query ${Device.q(it)}" }.orEmpty()
            Device.sh(
                "am start --display 0 -f 0x18800000 -a android.intent.action.ASSIST -n $PANEL " +
                    "--es android.intent.extra.ASSIST_PACKAGE $SETTINGS_APP$extra >/dev/null",
            )
            waitUntil("数字助理的浮窗到前台", 10_000) { Zeta.resumedActivity() == PANEL }
        }

        /** 在浮窗上按返回键。浮窗到了前台不等于返回键会发给它：窗口画出来拿到输入焦点之前，按键落在原先有焦点的窗口上，所以先等焦点。 */
        fun backFromPanel() {
            waitUntil("浮窗拿到输入焦点", 10_000) { Zeta.focusedWindow() == PANEL }
            Device.sh("input keyevent KEYCODE_BACK")
        }
    }
}
