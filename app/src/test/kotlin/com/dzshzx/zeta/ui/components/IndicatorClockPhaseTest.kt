package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.dzshzx.zeta.ui.ComposeUiTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class IndicatorClockPhaseTest : ComposeUiTest(motionScale = 1f) {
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
    fun slowOnlyRunsAtTenFpsAndDropsBackAfterFastLeaves() {
        compose.mainClock.autoAdvance = false
        var showFast by mutableStateOf(false)
        var slow: State<Long>? = null
        var fast: State<Long>? = null
        compose.setContent {
            ProvideIndicatorClock {
                slow = rememberIndicatorClock(IndicatorPace.Slow)
                if (showFast) fast = rememberIndicatorClock(IndicatorPace.Fast)
            }
        }
        compose.mainClock.advanceTimeByFrame()

        val slowOnlyTicks = sampleDistinctValues(frames = 32) { slow!!.value }
        assertTrue("纯慢提示应持续推进：$slowOnlyTicks", slowOnlyTicks.size >= 4)
        assertTrue(
            "纯慢提示每步应约 100 ms（10 fps），实际：$slowOnlyTicks",
            slowOnlyTicks.zipWithNext { a, b -> b - a }.all { it in 84L..116L },
        )

        compose.runOnUiThread { showFast = true }
        compose.mainClock.advanceTimeBy(112L)
        compose.waitForIdle()
        val slowState = checkNotNull(slow)
        val fastState = checkNotNull(fast)
        val mixedFast = mutableListOf<Long>()
        val mixedSlow = mutableListOf<Long>()
        var lastFast = fastState.value
        var lastSlow = slowState.value
        repeat(32) {
            compose.mainClock.advanceTimeByFrame()
            val f = fastState.value
            val s = slowState.value
            if (f != lastFast) {
                mixedFast.add(f)
                lastFast = f
            }
            if (s != lastSlow) {
                mixedSlow.add(s)
                lastSlow = s
                assertEquals("慢提示更新必须与快提示严格同帧同相", f, s)
            }
        }
        assertTrue("快提示应持续推进：$mixedFast", mixedFast.size >= 8)
        assertTrue(
            "快提示每步应约 50 ms（20 fps），实际：$mixedFast",
            mixedFast.zipWithNext { a, b -> b - a }.all { it in 34L..66L },
        )
        assertTrue("快慢同屏时慢提示应持续推进：$mixedSlow", mixedSlow.size >= 4)
        assertTrue(
            "快慢同屏时慢提示仍保持约 100 ms 一步（10 fps），实际：$mixedSlow",
            mixedSlow.zipWithNext { a, b -> b - a }.all { it in 84L..116L },
        )
        assertTrue("慢提示的每一次时间戳都应落在快提示的同相帧上", mixedFast.containsAll(mixedSlow))

        compose.runOnUiThread { showFast = false }
        compose.mainClock.advanceTimeBy(112L)
        compose.waitForIdle()
        val afterFastLeaves = sampleDistinctValues(frames = 32) { slowState.value }
        assertTrue("快提示退场后慢提示应继续推进：$afterFastLeaves", afterFastLeaves.size >= 4)
        assertTrue(
            "快提示退场后应回落到约 100 ms 一步（10 fps），实际：$afterFastLeaves",
            afterFastLeaves.zipWithNext { a, b -> b - a }.all { it in 84L..116L },
        )
    }

    @Test
    fun inactiveSubtreeDoesNotAdvanceClock() {
        compose.mainClock.autoAdvance = false
        var slow: State<Long>? = null
        var fast: State<Long>? = null
        compose.setContent {
            ProvideIndicatorClock {
                CompositionLocalProvider(LocalIndicatorsActive provides false) {
                    slow = rememberIndicatorClock(IndicatorPace.Slow)
                    fast = rememberIndicatorClock(IndicatorPace.Fast)
                }
            }
        }
        compose.mainClock.advanceTimeBy(500)
        assertEquals(0L, slow!!.value)
        assertEquals(0L, fast!!.value)
    }

    @Test
    fun sharedNowPauseUnderInactiveSubtreeAndSyncsMultipleCallers() {
        compose.mainClock.autoAdvance = false
        var active by mutableStateOf(true)
        var first = 0L
        var second = 0L
        compose.setContent {
            ProvideIndicatorClock {
                CompositionLocalProvider(LocalIndicatorsActive provides active) {
                    first = rememberNow()
                    second = rememberNow()
                }
            }
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertEquals("同窗口多处 rememberNow 应读取同一共享时间戳", first, second)

        active = false
        compose.mainClock.advanceTimeBy(1_500)
        compose.waitForIdle()
        val pausedFirst = first
        compose.mainClock.advanceTimeBy(2_000)
        compose.waitForIdle()
        assertEquals("LocalIndicatorsActive 为 false 时 rememberNow 不应继续推进", pausedFirst, first)

        active = true
        compose.mainClock.advanceTimeBy(1_500)
        compose.waitForIdle()
        val resumedFirst = first
        assertTrue("恢复后时间不应倒退", resumedFirst >= pausedFirst)
        active = false
        compose.mainClock.advanceTimeBy(500)
        compose.waitForIdle()
        assertEquals("二次暂停应冻结在最新时间而不倒退", resumedFirst, first)
    }

    @Test
    fun lifecycleStopFreezesClockAndResumeRestartsIt() {
        compose.mainClock.autoAdvance = false
        val owner =
            object : LifecycleOwner {
                val registry =
                    LifecycleRegistry.createUnsafe(this).apply {
                        currentState = Lifecycle.State.RESUMED
                    }
                override val lifecycle: Lifecycle
                    get() = registry
            }
        var fast: State<Long>? = null
        compose.setContent {
            CompositionLocalProvider(LocalLifecycleOwner provides owner) {
                ProvideIndicatorClock { fast = rememberIndicatorClock(IndicatorPace.Fast) }
            }
        }
        compose.mainClock.advanceTimeBy(300)
        val whileVisible = fast!!.value
        assertTrue("前台应推进时钟", whileVisible > 0L)

        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        compose.waitForIdle()
        val atStop = fast!!.value
        compose.mainClock.advanceTimeBy(600)
        assertEquals("退到后台后时钟应停止推进", atStop, fast!!.value)

        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.RESUMED }
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(300)
        assertTrue("回到前台后时钟应恢复推进", fast!!.value > atStop)
    }

    private fun sampleDistinctValues(frames: Int, read: () -> Long): List<Long> {
        val values = mutableListOf<Long>()
        var last = read()
        repeat(frames) {
            compose.mainClock.advanceTimeByFrame()
            val current = read()
            if (current != last) {
                values.add(current)
                last = current
            }
        }
        return values
    }
}
