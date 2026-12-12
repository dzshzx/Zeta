package com.dzshzx.zeta.ui.chat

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
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ChatItem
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
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 工作流和协同队伍在聊天页上：输入框上方的进度条一直在，聊天里只留一行记录。 */
class CrewDockTest : ComposeUiTest() {
    private val opened = mutableListOf<String>()

    private fun step(id: String, swarm: Boolean = false) =
        WorkItem(
            "work-$id",
            listOf(
                ToolStep(
                    id = id,
                    name = "Workflow",
                    input = null,
                    status = ToolStatus.Success,
                    result = "ok",
                    swarm = swarm,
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
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                        onOpenWorkflow = { _, run -> opened += run },
                        onOpenSwarm = { opened += "swarm" },
                    )
                }
            }
        }
        compose.waitForIdle()
        return runtime
    }

    /** 收起是当前阶段和进度，点开是各阶段；翻到历史最上面它也还在。 */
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

    /** 跑完以后进度条收掉，聊天里启动它的那一步后面留着结果，点了进它的页面。 */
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
        // 发起它的那一步由记录行代替，不再单独画一张步骤卡
        compose.onAllNodesWithText("启动").assertCountEquals(0)
        runtime.conversations.current.core { it.copy(workflows = listOf(CrewSamples.finished)) }
        compose.waitForIdle()
        compose.onAllNodesWithTag(WorkflowDockTag).assertCountEquals(0)
        compose.onNodeWithText("11 个子代理 · 1 个失败 · 5 分 20 秒").performClick()
        assertEquals(listOf("wf-1"), opened)
    }

    /** 几个同时跑：收起时合成一行，点开逐个列出，各进各的页。 */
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

    /** 协同队伍点开是每个成员的名字、身份和在做什么，出错的写出来；记录只跟第一次建队的那一步。 */
    @Test
    fun swarmDockListsMembersAndRecordsOnce() {
        show(
            listOf(UserItem("u0", "开始"), step("s1", swarm = true), step("s2", swarm = true)),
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
        compose.onNodeWithText(Strings.swarmOpenBoard()).performClick()
        assertEquals(listOf("swarm"), opened)
    }

    /** 队伍解散后进度条收掉。 */
    @Test
    fun endedSwarmHidesTheDock() {
        show(talk(1)) { it.copy(swarmCrew = CrewSamples.crew.copy(live = false)) }
        compose.onAllNodesWithTag(SwarmDockTag).assertCountEquals(0)
    }

    /** 工作流、待办和别的代理同时有也只占一行：后两样缩成右侧的圆形标记，点开工作流后只剩它自己。 */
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

    /** 点开的队伍再长也留得下输入框。 */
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
}
