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
        // 中枢子进程意外退出后 Zeta 自己结束进程、root 按进程号结束、强行停止、更新安装、读不到说明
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
