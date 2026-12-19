package com.dzshzx.zeta.core

import android.Manifest
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.pm.PackageManager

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
    private val generations = HashMap<Key, Long>()
    private var nextGeneration = 0L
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
        val key = Key(entry.tag, entry.id)
        synchronized(lock) {
            appContext = app
            pending[key] = entry
            generations[key] = ++nextGeneration
        }
        ScreenLock.attach(app, ScreenLock.OWNER_LOCK_REDACTED, lockListener)
        synchronized(lock) {
            if (pending.isEmpty()) {
                clearIfEmptyLocked()
                return
            }
        }
        if (!ScreenLock.locked.value) {
            restoreActiveOnUnlock()
        }
    }

    fun remove(tag: String?, id: Int) {
        val key = Key(tag, id)
        synchronized(lock) {
            pending.remove(key)
            generations.remove(key)
            nextGeneration++
            clearIfEmptyLocked()
        }
    }

    fun removeAllById(id: Int) {
        synchronized(lock) {
            val it = pending.keys.iterator()
            while (it.hasNext()) {
                if (it.next().id == id) it.remove()
            }
            val genIt = generations.keys.iterator()
            while (genIt.hasNext()) {
                if (genIt.next().id == id) {
                    genIt.remove()
                    nextGeneration++
                }
            }
            clearIfEmptyLocked()
        }
    }

    private fun clearIfEmptyLocked() {
        if (pending.isEmpty()) {
            appContext = null
            ScreenLock.detach(ScreenLock.OWNER_LOCK_REDACTED)
        }
    }

    internal fun restoreActiveOnUnlock() {
        val (context, entries) =
            synchronized(lock) {
                if (pending.isEmpty() || ScreenLock.locked.value) return
                val ctx = appContext ?: return
                val snapshot =
                    pending.entries.map { (key, entry) -> entry to (generations[key] ?: 0L) }
                pending.clear()
                clearIfEmptyLocked()
                ctx to snapshot
            }
        if (
            context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) !=
                PackageManager.PERMISSION_GRANTED
        ) {
            synchronized(lock) {
                for ((entry, gen) in entries) {
                    val key = Key(entry.tag, entry.id)
                    if (generations[key] == gen) generations.remove(key)
                }
            }
            return
        }
        val manager = context.getSystemService(NotificationManager::class.java)
        val active = manager.activeNotifications.mapTo(HashSet()) { Key(it.tag, it.id) }
        for ((entry, gen) in entries) {
            val key = Key(entry.tag, entry.id)
            if (key !in active) {
                synchronized(lock) {
                    if (generations[key] == gen) generations.remove(key)
                }
                continue
            }
            if (manager.getNotificationChannel(entry.channel) == null) {
                Notifier.ensureChannels(context)
            }
            val restored =
                Notifier.buildAlertNotification(
                    context = context,
                    channel = entry.channel,
                    title = entry.title,
                    text = entry.text,
                    open = entry.open,
                    bigText = entry.bigText,
                    silent = true,
                    lockPrivacy = entry.lockPrivacy,
                    redactForLock = false,
                    onlyAlertOnce = true,
                )
            synchronized(lock) {
                if (!ScreenLock.locked.value && generations[key] == gen) {
                    manager.notify(entry.tag, entry.id, restored)
                }
                if (generations[key] == gen) {
                    generations.remove(key)
                }
            }
        }
    }

    internal fun resetForTest() {
        synchronized(lock) {
            pending.clear()
            generations.clear()
            nextGeneration++
            appContext = null
            ScreenLock.detach(ScreenLock.OWNER_LOCK_REDACTED)
        }
    }
}
