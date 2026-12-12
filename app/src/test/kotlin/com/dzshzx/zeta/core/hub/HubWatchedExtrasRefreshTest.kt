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

/**
 * 看着后台任务输出时何时整份拉取 `taskoutput`：当前对话的任务字段带了新值或增量里没有对话变化（核心单独推来的输出）时立刻拉；
 * 别的对话在流式输出时不再每条增量都拉，只按固定间隔补拉一次，接住和别的变化合并进同一份增量的输出推送。
 */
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
                        // 正在跑的后台对话：整份快照里就建好并绑定，之后的增量直接落到它上面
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

        // 立刻拉过后撤掉补拉，不会一秒后再拉一次
        advance(Duration.ofSeconds(1))
        assertEquals(1, taskOutputCalls())
    }

    @Test
    fun deltaWithoutConversationChangesRefetchesImmediately() {
        // 核心单独推来的任务输出只推高统一序号，增量里没有任何对话变化
        transport.pushDelta(
            buildJsonObject {
                put("seq", transport.nextSeq())
                put("full", false)
            },
        )
        settle()
        assertEquals(1, taskOutputCalls())
    }

    /** 工作流页和执行树页看的是中枢里的同一种看板：关掉其中一页时另一页还要接着收推送，两页都关了才停。 */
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
