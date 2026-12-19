package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.snapshots.Snapshot
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.withTimeoutOrNull
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

class StreamingMarkdownStateTest {
    private suspend fun until(what: String, done: () -> Boolean) {
        val reached =
            withTimeoutOrNull(TIMEOUT_MS) {
                while (!done()) {
                    Snapshot.sendApplyNotifications()
                    delay(5)
                }
            }
        if (reached == null) throw AssertionError("等不到：$what")
    }

    @Test
    fun parserPublishesAndResumesWithoutReparsing() = runBlocking {
        val state = StreamingMarkdownState()
        state.submit("先看一下", isStreaming = true, style = TestInlineStyle)
        val consumer = launch { state.runParser() }
        until("流式结果") { state.snapshot != null }
        val first = state.snapshot!!
        assertEquals("先看一下", first.originalSource)
        assertFalse(first.isComplete)

        state.submit("先看一下，再改", isStreaming = false, style = TestInlineStyle)
        until("终态结果") { state.snapshot?.isComplete == true }
        assertEquals("先看一下，再改", state.snapshot!!.originalSource)
        consumer.cancel()

        val published = state.snapshot
        state.submit("先看一下，再改", isStreaming = false, style = TestInlineStyle)
        val again = launch { state.runParser() }
        delay(50)
        assertSame(published, state.snapshot)
        again.cancel()
    }

    @Test
    fun appendsAndCompletionReachTheParserEvenIfTheRevealClockIsPaused() = runBlocking {
        val state = StreamingMarkdownState()
        val consumer = launch { state.runParser() }
        val reveal = state.revealCoordinator
        reveal.onResume("")
        reveal.onDocumentShown("", reveal.epoch, "")
        fun append(text: String) = state.submit(text, true, TestInlineStyle)
        append("首段")
        until("首段") { state.snapshot?.originalSource == "首段" }
        val tracker = reveal.tracker(0)
        tracker.attach(
            object : RevealTarget {
                override val ready = true

                override fun onRevealProgress() = Unit
            },
        )
        tracker.setText("首段", emptyList())
        assertFalse(reveal.drained.value)
        append("首段继续")
        append("首段继续写")
        until("显现暂停时的最后一个分片") { state.snapshot?.originalSource == "首段继续写" }
        assertEquals(0f, tracker.revealed)
        append("首段继续写完")
        append("改写")
        until("改写") { state.snapshot?.originalSource == "改写" }
        append("改写中")
        state.submit("改写完成", false, TestInlineStyle)
        until("终态") { state.snapshot?.isComplete == true }
        assertEquals("改写完成", state.snapshot?.originalSource)
        consumer.cancel()
    }

    @Test
    fun remountResumesAnUnpublishedTargetEvenBeforeTheOldParserIsCancelled() = runBlocking {
        val state = StreamingMarkdownState()
        val lock = sessionLock(state)
        lock.lock()
        state.submit("等着排版的正文", true, TestInlineStyle)
        val first = launch(start = CoroutineStart.UNDISPATCHED) { state.runParser() }
        state.submit("等着排版的正文", true, TestInlineStyle)
        val second = launch(start = CoroutineStart.UNDISPATCHED) { state.runParser() }
        first.cancel()
        lock.unlock()
        try {
            until("重新挂载后补上未发布的正文") { state.snapshot?.originalSource == "等着排版的正文" }
        } finally {
            second.cancel()
        }
    }

    @Test
    fun overlappingConsumersOnlyParseTheSameSubmissionOnce() = runBlocking {
        val state = StreamingMarkdownState()
        val lock = sessionLock(state)
        lock.lock()
        state.submit("两处同时显示同一段", true, TestInlineStyle)
        val first = launch(start = CoroutineStart.UNDISPATCHED) { state.runParser() }
        val stepped = SteppedDispatcher()
        val second = launch(stepped, start = CoroutineStart.UNDISPATCHED) { state.runParser() }
        lock.unlock()
        try {
            until("首个消费者发布正文") { state.snapshot != null }
            val published = state.snapshot
            stepped.runNext("第二个消费者拿到锁")
            while (lock.isLocked) stepped.runNext("等待第二个消费者释放锁")
            assertSame(published, state.snapshot)
        } finally {
            first.cancel()
            second.cancel()
            stepped.runNext("结束第二个消费者")
        }
    }

