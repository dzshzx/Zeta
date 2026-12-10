package com.dzshzx.zeta.ui.chat

import android.graphics.PixelFormat
import android.media.ImageReader
import android.os.Handler
import android.os.HandlerThread
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getBoundsInRoot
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
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ContextLevel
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
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.conv.SwarmMember
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.conv.TurnActivity
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.TestNow
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.StatusTone
import java.io.InputStream
import java.io.OutputStream
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Scaffold

/** 底部双胶囊泳道与待办进度环口径一致性测试。 */
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ComposerStatusLaneTest : ComposeUiTest() {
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
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        compose.onNodeWithText("3/5").assertIsDisplayed()
        compose.onNodeWithText("正在做阶段三").assertIsDisplayed()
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
        compose.onNodeWithText(Strings.chatStatusTodoInProgress()).assertIsDisplayed()
        compose.onNodeWithText("阶段一").assertIsDisplayed()
    }

    @Test
    fun completedListShowsCheckmarkWhileBusyAndHidesWhenIdle() {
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
                ZetaTheme(windowBackdrop = false) {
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

        compose.onNodeWithText("2/2").assertIsDisplayed()
        compose.onNodeWithText(Strings.chatTodoAllDone()).assertIsDisplayed()
        assertEquals(
            0,
            compose
                .onAllNodes(hasProgressBarRangeInfo(ProgressBarRangeInfo(1f, 0f..1f)))
                .fetchSemanticsNodes()
                .size,
        )

        compose.runOnUiThread {
            runtime.conversations.current.core { it.copy(busy = false) }
        }
        compose.waitForIdle()
        compose.onAllNodesWithText("2/2").assertCountEquals(0)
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
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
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
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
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

        // 侧栏打开时抑制 StatusSheet
        compose.runOnUiThread { paneOpen = true }
        advanceUi()
        compose.onAllNodesWithText(Strings.chatStatusTabTodos(2, 2)).assertCountEquals(0)
        compose.runOnUiThread { paneOpen = false }
        advanceUi()
        compose.onNodeWithText(Strings.chatStatusTabTodos(2, 2)).assertIsDisplayed()

        // 新到达审批请求时立即抑制 StatusSheet，防止两层模态叠加遮挡审批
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

        // 后台虚拟屏全屏查看器同样不得遮挡新到达的审批请求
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
            compose.onNodeWithText(Strings.chatLaneBackground(1)).performClick()
            advanceUi()
            compose.onNodeWithText(Strings.chatStatusVirtualScreenOpen()).performClick()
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
    fun activeAlertsKeepWarningToneAboveRunning() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("告警优先级", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core {
            it.copy(
                process = true,
                activeTasks = 1,
                agentTree =
                    ChatAgentTree(
                        hasNonSwarm = true,
                        totalNodes = 2,
                        activeCount = 1,
                        alertCount = 1,
                        roots = listOf(ChatAgentTreeRoot(id = "r1", status = "running")),
                        entry = AgentTreeEntrySummary(running = true, stripTone = "running"),
                    ),
            )
        }

        val treeSummary = buildLaneAgentSummary(conv, hasScreen = false, screenAsleep = false)
        assertNotNull(treeSummary)
        assertEquals(StatusTone.Warning, treeSummary?.tone)
        assertFalse(treeSummary!!.breathing)
        assertEquals(1, treeSummary.count)

        conv.core {
            it.copy(
                agentTree = null,
                swarm =
                    SwarmState(
                        title = "协同板",
                        workingCount = 1,
                        alertCount = 1,
                        members = listOf(SwarmMember(name = "alpha", status = "working")),
                    ),
            )
        }
        val swarmSummary = buildLaneAgentSummary(conv, hasScreen = false, screenAsleep = false)
        assertNotNull(swarmSummary)
        assertEquals(StatusTone.Warning, swarmSummary?.tone)
        assertFalse(swarmSummary!!.breathing)
    }

    @Test
    fun asleepVirtualScreenWithIdleTreePreservesNodeCount() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("休眠虚拟屏与空闲节点", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core {
            it.copy(
                process = false,
                activeTasks = 0,
                agentTree =
                    ChatAgentTree(
                        hasNonSwarm = true,
                        totalNodes = 3,
                        activeCount = 0,
                        roots = listOf(ChatAgentTreeRoot(id = "r1", status = "completed")),
                    ),
            )
        }

        val withTree = buildLaneAgentSummary(conv, hasScreen = true, screenAsleep = true)
        assertNotNull(withTree)
        assertEquals(3, withTree?.count)
        assertEquals(Strings.chatLaneBackground(3), withTree?.label)

        conv.core {
            it.copy(
                agentTree = null,
                swarm =
                    SwarmState(
                        title = "协同板",
                        members =
                            listOf(
                                SwarmMember("a"),
                                SwarmMember("b"),
                                SwarmMember("c"),
                                SwarmMember("d"),
                            ),
                    ),
            )
        }
        val withSwarm = buildLaneAgentSummary(conv, hasScreen = true, screenAsleep = true)
        assertNotNull(withSwarm)
        assertEquals(4, withSwarm?.count)

        conv.core { it.copy(swarm = null) }
        val screenOnly = buildLaneAgentSummary(conv, hasScreen = true, screenAsleep = true)
        assertNotNull(screenOnly)
        assertEquals(1, screenOnly?.count)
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
            )
        }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    Scaffold { _ ->
                        ComposerStatusSheet(
                            show = true,
                            initialTab = StatusSheetTab.Agents,
                            conversation = conv,
                            onOpenTasks = {},
                            onOpenSwarm = {},
                            onOpenAgentTree = {},
                            onOpenScreenViewer = {},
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
    fun statusLaneExpandsUnderLargeFontWithoutClipping() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("大字号泳道", listOf(UserItem("u1", "开始")))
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
                activeTasks = 1,
                todos = todos,
                agentTree =
                    ChatAgentTree(
                        hasNonSwarm = true,
                        totalNodes = 1,
                        activeCount = 1,
                        roots = listOf(ChatAgentTreeRoot(id = "r1", status = "running")),
                    ),
            )
        }

        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                val base = LocalDensity.current
                CompositionLocalProvider(
                    LocalDensity provides Density(base.density, fontScale = 2f),
                ) {
                    ProvideAppModules(runtime) {
                        Box(Modifier.width(340.dp)) {
                            val listState = rememberLazyListState()
                            val follow = rememberFollowBottom(listState, following = true)
                            ComposerStatusLane(
                                conversation = conv,
                                follow = follow,
                                flow = ChatFlowState(),
                                modifier = Modifier.testTag("status-lane-large-font"),
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        val laneBounds = compose.onNodeWithTag("status-lane-large-font").getBoundsInRoot()
        val todoTextBounds = compose.onNodeWithText("1/2").getBoundsInRoot()
        val agentTextBounds = compose.onNodeWithText(Strings.chatLaneAgents(1)).getBoundsInRoot()
        assertTrue(
            "2x 大字号下状态泳道胶囊应自适应撑高超过 36dp：${laneBounds.height}",
            laneBounds.height > 36.dp,
        )
        assertTrue("2x 大字号下待办文字不应超出泳道裁切", todoTextBounds.height <= laneBounds.height)
        assertTrue("2x 大字号下代理文字不应超出泳道裁切", agentTextBounds.height <= laneBounds.height)
    }

    @Test
    fun dualCapsulesShowTodosAndRunningAgentTreeWhileFollowing() {
        val (runtime, _) = coexistRuntimeAndTodos()
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        advanceUi()
        compose.onNodeWithText("3/4", substring = true).assertIsDisplayed()
        compose.onNodeWithText("正在复跑探针", substring = true).assertIsDisplayed()
    }

    @Test
    fun scrollingUpHidesTodoCapsuleAndShowsScrollToBottom() {
        val (runtime, _) = coexistRuntimeAndTodos()
        compose.mainClock.autoAdvance = false
        try {
            compose.setContent {
                ProvideAppModules(runtime) {
                    ZetaTheme(windowBackdrop = false) {
                        ChatScreen(
                            onOpenPane = {},
                            onOpenSettings = {},
                            onOpenInstall = {},
                            onOpenLogin = {},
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
            compose.onAllNodesWithText("3/4").assertCountEquals(0)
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
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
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
        compose.onNodeWithText(Strings.chatStatusOpenAgentTree()).assertIsDisplayed()
        compose.onNodeWithText("汇总三路对抗代理原始发现").assertIsDisplayed()
        compose.onNodeWithText("合并同源根因并输出终稿").assertIsDisplayed()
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
                                    status = "running",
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
                                stripHeadline = "多代理执行树 · 1 项运行中",
                                stripDetail = "Go Hub & SSH Transport Adversary · 正在复跑探针",
                                stripTone = "running",
                                entrySummary = "共 3 个节点 · Go Hub & SSH Transport Adversary",
                            ),
                    ),
            )
        }
        return runtime to sampleTodos
    }

    private fun newFakeScreen(reader: ImageReader, worker: HandlerThread): VirtualScreen {
        val process =
            object : Process() {
                override fun getOutputStream(): OutputStream = OutputStream.nullOutputStream()

                override fun getInputStream(): InputStream = InputStream.nullInputStream()

                override fun getErrorStream(): InputStream = InputStream.nullInputStream()

                override fun waitFor(): Int = 0

                override fun exitValue(): Int = 0

                override fun destroy() = Unit
            }
        val constructor =
            VirtualScreen::class.java.declaredConstructors.first { it.parameterCount == 7 }
        constructor.isAccessible = true
        return constructor.newInstance(
            7,
            320,
            640,
            reader,
            worker,
            Handler(worker.looper),
            process,
        ) as VirtualScreen
    }
}
