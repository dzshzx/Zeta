package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.testDeviceHarness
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

/** 主机级「手机工具（zeta-phone-use）」管理页：读取状态、按工具更新、以及旧版规则迁移引导跳转。 */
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
            harness.settings.env = Fixtures.env
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    PhoneMcpScreen(
                        backend = Backends.LOCAL,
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

            // 点击 Antigravity 的「更新」按钮，只向核心传 agy
            compose.tapNode(compose.onNodeWithText(Strings.setupPhoneMcpUpdate()))
            awaitUi {
                rpcCalls.isNotEmpty() && !present(hasText(Strings.setupPhoneMcpNeedsUpdate()))
            }
            assertEquals("install" to listOf(Harnesses.AGY), rpcCalls.single())

            // 存在 legacyRulesCount > 0 时显示迁移提示并可跳转至工具权限页
            compose.scrollListTo(Strings.setupPhoneMcpGoPermissions())
            assertTrue(present(hasText(Strings.setupPhoneMcpLegacySummary(2))))
            compose.tapNode(compose.onNodeWithText(Strings.setupPhoneMcpGoPermissions()))
            assertEquals(Harnesses.CLAUDE, openedPermHarness.get())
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
