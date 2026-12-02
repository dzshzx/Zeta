package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.test.onAllNodesWithText
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 聊天页上等用户回应的请求什么时候弹。借截图测试的 Robolectric 环境，不出图；请求的样子见 ChatScreenPartsShots。 */
class PromptSheetTest : ShotTest() {
    /** 侧栏开着时等用户回应的请求先不弹（聊天页被推开，对话框在侧栏上没有底），收起侧栏就弹出来。 */
    @Test
    fun promptWaitsForThePaneToClose() {
        val hub = Fixtures.readyHub(app)
        hub.showChat(
            "列文件",
            listOf(UserItem("u1", "列一下文件"), AnswerItem("a1", "我来看看。", streaming = false)),
        )
        hub.current.core {
            it.copy(
                prompts =
                    listOf(
                        PermissionRequest(
                            "r3",
                            "Bash",
                            buildJsonObject { put("command", "ls") },
                            look = ToolLook("terminal", "ls"),
                        ),
                    ),
            )
        }
        val paneOpen = mutableStateOf(true)
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ChatScreen(
                    hub = hub,
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                    paneOpen = paneOpen.value,
                )
            }
        }
        fun shown() =
            compose.onAllNodesWithText(Strings.composerDeny()).fetchSemanticsNodes().isNotEmpty()
        assertFalse("侧栏开着时不弹", shown())
        paneOpen.value = false
        compose.waitForIdle()
        assertTrue("收起侧栏后弹出来", shown())
    }
}
