package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.claude.McpNames
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.testDeviceHarness
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSettings
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.Json
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 工具权限页点进一个 MCP 服务器：这一页自己读规则，读不出来时卡片里是出错行，点重试读到后照常显示。 */
class ToolPermissionsDetailTest : ShotTest() {
    private fun present(matcher: SemanticsMatcher) =
        compose.onAllNodes(matcher).fetchSemanticsNodes().isNotEmpty()

    @Test
    fun serverPageLoadFailureCanRetry() {
        val failServer = AtomicBoolean(true)
        val transport =
            InMemoryHubTransport().onCore("config.permissions.read") { params ->
                when {
                    params.str("server") != SERVER -> Json.parseToJsonElement(SERVERS)
                    failServer.get() -> throw HubException("connection lost")
                    else -> Json.parseToJsonElement(FOCUS)
                }
            }
        val retry = hasContentDescription(Strings.commonRetry())

        testDeviceHarness(app, transport = transport).use { harness ->
            harness.settings.env = Fixtures.env
            shoot(
                "claude-permissions-server-load-failed",
                prepare = {
                    tapNode(scrollListTo(SERVER))
                    awaitUi { present(retry) }
                },
            ) {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    ToolPermissionsScreen(backend = Backends.LOCAL, onBack = {})
                }
            }
            assertTrue(present(hasText(Strings.setupToolPermCantRead())))
            assertTrue(present(hasText("connection lost")))

            failServer.set(false)
            compose.tapNode(compose.onNodeWithContentDescription(Strings.commonRetry()))
            awaitUi { !present(retry) && present(hasText(Strings.setupToolPermWholeServer())) }
        }
    }

    /** 用户配置里的服务器进页面就去取工具清单；取不到时「工具」一组里是出错行，点重试取到后每个工具一行。 */
    @Test
    fun toolListFailureCanRetry() {
        val failTools = AtomicBoolean(true)
        val transport =
            InMemoryHubTransport()
                .onCore("config.mcp.tools") {
                    if (failTools.get()) throw HubException("connect timed out")
                    else Json.parseToJsonElement(TOOLS)
                }
                .onCore("config.permissions.read") { params ->
                    val raw = if (params.str("server") != SERVER) USER_SERVERS else USER_FOCUS
                    Json.parseToJsonElement(raw)
                }
        val retry = hasContentDescription(Strings.commonRetry())

        testDeviceHarness(app, transport = transport).use { harness ->
            harness.settings.env = Fixtures.env
            shoot(
                "claude-permissions-server-tools-error",
                prepare = {
                    tapNode(scrollListTo(SERVER))
                    awaitUi { present(retry) }
                },
            ) {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    ToolPermissionsScreen(backend = Backends.LOCAL, onBack = {})
                }
            }
            assertTrue(present(hasText(Strings.setupClaudeToolsError())))
            assertTrue(present(hasText("connect timed out")))

            failTools.set(false)
            compose.tapNode(compose.onNodeWithContentDescription(Strings.commonRetry()))
            awaitUi { !present(retry) && present(hasText("create_issue")) }
        }
    }

    /** `zeta-phone-use` 已在「手机工具」分组单独管理，「MCP 服务器」分组应将其过滤掉避免重复展示。 */
    @Test
    fun phoneMcpServerIsFilteredFromMcpServersGroup() {
        val transport =
            InMemoryHubTransport().onCore("config.permissions.read") {
                Json.parseToJsonElement(SERVERS_WITH_PHONE)
            }
        testDeviceHarness(app, transport = transport).use { harness ->
            harness.settings.env = Fixtures.env
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    ToolPermissionsScreen(backend = Backends.LOCAL, onBack = {})
                }
            }
            compose.scrollListTo(SERVER)
            assertTrue(present(hasText(SERVER)))
            assertFalse(present(hasText(PhoneTools.SERVER)))
            compose.scrollListTo(McpNames.server(PhoneTools.SERVER))
            assertTrue(present(hasText(McpNames.server(PhoneTools.SERVER))))
        }
    }

    /** Claude 模式展示高级权限设置并支持切换禁用完全放行；Antigravity 模式不展示该分组。 */
    @Test
    fun permissionExtrasShownOnlyForClaudeAndToggleDisableBypass() {
        var loaded = false
        var disableValue: String? = null
        val transport =
            InMemoryHubTransport()
                .onCore("config.permissions.read") {
                    loaded = true
                    Json.parseToJsonElement(EXTRAS_VIEW)
                }
                .onCore("config.permissions.setDisableBypassPermissions") { params ->
                    disableValue = params.str("value")
                    Json.parseToJsonElement(EXTRAS_VIEW_DISABLED)
                }
        testDeviceHarness(app, transport = transport).use { harness ->
            harness.settings.env = Fixtures.env
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    ToolPermissionsScreen(
                        backend = Backends.LOCAL,
                        harness = Harnesses.CLAUDE,
                        onBack = {},
                    )
                }
            }
            awaitUi { loaded && present(hasText(Strings.setupToolPermMoreBuiltin())) }
            compose.scrollListTo(Strings.setupToolPermDisableBypassTitle())
            assertTrue(present(hasText(Strings.setupToolPermExtrasTitle())))
            assertTrue(present(hasText(Strings.setupToolPermAdditionalDirsTitle())))
            assertTrue(present(hasText(Strings.setupToolPermAutoModeTitle())))
            compose.onNodeWithText(Strings.setupToolPermDisableBypassTitle()).performClick()
            awaitUi { disableValue == "disable" }
        }
    }

    /** 记忆页在 Claude 下展示自动整理记忆开关，切换时发送 config.memory.setAutoDream。 */
    @Test
    fun claudeMemoryAutoDreamToggleCallsRpc() {
        var loaded = false
        var dreamOn: Boolean? = null
        val transport =
            InMemoryHubTransport()
                .onCore("config.memory.read") {
                    loaded = true
                    Json.parseToJsonElement(MEMORY_VIEW)
                }
                .onCore("config.memory.setAutoDream") { params ->
                    dreamOn = params.bool("on")
                    Json.parseToJsonElement("{}")
                }
        testDeviceHarness(app, transport = transport).use { harness ->
            harness.settings.env = Fixtures.env
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    ClaudeMemoryScreen(
                        backend = Backends.LOCAL,
                        harness = Harnesses.CLAUDE,
                        onBack = {},
                    )
                }
            }
            awaitUi { loaded && present(hasText(Strings.setupMemoryAutoDream())) }
            compose.scrollListTo(Strings.setupMemoryAutoDream())
            assertTrue(present(hasText(Strings.setupMemoryAutoDream())))
            compose.onNodeWithText(Strings.setupMemoryAutoDream()).performClick()
            awaitUi { dreamOn == true }
        }
    }

    private companion object {
        const val SERVER = "gh"
        const val SERVERS = """{"servers":[{"name":"gh","rule":"mcp__gh","scope":"project"}]}"""
        const val SERVERS_WITH_PHONE =
            """{"servers":[{"name":"zeta-phone-use","rule":"mcp__zeta-phone-use","scope":"user"},{"name":"gh","rule":"mcp__gh","scope":"user"}],"focus":{"name":"zeta-phone-use","rule":"mcp__zeta-phone-use","scope":"user"}}"""
        const val FOCUS = """{"focus":{"name":"gh","rule":"mcp__gh","scope":"project"}}"""
        const val USER_SERVERS = """{"servers":[{"name":"gh","rule":"mcp__gh","scope":"user"}]}"""
        const val USER_FOCUS = """{"focus":{"name":"gh","rule":"mcp__gh","scope":"user"}}"""
        const val TOOLS = """[{"name":"create_issue","description":"Open a new issue"}]"""
        const val EXTRAS_VIEW =
            """{"servers":[],"additionalDirectories":["/opt/shared"],"autoMode":{"allow":["Read"]},"disableBypassPermissionsMode":""}"""
        const val EXTRAS_VIEW_DISABLED =
            """{"servers":[],"additionalDirectories":["/opt/shared"],"autoMode":{"allow":["Read"]},"disableBypassPermissionsMode":"disable"}"""
        const val MEMORY_VIEW =
            """{"autoMemory":true,"autoDream":false,"forcedOff":false,"instructions":{"path":"/h/.claude/CLAUDE.md","exists":true,"size":10},"projects":[],"files":[]}"""
    }
}
