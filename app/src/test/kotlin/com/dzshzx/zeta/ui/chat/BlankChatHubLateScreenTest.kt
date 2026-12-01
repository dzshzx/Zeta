package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.hub.ConversationHubBridge
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import java.util.concurrent.CopyOnWriteArrayList
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotSame
import org.junit.Test

/**
 * 中枢晚于空白新对话起来：聊天页开新对话时中枢还没起来，`new` 没开成；中枢起来后推来第一份设备快照，[ConversationHub] 换上一个新的空白对话，
 * 聊天页接着去开它，不用重新进聊天页、设备可用状态也不用变。借截图测试的 Robolectric 环境，不出图。
 */
class BlankChatHubLateScreenTest : ShotTest() {
    /** 中枢起来（[up]）之前，每次开空白新对话都回「没开成」。 */
    private class HubLateBridge : ConversationHubBridge by FakeCore() {
        val opened = CopyOnWriteArrayList<Conversation>()
        @Volatile var up = false

        override fun startNew(
            conversation: Conversation,
            backend: String,
            cwd: String,
            harness: String,
            onFailed: () -> Unit,
        ) {
            opened += conversation
            if (!up) onFailed()
        }
    }

    private fun show(hub: ConversationHub) = compose.setContent {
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

    @Test
    fun blankChatOpensAfterHubComesUp() {
        val hub = Fixtures.readyHub(app)
        val bridge = HubLateBridge()
        compose.runOnUiThread { hub.attachConversationBridge(bridge) }
        show(hub)
        compose.waitForIdle()
        val first = hub.current
        assertEquals("聊天页去开了一次空白新对话", listOf(first), bridge.opened.toList())

        bridge.up = true
        compose.runOnUiThread {
            hub.applyHubDevices(HubDevicesPatch(full = true, remoteHosts = emptyList()))
        }
        compose.waitForIdle()
        val next = hub.current
        assertNotSame("中枢的第一份设备快照换上新的空白对话", first, next)
        assertEquals("中枢起来后新的空白对话接着去开", listOf(first, next), bridge.opened.toList())
    }
}
