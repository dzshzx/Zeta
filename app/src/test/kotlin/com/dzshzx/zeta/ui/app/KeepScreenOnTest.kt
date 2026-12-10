package com.dzshzx.zeta.ui.app

import android.view.WindowManager
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * [KeepScreenOnWhileRunning] 仅在当前正看着的对话（`conversations.current`）在回答且开关打开时加
 * `FLAG_KEEP_SCREEN_ON`；切到后台的对话即使在忙也不阻止当前静止页熄屏。
 */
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

        // 后台停放的远程对话在忙：当前静止页不得常亮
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

        // 切到该远程对话成为当前对话 -> 保持屏幕常亮
        compose.runOnUiThread { runtime.conversations.openConversation("s-remote") }
        compose.waitForIdle()
        assertTrue("当前正在看的对话在忙时应保持屏幕常亮", hasKeepScreenOn())

        // 切到新的空白对话（原忙对话退回后台）-> 清除常亮
        compose.runOnUiThread { runtime.conversations.startNew() }
        compose.waitForIdle()
        assertFalse("切走忙对话后当前静止页应清除常亮", hasKeepScreenOn())

        // 当前对话开始回答 -> 常亮；关闭设置开关 -> 清除常亮
        compose.runOnUiThread { runtime.conversations.current.core { it.copy(busy = true) } }
        compose.waitForIdle()
        assertTrue(hasKeepScreenOn())

        compose.runOnUiThread { runtime.settings.keepScreenOn = false }
        compose.waitForIdle()
        assertFalse("关闭开关后应清除常亮", hasKeepScreenOn())
    }
}
