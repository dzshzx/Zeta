package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.LocalHub
import com.dzshzx.zeta.ui.components.miuix.GlassSearchInputField
import com.dzshzx.zeta.ui.pane.SessionPane
import kotlin.math.abs
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

/** 侧栏搜索态按返回键的顺序与边界：展开且无上层页面时先清搜索再关侧栏；侧栏收起或上层有页时不偷吃返回键。 */
class SessionPaneSearchBackTest : ShotTest(motionScale = 1f) {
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
    fun selectionAndReorderBackRespectBackHandlerEnabled() {
        val hub = Fixtures.readyHub(app)
        hub.sessionList.setSort(SessionSort.Manual)
        val twoSessions =
            sessions +
                SessionSummary(
                    id = "s3",
                    file = "/home/u/.claude/projects/-w/s3.jsonl",
                    cwd = "/w",
                    title = "第二条会话",
                    preview = "",
                    updated = 1_699_500_000_000L,
                    backend = "local",
                    today = true,
                )
        var backEnabled by mutableStateOf(true)
        var outerBack = 0
        compose.mainClock.autoAdvance = true
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                CompositionLocalProvider(LocalHub provides hub) {
                    BackHandler(enabled = true) { outerBack += 1 }
                    Scaffold {
                        SessionPane(
                            width = 320.dp,
                            sessions = twoSessions,
                            currentSessionId = null,
                            revealed = true,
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
        }
        compose.waitForIdle()

        // 进入调序态后，上层有覆盖页（backHandlerEnabled = false）时不拦截返回
        compose.onNodeWithContentDescription(Strings.sidebarReorder()).performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.commonDone()).assertExists()

        backEnabled = false
        compose.waitForIdle()
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(1, outerBack)
        compose.onNodeWithContentDescription(Strings.commonDone()).assertExists()

        // 恢复 backHandlerEnabled = true 后，返回键正常退出调序态
        backEnabled = true
        compose.waitForIdle()
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(1, outerBack)
        compose.onNodeWithContentDescription(Strings.sidebarReorder()).assertExists()

        // 进入多选态后，backHandlerEnabled = false 时不拦截返回
        compose.onNodeWithText("编译报错排查").performTouchInput { longClick() }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.sidebarSelect()).performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.sidebarExitSelection()).assertExists()

        backEnabled = false
        compose.waitForIdle()
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(2, outerBack)
        compose.onNodeWithContentDescription(Strings.sidebarExitSelection()).assertExists()
    }

    private val sessionsWithArchived =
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

    private fun setSessionPaneContent(items: List<SessionSummary>) {
        val hub = Fixtures.readyHub(app)
        compose.mainClock.autoAdvance = true
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                CompositionLocalProvider(LocalHub provides hub) {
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
                        onArchive = { _, _ -> },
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

    @Test
    fun collapsingSearchTransitionsSmoothlyWithoutOverShrinkOrHeightJump() {
        setSessionPaneContent(sessionsWithArchived)

        val collapsedBounds = compose.onNode(hasSetTextAction()).fetchSemanticsNode().boundsInRoot
        compose.onNode(hasSetTextAction()).performTextInput("排查")
        compose.waitForIdle()

        val expandedBounds = compose.onNode(hasSetTextAction()).fetchSemanticsNode().boundsInRoot
        assertTrue(
            "展开态宽度(${expandedBounds.width})应大于收起态(${collapsedBounds.width})",
            expandedBounds.width > collapsedBounds.width,
        )
        assertTrue(
            "展开态高度(${expandedBounds.height})应与收起态(${collapsedBounds.height})一致",
            abs(expandedBounds.height - collapsedBounds.height) <= 1f,
        )

        // 逐帧推进收起过渡：搜索框宽度单调收敛到稳态、绝不比稳态更窄，且高度恒定不因占位字折行跳高
        compose.mainClock.autoAdvance = false
        compose.onNodeWithContentDescription(Strings.commonCancel()).performClick()
        var prevWidth = expandedBounds.width
        var sawIntermediateWidth = false
        repeat(20) { step ->
            compose.mainClock.advanceTimeBy(16L)
            val bounds = compose.onNode(hasSetTextAction()).fetchSemanticsNode().boundsInRoot
            assertTrue(
                "第 $step 帧搜索框被过度挤窄：${bounds.width} < 稳态 ${collapsedBounds.width}",
                bounds.width >= collapsedBounds.width - 1f,
            )
            assertTrue(
                "第 $step 帧搜索框出现回弹变宽：${bounds.width} > 上一帧 $prevWidth",
                bounds.width <= prevWidth + 1f,
            )
            assertTrue(
                "第 $step 帧搜索框高度跳变：${bounds.height} vs 基准 ${collapsedBounds.height}",
                abs(bounds.height - collapsedBounds.height) <= 1f,
            )
            if (
                bounds.width > collapsedBounds.width + 1f &&
                    bounds.width < expandedBounds.width - 1f
            ) {
                sawIntermediateWidth = true
            }
            prevWidth = bounds.width
        }
        assertTrue("收起动画应实际经过中间宽度帧而非直接跳到终态", sawIntermediateWidth)

        compose.mainClock.autoAdvance = true
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.sidebarSettings()).assertExists()
        compose.onNodeWithContentDescription(Strings.commonCancel()).assertDoesNotExist()
    }

    @Test
    fun searchPlaceholderStaysSingleLineWithLongLabelAndLargeFont() {
        val labels = listOf("Search", "Search conversations", "搜索", "搜索对话记录与历史内容")
        compose.mainClock.autoAdvance = true
        compose.setContent {
            val baseDensity = LocalDensity.current
            CompositionLocalProvider(
                LocalDensity provides Density(baseDensity.density, fontScale = 1.5f),
            ) {
                ZetaTheme(darkTheme = false, windowBackdrop = false) {
                    Column(Modifier.width(150.dp)) {
                        labels.forEach { label ->
                            GlassSearchInputField(
                                query = "",
                                onQueryChange = {},
                                expanded = false,
                                onExpandedChange = {},
                                label = label,
                                glass = false,
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        val shortEn = compose.onNodeWithText("Search").fetchSemanticsNode().boundsInRoot
        val longEn =
            compose.onNodeWithText("Search conversations").fetchSemanticsNode().boundsInRoot
        assertTrue(
            "长英文占位文字高度(${longEn.height})应与单行基准(${shortEn.height})一致，不能折行撑高",
            abs(longEn.height - shortEn.height) <= 1f,
        )

        val shortZh = compose.onNodeWithText("搜索").fetchSemanticsNode().boundsInRoot
        val longZh = compose.onNodeWithText("搜索对话记录与历史内容").fetchSemanticsNode().boundsInRoot
        assertTrue(
            "长中文占位文字高度(${longZh.height})应与单行基准(${shortZh.height})一致，不能折行撑高",
            abs(longZh.height - shortZh.height) <= 1f,
        )

        // 无障碍提示同步在输入框节点上，独立的占位文字节点对读屏隐藏
        val placeholderNode = compose.onNodeWithText("Search conversations").fetchSemanticsNode()
        assertTrue(
            "独立占位节点应对读屏隐藏",
            SemanticsProperties.HideFromAccessibility in placeholderNode.config,
        )
        compose.onNodeWithContentDescription("Search conversations").assertExists()
    }
}
