package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.conv.McpLogin
import com.dzshzx.zeta.core.conv.McpServer
import com.dzshzx.zeta.core.conv.McpServerStatus
import com.dzshzx.zeta.i18n.UiLanguage
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/** MCP 面板的状态：按状态给的操作和小字、整份替换、出错落在哪、登录视图的进出。 */
class McpPanelStateTest {
    @Before
    fun source() {
        UiLanguage.current = UiLanguage.SOURCE
    }

    private fun server(
        name: String,
        status: McpServerStatus,
        transport: String = "stdio",
        scope: String = "user",
        error: String = "",
        tools: Int = 0,
    ) =
        McpServer(
            name = name,
            status = status,
            transport = transport,
            scope = scope,
            error = error,
            tools = List(tools) { "t$it" },
        )

    private val github = server("github", McpServerStatus.Connected, "http", tools = 26)
    private val playwright = server("playwright", McpServerStatus.Disabled, scope = "project")
    private val notion = server("notion", McpServerStatus.NeedsAuth, "http")
    private val db = server("local-db", McpServerStatus.Failed, error = "ECONNREFUSED")
    private val starting = server("slow", McpServerStatus.Pending)
    private val phone = server("phone", McpServerStatus.Connected, "sdk", tools = 30)

    /** 假的操作：按方法给定好的结果或异常，记下调用。 */
    private class FakeActions : McpActions {
        val calls = mutableListOf<String>()
        var servers: List<McpServer> = emptyList()
        var failure: Exception? = null
        var login = McpLogin("", false)
        /** 交回网址的请求还没答时做的事（用户在等的时候点了取消）。 */
        var whileSubmitting: () -> Unit = {}

        private fun answer(call: String): List<McpServer> {
            calls += call
            failure?.let { throw it }
            return servers
        }

        override fun status() = answer("status")

        override fun toggle(name: String, enabled: Boolean) = answer("toggle $name $enabled")

        override fun reconnect(name: String) = answer("reconnect $name")

        override fun logout(name: String) = answer("logout $name")

        override fun login(name: String): McpLogin {
            calls += "login $name"
            failure?.let { throw it }
            return login
        }

        override fun loginCallback(name: String, callbackUrl: String): List<McpServer> {
            whileSubmitting()
            return answer("callback $name $callbackUrl")
        }
    }

    private val actions = FakeActions()
    private val state = McpPanelState(actions, Dispatchers.Unconfined)

    @Test
    fun eachStatusGetsOneActionAndZetasOwnGetsNone() {
        assertEquals(
            listOf(
                McpRowAction.SwitchOn,
                McpRowAction.SwitchOff,
                McpRowAction.Login,
                McpRowAction.Reconnect,
                McpRowAction.None,
                McpRowAction.None,
            ),
            listOf(github, playwright, notion, db, starting, phone).map { it.rowAction() },
        )
        // Zeta 挂的就算出错了也不给操作
        assertEquals(
            McpRowAction.None,
            server("phone", McpServerStatus.Failed, "sdk").rowAction(),
        )
    }

    @Test
    fun summarySaysTheStatusAndWhatMatters() {
        assertEquals("已连接 · 26 个工具 · 用户级", github.summary())
        assertEquals("已关闭 · 项目级", playwright.summary())
        assertEquals(
            "已关闭 · claude.ai 连接器",
            server("x", McpServerStatus.Disabled, scope = "claudeai").summary(),
        )
        assertEquals("需要登录 · http", notion.summary())
        assertEquals("ECONNREFUSED", db.summary())
        assertEquals("连接失败", server("x", McpServerStatus.Failed).summary())
        assertEquals("连接中", starting.summary())
        assertEquals("已连接 · 手机工具 · Zeta 提供", phone.summary())
        // 认不出的状态和配置来源照原文
        assertEquals(
            "rebooting",
            McpServer("x", McpServerStatus.Other, statusText = "rebooting").summary(),
        )
        assertEquals(
            "已关闭 · dynamic",
            server("x", McpServerStatus.Disabled, scope = "dynamic").summary(),
        )
    }

