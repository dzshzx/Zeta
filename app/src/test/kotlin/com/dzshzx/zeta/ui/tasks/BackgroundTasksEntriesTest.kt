package com.dzshzx.zeta.ui.tasks

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.AgentTreeEntrySummary
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.WorkflowRun
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.CrewSamples
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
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

    private fun show(workflows: List<WorkflowRun> = emptyList(), scope: (String) -> String) {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("修登录页", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core {
            it.copy(
                process = true,
                agentTree = tree,
                tasks = listOf(command, workflow),
                workflows = workflows,
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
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
}
