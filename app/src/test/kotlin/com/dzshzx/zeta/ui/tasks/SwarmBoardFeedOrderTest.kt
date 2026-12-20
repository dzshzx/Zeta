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
import com.dzshzx.zeta.core.conv.SwarmTextToken
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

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
            ZetaTheme {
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

    @Test
    fun longSwarmMessageWithTokensCollapsesAndExpands() {
        val tokens = buildList {
            for (i in 1..18) {
                add(SwarmTextToken(SwarmTextToken.PLAIN, "进度第 $i 行 "))
                add(SwarmTextToken(SwarmTextToken.CODE, "step_$i"))
                add(SwarmTextToken(SwarmTextToken.PLAIN, "\n"))
            }
            add(SwarmTextToken(SwarmTextToken.MENTION, "@worker-2"))
            add(SwarmTextToken(SwarmTextToken.PLAIN, " "))
            add(SwarmTextToken(SwarmTextToken.SEQ_REF, "#3", seq = 3))
            add(SwarmTextToken(SwarmTextToken.PLAIN, " TAIL_TOKEN_END"))
        }
        val fullText = tokens.joinToString("") { it.text }
        board =
            SwarmPage(
                loaded = true,
                title = "长消息测试",
                total = 1,
                omitted = 0,
                messages =
                    listOf(
                        SwarmMessage(
                            seq = 10,
                            agent = "worker-1",
                            text = fullText,
                            shortTime = "12:01",
                            kind = "post",
                            tokens = tokens,
                        ),
                    ),
            )
        show()
        compose.onNodeWithText("TAIL_TOKEN_END", substring = true).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatExpand()).assertExists().performClick()
        compose.waitForIdle()
        compose.onNodeWithText("TAIL_TOKEN_END", substring = true).assertExists()
        val collapse = hasText(Strings.chatCollapse())
        compose.onNode(hasScrollToNodeAction()).performScrollToNode(collapse)
        compose.onNode(collapse).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("TAIL_TOKEN_END", substring = true).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatExpand()).assertExists()
    }

    @Test
    fun longPlainSwarmMessageCollapsesAndExpands() {
        val body = (1..20).joinToString("\n") { i -> "纯文本第 $i 行内容说明" } + "\nTAIL_PLAIN_END"
        board =
            SwarmPage(
                loaded = true,
                title = "长纯文本测试",
                total = 1,
                omitted = 0,
                messages =
                    listOf(
                        SwarmMessage(
                            seq = 11,
                            agent = "worker-1",
                            text = body,
                            shortTime = "12:02",
                            kind = "post",
                        ),
                    ),
            )
        show()
        compose.onNodeWithText("TAIL_PLAIN_END", substring = true).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatExpand()).assertExists().performClick()
        compose.waitForIdle()
        compose.onNodeWithText("TAIL_PLAIN_END", substring = true).assertExists()
        val collapse = hasText(Strings.chatCollapse())
        compose.onNode(hasScrollToNodeAction()).performScrollToNode(collapse)
        compose.onNode(collapse).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("TAIL_PLAIN_END", substring = true).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatExpand()).assertExists()
    }

    @Test
    fun swarmPreviewIgnoresTrailingEmptyTokenAndDoesNotLeakNextTokenAtCharLimit() {
        // 末尾空 token 且恰好 900 字：不应误判 truncated = true
        val exact900 =
            listOf(
                SwarmTextToken(SwarmTextToken.PLAIN, "a".repeat(900)),
                SwarmTextToken(SwarmTextToken.PLAIN, ""),
            )
        val (previewExact, truncatedExact) =
            buildSwarmBodyPreview(
                tokens = exact900,
                fallbackText = "",
                primary = androidx.compose.ui.graphics.Color.Blue,
                onLocateSeq = {},
            )
        assertEquals(900, previewExact.text.length)
        assertFalse("末尾空 token 不应触发截断标志", truncatedExact)

        // 前一 token 恰好 900 字、下一 token 为 SEQ_REF "#42"：不应漏出 "#"
        val withSeqAtBoundary =
            listOf(
                SwarmTextToken(SwarmTextToken.PLAIN, "a".repeat(900)),
                SwarmTextToken(SwarmTextToken.SEQ_REF, "#42", seq = 42),
            )
        val (previewBoundary, truncatedBoundary) =
            buildSwarmBodyPreview(
                tokens = withSeqAtBoundary,
                fallbackText = "",
                primary = androidx.compose.ui.graphics.Color.Blue,
                onLocateSeq = {},
            )
        assertTrue(truncatedBoundary)
        assertEquals(900, previewBoundary.text.length)
        assertFalse("900 字边界不应把下一 token 首字符漏进预览", previewBoundary.text.endsWith("#"))
    }
}
