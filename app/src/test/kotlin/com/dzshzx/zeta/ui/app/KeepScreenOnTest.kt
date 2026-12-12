package com.dzshzx.zeta.ui.app

import android.view.WindowManager
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class KeepScreenOnTest : ComposeUiTest() {
    private fun hasKeepScreenOn(): Boolean =
        (compose.activity.window.attributes.flags and
            WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON) != 0

    @Test
    fun keepsScreenOnOnlyWhenCurrentConversationIsBusy() {
        val runtime = Fixtures.readyRuntime(compose.activity.application)
        runtime.settings.keepScreenOn = true
        compose.setContent { KeepScreenOnWhileRunning(compose.activity, runtime.settings) }
        compose.waitForIdle()
        assertFalse("初始静止页不常亮", hasKeepScreenOn())

        val parkedRemote =
            Conversation(
                store = runtime.conversations,
                cwd = "/home/user/work",
                sessionId = "s-remote",
                title = "远程长对话",
                backend = "r-1",
            )
        compose.runOnUiThread {
            runtime.conversations.park(parkedRemote)
            parkedRemote.core { it.copy(busy = true) }
        }
        compose.waitForIdle()
        assertFalse("后台远程对话在忙不应让当前静止页常亮", hasKeepScreenOn())

        compose.runOnUiThread { runtime.conversations.openConversation("s-remote") }
        compose.waitForIdle()
        assertTrue("当前正在看的对话在忙时应保持屏幕常亮", hasKeepScreenOn())

        compose.runOnUiThread { runtime.conversations.startNew() }
        compose.waitForIdle()
        assertFalse("切走忙对话后当前静止页应清除常亮", hasKeepScreenOn())

        compose.runOnUiThread { runtime.conversations.current.core { it.copy(busy = true) } }
        compose.waitForIdle()
        assertTrue(hasKeepScreenOn())

        compose.runOnUiThread { runtime.settings.keepScreenOn = false }
        compose.waitForIdle()
        assertFalse("关闭开关后应清除常亮", hasKeepScreenOn())
    }
}
