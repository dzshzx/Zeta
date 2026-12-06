package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.Settings
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 确定性回归测试 [HubBridge] 后台对话复用已有 `conv_id` 时的两处并发边界：
 * 1. `bg.open_and_send` 的 `onResult` 已完成绑定后，若 `leaveBackground` 抢在 `call` 返回前解绑， 返回路径不得把已解绑的
 *    `conv_id` 重新写回映射表；
 * 2. 新对话对象接管中枢已有 `conv_id`、全量快照尚未到达前，若先收到省略了大字段（如 `prompts`）的非全量增量， 不得用半残增量污染新对象状态，应保持等待并请求全量对齐。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubConversationBridgeBackgroundRaceTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private lateinit var deviceSettings: DeviceSettingsStore
    private lateinit var conversations: ConversationStore
    private lateinit var baseTransport: InMemoryHubTransport
    private var activeBridge: HubBridge? = null

    @Before
    fun setUp() {
        deviceSettings = DeviceSettingsStore(Settings.of(app), bridgeProvider = { activeBridge })
        conversations = ConversationStore(deviceSettings, bridgeProvider = { activeBridge })
        baseTransport = InMemoryHubTransport(initialSeq = 1L)
    }

    @After
    fun tearDown() {
        activeBridge?.close()
        activeBridge = null
        baseTransport.shutdown()
    }

    @Test
    fun leaveBackgroundAfterOpenResultDoesNotGetRevivedOnCallReturn() {
        val convId = "r-conv0001/1"
        val onResultDone = CountDownLatch(1)
        val allowOpenReturn = CountDownLatch(1)
        val leaveRpcDone = CountDownLatch(1)

        baseTransport.onCall("bg.open_and_send") {
            buildJsonObject {
                put("conv_id", convId)
                put("backend", "r-conv0001")
                put("session_id", "sid-1")
                put("key", "c1")
                put("title", "待答后台")
                put("cwd", "/workspace")
                put("harness", Harnesses.CLAUDE)
                put("busy", true)
                put("prompts", buildJsonArray {})
            }
        }
        baseTransport.onCall("bg.leave") {
            leaveRpcDone.countDown()
            buildJsonObject { put("ok", true) }
        }
        baseTransport.onCall("answer") { buildJsonObject { put("ok", true) } }

        val transport =
            object : HubTransport by baseTransport {
                override fun call(
                    method: String,
                    params: JsonObject,
                    timeoutMs: Long,
                    onResult: ((JsonElement) -> Unit)?,
                ): JsonElement {
                    if (method != "bg.open_and_send") {
                        return baseTransport.call(method, params, timeoutMs, onResult)
                    }
                    val result = baseTransport.call(method, params, timeoutMs, onResult)
                    onResultDone.countDown()
                    assertTrue(
                        "等待 leaveBackground 完成超时",
                        allowOpenReturn.await(5, TimeUnit.SECONDS),
                    )
                    return result
                }
            }

        val bridge =
            HubBridge(
                    deviceSettings = deviceSettings,
                    conversations = conversations,
                    clientProvider = { transport },
                )
                .also { activeBridge = it }

        val bgAnswer =
            Conversation(
                store = conversations,
                cwd = "/workspace",
                sessionId = "sid-1",
                title = "待答后台",
                backend = "r-conv0001",
                harness = Harnesses.CLAUDE,
            )
        conversations.park(bgAnswer)

        bridge.conversations.answer(bgAnswer, "req-1", PermissionReply.Allow)
        assertTrue("等待 bg.open_and_send onResult 超时", onResultDone.await(5, TimeUnit.SECONDS))
        assertEquals(convId, bridge.convIdOf(bgAnswer))

        bridge.conversations.leaveBackground(bgAnswer)
        assertTrue("等待 bg.leave 执行超时", leaveRpcDone.await(5, TimeUnit.SECONDS))

        allowOpenReturn.countDown()
        bridge.flush()

        assertNull(
            "leaveBackground 解绑后，bg.open_and_send 返回路径不得复活 conv_id",
            bridge.convIdOf(bgAnswer),
        )
    }

    @Test
    fun partialDeltaWithOmittedPromptsDoesNotPolluteReboundConversationBeforeFullResync() {
        val convId = "r-conv0001/1"
        val fullChat = buildJsonObject {
            put("conv_id", convId)
            put("backend", "r-conv0001")
            put("busy", true)
            put("connected", true)
            put("session", "sid-1")
            put("cwd", "/workspace")
            put("harness", Harnesses.CLAUDE)
            put(
                "prompts",
                buildJsonArray {
                    add(
                        buildJsonObject {
                            put("kind", "permission")
                            put("request_id", "req-1")
                            put("tool_name", "Bash")
                        },
                    )
                },
            )
        }
        baseTransport.setSnapshot(
            buildJsonObject {
                put("seq", 1L)
                put("conversations", buildJsonArray { add(fullChat) })
            },
            snapshotSeq = 1L,
        )

        var suppressSnapshot = false
        val transport =
            object : HubTransport by baseTransport {
                override fun requestSnapshot() {
                    if (suppressSnapshot) return
                    baseTransport.requestSnapshot()
                }
            }

        baseTransport.onCall("open") { buildJsonObject { put("conv_id", convId) } }

        val bridge =
            HubBridge(
                    deviceSettings = deviceSettings,
                    conversations = conversations,
                    clientProvider = { transport },
                )
                .also { activeBridge = it }

        // 先完成初始同步，使 knownServerConvIds 包含 convId
        bridge.bindClient(transport)
        transport.ensureInitialSnapshot()
        bridge.flush()
        shadowOf(app.mainLooper).idle()

        // 复用当前空前台 Conversation 接管中枢已有的 convId，且暂缓全量快照返回
        suppressSnapshot = true
        val reopened = conversations.current
        bridge.conversations.openSession(
            reopened,
            backend = "r-conv0001",
            sessionId = "sid-1",
            file = null,
            cwd = "/workspace",
            title = "重开对话",
            harness = Harnesses.CLAUDE,
        )
        bridge.flush()
        assertEquals(convId, bridge.convIdOf(reopened))

        // 在全量快照返回前，先到达一条省略 prompts 的非全量增量（busy=true）
        baseTransport.pushDelta(
            buildJsonObject {
                put("seq", 2L)
                put("base_seq", 1L)
                put("full", false)
                put(
                    "conversations",
                    buildJsonArray {
                        add(
                            buildJsonObject {
                                put("conv_id", convId)
                                put("backend", "r-conv0001")
                                put("busy", true)
                                put("connected", true)
                            },
                        )
                    },
                )
            },
        )
        shadowOf(app.mainLooper).idle()

        assertFalse(
            "全量对齐到达前，省略 prompts 的半残增量不得把新绑定的对话置为 busy=true 且 pending=null",
            reopened.busy && reopened.pending == null,
        )

        // 全量快照到达后，完整状态（含 pending）正确落地
        suppressSnapshot = false
        baseTransport.requestSnapshot()
        shadowOf(app.mainLooper).idle()
        assertTrue(reopened.busy)
        assertTrue(reopened.pending != null)
    }
}
