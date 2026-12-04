package com.dzshzx.zeta.ui.setup

import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertTrue
import org.junit.Test

/** 验证 Subagent 编辑页关闭动画途中重新打开新建页时，表单状态不会残留上一次输入。 */
class ClaudeAgentsScreenTest : ShotTest() {
    @Test
    fun quickReopenNewAgentEditorResetsFormState() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        core.respond = { call ->
            when (call.method) {
                "config.agents.list" -> "[]"
                else -> core.defaultReply(call)
            }
        }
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
        compose.waitForIdle()
        assertTrue(
            compose.onAllNodesWithText("stale-agent").fetchSemanticsNodes().isNotEmpty(),
        )

        // 触发关闭但在退场动画尚未完成时立刻再次点「+」新建
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.mainClock.advanceTimeBy(40)
        compose.onNodeWithContentDescription(Strings.setupAgentsNew()).performClick()
        settle(400)

        assertTrue(
            "快关快开新建 Subagent 不应残留上次输入的名称",
            compose.onAllNodesWithText("stale-agent").fetchSemanticsNodes().isEmpty(),
        )
    }
}
