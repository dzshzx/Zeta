package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.MonotonicFrameClock
import androidx.compose.ui.MotionDurationScale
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

/** 逐字显现的进度：字素边界的增量计算、行内公式合成一个单位、文字变化后进度怎么接上。 */
class RevealProgressTest {
    private fun fresh(text: String) = graphemeEnds("", IntArray(0), text)

    @Test
    fun graphemesFollowBreakIterator() {
        assertArrayEquals(intArrayOf(1, 2, 4), fresh("ab😀"))
        assertArrayEquals(intArrayOf(1, 3), fresh("a\r\n"))
    }

    /** 只追加时增量计算，结果和从头算一样；组合字符、旗帜、CRLF 会把最后一个旧字素延长。 */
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
        // "看 $x$ 后"：公式占 [2, 5)
        val ends = fresh("看 \$x\$ 后")
        assertArrayEquals(intArrayOf(1, 2, 5, 6, 7), mergeAtoms(ends, listOf(2 until 5)))
        assertArrayEquals(ends, mergeAtoms(ends, emptyList()))
    }

    /** 结束处在公共前缀以内的字素原样保留，前缀末尾所在的字素和之后的重算。 */
    @Test
    fun graphemesBeforeTheCommonPrefixEndAreKept() {
        // 旧边界 2、4 是假的（真按字素应是 1…6）：结束处在公共前缀 "abcdef" 以内、不在末尾的原样留下，证明没有重算；从 4 起重算
        assertArrayEquals(
            intArrayOf(2, 4, 5, 6, 7),
            graphemeEnds("abcdef", intArrayOf(2, 4, 6), "abcdefg"),
        )
    }

    private class Target(override var ready: Boolean = true) : RevealTarget {
        override fun onRevealProgress() = Unit
    }

    /** 不在追平状态、挂在界面上的一份进度。 */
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
        // 显现到 "看 $x" 时公式闭合成一个单位：跳到公式结束处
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
        tracker.detach(target)
        assertEquals(tracker.total.toFloat(), tracker.revealed)
        assertTrue(coordinator.drained.value)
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

    /** 倍率不为 0 时显现时长按倍率缩放：倍率 2 时同样的时间只推进一半。 */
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

    /** 倍率为 0：新到的字直接全部显示，没有积压。 */
    @Test
    fun zeroScaleShowsEverythingAtOnce() {
        val (coordinator, tracker) = liveTracker()
        coordinator.durationScale = 0f
        tracker.setText("系统关了动画", emptyList())
        assertEquals(tracker.total.toFloat(), tracker.revealed)
        assertTrue(coordinator.drained.value)
    }

    /** 帧循环从协程上下文读倍率：在倍率为 0 的上下文里跑，到达的内容不经帧推进就全部显示。 */
    @Test
    fun frameLoopReadsTheScaleFromItsContext() = runBlocking {
        val (coordinator, tracker) = liveTracker()
        val loop = launch(FrameClock() + Motion(0f)) { coordinator.run() }
        yield()
        tracker.setText("系统关了动画", emptyList())
        assertEquals(tracker.total.toFloat(), tracker.revealed)
        loop.cancel()
    }

    /** 还没排好版的块不算能推进的积压：帧循环停下等它，排好版时被叫醒再接着显现。 */
    @Test
    fun frameLoopWaitsForLayoutInsteadOfSpinning() = runBlocking {
        val (coordinator, tracker) = liveTracker()
        val target = Target(ready = false)
        tracker.attach(target)
        val loop = launch(FrameClock() + Motion(1f)) { coordinator.run() }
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

    /** 每次请求立即给出下一帧（每帧 50 ms）的时钟。 */
    private class FrameClock : MonotonicFrameClock {
        private var now = 0L

        override suspend fun <R> withFrameNanos(onFrame: (frameTimeNanos: Long) -> R): R {
            now += 50_000_000L
            return onFrame(now)
        }
    }

    private class Motion(override val scaleFactor: Float) : MotionDurationScale
}
