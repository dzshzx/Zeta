package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.shots.Fixtures
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 聊天页离开一个会话的几条路：结束对话（终端里的 /exit）把进行中的也停掉，归档和“新对话”一样把进行中的留在后台； 归档的是聊天页正开着的会话时，聊天页换成空的新对话，不再显示已归档的会话。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class ConversationEndTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val cwd = Fixtures.env.defaultCwd

    private class Harness(
        val runtime: ZetaRuntime,
        val transport: InMemoryHubTransport,
    ) : AutoCloseable {
        val conversations: ConversationStore
            get() = runtime.conversations

        val sessionList: SessionList
            get() = runtime.sessionList

        fun flush() {
            runtime.host.flushSync()
            shadowOf(Looper.getMainLooper()).idle()
        }

        override fun close() {
            runtime.host.shutdown()
        }
    }

    private fun harness(): Harness {
        Settings.of(app).env = Fixtures.env
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        runtime.platform.environment.setup = SetupState.Ready
        return Harness(runtime, transport)
    }

    private fun summary(id: String) =
        SessionSummary(id, "/home/dzshzx/.claude/projects/-w/$id.jsonl", cwd, "会话 $id", "", 0)

    private fun Harness.opened(id: String, connect: Boolean = false): Conversation {
        val s = summary(id)
        sessionList.listed(sessionList.sessions + s)
        conversations.open(s)
        assertEquals(id, conversations.current.sessionId)
        val chat = conversations.current
        if (connect) {
            flush()
            val convId = checkNotNull(runtime.bridge.convIdOf(chat))
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Backends.LOCAL)
                            put("session", id)
                            put("connected", true)
                            put("process", true)
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { chat.view.connected }
        }
        return chat
    }

    @Test
    fun archivingTheOpenSessionLeavesIt() {
        harness().use { h ->
            val other = summary("s-other")
            h.sessionList.listed(listOf(other))
            h.opened("s-open")

            // 归档别的会话、取消归档：聊天页不动
            h.sessionList.archive(other, true)
            assertEquals("s-open", h.conversations.current.sessionId)
            h.sessionList.archive(summary("s-open"), false)
            assertEquals("s-open", h.conversations.current.sessionId)

            // 归档正开着的：换成空的新对话
            h.sessionList.archive(listOf(other, summary("s-open")), true)
            assertNull(h.conversations.current.sessionId)
            assertTrue(h.conversations.current.items.isEmpty())
            assertTrue(h.sessionList.sessions.single { it.id == "s-open" }.archived)
        }
    }

    @Test
    fun archivingARunningSessionLetsItFinishInTheBackground() {
        harness().use { h ->
            val running = h.opened("s-running")
            running.core { it.copy(busy = true) }
            h.sessionList.archive(summary("s-running"), true)
            assertNull(h.conversations.current.sessionId)
            assertSame(running, h.conversations.findConversation("s-running"))
        }
    }

    @Test
    fun endingStaysOnCurrentConversationAndCallsChatEnd() {
        harness().use { h ->
            val chat = h.opened("s-done", connect = true)
            h.transport.clearCalls()
            h.conversations.endCurrent()
            h.flush()
            assertSame(chat, h.conversations.current)
            assertEquals("s-done", h.conversations.current.sessionId)
            assertEquals(1, h.transport.calls("chat.end").size)
            assertEquals(0, h.transport.calls("close").size)
            // 会话还在列表里，没有归档
            assertFalse(h.sessionList.sessions.single { it.id == "s-done" }.archived)
        }
    }

    /** 和“新对话”的差别：结束当前运行中的对话只发 chat.end 停掉进程并留在当前页，不影响后台其他对话。 */
    @Test
    fun endingStopsARunningConversation() {
        harness().use { h ->
            h.opened("s-left").core { it.copy(busy = true) }
            h.conversations.startNew()
            assertTrue(h.conversations.findConversation("s-left")?.busy == true)

            val ending = h.opened("s-ended", connect = true)
            ending.core { it.copy(busy = true) }
            h.transport.clearCalls()
            h.conversations.endCurrent()
            h.flush()
            assertSame(ending, h.conversations.current)
            assertEquals(1, h.transport.calls("chat.end").size)
            // 别的在后台跑的不受影响
            assertTrue(h.conversations.findConversation("s-left")?.busy == true)
        }
    }

    @Test
    fun endingAReleasedConversationEndsItsSessionOnTheHost() {
        harness().use { h ->
            val chat = h.opened("s-idle", connect = true)
            chat.leave()
            h.flush()
            assertEquals(1, h.transport.calls("close").size)
            h.transport.clearCalls()

            h.conversations.endCurrent()
            h.flush()
            assertSame(chat, h.conversations.current)
            assertEquals(1, h.transport.calls("end").size)
        }
    }

    /** 侧栏里一起结束几个（[ConversationStore.endSessions]）：正看着的留在当前页并停进程，切到后台还在跑的停掉，未选的不受影响。 */
    @Test
    fun endingSessionsFromThePane() {
        harness().use { h ->
            val background = h.opened("s-bg", connect = true)
            background.core { it.copy(busy = true) }
            h.conversations.startNew()
            val kept = h.opened("s-kept", connect = true)
            kept.core { it.copy(busy = true) }
            h.conversations.startNew()
            val shown = h.opened("s-shown", connect = true)
            h.flush()
            h.transport.clearCalls()

            h.conversations.endSessions(
                listOf(
                    summary("s-bg"),
                    summary("s-shown"),
                    summary("s-far"),
                    summary("s-gone").copy(live = false),
                ),
            )
            h.flush()
            assertSame(shown, h.conversations.current)
            assertNull(h.conversations.findConversation("s-bg"))
            assertSame(kept, h.conversations.findConversation("s-kept"))
            assertTrue(h.transport.calls("chat.end").isNotEmpty())
            assertTrue(h.transport.calls("end").isNotEmpty())
        }
    }

    /** 结束进程后接着做的事（引用文件夹前换核心）：执行收尾回调；没打开过的对话也照做。 */
    @Test
    fun shutdownRunsTheNextStepAfterTheEnd() {
        harness().use { h ->
            val order = CopyOnWriteArrayList<String>()
            h.transport.onCall("chat.end") {
                order += "chat.end"
                InMemoryHubTransport.OK_REPLY
            }
            val chat = h.opened("s-restart", connect = true)
            chat.shutdown { order += "after" }
            assertTrue(waitUntil { "after" in order })
            assertTrue("chat.end" in order)

            Conversation(h.conversations, cwd, null, "").shutdown { order += "never opened" }
            assertTrue(waitUntil { "never opened" in order })
        }
    }

    /** 空白新对话经 ensureOpened 向中枢发起打开后，在首次投影到达前离开或结束仍会正常释放；从未打开过的空白对话不发多余 close。 */
    @Test
    fun releasingBlankConversationRespectsOpenedState() {
        harness().use { h ->
            val untouched = h.conversations.current
            untouched.leave()
            h.flush()
            assertTrue("从未打开过的空白对话不应发 close", h.transport.calls("close").isEmpty())

            h.conversations.startNew()
            h.flush()
            assertEquals("startNew 会经 ensureOpened 打开空白对话", 1, h.transport.calls("new").size)
            h.transport.clearCalls()
            h.conversations.current.leave()
            h.flush()
            assertEquals("已发起打开的空白对话离开时应发 close", 1, h.transport.calls("close").size)
        }
    }

    /** 归档当前正在运行的会话时带 releaseCurrent=true 结束：不把该会话滞留在后台 parked 集合中。 */
    @Test
    fun archivingCurrentActiveSessionReleasesInsteadOfParking() {
        harness().use { h ->
            val active = h.opened("s-arch-active", connect = true)
            active.core { it.copy(busy = true) }
            h.transport.clearCalls()

            h.conversations.endSessions(listOf(summary("s-arch-active")), releaseCurrent = true)
            h.sessionList.archive(listOf(summary("s-arch-active")), true)
            h.flush()

            assertNull("归档后当前页应切为空白新对话", h.conversations.current.sessionId)
            assertNull(
                "已结束并归档的会话不应滞留在 liveConversations/parked 中",
                h.conversations.findConversation("s-arch-active"),
            )
            assertEquals(1, h.transport.calls("chat.end").size)
        }
    }

    /** 结束当前会话失败时向该对话写入错误提示，而非静默吞掉。 */
    @Test
    fun endingFailureAddsErrorNotice() {
        harness().use { h ->
            val chat = h.opened("s-fail-end", connect = true)
            h.transport.failCall("chat.end", "stop failed")

            assertTrue(chat.endProcess())
            awaitCore {
                chat.items.any { it is NoticeItem && it.error && "stop failed" in it.text }
            }
        }
    }
}
