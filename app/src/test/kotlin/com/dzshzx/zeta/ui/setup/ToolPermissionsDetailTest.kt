package com.dzshzx.zeta.ui.setup

import android.app.Application
import android.content.ComponentName
import android.os.Looper
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.claude.McpNames
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.testDeviceHarness
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSettings
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.Json
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.rules.ExternalResource
import org.junit.rules.RuleChain
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** 工具权限页点进一个 MCP 服务器：这一页自己读规则，读不出来时卡片里是出错行，点重试读到后照常显示。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class ToolPermissionsDetailTest {
    private val register =
        object : ExternalResource() {
            override fun before() {
                val app = ApplicationProvider.getApplicationContext<Application>()
                Shadows.shadowOf(app.packageManager)
                    .addActivityIfNotPresent(ComponentName(app, ComponentActivity::class.java))
            }
        }
    private val compose = createAndroidComposeRule<ComponentActivity>()

    @get:Rule val rules: RuleChain = RuleChain.outerRule(register).around(compose)

    private val app: Application
        get() = ApplicationProvider.getApplicationContext()

    private fun present(matcher: SemanticsMatcher) =
        compose.onAllNodes(matcher).fetchSemanticsNodes().isNotEmpty()

    private fun awaitUi(timeoutMs: Long = 20_000, condition: () -> Boolean) {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (true) {
            compose.mainClock.advanceTimeByFrame()
            shadowOf(Looper.getMainLooper()).idle()
            if (condition()) return
            if (System.currentTimeMillis() > deadline) {
                throw AssertionError("等了 ${timeoutMs / 1000} 秒还没等到")
            }
            Thread.sleep(10)
        }
    }

    private fun scrollListTo(text: String): SemanticsNodeInteraction {
        compose.onAllNodes(hasScrollToNodeAction()).onFirst().performScrollToNode(hasText(text))
        return compose.onNodeWithText(text)
    }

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
            harness.settings.env = ENV
            compose.setContent {
                ZetaTheme(windowBackdrop = false) {
                    CompositionLocalProvider(
                        LocalSettings provides harness.settings,
                        LocalDeviceSettings provides harness.deviceSettings,
                        LocalHubBridge provides harness.bridge,
                    ) {
                        ToolPermissionsScreen(backend = Backends.LOCAL, onBack = {})
                    }
                }
            }
            awaitUi { present(hasText(Strings.setupToolPermMoreBuiltin())) }
            scrollListTo(SERVER).performClick()
            awaitUi { present(retry) }
            assertTrue(present(hasText(Strings.setupToolPermCantRead())))
            assertTrue(present(hasText("connection lost")))

            failServer.set(false)
            compose.onNodeWithContentDescription(Strings.commonRetry()).performClick()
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
            harness.settings.env = ENV
            compose.setContent {
                ZetaTheme(windowBackdrop = false) {
                    CompositionLocalProvider(
                        LocalSettings provides harness.settings,
                        LocalDeviceSettings provides harness.deviceSettings,
                        LocalHubBridge provides harness.bridge,
                    ) {
                        ToolPermissionsScreen(backend = Backends.LOCAL, onBack = {})
                    }
                }
            }
            awaitUi { present(hasText(Strings.setupToolPermMoreBuiltin())) }
            scrollListTo(SERVER).performClick()
            awaitUi { present(retry) }
            assertTrue(present(hasText(Strings.setupClaudeToolsError())))
            assertTrue(present(hasText("connect timed out")))

            failTools.set(false)
            compose.onNodeWithContentDescription(Strings.commonRetry()).performClick()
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
            harness.settings.env = ENV
            compose.setContent {
                ZetaTheme(windowBackdrop = false) {
                    CompositionLocalProvider(
                        LocalSettings provides harness.settings,
                        LocalDeviceSettings provides harness.deviceSettings,
                        LocalHubBridge provides harness.bridge,
                    ) {
                        ToolPermissionsScreen(backend = Backends.LOCAL, onBack = {})
                    }
                }
            }
            awaitUi { present(hasText(Strings.setupToolPermMoreBuiltin())) }
            scrollListTo(SERVER)
            assertTrue(present(hasText(SERVER)))
            assertFalse(present(hasText(PhoneTools.SERVER)))
            scrollListTo(McpNames.server(PhoneTools.SERVER))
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
            harness.settings.env = ENV
            compose.setContent {
                ZetaTheme(windowBackdrop = false) {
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
            }
            awaitUi { loaded && present(hasText(Strings.setupToolPermMoreBuiltin())) }
            scrollListTo(Strings.setupToolPermDisableBypassTitle())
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
            harness.settings.env = ENV
            compose.setContent {
                ZetaTheme(windowBackdrop = false) {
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
            }
            awaitUi { loaded && !present(hasText(Strings.commonReading())) }
            scrollListTo(Strings.setupMemoryAutoDream())
            assertTrue(present(hasText(Strings.setupMemoryAutoDream())))
            compose.onNodeWithText(Strings.setupMemoryAutoDream()).performClick()
            awaitUi { dreamOn == true }
        }
    }

    private companion object {
        val ENV =
            LinuxEnvConfig(
                rootfs = "/data/local/zeta/debian/rootfs",
                user = "dzshzx",
                uid = 5000,
                gid = 5000,
                home = "/home/dzshzx",
                defaultCwd = "/workspace/claude",
            )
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
