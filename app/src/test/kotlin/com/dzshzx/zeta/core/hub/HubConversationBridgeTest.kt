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
import com.dzshzx.zeta.core.TestHelper
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.TurnEvents
import com.dzshzx.zeta.core.Unattended
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.removeTestDir
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import com.dzshzx.zeta.phone.PhoneToolCatalog
import com.dzshzx.zeta.phone.PhoneTools
import java.io.File
import java.nio.file.Files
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
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 端到端验证 [HubConversationBridge] 与真实 `zeta-hub`（`zetaHubHost`）+ 真实 `zeta-helper` + 真实 SSH 服务 + 假
 * Claude（`tools/fake-claude`）：
 * - 开对话发一轮并收到回答、`turnEnding` 早于 `turnFinished` 且都在、Kotlin 侧不另开 `HelperServe` 连接
 * - 等确认请求的回答（`pendingChanged` + `reply`）与打断（`interrupt`）
 * - 手机工具一次调用往返（`conv.mcp` -> `PhoneSession.handle` -> `conv.mcp_reply`）及卡片标题优先走
 *   `PhoneToolCatalog.title`
 * - 后台 `bg.open_and_send` 不切走界面当前对话
 * - `kill -9` 子进程后自动恢复且对话状态一致、不重复发提醒
 * - 换本机 Debian 环境保留直连对话
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubConversationBridgeTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private lateinit var tempDir: File
    private lateinit var hubDir: File
    private lateinit var assetsDir: File
    private lateinit var key: SshKey

    private val clients = mutableListOf<ZetaHubClient>()
    private val bridges = mutableListOf<HubConversationBridge>()
    private val servers = mutableListOf<TestSshServer>()
    private val platforms = mutableListOf<AndroidHubPlatform>()

    @Before
    fun setUp() {
        tempDir = Files.createTempDirectory("zeta-hub-conv-bridge").toFile()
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
        removeTestDir(tempDir)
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
    ) {
        /** 放下剧本里 `{"wait":"<name>"}` 等的标记（`vd fake --mark` 在设备上放的同一个文件）。 */
        fun mark(name: String) {
            File(home, "marks").apply { mkdirs() }.resolve(name).writeText("")
        }

        /** kill -9 子进程，等自动恢复、桥排着的恢复做完。 */
        fun killAndRecover() {
            val recovered = CountDownLatch(1)
            val observer =
                object : ZetaHubClient.ChildObserver {
                    override fun onRecovered(pid: Long, restartCount: Int, snapshot: JsonObject) {
                        recovered.countDown()
                    }
                }
            client.addObserver(observer)
            val pid = checkNotNull(client.currentPid())
            assertEquals(0, ProcessBuilder("kill", "-9", pid.toString()).start().waitFor())
            assertTrue("kill -9 后应自动恢复", recovered.await(15, TimeUnit.SECONDS))
            client.removeObserver(observer)
            bridge.flush()
        }

        /** 中枢后台列表（bg.list）里会话号是 [sessionId] 的有几个。 */
        fun backgroundCopies(sessionId: String): Int =
            (client.call("bg.list") as JsonArray).count {
                (it.jsonObject["session_id"] as? JsonPrimitive)?.content == sessionId
            }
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

    private fun probeHostKey(target: String): String =
        probeHubHostKey(key, assetsDir, tempDir, target, clients::add)

    private fun buildTestEnv(
        scenarioLines: List<String>,
        extraHosts: List<RemoteHost> = emptyList(),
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
                    autoRestart = true,
                    program = ::hubBinary,
                )
                .also(clients::add)

        val bridge = HubConversationBridge(hub) { client }.also(bridges::add)
        hub.attachConversationBridge(bridge)
        hub.selectBackend(host.id)
        return TestEnv(hub, client, bridge, host, alerts, phoneCalls, home, fakePhone)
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
    fun phoneToolRoundTripAndBackgroundSendAndKill9Recovery() {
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

        // 3. kill -9 子进程后自动恢复，对话状态一致且不重复发 turnFinished 提醒
        val finishedCountBeforeKill = env.alerts.events.count { it.kind == "finished" }
        val sessionBeforeKill = conv.sessionId
        assertNotNull(sessionBeforeKill)
        val pidBefore = checkNotNull(env.client.currentPid())
        val recoveredLatch = CountDownLatch(1)
        env.client.addObserver(
            object : ZetaHubClient.ChildObserver {
                override fun onRecovered(pid: Long, restartCount: Int, snapshot: JsonObject) {
                    recoveredLatch.countDown()
                }
            },
        )
        assertEquals(0, ProcessBuilder("kill", "-9", pidBefore.toString()).start().waitFor())
        assertTrue("kill -9 后应自动恢复", recoveredLatch.await(15, TimeUnit.SECONDS))
        val pidAfter = checkNotNull(env.client.currentPid())
        assertNotEquals(pidBefore, pidAfter)
        env.bridge.flush()
        awaitMain(15_000L) { conv.view.connected && conv.sessionId == sessionBeforeKill }
        assertEquals(
            "恢复后不应重复触发 turnFinished 提醒",
            finishedCountBeforeKill,
            env.alerts.events.count { it.kind == "finished" },
        )
    }

    /**
     * 子进程重启后的三种情形：在后台等确认的对话、还没有会话号的新对话、拿重启前的编号回答确认。 新进程里旧编号作废：后台对话的确认按会话号接回再答，新对话按核心 key 接回、接着能发消息。
     */
    @Test
    fun restartKeepsBackgroundPromptAndUnnamedNewConversationUsable() {
        val env =
            buildTestEnv(
                listOf(
                    """{"steps":[{"tool":"Bash","input":{"command":"echo hi"},"result":"hi","ask":true},{"text":"已执行完毕","chunk":6,"delay":10}]}""",
                    """{"steps":[{"text":"重启后接着用","chunk":6,"delay":10}]}""",
                ),
            )
        val hub = env.hub

        // 1. 对话 A 停在等确认上，然后开新对话 B，A 留在后台
        hub.startNew()
        val convA = hub.current
        convA.send("请执行命令")
        awaitMain(20_000L) { convA.pending is PermissionRequest && convA.sessionId != null }
        val req = convA.pending as PermissionRequest
        hub.startNew()
        val convB = hub.current
        assertNotSame(convA, convB)
        env.bridge.flush()
        awaitMain(15_000L) { convB.view.state.key.isNotEmpty() && convB.sessionId == null }

        // 2. 杀掉子进程，等自动恢复
        val recovered = CountDownLatch(1)
        env.client.addObserver(
            object : ZetaHubClient.ChildObserver {
                override fun onRecovered(pid: Long, restartCount: Int, snapshot: JsonObject) {
                    recovered.countDown()
                }
            },
        )
        val pid = checkNotNull(env.client.currentPid())
        assertEquals(0, ProcessBuilder("kill", "-9", pid.toString()).start().waitFor())
        assertTrue("kill -9 后应自动恢复", recovered.await(15, TimeUnit.SECONDS))
        env.bridge.flush()

        // 3. 回答 A 重启前弹出的确认：答到 A 上，A 接着跑完这一轮
        val finishedBefore = env.alerts.events.count { it.kind == "finished" }
        convA.reply(req, PermissionReply.Allow)
        awaitMain(20_000L) {
            env.alerts.events.drop(finishedBefore).any {
                it.kind == "finished" && it.conversation === convA
            }
        }
        assertSame("回答后台对话不得切走当前对话", convB, hub.current)

        // 4. 新对话 B 接着能用：发消息有回答
        convB.send("你好")
        awaitMain(20_000L) {
            convB.items.any { it is AnswerItem && it.text.contains("重启后接着用") } && !convB.busy
        }
        assertSame(convB, hub.current)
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
        assertTrue("依赖 Debian 的对话应被收掉替换", hub.current !== viaDebian)
    }

    private fun finishedOn(env: TestEnv, conv: Conversation): Int =
        env.alerts.events.count { it.kind == "finished" && it.conversation === conv }

    /** 恢复时中枢交来的快照格式不对：只记日志、请中枢整份重发，后面接回界面对话的步骤照做。 */
    @Test
    fun malformedRecoverySnapshotStillReopensCurrentConversation() {
        val env = buildTestEnv(listOf("""{"steps":[{"text":"第一轮","chunk":6,"delay":10}]}"""))
        val hub = env.hub
        hub.startNew()
        val conv = hub.current
        conv.send("你好")
        awaitMain(20_000L) { finishedOn(env, conv) == 1 && conv.sessionId != null }
        assertNotNull(env.bridge.convIdOf(conv))

        // ZetaHubClient 调观察者时吞掉异常：这里同样吞掉，看恢复做没做
        val bad = buildJsonObject {
            put("seq", 1)
            put("chat", "不是对象")
        }
        runCatching { env.bridge.childObserver.onRecovered(0L, 1, bad) }
        env.bridge.flush()
        awaitMain(20_000L) { env.bridge.convIdOf(conv) != null }
        assertSame(conv, hub.current)
    }

    /** 手机工具调用往返途中子进程重启：重启后回送的应答仍要交到 Claude Code，这一轮接着跑完，核心不重发这次调用。 */
    @Test
    fun phoneToolReplyInFlightAcrossRestartReachesClaude() {
        val env =
            buildTestEnv(
                listOf(
                    """{"steps":[{"phone":"open_app","input":{"app":"设置"},"ask":false},{"text":"手机操作完成","chunk":6,"delay":10}]}""",
                ),
            )
        val gate = CountDownLatch(1)
        env.phone.gate = gate
        val hub = env.hub
        hub.startNew()
        val conv = hub.current
        conv.send("帮我打开设置")
        assertTrue("应收到 tools/call", env.phone.toolCalled.await(20, TimeUnit.SECONDS))
        // 界面已照到中枢推来的这个对话（有了核心的 key）；第一轮里核心报会话号的推送可能还没到
        awaitMain(20_000L) { conv.view.state.key.isNotEmpty() }

        env.killAndRecover()
        gate.countDown() // 这时才答：应答带的是重启前的编号
        awaitMain(20_000L) {
            finishedOn(env, conv) == 1 &&
                conv.items.any { it is AnswerItem && it.text.contains("手机操作完成") }
        }
        assertEquals("核心不重发这次调用", 1, env.phoneCalls.count { it == "tool:open_app" })
    }

    /** 重启后中枢按核心推来的忙闲在后台接回进行中的会话，界面对话也被重开：同一个核心对话只能开一份。 */
    @Test
    fun restartDoesNotOpenBusyCurrentConversationTwice() {
        val env =
            buildTestEnv(
                listOf(
                    """{"steps":[{"text":"开始了。"},{"wait":"go","ms":60000},{"text":"接着答完","chunk":6,"delay":10}]}""",
                ),
            )
        val hub = env.hub
        hub.startNew()
        val conv = hub.current
        conv.send("开始")
        awaitMain(20_000L) { conv.busy && conv.sessionId != null }
        val sid = checkNotNull(conv.sessionId)

        env.killAndRecover()
        awaitMain(20_000L) { env.bridge.convIdOf(conv) != null }
        env.mark("go")
        awaitMain(20_000L) { finishedOn(env, conv) >= 1 && !conv.busy }
        env.bridge.flush()
        assertEquals("同一个会话不该另在后台开一份", 0, env.backgroundCopies(sid))
        assertEquals("答完的提醒只该来一次", 1, finishedOn(env, conv))
    }

    /** 重启后还没重新对上编号的后台对话：离开它时中枢那份也要关掉（bg.leave 按会话号找）。 */
    @Test
    fun leavingBackgroundConversationAfterRestartClosesHubCopy() {
        val env =
            buildTestEnv(
                listOf(
                    """{"steps":[{"text":"开始了。"},{"wait":"go","ms":60000},{"text":"完","chunk":6,"delay":10}]}""",
                ),
            )
        val hub = env.hub
        hub.startNew()
        val convA = hub.current
        convA.send("开始")
        awaitMain(20_000L) { convA.busy && convA.sessionId != null }
        val sid = checkNotNull(convA.sessionId)
        hub.startNew()
        assertNotSame(convA, hub.current)
        env.bridge.flush()

        env.killAndRecover()
        // 新进程按核心推来的忙闲把 A 接回后台；A 这时还没有事件来，桥里没有它的编号
        awaitMain(20_000L) { env.backgroundCopies(sid) == 1 }
        assertEquals(null, env.bridge.convIdOf(convA))

        env.bridge.leaveBackground(convA)
        env.bridge.flush()
        awaitMain(20_000L) { env.backgroundCopies(sid) == 0 }
        env.mark("go")
    }

    /** 重启后中枢已按忙闲在后台接回进行中的对话 A，用户再点开 A：中枢把后台那份换到聊天窗格，不另开一份。 */
    @Test
    fun reopeningRecoveredBackgroundConversationDoesNotOpenSecondCopy() {
        val env =
            buildTestEnv(
                listOf(
                    """{"steps":[{"text":"开始了。"},{"wait":"go","ms":60000},{"text":"接着答完","chunk":6,"delay":10}]}""",
                ),
            )
        val hub = env.hub
        hub.startNew()
        val convA = hub.current
        convA.send("开始")
        awaitMain(20_000L) { convA.busy && convA.sessionId != null }
        val sid = checkNotNull(convA.sessionId)
        hub.startNew()
        env.bridge.flush()

        env.killAndRecover()
        awaitMain(20_000L) { env.backgroundCopies(sid) == 1 }
        hub.openConversation(sid)
        assertSame(convA, hub.current)
        env.bridge.flush()
        awaitMain(20_000L) { env.bridge.convIdOf(convA) != null }
        env.mark("go")
        awaitMain(20_000L) {
            convA.items.any { it is AnswerItem && it.text.contains("接着答完") } && !convA.busy
        }
        env.bridge.flush()
        assertEquals("点开后台对话不该再在后台留一份", 0, env.backgroundCopies(sid))
        assertEquals("答完的提醒只该来一次", 1, finishedOn(env, convA))
    }

    /** 发出第一条就切走、这边还不知道会话号的后台对话：子进程重启后打断它，中枢按核心 key 找到接回的那一份。 */
    @Test
    fun interruptingUnnamedBackgroundConversationAfterRestartReachesIt() {
        val env =
            buildTestEnv(
                listOf(
                    """{"steps":[{"text":"开始了。"},{"wait":"go","ms":60000},{"text":"不该走到这里"}]}""",
                ),
            )
        val hub = env.hub
        hub.startNew()
        val convA = hub.current
        awaitMain(20_000L) { convA.view.state.key.isNotEmpty() }
        convA.send("开始")
        hub.startNew() // 同一刻切走：A 的会话号还没报到界面这边
        env.bridge.flush()
        assertEquals("前提：这边还不知道 A 的会话号", null, convA.sessionId)

        env.killAndRecover()
        // 新进程按核心推来的忙闲把 A 接回后台
        awaitMain(20_000L) { (env.client.call("bg.list") as JsonArray).size == 1 }
        val finishedBefore = finishedOn(env, convA)
        convA.interrupt()
        awaitMain(20_000L) {
            env.alerts.events.any {
                it.kind == "finished" && it.conversation === convA && it.stopped
            } && finishedOn(env, convA) > finishedBefore
        }
    }
}
