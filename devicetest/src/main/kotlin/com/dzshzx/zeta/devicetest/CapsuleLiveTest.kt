package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.SETTINGS_APP
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.WindowFrame
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test

/**
 * 调手机工具以后顶部胶囊的窗口真的挂出来、能挪开（悬浮窗挂在无障碍服务上，原生 Android 就能代表）：假 Claude 经 Zeta 真调一次手机工具在后台屏幕上开系统设置，主屏上应出现标题
 * ZetaCapsule 的窗口；推到右边停靠成小标记，点开后在画面上划是操作后台屏幕、窗口不跟着走，
 * 收起回到停靠处，再拖回顶部正中。剧本等标记，测试做完再放。胶囊显示着这个对话时那条通知撤掉、不上岛由 ConversationNoticeTest 管，超级岛上不重复出现要在手机上看。
 */
class CapsuleLiveTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun capsuleAppearsDocksAndComesBack() {
        FakeClaude.play(
            turn(
                "假 Claude · 胶囊",
                Step.phone("open_app", "app" to SETTINGS_APP, "display" to "background"),
                Step.text("设置开在后台屏幕上了。"),
                Step.wait("capsule"),
                Step.text("好了。"),
            ),
        )
        Zeta.send("capsule-live")
        val width = Device.ui.displayWidth
        val home = settled("调过手机工具后胶囊窗口（ZetaCapsule）挂在顶部正中", 30_000) { it.centerX == width / 2 }
        waitUntil("设置开在后台屏幕上", 20_000) {
            Zeta.displaysWith("com.android.settings/").any { it != 0 }
        }

        Device.ui.swipe(home.centerX, home.centerY, width - 1, Device.ui.displayHeight / 3, 60)
        val docked =
            settled("推到右边后停靠成小标记", 10_000) {
                it.width < home.width / 2 && it.right > width * 9 / 10
            }

        Device.ui.click(docked.centerX, docked.centerY)
        val open = settled("点开停靠的胶囊后展开", 10_000) { it.width > home.width }
        val canvas = open.top + open.height * 2 / 5
        Device.ui.swipe(open.centerX, canvas, open.centerX - width / 4, canvas, 30)
        assertEquals("在画面上划是操作后台屏幕，窗口不该跟着走", open, settled("划过画面后窗口还在", 10_000) { true })

        Device.ui.click(width / 8, Device.ui.displayHeight * 19 / 20)
        assertEquals("收起后回到停靠处", docked, settled("点空白处收起", 10_000) { it.width < home.width / 2 })

        Device.ui.swipe(docked.centerX, docked.centerY, home.centerX, home.centerY, 60)
        assertEquals("拖回顶部正中后归位", home, settled("从停靠处拖出来", 10_000) { it.width == home.width })
        FakeClaude.mark("capsule")
        FakeLog().awaitResult(1, 20_000)
    }

    /** 等胶囊的窗口满足 [condition]、并且连着两次量到的都一样（动画放完了）。 */
    private fun settled(
        what: String,
        timeoutMs: Long,
        condition: (WindowFrame) -> Boolean,
    ): WindowFrame {
        var last: WindowFrame? = null
        return waitFor(what, timeoutMs, seen = { "胶囊窗口 $last" }) {
            val now = WindowFrame.of("ZetaCapsule")
            val same = now == last
            last = now
            now?.takeIf { same && condition(it) }
        }
    }
}
