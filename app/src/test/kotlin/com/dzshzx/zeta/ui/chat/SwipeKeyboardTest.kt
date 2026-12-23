package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.unit.Velocity
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Test

/** 纯 JVM 校验 [SwipeKeyboard] 的单连接原生触发与零消费契约（不接管 `WindowInsetsAnimationController`）。 */
class SwipeKeyboardTest {
    @Test
    fun pullUpAtBottomOpensOnceAndNeverConsumesScroll() = runBlocking {
        var opens = 0
        val swipe =
            SwipeKeyboard(
                openPx = 100f,
                closePx = 40f,
                onOpen = { opens++ },
                onClose = {},
            )
        swipe.imeVisible = false

        // 列表仍在滚动中（consumed.y < 0）时清零累计，不提前触发
        assertEquals(
            Offset.Zero,
            swipe.onPostScroll(Offset(0f, -60f), Offset(0f, -80f), NestedScrollSource.UserInput),
        )
        assertEquals(0, opens)

        // 到底后累计拖满 openPx 触发一次 onOpen，且全程返回 Offset.Zero 不吞位移
        assertEquals(
            Offset.Zero,
            swipe.onPostScroll(Offset.Zero, Offset(0f, -60f), NestedScrollSource.UserInput),
        )
        assertEquals(0, opens)
        assertEquals(
            Offset.Zero,
            swipe.onPostScroll(Offset.Zero, Offset(0f, -50f), NestedScrollSource.UserInput),
        )
        assertEquals(1, opens)

        // 同一手势内继续上拖不重复触发
        assertEquals(
            Offset.Zero,
            swipe.onPostScroll(Offset.Zero, Offset(0f, -120f), NestedScrollSource.UserInput),
        )
        assertEquals(1, opens)

        // 抬手惯性收尾重置后，下一次上拉可重新触发
        assertEquals(Velocity.Zero, swipe.onPreFling(Velocity(0f, -500f)))
        assertEquals(
            Offset.Zero,
            swipe.onPostScroll(Offset.Zero, Offset(0f, -110f), NestedScrollSource.UserInput),
        )
        assertEquals(2, opens)
    }

    @Test
    fun pullDownWithImeFiresBeforeCloseAndCloseAtThresholdWithoutConsuming() = runBlocking {
        val events = mutableListOf<String>()
        val swipe =
            SwipeKeyboard(
                openPx = 100f,
                closePx = 40f,
                onOpen = {},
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
    fun disabledConnectionIgnoresAllScrollEvents() {
        var opens = 0
        var closes = 0
        val swipe =
            SwipeKeyboard(
                openPx = 100f,
                closePx = 40f,
                onOpen = { opens++ },
                onClose = { closes++ },
            )
        swipe.enabled = false
        swipe.imeVisible = true
        swipe.onPreScroll(Offset(0f, 100f), NestedScrollSource.UserInput)
        swipe.imeVisible = false
        swipe.onPostScroll(Offset.Zero, Offset(0f, -200f), NestedScrollSource.UserInput)
        assertEquals(0, opens)
        assertEquals(0, closes)
    }
}
