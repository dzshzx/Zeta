package com.dzshzx.zeta.assistant

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.AnswerBlock
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import org.junit.Assert.assertTrue
import org.junit.Test

class AssistantAnswerRevealTest : ComposeUiTest() {
    private val cache = StreamingMarkdownStateCache()

    private fun framesUntil(what: String, done: () -> Boolean) {
        val deadline = System.currentTimeMillis() + TIMEOUT_MS
        while (!done()) {
            check(System.currentTimeMillis() < deadline) { "等了 ${TIMEOUT_MS / 1000} 秒还没等到：$what" }
            compose.waitForIdle()
            compose.mainClock.advanceTimeByFrame()
            compose.waitForIdle()
            Thread.sleep(5)
        }
    }

    @Test
    fun finishedAnswerDropsItsStreamingState() {
        var answer by mutableStateOf(AnswerItem("a1", "先看一下", streaming = true))
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                val view =
                    AssistantReplies.view(
                        listOf(UserItem("u1", "问"), answer),
                        busy = true,
                        waitingFor = null,
                    )
                DiscardFinishedAnswers(cache, view.entries)
                AnswerBlock(answer, cache, inset = 16.dp)
            }
        }
        framesUntil("流式状态建起来") { cache.states.containsKey("a1") }
        repeat(10) {
            compose.mainClock.advanceTimeByFrame()
            compose.waitForIdle()
        }
        assertTrue("还在流式时流式状态留着", cache.states.containsKey("a1"))

        compose.runOnUiThread {
            answer = answer.copy(text = answer.text + "，这是设置页。", streaming = false)
        }
        framesUntil("答完后流式状态清掉") { !cache.states.containsKey("a1") }
    }

    private companion object {
        const val TIMEOUT_MS = 20_000L
    }
}
