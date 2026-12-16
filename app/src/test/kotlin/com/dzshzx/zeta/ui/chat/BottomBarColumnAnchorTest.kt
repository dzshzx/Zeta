package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.CrewSamples
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class BottomBarColumnAnchorTest : ComposeUiTest() {
    @Test
    fun transientLaneExcludedFromBackToBottomAnchorWhileCrewDockIncluded() {
        val todos =
            TodoList(
                listOf(
                    TodoEntry("0", "第一阶段", "正在执行第一阶段", TodoStatus.InProgress),
                    TodoEntry("1", "第二阶段", "第二阶段", TodoStatus.Pending),
                ),
            )
        val runtime = Fixtures.readyRuntime(app)
        val conv = runtime.conversations.current
        conv.core { it.copy(todos = todos, busy = true) }

        val backToBottom = BackToBottomOverlayState()
        lateinit var follow: FollowBottom

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    val listState = rememberLazyListState()
                    follow = rememberFollowBottom(listState, following = true)
                    val crew = crewDockContent(conv)
                    BottomBarColumn(
                        transientHeader = crew == null,
                        onHeights = { totalPx, anchorPx ->
                            backToBottom.bottomBarHeightPx = totalPx
                            backToBottom.anchorBottomBarHeightPx = anchorPx
                        },
                        header = {
                            ComposerStatusLane(
                                conversation = conv,
                                follow = follow,
                                flow = ChatFlowState(),
                                crew = crew,
                                modifier = Modifier.padding(bottom = 6.dp),
                            )
                        },
                        body = { Box(Modifier.fillMaxWidth().height(60.dp)) },
                    )
                }
            }
        }
        compose.waitForIdle()

        val stableAnchorPx = backToBottom.anchorBottomBarHeightPx
        assertTrue("总高应包含上方瞬态胶囊条", backToBottom.bottomBarHeightPx > stableAnchorPx)

        compose.runOnUiThread { follow.pause() }
        compose.waitForIdle()
        assertEquals("收起后总高应回落到输入区锚点高", stableAnchorPx, backToBottom.bottomBarHeightPx)
        assertEquals(
            "回到底部按钮锚点在瞬态胶囊收起前后保持恒定",
            stableAnchorPx,
            backToBottom.anchorBottomBarHeightPx,
        )

        compose.runOnUiThread { conv.core { it.copy(workflows = listOf(CrewSamples.run)) } }
        compose.waitForIdle()
        assertTrue("常驻 CrewDock 显示时总高应高于输入区", backToBottom.bottomBarHeightPx > stableAnchorPx)
        assertEquals(
            "常驻 CrewDock 显示时回底锚点应计入其高度，避免按钮重叠",
            backToBottom.bottomBarHeightPx,
            backToBottom.anchorBottomBarHeightPx,
        )
    }
}
