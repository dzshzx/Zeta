package com.dzshzx.zeta.ui.tasks

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.CrewSamples
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.TestNow
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class BackgroundTasksSubPageTest : ComposeUiTest() {
    private val runningCommand =
        BackgroundTask(
            id = "cmd-run",
            type = "local_bash",
            kind = TaskKind.Command,
            description = "持续构建日志",
            command = "tail -f build.log",
            agentType = null,
            toolUseId = null,
            startedAt = TestNow - 15_000L,
            endedAt = null,
            state = TaskState.Running,
        )

    private val subagentTask =
        BackgroundTask(
            id = "ag-1",
            type = "local_agent",
            kind = TaskKind.Agent,
            description = "排查网络超时",
            command = null,
            agentType = "explore",
            toolUseId = "tool-use-42",
            startedAt = TestNow - 30_000L,
            endedAt = null,
            state = TaskState.Running,
        )

    @Test
    fun taskSubPageHostStateEnforcesSingleExclusiveOpenAndRoutesAgentVsTask() {
        val host = TaskSubPageHostState()
        assertNull(host.current)

        assertTrue(host.openTask("conv-1", subagentTask))
        assertEquals(TaskSubPage.Subagent("conv-1", "tool-use-42"), host.current)

        // 已有子页打开时，其他类型入口不得并发覆写或叠加
        assertFalse(host.open(TaskSubPage.Workflow("conv-1", "wf-1")))
        assertFalse(host.open(TaskSubPage.Swarm("conv-1")))
        assertFalse(host.open(TaskSubPage.AgentTree("conv-1")))
        assertFalse(host.openTask("conv-1", runningCommand))
        assertEquals(TaskSubPage.Subagent("conv-1", "tool-use-42"), host.current)

        host.close()
        assertNull(host.current)

        // 缺少 toolUseId 的子代理回落到任务详情页；关闭后可顺序切换其他子页类型
        val agentWithoutToolUse = subagentTask.copy(id = "ag-no-use", toolUseId = null)
        assertTrue(host.openTask("conv-1", agentWithoutToolUse))
        assertEquals(TaskSubPage.Task("conv-1", "ag-no-use"), host.current)

        host.close()
        assertTrue(host.open(TaskSubPage.Workflow("conv-1", "wf-1")))
        assertEquals(TaskSubPage.Workflow("conv-1", "wf-1"), host.current)

        host.close()
        assertTrue(host.open(TaskSubPage.Swarm("conv-1")))
        assertEquals(TaskSubPage.Swarm("conv-1"), host.current)

        host.close()
        assertTrue(host.open(TaskSubPage.AgentTree("conv-1")))
        assertEquals(TaskSubPage.AgentTree("conv-1"), host.current)
    }

    @Test
    fun openingSubPageOccludesUnderlyingTasksListAndSystemBackClosesOnlySubPage() {
        var fakeNow = TestNow
        WallClock.source = { fakeNow }

        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("重构任务宿主", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core {
            it.copy(
                process = true,
                tasks = listOf(runningCommand),
                workflows = listOf(CrewSamples.finished),
            )
        }

        var outerBackCount = 0
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    BackgroundTasksScreen(
                        scope = AllConversations,
                        onBack = { outerBackCount += 1 },
                        onOpenConversation = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        // 底层列表可见时 rememberNow 正常按秒推进
        compose.onNodeWithText(formatElapsed(15_000L)).assertExists()
        fakeNow = TestNow + 10_000L
        compose.mainClock.advanceTimeBy(10_500L)
        compose.waitForIdle()
        compose.onNodeWithText(formatElapsed(25_000L)).assertExists()

        // 打开工作流子页：单 SlideInPage 展示工作流，底层 MiuixPage 被 ProvidePageOcclusion 遮挡暂停时钟
        compose.onNodeWithText(CrewSamples.finished.title).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(CrewSamples.finished.name).assertExists()

        fakeNow = TestNow + 40_000L
        compose.mainClock.advanceTimeBy(30_500L)
        compose.waitForIdle()
        compose.onAllNodesWithText(formatElapsed(55_000L)).assertCountEquals(0)

        // 系统返回只关闭子页，不穿透触发外层 onBack；底层解除遮挡后立即刷新最新耗时
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(0, outerBackCount)
        compose.onAllNodesWithText(CrewSamples.finished.name).assertCountEquals(0)
        compose.onNodeWithText(formatElapsed(55_000L)).assertExists()

        // 关闭后经同一单 SlideInPage 顺序打开任务详情并系统返回收起
        compose.onNodeWithText(runningCommand.description).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.tasksState()).assertExists()

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(0, outerBackCount)
        compose.onAllNodesWithText(Strings.tasksState()).assertCountEquals(0)
        compose.onNodeWithText(runningCommand.description).assertExists()
    }
}
