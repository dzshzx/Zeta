package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.AnswerItem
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
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 端到端验证 [HubConversationOps] 与真实 `zeta-hub`（`zetaHubHost`）+ 真实 `zeta-helper` + 真实 SSH 服务 + 假
 * Claude（`tools/fake-claude`），及经 [InMemoryHubTransport] 确定性验证协议与竞态边界：
 * - 经 `zeta-hub` 开对话发一轮并收到回答、`turnEnding` 早于 `turnFinished`
 * - 等确认请求的回答（`pendingChanged` + `reply`）与打断（`interrupt`）
 * - 手机工具一次调用往返（`phone.call` -> `PhoneSession.handle` -> `phone.reply`），工具步骤带着手机工具名和参数
 * - 后台 `bg.open_and_send` 不切走界面当前对话
 * - 换本机 Debian 环境保留直连对话
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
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

        override fun watchChanged() = Unit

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

        override fun dropExcept(kept: Set<PhoneSession>) = Unit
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

    private fun installFakeClaude(home: File, scenarioLines: List<String>) {
        val script = File(home, "fake-claude.sh")
        File("../tools/fake-claude/fake-claude.sh").copyTo(script, overwrite = true)
        script.setExecutable(true)
        val scenario = File(home, "scenario.jsonl")
        scenario.writeText(scenarioLines.joinToString("\n") + "\n")
        val binDir = File(home, ".local/bin").apply { mkdirs() }
        val wrapper = File(binDir, "claude")
        wrapper.writeText(
            "#!/bin/bash\n" +
                "exec env FAKE_CLAUDE_SCENARIO=\"${scenario.path}\" \"${script.path}\" \"\$@\"\n",
        )
        wrapper.setExecutable(true)
    }

    private fun buildTestEnv(
        scenarioLines: List<String>,
        wireDeviceBridge: Boolean = false,
        trackRunning: Boolean = true,
    ): TestEnv {
        val home = File(tempDir, "home-${System.nanoTime()}").apply { mkdirs() }
        installFakeClaude(home, scenarioLines)
        val srv = TestSshServer(key, home).also(servers::add)
        val target = "zeta-test@127.0.0.1:${srv.target.port}"
        val host =
            RemoteHost(
                id = "r-conv0001",
                customName = "测试主机",
                target = target,
                home = home.path,
                defaultCwd = home.path,
                via = RemoteHost.Via.Direct,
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
                via = RemoteHost.Via.Direct,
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
                backendUpdated = true,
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
                    """{"title":"第一轮标题","steps":[{"text":"你好世界","chunk":4,"delay":10}]}""",
                    """{"steps":[{"tool":"Bash","input":{"command":"echo hi"},"result":"hi","ask":true},{"text":"已执行完毕","chunk":6,"delay":10}]}""",
                    """{"steps":[{"wait":"never-arrives","ms":60000}]}""",
                ),
            )
        val conversations = env.runtime.conversations
        assertNotNull(env.runtime.host.hubBridge)

        // 1. 开对话发一轮并收到回答，且 turnEnding 早于 turnFinished（ending 时 busy==true，finished 时 busy==false）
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

        // 2. 等确认请求的回答
        val finishedBeforePerm = env.alerts.events.count { it.kind == "finished" }
        conv.send("请执行命令")
        awaitMain(20_000L) { conv.pending is PermissionRequest }
        val req = conv.pending as PermissionRequest
        assertEquals("Bash", req.toolName)
        assertTrue(env.alerts.events.any { it.kind == "pending" && it.conversation === conv })
        conv.reply(req, PermissionReply.Allow)
        awaitMain(20_000L) {
            conv.pending == null &&
                conv.items.any { it is AnswerItem && it.text.contains("已执行完毕") } &&
                env.alerts.events.count { it.kind == "finished" } > finishedBeforePerm
        }

        // 3. 打断进行中的轮次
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
                listOf(
                    """{"title":"手机工具测试","steps":[{"phone":"open_app","input":{"app":"设置"},"ask":false},{"text":"手机操作完成","chunk":6,"delay":10}]}""",
                    """{"title":"后台任务测试","steps":[{"text":"后台执行结果","chunk":6,"delay":10}]}""",
                ),
            )
        val conversations = env.runtime.conversations

        // 1. 手机工具一次调用往返，工具步骤带着手机工具名和参数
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

        // 2. 后台 bg.open_and_send 不切走当前对话
        val currentBeforeBg = conversations.current
        val bgConv =
            Conversation(
                store = conversations,
                cwd = env.host.defaultCwd,
                sessionId = null,
                title = "定时巡检",
                backend = env.host.id,
                harness = Harnesses.CLAUDE,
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
                    mode = "dontAsk",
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
                    """{"title":"后台接着答","steps":[{"text":"${"甲".repeat(60)}","chunk":2,"delay":40}]}""",
                ),
            )
        val conversations = env.runtime.conversations
        conversations.startNew()
        val first = conversations.current
        // 等到第一个对话正在回答的增量已到客户端：桥把它排进了主线程，还没照到对话上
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

        // 主线程还没处理排着的补丁就换上新对话：这些补丁是第一个对话的，不能照到新对话上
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

    /** 换 Debian 环境时，桥只撤掉 [com.dzshzx.zeta.core.DeviceSettingsStore] 认定要靠 Debian 的主机上的对话登记。 */
    @Test
    fun droppingDebianEnvDetachesOnlyHostsTheHubPicks() {
        val debianHost =
            RemoteHost(
                id = "r-deb0001",
                customName = "经 Debian 主机",
                target = "deb-box",
                home = "/home/deb",
                defaultCwd = "/home/deb",
                via = RemoteHost.Via.Debian,
                connected = true,
            )
        val env = buildInMemoryEnv { transport ->
            transport.onCall("new") {
                buildJsonObject {
                    put("ok", true)
                    put("conv_id", "c-direct")
                }
            }
        }
        env.transport.ensureInitialSnapshot()
        env.bridge.flush()
        shadowOf(app.mainLooper).idle()
        env.transport.setSnapshot(
            StateWire(
                seq = 1L,
                devices =
                    listOf(
                        DeviceWire(
                            id = env.host.id,
                            name = env.host.customName.orEmpty(),
                            customName = env.host.customName.orEmpty(),
                            target = env.host.target,
                            home = env.host.home,
                            defaultCwd = env.host.defaultCwd,
                            needsDebian = false,
                        ),
                        DeviceWire(
                            id = debianHost.id,
                            name = debianHost.customName.orEmpty(),
                            customName = debianHost.customName.orEmpty(),
                            target = debianHost.target,
                            home = debianHost.home,
                            defaultCwd = debianHost.defaultCwd,
                            via = "debian",
                            needsDebian = true,
                        ),
                    ),
                backend = env.host.id,
            ),
        )
        env.transport.requestSnapshot()
        awaitMain(20_000L) {
            env.runtime.deviceSettings.needsDebian(debianHost.id) &&
                !env.runtime.deviceSettings.needsDebian(env.host.id)
        }
        val conversations = env.runtime.conversations
        conversations.startNew()
        val directConv = conversations.current
        assertEquals(env.host.id, directConv.backend)
        env.bridge.flush()
        env.transport.pushConversationsDelta(
            conversations =
                listOf(
                    ZetaHubProtocol.parseObject(
                        """{"conv_id":"c-direct","backend":"r-conv0001","connected":true,"busy":false,"key":"k-direct","items":[{"full":true,"at":0,"remove":0,"items":[]}]}""",
                    ),
                    ZetaHubProtocol.parseObject(
                        """{"conv_id":"c-deb","backend":"r-deb0001","session":"s-deb","title":"经 Debian","cwd":"/home/deb","harness":"claude","connected":true,"busy":true,"prompts":[],"tasks":[],"todos":[],"artifacts":[],"swarm":null,"agent_tree":null,"workflows":[],"swarm_crew":null,"composer":null,"commands":[],"raw_queued":[],"items":[{"full":true,"at":0,"remove":0,"items":[]}]}""",
                    ),
                ),
            foregroundConvId = "c-direct",
            deltaSeq = 2L,
        )
        awaitMain(20_000L) {
            env.bridge.convIdOf(directConv) == "c-direct" &&
                directConv.view.connected &&
                conversations.parkedConversations.any { it.sessionId == "s-deb" }
        }
        val debianConv = conversations.parkedConversations.single { it.sessionId == "s-deb" }
        assertEquals("c-deb", env.bridge.convIdOf(debianConv))

        // 直连主机不依赖 Debian：清掉 Debian 环境时只撤经 Debian 的对话，直连的对话登记和当前对话都留着
        conversations.dropConversations()
        env.bridge.flush()
        assertEquals(null, env.bridge.convIdOf(debianConv))
        assertSame(directConv, conversations.current)
        assertEquals("c-direct", env.bridge.convIdOf(directConv))
        assertTrue(directConv.view.connected)

        // 桥按调用方给的判断撤登记：把直连主机算作要靠 Debian 时，它的对话登记也撤掉
        env.bridge.conversations.dropDebianConversations { it == env.host.id }
        env.bridge.flush()
        assertEquals(null, env.bridge.convIdOf(directConv))
    }

    @Test
    fun unopenedBackgroundLeaveIsNoopAndSendBackgroundOpensLazily() {
        val env =
            buildTestEnv(
                listOf(
                    """{"title":"后台目标","steps":[{"text":"初次回答","chunk":4,"delay":10}]}""",
                    """{"steps":[{"text":"后台初次发送","chunk":4,"delay":10}]}""",
                    """{"steps":[{"text":"后台再次发送","chunk":4,"delay":10}]}""",
                    """{"steps":[{"text":"前台仍可用","chunk":4,"delay":10}]}""",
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
                harness = Harnesses.CLAUDE,
            )
        conversations.park(unopened)
        assertEquals(null, env.bridge.convIdOf(unopened))

        // 未在中枢开过：leaveBackground 不调 bg.open_and_send，也不影响前台与后台列表
        env.bridge.conversations.leaveBackground(unopened)
        env.bridge.flush()
        assertEquals(emptyList<String>(), backgroundConvIds(env.client))
        assertSame(fg, conversations.current)

        // 还没有 conv_id 时发送入口先经 bg.open_and_send 打开并登记 conv_id。
        // 回调只说明中枢收下了，busy 要等增量到了才变：等这一轮的结束提醒，不靠 !busy 判断答完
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

        // 已有 conv_id 时继续走统一的 chat.send，沿用同一个 conv_id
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
                    """{"title":"待确认后台","steps":[{"tool":"Bash","input":{"command":"echo ok"},"result":"ok","ask":true},{"wait":"never-arrives","ms":60000}]}""",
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
                harness = Harnesses.CLAUDE,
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
                harness = Harnesses.CLAUDE,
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
                listOf("""{"title":"重连会话","steps":[{"wait":"never-arrives","ms":60000}]}"""),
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

    /** Antigravity 对话的本对话全部放行：开关经中枢发出去，开着与否、模式清单照中枢推来的输入栏状态。 */
    private fun assertAgyAllowAllFollowsHubComposerState(conversations: ConversationStore) {
        conversations.startNew()
        val conv = conversations.current
        awaitMain(20_000L) { conv.view.state.key.isNotEmpty() && conv.permissionModes.size == 6 }
        assertEquals(null, conv.allowAll)

        conv.setHarness(Harnesses.AGY)
        awaitMain(20_000L) {
            conv.harness == Harnesses.AGY && conv.permissionModes.size == 4 && conv.allowAll != null
        }
        assertEquals(AllowAll(on = false, locked = false), conv.allowAll)
        conv.setAllowAll(true)
        awaitMain(20_000L) { conv.allowAll == AllowAll(on = true, locked = false) }
    }

    @Test
    fun openFollowedImmediatelyBySendWhileOpeningReceivesReply() {
        val env =
            buildTestEnv(
                listOf(
                    """{"title":"原对话","steps":[{"text":"建立完成","chunk":4,"delay":10}]}""",
                    """{"steps":[{"text":"重开后答复","chunk":4,"delay":10}]}""",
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

        // 高序号 delta（seq=5）先生效后，旧序号事件（seq=3 turnFinished、seq=4 pendingChanged）到达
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
                harness = Harnesses.CLAUDE,
            )
            .also(env.runtime.conversations::park)

    private fun parkedConversation(env: InMemoryEnv): Conversation =
        Conversation(
                store = env.runtime.conversations,
                cwd = env.host.defaultCwd,
                sessionId = null,
                title = "",
                backend = env.host.id,
                harness = Harnesses.CLAUDE,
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

    /** 经真实发送入口 [HubConversationOps.send] 发给 [conv]（前台或后台），成功时 [onDone] 收到 null。 */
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
                    """{"title":"后台","steps":[{"tool":"Bash","input":{"command":"echo hi"},"result":"hi","ask":false},{"text":"第一轮回答","chunk":4,"delay":10}]}""",
                    """{"steps":[{"text":"第二轮回答","chunk":4,"delay":10}]}""",
                ),
            )
        val conv = parkedConversation(env)
        conv.watchLive(true)
        startInBackground(env, conv, "一")
        awaitMain(20_000L) { answers(conv).any { it.text == "第一轮回答" } && !conv.busy }
        // 推来的是整份条目：有问题、工具步骤和推来的回答；一轮结束时不再另补假条目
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
                    """{"title":"后台","steps":[{"text":"第一轮回答","chunk":4,"delay":10}]}""",
                    """{"steps":[{"text":"第二轮回答","chunk":4,"delay":10}]}""",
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
                        """{"conv_id":"c-auto","backend":"r-conv0001","session":"s-auto","title":"后台接回","cwd":"/w","harness":"claude","connected":true,"busy":true,"prompts":[],"tasks":[],"todos":[],"artifacts":[],"swarm":null,"agent_tree":null,"workflows":[],"swarm_crew":null,"crew_records":null,"composer":null,"commands":[],"raw_queued":[],"items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"a-auto","text":"进行中"}]}]}""",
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
    fun droppingDebianConversationsAlsoReleasesThemInHub() {
        val env = buildInMemoryEnv()
        env.transport.ensureInitialSnapshot()
        env.bridge.flush()

        env.bridge.conversations.dropDebianConversations { true }
        env.bridge.flush()

        // 中枢那边也要放开，否则下一份增量会把忙着的对话重新建回来
        assertEquals(1, env.transport.calls("local.drop_conversations").size)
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

        // 只剩一个观察者时不取消 watching
        conv1.watchLive(false)
        env.bridge.flush()
        assertTrue(env.bridge.conversations.isWatchingLive)
        assertEquals(1, env.transport.calls("away").size)

        // 最后一个观察者退出时才发 watching=false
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
                    """{"title":"聊天页","steps":[{"text":"开始等","chunk":4,"delay":10},{"wait":"never-arrives","ms":60000}]}""",
                    """{"title":"助手","steps":[{"text":"助手回答","chunk":4,"delay":10}]}""",
                    """{"steps":[{"text":"助手再答","chunk":4,"delay":10}]}""",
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
                harness = Harnesses.CLAUDE,
            )
        // 和数字助理面板一样订阅它的实时内容
        other.watchLive(true)
        other.startOutsideChat(
            "问一句",
            emptyList(),
            model = null,
            effort = "high",
            hint = "assistant",
        )
        conversations.park(other)
        awaitMain(20_000L) {
            other.items.any { it is AnswerItem && it.text.contains("助手回答") } && !other.busy
        }
        assertSame(current, conversations.current)

        // 接着问（Conversation.send）同样不换走聊天窗
        other.send("再问")
        awaitMain(20_000L) {
            other.items.any { it is AnswerItem && it.text.contains("助手再答") } && !other.busy
        }
        assertSame(current, conversations.current)
        // 实时内容是推来的整份条目：两轮的问题都在
        assertEquals(2, other.items.count { it is UserItem })

        // 聊天页上的对话还拿着聊天窗：停止落在它自己身上
        current.interrupt()
        awaitMain(20_000L) {
            env.alerts.events.any { it.kind == "finished" && it.conversation === current }
        }
        assertTrue(env.alerts.events.last { it.conversation === current }.stopped)
    }

    /** 中枢里已有一个闲着的对话 c-idle（带历史回复与 review 命令）；`open` 它之后，快照的前台换成它、序号前进到 2。 */
    private fun idleConvOnHub(transport: InMemoryHubTransport) {
        val openedFlag = AtomicBoolean(false)
        transport.setSnapshotProvider {
            val fg = if (openedFlag.get()) "c-idle" else ""
            val seq = if (openedFlag.get()) 2L else 1L
            ZetaHubProtocol.decodeDelta(
                ZetaHubProtocol.parseObject(
                    """{"seq":$seq,"base_seq":0,"full":true,"cursor":"c$seq","state":{"seq":$seq,"foreground_conv_id":"$fg","conversations":[{"conv_id":"c-idle","backend":"r-conv0001","session":"s-idle","title":"空闲后台","cwd":"/w","harness":"claude","connected":true,"busy":false,"prompts":[],"tasks":[],"todos":[],"artifacts":[],"swarm":null,"agent_tree":null,"workflows":[],"swarm_crew":null,"composer":null,"commands":[{"name":"review","description":"审查"}],"raw_queued":[],"items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"a-old","text":"历史回复"}]}]}]}}""",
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
            Harnesses.CLAUDE,
        )
        env.bridge.flush()
        // open 的应答登记 conv_id 时就同步请求整份快照，flush 之后一定已经发出
        assertTrue("重开中枢里已有的对话应请求整份快照", env.transport.snapshotRequests > snapshotsBefore)

        awaitMain(10_000L) {
            opened.items.any { it is AnswerItem && it.text == "历史回复" } &&
                opened.view.state.commands.any { it.name == "review" }
        }
    }

    /**
     * 首份快照先被别的线程拉到并解码、启动回调才执行（中枢客户端标记可用之后在锁外通知 onStarted，中间有空档）：
     * 重开中枢里已有的闲置对话仍要整份重同步。启动回调曾在这时清掉已记下的对话，重开就不再重同步，历史与命令补不上； 负载下
     * [reusingAlreadyProjectedIdleConvIdTriggersResyncToFillHistoryAndFields] 因此偶发等不到。
     */
    @Test
    fun startCallbackAfterInitialSnapshotStillResyncsReopenedIdleConv() {
        lateinit var hold: InMemoryHubTransport.StartedHold
        val env = buildInMemoryEnv { transport ->
            idleConvOnHub(transport)
            hold = transport.holdStartedCallbacks()
        }
        // 谁先启动谁停在闸门上（可能是这个线程，也可能是桥自己的工作线程）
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
            Harnesses.CLAUDE,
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
                        """{"seq":$seq,"base_seq":0,"full":true,"cursor":"c$seq","state":{"seq":$seq,"foreground_conv_id":"","conversations":[{"conv_id":"c-bg-idle","backend":"r-conv0001","session":"s-bg-idle","title":"后台旧对话","cwd":"/w","harness":"claude","connected":true,"busy":$busy,"prompts":[],"tasks":[],"todos":[],"artifacts":[],"swarm":null,"agent_tree":null,"workflows":[],"swarm_crew":null,"composer":null,"commands":[{"name":"compact","description":"压缩"}],"raw_queued":[],"items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"a-prev","text":"先前历史"}]}]}]}}""",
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

        // 增量里 c-bg-idle 从空闲变忙（无 Full 条目且大字段省略）：懒创建后必须触发整份重同步补齐先前历史与命令
        wokeFlag.set(true)
        env.transport.pushConversationsDelta(
            conversations =
                listOf(
                    ZetaHubProtocol.parseObject(
                        """{"conv_id":"c-bg-idle","backend":"r-conv0001","session":"s-bg-idle","title":"后台旧对话","cwd":"/w","harness":"claude","connected":true,"busy":true,"items":[]}""",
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
}
