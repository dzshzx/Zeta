package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.unit.Velocity
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 纯 JVM 校验 [SwipeKeyboard] 的 pre/post 状态机契约（无 Robolectric / 假 IME 窗口）。 */
class SwipeKeyboardTest {
    @Test
    fun failedOpenDoesNotLockSubsequentPullBack() = runBlocking {
        var openAttempts = 0
        val swipe =
            SwipeKeyboard(
                openPx = 100f,
                onOpen = {
                    openAttempts++
                    false
                },
            )
        swipe.imeVisible = false

        // 底端上拉越过阈值但获焦失败（如只读会话）：消费向上过滚防 imeNestedScroll 误开，但不得置 openingGesture
        val postUp =
            swipe.post.onPostScroll(
                consumed = Offset.Zero,
                available = Offset(0f, -120f),
                source = NestedScrollSource.UserInput,
            )
        assertEquals(1, openAttempts)
        assertEquals(-120f, postUp.y, 0.01f)

        // 同一手势内反向回拖不被 pre 吞掉
        val preDown = swipe.pre.onPreScroll(Offset(0f, 40f), NestedScrollSource.UserInput)
        assertEquals(Offset.Zero, preDown)

        // 抬手收尾后再上拉允许重新尝试
        swipe.pre.onPreFling(Velocity.Zero)
        swipe.post.onPostFling(Velocity.Zero, Velocity.Zero)
        swipe.post.onPostScroll(Offset.Zero, Offset(0f, -120f), NestedScrollSource.UserInput)
        assertEquals(2, openAttempts)
    }

    @Test
    fun preFlingClearsOpeningGestureEvenIfPostFlingNeverRuns() = runBlocking {
        var opens = 0
        val swipe =
            SwipeKeyboard(
                openPx = 100f,
                onOpen = {
                    opens++
                    true
                },
            )
        swipe.imeVisible = false

        swipe.post.onPostScroll(Offset.Zero, Offset(0f, -120f), NestedScrollSource.UserInput)
        assertEquals(1, opens)
        // 呼出键盘后、抬手前：pre 吞掉残留位移
        assertEquals(
            Offset(0f, 30f),
            swipe.pre.onPreScroll(Offset(0f, 30f), NestedScrollSource.UserInput),
        )
        // 抬手 preFling 吞掉惯性并立刻交棒给 suppressPostFling
        assertEquals(Velocity(0f, -600f), swipe.pre.onPreFling(Velocity(0f, -600f)))

        // 模拟惯性协程被取消（onPostFling 未运行），下一手势下滑不得被吞掉
        swipe.imeVisible = true
        assertEquals(
            Offset.Zero,
            swipe.pre.onPreScroll(Offset(0f, 50f), NestedScrollSource.UserInput),
        )
    }

    @Test
    fun preTriggersOnBeforeCloseAndResetClearsInFlightOpeningGesture() = runBlocking {
        var closes = 0
        val swipe =
            SwipeKeyboard(
                openPx = 100f,
                onOpen = { true },
                onBeforeClose = { closes++ },
            )

        // 键盘可见时下拉：pre 先于 imeNestedScroll 触发 onBeforeClose 且不消费位移
        swipe.imeVisible = true
        assertEquals(
            Offset.Zero,
            swipe.pre.onPreScroll(Offset(0f, 24f), NestedScrollSource.UserInput),
        )
        assertEquals(1, closes)
        assertEquals(Velocity.Zero, swipe.pre.onPreFling(Velocity(0f, 400f)))
        assertEquals(2, closes)

        // 呼出中途被外部 reset()（如弹出覆盖层关闭 imeScrollEnabled），后续拖动恢复自由
        swipe.imeVisible = false
        swipe.post.onPostScroll(Offset.Zero, Offset(0f, -120f), NestedScrollSource.UserInput)
        assertTrue(swipe.pre.onPreScroll(Offset(0f, 20f), NestedScrollSource.UserInput).y == 20f)
        swipe.reset()
        assertEquals(
            Offset.Zero,
            swipe.pre.onPreScroll(Offset(0f, 20f), NestedScrollSource.UserInput),
        )
    }
}
