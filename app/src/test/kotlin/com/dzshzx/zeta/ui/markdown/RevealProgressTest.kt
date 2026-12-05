package com.dzshzx.zeta.ui.markdown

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

    private class Target : RevealTarget {
        override val ready = true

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
}
