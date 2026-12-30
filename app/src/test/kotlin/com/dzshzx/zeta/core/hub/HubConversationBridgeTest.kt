package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.BackgroundRunRequest
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.FocusCoordinator
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.PhoneRegistry
import com.dzshzx.zeta.core.PhoneSession
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.TestHelper
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.TurnEvents
import com.dzshzx.zeta.core.Unattended
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.hub.wire.DeviceWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.testRuntime
import com.dzshzx.zeta.phone.PhoneToolCatalog
import java.io.File
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubConversationBridgeTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-conv-bridge")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val tempDir: File
        get() = tempDirRule.file

    private val hubDir: File by lazy { File(tempDir, "hub").apply { mkdirs() } }
    private val assetsDir: File by lazy { fakeHubAssets(tempDir, "conv-bridge-test") }
    private val key: SshKey by lazy { SshKey.generate("zeta-conv-bridge-test") }

    private val clients = mutableListOf<ZetaHubClient>()
    private val transports = mutableListOf<InMemoryHubTransport>()
    private val servers = mutableListOf<TestSshServer>()
    private val runtimes = mutableListOf<ZetaRuntime>()

    @After
    fun tearDown() {
        runtimes.forEach { runCatching { it.host.shutdown() } }
        runtimes.clear()
        transports.forEach { runCatching { it.shutdown() } }
        transports.clear()
        clients.forEach { runCatching { it.shutdown() } }
        clients.clear()
        servers.forEach { runCatching { it.close() } }
        servers.clear()
    }

    private data class RecordedTurnEvent(
        val kind: String,
        val conversation: Conversation,
        val busy: Boolean,
        val stopped: Boolean = false,
        val text: String = "",
    )

    private class RecordingAlerts : TurnEvents {
        val events = CopyOnWriteArrayList<RecordedTurnEvent>()
        val readSessions = CopyOnWriteArrayList<String>()

        override fun watchChanged() = Unit

        override fun onSessionRead(sessionId: String) {
            readSessions += sessionId
        }

        override fun turnEnding(conversation: Conversation, text: String) {
            events += RecordedTurnEvent("ending", conversation, conversation.busy, text = text)
        }

        override fun turnFinished(
            conversation: Conversation,
            stopped: Boolean,
            text: String,
            preview: String,
            answer: String,
        ) {
            events += RecordedTurnEvent("finished", conversation, conversation.busy, stopped, text)
        }

        override fun pendingChanged(conversation: Conversation) {
            events += RecordedTurnEvent("pending", conversation, conversation.busy)
        }
    }

    private class FakePhoneSession(val calls: CopyOnWriteArrayList<String>) : PhoneSession {
        override var unattended: Unattended? = null
        override val agentDisplayApp: String? = null

        @Volatile var gate: CountDownLatch? = null
        val toolCalled = CountDownLatch(1)

        override fun handle(message: JsonObject, harness: String): JsonObject {
            val id = message["id"] ?: JsonPrimitive(1)
            val method = (message["method"] as? JsonPrimitive)?.content.orEmpty()
            calls += method
            val result =
                when (method) {
                    "initialize" ->
                        buildJsonObject {
                            put("protocolVersion", "2024-11-05")
                            putJsonObject("capabilities") {}
                            putJsonObject("serverInfo") {
                                put("name", "phone")
                                put("version", "1")
                            }
                        }
                    "tools/list" ->
                        buildJsonObject { put("tools", JsonArray(PhoneToolCatalog.definitions)) }
                    "tools/call" -> {
                        val name =
                            (message["params"]?.jsonObject?.get("name") as? JsonPrimitive)
                                ?.content
                                .orEmpty()
                        calls += "tool:$name"
                        toolCalled.countDown()
                        gate?.await(30, TimeUnit.SECONDS)
                        buildJsonObject {
                            putJsonArray("content") {
                                add(
                                    buildJsonObject {
                                        put("type", "text")
                                        put("text", "phone-ok:$name")
                                    },
                                )
                            }
                        }
                    }
                    else -> buildJsonObject {}
                }
            return buildJsonObject {
                put("jsonrpc", "2.0")
                put("id", id)
                put("result", result)
            }
        }

        override fun onReply(messageId: String) = Unit

        override fun cancelWaiting() = Unit

        override fun onTurnEnded() = Unit

        override fun detach() = Unit
    }

    private class FixedPhoneRegistry(private val phone: PhoneSession) : PhoneRegistry {
        override fun phoneFor(key: String, backend: String): PhoneSession = phone

        override fun rekey(phone: PhoneSession, from: String, to: String) = Unit

        override fun prune(ids: Set<String>) = Unit
    }

    private class TestEnv(
        val runtime: ZetaRuntime,
        val client: ZetaHubClient,
        val host: RemoteHost,
        val alerts: RecordingAlerts,
        val phoneCalls: CopyOnWriteArrayList<String>,
        val home: File,
        val phone: FakePhoneSession,
    ) {
        val bridge: HubBridge
            get() = runtime.bridge
    }

    private class InMemoryEnv(
        val runtime: ZetaRuntime,
        val transport: InMemoryHubTransport,
        val host: RemoteHost,
        val alerts: RecordingAlerts,
    ) {
        val bridge: HubBridge
            get() = runtime.bridge
    }

    private fun buildTestEnv(
        scenarioLines: List<String>,
        wireDeviceBridge: Boolean = false,
        trackRunning: Boolean = true,
        scenarioTransform: (File, List<String>) -> List<String> = { _, lines -> lines },
    ): TestEnv {
        val home = File(tempDir, "home-${System.nanoTime()}").apply { mkdirs() }
        installFakeAgy(home, scenarioTransform(home, scenarioLines))
        val srv = TestSshServer(key, home).also(servers::add)
        val target = "zeta-test@127.0.0.1:${srv.target.port}"
        val host =
            RemoteHost(
                id = "r-conv0001",
                customName = "测试主机",
                target = target,
                home = home.path,
                defaultCwd = home.path,
                hostKey = srv.hostKey,
                connected = true,
            )
        val allHosts = listOf(host)
        val runDir = File(hubDir, "run-${System.nanoTime()}").apply { mkdirs() }
        HubJsonStore.writeAtomic(
            HubJsonStore.fileIn(runDir),
            mapOf(
                "remoteHosts" to HubJsonEntry.string(HubJsonStore.encodeRemoteHosts(allHosts)),
                "backend" to HubJsonEntry.string(host.id),
                "paneAll" to HubJsonEntry.bool(false),
            ),
        )

        val alerts = RecordingAlerts()
        val phoneCalls = CopyOnWriteArrayList<String>()
        val fakePhone = FakePhoneSession(phoneCalls)
        val helperBin = TestHelper.binary
        val client =
            ZetaHubClient(
                    ownKey = { key },
                    keyStore = MemorySshKeyStore(),
                    initConfig = {
                        HubInitConfig(
                            dir = runDir.path,
                            device = "Pixel-Conv",
                            lang = "zh-Hans",
                            assetsDir = assetsDir.path,
                            assetFiles =
                                mapOf(
                                    "zeta-helper/linux-amd64" to helperBin.path,
                                    "zeta-helper/linux-arm64" to helperBin.path,
                                ),
                            timeZone = "UTC",
                            trackRunning = trackRunning,
                            phoneConfig = HubPhoneBridge.phoneConfigFor(true),
                        )
                    },
                    program = ::hubBinary,
                )
                .also(clients::add)

        val runtime =
            ZetaRuntime(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridge = true,
                    startAndroidServices = false,
                    transportOverride = client,
                    turnEventsOverride = alerts,
                    phoneRegistryOverride = FixedPhoneRegistry(fakePhone),
                    focusCoordinator = FocusCoordinator(),
                )
                .also(runtimes::add)
        runtime.settings.phoneTools = true
        runtime.bridge.start()
        awaitMain(20_000L) {
            runtime.deviceSettings.devicesSynced &&
                runtime.deviceSettings.remoteHost(host.id) != null
        }
        return TestEnv(runtime, client, host, alerts, phoneCalls, home, fakePhone)
    }

    private fun buildInMemoryEnv(
        configure: (InMemoryHubTransport) -> Unit = {},
    ): InMemoryEnv {
        val home = File(tempDir, "mem-home-${System.nanoTime()}").apply { mkdirs() }
        val host =
            RemoteHost(
                id = "r-conv0001",
                customName = "内存主机",
                target = "zeta-test@127.0.0.1:22",
                home = home.path,
                defaultCwd = home.path,
                connected = true,
            )
        val alerts = RecordingAlerts()
        val fakePhone = FakePhoneSession(CopyOnWriteArrayList())
        val transport =
            InMemoryHubTransport(initialSeq = 1L)
                .setSnapshot(
                    StateWire(
                        seq = 1L,
                        devices =
                            listOf(
                                DeviceWire(
                                    id = host.id,
                                    name = host.customName.orEmpty(),
                                    customName = host.customName.orEmpty(),
                                    target = host.target,
                                    home = host.home,
                                    defaultCwd = host.defaultCwd,
                                ),
                            ),
                        backend = host.id,
                    ),
                )
                .also(transports::add)
        configure(transport)
        val runtime =
            testRuntime(
                    app = app,
                    transport = transport,
                    syncInitialSnapshot = false,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    turnEvents = alerts,
                    phoneRegistry = FixedPhoneRegistry(fakePhone),
                    focusCoordinator = FocusCoordinator(),
                )
                .also(runtimes::add)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = true,
                remoteHosts = listOf(host),
                backend = host.id,
            ),
        )
        return InMemoryEnv(runtime, transport, host, alerts)
    }

    @Test
    fun sendTurnReceivesAnswerAndTurnEventsInOrderAndPermissionAndInterrupt() {
        val env =
            buildTestEnv(
                listOf(
                    """{"title":"第一轮标题","steps":[{"text":"你好世界","chunk":4,"delayMs":10}]}""",
                    """{"steps":[{"permission":{"name":"run_command","title":"echo hi","kind":"execute","rawInput":{"command":"echo hi"},"options":[{"optionId":"allow_once","name":"Allow once","kind":"allow_once"},{"optionId":"reject_once","name":"Reject","kind":"reject_once"}],"emitResult":true}},{"text":"已执行完毕","chunk":6,"delayMs":10}]}""",
                    """{"steps":[{"pauseMs":60000}]}""",
                ),
            )
        val conversations = env.runtime.conversations
        assertNotNull(env.runtime.host.hubBridge)

        conversations.startNew()
        val conv = conversations.current
        conv.send("第一条消息")
        awaitMain(20_000L) {
            conv.items.any { it is AnswerItem && it.text.contains("你好世界") } &&
                env.alerts.events.any { it.kind == "finished" && it.conversation === conv }
        }
        val endIdx =
            env.alerts.events.indexOfFirst { it.kind == "ending" && it.conversation === conv }
        val finIdx =
            env.alerts.events.indexOfFirst { it.kind == "finished" && it.conversation === conv }
        assertTrue("应先收到 turnEnding 再收到 turnFinished", endIdx in 0 until finIdx)
        assertTrue("turnEnding 时 busy 应仍为 true", env.alerts.events[endIdx].busy)
        assertFalse("turnFinished 时 busy 应已清为 false", env.alerts.events[finIdx].busy)
        assertFalse(conv.busy)

        val finishedBeforePerm = env.alerts.events.count { it.kind == "finished" }
        conv.send("请执行命令")
        awaitMain(20_000L) { conv.pending is PermissionRequest }
        val req = conv.pending as PermissionRequest
        assertEquals("run_command", req.toolName)
        assertTrue(env.alerts.events.any { it.kind == "pending" && it.conversation === conv })
        conv.reply(req, PermissionReply.Allow)
        awaitMain(20_000L) {
            conv.pending == null &&
                conv.items.any { it is AnswerItem && it.text.contains("已执行完毕") } &&
                env.alerts.events.count { it.kind == "finished" } > finishedBeforePerm
        }

        val finishedBeforeInterrupt = env.alerts.events.count { it.kind == "finished" }
        conv.send("开始等待")
        awaitMain(20_000L) { conv.busy }
        conv.interrupt()
        awaitMain(20_000L) {
            env.alerts.events.count { it.kind == "finished" } > finishedBeforeInterrupt &&
                !conv.busy
        }
        val lastFin = env.alerts.events.last { it.kind == "finished" }
        assertTrue("打断后 turnFinished 应标记 stopped=true", lastFin.stopped)
    }

    @Test
    fun phoneToolRoundTripAndBackgroundSend() {
        val env =
            buildTestEnv(
                scenarioLines = emptyList(),
                scenarioTransform = { home, _ ->
                    val phoneBin = File(home, ".local/bin/zeta-phone-use")
                    phoneBin.parentFile?.mkdirs()
                    TestHelper.binary.copyTo(phoneBin, overwrite = true)
                    phoneBin.setExecutable(true)
                    listOf(
                        """{"title":"手机工具测试","steps":[{"mcpCall":{"serverBin":"${phoneBin.path}","toolName":"open_app","arguments":{"app":"设置"}}},{"tool":{"name":"mcp__zeta-phone-use__open_app","rawInput":{"app":"设置"},"status":"completed","rawOutput":{"ok":true}}},{"text":"手机操作完成","chunk":6,"delayMs":10}]}""",
                        """{"title":"后台任务测试","steps":[{"text":"后台执行结果","chunk":6,"delayMs":10}]}""",
                    )
                },
            )
        val conversations = env.runtime.conversations

        conversations.startNew()
        val conv = conversations.current
        conv.send("帮我打开设置")
        awaitMain(20_000L) {
            conv.items.any { it is AnswerItem && it.text.contains("手机操作完成") } &&
                env.alerts.events.any { it.kind == "finished" && it.conversation === conv }
        }
        assertTrue(
            "应经过 PhoneSession.handle 处理 tools/call，实际 calls=${env.phoneCalls} items=${conv.items}",
            "tool:open_app" in env.phoneCalls,
        )
        val toolStep =
            conv.items
                .filterIsInstance<WorkItem>()
                .flatMap { it.steps }
                .filterIsInstance<ToolStep>()
                .firstOrNull { it.name.endsWith("open_app") }
        assertNotNull("条目中应包含 open_app 工具步骤", toolStep)
        val look = toolStep!!.look
        assertEquals("核心应把它认成手机工具", "open_app", look.phoneTool)
        assertEquals("设置", look.phoneInput(toolStep.input).str("app"))

        val currentBeforeBg = conversations.current
        val bgConv =
            Conversation(
                store = conversations,
                cwd = env.host.defaultCwd,
                sessionId = null,
                title = "定时巡检",
                backend = env.host.id,
                harness = Harnesses.AGY,
            )
        conversations.park(bgConv)
        var bgDone = false
        var bgErr: String? = null
        var bgConvId: String? = null
        env.bridge.conversations.openBackgroundAndSend(
            conversation = bgConv,
            spec =
                HubBackgroundSendSpec(
                    backend = env.host.id,
                    cwd = env.host.defaultCwd,
                    title = "定时巡检",
                    text = "巡检一下",
                    mode = "auto",
                    unattended =
                        HubUnattendedSpec(runId = "schedule:1", name = "定时巡检", source = "schedule"),
                ),
        ) { id, err ->
            bgErr = err
            bgConvId = id
            bgDone = true
        }
        awaitMain(20_000L) { bgDone }
        assertEquals(null, bgErr)
        assertNotNull(bgConvId)
        assertSame("bg.open_and_send 不得切走界面当前对话", currentBeforeBg, conversations.current)
        awaitMain(20_000L) {
            env.alerts.events.any { it.kind == "finished" && it.conversation === bgConv } &&
                !bgConv.busy
        }
        assertTrue(bgConv.items.any { it is AnswerItem && it.text.contains("后台执行结果") })
    }

    @Test
    fun switchingAwayFromStreamingConversationKeepsItsPatchesAndEventsOnIt() {
        val env =
            buildTestEnv(
                listOf(
                    """{"title":"后台接着答","steps":[{"text":"${"甲".repeat(60)}","chunk":2,"delayMs":40}]}""",
                ),
            )
        val conversations = env.runtime.conversations
        conversations.startNew()
        val first = conversations.current
        val streaming = CountDownLatch(1)
        env.client.addDeltaListener { delta ->
            val busy =
                HubChatDecoder.decodeDelta(delta).conversations.any {
                    it.state.busy && it.convId.isNotEmpty()
                }
            if (busy) streaming.countDown()
        }
        first.send("开始")
        assertTrue("第一个对话应开始回答", streaming.await(20, TimeUnit.SECONDS))

        conversations.startNew()
        val second = conversations.current
        assertNotEquals(first, second)
        awaitMain(20_000L) { env.alerts.events.any { it.kind == "finished" } }
        val finished = env.alerts.events.first { it.kind == "finished" }
        assertSame("第一个对话答完的提醒应落在它自己身上", first, finished.conversation)
        assertTrue(
            "新对话不应显示第一个对话的回答",
            second.items.none { it is AnswerItem && it.text.contains("甲") },
        )
        awaitMain(20_000L) { env.bridge.convIdOf(second)?.isNotEmpty() == true }
        assertNotEquals(env.bridge.convIdOf(first), env.bridge.convIdOf(second))
    }

    @Test
    fun unopenedBackgroundLeaveIsNoopAndSendBackgroundOpensLazily() {
        val env =
            buildTestEnv(
                listOf(
                    """{"title":"后台目标","steps":[{"text":"初次回答","chunk":4,"delayMs":10}]}""",
                    """{"steps":[{"text":"后台初次发送","chunk":4,"delayMs":10}]}""",
                    """{"steps":[{"text":"后台再次发送","chunk":4,"delayMs":10}]}""",
                    """{"steps":[{"text":"前台仍可用","chunk":4,"delayMs":10}]}""",
                ),
            )
        val conversations = env.runtime.conversations
        conversations.startNew()
        val first = conversations.current
        first.send("先建会话")
        awaitMain(20_000L) { first.sessionId != null && !first.busy }
        val sid = first.sessionId!!
        val cwd = first.cwd

        conversations.startNew()
        val fg = conversations.current
        val unopened =
            Conversation(
                store = conversations,
                cwd = cwd,
                sessionId = sid,
                title = "未开后台",
                backend = env.host.id,
                harness = Harnesses.AGY,
            )
        conversations.park(unopened)
        assertEquals(null, env.bridge.convIdOf(unopened))

        env.bridge.conversations.leaveBackground(unopened)
        env.bridge.flush()
        assertEquals(emptyList<String>(), backgroundConvIds(env.client))
        assertSame(fg, conversations.current)

        var err1: String? = "pending"
        sendTo(env, unopened, "后台第一句") { err1 = it }
        awaitMain(20_000L) {
            err1 != "pending" &&
                env.bridge.convIdOf(unopened) != null &&
                env.alerts.events.any { it.kind == "finished" && it.conversation === unopened }
        }
        assertEquals(null, err1)
        val bgConvId = env.bridge.convIdOf(unopened)!!
        assertTrue(unopened.items.any { it is AnswerItem && it.text.contains("后台初次发送") })
        assertEquals(listOf(bgConvId), backgroundConvIds(env.client))

        val finishedBeforeSecond =
            env.alerts.events.count { it.kind == "finished" && it.conversation === unopened }
        var err2: String? = "pending"
        sendTo(env, unopened, "后台第二句") { err2 = it }
        awaitMain(20_000L) {
            err2 != "pending" &&
                !unopened.busy &&
                env.alerts.events.count { it.kind == "finished" && it.conversation === unopened } >
                    finishedBeforeSecond
        }
        assertEquals(null, err2)
        assertEquals(bgConvId, env.bridge.convIdOf(unopened))

        env.bridge.conversations.leaveBackground(unopened)
        env.bridge.flush()
        assertEquals(null, env.bridge.convIdOf(unopened))
        assertEquals(emptyList<String>(), backgroundConvIds(env.client))

        fg.send("前台测试")
        awaitMain(20_000L) { fg.items.any { it is AnswerItem && it.text.contains("前台仍可用") } }
    }

    @Test
    fun backgroundAnswerAndInterruptWithoutConvIdOpenLazily() {
        val env =
            buildTestEnv(
                listOf(
                    """{"title":"待确认后台","steps":[{"permission":{"name":"run_command","title":"echo ok","kind":"execute","rawInput":{"command":"echo ok"},"options":[{"optionId":"allow_once","name":"Allow once","kind":"allow_once"},{"optionId":"reject_once","name":"Reject","kind":"reject_once"}],"emitResult":true}},{"pauseMs":60000}]}""",
                ),
            )
        val conversations = env.runtime.conversations
        conversations.startNew()
        val permConv = conversations.current
        permConv.send("触发确认")
        awaitMain(20_000L) {
            permConv.pending is PermissionRequest &&
                permConv.sessionId != null &&
                env.bridge.convIdOf(permConv) != null
        }
        val origConvId = env.bridge.convIdOf(permConv)!!
        val req = permConv.pending as PermissionRequest
        val sid = permConv.sessionId!!
        val cwd = permConv.cwd

        conversations.startNew()
        env.bridge.conversations.leaveBackground(permConv)
        env.bridge.flush()
        assertEquals(null, env.bridge.convIdOf(permConv))
        assertEquals(listOf(origConvId), backgroundConvIds(env.client))

        val bgAnswer =
            Conversation(
                store = conversations,
                cwd = cwd,
                sessionId = sid,
                title = "待答后台",
                backend = env.host.id,
                harness = Harnesses.AGY,
            )
        conversations.park(bgAnswer)
        assertEquals(null, env.bridge.convIdOf(bgAnswer))
        env.bridge.conversations.answer(bgAnswer, req.requestId, PermissionReply.Allow)
        awaitMain(20_000L) {
            env.bridge.convIdOf(bgAnswer) == origConvId && bgAnswer.pending == null && bgAnswer.busy
        }

        env.bridge.conversations.leaveBackground(bgAnswer)
        env.bridge.flush()
        assertEquals(null, env.bridge.convIdOf(bgAnswer))
        assertEquals(listOf(origConvId), backgroundConvIds(env.client))

        val bgStop =
            Conversation(
                store = conversations,
                cwd = cwd,
                sessionId = sid,
                title = "待停后台",
                backend = env.host.id,
                harness = Harnesses.AGY,
            )
        conversations.park(bgStop)
        assertEquals(null, env.bridge.convIdOf(bgStop))
        env.bridge.conversations.interrupt(bgStop)
        awaitMain(20_000L) {
            env.bridge.convIdOf(bgStop) == origConvId &&
                !bgStop.busy &&
                env.alerts.events.any {
                    it.kind == "finished" && it.conversation === bgStop && it.stopped
                }
        }
    }

    @Test
    fun disconnectAndReconnectClearsMappingsAndAvoidsDuplicateOpenRunning() {
        val env =
            buildTestEnv(
                listOf("""{"title":"重连会话","steps":[{"pauseMs":60000}]}"""),
                wireDeviceBridge = true,
            )
        val conversations = env.runtime.conversations
        val deviceSettings = env.runtime.deviceSettings
        conversations.startNew()
        val conv = conversations.current
        conv.send("一直跑")
        awaitMain(20_000L) {
            conv.busy && conv.sessionId != null && env.bridge.convIdOf(conv) != null
        }
        val sid = conv.sessionId!!

        deviceSettings.setConnected(env.host.id, false)
        env.bridge.flush()
        assertEquals(null, env.bridge.convIdOf(conv))
        assertFalse(conversations.hostWorking(env.host.id))
        assertEquals(emptyList<String>(), backgroundConvIds(env.client))

        deviceSettings.setConnected(env.host.id, true)
        env.bridge.flush()
        awaitMain(20_000L) {
            conversations.current !== conv && conversations.current.sessionId == sid
        }
        env.bridge.flush()
        val reopened = conversations.current
        assertTrue(reopened !== conv)
        assertEquals(sid, reopened.sessionId)
        awaitMain(20_000L) {
            reopened.busy &&
                reopened.view.connected &&
                env.bridge.convIdOf(reopened)?.isNotEmpty() == true
        }
        assertEquals(emptyList<String>(), backgroundConvIds(env.client))

        reopened.interrupt()
        awaitMain(20_000L) { !reopened.busy }
    }

    private fun assertAgyAllowAllFollowsHubComposerState(conversations: ConversationStore) {
        conversations.startNew()
        val conv = conversations.current
        awaitMain(20_000L) {
            conv.view.state.key.isNotEmpty() &&
                conv.harness == Harnesses.AGY &&
                conv.permissionModes.size == 4 &&
                conv.allowAll != null
        }
        assertEquals(AllowAll(on = false, locked = false), conv.allowAll)
        conv.setAllowAll(true)
        awaitMain(20_000L) { conv.allowAll == AllowAll(on = true, locked = false) }

        conv.setHarness(Harnesses.CODEX)
        awaitMain(20_000L) { conv.harness == Harnesses.CODEX && conv.allowAll == null }
    }

    @Test
    fun openFollowedImmediatelyBySendWhileOpeningReceivesReply() {
        val env =
            buildTestEnv(
                listOf(
                    """{"title":"原对话","steps":[{"text":"建立完成","chunk":4,"delayMs":10}]}""",
                    """{"steps":[{"text":"重开后答复","chunk":4,"delayMs":10}]}""",
                ),
            )
        val conversations = env.runtime.conversations
        conversations.startNew()
        val first = conversations.current
        first.send("先建会话")
        awaitMain(20_000L) { first.sessionId != null && !first.busy }
        val sid = first.sessionId!!
        val cwd = first.cwd

        conversations.startNew()
        assertNotEquals(first, conversations.current)

        conversations.open(
            SessionSummary(
                id = sid,
                file = "",
                cwd = cwd,
                title = "重开会话",
                preview = "",
                updated = System.currentTimeMillis(),
                backend = env.host.id,
            ),
        )
        val reopened = conversations.current
        reopened.send("重开后立即发送")
        awaitMain(20_000L) {
            reopened.items.any { it is AnswerItem && it.text.contains("重开后答复") } && !reopened.busy
        }
        assertEquals(sid, reopened.sessionId)
        assertAgyAllowAllFollowsHubComposerState(conversations)
    }

    @Test
    fun coalescedHigherSeqDeltaProtectsStateFromOlderEventsWhileFiringAlerts() {
        val env = buildInMemoryEnv { transport ->
            transport.onCall("new") {
                buildJsonObject {
                    put("ok", true)
                    put("conv_id", "c1")
                }
            }
        }
        env.runtime.conversations.startNew()
        val conv = env.runtime.conversations.current
        env.bridge.flush()
        env.transport.pushConversationsDelta(
            conversations =
                listOf(
                    ZetaHubProtocol.parseObject(
                        """{"conv_id":"c1","backend":"r-conv0001","connected":true,"busy":false,"key":"k1","items":[{"full":true,"at":0,"remove":0,"items":[]}]}""",
                    ),
                ),
            foregroundConvId = "c1",
            deltaSeq = 2L,
        )
        awaitMain(10_000L) { conv.view.state.key == "k1" && env.bridge.convIdOf(conv) == "c1" }

        env.transport.pushConversationsDelta(
            conversations =
                listOf(
                    ZetaHubProtocol.parseObject(
                        """{"conv_id":"c1","backend":"r-conv0001","connected":true,"busy":true,"key":"k1","prompts":[{"request_id":"p-new","kind":"permission","tool_name":"NewTool"}]}""",
                    ),
                ),
            deltaSeq = 5L,
        )
        env.transport.pushEvent(
            ZetaHubProtocol.parseObject(
                """{"type":"turnFinished","conv_id":"c1","backend":"r-conv0001","outcome":"done"}""",
            ),
            eventSeq = 3L,
        )
        env.transport.pushEvent(
            ZetaHubProtocol.parseObject(
                """{"type":"pendingChanged","conv_id":"c1","backend":"r-conv0001","prompts":[{"request_id":"p-old","kind":"permission","tool_name":"OldTool"}]}""",
            ),
            eventSeq = 4L,
        )
        awaitMain(10_000L) {
            env.alerts.events.any { it.kind == "finished" && it.conversation === conv } &&
                conv.pending != null
        }
        assertTrue("高序号 delta 已标为忙碌时，旧序号 turnFinished 不得把 busy 覆盖成 false", conv.busy)
        val pending = conv.pending as PermissionRequest
        assertEquals("旧序号 pendingChanged 不得覆盖高序号 delta 里的确认请求", "p-new", pending.requestId)
        assertEquals("NewTool", pending.toolName)
    }

    @Test
    fun fastSwitchAToBRoutesDelayedDeltaAndEventsByConvId() {
        val newCalls = AtomicInteger(0)
        lateinit var transportRef: InMemoryHubTransport
        val env = buildInMemoryEnv { transport ->
            transportRef = transport
            transport.onCall("new") {
                if (newCalls.incrementAndGet() == 1) {
                    buildJsonObject {
                        put("ok", true)
                        put("conv_id", "cA")
                    }
                } else {
                    transportRef.pushConversationsDelta(
                        conversations =
                            listOf(
                                ZetaHubProtocol.parseObject(
                                    """{"conv_id":"cA","backend":"r-conv0001","connected":true,"busy":true,"title":"对话A","key":"kA","items":[{"full":false,"at":0,"remove":0,"items":[{"kind":"answer","id":"ans-a","text":"来自A"}]}]}""",
                                ),
                            ),
                        deltaSeq = 3L,
                    )
                    transportRef.pushEvent(
                        ZetaHubProtocol.parseObject(
                            """{"type":"turnFinished","conv_id":"cA","backend":"r-conv0001","outcome":"done"}""",
                        ),
                        eventSeq = 4L,
                    )
                    buildJsonObject {
                        put("ok", true)
                        put("conv_id", "cB")
                    }
                }
            }
        }
        val conversations = env.runtime.conversations
        conversations.startNew()
        val convA = conversations.current
        env.bridge.flush()
        env.transport.pushConversationsDelta(
            conversations =
                listOf(
                    ZetaHubProtocol.parseObject(
                        """{"conv_id":"cA","backend":"r-conv0001","connected":true,"busy":true,"title":"对话A","key":"kA","items":[{"full":true,"at":0,"remove":0,"items":[]}]}""",
                    ),
                ),
            foregroundConvId = "cA",
            deltaSeq = 2L,
        )
        awaitMain(10_000L) { convA.busy && env.bridge.convIdOf(convA) == "cA" }

        conversations.startNew()
        val convB = conversations.current
        assertNotEquals(convA, convB)
        env.bridge.flush()
        env.transport.pushConversationsDelta(
            conversations =
                listOf(
                    ZetaHubProtocol.parseObject(
                        """{"conv_id":"cB","backend":"r-conv0001","connected":true,"busy":false,"title":"对话B","key":"kB","items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"ans-b","text":"来自B"}]}]}""",
                    ),
                ),
            foregroundConvId = "cB",
            deltaSeq = 5L,
        )

        awaitMain(10_000L) {
            convA.items.any { it is AnswerItem && it.text == "来自A" } &&
                env.alerts.events.any { it.kind == "finished" && it.conversation === convA } &&
                convB.items.any { it is AnswerItem && it.text == "来自B" } &&
                env.bridge.convIdOf(convB) == "cB"
        }
        assertTrue(convB.items.none { it is AnswerItem && it.text == "来自A" })
        assertTrue(env.alerts.events.none { it.conversation === convB })
    }

    @Test
    fun coldStartLazyOpenSetsActiveTargetAndReusesSingleConvId() {
        val newCount = AtomicInteger(0)
        val env = buildInMemoryEnv { transport ->
            transport.onCall("new") {
                buildJsonObject {
                    put("ok", true)
                    put("conv_id", "c-cold-${newCount.incrementAndGet()}")
                }
            }
        }
        val conv = env.runtime.conversations.current
        assertEquals(null, env.bridge.convIdOf(conv))

        conv.prepare()
        conv.chooseModel("opus")
        conv.send("hello")
        env.bridge.flush()
        env.transport.pushConversationsDelta(
            conversations =
                listOf(
                    ZetaHubProtocol.parseObject(
                        """{"conv_id":"c-cold-1","backend":"r-conv0001","connected":true,"busy":false,"key":"k-cold","items":[{"full":true,"at":0,"remove":0,"items":[]}]}""",
                    ),
                ),
            foregroundConvId = "c-cold-1",
            deltaSeq = 2L,
        )
        awaitMain(10_000L) { conv.view.state.key == "k-cold" }

        assertEquals("c-cold-1", env.bridge.convIdOf(conv))
        assertEquals(1, newCount.get())
        val tracked = setOf("new", "chat.prepare", "composer.model", "chat.send")
        assertEquals(
            listOf("new", "chat.prepare", "composer.model", "chat.send"),
            env.transport.recordedCalls.map { it.method }.filter { it in tracked },
        )
    }

    private fun parkedConversation(env: TestEnv): Conversation =
        Conversation(
                store = env.runtime.conversations,
                cwd = env.host.defaultCwd,
                sessionId = null,
                title = "",
                backend = env.host.id,
                harness = Harnesses.AGY,
            )
            .also(env.runtime.conversations::park)

    private fun parkedConversation(env: InMemoryEnv): Conversation =
        Conversation(
                store = env.runtime.conversations,
                cwd = env.host.defaultCwd,
                sessionId = null,
                title = "",
                backend = env.host.id,
                harness = Harnesses.AGY,
            )
            .also(env.runtime.conversations::park)

    private fun startInBackground(env: TestEnv, conv: Conversation, text: String) {
        var done = false
        var err: String? = null
        env.bridge.conversations.openBackgroundAndSend(
            conv,
            HubBackgroundSendSpec(backend = env.host.id, cwd = env.host.defaultCwd, text = text),
        ) { _, e ->
            err = e
            done = true
        }
        awaitMain(20_000L) { done }
        assertEquals(null, err)
    }

    private fun sendInBackground(env: TestEnv, conv: Conversation, text: String) {
        var done = false
        var err: String? = null
        sendTo(env, conv, text) {
            err = it
            done = true
        }
        awaitMain(20_000L) { done }
        assertEquals(null, err)
    }

    private fun sendTo(env: TestEnv, conv: Conversation, text: String, onDone: (String?) -> Unit) {
        env.bridge.conversations.send(
            conv,
            text,
            emptyList(),
            emptyList(),
            onFailed = { onDone(it) },
            onDone = { onDone(null) },
        )
    }

    private fun answers(conv: Conversation): List<AnswerItem> =
        conv.items.filterIsInstance<AnswerItem>()

    private fun backgroundConvIds(client: ZetaHubClient): List<String> {
        val delta =
            ZetaHubProtocol.decodeDelta(
                client.call("state.delta", buildJsonObject { put("since", 0L) }).jsonObject,
            )
        val fgId = delta.foregroundConvId.orEmpty()
        return delta.conversations.orEmpty().filterIsInstance<JsonObject>().mapNotNull {
            it.str("conv_id")?.takeIf { id -> id.isNotEmpty() && id != fgId }
        }
    }

    @Test
    fun watchedBackgroundConversationGetsLiveItemsForEveryTurn() {
        val env =
            buildTestEnv(
                listOf(
                    """{"title":"后台","steps":[{"tool":{"name":"run_command","rawInput":{"command":"echo hi"},"status":"completed","rawOutput":"hi"}},{"text":"第一轮回答","chunk":4,"delayMs":10}]}""",
                    """{"steps":[{"text":"第二轮回答","chunk":4,"delayMs":10}]}""",
                ),
            )
        val conv = parkedConversation(env)
        conv.watchLive(true)
        startInBackground(env, conv, "一")
        awaitMain(20_000L) { answers(conv).any { it.text == "第一轮回答" } && !conv.busy }
        assertTrue(conv.items.any { it is UserItem })
        assertTrue(conv.items.any { it is WorkItem })
        assertEquals(listOf("第一轮回答"), answers(conv).map { it.text })

        sendInBackground(env, conv, "二")
        awaitMain(20_000L) { answers(conv).any { it.text == "第二轮回答" } && !conv.busy }
        assertEquals(listOf("第一轮回答", "第二轮回答"), answers(conv).map { it.text })
        conv.watchLive(false)
    }

    @Test
    fun unwatchedBackgroundConversationReceivesUnifiedLiveItemsForEveryTurn() {
        val env =
            buildTestEnv(
                listOf(
                    """{"title":"后台","steps":[{"text":"第一轮回答","chunk":4,"delayMs":10}]}""",
                    """{"steps":[{"text":"第二轮回答","chunk":4,"delayMs":10}]}""",
                ),
            )
        val conv = parkedConversation(env)
        startInBackground(env, conv, "一")
        awaitMain(20_000L) { answers(conv).any { it.text == "第一轮回答" } && !conv.busy }
        sendInBackground(env, conv, "二")
        awaitMain(20_000L) { answers(conv).any { it.text == "第二轮回答" } && !conv.busy }
        assertEquals(listOf("第一轮回答", "第二轮回答"), answers(conv).map { it.text })
        assertEquals(2, conv.items.count { it is UserItem })
    }

    @Test
    fun unregisteredActiveConversationLazilyCreatesHandleAndRemovedConvIdsCleansUp() {
        val env = buildInMemoryEnv()
        env.transport.ensureInitialSnapshot()
        env.bridge.flush()

        env.transport.pushConversationsDelta(
            conversations =
                listOf(
                    ZetaHubProtocol.parseObject(
                        """{"conv_id":"c-auto","backend":"r-conv0001","session":"s-auto","title":"后台接回","cwd":"/w","harness":"agy","connected":true,"busy":true,"prompts":[],"tasks":[],"todos":[],"artifacts":[],"swarm":null,"agent_tree":null,"workflows":[],"swarm_crew":null,"crew_records":null,"composer":null,"commands":[],"config_options":[],"raw_queued":[],"items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"a-auto","text":"进行中"}]}]}""",
                    ),
                ),
            deltaSeq = 2L,
        )
        awaitMain(10_000L) {
            env.runtime.conversations.parkedConversations.any { it.sessionId == "s-auto" }
        }

        val lazyConv =
            env.runtime.conversations.parkedConversations.single { it.sessionId == "s-auto" }
        assertEquals("c-auto", env.bridge.convIdOf(lazyConv))
        assertTrue(lazyConv.busy)
        assertEquals("进行中", (lazyConv.items.single() as AnswerItem).text)

        env.transport.pushConversationsDelta(
            conversations = emptyList(),
            removedConvIds = listOf("c-auto"),
            deltaSeq = 3L,
        )
        awaitMain(10_000L) {
            env.bridge.convIdOf(lazyConv) == null &&
                !lazyConv.busy &&
                lazyConv !in env.runtime.conversations.parkedConversations
        }
    }

    @Test
    fun watchLiveDrivesAwayWatchingRpcWithRefCount() {
        val env = buildInMemoryEnv()
        val conv1 = parkedConversation(env)
        val conv2 = parkedConversation(env)

        conv1.watchLive(true)
        conv2.watchLive(true)
        env.bridge.flush()
        assertTrue(env.bridge.conversations.isWatchingLive)
        assertEquals(1, env.transport.calls("away").size)
        assertEquals(
            true,
            (env.transport.calls("away")[0].params["watching"] as? JsonPrimitive)?.boolean,
        )

        conv1.watchLive(false)
        env.bridge.flush()
        assertTrue(env.bridge.conversations.isWatchingLive)
        assertEquals(1, env.transport.calls("away").size)

        conv2.watchLive(false)
        env.bridge.flush()
        assertFalse(env.bridge.conversations.isWatchingLive)
        assertEquals(2, env.transport.calls("away").size)
        assertEquals(
            false,
            (env.transport.calls("away")[1].params["watching"] as? JsonPrimitive)?.boolean,
        )
    }

    @Test
    fun conversationOutsideChatKeepsChatWindowOnCurrent() {
        val env =
            buildTestEnv(
                listOf(
                    """{"title":"聊天页","steps":[{"text":"开始等","chunk":4,"delayMs":10},{"pauseMs":60000}]}""",
                    """{"title":"助手","steps":[{"text":"助手回答","chunk":4,"delayMs":10}]}""",
                    """{"steps":[{"text":"助手再答","chunk":4,"delayMs":10}]}""",
                ),
            )
        val conversations = env.runtime.conversations
        conversations.startNew()
        val current = conversations.current
        current.send("等着")
        awaitMain(20_000L) { current.items.any { it is AnswerItem && it.text.contains("开始等") } }

        val other =
            Conversation(
                store = conversations,
                cwd = env.host.defaultCwd,
                sessionId = null,
                title = "",
                backend = env.host.id,
                harness = Harnesses.AGY,
            )
        other.watchLive(true)
        conversations.runInBackground(
            BackgroundRunRequest(
                conversation = other,
                spec =
                    HubBackgroundSendSpec(
                        backend = other.backend,
                        cwd = other.cwd,
                        harness = other.harness,
                        model = "",
                        effort = "high",
                        hint = "assistant",
                        text = "问一句",
                    ),
            ),
        )
        conversations.park(other)
        awaitMain(20_000L) {
            other.items.any { it is AnswerItem && it.text.contains("助手回答") } && !other.busy
        }
        assertSame(current, conversations.current)

        other.send("再问")
        awaitMain(20_000L) {
            other.items.any { it is AnswerItem && it.text.contains("助手再答") } && !other.busy
        }
        assertSame(current, conversations.current)
        assertEquals(2, other.items.count { it is UserItem })

        current.interrupt()
        awaitMain(20_000L) {
            env.alerts.events.any { it.kind == "finished" && it.conversation === current }
        }
        assertTrue(env.alerts.events.last { it.conversation === current }.stopped)
    }

    private fun idleConvOnHub(transport: InMemoryHubTransport) {
        val openedFlag = AtomicBoolean(false)
        transport.setSnapshotProvider {
            val fg = if (openedFlag.get()) "c-idle" else ""
            val seq = if (openedFlag.get()) 2L else 1L
            ZetaHubProtocol.decodeDelta(
                ZetaHubProtocol.parseObject(
                    """{"seq":$seq,"base_seq":0,"full":true,"cursor":"c$seq","state":{"seq":$seq,"foreground_conv_id":"$fg","conversations":[{"conv_id":"c-idle","backend":"r-conv0001","session":"s-idle","title":"空闲后台","cwd":"/w","harness":"agy","connected":true,"busy":false,"prompts":[],"tasks":[],"todos":[],"artifacts":[],"swarm":null,"agent_tree":null,"workflows":[],"swarm_crew":null,"composer":null,"commands":[{"name":"review","description":"审查"}],"raw_queued":[],"items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"a-old","text":"历史回复"}]}]}]}}""",
                ),
            )
        }
        transport.onCall("open") {
            openedFlag.set(true)
            buildJsonObject {
                put("ok", true)
                put("conv_id", "c-idle")
            }
        }
    }

    @Test
    fun reusingAlreadyProjectedIdleConvIdTriggersResyncToFillHistoryAndFields() {
        val env = buildInMemoryEnv(::idleConvOnHub)
        env.transport.ensureInitialSnapshot()
        env.bridge.flush()
        shadowOf(app.mainLooper).idle()
        val snapshotsBefore = env.transport.snapshotRequests
        assertTrue(snapshotsBefore >= 1)
        assertTrue(env.runtime.conversations.parkedConversations.none { it.sessionId == "s-idle" })

        val opened = env.runtime.conversations.current
        env.bridge.conversations.openSession(
            opened,
            "r-conv0001",
            "s-idle",
            null,
            "/w",
            "空闲后台",
            Harnesses.AGY,
        )
        env.bridge.flush()
        assertTrue("重开中枢里已有的对话应请求整份快照", env.transport.snapshotRequests > snapshotsBefore)

        awaitMain(10_000L) {
            opened.items.any { it is AnswerItem && it.text == "历史回复" } &&
                opened.view.state.commands.any { it.name == "review" }
        }
    }

    @Test
    fun startCallbackAfterInitialSnapshotStillResyncsReopenedIdleConv() {
        lateinit var hold: InMemoryHubTransport.StartedHold
        val env = buildInMemoryEnv { transport ->
            idleConvOnHub(transport)
            hold = transport.holdStartedCallbacks()
        }
        val starter = thread(name = "zeta-test-hub-start") { env.transport.start() }
        try {
            assertTrue("启动线程应停在通知 onStarted 之前", hold.reached.await(20, TimeUnit.SECONDS))
            env.transport.ensureInitialSnapshot()
        } finally {
            hold.release.countDown()
        }
        starter.join()
        env.bridge.flush()
        shadowOf(app.mainLooper).idle()
        val snapshotsBefore = env.transport.snapshotRequests

        val opened = env.runtime.conversations.current
        env.bridge.conversations.openSession(
            opened,
            "r-conv0001",
            "s-idle",
            null,
            "/w",
            "空闲后台",
            Harnesses.AGY,
        )
        env.bridge.flush()
        assertTrue("重开中枢里已有的对话应请求整份快照", env.transport.snapshotRequests > snapshotsBefore)
        awaitMain(10_000L) {
            opened.items.any { it is AnswerItem && it.text == "历史回复" } &&
                opened.view.state.commands.any { it.name == "review" }
        }
    }

    @Test
    fun incrementalLazyCreateWithoutFullHistoryTriggersResync() {
        val wokeFlag = AtomicBoolean(false)
        val env = buildInMemoryEnv { transport ->
            transport.setSnapshotProvider {
                val busy = wokeFlag.get()
                val seq = if (busy) 2L else 1L
                ZetaHubProtocol.decodeDelta(
                    ZetaHubProtocol.parseObject(
                        """{"seq":$seq,"base_seq":0,"full":true,"cursor":"c$seq","state":{"seq":$seq,"foreground_conv_id":"","conversations":[{"conv_id":"c-bg-idle","backend":"r-conv0001","session":"s-bg-idle","title":"后台旧对话","cwd":"/w","harness":"agy","connected":true,"busy":$busy,"prompts":[],"tasks":[],"todos":[],"artifacts":[],"swarm":null,"agent_tree":null,"workflows":[],"swarm_crew":null,"composer":null,"commands":[{"name":"compact","description":"压缩"}],"raw_queued":[],"items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"a-prev","text":"先前历史"}]}]}]}}""",
                    ),
                )
            }
        }
        env.transport.ensureInitialSnapshot()
        env.bridge.flush()
        shadowOf(app.mainLooper).idle()
        val snapshotsBefore = env.transport.snapshotRequests
        assertTrue(snapshotsBefore >= 1)
        assertTrue(
            env.runtime.conversations.parkedConversations.none { it.sessionId == "s-bg-idle" },
        )

        wokeFlag.set(true)
        env.transport.pushConversationsDelta(
            conversations =
                listOf(
                    ZetaHubProtocol.parseObject(
                        """{"conv_id":"c-bg-idle","backend":"r-conv0001","session":"s-bg-idle","title":"后台旧对话","cwd":"/w","harness":"agy","connected":true,"busy":true,"items":[]}""",
                    ),
                ),
            deltaSeq = 2L,
        )
        awaitMain(10_000L) {
            val conv =
                env.runtime.conversations.parkedConversations.firstOrNull {
                    it.sessionId == "s-bg-idle"
                }
            conv != null &&
                conv.busy &&
                conv.items.any { it is AnswerItem && it.text == "先前历史" } &&
                conv.view.state.commands.any { it.name == "compact" }
        }
        assertTrue(env.transport.snapshotRequests > snapshotsBefore)
    }

    @Test
    fun turnFinishedAfterCoalescedRemovedDeltaStillTargetsOriginalConversation() {
        val env = buildInMemoryEnv()
        env.transport.ensureInitialSnapshot()
        env.transport.pushConversationsDelta(
            conversations =
                listOf(
                    ZetaHubProtocol.parseObject(
                        """{"conv_id":"c-race","backend":"r-conv0001","session":"s-race","title":"刚答完即关","cwd":"/w","harness":"agy","connected":true,"busy":true,"prompts":[],"tasks":[],"todos":[],"artifacts":[],"swarm":null,"agent_tree":null,"workflows":[],"swarm_crew":null,"crew_records":null,"composer":null,"commands":[],"config_options":[],"raw_queued":[],"items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"a-race","text":"完成前输出"}]}]}""",
                    ),
                ),
            deltaSeq = 2L,
        )
        awaitMain(10_000L) {
            env.runtime.conversations.parkedConversations.any { it.sessionId == "s-race" }
        }
        val original =
            env.runtime.conversations.parkedConversations.single { it.sessionId == "s-race" }

        // 模拟合并增量（seq=4）先带 removed_conv_ids 关闭对话，随后同批次早期 seq=3 的 turnFinished 才投递到主线程
        env.transport.pushConversationsDelta(
            conversations = emptyList(),
            removedConvIds = listOf("c-race"),
            deltaSeq = 4L,
        )
        awaitMain(10_000L) { env.bridge.convIdOf(original) == null }

        env.transport.pushEvent(
            ZetaHubProtocol.parseObject(
                """{"type":"turnFinished","conv_id":"c-race","backend":"r-conv0001","session":"s-race","title":"刚答完即关","outcome":"done","answer":"最终结论"}""",
            ),
            eventSeq = 3L,
        )
        awaitMain(10_000L) { env.alerts.events.any { it.kind == "finished" } }

        val finished = env.alerts.events.single { it.kind == "finished" }
        assertSame(
            "晚于合并 removed_conv_ids 到达的 turnFinished 应命中原对话对象",
            original,
            finished.conversation,
        )
        assertTrue(
            "不得因晚到 turnFinished 懒建孤儿对话进入 parked",
            env.runtime.conversations.parkedConversations.none { it.sessionId == "s-race" },
        )
    }

    @Test
    fun sessionReadEventDispatchesToTurnEventsWithoutParkingConversation() {
        val env = buildInMemoryEnv()
        env.transport.ensureInitialSnapshot()

        env.transport.pushEvent(
            ZetaHubProtocol.parseObject(
                """{"type":"sessionRead","backend":"r-conv0001","session_id":""}""",
            ),
            eventSeq = 2L,
        )
        env.transport.pushEvent(
            ZetaHubProtocol.parseObject(
                """{"type":"sessionRead","backend":"r-conv0001","session_id":"s-read-1"}""",
            ),
            eventSeq = 3L,
        )
        awaitMain(10_000L) { env.alerts.readSessions.isNotEmpty() }

        assertEquals(listOf("s-read-1"), env.alerts.readSessions.toList())
        assertTrue(
            "sessionRead 不得懒建孤儿对话进入 parked",
            env.runtime.conversations.parkedConversations.none { it.sessionId == "s-read-1" },
        )
    }
}

