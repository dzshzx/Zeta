package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertHasNoClickAction
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.updateRemoteHosts
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.setup.AgySidecarsScreen
import com.dzshzx.zeta.ui.setup.LinuxScreen
import kotlinx.serialization.json.Json
import org.junit.Test

class SettingsHierarchyTest : ComposeUiTest() {
    @Test
    fun harnessSettingsUsesFourGroupStructureAndShowsLocalCliUpdate() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.deviceSettings.updateModelChoices(
            Backends.LOCAL,
            Fixtures.modelChoices,
            Harnesses.CLAUDE,
        )
        runtime.deviceSettings.updateClaudeDefaults(
            Backends.LOCAL,
            ClaudeDefaults("opus", null, mapOf("claude-opus-5-5" to "high"), null),
            Harnesses.CLAUDE,
        )
        runtime.deviceSettings.updateModelChoices(
            Backends.LOCAL,
            Fixtures.modelChoices,
            Harnesses.CODEX,
        )
        runtime.deviceSettings.updateClaudeDefaults(
            Backends.LOCAL,
            ClaudeDefaults("gpt-5", null, emptyMap(), null),
            Harnesses.CODEX,
        )
        runtime.deviceSettings.updateModelChoices(
            Backends.LOCAL,
            Fixtures.modelChoices,
            Harnesses.AGY,
        )
        runtime.deviceSettings.updateClaudeDefaults(
            Backends.LOCAL,
            ClaudeDefaults("gemini-2.5-pro", null, emptyMap(), null),
            Harnesses.AGY,
        )

