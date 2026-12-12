package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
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

/**
 * 「对话状态 × 入口」对照表（与 Go 的 hub/chat/entry_table_test.go 同一组状态）。每行一个对话状态，核对泳道、「⋮」菜单项「后台与多代理 · N」、抽屉各卡片：
 * 每个入口只出现一次、去处唯一，标题与副标题不重复。
 */
class ChatEntryTableTest : ComposeUiTest() {
    private data class Row(
        val name: String,
        val state: (ConvState) -> ConvState,
        val hasScreen: Boolean = false,
        /** 泳道代理胶囊的字；null 表示没有代理胶囊。 */
        val lane: String?,
        /** 泳道是否有待办胶囊。 */
        val todoPill: Boolean,
        /** 「⋮」菜单与抽屉标题的 N；null 表示菜单里没有这一项。 */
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

    /** 工作流在抽屉里：一次时整行直达，几次时逐行各自直达；行里写此刻的阶段或最后的结果。 */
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

    /** 失败只在抽屉里显示，泳道不显示：根节点都结束了时执行树卡片收成一行，圆点是告警色，副标题带告警数。 */
    @Test
    fun failureOnlyInSheet() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("失败", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        val failedRow = rows.single { it.name == "有失败且空闲" }
        conv.core { failedRow.state(it) }
        assertNull(buildLaneAgentSummary(conv, hasScreen = false, screenAsleep = false))
        val card = buildAgentsSheetCards(conv, null).single()
        assertTrue("结束了的根节点不逐行列出", card.rows.isEmpty())
        assertEquals(SheetTarget.AgentTreeBoard, card.rowTarget)
        assertEquals(StatusTone.Warning, card.dotTone)
        assertEquals("共 2 个节点 · 1 条告警", card.subtitle)
    }

    /** 只有代理时泳道那句当前在做的事来自中枢；抽屉里每个根节点各带自己的进度句。 */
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

    /** 抽屉只逐行列出中枢标成还没完的根节点（已完成、出错、被结束的进看板看）；都结束了卡片收成一行。 */
    @Test
    fun endedRootsLeaveSheetRows() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("收起", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core { rows.single { r -> r.name == "只有运行中代理" }.state(it) }
        assertEquals(
            listOf("Android Chat Auditor", "Android Pages Auditor"),
            buildAgentsSheetCards(conv, null).single().rows.map { it.title },
        )
        // 中枢标成只是工作板成员的根节点归工作板，即使还没完也不在执行树卡片里
        conv.core { s ->
            s.copy(
                agentTree =
                    s.agentTree?.let { t ->
                        t.copy(roots = t.roots.map { it.copy(pureSwarm = it.id == "a") })
                    },
            )
        }
        assertEquals(
            listOf("Android Pages Auditor"),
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
        assertTrue(card.rows.isEmpty())
        assertEquals(SheetTarget.AgentTreeBoard, card.rowTarget)
        assertNull(card.footerTarget)
    }

    /** 执行树、工作板、后台任务三张卡片只按中枢给的顺序（新开始的在上）；中枢还没给时按固定先后，虚拟屏固定在最后。 */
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
        // 顺序里没有的卡片（几份状态没同时到齐）接在后面，不消失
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

    /** 结束的后台任务不再逐行列出，但失败的个数带在标题下、圆点是出错色；还有在跑的时只列在跑的。 */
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
        assertEquals(Strings.tasksFailedCount(1), open.subtitle)
        assertEquals(StatusTone.Error, open.dotTone)
    }

    /** 「⋮」菜单项「后台与多代理 · N」：有后台入口时才有，N 是总数；点击打开抽屉的后台页签。 */
    @Test
    fun menuItemOpensAgentsTab() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("菜单入口", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core { rows.single { r -> r.name == "只有运行中代理" }.state(it) }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) { ZetaApp(0) }
            }
        }
        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        compose.onNodeWithText(Strings.chatStatusTabAgents(3)).performClick()
        compose.waitForIdle()
        // 抽屉标题与菜单项同一个 N；后台页签里是执行树卡片的子项行。
        compose.onNodeWithText(Strings.chatStatusTabAgents(3)).assertIsDisplayed()
        compose.onNodeWithText("Android Pages Auditor").assertIsDisplayed()

        compose.runOnUiThread {
            conv.core { it.copy(agentTree = null, background = BackgroundStatus()) }
        }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.chatStatusTabAgents(3)).assertCountEquals(0)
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
