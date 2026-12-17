package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.testDeviceHarness
import com.dzshzx.zeta.core.updateRemoteHosts
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSettings
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.Json
import org.junit.Assert.assertTrue
import org.junit.Test

class ConfigLoadingGuardTest : ComposeUiTest() {
    @Test
    fun claudeAgentsScreenUsesSubagentsTitleAndHidesAddWhileLoadingOrFailed() {
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val shouldFail = AtomicBoolean(true)
        val transport =
            InMemoryHubTransport().onCore("config.agents.list") {
                started.countDown()
                assertTrue(release.await(5, TimeUnit.SECONDS))
                if (shouldFail.get()) throw HubException("agents offline")
                Json.parseToJsonElement("[]")
            }

        testDeviceHarness(app, transport = transport).use { harness ->
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    ZetaTheme {
                        ClaudeAgentsScreen(
                            backend = Fixtures.workstation.id,
                            harness = Harnesses.CLAUDE,
                            onBack = {},
                        )
                    }
                }
            }
            assertTrue(started.await(5, TimeUnit.SECONDS))
            compose.waitForIdle()
            compose.onNodeWithText(Strings.settingsHostSubagents()).assertExists()
            compose.onAllNodesWithText("Subagent").assertCountEquals(0)
            // 加载中不显示 +
            compose.onAllNodesWithContentDescription(Strings.setupAgentsNew()).assertCountEquals(0)

