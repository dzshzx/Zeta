package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import java.io.File
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 验证 [HubBridge] 在发送前台打开请求和执行前台关闭前都会核对 [ConversationHub.current]，防止过期前台引用触发前台覆盖或误关后台对话。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubConversationBridgeForegroundGuardTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-conv-guard")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val tempDir: File
        get() = tempDirRule.file

    private lateinit var rpcLog: File
    private lateinit var hub: ConversationHub
    private lateinit var client: ZetaHubClient
    private lateinit var bridge: HubBridge

    @Before
    fun setUp() {
        val hubDir = File(tempDir, "hub").apply { mkdirs() }
        val assetsDir = fakeHubAssets(tempDir, "conv-guard")
        rpcLog = File(tempDir, "rpc.jsonl")
        val script = writeFakeHubScript(File(tempDir, "fake-hub.sh"), rpcLog)
        val key = SshKey.generate("zeta-conv-guard")
        hub =
            ConversationHub(
                context = app,
                keyFactory = { key },
                keyStore = MemorySshKeyStore(),
                attachHubBridges = false,
            )
        client =
            ZetaHubClient(
                ownKey = { key },
                keyStore = MemorySshKeyStore(),
                initConfig = {
                    HubInitConfig(
                        dir = hubDir.path,
                        device = "Pixel-Guard",
                        lang = "zh-Hans",
                        assetsDir = assetsDir.path,
                        timeZone = "UTC",
                        trackRunning = false,
                    )
                },
                program = { script },
            )
        bridge = HubBridge(hub = hub) { client }
        hub.attachConversationBridge(bridge)
    }

    @After
    fun tearDown() {
        runCatching { bridge.close() }
        runCatching { client.shutdown() }
        runCatching { hub.shutdownHub() }
    }

    @Test
    fun nonCurrentOpenSessionStartNewAndForkDoNotSendForegroundRpc() {
        val other =
            Conversation(
                hub = hub,
                cwd = "/workspace",
                sessionId = "s-other",
                title = "别的对话",
                backend = "local",
                harness = Harnesses.CLAUDE,
            )
        assertNotSame(hub.current, other)

        bridge.openSession(other, "local", "s-other", null, "/workspace", "别的对话", Harnesses.CLAUDE)
        bridge.startNew(other, "local", "/workspace", Harnesses.CLAUDE)
        val child =
            Conversation(
                hub = hub,
                cwd = "/workspace",
                sessionId = null,
                title = "",
                backend = "local",
                harness = Harnesses.CLAUDE,
            )
        bridge.fork(other, child, "turn-1")
        bridge.flush()

        val calls = recordedCallNames()
        assertTrue("非当前对话不应发出前台打开请求：$calls", calls.none { it in FOREGROUND_OPEN_CALLS })
        assertNull(bridge.convIdOf(other))
    }

    @Test
    fun queuedOpenIsDroppedWhenCurrentChangesBeforeOpenChatRuns() {
        val gate = java.util.concurrent.CountDownLatch(1)
        val entered = java.util.concurrent.CountDownLatch(1)
        val transport = InMemoryHubTransport()
        transport.onCall("sort") {
            entered.countDown()
            gate.await(5, java.util.concurrent.TimeUnit.SECONDS)
            InMemoryHubTransport.OK_REPLY
        }
        val gatedBridge = HubBridge(hub = hub) { transport }
        hub.attachConversationBridge(gatedBridge)
        hub.sessionList.attachHubBridge(gatedBridge)
        try {
            val first = hub.current
            // 先占住同一条有序控制写队列，确保随后的 openSession 排队在后
            gatedBridge.setSort(com.dzshzx.zeta.core.SessionSort.Manual)
            assertTrue("前置控制写应已进入执行", entered.await(5, java.util.concurrent.TimeUnit.SECONDS))

            gatedBridge.openSession(
                first,
                "local",
                "s-first",
                null,
                "/workspace",
                "旧对话",
                Harnesses.CLAUDE,
            )
            // 在 openSession 尚未轮到执行前切走当前对话
            hub.endCurrent()
            assertNotSame(first, hub.current)

            gate.countDown()
            gatedBridge.flush()

            val calls = transport.recordedCalls.map { it.method }
            assertTrue("当前对话切走后不应发出前台 open：$calls", "open" !in calls)
            assertNull(gatedBridge.convIdOf(first))
        } finally {
            gate.countDown()
            gatedBridge.close()
        }
    }

    @Test
    fun staleActiveTargetUsesBackgroundForModelAndModeAndSkipsCloseCurrent() {
        val first = hub.current
        bridge.openSession(first, "local", "s-first", null, "/workspace", "旧对话", Harnesses.CLAUDE)
        bridge.flush()
        val firstConvId = bridge.convIdOf(first)
        assertEquals("c-fg-1", firstConvId)

        // 让 first 处于活跃状态，再经 openConversation 切到未打开的 second：
        // first 留在后台、中枢前台仍记为 first，而 hub.current 已是 second。
        first.send("后台继续跑")
        bridge.flush()
        val second =
            Conversation(
                hub = hub,
                cwd = "/workspace",
                sessionId = null,
                title = "新对话",
                backend = "local",
                harness = Harnesses.CLAUDE,
            )
        hub.park(second)
        hub.openConversation(second.key)
        assertSame(second, hub.current)

        val before = recordedCalls().size
        bridge.setModel(first, "opus")
        bridge.setMode(first, "plan")
        bridge.closeCurrent()
        bridge.endCurrent()
        bridge.flush()

        val after = recordedCalls().drop(before)
        val names = after.map { it.call }
        assertTrue(
            "后台对话操作不应触发前台打开：$names",
            names.none { it in FOREGROUND_OPEN_CALLS },
        )
        assertTrue(
            "未打开的当前对话不应触发 close 或 chat.end：$names",
            "close" !in names && "chat.end" !in names,
        )
        assertEquals(
            "后台对话映射不应被 closeCurrent 清掉",
            firstConvId,
            bridge.convIdOf(first),
        )

        val modelCall = after.single { it.call == "composer.model" }
        val modeCall = after.single { it.call == "composer.mode" }
        assertEquals(firstConvId, modelCall.convId)
        assertEquals(firstConvId, modeCall.convId)
    }

    @Test
    fun closeCurrentAndEndCurrentCloseActiveCurrentConversation() {
        val conv = hub.current
        bridge.openSession(conv, "local", "s-cur", null, "/workspace", "当前对话", Harnesses.CLAUDE)
        bridge.flush()
        assertEquals("c-fg-1", bridge.convIdOf(conv))

        val beforeClose = recordedCalls().size
        bridge.closeCurrent()
        bridge.flush()
        assertNull(bridge.convIdOf(conv))
        assertEquals(listOf("close"), recordedCalls().drop(beforeClose).map { it.call })

        bridge.openSession(conv, "local", "s-cur", null, "/workspace", "当前对话", Harnesses.CLAUDE)
        bridge.flush()
        assertEquals("c-fg-2", bridge.convIdOf(conv))

        val beforeEnd = recordedCalls().size
        bridge.endCurrent()
        bridge.flush()
        assertNull(bridge.convIdOf(conv))
        assertEquals(listOf("chat.end", "close"), recordedCalls().drop(beforeEnd).map { it.call })
    }

    @Test
    fun slowSendDoesNotBlockUrgentInterruptAnswerOrOtherConvSend() {
        val sendGate = File(tempDir, "send-gate")
        val slowEntered = File(tempDir, "slow-entered")
        val otherSendDone = File(tempDir, "other-send-done")
        val urgentDone = File(tempDir, "urgent-done")
        val gatedLog = File(tempDir, "gated-rpc.jsonl")
        val gatedScript =
            File(tempDir, "gated-hub.sh").apply {
                writeText(
                    """
                    #!/bin/sh
                    echo '{"type":"hello","protocol":1,"pid":'$$'}'
                    fg=0
                    bg=0
                    while IFS= read -r line; do
                      printf '%s\n' "${'$'}line" >> "${gatedLog.path}"
                      id=$(printf '%s' "${'$'}line" | sed -n 's/.*"id":\([0-9][0-9]*\).*/\1/p')
                      case "${'$'}line" in
                        *'"method":"init"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                        *'"call":"state.delta"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"seq":1,"base_seq":0,"full":true,"cursor":"c1","state":{"seq":1,"devices":[],"listed":"","backend":"local","sessions":[],"problem":"","foreground_conv_id":"","conversations":[],"side":{"sort":"replied","searching":false,"search":"","background":[],"alerts":[],"failed":""}}}}' ;;
                        *'"call":"open"'*|*'"call":"new"'*)
                          fg=$((fg + 1))
                          echo '{"type":"reply","id":'${'$'}id',"result":{"conv_id":"c-fg-'${'$'}fg'"}}' ;;
                        *'"call":"bg.open_and_send"'*)
                          bg=$((bg + 1))
                          echo '{"type":"reply","id":'${'$'}id',"result":{"conv_id":"c-bg-'${'$'}bg'","backend":"local","cwd":"/workspace","session":"","harness":"claude"}}' ;;
                        *'"call":"chat.send"'*'"text":"slow-a"'*)
                          (
                            : > "${slowEntered.path}"
                            while [ ! -f "${sendGate.path}" ]; do sleep 0.02; done
                            echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}'
                          ) & ;;
                        *'"call":"chat.send"'*'"text":"fast-b"'*)
                          : > "${otherSendDone.path}"
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                        *'"call":"interrupt"'*)
                          : > "${urgentDone.path}"
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                        *'"call":"fork"'*'"last":"fail-turn"'*)
                          echo '{"type":"reply","id":'${'$'}id',"error":"fork rejected"}' ;;
                        *'"call":"fork"'*)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"conv_id":"c-fork-1"}}' ;;
                        *)
                          echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
                      esac
                    done
                    """
                        .trimIndent() + "\n",
                )
                setExecutable(true)
            }

        val gHubDir = File(tempDir, "gated-hub-dir").apply { mkdirs() }
        val gAssets = fakeHubAssets(tempDir, "conv-gated")
        val gKey = SshKey.generate("zeta-conv-gated")
        val gHub =
            ConversationHub(
                context = app,
                keyFactory = { gKey },
                keyStore = MemorySshKeyStore(),
                attachHubBridges = false,
            )
        val gClient =
            ZetaHubClient(
                ownKey = { gKey },
                keyStore = MemorySshKeyStore(),
                initConfig = {
                    HubInitConfig(
                        dir = gHubDir.path,
                        device = "Pixel-Gated",
                        lang = "zh-Hans",
                        assetsDir = gAssets.path,
                        timeZone = "UTC",
                        trackRunning = false,
                    )
                },
                program = { gatedScript },
            )
        val gBridge = HubBridge(hub = gHub) { gClient }
        gHub.attachConversationBridge(gBridge)
        try {
            val convA = gHub.current
            gBridge.openSession(convA, "local", "s-a", null, "/workspace", "A", Harnesses.CLAUDE)
            val convB =
                Conversation(
                    hub = gHub,
                    cwd = "/workspace",
                    sessionId = "s-b",
                    title = "B",
                    backend = "local",
                    harness = Harnesses.CLAUDE,
                )
            gHub.park(convB)
            gBridge.openBackgroundAndSend(
                convB,
                HubBackgroundSendSpec(backend = "local", sessionId = "s-b"),
            ) { _, _ ->
            }
            gBridge.flush()

            // 启动 A 会话慢 chat.send（阻塞在 sendGate）
            val slowDone = java.util.concurrent.CountDownLatch(1)
            gBridge.send(convA, "slow-a", emptyList(), emptyList(), { slowDone.countDown() }) {
                slowDone.countDown()
            }
            val deadline = System.currentTimeMillis() + 5_000L
            while (!slowEntered.isFile && System.currentTimeMillis() < deadline) {
                Thread.sleep(10)
            }
            assertTrue("慢 send 应已到达中枢", slowEntered.isFile)

            // 慢 send 阻塞期间：B 会话发消息、A 会话紧急 interrupt 与 answer 均应立即完成
            val fastBDone = java.util.concurrent.CountDownLatch(1)
            gBridge.sendBackground(convB, "fast-b", null, null, null) { fastBDone.countDown() }
            gBridge.interrupt(convA)
            gBridge.answer(convA, "req-1", com.dzshzx.zeta.core.PermissionReply.Allow)

            val concurrentDeadline = System.currentTimeMillis() + 3_000L
            while (
                (fastBDone.count > 0 || !urgentDone.isFile) &&
                    System.currentTimeMillis() < concurrentDeadline
            ) {
                org.robolectric.shadows.ShadowLooper.idleMainLooper()
                Thread.sleep(10)
            }
            assertTrue("跨会话写通道被 A 的慢 send 阻塞", fastBDone.count == 0L)
            assertTrue("紧急 interrupt 被 A 的慢 send 阻塞", urgentDone.isFile)
            assertTrue("B 会话 chat.send 应已送达", otherSendDone.isFile)

            // 放行慢 send 并验证 fork 失败不切 current、成功才切
            sendGate.writeText("go")
            val releaseDeadline = System.currentTimeMillis() + 3_000L
            while (slowDone.count > 0 && System.currentTimeMillis() < releaseDeadline) {
                org.robolectric.shadows.ShadowLooper.idleMainLooper()
                Thread.sleep(10)
            }
            assertTrue("放行后慢 send 应完成", slowDone.count == 0L)

            val failChild =
                Conversation(
                    hub = gHub,
                    cwd = "/workspace",
                    sessionId = null,
                    title = "",
                    backend = "local",
                    harness = Harnesses.CLAUDE,
                )
            var forkErr: String? = null
            var forkedCount = 0
            gBridge.fork(
                source = convA,
                child = failChild,
                last = "fail-turn",
                onForked = { forkedCount++ },
                onFailed = { forkErr = it },
            )
            gBridge.flush()
            org.robolectric.shadows.ShadowLooper.idleMainLooper()
            assertEquals(0, forkedCount)
            assertTrue("fork 失败应回传错误：$forkErr", forkErr?.contains("fork rejected") == true)
            assertNull("fork 失败不应登记 child", gBridge.convIdOf(failChild))
            assertSame("fork 失败不应切走 current", convA, gHub.current)

            val okChild =
                Conversation(
                    hub = gHub,
                    cwd = "/workspace",
                    sessionId = null,
                    title = "",
                    backend = "local",
                    harness = Harnesses.CLAUDE,
                )
            gBridge.fork(
                source = convA,
                child = okChild,
                last = "ok-turn",
                onForked = { forkedCount++ },
                onFailed = { forkErr = "unexpected: $it" },
            )
            gBridge.flush()
            org.robolectric.shadows.ShadowLooper.idleMainLooper()
            assertEquals(1, forkedCount)
            assertEquals("c-fork-1", gBridge.convIdOf(okChild))
        } finally {
            runCatching { gBridge.close() }
            runCatching { gClient.shutdown() }
            runCatching { gHub.shutdownHub() }
        }
    }

    @Test
    fun foregroundOpsIncludeExplicitConvIdAndEndCurrentOrdersBeforeOpen() {
        val convA = hub.current
        bridge.openSession(convA, "local", "s-a", null, "/workspace", "A", Harnesses.CLAUDE)
        bridge.flush()
        val convAId = bridge.convIdOf(convA)
        assertEquals("c-fg-1", convAId)

        bridge.send(convA, "hello", emptyList(), emptyList(), {}) {}
        bridge.interrupt(convA)
        bridge.answer(convA, "req-1", com.dzshzx.zeta.core.PermissionReply.Allow)
        bridge.steer(convA)
        bridge.flush()

        val calls = recordedCalls()
        for (method in listOf("chat.send", "interrupt", "answer", "composer.steer")) {
            val hit = calls.lastOrNull { it.call == method }
            assertEquals("$method 应显式携带 conv_id", convAId, hit?.convId)
        }

        // endCurrent 与随后的 openSession 必须同走控制通道单线有序，不得并发乱序误杀新对话。
        bridge.endCurrent()
        bridge.openSession(hub.current, "local", "s-b", null, "/workspace", "B", Harnesses.CLAUDE)
        bridge.flush()

        val afterEnd = recordedCalls().dropWhile { it.call != "chat.end" }
        assertTrue("应发出 chat.end、close、open 且有序，实际=${afterEnd.map { it.call }}", afterEnd.size >= 3)
        assertEquals("chat.end", afterEnd[0].call)
        assertEquals(convAId, afterEnd[0].convId)
        assertEquals("close", afterEnd[1].call)
        assertEquals("open", afterEnd[2].call)
    }

    private data class RecordedCall(val call: String, val convId: String?)

    private fun recordedCalls(): List<RecordedCall> {
        if (!rpcLog.isFile) return emptyList()
        return rpcLog.readLines().mapNotNull { line ->
            if (line.isBlank()) return@mapNotNull null
            val obj = ZetaHubProtocol.parseObject(line)
            val method = (obj["method"] as? JsonPrimitive)?.content
            if (method != "call") return@mapNotNull null
            val call = (obj["call"] as? JsonPrimitive)?.content ?: return@mapNotNull null
            val params = obj["params"] as? JsonObject
            val convId = (params?.get("conv_id") as? JsonPrimitive)?.content
            RecordedCall(call = call, convId = convId)
        }
    }

    private fun recordedCallNames(): List<String> = recordedCalls().map { it.call }

    private fun writeFakeHubScript(script: File, logFile: File): File {
        script.writeText(
            """
            #!/bin/sh
            echo '{"type":"hello","protocol":1,"pid":'$$'}'
            fg=0
            bg=0
            while IFS= read -r line; do
              printf '%s\n' "${'$'}line" >> "${logFile.path}"
              id=$(printf '%s' "${'$'}line" | sed -n 's/.*"id":\([0-9][0-9]*\).*/\1/p')
              case "${'$'}line" in
                *'"method":"init"'*)
                  echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                *'"call":"state.delta"'*)
                  echo '{"type":"reply","id":'${'$'}id',"result":{"seq":1,"base_seq":0,"full":true,"cursor":"c1","state":{"seq":1,"devices":[],"listed":"","backend":"local","sessions":[],"problem":"","foreground_conv_id":"","conversations":[],"side":{"sort":"replied","searching":false,"search":"","background":[],"alerts":[],"failed":""}}}}' ;;
                *'"call":"open"'*|*'"call":"new"'*|*'"call":"fork"'*)
                  fg=$((fg + 1))
                  echo '{"type":"reply","id":'${'$'}id',"result":{"conv_id":"c-fg-'${'$'}fg'"}}' ;;
                *'"call":"bg.open_and_send"'*)
                  bg=$((bg + 1))
                  echo '{"type":"reply","id":'${'$'}id',"result":{"conv_id":"c-bg-'${'$'}bg'","backend":"local","cwd":"/workspace","session":"","harness":"claude"}}' ;;
                *)
                  echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
              esac
            done
            """
                .trimIndent() + "\n",
        )
        script.setExecutable(true)
        return script
    }

    private companion object {
        val FOREGROUND_OPEN_CALLS = setOf("open", "new", "fork")
    }
}
