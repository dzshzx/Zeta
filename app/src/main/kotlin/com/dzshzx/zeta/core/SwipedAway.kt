package com.dzshzx.zeta.core

import android.app.ActivityManager
import android.app.ApplicationExitInfo
import android.content.Context

/**
 * 上一个 Zeta 进程是不是被用户从最近任务里划掉的（HyperOS；原生 Android
 * 划掉时不结束绑着无障碍服务的进程，没有这回事）。划掉后系统因为绑着数字助理、无障碍、通知使用权，约一秒就把进程重新拉起；
 * 这样拉起的进程不主动起中枢（不连远程主机、不发进度和完成的通知），等用户再打开界面或有事明确要 Zeta 做（定时任务、通知触发、数字助理、 手机工具调用）时才起，见
 * [AndroidHubPlatform.whenHubCreated]。别的原因退出的（中枢子进程意外退出、系统回收）照常马上恢复。
 */
internal object SwipedAway {
    /** HyperOS 划掉时的退出原因：系统记成「其他」，说明是这个词（Xiaomi 17 实测）。 */
    private const val HYPEROS_SWIPE = "SwipeUpClean"

    fun matches(reason: Int, description: String?): Boolean =
        reason == ApplicationExitInfo.REASON_OTHER && description == HYPEROS_SWIPE

    /** 系统记的最近一次退出是不是划掉；读不到时当作不是。 */
    fun lastExit(context: Context): Boolean = runCatching {
        context
            .getSystemService(ActivityManager::class.java)
            .getHistoricalProcessExitReasons(context.packageName, 0, 1)
            .firstOrNull()
            ?.let { matches(it.reason, it.description) } ?: false
    }
        .getOrDefault(false)
}
