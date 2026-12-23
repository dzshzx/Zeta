package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertHasNoClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.harness.HarnessHookDraft
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.testDeviceHarness
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AgyRowBusyAndHookEditorTest : ComposeUiTest() {
    @Test
    fun sidecarRowBusyDoesNotLockOtherRows() {
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val listJson =
            """[
                {"id":"sc-a","displayName":"Sidecar A","description":"First","enabled":false},
                {"id":"sc-b","displayName":"Sidecar B","description":"Second","enabled":true}
            ]"""
        val updatedJson =
            """[
                {"id":"sc-a","displayName":"Sidecar A","description":"First","enabled":true},
                {"id":"sc-b","displayName":"Sidecar B","description":"Second","enabled":true}
            ]"""
        val transport =
            InMemoryHubTransport()
                .onCore("config.sidecars.list") { Json.parseToJsonElement(listJson) }
                .onCore("config.sidecars.setEnabled") {
                    started.countDown()
                    assertTrue(release.await(5, TimeUnit.SECONDS))
                    Json.parseToJsonElement(updatedJson)
                }

        testDeviceHarness(app, transport = transport).use { harness ->
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    ZetaTheme {
                        AgySidecarsScreen(
                            backend = Fixtures.workstation.id,
                            harness = Harnesses.AGY,
                            onBack = {},
                        )
                    }
                }
            }
            awaitNodes(hasText("Sidecar A"))
            compose.onNodeWithText("Sidecar A").assertIsEnabled()
            compose.onNodeWithText("Sidecar B").assertIsEnabled()

            compose.onNodeWithText("Sidecar A").performClick()
            assertTrue(started.await(5, TimeUnit.SECONDS))
            compose.waitForIdle()

            compose.onNodeWithText("Sidecar A").assertHasNoClickAction()
            compose.onNodeWithText("Sidecar B").assertHasClickAction().assertIsEnabled()

            release.countDown()
            awaitUi {
                runCatching {
                    compose.onNodeWithText("Sidecar A").assertHasClickAction().assertIsEnabled()
                }
                    .isSuccess
            }
        }
    }

    @Test
    fun hookEditorUsesLocalizedLabelsAndEventDropdown() {
        var saved: HarnessHookDraft? = null
        val initial =
            HarnessHookDraft(
                originalName = "check",
                name = "check",
                scope = "user",
                enabled = true,
                event = "PreToolUse",
                matcher = "",
                command = "echo ok",
                timeout = 30,
            )
        compose.setContent {
            ZetaTheme {
                MiuixPage(
                    title = Strings.setupAgyHooksTitle(),
                    onBack = {},
                    dialogs = {
                        HookEditorDialog(
                            draft = initial,
                            saving = false,
                            events = Harnesses.desc(Harnesses.AGY).hookEvents,
                            onDismiss = {},
                            onSave = { saved = it },
                        )
                    },
                ) {}
            }
        }
        compose.waitForIdle()

        compose.onNodeWithText(Strings.setupAgyHookScopeUser()).assertIsDisplayed()
        compose.onNodeWithText(Strings.setupAgyHookScopeProject()).assertIsDisplayed()
        compose.onNodeWithText(Strings.setupAgyHookFieldName()).assertIsDisplayed()
        compose.onNodeWithText(Strings.setupAgyHookFieldEvent()).assertIsDisplayed()
        compose.onNodeWithText(Strings.setupAgyHookFieldMatcher()).assertIsDisplayed()
        compose.onNodeWithText(Strings.setupAgyHookFieldCommand()).assertIsDisplayed()
        compose.onNodeWithText(Strings.setupAgyHookFieldTimeout()).assertIsDisplayed()

        compose.onNodeWithText("PreToolUse").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("PostToolUse").performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.setupHarnessSave()).performClick()
        compose.waitForIdle()

        assertNotNull(saved)
        assertEquals("PostToolUse", saved?.event)
        assertEquals(30, saved?.timeout)
    }

    @Test
    fun globalToggleHooksShowsTopSwitchAndHidesNameFieldInEditor() {
        var lastEnabled: Boolean? = null
        var lastName: String? = null
        val hooksJson =
            """{"userPath":"/h/.codex/hooks.json","disabled":false,"hooks":[{"name":"hook-1","scope":"user","enabled":true,"event":"PreToolUse","command":"echo 1"}]}"""
        val disabledJson =
            """{"userPath":"/h/.codex/hooks.json","disabled":true,"hooks":[{"name":"hook-1","scope":"user","enabled":true,"event":"PreToolUse","command":"echo 1"}]}"""
        val transport =
            InMemoryHubTransport()
                .onCore("config.hooks.read") { Json.parseToJsonElement(hooksJson) }
                .onCore("config.hooks.setEnabled") { params ->
                    lastName = params.str("name")
                    lastEnabled = params.bool("enabled")
                    Json.parseToJsonElement(disabledJson)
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
                            harness = Harnesses.CODEX,
                            onBack = {},
                        )
                    }
                }
            }
            awaitNodes(hasText(Strings.setupAgyHooksGlobalEnable()))
            compose.onNodeWithText(Strings.setupAgyHooksGlobalEnable()).performClick()
            awaitUi { lastEnabled == false }
            assertEquals("*", lastName)
        }
    }

    @Test
    fun failedHookSaveKeepsDraftAndSupportsRetry() {
        val release = CountDownLatch(1)
        val started = CountDownLatch(1)
        val empty = Json.parseToJsonElement("""{"disabled":false,"hooks":[]}""")
        val transport =
            InMemoryHubTransport()
                .onCore("config.hooks.read") { empty }
                .onCore("config.hooks.save") {
                    if (started.count > 0) {
                        started.countDown()
                        release.await(10, TimeUnit.SECONDS)
                        throw HubException("save failed")
                    }
                    empty
                }
        testDeviceHarness(app, transport = transport).use { harness ->
            compose.setContent {
                CompositionLocalProvider(
                    LocalSettings provides harness.settings,
                    LocalDeviceSettings provides harness.deviceSettings,
                    LocalHubBridge provides harness.bridge,
                ) {
                    ZetaTheme {
                        AgyHooksScreen(Fixtures.workstation.id, Harnesses.CODEX, onBack = {})
                    }
                }
            }
            awaitNodes(hasText(Strings.setupAgyHooksGlobalEnable()))
            compose.onNodeWithContentDescription(Strings.setupAgyHookAdd()).performClick()
            awaitNodes(hasText(Strings.setupAgyHookFieldCommand()))
            compose.onAllNodes(hasSetTextAction())[1].performTextInput("echo draft")
            val save = Strings.setupHarnessSave()
            compose.onNodeWithText(save).assertIsEnabled().performClick()
            try {
                awaitUi { started.count == 0L }
                compose.onNodeWithText(Strings.commonCancel()).assertIsNotEnabled()
                compose.onNodeWithText(save).assertIsNotEnabled()
            } finally {
                release.countDown()
            }
            awaitNodes(hasText("save failed", substring = true))
            compose.onNodeWithText("echo draft").assertExists()
            compose.onNodeWithText(save).assertIsEnabled().performClick()
            awaitNodes(hasText(Strings.setupAgyHookFieldCommand()), present = false)
            val saves = transport.coreCalls("config.hooks.save")
            assertEquals(2, saves.size)
            assertEquals(saves.first(), saves.last())
        }
    }

    @Test
    fun hookEditorWithoutNameAllowsSavingWithCommandOnlyAndCustomEvents() {
        var saved: HarnessHookDraft? = null
        val initial =
            HarnessHookDraft(
                originalName = "",
                name = "",
                scope = "user",
                enabled = true,
                event = "PreCompact",
                matcher = "",
                command = "echo compact",
                timeout = 0,
            )
        val events = Harnesses.desc(Harnesses.CODEX).hookEvents
        compose.setContent {
            ZetaTheme {
                MiuixPage(
                    title = Strings.setupAgyHooksTitle(),
                    onBack = {},
                    dialogs = {
                        HookEditorDialog(
                            draft = initial,
                            saving = false,
                            events = events,
                            requireName = false,
                            onDismiss = {},
                            onSave = { saved = it },
                        )
                    },
                ) {}
            }
        }
        compose.waitForIdle()

        assertTrue(
            compose
                .onAllNodes(hasText(Strings.setupAgyHookFieldName()))
                .fetchSemanticsNodes()
                .isEmpty(),
        )
        compose.onNodeWithText("PreCompact").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("PostCompact").performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.setupHarnessSave()).performClick()
        compose.waitForIdle()

        assertNotNull(saved)
        assertEquals("PostCompact", saved?.event)
        assertEquals("echo compact", saved?.command)
    }

    @Test
    fun pluginsRowMoreMenuShowsUpdateAboveDeleteAndCallsUpdateRpc() {
        val listJson =
            """[{"name":"demo@market","version":"1.0.0","description":"Demo","enabled":true,"source":"market"}]"""
        val updatedJson =
            """[{"name":"demo@market","version":"2.0.0","description":"Demo","enabled":true,"source":"market"}]"""
        val transport =
            InMemoryHubTransport()
                .onCore("config.plugins.list") { Json.parseToJsonElement(listJson) }
                .onCore("config.plugins.update") { Json.parseToJsonElement(updatedJson) }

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
                            harness = Harnesses.CODEX,
                            onBack = {},
                        )
                    }
                }
            }
            awaitNodes(hasText("demo@market"))
            compose
                .onNodeWithContentDescription(Strings.setupHarnessMoreFor("demo@market"))
                .performClick()
            compose.waitForIdle()

            val updateNode = compose.onNodeWithText(Strings.setupAgyPluginUpdate())
            val deleteNode = compose.onNodeWithText(Strings.setupHarnessDelete())
            updateNode.assertIsDisplayed()
            deleteNode.assertIsDisplayed()
            val updateTop = updateNode.fetchSemanticsNode().boundsInRoot.top
            val deleteTop = deleteNode.fetchSemanticsNode().boundsInRoot.top
            assertTrue(
                "Update ($updateTop) must appear above Delete ($deleteTop)",
                updateTop < deleteTop,
            )

            updateNode.performClick()
            awaitNodes(hasText("2.0.0 · Demo"))
            val calls = transport.coreCalls("config.plugins.update")
            assertEquals(1, calls.size)
            assertEquals("demo@market", calls.single().str("name"))
            assertEquals(Harnesses.CODEX, calls.single().str("harness"))
        }
    }

    @Test
    fun pluginsRowMoreMenuHidesUpdateWhenNotUpdatable() {
        val listJson =
            """[{"name":"local-only","version":"0.1.0","description":"Local","enabled":true,"updatable":false}]"""
        val transport =
            InMemoryHubTransport().onCore("config.plugins.list") {
                Json.parseToJsonElement(listJson)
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
            awaitNodes(hasText("local-only"))
            compose
                .onNodeWithContentDescription(Strings.setupHarnessMoreFor("local-only"))
                .performClick()
            compose.waitForIdle()

            compose.onNodeWithText(Strings.setupHarnessDelete()).assertIsDisplayed()
            assertTrue(
                "不可更新的纯本地插件菜单不应显示更新入口",
                compose
                    .onAllNodesWithText(Strings.setupAgyPluginUpdate())
                    .fetchSemanticsNodes()
                    .isEmpty(),
            )
        }
    }
}
