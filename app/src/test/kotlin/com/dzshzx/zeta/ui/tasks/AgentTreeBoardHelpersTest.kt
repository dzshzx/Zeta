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
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.ui.components.StatusTone
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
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
    fun extraBackgroundTasksExcludesPureSwarmMembersAndTreeRoots() {
        val runtime = Fixtures.readyRuntime(app)
        val conv = Conversation(runtime.conversations, "/workspace/demo", "s-swarm", "Pure Swarm")
        val memberById =
            BackgroundTask(
                id = "conv-alpha",
                type = "local_agent",
                kind = TaskKind.Agent,
                description = "alpha worker",
                command = null,
                agentType = "worker",
                toolUseId = null,
                startedAt = 1_000L,
                state = TaskState.Running,
            )
        val memberByToolUse =
            BackgroundTask(
                id = "task-beta",
                type = "local_agent",
                kind = TaskKind.Agent,
                description = "beta worker",
                command = null,
                agentType = "worker",
                toolUseId = "conv-beta",
                startedAt = 1_100L,
                state = TaskState.Running,
            )
        val swarmRootOnly =
            BackgroundTask(
                id = "root-swarm-only",
                type = "local_agent",
                kind = TaskKind.Agent,
                description = "gamma worker",
                command = null,
                agentType = "worker",
                toolUseId = null,
                startedAt = 1_200L,
                state = TaskState.Completed,
            )
        conv.core {
            it.copy(
                process = true,
                tasks = listOf(memberById, memberByToolUse, swarmRootOnly),
                agentTree =
                    ChatAgentTree(
                        mode = "swarm",
                        hasNonSwarm = false,
                        totalNodes = 3,
                        activeCount = 2,
                        roots =
                            listOf(
                                ChatAgentTreeRoot(
                                    id = "root-swarm-only",
                                    role = "gamma",
                                    status = "completed",
                                    swarm = true,
                                ),
                            ),
                    ),
                swarm =
                    SwarmState(
                        title = "Pure Swarm",
                        workingCount = 2,
                        members =
                            listOf(
                                SwarmMember(
                                    name = "alpha",
                                    status = "working",
                                    conversationId = "conv-alpha",
                                ),
                                SwarmMember(
                                    name = "beta",
                                    status = "working",
                                    conversationId = "conv-beta",
                                ),
                            ),
                    ),
            )
        }
        assertTrue(extraBackgroundTasks(conv).isEmpty())

        val extraCmd =
            BackgroundTask(
                id = "cmd-1",
                type = "bash",
                kind = TaskKind.Command,
                description = "go test",
                command = "go test ./...",
                agentType = null,
                toolUseId = null,
                startedAt = 1_300L,
                state = TaskState.Running,
            )
        conv.core { it.copy(tasks = it.tasks + extraCmd) }
        assertEquals(listOf("cmd-1"), extraBackgroundTasks(conv).map { it.id })
    }

    @Test
    fun deadProcessSuppressesRunningStripAndEntryStatusForTreeAndSwarm() {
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
                            status = "running",
                        ),
                    ),
                entry =
                    AgentTreeEntrySummary(
                        title = "深度编码",
                        primaryRootTitle = "DeepCoder",
                        running = false,
                        activeDetail = "代码实现 · 编辑路由",
                        idleDetail = "DeepCoder",
                        stripHeadline = "深度编码 · 共 3 个节点",
                        stripDetail = "DeepCoder",
                        stripTone = "neutral",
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
        val strip =
            buildTaskStripModel(
                conversation = conv,
                namesColor = androidx.compose.ui.graphics.Color.Unspecified,
                onOpen = {},
                onOpenSwarm = {},
                onOpenAgentTree = {},
            )
        assertNotNull(strip)
        assertEquals(StatusTone.Neutral, strip?.tone)
        assertFalse(strip!!.breathing)
        assertEquals("深度编码 · 共 3 个节点", strip.header)
        assertEquals("DeepCoder", strip.detail.text)

        // 同样验证无存活进程时的纯协同工作板聊天条与摘要不展示运行态
        val swarm =
            SwarmState(
                title = "History Swarm",
                workingCount = 1,
                members = listOf(SwarmMember(name = "alpha", status = "working")),
            )
        conv.core {
            it.copy(
                process = false,
                activeTasks = 0,
                agentTree = null,
                swarm = swarm,
            )
        }
        assertEquals(0, conv.swarmWorkingCount)
        assertEquals(0, conv.backgroundTasks)
        val swarmStrip =
            buildTaskStripModel(
                conversation = conv,
                namesColor = androidx.compose.ui.graphics.Color.Unspecified,
                onOpen = {},
                onOpenSwarm = {},
                onOpenAgentTree = {},
            )
        assertNotNull(swarmStrip)
        assertEquals(StatusTone.Neutral, swarmStrip?.tone)
        assertFalse(swarmStrip!!.breathing)
        assertFalse(
            swarmEntrySummary(swarm, conversation = null, processAlive = false).contains("1 工作中"),
        )
    }
}
