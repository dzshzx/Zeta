package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.gestures.ScrollableState
import androidx.compose.foundation.interaction.DragInteraction
import androidx.compose.foundation.interaction.MutableInteractionSource
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.yield
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 纯 JVM 校验 [FollowBottom] 协程状态机在快速底端上拉与二次拖拽下的跟底契约（纳入默认快档门禁）。 */
class FollowBottomStateTest {
    @Test
    fun resumeForKeyboardOpenSurvivesQueuedDragStartDuringFastPullUp() = runBlocking {
        val interactions = MutableInteractionSource()
        val scrollable = ScrollableState { it }
        val fb =
            FollowBottom(
                scrollable = scrollable,
                interactions = interactions,
                following = false,
                followToEnd = {},
            )
        val runner = launch { fb.run() }
        yield()
        try {
            // 模拟极快底端上拉：先 onPointerDown，再把 DragInteraction.Start 排队到缓冲通道，
            // 在 watchDrags 协程消费前 SwipeKeyboard 已触发 resumeForKeyboardOpen()。
            val drag = DragInteraction.Start()
            fb.onPointerDown()
            interactions.tryEmit(drag)
            fb.resumeForKeyboardOpen()
            yield()
            assertTrue("滞后到达的本次上拉 DragInteraction.Start 不得把键盘顶高跟底打回 false", fb.following)

            // 松手结束本次拖拽后，下一次拖拽的 DragInteraction.Start 必须照常暂停跟随。
            interactions.tryEmit(DragInteraction.Stop(drag))
            fb.onPointerUp()
            yield()
            assertTrue("本次上拉结束后仍保持跟随", fb.following)

            val nextDrag = DragInteraction.Start()
            interactions.tryEmit(nextDrag)
            yield()
            assertFalse("下一次用户拖拽必须照常暂停跟随", fb.following)
        } finally {
            runner.cancel()
        }
    }

    @Test
    fun pointerUpWithoutDragClearsIgnorePendingDragStart() = runBlocking {
        val interactions = MutableInteractionSource()
        val scrollable = ScrollableState { it }
        val fb =
            FollowBottom(
                scrollable = scrollable,
                interactions = interactions,
                following = false,
                followToEnd = {},
            )
        val runner = launch { fb.run() }
        yield()
        try {
            // 手指按下后触发 resumeForKeyboardOpen，但本次触碰未跨过 touchSlop（没有发出 DragInteraction.Start）即抬手。
            fb.onPointerDown()
            fb.resumeForKeyboardOpen()
            fb.onPointerUp()
            yield()

            // 抬手后遗留的 ignorePendingDragStart 必须清零，否则后续真正拖拽的首次 DragInteraction.Start 会被吞掉。
            interactions.tryEmit(DragInteraction.Start())
            yield()
            assertFalse("未发生拖拽即抬手后，下一次拖拽必须照常暂停跟随", fb.following)
        } finally {
            runner.cancel()
        }
    }
}
