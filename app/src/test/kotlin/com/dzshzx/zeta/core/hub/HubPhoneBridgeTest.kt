package com.dzshzx.zeta.core.hub

import android.app.Application
import android.os.Looper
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
import com.dzshzx.zeta.phone.FakeDisplayInputInjector
import com.dzshzx.zeta.phone.FakeScreenObserver
import com.dzshzx.zeta.phone.PhoneToolCatalog
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.phone.mcpToolCall
import com.dzshzx.zeta.phone.testPhoneTools
import com.dzshzx.zeta.phone.toolIsError
import com.dzshzx.zeta.ui.Fixtures
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread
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
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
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
        rpcId: Int = 2,
        message: JsonObject? = null,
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
                        put(
                            "message",
                            message
                                ?: buildJsonObject {
                                    put("jsonrpc", "2.0")
                                    put("id", rpcId)
                                    put("method", method)
                                },
                        )
                    }
                },
        )

    private fun phoneCancelEvent(
        requestId: String = "",
        convId: String = "",
        backend: String = "r-1",
        convKey: String = "",
        reason: String = "",
    ): HubEvent =
        HubEvent(
            type = "phone.cancel",
            convId = convId,
            backend = backend,
            raw =
                buildJsonObject {
                    putJsonObject("payload") {
                        if (requestId.isNotEmpty()) put("request_id", requestId)
                        if (convKey.isNotEmpty()) put("conv_key", convKey)
                        if (reason.isNotEmpty()) put("reason", reason)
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

    @Test
    fun cancelBeforeWorkerStartsSkipsExecutionAndRepliesWithCancelError() {
        val pendingWorker = AtomicReference<(() -> Unit)?>(null)
        val session = RecordingSession()
        val registry = RecordingRegistry(bridged = session)
        val replyCount = AtomicInteger(0)
        val replyRef = AtomicReference<JsonElement>()
        val replyLatch = CountDownLatch(1)
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = registry,
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, _, response ->
                    replyCount.incrementAndGet()
                    replyRef.set(response)
                    replyLatch.countDown()
                },
                launchWorker = { _, block -> pendingWorker.set(block) },
            )

        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "ph-inst-pre",
                    convId = "",
                    backend = "r-1",
                    convKey = "term-pre",
                    method = "tools/call",
                    rpcId = 19,
                ),
            ),
        )
        assertNotNull("应捕获尚未启动的工作线程任务", pendingWorker.get())
        assertEquals("启动工作线程前必须先完成 (backend, request_id) 登记", 1, bridge.activeCallCount())

        // 在工作线程尚未启动前即收到精确取消
        assertTrue(
            bridge.handleEvent(
                phoneCancelEvent(
                    requestId = "ph-inst-pre",
                    backend = "r-1",
                    reason = "aborted early",
                ),
            ),
        )

        // 现在再启动工作线程：应直接短路回发取消 error，不触碰 openBridged 或 PhoneSession
        val worker =
            thread(name = "test-pre-cancel", isDaemon = true) { pendingWorker.get()!!.invoke() }
        assertTrue("取消态也必须回发一次 phone.reply", replyLatch.await(3, TimeUnit.SECONDS))
        worker.join(3_000)

        assertEquals(1, replyCount.get())
        val replyObj = replyRef.get() as JsonObject
        assertEquals(19, replyObj["id"]?.jsonPrimitive?.int)
        assertEquals(-32000, replyObj["error"]?.jsonObject?.get("code")?.jsonPrimitive?.int)
        assertEquals("aborted early", replyObj["error"]?.jsonObject?.str("message"))
        assertTrue("启线程前取消不得执行 session.handle", session.handled.isEmpty())
        assertTrue("启线程前取消不得打开外部桥接", registry.opened.isEmpty())
        assertTrue("启线程前取消不得驱动外部胶囊", registry.calls.isEmpty())
        assertEquals(0, bridge.activeCallCount())
        assertEquals(0, bridge.bridgedInFlightCount("r-1", "term-pre"))
    }

    @Test
    fun cancelWithRequestIdPenetratesScopedCancelNonBlockingAndRepliesError() {
        val entered = CountDownLatch(1)
        val allowExit = CountDownLatch(1)
        val workerInterrupted = AtomicBoolean(false)
        val handleScopeRef = AtomicReference<Any?>()
        val cancelCalls = CopyOnWriteArrayList<Triple<JsonElement, String?, Any>>()
        val cancelWaitingCount = AtomicInteger(0)

        val scopedSession =
            object : PhoneSession {
                override var unattended: Unattended? = null
                override val agentDisplayApp: String? = null

                override fun handle(message: JsonObject, harness: String): JsonObject =
                    error("应走 handleScoped 而非无作用域 handle")

                override fun handleScoped(
                    message: JsonObject,
                    cancelScope: Any,
                    harness: String,
                ): JsonObject {
                    handleScopeRef.set(cancelScope)
                    entered.countDown()
                    try {
                        Thread.sleep(10_000)
                    } catch (_: InterruptedException) {
                        workerInterrupted.set(true)
                    }
                    // 即使已被中断仍刻意再等 allowExit，证明 handleCancel 绝不阻塞等待工作线程退出
                    allowExit.await(5, TimeUnit.SECONDS)
                    return buildJsonObject {
                        put("jsonrpc", "2.0")
                        put("id", message["id"] ?: JsonPrimitive(1))
                        putJsonObject("result") { put("stale", true) }
                    }
                }

                override fun cancelRequest(
                    requestId: JsonElement,
                    reason: String?,
                    cancelScope: Any,
                ): Boolean {
                    cancelCalls += Triple(requestId, reason, cancelScope)
                    return true
                }

                override fun onReply(messageId: String) = Unit

                override fun cancelWaiting() {
                    cancelWaitingCount.incrementAndGet()
                }

                override fun onTurnEnded() = Unit

                override fun detach() = Unit
            }

        val registry = RecordingRegistry(bridged = scopedSession)
        val replyCount = AtomicInteger(0)
        val replyRef = AtomicReference<JsonElement>()
        val replyLatch = CountDownLatch(1)
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = registry,
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, _, response ->
                    replyCount.incrementAndGet()
                    replyRef.set(response)
                    replyLatch.countDown()
                },
            )

        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "ph-inst-42",
                    convId = "",
                    backend = "r-1",
                    convKey = "term-c42",
                    method = "tools/call",
                    rpcId = 42,
                ),
            ),
        )
        awaitMain(5_000L) { entered.count == 0L }

        // 带 request_id 的取消必须非阻塞返回（此时 allowExit 仍锁住工作线程）
        assertTrue(
            bridge.handleEvent(
                phoneCancelEvent(
                    requestId = "ph-inst-42",
                    backend = "r-1",
                    reason = "user stopped",
                ),
            ),
        )
        assertEquals(0, cancelWaitingCount.get())
        assertEquals(1, cancelCalls.size)
        val (cancelledRpcId, cancelledReason, cancelledScope) = cancelCalls.single()
        assertEquals(JsonPrimitive(42), cancelledRpcId)
        assertEquals("user stopped", cancelledReason)
        assertSame(
            "cancelRequest 必须传入与 handleScoped 相同的 cancelScope",
            handleScopeRef.get(),
            cancelledScope,
        )

        allowExit.countDown()
        awaitMain(5_000L) { replyLatch.count == 0L && registry.calls.size >= 2 }

        assertTrue("带 request_id 取消必须中断在途工作线程", workerInterrupted.get())
        assertEquals("必须恰好回发一次 phone.reply 保持 phoneInFlight 守恒", 1, replyCount.get())
        val replyObj = replyRef.get() as JsonObject
        assertEquals(42, replyObj["id"]?.jsonPrimitive?.int)
        assertEquals(-32000, replyObj["error"]?.jsonObject?.get("code")?.jsonPrimitive?.int)
        assertEquals("user stopped", replyObj["error"]?.jsonObject?.str("message"))
        assertNull("取消态必须回轻量 error 而非过时 result", replyObj["result"])
        assertEquals(
            listOf(
                Triple("term-c42", true, "r-1"),
                Triple("term-c42", false, "r-1"),
            ),
            registry.calls,
        )
        assertEquals(0, bridge.bridgedInFlightCount("r-1", "term-c42"))
        assertFalse("取消收尾后 busy 必须归零", registry.opened.single().third.invoke())
        assertEquals(0, bridge.activeCallCount())
    }

    @Test
    fun cancelInterruptsLatchAwaitWithoutLeakingBridgedInFlightAndRepliesError() {
        val session = RecordingSession()
        val registry = RecordingRegistry(bridged = session)
        val replies = CopyOnWriteArrayList<Pair<String, JsonElement>>()
        val firstReplyLatch = CountDownLatch(1)
        val secondReplyLatch = CountDownLatch(1)
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = registry,
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, reqId, response ->
                    replies += reqId to response
                    if (reqId == "ph-inst-latch") firstReplyLatch.countDown()
                    if (reqId == "ph-inst-next") secondReplyLatch.countDown()
                },
                mainOpenWaitMs = 10_000L,
            )

        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "ph-inst-latch",
                    convId = "",
                    backend = "r-1",
                    convKey = "term-latch",
                    method = "tools/call",
                    rpcId = 51,
                ),
            ),
        )
        // Robolectric 主线程暂停态下，工作线程会先递增 bridgedInFlight 再阻塞在 latch.await(10s)
        val waitDeadline = System.currentTimeMillis() + 3_000L
        while (bridge.bridgedInFlightCount("r-1", "term-latch") == 0) {
            if (System.currentTimeMillis() > waitDeadline) break
            Thread.sleep(5)
        }
        assertEquals(1, bridge.bridgedInFlightCount("r-1", "term-latch"))

        // 不推进主线程 Looper 直接发精确取消：立即中断 latch.await，既不等 10s 超时也不泄漏 bridgedInFlight
        assertTrue(
            bridge.handleEvent(
                phoneCancelEvent(requestId = "ph-inst-latch", backend = "r-1"),
            ),
        )
        assertTrue("latch.await 中断后应立刻回发取消 error", firstReplyLatch.await(2, TimeUnit.SECONDS))
        assertEquals(
            "latch.await 中断绝不能泄漏 bridgedInFlight",
            0,
            bridge.bridgedInFlightCount("r-1", "term-latch"),
        )
        assertEquals(0, bridge.activeCallCount())
        val firstObj = replies.single { it.first == "ph-inst-latch" }.second as JsonObject
        assertEquals(51, firstObj["id"]?.jsonPrimitive?.int)
        assertEquals(-32000, firstObj["error"]?.jsonObject?.get("code")?.jsonPrimitive?.int)

        // 随后主线程补跑迟到的 resolveOnMainStep：应见 OPEN_ABANDONED 直接放弃，不触发 openBridged / onBridgeCall
        shadowOf(Looper.getMainLooper()).idle()
        assertTrue("已被中断放弃的请求不得触发 openBridged", registry.opened.isEmpty())
        assertTrue("已被中断放弃的请求不得触发 onBridgeCall", registry.calls.isEmpty())
        assertEquals(0, bridge.bridgedInFlightCount("r-1", "term-latch"))

        // 同一外部客户端后续请求仍正常执行并在结束后归零
        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "ph-inst-next",
                    convId = "",
                    backend = "r-1",
                    convKey = "term-latch",
                    method = "tools/call",
                    rpcId = 52,
                ),
            ),
        )
        awaitMain(5_000L) { secondReplyLatch.count == 0L && registry.calls.size >= 2 }
        assertEquals(0, bridge.bridgedInFlightCount("r-1", "term-latch"))
        assertFalse(registry.opened.single().third.invoke())
        val secondObj = replies.single { it.first == "ph-inst-next" }.second as JsonObject
        assertEquals(true, secondObj["result"]?.jsonObject?.bool("ok"))
    }

    @Test
    fun cancelWhenOpenBridgedAlreadyWonCasStillCleansUpBridgedInFlightAndCapsule() {
        val session = RecordingSession()
        val calls = CopyOnWriteArrayList<Triple<String, Boolean, String>>()
        val replyLatch = CountDownLatch(1)
        val replyRef = AtomicReference<JsonElement>()
        lateinit var bridge: HubPhoneBridge
        val registry =
            object : PhoneRegistry {
                override fun phoneFor(key: String, backend: String): PhoneSession? = null

                override fun rekey(phone: PhoneSession, from: String, to: String) = Unit

                override fun prune(ids: Set<String>) = Unit

                override fun openBridged(
                    key: String,
                    backend: String,
                    busy: () -> Boolean,
                ): PhoneSession = session

                override fun onBridgeCall(
                    key: String,
                    started: Boolean,
                    backend: String,
                    callKind: com.dzshzx.zeta.core.PhoneCallKind,
                ) {
                    calls += Triple(key, started, backend)
                    if (started) {
                        // 在 OPEN_OWNED CAS 赢下后立刻收到取消：工作线程后续必须跳过 session.handle 并对称回调 false。
                        bridge.handleEvent(
                            phoneCancelEvent(requestId = "ph-inst-owned", backend = backend),
                        )
                    }
                }
            }

        bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = registry,
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, _, response ->
                    replyRef.set(response)
                    replyLatch.countDown()
                },
            )

        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "ph-inst-owned",
                    convId = "",
                    backend = "r-1",
                    convKey = "term-owned",
                    method = "tools/call",
                    rpcId = 61,
                ),
            ),
        )
        awaitMain(5_000L) { replyLatch.count == 0L && calls.size >= 2 }

        assertTrue("OPEN_OWNED 后已置位 cancelled 时不得再调用 session.handle", session.handled.isEmpty())
        assertEquals(
            listOf(
                Triple("term-owned", true, "r-1"),
                Triple("term-owned", false, "r-1"),
            ),
            calls,
        )
        assertEquals(0, bridge.bridgedInFlightCount("r-1", "term-owned"))
        assertEquals(0, bridge.activeCallCount())
        val replyObj = replyRef.get() as JsonObject
        assertEquals(61, replyObj["id"]?.jsonPrimitive?.int)
        assertEquals(-32000, replyObj["error"]?.jsonObject?.get("code")?.jsonPrimitive?.int)
    }

    @Test
    fun cancelBeforeMainStepRunsSkipsOpenBridgedAndCleansUpBridgedInFlight() {
        val openCalls = AtomicInteger(0)
        val calls = CopyOnWriteArrayList<Triple<String, Boolean, String>>()
        val replyLatch = CountDownLatch(1)
        val replyRef = AtomicReference<JsonElement>()
        val registry =
            object : PhoneRegistry {
                override fun phoneFor(key: String, backend: String): PhoneSession? = null

                override fun rekey(phone: PhoneSession, from: String, to: String) = Unit

                override fun prune(ids: Set<String>) = Unit

                override fun openBridged(
                    key: String,
                    backend: String,
                    busy: () -> Boolean,
                ): PhoneSession {
                    openCalls.incrementAndGet()
                    return RecordingSession()
                }

                override fun onBridgeCall(
                    key: String,
                    started: Boolean,
                    backend: String,
                    callKind: com.dzshzx.zeta.core.PhoneCallKind,
                ) {
                    calls += Triple(key, started, backend)
                }
            }

        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = registry,
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, _, response ->
                    replyRef.set(response)
                    replyLatch.countDown()
                },
            )

        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "ph-inst-pre-cancel",
                    convId = "",
                    backend = "r-1",
                    convKey = "term-pre-cancel",
                    method = "tools/call",
                    rpcId = 62,
                ),
            ),
        )
        // 等工作线程进入 resolveOnMainOrOpenBridged 并向暂停的主线程 Looper 投递 resolveOnMainStep，先不排空主线程。
        val deadline = System.currentTimeMillis() + 5_000L
        while (bridge.bridgedInFlightCount("r-1", "term-pre-cancel") == 0) {
            if (System.currentTimeMillis() > deadline) {
                throw AssertionError("等待工作线程投递主线程打开步骤超时")
            }
            Thread.sleep(5)
        }

        // 在主线程真正执行 resolveOnMainStep 前先取消：主线程随后执行时应直接早退，不创建多余桥接会话也不亮胶囊。
        assertTrue(
            bridge.handleEvent(
                phoneCancelEvent(requestId = "ph-inst-pre-cancel", backend = "r-1"),
            ),
        )
        awaitMain(5_000L) { replyLatch.count == 0L && bridge.activeCallCount() == 0 }

        assertEquals("主线程调度前已取消时不得调用 openBridged", 0, openCalls.get())
        assertTrue("早退时不得触发胶囊回调", calls.isEmpty())
        assertEquals(0, bridge.bridgedInFlightCount("r-1", "term-pre-cancel"))
        assertEquals(0, bridge.activeCallCount())
        val replyObj = replyRef.get() as JsonObject
        assertEquals(62, replyObj["id"]?.jsonPrimitive?.int)
        assertEquals(-32000, replyObj["error"]?.jsonObject?.get("code")?.jsonPrimitive?.int)
    }

    @Test
    fun cancelDuringOpenBridgedWhenWorkerWinsAbandonedLeavesNoCapsuleLeak() {
        val session = RecordingSession()
        val calls = CopyOnWriteArrayList<Triple<String, Boolean, String>>()
        val replyLatch = CountDownLatch(1)
        val replyRef = AtomicReference<JsonElement>()
        lateinit var bridge: HubPhoneBridge
        val registry =
            object : PhoneRegistry {
                override fun phoneFor(key: String, backend: String): PhoneSession? = null

                override fun rekey(phone: PhoneSession, from: String, to: String) = Unit

                override fun prune(ids: Set<String>) = Unit

                override fun openBridged(
                    key: String,
                    backend: String,
                    busy: () -> Boolean,
                ): PhoneSession {
                    bridge.handleEvent(
                        phoneCancelEvent(requestId = "ph-inst-abandoned", backend = backend),
                    )
                    // 确定性等待工作线程中断醒来并赢下 OPEN_ABANDONED、发完取消回执，再返回让主线程走 OPEN_OWNED 失败分支。
                    assertTrue(replyLatch.await(5, TimeUnit.SECONDS))
                    return session
                }

                override fun onBridgeCall(
                    key: String,
                    started: Boolean,
                    backend: String,
                    callKind: com.dzshzx.zeta.core.PhoneCallKind,
                ) {
                    calls += Triple(key, started, backend)
                }
            }

        bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = registry,
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, _, response ->
                    replyRef.set(response)
                    replyLatch.countDown()
                },
            )

        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "ph-inst-abandoned",
                    convId = "",
                    backend = "r-1",
                    convKey = "term-abandoned",
                    method = "tools/call",
                    rpcId = 63,
                ),
            ),
        )
        awaitMain(5_000L) { replyLatch.count == 0L && bridge.activeCallCount() == 0 }

        assertTrue("worker 赢下 OPEN_ABANDONED 时不得调用 session.handle", session.handled.isEmpty())
        assertTrue("worker 赢下 OPEN_ABANDONED 时主线程不得回调胶囊", calls.isEmpty())
        assertEquals(0, bridge.bridgedInFlightCount("r-1", "term-abandoned"))
        assertEquals(0, bridge.activeCallCount())
        val replyObj = replyRef.get() as JsonObject
        assertEquals(63, replyObj["id"]?.jsonPrimitive?.int)
        assertEquals(-32000, replyObj["error"]?.jsonObject?.get("code")?.jsonPrimitive?.int)
    }

    @Test
    fun cancelInterruptsRealPhoneToolsWaitAndAllowsFollowUpReleaseGui() {
        val realPhone =
            testPhoneTools(
                context = app,
                observer = FakeScreenObserver(mainSize = PhoneTools.Screen(1080, 2400)),
                clock = System::currentTimeMillis,
                sleep = PhoneTools.DEFAULT_SLEEP,
                mainInput = FakeDisplayInputInjector(),
            )
        val registry = RecordingRegistry(bridged = realPhone)
        val waitReplyLatch = CountDownLatch(1)
        val releaseReplyLatch = CountDownLatch(1)
        val replies = CopyOnWriteArrayList<Pair<String, JsonElement>>()
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = registry,
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, reqId, response ->
                    replies += reqId to response
                    if (reqId == "ph-inst-wait") waitReplyLatch.countDown()
                    if (reqId == "ph-inst-rel") releaseReplyLatch.countDown()
                },
            )

        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "ph-inst-wait",
                    convId = "",
                    backend = "r-1",
                    convKey = "term-real",
                    message =
                        mcpToolCall(
                            "wait",
                            buildJsonObject { put("duration_ms", 30_000) },
                            id = 77,
                        ),
                ),
            ),
        )
        awaitMain(5_000L) { realPhone.inCall }

        // 穿透到真实 PhoneTools.cancelRequest 立即唤醒 30s wait
        assertTrue(
            bridge.handleEvent(
                phoneCancelEvent(
                    requestId = "ph-inst-wait",
                    backend = "r-1",
                    reason = "fastgui aborted",
                ),
            ),
        )
        awaitMain(3_000L) { waitReplyLatch.count == 0L && !realPhone.inCall }
        assertTrue("真实 wait 必须在 2s 内被取消并回包", waitReplyLatch.await(2, TimeUnit.SECONDS))
        val waitReply = replies.single { it.first == "ph-inst-wait" }.second as JsonObject
        assertEquals(77, waitReply["id"]?.jsonPrimitive?.int)
        assertEquals(-32000, waitReply["error"]?.jsonObject?.get("code")?.jsonPrimitive?.int)
        assertEquals("fastgui aborted", waitReply["error"]?.jsonObject?.str("message"))

        // 重复的迟到取消不得波及后续兜底 release_gui
        assertTrue(
            bridge.handleEvent(
                phoneCancelEvent(requestId = "ph-inst-wait", backend = "r-1"),
            ),
        )
        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "ph-inst-rel",
                    convId = "",
                    backend = "r-1",
                    convKey = "term-real",
                    message = mcpToolCall("release_gui", JsonObject(emptyMap()), id = 78),
                ),
            ),
        )
        awaitMain(5_000L) { releaseReplyLatch.count == 0L }
        val releaseReply = replies.single { it.first == "ph-inst-rel" }.second as JsonObject
        assertEquals(78, releaseReply["id"]?.jsonPrimitive?.int)
        assertNull("兜底 release_gui 不应返回 JSON-RPC 错误：$releaseReply", releaseReply["error"])
        assertFalse("兜底 release_gui 必须成功", toolIsError(releaseReply))
        assertEquals(0, bridge.bridgedInFlightCount("r-1", "term-real"))
        assertEquals(0, bridge.activeCallCount())
    }

    @Test
    fun cancelWithRequestIdIsIsolatedByBackendAndDoesNotAffectOtherCalls() {
        val enteredR1 = CountDownLatch(1)
        val enteredR2 = CountDownLatch(1)
        val releaseR2 = CountDownLatch(1)

        fun blockingSession(entered: CountDownLatch, release: CountDownLatch): PhoneSession =
            object : PhoneSession {
                override var unattended: Unattended? = null
                override val agentDisplayApp: String? = null

                override fun handle(message: JsonObject, harness: String): JsonObject =
                    buildJsonObject {
                        put("jsonrpc", "2.0")
                        put("id", message["id"] ?: JsonPrimitive(1))
                        putJsonObject("result") { put("ok", true) }
                    }

                override fun handleScoped(
                    message: JsonObject,
                    cancelScope: Any,
                    harness: String,
                ): JsonObject {
                    entered.countDown()
                    release.await(5, TimeUnit.SECONDS)
                    return handle(message, harness)
                }

                override fun onReply(messageId: String) = Unit

                override fun cancelWaiting() = Unit

                override fun onTurnEnded() = Unit

                override fun detach() = Unit
            }

        val sessionR1 = blockingSession(enteredR1, CountDownLatch(1))
        val sessionR2 = blockingSession(enteredR2, releaseR2)
        val registry =
            object : PhoneRegistry {
                override fun phoneFor(key: String, backend: String): PhoneSession? = null

                override fun rekey(phone: PhoneSession, from: String, to: String) = Unit

                override fun prune(ids: Set<String>) = Unit

                override fun openBridged(
                    key: String,
                    backend: String,
                    busy: () -> Boolean,
                ): PhoneSession = if (backend == "r-1") sessionR1 else sessionR2
            }

        val replyR1Latch = CountDownLatch(1)
        val replyR2Latch = CountDownLatch(1)
        val replyR1 = AtomicReference<JsonElement>()
        val replyR2 = AtomicReference<JsonElement>()
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = registry,
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { ev, _, response ->
                    if (ev.backend == "r-1") {
                        replyR1.set(response)
                        replyR1Latch.countDown()
                    } else {
                        replyR2.set(response)
                        replyR2Latch.countDown()
                    }
                },
            )

        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "ph-shared",
                    convId = "",
                    backend = "r-1",
                    convKey = "term-1",
                    method = "tools/call",
                    rpcId = 1,
                ),
            ),
        )
        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "ph-shared",
                    convId = "",
                    backend = "r-2",
                    convKey = "term-2",
                    method = "tools/call",
                    rpcId = 1,
                ),
            ),
        )
        awaitMain(5_000L) { enteredR1.count == 0L && enteredR2.count == 0L }

        // 仅取消 r-1 的 ph-shared，不得影响 r-2 同号请求
        assertTrue(
            bridge.handleEvent(phoneCancelEvent(requestId = "ph-shared", backend = "r-1")),
        )
        assertTrue("r-1 应立即被取消", replyR1Latch.await(2, TimeUnit.SECONDS))
        assertEquals(
            -32000,
            (replyR1.get() as JsonObject)["error"]?.jsonObject?.get("code")?.jsonPrimitive?.int,
        )
        assertFalse("r-2 不得被 r-1 同号取消波及", replyR2Latch.await(150, TimeUnit.MILLISECONDS))

        releaseR2.countDown()
        awaitMain(5_000L) { replyR2Latch.count == 0L }
        assertEquals(true, (replyR2.get() as JsonObject)["result"]?.jsonObject?.bool("ok"))
        assertEquals(0, bridge.activeCallCount())
    }

    @Test
    fun cancelWithoutRequestIdFallsBackToCancelWaitingWhileUnknownRequestIdIsIgnored() {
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
                    sessionId = "s-cancel-fallback",
                    title = "回退测试",
                    backend = "r-1",
                    harness = Harnesses.AGY,
                )
            val bridge =
                HubPhoneBridge(
                    phoneToolsEnabled = { true },
                    phoneRegistry = null,
                    main = MainHandler(),
                    resolveConversation = { conv },
                    sendMcpReply = { _, _, _ -> },
                )

            // 带未知 request_id 的取消不得回落调 cancelWaiting()（避免误杀其他在途/暂停状态）
            assertTrue(
                bridge.handleEvent(
                    phoneCancelEvent(
                        requestId = "ph-unknown",
                        convId = "r-1/1",
                        backend = "r-1",
                    ),
                ),
            )
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(0, localSession.cancelled)

            // 无 request_id 的旧格式取消仍回退至 session.cancelWaiting()
            assertTrue(
                bridge.handleEvent(
                    phoneCancelEvent(
                        requestId = "",
                        convId = "r-1/1",
                        backend = "r-1",
                    ),
                ),
            )
            awaitMain(5_000L) { localSession.cancelled == 1 }
            assertEquals(1, localSession.cancelled)
        } finally {
            rt.host.shutdown()
        }
    }

    @Test
    fun cancelWithRequestIdPenetratesLocalConversationSession() {
        val entered = CountDownLatch(1)
        val interrupted = AtomicBoolean(false)
        val cancelCalls = CopyOnWriteArrayList<Triple<JsonElement, String?, Any>>()
        val handleScopeRef = AtomicReference<Any?>()
        val localSession =
            object : PhoneSession {
                override var unattended: Unattended? = null
                override val agentDisplayApp: String? = null

                override fun handle(message: JsonObject, harness: String): JsonObject =
                    error("应走 handleScoped")

                override fun handleScoped(
                    message: JsonObject,
                    cancelScope: Any,
                    harness: String,
                ): JsonObject {
                    handleScopeRef.set(cancelScope)
                    entered.countDown()
                    try {
                        Thread.sleep(10_000)
                    } catch (_: InterruptedException) {
                        interrupted.set(true)
                    }
                    return buildJsonObject {
                        put("jsonrpc", "2.0")
                        put("id", message["id"] ?: JsonPrimitive(1))
                        putJsonObject("result") { put("ok", true) }
                    }
                }

                override fun cancelRequest(
                    requestId: JsonElement,
                    reason: String?,
                    cancelScope: Any,
                ): Boolean {
                    cancelCalls += Triple(requestId, reason, cancelScope)
                    return true
                }

                override fun onReply(messageId: String) = Unit

                override fun cancelWaiting() = Unit

                override fun onTurnEnded() = Unit

                override fun detach() = Unit
            }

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
                    sessionId = "s-local-cancel",
                    title = "本地取消",
                    backend = "r-1",
                    harness = Harnesses.AGY,
                )
            val replyLatch = CountDownLatch(1)
            val replyRef = AtomicReference<JsonElement>()
            val bridge =
                HubPhoneBridge(
                    phoneToolsEnabled = { true },
                    phoneRegistry = null,
                    main = MainHandler(),
                    resolveConversation = { conv },
                    sendMcpReply = { _, _, response ->
                        replyRef.set(response)
                        replyLatch.countDown()
                    },
                )

            assertTrue(
                bridge.handleEvent(
                    phoneCallEvent(
                        requestId = "ph-local-9",
                        convId = "r-1/9",
                        backend = "r-1",
                        method = "tools/call",
                        rpcId = 9,
                    ),
                ),
            )
            assertTrue("应进入本地会话 handleScoped", entered.await(3, TimeUnit.SECONDS))

            assertTrue(
                bridge.handleEvent(
                    phoneCancelEvent(
                        requestId = "ph-local-9",
                        convId = "r-1/9",
                        backend = "r-1",
                        reason = "turn interrupted",
                    ),
                ),
            )
            assertTrue("本地会话取消应快速回发轻量 error", replyLatch.await(3, TimeUnit.SECONDS))
            assertTrue(interrupted.get())
            assertEquals(1, cancelCalls.size)
            assertEquals(JsonPrimitive(9), cancelCalls.single().first)
            assertSame(handleScopeRef.get(), cancelCalls.single().third)
            val replyObj = replyRef.get() as JsonObject
            assertEquals(9, replyObj["id"]?.jsonPrimitive?.int)
            assertEquals(-32000, replyObj["error"]?.jsonObject?.get("code")?.jsonPrimitive?.int)
            assertEquals("turn interrupted", replyObj["error"]?.jsonObject?.str("message"))
            assertEquals(0, bridge.activeCallCount())
        } finally {
            rt.host.shutdown()
        }
    }

    @Test
    fun cancelNeverInterruptsFinallySendMcpReplyAfterCancelRequestWakesWorker() {
        val enteredHandle = CountDownLatch(1)
        val workerExitedHandle = CountDownLatch(1)
        val workerThreadRef = AtomicReference<Thread?>()
        val sendReplyCount = AtomicInteger(0)
        val sendReplyInterrupted = AtomicBoolean(false)
        val sendReplyInterruptedFlag = AtomicBoolean(false)
        val replyRef = AtomicReference<JsonElement>()
        val replyDone = CountDownLatch(1)

        val session =
            object : PhoneSession {
                override var unattended: Unattended? = null
                override val agentDisplayApp: String? = null

                override fun handle(message: JsonObject, harness: String): JsonObject =
                    error("应走 handleScoped")

                override fun handleScoped(
                    message: JsonObject,
                    cancelScope: Any,
                    harness: String,
                ): JsonObject {
                    workerThreadRef.set(Thread.currentThread())
                    enteredHandle.countDown()
                    try {
                        Thread.sleep(10_000)
                    } catch (_: InterruptedException) {
                        // 模拟 PhoneTools.handleScoped 捕获中断并清理第一次中断位后快速返回
                        Thread.interrupted()
                    } finally {
                        workerExitedHandle.countDown()
                    }
                    return buildJsonObject {
                        put("jsonrpc", "2.0")
                        put("id", message["id"] ?: JsonPrimitive(1))
                        putJsonObject("result") { put("stale", true) }
                    }
                }

                override fun cancelRequest(
                    requestId: JsonElement,
                    reason: String?,
                    cancelScope: Any,
                ): Boolean {
                    // 模拟真实 PhoneTools.cancelRequest 先发第 1 次 interrupt 唤醒工作线程，
                    // 并等待工作线程退栈离开 handleScoped 后略停再返回，触发 handleCancel 的第 2 次 worker.interrupt()
                    workerThreadRef.get()?.interrupt()
                    assertTrue(
                        "工作线程应在 cancelRequest 发出首次中断后迅速退出 handleScoped",
                        workerExitedHandle.await(2, TimeUnit.SECONDS),
                    )
                    Thread.sleep(40)
                    return true
                }

                override fun onReply(messageId: String) = Unit

                override fun cancelWaiting() = Unit

                override fun onTurnEnded() = Unit

                override fun detach() = Unit
            }

        val registry = RecordingRegistry(bridged = session)
        val bridge =
            HubPhoneBridge(
                phoneToolsEnabled = { true },
                phoneRegistry = registry,
                main = MainHandler(),
                resolveConversation = { null },
                sendMcpReply = { _, _, response ->
                    sendReplyCount.incrementAndGet()
                    if (Thread.currentThread().isInterrupted) {
                        sendReplyInterruptedFlag.set(true)
                    }
                    // 模拟生产路径 ZetaHubClient.call("phone.reply") 内部可中断阻塞等待
                    try {
                        CountDownLatch(1).await(80, TimeUnit.MILLISECONDS)
                    } catch (_: InterruptedException) {
                        sendReplyInterrupted.set(true)
                    }
                    replyRef.set(response)
                    replyDone.countDown()
                },
            )

        assertTrue(
            bridge.handleEvent(
                phoneCallEvent(
                    requestId = "ph-no-reply-interrupt",
                    convId = "",
                    backend = "r-1",
                    convKey = "term-reply-safe",
                    method = "tools/call",
                    rpcId = 88,
                ),
            ),
        )
        awaitMain(5_000L) { enteredHandle.count == 0L }

        assertTrue(
            bridge.handleEvent(
                phoneCancelEvent(
                    requestId = "ph-no-reply-interrupt",
                    backend = "r-1",
                    reason = "late second interrupt guard",
                ),
            ),
        )
        awaitMain(5_000L) { replyDone.count == 0L && registry.calls.size >= 2 }

        assertEquals("必须恰好回发一次 phone.reply", 1, sendReplyCount.get())
        assertFalse("进入 sendMcpReply 时线程中断标志必须已清零", sendReplyInterruptedFlag.get())
        assertFalse("sendMcpReply 阻塞等待期间绝不得收到迟到 InterruptedException", sendReplyInterrupted.get())
        val replyObj = replyRef.get() as JsonObject
        assertEquals(88, replyObj["id"]?.jsonPrimitive?.int)
        assertEquals(-32000, replyObj["error"]?.jsonObject?.get("code")?.jsonPrimitive?.int)
        assertEquals("late second interrupt guard", replyObj["error"]?.jsonObject?.str("message"))
        assertEquals(0, bridge.bridgedInFlightCount("r-1", "term-reply-safe"))
        assertEquals(0, bridge.activeCallCount())
    }
}
