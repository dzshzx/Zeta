package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.height
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.conv.BackgroundStatus
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.CrewGroup
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.CrewSamples
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlin.math.abs
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Scaffold

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class CrewDockTest : ComposeUiTest() {
    private val opened = mutableListOf<String>()

    private fun step(id: String) =
        WorkItem(
            "work-$id",
            listOf(
                ToolStep(
                    id = id,
                    name = "Workflow",
                    input = null,
                    status = ToolStatus.Success,
                    result = "ok",
                    look = ToolLook(title = "启动"),
                ),
            ),
        )

    private fun talk(turns: Int) =
        (1..turns).flatMap {
            listOf(
                UserItem("u$it", "第 $it 个问题"),
                AnswerItem("a$it", "第 $it 个回答", streaming = false),
            )
        }

    private fun show(
        items: List<ChatItem>,
        state: (ConvState) -> ConvState,
    ): ZetaRuntime {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("进度条", items)
        runtime.conversations.current.core { state(it.copy(process = true)) }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenWorkflow = { _, run -> opened += run },
                        onOpenSwarm = { opened += "swarm" },
                        onOpenSubagent = { _, id -> opened += "agent:$id" },
                    )
                }
            }
        }
        compose.waitForIdle()
        return runtime
    }

    @Test
    fun workflowDockStaysWhileReadingHistoryAndExpands() {
        show(listOf(UserItem("u0", "开始"), step("tu-wf")) + talk(20)) {
            it.copy(workflows = listOf(CrewSamples.run))
        }
        compose.onNodeWithText("3/6").assertIsDisplayed()
        compose.onAllNodesWithText("4/4").assertCountEquals(0)

        compose.onAllNodes(hasScrollToIndexAction()).onFirst().performScrollToIndex(0)
        compose.waitForIdle()
        compose.onNodeWithTag(WorkflowDockTag).assertIsDisplayed()

        compose.onNodeWithText("3/6").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("4/4").assertIsDisplayed()
        compose.onNodeWithText("未开始").assertIsDisplayed()
        compose.onNodeWithText(Strings.workflowOpenPage()).performClick()
        assertEquals(listOf("wf-1"), opened)
    }

    @Test
    fun finishedWorkflowLeavesOneRecordLine() {
        val runtime =
            show(listOf(UserItem("u0", "开始"), step("tu-wf"))) {
                it.copy(
                    workflows = listOf(CrewSamples.run),
                    crewRecords =
                        mapOf(
                            "work-tu-wf" to
                                CrewGroup(
                                    workflows = listOf(CrewSamples.run.id),
                                    hidden = listOf("tu-wf"),
                                ),
                        ),
                )
            }
        compose.onNodeWithText("进行中").assertIsDisplayed()
        compose.onAllNodesWithText("启动").assertCountEquals(0)
        runtime.conversations.current.core { it.copy(workflows = listOf(CrewSamples.finished)) }
        compose.waitForIdle()
        compose.onAllNodesWithTag(WorkflowDockTag).assertCountEquals(0)
        compose.onNodeWithText("11 个子代理 · 1 个失败 · 5 分 20 秒").performClick()
        assertEquals(listOf("wf-1"), opened)
    }

    @Test
    fun severalWorkflowsMergeIntoOneLine() {
        show(talk(1)) {
            it.copy(
                workflows =
                    listOf(CrewSamples.run, CrewSamples.run.copy(id = "wf-2", title = "另一个工作流")),
            )
        }
        compose.onNodeWithText("14/20").assertIsDisplayed()
        compose.onNodeWithText(Strings.workflowDockMany(2)).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("另一个工作流").performClick()
        assertEquals(listOf("wf-2"), opened)
    }

    @Test
    fun swarmDockListsMembersAndRecordsOnce() {
        show(
            listOf(UserItem("u0", "开始"), step("s1"), step("s2")),
        ) {
            it.copy(
                swarmCrew = CrewSamples.crew,
                crewRecords =
                    mapOf(
                        "work-s1" to CrewGroup(swarm = true, hidden = listOf("s1")),
                        "work-s2" to CrewGroup(hidden = listOf("s2")),
                    ),
            )
        }
        compose.onAllNodesWithText("进行中").assertCountEquals(1)
        compose.onAllNodesWithText("启动").assertCountEquals(0)
        compose.onAllNodes(hasText("hub-delta")).assertCountEquals(0)

        compose.onNodeWithTag(SwarmDockTag).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("hub-delta").assertIsDisplayed()
        compose.onNodeWithText("后台耗电治理作者").assertIsDisplayed()
        compose.onNodeWithText("正在运行 go test ./helper/conv").assertIsDisplayed()
        compose.onNodeWithText("额度用完").assertIsDisplayed()
        compose.onNodeWithText("hub-delta").performClick()
        assertEquals(listOf("agent:c-hub"), opened)
        compose.onNodeWithText(Strings.swarmOpenBoard()).performClick()
        assertEquals(listOf("agent:c-hub", "swarm"), opened)
    }

    @Test
    fun endedSwarmHidesTheDock() {
        show(talk(1)) { it.copy(swarmCrew = CrewSamples.crew.copy(live = false)) }
        compose.onAllNodesWithTag(SwarmDockTag).assertCountEquals(0)
    }

    @Test
    fun everythingSharesOneRow() {
        show(talk(1)) {
            it.copy(
                workflows = listOf(CrewSamples.run),
                todos =
                    TodoList(
                        listOf(
                            TodoEntry("1", "改代码", "正在改代码", TodoStatus.Completed),
                            TodoEntry("2", "跑测试", "正在跑测试", TodoStatus.InProgress),
                        ),
                    ),
                background = BackgroundStatus(active = true, running = 4, rest = 2, total = 12),
            )
        }
        val tags = listOf(WorkflowDockTag, LaneTodoBadgeTag, LaneAgentBadgeTag)
        val boxes = tags.map { compose.onNodeWithTag(it).assertIsDisplayed().getBoundsInRoot() }
        assertEquals("同一行，一样高：$boxes", 1, boxes.map { it.top to it.bottom }.distinct().size)
        assertTrue("从左到右不重叠：$boxes", boxes.zipWithNext().all { (a, b) -> a.right <= b.left })

        compose.onNodeWithTag(WorkflowDockTag).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("4/4").assertIsDisplayed()
        compose.onAllNodesWithTag(LaneTodoBadgeTag).assertCountEquals(0)
        compose.onAllNodesWithTag(LaneAgentBadgeTag).assertCountEquals(0)
    }

    @Test
    fun longCrewScrollsInsideTheDock() {
        val many =
            CrewSamples.crew.copy(
                members = List(30) { CrewSamples.coordinator.copy(name = "member-$it") },
            )
        show(talk(1)) { it.copy(swarmCrew = many) }
        compose.onNodeWithTag(SwarmDockTag).performClick()
        compose.waitForIdle()
        val dock = compose.onNodeWithTag(SwarmDockTag).getBoundsInRoot()
        assertTrue("${dock.bottom - dock.top}", (dock.bottom - dock.top).value < 817 * 0.6f)
        compose.onNodeWithText(Strings.swarmOpenBoard()).assertIsDisplayed()
    }

    @Test
    fun crewDockSaveKeyIsolatesAcrossRunsAndConversations() {
        val runtime = Fixtures.readyRuntime(app)
        lateinit var convA: Conversation
        lateinit var convB: Conversation
        compose.runOnUiThread {
            convA =
                Conversation(
                    runtime.conversations,
                    Fixtures.workstation.defaultCwd,
                    "conv-a",
                    "会话 A",
                    backend = Fixtures.workstation.id,
                )
            convB =
                Conversation(
                    runtime.conversations,
                    Fixtures.workstation.defaultCwd,
                    "conv-b",
                    "会话 B",
                    backend = Fixtures.workstation.id,
                )
            convA.core { it.copy(process = true, workflows = listOf(CrewSamples.run)) }
            convB.core { it.copy(process = true, swarmCrew = CrewSamples.crew) }
            runtime.conversations.park(convA)
            runtime.conversations.park(convB)
            runtime.conversations.openConversation("conv-a")
        }

        var activeConversation by mutableStateOf(convA)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    val listState = rememberLazyListState()
                    val follow = rememberFollowBottom(listState, following = true)
                    ComposerStatusLane(
                        conversation = activeConversation,
                        follow = follow,
                        flow = ChatFlowState(),
                    )
                }
            }
        }
        compose.waitForIdle()

        // 展开会话 A 第一轮工作流 wf-1
        compose.onNodeWithTag(WorkflowDockTag).performClick()
        advanceUi(400)
        compose.onNodeWithText("4/4").assertIsDisplayed()

        // 同会话 wf-1 结束并启动新工作流 wf-2：不得沿用旧展开态
        compose.runOnUiThread {
            convA.core {
                it.copy(
                    workflows =
                        listOf(
                            CrewSamples.finished,
                            CrewSamples.run.copy(id = "wf-2", title = "第二轮工作流"),
                        ),
                )
            }
        }
        advanceUi(400)
        compose.onNodeWithTag(WorkflowDockTag).assertIsDisplayed()
        compose.onAllNodesWithText("4/4").assertCountEquals(0)

        // 展开 wf-2 后结束并开启蜂群：不得误展开蜂群
        compose.onNodeWithTag(WorkflowDockTag).performClick()
        advanceUi(400)
        compose.onNodeWithText("4/4").assertIsDisplayed()
        compose.runOnUiThread {
            convA.core { it.copy(workflows = emptyList(), swarmCrew = CrewSamples.crew) }
        }
        advanceUi(400)
        compose.onNodeWithTag(SwarmDockTag).assertIsDisplayed()
        compose.onAllNodesWithText("hub-delta").assertCountEquals(0)

        // 展开会话 A 蜂群后切到会话 B：会话 B 蜂群不得串台自动展开
        compose.onNodeWithTag(SwarmDockTag).performClick()
        advanceUi(400)
        compose.onNodeWithText("hub-delta").assertIsDisplayed()
        compose.runOnIdle { activeConversation = convB }
        advanceUi(400)
        compose.onNodeWithTag(SwarmDockTag).assertIsDisplayed()
        compose.onAllNodesWithText("hub-delta").assertCountEquals(0)
    }

    @Test
    fun queueStripAndCrewDockCollapseOnTickAndInvokeBeforeExpand() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.conversations.current.core {
            it.copy(process = true, swarmCrew = CrewSamples.crew)
        }
        var collapseTick by mutableIntStateOf(0)
        var queueBeforeExpand = 0
        var crewBeforeExpand = 0

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold {
                        val listState = rememberLazyListState()
                        val follow = rememberFollowBottom(listState, following = true)
                        Column {
                            ComposerStatusLane(
                                conversation = runtime.conversations.current,
                                follow = follow,
                                flow = ChatFlowState(),
                                collapsePanelsTick = collapseTick,
                                onBeforeExpandPanel = { crewBeforeExpand++ },
                            )
                            QueueStrip(
                                queued =
                                    listOf(
                                        ConvMessage("q1", "第一条排队消息", canCancel = true),
                                        ConvMessage("q2", "第二条排队消息", canCancel = true),
                                    ),
                                steering = false,
                                onSteer = {},
                                onRecall = {},
                                onRemove = {},
                                collapseTick = collapseTick,
                                onBeforeExpand = { queueBeforeExpand++ },
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        // 展开蜂群停靠栏与排队条，均应触发各自的 onBeforeExpand 回调
        compose.onNodeWithTag(SwarmDockTag).performClick()
        compose.onNodeWithText(Strings.chatQueuedCount(2)).performClick()
        advanceUi(400)
        assertEquals(1, crewBeforeExpand)
        assertEquals(1, queueBeforeExpand)
        compose.onNodeWithText("hub-delta").assertIsDisplayed()
        compose.onNodeWithText("第二条排队消息").assertIsDisplayed()

        // 递增 collapseTick，两者均应自动收起为单行，且不再重复触发 onBeforeExpand
        compose.runOnIdle { collapseTick++ }
        advanceUi(400)
        compose.onAllNodesWithText("hub-delta").assertCountEquals(0)
        compose.onAllNodesWithText("第二条排队消息").assertCountEquals(0)
        assertEquals(1, crewBeforeExpand)
        assertEquals(1, queueBeforeExpand)
    }

    @Test
    fun activeCrewKeepsTodoAndAgentBadgesSteadyWhileScrollingHistory() {
        show(talk(20)) {
            it.copy(
                swarmCrew = CrewSamples.crew,
                todos =
                    TodoList(
                        listOf(
                            TodoEntry("1", "阶段一", "正在做阶段一", TodoStatus.Completed),
                            TodoEntry("2", "阶段二", "正在做阶段二", TodoStatus.InProgress),
                        ),
                    ),
                background = BackgroundStatus(active = true, running = 5, rest = 5, total = 10),
            )
        }
        val beforeDock = compose.onNodeWithTag(SwarmDockTag).assertIsDisplayed().getBoundsInRoot()
        compose.onNodeWithTag(LaneTodoBadgeTag).assertIsDisplayed()
        compose.onNodeWithTag(LaneAgentBadgeTag).assertIsDisplayed()

        // 向上拖拽离底翻历史：停靠栏与右侧待办/代理圆标均应保持显示且宽度不跳变
        compose.onAllNodes(hasScrollToIndexAction()).onFirst().performTouchInput { swipeDown() }
        compose.waitForIdle()

        val afterDock = compose.onNodeWithTag(SwarmDockTag).assertIsDisplayed().getBoundsInRoot()
        compose.onNodeWithTag(LaneTodoBadgeTag).assertIsDisplayed()
        compose.onNodeWithTag(LaneAgentBadgeTag).assertIsDisplayed()
        val widthDiff =
            abs(
                (afterDock.right - afterDock.left).value -
                    (beforeDock.right - beforeDock.left).value,
            )
        assertTrue(
            "离底翻历史时停靠栏宽度不应因右侧徽章闪隐而跳变：before=$beforeDock after=$afterDock",
            widthDiff <= 1f,
        )
    }

    @Test
    fun activeCrewBadgesShareAlignedHeightUnderLargeFont() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("大字号齐高", talk(1))
        runtime.conversations.current.core {
            it.copy(
                process = true,
                swarmCrew = CrewSamples.crew,
                todos =
                    TodoList(
                        listOf(
                            TodoEntry("1", "阶段一", "正在做阶段一", TodoStatus.InProgress),
                            TodoEntry("2", "阶段二", "阶段二", TodoStatus.Pending),
                        ),
                    ),
                background = BackgroundStatus(active = true, running = 12, rest = 12, total = 12),
            )
        }
        compose.setContent {
            val base = LocalDensity.current
            CompositionLocalProvider(
                LocalDensity provides Density(base.density, fontScale = 1.5f),
            ) {
                ProvideAppModules(runtime) {
                    ZetaTheme {
                        ChatScreen(onOpenPane = {}, onOpenSettings = {})
                    }
                }
            }
        }
        compose.waitForIdle()
        val todoBounds =
            compose.onNodeWithTag(LaneTodoBadgeTag).assertIsDisplayed().getBoundsInRoot()
        val agentBounds =
            compose.onNodeWithTag(LaneAgentBadgeTag).assertIsDisplayed().getBoundsInRoot()
        assertEquals("大字号下待办进度圆标与代理数圆标应保持同高", todoBounds.height, agentBounds.height)
    }
}
