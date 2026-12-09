package com.dzshzx.zeta.shots

import android.app.Application
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ReportedComposerModelMenu
import com.dzshzx.zeta.core.ReportedModelChoices
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.conv.ComposerModelChoice
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.HubEffortConfig
import com.dzshzx.zeta.core.hub.HubEffortRow
import com.dzshzx.zeta.core.hub.HubOrchestratorModel
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.settings.DefaultEffortScreen
import com.dzshzx.zeta.ui.settings.HarnessSettingsScreen
import com.dzshzx.zeta.ui.setup.AgyOrchestratorGroup
import org.junit.Test

/** 模型菜单只直接列各系列最新的，旧版本在「更多模型」二级菜单里；清单由中枢按最新/旧版分好层下发。 */
class ModelMenuShots : ShotTest() {
    private fun runtime(): ZetaRuntime = modelMenuRuntime(app)

    /** 顶栏的模型菜单：默认和四个系列最新的，最后是「更多模型」。 */
    @Test
    fun chatMenu() {
        val runtime = runtime()
        shoot("model-menu", prepare = { tap("Claude · Opus 5.5") }) {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    /** 点开「更多模型」：旧版本按系列、从新到旧；这个对话选的是 Opus 4.8，「更多模型」下面写着它。 */
    @Test
    fun chatMenuOlder() {
        val runtime = runtime()
        runtime.conversations.current.core {
            it.copy(
                model = "claude-opus-4-8",
                composerModel =
                    ReportedComposerModelMenu.copy(
                        chosen = "claude-opus-4-8",
                        chosenName = "Opus 4.8",
                    ),
            )
        }
        shoot(
            "model-menu-older",
            prepare = {
                tap("Claude · Opus 4.8")
                tap(Strings.settingsModelMore())
            },
        ) {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    /** 设置 › 手机里的默认模型：同样两层。 */
    @Test
    fun settingsDefaultModel() {
        val runtime = runtime()
        runtime.deviceSettings.updateClaudeDefaults(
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
            ProvideAppModules(runtime) {
                HarnessSettingsScreen(
                    backend = Backends.LOCAL,
                    harness = Harnesses.CLAUDE,
                    page = null,
                    onOpen = {},
                    onBack = {},
                )
            }
        }
    }

    /** 默认思考强度：各系列最新模型和已单独配置的旧版模型（Opus 4.6）直接列出，未配置的旧版与其他模型统一归入末尾「其他模型」。 */
    @Test
    fun defaultEffortFolded() {
        val runtime = runtime()
        val levels = listOf("low", "medium", "high", "xhigh", "max")
        runtime.deviceSettings.updateClaudeDefaults(
            Backends.LOCAL,
            ClaudeDefaults(
                model = null,
                permissionMode = null,
                efforts = mapOf("claude-opus-4-6" to "high"),
                effort = null,
            ),
            effortConfig =
                HubEffortConfig(
                    mode = "fixed",
                    rows =
                        listOf(
                            HubEffortRow("claude-opus-5-5", "Opus 5.5", "", levels),
                            HubEffortRow("claude-fable-5-2", "Fable 5.2", "", levels),
                            HubEffortRow("claude-sonnet-5-5", "Sonnet 5.5", "", levels),
                            HubEffortRow("claude-haiku-5-5", "Haiku 5.5", "", levels),
                            HubEffortRow("claude-opus-4-6", "Opus 4.6", "high", levels),
                            HubEffortRow("", "", "", levels),
                        ),
                ),
        )
        shoot("model-default-effort") {
            ProvideAppModules(runtime) {
                DefaultEffortScreen(
                    backend = Backends.LOCAL,
                    harness = Harnesses.CLAUDE,
                    onBack = {},
                )
            }
        }
    }

    /** Antigravity Orchestrator：胶囊显示友好名，菜单里多个预设收进 Orchestrator 二级菜单。 */
    @Test
    fun agyOrchestratorMenu() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.conversations.current.core {
            it.copy(
                harness = Harnesses.AGY,
                model = "gemini-pro-orchestrator-neon",
                composerModel =
                    ComposerModelMenu(
                        available = true,
                        canOpen = true,
                        harness = true,
                        chosen = "gemini-pro-orchestrator-neon",
                        chosenName = "Orchestrator (Neon)",
                        inUse = "Orchestrator (Neon)",
                        orchestrators =
                            listOf(
                                ComposerModelChoice("gemini-pro-orchestrator-neon", "Neon"),
                                ComposerModelChoice("gemini-pro-orchestrator", "Carbon"),
                                ComposerModelChoice("gemini-pro-orchestrator-argon", "Argon"),
                            ),
                        latest =
                            listOf(
                                ComposerModelChoice("gemini-4-neon", "Gemini 4 Neon"),
                                ComposerModelChoice("gemini-4-carbon", "Gemini 4 Carbon"),
                            ),
                    ),
                effortLevels = emptyList(),
            )
        }
        shoot(
            "model-menu-agy-orchestrator",
            prepare = {
                tap("Antigravity · Orchestrator (Neon)")
                tap(Strings.settingsModelOrchestrator())
            },
        ) {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    /** Antigravity 高级设置：结构化「双模型编排（Orchestrator）」分组。 */
    @Test
    fun agyOrchestratorSettings() {
        val models =
            listOf(
                HubOrchestratorModel(
                    value = "gemini-4-neon",
                    label = "Gemini 4 Neon",
                    id = "gemini-4-neon",
                    effortLevels = listOf("low", "medium", "high", "xhigh"),
                ),
                HubOrchestratorModel(
                    value = "gemini-4-carbon",
                    label = "Gemini 4 Carbon",
                    id = "gemini-4-carbon",
                    effortLevels = listOf("low", "medium", "high"),
                ),
            )
        val draft =
            com.dzshzx.zeta.ui.setup.AgySettingsDraft(
                plannerModel = "gemini-4-neon",
                plannerEffort = "medium",
                executorModel = "gemini-4-carbon",
                executorEffort = "low",
            )
        shoot("agy-orchestrator-settings") {
            MiuixPage(title = Strings.setupAgySettingsTitle(), onBack = {}) {
                item(key = "orchestrator") {
                    AgyOrchestratorGroup(
                        draft = draft,
                        models = models,
                        working = false,
                        onDraft = {},
                    )
                }
            }
        }
    }
}

/** 环境就绪的 runtime：本机的模型清单和当前对话的模型菜单照中枢下发的样子摆好。 */
internal fun modelMenuRuntime(app: Application): ZetaRuntime {
    val runtime = Fixtures.readyRuntime(app)
    runtime.deviceSettings.updateModelChoices(Backends.LOCAL, ReportedModelChoices)
    runtime.conversations.current.core { it.copy(composerModel = ReportedComposerModelMenu) }
    return runtime
}
