package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasProgressBarRangeInfo
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Test

/** 任务清单条进度环与当前项口径一致性测试。 */
class TodoStripTest : ShotTest() {
    @Test
    fun todoProgressFractionMatchesPositionOverTotal() {
        assertEquals(0f, todoProgressFraction(0, 0), 0.0001f)
        assertEquals(0.2f, todoProgressFraction(1, 5), 0.0001f)
        assertEquals(0.6f, todoProgressFraction(3, 5), 0.0001f)
        assertEquals(1f, todoProgressFraction(5, 5), 0.0001f)
    }

    @Test
    fun progressRingMatchesInProgressPositionAndSwitchesToCheckmarkWhenAllDone() {
        val inProgress =
            TodoList(
                listOf(
                    TodoEntry("0", "阶段一", "阶段一", TodoStatus.Completed),
                    TodoEntry("1", "阶段二", "阶段二", TodoStatus.Completed),
                    TodoEntry("2", "阶段三", "正在做阶段三", TodoStatus.InProgress),
                    TodoEntry("3", "阶段四", "阶段四", TodoStatus.Pending),
                    TodoEntry("4", "阶段五", "阶段五", TodoStatus.Pending),
                ),
            )
        compose.setContent {
            ZetaTheme(windowBackdrop = false) { TodoStrip(inProgress, busy = true) }
        }
        compose.waitForIdle()

        compose.onNodeWithText("3/5").assertIsDisplayed()
        compose
            .onNode(hasProgressBarRangeInfo(ProgressBarRangeInfo(0.6f, 0f..1f)))
            .assertIsDisplayed()
    }

    @Test
    fun completedListShowsCheckmarkInsteadOfProgressRingWhileBusy() {
        val done =
            TodoList(
                listOf(
                    TodoEntry("0", "第一项", "第一项", TodoStatus.Completed),
                    TodoEntry("1", "第二项", "第二项", TodoStatus.Completed),
                ),
            )
        compose.setContent { ZetaTheme(windowBackdrop = false) { TodoStrip(done, busy = true) } }
        compose.waitForIdle()

        compose.onNodeWithText("2/2").assertIsDisplayed()
        compose.onNodeWithText(Strings.chatTodoAllDone()).assertIsDisplayed()
        assertEquals(
            0,
            compose
                .onAllNodes(hasProgressBarRangeInfo(ProgressBarRangeInfo(1f, 0f..1f)))
                .fetchSemanticsNodes()
                .size,
        )
        compose.onNodeWithContentDescription(Strings.chatTodoDismiss()).assertIsDisplayed()
    }
}
