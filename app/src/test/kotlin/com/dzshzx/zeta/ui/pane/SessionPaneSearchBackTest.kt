package com.dzshzx.zeta.ui.pane

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

class SessionPaneSearchBackTest : ComposeUiTest(motionScale = 1f) {
    private val sessions =
        listOf(
            SessionSummary(
                id = "s1",
                file = "/home/u/.codex/sessions/2026/12/05/s1.jsonl",
                cwd = "/w",
                title = "编译报错排查",
                preview = "",
                updated = 1_700_000_000_000L,
                backend = "local",
            ),
        )

    @Test
    fun backClearsSearchBeforeDismissingPane() {
        val runtime = Fixtures.readyRuntime(app)
        var dismissed = 0
        compose.mainClock.autoAdvance = true
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                ProvideAppModules(runtime) {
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
                        onOpenSettings = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        compose.onNode(hasSetTextAction()).performTextInput("排查")
        compose.waitForIdle()
        compose.onNodeWithText("排查").assertExists()

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(0, dismissed)
        compose.onNodeWithText("排查").assertDoesNotExist()

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(1, dismissed)
    }

    @Test
    fun searchBackDoesNotStealWhenOverlayPageOpenOrHidden() {
        val runtime = Fixtures.readyRuntime(app)
        var revealed by mutableStateOf(true)
        var closing by mutableStateOf(false)
        var backEnabled by mutableStateOf(true)
        var outerBack = 0
        compose.mainClock.autoAdvance = true
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                ProvideAppModules(runtime) {
                    BackHandler(enabled = true) { outerBack += 1 }
                    SessionPane(
                        width = 320.dp,
                        sessions = sessions,
                        currentSessionId = null,
                        revealed = revealed,
                        closing = closing,
                        backHandlerEnabled = backEnabled,
                        statusOf = { null },
                        onNewChat = {},
                        onOpen = {},
                        onDelete = {},
                        onRename = { _, _ -> },
                        onOpenSettings = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).performTextInput("关键字")
        compose.waitForIdle()

        backEnabled = false
        compose.waitForIdle()
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(1, outerBack)
        compose.onNodeWithText("关键字").assertExists()

        backEnabled = true
        closing = true
        compose.waitForIdle()
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals("侧栏关闭动画期搜索返回处理器不应抢占返回键", 2, outerBack)
        compose.onNodeWithText("关键字").assertExists()

        closing = false
        revealed = false
        compose.waitForIdle()
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(3, outerBack)
    }

    @Test
    fun selectionBackRespectsBackHandlerEnabled() {
        val runtime = Fixtures.readyRuntime(app)
        val twoSessions =
            sessions +
                SessionSummary(
                    id = "s3",
                    file = "/home/u/.codex/sessions/2026/12/05/s3.jsonl",
                    cwd = "/w",
                    title = "第二条会话",
                    preview = "",
                    updated = 1_699_500_000_000L,
                    backend = "local",
                )
        var backEnabled by mutableStateOf(true)
        var closing by mutableStateOf(false)
        var outerBack = 0
        compose.mainClock.autoAdvance = true
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                ProvideAppModules(runtime) {
                    BackHandler(enabled = true) { outerBack += 1 }
                    Scaffold {
                        SessionPane(
                            width = 320.dp,
                            sessions = twoSessions,
                            currentSessionId = null,
                            revealed = true,
                            closing = closing,
                            backHandlerEnabled = backEnabled,
                            statusOf = { null },
                            onNewChat = {},
                            onOpen = {},
                            onDelete = {},
                            onRename = { _, _ -> },
                            onOpenSettings = {},
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        compose.onNodeWithText("编译报错排查").performTouchInput { longClick() }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.sidebarSelect()).performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.sidebarExitSelection()).assertExists()

        backEnabled = false
        compose.waitForIdle()
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(1, outerBack)
        compose.onNodeWithContentDescription(Strings.sidebarExitSelection()).assertExists()

        backEnabled = true
        closing = true
        compose.waitForIdle()
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals("侧栏关闭动画期多选返回处理器不应抢占返回键", 2, outerBack)
        compose.onNodeWithContentDescription(Strings.sidebarExitSelection()).assertExists()

        closing = false
        compose.waitForIdle()
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(2, outerBack)
        compose.onNodeWithContentDescription(Strings.sidebarExitSelection()).assertDoesNotExist()
    }

    private val sessionsWithArchived =
        sessions +
            SessionSummary(
                id = "s2",
                file = "/home/u/.codex/sessions/2026/12/05/s2.jsonl",
                cwd = "/w",
                title = "已归档会话",
                preview = "",
                updated = 1_699_000_000_000L,
                backend = "local",
                archived = true,
            )

    private fun setSessionPaneContent(items: List<SessionSummary>) {
        val runtime = Fixtures.readyRuntime(app)
        compose.mainClock.autoAdvance = true
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                ProvideAppModules(runtime) {
                    SessionPane(
                        width = 320.dp,
                        sessions = items,
                        currentSessionId = null,
                        revealed = true,
                        backHandlerEnabled = true,
                        statusOf = { null },
                        onNewChat = {},
                        onOpen = {},
                        onDelete = {},
                        onRename = { _, _ -> },
                        onOpenSettings = {},
                    )
                }
            }
        }
        compose.waitForIdle()
    }

    @Test
    fun expandingSearchHidesTrailingActionsAndWidensField() {
        setSessionPaneContent(sessionsWithArchived)

        val settingsDesc = Strings.sidebarSettings()
        val cancelDesc = Strings.commonCancel()
        compose.onNodeWithContentDescription(settingsDesc).assertExists()
        val collapsedWidth =
            compose.onNode(hasSetTextAction()).fetchSemanticsNode().boundsInRoot.width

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

        compose.onNodeWithContentDescription(cancelDesc).performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription(settingsDesc).assertExists()
        compose.onNodeWithText("排查").assertDoesNotExist()
    }
}
