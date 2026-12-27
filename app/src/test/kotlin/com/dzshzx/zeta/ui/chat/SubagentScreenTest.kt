package com.dzshzx.zeta.ui.chat

import android.os.Looper
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.unit.height
import androidx.navigationevent.DirectNavigationEventInput
import androidx.navigationevent.NavigationEvent
import androidx.navigationevent.NavigationEventDispatcher
import androidx.navigationevent.NavigationEventDispatcherOwner
import androidx.navigationevent.compose.LocalNavigationEventDispatcherOwner
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.ToolTerminalBlock
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.ConvSubagent
import com.dzshzx.zeta.core.conv.SubagentMeta
import com.dzshzx.zeta.core.conv.SubagentState
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.whileStarted
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.Shadows.shadowOf

class SubagentScreenTest : ComposeUiTest() {
    private fun task(state: TaskState, error: String? = null, summary: String? = null) =
        SubagentTask(
            task =
                BackgroundTask(
                    id = "task-1",
                    type = "local_agent",
                    kind = TaskKind.Agent,
                    description = "实现模块",
                    command = null,
                    agentType = "coder",
                    toolUseId = null,
                    startedAt = 1000L,
                    state = state,
                    summary = summary,
                    error = error,
                ),
            canStop = false,
            onStop = {},
        )

    private fun settleSubagentWatch(runtime: ZetaRuntime, transport: InMemoryHubTransport) {
        compose.waitForIdle()
        transport.awaitCall("subagent")
        runtime.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
    }

    private fun subagentWatchEvents(transport: InMemoryHubTransport): List<Pair<String, Boolean>> =
        transport
            .calls("watch")
            .filter { it.params.str("kind") == "subagent" }
            .map { call ->
                call.params.str("id").orEmpty() to
                    ((call.params["on"] as? JsonPrimitive)?.boolean == true)
            }

    private fun createBackOwner():
        Pair<NavigationEventDispatcherOwner, DirectNavigationEventInput> {
        val dispatcher = NavigationEventDispatcher()
        val input = DirectNavigationEventInput()
        dispatcher.addInput(input)
        val owner =
            object : NavigationEventDispatcherOwner {
                override val navigationEventDispatcher = dispatcher
            }
        return owner to input
    }

    @Test
    fun errorTextFollowsPriorityOrder() {
        val failedWithBoth = task(TaskState.Failed, error = "任务错误", summary = "失败摘要")
        assertEquals(
            "核心错误",
            subagentErrorText(ConvSubagent("a1", error = "核心错误"), failedWithBoth),
        )
        assertEquals("任务错误", subagentErrorText(ConvSubagent("a1"), failedWithBoth))
        assertEquals(
            "失败摘要",
            subagentErrorText(ConvSubagent("a1"), task(TaskState.Failed, summary = "失败摘要")),
        )
        assertNull(
            subagentErrorText(ConvSubagent("a1"), task(TaskState.Completed, summary = "完成摘要")),
        )
        assertNull(subagentErrorText(ConvSubagent("a1"), null))
    }

