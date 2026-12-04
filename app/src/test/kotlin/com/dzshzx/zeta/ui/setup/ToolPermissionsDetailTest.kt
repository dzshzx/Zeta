package com.dzshzx.zeta.ui.setup

import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import java.util.concurrent.atomic.AtomicBoolean
import org.junit.Assert.assertTrue
import org.junit.Test

/** 工具权限页点进一个 MCP 服务器：这一页自己读规则，读不出来时卡片里是出错行，点重试读到后照常显示。 */
class ToolPermissionsDetailTest : ShotTest() {
    private fun present(matcher: SemanticsMatcher) =
        compose.onAllNodes(matcher).fetchSemanticsNodes().isNotEmpty()

    @Test
    fun serverPageLoadFailureCanRetry() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val failServer = AtomicBoolean(true)
        core.respond = { call ->
            when {
                call.method != "config.permissions.read" -> core.defaultReply(call)
                call.str("server") != SERVER -> SERVERS
                failServer.get() -> throw ServeError("connection lost")
                else -> FOCUS
            }
        }
        val retry = hasContentDescription(Strings.commonRetry())

        shoot(
            "claude-permissions-server-load-failed",
            prepare = {
                tapNode(scrollListTo(SERVER))
                awaitUi { present(retry) }
            },
        ) {
            ToolPermissionsScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
        }
        assertTrue(present(hasText(Strings.setupToolPermCantRead())))
        assertTrue(present(hasText("connection lost")))

        failServer.set(false)
        compose.tapNode(compose.onNodeWithContentDescription(Strings.commonRetry()))
        awaitUi { !present(retry) && present(hasText(Strings.setupToolPermWholeServer())) }
    }

    /** 用户配置里的服务器进页面就去取工具清单；取不到时「工具」一组里是出错行，点重试取到后每个工具一行。 */
    @Test
    fun toolListFailureCanRetry() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val failTools = AtomicBoolean(true)
        core.respond = { call ->
            when {
                call.method == "config.mcp.tools" ->
                    if (failTools.get()) throw ServeError("connect timed out") else TOOLS
                call.method != "config.permissions.read" -> core.defaultReply(call)
                call.str("server") != SERVER -> USER_SERVERS
                else -> USER_FOCUS
            }
        }
        val retry = hasContentDescription(Strings.commonRetry())

        shoot(
            "claude-permissions-server-tools-error",
            prepare = {
                tapNode(scrollListTo(SERVER))
                awaitUi { present(retry) }
            },
        ) {
            ToolPermissionsScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
        }
        assertTrue(present(hasText(Strings.setupClaudeToolsError())))
        assertTrue(present(hasText("connect timed out")))

        failTools.set(false)
        compose.tapNode(compose.onNodeWithContentDescription(Strings.commonRetry()))
        awaitUi { !present(retry) && present(hasText("create_issue")) }
    }

    private companion object {
        const val SERVER = "gh"
        const val SERVERS = """{"servers":[{"name":"gh","rule":"mcp__gh","scope":"project"}]}"""
        const val FOCUS = """{"focus":{"name":"gh","rule":"mcp__gh","scope":"project"}}"""
        const val USER_SERVERS = """{"servers":[{"name":"gh","rule":"mcp__gh","scope":"user"}]}"""
        const val USER_FOCUS = """{"focus":{"name":"gh","rule":"mcp__gh","scope":"user"}}"""
        const val TOOLS = """[{"name":"create_issue","description":"Open a new issue"}]"""
    }
}
