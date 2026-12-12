package com.dzshzx.zeta.ui.tasks

import android.os.Looper
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.TaskOutput
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.conv.AgentTreeMessage
import com.dzshzx.zeta.core.conv.AgentTreePage
import com.dzshzx.zeta.core.conv.ConvSubagent
import com.dzshzx.zeta.core.conv.SubagentState
import com.dzshzx.zeta.core.conv.SwarmChannel
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.SubagentScreen
import com.dzshzx.zeta.ui.chat.pushChat
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.robolectric.Shadows.shadowOf

/**
 * 详情页（执行树看板、协同工作板、子代理查看页与后台任务详情）的生命周期订阅行为：
 * - `ON_STOP` 暂停远端 `watch` 轮询且保留本地缓存与当前筛选词，并冻结 `whileStarted` 界面读取；
 * - `ON_START` 按最新筛选词恢复远端订阅；
 * - 离开页面销毁组合时清理本地缓存（处于停止态离开不重复退订）。
 */
@Category(RobolectricTests::class)
class DetailWatchLifecycleTest : ComposeUiTest() {
    private val transports = mutableListOf<InMemoryHubTransport>()

    @After
    fun cleanUpTransports() {
        transports.forEach { transport ->
            try {
                transport.shutdown()
            } catch (_: Throwable) {}
        }
        transports.clear()
    }

    private data class WatchEvent(val kind: String, val on: Boolean, val id: String = "")

    private class TestOwner : LifecycleOwner {
        val registry: LifecycleRegistry =
            LifecycleRegistry.createUnsafe(this).apply { currentState = Lifecycle.State.RESUMED }
        override val lifecycle: Lifecycle
            get() = registry
    }

    private fun prepareConversation(
        transport: InMemoryHubTransport,
        harness: String = Harnesses.AGY,
    ): Pair<ZetaRuntime, Conversation> {
        transports += transport
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        settle(runtime)
        val convId = runtime.bridge.convIdOf(conversation)!!
        transport.pushChat(convId, full = true, backend = Backends.LOCAL, harness = harness) {
            put("title", "详情生命周期测试")
            put("process", true)
        }
        settle(runtime)
        return runtime to conversation
    }

    private fun settle(runtime: ZetaRuntime) {
        compose.waitForIdle()
        runtime.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
        runtime.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
    }

    private fun watchEvents(transport: InMemoryHubTransport, kind: String): List<WatchEvent> =
        transport
            .calls("watch")
            .filter { it.params.str("kind") == kind }
            .map { call ->
                WatchEvent(
                    kind = call.params.str("kind").orEmpty(),
                    on = (call.params["on"] as? JsonPrimitive)?.boolean == true,
                    id = call.params.str("id").orEmpty(),
                )
            }

