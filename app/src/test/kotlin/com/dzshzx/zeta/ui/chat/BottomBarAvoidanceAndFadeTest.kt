package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.CrewSamples
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.PageTopBarBackgroundTag
import com.dzshzx.zeta.ui.components.miuix.computeBottomFadeGeometry
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class BottomBarAvoidanceAndFadeTest : ComposeUiTest() {
    private fun stubSlashTransport(commands: List<SlashCommand>): InMemoryHubTransport =
        InMemoryHubTransport().apply {
            onCall("composer.suggest") {
                buildJsonObject {
                    put("typing", true)
                    put("can_prepare", false)
                    put("trigger", "/")
                    put(
                        "commands",
                        buildJsonArray {
                            commands.forEach { cmd ->
                                add(
                                    buildJsonObject {
                                        put("name", cmd.name)
                                        put("description", cmd.description)
                                        put("argument_hint", cmd.argumentHint)
                                    },
                                )
                            }
                        },
                    )
                }
            }
        }

    private fun setCompactChat(runtime: ZetaRuntime, height: Dp) {
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Box(Modifier.size(width = 360.dp, height = height)) {
                        ChatScreen(
                            onOpenPane = {},
                            onOpenSettings = {},
                            onOpenInstall = {},
                            onOpenLogin = {},
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
    }

    @Test
    fun bottomFadeFollowsFloatingIslandAcrossImeAndEdgeCases() {
        val nav = 72f
        val span = 144f
        val islandHeight = 228f

        val closed =
            computeBottomFadeGeometry(
                totalHeight = islandHeight + nav,
                bottomInset = nav,
                navBottom = nav,
                fadeSpan = span,
            )
        assertEquals(islandHeight - span, closed.gradientTop, 0.01f)
        assertEquals(islandHeight + nav, closed.gradientBottom, 0.01f)

        // 键盘刚开始抬过导航栏（nav + 20px）与全开（900px）时，渐变带相对浮岛完全不变
        for (ime in listOf(nav + 20f, 900f)) {
            val open =
                computeBottomFadeGeometry(
                    totalHeight = islandHeight + ime,
                    bottomInset = ime,
                    navBottom = nav,
                    fadeSpan = span,
                )
            assertEquals(closed.gradientTop, open.gradientTop, 0.01f)
            assertEquals(closed.gradientBottom, open.gradientBottom, 0.01f)
        }

        // 无导航栏设备（nav = 0）时，渐变止于浮岛底缘
        val noNav =
            computeBottomFadeGeometry(
                totalHeight = islandHeight + 600f,
                bottomInset = 600f,
                navBottom = 0f,
                fadeSpan = span,
            )
        assertEquals(islandHeight - span, noNav.gradientTop, 0.01f)
        assertEquals(islandHeight, noNav.gradientBottom, 0.01f)

        // 极端小屏被压扁（bottomInset >= totalHeight）时，渐变归零、全块铺实底色
        val squished =
            computeBottomFadeGeometry(
                totalHeight = 200f,
                bottomInset = 240f,
                navBottom = nav,
                fadeSpan = span,
            )
        assertEquals(0f, squished.gradientTop, 0.01f)
        assertEquals(0f, squished.gradientBottom, 0.01f)

        // 侧栏模式（fadeSpan < 0）：键盘弹起后渐变仍锚定在底栏高度内，不被拉长到键盘底部
        val paneOpen =
            computeBottomFadeGeometry(
                totalHeight = 128f + 900f,
                bottomInset = 900f,
                navBottom = nav,
                fadeSpan = -1f,
            )
        assertEquals(0f, paneOpen.gradientTop, 0.01f)
        assertEquals(128f + nav, paneOpen.gradientBottom, 0.01f)
    }

    @Test
    fun slashSuggestionsAndStatusPillStayBelowTopBarWithoutCrushingSendButton() {
        val manyCommands =
            (1..12).map { i ->
                SlashCommand("cmd$i", "第 $i 条较长的斜杠命令说明，用于撑开列表高度", "<参数>")
            }
        val todos =
            TodoList(
                listOf(
                    TodoEntry("0", "第一阶段", "正在执行第一阶段", TodoStatus.InProgress),
                    TodoEntry("1", "第二阶段", "第二阶段", TodoStatus.Pending),
                ),
            )
        val runtime = Fixtures.readyRuntime(app, transport = stubSlashTransport(manyCommands))
        runtime.showChat("紧凑视口", emptyList())
        runtime.conversations.current.core {
            it.copy(commands = manyCommands, todos = todos, busy = true)
        }

        setCompactChat(runtime, height = 420.dp)
        compose.onNode(hasSetTextAction()).performTextInput("第一行\n第二行\n第三行\n第四行\n第五行 /")
        awaitNodes(hasText("/cmd1", substring = true))

        val topBarBottom = compose.onNodeWithTag(PageTopBarBackgroundTag).getBoundsInRoot().bottom
        val firstSuggestionTop =
            compose.onNodeWithText("/cmd1", substring = true).getBoundsInRoot().top
        assertTrue(
            "斜杠建议顶边($firstSuggestionTop)应严格位于顶栏底边($topBarBottom)之下",
            firstSuggestionTop >= topBarBottom,
        )
        // 状态胶囊与主操作按钮都不被压没，且状态胶囊位于顶栏之下
        val todoBounds = compose.onNodeWithText("正在执行第一阶段", substring = true).getBoundsInRoot()
        assertTrue(
            "状态胶囊顶边(${todoBounds.top})应严格位于顶栏底边($topBarBottom)之下",
            todoBounds.top >= topBarBottom,
        )
        assertTrue("状态胶囊高度应为正", todoBounds.bottom > todoBounds.top)
        compose.onNodeWithContentDescription(Strings.composerSend()).assertIsDisplayed()
    }

    @Test
    fun expandedCrewDockAndBackToBottomStayBelowTopBarInCompactViewport() {
        val history =
            (1..16).flatMap {
                listOf(
                    UserItem("u$it", "第 $it 轮提问"),
                    AnswerItem("a$it", "第 $it 轮回复", streaming = false),
                )
            }
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("紧凑视口", history)
        runtime.conversations.current.core {
            it.copy(process = true, workflows = listOf(CrewSamples.run))
        }

        setCompactChat(runtime, height = 380.dp)
        compose.onAllNodes(hasScrollToIndexAction()).onFirst().performTouchInput { swipeDown() }
        compose.waitForIdle()
        compose.onNodeWithTag(WorkflowDockTag).performClick()
        compose.waitForIdle()

        val topBarBottom = compose.onNodeWithTag(PageTopBarBackgroundTag).getBoundsInRoot().bottom
        val dockTop = compose.onNodeWithTag(WorkflowDockTag).getBoundsInRoot().top
        assertTrue(
            "展开的工作流面板顶边($dockTop)应严格位于顶栏底边($topBarBottom)之下",
            dockTop >= topBarBottom,
        )
        compose.onNodeWithText(Strings.workflowOpenPage()).assertIsDisplayed()

        val backToBottomBounds =
            compose.onNodeWithContentDescription(Strings.chatScrollToBottom()).getBoundsInRoot()
        assertTrue(
            "回底按钮顶边(${backToBottomBounds.top})应严格位于顶栏底边($topBarBottom)之下",
            backToBottomBounds.top >= topBarBottom,
        )
    }
}
