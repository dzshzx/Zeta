package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.McpLogin
import com.dzshzx.zeta.core.conv.McpServer
import com.dzshzx.zeta.core.conv.McpServerStatus
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.chat.McpActions
import com.dzshzx.zeta.ui.chat.McpPanelState
import com.dzshzx.zeta.ui.chat.McpSheet
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

/** Claude Code 对话的 MCP 服务器面板（列表、登录视图）和启动选项弹窗。 */
class McpShots : ShotTest() {
    private val servers =
        listOf(
            McpServer(
                "github",
                McpServerStatus.Connected,
                transport = "http",
                scope = "user",
                tools = List(26) { "t$it" },
            ),
            McpServer(
                "playwright",
                McpServerStatus.Disabled,
                transport = "stdio",
                scope = "project",
            ),
            McpServer("notion", McpServerStatus.NeedsAuth, transport = "http", scope = "user"),
            McpServer(
                "local-db",
                McpServerStatus.Failed,
                error = "ECONNREFUSED: Unable to connect",
                transport = "stdio",
                scope = "local",
            ),
            McpServer("search", McpServerStatus.Pending, transport = "stdio", scope = "user"),
            McpServer(
                "phone",
                McpServerStatus.Connected,
                transport = "sdk",
                tools = List(30) { "p$it" },
            ),
        )

    /** 照录好的样子答，不连核心。 */
    private inner class Canned(private val login: McpLogin) : McpActions {
        override fun status() = servers

        override fun toggle(name: String, enabled: Boolean) = servers

        override fun reconnect(name: String) = servers

        override fun logout(name: String) = servers

        override fun login(name: String) = login

        override fun loginCallback(name: String, callbackUrl: String) = servers
    }

    private fun panelState(login: McpLogin = McpLogin("", false)) =
        McpPanelState(Canned(login), Dispatchers.Unconfined)

    @Test
    fun panel() {
        val hub = chatHub()
        val state = panelState()
        shoot("mcp-panel") { Sheet(hub, state) }
    }

    @Test
    fun login() {
        val hub = chatHub()
        val state = panelState(McpLogin("https://mcp.notion.example/authorize?client=zeta", true))
        runBlocking { state.startLogin("notion") }
        shoot("mcp-login") { Sheet(hub, state) }
    }

    @Test
    fun loginWithoutCallback() {
        val hub = chatHub()
        val state = panelState(McpLogin("https://claude.ai/connectors/gmail", false))
        runBlocking { state.startLogin("claude.ai Gmail") }
        shoot("mcp-login-no-callback") { Sheet(hub, state) }
    }

    @Test
    fun claudeLaunchDialog() {
        val hub = Fixtures.readyHub(app)
        shoot("claude-launch-dialog", prepare = { onNodeWithText("启动项").performClick() }) {
            Chat(hub)
        }
    }

    /** 面板盖在聊天页上（和聊天页里一样，放在最外层的 Scaffold 里）。 */
    @Composable
    private fun Sheet(hub: ConversationHub, state: McpPanelState) {
        Scaffold {
            Box {
                Chat(hub)
                McpSheet(show = true, state = state, onDismissRequest = {})
            }
        }
    }

    @Composable
    private fun Chat(hub: ConversationHub) {
        ChatScreen(
            hub = hub,
            onOpenPane = {},
            onOpenSettings = {},
            onOpenInstall = {},
            onOpenLogin = {},
        )
    }

    private fun chatHub(): ConversationHub =
        Fixtures.readyHub(app).also {
            it.showChat(
                "查构建",
                listOf(
                    UserItem("u1", "看一下最近一次构建为什么失败"),
                    AnswerItem("a1", "我先看一下最近一次构建的日志。", streaming = false),
                ),
            )
        }
}
