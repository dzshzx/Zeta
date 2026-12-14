package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.Settings
import java.time.Duration
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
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
        bridge.conversations.openSession(
            current,
            backend = BACKEND,
            sessionId = "sid-fg",
            file = null,
            cwd = "/workspace",
            title = "前台",
            harness = Harnesses.CLAUDE,
        )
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
    fun otherConversationStreamingDoesNotRefetchOnEveryDelta() {
        val snapshots = transport.snapshotRequests
        repeat(5) { i -> pushChat(BG, text = "后台第 $i 段") }
        settle()
        assertEquals("后台对话的增量不应触发整份重同步", snapshots, transport.snapshotRequests)
        assertEquals("别的对话变化不立刻拉取", 0, taskOutputCalls())

        advance(Duration.ofSeconds(1))
        assertEquals("一秒内的多条增量只补拉一次", 1, taskOutputCalls())

        advance(Duration.ofSeconds(1))
        assertEquals("没有新增量时不再补拉", 1, taskOutputCalls())
    }

    @Test
    fun currentConversationTasksChangeRefetchesImmediately() {
        pushChat(BG, text = "后台")
        pushChat(FG, tasks = true)
        settle()
        assertEquals("当前对话的任务字段变了立刻拉取", 1, taskOutputCalls())

        advance(Duration.ofSeconds(1))
        assertEquals(1, taskOutputCalls())
    }

    @Test
    fun deltaWithoutConversationChangesRefetchesImmediately() {
        transport.pushDelta(
            buildJsonObject {
                put("seq", transport.nextSeq())
                put("full", false)
            },
        )
        settle()
        assertEquals(1, taskOutputCalls())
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
        assertEquals("local.set_timezone", transport.recordedCalls.first().method)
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
        assertEquals(listOf("local.set_timezone"), transport.recordedCalls.map { it.method })
    }

    @Test
    fun closingOneBoardKeepsTheSharedSubscription() {
        val conv = conversations.current
        bridge.conversations.watchWorkflow(conv, "w1", on = true)
        bridge.conversations.watchAgentTree(conv, on = true)
        settle()
        bridge.conversations.watchAgentTree(conv, on = false)
        settle()
        assertEquals("工作流页还开着", 0, boardStops())
        bridge.conversations.watchWorkflow(conv, "w1", on = false)
        settle()
        assertEquals(1, boardStops())
    }

    private fun boardStops(): Int =
        transport.calls("watch").count {
            it.params["kind"]?.jsonPrimitive?.content == "agent_tree" &&
                it.params["on"]?.jsonPrimitive?.boolean == false
        }

    private fun pushChat(convId: String, text: String? = null, tasks: Boolean = false) {
        val chat = buildJsonObject {
            put("conv_id", convId)
            put("backend", BACKEND)
            put("busy", true)
            put("connected", true)
            if (text != null) put("title", text)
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
