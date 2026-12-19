package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.str
import java.time.Duration
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubWatchedExtrasRefreshTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private lateinit var conversations: ConversationStore
    private lateinit var transport: InMemoryHubTransport
    private var activeBridge: HubBridge? = null
    private lateinit var bridge: HubBridge

    @Before
    fun setUp() {
        val deviceSettings =
            DeviceSettingsStore(Settings.of(app), bridgeProvider = { activeBridge })
        conversations = ConversationStore(deviceSettings, bridgeProvider = { activeBridge })
        transport = InMemoryHubTransport(initialSeq = 1L)
        transport.setSnapshot(
            buildJsonObject {
                put("seq", 1L)
                put("foreground_conv_id", FG)
                put(
                    "conversations",
                    buildJsonArray {
                        add(chat(FG))
                        add(chat(BG, busy = true))
                    },
                )
            },
            snapshotSeq = 1L,
        )
        transport.onCall("open") { buildJsonObject { put("conv_id", FG) } }
        transport.onCall("taskoutput") {
            buildJsonObject {
                put("got", true)
                put("text", "out")
            }
        }
        bridge =
            HubBridge(
                    deviceSettings = deviceSettings,
                    conversations = conversations,
                    clientProvider = { transport },
                )
                .also { activeBridge = it }
        bridge.bindClient(transport)
        transport.ensureInitialSnapshot()
        settle()
        val current = conversations.current
        openSession(current, sessionId = "sid-fg", title = "前台")
        settle()
        assertEquals(FG, bridge.convIdOf(current))
        bridge.conversations.watchTaskOutput(current, "t1", watching = true)
        settle()
        assertEquals("开始看着时先拉一次", 1, taskOutputCalls())
        transport.clearCalls()
    }

    @After
    fun tearDown() {
        activeBridge?.close()
        activeBridge = null
        transport.shutdown()
    }

    @Test
    fun otherConversationStreamingDoesNotRefetchOrScheduleFallback() {
        val snapshots = transport.snapshotRequests
        repeat(5) { i -> pushChat(BG, text = "后台第 $i 段") }
        settle()
        assertEquals("后台对话的增量不应触发整份重同步", snapshots, transport.snapshotRequests)
        assertEquals("别的对话变化不拉取", 0, taskOutputCalls())

        advance(Duration.ofSeconds(2))
        assertEquals("不再存在延迟兜底补拉", 0, taskOutputCalls())
    }

    @Test
    fun currentConversationNonWatchedFieldChangesDoNotRefetch() {
        pushChat(FG, text = "标题变化", tasks = true)
        settle()
        assertEquals("订阅序号未变时不应靠字段嗅探触发拉取", 0, taskOutputCalls())

        advance(Duration.ofSeconds(2))
        assertEquals("订阅序号未变时也不应延迟兜底补拉", 0, taskOutputCalls())
    }

    @Test
    fun eachWatchedRevRefetchesOnlyItsOwnRpc() {
        val conv = conversations.current
        bridge.conversations.watchSubagent(conv, "sub-1", watching = true)
        bridge.conversations.watchSwarm(conv, watching = true, member = "member")
        bridge.conversations.watchAgentTree(conv, on = true, nodeId = "node")
        bridge.conversations.watchWorkflow(conv, "w1", on = true)
        settle()
        transport.clearCalls()

        pushChat(
            BG,
            text = "后台",
            taskOutputRev = 9L,
            subagentRev = 9L,
            swarmBoardRev = 9L,
            agentTreeBoardRev = 9L,
            workflowRev = 9L,
        )
        settle()
        assertEquals(
            "非当前对话的订阅序号变化不触发拉取",
            emptyList<String>(),
            transport.recordedCalls.map { it.method },
        )

        pushChat(FG, taskOutputRev = 1L)
        settle()
        assertEquals(listOf("taskoutput"), transport.recordedCalls.map { it.method })
        transport.clearCalls()

        pushChat(FG, taskOutputRev = 1L, subagentRev = 1L)
        settle()
        assertEquals(listOf("subagent"), transport.recordedCalls.map { it.method })
        transport.clearCalls()

        pushChat(FG, taskOutputRev = 1L, subagentRev = 1L, swarmBoardRev = 1L)
        settle()
        assertEquals(listOf("swarm"), transport.recordedCalls.map { it.method })
        transport.clearCalls()

        pushChat(
            FG,
            taskOutputRev = 1L,
            subagentRev = 1L,
            swarmBoardRev = 1L,
            agentTreeBoardRev = 1L,
        )
        settle()
        assertEquals(listOf("agent_tree"), transport.recordedCalls.map { it.method })
        transport.clearCalls()

        pushChat(
            FG,
            taskOutputRev = 1L,
            subagentRev = 1L,
            swarmBoardRev = 1L,
            agentTreeBoardRev = 1L,
            workflowRev = 1L,
        )
        settle()
        assertEquals(listOf("workflow"), transport.recordedCalls.map { it.method })
        transport.clearCalls()

        pushChat(
            FG,
            text = "流式更新",
            taskOutputRev = 1L,
            subagentRev = 1L,
            swarmBoardRev = 1L,
            agentTreeBoardRev = 1L,
            workflowRev = 1L,
        )
        settle()
        advance(Duration.ofSeconds(2))
        assertEquals(
            "所有序号相同且推进时间后不再重复拉取",
            emptyList<String>(),
            transport.recordedCalls.map { it.method },
        )
    }

    @Test
    fun deltaWithoutConversationChangesDoesNotRefetch() {
        transport.pushDelta(
            buildJsonObject {
                put("seq", transport.nextSeq())
                put("full", false)
            },
        )
        settle()
        advance(Duration.ofSeconds(2))
        assertEquals("无对话变化的增量不再盲刷", 0, taskOutputCalls())
    }

    @Test
    fun fullSnapshotRefreshesWatchedExtrasEvenIfWatchedRevUnchanged() {
        val conv = conversations.current
        bridge.conversations.watchSubagent(conv, "sub-1", watching = true)
        bridge.conversations.watchSwarm(conv, watching = true, member = "member")
        bridge.conversations.watchAgentTree(conv, on = true, nodeId = "node")
        bridge.conversations.watchWorkflow(conv, "w1", on = true)
        settle()
        transport.clearCalls()

        val nextSeq = transport.nextSeq()
        transport.pushDelta(
            buildJsonObject {
                put("seq", nextSeq)
                put("full", true)
                put(
                    "state",
                    buildJsonObject {
                        put("seq", nextSeq)
                        put("foreground_conv_id", FG)
                        put("conversations", buildJsonArray { add(chat(FG)) })
                    },
                )
            },
        )
        settle()
        assertEquals(
            "全量快照应刷新全部已订阅扩展",
            setOf("taskoutput", "subagent", "swarm", "agent_tree", "workflow"),
            transport.recordedCalls.map { it.method }.toSet(),
        )
    }

    @Test
    fun changingTimeZoneRefreshesOpenBoardsAfterSyncAndKeepsSelection() {
        val conv = conversations.current
        bridge.conversations.watchAgentTree(conv, on = true, nodeId = "node")
        bridge.conversations.watchSwarm(conv, watching = true, member = "member")
        settle()
        transport.clearCalls()

        bridge.conversations.syncTimeZone("Asia/Shanghai")
        settle()
        assertEquals("app.set_timezone", transport.recordedCalls.first().method)
        assertEquals(
            "node",
            transport.calls("agent_tree").single().params["node_id"]?.jsonPrimitive?.content,
        )
        assertEquals(
            "member",
            transport.calls("swarm").single().params["member"]?.jsonPrimitive?.content,
        )
        assertEquals(0, taskOutputCalls())

        bridge.conversations.watchAgentTree(conv, on = false)
        bridge.conversations.watchSwarm(conv, watching = false)
        settle()
        transport.clearCalls()
        bridge.conversations.syncTimeZone("America/New_York")
        settle()
        assertEquals(listOf("app.set_timezone"), transport.recordedCalls.map { it.method })
    }

    @Test
    fun treeBoardAndWorkflowPageRefreshOnTheirOwnRevs() {
        val conv = conversations.current
        bridge.conversations.watchWorkflow(conv, "w1", on = true)
        bridge.conversations.watchAgentTree(conv, on = true)
        settle()
        transport.clearCalls()

        pushChat(FG, workflowRev = 1L)
        settle()
        assertEquals("工作流的进展只重拉工作流页", listOf("workflow"), transport.recordedCalls.map { it.method })
        transport.clearCalls()

        pushChat(FG, agentTreeBoardRev = 1L, workflowRev = 1L)
        settle()
        assertEquals(1, transport.calls("agent_tree").size)
        assertEquals("执行树的变化不重拉工作流页", 0, transport.calls("workflow").size)
    }

    @Test
    fun eachBoardStopsItsOwnSubscription() {
        val conv = conversations.current
        bridge.conversations.watchWorkflow(conv, "w1", on = true)
        bridge.conversations.watchAgentTree(conv, on = true)
        settle()
        transport.clearCalls()
        bridge.conversations.watchAgentTree(conv, on = false)
        // 换看另一次工作流时，新页先打开、旧页后关掉，停的只能是旧的那次。
        bridge.conversations.watchWorkflow(conv, "w2", on = true)
        bridge.conversations.watchWorkflow(conv, "w1", on = false)
        settle()
        assertEquals(listOf("agent_tree off", "workflow w2 on", "workflow w1 off"), boardWatches())
        assertTrue(bridge.conversations.isConversationWatched(conv))

        transport.clearCalls()
        pushChat(FG, workflowRev = 1L)
        settle()
        assertEquals(
            "w2",
            transport.calls("workflow").single().params["task"]?.jsonPrimitive?.content,
        )
        bridge.conversations.watchWorkflow(conv, "w2", on = false)
        bridge.conversations.watchTaskOutput(conv, "t1", watching = false)
        settle()
        assertFalse(bridge.conversations.isConversationWatched(conv))
    }

    @Test
    fun detachingConversationClearsPendingTaskOutputRefresh() {
        val conv = conversations.current
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val calls = AtomicInteger(0)
        transport.onCall("taskoutput") {
            if (calls.incrementAndGet() == 1) {
                started.countDown()
                check(release.await(5, TimeUnit.SECONDS)) { "等待放行首轮 taskoutput 超时" }
            }
            buildJsonObject {
                put("got", true)
                put("text", "out")
            }
        }

        pushChat(FG, taskOutputRev = 1L)
        shadowOf(app.mainLooper).idle()
        assertTrue("首轮 taskoutput 应已进入在途状态", started.await(5, TimeUnit.SECONDS))

        pushChat(FG, taskOutputRev = 2L)
        shadowOf(app.mainLooper).idle()
        bridge.conversations.detachBackend(conv.backend)

        release.countDown()
        settle()
        assertEquals("解绑对话后不应再补拉待派发的 taskoutput 刷新", 1, taskOutputCalls())
    }

    @Test
    fun unwatchingLastTaskDropsPendingRefreshWithoutStaleRefetch() {
        val conv = conversations.current
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val calls = AtomicInteger(0)
        transport.onCall("taskoutput") {
            if (calls.incrementAndGet() == 1) {
                started.countDown()
                check(release.await(5, TimeUnit.SECONDS)) { "等待放行首轮 taskoutput 超时" }
            }
            buildJsonObject {
                put("got", true)
                put("text", "out")
            }
        }

        pushChat(FG, taskOutputRev = 1L)
        shadowOf(app.mainLooper).idle()
        assertTrue("首轮 taskoutput 应已进入在途状态", started.await(5, TimeUnit.SECONDS))

        pushChat(FG, taskOutputRev = 2L)
        shadowOf(app.mainLooper).idle()
        bridge.conversations.watchTaskOutput(conv, "t1", watching = false)

        release.countDown()
        settle()
        assertEquals("取消最后一个订阅后不应再执行滞留的待派发刷新", 1, taskOutputCalls())

        bridge.conversations.watchTaskOutput(conv, "t1", watching = true)
        settle()
        assertEquals("重新订阅后只应触发本次首拉，不应重放已丢弃的旧刷新", 2, taskOutputCalls())
    }

    @Test
    fun unwatchingLastTaskThenResubscribingAndBumpingRevRefreshesOnce() {
        val conv = conversations.current
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val calls = AtomicInteger(0)
        transport.onCall("taskoutput") {
            if (calls.incrementAndGet() == 1) {
                started.countDown()
                check(release.await(5, TimeUnit.SECONDS)) { "等待放行首轮 taskoutput 超时" }
            }
            buildJsonObject {
                put("got", true)
                put("text", "out")
            }
        }

        pushChat(FG, taskOutputRev = 1L)
        shadowOf(app.mainLooper).idle()
        assertTrue("首轮 taskoutput 应已进入在途状态", started.await(5, TimeUnit.SECONDS))

        pushChat(FG, taskOutputRev = 2L)
        shadowOf(app.mainLooper).idle()
        bridge.conversations.watchTaskOutput(conv, "t1", watching = false)
        bridge.conversations.watchTaskOutput(conv, "t1", watching = true)
        pushChat(FG, taskOutputRev = 3L)
        shadowOf(app.mainLooper).idle()

        release.countDown()
        settle()
        assertEquals("应包含首轮、重新订阅首拉以及新 rev 触发的一次刷新", 3, taskOutputCalls())
    }

    @Test
    fun watchedTasksAndSubagentsAreIsolatedAcrossConversations() {
        val convA = conversations.current
        bridge.conversations.watchSubagent(convA, "sub-a", watching = true)
        // 标记对话 A 正在运行（busy = true），切到对话 B 时会保留在 parked
        pushChat(FG, text = "活跃中")
        settle()

        // 切到第二个对话 B（绑定 BG），不退订对话 A 的 t1 / sub-a
        transport.onCall("new") { buildJsonObject { put("conv_id", BG) } }
        transport.onCall("open") { buildJsonObject { put("conv_id", BG) } }
        conversations.startNew()
        val convB = conversations.current
        openSession(convB, sessionId = "sid-bg", title = "后台")
        settle()
        assertEquals(BG, bridge.convIdOf(convB))
        transport.clearCalls()

        // B 未订阅任何任务输出或子代理时，B 的 rev 变化绝不能拿 A 的 ID 去拉取 B
        pushChat(BG, taskOutputRev = 1L, subagentRev = 1L)
        settle()
        assertEquals("对话 B 未订阅任务输出时不应拉取对话 A 的任务", 0, taskOutputCalls())
        assertEquals("对话 B 未订阅子代理时不应拉取对话 A 的子代理", 0, transport.calls("subagent").size)

        // 在 B 上订阅自己的任务与子代理后，只应拉取 B 自己的 ID
        bridge.conversations.watchTaskOutput(convB, "t-b", watching = true)
        bridge.conversations.watchSubagent(convB, "sub-b", watching = true)
        settle()
        transport.clearCalls()

        pushChat(BG, taskOutputRev = 2L, subagentRev = 2L)
        settle()
        assertEquals(listOf(BG to "t-b"), callTargets("taskoutput", "task"))
        assertEquals(listOf(BG to "sub-b"), callTargets("subagent", "tool_use_id"))

        // 切回对话 A 后，只应拉取 A 自己的 t1 与 sub-a，不混入 B 的 ID
        transport.onCall("open") { buildJsonObject { put("conv_id", FG) } }
        conversations.openConversation(convA.openKey)
        settle()
        assertEquals(convA, conversations.current)
        transport.clearCalls()

        pushChat(FG, taskOutputRev = 1L, subagentRev = 1L)
        settle()
        assertEquals(listOf(FG to "t1"), callTargets("taskoutput", "task"))
        assertEquals(listOf(FG to "sub-a"), callTargets("subagent", "tool_use_id"))
    }

    @Test
    fun detachingBackendClearsConversationWatchedSets() {
        val conv = conversations.current
        bridge.conversations.watchSubagent(conv, "sub-1", watching = true)
        settle()
        assertTrue(bridge.conversations.isConversationWatched(conv))
        transport.clearCalls()

        bridge.conversations.detachBackend(conv.backend)
        assertFalse("解绑后应同步清理活跃详情订阅状态", bridge.conversations.isConversationWatched(conv))
        // 解绑后退订不应向当前前台误发无 conv_id 的 watch(off) RPC
        bridge.conversations.watchTaskOutput(conv, "t1", watching = false)
        bridge.conversations.watchSubagent(conv, "sub-1", watching = false)
        settle()
        assertEquals("解绑后退订不应向中枢发送无归属的 watch RPC", 0, transport.calls("watch").size)

        // 重新绑定同一对话后，旧订阅集合已清空，不应再按旧 ID 拉取
        openSession(conv, sessionId = "sid-fg", title = "前台")
        settle()
        assertEquals(FG, bridge.convIdOf(conv))
        transport.clearCalls()

        pushChat(FG, taskOutputRev = 1L, subagentRev = 1L)
        settle()
        assertEquals("解绑后已清空该对话的任务输出订阅集合", 0, taskOutputCalls())
        assertEquals("解绑后已清空该对话的子代理订阅集合", 0, transport.calls("subagent").size)
    }

    @Test
    fun rebindingConversationToDifferentConvIdClearsPreviousDetailWatches() {
        val conv = conversations.current
        bridge.conversations.watchSubagent(conv, "sub-1", watching = true)
        settle()
        transport.clearCalls()

        // 同一 Conversation 重新 open 拿到不同 conv_id=BG 时，应清掉原 FG 下的任务/子代理订阅
        transport.onCall("open") { buildJsonObject { put("conv_id", BG) } }
        openSession(conv, sessionId = "sid-bg", title = "后台")
        settle()
        assertEquals(BG, bridge.convIdOf(conv))
        assertFalse("改绑到新 conv_id 后应清空旧的详情订阅状态", bridge.conversations.isConversationWatched(conv))
        transport.clearCalls()

        pushChat(BG, taskOutputRev = 1L, subagentRev = 1L)
        settle()
        assertEquals("改绑新 conv_id 后不应再拉取原 conv_id 的任务输出", 0, taskOutputCalls())
        assertEquals("改绑新 conv_id 后不应再拉取原 conv_id 的子代理", 0, transport.calls("subagent").size)
    }

    @Test
    fun rapidUnboundWatchThenUnwatchDuringPendingOpenDoesNotLeakServerSubscription() {
        val openEntered = CountDownLatch(1)
        val releaseOpen = CountDownLatch(1)
        transport.onCall("new") { buildJsonObject { put("conv_id", BG) } }
        transport.onCall("open") {
            openEntered.countDown()
            check(releaseOpen.await(5, TimeUnit.SECONDS)) { "等待放行 open 超时" }
            buildJsonObject { put("conv_id", BG) }
        }

        conversations.startNew()
        val conv = conversations.current
        openSession(conv, sessionId = "sid-bg-race", title = "未绑定竞态")
        assertTrue("open 应已进入控制队列在途状态", openEntered.await(5, TimeUnit.SECONDS))
        transport.clearCalls()

        // 对话尚未完成绑定时快速订阅并立即退订，open 完成后不得在服务端残留孤儿 watch(on) 订阅
        bridge.conversations.watchSubagent(conv, "sub-race", watching = true)
        bridge.conversations.watchSubagent(conv, "sub-race", watching = false)
        bridge.conversations.watchAgentTree(conv, on = true)
        bridge.conversations.watchAgentTree(conv, on = false)

        releaseOpen.countDown()
        settle()
        assertEquals(BG, bridge.convIdOf(conv))
        assertFalse("退订后不应残留活跃订阅状态", bridge.conversations.isConversationWatched(conv))
        assertEquals("未绑定期间已撤回的订阅不应在绑定完成后向服务端漏发 watch(on)", emptyList<String>(), boardWatches())
        assertEquals("已撤回的订阅不应触发首拉", 0, transport.calls("subagent").size)
    }

    private fun openSession(conv: Conversation, sessionId: String, title: String) {
        bridge.conversations.openSession(
            conv,
            backend = BACKEND,
            sessionId = sessionId,
            file = null,
            cwd = "/workspace",
            title = title,
            harness = Harnesses.CLAUDE,
        )
    }

    private fun callTargets(method: String, idKey: String): List<Pair<String?, String?>> =
        transport.calls(method).map { it.params.str("conv_id") to it.params.str(idKey) }

    private fun boardWatches(): List<String> =
        transport.calls("watch").map { call ->
            listOfNotNull(
                    call.params["kind"]?.jsonPrimitive?.content,
                    call.params["id"]?.jsonPrimitive?.content,
                    if (call.params["on"]?.jsonPrimitive?.boolean == true) "on" else "off",
                )
                .joinToString(" ")
        }

    private fun pushChat(
        convId: String,
        text: String? = null,
        tasks: Boolean = false,
        taskOutputRev: Long? = null,
        subagentRev: Long? = null,
        swarmBoardRev: Long? = null,
        agentTreeBoardRev: Long? = null,
        workflowRev: Long? = null,
    ) {
        val chat = buildJsonObject {
            put("conv_id", convId)
            put("backend", BACKEND)
            put("busy", true)
            put("connected", true)
            if (text != null) put("title", text)
            if (taskOutputRev != null) put("task_output_rev", taskOutputRev)
            if (subagentRev != null) put("subagent_rev", subagentRev)
            if (swarmBoardRev != null) put("swarm_board_rev", swarmBoardRev)
            if (agentTreeBoardRev != null) put("agent_tree_board_rev", agentTreeBoardRev)
            if (workflowRev != null) put("workflow_rev", workflowRev)
            if (tasks) {
                put(
                    "tasks",
                    buildJsonArray {
                        add(
                            buildJsonObject {
                                put("id", "t1")
                                put("status", "running")
                            },
                        )
                    },
                )
            }
        }
        transport.pushConversationsDelta(listOf(chat))
    }

    private fun chat(convId: String, busy: Boolean = false): JsonObject = buildJsonObject {
        put("conv_id", convId)
        put("backend", BACKEND)
        put("busy", busy)
        put("connected", true)
        put("session", "sid-$convId")
        put("cwd", "/workspace")
        put("harness", Harnesses.CLAUDE)
    }

    private fun taskOutputCalls(): Int = transport.calls("taskoutput").size

    private fun settle() {
        bridge.flush()
        shadowOf(app.mainLooper).idle()
        bridge.flush()
    }

    private fun advance(duration: Duration) {
        shadowOf(app.mainLooper).idleFor(duration)
        bridge.flush()
    }

    private companion object {
        const val BACKEND = "r-conv0001"
        const val FG = "r-conv0001/1"
        const val BG = "r-conv0001/2"
    }
}
