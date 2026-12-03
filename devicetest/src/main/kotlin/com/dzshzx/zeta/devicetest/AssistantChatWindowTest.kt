package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.AssistantTest.Companion.backFromPanel
import com.dzshzx.zeta.devicetest.AssistantTest.Companion.openAssistant
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.resumedActivity
import com.dzshzx.zeta.devicetest.kit.waitUntil
import com.dzshzx.zeta.devicetest.kit.within
import org.junit.Rule
import org.junit.Test

/**
 * 数字助理的浮窗盖在 Zeta 的聊天页上：ASSIST 在主屏上打开浮窗，按返回键关掉后回到 Zeta 的 MainActivity。 数字助理发话不换走中枢的聊天窗由
 * HubConversationBridgeTest 与 hub/mobile 的 TestBackgroundRPCsGoToTheirConvID 管， 面板流式出字、停止键由
 * AssistantEntryTest 管。
 */
class AssistantChatWindowTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun backFromPanelReturnsToChat() {
        val main = "${Zeta.PKG}/${Zeta.ACTIVITY}"
        Zeta.launch()
        waitUntil("开跑时聊天页在前台", 10_000) { Zeta.resumedActivity() == main }
        openAssistant()
        backFromPanel()
        var top: String? = null
        val back = within("关掉面板后回到聊天页", 10_000) { Zeta.resumedActivity().also { top = it } == main }
        if (!back) throw AssertionError("关掉面板后 10 秒没回到聊天页，前台：$top")
    }
}
