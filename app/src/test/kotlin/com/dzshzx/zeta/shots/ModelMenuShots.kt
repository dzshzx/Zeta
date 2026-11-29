package com.dzshzx.zeta.shots

import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ModelOption
import com.dzshzx.zeta.core.ReportedModels
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.claude.AgyOrchestrator
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.settings.DefaultEffortScreen
import com.dzshzx.zeta.ui.settings.HostSettingsScreen
import com.dzshzx.zeta.ui.setup.AgyOrchestratorGroup
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 模型菜单只直接列各系列最新的，旧版本在「更多模型」二级菜单里；清单是 Claude Code 2.1.329 实际报的那 14 项。 */
class ModelMenuShots : ShotTest() {
    private fun hub(): ConversationHub {
        val hub = Fixtures.readyHub(app)
        val backend = Backends.LOCAL
        hub.accounts(backend).config = ClaudeConfigCore { method, _, _ ->
            if (method == "config.models.read")
                Json.parseToJsonElement("""{"relay":"","model":"","models":[]}""")
            else null
        }
        hub.refreshModelOptions(backend)
        awaitCore { !hub.modelSourceChanging(backend) }
        hub.models = mapOf(backend to ReportedModels)
        return hub
    }

    /** 顶栏的模型菜单：默认和四个系列最新的，最后是「更多模型」。 */
    @Test
    fun chatMenu() {
        val hub = hub()
        shoot("model-menu", prepare = { tap("Claude · Opus 5.5") }) {
            ChatScreen(
                hub = hub,
                onOpenPane = {},
                onOpenSettings = {},
                onOpenInstall = {},
                onOpenLogin = {},
            )
        }
    }

    /** 点开「更多模型」：旧版本按系列、从新到旧；这个对话选的是 Opus 4.8，「更多模型」下面写着它。 */
    @Test
    fun chatMenuOlder() {
        val hub = hub()
        hub.current.core { it.copy(model = "claude-opus-4-8") }
        shoot(
            "model-menu-older",
            prepare = {
                tap("Claude · Opus 4.8")
                tap(Strings.settingsModelMore())
            },
        ) {
            ChatScreen(
                hub = hub,
                onOpenPane = {},
                onOpenSettings = {},
                onOpenInstall = {},
                onOpenLogin = {},
            )
        }
    }

