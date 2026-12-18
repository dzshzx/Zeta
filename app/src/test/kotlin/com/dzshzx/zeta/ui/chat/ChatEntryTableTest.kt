package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.AgentTreeEntrySummary
import com.dzshzx.zeta.core.conv.BackgroundStatus
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.SwarmMember
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.CrewSamples
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.ZetaApp
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.StatusTone
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ChatEntryTableTest : ComposeUiTest() {
    private data class Row(
        val name: String,
        val state: (ConvState) -> ConvState,
        val hasScreen: Boolean = false,
        val lane: String?,
        val todoPill: Boolean,
        val menu: Int?,
        val cards: List<SheetCardKind>,
    )

    private val todos =
        TodoList(
            listOf(
                TodoEntry("0", "阶段一", "阶段一", TodoStatus.Completed),
                TodoEntry("1", "阶段二", "正在做阶段二", TodoStatus.InProgress),
            ),
        )

    private fun tree(vararg roots: ChatAgentTreeRoot, running: Boolean) =
        ChatAgentTree(
            title = "多代理执行树",
            hasNonSwarm = true,
            totalNodes = roots.size,
            activeCount = roots.count { it.status == "running" },
            roots = roots.toList(),
            entry =
                AgentTreeEntrySummary(
                    title = "多代理执行树",
                    running = running,
                    cardSubtitle = "共 ${roots.size} 个节点",
                ),
        )

    private val runningRoots =
        arrayOf(
            ChatAgentTreeRoot(
                id = "a",
                label = "Android Chat Auditor",
                status = "running",
                statusText = "运行中",
                activity = "检索界面入口",
                activeCount = 1,
                ongoing = true,
            ),
            ChatAgentTreeRoot(
                id = "b",
                label = "Android Pages Auditor",
                status = "running",
                statusText = "运行中",
                activity = "读取设置页",
                activeCount = 1,
                ongoing = true,
            ),
            ChatAgentTreeRoot(
                id = "c",
                label = "Windows Hub Auditor",
                status = "completed",
                statusText = "已完成",
            ),
        )
    private val runningBg =
        BackgroundStatus(
            active = true,
            running = 2,
            rest = 2,
            total = 3,
            hasEntries = true,
            tone = "running",
            activity = "Android Chat Auditor · 检索界面入口",
        )

    private val rows =
        listOf(
            Row("全部空闲", { it }, lane = null, todoPill = false, menu = null, cards = emptyList()),
            Row(
                "只有待办",
                { it.copy(todos = todos, busy = true) },
                lane = null,
                todoPill = true,
                menu = null,
                cards = emptyList(),
            ),
            Row(
                "只有运行中代理",
                {
                    it.copy(
                        process = true,
                        busy = true,
                        agentTree = tree(*runningRoots, running = true),
                        background = runningBg,
                    )
                },
                lane = Strings.chatLaneAgents(2),
                todoPill = false,
                menu = 3,
                cards = listOf(SheetCardKind.AgentTree),
            ),
            Row(
                "两者都有",
                {
                    it.copy(
                        process = true,
                        busy = true,
                        todos = todos,
                        agentTree = tree(*runningRoots, running = true),
                        background = runningBg,
                    )
                },
                lane = Strings.chatLaneAgents(2),
                todoPill = true,
                menu = 3,
                cards = listOf(SheetCardKind.AgentTree),
            ),
            Row(
                "有失败且空闲",
                {
                    it.copy(
                        process = true,
                        agentTree =
                            tree(
                                    ChatAgentTreeRoot(
                                        id = "f",
                                        label = "Probe",
                                        status = "failed",
                                        statusText = "失败",
                                    ),
                                    ChatAgentTreeRoot(
                                        id = "g",
                                        label = "Report",
                                        status = "completed",
                                        statusText = "已完成",
                                    ),
                                    running = false,
                                )
                                .copy(
                                    alertCount = 1,
                                    entry =
                                        AgentTreeEntrySummary(
                                            title = "多代理执行树",
                                            cardSubtitle = "共 2 个节点",
                                            entryEndText = "1 条告警",
                                            entryEndTone = "warning",
                                        ),
                                ),
                        background =
                            BackgroundStatus(hasEntries = true, total = 2, tone = "neutral"),
                    )
                },
                lane = null,
                todoPill = false,
                menu = 2,
                cards = listOf(SheetCardKind.AgentTree),
            ),
            Row(
                "上一轮派过本轮没派",
                {
                    it.copy(
                        process = true,
                        busy = true,
                        agentTree =
                            tree(
                                ChatAgentTreeRoot(
                                    id = "old",
                                    label = "旧审查",
                                    status = "completed",
                                    statusText = "已完成",
                                ),
                                running = false,
                            ),
                        background =
                            BackgroundStatus(hasEntries = true, total = 1, tone = "neutral"),
                    )
                },
                lane = null,
                todoPill = false,
                menu = 1,
                cards = listOf(SheetCardKind.AgentTree),
            ),
            Row(
                "有虚拟屏",
                {
                    it.copy(
                        tasks =
                            listOf(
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
                                ),
                            ),
                        background =
                            BackgroundStatus(hasEntries = true, total = 1, agentsOnly = false),
                    )
                },
                hasScreen = true,
                lane = Strings.chatLaneBackground(1),
                todoPill = false,
                menu = 2,
                cards = listOf(SheetCardKind.Tasks, SheetCardKind.Screen),
            ),
            Row(
                "只有工作流",
                {
                    it.copy(
                        process = true,
                        workflows = listOf(CrewSamples.run),
                        tasks =
                            listOf(
                                BackgroundTask(
                                    id = "wf-1",
                                    type = "local_workflow",
                                    kind = TaskKind.Other,
                                    description = "按清单清理四个仓并审查返修",
                                    command = null,
                                    agentType = null,
                                    toolUseId = "tu-wf",
                                    startedAt = 0L,
                                ),
                            ),
                        background =
                            BackgroundStatus(
                                active = true,
                                running = 2,
                                total = 10,
                                hasEntries = true,
                            ),
                    )
                },
                lane = null,
                todoPill = false,
                menu = 10,
                cards = listOf(SheetCardKind.Workflow),
            ),
            Row(
                "没有标题",
                { it.copy(title = "") },
                lane = null,
                todoPill = false,
                menu = null,
                cards = emptyList(),
            ),
        )

    @Test
    fun entryTable() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("对照表", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        val base = conv.view.state
        for (row in rows) {
            conv.core { row.state(base) }
            val summary =
                buildComposerStatusSummary(conv, hasScreen = row.hasScreen, screenAsleep = false)
            assertEquals("${row.name}：泳道代理胶囊", row.lane, summary.agents?.label)
            assertEquals("${row.name}：泳道待办胶囊", row.todoPill, summary.todos != null)
            assertEquals("${row.name}：菜单「后台与多代理 · N」", row.menu, summary.background?.total)

            val cards =
                if (summary.background == null) emptyList()
                else
                    buildAgentsSheetCards(
                        conv,
                        row.hasScreen
                            .takeIf { it }
                            ?.let { SheetScreen(asleep = false, app = "设置") },
                    )
            assertEquals("${row.name}：抽屉卡片", row.cards, cards.map { it.kind })
            assertEntriesUnique(row.name, cards)
        }
    }

    @Test
    fun workflowCardLeadsToEachRun() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("工作流", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core { it.copy(workflows = listOf(CrewSamples.run)) }
        val single = buildAgentsSheetCards(conv, null).single()
        assertEquals(SheetTarget.Workflow("wf-1"), single.rowTarget)
        assertEquals("审查 3/6", single.subtitle)
        conv.core {
            it.copy(workflows = listOf(CrewSamples.run.copy(id = "wf-2"), CrewSamples.finished))
        }
        val several = buildAgentsSheetCards(conv, null).single()
        assertNull(several.rowTarget)
        assertEquals(
            listOf(SheetTarget.Workflow("wf-2"), SheetTarget.Workflow("wf-1")),
            several.rows.map { it.target },
        )
        assertEquals(CrewSamples.finished.record, several.rows.last().detail)
    }

    @Test
    fun failureOnlyInSheet() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("失败", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        val failedRow = rows.single { it.name == "有失败且空闲" }
        conv.core { failedRow.state(it) }
        assertNull(buildLaneAgentSummary(conv, hasScreen = false, screenAsleep = false))
        val card = buildAgentsSheetCards(conv, null).single()
        assertEquals(listOf("Probe", "Report"), card.rows.map { it.title })
        assertTrue(card.rows.all { it.agent?.active == false })
        assertEquals(StatusTone.Error, card.rows.first().statusTone)
        assertEquals(SheetTarget.AgentTreeBoard, card.footerTarget)
        assertEquals(StatusTone.Warning, card.dotTone)
        assertEquals("1 条告警", card.subtitle)
    }

    @Test
    fun perRootActivityInSheetRows() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("进度", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core { rows.single { r -> r.name == "只有运行中代理" }.state(it) }
        assertEquals(
            "Android Chat Auditor · 检索界面入口",
            buildLaneAgentSummary(conv, false, false)?.activity,
        )
        val details =
            buildAgentsSheetCards(conv, null).single().rows.associate { it.title to it.detail }
        assertEquals("检索界面入口", details["Android Chat Auditor"])
        assertEquals("读取设置页", details["Android Pages Auditor"])
    }

    @Test
    fun endedRootsStayReachableAndPureSwarmStaysSeparate() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("收起", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core { rows.single { r -> r.name == "只有运行中代理" }.state(it) }
        assertEquals(
            listOf("Android Chat Auditor", "Android Pages Auditor", "Windows Hub Auditor"),
            buildAgentsSheetCards(conv, null).single().rows.map { it.title },
        )
        conv.core { s ->
            s.copy(
                agentTree =
                    s.agentTree?.let { t ->
                        t.copy(roots = t.roots.map { it.copy(pureSwarm = it.id == "a") })
                    },
            )
        }
        assertEquals(
            listOf("Android Pages Auditor", "Windows Hub Auditor"),
            buildAgentsSheetCards(conv, null).single().rows.map { it.title },
        )
        conv.core { s ->
            s.copy(
                agentTree =
                    s.agentTree?.let { t ->
                        t.copy(roots = t.roots.map { it.copy(ongoing = false) })
                    },
            )
        }
        val card = buildAgentsSheetCards(conv, null).single()
        assertEquals(
            listOf(SheetTarget.Subagent("b"), SheetTarget.Subagent("c")),
            card.rows.map { it.target },
        )
        assertTrue(card.rows.all { it.agent?.active == false })
        assertEquals(SheetTarget.AgentTreeBoard, card.footerTarget)
    }

    @Test
    fun sheetCardsFollowHubOrder() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("排序", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        val task =
            BackgroundTask(
                id = "t9",
                type = "local_bash",
                kind = TaskKind.Command,
                description = "npm run build",
                command = "npm run build",
                agentType = null,
                toolUseId = null,
                startedAt = 0L,
            )
        fun kinds(order: List<String>): List<SheetCardKind> {
            conv.core {
                it.copy(
                    process = true,
                    agentTree = tree(*runningRoots, running = true),
                    swarm = SwarmState(members = listOf(SwarmMember())),
                    tasks = listOf(task),
                    background = runningBg.copy(order = order),
                )
            }
            return buildAgentsSheetCards(conv, SheetScreen(asleep = false, app = null)).map {
                it.kind
            }
        }
        assertEquals(
            listOf(
                SheetCardKind.Swarm,
                SheetCardKind.AgentTree,
                SheetCardKind.Tasks,
                SheetCardKind.Screen,
            ),
            kinds(listOf("swarm", "tree", "tasks")),
        )
        assertEquals(
            listOf(
                SheetCardKind.AgentTree,
                SheetCardKind.Swarm,
                SheetCardKind.Tasks,
                SheetCardKind.Screen,
            ),
            kinds(emptyList()),
        )
        assertEquals(
            listOf(
                SheetCardKind.Swarm,
                SheetCardKind.AgentTree,
                SheetCardKind.Tasks,
                SheetCardKind.Screen,
            ),
            kinds(listOf("swarm", "tree")),
        )
    }

    @Test
    fun failedTasksStayVisible() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("失败任务", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        fun task(id: String, state: TaskState) =
            BackgroundTask(
                id = id,
                type = "local_bash",
                kind = TaskKind.Command,
                description = "任务 $id",
                command = "make $id",
                agentType = null,
                toolUseId = null,
                startedAt = 0L,
                state = state,
            )
        conv.core {
            it.copy(tasks = listOf(task("a", TaskState.Failed), task("b", TaskState.Completed)))
        }
        val collapsed = buildAgentsSheetCards(conv, null).single()
        assertTrue(collapsed.rows.isEmpty())
        assertEquals(
            "${Strings.tasksEntryFinished(2)} · ${Strings.tasksFailedCount(1)}",
            collapsed.subtitle,
        )
        assertEquals(StatusTone.Error, collapsed.dotTone)

        conv.core {
            it.copy(tasks = listOf(task("c", TaskState.Running), task("a", TaskState.Failed)))
        }
        val open = buildAgentsSheetCards(conv, null).single()
        assertEquals(listOf("任务 c"), open.rows.map { it.title })
        assertEquals("", open.rows.single().status)
        assertEquals(Strings.tasksFailedCount(1), open.subtitle)
        assertEquals(StatusTone.Error, open.dotTone)

        conv.core {
            it.copy(tasks = listOf(task("d", TaskState.Completed)))
        }
        val completedOnly = buildAgentsSheetCards(conv, null).single()
        assertEquals(StatusTone.Neutral, completedOnly.dotTone)

        conv.core {
            it.copy(tasks = listOf(task("e", TaskState.Running).copy(stopping = true)))
        }
        val stoppingOpen = buildAgentsSheetCards(conv, null).single()
        assertEquals(Strings.tasksStopping(), stoppingOpen.rows.single().status)
    }

    @Test
    fun menuItemOpensAgentsTab() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("菜单入口", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core { rows.single { r -> r.name == "只有运行中代理" }.state(it) }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme { ZetaApp(0) }
            }
        }
        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        compose.onNodeWithText(Strings.chatStatusTabAgents(3)).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatSubagent()).assertIsDisplayed()
        compose.onNodeWithText("Android Pages Auditor").assertIsDisplayed()
        compose.onNodeWithText("Windows Hub Auditor").performClick()
        advanceUi()
        compose.onNodeWithText(Strings.commonReading()).assertExists()
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi()
        compose.onNodeWithText("Android Pages Auditor").assertIsDisplayed()

        compose.runOnUiThread {
            conv.core { it.copy(agentTree = null, background = BackgroundStatus()) }
        }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.chatSubagent()).assertCountEquals(0)
    }

    @Test
    fun paginationKeepsWaitingActiveAndOpensOlderAgents() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("排查重连", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        val entries =
            List(27) { i ->
                val ready = i < 6
                ChatAgentTreeRoot(
                    id = "n$i",
                    role = "检查 $i",
                    label = "worker",
                    ongoing = ready,
                    status =
                        when {
                            i == 2 -> "waiting"
                            ready -> "running"
                            else -> "completed"
                        },
                    endedAt = if (ready) 0L else com.dzshzx.zeta.ui.TestNow - i * 60000L,
                )
            }
        conv.core {
            it.copy(
                agentTree = tree(*entries.toTypedArray(), running = true),
                background = runningBg.copy(total = entries.size),
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme { ZetaApp(0) }
            }
        }
        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        compose.onNodeWithText(Strings.chatStatusTabAgents(entries.size)).performClick()
        advanceUi()
        compose.onNodeWithText(Strings.subagentsWaitingCount(1)).assertExists()
        compose.onNodeWithText("检查 4").assertDoesNotExist()
        compose.onNodeWithText("检查 15").assertExists()
        compose.onNodeWithText("检查 16").assertDoesNotExist()
        compose.onAllNodesWithText(Strings.subagentsShowMore())[0].performClick()
        compose.onNodeWithText("检查 5").assertExists()
        compose.onNodeWithText(Strings.subagentsShowMore()).performScrollTo().performClick()
        compose.onNodeWithText("检查 25").assertExists()
        compose.onNodeWithText("检查 26").assertDoesNotExist()
        compose.onNodeWithText(Strings.subagentsShowMore()).performScrollTo().performClick()
        compose.onNodeWithText("检查 26").performScrollTo()
        advanceUi()
        val before = compose.onNodeWithText("检查 25").getUnclippedBoundsInRoot()
        compose.onNodeWithText("检查 26").performClick()
        advanceUi()
        compose.onNodeWithText("检查 26").assertIsDisplayed()
        compose.onNodeWithText(Strings.commonReading()).assertExists()
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi()
        assertEquals(before, compose.onNodeWithText("检查 25").getUnclippedBoundsInRoot())
        compose.onNodeWithText("检查 25").assertIsDisplayed()
    }

    private fun assertEntriesUnique(name: String, cards: List<SheetCard>) {
        val targets = mutableListOf<SheetTarget>()
        for (card in cards) {
            assertNotEquals("$name：${card.kind} 标题与副标题重复", card.title, card.subtitle)
            if (card.rows.isNotEmpty()) {
                assertNull("$name：${card.kind} 有子项时顶部只是标题、不可点", card.rowTarget)
                assertTrue("$name：${card.kind} 底部只保留一个「进入……」", card.footerTarget != null)
            } else {
                assertTrue("$name：${card.kind} 整行可点", card.rowTarget != null)
                assertNull("$name：${card.kind} 整行可点时没有底部入口", card.footerTarget)
            }
            card.rowTarget?.let(targets::add)
            card.footerTarget?.let(targets::add)
            card.rows.forEach { row ->
                assertNotEquals("$name：${row.title} 子项标题与副标题重复", row.title, row.detail)
                targets += row.target
            }
        }
        assertEquals("$name：每个入口只出现一次、去处唯一：$targets", targets.size, targets.toSet().size)
    }
}
