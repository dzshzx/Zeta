package com.dzshzx.zeta.core

import android.app.Notification
import android.app.NotificationManager
import android.content.Context
import android.graphics.drawable.Icon
import android.os.Build
import com.dzshzx.zeta.R

/**
 * Android 16+（API 36+）非小米设备的官方 Live Updates 适配层。
 *
 * 这是全仓唯一允许调用 `setRequestPromotedOngoing` 的源码文件（由 `scripts/source-rules.sh` 守门）； 调用方必须先经
 * [NotificationTrackPolicy.resolve] 确认进入 [NotificationTrack.ANDROID_LIVE_UPDATE] 后才可调用， 保证 HyperOS
 * / MIUI 设备零回归。
 */
internal object LiveUpdateAdapter {
    /** Android 16 状态栏芯片短文本上限（过长会被系统省略或拒晋升）。 */
    const val MAX_SHORT_CRITICAL_CHARS = 7

    private const val PROGRESS_FULL = 100

    fun canPostPromoted(context: Context): Boolean {
        if (Build.VERSION.SDK_INT < NotificationTrackPolicy.MIN_LIVE_UPDATE_SDK) return false
        return runCatching {
                context
                    .getSystemService(NotificationManager::class.java)
                    ?.canPostPromotedNotifications() == true
            }
            .getOrDefault(false)
    }

    fun shortChipText(raw: String): String = LiveUpdate.safeTruncate(raw, MAX_SHORT_CRITICAL_CHARS)

    /** 将进行中状态渲染为 Android 16+ 官方 `Notification.ProgressStyle` Live Update。 */
    fun applyProgress(context: Context, builder: Notification.Builder, live: LiveStatus) {
        if (Build.VERSION.SDK_INT < NotificationTrackPolicy.MIN_LIVE_UPDATE_SDK) return
        builder.setRequestPromotedOngoing(true)
        builder.setShortCriticalText(shortChipText(live.short))
        val style =
            Notification.ProgressStyle()
                .setStyledByProgress(true)
                .setProgressTrackerIcon(Icon.createWithResource(context, R.drawable.ic_island_icon))
                .addProgressSegment(Notification.ProgressStyle.Segment(PROGRESS_FULL))
        if (live.kind.needsUser) {
            style.setProgressIndeterminate(false).setProgress(PROGRESS_FULL)
        } else {
            style.setProgressIndeterminate(true)
        }
        builder.setStyle(style)
    }

    /**
     * 将等待用户确认/回答状态渲染为 Android 16+ 官方 Live Update：
     * - 有 `focus.detail` 时保留 `Notification.BigTextStyle`（AOSP 16/17 官方支持 `BigTextStyle` +
     *   `setRequestPromotedOngoing(true)` + `setShortCriticalText`），绝不丢失待确认命令详情；
     * - 无详情时回退确定态 `Notification.ProgressStyle`。
     */
    fun applyWaiting(context: Context, builder: Notification.Builder, focus: AgentFocus.Waiting) {
        if (Build.VERSION.SDK_INT < NotificationTrackPolicy.MIN_LIVE_UPDATE_SDK) return
        builder.setRequestPromotedOngoing(true)
        builder.setShortCriticalText(shortChipText(focus.short))
        if (focus.detail.isNotBlank()) {
            builder.setStyle(Notification.BigTextStyle().bigText(focus.detail))
            return
        }
        val style =
            Notification.ProgressStyle()
                .setStyledByProgress(true)
                .setProgressTrackerIcon(Icon.createWithResource(context, R.drawable.ic_island_icon))
                .addProgressSegment(Notification.ProgressStyle.Segment(PROGRESS_FULL))
                .setProgressIndeterminate(false)
                .setProgress(PROGRESS_FULL)
        builder.setStyle(style)
    }
}
