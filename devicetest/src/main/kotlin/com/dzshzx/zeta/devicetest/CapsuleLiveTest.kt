package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.SETTINGS_APP
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Rule
import org.junit.Test

/**
 * 调手机工具以后顶部胶囊的窗口真的挂出来（悬浮窗挂在无障碍服务上，原生 Android 就能代表）：假 Claude 经 Zeta 真调一次手机工具在后台屏幕上 开系统设置，主屏上应出现标题
 * ZetaCapsule 的窗口；剧本随后等标记，测试看到胶囊再放。胶囊显示着这个对话时那条通知撤掉、不上岛由 ConversationNoticeTest 管，超级岛上不重复出现要在手机上看。
 */
class CapsuleLiveTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun capsuleWindowAppearsAfterPhoneTool() {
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
        waitUntil("调过手机工具后胶囊窗口（ZetaCapsule）挂出来", 30_000) { Zeta.hasWindow("ZetaCapsule") }
        FakeClaude.mark("capsule")
        FakeLog().awaitResult(1, 20_000)
    }
}
