package com.dzshzx.zeta.ui.pane

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.onNodeWithTag
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Text

/** 会话调序行给读屏用户的上移/下移自定义操作。 */
class SessionReorderA11yTest : ShotTest() {
    private fun session(id: String) =
        SessionSummary(
            id = id,
            file = "/home/u/.claude/projects/-w/$id.jsonl",
            cwd = "/w",
            title = "会话-$id",
            preview = "",
            updated = 0L,
        )

    @Test
    fun reorderRowsExposeMoveUpAndMoveDownActions() {
        val group = listOf(session("a"), session("b"), session("c"))
        val commits = ArrayList<Pair<Int, Int>>()
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                val listState = rememberLazyListState()
                val state =
                    rememberSessionReorderState(listState) { _, from, to ->
                        commits += from to to
                    }
                Column {
                    for (item in group) {
                        ReorderableRowFrame(
                            state = state,
                            groupKey = "chats",
                            group = group,
                            sessionKey = item.pinKey,
                            canDrag = true,
                            selected = false,
                            modifier = Modifier.testTag("row-${item.id}"),
                        ) { _, _ ->
                            Text(item.title)
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        val firstActions = findCustomActions("row-a")
        assertEquals(listOf(Strings.sidebarMoveDown()), firstActions.map { it.label })

        val middleActions = findCustomActions("row-b")
        assertEquals(
            listOf(Strings.sidebarMoveUp(), Strings.sidebarMoveDown()),
            middleActions.map { it.label },
        )

        val lastActions = findCustomActions("row-c")
        assertEquals(listOf(Strings.sidebarMoveUp()), lastActions.map { it.label })

        assertTrue(middleActions[0].action())
        assertTrue(middleActions[1].action())
        assertEquals(listOf(1 to 0, 1 to 2), commits)
        val surface = compose.onNodeWithTag("row-a").fetchSemanticsNode().children.single()
        assertNull(surface.config.getOrNull(SemanticsActions.OnLongClick))
    }

    @Test
    fun nonDraggableRowOmitsReorderCustomActions() {
        val group = listOf(session("only"))
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                val listState = rememberLazyListState()
                val state = rememberSessionReorderState(listState) { _, _, _ -> }
                ReorderableRowFrame(
                    state = state,
                    groupKey = "chats",
                    group = group,
                    sessionKey = group[0].pinKey,
                    canDrag = false,
                    selected = false,
                    modifier = Modifier.testTag("row-only"),
                ) { _, _ ->
                    Text(group[0].title)
                }
            }
        }
        compose.waitForIdle()
        val node = compose.onNodeWithTag("row-only").fetchSemanticsNode()
        val surface = node.children.single()
        assertNull(surface.config.getOrNull(SemanticsActions.CustomActions))
    }

    private fun findCustomActions(tag: String) =
        compose
            .onNodeWithTag(tag)
            .fetchSemanticsNode()
            .children
            .single()
            .config
            .getOrNull(SemanticsActions.CustomActions)
            .also { assertNotNull(it) }!!
}