private val fakeAgyBinary: File by lazy {
    val dir = File("build/tmp/fake-agy-${ProcessHandle.current().pid()}").apply { mkdirs() }
    val out = File(dir, "agy")
    val goTmp = File(dir, "go-tmp").apply { mkdirs() }
    val pb =
        ProcessBuilder("go", "build", "-o", out.absolutePath, "./tools/fake-agy")
            .directory(File(".."))
            .redirectErrorStream(true)
    pb.environment()["TMPDIR"] = goTmp.absolutePath
    val proc = pb.start()
    val log = proc.inputStream.bufferedReader().readText()
    check(proc.waitFor() == 0) { "go build ./tools/fake-agy failed:\n$log" }
    out.setExecutable(true)
    out.deleteOnExit()
    goTmp.deleteOnExit()
    dir.deleteOnExit()
    out
}

internal fun installFakeAgy(home: File, scenarioLines: List<String> = emptyList()) {
    val bin = File(home, ".local/bin/agy")
    bin.parentFile?.mkdirs()
    fakeAgyBinary.copyTo(bin, overwrite = true)
    bin.setExecutable(true)
    if (scenarioLines.isNotEmpty()) {
        val scFile = File(home, ".config/zeta-dev/fake-agy/scenario.jsonl")
        scFile.parentFile?.mkdirs()
        scFile.writeText(scenarioLines.joinToString("\n") + "\n")
    }
}
