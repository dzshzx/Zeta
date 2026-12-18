package com.dzshzx.zeta.ui.tasks

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.AgentTreeEntrySummary
import com.dzshzx.zeta.core.conv.AgentTreeNode
import com.dzshzx.zeta.core.conv.AgentTreePage
import com.dzshzx.zeta.core.conv.BoostPipeline
import com.dzshzx.zeta.core.conv.BoostRound
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.WorkflowRun
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.CrewSamples
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.TestNow
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class BackgroundTasksEntriesTest : ComposeUiTest() {
    private val tree =
        ChatAgentTree(
            title = "多代理执行树",
            hasNonSwarm = true,
            totalNodes = 2,
            roots =
                listOf(
                    ChatAgentTreeRoot(id = "a", status = "completed", statusText = "已完成"),
                    ChatAgentTreeRoot(id = "b", status = "completed", statusText = "已完成"),
                ),
            entry = AgentTreeEntrySummary(title = "多代理执行树", entrySummary = "共 2 个节点"),
        )

    private val command =
        BackgroundTask(
            id = "t1",
            type = "local_bash",
            kind = TaskKind.Command,
            description = "npm run build",
            command = "npm run build",
            agentType = null,
            toolUseId = null,
            startedAt = 0L,
            state = TaskState.Completed,
        )

    private val workflow =
        command.copy(id = "wf-1", type = "local_workflow", description = "工作流的后台任务")

    private fun show(
        workflows: List<WorkflowRun> = emptyList(),
        agents: List<BackgroundTask> = emptyList(),
        scope: (String) -> String,
    ) {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("修登录页", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core {
            it.copy(
                process = true,
                agentTree = tree,
                tasks = listOf(command, workflow) + agents,
                workflows = workflows,
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    BackgroundTasksScreen(
                        scope = scope(conv.key),
                        onBack = {},
                        onOpenConversation = {},
                    )
                }
            }
        }
        compose.waitForIdle()
    }

    @Test
    fun singleConversationPageListsOnlyTasks() {
        show { it }
        compose.onNodeWithText("npm run build").assertExists()
        compose.onAllNodesWithText(Strings.tasksAgentTreeTitle()).assertCountEquals(0)
        compose.onAllNodesWithText("共 2 个节点").assertCountEquals(0)
    }

    @Test
    fun workflowHasItsOwnEntryInsteadOfATaskRow() {
        show(workflows = listOf(CrewSamples.finished)) { AllConversations }
        compose.onAllNodesWithText("工作流的后台任务").assertCountEquals(0)
        compose.onNodeWithText(CrewSamples.finished.record).assertExists()
        compose.onNodeWithText(CrewSamples.finished.title).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(CrewSamples.finished.name).assertExists()
    }

    @Test
    fun summaryRowTitleFallsBackToConversationName() {
        show { AllConversations }
        compose.onAllNodesWithText(Strings.tasksAgentTreeTitle()).assertCountEquals(1)
        compose.onNodeWithText("共 2 个节点").assertExists()
        compose.onAllNodesWithText(Strings.tasksCurrentConversation("修登录页")).assertCountEquals(2)
    }

    @Test
    fun agentsShowProgressAndElapsedTimeSeparatelyFromCommands() {
        val active =
            command.copy(
                id = "active",
                kind = TaskKind.Agent,
                type = "local_agent",
                description = "查重连",
                command = null,
                progress = "查看计时器",
                startedAt = TestNow - 75_000L,
                state = TaskState.Running,
            )
        val failed =
            active.copy(
                id = "failed",
                description = "查缓存",
                progress = "不再显示的进度",
                startedAt = TestNow - 300_000L,
                endedAt = TestNow - 120_000L,
                state = TaskState.Failed,
            )
        show(agents = listOf(failed, active)) { it }
        compose.onNodeWithText("查看计时器").assertExists()
        compose.onNodeWithText(formatElapsed(75_000L)).assertExists()
        compose.onNodeWithText(Strings.subagentsAgoMinutes(2)).assertExists()
        compose.onNodeWithText(Strings.tasksStateFailed()).assertExists()
        compose.onNodeWithText("不再显示的进度").assertDoesNotExist()
        compose.onNodeWithText("npm run build").assertExists()
        compose.onAllNodesWithText(Strings.tasksStateRunning()).assertCountEquals(0)
    }

    @Test
    fun taskRowsDropBogusElapsedAndRedundantStatusLabels() {
        val runningCmd =
            command.copy(
                id = "cmd-run",
                description = "持续日志",
                command = "tail -f app.log",
                startedAt = TestNow - 15_000L,
                endedAt = null,
                state = TaskState.Running,
            )
        val noStartAgent =
            command.copy(
                id = "ag-run",
                kind = TaskKind.Agent,
                type = "local_agent",
                description = "无起点运行代理",
                command = null,
                startedAt = 0L,
                endedAt = null,
                state = TaskState.Running,
            )
        val noEndAgent =
            command.copy(
                id = "ag-done",
                kind = TaskKind.Agent,
                type = "local_agent",
                description = "无结束点完成代理",
                command = null,
                startedAt = 0L,
                endedAt = null,
                state = TaskState.Completed,
            )
        show(agents = listOf(runningCmd, noStartAgent, noEndAgent)) { it }
        compose.onNodeWithText(formatElapsed(15_000L)).assertExists()
        compose
            .onNodeWithText(Strings.tasksSummaryRunning(formatElapsed(15_000L)))
            .assertDoesNotExist()
        // 运行中的命令任务行尾只保留一个「运行中」，代理分组行不再兜底显示「运行中」或「已完成」
        compose.onAllNodesWithText(Strings.tasksStateRunning()).assertCountEquals(1)
        compose.onAllNodesWithText(Strings.tasksStateCompleted()).assertCountEquals(1)
        compose.onAllNodesWithText("用时", substring = true).assertCountEquals(0)
    }

    @Test
    fun boostPipelineKeepsStatusTextWhileGenericTreeGroupsDeduplicateIt() {
        val runtime = Fixtures.readyRuntime(app)
        val coord =
            AgentTreeNode(
                id = "coord",
                depth = 0,
                displayTitle = "协调者",
                status = "completed",
                statusText = "已完成",
                branchActive = false,
            )
        val stage =
            AgentTreeNode(
                id = "stage-1",
                depth = 1,
                displayTitle = "编码阶段",
                status = "running",
                statusText = "运行中",
                branchActive = true,
            )
        val board =
            AgentTreePage(
                loaded = true,
                pipelines =
                    listOf(
                        BoostPipeline(
                            kind = "coding",
                            title = "编码",
                            coordinator = coord,
                            rounds = listOf(BoostRound(1, "第 1 轮", stages = listOf(stage))),
                        ),
                    ),
                nodes = listOf(coord, stage),
            )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme { AgentTreeBoardPage(board = board, onBack = {}) }
            }
        }
        compose.onNodeWithText("已完成").assertExists()
        compose.onNodeWithText("运行中").assertExists()
    }

    @Test
    fun activeBranchKeepsEndedParentAndOpensWaitingChild() {
        val parent =
            AgentTreeNode(
                id = "parent",
                depth = 1,
                displayTitle = "已交接任务",
                status = "completed",
                statusText = "已完成",
                branchActive = true,
            )
        val child =
            AgentTreeNode(
                id = "child",
                parentId = "parent",
                depth = 2,
                displayTitle = "等待反馈",
                status = "waiting",
                statusText = "等待中",
                branchActive = true,
                detailText = "确认接口返回值",
                startedAt = TestNow - 42_000L,
            )
        val ended =
            parent.copy(
                id = "ended",
                displayTitle = "历史任务",
                branchActive = false,
                updatedAt = TestNow - 240_000L,
            )
        val board = AgentTreePage(loaded = true, nodes = listOf(ended, parent, child))
        var opened: String? = null
        val runtime = Fixtures.readyRuntime(app)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    AgentTreeBoardPage(board = board, onBack = {}, onOpenNode = { opened = it })
                }
            }
        }
        compose.onNodeWithText(Strings.chatStatusTodoInProgress() + " · 1").assertExists()
        compose.onNodeWithText(Strings.subagentsWaitingCount(1)).assertExists()
        compose.onNodeWithText(Strings.tasksStateEnded() + " · 1").assertExists()
        compose.onNodeWithText(Strings.subagentsAgoMinutes(4)).assertExists()
        compose.onNodeWithText(formatElapsed(42_000L)).assertExists()
        fun bounds(text: String) =
            compose.onNodeWithText(text, useUnmergedTree = true).getUnclippedBoundsInRoot()
        val p = bounds("已交接任务")
        val c = bounds("等待反馈")
        assertTrue(p.top < c.top && c.top < bounds("历史任务").top)
        assertTrue(p.left < c.left)
        compose.onNodeWithText("确认接口返回值").performClick()
        assertEquals("child", opened)
    }

    @Test
    fun englishHistoryRetainsEmptyActiveSectionAndCompletedRows() {
        val runtime = Fixtures.readyRuntime(app)
        val node =
            AgentTreeNode(
                id = "finished",
                displayTitle = "Audit startup",
                status = "completed",
                statusText = "Completed",
                updatedAt = TestNow - 120_000L,
            )
        val board =
            AgentTreePage(
                loaded = true,
                nodes = listOf(node),
                subtitle = "1 completed",
            )
        val previous = UiLanguage.current
        UiLanguage.current = UiLanguage.ENGLISH
        try {
            compose.setContent {
                ProvideAppModules(runtime) {
                    ZetaTheme {
                        AgentTreeBoardPage(board = board, onBack = {})
                    }
                }
            }
            compose.onNodeWithText("No active subagents").assertExists()
            compose.onNodeWithText("Audit startup").assertExists()
            compose.onNodeWithText("2 min ago").assertExists()
            compose.onNodeWithText(board.subtitle).assertDoesNotExist()
            compose.onNodeWithText(Strings.agentTreeNodesFooter()).assertDoesNotExist()
        } finally {
            UiLanguage.current = previous
        }
    }
}
