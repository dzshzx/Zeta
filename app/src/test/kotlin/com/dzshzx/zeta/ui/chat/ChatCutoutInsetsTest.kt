package com.dzshzx.zeta.ui.chat

import android.view.View
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.unit.dp
import androidx.core.graphics.Insets
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.serialization.json.put
import org.junit.Assert.assertTrue
import org.junit.Test

/** 聊天页在横屏存在屏幕挖孔（displayCutout）时，顶栏、消息列表和输入栏均避开水平挖孔区域；竖屏无挖孔时布局不变。 */
class ChatCutoutInsetsTest : ShotTest() {
    private fun dispatchCutout(leftPx: Int, rightPx: Int) {
        compose.runOnUiThread {
            val content = compose.activity.findViewById<View>(android.R.id.content)
            val insets =
                WindowInsetsCompat.Builder()
                    .setInsets(
                        WindowInsetsCompat.Type.displayCutout(),
                        Insets.of(leftPx, 0, rightPx, 0),
                    )
                    .build()
            ViewCompat.dispatchApplyWindowInsets(content, insets)
        }
        compose.waitForIdle()
    }

    @Test
    fun topBarListAndInputRespectHorizontalDisplayCutout() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val conv = runtime.bridge.convIdOf(conversation)!!
        transport.pushChat(conv, full = true) {
            put("title", "挖孔测试对话")
            put(
                "items",
                fullItemsChange(
                    """[{"kind":"user","id":"u1","text":"横屏安全区消息"},""" +
                        """{"kind":"answer","id":"a1","text":"这是回答内容，用来验证消息列表也避开了左侧屏幕挖孔。"}]""",
                ),
            )
        }
        awaitCore { conversation.items.size == 2 }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        // 竖屏无挖孔时先记录输入栏左侧附件按钮、顶栏按钮和回答消息的位置
        val attachPortrait =
            compose.onNodeWithContentDescription(Strings.composerAttach()).getBoundsInRoot()
        val panePortrait =
            compose.onNodeWithContentDescription(Strings.chatHistory()).getBoundsInRoot()
        val answerPortrait = compose.onNodeWithText("这是回答内容", substring = true).getBoundsInRoot()

        // 注入左侧 48dp 的横屏屏幕挖孔
        val cutout = 48.dp
        val cutoutPx = with(compose.density) { cutout.roundToPx() }
        dispatchCutout(leftPx = cutoutPx, rightPx = 0)

        val attachLandscape =
            compose.onNodeWithContentDescription(Strings.composerAttach()).getBoundsInRoot()
        val paneLandscape =
            compose.onNodeWithContentDescription(Strings.chatHistory()).getBoundsInRoot()
        val titleLandscape = compose.onNodeWithText("挖孔测试对话").getBoundsInRoot()
        val answerLandscape = compose.onNodeWithText("这是回答内容", substring = true).getBoundsInRoot()

        assertTrue(
            "输入栏应避开左侧挖孔：${attachLandscape.left} >= ${attachPortrait.left + cutout - 1.dp}",
            attachLandscape.left >= attachPortrait.left + cutout - 1.dp,
        )
        assertTrue(
            "顶栏左侧按钮应避开左侧挖孔：${paneLandscape.left} >= ${panePortrait.left + cutout - 1.dp}",
            paneLandscape.left >= panePortrait.left + cutout - 1.dp,
        )
        assertTrue(
            "顶栏标题应避开左侧挖孔与按钮：${titleLandscape.left} >= $cutout",
            titleLandscape.left >= cutout,
        )
        assertTrue(
            "消息列表应避开左侧挖孔：${answerLandscape.left} >= ${answerPortrait.left + cutout - 1.dp}",
            answerLandscape.left >= answerPortrait.left + cutout - 1.dp,
        )
    }
}