    @Test
    fun refreshSplitsZetasOwnIntoTheLastGroup() = runBlocking {
        actions.servers = listOf(phone, github, notion)
        state.refresh()
        assertEquals(listOf(github, notion), state.configured)
        assertEquals(listOf(phone), state.providedByZeta)
        assertNull(state.error)
        assertTrue(!state.loading)

        // 没取成：原因放在列表上方，之前的列表留着
        actions.failure = ServeError("Claude Code 未能完成：boom")
        state.refresh()
        assertEquals("Claude Code 未能完成：boom", state.error)
        assertEquals(listOf(github, notion), state.configured)
    }

    @Test
    fun rowActionsReplaceTheWholeListOrLeaveTheReasonOnThatRow() = runBlocking {
        actions.servers = listOf(github, db)
        state.refresh()
        actions.servers = listOf(github.copy(status = McpServerStatus.Disabled), db)
        state.toggle("github", false)
        assertEquals(McpServerStatus.Disabled, state.servers!!.first().status)

        actions.failure = ServeError("Claude Code 未能完成：still down")
        state.reconnect("local-db")
        assertEquals(mapOf("local-db" to "Claude Code 未能完成：still down"), state.rowErrors)
        assertTrue(state.busy.isEmpty())
        assertNull(state.error)

        // 下一次成了，各行的原因一起清掉
        actions.failure = null
        actions.servers = listOf(github)
        state.logout("github")
        assertTrue(state.rowErrors.isEmpty())
        assertEquals(
            listOf("status", "toggle github false", "reconnect local-db", "logout github"),
            actions.calls,
        )
    }

    @Test
    fun loginOpensTheLoginViewAndASubmittedCallbackClosesIt() = runBlocking {
        actions.servers = listOf(notion)
        state.refresh()
        actions.login = McpLogin("https://a.example/auth", callbackExpected = true)
        assertEquals("https://a.example/auth", state.startLogin("notion"))
        assertEquals(McpLoginView("notion", "https://a.example/auth", true), state.login)
        assertTrue(state.busy.isEmpty())

        // 网址不对：留在登录视图，显示原因，可以再交
        actions.failure = ServeError("Claude Code 未能完成：missing code")
        state.submitCallback("  http://localhost:1/x  ")
        assertEquals("Claude Code 未能完成：missing code", state.login?.error)
        assertEquals(false, state.login?.submitting)
        // 空的不交
        state.submitCallback("   ")
        assertEquals(
            listOf("status", "login notion", "callback notion http://localhost:1/x"),
            actions.calls,
        )

        actions.failure = null
        actions.servers = listOf(notion.copy(status = McpServerStatus.Connected))
        state.submitCallback("http://localhost:1/cb?code=c")
        assertNull(state.login)
        assertEquals(McpServerStatus.Connected, state.servers!!.single().status)
    }

    @Test
    fun cancellingWhileSubmittingKeepsTheListView() = runBlocking {
        actions.login = McpLogin("https://a.example/auth", callbackExpected = true)
        state.startLogin("notion")
        actions.whileSubmitting = {
            assertEquals(true, state.login?.submitting)
            state.closeLogin()
        }
        actions.failure = ServeError("late")
        state.submitCallback("http://localhost:1/x")
        assertNull(state.login)
    }

    @Test
    fun loginThatNeedsNoBrowserJustUpdatesTheList() = runBlocking {
        val connected = notion.copy(status = McpServerStatus.Connected)
        actions.login = McpLogin("", callbackExpected = false, servers = listOf(connected))
        assertNull(state.startLogin("notion"))
        assertNull(state.login)
        assertEquals(listOf(connected), state.servers)

        // 没带状态时自己再取一次
        actions.login = McpLogin("", callbackExpected = false)
        actions.servers = listOf(github)
        assertNull(state.startLogin("notion"))
        assertEquals(listOf(github), state.servers)

        // 登录没成：原因在那一行下面
        actions.failure = ServeError("Only Claude Code")
        assertNull(state.startLogin("notion"))
        assertEquals(mapOf("notion" to "Only Claude Code"), state.rowErrors)
    }

    @Test
    fun aLoginWithoutCallbackGoesBackToTheListAndRefreshes() = runBlocking {
        actions.login = McpLogin("https://claude.ai/connect", callbackExpected = false)
        state.startLogin("claude.ai Gmail")
        assertEquals(false, state.login?.callbackExpected)
        actions.servers = listOf(github)
        state.finishLogin()
        assertNull(state.login)
        assertEquals(listOf(github), state.servers)
    }
}
