package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.AndroidHubPlatform
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import java.io.File
import java.util.concurrent.atomic.AtomicBoolean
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

/**
 * 验证 [HubConversationBridge] 在发送前台打开请求和执行前台关闭前都会核对 [ConversationHub.current]， 防止过期的
 * `activeChatTarget` 触发前台覆盖或误关后台对话。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubConversationBridgeForegroundGuardTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-conv-guard")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val tempDir: File
        get() = tempDirRule.file

    private lateinit var rpcLog: File
    private lateinit var platform: AndroidHubPlatform
    private lateinit var hub: ConversationHub
    private lateinit var client: ZetaHubClient
    private lateinit var bridge: HubConversationBridge
    @Volatile private var onFlushSettings: (() -> Unit)? = null

    @Before
    fun setUp() {
        val hubDir = File(tempDir, "hub").apply { mkdirs() }
        val assetsDir = fakeHubAssets(tempDir, "conv-guard")
        rpcLog = File(tempDir, "rpc.jsonl")
        val script = writeFakeHubScript(File(tempDir, "fake-hub.sh"), rpcLog)
        val key = SshKey.generate("zeta-conv-guard")
        platform =
            AndroidHubPlatform(
                app = app,
                keyFactory = { key },
                keyStore = MemorySshKeyStore(),
                attachHubBridges = false,
            )
        hub = ConversationHub(platform)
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
        bridge = HubConversationBridge(hub, { client }) { onFlushSettings?.invoke() }
        hub.attachConversationBridge(bridge)
    }

    @After
    fun tearDown() {
        onFlushSettings = null
        runCatching { bridge.close() }
        runCatching { client.shutdown() }
        runCatching { platform.shutdownHub() }
    }

    @Test
    fun nonCurrentOpenSessionStartNewAndForkDoNotSendForegroundRpc() {
        val other =
            Conversation(
                hub = hub,
                cwd = "/workspace",
                sessionId = "s-other",
                title = "别的对话",
                historyFile = null,
                backend = "local",
                harness = Harnesses.CLAUDE,
            )
        assertNotSame(hub.current, other)

        bridge.openSession(other, "local", "s-other", null, "/workspace", "别的对话", Harnesses.CLAUDE)
        bridge.startNew(other, "local", "/workspace", Harnesses.CLAUDE)
        bridge.fork(other, "turn-1")
        bridge.flush()

        val calls = recordedCallNames()
        assertTrue("非当前对话不应发出前台打开请求：$calls", calls.none { it in FOREGROUND_OPEN_CALLS })
        assertNull(bridge.convIdOf(other))
    }

    @Test
    fun queuedOpenIsDroppedWhenCurrentChangesBeforeOpenChatRuns() {
        val first = hub.current
        val switched = AtomicBoolean(false)
        onFlushSettings = {
            if (switched.compareAndSet(false, true)) {
                hub.endCurrent()
            }
        }

        bridge.openSession(first, "local", "s-first", null, "/workspace", "旧对话", Harnesses.CLAUDE)
        bridge.flush()

        assertTrue("测试应先在 flushSettingsSync 中切走当前对话", switched.get())
        assertNotSame(first, hub.current)
        val calls = recordedCallNames()
        assertTrue("当前对话切走后不应发出前台 open：$calls", "open" !in calls)
        assertNull(bridge.convIdOf(first))
    }

    @Test
    fun staleActiveTargetUsesBackgroundForModelAndModeAndSkipsCloseCurrent() {
        val first = hub.current
        bridge.openSession(first, "local", "s-first", null, "/workspace", "旧对话", Harnesses.CLAUDE)
        bridge.flush()
        val firstConvId = bridge.convIdOf(first)
        assertEquals("c-fg-1", firstConvId)

        // 让 first 处于活跃状态，再经 openConversation 切到未打开的 second：
        // first 留在后台、activeChatTarget 仍指向 first，而 hub.current 已是 second。
        first.send("后台继续跑")
        bridge.flush()
        val second =
            Conversation(
                hub = hub,
                cwd = "/workspace",
                sessionId = null,
                title = "新对话",
                historyFile = null,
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
            "过期的 activeChatTarget 不应触发前台打开：$names",
            names.none { it in FOREGROUND_OPEN_CALLS },
        )
        assertTrue(
            "activeChatTarget 不是当前对话时不应发 close 或 chat.end：$names",
            "close" !in names && "chat.end" !in names,
        )
        assertEquals(
            "过期的 activeChatTarget 映射不应被 closeCurrent 清掉",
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
                *'"call":"state.snapshot"'*)
                  echo '{"type":"reply","id":'${'$'}id',"result":{"seq":1,"devices":[],"listed":"","backend":"local","sessions":[],"problem":"","chat":null,"side":{"sort":"replied","searching":false,"search":"","background":[],"alerts":[],"failed":""},"background":[]}}' ;;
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