    /** 在「更多模型」里点一个旧版本：这个对话换成它，菜单收起。 */
    @Test
    fun choosingAnOlderModel() {
        val hub = hub()
        val core = FakeCore().install(hub)
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ChatScreen(
                    hub = hub,
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
        compose.tap("Claude · Opus 5.5")
        compose.tap(Strings.settingsModelMore())
        compose.tap("Opus 4.7")
        assertEquals("claude-opus-4-7", core.next("conv.model").str("value"))
        awaitCore { hub.current.model == "claude-opus-4-7" }
        compose.waitForIdle()
        assertTrue(
            "顶栏换成 Opus 4.7",
            runCatching { compose.onNodeWithText("Claude · Opus 4.7").fetchSemanticsNode() }
                .isSuccess,
        )
        assertTrue("菜单收起了", compose.onAllNodesWithText("Opus 4.6").fetchSemanticsNodes().isEmpty())
    }

    /** 设置 › 手机里的默认模型：同样两层。 */
    @Test
    fun settingsDefaultModel() {
        val hub = hub()
        hub.updateClaudeDefaults(
            Backends.LOCAL,
            ClaudeDefaults(
                model = null,
                permissionMode = null,
                efforts = emptyMap(),
                effort = null,
            ),
        )
        shoot(
            "model-settings-older",
            prepare = {
                tap(Strings.settingsDefaultsModel())
                tap(Strings.settingsModelMore())
            },
        ) {
            HostSettingsScreen(
                hub = hub,
                backend = Backends.LOCAL,
                onBack = {},
                onOpenLinux = {},
                onShowChat = {},
            )
        }
    }

    /** 默认思考强度：各系列最新的和设过的旧版本（Opus 4.6）直接列出，其余旧版本收在「更多模型」一行后面。 */
    @Test
    fun defaultEffortFolded() {
        val hub = hub()
        hub.updateClaudeDefaults(
            Backends.LOCAL,
            ClaudeDefaults(
                model = null,
                permissionMode = null,
                efforts = mapOf("claude-opus-4-6" to "high"),
                effort = null,
            ),
        )
        shoot("model-default-effort") {
            DefaultEffortScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
        }
    }

    /** Antigravity Orchestrator：胶囊显示友好名，菜单里多个预设收进 Orchestrator 二级菜单。 */
    @Test
    fun agyOrchestratorMenu() {
        val hub = Fixtures.readyHub(app)
        val backend = Backends.LOCAL
        hub.accounts(backend, Harnesses.AGY).config =
            ClaudeConfigCore(Harnesses.AGY) { method, _, _ ->
                if (method == "config.models.read")
                    Json.parseToJsonElement(
                        """
                        {
                          "relay": "",
                          "model": "gemini-pro-orchestrator-neon",
                          "models": [
                            {"id":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh"]},
                            {"id":"gemini-4-carbon","displayName":"Gemini 4 Carbon","supportsEffort":true,"supportedEffortLevels":["low","medium","high"]},
                            {"id":"gemini-pro-orchestrator-neon","displayName":"Orchestrator (Neon)","supportsEffort":false,"supportedEffortLevels":[]},
                            {"id":"gemini-pro-orchestrator","displayName":"Orchestrator (Carbon)","supportsEffort":false,"supportedEffortLevels":[]},
                            {"id":"gemini-pro-orchestrator-argon","displayName":"Orchestrator (Argon)","supportsEffort":false,"supportedEffortLevels":[]}
                          ]
                        }
                        """
                            .trimIndent(),
                    )
                else null
            }
        hub.refreshModelOptions(backend, Harnesses.AGY)
        awaitCore {
            hub.modelOptions(backend, Harnesses.AGY).any {
                it.value == "gemini-pro-orchestrator-neon"
            }
        }
        hub.current.setHarness(Harnesses.AGY)
        hub.current.core {
            it.copy(harness = Harnesses.AGY, model = "gemini-pro-orchestrator-neon")
        }
        shoot(
            "model-menu-agy-orchestrator",
            prepare = {
                tap("Antigravity · Orchestrator (Neon)")
                tap(Strings.settingsModelOrchestrator())
            },
        ) {
            ChatScreen(
                hub = hub,
                onOpenPane = {},
                onOpenSettings = {},
                onOpenInstall = {},
                onOpenLogin = {},
            )
        }
    }

    /** Antigravity 高级设置：结构化「双模型编排（Orchestrator）」分组。 */
    @Test
    fun agyOrchestratorSettings() {
        val models =
            listOf(
                ModelOption(
                    "gemini-4-neon",
                    "Gemini 4 Neon",
                    "",
                    "gemini-4-neon",
                    listOf("low", "medium", "high", "xhigh"),
                ),
                ModelOption(
                    "gemini-4-carbon",
                    "Gemini 4 Carbon",
                    "",
                    "gemini-4-carbon",
                    listOf("low", "medium", "high"),
                ),
                ModelOption(
                    "gemini-pro-orchestrator-neon",
                    "Orchestrator (Neon)",
                    "",
                    "gemini-pro-orchestrator-neon",
                    emptyList(),
                ),
            )
        val orch =
            AgyOrchestrator(
                planner = "Gemini 4 Neon (Medium)",
                executor = "Gemini 4 Carbon (Low)",
                plannerModel = "gemini-4-neon",
                plannerEffort = "medium",
                executorModel = "gemini-4-carbon",
                executorEffort = "low",
            )
        shoot("agy-orchestrator-settings") {
            MiuixPage(title = Strings.setupAgySettingsTitle(), onBack = {}) {
                item(key = "orchestrator") {
                    AgyOrchestratorGroup(
                        orchestrator = orch,
                        models = models,
                        working = false,
                        onPatch = {},
                    )
                }
            }
        }
    }
}
