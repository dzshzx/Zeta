package com.dzshzx.zeta.ui.tasks

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.conv.AgentTreeEntrySummary
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.SwarmMember
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.chat.buildLaneAgentSummary
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class AgentTreeBoardHelpersTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @After
    fun tearDown() {
        ZetaRuntime.ifCreated()?.host?.shutdown()
        ZetaRuntime.setForTest(null)
    }

    @Test
    fun deadProcessSuppressesRunningLaneAndEntryStatusForTreeAndSwarm() {
        val runtime = Fixtures.readyRuntime(app)
        val conv = Conversation(runtime.conversations, "/workspace/demo", "s-hist", "History Tree")
        val tree =
            ChatAgentTree(
                mode = "boost",
                boostKind = "coding",
                title = "深度编码",
                hasNonSwarm = true,
                totalNodes = 3,
                activeCount = 0,
                activeLabel = "代码实现",
                activeAction = "编辑路由",
                roots =
                    listOf(
                        ChatAgentTreeRoot(
                            id = "coord-1",
                            role = "DeepCoder",
                        ),
                    ),
                entry =
                    AgentTreeEntrySummary(
                        title = "深度编码",
                        primaryRootTitle = "DeepCoder",
                        running = false,
                        activeDetail = "代码实现 · 编辑路由",
                        idleDetail = "DeepCoder",
                        entrySummary = "共 3 个节点 · DeepCoder",
                    ),
            )
        conv.core {
            it.copy(
                process = false,
                activeTasks = 0,
                agentTree = tree,
            )
        }
        assertEquals(0, conv.backgroundTasks)
        assertNull(buildLaneAgentSummary(conv, hasScreen = false, screenAsleep = false))

        val swarm =
            SwarmState(
                title = "History Swarm",
                workingCount = 1,
                members = listOf(SwarmMember()),
            )
        conv.core {
            it.copy(
                process = false,
                activeTasks = 0,
                agentTree = null,
                swarm = swarm,
            )
        }
        assertEquals(0, conv.backgroundTasks)
        assertNull(buildLaneAgentSummary(conv, hasScreen = false, screenAsleep = false))
        assertFalse(
            swarmEntrySummary(swarm, conversation = null, processAlive = false).contains("1 工作中"),
        )
    }

    @Test
    fun groupedAgentTaskOnlySaysWhatTheGroupDoesNot() {
        fun said(state: TaskState, stopping: Boolean = false) =
            TaskLabels.groupState(
                BackgroundTask(
                    id = "t",
                    type = "local_agent",
                    kind = TaskKind.Agent,
                    description = "审查",
                    command = null,
                    agentType = null,
                    toolUseId = null,
                    startedAt = 1_000L,
                    state = state,
                    stopping = stopping,
                ),
            )
        assertEquals("", said(TaskState.Running))
        assertEquals(Strings.tasksStopping(), said(TaskState.Running, stopping = true))
        assertEquals("", said(TaskState.Completed))
        assertEquals("", said(TaskState.Ended))
        assertEquals(Strings.tasksStateFailed(), said(TaskState.Failed))
        assertEquals(Strings.tasksStateStopped(), said(TaskState.Stopped))
    }
}