    @Test
    fun agentTitleAndConversationLeadWithAttributesInMore() {
        val runtime = Fixtures.readyRuntime(app)
        val prompt = (1..8).joinToString("\n") { "核对第 $it 个文件" }
        val log =
            ConvSubagent(
                toolUseId = "root-id",
                meta = SubagentMeta("root-id", agentType = "explorer", description = "读取文件"),
                state = SubagentState.Completed,
                modelName = "Code Model",
                prompt = prompt,
                toolUses = 3,
                items =
                    listOf(UserItem("u1", prompt), AnswerItem("a1", "已核对全部文件", streaming = false)),
            )
        val root =
            ChatAgentTreeRoot(
                id = "root-id",
                role = "校对员",
                label = "检查文件",
                startedAt = 1000,
                endedAt = 66000,
            )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme { SubagentPage(log, onBack = {}, root = root) }
            }
        }
        compose.onNodeWithText("校对员").assertExists()
        compose.onNodeWithText("Code Model").assertExists()
        compose.onNodeWithText(formatElapsed(65000)).assertExists()
        compose.onAllNodesWithText(prompt).assertCountEquals(1)
        compose.onNodeWithText("已核对全部文件").assertExists()
        compose.onNodeWithText(Strings.chatSteps()).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatToolCalls()).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatExpand()).performClick()
        compose.onNodeWithText(Strings.chatCollapse()).performClick()
        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        advanceUi()
        compose.onNodeWithText(Strings.chatToolCalls()).assertExists()
        compose.onNodeWithText("explorer").assertExists()
        compose.onNodeWithText(Strings.chatTimes(3)).assertExists()
    }

    @Test
    fun stopFromMoreNeedsConfirmation() {
        val runtime = Fixtures.readyRuntime(app)
        var stopped = false
        val entry = SubagentTask(task(TaskState.Running).task, canStop = true) { stopped = true }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    SubagentPage(
                        log = ConvSubagent("task-1", state = SubagentState.Running),
                        onBack = {},
                        task = entry,
                    )
                }
            }
        }
        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        advanceUi()
        compose.onNodeWithText(Strings.tasksStopThis()).performClick()
        advanceUi()
        assertEquals(false, stopped)
        compose.onNodeWithText(Strings.tasksStop()).performClick()
        assertEquals(true, stopped)
    }

    @Test
    fun hidesStopWhenSubagentIsNotStoppable() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val convId = runtime.bridge.convIdOf(conversation)!!

        transport.pushChat(convId, full = true, harness = Harnesses.AGY) {
            put("title", "Agy Subagent")
            put("process", true)
            put("agent_control", "")
            put(
                "tasks",
                JsonArray(
                    listOf(
                        buildJsonObject {
                            put("id", "agy-agent-1")
                            put("type", "local_agent")
                            put("kind", "agent")
                            put("description", "代码调研")
                            put("started_at", 1700000000000L)
                            put("state", "running")
                            put("running", true)
                        },
                    ),
                ),
            )
        }
        awaitCore { conversation.tasks.list.isNotEmpty() }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    SubagentScreen(
                        conversationKey = conversation.key,
                        toolUseId = "agy-agent-1",
                        onBack = {},
                    )
                }
            }
        }
        settleSubagentWatch(runtime, transport)
        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        advanceUi()
        compose.onAllNodesWithText(Strings.tasksStopThis()).assertCountEquals(0)
        assertEquals(false, conversation.canStopSubagent("agy-agent-1"))
    }

    @Test
    fun matchesTaskByIdAndDisplaysErrorText() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val convId = runtime.bridge.convIdOf(conversation)!!

        transport.pushChat(convId, full = true, harness = Harnesses.AGY) {
            put("title", "Test Subagent")
            put(
                "tasks",
                JsonArray(
                    listOf(
                        buildJsonObject {
                            put("id", "node-uuid-1")
                            put("type", "local_agent")
                            put("kind", "agent")
                            put("description", "代码实现")
                            put("started_at", 1700000000000L)
                            put("ended_at", 1700000005000L)
                            put("state", "failed")
                            put("summary", "仅任务摘要报错")
                        },
                    ),
                ),
            )
        }
        awaitCore { conversation.tasks.list.isNotEmpty() }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    SubagentScreen(
                        conversationKey = conversation.key,
                        toolUseId = "node-uuid-1",
                        onBack = {},
                    )
                }
            }
        }
        settleSubagentWatch(runtime, transport)
        compose.onNodeWithText(Strings.tasksError()).assertExists()
        compose.onNodeWithText("仅任务摘要报错").assertExists()

        compose.runOnUiThread {
            conversation.coreSubagent(
                ConvSubagent(
                    toolUseId = "node-uuid-1",
                    state = SubagentState.Failed,
                    error = "执行树节点失败",
                ),
            )
        }
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
        compose.onNodeWithText("执行树节点失败").assertExists()
    }

    @Test
    fun collapsedThinkingStreamKeepsListViewStableUntilStepExpanded() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()

        fun pushThinking(text: String, running: Boolean, seconds: Int? = null) {
            compose.runOnUiThread {
                conversation.coreSubagent(
                    ConvSubagent(
                        toolUseId = "agent-1",
                        state = SubagentState.Running,
                        items =
                            listOf(
                                WorkItem(
                                    "w1",
                                    listOf(
                                        ThinkingStep(
                                            "t1",
                                            text,
                                            running = running,
                                            seconds = seconds,
                                            preview = if (running) text else "",
                                        ),
                                    ),
                                ),
                            ),
                    ),
                )
            }
            shadowOf(Looper.getMainLooper()).idle()
            compose.waitForIdle()
        }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    SubagentScreen(
                        conversationKey = conversation.key,
                        toolUseId = "agent-1",
                        onBack = {},
                    )
                }
            }
        }
        settleSubagentWatch(runtime, transport)

        pushThinking("开始思考", running = true)
        val firstView = conversation.subagentListView("agent-1")
        assertEquals(SubagentState.Running, firstView?.state)

        pushThinking("开始思考，继续分析渲染路径", running = true)
        assertSame(
            "折叠思考纯文本追加不应刷新 subagentListView",
            firstView,
            conversation.subagentListView("agent-1"),
        )
        val liveAfterAppend =
            ((conversation.subagent("agent-1")?.items?.single() as WorkItem).steps.single()
                    as ThinkingStep)
                .text
        assertEquals("开始思考，继续分析渲染路径", liveAfterAppend)
        // 单步思考直出：收起态标题显示最新一句预览，点击一次直接展开全文且不出现双「正在思考」标题。
        compose.onNodeWithText("开始思考，继续分析渲染路径").performClick()
        compose.onAllNodesWithText(Strings.chatThinking()).assertCountEquals(1)
        awaitMain {
            compose.waitForIdle()
            compose.onAllNodesWithText("开始思考，继续分析渲染路径").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("开始思考，继续分析渲染路径").assertExists()

        pushThinking("开始思考，继续分析渲染路径并收敛", running = true)
        assertSame("展开态实时读取期间列表过滤视图仍保持隔离", firstView, conversation.subagentListView("agent-1"))
        awaitMain {
            compose.waitForIdle()
            compose.onAllNodesWithText("开始思考，继续分析渲染路径并收敛").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("开始思考，继续分析渲染路径并收敛").assertExists()

        pushThinking("开始思考，继续分析渲染路径并收敛", running = false, seconds = 3)
        assertNotSame(
            "思考结束必须更新 subagentListView",
            firstView,
            conversation.subagentListView("agent-1"),
        )
    }

    @Test
    fun streamingAnswerAndThoughtDoNotRecomposeSubagentPageEvenWithPromptOffset() {
        val runtime = Fixtures.readyRuntime(app)
        val conversation = runtime.conversations.current
        val prompt = "检查子代理流式渲染偏移"
        fun pushSnapshot(
            thoughtText: String,
            answerText: String,
            thoughtStreaming: Boolean = true,
            answerStreaming: Boolean = true,
            state: SubagentState = SubagentState.Running,
        ) {
            compose.runOnUiThread {
                conversation.coreSubagent(
                    ConvSubagent(
                        toolUseId = "agent-stream",
                        state = state,
                        prompt = prompt,
                        items =
                            ArrayList(
                                listOf(
                                    UserItem("u-prompt", prompt),
                                    ThoughtItem("th-1", thoughtText, streaming = thoughtStreaming),
                                    AnswerItem("ans-1", answerText, streaming = answerStreaming),
                                ),
                            ),
                    ),
                )
            }
            shadowOf(Looper.getMainLooper()).idle()
            compose.waitForIdle()
        }

        var pageRecompositions = 0
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    val log =
                        whileStarted { conversation.subagentListView("agent-stream") }
                            ?: ConvSubagent("agent-stream")
                    val liveItemText =
                        remember(conversation) {
                            { index: Int, item: ChatItem ->
                                conversation.liveSubagentItemText("agent-stream", index, item)
                            }
                        }
                    SideEffect { pageRecompositions++ }
                    SubagentPage(
                        log = log,
                        onBack = {},
                        liveItemText = liveItemText,
                    )
                }
            }
        }
        compose.waitForIdle()

        pushSnapshot(thoughtText = "中间说明第一段", answerText = "回答第一段")
        val stableView = conversation.subagentListView("agent-stream")
        awaitUi {
            compose.onAllNodesWithText("中间说明第一段").fetchSemanticsNodes().isNotEmpty() &&
                compose.onAllNodesWithText("回答第一段").fetchSemanticsNodes().isNotEmpty()
        }
        val recompositionsAfterInit = pageRecompositions

        pushSnapshot(
            thoughtText = "中间说明第一段，继续补充",
            answerText = "回答第一段，逐字追加中",
        )
        assertSame(
            "流式 ThoughtItem/AnswerItem 纯正文追加不应刷新 subagentListView",
            stableView,
            conversation.subagentListView("agent-stream"),
        )
        awaitUi {
            compose.onAllNodesWithText("中间说明第一段，继续补充").fetchSemanticsNodes().isNotEmpty() &&
                compose.onAllNodesWithText("回答第一段，逐字追加中").fetchSemanticsNodes().isNotEmpty()
        }
        assertEquals(
            "流式正文逐字追加时 SubagentPage 不应整页重组",
            recompositionsAfterInit,
            pageRecompositions,
        )

        pushSnapshot(
            thoughtText = "中间说明第一段，继续补充",
            answerText = "回答第一段，逐字追加完成",
            thoughtStreaming = false,
            answerStreaming = false,
            state = SubagentState.Completed,
        )
        assertNotSame(
            "流式结束必须刷新 subagentListView",
            stableView,
            conversation.subagentListView("agent-stream"),
        )
        awaitUi {
            compose.onAllNodesWithText("回答第一段，逐字追加完成").fetchSemanticsNodes().isNotEmpty()
        }
    }

    @Test
    fun runningPageOmitsDuplicateWorkingTextAndHidesIndicatorWhileTailProducing() {
        val runtime = Fixtures.readyRuntime(app)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    SubagentPage(
                        log =
                            ConvSubagent(
                                toolUseId = "ag-gap",
                                state = SubagentState.Running,
                                items = listOf(AnswerItem("a1", "已完成一段", streaming = false)),
                            ),
                        onBack = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.chatWorking()).assertCountEquals(0)
        compose.onNodeWithContentDescription(Strings.chatWorking()).assertExists()
    }

    @Test
    fun subagentStepUserItemCollapsesAndExpands() {
        val runtime = Fixtures.readyRuntime(app)
        val followUp =
            (1..20).joinToString("\n") { i ->
                "子代理追问第 $i 行" + if (i == 20) " SUBAGENT_TAIL" else ""
            }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    SubagentPage(
                        log =
                            ConvSubagent(
                                toolUseId = "ag-user-fold",
                                state = SubagentState.Completed,
                                prompt = "初始任务",
                                items =
                                    listOf(
                                        UserItem("u0", "初始任务"),
                                        AnswerItem("a1", "第一轮结果", streaming = false),
                                        UserItem("u2", followUp),
                                    ),
                            ),
                        onBack = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onAllNodesWithText("SUBAGENT_TAIL", substring = true).assertCountEquals(0)
        compose.onNodeWithText(Strings.chatExpand()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("SUBAGENT_TAIL", substring = true).assertExists()
        compose.onNodeWithText(Strings.chatCollapse()).performClick()
        compose.waitForIdle()
        compose.onAllNodesWithText("SUBAGENT_TAIL", substring = true).assertCountEquals(0)
    }

    @Test
    fun topBarExplicitStopButtonTriggersConfirmation() {
        val runtime = Fixtures.readyRuntime(app)
        var stopped = false
        val entry = SubagentTask(task(TaskState.Running).task, canStop = true) { stopped = true }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    SubagentPage(
                        log = ConvSubagent("task-1", state = SubagentState.Running),
                        onBack = {},
                        task = entry,
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.tasksStop()).performClick()
        advanceUi()
        assertEquals(false, stopped)
        compose.onNodeWithText(Strings.tasksStop()).performClick()
        assertEquals(true, stopped)
    }

    @Test
    fun directFollowUpBarQueriesControlsAndSendsMessage() {
        val transport =
            InMemoryHubTransport()
                .installDefaultConvHandlers()
                .onCall("subagent.controls") {
                    buildJsonObject {
                        put("can_send", true)
                        put("can_stop", true)
                        put("model", "codex")
                    }
                }
                .onCall("subagent.send") { InMemoryHubTransport.OK_REPLY }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val convId = runtime.bridge.convIdOf(conversation)!!

        transport.pushChat(convId, full = true, harness = Harnesses.CODEX) {
            put("title", "Codex Subagent")
            put("process", true)
            put("agent_control", "thread")
        }
        awaitCore { conversation.hasAgentControl }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    SubagentScreen(
                        conversationKey = conversation.key,
                        toolUseId = "sub-thread-1",
                        onBack = {},
                    )
                }
            }
        }
        settleSubagentWatch(runtime, transport)
        awaitUi(5_000) {
            transport.calls("subagent.controls").isNotEmpty() &&
                compose
                    .onAllNodesWithText(Strings.subagentSendHint())
                    .fetchSemanticsNodes()
                    .isNotEmpty()
        }

        val field = compose.onNode(hasSetTextAction())
        val fieldBounds = field.getBoundsInRoot()
        assertTrue(
            "子代理追问输入框热区高度应 >= ZetaControlSize.Touch (44dp)，实际 ${fieldBounds.height}",
            fieldBounds.height >= ZetaControlSize.Touch,
        )
        field.performTextInput("优先补充边界单测")
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.composerSend()).performClick()
        val sendCall = transport.awaitCall("subagent.send")
        assertEquals("sub-thread-1", sendCall.params["subagent_id"]?.toString()?.trim('"'))
        assertEquals("优先补充边界单测", sendCall.params["text"]?.toString()?.trim('"'))
    }

    @Test
    fun openingFilePreviewAndPredictiveBackBounceDoNotReconnectSubagentWatch() {
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("subagent") {
                buildJsonObject { put("state", "running") }
            }
        try {
            val runtime = Fixtures.readyRuntime(app, transport = transport)
            val conversation = runtime.conversations.current
            conversation.prepare()
            transport.awaitCall("new")
            runtime.bridge.flush()
            transport.clearCalls()

            val (backOwner, backInput) = createBackOwner()
            var screenBackCount = 0
            compose.setContent {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides backOwner) {
                    ProvideAppModules(runtime) {
                        ZetaTheme {
                            SubagentScreen(
                                conversationKey = conversation.key,
                                toolUseId = "tu-preview",
                                onBack = { screenBackCount++ },
                            )
                        }
                    }
                }
            }
            settleSubagentWatch(runtime, transport)
            assertEquals(listOf("tu-preview" to true), subagentWatchEvents(transport))
            transport.clearCalls()

            val term =
                ToolTerminalBlock(
                    terminalId = "term-1",
                    command = "cat build.log",
                    output = "全屏终端首行输出",
                    truncated = true,
                    exitCode = 0,
                )
            val termStep =
                ToolStep(
                    id = "step-term",
                    name = "run_command",
                    input = null,
                    status = ToolStatus.Success,
                    result = null,
                    terminals = listOf(term),
                    look = ToolLook(icon = "terminal", title = "查看构建日志"),
                )
            fun pushSubagentAnswer(id: String, text: String) {
                compose.runOnUiThread {
                    conversation.coreSubagent(
                        ConvSubagent(
                            toolUseId = "tu-preview",
                            state = SubagentState.Running,
                            items =
                                listOf(
                                    WorkItem("w-term", listOf(termStep)),
                                    AnswerItem(id, text, streaming = false),
                                ),
                        ),
                    )
                }
                shadowOf(Looper.getMainLooper()).idle()
                compose.waitForIdle()
            }

            pushSubagentAnswer("a-init", "初始子代理回答")
            compose.onNodeWithText("初始子代理回答").assertExists()

            // 展开终端步骤并打开全屏预览页，验证外层 WatchWhileStarted 不重连且底层 whileStarted 冻结
            compose.onNodeWithText("查看构建日志").performClick()
            compose.waitForIdle()
            compose.onNodeWithText(Strings.chatTerminalFullscreen()).performClick()
            advanceUi()
            compose.onNodeWithText(Strings.fileActivityLines(1)).assertExists()
            assertEquals(
                "打开内部文件预览不应断开或重连 watchSubagent",
                emptyList<Pair<String, Boolean>>(),
                subagentWatchEvents(transport),
            )

            pushSubagentAnswer("a-occluded", "预览遮挡期间的新回答")
            assertTrue(
                "预览静止遮挡期间 SubagentPage 的 whileStarted 应保持冻结",
                compose.onAllNodesWithText("预览遮挡期间的新回答").fetchSemanticsNodes().isEmpty(),
            )

            // 预测性返回拖曳并取消回弹：预览解除遮挡后重新遮挡，外层 watchSubagent 零重连
            compose.runOnUiThread {
                backInput.backStarted(
                    NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
                )
                backInput.backProgressed(
                    NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.5f),
                )
            }
            advanceUi()
            compose.onNodeWithText("预览遮挡期间的新回答").assertExists()
            compose.runOnUiThread { backInput.backCancelled() }
            advanceUi()
            compose.onNodeWithText(Strings.fileActivityLines(1)).assertExists()
            assertEquals("取消返回不得退出外层 SubagentScreen", 0, screenBackCount)
            assertEquals(
                "预览手势回弹不得引发 watchSubagent 重连风暴",
                emptyList<Pair<String, Boolean>>(),
                subagentWatchEvents(transport),
            )

            pushSubagentAnswer("a-after-bounce", "回弹重遮挡后的新回答")
            assertTrue(
                "回弹重回静止态后 SubagentPage 应再次冻结 whileStarted",
                compose.onAllNodesWithText("回弹重遮挡后的新回答").fetchSemanticsNodes().isEmpty(),
            )

            // 提交返回关闭预览页：返回路由只关预览，底页立即恢复并渲染最新内容，watchSubagent 仍不重连
            compose.runOnUiThread {
                backInput.backStarted(
                    NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
                )
                backInput.backCompleted()
            }
            advanceUi()
            assertTrue(
                compose
                    .onAllNodesWithText(Strings.fileActivityLines(1))
                    .fetchSemanticsNodes()
                    .isEmpty(),
            )
            assertEquals("关闭预览页不得误退外层 SubagentScreen", 0, screenBackCount)
            compose.onNodeWithText("回弹重遮挡后的新回答").assertExists()
            assertEquals(
                "关闭内部文件预览不应断开或重连 watchSubagent",
                emptyList<Pair<String, Boolean>>(),
                subagentWatchEvents(transport),
            )
            assertNotNull("外层子代理缓存应保持存活", conversation.subagent("tu-preview"))
        } finally {
            transport.shutdown()
        }
    }

    @Test
    fun nestedSubagentBlocksSelfAliasAndAncestorCyclesAndPreservesOuterWatchAndCache() {
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("subagent") { params ->
                val id = params.str("tool_use_id").orEmpty()
                val (agentId, desc) =
                    when (id) {
                        "tu-root" -> "ag-root" to "外层子代理"
                        "tu-child" -> "ag-child" to "内层子代理"
                        else -> "" to id
                    }
                buildJsonObject {
                    put("state", "running")
                    if (agentId.isNotEmpty()) {
                        put(
                            "meta",
                            buildJsonObject {
                                put("agent_id", agentId)
                                put("description", desc)
                            },
                        )
                    }
                }
            }
        try {
            val runtime = Fixtures.readyRuntime(app, transport = transport)
            val conversation = runtime.conversations.current
            conversation.prepare()
            transport.awaitCall("new")
            runtime.bridge.flush()
            transport.clearCalls()

            val (backOwner, backInput) = createBackOwner()
            var rootBackCount = 0
            compose.setContent {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides backOwner) {
                    ProvideAppModules(runtime) {
                        ZetaTheme {
                            SubagentScreen(
                                conversationKey = conversation.key,
                                toolUseId = "tu-root",
                                onBack = { rootBackCount++ },
                            )
                        }
                    }
                }
            }
            settleSubagentWatch(runtime, transport)
            assertEquals(listOf("tu-root" to true), subagentWatchEvents(transport))
            transport.clearCalls()

            fun subagentStep(id: String, title: String) =
                WorkItem(
                    "w-$id-$title",
                    listOf(
                        ToolStep(
                            id = id,
                            name = "invoke_subagent",
                            input = null,
                            status = ToolStatus.Success,
                            result = null,
                            subagent = true,
                            look = ToolLook(icon = "agent", title = title),
                        ),
                    ),
                )

            fun pushRoot(extraAnswer: String? = null) {
                compose.runOnUiThread {
                    conversation.coreSubagent(
                        ConvSubagent(
                            toolUseId = "tu-root",
                            meta = SubagentMeta(agentId = "ag-root", description = "外层子代理"),
                            state = SubagentState.Running,
                            items =
                                buildList {
                                    add(subagentStep("tu-root", "重入外层自身"))
                                    add(subagentStep("ag-root", "重入外层别名"))
                                    add(subagentStep("tu-child", "进入合法子代理"))
                                    if (extraAnswer != null) {
                                        add(AnswerItem("a-root-$extraAnswer", extraAnswer, false))
                                    }
                                },
                        ),
                    )
                }
                shadowOf(Looper.getMainLooper()).idle()
                compose.waitForIdle()
            }

            pushRoot()

            // 外层点自身 toolUseId 与规范 agentId 别名均被拦截，不触发新订阅
            compose.onNodeWithText("重入外层自身").performClick()
            advanceUi()
            compose.onNodeWithText("重入外层别名").performClick()
            advanceUi()
            assertEquals(
                "自引用与别名重入不得发起新的 watchSubagent",
                emptyList<Pair<String, Boolean>>(),
                subagentWatchEvents(transport),
            )

            // 打开合法内层子代理：仅订阅 tu-child，外层 tu-root 不得断链
            compose.onNodeWithText("进入合法子代理").performClick()
            settleSubagentWatch(runtime, transport)
            advanceUi()
            assertEquals(listOf("tu-child" to true), subagentWatchEvents(transport))
            transport.clearCalls()

            compose.runOnUiThread {
                conversation.coreSubagent(
                    ConvSubagent(
                        toolUseId = "tu-child",
                        meta = SubagentMeta(agentId = "ag-child", description = "内层子代理"),
                        state = SubagentState.Running,
                        items =
                            listOf(
                                subagentStep("tu-root", "环路回跳外层调用ID"),
                                subagentStep("ag-root", "环路回跳外层代理ID"),
                                subagentStep("tu-child", "环路重入内层自身"),
                                subagentStep("ag-child", "环路重入内层别名"),
                            ),
                    ),
                )
            }
            shadowOf(Looper.getMainLooper()).idle()
            compose.waitForIdle()

            // 内层尝试打开祖先 ID、祖先别名、自身 ID 与自身别名全部拦截
            compose.onNodeWithText("环路回跳外层调用ID").performClick()
            compose.onNodeWithText("环路回跳外层代理ID").performClick()
            compose.onNodeWithText("环路重入内层自身").performClick()
            compose.onNodeWithText("环路重入内层别名").performClick()
            advanceUi()
            assertEquals(
                "内层子代理祖先/别名/自身环路不得触发 watchSubagent",
                emptyList<Pair<String, Boolean>>(),
                subagentWatchEvents(transport),
            )

            // 嵌套子代理静止覆盖期间，外层 whileStarted 冻结且预测性返回回弹不重连外层 watchSubagent
            pushRoot(extraAnswer = "外层被嵌套遮挡期间的输出")
            assertTrue(
                "嵌套子代理覆盖期间外层 whileStarted 应保持冻结",
                compose.onAllNodesWithText("外层被嵌套遮挡期间的输出").fetchSemanticsNodes().isEmpty(),
            )
            compose.runOnUiThread {
                backInput.backStarted(
                    NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
                )
                backInput.backProgressed(
                    NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.5f),
                )
            }
            advanceUi()
            compose.onNodeWithText("外层被嵌套遮挡期间的输出").assertExists()
            compose.runOnUiThread { backInput.backCancelled() }
            advanceUi()
            assertEquals(
                "嵌套子代理手势回弹不得重连外层或内层 watchSubagent",
                emptyList<Pair<String, Boolean>>(),
                subagentWatchEvents(transport),
            )

            pushRoot(extraAnswer = "外层回弹重遮挡后的输出")
            assertTrue(
                "嵌套子代理回弹静止后外层应重新冻结",
                compose.onAllNodesWithText("外层回弹重遮挡后的输出").fetchSemanticsNodes().isEmpty(),
            )

            // 关闭内层子代理：只注销并清理 tu-child，外层 tu-root 缓存与监听完全无损
            compose.runOnUiThread {
                backInput.backStarted(
                    NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
                )
                backInput.backCompleted()
            }
            advanceUi()
            runtime.bridge.flush()
            shadowOf(Looper.getMainLooper()).idle()
            compose.waitForIdle()

            assertEquals(listOf("tu-child" to false), subagentWatchEvents(transport))
            assertNull("关闭嵌套子代理后应清理内层缓存", conversation.subagent("tu-child"))
            assertNotNull("外层子代理缓存不得被误伤清空", conversation.subagent("tu-root"))
            assertEquals("关闭嵌套子代理不得误退外层", 0, rootBackCount)
            compose.onNodeWithText("外层回弹重遮挡后的输出").assertExists()
        } finally {
            transport.shutdown()
        }
    }
}
