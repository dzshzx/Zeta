package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeUp
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.TestDeviceHarness
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.hub.HubModelChoice
import com.dzshzx.zeta.core.hub.HubModelChoices
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.testDeviceHarness
import com.dzshzx.zeta.core.updateRemoteHosts
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSettings
import kotlinx.serialization.json.Json
import org.junit.After
import org.junit.Assert.assertTrue
import org.junit.Test

class HarnessAgentsScreenTest : ComposeUiTest() {
    private var harness: TestDeviceHarness? = null

    @After
    fun closeHarness() {
        harness?.close()
        harness = null
    }

    private fun setUpEmptyAgents(): TestDeviceHarness {
        val transport =
            InMemoryHubTransport()
                .setSnapshot(
                    com.dzshzx.zeta.core.hub.wire.StateWire(
                        seq = 1L,
                        backend = Fixtures.workstation.id,
                        devices =
                            listOf(
                                com.dzshzx.zeta.core.hub.wire.DeviceWire(
                                    id = Fixtures.workstation.id,
                                    customName = Fixtures.workstation.name,
                                    target = Fixtures.workstation.target,
                                    home = Fixtures.workstation.home,
                                    defaultCwd = Fixtures.workstation.defaultCwd,
                                ),
                            ),
                    ),
                )
                .onCore("config.agents.list") { Json.parseToJsonElement("[]") }
        return testDeviceHarness(app, transport = transport).also {
            it.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
            harness = it
        }
    }

    @Test
    fun quickReopenNewAgentEditorResetsFormState() {
        val current = setUpEmptyAgents()
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(
                LocalSettings provides current.settings,
                LocalDeviceSettings provides current.deviceSettings,
                LocalHubBridge provides current.bridge,
            ) {
                ZetaTheme {
                    HarnessAgentsScreen(backend = Fixtures.workstation.id, onBack = {})
                }
            }
        }
        awaitNodes(hasText(Strings.setupAgentsNone()))
        // 空态文字和顶栏按钮不一定在同一帧出现
        awaitNodes(hasContentDescription(Strings.setupAgentsNew()))

        compose.onNodeWithContentDescription(Strings.setupAgentsNew()).performClick()
        advanceUi(400)
        compose.onAllNodes(hasSetTextAction())[0].performTextInput("stale-agent")
        advanceUi(100)
        assertTrue(
            compose.onAllNodesWithText("stale-agent").fetchSemanticsNodes().isNotEmpty(),
        )

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi(400)
        compose.onNodeWithText(Strings.setupHarnessDiscard()).performClick()
        compose.mainClock.advanceTimeBy(40)
        compose.onNodeWithContentDescription(Strings.setupAgentsNew()).performClick()
        advanceUi(400)

