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

/** 工作流页：总进度、正在做的阶段展开、做完的收着，停止要先确认。 */
class WorkflowScreenTest : ComposeUiTest() {
    private var page by mutableStateOf(CrewSamples.page)
    private val opened = mutableListOf<String>()
    private var stops = 0

    private fun show() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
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

        compose.onAllNodesWithText("修改:甲仓").assertCountEquals(0)
        val list = compose.onNode(hasScrollToNodeAction())
        list.performScrollToNode(hasText("4/4 · 1 分 55 秒"))
        compose.onNodeWithText("修改").performClick()
        compose.waitForIdle()
        list.performScrollToNode(hasText("修改:甲仓"))
        compose.onNodeWithText("修改:甲仓").assertIsDisplayed()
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
