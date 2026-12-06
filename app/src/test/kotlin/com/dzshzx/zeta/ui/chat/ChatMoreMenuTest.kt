package com.dzshzx.zeta.ui.chat

import android.content.ClipboardManager
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Occupant
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.SessionRef
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 聊天页顶栏「更多」菜单里跟着对话变的几项：复制会话链接（有会话号才有）、结束对话（一律先弹确认框，确认前什么都不动； 会话被别处的 Claude Code
 * 占着时结束的是那边的进程），以及输入栏上的负载标识（对话里有了消息才显示）。借截图测试的 Robolectric 环境，不出图。
 */
class ChatMoreMenuTest : ShotTest() {
    private lateinit var runtime: ZetaRuntime
    private lateinit var transport: InMemoryHubTransport

    /**
     * 侧栏经中枢 `end` RPC
     * 发出的「结束」请求（[com.dzshzx.zeta.core.SessionList.end]、[com.dzshzx.zeta.core.SessionList.endElsewhere]）。
     */
    private val ended = CopyOnWriteArrayList<List<SessionRef>>()

    private fun show() {
        transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("end") { params ->
                ended +=
                    params["sessions"]?.jsonArray.orEmpty().map {
                        val obj = it.jsonObject
                        SessionRef(obj.str("backend").orEmpty(), obj.str("id").orEmpty())
                    }
                InMemoryHubTransport.OK_REPLY
            }
        runtime = Fixtures.readyRuntime(app, transport = transport)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
    }

    /** 从侧栏打开会话 [id]，等它连上中枢并推来状态。 */
    private fun open(id: String, extra: JsonObjectBuilder.() -> Unit = {}): Conversation {
        val summary =
            SessionSummary(
                id,
                "/home/dzshzx/.claude/projects/-w/$id.jsonl",
                Fixtures.env.defaultCwd,
                "会话 $id",
                "",
                0,
            )
        compose.runOnUiThread {
            runtime.sessionList.listed(runtime.sessionList.sessions + summary)
            runtime.conversations.open(summary)
        }
        transport.awaitCall("open")
        runtime.bridge.flush()
        val chat = runtime.conversations.current
        val convId = runtime.bridge.convIdOf(chat)!!
        transport.pushChat(convId, full = true) {
            put("session", id)
            put("title", "会话 $id")
            extra()
        }
        awaitCore { chat.view.connected }
        compose.waitForIdle()
        return chat
    }

    private fun openMenu() =
        compose.tapNode(compose.onNodeWithContentDescription(Strings.componentsMore()))

    private fun sent(method: String) = transport.calls(method).isNotEmpty()

    /** 空白新对话还没有会话号：菜单里没有「复制会话链接」。 */
    @Test
    fun blankConversationHasNoSessionLink() {
        show()
        openMenu()
        assertEquals(1, placed(Strings.chatNewChat()))
        assertEquals(0, placed(Strings.chatCopySessionLink()))
    }

    /** 有了会话号：菜单里有「复制会话链接」，点了把核心给的链接整段放进剪贴板。 */
    @Test
    fun copySessionLinkPutsTheLinkOnTheClipboard() {
        show()
        val link = "Claude Code session s-link\ncwd: /workspace/claude"
        compose.runOnUiThread {
            runtime.conversations.current.core { it.copy(session = "s-link", sessionLink = link) }
        }
        openMenu()
        compose.tap(Strings.chatCopySessionLink())
        val clipboard = app.getSystemService(ClipboardManager::class.java)
        assertEquals(link, clipboard.primaryClip?.getItemAt(0)?.text?.toString())
    }

    /** 「结束对话」先弹确认框：框开着时对话照旧、不发 chat.end；确认后换成空白新对话，背后的进程结束。闲着和进行中各走一遍。 */
    @Test
    fun endAsksFirstThenEnds() {
        show()
        for ((id, busy) in listOf("s-idle" to false, "s-busy" to true)) {
            val chat = open(id)
            if (busy) compose.runOnUiThread { chat.core { it.copy(busy = true) } }
            transport.clearCalls()

            openMenu()
            compose.tap(Strings.chatEndChat())
            assertEquals(1, placed(Strings.chatEndTitle()))
            val summary = if (busy) Strings.chatEndSummaryActive() else Strings.chatEndSummaryIdle()
            assertEquals("$id 的说明", 1, placed(summary))
            runtime.bridge.flush()
            compose.runOnIdle {
                assertSame("还没确认就换了对话", chat, runtime.conversations.current)
                assertFalse("还没确认就结束了", sent("chat.end"))
            }

            compose.tap(Strings.chatEnd())
            runtime.bridge.flush()
            compose.runOnIdle {
                assertNull(runtime.conversations.current.sessionId)
                assertNull(runtime.conversations.findConversation(id))
                assertTrue("$id 确认后没结束进程", sent("chat.end"))
            }
            assertEquals(0, placed(Strings.chatEndTitle()))
        }
        assertEquals("自己的对话不经侧栏去结束别处的进程", emptyList<List<SessionRef>>(), ended)
    }

    /** 会话被 Zeta 之外的 Claude Code 占着：确认框说在哪，确认后请中枢结束那边的进程（end）。 */
    @Test
    fun endingAnExternalSessionEndsTheOtherProcess() {
        show()
        val chat =
            open("s-held") {
                put("blocked", true)
                put("occupant", buildJsonObject { put("status", Occupant.IDLE) })
                put(
                    "handoff",
                    buildJsonObject {
                        put("title", "对话正在别处运行")
                        put("summary", "当前空闲。")
                        put("button", "接管对话")
                        put("enabled", true)
                        put(
                            "end_summary",
                            "该对话正在 work-pc 的终端中运行，结束会停止对应进程并中断正在进行的操作。",
                        )
                    },
                )
            }
        awaitCore { chat.blockedByExternal && chat.handoffCard != null }
        compose.waitForIdle()

        openMenu()
        compose.tap(Strings.chatEndChat())
        assertEquals(1, placed(endConfirmSummary(true, chat.handoffCard, busy = false)))
        runtime.bridge.flush()
        compose.runOnIdle {
            assertSame(chat, runtime.conversations.current)
            assertEquals("还没确认就去结束别处的进程了", emptyList<List<SessionRef>>(), ended)
        }

        compose.tap(Strings.chatEnd())
        runtime.bridge.flush()
        compose.runOnIdle {
            assertNull(runtime.conversations.current.sessionId)
            assertEquals(listOf(listOf(SessionRef(Backends.LOCAL, "s-held"))), ended)
        }
    }

    /** 负载标识：还没发过消息的新对话里没有，也不去问；对话里有了消息就显示读到的数。 */
    @Test
    fun hostLoadShowsOnceTheConversationHasMessages() {
        show()
        transport.onCore("system.cpu") {
            Json.parseToJsonElement("""{"percent":42,"cores":8}""")
        }
        val load = hasContentDescription(Strings.chatDeviceLoad(), substring = true)
        compose.onAllNodes(load).assertCountEquals(0)
        compose.runOnIdle {
            assertTrue("空白新对话也在问负载", transport.coreCalls("system.cpu").isEmpty())
        }

        compose.runOnUiThread {
            runtime.showChat(
                "列文件",
                listOf(UserItem("u1", "列一下文件"), AnswerItem("a1", "好的。", streaming = false)),
            )
        }
        val cpu = hasContentDescription(Strings.chatDeviceLoadCpu(42))
        awaitMain { compose.onAllNodes(cpu).fetchSemanticsNodes().isNotEmpty() }
        compose.onAllNodes(cpu).assertCountEquals(1)
    }
}
