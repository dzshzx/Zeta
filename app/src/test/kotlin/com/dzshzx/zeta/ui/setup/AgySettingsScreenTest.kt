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
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.TestDeviceHarness
import com.dzshzx.zeta.core.claude.AgyGCP
import com.dzshzx.zeta.core.claude.AgyOrchestrator
import com.dzshzx.zeta.core.claude.AgySandboxProxy
import com.dzshzx.zeta.core.claude.AgySettings
import com.dzshzx.zeta.core.claude.parseAgySettings
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.hub.HubOrchestratorModel
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.testDeviceHarness
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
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

/** 验证 [AgySettingsScreen] 与 [AgyOrchestratorGroup] 整页草稿、完整结构化提交与未保存离开确认。 */
class AgySettingsScreenTest : ComposeUiTest() {
    private var harness: TestDeviceHarness? = null

    /** 核心收到的每个 update 带的 base（打开或上次保存时读到的设置），按顺序记。 */
    private val updateBases = CopyOnWriteArrayList<JsonObject>()

    @After
    fun closeHarness() {
        harness?.close()
        harness = null
    }

    /** 打开设置页，等读完；核心收到的每个 update 草稿按顺序记进返回的列表，回 [updated]。 */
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
                ZetaTheme(windowBackdrop = false) {
                    AgySettingsScreen(backend = Backends.LOCAL, onBack = onBack)
                }
            }
        }
        awaitNodes(hasText(Strings.setupAgySandbox()))
        return updateDrafts
    }

    @Test
    fun switchToggleAndClearPasswordStayInDraftUntilSave() {
        val updateDrafts = open(updated = UPDATED_SETTINGS)

        // 初始无改动：保存按钮禁用
        compose.onNodeWithContentDescription(Strings.setupClaudeSave()).assertIsNotEnabled()

        // 1. 切换开关不立刻发请求，只标记为脏
        compose.onNodeWithText(Strings.setupAgySandbox()).performClick()
        compose.waitForIdle()
        assertTrue(updateDrafts.isEmpty())
        compose.onNodeWithContentDescription(Strings.setupClaudeSave()).assertIsEnabled()

        // 2. 点「清除已保存的代理密码」不弹确认、不立刻发请求，可撤销，再点一次重新标记
        compose.scrollListTo(Strings.setupAgyProxyClearPass()).scrollIntoView()
        compose.tap(Strings.setupAgyProxyClearPass())
        assertTrue(updateDrafts.isEmpty())
        compose.scrollListTo(Strings.setupAgyProxyCancelClearPass()).scrollIntoView()
        compose.tap(Strings.setupAgyProxyCancelClearPass())
        compose.scrollListTo(Strings.setupAgyProxyClearPass()).scrollIntoView()
        compose.tap(Strings.setupAgyProxyClearPass())

        // 3. 点顶部「保存」：提交完整结构化草稿，不含 toolPermission，保留非 null 空工作区数组
        compose.tapNode(compose.onNodeWithContentDescription(Strings.setupClaudeSave()))
        awaitUi { updateDrafts.size == 1 }
        val draft = updateDrafts.single()
        assertFalse("toolPermission" in draft)
        // 带上打开时读到的设置，核心只写改过的字段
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
        // 先标记清除密码，再输入新密码应自动复位清除标记
        compose.tap(Strings.setupAgyProxyClearPass())
        compose.onNode(passwordField).performTextInput("s3cret")
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        val saveBtn = compose.onNodeWithContentDescription(Strings.setupClaudeSave())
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

        // 改一个开关使页面变脏
        compose.onNodeWithText(Strings.setupAgySandbox()).performClick()
        compose.waitForIdle()

        // 点返回弹出放弃确认框，未真正离开
        compose.onNodeWithContentDescription(Strings.commonBack()).performClick()
        awaitNodes(hasText(Strings.setupClaudeDiscardTitle()))
        assertFalse(backed)

        // 点取消留在页面
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        compose.waitForIdle()
        assertFalse(backed)

        // 再点返回并确认放弃
        compose.onNodeWithContentDescription(Strings.commonBack()).performClick()
        awaitNodes(hasText(Strings.setupClaudeDiscard()))
        compose.onNodeWithText(Strings.setupClaudeDiscard()).performClick()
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
            ZetaTheme(windowBackdrop = false) {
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
            ZetaTheme(windowBackdrop = false) {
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
        // 超出当前模型可选列表的已配置思考强度应按本地化名称保留并展示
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
