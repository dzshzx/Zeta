package com.dzshzx.zeta.ui.tasks

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeUp
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 消息板新帖子在上、越往下越早；在顶上时新帖子直接看得到，翻到下面时新帖子不挪动正在看的位置。 */
class SwarmBoardFeedOrderTest : ComposeUiTest() {
    private fun post(seq: Int) =
        SwarmMessage(
            seq = seq,
            agent = "worker-1",
            text = "第 $seq 条消息",
            shortTime = "12:00",
            kind = "post",
        )

    private var board by
        mutableStateOf(
            SwarmPage(
                loaded = true,
                title = "测试协同",
                total = 27,
                omitted = 2,
                messages = (3..27).map(::post),
            ),
        )

    private fun arrive(seq: Int) {
        board = board.copy(total = board.total + 1, messages = board.messages + post(seq))
        compose.waitForIdle()
    }

    private fun show(onLoadEarlier: () -> Unit = {}) {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                SwarmBoardPage(
                    board = board,
                    onBack = {},
                    initialTab = SwarmTab.Feed,
                    onLoadEarlier = { done ->
                        onLoadEarlier()
                        done("连不上")
                    },
                )
            }
        }
        compose.waitForIdle()
    }

    @Test
    fun newestOnTopAndArrivalsShowWithoutScrolling() {
        show()
        val newest = compose.onNodeWithText("第 27 条消息").getBoundsInRoot().top
        val older = compose.onNodeWithText("第 26 条消息").getBoundsInRoot().top
        assertTrue("新的在上：$newest 应小于 $older", newest < older)

        arrive(28)
        compose.onNodeWithText("第 28 条消息").assertIsDisplayed()
    }

    @Test
    fun arrivalsDoNotMoveWhatIsBeingRead() {
        show()
        repeat(2) { compose.onRoot().performTouchInput { swipeUp() } }
        compose.waitForIdle()
        val reading =
            (3..27).first { seq ->
                runCatching { compose.onNodeWithText("第 $seq 条消息").assertIsDisplayed() }.isSuccess
            }
        val before = compose.onNodeWithText("第 $reading 条消息").getBoundsInRoot().top

        arrive(28)

        assertEquals(before, compose.onNodeWithText("第 $reading 条消息").getBoundsInRoot().top)
    }

    /** 更早的帖子在最下面载入，没载成的原因写在按钮下面，不用翻回顶上看。 */
    @Test
    fun loadEarlierSitsAtTheBottomWithItsError() {
        var asked = 0
        show(onLoadEarlier = { asked++ })
        val button = hasText(Strings.swarmLoadEarlier(2))
        compose.onNode(hasScrollToNodeAction()).performScrollToNode(button)
        compose.onNodeWithText("第 3 条消息").assertIsDisplayed()
        compose.onNode(button).performClick()
        compose.waitForIdle()
        assertEquals(1, asked)
        val error = hasText(Strings.swarmEarlierFailed("连不上"))
        compose.onNode(hasScrollToNodeAction()).performScrollToNode(error)
        compose.onNode(error).assertIsDisplayed()
    }
}
