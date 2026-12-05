package com.dzshzx.zeta.ui.setup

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
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertTrue
import org.junit.Test

/** 验证 Subagent 编辑页的快关快开重置、校验报错、未保存离开确认与转屏状态恢复。 */
class ClaudeAgentsScreenTest : ShotTest() {
    private fun setUpEmptyAgents(): com.dzshzx.zeta.core.ConversationHub {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        core.respond = { call ->
            when (call.method) {
                "config.agents.list" -> "[]"
                else -> core.defaultReply(call)
            }
        }
        return hub
    }

    @Test
    fun quickReopenNewAgentEditorResetsFormState() {
        val hub = setUpEmptyAgents()
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ClaudeAgentsScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
            }
        }
        awaitNodes(hasText(Strings.setupAgentsNone()))

        // 打开新建页并输入名称
        compose.onNodeWithContentDescription(Strings.setupAgentsNew()).performClick()
        settle(400)
        compose.onAllNodes(hasSetTextAction())[0].performTextInput("stale-agent")
        settle(100)
        assertTrue(
            compose.onAllNodesWithText("stale-agent").fetchSemanticsNodes().isNotEmpty(),
        )

        // 有未保存改动：按系统返回弹出确认框，点放弃触发关闭，并在退场动画尚未完成时立刻再次点「+」新建
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        settle(400)
        compose.onNodeWithText(Strings.setupClaudeDiscard()).performClick()
        compose.mainClock.advanceTimeBy(40)
        compose.onNodeWithContentDescription(Strings.setupAgentsNew()).performClick()
        settle(400)

        assertTrue(
            "快关快开新建 Subagent 不应残留上次输入的名称",
            compose.onAllNodesWithText("stale-agent").fetchSemanticsNodes().isEmpty(),
        )
    }

    @Test
    fun dirtyEditorAsksBeforeLeavingAndShowsValidationNotice() {
        val hub = setUpEmptyAgents()
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ClaudeAgentsScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
            }
        }
        awaitNodes(hasText(Strings.setupAgentsNone()))

        compose.onNodeWithContentDescription(Strings.setupAgentsNew()).performClick()
        compose.waitForIdle()

        // 输入不合法名称，应显示校验报错
        compose.onAllNodes(hasSetTextAction())[0].performTextInput("Invalid Name")
        compose.waitForIdle()
        repeat(4) { compose.onRoot().performTouchInput { swipeUp() } }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.setupAgentsNameInvalid()).assertExists()

        // 点顶栏返回弹出放弃确认框，取消后留在编辑页
        compose.onAllNodesWithContentDescription(Strings.commonBack()).onLast().performClick()
        awaitNodes(hasText(Strings.setupClaudeDiscardTitle()))
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.setupAgentsNameInvalid()).assertExists()

        // 按系统返回弹出确认框，确认放弃后回到列表页
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        awaitNodes(hasText(Strings.setupClaudeDiscardTitle()))
        compose.onNodeWithText(Strings.setupClaudeDiscard()).performClick()
        compose.waitForIdle()
        awaitNodes(hasText(Strings.setupAgentsNone()))
    }

    @Test
    fun editorKeepsTypedFieldsAcrossStateRestoration() {
        val hub = setUpEmptyAgents()
        val restoration = StateRestorationTester(compose)
        restoration.setContent {
            ZetaTheme(windowBackdrop = false) {
                ClaudeAgentsScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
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
}
