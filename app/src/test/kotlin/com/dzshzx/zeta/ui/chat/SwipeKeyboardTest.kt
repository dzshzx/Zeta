package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.unit.Velocity
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Test

/** 纯 JVM 校验 [SwipeKeyboard] 的单连接原生触发、底端阻尼与惯性抑弹契约。 */
class SwipeKeyboardTest {
    @Test
    fun pullUpAtBottomDampensOverscrollAndAbsorbsOpeningFling() = runBlocking {
        var opens = 0
        val swipe =
            SwipeKeyboard(
                openPx = 100f,
                closePx = 40f,
                onOpen = {
                    opens++
                    true
                },
                onClose = {},
            )
        swipe.imeVisible = false

        // 列表仍在滚动中（consumed.y < 0）时清零累计，不提前触发，但压低撞底残余过滚
        val hitBottom =
            swipe.onPostScroll(Offset(0f, -60f), Offset(0f, -80f), NestedScrollSource.UserInput)
        assertEquals(0, opens)
        assertEquals(-80f * 0.88f, hitBottom.y, 0.01f)

        // 到底后未满阈值：按比例吸收大部分向上过滚，只留极轻阻尼触感
        val preTrigger =
            swipe.onPostScroll(Offset.Zero, Offset(0f, -60f), NestedScrollSource.UserInput)
        assertEquals(0, opens)
        assertEquals(-60f * 0.88f, preTrigger.y, 0.01f)

        // 累计跨过 openPx：触发一次 onOpen 并全量吸收当帧及后续向上过滚（即便 imeVisible 已翻真）
        val trigger =
            swipe.onPostScroll(Offset.Zero, Offset(0f, -50f), NestedScrollSource.UserInput)
        assertEquals(1, opens)
        assertEquals(-50f, trigger.y, 0.01f)

        swipe.imeVisible = true
        val postTrigger =
            swipe.onPostScroll(Offset.Zero, Offset(0f, -120f), NestedScrollSource.UserInput)
        assertEquals(1, opens)
        assertEquals(-120f, postTrigger.y, 0.01f)

        // 抬手时吃掉呼键盘带来的向上惯性，避免撞进底部 EdgeEffect.onAbsorb 弹跳，并立即复位
        assertEquals(Velocity(0f, -2400f), swipe.onPreFling(Velocity(0f, -2400f)))

        // 复位后再次在关闭态上拉可重新触发
        swipe.imeVisible = false
        val second =
            swipe.onPostScroll(Offset.Zero, Offset(0f, -110f), NestedScrollSource.UserInput)
        assertEquals(2, opens)
        assertEquals(-110f, second.y, 0.01f)
    }

    @Test
    fun failedOpenDoesNotConsumeUpwardFlingAsOpeningGesture() = runBlocking {
        var opens = 0
        val swipe =
            SwipeKeyboard(
                openPx = 100f,
                closePx = 40f,
                onOpen = {
                    opens++
                    false
                },
                onClose = {},
            )
        swipe.imeVisible = false

        val consumed =
            swipe.onPostScroll(Offset.Zero, Offset(0f, -120f), NestedScrollSource.UserInput)
        assertEquals(1, opens)
        assertEquals(-120f * 0.88f, consumed.y, 0.01f)
        assertEquals(Velocity.Zero, swipe.onPreFling(Velocity(0f, -800f)))
    }

    @Test
    fun bottomWallPostFlingIsDampenedWithoutBlockingNormalScroll() = runBlocking {
        val swipe =
            SwipeKeyboard(
                openPx = 100f,
                closePx = 40f,
                onOpen = { true },
                onClose = {},
            )
        swipe.imeVisible = false

        // 惯性撞底余速缓释 70%，向下速度（回看历史）完全放行
        assertEquals(
            Velocity(0f, -1000f * 0.70f),
            swipe.onPostFling(Velocity(0f, -500f), Velocity(0f, -1000f)),
        )
        assertEquals(Velocity.Zero, swipe.onPostFling(Velocity.Zero, Velocity(0f, 1200f)))
    }

