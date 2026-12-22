package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.State
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.TestNow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class IndicatorClockZeroScaleTest : ComposeUiTest(motionScale = 0f) {
    @Test
    fun sharedClockFreezesUnderZeroMotionScaleWhileRememberNowStillAdvances() {
        compose.mainClock.autoAdvance = false
        var fakeWallMs = TestNow
        WallClock.source = { fakeWallMs }
        var slow: State<Long>? = null
        var fast: State<Long>? = null
        var seenNow = 0L
        compose.setContent {
            ProvideIndicatorClock {
                slow = rememberIndicatorClock(IndicatorPace.Slow)
                fast = rememberIndicatorClock(IndicatorPace.Fast)
                seenNow = rememberNow()
            }
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertEquals(TestNow, seenNow)

        repeat(15) {
            fakeWallMs += 100L
            compose.mainClock.advanceTimeBy(100L)
        }
        compose.waitForIdle()
        assertEquals("0x 动画缩放下慢速提示时钟应熔断在 0", 0L, slow!!.value)
        assertEquals("0x 动画缩放下快速提示时钟应熔断在 0", 0L, fast!!.value)
        assertTrue("0x 动画缩放下 rememberNow 整秒墙钟仍应正常推进：seenNow=$seenNow", seenNow >= TestNow + 1_000L)
    }

    @Test
    fun standaloneClockFreezesUnderZeroMotionScale() {
        compose.mainClock.autoAdvance = false
        var fast: State<Long>? = null
        compose.setContent { fast = rememberIndicatorClock(IndicatorPace.Fast) }
        compose.mainClock.advanceTimeBy(1_000L)
        compose.waitForIdle()
        assertEquals("无共享时钟提供者时 0x 动画缩放也应熔断帧循环", 0L, fast!!.value)
    }
}