        assertTrue(
            "快关快开新建 Subagent 不应残留上次输入的名称",
            compose.onAllNodesWithText("stale-agent").fetchSemanticsNodes().isEmpty(),
        )
    }

    @Test
    fun dirtyEditorAsksBeforeLeavingAndShowsValidationNotice() {
        val current = setUpEmptyAgents()
        compose.setContent {
            CompositionLocalProvider(
                LocalSettings provides current.settings,
                LocalDeviceSettings provides current.deviceSettings,
                LocalHubBridge provides current.bridge,
            ) {
                ZetaTheme {
                    HarnessAgentsScreen(backend = Fixtures.workstation.id, onBack = {})
                }
            }
        }
        awaitNodes(hasText(Strings.setupAgentsNone()))

        compose.onNodeWithContentDescription(Strings.setupAgentsNew()).performClick()
        compose.waitForIdle()

        compose.onAllNodes(hasSetTextAction())[0].performTextInput("Invalid Name")
        compose.waitForIdle()
        repeat(4) { compose.onRoot().performTouchInput { swipeUp() } }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.setupAgentsNameInvalid()).assertExists()

        compose.onAllNodesWithContentDescription(Strings.commonBack()).onLast().performClick()
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.setupAgentsNameInvalid()).assertExists()

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
        compose.onNodeWithText(Strings.setupHarnessDiscard()).performClick()
        compose.waitForIdle()
        awaitNodes(hasText(Strings.setupAgentsNone()))
    }

    @Test
    fun editorKeepsTypedFieldsAcrossStateRestoration() {
        val current = setUpEmptyAgents()
        val restoration = StateRestorationTester(compose)
        restoration.setContent {
            CompositionLocalProvider(
                LocalSettings provides current.settings,
                LocalDeviceSettings provides current.deviceSettings,
                LocalHubBridge provides current.bridge,
            ) {
                ZetaTheme {
                    HarnessAgentsScreen(backend = Fixtures.workstation.id, onBack = {})
                }
            }
        }
        awaitNodes(hasText(Strings.setupAgentsNone()))

        compose.onNodeWithContentDescription(Strings.setupAgentsNew()).performClick()
        compose.waitForIdle()
        compose.onAllNodes(hasSetTextAction())[0].performTextInput("code-audit")
        compose.waitForIdle()

        restoration.emulateSavedInstanceStateRestore()
        compose.waitForIdle()
        compose.onNodeWithText("code-audit").assertExists()
    }

    @Test
    fun effortOptionsRespectHarnessCapsAndKeepUnknownLocalized() {
        val agentsJson =
            Json.parseToJsonElement(
                """[{"file":"a.md","name":"a","description":"审查代码","model":"sonnet","effort":"ultra","prompt":"hi"}]""",
            )
        val transport = InMemoryHubTransport().onCore("config.agents.list") { agentsJson }
        val current = testDeviceHarness(app, transport = transport).also { harness = it }

        compose.setContent {
            CompositionLocalProvider(
                LocalSettings provides current.settings,
                LocalDeviceSettings provides current.deviceSettings,
                LocalHubBridge provides current.bridge,
            ) {
                ZetaTheme {
                    HarnessAgentsScreen(
                        backend = Fixtures.workstation.id,
                        harness = Harnesses.CODEX,
                        onBack = {},
                    )
                }
            }
        }
        awaitNodes(hasText("a"))
        compose.onNodeWithText("a").performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.setupHarnessEdit()).performClick()
        compose.waitForIdle()

        compose.onNodeWithText(effortLabel("ultra")!!).assertExists()
    }

    @Test
    fun codexAgentEditorFollowsDeviceModelsWithoutResettingDraft() {
        val current = setUpEmptyAgents()
        compose.setContent {
            CompositionLocalProvider(
                LocalSettings provides current.settings,
                LocalDeviceSettings provides current.deviceSettings,
                LocalHubBridge provides current.bridge,
            ) {
                ZetaTheme {
                    HarnessAgentsScreen(
                        Fixtures.workstation.id,
                        onBack = {},
                        harness = Harnesses.CODEX,
                    )
                }
            }
        }
        awaitNodes(hasText(Strings.setupAgentsNone()))
        compose.onNodeWithContentDescription(Strings.setupAgentsNew()).performClick()
        compose.onAllNodes(hasSetTextAction())[0].performTextInput("reviewer")
        fun report(vararg models: HubModelChoice) {
            compose.runOnIdle {
                current.deviceSettings.updateModelChoices(
                    Fixtures.workstation.id,
                    HubModelChoices(
                        HubModelChoices.SOURCE_HARNESS,
                        models.toList(),
                        agentModels = models.toList(),
                    ),
                    Harnesses.CODEX,
                )
            }
        }
        report(
            HubModelChoice("gpt-6.3-astra", "GPT-6.3-Astra"),
            HubModelChoice(
                "gpt-6.2-sol",
                "GPT-6.2-Sol",
                older = true,
                effortLevels = listOf("high", "ultra"),
                defaultEffort = "high",
            ),
        )
        compose.onNodeWithText(Strings.setupAgentsModel()).scrollIntoView()
        compose.tap(Strings.setupAgentsModel())
        compose.onNodeWithText("GPT-6.3-Astra").assertExists()
        compose.onNodeWithText("GPT-5.4").assertDoesNotExist()
        compose.tap("GPT-6.2-Sol")
        compose.onNodeWithText("GPT-6.2-Sol").assertExists()
        compose.onNodeWithText(effortLabel("high")!!).assertExists()
        compose.onNodeWithText(Strings.setupAgentsAllTools()).assertDoesNotExist()
        compose.tap(Strings.setupAgentsEffort())
        compose.onNodeWithText(effortLabel("max")!!).assertDoesNotExist()
        compose.tap(effortLabel("ultra")!!)
        report(
            HubModelChoice("Custom", "First", effortLevels = listOf("low"), defaultEffort = "low"),
            HubModelChoice(
                "custom",
                "Second",
                effortLevels = listOf("low", "medium"),
                defaultEffort = "medium",
            ),
        )
        compose.onNodeWithText("gpt-6.2-sol").assertExists()
        compose.onNodeWithText(effortLabel("ultra")!!).assertExists()
        compose.tap(Strings.setupAgentsModel())
        compose.tap("Second")
        compose.onNodeWithText("Second").assertExists()
        compose.onNodeWithText(effortLabel("medium")!!).assertExists()
        compose.onNodeWithText("reviewer").assertExists()
    }

    @Test
    fun codexAgentWithoutModelUsesBaseEffortChoices() {
        val transport =
            InMemoryHubTransport().onCore("config.agents.list") { Json.parseToJsonElement("[]") }
        val current = testDeviceHarness(app, transport = transport).also { harness = it }

        compose.setContent {
            CompositionLocalProvider(
                LocalSettings provides current.settings,
                LocalDeviceSettings provides current.deviceSettings,
                LocalHubBridge provides current.bridge,
            ) {
                ZetaTheme {
                    HarnessAgentsScreen(
                        backend = Fixtures.workstation.id,
                        harness = Harnesses.CODEX,
                        onBack = {},
                    )
                }
            }
        }
        awaitNodes(hasText(Strings.setupAgentsNone()))
        compose.onNodeWithContentDescription(Strings.setupAgentsNew()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.setupAgentsEffort()).performClick()
        compose.waitForIdle()

        compose.onNodeWithText("ultra").assertDoesNotExist()
        compose.onAllNodes(hasText(effortLabel("none")!!)).assertCountEquals(0)
    }

    @Test
    fun codexNewAgentEditorShowsFiveEffortChoices() {
        val current = setUpEmptyAgents()
        compose.setContent {
            CompositionLocalProvider(
                LocalSettings provides current.settings,
                LocalDeviceSettings provides current.deviceSettings,
                LocalHubBridge provides current.bridge,
            ) {
                ZetaTheme {
                    HarnessAgentsScreen(
                        backend = Fixtures.workstation.id,
                        harness = Harnesses.CODEX,
                        onBack = {},
                    )
                }
            }
        }
        awaitNodes(hasText(Strings.setupAgentsNone()))

        compose.onNodeWithContentDescription(Strings.setupAgentsNew()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.setupAgentsEffort()).assertExists()
        compose.onNodeWithText(Strings.setupAgentsEffort()).scrollIntoView()
        compose.tap(Strings.setupAgentsEffort())

        assertTrue(
            compose
                .onAllNodes(hasText(Strings.setupAgentsEffortFollow()) and IsPlaced)
                .fetchSemanticsNodes()
                .isNotEmpty(),
        )
        for (level in listOf("low", "medium", "high", "xhigh", "max")) {
            compose.onNode(hasText(effortLabel(level)!!) and IsPlaced).assertExists()
        }
        compose.onAllNodes(hasText(effortLabel("ultra")!!) and IsPlaced).assertCountEquals(0)
    }
}
