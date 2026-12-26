package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertHasNoClickAction
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextReplacement
import com.dzshzx.zeta.core.hub.HubDeviceCoreSettings
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ThinkingTranslateSettingsTest : ComposeUiTest() {
    private fun scrollTopListTo(text: String): SemanticsNodeInteraction {
        val prev = compose.mainClock.autoAdvance
        compose.mainClock.autoAdvance = true
        try {
            compose.onAllNodes(hasScrollToNodeAction()).onLast().performScrollToNode(hasText(text))
        } finally {
            compose.mainClock.autoAdvance = prev
        }
        return compose.onNodeWithText(text)
    }

    @Test
    fun hostSettingsShowsStatusSummaryAndOpensSubpageWithOriginGuardTestAndSave() {
        var lastTestParams: JsonObject? = null
        var lastSaveParams: JsonObject? = null
        val savedReply = buildJsonObject {
            put("auto_title", true)
            put("idle_minutes", 10)
            put("thinking_translate_enabled", true)
            put("thinking_translate_base_url", "https://api.example.com/v1")
            put("thinking_translate_model", "gpt-4o-mini")
            put("thinking_translate_has_key", true)
            put("thinking_translate_key_rev", 2L)
        }
        val transport =
            InMemoryHubTransport()
                .onCore("system.settings") { savedReply }
                .onCore("system.test_thinking_translate") { params ->
                    lastTestParams = params
                    buildJsonObject { put("ok", true) }
                }
                .onCore("system.set_settings") { params ->
                    lastSaveParams = params
                    buildJsonObject {
                        put("auto_title", true)
                        put("idle_minutes", 10)
                        put("thinking_translate_enabled", true)
                        put("thinking_translate_base_url", "https://other.example.com/v1")
                        put("thinking_translate_model", "gpt-4o-mini")
                        put("thinking_translate_has_key", false)
                        put("thinking_translate_key_rev", 3L)
                    }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend =
                    mapOf(
                        Fixtures.workstation.id to
                            HubDeviceCoreSettings(
                                autoTitle = true,
                                idleMinutes = 10,
                                thinkingTranslateEnabled = true,
                                thinkingTranslateBaseUrl = "https://api.example.com/v1",
                                thinkingTranslateModel = "gpt-4o-mini",
                                thinkingTranslateHasKey = true,
                                thinkingTranslateKeyRev = 2L,
                            ),
                    ),
            ),
        )

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    HostSettingsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                        onShowChat = {},
                    )
                }
            }
        }

        // Entry row on HostSettingsScreen shows status summary only
        compose.scrollListTo(Strings.settingsThinkingTranslateTitle()).assertExists()
        compose
            .scrollListTo(Strings.settingsThinkingTranslateOnSummary("gpt-4o-mini"))
            .assertExists()

        // Navigate into ThinkingTranslateScreen subpage
        compose.onNodeWithText(Strings.settingsThinkingTranslateTitle()).performClick()
        advanceUi(500)
        awaitNodes(hasText(Strings.settingsThinkingTranslateEnable()))
        scrollTopListTo(Strings.settingsThinkingTranslateModelFooter()).assertExists()

        // Same-origin test connection omits api_key (reuses stored key on remote host)
        scrollTopListTo(Strings.settingsThinkingTranslateTest()).performClick()
        awaitNodes(hasText(Strings.settingsThinkingTranslateTestSuccess()))
        val firstTest = checkNotNull(lastTestParams)
        assertEquals("https://api.example.com/v1", (firstTest["base_url"] as JsonPrimitive).content)
        assertEquals("gpt-4o-mini", (firstTest["model"] as JsonPrimitive).content)
        assertFalse(firstTest.containsKey("api_key"))

        // Change Base URL origin while saved key exists => warning shown, save & test disabled
        scrollTopListTo(Strings.settingsThinkingTranslateBaseUrl())
        compose
            .onNode(hasSetTextAction() and hasText("https://api.example.com/v1"))
            .performTextReplacement("https://other.example.com/v1")
        compose.waitForIdle()
        scrollTopListTo(Strings.settingsThinkingTranslateOriginChangedWarning()).assertExists()
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsNotEnabled()
        scrollTopListTo(Strings.settingsThinkingTranslateTest()).assertHasNoClickAction()

        // Clear saved key => warning resolves, test sends api_key = "", save sends api_key = ""
        scrollTopListTo(Strings.settingsThinkingTranslateKeyClear()).performClick()
        compose.waitForIdle()
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsEnabled()

        scrollTopListTo(Strings.settingsThinkingTranslateTest()).performClick()
        awaitNodes(hasText(Strings.settingsThinkingTranslateTestSuccess()))
        val secondTest = checkNotNull(lastTestParams)
        assertEquals("", (secondTest["api_key"] as JsonPrimitive).content)

        // Save submits patch and updates DeviceSettingsStore
        compose.onNode(hasContentDescription(Strings.commonSave())).performClick()
        advanceUi(500)
        awaitNodes(hasText(Strings.settingsHostThisDevice()))
        val savedPatch = checkNotNull(lastSaveParams)
        assertEquals(
            "https://other.example.com/v1",
            (savedPatch["thinking_translate_base_url"] as JsonPrimitive).content,
        )
        assertEquals("", (savedPatch["thinking_translate_api_key"] as JsonPrimitive).content)
        assertEquals(
            "",
            (savedPatch["thinking_translate_reasoning_effort"] as JsonPrimitive).content,
        )
        val updated = runtime.deviceSettings.coreSettings(Fixtures.workstation.id)
        assertNotNull(updated)
        assertEquals("https://other.example.com/v1", updated!!.thinkingTranslateBaseUrl)
        assertFalse(updated.thinkingTranslateHasKey)
        assertEquals(3L, updated.thinkingTranslateKeyRev)
        assertTrue(updated.thinkingTranslateReady)
    }

    @Test
    fun reasoningEffortDropdownSavesAndSendsDraftEffortOnTest() {
        var lastTestParams: JsonObject? = null
        var lastSaveParams: JsonObject? = null
        val initialSettings =
            HubDeviceCoreSettings(
                autoTitle = true,
                idleMinutes = 10,
                thinkingTranslateEnabled = true,
                thinkingTranslateBaseUrl = "https://api.example.com/v1",
                thinkingTranslateModel = "qwen-turbo",
                thinkingTranslateReasoningEffort = "",
                thinkingTranslateHasKey = true,
                thinkingTranslateKeyRev = 1L,
            )
        val transport =
            InMemoryHubTransport()
                .onCore("system.settings") {
                    buildJsonObject {
                        put("auto_title", true)
                        put("idle_minutes", 10)
                        put("thinking_translate_enabled", true)
                        put("thinking_translate_base_url", "https://api.example.com/v1")
                        put("thinking_translate_model", "qwen-turbo")
                        put("thinking_translate_reasoning_effort", "")
                        put("thinking_translate_has_key", true)
                        put("thinking_translate_key_rev", 1L)
                    }
                }
                .onCore("system.test_thinking_translate") { params ->
                    lastTestParams = params
                    buildJsonObject { put("ok", true) }
                }
                .onCore("system.set_settings") { params ->
                    lastSaveParams = params
                    buildJsonObject {
                        put("auto_title", true)
                        put("idle_minutes", 10)
                        put("thinking_translate_enabled", true)
                        put("thinking_translate_base_url", "https://api.example.com/v1")
                        put("thinking_translate_model", "qwen-turbo")
                        put("thinking_translate_reasoning_effort", "none")
                        put("thinking_translate_has_key", true)
                        put("thinking_translate_key_rev", 1L)
                    }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend = mapOf(Fixtures.workstation.id to initialSettings),
            ),
        )

        var backed = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ThinkingTranslateScreen(
                        backend = Fixtures.workstation.id,
                        onBack = { backed = true },
                    )
                }
            }
        }
        awaitNodes(hasText(Strings.settingsThinkingTranslateEnable()))

        // Open reasoning effort dropdown and select "none" (CoreStrings.effortNone()).
        scrollTopListTo(Strings.settingsThinkingTranslateReasoningEffort()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(CoreStrings.effortNone()).performClick()
        compose.waitForIdle()

        // Test connection sends reasoning_effort = "none" from draft.
        scrollTopListTo(Strings.settingsThinkingTranslateTest()).performClick()
        awaitNodes(hasText(Strings.settingsThinkingTranslateTestSuccess()))
        assertEquals(
            "none",
            (checkNotNull(lastTestParams)["reasoning_effort"] as JsonPrimitive).content,
        )

        // Save sends thinking_translate_reasoning_effort = "none" and updates store.
        compose.onNode(hasContentDescription(Strings.commonSave())).performClick()
        awaitUi { backed }
        assertEquals(
            "none",
            (checkNotNull(lastSaveParams)["thinking_translate_reasoning_effort"] as JsonPrimitive)
                .content,
        )
        assertEquals(
            "none",
            runtime.deviceSettings
                .coreSettings(Fixtures.workstation.id)
                ?.thinkingTranslateReasoningEffort,
        )
    }

    @Test
    fun emptySavedBaseUrlWithKeyTriggersOriginGuardOnNewUrl() {
        val initialSettings =
            HubDeviceCoreSettings(
                autoTitle = true,
                idleMinutes = 10,
                thinkingTranslateEnabled = false,
                thinkingTranslateBaseUrl = "",
                thinkingTranslateModel = "gpt-4o-mini",
                thinkingTranslateHasKey = true,
                thinkingTranslateKeyRev = 1L,
            )
        val transport =
            InMemoryHubTransport().onCore("system.settings") {
                buildJsonObject {
                    put("auto_title", true)
                    put("idle_minutes", 10)
                    put("thinking_translate_enabled", false)
                    put("thinking_translate_base_url", "")
                    put("thinking_translate_model", "gpt-4o-mini")
                    put("thinking_translate_has_key", true)
                    put("thinking_translate_key_rev", 1L)
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend = mapOf(Fixtures.workstation.id to initialSettings),
            ),
        )

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ThinkingTranslateScreen(backend = Fixtures.workstation.id, onBack = {})
                }
            }
        }
        awaitNodes(hasText(Strings.settingsThinkingTranslateEnable()))

        scrollTopListTo(Strings.settingsThinkingTranslateBaseUrl())
        compose
            .onNode(hasSetTextAction() and hasText(Strings.settingsThinkingTranslateBaseUrlHint()))
            .performTextReplacement("https://new.example/v1")
        compose.waitForIdle()

        scrollTopListTo(Strings.settingsThinkingTranslateOriginChangedWarning()).assertExists()
        compose.onNode(hasContentDescription(Strings.commonSave())).assertIsNotEnabled()
        scrollTopListTo(Strings.settingsThinkingTranslateTest()).assertHasNoClickAction()
    }

    @Test
    fun saveSurvivesStaleDevicesPushWhileInFlight() {
        val saveStarted = CountDownLatch(1)
        val releaseSave = CountDownLatch(1)
        val oldSettings =
            HubDeviceCoreSettings(
                autoTitle = true,
                idleMinutes = 10,
                thinkingTranslateEnabled = true,
                thinkingTranslateBaseUrl = "https://api.example.com/v1",
                thinkingTranslateModel = "gpt-4o-mini",
                thinkingTranslateHasKey = true,
                thinkingTranslateKeyRev = 1L,
            )
        var serverSettings = buildJsonObject {
            put("auto_title", true)
            put("idle_minutes", 10)
            put("thinking_translate_enabled", true)
            put("thinking_translate_base_url", "https://api.example.com/v1")
            put("thinking_translate_model", "gpt-4o-mini")
            put("thinking_translate_has_key", true)
            put("thinking_translate_key_rev", 1L)
        }
        val transport =
            InMemoryHubTransport()
                .onCore("system.settings") { serverSettings }
                .onCore("system.set_settings") {
                    saveStarted.countDown()
                    assertTrue(releaseSave.await(5, TimeUnit.SECONDS))
                    buildJsonObject {
                        put("auto_title", true)
                        put("idle_minutes", 10)
                        put("thinking_translate_enabled", true)
                        put("thinking_translate_base_url", "https://api.example.com/v1")
                        put("thinking_translate_model", "gpt-4.1-mini")
                        put("thinking_translate_has_key", true)
                        put("thinking_translate_key_rev", 2L)
                    }
                        .also { serverSettings = it }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend = mapOf(Fixtures.workstation.id to oldSettings),
            ),
        )

        var backed = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ThinkingTranslateScreen(
                        backend = Fixtures.workstation.id,
                        onBack = { backed = true },
                    )
                }
            }
        }
        awaitNodes(hasText(Strings.settingsThinkingTranslateEnable()))

        scrollTopListTo(Strings.settingsThinkingTranslateModel())
        compose
            .onNode(hasSetTextAction() and hasText("gpt-4o-mini"))
            .performTextReplacement("gpt-4.1-mini")
        compose.waitForIdle()

        compose.onNode(hasContentDescription(Strings.commonSave())).performClick()
        assertTrue(saveStarted.await(5, TimeUnit.SECONDS))

        // While save is in flight, hub pushes stale state.devices snapshot with old model.
        compose.runOnIdle {
            runtime.deviceSettings.applyHubDevices(
                HubDevicesPatch(
                    full = false,
                    remoteHosts = listOf(Fixtures.workstation),
                    coreSettingsByBackend = mapOf(Fixtures.workstation.id to oldSettings),
                ),
            )
        }

        releaseSave.countDown()
        awaitUi { backed }
        assertTrue(backed)

        val updated = runtime.deviceSettings.coreSettings(Fixtures.workstation.id)
        assertNotNull(updated)
        assertEquals("gpt-4.1-mini", updated!!.thinkingTranslateModel)
        assertEquals(2L, updated.thinkingTranslateKeyRev)
    }

    @Test
    fun saveCommitsToStoreEvenIfScreenUnmountsWhileInFlight() {
        val saveStarted = CountDownLatch(1)
        val releaseSave = CountDownLatch(1)
        val oldSettings =
            HubDeviceCoreSettings(
                autoTitle = true,
                idleMinutes = 10,
                thinkingTranslateEnabled = true,
                thinkingTranslateBaseUrl = "https://api.example.com/v1",
                thinkingTranslateModel = "gpt-4o-mini",
                thinkingTranslateHasKey = true,
                thinkingTranslateKeyRev = 1L,
            )
        val transport =
            InMemoryHubTransport()
                .onCore("system.settings") {
                    buildJsonObject {
                        put("auto_title", true)
                        put("idle_minutes", 10)
                        put("thinking_translate_enabled", true)
                        put("thinking_translate_base_url", "https://api.example.com/v1")
                        put("thinking_translate_model", "gpt-4o-mini")
                        put("thinking_translate_has_key", true)
                        put("thinking_translate_key_rev", 1L)
                    }
                }
                .onCore("system.set_settings") {
                    saveStarted.countDown()
                    assertTrue(releaseSave.await(5, TimeUnit.SECONDS))
                    buildJsonObject {
                        put("auto_title", true)
                        put("idle_minutes", 10)
                        put("thinking_translate_enabled", true)
                        put("thinking_translate_base_url", "https://api.example.com/v1")
                        put("thinking_translate_model", "gpt-4.1-nano")
                        put("thinking_translate_has_key", true)
                        put("thinking_translate_key_rev", 2L)
                    }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend = mapOf(Fixtures.workstation.id to oldSettings),
            ),
        )

        var showScreen by mutableStateOf(true)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    if (showScreen) {
                        ThinkingTranslateScreen(
                            backend = Fixtures.workstation.id,
                            onBack = { showScreen = false },
                        )
                    }
                }
            }
        }
        awaitNodes(hasText(Strings.settingsThinkingTranslateEnable()))

        scrollTopListTo(Strings.settingsThinkingTranslateModel())
        compose
            .onNode(hasSetTextAction() and hasText("gpt-4o-mini"))
            .performTextReplacement("gpt-4.1-nano")
        compose.waitForIdle()

        compose.onNode(hasContentDescription(Strings.commonSave())).performClick()
        assertTrue(saveStarted.await(5, TimeUnit.SECONDS))

        // User navigates away before RPC finishes, cancelling the screen's rememberCoroutineScope.
        compose.runOnIdle { showScreen = false }
        compose.waitForIdle()

        // Release RPC; DeviceSettingsStore must still receive the saved settings.
        releaseSave.countDown()
        awaitUi {
            runtime.deviceSettings.coreSettings(Fixtures.workstation.id)?.thinkingTranslateModel ==
                "gpt-4.1-nano"
        }
        val updated = runtime.deviceSettings.coreSettings(Fixtures.workstation.id)
        assertNotNull(updated)
        assertEquals("gpt-4.1-nano", updated!!.thinkingTranslateModel)
        assertEquals(2L, updated.thinkingTranslateKeyRev)
        assertFalse(
            runtime.deviceSettings.hasPendingCoreSettingsWrite(Fixtures.workstation.id),
        )
    }
}
