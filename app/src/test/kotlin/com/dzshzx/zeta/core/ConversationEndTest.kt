package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.conv.CrewGroup
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.ui.CrewSamples
import com.dzshzx.zeta.ui.Fixtures
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class ConversationEndTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val cwd = Fixtures.workstation.defaultCwd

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
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        runtime.deviceSettings.useHost(Fixtures.workstation)
        runtime.conversations.renewBlank()
        return Harness(runtime, transport)
    }

    private fun summary(id: String) =
        SessionSummary(
            id,
            "/home/dzshzx/.codex/sessions/2026/12/05/$id.jsonl",
            cwd,
            "会话 $id",
            "",
            0,
        )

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
                            put("backend", Fixtures.workstation.id)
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

            h.sessionList.archive(other, true)
            h.flush()
            assertEquals("s-open", h.conversations.current.sessionId)
            h.sessionList.archive(summary("s-open"), false)
            h.flush()
            assertEquals("s-open", h.conversations.current.sessionId)

            h.sessionList.archive(listOf(other, summary("s-open")), true)
            h.flush()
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
            h.flush()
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
            assertFalse(h.sessionList.sessions.single { it.id == "s-done" }.archived)
        }
    }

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

    @Test
    fun archivingDefersLocalUpdateUntilHubConfirms() {
        harness().use { h ->
            h.opened("s-busy", connect = true)
            h.transport.onCall("archive") { params ->
                if (params.bool("confirmed") == true) {
                    InMemoryHubTransport.OK_REPLY
                } else {
                    buildJsonObject {
                        put("ok", false)
                        put(
                            "confirm",
                            buildJsonObject {
                                put("title", "归档并结束这个对话？")
                                put("summary", "该对话仍在进行，结束将一并停止。")
                                put("button", "归档")
                            },
                        )
                    }
                }
            }
            var asked: ActionConfirm? = null
            h.sessionList.archive(summary("s-busy"), true, onConfirm = { asked = it })
            h.flush()
            assertEquals(
                ActionConfirm("归档并结束这个对话？", "该对话仍在进行，结束将一并停止。", "归档"),
                asked,
            )
            assertEquals("未确认前不应切走当前对话", "s-busy", h.conversations.current.sessionId)
            assertFalse(h.sessionList.sessions.single { it.id == "s-busy" }.archived)

            h.sessionList.archive(summary("s-busy"), true, confirmed = true)
            h.flush()
            assertNull(h.conversations.current.sessionId)
            assertTrue(h.sessionList.sessions.single { it.id == "s-busy" }.archived)
        }
    }

    @Test
    fun sendExitSurfacesHubConfirmWithoutErrorNotice() {
        harness().use { h ->
            val chat = h.opened("s-exit", connect = true)
            h.transport.onCall("chat.send") {
                buildJsonObject {
                    put("ok", false)
                    put(
                        "confirm",
                        buildJsonObject {
                            put("title", "结束这个对话？")
                            put("summary", "该对话仍在进行。")
                            put("button", "结束")
                        },
                    )
                }
            }
            var asked: ActionConfirm? = null
            chat.send("/exit", onConfirmEnd = { asked = it })
            h.flush()
            assertEquals(ActionConfirm("结束这个对话？", "该对话仍在进行。", "结束"), asked)
            assertFalse(chat.busy)
            assertTrue("不应插入发送失败提示", chat.items.isEmpty())
        }
    }

    @Test
    fun sendExitForwardsDraftAttachmentCountToHub() {
        harness().use { h ->
            val chat = h.opened("s-exit-att", connect = true)
            var sentAttachmentCount: String? = null
            h.transport.onCall("chat.send") { params ->
                sentAttachmentCount = params["attachment_count"]?.toString()
                buildJsonObject { put("ok", true) }
            }
            chat.send("/exit", attachmentCount = 1)
            h.flush()
            assertEquals("1", sentAttachmentCount)
        }
    }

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

    @Test
    fun hubCloseClearsCanEndAndRemovedForegroundArchiveDoesNotParkZombie() {
        harness().use { h ->
            val chat = h.opened("s-live", connect = true)
            chat.core { it.copy(process = true, busy = true, canEnd = true) }
            assertTrue(chat.canEnd)
            val convId = h.runtime.bridge.convIdOf(chat)!!

            h.transport.onCall("archive") {
                h.transport.pushConversationsDelta(
                    conversations = emptyList(),
                    full = false,
                    removedConvIds = listOf(convId),
                )
                InMemoryHubTransport.OK_REPLY
            }
            h.sessionList.archive(summary("s-live"), archived = true, confirmed = true)
            h.flush()

            assertFalse("中枢移除对话后 canEnd 必须清零", chat.canEnd)
            assertFalse("中枢移除对话后 active 必须清零", chat.active)
            assertNull("归档当前活跃对话后不应作为僵尸对话滞留在 parked", h.conversations.findConversation("s-live"))
        }
    }

    @Test
    fun closingOnlyKeepsRecordsWithFinishedWorkflows() {
        harness().use { h ->
            val chat = h.opened("s-records", connect = true)
            val done = CrewSamples.finished
            val active = CrewSamples.run.copy(id = "running")
            val retained = CrewGroup(workflows = listOf(done.id), hidden = listOf("w1"))
            chat.core {
                it.copy(
                    workflows = listOf(done, active),
                    swarmCrew = CrewSamples.crew,
                    crewRecords =
                        mapOf(
                            "ended" to retained,
                            "active" to
                                CrewGroup(workflows = listOf(active.id), hidden = listOf("w2")),
                            "team" to CrewGroup(swarm = true, hidden = listOf("s1")),
                            "later" to CrewGroup(hidden = listOf("s2")),
                            "mixed" to
                                CrewGroup(
                                    workflows = listOf(done.id, active.id),
                                    swarm = true,
                                    hidden = listOf("s3"),
                                ),
                        ),
                )
            }
            chat.applyHubClosed()
            assertEquals(listOf(done), chat.workflows)
            assertNull(chat.swarmCrew)
            assertEquals(
                mapOf("ended" to retained, "mixed" to CrewGroup(workflows = listOf(done.id))),
                chat.crewRecords,
            )
        }
    }
}
