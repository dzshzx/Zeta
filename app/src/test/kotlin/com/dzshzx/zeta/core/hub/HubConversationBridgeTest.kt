package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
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
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.PhoneToolCatalog
import com.dzshzx.zeta.phone.PhoneTools
import java.io.File
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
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
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 端到端验证 [HubConversationBridge] 与真实 `zeta-hub`（`zetaHubHost`）+ 真实 `zeta-helper` + 真实 SSH 服务 + 假
 * Claude（`tools/fake-claude`）：
 * - 经 `zeta-hub` 开对话发一轮并收到回答、`turnEnding` 早于 `turnFinished` 且都在
 * - 等确认请求的回答（`pendingChanged` + `reply`）与打断（`interrupt`）
 * - 手机工具一次调用往返（`conv.mcp` -> `PhoneSession.handle` -> `conv.mcp_reply`），工具步骤带着手机工具名和参数 （界面据此取
 *   `PhoneToolCatalog` 的标题）
 * - 后台 `bg.open_and_send` 不切走界面当前对话
 * - 换本机 Debian 环境保留直连对话
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubConversationBridgeTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-conv-bridge")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val tempDir: File
        get() = tempDirRule.file

    private lateinit var hubDir: File
    private lateinit var assetsDir: File
    private lateinit var key: SshKey

    private val clients = mutableListOf<ZetaHubClient>()
    private val bridges = mutableListOf<HubConversationBridge>()
    private val sessionBridges = mutableListOf<HubSessionBridge>()
    private val servers = mutableListOf<TestSshServer>()
    private val hubs = mutableListOf<ConversationHub>()

    @Before
    fun setUp() {
        hubDir = File(tempDir, "hub").apply { mkdirs() }
        assetsDir = fakeHubAssets(tempDir, "conv-bridge-test")
        key = SshKey.generate("zeta-conv-bridge-test")
    }

    @After
    fun tearDown() {
        sessionBridges.forEach { runCatching { it.close() } }
        sessionBridges.clear()
        bridges.forEach { runCatching { it.close() } }
        bridges.clear()
        hubs.forEach { runCatching { it.shutdownHub() } }
        hubs.clear()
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

        override fun turnFinished(conversation: Conversation, stopped: Boolean, text: String) {
            events += RecordedTurnEvent("finished", conversation, conversation.busy, stopped, text)
        }

        override fun pendingChanged(conversation: Conversation) {
            events += RecordedTurnEvent("pending", conversation, conversation.busy)
        }
    }

    private class FakePhoneSession(val calls: CopyOnWriteArrayList<String>) : PhoneSession {
        override var unattended: Unattended? = null
        override val agentDisplayApp: String? = null

        /** 设了时 tools/call 先数一下 [toolCalled]，再等它放行才答（造「手机工具往返途中」）。 */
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
        val hub: ConversationHub,
        val client: ZetaHubClient,
        val bridge: HubConversationBridge,
        val host: RemoteHost,
        val alerts: RecordingAlerts,
        val phoneCalls: CopyOnWriteArrayList<String>,
        val home: File,
        val phone: FakePhoneSession,
        val sessionBridge: HubSessionBridge? = null,
    )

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

    private fun probeHostKey(target: String): String =
        probeHubHostKey(key, assetsDir, tempDir, target, clients::add)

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
                hostKey = probeHostKey(target),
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
        val hub =
            ConversationHub(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridges = false,
                    turnEventsOverride = alerts,
                    phoneRegistryOverride = FixedPhoneRegistry(fakePhone),
                    focusCoordinator = FocusCoordinator(),
                )
                .also(hubs::add)
        hub.updateRemoteHosts(allHosts)
        hub.selectBackend(host.id)
        hub.settings.phoneTools = true

        val helperBin = TestHelper.binary
        val mcpJson = ZetaHubProtocol.parseObject(PhoneTools.MCP_CONFIG)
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
                            phoneConfig = PhoneConfigSpec(phone = true, mcpConfig = mcpJson),
                        )
                    },
                    program = ::hubBinary,
                )
                .also(clients::add)

        val sessionBridge =
            if (wireDeviceBridge) {
                HubSessionBridge(hub, hub.sessionList) { client }
                    .also(sessionBridges::add)
                    .also { sb ->
                        hub.sessionList.attachHubBridge(sb)
                        hub.attachDeviceBridge(sb)
                        sb.start()
                        awaitMain(20_000L) { hub.devicesSynced && hub.remoteHost(host.id) != null }
                    }
            } else {
                null
            }
        val bridge =
            HubConversationBridge(hub, { client }) { sessionBridge?.flushPendingWrites(10_000L) }
                .also(bridges::add)
        hub.attachConversationBridge(bridge)
        hub.selectBackend(host.id)
        return TestEnv(
            hub,
            client,
            bridge,
            host,
            alerts,
            phoneCalls,
            home,
            fakePhone,
            sessionBridge,
        )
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
        val hub = env.hub
        assertNotNull(hub.conversationBridge)

        // 1. 开对话发一轮并收到回答，且 turnEnding 早于 turnFinished（ending 时 busy==true，finished 时 busy==false）
        hub.startNew()
        val conv = hub.current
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
        val hub = env.hub

        // 1. 手机工具一次调用往返，工具步骤带着手机工具名和参数
        hub.startNew()
        val conv = hub.current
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
        val currentBeforeBg = hub.current
        val bgConv =
            Conversation(
                hub = hub,
                cwd = env.host.defaultCwd,
                sessionId = null,
                title = "定时巡检",
                backend = env.host.id,
                harness = Harnesses.CLAUDE,
            )
        hub.park(bgConv)
        var bgDone = false
        var bgErr: String? = null
        var bgConvId: String? = null
        env.bridge.openBackgroundAndSend(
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
        assertSame("bg.open_and_send 不得切走界面当前对话", currentBeforeBg, hub.current)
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
        val hub = env.hub
        hub.startNew()
        val first = hub.current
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
        hub.startNew()
        val second = hub.current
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

    /**
     * 换 Debian 环境时，桥只撤掉 [ConversationHub] 认定要靠 Debian 的主机上的对话登记。哪些主机算要靠 Debian 由
     * `BackendSwitchTest` 测，中枢那边收哪些对话由中枢的 `TestRedetectingDebianKeepsDirectConversations` 测。
     */
    @Test
    fun droppingDebianEnvDetachesOnlyHostsTheHubPicks() {
        val env =
            buildTestEnv(
                listOf("""{"title":"直连对话","steps":[{"text":"直连回复","chunk":4,"delay":10}]}"""),
            )
        val hub = env.hub
        hub.startNew()
        val directConv = hub.current
        directConv.send("测试直连")
        awaitMain(20_000L) {
            directConv.items.any { it is AnswerItem && it.text.contains("直连回复") } &&
                !directConv.busy
        }
        val convId = env.bridge.convIdOf(directConv)
        assertNotNull(convId)

        // 直连主机不要靠 Debian：换环境后它的对话登记和当前对话都留着
        hub.dropConversations()
        env.bridge.flush()
        assertSame(directConv, hub.current)
        assertEquals(convId, env.bridge.convIdOf(directConv))
        assertTrue(directConv.view.connected)

        // 桥照调用方给的判断撤登记：把这台算作要靠 Debian，它的对话登记就撤掉
        env.bridge.dropDebianConversations { it == env.host.id }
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
        val hub = env.hub
        hub.startNew()
        val first = hub.current
        first.send("先建会话")
        awaitMain(20_000L) { first.sessionId != null && !first.busy }
        val sid = first.sessionId!!
        val cwd = first.cwd

        hub.startNew()
        val fg = hub.current
        val unopened =
            Conversation(
                hub = hub,
                cwd = cwd,
                sessionId = sid,
                title = "未开后台",
                backend = env.host.id,
                harness = Harnesses.CLAUDE,
            )
        hub.park(unopened)
        assertEquals(null, env.bridge.convIdOf(unopened))

        // 未在中枢开过：leaveBackground 不调 bg.open_and_send，也不影响前台与后台列表
        env.bridge.leaveBackground(unopened)
        env.bridge.flush()
        assertEquals(emptyList<String>(), backgroundConvIds(env.client))
        assertSame(fg, hub.current)

        // 还没有 conv_id 时 sendBackground 先经 bg.open_and_send 打开并登记 conv_id
        var err1: String? = "pending"
        env.bridge.sendBackground(unopened, "后台第一句", null, null, null) { err1 = it }
        awaitMain(20_000L) {
            err1 != "pending" && !unopened.busy && env.bridge.convIdOf(unopened) != null
        }
        assertEquals(null, err1)
        val bgConvId = env.bridge.convIdOf(unopened)!!
        assertTrue(unopened.items.any { it is AnswerItem && it.text.contains("后台初次发送") })
        assertEquals(listOf(bgConvId), backgroundConvIds(env.client))

        // 已有 conv_id 时继续走统一的 chat.send，沿用同一个 conv_id
        val finishedBeforeSecond =
            env.alerts.events.count { it.kind == "finished" && it.conversation === unopened }
        var err2: String? = "pending"
        env.bridge.sendBackground(unopened, "后台第二句", null, null, null) { err2 = it }
        awaitMain(20_000L) {
            err2 != "pending" &&
                !unopened.busy &&
                env.alerts.events.count { it.kind == "finished" && it.conversation === unopened } >
                    finishedBeforeSecond
        }
        assertEquals(null, err2)
        assertEquals(bgConvId, env.bridge.convIdOf(unopened))

        env.bridge.leaveBackground(unopened)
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
        val hub = env.hub
        hub.startNew()
        val permConv = hub.current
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

        hub.startNew()
        env.bridge.leaveBackground(permConv)
        env.bridge.flush()
        assertEquals(null, env.bridge.convIdOf(permConv))
        assertEquals(listOf(origConvId), backgroundConvIds(env.client))

        val bgAnswer =
            Conversation(
                hub = hub,
                cwd = cwd,
                sessionId = sid,
                title = "待答后台",
                backend = env.host.id,
                harness = Harnesses.CLAUDE,
            )
        hub.park(bgAnswer)
        assertEquals(null, env.bridge.convIdOf(bgAnswer))
        env.bridge.answer(bgAnswer, req.requestId, PermissionReply.Allow)
        awaitMain(20_000L) {
            env.bridge.convIdOf(bgAnswer) == origConvId && bgAnswer.pending == null && bgAnswer.busy
        }

        env.bridge.leaveBackground(bgAnswer)
        env.bridge.flush()
        assertEquals(null, env.bridge.convIdOf(bgAnswer))
        assertEquals(listOf(origConvId), backgroundConvIds(env.client))

        val bgStop =
            Conversation(
                hub = hub,
                cwd = cwd,
                sessionId = sid,
                title = "待停后台",
                backend = env.host.id,
                harness = Harnesses.CLAUDE,
            )
        hub.park(bgStop)
        assertEquals(null, env.bridge.convIdOf(bgStop))
        env.bridge.interrupt(bgStop)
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
        val hub = env.hub
        hub.startNew()
        val conv = hub.current
        conv.send("一直跑")
        awaitMain(20_000L) {
            conv.busy && conv.sessionId != null && env.bridge.convIdOf(conv) != null
        }
        val sid = conv.sessionId!!

        hub.setConnected(env.host.id, false)
        env.bridge.flush()
        env.sessionBridge!!.flush(10_000L)
        assertEquals(null, env.bridge.convIdOf(conv))
        assertFalse(hub.hostWorking(env.host.id))
        assertEquals(emptyList<String>(), backgroundConvIds(env.client))

        hub.setConnected(env.host.id, true)
        env.sessionBridge.flush(10_000L)
        awaitMain(20_000L) { hub.current !== conv && hub.current.sessionId == sid }
        env.bridge.flush()
        val reopened = hub.current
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

    /**
     * Antigravity 对话的本对话全部放行：开关经中枢发出去，开着与否、模式清单照中枢推来的输入栏状态。 模式清单和文案、设置里已是全部放行时锁定，由 hub/mobile 与
     * helper/agybridge 的 Go 测试锁定；锁定字段的解码见 HubChatDecoderTest。
     */
    @Test
    fun agyAllowAllFollowsHubComposerState() {
        val env = buildTestEnv(emptyList())
        val hub = env.hub
        hub.startNew()
        val conv = hub.current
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
        val hub = env.hub
        hub.startNew()
        val first = hub.current
        first.send("先建会话")
        awaitMain(20_000L) { first.sessionId != null && !first.busy }
        val sid = first.sessionId!!
        val cwd = first.cwd

        hub.startNew()
        assertNotEquals(first, hub.current)

        hub.open(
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
        val reopened = hub.current
        reopened.send("重开后立即发送")
        awaitMain(20_000L) {
            reopened.items.any { it is AnswerItem && it.text.contains("重开后答复") } && !reopened.busy
        }
        assertEquals(sid, reopened.sessionId)
    }

    private fun buildScriptedBridgeEnv(scriptText: String): TestEnv {
        val home = File(tempDir, "script-home-${System.nanoTime()}").apply { mkdirs() }
        val script =
            File(tempDir, "scripted-bridge-hub-${System.nanoTime()}.sh").apply {
                writeText(scriptText.trimIndent() + "\n")
                setExecutable(true)
            }
        val host =
            RemoteHost(
                id = "r-conv0001",
                customName = "脚本主机",
                target = "zeta-test@127.0.0.1:22",
                home = home.path,
                defaultCwd = home.path,
                via = RemoteHost.Via.Direct,
                connected = true,
            )
        val alerts = RecordingAlerts()
        val phoneCalls = CopyOnWriteArrayList<String>()
        val fakePhone = FakePhoneSession(phoneCalls)
        val hub =
            ConversationHub(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridges = false,
                    turnEventsOverride = alerts,
                    phoneRegistryOverride = FixedPhoneRegistry(fakePhone),
                    focusCoordinator = FocusCoordinator(),
                )
                .also(hubs::add)
        hub.updateRemoteHosts(listOf(host))
        hub.selectBackend(host.id)
        val client =
            ZetaHubClient(
                    ownKey = { key },
                    keyStore = MemorySshKeyStore(),
                    initConfig = {
                        HubInitConfig(
                            dir = File(hubDir, "srun-${System.nanoTime()}").apply { mkdirs() }.path,
                            device = "Pixel-Script",
                            lang = "zh-Hans",
                            assetsDir = assetsDir.path,
                            timeZone = "UTC",
                            trackRunning = true,
                        )
                    },
                    program = { script },
                )
                .also(clients::add)
        val bridge = HubConversationBridge(hub, { client }).also(bridges::add)
        hub.selectBackend(host.id)
        hub.attachConversationBridge(bridge)
        return TestEnv(hub, client, bridge, host, alerts, phoneCalls, home, fakePhone)
    }

    @Test
    fun coalescedHigherSeqDeltaProtectsStateFromOlderEventsWhileFiringAlerts() {
        val env =
            buildScriptedBridgeEnv(
                """
                #!/bin/sh
                echo '{"type":"hello","protocol":1,"pid":'$$'}'
                while IFS= read -r line; do
                  id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                  case "${'$'}line" in
                    *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                    *'"call":"new"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"conv_id":"c1"}}'
                      echo '{"type":"changed","seq":2}' ;;
                    *'"call":"emit_race"'*)
                      echo '{"type":"changed","seq":5}'
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                    *'"call":"state.delta"'*'"since":0'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":1,"base_seq":0,"full":true,"cursor":"c1","state":{"seq":1,"foreground_conv_id":"","conversations":[]}}}' ;;
                    *'"call":"state.delta"'*)
                      since=$(printf '%s' "${'$'}line" | sed -n 's/.*"since":\([0-9]*\).*/\1/p')
                      if [ "${'$'}since" = "1" ]; then
                        echo '{"type":"reply","id":'${'$'}id',"result":{"seq":2,"base_seq":1,"cursor":"c2","foreground_conv_id":"c1","conversations":[{"conv_id":"c1","backend":"r-conv0001","connected":true,"busy":false,"key":"k1","items":[{"full":true,"at":0,"remove":0,"items":[]}]}]}}'
                      else
                        echo '{"type":"event","seq":3,"event":{"type":"turnFinished","conv_id":"c1","backend":"r-conv0001","outcome":"done"}}'
                        echo '{"type":"event","seq":4,"event":{"type":"pendingChanged","conv_id":"c1","backend":"r-conv0001","prompts":[{"request_id":"p-old","kind":"permission","tool_name":"OldTool"}]}}'
                        echo '{"type":"reply","id":'${'$'}id',"result":{"seq":5,"base_seq":2,"cursor":"c5","conversations":[{"conv_id":"c1","backend":"r-conv0001","connected":true,"busy":true,"key":"k1","prompts":[{"request_id":"p-new","kind":"permission","tool_name":"NewTool"}]}]}}'
                      fi ;;
                    *) [ -n "${'$'}id" ] && echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                  esac
                done
                """,
            )
        val hub = env.hub
        hub.startNew()
        val conv = hub.current
        awaitMain(10_000L) { conv.view.state.key == "k1" && env.bridge.convIdOf(conv) == "c1" }

        env.client.call("emit_race")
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
        val env =
            buildScriptedBridgeEnv(
                """
                #!/bin/sh
                echo '{"type":"hello","protocol":1,"pid":'$$'}'
                while IFS= read -r line; do
                  echo "${'$'}line" >> "${'$'}0.in"
                  id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                  case "${'$'}line" in
                    *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                    *'"call":"new"'*)
                      if [ ! -e "${'$'}0.openedA" ]; then
                        touch "${'$'}0.openedA"
                        echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"conv_id":"cA"}}'
                        echo '{"type":"changed","seq":2}'
                      else
                        echo '{"type":"changed","seq":3}'
                        echo '{"type":"event","seq":4,"event":{"type":"turnFinished","conv_id":"cA","backend":"r-conv0001","outcome":"done"}}'
                        echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"conv_id":"cB"}}'
                        echo '{"type":"changed","seq":5}'
                      fi ;;
                    *'"call":"state.delta"'*'"since":0'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":1,"base_seq":0,"full":true,"cursor":"c1","state":{"seq":1,"foreground_conv_id":"","conversations":[]}}}' ;;
                    *'"call":"state.delta"'*)
                      since=$(printf '%s' "${'$'}line" | sed -n 's/.*"since":\([0-9]*\).*/\1/p')
                      case "${'$'}since" in
                        1) echo '{"type":"reply","id":'${'$'}id',"result":{"seq":2,"base_seq":1,"cursor":"c2","foreground_conv_id":"cA","conversations":[{"conv_id":"cA","backend":"r-conv0001","connected":true,"busy":true,"title":"对话A","key":"kA","items":[{"full":true,"at":0,"remove":0,"items":[]}]}]}}' ;;
                        2) echo '{"type":"reply","id":'${'$'}id',"result":{"seq":3,"base_seq":2,"cursor":"c3","conversations":[{"conv_id":"cA","backend":"r-conv0001","connected":true,"busy":true,"title":"对话A","key":"kA","items":[{"full":false,"at":0,"remove":0,"items":[{"kind":"answer","id":"ans-a","text":"来自A"}]}]}]}}' ;;
                        *) echo '{"type":"reply","id":'${'$'}id',"result":{"seq":5,"base_seq":3,"cursor":"c5","foreground_conv_id":"cB","conversations":[{"conv_id":"cB","backend":"r-conv0001","connected":true,"busy":false,"title":"对话B","key":"kB","items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"ans-b","text":"来自B"}]}]}]}}' ;;
                      esac ;;
                    *) [ -n "${'$'}id" ] && echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                  esac
                done
                """,
            )
        val hub = env.hub
        hub.startNew()
        val convA = hub.current
        awaitMain(10_000L) { convA.busy && env.bridge.convIdOf(convA) == "cA" }

        hub.startNew()
        val convB = hub.current
        assertNotEquals(convA, convB)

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
        val callsFile = File(tempDir, "cold-start-calls-${System.nanoTime()}.log")
        val env =
            buildScriptedBridgeEnv(
                """
                #!/bin/sh
                echo '{"type":"hello","protocol":1,"pid":'$$'}'
                new_count=0
                while IFS= read -r line; do
                  id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                  case "${'$'}line" in
                    *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                    *'"call":"new"'*)
                      new_count=${'$'}((new_count + 1))
                      echo "new:${'$'}new_count" >> "${callsFile.path}"
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"conv_id":"c-cold-'${'$'}new_count'"}}'
                      echo '{"type":"changed","seq":2}' ;;
                    *'"call":"chat.prepare"'*)
                      echo "chat.prepare" >> "${callsFile.path}"
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                    *'"call":"composer.model"'*)
                      echo "composer.model" >> "${callsFile.path}"
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                    *'"call":"chat.send"'*)
                      echo "chat.send" >> "${callsFile.path}"
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                    *'"call":"state.delta"'*'"since":0'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":1,"base_seq":0,"full":true,"cursor":"c1","state":{"seq":1,"foreground_conv_id":"","conversations":[]}}}' ;;
                    *'"call":"state.delta"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":2,"base_seq":1,"cursor":"c2","foreground_conv_id":"c-cold-1","conversations":[{"conv_id":"c-cold-1","backend":"r-conv0001","connected":true,"busy":false,"key":"k-cold","items":[{"full":true,"at":0,"remove":0,"items":[]}]}]}}' ;;
                    *) [ -n "${'$'}id" ] && echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                  esac
                done
                """,
            )
        val conv = env.hub.current
        assertEquals(null, env.bridge.convIdOf(conv))

        conv.prepare()
        conv.chooseModel("opus")
        conv.send("hello")
        env.bridge.flush()
        awaitMain(10_000L) { conv.view.state.key == "k-cold" }

        assertEquals("c-cold-1", env.bridge.convIdOf(conv))
        assertEquals(
            listOf("new:1", "chat.prepare", "composer.model", "chat.send"),
            callsFile.readLines(),
        )
    }

    private fun parkedConversation(env: TestEnv): Conversation =
        Conversation(
                hub = env.hub,
                cwd = env.host.defaultCwd,
                sessionId = null,
                title = "",
                backend = env.host.id,
                harness = Harnesses.CLAUDE,
            )
            .also(env.hub::park)

    private fun startInBackground(env: TestEnv, conv: Conversation, text: String) {
        var done = false
        var err: String? = null
        env.bridge.openBackgroundAndSend(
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
        env.bridge.sendBackground(conv, text, null, null, null) {
            err = it
            done = true
        }
        awaitMain(20_000L) { done }
        assertEquals(null, err)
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
        val env =
            buildScriptedBridgeEnv(
                """
                #!/bin/sh
                echo '{"type":"hello","protocol":1,"pid":'$$'}'
                while IFS= read -r line; do
                  id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                  case "${'$'}line" in
                    *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                    *'"call":"emit_open_running"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                      echo '{"type":"changed","seq":2}' ;;
                    *'"call":"emit_removed"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                      echo '{"type":"changed","seq":3}' ;;
                    *'"call":"state.delta"'*'"since":0'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":1,"base_seq":0,"full":true,"cursor":"c1","state":{"seq":1,"foreground_conv_id":"","conversations":[]}}}' ;;
                    *'"call":"state.delta"'*)
                      since=$(printf '%s' "${'$'}line" | sed -n 's/.*"since":\([0-9]*\).*/\1/p')
                      if [ "${'$'}since" = "1" ]; then
                        echo '{"type":"reply","id":'${'$'}id',"result":{"seq":2,"base_seq":1,"cursor":"c2","conversations":[{"conv_id":"c-auto","backend":"r-conv0001","session":"s-auto","title":"后台接回","cwd":"/w","harness":"claude","connected":true,"busy":true,"prompts":[],"tasks":[],"todos":[],"artifacts":[],"swarm":null,"composer":null,"commands":[],"raw_usage":null,"raw_queued":[],"items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"a-auto","text":"进行中"}]}]}]}}'
                      else
                        echo '{"type":"reply","id":'${'$'}id',"result":{"seq":3,"base_seq":2,"cursor":"c3","removed_conv_ids":["c-auto"]}}'
                      fi ;;
                    *) [ -n "${'$'}id" ] && echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                  esac
                done
                """,
            )
        env.bridge.bindClient(env.client)
        env.client.start()
        env.client.ensureInitialSnapshot()
        env.client.call("emit_open_running")
        awaitMain(10_000L) { env.hub.parkedConversations.any { it.sessionId == "s-auto" } }

        val lazyConv = env.hub.parkedConversations.single { it.sessionId == "s-auto" }
        assertEquals("c-auto", env.bridge.convIdOf(lazyConv))
        assertTrue(lazyConv.busy)
        assertEquals("进行中", (lazyConv.items.single() as AnswerItem).text)

        env.client.call("emit_removed")
        awaitMain(10_000L) {
            env.bridge.convIdOf(lazyConv) == null &&
                !lazyConv.busy &&
                lazyConv !in env.hub.parkedConversations
        }
    }

    @Test
    fun watchLiveDrivesAwayWatchingRpcWithRefCount() {
        val awayLog = File(tempDir, "away-watch-${System.nanoTime()}.log")
        val env =
            buildScriptedBridgeEnv(
                """
                #!/bin/sh
                echo '{"type":"hello","protocol":1,"pid":'$$'}'
                while IFS= read -r line; do
                  id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                  case "${'$'}line" in
                    *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                    *'"call":"state.delta"'*'"since":0'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":1,"base_seq":0,"full":true,"cursor":"c1","state":{"seq":1,"foreground_conv_id":"","conversations":[]}}}' ;;
                    *'"call":"away"'*)
                      echo "${'$'}line" >> "${awayLog.path}"
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                    *) [ -n "${'$'}id" ] && echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                  esac
                done
                """,
            )
        val conv1 = parkedConversation(env)
        val conv2 = parkedConversation(env)

        conv1.watchLive(true)
        conv2.watchLive(true)
        env.bridge.flush()
        assertTrue(env.bridge.isWatchingLive)
        assertEquals(1, awayLog.readLines().size)
        assertTrue(awayLog.readLines()[0].contains("\"watching\":true"))

        // 只剩一个观察者时不取消 watching
        conv1.watchLive(false)
        env.bridge.flush()
        assertTrue(env.bridge.isWatchingLive)
        assertEquals(1, awayLog.readLines().size)

        // 最后一个观察者退出时才发 watching=false
        conv2.watchLive(false)
        env.bridge.flush()
        assertFalse(env.bridge.isWatchingLive)
        assertEquals(2, awayLog.readLines().size)
        assertTrue(awayLog.readLines()[1].contains("\"watching\":false"))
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
        val hub = env.hub
        hub.startNew()
        val current = hub.current
        current.send("等着")
        awaitMain(20_000L) { current.items.any { it is AnswerItem && it.text.contains("开始等") } }

        val other =
            Conversation(
                hub = hub,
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
        hub.park(other)
        awaitMain(20_000L) {
            other.items.any { it is AnswerItem && it.text.contains("助手回答") } && !other.busy
        }
        assertSame(current, hub.current)

        // 接着问（Conversation.send）同样不换走聊天窗
        other.send("再问")
        awaitMain(20_000L) {
            other.items.any { it is AnswerItem && it.text.contains("助手再答") } && !other.busy
        }
        assertSame(current, hub.current)
        // 实时内容是推来的整份条目：两轮的问题都在
        assertEquals(2, other.items.count { it is UserItem })

        // 聊天页上的对话还拿着聊天窗：停止落在它自己身上
        current.interrupt()
        awaitMain(20_000L) {
            env.alerts.events.any { it.kind == "finished" && it.conversation === current }
        }
        assertTrue(env.alerts.events.last { it.conversation === current }.stopped)
    }

    @Test
    fun reusingAlreadyProjectedIdleConvIdTriggersResyncToFillHistoryAndFields() {
        val fullCountFile = File(tempDir, "reuse-full-${System.nanoTime()}.log")
        val env =
            buildScriptedBridgeEnv(
                """
                #!/bin/sh
                echo '{"type":"hello","protocol":1,"pid":'$$'}'
                opened=0
                while IFS= read -r line; do
                  id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                  case "${'$'}line" in
                    *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                    *'"call":"open"'*)
                      opened=1
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"conv_id":"c-idle"}}'
                      echo '{"type":"changed","seq":2}' ;;
                    *'"call":"state.delta"'*'"since":0'*)
                      echo "full" >> "${fullCountFile.path}"
                      if [ "${'$'}opened" = "0" ]; then
                        echo '{"type":"reply","id":'${'$'}id',"result":{"seq":1,"base_seq":0,"full":true,"cursor":"c1","state":{"seq":1,"foreground_conv_id":"","conversations":[{"conv_id":"c-idle","backend":"r-conv0001","session":"s-idle","title":"空闲后台","cwd":"/w","harness":"claude","connected":true,"busy":false,"prompts":[],"tasks":[],"todos":[],"artifacts":[],"swarm":null,"composer":null,"commands":[{"name":"review","description":"审查"}],"raw_usage":null,"raw_queued":[],"items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"a-old","text":"历史回复"}]}]}]}}}'
                      else
                        echo '{"type":"reply","id":'${'$'}id',"result":{"seq":2,"base_seq":0,"full":true,"cursor":"c2","state":{"seq":2,"foreground_conv_id":"c-idle","conversations":[{"conv_id":"c-idle","backend":"r-conv0001","session":"s-idle","title":"空闲后台","cwd":"/w","harness":"claude","connected":true,"busy":false,"prompts":[],"tasks":[],"todos":[],"artifacts":[],"swarm":null,"composer":null,"commands":[{"name":"review","description":"审查"}],"raw_usage":null,"raw_queued":[],"items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"a-old","text":"历史回复"}]}]}]}}}'
                      fi ;;
                    *'"call":"state.delta"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":2,"base_seq":1,"cursor":"c2","foreground_conv_id":"c-idle","conversations":[{"conv_id":"c-idle","backend":"r-conv0001","session":"s-idle","title":"空闲后台","cwd":"/w","harness":"claude","connected":true,"busy":false,"items":[]}]}}' ;;
                    *) [ -n "${'$'}id" ] && echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                  esac
                done
                """,
            )
        env.bridge.bindClient(env.client)
        env.client.start()
        env.client.ensureInitialSnapshot()
        // 首份全量里的 c-idle 因空闲未被懒创建，但已在服务端游标中
        awaitMain(10_000L) { fullCountFile.exists() && fullCountFile.readLines().size == 1 }
        assertTrue(env.hub.parkedConversations.none { it.sessionId == "s-idle" })

        val opened = env.hub.current
        env.bridge.openSession(opened, "r-conv0001", "s-idle", null, "/w", "空闲后台", Harnesses.CLAUDE)
        env.bridge.flush()

        awaitMain(10_000L) {
            opened.items.any { it is AnswerItem && it.text == "历史回复" } &&
                opened.view.state.commands.any { it.name == "review" }
        }
        assertTrue(fullCountFile.readLines().size >= 2)
    }

    @Test
    fun incrementalLazyCreateWithoutFullHistoryTriggersResync() {
        val fullCountFile = File(tempDir, "lazy-resync-${System.nanoTime()}.log")
        val env =
            buildScriptedBridgeEnv(
                """
                #!/bin/sh
                echo '{"type":"hello","protocol":1,"pid":'$$'}'
                woke=0
                while IFS= read -r line; do
                  id=$(printf '%s' "${'$'}line" | sed -n 's/^{"method":"[a-z_]*","id":\([0-9]*\).*/\1/p')
                  case "${'$'}line" in
                    *'"method":"init"'*) echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                    *'"call":"wake_bg"'*)
                      woke=1
                      echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                      echo '{"type":"changed","seq":2}' ;;
                    *'"call":"state.delta"'*'"since":0'*)
                      echo "full" >> "${fullCountFile.path}"
                      if [ "${'$'}woke" = "0" ]; then
                        echo '{"type":"reply","id":'${'$'}id',"result":{"seq":1,"base_seq":0,"full":true,"cursor":"c1","state":{"seq":1,"foreground_conv_id":"","conversations":[{"conv_id":"c-bg-idle","backend":"r-conv0001","session":"s-bg-idle","title":"后台旧对话","cwd":"/w","harness":"claude","connected":true,"busy":false,"prompts":[],"tasks":[],"todos":[],"artifacts":[],"swarm":null,"composer":null,"commands":[{"name":"compact","description":"压缩"}],"raw_usage":null,"raw_queued":[],"items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"a-prev","text":"先前历史"}]}]}]}}}'
                      else
                        echo '{"type":"reply","id":'${'$'}id',"result":{"seq":2,"base_seq":0,"full":true,"cursor":"c2","state":{"seq":2,"foreground_conv_id":"","conversations":[{"conv_id":"c-bg-idle","backend":"r-conv0001","session":"s-bg-idle","title":"后台旧对话","cwd":"/w","harness":"claude","connected":true,"busy":true,"prompts":[],"tasks":[],"todos":[],"artifacts":[],"swarm":null,"composer":null,"commands":[{"name":"compact","description":"压缩"}],"raw_usage":null,"raw_queued":[],"items":[{"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"a-prev","text":"先前历史"}]}]}]}}}'
                      fi ;;
                    *'"call":"state.delta"'*)
                      echo '{"type":"reply","id":'${'$'}id',"result":{"seq":2,"base_seq":1,"cursor":"c2","conversations":[{"conv_id":"c-bg-idle","backend":"r-conv0001","session":"s-bg-idle","title":"后台旧对话","cwd":"/w","harness":"claude","connected":true,"busy":true,"items":[]}]}}' ;;
                    *) [ -n "${'$'}id" ] && echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                  esac
                done
                """,
            )
        env.bridge.bindClient(env.client)
        env.client.start()
        env.client.ensureInitialSnapshot()
        awaitMain(10_000L) { fullCountFile.exists() && fullCountFile.readLines().size == 1 }
        assertTrue(env.hub.parkedConversations.none { it.sessionId == "s-bg-idle" })

        // 增量里 c-bg-idle 从空闲变忙（无 Full 条目且大字段省略）：懒创建后必须触发整份重同步补齐先前历史与命令
        env.client.call("wake_bg")
        awaitMain(10_000L) {
            val conv = env.hub.parkedConversations.firstOrNull { it.sessionId == "s-bg-idle" }
            conv != null &&
                conv.busy &&
                conv.items.any { it is AnswerItem && it.text == "先前历史" } &&
                conv.view.state.commands.any { it.name == "compact" }
        }
        assertTrue(fullCountFile.readLines().size >= 2)
    }
}
