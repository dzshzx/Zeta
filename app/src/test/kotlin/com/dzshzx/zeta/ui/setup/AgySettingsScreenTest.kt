package com.dzshzx.zeta.ui.setup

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
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.claude.AgyGCP
import com.dzshzx.zeta.core.claude.AgyOrchestrator
import com.dzshzx.zeta.core.claude.AgyOrchestratorPatch
import com.dzshzx.zeta.core.claude.AgySandboxProxy
import com.dzshzx.zeta.core.claude.AgySandboxProxyPatch
import com.dzshzx.zeta.core.claude.AgySettings
import com.dzshzx.zeta.core.claude.AgySettingsPatch
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.hub.HubModelChoice
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 验证 [AgySettingsScreen] 与 [AgyOrchestratorGroup] 整页草稿、差量提交与未保存离开确认。 */
class AgySettingsScreenTest : ShotTest() {
    /** 打开设置页，等读完；核心收到的每个 update 补丁按顺序记进返回的列表，回 [updated]。 */
    private fun open(
        initial: String = INITIAL_SETTINGS,
        updated: String = UPDATED_SETTINGS,
        onBack: () -> Unit = {},
    ): List<JsonObject> {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val updatePatches = CopyOnWriteArrayList<JsonObject>()
        core.respond = { call ->
            when (call.method) {
                "claudecfg.agy.read" -> initial
                "claudecfg.agy.update" -> {
                    updatePatches += call.params["patch"]!!.jsonObject
                    updated
                }
                else -> core.defaultReply(call)
            }
        }
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                AgySettingsScreen(hub = hub, backend = Backends.LOCAL, onBack = onBack)
            }
        }
        awaitNodes(hasText(Strings.setupAgySandbox()))
        return updatePatches
    }

    @Test
    fun switchToggleAndClearPasswordStayInDraftUntilSaveDiff() {
        val updatePatches = open(updated = UPDATED_SETTINGS)

        // 初始无改动：保存按钮禁用
        compose.onNodeWithContentDescription(Strings.setupClaudeSave()).assertIsNotEnabled()

        // 1. 切换开关不立刻发请求，只标记为脏
        compose.onNodeWithText(Strings.setupAgySandbox()).performClick()
        compose.waitForIdle()
        assertTrue(updatePatches.isEmpty())
        compose.onNodeWithContentDescription(Strings.setupClaudeSave()).assertIsEnabled()

        // 2. 点「清除已保存的代理密码」不弹确认、不立刻发请求，可撤销，再点一次重新标记
        compose.scrollListTo(Strings.setupAgyProxyClearPass()).scrollIntoView()
        compose.tap(Strings.setupAgyProxyClearPass())
        assertTrue(updatePatches.isEmpty())
        compose.scrollListTo(Strings.setupAgyProxyCancelClearPass()).scrollIntoView()
        compose.tap(Strings.setupAgyProxyCancelClearPass())
        compose.scrollListTo(Strings.setupAgyProxyClearPass()).scrollIntoView()
        compose.tap(Strings.setupAgyProxyClearPass())

        // 3. 点顶部「保存」：合并成单次差量 patch，只包含改动的开关和 clearPassword
        compose.tapNode(compose.onNodeWithContentDescription(Strings.setupClaudeSave()))
        awaitUi { updatePatches.size == 1 }
        val patch = updatePatches.single()
        assertEquals(setOf("enableTerminalSandbox", "sandboxProxy"), patch.keys)
        assertEquals(JsonPrimitive(true), patch["enableTerminalSandbox"])
        val proxy = patch["sandboxProxy"]!!.jsonObject
        assertEquals(setOf("clearPassword"), proxy.keys)
        assertEquals(JsonPrimitive(true), proxy["clearPassword"])
    }

    @Test
    fun savingOnlyThePasswordClearsThePasswordFieldAndResetsClearFlag() {
        val updatePatches = open(updated = INITIAL_SETTINGS)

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
        awaitUi { updatePatches.isNotEmpty() }

        val patch = updatePatches.single()
        assertEquals(setOf("sandboxProxy"), patch.keys)
        val proxy = patch["sandboxProxy"]!!.jsonObject
        assertEquals(setOf("password"), proxy.keys)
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
    fun orchestratorDraftSyncAndDiffRules() {
        val models =
            listOf(
                HubModelChoice(
                    value = "gemini-4-neon",
                    label = "Gemini 4 Neon",
                    id = "models/gemini-4-neon",
                    effortLevels = listOf("low", "medium", "high"),
                ),
                HubModelChoice(
                    value = "claude-sonnet",
                    label = "Claude Sonnet",
                    id = "claude-sonnet-4-6",
                    effortLevels = listOf("low", "medium"),
                ),
            )
        // 支持原档位则保留
        assertEquals(
            "medium",
            resolveDraftOrchestratorEffort("models/gemini-4-neon", "medium", models),
        )
        // 不支持原档位但支持 high 则选 high
        assertEquals("high", resolveDraftOrchestratorEffort("gemini-4-neon", "xhigh", models))
        // 不支持原档位且不支持 high 则取首个支持档位
        assertEquals("low", resolveDraftOrchestratorEffort("claude-sonnet-4-6", "high", models))
        // 切回跟随默认或未知模型时清空
        assertEquals("", resolveDraftOrchestratorEffort("", "high", models))
        assertEquals("", resolveDraftOrchestratorEffort("unknown-custom", "high", models))

        // 未知自定义 Orchestrator 字符串未改动时不进入 patch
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
                gcp = AgyGCP(project = "p1", location = "us-central1"),
            )
        val initialDraft = AgySettingsDraft.from(baseline)
        assertNull(diffAgySettingsPatch(baseline, initialDraft, models))

        val onlyExecutorEffort = initialDraft.copy(executorEffort = "high")
        val patch = diffAgySettingsPatch(baseline, onlyExecutorEffort, models)
        assertEquals(
            AgySettingsPatch(
                orchestrator =
                    AgyOrchestratorPatch(executorModel = "gemini-4-neon", executorEffort = "high"),
            ),
            patch,
        )
        assertNull(patch?.orchestrator?.plannerModel)
        assertNull(patch?.gcp)
        assertNull(patch?.sandboxProxy)

        // 只标记清除密码
        val clearOnly = initialDraft.copy(clearProxyPass = true)
        assertEquals(
            AgySettingsPatch(sandboxProxy = AgySandboxProxyPatch(clearPassword = true)),
            diffAgySettingsPatch(baseline, clearOnly, models),
        )
    }

    @Test
    fun orchestratorGroupUpdatesDraftEffortLocally() {
        val models =
            listOf(
                HubModelChoice(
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
                """"sandboxProxy":{"http":"http://127.0.0.1:7890","hasPassword":false},""" +
                """"trustedWorkspaces":[],"customModelsConfig":"",""" +
                """"gcp":{"project":"p1","location":"us-central1"}}"""
    }
}
