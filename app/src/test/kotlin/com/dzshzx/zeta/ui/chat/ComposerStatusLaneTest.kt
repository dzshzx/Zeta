package com.dzshzx.zeta.ui.chat

import android.graphics.PixelFormat
import android.media.ImageReader
import android.os.HandlerThread
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasProgressBarRangeInfo
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.conv.AgentTreeEntrySummary
import com.dzshzx.zeta.core.conv.BackgroundStatus
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.conv.TurnActivity
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.AppPage
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.PageStack
import com.dzshzx.zeta.ui.PageStackHost
import com.dzshzx.zeta.ui.TestNow
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.newFakeScreen
import com.dzshzx.zeta.ui.settings.harnessBadge
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Scaffold

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ComposerStatusLaneTest : ComposeUiTest() {
    @Test
    fun coveredAgentDockKeepsItsRowsUntilVisibleAgain() {
        val runtime = Fixtures.readyRuntime(app)
        var covered by mutableStateOf(false)
        var revision by mutableStateOf(1)
        var lastRead = 0
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    CompositionLocalProvider(LocalPageOccluded provides covered) {
                        AgentDock(
                            LaneAgentSummary("代理", "", StatusTone.Running, false, 1, true),
                            true,
                            {},
                            {},
                            Modifier,
                        ) {
                            lastRead = revision
                            emptyList()
                        }
                    }
                }
            }
        }
        compose.runOnIdle {
            assertEquals(1, lastRead)
            covered = true
        }
        compose.runOnIdle { revision = 2 }
        compose.runOnIdle {
            assertEquals(1, lastRead)
            covered = false
        }
        compose.runOnIdle { assertEquals(2, lastRead) }
    }

    @Test
    fun agentDockShowsCollapsedActivityAndExpandedDetail() {
        val runtime = Fixtures.readyRuntime(app)
        var expanded by mutableStateOf(false)
        val rows =
            listOf(
                SheetRow(
                    title = "调研子代理",
                    detail = "正在排查 SQLite WAL 读取",
                    status = "运行中",
                    statusTone = StatusTone.Running,
                    target = SheetTarget.Subagent("s1"),
                    agent =
                        AgentTiming(
                            "s1",
                            active = true,
                            waiting = false,
                            startedAt = TestNow,
                            endedAt = 0L,
                        ),
                    fullStatus = "运行中",
                ),
            )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    AgentDock(
                        LaneAgentSummary(
                            "1 个代理",
                            "读取 convdb.go",
                            StatusTone.Running,
                            false,
                            1,
                            true,
                        ),
                        expanded,
                        onToggle = { expanded = !expanded },
                        onAll = {},
                        modifier = Modifier,
                    ) {
                        rows
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("1 个代理").assertIsDisplayed()
        compose.onNodeWithText("读取 convdb.go").assertIsDisplayed()
        compose.onAllNodesWithText("正在排查 SQLite WAL 读取").assertCountEquals(0)

        compose.runOnIdle { expanded = true }
        compose.waitForIdle()
        compose.onNodeWithText("调研子代理").assertIsDisplayed()
        compose.onNodeWithText("正在排查 SQLite WAL 读取").assertIsDisplayed()
        compose.onAllNodesWithText("读取 convdb.go").assertCountEquals(0)
    }

    @Test
    fun todoProgressFractionMatchesPositionOverTotal() {
        assertEquals(0f, todoProgressFraction(0, 0), 0.0001f)
        assertEquals(0.2f, todoProgressFraction(1, 5), 0.0001f)
        assertEquals(0.6f, todoProgressFraction(3, 5), 0.0001f)
        assertEquals(1f, todoProgressFraction(5, 5), 0.0001f)
    }

    @Test
    fun progressRingMatchesInProgressPositionAndOpensStatusSheet() {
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
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat(
            "待办进度验证",
            listOf(UserItem("u1", "开始"), AnswerItem("a1", "执行中", streaming = false)),
        )
        runtime.conversations.current.core { it.copy(todos = inProgress, busy = true) }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        compose.onNodeWithText("3/5", useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithText("正在做阶段三", useUnmergedTree = true).assertIsDisplayed()
        compose
            .onNode(hasProgressBarRangeInfo(ProgressBarRangeInfo(0.6f, 0f..1f)))
            .assertIsDisplayed()

        compose
            .onNodeWithContentDescription(
                Strings.chatTodoA11y(
                    inProgress.done,
                    inProgress.total,
                    inProgress.current!!.activeFormSaid(),
                ),
            )
            .performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatStatusTabTodos(3, 5)).assertIsDisplayed()
        compose.onAllNodesWithText(Strings.chatStatusTodoInProgress()).assertCountEquals(0)
        compose.onNodeWithContentDescription(Strings.chatStatusTodoInProgress()).assertIsDisplayed()
        compose.onAllNodesWithText("正在做阶段三", useUnmergedTree = true).assertCountEquals(2)
        compose.onNodeWithText("阶段一").assertIsDisplayed()
    }

    @Test
    fun completedListHidesLaneEvenWhileBusy() {
        val done =
            TodoList(
                listOf(
                    TodoEntry("0", "第一项", "第一项", TodoStatus.Completed),
                    TodoEntry("1", "第二项", "第二项", TodoStatus.Completed),
                ),
            )
        val runtime = Fixtures.readyRuntime(app)
        runtime.conversations.current.core { it.copy(todos = done, busy = true) }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    val listState = rememberLazyListState()
                    val follow = rememberFollowBottom(listState, following = true)
                    ComposerStatusLane(
                        conversation = runtime.conversations.current,
                        follow = follow,
                        flow = ChatFlowState(),
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onAllNodesWithText("2/2").assertCountEquals(0)
        compose.onAllNodesWithText(Strings.chatTodoAllDone()).assertCountEquals(0)
    }

    @Test
    fun untitledFirstTurnKeepsLiveSubtitleAndElapsedTimer() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("", listOf(UserItem("u1", "开始排查")))
        val conv = runtime.conversations.current
        conv.core {
            it.copy(
                busy = true,
                turnActivity =
                    TurnActivity(
                        kind = "tool",
                        prominent = true,
                        text = "正在运行探针",
                        startedAt = TestNow - 12_000L,
                    ),
            )
        }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        val headerTitle = "${Harnesses.shortTitle(conv.harness)} · ${conv.shownModelName}"
        val elapsedText = " · ${formatElapsed(12_000L)}"
        compose.onNodeWithText(headerTitle).assertIsDisplayed()
        compose.onNodeWithText("正在运行探针").assertIsDisplayed()
        compose.onNodeWithText(elapsedText).assertIsDisplayed()
        assertTrue(
            "无标题首轮实时副标题不应被顶栏裁切",
            compose.onNodeWithText("正在运行探针").getBoundsInRoot().height >= 10.dp,
        )

        compose.runOnUiThread { conv.core { it.copy(busy = false, turnActivity = null) } }
        compose.waitForIdle()
        compose.onAllNodesWithText("正在运行探针").assertCountEquals(0)
        compose.onNodeWithText(headerTitle).assertIsDisplayed()
    }

    @Test
    fun promptArrivalAndOpenPaneSuppressStatusSheetAndAgentDisplayViewer() {
        val todos =
            TodoList(
                listOf(
                    TodoEntry("0", "第一项", "第一项", TodoStatus.Completed),
                    TodoEntry("1", "第二项", "正在做第二项", TodoStatus.InProgress),
                ),
            )
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("互斥验证", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core { it.copy(todos = todos, busy = true) }
        var paneOpen by mutableStateOf(false)

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        paneOpen = paneOpen,
                    )
                }
            }
        }
        compose.waitForIdle()

        compose
            .onNodeWithContentDescription(
                Strings.chatTodoA11y(todos.done, todos.total, todos.current!!.activeFormSaid()),
            )
            .performClick()
        advanceUi()
        compose.onNodeWithText(Strings.chatStatusTabTodos(2, 2)).assertIsDisplayed()
        compose.onNodeWithText("第一项").assertIsDisplayed()

        compose.runOnUiThread { paneOpen = true }
        advanceUi()
        compose.onAllNodesWithText(Strings.chatStatusTabTodos(2, 2)).assertCountEquals(0)
        compose.runOnUiThread { paneOpen = false }
        advanceUi()
        compose.onNodeWithText(Strings.chatStatusTabTodos(2, 2)).assertIsDisplayed()

        val prompt =
            PermissionRequest(
                requestId = "perm-1",
                toolName = "Bash",
                input = JsonObject(emptyMap()),
            )
        compose.runOnUiThread { conv.core { it.copy(prompts = listOf(prompt)) } }
        advanceUi()
        compose.onNodeWithText(Strings.composerAllowTitle()).assertIsDisplayed()
        compose.onAllNodesWithText(Strings.chatStatusTabTodos(2, 2)).assertCountEquals(0)
        compose.onAllNodesWithText("第一项").assertCountEquals(0)

        val worker = HandlerThread("lane-test-screen").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        val screen = newFakeScreen(reader, worker)
        try {
            compose.runOnUiThread {
                conv.core { it.copy(prompts = emptyList(), todos = null) }
                conv.phone.slot.agentDisplay = screen
                conv.phone.slot.agentDisplayApp = "设置"
            }
            advanceUi()
            compose
                .onNode(hasContentDescription(Strings.chatLaneBackground(1), substring = true))
                .performClick()
            advanceUi()
            compose.onNodeWithText(Strings.chatAgentDisplay()).performClick()
            advanceUi()
            compose.onNodeWithText(Strings.chatCloseAgentDisplay()).assertIsDisplayed()

            compose.runOnUiThread { conv.core { it.copy(prompts = listOf(prompt)) } }
            advanceUi()
            compose.onNodeWithText(Strings.composerAllowTitle()).assertIsDisplayed()
            compose.onAllNodesWithText(Strings.chatCloseAgentDisplay()).assertCountEquals(0)
        } finally {
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun laneFollowsHubBackgroundToneAndCount() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("告警优先级", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core {
            it.copy(
                process = true,
                background =
                    BackgroundStatus(active = true, running = 3, rest = 1, tone = "warning"),
            )
        }
        val summary = buildLaneAgentSummary(conv, hasScreen = false, screenAsleep = false)
        assertEquals(StatusTone.Warning, summary?.tone)
        assertFalse(summary!!.breathing)
        assertEquals(Strings.chatLaneAgents(1), summary.label)

        conv.core { it.copy(background = BackgroundStatus(hasEntries = true, total = 3)) }
        assertEquals(null, buildLaneAgentSummary(conv, hasScreen = false, screenAsleep = false))
    }

    @Test
    fun asleepVirtualScreenKeepsLaneAndAddsToTotal() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("休眠虚拟屏与空闲节点", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core {
            it.copy(
                agentTree =
                    ChatAgentTree(
                        hasNonSwarm = true,
                        totalNodes = 3,
                        roots = listOf(ChatAgentTreeRoot(id = "r1")),
                    ),
                background = BackgroundStatus(hasEntries = true, total = 3),
            )
        }
        val lane = buildLaneAgentSummary(conv, hasScreen = true, screenAsleep = true)
        assertEquals(1, lane?.count)
        assertEquals(Strings.chatLaneBackground(1), lane?.label)
        assertEquals(StatusTone.Neutral, lane?.tone)
        assertEquals(4, buildBackgroundEntries(conv, hasScreen = true)?.total)
        assertEquals(3, buildBackgroundEntries(conv, hasScreen = false)?.total)
    }

    @Test
    fun laneShownKeepsHeaderSubtitleQuietAndScreenOnlyLaneNamesApp() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("排查断连", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        val live =
            TurnActivity(
                kind = "tool",
                prominent = true,
                text = "正在运行探针",
                startedAt = TestNow - 5_000L,
            )
        conv.core { it.copy(busy = true, process = true, turnActivity = live) }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }
        advanceUi()
        compose.onNodeWithText("正在运行探针").assertIsDisplayed()

        val worker = HandlerThread("lane-header-screen").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        val screen = newFakeScreen(reader, worker)
        try {
            compose.runOnUiThread {
                conv.phone.slot.agentDisplay = screen
                conv.phone.slot.agentDisplayApp = "计算器"
            }
            advanceUi()
            compose
                .onNodeWithText(Strings.chatLaneBackground(1), useUnmergedTree = true)
                .assertIsDisplayed()
            compose.onNodeWithText("计算器", useUnmergedTree = true).assertIsDisplayed()
            compose.onAllNodesWithText("正在运行探针").assertCountEquals(0)

            compose.runOnUiThread { conv.core { it.copy(busy = false, turnActivity = null) } }
            advanceUi()
            val subtitle =
                listOfNotNull(
                        runtime.deviceSettings.backendName(conv.backend),
                        harnessBadge(conv.harness),
                        conv.shownModelName,
                    )
                    .joinToString(" · ")
            compose.onAllNodesWithText(subtitle).assertCountEquals(0)

            compose.runOnUiThread { conv.phone.slot.agentDisplay = null }
            advanceUi()
            compose.onNodeWithText(subtitle).assertIsDisplayed()
        } finally {
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun swarmSectionCardShowsRemoteUnsupported() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("远端协同", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core {
            it.copy(
                busy = true,
                process = true,
                activeTasks = 1,
                swarm = SwarmState(title = "远端协同", remoteUnsupported = true),
                background =
                    BackgroundStatus(active = true, running = 1, rest = 1, hasEntries = true),
            )
        }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold { _ ->
                        ComposerStatusSheet(
                            show = true,
                            initialTab = StatusSheetTab.Agents,
                            conversation = conv,
                            onOpen = {},
                            onDismissRequest = {},
                        )
                    }
                }
            }
        }
        advanceUi()

        compose.onNodeWithText("远端协同").assertIsDisplayed()
        compose.onNodeWithText(Strings.tasksSwarmRemoteShort()).assertIsDisplayed()
    }

    @Test
    fun statusSheetAgentGroupsAndTasksDeduplicateRedundantStates() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("去重检查", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core {
            it.copy(
                busy = true,
                process = true,
                agentTree =
                    ChatAgentTree(
                        hasNonSwarm = true,
                        totalNodes = 5,
                        activeCount = 2,
                        roots =
                            listOf(
                                ChatAgentTreeRoot(
                                    id = "r-run",
                                    role = "无时间戳运行代理",
                                    statusText = "运行中",
                                    ongoing = true,
                                ),
                                ChatAgentTreeRoot(
                                    id = "r-wait",
                                    role = "等待确认代理",
                                    waiting = true,
                                    groupStatusText = "等待中",
                                    statusText = "等待中",
                                    ongoing = true,
                                ),
                                ChatAgentTreeRoot(
                                    id = "r-done",
                                    role = "无时间戳完成代理",
                                    statusText = "已完成",
                                    ongoing = false,
                                ),
                                ChatAgentTreeRoot(
                                    id = "r-stale",
                                    role = "残留状态代理",
                                    statusText = "运行中",
                                    ongoing = false,
                                ),
                                ChatAgentTreeRoot(
                                    id = "r-fail",
                                    role = "失败代理",
                                    groupStatusText = "失败",
                                    statusText = "失败",
                                    ongoing = false,
                                ),
                            ),
                    ),
                tasks =
                    listOf(
                        com.dzshzx.zeta.core.BackgroundTask(
                            id = "t-run",
                            type = "local_bash",
                            kind = com.dzshzx.zeta.core.TaskKind.Command,
                            description = "持续构建",
                            command = "npm run watch",
                            agentType = null,
                            toolUseId = null,
                            startedAt = TestNow - 5_000L,
                            state = com.dzshzx.zeta.core.TaskState.Running,
                        ),
                        com.dzshzx.zeta.core.BackgroundTask(
                            id = "t-stop",
                            type = "local_bash",
                            kind = com.dzshzx.zeta.core.TaskKind.Command,
                            description = "停止中任务",
                            command = "sleep 60",
                            agentType = null,
                            toolUseId = null,
                            startedAt = TestNow - 5_000L,
                            state = com.dzshzx.zeta.core.TaskState.Running,
                            stopping = true,
                        ),
                    ),
                background =
                    BackgroundStatus(active = true, running = 2, total = 7, hasEntries = true),
            )
        }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold { _ ->
                        ComposerStatusSheet(
                            show = true,
                            initialTab = StatusSheetTab.Agents,
                            conversation = conv,
                            onOpen = {},
                            onDismissRequest = {},
                        )
                    }
                }
            }
        }
        advanceUi()

        compose.onNodeWithText("无时间戳运行代理").assertIsDisplayed()
        compose.onNodeWithText("等待确认代理").assertIsDisplayed()
        compose.onNodeWithText(CoreStrings.agentTreeStatusWaiting()).assertIsDisplayed()
        compose.onNodeWithText("无时间戳完成代理").assertIsDisplayed()
        compose.onNodeWithText("失败代理").assertIsDisplayed()
        compose.onNodeWithText(Strings.tasksStateFailed()).assertIsDisplayed()

        compose.onAllNodesWithText(Strings.tasksStateRunning()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.chatWorking()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.tasksStateCompleted()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.tasksStateEnded()).assertCountEquals(0)

        compose.onNodeWithText("持续构建").assertIsDisplayed()
        compose.onNodeWithText("停止中任务").assertIsDisplayed()
        compose.onAllNodesWithText(Strings.tasksStopping()).assertCountEquals(1)
    }

    @Test
    fun statusSheetTodoTabAlignsMultiLineMarkToFirstLineAndKeepsTabGap() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("待办排布", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        val longActive = "正在逐项核对远端多台主机的系统安全补丁、容器服务运行状态、磁盘空间余量与跨节点网络连通性"
        val todos =
            TodoList(
                entries =
                    listOf(
                        TodoEntry(
                            key = "todo-1",
                            content = "核对系统补丁",
                            activeForm = longActive,
                            status = TodoStatus.InProgress,
                        ),
                        TodoEntry(
                            key = "todo-2",
                            content = "待执行下一项",
                            activeForm = "正在执行下一项",
                            status = TodoStatus.Pending,
                        ),
                    ),
            )
        conv.core {
            it.copy(
                busy = true,
                process = true,
                todos = todos,
                background =
                    BackgroundStatus(active = true, running = 1, total = 1, hasEntries = true),
            )
        }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold { _ ->
                        ComposerStatusSheet(
                            show = true,
                            initialTab = StatusSheetTab.Todos,
                            conversation = conv,
                            onOpen = {},
                            onDismissRequest = {},
                        )
                    }
                }
            }
        }
        advanceUi()

        val tabBounds = compose.onNodeWithText(Strings.chatStatusTabTodos(1, 2)).getBoundsInRoot()
        val markBounds =
            compose
                .onNodeWithContentDescription(Strings.chatStatusTodoInProgress())
                .getBoundsInRoot()
        val labelBounds = compose.onNodeWithText(longActive).getBoundsInRoot()

        assertTrue("长待办文案应换行显示多行：${labelBounds.height}", labelBounds.height > 32.dp)
        val markCenterY = (markBounds.top + markBounds.bottom) / 2
        val labelCenterY = (labelBounds.top + labelBounds.bottom) / 2
        assertTrue(
            "多行待办状态图标应相对首行居中而非紧贴首行顶边（markTop=${markBounds.top}, labelTop=${labelBounds.top}）",
            markBounds.top > labelBounds.top,
        )
        assertTrue(
            "多行待办状态图标应与首行居中对齐，而非压在整段中线（mark=$markCenterY, textCenter=$labelCenterY）",
            markCenterY < labelCenterY,
        )
        assertTrue(
            "标签栏与待办内容行之间应留出 12dp 块间距（tabBottom=${tabBounds.bottom}, labelTop=${labelBounds.top}）",
            labelBounds.top - tabBounds.bottom >= 30.dp,
        )
        compose.onNodeWithText("待执行下一项").assertIsDisplayed()
    }

    @Test
    fun statusLaneExpandsUnderLargeFontWithoutClipping() {
        sideBySideLane(lane = 1, fontScale = 2f)

        val laneBounds = compose.onNodeWithTag(SideBySideLaneTag).getBoundsInRoot()
        val todoTextBounds = compose.onNodeWithText("1/2", useUnmergedTree = true).getBoundsInRoot()
        val badgeBounds = compose.onNodeWithTag(LaneAgentBadgeTag).getBoundsInRoot()
        assertTrue(
            "2x 大字号下状态泳道胶囊应自适应撑高超过 36dp：${laneBounds.height}",
            laneBounds.height > 36.dp,
        )
        assertTrue("2x 大字号下待办文字不应超出泳道裁切", todoTextBounds.height <= laneBounds.height)
        assertTrue("2x 大字号下代理标记不应超出泳道", badgeBounds.height <= laneBounds.height)
        assertEquals("2x 大字号下代理标记仍是正圆", badgeBounds.width, badgeBounds.height)
    }

    @Test
    fun sideBySideAgentBadgeSitsRightOfTodosAsCircleWithCountOnly() {
        val flow = ChatFlowState()
        val conv = sideBySideLane(lane = 2, flow = flow)
        for ((lane, shown) in listOf(2 to "2", 12 to "12", 150 to "99")) {
            conv.core { it.copy(background = it.background.copy(running = lane, rest = lane)) }
            flow.dismiss()
            compose.waitForIdle()

            val badge = compose.onNodeWithTag(LaneAgentBadgeTag)
            val badgeBounds = badge.getBoundsInRoot()
            val todoBounds = compose.onNodeWithText("1/2", useUnmergedTree = true).getBoundsInRoot()
            assertTrue("代理标记应在待办右侧（$lane）", badgeBounds.left >= todoBounds.right)
            assertEquals("代理标记应是正圆（$lane）", badgeBounds.width, badgeBounds.height)
            assertEquals(36.dp, badgeBounds.height)
            compose.onNodeWithText(shown, useUnmergedTree = true).assertIsDisplayed()
            compose
                .onAllNodesWithText(Strings.chatLaneAgents(lane), substring = true)
                .assertCountEquals(0)
            val digitBounds =
                compose.onNodeWithText(shown, useUnmergedTree = true).getBoundsInRoot()
            assertTrue(
                "数字不应超出圆（$lane）",
                digitBounds.left >= badgeBounds.left && digitBounds.right <= badgeBounds.right,
            )
            compose
                .onNodeWithContentDescription(
                    Strings.chatLaneAgentsA11y(Strings.chatLaneAgents(lane)),
                )
                .assertExists()

            badge.performClick()
            compose.waitForIdle()
            assertEquals(ChatOverlay.StatusSheet(StatusSheetTab.Agents), flow.overlay)
        }
    }

    private fun sideBySideLane(
        lane: Int,
        fontScale: Float = 1f,
        flow: ChatFlowState = ChatFlowState(),
    ): Conversation {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("并排泳道", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        val todos =
            TodoList(
                listOf(
                    TodoEntry("0", "阶段一", "正在做阶段一", TodoStatus.InProgress),
                    TodoEntry("1", "阶段二", "阶段二", TodoStatus.Pending),
                ),
            )
        conv.core {
            it.copy(
                busy = true,
                process = true,
                activeTasks = lane,
                todos = todos,
                background =
                    BackgroundStatus(
                        active = true,
                        running = lane,
                        rest = lane,
                        tone = "running",
                        agentsOnly = true,
                    ),
                agentTree =
                    ChatAgentTree(
                        hasNonSwarm = true,
                        totalNodes = 1,
                        activeCount = 1,
                        roots = listOf(ChatAgentTreeRoot(id = "r1")),
                    ),
            )
        }
        compose.setContent {
            ZetaTheme {
                val base = LocalDensity.current
                CompositionLocalProvider(
                    LocalDensity provides Density(base.density, fontScale = fontScale),
                ) {
                    ProvideAppModules(runtime) {
                        Box(Modifier.width(340.dp)) {
                            val listState = rememberLazyListState()
                            val follow = rememberFollowBottom(listState, following = true)
                            ComposerStatusLane(
                                conversation = conv,
                                follow = follow,
                                flow = flow,
                                modifier = Modifier.testTag(SideBySideLaneTag),
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        return conv
    }

    @Test
    fun dualCapsulesShowTodosAndRunningAgentTreeWhileFollowing() {
        val (runtime, _) = coexistRuntimeAndTodos()
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }
        advanceUi()
        compose.onNodeWithText("3/4", substring = true, useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithTag(LaneAgentBadgeTag).assertIsDisplayed()
        compose.onAllNodesWithText("正在复跑探针", substring = true).assertCountEquals(0)
    }

    @Test
    fun scrollingUpHidesTodoCapsuleAndShowsScrollToBottom() {
        val (runtime, _) = coexistRuntimeAndTodos()
        compose.mainClock.autoAdvance = false
        try {
            compose.setContent {
                ProvideAppModules(runtime) {
                    ZetaTheme {
                        ChatScreen(
                            onOpenPane = {},
                            onOpenSettings = {},
                        )
                    }
                }
            }
            advanceUi()
            compose.mainClock.autoAdvance = true
            try {
                compose.onAllNodes(hasScrollToIndexAction()).onFirst().performTouchInput {
                    swipeDown()
                }
            } finally {
                compose.mainClock.autoAdvance = false
            }
            advanceUi()
            compose.onAllNodesWithText("3/4", useUnmergedTree = true).assertCountEquals(0)
            compose.onNodeWithContentDescription(Strings.chatScrollToBottom()).assertIsDisplayed()
        } finally {
            compose.mainClock.autoAdvance = true
        }
    }

    @Test
    fun tappingTodoCapsuleOpensStatusSheetWithAgentTreeEntryAndTodos() {
        val (runtime, todos) = coexistRuntimeAndTodos()
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }
        advanceUi()
        compose
            .onNodeWithContentDescription(
                Strings.chatTodoA11y(todos.done, todos.total, todos.current!!.activeFormSaid()),
            )
            .performClick()
        advanceUi()
        compose.onNodeWithText("汇总三路对抗代理原始发现").assertIsDisplayed()
        compose.onAllNodesWithText(Strings.chatStatusOpenAgentTree()).assertCountEquals(0)
        compose.onNodeWithText("合并同源根因并输出终稿").assertIsDisplayed()
    }

    @Test
    fun statusSheetStaysMountedAndIsolatedAcrossSubagentPageOcclusion() {
        val (runtime, _) = coexistRuntimeAndTodos()
        val conv = runtime.conversations.current
        val stack = PageStack()
        var showSheet by mutableStateOf(true)
        var dismissCount by mutableIntStateOf(0)

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Box(Modifier.fillMaxSize()) {
                        ProvidePageOcclusion(
                            occluded = { stack.occludesUnderlying },
                            isolateNavigation = { stack.hasVisiblePages },
                        ) {
                            Scaffold { _ ->
                                ComposerStatusSheet(
                                    show = showSheet,
                                    initialTab = StatusSheetTab.Agents,
                                    conversation = conv,
                                    onOpen = { target ->
                                        if (target is SheetTarget.Subagent) {
                                            stack.open(AppPage.Subagent(conv.key, target.id))
                                        }
                                    },
                                    onDismissRequest = {
                                        dismissCount++
                                        showSheet = false
                                    },
                                )
                            }
                        }
                        BackHandler(enabled = stack.hasVisiblePages) {
                            if (stack.any) stack.pop()
                        }
                        PageStackHost(stack) {
                            Box(Modifier.fillMaxSize().background(Color.White))
                        }
                    }
                }
            }
        }
        advanceUi()

        compose.onNodeWithText("Go Hub & SSH Transport Adversary").assertIsDisplayed()

        // 点击子代理行推入子代理页，等待进场静止触发底层遮挡
        compose.onNodeWithText("Go Hub & SSH Transport Adversary").performClick()
        advanceUi()
        assertEquals(
            listOf<AppPage>(AppPage.Subagent(conv.key, "node-go-hub-ssh")),
            stack.pages,
        )
        assertTrue("子代理页进场静止后应标记遮挡底层", stack.occludesUnderlying)

        compose.onAllNodesWithText("Go Hub & SSH Transport Adversary").assertCountEquals(0)
        compose
            .onAllNodesWithText("Go Hub & SSH Transport Adversary", useUnmergedTree = true)
            .assertCountEquals(1)
        conv.core { state ->
            val tree = requireNotNull(state.agentTree)
            state.copy(
                agentTree =
                    tree.copy(
                        roots = tree.roots.map { it.copy(label = "遮挡期间变更的代理", role = "遮挡期间变更的代理") },
                    ),
            )
        }
        advanceUi()
        compose.onAllNodesWithText("遮挡期间变更的代理", useUnmergedTree = true).assertCountEquals(0)
        compose.onAllNodesWithText("Go Hub & SSH Transport Adversary").assertCountEquals(0)
        compose
            .onAllNodesWithText("Go Hub & SSH Transport Adversary", useUnmergedTree = true)
            .assertCountEquals(1)

        // 按返回键应只关闭前景子代理页，底层状态抽屉不得抢占返回键也不得被关闭
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi()
        assertEquals("返回应先退出子代理页", emptyList<AppPage>(), stack.pages)
        assertFalse("退出子代理页后应解除遮挡", stack.occludesUnderlying)
        assertEquals("子代理页覆盖期间底层面板不得抢占返回键", 0, dismissCount)
        assertTrue("返回后状态抽屉应保持打开", showSheet)
        compose.onNodeWithText("遮挡期间变更的代理").assertIsDisplayed()

        // 回到聊天页后再次按返回键，才交给状态抽屉收起
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi()
        assertEquals("返回聊天页后返回键应归还状态抽屉", 1, dismissCount)
        assertFalse("状态抽屉应正常关闭", showSheet)
    }

    private fun coexistRuntimeAndTodos(): Pair<ZetaRuntime, TodoList> {
        val sampleTodos =
            TodoList(
                listOf(
                    TodoEntry(
                        key = "todo-1",
                        content = "汇总三路对抗代理原始发现",
                        activeForm = "正在汇总三路对抗代理原始发现",
                        status = TodoStatus.Completed,
                    ),
                    TodoEntry(
                        key = "todo-2",
                        content = "复跑第 1、2 路探针核对输出",
                        activeForm = "正在复跑第 1、2 路探针核对输出",
                        status = TodoStatus.Completed,
                    ),
                    TodoEntry(
                        key = "todo-3",
                        content = "主会话逐条复跑核验发现",
                        activeForm = "主会话逐条复跑核验发现",
                        status = TodoStatus.InProgress,
                    ),
                    TodoEntry(
                        key = "todo-4",
                        content = "合并同源根因并输出终稿",
                        activeForm = "正在合并同源根因并输出终稿",
                        status = TodoStatus.Pending,
                    ),
                ),
            )
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat(
            "Fixing Tailscale Background Tunnel Drops",
            listOf(
                UserItem(
                    "u1",
                    "排查 Android 退后台 15 分钟后 Tailscale 隧道断连的根因，分三路对抗代理并行核查：Doze 生命周期、本地转发与心跳、Go 中枢与 SSH 传输。",
                ),
                WorkItem(
                    "w1",
                    listOf(
                        ToolStep(
                            id = "s1",
                            name = "Agent",
                            input = buildJsonObject { put("description", "Android 生命周期与闹钟") },
                            status = ToolStatus.Success,
                            result = "ok",
                            look = ToolLook("agent", "派生对抗代理 · Android Doze"),
                        ),
                        ToolStep(
                            id = "s2",
                            name = "Agent",
                            input = buildJsonObject { put("description", "本地转发与心跳") },
                            status = ToolStatus.Success,
                            result = "ok",
                            look = ToolLook("agent", "派生对抗代理 · 本地端口与心跳"),
                        ),
                        ToolStep(
                            id = "s3",
                            name = "Agent",
                            input = buildJsonObject { put("description", "Go 中枢与 SSH 传输") },
                            status = ToolStatus.Success,
                            result = "ok",
                            look = ToolLook("agent", "派生对抗代理 · Go Hub & SSH"),
                        ),
                    ),
                ),
                AnswerItem(
                    "a1",
                    "三路对抗代理已各自交卷：\n\n" +
                        "- 第 1 路（Android 生命周期与闹钟）交回 7 条带实跑测试的发现，指出部分场景未在休眠唤醒窗补齐状态同步。\n" +
                        "- 第 2 路（本地端口转发与心跳）回报 6 条发现，核心指向 `keepalive` 在息屏延迟唤醒后未触发主动重建。\n" +
                        "- 第 3 路（Go Hub & SSH Transport Adversary）正在做最后一轮 SSH 断流探针复核。",
                    streaming = false,
                ),
                UserItem(
                    "u2",
                    "按 /interrogate 的核验要求，先在主会话逐条复跑三路探针命令核对输出，剔除不成立条目并合并同源发现。",
                ),
                ThoughtItem(
                    "t2",
                    "先逐条复跑第 1、2 路给出的回归测试，核对日志时间戳与状态机边界，再把第 3 路 Go 中枢与 SSH 传输的发现并入最终根因清单。",
                    streaming = false,
                ),
                WorkItem(
                    "w2",
                    listOf(
                        ToolStep(
                            id = "s4",
                            name = "Read",
                            input = buildJsonObject { put("file_path", "hub/chat/tunnel.go") },
                            status = ToolStatus.Success,
                            result = "ok",
                            look = ToolLook("file", "读取 hub/chat/tunnel.go"),
                        ),
                        ToolStep(
                            id = "s5",
                            name = "Bash",
                            input =
                                buildJsonObject { put("command", "go test ./client/sshlink/...") },
                            status = ToolStatus.Success,
                            result = "ok",
                            look = ToolLook("terminal", "复跑 go test ./client/sshlink/..."),
                        ),
                        ToolStep(
                            id = "s6",
                            name = "Bash",
                            input = buildJsonObject { put("command", "go test ./hub/chat/...") },
                            status = ToolStatus.Running,
                            result = null,
                            startedAt = TestNow - 42_000L,
                            look = ToolLook("terminal", "复跑 go test ./hub/chat/..."),
                        ),
                    ),
                ),
                AnswerItem(
                    "a2",
                    "第 1、2 路共 13 条原始发现已完成主会话实跑核验（确认 9 条有效、剔除 4 条假阳性）。正在复跑第 3 路 `./hub/chat/...` 探针并合并同源根因。",
                    streaming = true,
                ),
            ),
        )
        runtime.conversations.current.core {
            it.copy(
                harness = Harnesses.AGY,
                process = true,
                busy = true,
                canEnd = true,
                lastActivity = TestNow - 42_000L,
                mode = ConvMode(user = "auto", shown = "auto"),
                effort = "high",
                appliedEffort = "high",
                usage =
                    UsageView(
                        fraction = 148_000f / 400_000f,
                        level = ContextLevel.Normal,
                        context = "148K / 400K · 37.0%",
                        contextKnown = true,
                    ),
                turnActivity =
                    TurnActivity(
                        kind = "tool",
                        prominent = true,
                        text = "正在复跑探针",
                        startedAt = TestNow - 42_000L,
                        workRow = 5,
                        target = "work",
                    ),
                todos = sampleTodos,
                activeTasks = 1,
                background =
                    BackgroundStatus(
                        active = true,
                        running = 1,
                        rest = 1,
                        total = 3,
                        hasEntries = true,
                        tone = "running",
                        activity = "Go Hub & SSH Transport Adversary · 正在复跑探针",
                    ),
                agentTree =
                    ChatAgentTree(
                        mode = "tree",
                        title = "多代理执行树",
                        hasNonSwarm = true,
                        totalNodes = 3,
                        activeCount = 1,
                        alertCount = 0,
                        activeLabel = "Go Hub & SSH Transport Adversary",
                        activeAction = "正在复跑 ./hub/chat 与 SSH 重连探针",
                        roots =
                            listOf(
                                ChatAgentTreeRoot(
                                    id = "node-go-hub-ssh",
                                    typeName = "Adversary",
                                    role = "Go Hub & SSH Transport Adversary",
                                    label = "Go Hub & SSH Transport Adversary",
                                    statusText = "运行中",
                                ),
                            ),
                        entry =
                            AgentTreeEntrySummary(
                                title = "多代理执行树",
                                primaryRootTitle = "Go Hub & SSH Transport Adversary",
                                running = true,
                                activeDetail = "Go Hub & SSH Transport Adversary · 正在复跑探针",
                                idleDetail = "Go Hub & SSH Transport Adversary",
                                entrySummary = "共 3 个节点 · Go Hub & SSH Transport Adversary",
                            ),
                    ),
            )
        }
        return runtime to sampleTodos
    }

    @Test
    fun todoStatusPillStaysInForegroundAboveTrailingAgentBadge() {
        sideBySideLane(lane = 2)
        val todoA11y = Strings.chatTodoA11y(0, 2, "正在做阶段一")
        val pillLayout =
            compose
                .onNodeWithContentDescription(todoA11y)
                .fetchSemanticsNode()
                .layoutInfo
                .parentInfo
        val modifiers =
            if (pillLayout != null) pillLayout.getModifierInfo().map { it.modifier.toString() }
            else emptyList()
        assertTrue(
            "TodoStatusPill 应与 CrewDock 一致挂载 zIndex(1f) 以防右侧圆标按 Alignment.End 进退场时叠画于胶囊文字之上，实际：$modifiers",
            modifiers.any { it.contains("zIndex=1.0") },
        )
    }

    private companion object {
        const val SideBySideLaneTag = "status-lane-side-by-side"
    }
}