        var activeHarness by mutableStateOf(Harnesses.CLAUDE)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    HarnessSettingsScreen(
                        backend = Backends.LOCAL,
                        harness = activeHarness,
                        page = null,
                        onOpen = {},
                        onBack = {},
                    )
                }
            }
        }

        // Claude 本机页：第 1 组含账号与额度 + CLI 行（本机也可见），第 3 组为上下文与压缩，自动标题不在 Agent 页
        compose.onNodeWithText(Strings.settingsHostAccountAndCli()).assertExists()
        compose.onNodeWithText(Strings.settingsAccountsTitle()).assertExists()
        compose.onAllNodesWithText(Harnesses.cliName(Harnesses.CLAUDE)).assertCountEquals(2)
        compose.onNodeWithText(Strings.settingsHostDefaults()).assertExists()
        compose.scrollListTo(Strings.settingsHostContextAndCompaction()).assertExists()
        compose.scrollListTo(Strings.settingsDefaultsContextWindow()).assertExists()
        compose.scrollListTo(Strings.settingsCompactAuto()).assertExists()
        compose.scrollListTo(Strings.settingsCompactTiming()).assertExists()
        compose
            .scrollListTo(Strings.settingsHostClaudeConfig(Harnesses.title(Harnesses.CLAUDE)))
            .assertExists()
        compose.onAllNodesWithText(Strings.settingsCompactAutoTitle()).assertCountEquals(0)

        // Codex 页：第 3 组显示上下文窗口 + 自动压缩阈值与范围，不显示自动压缩上下文开关
        compose.runOnIdle { activeHarness = Harnesses.CODEX }
        compose.waitForIdle()
        compose.scrollListTo(Strings.settingsHostAccountAndCli()).assertExists()
        compose.scrollListTo(Strings.settingsHostContextAndCompaction()).assertExists()
        compose.scrollListTo(Strings.settingsDefaultsAutoCompactLimit()).assertExists()
        compose.scrollListTo(Strings.settingsDefaultsAutoCompactScope()).assertExists()
        compose.onAllNodesWithText(Strings.settingsCompactAuto()).assertCountEquals(0)

        // Antigravity 页：无第 3 组，第 4 组中 Sidecar 使用本地化标题
        compose.runOnIdle { activeHarness = Harnesses.AGY }
        compose.waitForIdle()
        compose.scrollListTo(Strings.settingsHostAccountAndCli()).assertExists()
        compose.onAllNodesWithText(Strings.settingsHostContextAndCompaction()).assertCountEquals(0)
        compose.scrollListTo(Strings.setupAgySidecarsTitle()).assertExists()
        compose.onAllNodesWithText("Sidecars").assertCountEquals(0)
    }

    @Test
    fun accountsScreenAndSidecarsUseUnifiedTitles() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
        var screen by mutableStateOf("accounts")
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    if (screen == "accounts") {
                        AccountsScreen(backend = Fixtures.workstation.id, onBack = {})
                    } else {
                        AgySidecarsScreen(
                            backend = Backends.LOCAL,
                            harness = Harnesses.AGY,
                            onBack = {},
                        )
                    }
                }
            }
        }
        compose.onNodeWithText(Strings.settingsAccountsTitle()).assertExists()
        compose.onAllNodesWithText(Fixtures.workstation.name, substring = true).assertCountEquals(0)

        compose.runOnIdle { screen = "sidecars" }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.setupAgySidecarsTitle()).assertCountEquals(2)
        compose.onAllNodesWithText("Sidecars").assertCountEquals(0)
    }

    @Test
    fun localHostScreenMergesDefaultHarnessMovesAutoTitleAndSupportsDefaultCwdPicker() {
        val transport =
            InMemoryHubTransport()
                .onCall("dirpicker.open") {
                    Json.parseToJsonElement(
                        """
                        {
                          "picker_id": "p1",
                          "state_seq": 1,
                          "path": "/workspace/claude",
                          "input": "/workspace/claude",
                          "parent": "/workspace",
                          "status": "ready",
                          "entries": [{"name": "repo", "target": "/workspace/claude/repo"}],
                          "can_confirm": true
                        }
                        """
                            .trimIndent(),
                    )
                }
                .onCall("dirpicker.go") {
                    Json.parseToJsonElement(
                        """
                        {
                          "picker_id": "p1",
                          "state_seq": 2,
                          "path": "/workspace/claude",
                          "input": "/workspace/claude",
                          "parent": "/workspace",
                          "status": "ready",
                          "entries": [{"name": "repo", "target": "/workspace/claude/repo"}],
                          "can_confirm": true
                        }
                        """
                            .trimIndent(),
                    )
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    HostSettingsScreen(
                        backend = Backends.LOCAL,
                        onBack = {},
                        onOpenLinux = {},
                        onShowChat = {},
                    )
                }
            }
        }

        // 命令行工具分组首行即默认工具，这台设备分组含自动生成对话标题，设备分组含默认工作目录
        compose.onNodeWithText(Strings.settingsHostHarnesses()).assertExists()
        compose.onNodeWithText(Strings.settingsHostDefaultHarness()).assertExists()
        compose.scrollListTo(Strings.settingsHostThisDevice()).assertExists()
        compose.scrollListTo(Strings.settingsCompactAutoTitle()).assertExists()
        compose.scrollListTo(Strings.settingsHostDevice()).assertExists()
        compose.scrollListTo(Strings.setupDefaultCwd()).assertHasClickAction().assertIsEnabled()

        // 点击默认工作目录打开可视化目录选择器（与远程一致）
        compose.onNodeWithText(Strings.setupDefaultCwd()).performClick()
        awaitNodes(
            hasText(
                Strings.dirPickerDefaultCwdSubtitle(
                    runtime.deviceSettings.backendName(Backends.LOCAL),
                ),
            ),
        )
        awaitNodes(hasText("repo"))
    }

    @Test
    fun localHostDefaultCwdIsDisabledWhenEnvNotReady() {
        val runtime = Fixtures.bareRuntime(app, SetupState.NoEnvironment)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    HostSettingsScreen(
                        backend = Backends.LOCAL,
                        onBack = {},
                        onOpenLinux = {},
                        onShowChat = {},
                    )
                }
            }
        }
        compose.scrollListTo(Strings.setupDefaultCwd()).assertHasNoClickAction()
        compose.onNodeWithText(Strings.setupDefaultCwd()).performClick()
        compose
            .onAllNodesWithText(
                Strings.dirPickerDefaultCwdSubtitle(
                    runtime.deviceSettings.backendName(Backends.LOCAL),
                ),
            )
            .assertCountEquals(0)
    }

    @Test
    fun linuxScreenOmitsCliGroupsAndDefaultCwd() {
        val runtime = Fixtures.readyRuntime(app)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    LinuxScreen(
                        onBack = {},
                        onOpenInstall = {},
                        onOpenSsh = {},
                        onOpenImage = {},
                    )
                }
            }
        }
        compose.onNodeWithText(Strings.setupEnvGroup()).assertExists()
        compose.onAllNodesWithText(Strings.setupDefaultCwd()).assertCountEquals(0)
        // 向下滚动确认页面底部不再出现 CLI 分组
        compose
            .onAllNodes(hasScrollToNodeAction())
            .onFirst()
            .performScrollToNode(
                hasText(Strings.setupSshTitle()),
            )
        compose.onAllNodesWithText(Strings.setupAccount()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.setupLogout()).assertCountEquals(0)
    }

    @Test
    fun assistantDiagnosticsRowsAreReadOnly() {
        val runtime = Fixtures.readyRuntime(app)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    com.dzshzx.zeta.ui.components.miuix.MiuixPage(
                        title = Strings.settingsAssistantTitle(),
                        onBack = {},
                    ) {
                        item(key = "diag") { AssistantDiagnosticsGroup(reloads = 0) }
                    }
                }
            }
        }
        compose.onNodeWithText(Strings.settingsAssistantDefault()).assertHasNoClickAction()
        compose.onNodeWithText(Strings.settingsAssistantRecognizer()).assertHasNoClickAction()
        compose.onNodeWithText(Strings.settingsAssistantPowerKey()).assertHasNoClickAction()
    }
}
