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
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.testDeviceHarness
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 验证定时任务、通知触发、中转三个编辑页的转屏保输入、报错提示与未保存退出确认。 */
class FormEditorsSafetyTest : ComposeUiTest() {
    @Test
    fun scheduleEditorKeepsInputAndConfirmsUnsavedExit() {
        ScheduleStore.update(app) { emptyList() }
        val runtime = Fixtures.readyRuntime(app)
        val restoration = StateRestorationTester(compose)
        restoration.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ScheduleScreen(
                        backend = Backends.LOCAL,
                        onBack = {},
                        onOpenConversation = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        // 刚打开无改动时返回直接退出，不弹窗
        compose.onNodeWithContentDescription(Strings.settingsScheduleNew()).performClick()
        compose.waitForIdle()
        compose.onAllNodesWithContentDescription(Strings.commonBack()).onLast().performClick()
        compose.waitForIdle()
        assertTrue(
            compose
                .onAllNodesWithText(Strings.setupClaudeDiscardTitle())
                .fetchSemanticsNodes()
                .isEmpty(),
        )

        // 重新打开并只填名称：应显示缺少指令的校验报错，且转屏恢复后保留输入
        compose.onNodeWithContentDescription(Strings.settingsScheduleNew()).performClick()
        compose.waitForIdle()
        compose.onAllNodes(hasSetTextAction())[0].performTextInput("早间检查")
        compose.waitForIdle()
        compose.onNodeWithText(Strings.schedulePromptMissing()).assertExists()

        restoration.emulateSavedInstanceStateRestore()
        compose.waitForIdle()
        compose.onNodeWithText("早间检查").assertExists()

        // 顶栏返回弹出确认框，取消留在页面
        compose.onAllNodesWithContentDescription(Strings.commonBack()).onLast().performClick()
        awaitNodes(hasText(Strings.setupClaudeDiscardTitle()))
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("早间检查").assertExists()

        // 系统返回弹出确认框，确认放弃后回到列表
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        awaitNodes(hasText(Strings.setupClaudeDiscardTitle()))
        compose.onNodeWithText(Strings.setupClaudeDiscard()).performClick()
        compose.waitForIdle()
        awaitNodes(hasText(Strings.settingsScheduleEmpty()))
    }

    @Test
    fun notifyRuleEditorKeepsInputAndConfirmsUnsavedExit() {
        NotifyRuleStore.update(app) { emptyList() }
        val runtime = Fixtures.readyRuntime(app)
        val restoration = StateRestorationTester(compose)
        restoration.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    NotifyTriggerScreen(
                        backend = Backends.LOCAL,
                        onBack = {},
                        onOpenConversation = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        // 打开新建页并只填名称：应显示缺少应用的校验报错，且转屏恢复后保留输入
        compose.onNodeWithContentDescription(Strings.notifyNewRule()).performClick()
        compose.waitForIdle()
        compose.onAllNodes(hasSetTextAction())[0].performTextInput("快递提醒")
        compose.waitForIdle()
        compose.onNodeWithText(Strings.notifyProblemApp()).assertExists()

        restoration.emulateSavedInstanceStateRestore()
        compose.waitForIdle()
        compose.onNodeWithText("快递提醒").assertExists()

        // 顶栏返回弹出确认框，取消留在页面
        compose.onAllNodesWithContentDescription(Strings.commonBack()).onLast().performClick()
        awaitNodes(hasText(Strings.setupClaudeDiscardTitle()))
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("快递提醒").assertExists()

        // 系统返回弹出确认框，确认放弃后回到列表
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        awaitNodes(hasText(Strings.setupClaudeDiscardTitle()))
        compose.onNodeWithText(Strings.setupClaudeDiscard()).performClick()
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
                    backend = Backends.LOCAL,
                    harness = Harnesses.DEFAULT,
                )
            var backed = false
            val restoration = StateRestorationTester(compose)
            restoration.setContent {
                ZetaTheme(windowBackdrop = false) {
                    RelayScreen(service = service, original = null, onBack = { backed = true })
                }
            }
            compose.waitForIdle()

            // 输入名称后转屏恢复，输入仍保留
            compose.onAllNodes(hasSetTextAction())[0].performTextInput("my-relay")
            compose.waitForIdle()
            restoration.emulateSavedInstanceStateRestore()
            compose.waitForIdle()
            compose.onNodeWithText("my-relay").assertExists()

            // 顶栏返回弹出确认框，取消不离开
            compose.onNodeWithContentDescription(Strings.commonBack()).performClick()
            awaitNodes(hasText(Strings.setupClaudeDiscardTitle()))
            assertFalse(backed)
            compose.onNodeWithText(Strings.commonCancel()).performClick()
            compose.waitForIdle()
            assertFalse(backed)

            // 系统返回弹出确认框，确认放弃才触发离开
            compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
            awaitNodes(hasText(Strings.setupClaudeDiscardTitle()))
            compose.onNodeWithText(Strings.setupClaudeDiscard()).performClick()
            compose.waitForIdle()
            assertTrue(backed)
        }
    }
}
