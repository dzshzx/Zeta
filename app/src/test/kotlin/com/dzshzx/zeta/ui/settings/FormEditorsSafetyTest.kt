package com.dzshzx.zeta.ui.settings

import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.AccountService
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.hub.HubDeviceCoreSettings
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.testDeviceHarness
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class FormEditorsSafetyTest : ComposeUiTest() {
    @Test
    fun scheduleEditorKeepsInputAndConfirmsUnsavedExit() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.schedules.update(app) { emptyList() }
        val restoration = StateRestorationTester(compose)
        restoration.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ScheduleScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                        onOpenConversation = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        compose.onNodeWithContentDescription(Strings.settingsScheduleNew()).performClick()
        compose.waitForIdle()
        compose.onAllNodesWithContentDescription(Strings.commonBack()).onLast().performClick()
        compose.waitForIdle()
        assertTrue(
            compose
                .onAllNodesWithText(Strings.setupHarnessDiscardTitle())
                .fetchSemanticsNodes()
                .isEmpty(),
        )

        compose.onNodeWithContentDescription(Strings.settingsScheduleNew()).performClick()
        compose.waitForIdle()
        compose.onAllNodes(hasSetTextAction())[0].performTextInput("早间检查")
        compose.waitForIdle()
        compose.onNodeWithText(Strings.schedulePromptMissing()).assertExists()

        restoration.emulateSavedInstanceStateRestore()
        compose.waitForIdle()
        compose.onNodeWithText("早间检查").assertExists()

        compose.onAllNodesWithContentDescription(Strings.commonBack()).onLast().performClick()
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("早间检查").assertExists()

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
        compose.onNodeWithText(Strings.setupHarnessDiscard()).performClick()
        compose.waitForIdle()
        awaitNodes(hasText(Strings.settingsScheduleEmpty()))
    }

    @Test
    fun notifyRuleEditorKeepsInputAndConfirmsUnsavedExit() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.notifyRules.update(app) { emptyList() }
        val restoration = StateRestorationTester(compose)
        restoration.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    NotifyTriggerScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                        onOpenConversation = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        compose.onNodeWithContentDescription(Strings.notifyNewRule()).performClick()
        compose.waitForIdle()
        compose.onAllNodes(hasSetTextAction())[0].performTextInput("快递提醒")
        compose.waitForIdle()
        compose.onNodeWithText(Strings.notifyProblemApp()).assertExists()

        restoration.emulateSavedInstanceStateRestore()
        compose.waitForIdle()
        compose.onNodeWithText("快递提醒").assertExists()

        compose.onAllNodesWithContentDescription(Strings.commonBack()).onLast().performClick()
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("快递提醒").assertExists()

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
        compose.onNodeWithText(Strings.setupHarnessDiscard()).performClick()
        compose.waitForIdle()
        awaitNodes(hasText(Strings.notifyNoRules()))
    }

    @Test
    fun relayEditorKeepsInputAndConfirmsUnsavedExit() {
        testDeviceHarness(app).use { harness ->
            val service =
                AccountService(
                    bridgeProvider = { harness.bridge },
                    deviceSettings = harness.deviceSettings,
                    backend = Fixtures.workstation.id,
                    harness = Harnesses.DEFAULT,
                )
            var backed = false
            val restoration = StateRestorationTester(compose)
            restoration.setContent {
                ZetaTheme {
                    RelayScreen(service = service, original = null, onBack = { backed = true })
                }
            }
            compose.waitForIdle()

            compose.onAllNodes(hasSetTextAction())[0].performTextInput("my-relay")
            compose.waitForIdle()
            restoration.emulateSavedInstanceStateRestore()
            compose.waitForIdle()
            compose.onNodeWithText("my-relay").assertExists()

            compose.onNodeWithContentDescription(Strings.commonBack()).performClick()
            awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
            assertFalse(backed)
            compose.onNodeWithText(Strings.commonCancel()).performClick()
            compose.waitForIdle()
            assertFalse(backed)

            compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
            awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
            compose.onNodeWithText(Strings.setupHarnessDiscard()).performClick()
            compose.waitForIdle()
            assertTrue(backed)
        }
    }

    @Test
    fun fastGuiEditorKeepsInputAndConfirmsUnsavedExit() {
        val runtime = Fixtures.readyRuntime(app)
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
                                fastguiEnabled = false,
                                fastguiMaxTurns = 0,
                            ),
                    ),
            ),
        )
        var backed = false
        val restoration = StateRestorationTester(compose)
        restoration.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    FastGuiEndpointEditorScreen(
                        backend = Fixtures.workstation.id,
                        original = null,
                        isActive = false,
                        onBack = { backed = true },
                    )
                }
            }
        }
        compose.waitForIdle()

        compose.onAllNodes(hasSetTextAction())[0].performTextInput("Primary Vision")
        compose.waitForIdle()
        restoration.emulateSavedInstanceStateRestore()
        compose.waitForIdle()
        compose.onNodeWithText("Primary Vision").assertExists()

        compose.onNodeWithContentDescription(Strings.commonBack()).performClick()
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
        assertFalse(backed)
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        compose.waitForIdle()
        assertFalse(backed)

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
        compose.onNodeWithText(Strings.setupHarnessDiscard()).performClick()
        compose.waitForIdle()
        assertTrue(backed)
    }

    @Test
    fun fastGuiMainScreenKeepsMaxTurnsInputAndConfirmsUnsavedExit() {
        val runtime = Fixtures.readyRuntime(app)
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
                                fastguiEnabled = false,
                                fastguiMaxTurns = 0,
                            ),
                    ),
            ),
        )
        var backed = false
        val restoration = StateRestorationTester(compose)
        restoration.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    FastGUIScreen(
                        backend = Fixtures.workstation.id,
                        onBack = { backed = true },
                    )
                }
            }
        }
        compose.waitForIdle()

        compose.onAllNodes(hasSetTextAction())[0].performTextInput("75")
        compose.waitForIdle()
        restoration.emulateSavedInstanceStateRestore()
        compose.waitForIdle()
        compose.onNodeWithText("75").assertExists()

        compose.onNodeWithContentDescription(Strings.commonBack()).performClick()
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
        assertFalse(backed)
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        compose.waitForIdle()
        assertFalse(backed)

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
        compose.onNodeWithText(Strings.setupHarnessDiscard()).performClick()
        compose.waitForIdle()
        assertTrue(backed)
    }
}
