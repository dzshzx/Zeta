package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.TestDeviceHarness
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.harness.AgyGCP
import com.dzshzx.zeta.core.harness.AgyOrchestrator
import com.dzshzx.zeta.core.harness.AgySandboxProxy
import com.dzshzx.zeta.core.harness.AgySettings
import com.dzshzx.zeta.core.harness.parseAgySettings
import com.dzshzx.zeta.core.hub.HubOrchestratorModel
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.testDeviceHarness
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AgySettingsScreenTest : ComposeUiTest() {
    private var harness: TestDeviceHarness? = null

    private val updateBases = CopyOnWriteArrayList<JsonObject>()

    @After
    fun closeHarness() {
        harness?.close()
        harness = null
    }

    private fun open(
        initial: String = INITIAL_SETTINGS,
        updated: String = UPDATED_SETTINGS,
        onBack: () -> Unit = {},
    ): List<JsonObject> {
        val updateDrafts = CopyOnWriteArrayList<JsonObject>()
        val transport =
            InMemoryHubTransport()
                .onCore("config.agy.settings.read") { Json.parseToJsonElement(initial) }
                .onCore("config.agy.settings.update") { params ->
                    updateDrafts += params["draft"]!!.jsonObject
                    updateBases += params["base"]!!.jsonObject
                    Json.parseToJsonElement(updated)
                }
        val current = testDeviceHarness(app, transport = transport).also { harness = it }
        compose.setContent {
            CompositionLocalProvider(
                LocalSettings provides current.settings,
                LocalDeviceSettings provides current.deviceSettings,
                LocalHubBridge provides current.bridge,
            ) {
                ZetaTheme {
                    AgySettingsScreen(backend = Fixtures.workstation.id, onBack = onBack)
                }
            }
        }
        awaitNodes(hasText(Strings.setupAgySandbox()))
        return updateDrafts
    }

    @Test
    fun switchToggleAndClearPasswordStayInDraftUntilSave() {
        val updateDrafts = open(updated = UPDATED_SETTINGS)

        compose.onNodeWithContentDescription(Strings.setupHarnessSave()).assertIsNotEnabled()
        compose.onNodeWithText(Strings.setupAgySandboxSummary()).assertExists()

        for (lang in listOf("zh-Hans", "en")) {
            val footer = UiLanguage.within(lang) { Strings.setupAgyOrchestratorFooter() }
            assertTrue(
                "$lang Orchestrator 页脚应包含 Hydrogen 与 Helium: $footer",
                "Hydrogen" in footer && "Helium" in footer,
            )
            val summary = UiLanguage.within(lang) { Strings.setupAgySandboxSummary() }
            assertTrue("$lang 终端沙箱副标题应说明 Auto 模式: $summary", "Auto" in summary)
        }

        compose.onNodeWithText(Strings.setupAgySandbox()).performClick()
        compose.waitForIdle()
        assertTrue(updateDrafts.isEmpty())
        compose.onNodeWithContentDescription(Strings.setupHarnessSave()).assertIsEnabled()

        compose.scrollListTo(Strings.setupAgyProxyClearPass()).scrollIntoView()
        compose.tap(Strings.setupAgyProxyClearPass())
        assertTrue(updateDrafts.isEmpty())
        compose.scrollListTo(Strings.setupAgyProxyCancelClearPass()).scrollIntoView()
        compose.tap(Strings.setupAgyProxyCancelClearPass())
        compose.scrollListTo(Strings.setupAgyProxyClearPass()).scrollIntoView()
        compose.tap(Strings.setupAgyProxyClearPass())

        compose.tapNode(compose.onNodeWithContentDescription(Strings.setupHarnessSave()))
        awaitUi { updateDrafts.size == 1 }
        val draft = updateDrafts.single()
        assertFalse("toolPermission" in draft)
        assertEquals(
            parseAgySettings(Json.parseToJsonElement(INITIAL_SETTINGS).jsonObject),
            parseAgySettings(updateBases.single()),
        )
        assertEquals(JsonPrimitive(true), draft["enableTerminalSandbox"])
        assertEquals(JsonArray(emptyList()), draft["trustedWorkspaces"])
        val proxy = draft["sandboxProxy"]!!.jsonObject
        assertEquals("http://127.0.0.1:7890", proxy["http"]?.jsonPrimitive?.content)
        assertNull(proxy["password"])
        assertEquals(JsonPrimitive(true), proxy["clearPassword"])
    }

    @Test
    fun savingOnlyThePasswordClearsThePasswordFieldAndResetsClearFlag() {
        val updateDrafts = open(updated = INITIAL_SETTINGS)

        val passwordField = SemanticsMatcher.keyIsDefined(SemanticsProperties.Password)
        compose.scrollListTo(Strings.setupAgyProxyClearPass()).scrollIntoView()
        compose.tap(Strings.setupAgyProxyClearPass())
        compose.onNode(passwordField).performTextInput("s3cret")
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        val saveBtn = compose.onNodeWithContentDescription(Strings.setupHarnessSave())
        saveBtn.assertIsEnabled()
        compose.tapNode(saveBtn)
        awaitUi { updateDrafts.isNotEmpty() }

        val draft = updateDrafts.single()
        val proxy = draft["sandboxProxy"]!!.jsonObject
        assertEquals("s3cret", proxy["password"]?.jsonPrimitive?.content)
        assertEquals(JsonPrimitive(false), proxy["clearPassword"])
        awaitUi {
            compose
                .onNode(passwordField)
                .fetchSemanticsNode()
                .config
                .getOrNull(SemanticsProperties.EditableText)
                ?.text
                .isNullOrEmpty()
        }
    }

    @Test
    fun leaveWithUnsavedDraftAsksBeforeBackingOut() {
        var backed = false
        open(onBack = { backed = true })

        compose.onNodeWithText(Strings.setupAgySandbox()).performClick()
        compose.waitForIdle()

        compose.onNodeWithContentDescription(Strings.commonBack()).performClick()
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
        assertFalse(backed)

        compose.onNodeWithText(Strings.commonCancel()).performClick()
        compose.waitForIdle()
        assertFalse(backed)

        compose.onNodeWithContentDescription(Strings.commonBack()).performClick()
        awaitNodes(hasText(Strings.setupHarnessDiscard()))
        compose.onNodeWithText(Strings.setupHarnessDiscard()).performClick()
        compose.waitForIdle()
        assertTrue(backed)
    }

    @Test
    fun httpsProxyPlaceholderUsesHttpsScheme() {
        open()
        compose.scrollListTo(Strings.setupAgyProxyHttps()).scrollIntoView()
        compose.onNodeWithText("https://127.0.0.1:7890", substring = true).assertExists()
    }

    @Test
    fun draftDirtyTrackingAndSaveDraftMapping() {
        val baseline =
            AgySettings(
                orchestrator =
                    AgyOrchestrator(
                        planner = "custom-raw-model",
                        executor = "Gemini 4 Neon (Medium)",
                        executorModel = "models/gemini-4-neon",
                        executorEffort = "medium",
                    ),
                sandboxProxy = AgySandboxProxy(http = "http://127.0.0.1:7890", hasPassword = true),
                trustedWorkspaces = listOf("/a"),
                gcp = AgyGCP(project = "p1", location = "us-central1"),
            )
        val initialDraft = AgySettingsDraft.from(baseline)
        assertFalse(agySettingsDirty(baseline, initialDraft))
        assertFalse(agySettingsDirty(baseline, initialDraft.copy(workspaces = "  /a  \n\n")))

        val changed = initialDraft.copy(executorEffort = "high", clearProxyPass = true)
        assertTrue(agySettingsDirty(baseline, changed))
        val save = changed.toSaveDraft(hasSavedPassword = true)
        assertNull(save.toolPermission)
        assertEquals("custom-raw-model", save.orchestrator.plannerModel)
        assertEquals("models/gemini-4-neon", save.orchestrator.executorModel)
        assertEquals("high", save.orchestrator.executorEffort)
        assertNull(save.sandboxProxy.password)
        assertTrue(save.sandboxProxy.clearPassword)
        assertEquals(listOf("/a"), save.trustedWorkspaces)
    }

    @Test
    fun orchestratorGroupUpdatesDraftEffortLocally() {
        val models =
            listOf(
                HubOrchestratorModel(
                    value = "gemini-4-neon",
                    label = "Gemini 4 Neon",
                    id = "gemini-4-neon",
                    effortLevels = listOf("low", "medium", "high"),
                ),
            )
        var draft = AgySettingsDraft(plannerModel = "gemini-4-neon", plannerEffort = "medium")

        compose.setContent {
            ZetaTheme {
                MiuixPage(title = Strings.setupAgySettingsTitle(), onBack = {}) {
                    item(key = "orchestrator") {
                        AgyOrchestratorGroup(
                            draft = draft,
                            models = models,
                            working = false,
                            onDraft = { draft = it },
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.setupAgyPlannerEffort()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(effortLabel("high")!!).performClick()
        compose.waitForIdle()

        assertEquals("gemini-4-neon", draft.plannerModel)
        assertEquals("high", draft.plannerEffort)
    }

    @Test
    fun orchestratorGroupPreservesAndDisplaysOutOfRangeEffort() {
        val models =
            listOf(
                HubOrchestratorModel(
                    value = "gemini-4-neon",
                    label = "Gemini 4 Neon",
                    id = "gemini-4-neon",
                    effortLevels = listOf("low", "medium", "high"),
                ),
            )
        var draft = AgySettingsDraft(plannerModel = "gemini-4-neon", plannerEffort = "ultra")

        compose.setContent {
            ZetaTheme {
                MiuixPage(title = Strings.setupAgySettingsTitle(), onBack = {}) {
                    item(key = "orchestrator") {
                        AgyOrchestratorGroup(
                            draft = draft,
                            models = models,
                            working = false,
                            onDraft = { draft = it },
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(effortLabel("ultra")!!).assertExists()
        compose.onNodeWithText(Strings.setupAgyPlannerEffort()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(effortLabel("low")!!).performClick()
        compose.waitForIdle()

        assertEquals("low", draft.plannerEffort)
    }

    private companion object {
        const val INITIAL_SETTINGS =
            """{"enableTerminalSandbox":false,"allowNonWorkspaceAccess":false,""" +
                """"artifactReviewPolicy":"","useG1Credits":false,""" +
                """"sandboxProxy":{"http":"http://127.0.0.1:7890","hasPassword":true},""" +
                """"trustedWorkspaces":[],"customModelsConfig":"",""" +
                """"gcp":{"project":"p1","location":"us-central1"}}"""

        const val UPDATED_SETTINGS =
            """{"enableTerminalSandbox":true,"allowNonWorkspaceAccess":false,""" +
                """"artifactReviewPolicy":"","useG1Credits":false,""" +
                """"sandboxProxy":{"http":"http://127.0.0.1:7890","hasPassword":false},""" +
                """"trustedWorkspaces":[],"customModelsConfig":"",""" +
                """"gcp":{"project":"p1","location":"us-central1"}}"""
    }
}
