package com.dzshzx.zeta.ui.tasks

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertHasNoClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.CrewSamples
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Test

class WorkflowScreenTest : ComposeUiTest() {
    private var page by mutableStateOf(CrewSamples.page)
    private val opened = mutableListOf<String>()
    private var stops = 0

    private fun show() {
        compose.setContent {
            ZetaTheme {
                WorkflowPageView(
                    page = page,
                    onBack = {},
                    onStop = { stops++ },
                    onOpenAgent = { opened += it },
                )
            }
        }
        compose.waitForIdle()
    }

    @Test
    fun currentPhaseIsOpenAndAgentsLeadToTheirSteps() {
        show()
        compose.onNodeWithText("7/10").assertIsDisplayed()
        compose.onNodeWithText("2 个运行中 · 1 个失败").assertIsDisplayed()
        compose.onNodeWithText("用时 3 分 46 秒 · 共 715K Token").assertIsDisplayed()
        compose.onNodeWithText("审查:文档配置一致").assertHasClickAction().performClick()
        assertEquals(listOf("a1"), opened)
        compose.onNodeWithText("审查:保留期安全").assertHasNoClickAction()
        compose.onNodeWithText("排队中").assertIsDisplayed()
        compose.onAllNodesWithText("失败").assertCountEquals(0)
        compose.onAllNodesWithText("运行中").assertCountEquals(0)
        compose.onAllNodesWithText("已完成").assertCountEquals(0)
        compose.onNodeWithContentDescription("失败").assertExists()
        compose.onAllNodesWithContentDescription("运行中").assertCountEquals(2)
        compose.onAllNodesWithContentDescription("已完成").assertCountEquals(2)

        compose.onAllNodesWithText("修改:甲仓").assertCountEquals(0)
        val list = compose.onNode(hasScrollToNodeAction())
        list.performScrollToNode(hasText("4/4 · 1 分 55 秒"))
        compose.onNodeWithText("修改").performClick()
        compose.waitForIdle()
        list.performScrollToNode(hasText("修改:甲仓"))
        compose.onNodeWithText("修改:甲仓").assertIsDisplayed()
    }

    @Test
    fun repeatedPhaseTitlesKeepSeparateFoldsAfterReorder() {
        val first = page.groups[1].copy(key = "0", title = "核对", expanded = false)
        val second =
            page.groups[0].copy(
                key = "2",
                title = "核对",
                expanded = false,
                agents = page.groups[0].agents.take(1),
            )
        page = page.copy(groups = listOf(first, second))
        show()
        compose.onAllNodesWithText("核对")[0].performClick()
        compose.onNodeWithText("修改:甲仓").assertIsDisplayed()
        compose.onAllNodesWithText("审查:文档配置一致").assertCountEquals(0)
        page = page.copy(groups = listOf(second, first))
        compose.waitForIdle()
        compose.onNodeWithText("修改:甲仓").assertIsDisplayed()
        compose.onAllNodesWithText("审查:文档配置一致").assertCountEquals(0)
    }

    @Test
    fun stoppingAsksFirstAndTheButtonLeavesWithTheRun() {
        show()
        compose.onNodeWithContentDescription(Strings.tasksStop()).performClick()
        compose.waitForIdle()
        assertEquals("确认以前不停", 0, stops)
        compose.onNodeWithText(Strings.tasksStop()).performClick()
        compose.waitForIdle()
        assertEquals(1, stops)

        page = page.copy(run = CrewSamples.finished)
        compose.waitForIdle()
        compose.onAllNodesWithContentDescription(Strings.tasksStop()).assertCountEquals(0)
    }
}
