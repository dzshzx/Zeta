package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.hasText
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.ReportedComposerModelMenu
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.ConversationHubBridge
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 中枢晚于空白新对话起来时顶栏的模型菜单：中枢起来之前新对话没开成，菜单里没有中枢下发的模型（Sonnet）；中枢起来、新的空白对话开成、 推来它的模型菜单以后，不重新进聊天页，菜单里就有
 * Sonnet。原先由设备脚本 blank-chat-hub-late.sh 在模拟器上点菜单核对； 换上新对话这一步见 BlankChatHubLateScreenTest。借截图测试的
 * Robolectric 环境，不出图。
 */
class BlankChatModelMenuTest : ShotTest() {
    /** 中枢起来（[up]）之前开空白新对话都回「没开成」；起来以后开成，像中枢那样推来这个对话的模型菜单。 */
    private class HubLateBridge : ConversationHubBridge by FakeCore() {
        @Volatile var up = false

        override fun startNew(
            conversation: Conversation,
            backend: String,
            cwd: String,
            harness: String,
            onFailed: () -> Unit,
        ) {
            if (!up) onFailed()
            else conversation.core { it.copy(composerModel = ReportedComposerModelMenu) }
        }
    }

    /** 点开顶栏的模型胶囊，看菜单里有没有 Sonnet，再收起菜单。 */
    private fun menuListsSonnet(): Boolean {
        compose.tapNode(compose.onNode(hasText("Claude · ", substring = true) and IsPlaced))
        val listed =
            compose
                .onAllNodes(hasText("Sonnet", substring = true) and IsPlaced)
                .fetchSemanticsNodes()
                .isNotEmpty()
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        return listed
    }

    @Test
    fun sonnetAppearsOnceTheHubIsUp() {
        val hub = Fixtures.readyHub(app)
        val bridge = HubLateBridge()
        compose.runOnUiThread { hub.attachConversationBridge(bridge) }
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ChatScreen(
                    hub = hub,
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
        compose.waitForIdle()
        assertFalse("中枢没起来：菜单里没有中枢下发的模型", menuListsSonnet())

        bridge.up = true
        compose.runOnUiThread {
            hub.applyHubDevices(HubDevicesPatch(full = true, remoteHosts = emptyList()))
        }
        compose.waitForIdle()
        assertTrue("中枢起来、新对话开成：菜单里有 Sonnet", menuListsSonnet())
    }
}
