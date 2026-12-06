package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.hub.HubChatDecoder
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.ui.chat.endConfirmSummary
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 交接：核心 conv.state 的 occupant、中枢下发的 handoff 卡片与 conv.handoff 的 result 怎么读，
 * 「别处运行」卡片怎么跟着核心走，以及结束确认框如何优先使用中枢下发的 end_summary。
 */
@RunWith(RobolectricTestRunner::class)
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
        // 没有 status 的当作还占着、看不出忙闲
        assertEquals(Occupant(Occupant.UNKNOWN), occupant("""{"hands_over":true}"""))
        // 是什么应用、在哪台设备上：可省，空串当没给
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
        // 占着的是哪种工具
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
                        """"button":"接管对话","enabled":true,"place":"work-pc 的终端中",""" +
                        """"end_summary":"该对话正在 work-pc 的终端中运行，结束会停止对应进程。"}}""",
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
                endSummary = "该对话正在 work-pc 的终端中运行，结束会停止对应进程。",
            ),
            card,
        )
        val unblocked =
            HubChatDecoder.decodeChat(json("""{"conv_id":"c2","blocked":false}""").jsonObject)
        assertNull(unblocked.state.handoff)
    }

    @Test
    fun endConfirmPrefersHubHandoffSummary() {
        val withSummary =
            HandoffCard(
                title = "对话正在 work-pc 的终端中运行",
                summary = "当前空闲。",
                button = "接管对话",
                enabled = true,
                place = "work-pc 的终端中",
                endSummary = "该对话正在 work-pc 的终端中运行，结束会停止对应进程。",
            )
        assertEquals(
            withSummary.endSummary,
            endConfirmSummary(external = true, handoff = withSummary, busy = false),
        )
        assertEquals(
            Strings.chatEndSummaryAt(Strings.chatPlaceElsewhere()),
            endConfirmSummary(external = true, handoff = null, busy = false),
        )
        assertEquals(
            Strings.chatEndSummaryAt(Strings.chatPlaceElsewhere()),
            endConfirmSummary(
                external = true,
                handoff = withSummary.copy(endSummary = ""),
                busy = false,
            ),
        )
        assertEquals(
            Strings.chatEndSummaryActive(),
            endConfirmSummary(external = false, handoff = null, busy = true),
        )
        assertEquals(
            Strings.chatEndSummaryIdle(),
            endConfirmSummary(external = false, handoff = null, busy = false),
        )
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
                            put("backend", Backends.LOCAL)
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

            // 接管没成（那边没退）：说明原因，输入栏照旧不放开
            chat.handoff.handOver()
            transport.awaitCall("handover")
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Backends.LOCAL)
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

            // 核心查到那边换了样子：卡片照新的说，上次没接成的原因不再作数
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Backends.LOCAL)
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

            // 那边自己退出了：核心解开 blocked、清掉 occupant 与 handoff，客户端不发 handover
            transport.clearCalls()
            transport.pushConversationsDelta(
                conversations =
                    listOf(
                        buildJsonObject {
                            put("conv_id", convId)
                            put("backend", Backends.LOCAL)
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
