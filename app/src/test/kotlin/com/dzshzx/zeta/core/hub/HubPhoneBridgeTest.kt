package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.PhoneRegistry
import com.dzshzx.zeta.core.PhoneSession
import com.dzshzx.zeta.core.Unattended
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.testRuntime
import com.dzshzx.zeta.phone.PhoneToolCatalog
import com.dzshzx.zeta.ui.Fixtures
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubPhoneBridgeTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private class RecordingSession(
        private val onHandle: (JsonObject, String) -> Unit = { _, _ -> },
    ) : PhoneSession {
        override var unattended: Unattended? = null
        override val agentDisplayApp: String? = null
        val handled = CopyOnWriteArrayList<Pair<String, String>>()
        val replies = CopyOnWriteArrayList<String>()
        var cancelled = 0
        var detached = 0

        override fun handle(message: JsonObject, harness: String): JsonObject {
            val method = message.str("method").orEmpty()
            handled += method to harness
            onHandle(message, harness)
            return buildJsonObject {
                put("jsonrpc", "2.0")
                put("id", message["id"] ?: JsonPrimitive(1))
                putJsonObject("result") { put("ok", true) }
            }
        }

        override fun onReply(messageId: String) {
            replies += messageId
        }

        override fun cancelWaiting() {
            cancelled++
        }

        override fun onTurnEnded() = Unit

        override fun detach() {
            detached++
        }
    }

    private class RecordingRegistry(
        private val bridged: PhoneSession? = null,
    ) : PhoneRegistry {
        val opened = CopyOnWriteArrayList<Triple<String, String, () -> Boolean>>()
        val calls = CopyOnWriteArrayList<Triple<String, Boolean, String>>()
        val closed = CopyOnWriteArrayList<Pair<String, String>>()

        override fun phoneFor(key: String, backend: String): PhoneSession? = null

        override fun rekey(phone: PhoneSession, from: String, to: String) = Unit

        override fun prune(ids: Set<String>) = Unit

        override fun openBridged(key: String, backend: String, busy: () -> Boolean): PhoneSession? {
            opened += Triple(key, backend, busy)
            return bridged
        }

        override fun bridgeSession(key: String, backend: String): PhoneSession? = bridged

        override fun onBridgeCall(
            key: String,
            started: Boolean,
            backend: String,
            isReleaseGui: Boolean,
            callKind: com.dzshzx.zeta.core.PhoneCallKind,
        ) {
            calls += Triple(key, started, backend)
        }

        override fun onBridgeClosed(key: String, backend: String) {
            closed += key to backend
        }
    }

    private fun phoneCallEvent(
        requestId: String = "req-1",
        convId: String = "r-1/8",
        backend: String = "r-1",
        harness: String = "",
        convKey: String = "",
        messageId: String = "",
        method: String = "initialize",
    ): HubEvent =
        HubEvent(
            type = "phone.call",
            convId = convId,
            backend = backend,
            raw =
                buildJsonObject {
                    putJsonObject("payload") {
                        put("request_id", requestId)
                        if (harness.isNotEmpty()) put("harness", harness)
                        if (convKey.isNotEmpty()) put("conv_key", convKey)
                        if (messageId.isNotEmpty()) put("message_id", messageId)
                        putJsonObject("message") {
                            put("jsonrpc", "2.0")
                            put("id", 2)
                            put("method", method)
                        }
                    }
                },
        )

    @Test
    fun missingPhoneSessionRepliesWithJsonRpcError() {
        val latch = CountDownLatch(1)
        val reqIdRef = AtomicReference<String>()
        val replyRef = AtomicReference<JsonElement>()
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = RecordingRegistry(bridged = null),
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, requestId, response ->
                    reqIdRef.set(requestId)
                    replyRef.set(response)
                    latch.countDown()
                },
            )

        assertTrue(bridge.handleEvent(phoneCallEvent(requestId = "agy-mcp-1")))
        awaitMain(5_000L) { latch.count == 0L }
        assertEquals("agy-mcp-1", reqIdRef.get())
        val obj = replyRef.get() as JsonObject
        assertEquals("2.0", obj["jsonrpc"]?.jsonPrimitive?.content)
        assertEquals(2, obj["id"]?.jsonPrimitive?.int)
        assertEquals(-32000, obj["error"]?.jsonObject?.get("code")?.jsonPrimitive?.int)
    }

    @Test
    fun phoneCallHitsLocalConversationWithoutOpeningBridged() {
        val localSession = RecordingSession()
        val rt =
            testRuntime(
                app = app,
                transport = InMemoryHubTransport(),
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
                phoneRegistry =
                    object : PhoneRegistry {
                        override fun phoneFor(key: String, backend: String): PhoneSession =
                            localSession

                        override fun rekey(phone: PhoneSession, from: String, to: String) = Unit

                        override fun prune(ids: Set<String>) = Unit
                    },
            )
        try {
            val conv =
                Conversation(
                    store = rt.conversations,
                    cwd = "/tmp",
                    sessionId = "s-local",
                    title = "本地对话",
                    backend = "r-1",
                    harness = Harnesses.AGY,
                )
            val registry = RecordingRegistry(bridged = RecordingSession())
            val latch = CountDownLatch(1)
            val replyRef = AtomicReference<JsonElement>()
            val bridge =
                HubPhoneBridge(
                    phoneToolsEnabled = { true },
                    phoneRegistry = registry,
                    main = MainHandler(),
                    resolveConversation = { conv },
                    sendMcpReply = { _, _, response ->
                        replyRef.set(response)
                        latch.countDown()
                    },
                )

            assertTrue(
                bridge.handleEvent(
                    phoneCallEvent(requestId = "conv-1", backend = "r-1", method = "tools/call"),
                ),
            )
            assertTrue("应收到 phone.reply 回调", latch.await(5, TimeUnit.SECONDS))
            assertEquals(listOf("tools/call" to Harnesses.AGY), localSession.handled)
            assertTrue("命中本地对话时不得走 openBridged", registry.opened.isEmpty())
            assertTrue("命中本地对话时不得触发外部胶囊", registry.calls.isEmpty())
            assertEquals(true, (replyRef.get() as JsonObject)["result"]?.jsonObject?.bool("ok"))
        } finally {
            rt.host.shutdown()
        }
    }

    @Test
    fun phoneCallFallsBackToOpenBridgedWithBackendAndDrivesCapsule() {
        val busyDuringHandle = AtomicReference<Boolean>()
        lateinit var registry: RecordingRegistry
        val bridgedSession = RecordingSession { _, _ ->
            busyDuringHandle.set(registry.opened.last().third.invoke())
        }
        registry = RecordingRegistry(bridged = bridgedSession)

        val latch = CountDownLatch(1)
        val replyRef = AtomicReference<JsonElement>()
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = registry,
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, _, response ->
                    replyRef.set(response)
                    latch.countDown()
                },
            )

        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "ext-1",
                    convId = "",
                    backend = "r-workstation",
                    harness = Harnesses.CODEX,
                    convKey = "term-42",
                    method = "tools/call",
                ),
            ),
        )
        awaitMain(5_000L) { latch.count == 0L && registry.calls.size >= 2 }

        assertEquals(1, registry.opened.size)
        assertEquals("term-42", registry.opened.single().first)
        assertEquals("r-workstation", registry.opened.single().second)
        assertEquals(true, busyDuringHandle.get())
        assertFalse("调用结束后 busy 应复位", registry.opened.single().third.invoke())
        assertEquals(
            listOf(
                Triple("term-42", true, "r-workstation"),
                Triple("term-42", false, "r-workstation"),
            ),
            registry.calls,
        )
        assertEquals(listOf("tools/call" to Harnesses.CODEX), bridgedSession.handled)
        assertEquals(true, (replyRef.get() as JsonObject)["result"]?.jsonObject?.bool("ok"))
    }

    @Test
    fun replyStartedCancelAndClientClosedRouteToBridgedSession() {
        val bridgedSession = RecordingSession()
        val registry = RecordingRegistry(bridged = bridgedSession)
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = registry,
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, _, _ -> },
            )

        val replyStarted =
            HubEvent(
                type = "phone.reply_started",
                convId = "",
                backend = "r-2",
                raw =
                    buildJsonObject {
                        putJsonObject("payload") {
                            put("conv_key", "term-9")
                            put("message_id", "msg-123")
                        }
                    },
            )
        val cancel =
            HubEvent(
                type = "phone.cancel",
                convId = "",
                backend = "r-2",
                raw = buildJsonObject { putJsonObject("payload") { put("conv_key", "term-9") } },
            )
        val clientClosed =
            HubEvent(
                type = "phone.client_closed",
                convId = "",
                backend = "r-2",
                raw = buildJsonObject { putJsonObject("payload") { put("client_key", "term-9") } },
            )

        assertTrue(bridge.handleEvent(replyStarted))
        assertTrue(bridge.handleEvent(cancel))
        assertTrue(bridge.handleEvent(clientClosed))
        awaitMain(5_000L) {
            bridgedSession.replies == listOf("msg-123") &&
                bridgedSession.cancelled == 1 &&
                registry.closed == listOf("term-9" to "r-2")
        }
    }

    @Test
    fun closedConversationLetsGoOfItsPhoneOnce() {
        val session = RecordingSession()
        val rt =
            testRuntime(
                app = app,
                transport = InMemoryHubTransport(),
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
                phoneRegistry =
                    object : PhoneRegistry {
                        override fun phoneFor(key: String, backend: String): PhoneSession = session

                        override fun rekey(phone: PhoneSession, from: String, to: String) = Unit

                        override fun prune(ids: Set<String>) = Unit
                    },
            )
        try {
            val conv = rt.conversations.current
            val closed = CopyOnWriteArrayList<String>()
            val bridge =
                HubPhoneBridge(
                    phoneToolsEnabled = { true },
                    phoneRegistry = null,
                    main = MainHandler(),
                    resolveConversation = { conv.takeIf { closed.isEmpty() } },
                    sendMcpReply = { _, _, _ -> },
                    onConvClosed = { closed += it },
                )

            for (type in listOf("conv_closed", "phone_cleanup")) {
                val event =
                    HubEvent(
                        type = type,
                        convId = "c-1",
                        backend = "r-1",
                        raw = JsonObject(emptyMap()),
                    )
                assertTrue(bridge.handleEvent(event))
            }
            awaitMain(5_000L) { closed.size == 2 }
            assertEquals(1, session.detached)
        } finally {
            rt.host.shutdown()
        }
    }

    @Test
    fun phoneConfigFollowsPhoneToolsToggle() {
        val disabled =
            HubPhoneBridge.phoneConfigFor(false, device = "Xiaomi 17", deviceId = "a1b2c3d4e5f6")
        assertFalse(disabled.phone)
        assertTrue(disabled.tools.isEmpty())
        assertEquals("", disabled.instructions)
        assertEquals("Xiaomi 17", disabled.device)
        assertEquals("a1b2c3d4e5f6", disabled.deviceId)

        val enabled =
            HubPhoneBridge.phoneConfigFor(true, device = "Xiaomi 17", deviceId = "a1b2c3d4e5f6")
        assertTrue(enabled.phone)
        assertEquals(PhoneToolCatalog.definitions, enabled.tools)
        assertTrue(enabled.tools.isNotEmpty())
        assertEquals(PhoneToolCatalog.INSTRUCTIONS, enabled.instructions)
        assertTrue(enabled.instructions.isNotBlank())
        assertEquals("Xiaomi 17", enabled.device)
        assertEquals("a1b2c3d4e5f6", enabled.deviceId)

        var toggle = true
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { toggle },
                phoneRegistry = null,
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, _, _ -> },
                deviceName = { "Xiaomi 17" },
                deviceId = { "a1b2c3d4e5f6" },
            )
        val enabledParams = bridge.buildSetConfigParams()
        assertEquals(true, enabledParams.bool("enabled"))
        assertEquals(PhoneToolCatalog.definitions.size, (enabledParams["tools"] as JsonArray).size)
        assertEquals(PhoneToolCatalog.INSTRUCTIONS, enabledParams.str("instructions"))
        assertEquals("Xiaomi 17", enabledParams.str("device"))
        assertEquals("a1b2c3d4e5f6", enabledParams.str("device_id"))

        toggle = false
        val disabledParams = bridge.buildSetConfigParams()
        assertEquals(false, disabledParams.bool("enabled"))
        assertEquals("Xiaomi 17", disabledParams.str("device"))
        assertEquals("a1b2c3d4e5f6", disabledParams.str("device_id"))
    }

    @Test
    fun computeDeviceIdIsStableAnonymous12HexAndIsolatedByPackage() {
        val id1 = HubPhoneBridge.computeDeviceId("android-id-123", "com.dzshzx.zeta")
        val id2 = HubPhoneBridge.computeDeviceId("android-id-123", "com.dzshzx.zeta")
        val devId = HubPhoneBridge.computeDeviceId("android-id-123", "com.dzshzx.zeta.dev")
        val otherDevice = HubPhoneBridge.computeDeviceId("android-id-456", "com.dzshzx.zeta")

        assertEquals(id1, id2)
        assertEquals(12, id1.length)
        assertTrue(id1.all { it in '0'..'9' || it in 'a'..'f' })
        assertFalse(id1 == devId)
        assertFalse(id1 == otherDevice)

        val initWire =
            ZetaHubProtocol.encodeInit(
                id = 1L,
                config =
                    HubInitConfig(
                        dir = "/tmp/hub",
                        device = "Xiaomi 17",
                        deviceId = id1,
                        phoneConfig = HubPhoneBridge.phoneConfigFor(true, "Xiaomi 17", id1),
                    ),
            )
        val initParams = initWire["params"]!!.jsonObject
        assertEquals("Xiaomi 17", initParams.str("device"))
        assertEquals(id1, initParams.str("device_id"))
    }

    @Test
    fun phoneCallResolvesConversationRegisteredOnMainBeforeOpeningBridged() {
        val localSession = RecordingSession()
        val rt =
            testRuntime(
                app = app,
                transport = InMemoryHubTransport(),
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
                phoneRegistry =
                    object : PhoneRegistry {
                        override fun phoneFor(key: String, backend: String): PhoneSession =
                            localSession

                        override fun rekey(phone: PhoneSession, from: String, to: String) = Unit

                        override fun prune(ids: Set<String>) = Unit
                    },
            )
        try {
            val conv =
                Conversation(
                    store = rt.conversations,
                    cwd = "/tmp",
                    sessionId = "s-main",
                    title = "主线程注册对话",
                    backend = "r-1",
                    harness = Harnesses.AGY,
                )
            val main = MainHandler()
            val registered = AtomicReference<Conversation?>()
            val registry = RecordingRegistry(bridged = RecordingSession())
            val latch = CountDownLatch(1)
            val bridge =
                HubPhoneBridge(
                    phoneToolsEnabled = { true },
                    phoneRegistry = registry,
                    main = main,
                    resolveConversation = { registered.get() },
                    sendMcpReply = { _, _, _ -> latch.countDown() },
                )

            main.post { registered.set(conv) }
            assertTrue(
                bridge.handleEvent(
                    phoneCallEvent(
                        requestId = "main-race-1",
                        convId = "r-1/9",
                        method = "tools/call",
                    ),
                ),
            )
            awaitMain(5_000L) { latch.count == 0L }
            assertEquals(listOf("tools/call" to Harnesses.AGY), localSession.handled)
            assertTrue("主线程注册完成后不得回退 openBridged", registry.opened.isEmpty())
            assertTrue("主线程注册完成后不得触发外部胶囊", registry.calls.isEmpty())
        } finally {
            rt.host.shutdown()
        }
    }

    @Test
    fun openBridgedTimeoutDoesNotLeakCapsuleCall() {
        val main = MainHandler()
        val registry = RecordingRegistry(bridged = RecordingSession())
        val replyLatch = CountDownLatch(1)
        val replyRef = AtomicReference<JsonElement>()
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = registry,
                main = main,
                resolveConversation = { null },
                sendMcpReply = { _, _, response ->
                    replyRef.set(response)
                    replyLatch.countDown()
                },
                mainOpenWaitMs = 30L,
            )

        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "timeout-1",
                    convId = "",
                    backend = "r-1",
                    convKey = "term-timeout",
                    method = "tools/call",
                ),
            ),
        )
        assertTrue("超时应回送错误应答", replyLatch.await(5, TimeUnit.SECONDS))
        assertEquals(
            -32000,
            (replyRef.get() as JsonObject)["error"]?.jsonObject?.get("code")?.jsonPrimitive?.int,
        )
        awaitMain(1_000L) { true }
        assertTrue("超时后主线程延迟执行不得触发 onBridgeCall", registry.calls.isEmpty())
    }

    @Test
    fun phoneCallAdvancesOnReplyFromMessageId() {
        val main = MainHandler()
        val replyLatch = CountDownLatch(1)
        val session = RecordingSession()
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = RecordingRegistry(bridged = session),
                main = main,
                resolveConversation = { null },
                sendMcpReply = { _, _, _ -> replyLatch.countDown() },
            )

        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "req-msg-1",
                    convId = "",
                    backend = "r-1",
                    convKey = "term-lazy",
                    messageId = "msg-lazy-42",
                    method = "tools/call",
                ),
            ),
        )
        awaitMain(2_000L) { replyLatch.count == 0L }
        assertTrue("phone.call 应回送 MCP 应答", replyLatch.await(5, TimeUnit.SECONDS))
        assertEquals(listOf("msg-lazy-42"), session.replies)
    }

    @Test
    fun keepAliveIsEncodedIntoSetConfigAndInitWire() {
        var toolsEnabled = true
        var keepAlive = true
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { toolsEnabled },
                phoneRegistry = null,
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, _, _ -> },
                deviceName = { "Xiaomi 17" },
                deviceId = { "a1b2c3d4e5f6" },
                phoneKeepAlive = { keepAlive },
            )

        assertEquals(true, bridge.currentPhoneConfig().keepAlive)
        assertEquals(true, bridge.buildSetConfigParams().bool("keep_alive"))
        val initParams =
            ZetaHubProtocol.encodeInit(
                    id = 1L,
                    config =
                        HubInitConfig(
                            dir = "/tmp/hub",
                            device = "Xiaomi 17",
                            deviceId = "a1b2c3d4e5f6",
                            phoneConfig = bridge.currentPhoneConfig(),
                        ),
                )["params"]!!
                .jsonObject
        assertEquals(true, initParams.bool("phone_keep_alive"))

        keepAlive = false
        assertFalse(bridge.buildSetConfigParams().bool("keep_alive") == true)

        keepAlive = true
        toolsEnabled = false
        assertEquals(false, bridge.currentPhoneConfig().keepAlive)
        assertFalse(bridge.buildSetConfigParams().bool("keep_alive") == true)
    }

    @Test
    fun validPhoneCallInvokesOnPhoneCallReceivedCallback() {
        var callCount = 0
        val latch = CountDownLatch(1)
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = RecordingRegistry(bridged = RecordingSession()),
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, _, _ -> latch.countDown() },
                onPhoneCallReceived = { callCount++ },
            )

        // 缺少 request_id 的无效事件不应触发续期回调
        bridge.handleEvent(
            HubEvent(
                type = "phone.call",
                convId = "",
                backend = "r-1",
                raw =
                    buildJsonObject {
                        putJsonObject("payload") {
                            putJsonObject("message") { put("method", "tools/call") }
                        }
                    },
            ),
        )
        assertEquals(0, callCount)

        assertTrue(bridge.handleEvent(phoneCallEvent(requestId = "wake-renew-1")))
        assertEquals(1, callCount)
        awaitMain(5_000L) { latch.count == 0L }
    }
}