    @Test
    fun agentTreeBoardScreenPausesWatchPreservesCacheAndFilterAndClearsOnDispose() {
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("agent_tree") { params ->
                val nodeId = params.str("node_id").orEmpty()
                val msgs = buildJsonArray {
                    if (nodeId.isEmpty() || nodeId == "n1") {
                        add(
                            buildJsonObject {
                                put("id", "m1")
                                put("nodeId", "n1")
                                put("fromId", "n1")
                                put("fromLabel", "节点一")
                                put("kind", "report")
                                put("kindText", "汇报")
                                put("preview", "来自节点一的消息")
                            },
                        )
                    }
                    if (nodeId.isEmpty() || nodeId == "n2") {
                        add(
                            buildJsonObject {
                                put("id", "m2")
                                put("nodeId", "n2")
                                put("fromId", "n2")
                                put("fromLabel", "节点二")
                                put("kind", "report")
                                put("kindText", "汇报")
                                put("preview", "来自节点二的消息")
                            },
                        )
                    }
                }
                buildJsonObject {
                    put("watched", true)
                    put("loaded", true)
                    put("title", "执行树测试")
                    put("totalMessages", 2)
                    put("nodeFilter", nodeId)
                    put(
                        "filterChoices",
                        buildJsonArray {
                            add(
                                buildJsonObject {
                                    put("id", "n1")
                                    put("label", "节点一")
                                },
                            )
                            add(
                                buildJsonObject {
                                    put("id", "n2")
                                    put("label", "节点二")
                                },
                            )
                        },
                    )
                    put("messages", msgs)
                }
            }
        val (runtime, conversation) = prepareConversation(transport)
        transport.clearCalls()

        val owner = TestOwner()
        var visible by mutableStateOf(true)
        compose.setContent {
            CompositionLocalProvider(LocalLifecycleOwner provides owner) {
                ProvideAppModules(runtime) {
                    ZetaTheme(windowBackdrop = false) {
                        if (visible) {
                            AgentTreeBoardScreen(conversationKey = conversation.key, onBack = {})
                        }
                    }
                }
            }
        }
        settle(runtime)

        assertEquals(listOf(WatchEvent("agent_tree", true)), watchEvents(transport, "agent_tree"))
        assertEquals(
            listOf(""),
            transport.calls("agent_tree").map { it.params.str("node_id").orEmpty() },
        )
        assertNotNull(conversation.agentTreeBoard)

        // 切到汇报页签并选中节点一筛选
        compose.onNodeWithText(Strings.agentTreeTabMessages(2)).performClick()
        settle(runtime)
        compose.onNode(hasText("节点一") and hasClickAction()).performClick()
        settle(runtime)
        assertEquals("n1", transport.calls("agent_tree").last().params.str("node_id").orEmpty())
        compose.onNodeWithText("来自节点一的消息").assertExists()
        assertTrue(
            compose.onAllNodesWithText("来自节点二的消息").fetchSemanticsNodes().isEmpty(),
        )

        // ON_STOP：仅停远端 watch，不清空 agentTreeBoard 缓存与筛选词，并冻结 UI
        transport.clearCalls()
        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        settle(runtime)
        assertEquals(listOf(WatchEvent("agent_tree", false)), watchEvents(transport, "agent_tree"))
        assertNotNull("ON_STOP 不得清空 agentTreeBoard 缓存", conversation.agentTreeBoard)

        compose.runOnUiThread {
            conversation.coreAgentTreeBoard(
                AgentTreePage(
                    loaded = true,
                    title = "执行树测试",
                    totalMessages = 1,
                    messages =
                        listOf(
                            AgentTreeMessage(
                                id = "m-bg",
                                nodeId = "n1",
                                fromLabel = "节点一",
                                kindText = "汇报",
                                preview = "息屏期间后台更新",
                            ),
                        ),
                ),
            )
        }
        settle(runtime)
        assertTrue(
            compose.onAllNodesWithText("息屏期间后台更新").fetchSemanticsNodes().isEmpty(),
        )

        // ON_START：按最新筛选词 n1 恢复订阅与拉取
        transport.clearCalls()
        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.RESUMED }
        settle(runtime)
        assertEquals(listOf(WatchEvent("agent_tree", true)), watchEvents(transport, "agent_tree"))
        assertEquals(
            listOf("n1"),
            transport.calls("agent_tree").map { it.params.str("node_id").orEmpty() },
        )
        compose.onNodeWithText("来自节点一的消息").assertExists()
        assertTrue(
            compose.onAllNodesWithText("来自节点二的消息").fetchSemanticsNodes().isEmpty(),
        )

