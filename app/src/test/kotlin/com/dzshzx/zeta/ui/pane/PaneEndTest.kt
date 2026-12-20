package com.dzshzx.zeta.ui.pane

import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.SessionRef
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test

class PaneEndTest : ComposeUiTest() {
    private fun session(id: String, title: String) =
        SessionSummary(
            id,
            "/home/dzshzx/.codex/sessions/2026/12/05/$id.jsonl",
            Fixtures.workstation.defaultCwd,
            title,
            "",
            0,
            backend = Fixtures.workstation.id,
        )

    private val sessions =
        listOf(
            session("s-a", "pane end alpha"),
            session("s-b", "pane end bravo"),
            session("s-c", "pane end charlie"),
        )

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
                val confirmed = params.bool("confirmed") == true
                if (!confirmed && list.any { it.id in activeIds }) {
                    val title = if (list.size == 1) "结束这个对话？" else "结束 ${list.size} 个对话？"
                    buildJsonObject {
                        put("ok", false)
                        put(
                            "confirm",
                            buildJsonObject {
                                put("title", title)
                                put("summary", "该对话仍在进行，结束将一并停止。")
                                put("button", "结束")
                            },
                        )
                    }
                } else {
                    ended += list
                    InMemoryHubTransport.OK_REPLY
                }
            }
        runtime = Fixtures.readyRuntime(app, transport = transport)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme { TestSessionPane(sessions) }
            }
        }
    }

    private fun longPress(title: String) {
        compose.onNodeWithText(title).performTouchInput { longClick() }
        compose.waitForIdle()
    }

    private fun refs(vararg ids: String) = ids.map { SessionRef(Fixtures.workstation.id, it) }

    @Test
    fun endIdleEndsDirectlyWithoutDialog() {
        show()
        longPress("pane end alpha")
        compose.tap(Strings.sidebarEnd())
        runtime.bridge.flush()
        compose.waitForIdle()
        assertEquals(0, placed("结束这个对话？"))
        compose.runOnIdle { assertEquals(listOf(refs("s-a")), ended) }
    }

    @Test
    fun endBusyAsksAndCancelLeavesItRunning() {
        show(activeIds = setOf("s-a"))
        longPress("pane end alpha")
        compose.tap(Strings.sidebarEnd())
        runtime.bridge.flush()
        compose.waitForIdle()
        assertEquals(1, placed("结束这个对话？"))
        compose.tap(Strings.commonCancel())
        assertEquals(0, placed("结束这个对话？"))
        runtime.bridge.flush()
        compose.runOnIdle { assertEquals("取消了还是结束了", emptyList<List<SessionRef>>(), ended) }

        longPress("pane end alpha")
        compose.tap(Strings.sidebarEnd())
        runtime.bridge.flush()
        compose.waitForIdle()
        assertEquals(1, placed("结束这个对话？"))
        compose.tap("结束")
        runtime.bridge.flush()
        compose.waitForIdle()
        assertEquals(0, placed("结束这个对话？"))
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
        runtime.bridge.flush()
        compose.waitForIdle()
        assertEquals(0, placed("结束 2 个对话？"))
        compose.runOnIdle { assertEquals(listOf(refs("s-b", "s-c")), ended) }
    }

    @Test
    fun endSelectedWithBusyAsksOnceForAll() {
        show(activeIds = setOf("s-b"))
        longPress("pane end bravo")
        compose.tap(Strings.sidebarSelect())
        compose.onNodeWithText("pane end charlie").performClick()
        compose.waitForIdle()
        compose.tap(Strings.sidebarEnd())
        runtime.bridge.flush()
        compose.waitForIdle()
        val title = "结束 2 个对话？"
        assertEquals(1, placed(title))
        compose.runOnIdle { assertEquals("还没确认就结束了", emptyList<List<SessionRef>>(), ended) }

        compose.tapNode(
            compose.onAllNodes(hasText("结束") and hasClickAction() and IsPlaced).onLast(),
        )
        runtime.bridge.flush()
        compose.waitForIdle()
        assertEquals(0, placed(title))
        compose.runOnIdle { assertEquals(listOf(refs("s-b", "s-c")), ended) }
    }
}