    @Test
    fun pullDownWithImeFiresBeforeCloseAndCloseAtThresholdWithoutConsuming() = runBlocking {
        val events = mutableListOf<String>()
        val swipe =
            SwipeKeyboard(
                openPx = 100f,
                closePx = 40f,
                onOpen = { true },
                onClose = { events += "close" },
                onBeforeClose = { events += "beforeClose" },
            )
        swipe.imeVisible = true

        // 低于阈值且中途回推应抵消累计，不误关键盘
        assertEquals(Offset.Zero, swipe.onPreScroll(Offset(0f, 30f), NestedScrollSource.UserInput))
        assertEquals(Offset.Zero, swipe.onPreScroll(Offset(0f, -20f), NestedScrollSource.UserInput))
        assertEquals(Offset.Zero, swipe.onPreScroll(Offset(0f, 25f), NestedScrollSource.UserInput))
        assertEquals(emptyList<String>(), events)

        // 累计跨过 closePx：先抑制贴底重粘再收键盘，全程不消费列表位移
        assertEquals(Offset.Zero, swipe.onPreScroll(Offset(0f, 10f), NestedScrollSource.UserInput))
        assertEquals(listOf("beforeClose", "close"), events)

        // 同一手势内不再重复触发
        assertEquals(Offset.Zero, swipe.onPreScroll(Offset(0f, 80f), NestedScrollSource.UserInput))
        assertEquals(listOf("beforeClose", "close"), events)

        // 惯性阶段（SideEffect）一律忽略
        swipe.reset()
        assertEquals(Offset.Zero, swipe.onPreScroll(Offset(0f, 80f), NestedScrollSource.SideEffect))
        assertEquals(listOf("beforeClose", "close"), events)
    }

    @Test
    fun sameGestureAllowsReversingBetweenOpenAndCloseWithoutLiftingFinger() = runBlocking {
        val events = mutableListOf<String>()
        val swipe =
            SwipeKeyboard(
                openPx = 100f,
                closePx = 40f,
                onOpen = {
                    events += "open"
                    true
                },
                onClose = { events += "close" },
                onBeforeClose = { events += "beforeClose" },
            )

        // 1. 不抬手：底端上拉弹开键盘
        swipe.imeVisible = false
        assertEquals(
            -110f,
            swipe.onPostScroll(Offset.Zero, Offset(0f, -110f), NestedScrollSource.UserInput).y,
            0.01f,
        )
        assertEquals(listOf("open"), events)

        // 2. 键盘可见后不抬手直接下拉满 closePx：必须立即收起，不得被上次开键盘的标记锁死
        swipe.imeVisible = true
        assertEquals(Offset.Zero, swipe.onPreScroll(Offset(0f, 50f), NestedScrollSource.UserInput))
        assertEquals(listOf("open", "beforeClose", "close"), events)

        // 3. 继续下拉不重复触发收起
        assertEquals(Offset.Zero, swipe.onPreScroll(Offset(0f, 80f), NestedScrollSource.UserInput))
        assertEquals(listOf("open", "beforeClose", "close"), events)

        // 4. 键盘隐藏后仍不抬手，重新底端上拉满 openPx：可再次弹开
        swipe.imeVisible = false
        assertEquals(
            -110f,
            swipe.onPostScroll(Offset.Zero, Offset(0f, -110f), NestedScrollSource.UserInput).y,
            0.01f,
        )
        assertEquals(listOf("open", "beforeClose", "close", "open"), events)
    }

    @Test
    fun disabledConnectionIgnoresAllScrollEvents() = runBlocking {
        var opens = 0
        var closes = 0
        val swipe =
            SwipeKeyboard(
                openPx = 100f,
                closePx = 40f,
                onOpen = {
                    opens++
                    true
                },
                onClose = { closes++ },
            )
        swipe.enabled = false
        swipe.imeVisible = true
        assertEquals(Offset.Zero, swipe.onPreScroll(Offset(0f, 100f), NestedScrollSource.UserInput))
        swipe.imeVisible = false
        assertEquals(
            Offset.Zero,
            swipe.onPostScroll(Offset.Zero, Offset(0f, -200f), NestedScrollSource.UserInput),
        )
        assertEquals(Velocity.Zero, swipe.onPostFling(Velocity.Zero, Velocity(0f, -1000f)))
        assertEquals(0, opens)
        assertEquals(0, closes)
    }
}
