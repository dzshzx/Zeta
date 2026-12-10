package com.dzshzx.zeta.ui.pane

import android.os.Looper
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.SessionMoveParamsWire
import com.dzshzx.zeta.core.hub.wire.SessionWire
import com.dzshzx.zeta.core.hub.wire.SideWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.PaneShot
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Test
import org.robolectric.Shadows.shadowOf

/** 侧栏读屏无障碍调序操作测试：常态主列表下各行通过自定义动作支持上移/下移，且保留已结束状态说明。 */
class SessionReorderA11yTest : ComposeUiTest() {
    @Test
    fun customActionsMoveSessionsAndPreserveEndedState() {
        val sessions =
            listOf(
                SessionSummary("a", "/p/a.jsonl", "/w", "第一条活跃", "", 3, live = true),
                SessionSummary("b", "/p/b.jsonl", "/w", "第二条活跃", "", 2, live = true),
                SessionSummary("c", "/p/c.jsonl", "/w", "第三条已结束", "", 1, live = false),
            )
        val moves = mutableListOf<SessionMoveParamsWire>()
        val transport =
            InMemoryHubTransport()
                .setSnapshot(
                    StateWire(
                        seq = 1L,
                        sessions =
                            sessions.map {
                                SessionWire(
                                    backend = it.backend,
                                    id = it.id,
                                    harness = it.harness,
                                    title = it.title,
                                    place = it.cwd,
                                    updated = it.updated,
                                    ended = !it.live,
                                    file = it.file,
                                    cwd = it.cwd,
                                )
                            },
                        side = SideWire(),
                    ),
                )
                .onCall("move") { params ->
                    moves += HubWireJson.decode(SessionMoveParamsWire.serializer(), params, "move")
                    InMemoryHubTransport.OK_REPLY
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.sessionList.listed(sessions)
        runtime.host.flushSync()
        shadowOf(Looper.getMainLooper()).idle()

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                ProvideAppModules(runtime) { PaneShot(runtime.sessionList.sessions) }
            }
        }
        settle()

        val firstNode = compose.onNodeWithText("第一条活跃").fetchSemanticsNode()
        assertEquals(
            listOf(Strings.sidebarMoveDown()),
            firstNode.config.getOrNull(SemanticsActions.CustomActions)?.map { it.label },
        )

        val endedNode = compose.onNodeWithText("第三条已结束").fetchSemanticsNode()
        assertEquals(
            Strings.sidebarEnded(),
            endedNode.config.getOrNull(SemanticsProperties.StateDescription),
        )
        val actions = endedNode.config.getOrNull(SemanticsActions.CustomActions).orEmpty()
        assertEquals(listOf(Strings.sidebarMoveUp()), actions.map { it.label })

        val moveUpAction = actions.firstOrNull { it.label == Strings.sidebarMoveUp() }
        assertNotNull(moveUpAction)
        compose.runOnIdle { moveUpAction!!.action() }
        settle()
        runtime.host.flushSync()
        shadowOf(Looper.getMainLooper()).idle()

        assertEquals(
            listOf("a", "c", "b"),
            runtime.sessionList.sessions.map { it.id },
        )
        assertEquals(1, moves.size)
        assertEquals("c", moves.single().id)
        assertEquals("b", moves.single().target?.id)
        assertEquals(false, moves.single().targetPinned)
        assertEquals(false, moves.single().below)
    }
}