    @Test
    fun unusedStatesAreDiscardedIntoTheStaticCache() = runBlocking {
        val cache = StreamingMarkdownStateCache()
        val text = "写完的回答 ${System.nanoTime()}"
        val state = cache.getOrCreate("a1")
        assertSame(state, cache.getOrCreate("a1"))
        state.snapshot = StreamingGfmParserSession().parse(text, true, TestInlineStyle)
        state.attachContent()
        val streaming = setOf("a2")
        cache.getOrCreate("a2")
        val discarding =
            CoroutineScope(Dispatchers.Default).launch { cache.discardWhenUnused(streaming) }
        delay(50)
        Snapshot.sendApplyNotifications()
        delay(50)
        assertTrue("有条目占着时不删", cache.states.containsKey("a1"))
        assertTrue("还在流式的不删", cache.states.containsKey("a2"))

        state.detachContent()
        until("放开后删掉") { !cache.states.containsKey("a1") }
        assertTrue(staticMarkdownDocumentCache.get(text, TestInlineStyle) != null)
        assertTrue(cache.states.containsKey("a2"))
        discarding.cancel()
    }

    @Test
    fun handoffSeparatesOversizedCompleteFromIncompleteAndPrefersComplete() {
        val docCache = StaticMarkdownDocumentCache()
        val bigText = "**超长终态**\n\n" + "x".repeat(130 * 1024)
        val ownerBig = Any()
        val completeSnap = StreamingGfmParserSession().parse(bigText, true, TestInlineStyle)
        docCache.recordHandoff(ownerBig, completeSnap)

        // 连续写入超过 4 个未完成快照不应挤掉超大终态交接，且同文未完成快照不应覆盖终态快照。
        val otherOwners = List(6) { Any() }
        otherOwners.forEachIndexed { idx, owner ->
            val src = if (idx == 0) bigText else "流式思考 #$idx"
            val snap = StreamingGfmParserSession().parse(src, false, TestInlineStyle)
            docCache.recordHandoff(owner, snap)
        }

        assertSame(
            "get 应命中超 128KB 终态交接快照",
            completeSnap.document,
            docCache.get(bigText, TestInlineStyle),
        )
        assertSame(
            "peekHandoff 应优先返回终态快照而非同文未完成快照",
            completeSnap,
            docCache.peekHandoff(bigText, TestInlineStyle),
        )
    }

    private class SteppedDispatcher : CoroutineDispatcher() {
        private val tasks = LinkedBlockingQueue<Runnable>()

        override fun dispatch(context: CoroutineContext, block: Runnable) {
            tasks.put(block)
        }

        fun runNext(step: String) {
            val task = tasks.poll(TIMEOUT_MS, TimeUnit.MILLISECONDS)
            checkNotNull(task) { "等不到派来的任务：$step" }.run()
        }
    }

    private fun sessionLock(state: StreamingMarkdownState): Mutex =
        StreamingMarkdownState::class
            .java
            .getDeclaredField("sessionLock")
            .apply { isAccessible = true }
            .get(state) as Mutex

    @Test
    fun olderTargetNeverOverwritesANewerResult() = runBlocking {
        val state = StreamingMarkdownState()
        val stepped = SteppedDispatcher()
        val slow = CoroutineScope(stepped).launch { state.runParser() }
        stepped.runNext("跑到等目标的地方")
        state.submit("先看", isStreaming = true, style = TestInlineStyle)
        val fast = CoroutineScope(Dispatchers.Default).launch { state.runParser() }
        state.submit("先看一下，再改", isStreaming = true, style = TestInlineStyle)
        until("新目标的结果") { state.snapshot?.originalSource == "先看一下，再改" }
        fast.cancel()
        fast.join()

        stepped.runNext("取到旧目标，开始解析")
        while (sessionLock(state).isLocked) stepped.runNext("解析完回来")
        assertEquals("先看一下，再改", state.snapshot?.originalSource)
        slow.cancel()
    }

    @Test(expected = IllegalStateException::class)
    fun detachWithoutAttachIsAnError() {
        StreamingMarkdownState().detachContent()
    }

    private companion object {
        const val TIMEOUT_MS = 10_000L
    }
}
