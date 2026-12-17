package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubChatDecoder
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.ui.Fixtures
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SessionHandoffTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun json(text: String) = Json.parseToJsonElement(text)

    private fun occupant(text: String) = Occupant.of(json(text).jsonObject)

    @Test
    fun occupantField() {
        assertNull(occupant("""{"status":null,"waiting_for":null,"hands_over":true}"""))
        assertEquals(
            Occupant("waiting", "approve Bash"),
            occupant("""{"status":"waiting","waiting_for":"approve Bash","hands_over":true}"""),
        )
        assertEquals(
            Occupant("busy", handsOver = false),
            occupant("""{"status":"busy","waiting_for":null,"hands_over":false}"""),
        )
        assertEquals(Occupant(Occupant.UNKNOWN), occupant("""{"hands_over":true}"""))
        assertEquals(
            Occupant("idle", app = "zeta-dev", device = "Xiaomi 17"),
            occupant(
                """{"status":"idle","waiting_for":null,"hands_over":true,"app":"zeta-dev","device":"Xiaomi 17"}""",
            ),
        )
        assertEquals(
            Occupant("idle", app = "terminal", local = true),
            occupant(
                """{"status":"idle","hands_over":true,"app":"terminal","device":"","local":true}""",
            ),
        )
        assertEquals(
            Occupant("busy", handsOver = false, app = "agy", harness = "agy"),
            occupant("""{"status":"busy","hands_over":false,"app":"agy","harness":"agy"}"""),
        )
    }

    @Test
    fun handoffCardDecodesFromHubChat() {
        val chatJson =
            json(
                    """{"conv_id":"c1","backend":"local","blocked":true,""" +
                        """"handoff":{"title":"对话正在 work-pc 的终端中运行","summary":"当前空闲。",""" +
                        """"button":"接管对话","enabled":true,"place":"work-pc 的终端中"}}""",
                )
                .jsonObject
        val decoded = HubChatDecoder.decodeChat(chatJson)
        val card = decoded.state.handoff
        assertEquals(
            HandoffCard(
                title = "对话正在 work-pc 的终端中运行",
                summary = "当前空闲。",
                button = "接管对话",
                enabled = true,
                place = "work-pc 的终端中",
            ),
            card,
        )
        val unblocked =
            HubChatDecoder.decodeChat(json("""{"conv_id":"c2","blocked":false}""").jsonObject)
        assertNull(unblocked.state.handoff)
    }

    @Test
    fun handoffResult() {
        assertEquals(
            HandoffResult.Handed,
            HandoffResult.of(json("""{"handed":true,"status":null}""")),
        )
        assertEquals(
            HandoffResult.Stuck,
            HandoffResult.of(json("""{"handed":false,"status":"stuck"}""")),
        )
        assertEquals(
            HandoffResult.Busy,
            HandoffResult.of(json("""{"handed":false,"status":"shell"}""")),
        )
        assertTrue(HandoffResult.of(null) is HandoffResult.Failed)
    }

    @Test
    fun cardFollowsTheCore() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime =
            testRuntime(
                app,
                transport = transport,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        runtime.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
        runtime.deviceSettings.selectBackend(Fixtures.workstation.id)
        runtime.conversations.renewBlank()
        try {
            val idleCard =
                HandoffCard(
                    title = "对话正在别处运行",
                    summary = "当前空闲。",
                    button = "接管对话",
                    enabled = true,
                )
            val idleCardJson =
                json("""{"title":"对话正在别处运行","summary":"当前空闲。","button":"接管对话","enabled":true}""")
                    .jsonObject
            val busyCardJson =
                json(
                        """{"title":"对话正在别处运行","summary":"正在回答，本轮结束后可以接管。",""" +
                            """"button":"等待对方空闲","enabled":false}""",
                    )
                    .jsonObject
            runtime.conversations.open(SessionSummary("s-held", "", "/workspace/claude", "", "", 0))
            val chat = runtime.conversations.current
            runtime.host.flushSync()
            val convId = checkNotNull(runtime.bridge.convIdOf(chat))
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Fixtures.workstation.id)
                            put("session", "s-held")
                            put("connected", true)
                            put("blocked", true)
                            put(
                                "occupant",
                                json("""{"status":"idle","hands_over":true}""").jsonObject,
                            )
                            put("handoff", idleCardJson)
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { chat.blockedByExternal && chat.handoffCard != null }
            assertEquals(Occupant(Occupant.IDLE), chat.occupant)
            assertEquals(idleCard, chat.handoffCard)

            chat.handoff.handOver()
            transport.awaitCall("handover")
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Fixtures.workstation.id)
                            put("session", "s-held")
                            put("connected", true)
                            put("blocked", true)
                            put("handing", false)
                            put("handoff_problem", "对方没有退出，请先在终端关闭后再试")
                            put(
                                "occupant",
                                json("""{"status":"idle","hands_over":true}""").jsonObject,
                            )
                            put("handoff", idleCardJson)
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitMain { !chat.handoff.handing }
            assertTrue(chat.handoff.problem.orEmpty().contains("没有退出"))
            assertTrue(chat.blockedByExternal)

            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Fixtures.workstation.id)
                            put("session", "s-held")
                            put("connected", true)
                            put("blocked", true)
                            put(
                                "occupant",
                                json("""{"status":"busy","hands_over":false}""").jsonObject,
                            )
                            put("handoff", busyCardJson)
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { chat.occupant?.status == "busy" }
            assertNull(chat.handoff.problem)
            assertFalse(chat.handoffCard!!.enabled)

            transport.clearCalls()
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Fixtures.workstation.id)
                            put("session", "s-held")
                            put("connected", true)
                            put("blocked", false)
                        },
                    ),
                foregroundConvId = convId,
            )
            awaitCore { !chat.blockedByExternal }
            assertNull(chat.occupant)
            assertNull(chat.handoffCard)
            assertTrue(transport.calls("handover").isEmpty())
        } finally {
            runtime.host.shutdown()
        }
    }
}
