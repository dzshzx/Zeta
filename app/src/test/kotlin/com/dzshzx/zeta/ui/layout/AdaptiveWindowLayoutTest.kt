package com.dzshzx.zeta.ui.layout

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import androidx.core.graphics.Insets
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.components.ConversationSidePaneScaffold
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.Config

class AdaptiveWindowLayoutTest : ComposeUiTest() {
    @Test
    @Config(qualifiers = "w960dp-h720dp-land-320dpi")
    fun tabletExpandedLayoutShowsPermanentCollapsibleDualPane() {
        var expanded by mutableStateOf(true)
        val tabletLayout =
            ZetaWindowLayout(
                widthDp = 960.dp,
                heightDp = 720.dp,
                widthClass = WidthClass.Expanded,
                heightClass = HeightClass.Medium,
            )
        compose.setContent {
            CompositionLocalProvider(LocalWindowLayout provides tabletLayout) {
                ZetaTheme {
                    ConversationSidePaneScaffold(
                        visible = expanded,
                        backHandlerEnabled = true,
                        onOpen = { expanded = true },
                        onDismiss = { expanded = false },
                        pane = { _, _, _, modifier ->
                            Box(modifier.testTag("permanent-pane")) {}
                        },
                    ) {
                        Box(Modifier.fillMaxSize().testTag("permanent-stage")) {}
                    }
                }
            }
        }
        compose.waitForIdle()

        val paneBounds = compose.onNodeWithTag("permanent-pane").getBoundsInRoot()
        val stageBounds = compose.onNodeWithTag("permanent-stage").getBoundsInRoot()
        assertTrue("常驻左栏应完整展开：width=${paneBounds.width}", paneBounds.width >= 298.dp)
        assertTrue(
            "双栏应左右并排无覆盖：paneRight=${paneBounds.right} stageLeft=${stageBounds.left}",
            paneBounds.right <= stageBounds.left + 2.dp,
        )
        assertTrue("右栏应占据剩余宽屏区域：width=${stageBounds.width}", stageBounds.width >= 600.dp)

        compose.runOnUiThread { expanded = false }
        advanceUi(500)
        compose.onAllNodesWithTag("permanent-pane").assertCountEquals(0)
        val expandedStageBounds = compose.onNodeWithTag("permanent-stage").getBoundsInRoot()
        assertTrue(
            "折叠左栏后右栏应铺满整屏：width=${expandedStageBounds.width}",
            expandedStageBounds.width >= 950.dp,
        )
    }

    @Test
    @Config(qualifiers = "w960dp-h720dp-land-320dpi")
    fun bookPostureSnapsPermanentPaneWidthToPhysicalHinge() {
        // 320dpi -> density = 2f -> hinge left 720px = 360dp
        val bookLayout =
            ZetaWindowLayout(
                widthDp = 960.dp,
                heightDp = 720.dp,
                widthClass = WidthClass.Expanded,
                heightClass = HeightClass.Medium,
                posture = FoldPosture.BookPosture(IntRect(720, 0, 740, 1440)),
            )
        compose.setContent {
            CompositionLocalProvider(LocalWindowLayout provides bookLayout) {
                ZetaTheme {
                    ConversationSidePaneScaffold(
                        visible = true,
                        backHandlerEnabled = true,
                        onOpen = {},
                        onDismiss = {},
                        pane = { _, _, _, modifier -> Box(modifier.testTag("book-pane")) {} },
                    ) {
                        Box(Modifier.fillMaxSize().testTag("book-stage")) {}
                    }
                }
            }
        }
        compose.waitForIdle()

        val paneBounds = compose.onNodeWithTag("book-pane").getBoundsInRoot()
        assertTrue(
            "BookPosture 左栏应贴齐物理铰链宽度 360dp：actual=${paneBounds.width}",
            paneBounds.width in 358.dp..362.dp,
        )
    }

    @Test
    @Config(qualifiers = "w817dp-h375dp-land-320dpi")
    fun landscapeCompactWithImeKeepsChatMessagesAndSendVisibleWithoutCollapse() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat(
            "横屏紧凑测试",
            listOf(
                UserItem("u1", "横屏弹起键盘测试消息"),
                AnswerItem("a1", "横屏下消息与发送按钮均应保持可见不坍塌", streaming = false),
            ),
        )
        val landscapeCompact =
            ZetaWindowLayout(
                widthDp = 817.dp,
                heightDp = 375.dp,
                widthClass = WidthClass.Medium,
                heightClass = HeightClass.Compact,
            )
        compose.setContent {
            CompositionLocalProvider(LocalWindowLayout provides landscapeCompact) {
                ProvideAppModules(runtime) {
                    ZetaTheme {
                        Box(Modifier.size(817.dp, 375.dp)) {
                            ChatScreen(onOpenPane = {}, onOpenSettings = {})
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        // 320dpi -> density=2f，320px = 160dp 模拟横屏 Gboard 高度
        dispatchWindowInsets(ime = Insets.of(0, 0, 0, 320))
        compose.waitForIdle()

        val sendBounds =
            compose.onNodeWithContentDescription(Strings.composerSend()).getBoundsInRoot()
        assertTrue(
            "横屏弹起键盘后发送键应完整停在键盘上方可视区内：$sendBounds",
            sendBounds.height >= 32.dp && sendBounds.bottom <= 216.dp,
        )
        compose.onNodeWithText("横屏下消息与发送按钮均应保持可见不坍塌").assertIsDisplayed()
    }
}
