package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeAgy
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.Nodes
import com.dzshzx.zeta.devicetest.kit.SETTINGS_APP
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.WindowFrame
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaPrefs
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test

/**
 * 调手机工具以后顶部胶囊的窗口真的挂出来、按前后台智能退避并能挪开（悬浮窗挂在无障碍服务上，原生 Android 就能代表）：假 AGY 经 Zeta 真调一次手机工具在后台屏幕上开系统设置，
 * Zeta 前台查看同会话且存在活跃后台虚拟屏时胶囊应自动退避至右侧 SideMini（零压顶栏且外缘贴物理屏边）；压到后台后应自动回位顶部正中 Home； 推到右边收成贴边的耳标，按 U6=A
 * 轻点耳标先弹出带后台实时画面的侧边画中画挂件，再次点按后展开，在画面上划是操作后台屏幕、窗口不跟着走，
 * 划过就算接管，收起后探出成侧边的画中画挂件，再拖回顶部正中。剧本等标记，测试做完再放。胶囊显示着这个对话时那条通知撤掉、不上岛由 ConversationNoticeTest
 * 管，超级岛上不重复出现要在手机上看。
 */
class CapsuleLiveTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    @ColdStart
    fun capsuleAppearsDocksAndComesBack() {
        FakeAgy.play(
            turn(
                "假 AGY · 胶囊",
                Step.phone("open_app", "app" to SETTINGS_APP, "display" to "background"),
                Step.text("设置开在后台屏幕上了。"),
                Step.wait("capsule"),
                Step.text("好了。"),
            ),
        )
        // 停靠的位置记在设置里，上次没跑完会留着
        ZetaPrefs.set("capsuleSpot" to "")
        Zeta.coldStart()
        Zeta.send("capsule-live")
        val width = Device.ui.displayWidth
        // PR-15 B-4：Zeta 前台查看同会话且存在活跃后台虚拟屏时，胶囊自动退避至右侧 SideMini（零压顶栏且贴物理右缘）
        val retreated =
            settled("Zeta 前台有后台虚拟屏时胶囊窗口（ZetaCapsule）自动退避至右侧 SideMini", 30_000) {
                it.centerX > width * 3 / 4 && it.right == width
            }
        waitUntil("设置开在后台屏幕上", 20_000) {
            Zeta.displaysWith("com.android.settings/").any { it != 0 }
        }

        // 离开 Zeta 前台后，非持久化前台退避应平滑自动回到顶部正中 Home（且窗口高度从 SideMini PiP 收回折叠胶囊高度）
        Zeta.background()
        val home =
            settled("离开 Zeta 前台后胶囊自动回到顶部正中 Home", 15_000) {
                it.centerX == width / 2 &&
                    it.width > retreated.width &&
                    it.height < retreated.height
            }

        Device.ui.swipe(home.centerX, home.centerY, width - 1, Device.ui.displayHeight / 3, 60)
        val docked =
            settled("推到右边后收成贴边的耳标", 10_000) {
                it.width < home.width / 2 && it.right == width
            }

        Device.ui.click(docked.centerX, docked.centerY)
        val sideMini =
            settled("轻点贴边耳标后先弹出侧边画中画挂件", 10_000) {
                it.width in docked.width + 1 until home.width &&
                    it.centerX > width * 3 / 4 &&
                    it.right == width
            }
        waitUntil(
            "侧边画中画挂件渲染出后台实时画面（非转圈占位）",
            10_000,
            seen = { Nodes.on().joinToString() },
        ) {
            Nodes.matching("后台实时预览|Live background preview").isNotEmpty()
        }

        Device.ui.click(sideMini.centerX, sideMini.centerY)
        val open = settled("再次点按侧边挂件后展开完整面板", 10_000) { it.width > home.width }
        val canvas = open.top + open.height * 2 / 5
        Device.ui.swipe(open.centerX, canvas, open.centerX - width / 4, canvas, 30)
        assertEquals("在画面上划是操作后台屏幕，窗口不该跟着走", open, settled("划过画面后窗口还在", 10_000) { true })

        Device.ui.click(width / 8, Device.ui.displayHeight * 19 / 20)
        val mini =
            settled("点空白处收起后探出成侧边挂件", 10_000) {
                it.width in docked.width + 1 until open.width && it.centerX > width * 3 / 4
            }

        Device.ui.swipe(mini.centerX, mini.centerY, home.centerX, home.top + 48, 60)
        assertEquals(
            "拖回顶部正中后归位",
            home,
            settled("从侧边拖出来", 10_000) {
                it.centerX == width / 2 && it.top == home.top && it.width == home.width
            },
        )
        Zeta.launch()
        FakeAgy.mark("capsule")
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
