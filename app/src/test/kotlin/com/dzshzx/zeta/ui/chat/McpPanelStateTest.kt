package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.conv.McpLogin
import com.dzshzx.zeta.core.conv.McpServer
import com.dzshzx.zeta.core.conv.McpServerStatus
import com.dzshzx.zeta.i18n.UiLanguage
import java.util.concurrent.CountDownLatch
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/** MCP 面板的状态：照核心给的操作、整份替换并分组、出错落在哪、登录视图的进出。 */
class McpPanelStateTest {
    @Before
    fun source() {
        UiLanguage.current = UiLanguage.SOURCE
    }

    private fun server(
        name: String,
        status: McpServerStatus,
        action: String = "",
        builtin: Boolean = false,
    ) = McpServer(name = name, status = status, action = action, builtin = builtin)

    private val github = server("github", McpServerStatus.Connected, McpServer.ACTION_TOGGLE)
    private val playwright = server("playwright", McpServerStatus.Disabled, McpServer.ACTION_TOGGLE)
    private val notion = server("notion", McpServerStatus.NeedsAuth, McpServer.ACTION_LOGIN)
    private val db = server("local-db", McpServerStatus.Failed, McpServer.ACTION_RECONNECT)
    private val starting = server("slow", McpServerStatus.Pending)
    private val phone = server("zeta-phone-use", McpServerStatus.Connected, McpServer.ACTION_TOGGLE)
    private val builtIn = server("internal", McpServerStatus.Connected, builtin = true)

    /** 假的操作：按方法给定好的结果或异常，记下调用。 */
    private class FakeActions : McpActions {
        val calls = mutableListOf<String>()
        var servers: List<McpServer> = emptyList()
        var failure: Exception? = null
        var login = McpLogin("", false)
        /** 交回网址的请求还没答时做的事（用户在等的时候点了取消）。 */
        var whileSubmitting: () -> Unit = {}
        /** 任意请求阻塞期间的钩子（供协程取消测试同步）。 */
        var beforeAnswer: () -> Unit = {}

        private fun answer(call: String): List<McpServer> {
            beforeAnswer()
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
    fun theRowActionIsWhatTheCoreSays() {
        assertEquals(
            listOf(
                McpRowAction.Switch,
                McpRowAction.Switch,
                McpRowAction.Login,
                McpRowAction.Reconnect,
                McpRowAction.None,
                McpRowAction.Switch,
                McpRowAction.None,
            ),
            listOf(github, playwright, notion, db, starting, phone, builtIn).map { it.rowAction() },
        )
        // 认不出的操作不给
        assertEquals(McpRowAction.None, server("x", McpServerStatus.Connected, "dance").rowAction())
    }

    @Test
    fun refreshSplitsZetasOwnIntoTheLastGroup() = runBlocking {
        actions.servers = listOf(builtIn, phone, github, notion)
        state.refresh()
        assertEquals(listOf(phone, github, notion), state.configured)
        assertEquals(listOf(builtIn), state.builtin)
        assertNull(state.error)
        assertTrue(!state.loading)

        // 没取成：原因放在列表上方，之前的列表留着
        actions.failure = ServeError("Claude Code 未能完成：boom")
        state.refresh()
        assertEquals("Claude Code 未能完成：boom", state.error)
        assertEquals(listOf(phone, github, notion), state.configured)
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

    @Test
    fun cancellationResetsLoadingBusyAndSubmitting() = runBlocking {
        val bgActions = FakeActions()
        val bgState = McpPanelState(bgActions, Dispatchers.IO)

        suspend fun cancelInFlight(block: suspend () -> Unit, assertRunning: () -> Unit) {
            val entered = CompletableDeferred<Unit>()
            val release = CountDownLatch(1)
            bgActions.beforeAnswer = {
                check(entered.complete(Unit))
                release.await()
            }
            val job = launch { block() }
            withTimeout(5_000) { entered.await() }
            assertRunning()
            job.cancel()
            release.countDown()
            job.join()
            bgActions.beforeAnswer = {}
        }

        cancelInFlight(
            block = { bgState.refresh() },
            assertRunning = { assertTrue(bgState.loading) },
        )
        assertFalse("refresh 取消后不应卡在 loading", bgState.loading)

        cancelInFlight(
            block = { bgState.toggle("github", false) },
            assertRunning = { assertTrue("github" in bgState.busy) },
        )
        assertTrue("onRow 取消后不应留在 busy", bgState.busy.isEmpty())

        bgActions.login = McpLogin("https://a.example/auth", callbackExpected = true)
        bgState.startLogin("notion")
        cancelInFlight(
            block = { bgState.submitCallback("http://localhost:1/cb") },
            assertRunning = { assertEquals(true, bgState.login?.submitting) },
        )
        assertEquals("submitCallback 取消后应复位 submitting", false, bgState.login?.submitting)
    }
}
