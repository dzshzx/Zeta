package com.dzshzx.zeta.core

import android.Manifest
import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.pm.PackageManager
import com.dzshzx.zeta.R

/**
 * 锁屏期间发出的 `ID_ALERT` / `ID_SCHEDULE` 通知登记表（U8=A）： 锁屏态以脱敏主体且 `bigText = null` 发出通知，并在本表登记原始载荷；
 * 解锁时先核对 `NotificationManager.activeNotifications` 中该 `(tag, id)` 仍在列，
 * 仅对未被用户滑掉的通知静默还原明文（绝不复活已滑掉或已取消的通知）。
 */
internal object LockRedactedNoticeRegistry {
    private data class Key(val tag: String?, val id: Int)

    internal data class Pending(
        val tag: String?,
        val id: Int,
        val title: String,
        val text: String,
        val open: PendingIntent,
        val bigText: String?,
        val channel: String,
        val lockPrivacy: LockPrivacy,
    )

    private val lock = Any()
    private val pending = LinkedHashMap<Key, Pending>()
    private var appContext: Context? = null

    private val lockListener =
        object : ScreenLock.Listener {
            override fun onLockedChanged(locked: Boolean) {
                if (!locked) restoreActiveOnUnlock()
            }

            override fun onUnlocked() {
                restoreActiveOnUnlock()
            }
        }

    fun supports(id: Int): Boolean = id == Notifier.ID_ALERT || id == Notifier.ID_SCHEDULE

    fun record(context: Context, entry: Pending) {
        val app = context.applicationContext ?: context
        synchronized(lock) {
            appContext = app
            pending[Key(entry.tag, entry.id)] = entry
        }
        ScreenLock.attach(app, ScreenLock.OWNER_LOCK_REDACTED, lockListener)
        synchronized(lock) {
            if (pending.isEmpty()) {
                ScreenLock.detach(ScreenLock.OWNER_LOCK_REDACTED)
                return
            }
        }
        if (!ScreenLock.locked.value) {
            restoreActiveOnUnlock()
        }
    }

    fun remove(tag: String?, id: Int) {
        synchronized(lock) {
            pending.remove(Key(tag, id))
            if (pending.isEmpty()) {
                appContext = null
                ScreenLock.detach(ScreenLock.OWNER_LOCK_REDACTED)
            }
        }
    }

    fun removeAllById(id: Int) {
        synchronized(lock) {
            val it = pending.keys.iterator()
            while (it.hasNext()) {
                if (it.next().id == id) it.remove()
            }
            if (pending.isEmpty()) {
                appContext = null
                ScreenLock.detach(ScreenLock.OWNER_LOCK_REDACTED)
            }
        }
    }

    internal fun restoreActiveOnUnlock() {
        val (context, entries) =
            synchronized(lock) {
                if (pending.isEmpty() || ScreenLock.locked.value) return
                val ctx = appContext ?: return
                val snapshot = pending.values.toList()
                pending.clear()
                appContext = null
                ScreenLock.detach(ScreenLock.OWNER_LOCK_REDACTED)
                ctx to snapshot
            }
        if (
            context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) !=
                PackageManager.PERMISSION_GRANTED
        ) {
            return
        }
        val manager = context.getSystemService(NotificationManager::class.java)
        val active = manager.activeNotifications.mapTo(HashSet()) { Key(it.tag, it.id) }
        for (entry in entries) {
            if (Key(entry.tag, entry.id) !in active) continue
            if (manager.getNotificationChannel(entry.channel) == null) {
                Notifier.ensureChannels(context)
            }
            val restored =
                Notification.Builder(context, entry.channel)
                    .setSmallIcon(R.drawable.ic_stat_zeta)
                    .setContentTitle(AppVariant.current.notificationTitle(entry.title))
                    .setContentText(entry.text)
                    .apply {
                        if (!entry.bigText.isNullOrBlank()) {
                            setStyle(Notification.BigTextStyle().bigText(entry.bigText))
                        }
                    }
                    .setVisibility(Notification.VISIBILITY_PRIVATE)
                    .setPublicVersion(
                        Notifier.publicNotification(
                            context = context,
                            channel = entry.channel,
                            title = entry.lockPrivacy.title,
                            text = entry.lockPrivacy.text,
                            open = entry.open,
                            silent = true,
                        ),
                    )
                    .setOnlyAlertOnce(true)
                    .applySilent(true)
                    .setContentIntent(entry.open)
                    .setAutoCancel(true)
                    .build()
            manager.notify(entry.tag, entry.id, restored)
        }
    }

    internal fun resetForTest() {
        synchronized(lock) {
            pending.clear()
            appContext = null
            ScreenLock.detach(ScreenLock.OWNER_LOCK_REDACTED)
        }
    }
}
