package com.dzshzx.zeta.ui.setup

import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.claude.AgyOrchestrator
import com.dzshzx.zeta.core.claude.AgyOrchestratorPatch
import com.dzshzx.zeta.core.claude.AgySettingsPatch
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.hub.HubModelChoice
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 验证 [AgySettingsScreen] 与 [AgyOrchestratorGroup] 经中枢类型化接口读写 Antigravity 设置。 */
class AgySettingsScreenTest : ShotTest() {
    /** 打开设置页，等读完；核心收到的每个 update 补丁按顺序记进返回的列表，回 [updated]。 */
    private fun open(updated: String): List<JsonObject> {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val updatePatches = CopyOnWriteArrayList<JsonObject>()
        core.respond = { call ->
            when (call.method) {
                "claudecfg.agy.read" -> INITIAL_SETTINGS
                "claudecfg.agy.update" -> {
                    updatePatches += call.params["patch"]!!.jsonObject
                    updated
                }
                else -> core.defaultReply(call)
            }
        }
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                AgySettingsScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
            }
        }
        awaitNodes(hasText(Strings.setupAgySandbox()))
        return updatePatches
    }

    @Test
    fun switchToggleAndSaveFieldsSendTypedHubPatches() {
        val updatePatches = open(UPDATED_SETTINGS)

        // 1. 切换开关：只发 enableTerminalSandbox，不带 trustedWorkspaces 与 sandboxProxy。
        compose.onNodeWithText(Strings.setupAgySandbox()).performClick()
        awaitUi { updatePatches.size >= 1 }
        val togglePatch = updatePatches[0]
        assertEquals(JsonPrimitive(true), togglePatch["enableTerminalSandbox"])
        assertFalse("trustedWorkspaces" in togglePatch)
        assertFalse("sandboxProxy" in togglePatch)

        // 2. 点顶部「保存」：留空密码不发 password/clearPassword；空可信工作区显式发 []。
        compose.onNodeWithContentDescription(Strings.setupClaudeSave()).performClick()
        awaitUi { updatePatches.size >= 2 }
        val savePatch = updatePatches[1]
        assertEquals(JsonArray(emptyList()), savePatch["trustedWorkspaces"])
        val proxy = savePatch["sandboxProxy"]!!.jsonObject
        assertEquals("http://127.0.0.1:7890", proxy["http"]?.jsonPrimitive?.content)
        assertFalse("password" in proxy)
        assertFalse("clearPassword" in proxy)
        assertEquals("p1", savePatch["gcp"]!!.jsonObject["project"]?.jsonPrimitive?.content)

        // 3. 点「清除已保存的代理密码」：只发 sandboxProxy.clearPassword=true。
        compose.scrollListTo(Strings.setupAgyProxyClearPass()).scrollIntoView()
        compose.onNodeWithText(Strings.setupAgyProxyClearPass()).performClick()
        awaitUi { updatePatches.size >= 3 }
        val clearPatch = updatePatches[2]
        assertEquals(setOf("sandboxProxy"), clearPatch.keys)
        assertEquals(
            setOf("clearPassword"),
            clearPatch["sandboxProxy"]!!.jsonObject.keys,
        )
        assertEquals(JsonPrimitive(true), clearPatch["sandboxProxy"]!!.jsonObject["clearPassword"])
    }

    // 只换代理密码：拿回的设置和原来一模一样，表单不会照它重填；存成后密码框也要清空，不然新密码一直留在框里
    @Test
    fun savingOnlyThePasswordClearsThePasswordField() {
        val updatePatches = open(INITIAL_SETTINGS)

        val passwordField = SemanticsMatcher.keyIsDefined(SemanticsProperties.Password)
        compose.scrollListTo(Strings.setupAgyProxyClearPass()).scrollIntoView()
        compose.onNode(passwordField).performTextInput("s3cret")
        compose.onNodeWithContentDescription(Strings.setupClaudeSave()).performClick()
        awaitUi { updatePatches.isNotEmpty() }

        val proxy = updatePatches.single()["sandboxProxy"]!!.jsonObject
        assertEquals("s3cret", proxy["password"]?.jsonPrimitive?.content)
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
    fun orchestratorEffortChangeAlwaysIncludesCorrespondingModel() {
        val emitted = mutableListOf<AgySettingsPatch>()
        val models =
            listOf(
                HubModelChoice(
                    value = "gemini-4-neon",
                    label = "Gemini 4 Neon",
                    id = "gemini-4-neon",
                    effortLevels = listOf("low", "medium", "high"),
                ),
            )
        val orch =
            AgyOrchestrator(
                planner = "Gemini 4 Neon (Medium)",
                plannerModel = "gemini-4-neon",
                plannerEffort = "medium",
            )

        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                MiuixPage(title = Strings.setupAgySettingsTitle(), onBack = {}) {
                    item(key = "orchestrator") {
                        AgyOrchestratorGroup(
                            orchestrator = orch,
                            models = models,
                            working = false,
                            onPatch = { emitted += it },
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

        assertTrue("expected an emitted patch", emitted.size == 1)
        assertEquals(
            AgyOrchestratorPatch(plannerModel = "gemini-4-neon", plannerEffort = "high"),
            emitted.single().orchestrator,
        )
    }

    private companion object {
        const val INITIAL_SETTINGS =
            """{"enableTerminalSandbox":false,"allowNonWorkspaceAccess":false,""" +
                """"artifactReviewPolicy":"","useG1Credits":false,"queuedMessages":"",""" +
                """"sandboxProxy":{"http":"http://127.0.0.1:7890","hasPassword":true},""" +
                """"trustedWorkspaces":[],"customModelsConfig":"",""" +
                """"gcp":{"project":"p1","location":"us-central1"}}"""

        const val UPDATED_SETTINGS =
            """{"enableTerminalSandbox":true,"allowNonWorkspaceAccess":false,""" +
                """"artifactReviewPolicy":"","useG1Credits":false,"queuedMessages":"",""" +
                """"sandboxProxy":{"http":"http://127.0.0.1:7890","hasPassword":true},""" +
                """"trustedWorkspaces":[],"customModelsConfig":"",""" +
                """"gcp":{"project":"p1","location":"us-central1"}}"""
    }
}
