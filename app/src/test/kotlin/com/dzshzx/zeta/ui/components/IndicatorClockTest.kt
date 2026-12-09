package com.dzshzx.zeta.ui.components

import com.dzshzx.zeta.sourcesMatching
import org.junit.Assert.assertEquals
import org.junit.Test

class IndicatorClockTest {
    @Test
    fun turnGoesRoundOncePerPeriod() {
        assertEquals(0f, turn(0, 1000), 0f)
        assertEquals(90f, turn(250, 1000), 0.001f)
        assertEquals(0f, turn(1000, 1000), 0f)
        assertEquals(180f, turn(2500, 1000), 0.001f)
    }

    @Test
    fun pingPongGoesThereAndBack() {
        assertEquals(0.3f, pingPong(0, 600, 0.3f, 1f), 0.001f)
        assertEquals(1f, pingPong(600, 600, 0.3f, 1f), 0.001f)
        assertEquals(0.3f, pingPong(1200, 600, 0.3f, 1f), 0.001f)
        // 往回走和往前走对称
        assertEquals(pingPong(200, 600, 0.3f, 1f), pingPong(1000, 600, 0.3f, 1f), 0.001f)
    }

    @Test
    fun pingPongDelayShiftsStart() {
        // 错开的点在起点之前也有值，不是负数取模出来的越界值
        assertEquals(
            pingPong(1050, 600, 0.3f, 1f),
            pingPong(0, 600, 0.3f, 1f, delayMs = 150),
            0.001f,
        )
        assertEquals(0.3f, pingPong(150, 600, 0.3f, 1f, delayMs = 150), 0.001f)
    }

    @Test
    fun nextDelayAvoidsBackToBackFrameAtBoundary() {
        // 默认 50 ms 格（20 fps）：供 RevealCoordinator 与高频绕圈共用
        assertEquals(50L, nextIndicatorDelayMs(0))
        assertEquals(50L, nextIndicatorDelayMs(50))
        assertEquals(30L, nextIndicatorDelayMs(20))
        // 距下一整格不足半步时顺延一格，避免 1 ms 后紧接着下一帧重画
        assertEquals(51L, nextIndicatorDelayMs(49))
        assertEquals(74L, nextIndicatorDelayMs(26))

        // 100 ms 格（10 fps）：慢提示（呼吸、跳点、边缘流光）与 50 ms 偶数格对齐
        assertEquals(100L, nextIndicatorDelayMs(0, IndicatorPace.Slow.stepMs))
        assertEquals(100L, nextIndicatorDelayMs(100, IndicatorPace.Slow.stepMs))
        assertEquals(50L, nextIndicatorDelayMs(50, IndicatorPace.Slow.stepMs))
        assertEquals(80L, nextIndicatorDelayMs(20, IndicatorPace.Slow.stepMs))
        // 距下一 100 ms 整格不足半步（<50 ms）时顺延一格
        assertEquals(101L, nextIndicatorDelayMs(99, IndicatorPace.Slow.stepMs))
        assertEquals(149L, nextIndicatorDelayMs(51, IndicatorPace.Slow.stepMs))
    }

    @Test
    fun slowIndicatorUpdatesOnEvenSlotsOrAfterFullStep() {
        // 50 ms 奇数格跳过慢更新，偶数格（100 ms 倍数附近）同步推进
        assertEquals(false, shouldUpdateSlowIndicator(50L, 0L))
        assertEquals(true, shouldUpdateSlowIndicator(100L, 0L))
        assertEquals(false, shouldUpdateSlowIndicator(150L, 100L))
        assertEquals(true, shouldUpdateSlowIndicator(199L, 100L))
        assertEquals(false, shouldUpdateSlowIndicator(252L, 199L))
        // 卡顿跳过偶数格、距上次已满 100 ms 时仍兜底推进
        assertEquals(true, shouldUpdateSlowIndicator(250L, 100L))
    }

    @Test
    fun secondClockDelayAndTransitionAlignToWholeSeconds() {
        assertEquals(1_000L, nextSecondDelayMs(0L))
        assertEquals(1_000L, nextSecondDelayMs(2_000L))
        assertEquals(750L, nextSecondDelayMs(1_250L))
        assertEquals(1L, nextSecondDelayMs(1_999L))

        assertEquals(false, shouldUpdateSecondClock(1_500L, 1_100L))
        assertEquals(true, shouldUpdateSecondClock(2_000L, 1_900L))
        assertEquals(true, shouldUpdateSecondClock(900L, 1_100L))
    }

    /**
     * 一直循环的提示动画走 [rememberIndicatorClock]：`rememberInfiniteTransition`、`infiniteRepeatable` 与直接用
     * `InfiniteProgressIndicator` 都会每帧要新画面，手机上回答进行中会一直按刷新率整窗重画。
     */
    @Test
    fun noPerFrameInfiniteAnimations() {
        val pattern =
            Regex(
                """\b(rememberInfiniteTransition|infiniteRepeatable|InfiniteProgressIndicator)\(""",
            )
        assertEquals(
            "一直循环的提示动画改用 ui/components 的 rememberIndicatorClock 或 LoadingSpinner",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", pattern, except = setOf("IndicatorClock.kt")),
        )
    }
}
