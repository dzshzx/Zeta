package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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

/**
 * 对话写操作之间的先后：`fork` 与 `open` 同走控制队列、`steer` 排在同一对话已提交的 `chat.send` 之后、 未绑定后台对话的紧急交互不另开后台对话、在途打开
 * 迟迟不结束时不另开一次、过期的空白打开不回报失败。用闸门控制调用顺序，只等事件。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubConversationOrderingTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private lateinit var transport: InMemoryHubTransport
    private lateinit var deviceSettings: DeviceSettingsStore
    private lateinit var sessionList: SessionList
    private lateinit var conversations: ConversationStore
    private lateinit var bridge: HubBridge
    private val providerArmed = AtomicBoolean(false)
    private val providerHit = CountDownLatch(1)
    private val gates = CopyOnWriteArrayList<CountDownLatch>()

    @Before
    fun setUp() {
        val fgSeq = AtomicInteger(0)
        transport =
            InMemoryHubTransport().apply {
                onCall("open") {
                    buildJsonObject { put("conv_id", "c-fg-${fgSeq.incrementAndGet()}") }
                }
                onCall("new") {
                    buildJsonObject { put("conv_id", "c-fg-${fgSeq.incrementAndGet()}") }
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
                if (providerArmed.get()) providerHit.countDown()
                transport
            }
        sessionList.attachHubBridge(bridge)
    }

    @After
    fun tearDown() {
        gates.forEach { it.countDown() }
        runCatching { bridge.close() }
        runCatching { transport.shutdown() }
    }

    @Test
    fun forkRunsOnControlQueueAndUnclaimedChildIsLeftWhenUserSwitchedAway() {
        val order = CopyOnWriteArrayList<String>()
        val forkEntered = CountDownLatch(1)
        val forkGate = gate()
        val forkThread = AtomicReference<String>()
        transport.onCall("fork") {
            forkThread.set(Thread.currentThread().name)
            forkEntered.countDown()
            forkGate.await(5, TimeUnit.SECONDS)
            order += "fork"
            buildJsonObject { put("conv_id", "c-fork") }
        }
        val source = openCurrent("s-src")
        markRewindable(source)
        val other = parkedConversation("s-other")
        transport.onCall("open") { params ->
            order += "open:" + params.str("id")
            buildJsonObject { put("conv_id", "c-other") }
        }

        conversations.branch("a1")
        assertTrue("fork 应已到达中枢", forkEntered.await(5, TimeUnit.SECONDS))
        // 中枢还在处理 fork 时用户切到别的对话
        conversations.openConversation(other.key)
        assertSame(other, conversations.current)
        forkGate.countDown()
        settle()

        assertEquals("fork 会换掉中枢前台，应在控制队列上执行", "zeta-hub-control", forkThread.get())
        assertEquals("切走后的 open 应排在 fork 之后", listOf("fork", "open:s-other"), order.toList())
        assertSame(other, conversations.current)
        val leave = transport.calls("bg.leave").map { it.params.str("conv_id") }
        assertEquals("用户已切走，分叉出的对话应放掉", listOf("c-fork"), leave)
    }

    @Test
    fun forkReplyWithoutConvIdFailsInsteadOfSwitching() {
        transport.onCall("fork") { InMemoryHubTransport.OK_REPLY }
        val source = openCurrent("s-src")
        val child = blankConversation()
        var forked = false
        var failure: String? = null
        bridge.conversations.fork(
            source = source,
            child = child,
            last = "a1",
            onForked = { forked = true },
            onFailed = { failure = it },
        )
        settle()

        assertFalse("没登记上的 child 不得被设成当前对话", forked)
        assertEquals(Strings.coreConvCantOpen(), failure)
        assertNull(bridge.convIdOf(child))
    }

    @Test
    fun steerWaitsForEarlierSendOnSameConversation() {
        val order = CopyOnWriteArrayList<String>()
        val sendEntered = CountDownLatch(1)
        val sendGate = gate()
        transport.onCall("chat.send") {
            sendEntered.countDown()
            sendGate.await(5, TimeUnit.SECONDS)
            order += "chat.send"
            InMemoryHubTransport.OK_REPLY
        }
        transport.onCall("composer.steer") {
            order += "composer.steer"
            InMemoryHubTransport.OK_REPLY
        }
        val conv = openCurrent("s-a")

        bridge.conversations.send(conv, "先发的消息", emptyList(), emptyList(), {}) {}
        assertTrue("chat.send 应已到达中枢", sendEntered.await(5, TimeUnit.SECONDS))
        bridge.conversations.steer(conv)
        sendGate.countDown()
        settle()

        assertEquals(listOf("chat.send", "composer.steer"), order.toList())
    }

    @Test
    fun interruptOnUnboundBackgroundConversationDoesNotOpenItTwice() {
        val opens = AtomicInteger(0)
        val openEntered = CountDownLatch(1)
        val openGate = gate()
        transport.onCall("bg.open_and_send") {
            val n = opens.incrementAndGet()
            if (n == 1) {
                openEntered.countDown()
                openGate.await(5, TimeUnit.SECONDS)
            }
            buildJsonObject {
                put("conv_id", "c-bg-$n")
                put("backend", "local")
                put("session_id", "s-bg")
                put("cwd", "/workspace")
                put("harness", Harnesses.CLAUDE)
            }
        }
        val bg = parkedConversation("s-bg")

        // 写通道上的 send 正在开后台对话
        bridge.conversations.send(bg, "后台消息", emptyList(), emptyList(), {}) {}
        assertTrue("第一次 bg.open_and_send 应已到达中枢", openEntered.await(5, TimeUnit.SECONDS))
        // 此时用户点中断：等它的工作池任务取到客户端后再放行第一次打开
        providerArmed.set(true)
        bridge.conversations.interrupt(bg)
        assertTrue("interrupt 应已开始执行", providerHit.await(5, TimeUnit.SECONDS))
        openGate.countDown()
        settle()

        assertEquals("同一后台对话只应开一次", 1, transport.calls("bg.open_and_send").size)
        assertEquals("c-bg-1", bridge.convIdOf(bg))
        assertEquals("c-bg-1", transport.lastCall("interrupt")?.params?.str("conv_id"))
    }

    @Test
    fun sendDuringStuckOpenFailsInsteadOfOpeningAgain() {
        val openEntered = CountDownLatch(1)
        val openGate = gate()
        val opens = AtomicInteger(0)
        transport.onCall("open") {
            val n = opens.incrementAndGet()
            if (n == 1) {
                openEntered.countDown()
                openGate.await(30, TimeUnit.SECONDS)
            }
            buildJsonObject { put("conv_id", "c-fg-$n") }
        }
        bridge.conversations.pendingOpenWaitMs = 1L
        val conv = conversations.current
        conv.applyHubSession("s-a", "", "对话 s-a")
        openSession(conv, "s-a")
        assertTrue("open 应已到达中枢", openEntered.await(5, TimeUnit.SECONDS))

        val outcome = CountDownLatch(1)
        var failure: String? = null
        bridge.conversations.send(
            conv,
            "消息",
            emptyList(),
            emptyList(),
            onFailed = {
                failure = it
                outcome.countDown()
            },
            onDone = { outcome.countDown() },
        )
        awaitWithMainLooper(outcome, "send 应有结果")
        openGate.countDown()
        settle()

        assertEquals("在途的 open 没结束时不得另开一次", 1, transport.calls("open").size)
        assertTrue(transport.calls("new").isEmpty())
        assertEquals(Strings.coreConvCantOpen(), failure)
        assertEquals("c-fg-1", bridge.convIdOf(conv))
    }

    @Test
    fun staleBlankOpenDoesNotReportFailure() {
        val sortEntered = CountDownLatch(1)
        val sortGate = gate()
        transport.onCall("refresh") {
            sortEntered.countDown()
            sortGate.await(5, TimeUnit.SECONDS)
            InMemoryHubTransport.OK_REPLY
        }
        val blank = conversations.current
        // 先占住控制队列，让随后的 new 排在后面
        bridge.sessions.refresh()
        assertTrue(sortEntered.await(5, TimeUnit.SECONDS))
        var failed = false
        bridge.conversations.startNew(blank, "local", "/workspace", Harnesses.CLAUDE) {
            failed = true
        }
        conversations.renewBlank()
        sortGate.countDown()
        settle()

        assertTrue("切走后不应再发 new", transport.calls("new").isEmpty())
        assertFalse("票据过期时不应回报打开失败", failed)
    }

    private fun gate(): CountDownLatch = CountDownLatch(1).also { gates += it }

    private fun openSession(conv: Conversation, sessionId: String) {
        bridge.conversations.openSession(
            conv,
            "local",
            sessionId,
            null,
            "/workspace",
            "对话 $sessionId",
            Harnesses.CLAUDE,
        )
    }

    private fun openCurrent(sessionId: String): Conversation {
        val conv = conversations.current
        conv.applyHubSession(sessionId, "", "对话 $sessionId")
        openSession(conv, sessionId)
        settle()
        return conv
    }

    private fun markRewindable(conv: Conversation) {
        val convId = checkNotNull(bridge.convIdOf(conv))
        transport.pushConversationsDelta(
            conversations =
                listOf(
                    buildJsonObject {
                        put("conv_id", convId)
                        put("backend", "local")
                        put("session", conv.sessionId)
                        put("connected", true)
                        put("can_rewind", true)
                        put(
                            "items",
                            buildJsonArray {
                                add(
                                    buildJsonObject {
                                        put("full", true)
                                        put(
                                            "items",
                                            buildJsonArray {
                                                add(
                                                    buildJsonObject {
                                                        put("kind", "answer")
                                                        put("id", "a1")
                                                        put("text", "好")
                                                    },
                                                )
                                            },
                                        )
                                    },
                                )
                            },
                        )
                    },
                ),
            foregroundConvId = convId,
        )
        ShadowLooper.idleMainLooper()
        assertTrue("源对话应可分叉", conv.canRewind)
    }

    private fun parkedConversation(sessionId: String): Conversation =
        Conversation(
                store = conversations,
                cwd = "/workspace",
                sessionId = sessionId,
                title = "对话 $sessionId",
                backend = "local",
                harness = Harnesses.CLAUDE,
            )
            .also(conversations::park)

    private fun blankConversation(): Conversation =
        Conversation(
            store = conversations,
            cwd = "/workspace",
            sessionId = null,
            title = "",
            backend = "local",
            harness = Harnesses.CLAUDE,
        )

    /** 等控制队列与工作池清空，再跑主线程上排着的回调；回调可能再提交写操作，所以再等一轮。 */
    private fun settle() {
        bridge.flush()
        ShadowLooper.idleMainLooper()
        bridge.flush()
        ShadowLooper.idleMainLooper()
    }

    private fun awaitWithMainLooper(latch: CountDownLatch, message: String) {
        val deadline = System.currentTimeMillis() + 30_000L
        while (latch.count > 0 && System.currentTimeMillis() < deadline) {
            ShadowLooper.idleMainLooper()
            latch.await(10, TimeUnit.MILLISECONDS)
        }
        assertTrue(message, latch.count == 0L)
    }
}
