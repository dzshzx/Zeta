package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.awaitMain
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** 验证 [HubBridge] 在发送前台打开请求和执行前台关闭前都会核对 [ConversationStore.current]，防止过期前台引用触发前台覆盖或误关后台对话。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubConversationBridgeForegroundGuardTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private lateinit var transport: InMemoryHubTransport
    private lateinit var deviceSettings: DeviceSettingsStore
    private lateinit var sessionList: SessionList
    private lateinit var conversations: ConversationStore
    private lateinit var bridge: HubBridge

    @Before
    fun setUp() {
        val fgSeq = AtomicInteger(0)
        val bgSeq = AtomicInteger(0)
        transport =
            InMemoryHubTransport().apply {
                onCall("open") {
                    buildJsonObject { put("conv_id", "c-fg-${fgSeq.incrementAndGet()}") }
                }
                onCall("new") {
                    buildJsonObject { put("conv_id", "c-fg-${fgSeq.incrementAndGet()}") }
                }
                onCall("fork") {
                    buildJsonObject { put("conv_id", "c-fg-${fgSeq.incrementAndGet()}") }
                }
                onCall("bg.open_and_send") {
                    buildJsonObject {
                        put("conv_id", "c-bg-${bgSeq.incrementAndGet()}")
                        put("backend", "local")
                        put("cwd", "/workspace")
                        put("session", "")
                        put("harness", Harnesses.CLAUDE)
                    }
                }
            }
        deviceSettings = DeviceSettingsStore(Settings.of(app), bridgeProvider = { bridge })
        sessionList = SessionList(deviceSettings)
        conversations =
            ConversationStore(
                deviceSettings = deviceSettings,
                bridgeProvider = { bridge },
                sessionListProvider = { sessionList },
            )
        bridge =
            HubBridge(
                deviceSettings = deviceSettings,
                conversations = conversations,
                sessionList = sessionList,
            ) {
                transport
            }
        sessionList.attachHubBridge(bridge)
    }

    @After
    fun tearDown() {
        runCatching { bridge.close() }
        runCatching { transport.shutdown() }
    }

    @Test
    fun nonCurrentOpenSessionStartNewAndForkDoNotSendForegroundRpc() {
        val other =
            Conversation(
                store = conversations,
                cwd = "/workspace",
                sessionId = "s-other",
                title = "别的对话",
                backend = "local",
                harness = Harnesses.CLAUDE,
            )
        assertNotSame(conversations.current, other)

        bridge.conversations.openSession(
            other,
            "local",
            "s-other",
            null,
            "/workspace",
            "别的对话",
            Harnesses.CLAUDE,
        )
        bridge.conversations.startNew(other, "local", "/workspace", Harnesses.CLAUDE)
        val child =
            Conversation(
                store = conversations,
                cwd = "/workspace",
                sessionId = null,
                title = "",
                backend = "local",
                harness = Harnesses.CLAUDE,
            )
        bridge.conversations.fork(other, child, "turn-1")
        bridge.flush()

        val calls = recordedCallNames()
        assertTrue("非当前对话不应发出前台打开请求：$calls", calls.none { it in FOREGROUND_OPEN_CALLS })
        assertNull(bridge.convIdOf(other))
    }

    @Test
    fun queuedOpenIsDroppedWhenCurrentChangesBeforeOpenChatRuns() {
        val gate = CountDownLatch(1)
        val entered = CountDownLatch(1)
        val gatedTransport = InMemoryHubTransport()
        gatedTransport.onCall("refresh") {
            entered.countDown()
            gate.await(5, TimeUnit.SECONDS)
            InMemoryHubTransport.OK_REPLY
        }
        lateinit var gatedBridge: HubBridge
        val gDeviceSettings =
            DeviceSettingsStore(Settings.of(app), bridgeProvider = { gatedBridge })
        val gSessions = SessionList(gDeviceSettings)
        val gConvs =
            ConversationStore(
                deviceSettings = gDeviceSettings,
                bridgeProvider = { gatedBridge },
                sessionListProvider = { gSessions },
            )
        gatedBridge =
            HubBridge(
                deviceSettings = gDeviceSettings,
                conversations = gConvs,
                sessionList = gSessions,
            ) {
                gatedTransport
            }
        gSessions.attachHubBridge(gatedBridge)
        try {
            val first = gConvs.current
            // 先占住同一条有序控制写队列，确保随后的 openSession 排队在后
            gatedBridge.sessions.refresh()
            assertTrue("前置控制写应已进入执行", entered.await(5, TimeUnit.SECONDS))

            gatedBridge.conversations.openSession(
                first,
                "local",
                "s-first",
                null,
                "/workspace",
                "旧对话",
                Harnesses.CLAUDE,
            )
            // 在 openSession 尚未轮到执行前切走当前对话
            gConvs.renewBlank()
            assertNotSame(first, gConvs.current)

            gate.countDown()
            gatedBridge.flush()

            val calls = gatedTransport.recordedCalls.map { it.method }
            assertTrue("当前对话切走后不应发出前台 open：$calls", "open" !in calls)
            assertNull(gatedBridge.convIdOf(first))
        } finally {
            gate.countDown()
            gatedBridge.close()
            gatedTransport.shutdown()
        }
    }

    @Test
    fun staleActiveTargetUsesBackgroundForModelAndModeAndSkipsCloseCurrent() {
        val first = conversations.current
        bridge.conversations.openSession(
            first,
            "local",
            "s-first",
            null,
            "/workspace",
            "旧对话",
            Harnesses.CLAUDE,
        )
        bridge.flush()
        val firstConvId = bridge.convIdOf(first)
        assertEquals("c-fg-1", firstConvId)

        // 让 first 处于活跃状态，再经 openConversation 切到未打开的 second：
        // first 留在后台、中枢前台仍记为 first，而 conversations.current 已是 second。
        first.send("后台继续跑")
        bridge.flush()
        val second =
            Conversation(
                store = conversations,
                cwd = "/workspace",
                sessionId = null,
                title = "新对话",
                backend = "local",
                harness = Harnesses.CLAUDE,
            )
        conversations.park(second)
        conversations.openConversation(second.key)
        assertSame(second, conversations.current)

        val before = recordedCalls().size
        bridge.conversations.setModel(first, "opus")
        bridge.conversations.setMode(first, "plan")
        bridge.conversations.closeCurrent()
        bridge.conversations.endCurrent()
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
        val conv = conversations.current
        bridge.conversations.openSession(
            conv,
            "local",
            "s-cur",
            null,
            "/workspace",
            "当前对话",
            Harnesses.CLAUDE,
        )
        bridge.flush()
        assertEquals("c-fg-1", bridge.convIdOf(conv))

        val beforeClose = recordedCalls().size
        bridge.conversations.closeCurrent()
        bridge.flush()
        assertNull(bridge.convIdOf(conv))
        assertEquals(listOf("close"), recordedCalls().drop(beforeClose).map { it.call })

        bridge.conversations.openSession(
            conv,
            "local",
            "s-cur",
            null,
            "/workspace",
            "当前对话",
            Harnesses.CLAUDE,
        )
        bridge.flush()
        assertEquals("c-fg-2", bridge.convIdOf(conv))

        val beforeEnd = recordedCalls().size
        bridge.conversations.endCurrent()
        bridge.flush()
        assertNull(bridge.convIdOf(conv))
        assertEquals(listOf("chat.end", "close"), recordedCalls().drop(beforeEnd).map { it.call })
    }

    @Test
    fun slowSendDoesNotBlockUrgentInterruptAnswerOrOtherConvSend() {
        val sendGate = CountDownLatch(1)
        val slowEntered = CountDownLatch(1)
        val otherSendDone = CountDownLatch(1)
        val urgentDone = CountDownLatch(1)
        val fgSeq = AtomicInteger(0)
        val bgSeq = AtomicInteger(0)

        val gatedTransport =
            InMemoryHubTransport().apply {
                onCall("open") {
                    buildJsonObject { put("conv_id", "c-fg-${fgSeq.incrementAndGet()}") }
                }
                onCall("bg.open_and_send") {
                    buildJsonObject {
                        put("conv_id", "c-bg-${bgSeq.incrementAndGet()}")
                        put("backend", "local")
                        put("cwd", "/workspace")
                        put("session", "")
                        put("harness", Harnesses.CLAUDE)
                    }
                }
                onCall("chat.send") { params ->
                    val text = (params["text"] as? JsonPrimitive)?.content
                    when (text) {
                        "slow-a" -> {
                            slowEntered.countDown()
                            sendGate.await(5, TimeUnit.SECONDS)
                        }
                        "fast-b" -> otherSendDone.countDown()
                    }
                    InMemoryHubTransport.OK_REPLY
                }
                onCall("interrupt") {
                    urgentDone.countDown()
                    InMemoryHubTransport.OK_REPLY
                }
                onCall("fork") { params ->
                    val last = (params["last"] as? JsonPrimitive)?.content
                    if (last == "fail-turn") throw HubException("fork rejected")
                    buildJsonObject { put("conv_id", "c-fork-1") }
                }
            }

        lateinit var gBridge: HubBridge
        val gDeviceSettings = DeviceSettingsStore(Settings.of(app), bridgeProvider = { gBridge })
        val gConvs = ConversationStore(gDeviceSettings, bridgeProvider = { gBridge })
        gBridge =
            HubBridge(deviceSettings = gDeviceSettings, conversations = gConvs) { gatedTransport }
        try {
            val convA = gConvs.current
            gBridge.conversations.openSession(
                convA,
                "local",
                "s-a",
                null,
                "/workspace",
                "A",
                Harnesses.CLAUDE,
            )
            val convB =
                Conversation(
                    store = gConvs,
                    cwd = "/workspace",
                    sessionId = "s-b",
                    title = "B",
                    backend = "local",
                    harness = Harnesses.CLAUDE,
                )
            gConvs.park(convB)
            gBridge.conversations.openBackgroundAndSend(
                convB,
                HubBackgroundSendSpec(backend = "local", sessionId = "s-b"),
            ) { _, _ ->
            }
            gBridge.flush()

            val slowDone = CountDownLatch(1)
            gBridge.conversations.send(
                convA,
                "slow-a",
                emptyList(),
                emptyList(),
                {
                    slowDone.countDown()
                },
            ) {
                slowDone.countDown()
            }
            assertTrue("慢 send 应已到达中枢", slowEntered.await(5, TimeUnit.SECONDS))

            val fastBDone = CountDownLatch(1)
            gBridge.conversations.send(
                convB,
                "fast-b",
                emptyList(),
                emptyList(),
                onFailed = { fastBDone.countDown() },
                onDone = { fastBDone.countDown() },
            )
            gBridge.conversations.interrupt(convA)
            gBridge.conversations.answer(convA, "req-1", PermissionReply.Allow)

            awaitLatchWithIdle(fastBDone, "跨会话写通道被 A 的慢 send 阻塞")
            assertTrue("紧急 interrupt 被 A 的慢 send 阻塞", urgentDone.await(3, TimeUnit.SECONDS))
            assertTrue("B 会话 chat.send 应已送达", otherSendDone.await(3, TimeUnit.SECONDS))

            sendGate.countDown()
            awaitLatchWithIdle(slowDone, "放行后慢 send 应完成")

            verifyForkFailureAndSuccess(gConvs, gBridge, convA)
        } finally {
            sendGate.countDown()
            runCatching { gBridge.close() }
            runCatching { gatedTransport.shutdown() }
        }
    }

    private fun verifyForkFailureAndSuccess(
        store: ConversationStore,
        targetBridge: HubBridge,
        convA: Conversation,
    ) {
        val failChild =
            Conversation(
                store = store,
                cwd = "/workspace",
                sessionId = null,
                title = "",
                backend = "local",
                harness = Harnesses.CLAUDE,
            )
        var forkErr: String? = null
        var forkedCount = 0
        targetBridge.conversations.fork(
            source = convA,
            child = failChild,
            last = "fail-turn",
            onForked = { forkedCount++ },
            onFailed = { forkErr = it },
        )
        targetBridge.flush()
        ShadowLooper.idleMainLooper()
        assertEquals(0, forkedCount)
        assertTrue("fork 失败应回传错误：$forkErr", forkErr?.contains("fork rejected") == true)
        assertNull("fork 失败不应登记 child", targetBridge.convIdOf(failChild))
        assertSame("fork 失败不应切走 current", convA, store.current)

        val okChild =
            Conversation(
                store = store,
                cwd = "/workspace",
                sessionId = null,
                title = "",
                backend = "local",
                harness = Harnesses.CLAUDE,
            )
        targetBridge.conversations.fork(
            source = convA,
            child = okChild,
            last = "ok-turn",
            onForked = { forkedCount++ },
            onFailed = { forkErr = "unexpected: $it" },
        )
        targetBridge.flush()
        ShadowLooper.idleMainLooper()
        assertEquals(1, forkedCount)
        assertEquals("c-fork-1", targetBridge.convIdOf(okChild))
    }

    /**
     * 边执行主线程排队的消息边等 [latch]。B 是否被 A 卡住由闸门决定：sendGate 放开前 A 的慢 send 不会返回， 被它卡住的 B
     * 永远等不到；所以这里只等事件，截止时间（[awaitMain] 默认 20 秒）只防卡死，不拿来量快慢。
     */
    private fun awaitLatchWithIdle(latch: CountDownLatch, message: String) {
        try {
            awaitMain { latch.count == 0L }
        } catch (err: AssertionError) {
            throw AssertionError(message, err)
        }
    }

    @Test
    fun foregroundOpsIncludeExplicitConvIdAndEndCurrentOrdersBeforeOpen() {
        val convA = conversations.current
        bridge.conversations.openSession(
            convA,
            "local",
            "s-a",
            null,
            "/workspace",
            "A",
            Harnesses.CLAUDE,
        )
        bridge.flush()
        val convAId = bridge.convIdOf(convA)
        assertEquals("c-fg-1", convAId)

        bridge.conversations.send(convA, "hello", emptyList(), emptyList(), {}) {}
        bridge.conversations.interrupt(convA)
        bridge.conversations.answer(convA, "req-1", PermissionReply.Allow)
        bridge.conversations.steer(convA)
        bridge.flush()

        val calls = recordedCalls()
        for (method in listOf("chat.send", "interrupt", "answer", "composer.steer")) {
            val hit = calls.lastOrNull { it.call == method }
            assertEquals("$method 应显式携带 conv_id", convAId, hit?.convId)
        }

        // endCurrent 与随后的 openSession 必须同走控制通道单线有序，不得并发乱序误杀新对话。
        bridge.conversations.endCurrent()
        bridge.conversations.openSession(
            conversations.current,
            "local",
            "s-b",
            null,
            "/workspace",
            "B",
            Harnesses.CLAUDE,
        )
        bridge.flush()

        val afterEnd = recordedCalls().dropWhile { it.call != "chat.end" }
        assertTrue("应发出 chat.end、close、open 且有序，实际=${afterEnd.map { it.call }}", afterEnd.size >= 3)
        assertEquals("chat.end", afterEnd[0].call)
        assertEquals(convAId, afterEnd[0].convId)
        assertEquals("close", afterEnd[1].call)
        assertEquals("open", afterEnd[2].call)
    }

    private data class RecordedCall(val call: String, val convId: String?)

    private fun recordedCalls(): List<RecordedCall> =
        transport.recordedCalls.map { rec ->
            val convId = (rec.params["conv_id"] as? JsonPrimitive)?.content
            RecordedCall(call = rec.method, convId = convId)
        }

    private fun recordedCallNames(): List<String> = recordedCalls().map { it.call }

    private companion object {
        val FOREGROUND_OPEN_CALLS = setOf("open", "new", "fork")
    }
}
