package com.dzshzx.zeta.core

import android.app.ApplicationExitInfo
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SwipedAwayTest {
    @Test
    fun swipeFromRecentsCounts() {
        // Xiaomi 17（HyperOS）划掉正式版后 dumpsys activity exit-info 记的：reason=13
        // (OTHER)、description=SwipeUpClean
        assertTrue(SwipedAway.matches(ApplicationExitInfo.REASON_OTHER, "SwipeUpClean"))
    }

    @Test
    fun otherExitsRecoverAsBefore() {
        assertFalse(SwipedAway.matches(ApplicationExitInfo.REASON_SIGNALED, null))
        assertFalse(
            SwipedAway.matches(ApplicationExitInfo.REASON_USER_REQUESTED, "stop com.dzshzx.zeta"),
        )
        assertFalse(SwipedAway.matches(ApplicationExitInfo.REASON_USER_REQUESTED, "remove task"))
        assertFalse(SwipedAway.matches(ApplicationExitInfo.REASON_PACKAGE_UPDATED, "SwipeUpClean"))
        assertFalse(SwipedAway.matches(ApplicationExitInfo.REASON_OTHER, null))
        assertFalse(SwipedAway.matches(ApplicationExitInfo.REASON_LOW_MEMORY, null))
    }
}
