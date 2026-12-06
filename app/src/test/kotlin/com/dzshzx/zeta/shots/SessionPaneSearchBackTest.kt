package com.dzshzx.zeta.shots

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.LocalHub
import com.dzshzx.zeta.ui.pane.SessionPane
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 侧栏搜索态按返回键的顺序与边界：展开且无上层页面时先清搜索再关侧栏；侧栏收起或上层有页时不偷吃返回键。 */
class SessionPaneSearchBackTest : ShotTest() {
    private val sessions =
        listOf(
            SessionSummary(
                id = "s1",
                file = "/home/u/.claude/projects/-w/s1.jsonl",
                cwd = "/w",
                title = "编译报错排查",
                preview = "",
                updated = 1_700_000_000_000L,
                backend = "local",
                today = true,
            ),
        )

    @Test
    fun backClearsSearchBeforeDismissingPane() {
        val hub = Fixtures.readyHub(app)
        var dismissed = 0
        compose.mainClock.autoAdvance = true
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                CompositionLocalProvider(LocalHub provides hub) {
                    BackHandler(enabled = true) { dismissed += 1 }
                    SessionPane(
                        width = 320.dp,
                        sessions = sessions,
                        currentSessionId = null,
                        revealed = true,
                        backHandlerEnabled = true,
                        statusOf = { null },
                        onNewChat = {},
                        onOpen = {},
                        onDelete = {},
                        onRename = { _, _ -> },
                        onArchive = { _, _ -> },
                        onOpenSettings = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        compose.onNode(hasSetTextAction()).performTextInput("排查")
        compose.waitForIdle()
        compose.onNodeWithText("排查").assertExists()

        // 第一次返回：清空搜索，不触发外层关侧栏
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(0, dismissed)
        compose.onNodeWithText("排查").assertDoesNotExist()

        // 第二次返回：搜索已空，交给外层关侧栏
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(1, dismissed)
    }

    @Test
    fun searchBackDoesNotStealWhenOverlayPageOpenOrHidden() {
        val hub = Fixtures.readyHub(app)
        var revealed by mutableStateOf(true)
        var backEnabled by mutableStateOf(true)
        var outerBack = 0
        compose.mainClock.autoAdvance = true
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                CompositionLocalProvider(LocalHub provides hub) {
                    BackHandler(enabled = true) { outerBack += 1 }
                    SessionPane(
                        width = 320.dp,
                        sessions = sessions,
                        currentSessionId = null,
                        revealed = revealed,
                        backHandlerEnabled = backEnabled,
                        statusOf = { null },
                        onNewChat = {},
                        onOpen = {},
                        onDelete = {},
                        onRename = { _, _ -> },
                        onArchive = { _, _ -> },
                        onOpenSettings = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).performTextInput("关键字")
        compose.waitForIdle()

        // 上层有覆盖页（backHandlerEnabled = false）：不清空搜索，由外层接管返回
        backEnabled = false
        compose.waitForIdle()
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(1, outerBack)
        compose.onNodeWithText("关键字").assertExists()

        // 侧栏隐藏（revealed = false）：同样不拦截返回
        backEnabled = true
        revealed = false
        compose.waitForIdle()
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(2, outerBack)
    }

    @Test
    fun expandingSearchHidesTrailingActionsAndWidensField() {
        val hub = Fixtures.readyHub(app)
        val withArchived =
            sessions +
                SessionSummary(
                    id = "s2",
                    file = "/home/u/.claude/projects/-w/s2.jsonl",
                    cwd = "/w",
                    title = "已归档会话",
                    preview = "",
                    updated = 1_699_000_000_000L,
                    backend = "local",
                    today = false,
                    archived = true,
                )
        compose.mainClock.autoAdvance = true
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                CompositionLocalProvider(LocalHub provides hub) {
                    SessionPane(
                        width = 320.dp,
                        sessions = withArchived,
                        currentSessionId = null,
                        revealed = true,
                        backHandlerEnabled = true,
                        statusOf = { null },
                        onNewChat = {},
                        onOpen = {},
                        onDelete = {},
                        onRename = { _, _ -> },
                        onArchive = { _, _ -> },
                        onOpenSettings = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        val settingsDesc = Strings.sidebarSettings()
        val cancelDesc = Strings.commonCancel()
        compose.onNodeWithContentDescription(settingsDesc).assertExists()
        val collapsedWidth =
            compose.onNode(hasSetTextAction()).fetchSemanticsNode().boundsInRoot.width

        // 展开搜索：右侧归档+设置胶囊收起，只留取消图标按钮，输入框应变宽而不是变窄
        compose.onNode(hasSetTextAction()).performTextInput("排查")
        compose.waitForIdle()

        compose.onNodeWithContentDescription(settingsDesc).assertDoesNotExist()
        compose.onNodeWithContentDescription(cancelDesc).assertExists()
        val expandedWidth =
            compose.onNode(hasSetTextAction()).fetchSemanticsNode().boundsInRoot.width
        assertTrue(
            "展开搜索后输入框宽度($expandedWidth)应大于常态($collapsedWidth)",
            expandedWidth > collapsedWidth,
        )

        // 点击取消图标按钮：退出搜索并恢复右侧设置按钮
        compose.onNodeWithContentDescription(cancelDesc).performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription(settingsDesc).assertExists()
        compose.onNodeWithText("排查").assertDoesNotExist()
    }
}
