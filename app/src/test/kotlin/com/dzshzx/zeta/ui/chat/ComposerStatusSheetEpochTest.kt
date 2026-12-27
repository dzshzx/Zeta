package com.dzshzx.zeta.ui.chat

import org.junit.Assert.assertEquals
import org.junit.Test

class ComposerStatusSheetEpochTest {
    @Test
    fun incrementsOnlyOnFalseToTrueAndIsIdempotentBeforeCommit() {
        val tracker = StatusSheetOpenEpoch(initialShow = false)
        assertEquals(0, tracker.currentEpoch(false))
        tracker.commit(false)

        // 组合重跑未提交前读取同一边沿应保持幂等，不重复递增
        assertEquals(1, tracker.currentEpoch(true))
        assertEquals(1, tracker.currentEpoch(true))
        tracker.commit(true)
        assertEquals(1, tracker.currentEpoch(true))

        // 退场（true -> false）与关闭态保持（false -> false）均不得递增 openEpoch
        assertEquals(1, tracker.currentEpoch(false))
        tracker.commit(false)
        assertEquals(1, tracker.currentEpoch(false))
        tracker.commit(false)

        // 再次打开（false -> true）递增至 2
        assertEquals(2, tracker.currentEpoch(true))
        tracker.commit(true)
        assertEquals(2, tracker.currentEpoch(true))
    }

    @Test
    fun startsAtZeroWhenInitiallyShownAndIncrementsOnReopen() {
        val tracker = StatusSheetOpenEpoch(initialShow = true)
        assertEquals(0, tracker.currentEpoch(true))
        tracker.commit(true)

        assertEquals(0, tracker.currentEpoch(false))
        tracker.commit(false)

        assertEquals(1, tracker.currentEpoch(true))
        tracker.commit(true)
    }
}
