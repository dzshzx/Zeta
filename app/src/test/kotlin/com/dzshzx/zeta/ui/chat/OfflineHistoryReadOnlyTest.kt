package com.dzshzx.zeta.ui.chat

import android.content.ClipboardManager
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.updateRemoteHosts
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertEquals
import org.junit.Test

class OfflineHistoryReadOnlyTest : ComposeUiTest() {
    @Test
    fun disconnectedHostKeepsLoadedHistoryReadableWithReconnectStripAndDisabledSend() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat(
            "离线只读测试",
            listOf(
                UserItem("u1", "列出改动要点"),
                AnswerItem("a1", "已完成 **核心优化** 与 [报告](https://example.com)", streaming = false),
            ),
        )
        // 模拟远程主机断连（connected = false）
        runtime.deviceSettings.updateRemoteHosts(
            listOf(Fixtures.workstation.copy(connected = false)),
        )

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(onOpenPane = {}, onOpenSettings = {})
                }
            }
        }
        compose.waitForIdle()

        // 已载入历史消息仍完整可见，未被整屏断连占位页替换
        compose.onNodeWithText("列出改动要点").assertIsDisplayed()
        compose.onNodeWithText("核心优化", substring = true).assertIsDisplayed()
        compose.onAllNodesWithText(Strings.chatConnect()).assertCountEquals(0)

        // 顶栏常驻重连条与离线只读提示同时可见，且发送按钮禁用
        compose.onNodeWithText(Strings.chatReconnect()).assertIsDisplayed()
        compose.onNodeWithText(Strings.chatOfflineReadOnlyHint()).assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.composerSend()).assertIsNotEnabled()
    }

    @Test
    fun disconnectedBlankChatStillShowsDisconnectedMessage() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.deviceSettings.updateRemoteHosts(
            listOf(Fixtures.workstation.copy(connected = false)),
        )

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(onOpenPane = {}, onOpenSettings = {})
                }
            }
        }
        compose.waitForIdle()

        compose
            .onNodeWithText(Strings.chatDisconnectedTitle(Fixtures.workstation.name))
            .assertIsDisplayed()
        compose.onNodeWithText(Strings.chatConnect()).assertIsDisplayed()
    }

    @Test
    fun answerMoreMenuCopiesPlainTextAndOpensSelectTextSheet() {
        val runtime = Fixtures.readyRuntime(app)
        val rawMarkdown = "## 结论\n\n这是 **重要** 的 [文档](https://example.com)"
        runtime.showChat(
            "双复制测试",
            listOf(
                UserItem("u1", "总结一下"),
                AnswerItem("a1", rawMarkdown, streaming = false),
            ),
        )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(onOpenPane = {}, onOpenSettings = {})
                }
            }
        }
        compose.waitForIdle()

        val clipboard = app.getSystemService(ClipboardManager::class.java)

        // 点消息操作栏的「复制与选字选项」菜单 -> 复制纯文本
        compose.onNodeWithContentDescription(Strings.chatCopyOptions()).performClick()
        advanceUi(300)
        compose.onNodeWithText(Strings.chatCopyPlainText()).performClick()
        advanceUi(200)
        assertEquals("结论\n\n这是 重要 的 文档", clipboard.primaryClip?.getItemAt(0)?.text?.toString())

        // 再次点开 -> 打开自由选字面板，默认显示纯文本，可切回 Markdown 并复制全部
        compose.onNodeWithContentDescription(Strings.chatCopyOptions()).performClick()
        advanceUi(300)
        compose.onNodeWithText(Strings.chatSelectText()).performClick()
        advanceUi(300)
        compose.onNodeWithText("结论\n\n这是 重要 的 文档").assertIsDisplayed()

        compose.onNodeWithText(Strings.chatSelectTextModeMarkdown()).performClick()
        advanceUi(200)
        compose.onNodeWithText(rawMarkdown).assertIsDisplayed()

        compose.onNodeWithText(Strings.chatCopyAll()).performClick()
        advanceUi(200)
        assertEquals(rawMarkdown, clipboard.primaryClip?.getItemAt(0)?.text?.toString())
    }
}
