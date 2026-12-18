package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isEnabled
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.testDeviceHarness
import com.dzshzx.zeta.core.updateRemoteHosts
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSettings
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class PhoneMcpScreenTest : ComposeUiTest() {
    private fun present(matcher: SemanticsMatcher) =
        compose.onAllNodes(matcher).fetchSemanticsNodes().isNotEmpty()

    @Test
    fun displaysStatusUpdatesHarnessAndNavigatesToToolPermissionsForLegacyRules() {
        val rpcCalls = CopyOnWriteArrayList<Pair<String, List<String>>>()
        val openedPermHarness = AtomicReference<String>()
        val transport =
            InMemoryHubTransport()
                .onCore("config.phone_mcp.status") { Json.parseToJsonElement(INITIAL_STATUS) }
                .onCore("config.phone_mcp.install") { params ->
                    val list =
                        params["harnesses"]?.jsonArray?.map { it.jsonPrimitive.content }.orEmpty()
                    rpcCalls += "install" to list
                    Json.parseToJsonElement(UPDATED_STATUS)
                }

        testDeviceHarness(app, transport = transport).use { harness ->
            harness.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    PhoneMcpScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                        onOpenToolPermissions = { openedPermHarness.set(it) },
                    )
                }
            }

            awaitUi { present(hasText(Strings.setupPhoneMcpReady())) }
            assertTrue(present(hasText(Strings.setupPhoneMcpCachedToolsCount(28))))
            assertTrue(present(hasText(Strings.setupPhoneMcpInstalledLatest())))
            assertTrue(present(hasText(Strings.setupPhoneMcpNeedsUpdate())))
            assertTrue(present(hasText(Strings.setupPhoneMcpCliMissing())))
            compose.onAllNodesWithText(Strings.commonNotInstalled()).assertCountEquals(0)

            compose.tapNode(compose.onNodeWithText(Strings.setupPhoneMcpUpdate()))
            awaitUi {
                rpcCalls.isNotEmpty() && !present(hasText(Strings.setupPhoneMcpNeedsUpdate()))
            }
            assertEquals("install" to listOf(Harnesses.AGY), rpcCalls.single())

            compose.scrollListTo(Strings.setupPhoneMcpGoPermissions())
            assertTrue(present(hasText(Strings.setupPhoneMcpLegacySummary(2))))
            compose.tapNode(compose.onNodeWithText(Strings.setupPhoneMcpGoPermissions()))
            assertEquals(Harnesses.CLAUDE, openedPermHarness.get())
        }
    }

    @Test
    fun peerToolsShowTheSameUpdateActionAndOnlyUpdateTheSelectedHarness() {
        val updated = CopyOnWriteArrayList<List<String>>()
        val transport =
            InMemoryHubTransport()
                .onCore("config.peer_mcp.status") { Json.parseToJsonElement(INITIAL_STATUS) }
                .onCore("config.peer_mcp.install") { params ->
                    updated.add(params["harnesses"]!!.jsonArray.map { it.jsonPrimitive.content })
                    Json.parseToJsonElement(UPDATED_STATUS)
                }

        testDeviceHarness(app, transport = transport).use { harness ->
            harness.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    PeerMcpScreen(backend = Fixtures.workstation.id, onBack = {})
                }
            }
            awaitNodes(hasText(Strings.setupPhoneMcpNeedsUpdate()))
            assertTrue(!present(hasText(Strings.setupPhoneMcpCachedToolsCount(28))))
            compose.onAllNodesWithText(Strings.commonNotInstalled()).assertCountEquals(0)
            compose.tapNode(compose.onNodeWithText(Strings.setupPhoneMcpUpdate()))
            awaitNodes(hasText(Strings.setupPhoneMcpNeedsUpdate()), present = false)
            assertEquals(listOf(Harnesses.AGY), updated.single())
        }
    }

    @Test fun peerUninstallConfirmsPeerTools() = checkUninstall(peer = true)

    @Test fun phoneUninstallConfirmsPhoneTools() = checkUninstall(peer = false)

    private fun checkUninstall(peer: Boolean) {
        val method = if (peer) "config.peer_mcp" else "config.phone_mcp"
        val removed = CopyOnWriteArrayList<List<String>>()
        val transport =
            InMemoryHubTransport()
                .onCore("$method.status") { Json.parseToJsonElement(INITIAL_STATUS) }
                .onCore("$method.uninstall") { params ->
                    removed.add(
                        params["harnesses"]?.jsonArray?.map { it.jsonPrimitive.content }.orEmpty(),
                    )
                    Json.parseToJsonElement(INITIAL_STATUS)
                }
        testDeviceHarness(app, transport = transport).use { harness ->
            harness.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    if (peer) PeerMcpScreen(backend = Fixtures.workstation.id, onBack = {})
                    else PhoneMcpScreen(Fixtures.workstation.id, {}, {})
                }
            }
            val uninstall = Strings.setupPhoneMcpUninstall()
            val name = Harnesses.shortTitle(Harnesses.CLAUDE)
            val one =
                if (peer) Strings.setupPeerMcpUninstallOneTitle(name)
                else Strings.setupPhoneMcpUninstallOneTitle(name)
            val oneSummary =
                if (peer) Strings.setupPeerMcpUninstallOneSummary(name)
                else Strings.setupPhoneMcpUninstallOneSummary(name)
            val all =
                if (peer) Strings.setupPeerMcpUninstallAllTitle()
                else Strings.setupPhoneMcpUninstallAllTitle()
            val allSummary =
                if (peer) Strings.setupPeerMcpUninstallAllSummary()
                else Strings.setupPhoneMcpUninstallAllSummary()
            val ready = hasText(Strings.setupPhoneMcpUninstallAll()) and isEnabled() and IsPlaced
            awaitNodes(hasText(uninstall))
            compose.tap(uninstall)
            awaitNodes(hasText(one))
            awaitNodes(hasText(oneSummary))
            compose.onAllNodes(hasText(uninstall)).onLast().performClick()
            awaitUi { removed.size == 1 && !present(hasText(one)) && present(ready) }
            assertEquals(listOf(Harnesses.CLAUDE), removed.single())
            compose.tap(Strings.setupPhoneMcpUninstallAll())
            awaitNodes(hasText(all))
            awaitNodes(hasText(allSummary))
            compose.tap(Strings.commonCancel())
            awaitNodes(hasText(all), present = false)
            assertEquals(1, removed.size)
            compose.tap(Strings.setupPhoneMcpUninstallAll())
            awaitNodes(hasText(all))
            awaitNodes(hasText(allSummary))
            compose.onAllNodes(hasText(uninstall)).onLast().performClick()
            awaitUi { removed.size == 2 && !present(hasText(all)) && present(ready) }
            assertTrue(removed.last().isEmpty())
        }
    }

    private companion object {
        const val INITIAL_STATUS =
            """
            {
              "command": "/home/u/.cache/zeta/bin/zeta-phone-use",
              "binaryReady": true,
              "cachedTools": 28,
              "harnesses": [
                {"harness": "claude", "cliInstalled": true, "configured": true, "command": "/home/u/.cache/zeta/bin/zeta-phone-use", "upToDate": true, "legacyRulesCount": 2},
                {"harness": "agy", "cliInstalled": true, "configured": true, "command": "/old/path", "upToDate": false},
                {"harness": "codex", "cliInstalled": false, "configured": false, "upToDate": false}
              ]
            }
            """
        const val UPDATED_STATUS =
            """
            {
              "command": "/home/u/.cache/zeta/bin/zeta-phone-use",
              "binaryReady": true,
              "cachedTools": 28,
              "harnesses": [
                {"harness": "claude", "cliInstalled": true, "configured": true, "command": "/home/u/.cache/zeta/bin/zeta-phone-use", "upToDate": true, "legacyRulesCount": 2},
                {"harness": "agy", "cliInstalled": true, "configured": true, "command": "/home/u/.cache/zeta/bin/zeta-phone-use", "upToDate": true, "action": "installed"},
                {"harness": "codex", "cliInstalled": false, "configured": false, "upToDate": false}
              ]
            }
            """
    }
}
