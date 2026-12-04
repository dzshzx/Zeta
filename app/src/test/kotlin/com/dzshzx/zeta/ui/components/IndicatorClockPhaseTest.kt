package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.shots.ShotTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 同屏先后出现的两处循环提示同一个相位：后出现的不从自己的 0 起算，两处「进行中」一起呼吸。借截图测试的 Robolectric 环境，不出图。 */
class IndicatorClockPhaseTest : ShotTest() {
    @Test
    fun laterClockIsInPhaseWithEarlierOne() {
        compose.mainClock.autoAdvance = false
        var second by mutableStateOf(false)
        var first: State<Long>? = null
        var later: State<Long>? = null
        compose.setContent {
            ProvideIndicatorClock {
                first = rememberIndicatorClock()
                if (second) later = rememberIndicatorClock()
            }
        }
        compose.mainClock.advanceTimeBy(330)
        compose.runOnUiThread { second = true }
        compose.mainClock.advanceTimeBy(500)
        val a = first!!.value
        assertTrue("时钟没走", a > 0)
        assertEquals(a, later!!.value)
    }

    @Test
    fun inactiveSubtreeDoesNotAdvanceClock() {
        compose.mainClock.autoAdvance = false
        var clock: State<Long>? = null
        compose.setContent {
            ProvideIndicatorClock {
                CompositionLocalProvider(LocalIndicatorsActive provides false) {
                    clock = rememberIndicatorClock()
                }
            }
        }
        compose.mainClock.advanceTimeBy(500)
        assertEquals(0L, clock!!.value)
    }
}