        // 离页销毁：发 watch=false 且清理本地缓存
        transport.clearCalls()
        compose.runOnUiThread { visible = false }
        settle(runtime)
        assertEquals(listOf(WatchEvent("agent_tree", false)), watchEvents(transport, "agent_tree"))
        assertNull("离页销毁后应清空 agentTreeBoard 缓存", conversation.agentTreeBoard)
    }

    @Test
    fun swarmBoardScreenPausesWatchPreservesFiltersAndClearsOnDisposeEvenWhenStopped() {
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("swarm") { params ->
                val member = params.str("member").orEmpty()
                val msgs = buildJsonArray {
                    if (member.isEmpty() || member == "worker-a") {
                        add(
                            buildJsonObject {
                                put("seq", 1)
                                put("agent", "worker-a")
                                put("text", "默认频道动态")
                                put("channel", "general")
                            },
                        )
                        add(
                            buildJsonObject {
                                put("seq", 2)
                                put("agent", "worker-a")
                                put("text", "设计频道动态")
                                put("channel", "design")
                            },
                        )
                    }
                    if (member.isEmpty() || member == "worker-b") {
                        add(
                            buildJsonObject {
                                put("seq", 3)
                                put("agent", "worker-b")
                                put("text", "其他成员设计动态")
                                put("channel", "design")
                            },
                        )
                    }
                }
                buildJsonObject {
                    put("watched", true)
                    put("loaded", true)
                    put("title", "协同看板测试")
                    put("total", 3)
                    put("memberFilter", member)
                    put(
                        "visibleChannels",
                        buildJsonArray {
                            add(buildJsonObject { put("name", "design") })
                        },
                    )
                    put(
                        "filterChoices",
                        buildJsonArray {
                            add("worker-a")
                            add("worker-b")
                        },
                    )
                    put("messages", msgs)
                }
            }
        val (runtime, conversation) = prepareConversation(transport)
        transport.clearCalls()

        val owner = TestOwner()
        var visible by mutableStateOf(true)
        compose.setContent {
            CompositionLocalProvider(LocalLifecycleOwner provides owner) {
                ProvideAppModules(runtime) {
                    ZetaTheme(windowBackdrop = false) {
                        if (visible) {
                            SwarmBoardScreen(conversationKey = conversation.key, onBack = {})
                        }
                    }
                }
            }
        }
        settle(runtime)

        assertEquals(listOf(WatchEvent("swarm", true)), watchEvents(transport, "swarm"))
        assertNotNull(conversation.swarmBoard)

        // 切到消息板，选中成员 worker-a 与频道 #design
        compose.onNodeWithText(Strings.swarmTabFeed(3)).performClick()
        settle(runtime)
        compose.onNode(hasText("worker-a") and hasClickAction()).performClick()
        settle(runtime)
        compose.onNode(hasText("#design") and hasClickAction()).performClick()
        settle(runtime)
        compose.onNodeWithText("设计频道动态").assertExists()
        assertTrue(compose.onAllNodesWithText("默认频道动态").fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodesWithText("其他成员设计动态").fetchSemanticsNodes().isEmpty())

        // ON_STOP：停远端 watch，保留 swarmBoard 与筛选词
        transport.clearCalls()
        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        settle(runtime)
        assertEquals(listOf(WatchEvent("swarm", false)), watchEvents(transport, "swarm"))
        assertNotNull("ON_STOP 不得清空 swarmBoard 缓存", conversation.swarmBoard)

        compose.runOnUiThread {
            conversation.coreSwarmBoard(
                SwarmPage(
                    loaded = true,
                    title = "协同看板测试",
                    total = 1,
                    visibleChannels = listOf(SwarmChannel(name = "design")),
                    messages =
                        listOf(
                            SwarmMessage(
                                seq = 99,
                                agent = "worker-a",
                                text = "息屏期间协同动态",
                                channel = "design",
                            ),
                        ),
                ),
            )
        }
        settle(runtime)
        assertTrue(compose.onAllNodesWithText("息屏期间协同动态").fetchSemanticsNodes().isEmpty())

        // ON_START：带最新成员筛选词 worker-a 恢复订阅，频道筛选 #design 亦保留
        transport.clearCalls()
        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.RESUMED }
        settle(runtime)
        assertEquals(listOf(WatchEvent("swarm", true)), watchEvents(transport, "swarm"))
        assertEquals(
            listOf("worker-a"),
            transport.calls("swarm").map { it.params.str("member").orEmpty() },
        )
        compose.onNodeWithText("设计频道动态").assertExists()
        assertTrue(compose.onAllNodesWithText("默认频道动态").fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodesWithText("其他成员设计动态").fetchSemanticsNodes().isEmpty())

        // 停止态下离页销毁：不重复发 watch=false，仍正常清理 swarmBoard 缓存
        transport.clearCalls()
        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        settle(runtime)
        assertEquals(listOf(WatchEvent("swarm", false)), watchEvents(transport, "swarm"))
        assertNotNull(conversation.swarmBoard)

        transport.clearCalls()
        compose.runOnUiThread { visible = false }
        settle(runtime)
        assertEquals(emptyList<WatchEvent>(), watchEvents(transport, "swarm"))
        assertNull("停止态离页销毁后也应清空 swarmBoard 缓存", conversation.swarmBoard)
    }

    /** 工作流页订阅的是执行树那块看板：退到后台停掉、留着已读到的，回来按同一次工作流重读，离开时清掉。 */
    @Test
    fun workflowScreenPausesWatchAndRereadsSameRun() {
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("workflow") { params ->
                buildJsonObject {
                    put("loaded", true)
                    put("id", params.str("task").orEmpty())
                    put("title", "清理四个仓")
                    put("mark", "running")
                }
            }
        val (runtime, conversation) = prepareConversation(transport, harness = Harnesses.CLAUDE)
        transport.clearCalls()

        val owner = TestOwner()
        var visible by mutableStateOf(true)
        compose.setContent {
            CompositionLocalProvider(LocalLifecycleOwner provides owner) {
                ProvideAppModules(runtime) {
                    ZetaTheme(windowBackdrop = false) {
                        if (visible) WorkflowScreen(conversation.key, "wf-1", onBack = {})
                    }
                }
            }
        }
        settle(runtime)
        assertEquals(listOf(WatchEvent("agent_tree", true)), watchEvents(transport, "agent_tree"))
        assertEquals("wf-1", transport.calls("workflow").single().params.str("task"))
        compose.onNodeWithText("清理四个仓").assertExists()

        transport.clearCalls()
        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        settle(runtime)
        assertEquals(listOf(WatchEvent("agent_tree", false)), watchEvents(transport, "agent_tree"))
        assertNotNull("退到后台不清已读到的", conversation.workflowPage)

        transport.clearCalls()
        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.RESUMED }
        settle(runtime)
        assertEquals(listOf(WatchEvent("agent_tree", true)), watchEvents(transport, "agent_tree"))
        assertEquals("wf-1", transport.calls("workflow").single().params.str("task"))

        transport.clearCalls()
        compose.runOnUiThread { visible = false }
        settle(runtime)
        assertEquals(listOf(WatchEvent("agent_tree", false)), watchEvents(transport, "agent_tree"))
        assertNull("离开后清掉", conversation.workflowPage)
    }

    @Test
    fun subagentScreenPausesWatchFreezesWhileStoppedAndClearsOnDisposeAndRetry() {
        val currentStep = AtomicReference("初始子代理步骤")
        val failRead = AtomicBoolean(false)
        val retryEntered = AtomicReference<CountDownLatch?>(null)
        val retryRelease = AtomicReference<CountDownLatch?>(null)
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("subagent") {
                retryEntered.get()?.countDown()
                retryRelease.get()?.await(5, TimeUnit.SECONDS)
                if (failRead.get()) {
                    buildJsonObject {
                        put("state", "read_failed")
                        put("failure", "读取日志失败")
                    }
                } else {
                    buildJsonObject {
                        put("state", "running")
                        put(
                            "items",
                            buildJsonArray {
                                add(
                                    buildJsonObject {
                                        put("kind", "answer")
                                        put("id", "a-sub")
                                        put("text", currentStep.get())
                                    },
                                )
                            },
                        )
                    }
                }
            }
        val (runtime, conversation) = prepareConversation(transport, harness = Harnesses.CLAUDE)
        transport.clearCalls()

        val owner = TestOwner()
        var visible by mutableStateOf(true)
        compose.setContent {
            CompositionLocalProvider(LocalLifecycleOwner provides owner) {
                ProvideAppModules(runtime) {
                    ZetaTheme(windowBackdrop = false) {
                        if (visible) {
                            SubagentScreen(
                                conversationKey = conversation.key,
                                toolUseId = "tu-1",
                                onBack = {},
                            )
                        }
                    }
                }
            }
        }
        settle(runtime)

        assertEquals(
            listOf(WatchEvent("subagent", true, "tu-1")),
            watchEvents(transport, "subagent"),
        )
        assertNotNull(conversation.subagent("tu-1"))
        compose.onNodeWithText("初始子代理步骤").assertExists()

        // ON_STOP：停远端 watch，不清空 subagents 缓存，且后续推送不触发界面更新（whileStarted 生效）
        transport.clearCalls()
        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        settle(runtime)
        assertEquals(
            listOf(WatchEvent("subagent", false, "tu-1")),
            watchEvents(transport, "subagent"),
        )
        assertNotNull("ON_STOP 不得清空 subagent 缓存", conversation.subagent("tu-1"))

        compose.runOnUiThread {
            conversation.coreSubagent(
                ConvSubagent(
                    toolUseId = "tu-1",
                    state = SubagentState.Running,
                    items = emptyList(),
                    error = "后台期间不应渲染的错误",
                ),
            )
        }
        settle(runtime)
        assertTrue(
            compose.onAllNodesWithText("后台期间不应渲染的错误").fetchSemanticsNodes().isEmpty(),
        )
        compose.onNodeWithText("初始子代理步骤").assertExists()

        // ON_START：恢复远端订阅并补齐最新步骤
        transport.clearCalls()
        currentStep.set("恢复后子代理步骤")
        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.RESUMED }
        settle(runtime)
        assertEquals(
            listOf(WatchEvent("subagent", true, "tu-1")),
            watchEvents(transport, "subagent"),
        )
        compose.onNodeWithText("恢复后子代理步骤").assertExists()

        // 读取失败点重试时先清理本地缓存回到加载态，再重新订阅
        failRead.set(true)
        compose.runOnUiThread {
            conversation.coreSubagent(
                ConvSubagent(
                    toolUseId = "tu-1",
                    state = SubagentState.ReadFailed,
                    failure = "读取日志失败",
                ),
            )
        }
        settle(runtime)
        compose.onNodeWithText("读取日志失败").assertExists()

        val entered = CountDownLatch(1)
        val release = CountDownLatch(1)
        retryEntered.set(entered)
        retryRelease.set(release)
        failRead.set(false)
        currentStep.set("重试成功步骤")
        transport.clearCalls()
        compose.onNode(hasContentDescription(Strings.commonRetry())).performClick()
        compose.waitForIdle()
        assertNull("点重试时应立即清理旧缓存以便界面回到加载态", conversation.subagent("tu-1"))
        assertTrue(entered.await(5, TimeUnit.SECONDS))
        release.countDown()
        retryEntered.set(null)
        retryRelease.set(null)
        settle(runtime)
        assertEquals(
            listOf(WatchEvent("subagent", false, "tu-1"), WatchEvent("subagent", true, "tu-1")),
            watchEvents(transport, "subagent"),
        )
        compose.onNodeWithText("重试成功步骤").assertExists()

        // 离页销毁：停订并清理本地缓存
        transport.clearCalls()
        compose.runOnUiThread { visible = false }
        settle(runtime)
        assertEquals(
            listOf(WatchEvent("subagent", false, "tu-1")),
            watchEvents(transport, "subagent"),
        )
        assertNull("离页销毁后应清空 subagent 缓存", conversation.subagent("tu-1"))
    }

    @Test
    fun taskDetailPausesWatchTaskOutputAndFreezesOutputWhileStopped() {
        val outputText = AtomicReference("初始命令输出")
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("taskoutput") {
                val text = outputText.get()
                buildJsonObject {
                    put("got", true)
                    put("text", text)
                    put("total_bytes", text.length.toLong())
                    put("truncated", false)
                }
            }
        val (runtime, conversation) = prepareConversation(transport, harness = Harnesses.CLAUDE)
        val convId = runtime.bridge.convIdOf(conversation)!!
        transport.pushChat(
            convId,
            full = true,
            backend = Backends.LOCAL,
            harness = Harnesses.CLAUDE,
        ) {
            put("title", "任务输出生命周期测试")
            put("process", true)
            put(
                "tasks",
                JsonArray(
                    listOf(
                        buildJsonObject {
                            put("id", "t-cmd")
                            put("type", "local_bash")
                            put("kind", "command")
                            put("description", "测试命令任务")
                            put("command", "echo hi")
                            put("started_at", 1_700_000_000_000L)
                            put("state", "running")
                        },
                    ),
                ),
            )
            put(
                "background",
                buildJsonObject { put("extra", JsonArray(listOf(JsonPrimitive("t-cmd")))) },
            )
        }
        settle(runtime)
        transport.clearCalls()

        val owner = TestOwner()
        var visible by mutableStateOf(true)
        compose.setContent {
            CompositionLocalProvider(LocalLifecycleOwner provides owner) {
                ProvideAppModules(runtime) {
                    ZetaTheme(windowBackdrop = false) {
                        if (visible) {
                            BackgroundTasksScreen(
                                scope = conversation.key,
                                onBack = {},
                                onOpenConversation = {},
                            )
                        }
                    }
                }
            }
        }
        settle(runtime)

        // 点进任务详情页
        compose.onNodeWithText("测试命令任务").performClick()
        settle(runtime)
        assertEquals(listOf(WatchEvent("output", true, "t-cmd")), watchEvents(transport, "output"))
        compose.onNodeWithText("初始命令输出").assertExists()

        // ON_STOP：停掉 watchTaskOutput 且后台更新 output 时界面冻结不重组
        transport.clearCalls()
        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        settle(runtime)
        assertEquals(listOf(WatchEvent("output", false, "t-cmd")), watchEvents(transport, "output"))

        compose.runOnUiThread {
            conversation.coreTaskOutput("t-cmd", TaskOutput("息屏新输出", 15, false))
        }
        settle(runtime)
        assertTrue(compose.onAllNodesWithText("息屏新输出").fetchSemanticsNodes().isEmpty())
        compose.onNodeWithText("初始命令输出").assertExists()

        // ON_START：恢复 watchTaskOutput 并同步显示最新输出
        transport.clearCalls()
        outputText.set("亮屏恢复输出")
        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.RESUMED }
        settle(runtime)
        assertEquals(listOf(WatchEvent("output", true, "t-cmd")), watchEvents(transport, "output"))
        compose.onNodeWithText("亮屏恢复输出").assertExists()

        // 离开页面时取消输出订阅
        transport.clearCalls()
        compose.runOnUiThread { visible = false }
        settle(runtime)
        assertEquals(listOf(WatchEvent("output", false, "t-cmd")), watchEvents(transport, "output"))
    }
}
