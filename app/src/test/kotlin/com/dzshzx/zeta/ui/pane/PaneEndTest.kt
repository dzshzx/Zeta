package com.dzshzx.zeta.ui.pane

import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.conv.SessionActivity
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.SessionRef
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.PaneShot
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Test

/** 侧栏里结束对话：空闲会话直接结束，正在进行或外部占用的先弹确认框（取消不动，确认才结束）；多选同理，全空闲直接结束，含进行中弹一次确认框。 结束请求经侧栏桥接交给中枢（end）。 */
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
    private lateinit var runtime: ZetaRuntime

    private fun show(activeIds: Set<String> = emptySet()) {
        val transport =
            InMemoryHubTransport().onCall("end") { params ->
                val list =
                    params["sessions"]?.jsonArray.orEmpty().map {
                        val obj = it.jsonObject
                        SessionRef(obj.str("backend").orEmpty(), obj.str("id").orEmpty())
                    }
                ended += list
                InMemoryHubTransport.OK_REPLY
            }
        runtime = Fixtures.readyRuntime(app, transport = transport)
        if (activeIds.isNotEmpty()) {
            runtime.sessionList.activityReceived(
                Backends.LOCAL,
                activeIds.associateWith { SessionActivity(SessionStatus.Activity.Answering) },
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) { PaneShot(sessions) }
            }
        }
    }

    private fun longPress(title: String) {
        compose.onNodeWithText(title).performTouchInput { longClick() }
        compose.waitForIdle()
    }

    private fun refs(vararg ids: String) = ids.map { SessionRef(Backends.LOCAL, it) }

    @Test
    fun endIdleEndsDirectlyWithoutDialog() {
        show()
        longPress("pane end alpha")
        compose.tap(Strings.sidebarEnd())
        assertEquals(0, placed(Strings.chatEndTitle()))
        runtime.bridge.flush()
        compose.runOnIdle { assertEquals(listOf(refs("s-a")), ended) }
    }

    @Test
    fun endBusyAsksAndCancelLeavesItRunning() {
        show(activeIds = setOf("s-a"))
        longPress("pane end alpha")
        compose.tap(Strings.sidebarEnd())
        assertEquals(1, placed(Strings.chatEndTitle()))
        compose.tap(Strings.commonCancel())
        assertEquals(0, placed(Strings.chatEndTitle()))
        runtime.bridge.flush()
        compose.runOnIdle { assertEquals("取消了还是结束了", emptyList<List<SessionRef>>(), ended) }

        longPress("pane end alpha")
        compose.tap(Strings.sidebarEnd())
        assertEquals(1, placed(Strings.chatEndTitle()))
        compose.tap(Strings.chatEnd())
        assertEquals(0, placed(Strings.chatEndTitle()))
        runtime.bridge.flush()
        compose.runOnIdle { assertEquals(listOf(refs("s-a")), ended) }
    }

    @Test
    fun endSelectedIdleEndsDirectly() {
        show()
        longPress("pane end bravo")
        compose.tap(Strings.sidebarSelect())
        compose.onNodeWithText("pane end charlie").performClick()
        compose.waitForIdle()
        compose.tap(Strings.sidebarEnd())
        assertEquals(0, placed(Strings.sidebarEndMany(2)))
        runtime.bridge.flush()
        compose.runOnIdle { assertEquals(listOf(refs("s-b", "s-c")), ended) }
    }

    @Test
    fun endSelectedWithBusyAsksOnceForAll() {
        show(activeIds = setOf("s-b"))
        longPress("pane end bravo")
        compose.tap(Strings.sidebarSelect())
        compose.onNodeWithText("pane end charlie").performClick()
        compose.waitForIdle()
        // 底部的「结束」
        compose.tap(Strings.sidebarEnd())
        val title = Strings.sidebarEndMany(2)
        assertEquals(1, placed(title))
        runtime.bridge.flush()
        compose.runOnIdle { assertEquals("还没确认就结束了", emptyList<List<SessionRef>>(), ended) }

        // 确认框里的「结束」（对话框画在底部按钮后面）
        compose.tapNode(
            compose
                .onAllNodes(hasText(Strings.chatEnd()) and hasClickAction() and IsPlaced)
                .onLast(),
        )
        assertEquals(0, placed(title))
        runtime.bridge.flush()
        compose.runOnIdle { assertEquals(listOf(refs("s-b", "s-c")), ended) }
    }
}
