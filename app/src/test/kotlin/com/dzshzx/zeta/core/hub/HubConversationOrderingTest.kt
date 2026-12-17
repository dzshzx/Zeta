package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.PhoneRegistry
import com.dzshzx.zeta.core.PhoneSession
import com.dzshzx.zeta.core.Question
import com.dzshzx.zeta.core.QuestionDrafts
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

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

    private val whileCreating = AtomicReference<(() -> Unit)?>(null)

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
        deviceSettings =
            DeviceSettingsStore(
                Settings.of(app),
                bridgeProvider = { bridge },
            )
        sessionList = SessionList(deviceSettings)
        conversations =
            ConversationStore(
                deviceSettings = deviceSettings,
                bridgeProvider = { bridge },
                sessionListProvider = { sessionList },
                phoneRegistryProvider = {
                    object : PhoneRegistry {
                        override fun phoneFor(key: String, backend: String): PhoneSession? {
                            whileCreating.getAndSet(null)?.invoke()
                            return null
                        }

                        override fun rekey(phone: PhoneSession, from: String, to: String) = Unit

                        override fun prune(ids: Set<String>) = Unit

                        override fun dropExcept(kept: Set<PhoneSession>) = Unit
                    }
                },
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
    fun interruptWhileSendingAlsoStopsTheMessageOnItsWay() {
        val order = CopyOnWriteArrayList<String>()
        val sendEntered = CountDownLatch(1)
        val interrupted = CountDownLatch(1)
        val sendGate = gate()
        transport.onCall("chat.send") {
            sendEntered.countDown()
            sendGate.await(5, TimeUnit.SECONDS)
            order += "chat.send"
            InMemoryHubTransport.OK_REPLY
        }
        transport.onCall("interrupt") {
            order += "interrupt"
            interrupted.countDown()
            InMemoryHubTransport.OK_REPLY
        }
        val conv = openCurrent("s-a")

        conv.send("先发的消息")
        assertTrue("chat.send 应已到达中枢", sendEntered.await(5, TimeUnit.SECONDS))
        assertTrue("还在发", conv.busy)
        markRewindable(conv)
        awaitMain { !conv.busy }
        conv.interrupt()
        assertTrue("停止不等还在发的消息", interrupted.await(5, TimeUnit.SECONDS))
        sendGate.countDown()
        settle()
        assertEquals(listOf("interrupt", "chat.send", "interrupt"), order.toList())

        order.clear()
        conv.interrupt()
        settle()
        assertEquals(listOf("interrupt"), order.toList())
    }

    @Test
    fun failedBackgroundOpenReleasesQuestionDraftForRetry() {
        val bg = parkedConversation("s-bg")
        val drafts = QuestionDrafts()
        val question = Question("问题", "", emptyList(), false, answerKey = "question")
        val request =
            PermissionRequest(
                "req",
                "AskUserQuestion",
                JsonObject(emptyMap()),
                questions = listOf(question),
                asyncQuestion = true,
            )
        drafts.of(question).other = "保留"
        val results = mutableListOf<Boolean>()
        fun submit() {
            drafts.submit(request) { finish ->
                bridge.conversations.answer(bg, request.requestId, PermissionReply.Allow) {
                    results += it
                    finish(it)
                }
            }
            settle()
        }
        transport.failCall("bg.open_and_send", "cannot reopen")
        submit()
        assertEquals(listOf(false), results)
        assertEquals("保留", drafts.of(question).other)
        assertTrue(transport.calls("answer").isEmpty())
        transport.onCall("bg.open_and_send") {
            buildJsonObject {
                put("conv_id", "c-retry")
                put("backend", "local")
                put("session_id", "s-bg")
                put("cwd", "/workspace")
                put("harness", Harnesses.CLAUDE)
            }
        }
        transport.onCall("answer") { buildJsonObject {} }
        submit()
        assertEquals(listOf(false, true), results)
        assertEquals("c-retry", transport.calls("answer").single().params.str("conv_id"))
        assertEquals("", drafts.recover(emptyList()))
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

        bridge.conversations.send(bg, "后台消息", emptyList(), emptyList(), {}) {}
        assertTrue("第一次 bg.open_and_send 应已到达中枢", openEntered.await(5, TimeUnit.SECONDS))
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
    fun openReplyDuringLazyCreateFromDeltaKeepsTheBoundConversation() =
        assertOpenReplyWinsOverLazyCreate {
            transport.pushConversationsDelta(
                listOf(
                    buildJsonObject {
                        put("conv_id", "c-bg")
                        put("backend", "local")
                        put("opening", true)
                    },
                ),
            )
        }

    @Test
    fun openReplyDuringLazyCreateFromEventKeepsTheBoundConversation() =
        assertOpenReplyWinsOverLazyCreate {
            transport.pushEvent(
                buildJsonObject {
                    put("type", "turnEnding")
                    put("conv_id", "c-bg")
                    put("backend", "local")
                    put("session_id", "s-bg")
                },
            )
        }

    private fun assertOpenReplyWinsOverLazyCreate(push: () -> Unit) {
        val openEntered = CountDownLatch(1)
        val openGate = gate()
        transport.onCall("bg.open_and_send") {
            openEntered.countDown()
            openGate.await(5, TimeUnit.SECONDS)
            buildJsonObject {
                put("conv_id", "c-bg")
                put("backend", "local")
                put("session_id", "s-bg")
                put("cwd", "/workspace")
                put("harness", Harnesses.CLAUDE)
            }
        }
        val bound = CountDownLatch(1)
        transport.onCall("chat.send") {
            bound.countDown()
            InMemoryHubTransport.OK_REPLY
        }
        val bg = parkedConversation("s-bg")
        bridge.conversations.send(bg, "后台消息", emptyList(), emptyList(), {}) {}
        assertTrue("bg.open_and_send 应已到达中枢", openEntered.await(5, TimeUnit.SECONDS))

        var raced = false
        whileCreating.set {
            openGate.countDown()
            raced = bound.await(5, TimeUnit.SECONDS)
        }
        push()
        ShadowLooper.idleMainLooper()
        settle()

        assertTrue("应答应在新建途中登记", raced)
        assertEquals("c-bg", bridge.convIdOf(bg))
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

    @Test
    fun sendFailureAfterImplicitNewStillReleasesBoundConversation() {
        transport.onCall("chat.send") { error("发送失败") }
        bridge.sessions.refresh()
        settle()

        val blank = conversations.current
        assertEquals("初始应未绑定 conv_id", null, bridge.convIdOf(blank))

        blank.send("会失败的消息")
        settle()

        assertEquals("隐式 new 后应已绑定 conv_id", "c-fg-1", bridge.convIdOf(blank))
        assertFalse("发送失败后不应再处于 sending", blank.busy)

        blank.leave()
        settle()

        assertEquals("即使首条发送失败，leave 也必须关闭已绑定的中枢对话", 1, transport.calls("close").size)
        assertEquals(null, bridge.convIdOf(blank))
    }

    @Test
    fun staleOpenReplyAfterSwitchingToNewConversationDoesNotReviveOldBindingOrOverwriteNew() {
        val oldOpenEntered = CountDownLatch(1)
        val oldOpenGate = gate()
        transport.onCall("open") { params ->
            if (params.str("id") == "s-old") {
                oldOpenEntered.countDown()
                oldOpenGate.await(5, TimeUnit.SECONDS)
                buildJsonObject { put("conv_id", "c-old") }
            } else {
                buildJsonObject { put("conv_id", "c-new") }
            }
        }
        val oldSummary =
            SessionSummary(
                id = "s-old",
                file = "/workspace/s-old.jsonl",
                cwd = "/workspace",
                title = "旧对话",
                preview = "",
                updated = 0L,
                backend = "local",
            )
        conversations.open(oldSummary)
        val oldConv = conversations.current
        assertTrue("旧 open 应已到达中枢", oldOpenEntered.await(5, TimeUnit.SECONDS))

        val newSummary =
            SessionSummary(
                id = "s-new",
                file = "/workspace/s-new.jsonl",
                cwd = "/workspace",
                title = "新对话",
                preview = "",
                updated = 0L,
                backend = "local",
            )
        conversations.open(newSummary)
        val newConv = conversations.current
        assertNotSame(oldConv, newConv)

        oldOpenGate.countDown()
        settle()

        assertSame(newConv, conversations.current)
        assertEquals("c-new", bridge.convIdOf(newConv))
        assertNull("切走并关闭后晚回的旧 open 不得复活旧绑定", bridge.convIdOf(oldConv))
    }

    @Test
    fun lateSendOpenReplyOnOldConversationDoesNotOverwriteNewForeground() {
        val oldOpenEntered = CountDownLatch(1)
        val oldOpenGate = gate()
        transport.onCall("open") { params ->
            if (params.str("id") == "s-old") {
                oldOpenEntered.countDown()
                oldOpenGate.await(5, TimeUnit.SECONDS)
                buildJsonObject { put("conv_id", "c-old") }
            } else {
                buildJsonObject { put("conv_id", "c-new") }
            }
        }
        transport.onCall("pins.list") { buildJsonObject { put("pins", buildJsonArray {}) } }

        val oldConv = conversations.current
        oldConv.applyHubSession("s-old", "", "旧对话")
        oldConv.send("旧对话滞后消息")
        assertTrue("旧对话 send 触发的 open 应已到达中枢", oldOpenEntered.await(5, TimeUnit.SECONDS))

        conversations.open(
            SessionSummary(
                id = "s-new",
                file = "/workspace/s-new.jsonl",
                cwd = "/workspace",
                title = "新对话",
                preview = "",
                updated = 0L,
                backend = "local",
            ),
        )
        val newConv = conversations.current
        bridge.sessions.listPins()
        assertEquals("新对话应在旧请求未回时先完成打开", "c-new", bridge.convIdOf(newConv))

        oldOpenGate.countDown()
        settle()

        assertSame(newConv, conversations.current)
        assertEquals("c-new", bridge.convIdOf(newConv))
        bridge.conversations.send(newConv, "新对话后续消息", emptyList(), emptyList(), {}) {}
        settle()
        assertEquals("c-new", transport.calls("chat.send").last().params.str("conv_id"))

        conversations.closeSessions(setOf(SessionRef(oldConv.backend, "s-old")))
        settle()
        assertNull("关掉旧对话后应彻底解绑", bridge.convIdOf(oldConv))
        assertEquals("c-new", bridge.convIdOf(newConv))
    }

    @Test
    fun concurrentCloseDuringOpenLeavesNoOrphanBinding() {
        val openEntered = CountDownLatch(1)
        val openGate = gate()
        transport.onCall("open") {
            openEntered.countDown()
            openGate.await(5, TimeUnit.SECONDS)
            buildJsonObject { put("conv_id", "c-orphan") }
        }
        val conv = conversations.current
        conv.applyHubSession("s-race", "", "竞态对话")
        openSession(conv, "s-race")
        assertTrue("open 应已到达中枢", openEntered.await(5, TimeUnit.SECONDS))

        bridge.conversations.closeCurrent()
        openGate.countDown()
        settle()

        assertNull("打开期间关闭不得留下孤儿绑定", bridge.convIdOf(conv))
        assertEquals(1, transport.calls("close").size)
    }

    @Test
    fun concurrentSendAndShutdownDuringOpenCleansUpWithoutCrash() {
        val openEntered = CountDownLatch(1)
        val openGate = gate()
        transport.onCall("open") {
            openEntered.countDown()
            openGate.await(5, TimeUnit.SECONDS)
            buildJsonObject { put("conv_id", "c-never") }
        }
        val conv = conversations.current
        conv.applyHubSession("s-shutdown", "", "关机竞态")
        openSession(conv, "s-shutdown")
        assertTrue("open 应已到达中枢", openEntered.await(5, TimeUnit.SECONDS))

        val workerBefore = workerThreads().toSet()
        bridge.conversations.send(conv, "打开中并发发送", emptyList(), emptyList(), {}) {}
        awaitNewWorkerBlocked(workerBefore)

        bridge.close()
        transport.shutdown()
        openGate.countDown()
        ShadowLooper.idleMainLooper()

        assertNull("关机后不得留下孤儿绑定", bridge.convIdOf(conv))
        val afterCloseError = AtomicReference<String?>(null)
        bridge.conversations.openSession(
            conv,
            "local",
            "s-after",
            null,
            "/workspace",
            "关机后",
            Harnesses.CLAUDE,
        )
        bridge.conversations.send(
            conv,
            "关机后消息",
            emptyList(),
            emptyList(),
            onFailed = { afterCloseError.set(it) },
            onDone = {},
        )
        ShadowLooper.idleMainLooper()
        assertEquals(Strings.coreConvHostLost(), afterCloseError.get())
    }

    private fun workerThreads(): List<Thread> {
        var root = Thread.currentThread().threadGroup ?: return emptyList()
        while (root.parent != null) root = root.parent
        var buf = arrayOfNulls<Thread>(root.activeCount() + 16)
        var n = root.enumerate(buf, true)
        while (n == buf.size) {
            buf = arrayOfNulls(buf.size * 2)
            n = root.enumerate(buf, true)
        }
        return (0 until n).mapNotNull { buf[it] }.filter { it.name.startsWith("zeta-hub-worker-") }
    }

    private fun awaitNewWorkerBlocked(before: Set<Thread>) {
        val deadline = System.currentTimeMillis() + 5_000L
        while (System.currentTimeMillis() < deadline) {
            val blocked =
                workerThreads().any { thread ->
                    thread !in before &&
                        (thread.state == Thread.State.WAITING ||
                            thread.state == Thread.State.TIMED_WAITING)
                }
            if (blocked) return
            Thread.sleep(1)
        }
        fail("send 未进入等待在途 open 状态")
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
