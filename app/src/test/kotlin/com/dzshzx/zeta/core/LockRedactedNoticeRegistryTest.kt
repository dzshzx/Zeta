package com.dzshzx.zeta.core

import android.Manifest
import android.app.Application
import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.ContextWrapper
import android.content.Intent
import android.content.pm.PackageManager
import android.os.PowerManager
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class LockRedactedNoticeRegistryTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val manager by lazy { app.getSystemService(NotificationManager::class.java) }
    private val power by lazy { shadowOf(app.getSystemService(PowerManager::class.java)) }

    @Before
    fun setUp() {
        LockRedactedNoticeRegistry.resetForTest()
        ScreenLock.resetForTest()
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        Notifier.ensureChannels(app)
        manager.cancelAll()
        power.setIsInteractive(true)
        ScreenLock.refresh(app)
    }

    @After
    fun tearDown() {
        LockRedactedNoticeRegistry.resetForTest()
        ScreenLock.resetForTest()
        manager.cancelAll()
    }

    private fun setLocked(locked: Boolean) {
        power.setIsInteractive(!locked)
        ScreenLock.refresh(app)
    }

    private fun entry(
        tag: String = "t1",
        id: Int = Notifier.ID_ALERT,
        title: String = "明文标题",
        text: String = "明文正文",
    ): LockRedactedNoticeRegistry.Pending =
        LockRedactedNoticeRegistry.Pending(
            tag = tag,
            id = id,
            title = title,
            text = text,
            open =
                PendingIntent.getActivity(
                    app,
                    0,
                    Intent(),
                    PendingIntent.FLAG_IMMUTABLE,
                ),
            bigText = null,
            channel = Notifier.CHANNEL_ALERT,
            lockPrivacy = LockPrivacy.alert(),
        )

    private fun postActive(tag: String, id: Int, title: String) {
        val n =
            Notification.Builder(app, Notifier.CHANNEL_ALERT)
                .setSmallIcon(android.R.drawable.ic_dialog_info)
                .setContentTitle(title)
                .build()
        manager.notify(tag, id, n)
    }

    private fun titleOf(tag: String): String? =
        manager.activeNotifications
            .single { it.tag == tag }
            .notification
            .extras
            .getCharSequence(Notification.EXTRA_TITLE)
            ?.toString()

    private fun hookContext(onPermissionCheck: () -> Unit): ContextWrapper =
        object : ContextWrapper(app) {
            override fun getApplicationContext() = this

            override fun checkSelfPermission(permission: String): Int {
                onPermissionCheck()
                return PackageManager.PERMISSION_GRANTED
            }
        }

    @Test
    fun staleSnapshotIsDroppedWhenRemovedReplacedOrRelockedBeforeNotify() {
        // 1. 快照取出后、notify 前被 remove：不得复活明文
        setLocked(true)
        postActive("t1", Notifier.ID_ALERT, "脱敏占位")
        val ctxRemove = hookContext { LockRedactedNoticeRegistry.remove("t1", Notifier.ID_ALERT) }
        LockRedactedNoticeRegistry.record(ctxRemove, entry(tag = "t1", title = "旧明文"))
        setLocked(false)
        assertEquals("脱敏占位", titleOf("t1"))

        // 2. 快照取出后、notify 前被新 record 替换：旧快照不得覆盖新条目
        setLocked(true)
        postActive("t2", Notifier.ID_ALERT, "脱敏占位2")
        var replaced = false
        val ctxReplace = hookContext {
            if (!replaced) {
                replaced = true
                LockRedactedNoticeRegistry.record(app, entry(tag = "t2", title = "新明文2"))
            }
        }
        LockRedactedNoticeRegistry.record(ctxReplace, entry(tag = "t2", title = "旧明文2"))
        setLocked(false)
        assertEquals(AppVariant.current.notificationTitle("新明文2"), titleOf("t2"))

        // 3. 快照取出后、notify 前被 removeAllById：不得写回明文
        setLocked(true)
        postActive("t3", Notifier.ID_SCHEDULE, "脱敏占位3")
        val ctxRemoveAll = hookContext {
            LockRedactedNoticeRegistry.removeAllById(Notifier.ID_SCHEDULE)
        }
        LockRedactedNoticeRegistry.record(
            ctxRemoveAll,
            entry(tag = "t3", id = Notifier.ID_SCHEDULE, title = "旧明文3"),
        )
        setLocked(false)
        assertEquals("脱敏占位3", titleOf("t3"))

        // 4. 快照取出后、notify 前重新锁屏：不得在锁屏态写回明文
        setLocked(true)
        postActive("t4", Notifier.ID_ALERT, "脱敏占位4")
        val ctxRelock = hookContext { setLocked(true) }
        LockRedactedNoticeRegistry.record(ctxRelock, entry(tag = "t4", title = "敏感明文4"))
        setLocked(false)
        assertTrue(ScreenLock.locked.value)
        assertEquals("脱敏占位4", titleOf("t4"))

        // 5. 正常解锁还原明文
        setLocked(true)
        postActive("t5", Notifier.ID_ALERT, "脱敏占位5")
        LockRedactedNoticeRegistry.record(app, entry(tag = "t5", title = "正常明文5"))
        setLocked(false)
        assertEquals(AppVariant.current.notificationTitle("正常明文5"), titleOf("t5"))
    }
}
