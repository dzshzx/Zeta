package com.dzshzx.zeta.core

import android.app.ActivityManager
import android.app.ApplicationExitInfo
import android.content.Context
import android.os.SystemClock
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic

/**
 * 上一个 Zeta 进程是不是被用户从最近任务里划掉的。是的话，被系统重新拉起的进程不主动起中枢，来由和恢复的时机见 docs/core.md「Android
 * 共用中枢」里「从最近任务划掉之后」一条。
 */
internal object SwipedAway {
    /** HyperOS 划掉时的退出原因：系统记成「其他」，说明是这个词（Xiaomi 17 实测）。 */
    private const val HYPEROS_SWIPE = "SwipeUpClean"

    fun matches(reason: Int, description: String?): Boolean =
        reason == ApplicationExitInfo.REASON_OTHER && description == HYPEROS_SWIPE

    /**
     * 系统记的最近一次退出是不是划掉；读不到时当作不是。这份记录重启后还在，开机前的不算：开机后拉起的进程照常起中枢。「其他」类里认不出的说明记进运行日志：系统换了说法时从那里看得出来。
     */
    fun lastExit(context: Context): Boolean = runCatching {
        val last =
            context
                .getSystemService(ActivityManager::class.java)
                .getHistoricalProcessExitReasons(context.packageName, 0, 1)
                .firstOrNull() ?: return false
        if (last.timestamp < System.currentTimeMillis() - SystemClock.elapsedRealtime())
            return false
        val swiped = matches(last.reason, last.description)
        if (!swiped && last.reason == ApplicationExitInfo.REASON_OTHER)
            DiagLog.info(DiagTopic.App, "上次退出的原因是「其他」（${last.description}），不当作从最近任务划掉")
        swiped
    }
        .getOrDefault(false)
}
