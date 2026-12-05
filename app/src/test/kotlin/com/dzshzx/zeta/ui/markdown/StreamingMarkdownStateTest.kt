package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.snapshots.Snapshot
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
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

/** 流式状态：解析消费者把结果交回、挂回来时不重复解析；缓存在状态没人占着、也不在流式时删掉它，终态结果交给静态缓存。 */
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

        // 条目回收后再挂上：同一个目标再交一次，不重新发布
        val published = state.snapshot
        state.submit("先看一下，再改", isStreaming = false, style = TestInlineStyle)
        val again = launch { state.runParser() }
        delay(50)
        assertSame(published, state.snapshot)
        again.cancel()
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

    /** 手动推进的调度器：派来的任务排队，测试线程一个一个地执行，消费者走到哪一步完全由测试决定。 */
    private class SteppedDispatcher : CoroutineDispatcher() {
        private val tasks = LinkedBlockingQueue<Runnable>()

        override fun dispatch(context: CoroutineContext, block: Runnable) {
            tasks.put(block)
        }

        /** 执行下一个任务，还没派来时等它（解析在后台线程做完才派回来）。 */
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

    /** 同一份状态被两处同时组合、各跑一个消费者：先取到旧目标的那个被耽搁，另一个已经把新目标的结果发布了， 旧目标解析完不能再盖回去。 */
    @Test
    fun olderTargetNeverOverwritesANewerResult() = runBlocking {
        val state = StreamingMarkdownState()
        val stepped = SteppedDispatcher()
        val slow = CoroutineScope(stepped).launch { state.runParser() }
        stepped.runNext("跑到等目标的地方")
        // 旧目标交给了它，但它还没轮到执行
        state.submit("先看", isStreaming = true, style = TestInlineStyle)
        val fast = CoroutineScope(Dispatchers.Default).launch { state.runParser() }
        state.submit("先看一下，再改", isStreaming = true, style = TestInlineStyle)
        until("新目标的结果") { state.snapshot?.originalSource == "先看一下，再改" }
        fast.cancel()
        fast.join()

        // 被耽搁的那个取锁、解析旧目标、回来决定发不发布。它的每一步都在测试线程上执行，一步做完时会话锁空着，
        // 就说明它已经放开锁、做完了发布判断（解析很快时 withContext 不派回来，一步就走完）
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
