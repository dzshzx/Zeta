package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.ui.test.onNodeWithContentDescription
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.conv.McpLogin
import com.dzshzx.zeta.core.conv.McpServer
import com.dzshzx.zeta.core.conv.McpServerStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.chat.McpActions
import com.dzshzx.zeta.ui.chat.McpPanelState
import com.dzshzx.zeta.ui.chat.McpSheet
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

/** Claude Code 对话的 MCP 服务器面板（列表、登录视图）和启动选项弹窗。 */
class McpShots : ShotTest() {
    /** 核心给的样子（小字是核心按简体中文写好的）。 */
    private val servers =
        listOf(
            McpServer(
                "github",
                McpServerStatus.Connected,
                action = McpServer.ACTION_TOGGLE,
                canLogout = true,
                summary = "已连接 · 26 个工具 · 用户级",
            ),
            McpServer(
                "playwright",
                McpServerStatus.Disabled,
                action = McpServer.ACTION_TOGGLE,
                summary = "已关闭 · 项目级",
            ),
            McpServer(
                "notion",
                McpServerStatus.NeedsAuth,
                action = McpServer.ACTION_LOGIN,
                summary = "需要登录 · http",
            ),
            McpServer(
                "local-db",
                McpServerStatus.Failed,
                action = McpServer.ACTION_RECONNECT,
                summary = "ECONNREFUSED: Unable to connect",
            ),
            McpServer("search", McpServerStatus.Pending, summary = "连接中"),
            McpServer(
                "phone",
                McpServerStatus.Connected,
                builtin = true,
                summary = "已连接 · 手机工具 · Zeta 提供",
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
        val runtime = chatRuntime()
        val state = panelState()
        shoot("mcp-panel") { Sheet(runtime, state) }
    }

    @Test
    fun login() {
        val runtime = chatRuntime()
        val state = panelState(McpLogin("https://mcp.notion.example/authorize?client=zeta", true))
        runBlocking { state.startLogin("notion") }
        shoot("mcp-login") { Sheet(runtime, state) }
    }

    @Test
    fun loginWithoutCallback() {
        val runtime = chatRuntime()
        val state = panelState(McpLogin("https://claude.ai/connectors/gmail", false))
        runBlocking { state.startLogin("claude.ai Gmail") }
        shoot("mcp-login-no-callback") { Sheet(runtime, state) }
    }

    @Test
    fun claudeLaunchDialog() {
        val runtime = Fixtures.readyRuntime(app)
        shoot(
            "claude-launch-dialog",
            prepare = {
                tapNode(onNodeWithContentDescription(Strings.componentsMore()))
                tap(Strings.composerLaunch())
            },
        ) {
            Chat(runtime)
        }
    }

    /** 面板盖在聊天页上（和聊天页里一样，放在最外层的 Scaffold 里）。 */
    @Composable
    private fun Sheet(runtime: ZetaRuntime, state: McpPanelState) {
        Scaffold {
            Box {
                Chat(runtime)
                McpSheet(show = true, state = state, onDismissRequest = {})
            }
        }
    }

    @Composable
    private fun Chat(runtime: ZetaRuntime) {
        ProvideAppModules(runtime) {
            ChatScreen(
                onOpenPane = {},
                onOpenSettings = {},
                onOpenInstall = {},
                onOpenLogin = {},
            )
        }
    }

    private fun chatRuntime(): ZetaRuntime =
        Fixtures.readyRuntime(app).also {
            it.showChat(
                "查构建",
                listOf(
                    UserItem("u1", "看一下最近一次构建为什么失败"),
                    AnswerItem("a1", "我先看一下最近一次构建的日志。", streaming = false),
                ),
            )
        }
}