            // 加载失败也不显示 +
            release.countDown()
            awaitNodes(hasContentDescription(Strings.commonRetry()))
            compose.onAllNodesWithContentDescription(Strings.setupAgentsNew()).assertCountEquals(0)
        }
    }

    @Test
    fun agyPluginsScreenHidesAddWhileLoadingAndOnError() {
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val shouldFail = AtomicBoolean(true)
        val transport =
            InMemoryHubTransport().onCore("config.plugins.list") {
                started.countDown()
                assertTrue(release.await(5, TimeUnit.SECONDS))
                if (shouldFail.get()) throw HubException("plugins offline")
                Json.parseToJsonElement("[]")
            }

        testDeviceHarness(app, transport = transport).use { harness ->
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    ZetaTheme {
                        AgyPluginsScreen(
                            backend = Fixtures.workstation.id,
                            harness = Harnesses.AGY,
                            onBack = {},
                        )
                    }
                }
            }
            assertTrue(started.await(5, TimeUnit.SECONDS))
            compose.waitForIdle()
            compose
                .onAllNodesWithContentDescription(Strings.setupAgyPluginInstall())
                .assertCountEquals(0)

            release.countDown()
            awaitNodes(hasContentDescription(Strings.commonRetry()))
            compose
                .onAllNodesWithContentDescription(Strings.setupAgyPluginInstall())
                .assertCountEquals(0)
        }
    }

    @Test
    fun agyHooksScreenHidesAddWhileLoadingAndOnError() {
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val transport =
            InMemoryHubTransport().onCore("config.hooks.read") {
                started.countDown()
                assertTrue(release.await(5, TimeUnit.SECONDS))
                throw HubException("hooks offline")
            }

        testDeviceHarness(app, transport = transport).use { harness ->
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    ZetaTheme {
                        AgyHooksScreen(
                            backend = Fixtures.workstation.id,
                            harness = Harnesses.AGY,
                            onBack = {},
                        )
                    }
                }
            }
            assertTrue(started.await(5, TimeUnit.SECONDS))
            compose.waitForIdle()
            compose.onAllNodesWithContentDescription(Strings.setupAgyHookAdd()).assertCountEquals(0)

            release.countDown()
            awaitNodes(hasContentDescription(Strings.commonRetry()))
            compose.onAllNodesWithContentDescription(Strings.setupAgyHookAdd()).assertCountEquals(0)
        }
    }

    @Test
    fun claudeSkillsScreenHidesImportWhileLoadingAndOnError() {
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val transport =
            InMemoryHubTransport().onCore("config.skills.list") {
                started.countDown()
                assertTrue(release.await(5, TimeUnit.SECONDS))
                throw HubException("skills offline")
            }

        testDeviceHarness(app, transport = transport).use { harness ->
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    ZetaTheme {
                        ClaudeSkillsScreen(
                            backend = Fixtures.workstation.id,
                            harness = Harnesses.CLAUDE,
                            onBack = {},
                        )
                    }
                }
            }
            assertTrue(started.await(5, TimeUnit.SECONDS))
            compose.waitForIdle()
            compose.onAllNodesWithText(Strings.setupSkillsImport()).assertCountEquals(0)

            release.countDown()
            awaitNodes(hasContentDescription(Strings.commonRetry()))
            compose.onAllNodesWithText(Strings.setupSkillsImport()).assertCountEquals(0)
        }
    }

    @Test
    fun claudeMcpScreenHidesTopbarActionsWhileLoadingAndOnError() {
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val transport =
            InMemoryHubTransport()
                .onCore("config.mcp.list") {
                    started.countDown()
                    assertTrue(release.await(5, TimeUnit.SECONDS))
                    throw HubException("mcp offline")
                }
                .onCore("config.mcp.status") { Json.parseToJsonElement("{}") }

        testDeviceHarness(app, transport = transport).use { harness ->
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    ZetaTheme {
                        ClaudeMcpScreen(
                            backend = Fixtures.workstation.id,
                            harness = Harnesses.CLAUDE,
                            onBack = {},
                        )
                    }
                }
            }
            assertTrue(started.await(5, TimeUnit.SECONDS))
            compose.waitForIdle()
            compose.onAllNodesWithContentDescription(Strings.setupMcpAdd()).assertCountEquals(0)
            compose.onAllNodesWithContentDescription(Strings.setupMcpRecheck()).assertCountEquals(0)

            release.countDown()
            awaitNodes(hasContentDescription(Strings.commonRetry()))
            compose.onAllNodesWithContentDescription(Strings.setupMcpAdd()).assertCountEquals(0)
            compose.onAllNodesWithContentDescription(Strings.setupMcpRecheck()).assertCountEquals(0)
        }
    }

    @Test
    fun toolPermissionsScreenHidesTopbarActionsWhileLoadingAndOnError() {
        val permStarted = CountDownLatch(1)
        val permRelease = CountDownLatch(1)
        val transport =
            InMemoryHubTransport().onCore("config.permissions.read") {
                permStarted.countDown()
                assertTrue(permRelease.await(5, TimeUnit.SECONDS))
                throw HubException("perm offline")
            }

        testDeviceHarness(app, transport = transport).use { harness ->
            harness.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    ZetaTheme {
                        ToolPermissionsScreen(
                            backend = Fixtures.workstation.id,
                            harness = Harnesses.CLAUDE,
                            onBack = {},
                        )
                    }
                }
            }
            assertTrue(permStarted.await(5, TimeUnit.SECONDS))
            compose.waitForIdle()
            compose
                .onAllNodesWithContentDescription(Strings.setupToolPermAddRule())
                .assertCountEquals(0)
            compose
                .onAllNodesWithContentDescription(Strings.setupToolPermReload())
                .assertCountEquals(0)

            permRelease.countDown()
            awaitNodes(hasContentDescription(Strings.commonRetry()))
            compose
                .onAllNodesWithContentDescription(Strings.setupToolPermAddRule())
                .assertCountEquals(0)
            compose
                .onAllNodesWithContentDescription(Strings.setupToolPermReload())
                .assertCountEquals(0)
        }
    }

    @Test
    fun phoneMcpScreenHidesRefreshWhileLoadingAndOnError() {
        val phoneStarted = CountDownLatch(1)
        val phoneRelease = CountDownLatch(1)
        val transport =
            InMemoryHubTransport().onCore("config.phone_mcp.status") {
                phoneStarted.countDown()
                assertTrue(phoneRelease.await(5, TimeUnit.SECONDS))
                throw HubException("phone mcp offline")
            }

        testDeviceHarness(app, transport = transport).use { harness ->
            harness.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    ZetaTheme {
                        PhoneMcpScreen(
                            backend = Fixtures.workstation.id,
                            onBack = {},
                            onOpenToolPermissions = {},
                        )
                    }
                }
            }
            assertTrue(phoneStarted.await(5, TimeUnit.SECONDS))
            compose.waitForIdle()
            compose.onAllNodesWithContentDescription(Strings.chatMcpRefresh()).assertCountEquals(0)

            phoneRelease.countDown()
            awaitNodes(hasContentDescription(Strings.commonRetry()))
            compose.onAllNodesWithContentDescription(Strings.chatMcpRefresh()).assertCountEquals(0)
        }
    }
}
