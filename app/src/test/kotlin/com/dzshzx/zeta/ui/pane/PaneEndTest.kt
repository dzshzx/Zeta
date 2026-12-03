package com.dzshzx.zeta.ui.pane

import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.hub.FakeSessionBridge
import com.dzshzx.zeta.core.hub.SessionRef
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.PaneShot
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import java.util.concurrent.CopyOnWriteArrayList
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * 侧栏里结束对话一律先问：长按一行点「结束」弹确认框，取消什么都不动，确认才结束；长按「选择」多选两个，点底部的「结束」弹「结束 2 个对话？」，
 * 确认后两个一起结束。结束的请求经侧栏桥接交给中枢（sessions.end）。借截图测试的 Robolectric 环境，不出图。
 */
class PaneEndTest : ShotTest() {
    private fun session(id: String, title: String) =
        SessionSummary(
            id,
            "/home/dzshzx/.claude/projects/-w/$id.jsonl",
            Fixtures.env.defaultCwd,
            title,
            "",
            0,
        )

    private val sessions =
        listOf(
            session("s-a", "pane end alpha"),
            session("s-b", "pane end bravo"),
            session("s-c", "pane end charlie"),
        )

    /** 交给中枢的结束请求，一次一份。 */
    private val ended = CopyOnWriteArrayList<List<SessionRef>>()

    private fun show() {
        val hub = Fixtures.readyHub(app)
        hub.sessionList.attachHubBridge(
            object : FakeSessionBridge(hub.sessionList, { sessions }) {
                override fun end(sessions: List<SessionRef>) {
                    ended += sessions
                }
            },
        )
        compose.setContent { ZetaTheme(windowBackdrop = false) { PaneShot(sessions) } }
    }

    private fun longPress(title: String) {
        compose.onNodeWithText(title).performTouchInput { longClick() }
        compose.waitForIdle()
    }

    private fun count(text: String) =
        compose.onAllNodes(hasText(text) and IsPlaced).fetchSemanticsNodes().size

    private fun refs(vararg ids: String) = ids.map { SessionRef(Backends.LOCAL, it) }

    @Test
    fun endOneAsksAndCancelLeavesItRunning() {
        show()
        longPress("pane end alpha")
        compose.tap(Strings.sidebarEnd())
        assertEquals(1, count(Strings.chatEndTitle()))
        compose.tap(Strings.commonCancel())
        assertEquals(0, count(Strings.chatEndTitle()))
        compose.runOnIdle { assertEquals("取消了还是结束了", emptyList<List<SessionRef>>(), ended) }

        longPress("pane end alpha")
        compose.tap(Strings.sidebarEnd())
        assertEquals(1, count(Strings.chatEndTitle()))
        compose.tap(Strings.chatEnd())
        assertEquals(0, count(Strings.chatEndTitle()))
        compose.runOnIdle { assertEquals(listOf(refs("s-a")), ended) }
    }

    @Test
    fun endSelectedAsksOnceForAll() {
        show()
        longPress("pane end bravo")
        compose.tap(Strings.componentsMore())
        compose.tap(Strings.sidebarSelect())
        compose.onNodeWithText("pane end charlie").performClick()
        compose.waitForIdle()
        // 底部的「结束」
        compose.tap(Strings.sidebarEnd())
        val title = Strings.sidebarEndMany(2)
        assertEquals(1, count(title))
        compose.runOnIdle { assertEquals("还没确认就结束了", emptyList<List<SessionRef>>(), ended) }

        // 确认框里的「结束」（对话框画在底部按钮后面）
        compose.tapNode(
            compose
                .onAllNodes(hasText(Strings.chatEnd()) and hasClickAction() and IsPlaced)
                .onLast(),
        )
        assertEquals(0, count(title))
        compose.runOnIdle { assertEquals(listOf(refs("s-b", "s-c")), ended) }
    }
}
