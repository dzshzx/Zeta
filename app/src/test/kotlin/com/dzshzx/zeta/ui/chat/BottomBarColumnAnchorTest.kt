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
import com.dzshzx.zeta.ui.components.whileStarted
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class BottomBarColumnAnchorTest : ComposeUiTest(motionScale = 1f) {
    @Test
    fun transientLaneExcludedFromAnchorWhileCrewDockKeepsAnchorThroughExit() {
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

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    val listState = rememberLazyListState()
                    follow = rememberFollowBottom(listState, following = true)
                    val hasLiveCrew = whileStarted {
                        conv.workflows.any { it.running } || conv.swarmCrew?.live == true
                    }
                    BottomBarColumn(
                        keepHeaderInAnchor = hasLiveCrew,
                        resetStickyHeader = follow.following,
                        onHeights = { totalPx, anchorPx ->
                            backToBottom.bottomBarHeightPx = totalPx
                            backToBottom.anchorBottomBarHeightPx = anchorPx
                        },
                        header = {
                            ComposerStatusLane(
                                conversation = conv,
                                follow = follow,
                                flow = ChatFlowState(),
                                modifier = Modifier.padding(bottom = 6.dp),
                            )
                        },
                        body = { Box(Modifier.fillMaxWidth().height(60.dp)) },
                    )
                }
            }
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()

        val stableAnchorPx = backToBottom.anchorBottomBarHeightPx
        assertTrue("总高应包含上方瞬态胶囊条", backToBottom.bottomBarHeightPx > stableAnchorPx)

        // 上滑离底：瞬态胶囊收起，回底锚点始终保持恒定
        compose.runOnIdle { follow.pause() }
        compose.mainClock.advanceTimeByFrame()
        advanceUi(65L)
        assertEquals("瞬态胶囊退场中段回底锚点应恒定不变", stableAnchorPx, backToBottom.anchorBottomBarHeightPx)
        advanceUi(120L)
        assertEquals("收起后总高应回落到输入区锚点高", stableAnchorPx, backToBottom.bottomBarHeightPx)

        // 离底态下出现常驻 CrewDock：锚点应包含 CrewDock 高度
        compose.runOnIdle { conv.core { it.copy(workflows = listOf(CrewSamples.run)) } }
        compose.mainClock.advanceTimeByFrame()
        advanceUi(220L)
        val crewTotalPx = backToBottom.bottomBarHeightPx
        assertTrue("常驻 CrewDock 显示时总高应高于输入区", crewTotalPx > stableAnchorPx)
        assertEquals("常驻 CrewDock 显示时回底锚点应计入其高度", crewTotalPx, backToBottom.anchorBottomBarHeightPx)

        // 离底态下工作流结束：CrewDock 退场中段，锚点应随退场高度同步下降，不瞬间掉到底部叠压
        compose.runOnIdle { conv.core { it.copy(workflows = emptyList()) } }
        compose.mainClock.advanceTimeByFrame()
        advanceUi(65L)
        assertTrue(
            "CrewDock 退场中段总高应在输入区与满高之间，实测=${backToBottom.bottomBarHeightPx}",
            backToBottom.bottomBarHeightPx in (stableAnchorPx + 1) until crewTotalPx,
        )
        assertEquals(
            "CrewDock 退场中段回底锚点应同步跟随而非瞬间跌到底栏",
            backToBottom.bottomBarHeightPx,
            backToBottom.anchorBottomBarHeightPx,
        )

        // 退场完成后锚点归回输入区高度
        advanceUi(120L)
        assertEquals(stableAnchorPx, backToBottom.bottomBarHeightPx)
        assertEquals(stableAnchorPx, backToBottom.anchorBottomBarHeightPx)
    }
}
