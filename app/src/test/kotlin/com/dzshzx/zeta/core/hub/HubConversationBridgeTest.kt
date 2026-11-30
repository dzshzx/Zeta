package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.AndroidHubPlatform
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.HubPlatform
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.PhoneSession
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.TestHelper
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.TurnEvents
import com.dzshzx.zeta.core.Unattended
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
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
 * - 手机工具一次调用往返（`conv.mcp` -> `PhoneSession.handle` -> `conv.mcp_reply`）及卡片标题优先走
 *   `PhoneToolCatalog.title`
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
    private val servers = mutableListOf<TestSshServer>()
    private val platforms = mutableListOf<AndroidHubPlatform>()

    @Before
    fun setUp() {
        hubDir = File(tempDir, "hub").apply { mkdirs() }
        assetsDir = fakeHubAssets(tempDir, "conv-bridge-test")
        key = SshKey.generate("zeta-conv-bridge-test")
    }

    @After
    fun tearDown() {
        bridges.forEach { runCatching { it.close() } }
        bridges.clear()
        platforms.forEach { runCatching { it.shutdownHub() } }
        platforms.clear()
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
        override val mcpConfig: String = PhoneTools.MCP_CONFIG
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

    private class TestEnv(
        val hub: ConversationHub,
        val client: ZetaHubClient,
        val bridge: HubConversationBridge,
        val host: RemoteHost,
        val alerts: RecordingAlerts,
        val phoneCalls: CopyOnWriteArrayList<String>,
        val home: File,
        val phone: FakePhoneSession,
        val sync: HubSettingsSync? = null,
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
        extraHosts: List<RemoteHost> = emptyList(),
        wireSettingsSync: Boolean = false,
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
        val allHosts = listOf(host) + extraHosts
        val runDir = File(hubDir, "run-${System.nanoTime()}").apply { mkdirs() }
        HubJsonStore.writeAtomic(
            HubJsonStore.fileIn(runDir),
            mapOf(
                "remoteHosts" to HubJsonEntry.string(RemoteHosts.encode(allHosts)),
                "backend" to HubJsonEntry.string(host.id),
                "paneAll" to HubJsonEntry.bool(false),
            ),
        )

        val alerts = RecordingAlerts()
        val phoneCalls = CopyOnWriteArrayList<String>()
        val fakePhone = FakePhoneSession(phoneCalls)
        val basePlatform =
            AndroidHubPlatform(
                    app = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    hubProgram = { File(tempDir, "missing-hub-bin") },
                )
                .also(platforms::add)
        val wrappedPlatform =
            object : HubPlatform by basePlatform {
                override val alerts: TurnEvents = alerts

                override fun phoneFor(key: String, backend: String): PhoneSession = fakePhone

                override fun attachConversation(conversation: Conversation): Any? = null

                override fun activityChanged() = Unit

                override fun rekeyPhone(phone: PhoneSession, from: String, to: String) = Unit

                override fun prunePhones(ids: Set<String>) = Unit

                override fun dropPhones(kept: Set<PhoneSession>) = Unit
            }

        val hub = ConversationHub(wrappedPlatform)
        hub.settings.remoteHosts = allHosts
        hub.settings.backend = host.id
        hub.settings.paneAll = false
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
                                    "zeta_host.sh" to
                                        File("../helper/host/zeta_host.sh").absoluteFile.path,
                                ),
                            timeZone = "UTC",
                            trackRunning = true,
                            phoneConfig = PhoneConfigSpec(phone = true, mcpConfig = mcpJson),
                        )
                    },
                    program = ::hubBinary,
                )
                .also(clients::add)

        val sync =
            if (wireSettingsSync) HubSettingsSync { client }.also(client::addObserver) else null
        if (sync != null) {
            hub.settings.observeHubSettings { keys -> sync.record(hub.settings, keys) }
        }
        val bridge =
            HubConversationBridge(hub, { client }) { sync?.flush(10_000L) }.also(bridges::add)
        hub.attachConversationBridge(bridge)
        hub.selectBackend(host.id)
        return TestEnv(hub, client, bridge, host, alerts, phoneCalls, home, fakePhone, sync)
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
        assertTrue(hub.conversationHubDriven)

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

        // 1. 手机工具一次调用往返，卡片标题优先走 PhoneToolCatalog.title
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
        val catalogTitle =
            PhoneToolCatalog.title("open_app", toolStep!!.input ?: JsonObject(emptyMap()))
        assertNotNull("PhoneToolCatalog.title 应能解析手机工具标题", catalogTitle)

        // 2. 后台 bg.open_and_send 不切走当前对话
        val currentBeforeBg = hub.current
        val bgConv =
            Conversation(
                hub = hub,
                cwd = env.host.defaultCwd,
                sessionId = null,
                title = "定时巡检",
                historyFile = null,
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
            val chat = HubChatDecoder.decodeDelta(delta).chat
            if (chat != null && chat.state.busy && chat.convId.isNotEmpty()) streaming.countDown()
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

    @Test
    fun droppingDebianEnvKeepsDirectConversationAliveInHub() {
        val debianHost =
            RemoteHost(
                id = "r-deb00001",
                customName = "经Debian主机",
                target = "ssh://user@127.0.0.1:2",
                home = "/home/u",
                defaultCwd = "/home/u",
                via = RemoteHost.Via.Debian,
                connected = true,
            )
        val env =
            buildTestEnv(
                listOf("""{"title":"直连对话","steps":[{"text":"直连回复","chunk":4,"delay":10}]}"""),
                extraHosts = listOf(debianHost),
            )
        val hub = env.hub
        hub.startNew()
        val directConv = hub.current
        directConv.send("测试直连")
        awaitMain(20_000L) {
            directConv.items.any { it is AnswerItem && it.text.contains("直连回复") } &&
                !directConv.busy
        }
        assertEquals(env.host.id, hub.current.backend)

        // 换本机 Debian 环境：直连主机上的对话保持原样，不被收掉
        hub.dropConversations()
        env.bridge.flush()
        assertSame("换 Debian 环境应保留直连主机对话", directConv, hub.current)
        assertTrue(directConv.view.connected)
        assertEquals(env.host.id, hub.backend)

        // 切到依赖 Debian 的远程主机再 dropConversations：该对话被收掉
        hub.selectBackend(debianHost.id)
        val viaDebian = hub.current
        assertEquals(debianHost.id, viaDebian.backend)
        hub.dropConversations()
        env.bridge.flush()
        assertEquals(null, env.bridge.convIdOf(viaDebian))
        assertTrue("依赖 Debian 的对话应被收掉替换", hub.current !== viaDebian)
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
                historyFile = null,
                backend = env.host.id,
                harness = Harnesses.CLAUDE,
            )
        hub.park(unopened)
        assertEquals(null, env.bridge.convIdOf(unopened))

        // 未在中枢开过：leaveBackground 不调 bg.open_and_send，也不影响前台与后台列表
        env.bridge.leaveBackground(unopened)
        env.bridge.flush()
        assertEquals(0, (env.client.call("bg.list", JsonObject(emptyMap())) as JsonArray).size)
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
        val bgList = env.client.call("bg.list", JsonObject(emptyMap())) as JsonArray
        assertEquals(1, bgList.size)
        assertEquals(
            bgConvId,
            (bgList.first().jsonObject["conv_id"] as? JsonPrimitive)?.content,
        )

        // 已有 conv_id 时继续走 bg.send，沿用同一个 conv_id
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
        assertEquals(0, (env.client.call("bg.list", JsonObject(emptyMap())) as JsonArray).size)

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
        awaitMain(20_000L) { permConv.pending is PermissionRequest && permConv.sessionId != null }
        val req = permConv.pending as PermissionRequest
        val sid = permConv.sessionId!!
        val cwd = permConv.cwd

        hub.startNew()
        env.bridge.leaveBackground(permConv)
        awaitMain(20_000L) {
            (env.client.call("bg.list", JsonObject(emptyMap())) as JsonArray).isEmpty()
        }

        val bgAnswer =
            Conversation(
                hub = hub,
                cwd = cwd,
                sessionId = sid,
                title = "待答后台",
                historyFile = null,
                backend = env.host.id,
                harness = Harnesses.CLAUDE,
            )
        hub.park(bgAnswer)
        assertEquals(null, env.bridge.convIdOf(bgAnswer))
        env.bridge.answer(bgAnswer, req.requestId, PermissionReply.Allow)
        awaitMain(20_000L) {
            env.bridge.convIdOf(bgAnswer) != null && bgAnswer.pending == null && bgAnswer.busy
        }

        env.bridge.leaveBackground(bgAnswer)
        awaitMain(20_000L) {
            (env.client.call("bg.list", JsonObject(emptyMap())) as JsonArray).isEmpty()
        }

        val bgStop =
            Conversation(
                hub = hub,
                cwd = cwd,
                sessionId = sid,
                title = "待停后台",
                historyFile = null,
                backend = env.host.id,
                harness = Harnesses.CLAUDE,
            )
        hub.park(bgStop)
        assertEquals(null, env.bridge.convIdOf(bgStop))
        env.bridge.interrupt(bgStop)
        awaitMain(20_000L) {
            env.bridge.convIdOf(bgStop) != null &&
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
                wireSettingsSync = true,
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
        env.sync!!.flush(10_000L)
        assertEquals(null, env.bridge.convIdOf(conv))
        assertFalse(hub.hostWorking(env.host.id))
        assertEquals(0, (env.client.call("bg.list", JsonObject(emptyMap())) as JsonArray).size)

        hub.setConnected(env.host.id, true)
        env.bridge.flush()
        val reopened = hub.current
        assertTrue(reopened !== conv)
        assertEquals(sid, reopened.sessionId)
        awaitMain(20_000L) {
            reopened.busy &&
                reopened.view.connected &&
                env.bridge.convIdOf(reopened)?.isNotEmpty() == true
        }
        assertEquals(0, (env.client.call("bg.list", JsonObject(emptyMap())) as JsonArray).size)

        reopened.interrupt()
        awaitMain(20_000L) { !reopened.busy }
    }

    /**
     * Antigravity 对话的本对话全部放行：开关只发 composer.set_allow_all，开着、锁定和模式清单都照中枢的输入栏状态（核心定）；设备设置里的默认
     * 工具放行已是全部放行时开着且关不掉。Claude Code 对话没有这个开关，模式是五种。
     */
    @Test
    fun agyAllowAllFollowsHubComposerState() {
        val env = buildTestEnv(emptyList())
        val hub = env.hub
        hub.startNew()
        val conv = hub.current
        awaitMain(20_000L) { conv.view.state.key.isNotEmpty() && conv.permissionModes.size == 5 }
        assertEquals(null, conv.allowAll)

        conv.setHarness(Harnesses.AGY)
        val agyModes = listOf("default", "acceptEdits", "plan", "auto")
        awaitMain(20_000L) {
            conv.harness == Harnesses.AGY && conv.permissionModes.map { it.first } == agyModes
        }
        assertEquals(AllowAll(on = false, locked = false), conv.allowAll)
        conv.setAllowAll(true)
        awaitMain(20_000L) { conv.allowAll == AllowAll(on = true, locked = false) }
        conv.setAllowAll(false)
        awaitMain(20_000L) { conv.allowAll == AllowAll(on = false, locked = false) }

        // 设置里已是全部放行：开着、锁定，关了也照样开着
        File(env.home, ".gemini/antigravity-cli")
            .apply { mkdirs() }
            .resolve("settings.json")
            .writeText("""{"toolPermission":"always-proceed"}""")
        conv.setAllowAll(false)
        awaitMain(20_000L) { conv.allowAll == AllowAll(on = true, locked = true) }
    }
}
