package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.MonotonicFrameClock
import com.dzshzx.zeta.ui.FixedMotion
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.yield
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class RevealProgressTest {
    private fun fresh(text: String) = graphemeEnds("", IntArray(0), text)

    @Test
    fun graphemesFollowBreakIterator() {
        assertArrayEquals(intArrayOf(1, 2, 4), fresh("ab😀"))
        assertArrayEquals(intArrayOf(1, 3), fresh("a\r\n"))
    }

    @Test
    fun appendedTextExtendsTheLastGrapheme() {
        val cases =
            listOf(
                "e" to "éx",
                "🇨" to "🇨🇳",
                "a\r" to "a\r\nb",
                "👩" to "👩‍💻 好",
                "先看一下" to "先看一下，改好了",
                "**粗" to "粗体",
                "🇨🇳🇨" to "🇨🇳🇨🇳",
                "ab" to "abc",
            )
        for ((old, new) in cases) {
            val incremental = graphemeEnds(old, fresh(old), new)
            assertArrayEquals("$old → $new", fresh(new), incremental)
        }
    }

    @Test
    fun inlineMathIsOneUnit() {
        val ends = fresh("看 \$x\$ 后")
        assertArrayEquals(intArrayOf(1, 2, 5, 6, 7), mergeAtoms(ends, listOf(2 until 5)))
        assertArrayEquals(ends, mergeAtoms(ends, emptyList()))
    }

    @Test
    fun graphemesBeforeTheCommonPrefixEndAreKept() {
        assertArrayEquals(
            intArrayOf(2, 4, 5, 6, 7),
            graphemeEnds("abcdef", intArrayOf(2, 4, 6), "abcdefg"),
        )
    }

    private class Target(override var ready: Boolean = true) : RevealTarget {
        override fun onRevealProgress() = Unit
    }

    private fun liveTracker(): Pair<RevealCoordinator, RevealTracker> {
        val coordinator = RevealCoordinator()
        coordinator.onResume("")
        coordinator.onDocumentShown("", coordinator.epoch, "")
        assertFalse(coordinator.catchingUp)
        val tracker = coordinator.tracker(0)
        tracker.attach(Target())
        return coordinator to tracker
    }

    @Test
    fun closingMathJumpsToItsEnd() {
        val (_, tracker) = liveTracker()
        tracker.setText("看 \$x\$ 后", emptyList())
        assertEquals(0f, tracker.revealed)
        tracker.advance(4f)
        tracker.setText("看 \$x\$ 后", listOf(2 until 5))
        assertEquals(3f, tracker.revealed)
        assertEquals(5, tracker.total)
    }

    @Test
    fun appendingKeepsRevealedUnits() {
        val (coordinator, tracker) = liveTracker()
        tracker.setText("先看", emptyList())
        tracker.advance(2f)
        tracker.setText("先看一下", emptyList())
        assertEquals(2f, tracker.revealed)
        assertFalse(coordinator.drained.value)
    }

    @Test
    fun listMarkerWaitsForFirstFullGrapheme() {
        val (coordinator, tracker) = liveTracker()
        tracker.setText("列表项", emptyList())
        tracker.advance(0.5f)
        assertFalse("不足一个整字素时列表记号不应提前亮起", coordinator.isStarted(0))
        tracker.advance(0.5f)
        assertTrue("首个整字素显现后列表记号同步亮起", coordinator.isStarted(0))
    }

    @Test
    fun newContentIsCompleteWhileCatchingUp() {
        val coordinator = RevealCoordinator()
        val tracker = coordinator.tracker(3)
        tracker.attach(Target())
        tracker.setText("一次显示完", emptyList())
        assertEquals(tracker.total.toFloat(), tracker.revealed)
        assertTrue(coordinator.drained.value)
        assertTrue(coordinator.isStarted(3))
    }

    @Test
    fun leavingTheScreenCountsAsRevealed() {
        val (coordinator, tracker) = liveTracker()
        val target = Target()
        tracker.attach(target)
        tracker.setText("还没显现", emptyList())
        assertFalse(coordinator.drained.value)
        assertFalse(coordinator.isStarted(0))
        tracker.detach(target)
        assertEquals(tracker.total.toFloat(), tracker.revealed)
        assertTrue(coordinator.drained.value)
        assertTrue("离屏回收后已标满进度，列表记号必须同步亮起", coordinator.isStarted(0))

        // 重新挂回且正文未变时，记号保持可见
        val reattached = Target()
        tracker.attach(reattached)
        tracker.setText("还没显现", emptyList())
        assertTrue("离屏重挂后列表记号仍保持可见", coordinator.isStarted(0))
    }

    @Test
    fun staleLayoutCallbackDoesNotEndCatchUp() {
        val coordinator = RevealCoordinator()
        coordinator.onResume("a")
        val before = coordinator.epoch
        coordinator.onPause()
        coordinator.onResume("ab")
        coordinator.onDocumentShown("ab", before, "ab")
        assertTrue(coordinator.catchingUp)
        coordinator.onDocumentShown("a", coordinator.epoch, "ab")
        assertTrue("没覆盖回来那一刻的内容", coordinator.catchingUp)
        coordinator.onDocumentShown("ab", coordinator.epoch, "abc")
        assertFalse(coordinator.catchingUp)
    }

    @Test
    fun durationFollowsTheAnimatorScale() {
        fun advancedIn(scale: Float): Float {
            val (coordinator, tracker) = liveTracker()
            coordinator.durationScale = scale
            tracker.setText("一".repeat(100), emptyList())
            coordinator.step(0.05f)
            return tracker.revealed
        }
        val normal = advancedIn(1f)
        assertTrue(normal > 0f)
        assertEquals(normal / 2f, advancedIn(2f), 1e-4f)
    }

    @Test
    fun zeroScaleShowsEverythingAtOnce() {
        val (coordinator, tracker) = liveTracker()
        coordinator.durationScale = 0f
        tracker.setText("系统关了动画", emptyList())
        assertEquals(tracker.total.toFloat(), tracker.revealed)
        assertTrue(coordinator.drained.value)
    }

    @Test
    fun frameLoopReadsTheScaleFromItsContext() = runBlocking {
        val (coordinator, tracker) = liveTracker()
        val loop = launch(FrameClock() + FixedMotion(0f)) { coordinator.run() }
        yield()
        tracker.setText("系统关了动画", emptyList())
        assertEquals(tracker.total.toFloat(), tracker.revealed)
        loop.cancel()
    }

    @Test
    fun frameLoopWaitsForLayoutInsteadOfSpinning() = runBlocking {
        val (coordinator, tracker) = liveTracker()
        val target = Target(ready = false)
        tracker.attach(target)
        val loop = launch(FrameClock() + FixedMotion(1f)) { coordinator.run() }
        tracker.setText("还没排版", emptyList())
        repeat(5) { yield() }
        assertEquals("没有能推进的积压", 0f, coordinator.readyBacklog())
        assertFalse("字还没显现，不算显现完", coordinator.drained.value)
        target.ready = true
        tracker.layout = null
        withTimeout(5_000) { coordinator.drained.first { it } }
        assertEquals(tracker.total.toFloat(), tracker.revealed)
        loop.cancel()
    }

    private class FrameClock : MonotonicFrameClock {
        private var now = 0L

        override suspend fun <R> withFrameNanos(onFrame: (frameTimeNanos: Long) -> R): R {
            now += 50_000_000L
            return onFrame(now)
        }
    }
}
