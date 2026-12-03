package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionReply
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
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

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

    /**
     * 工具确认的三种回答（对齐终端版）：点「允许」交 Allow；在框里写了理由，拒绝键换成「拒绝并告诉 Claude」，交的 Deny 带上理由； 不写理由直接「拒绝」交
     * Deny("")（同终端里按 Esc，核心据此停下这一轮）。答完一个弹下一个。
     */
    @Test
    fun toolSheetRepliesAllowDenyWithReasonAndDeny() {
        fun ask(id: String) =
            PermissionRequest(
                id,
                "Bash",
                buildJsonObject { put("command", "rm -rf build") },
                look = ToolLook("terminal", "rm -rf build"),
            )
        val replies = mutableListOf<Pair<String, PermissionReply>>()
        var prompt by mutableStateOf<PermissionRequest?>(ask("r1"))
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    PromptSheet(
                        prompt = prompt,
                        onReply = { request, reply -> replies += request.requestId to reply },
                        onElicit = { _, _, _, _ -> },
                    )
                }
            }
        }

        compose.tap(Strings.composerAllow())
        compose.runOnIdle { prompt = ask("r2") }
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).performTextInput("use ls")
        compose.tap(Strings.composerDenyAndTell(Harnesses.shortTitle(Harnesses.DEFAULT)))
        compose.runOnIdle { prompt = ask("r3") }
        compose.waitForIdle()
        compose.tap(Strings.composerDeny())

        compose.runOnIdle {
            assertEquals(
                listOf(
                    "r1" to PermissionReply.Allow,
                    "r2" to PermissionReply.Deny("use ls"),
                    "r3" to PermissionReply.Deny(""),
                ),
                replies,
            )
        }
    }
}
