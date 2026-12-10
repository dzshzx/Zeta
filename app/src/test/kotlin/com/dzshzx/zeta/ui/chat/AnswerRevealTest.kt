package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 回答结束时尾部的字还在逐字显现的场景。借截图测试的 Robolectric 环境，不出图；时钟一帧一帧地拨，显现的进度看得见。 [motionScale] 是系统动画时长倍率，逐字显现跟着它走。
 */
abstract class AnswerRevealHarness(motionScale: Float) : ComposeUiTest(motionScale) {
    protected val cache = StreamingMarkdownStateCache()
    protected var item by mutableStateOf(AnswerItem("a1", "先看一下", streaming = true))

    /** 拨一帧。 */
    protected fun frame() {
        compose.waitForIdle()
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
    }

    /**
     * 等 Dispatchers.Default 上的 Markdown 解析把 [text] 的结果交回流式状态（不拨时钟，显现不会往前走）。 解析不算在 Compose
     * 的空闲判断里，按真实时间设截止。
     */
    protected fun awaitParsed(text: String, complete: Boolean) {
        val deadline = System.currentTimeMillis() + TIMEOUT_MS
        while (true) {
            compose.waitForIdle()
            val state = cache.states["a1"]
            assertTrue("流式状态在显现收尾之前就删掉了", state != null)
            val snapshot = state!!.snapshot
            if (snapshot?.originalSource == text && snapshot.isComplete == complete) return
            check(System.currentTimeMillis() < deadline) { "等了 ${TIMEOUT_MS / 1000} 秒还没解析完：$text" }
            Thread.sleep(5)
        }
    }

    /** 一帧一帧拨到 [done] 成立；换成静态排版时又要在后台解析一遍，所以也按真实时间设截止。 */
    protected fun framesUntil(what: String, done: () -> Boolean) {
        val deadline = System.currentTimeMillis() + TIMEOUT_MS
        while (!done()) {
            check(System.currentTimeMillis() < deadline) { "等了 ${TIMEOUT_MS / 1000} 秒还没等到：$what" }
            frame()
        }
    }

    /** 画一条流式回答，等开头排上版、逐字显现从“直接补齐”换成一帧一帧地放；再让最后一批字和结束一起到，等终态解析完。 */
    protected fun streamThenFinishWithTail() {
        val runtime = Fixtures.readyRuntime(app)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    // 和聊天页一样：不在流式、也没有条目占着的状态随时删掉
                    val streamingIds = setOfNotNull(item.id.takeIf { item.streaming })
                    LaunchedEffect(streamingIds) { cache.discardWhenUnused(streamingIds) }
                    AnswerBlock(item, cache)
                }
            }
        }
        awaitParsed("先看一下", complete = false)
        repeat(3) { frame() }
        val tail = "改好了：构建命令换成了 tools/gradle，顺手把 CLAUDE.md 里过期的两句也删了。".repeat(6)
        compose.runOnUiThread { item = item.copy(text = item.text + tail, streaming = false) }
        // 重组在下一帧：这时才把新全文交给解析
        frame()
        awaitParsed(item.text, complete = true)
    }

    private companion object {
        const val TIMEOUT_MS = 20_000L
    }
}

/** 动画倍率为 1：列表不能在显现收尾前删掉流式状态，要等显现收尾、换成静态排版以后再删。 */
class AnswerRevealTest : AnswerRevealHarness(motionScale = 1f) {
    @Test
    fun streamingStateOutlivesTheStreamUntilRevealDrains() {
        streamThenFinishWithTail()
        repeat(3) { frame() }
        val state = cache.states["a1"]
        assertTrue("回答结束、显现收尾之前，流式状态要留着", state != null)
        assertFalse("这时尾部的字还在显现", state!!.revealCoordinator.drained.value)

        // 显现收尾后换成静态排版，流式状态随即删掉
        framesUntil("流式状态删掉") { !cache.states.containsKey("a1") }
    }
}

/** 系统关掉了动画（倍率 0）：不逐字显现，新到的字排上版就全部显示。 */
class AnswerRevealNoMotionTest : AnswerRevealHarness(motionScale = 0f) {
    @Test
    fun newTextIsShownAtOnce() {
        streamThenFinishWithTail()
        val reveal = cache.states.getValue("a1").revealCoordinator
        framesUntil("流式状态删掉") {
            assertTrue("倍率为 0 时新到的字一排上版就显示完，不该有积压", reveal.drained.value)
            !cache.states.containsKey("a1")
        }
    }
}
