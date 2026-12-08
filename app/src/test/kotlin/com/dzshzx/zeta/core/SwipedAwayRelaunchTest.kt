package com.dzshzx.zeta.core

import android.app.ActivityManager
import android.app.Application
import android.app.ApplicationExitInfo
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import org.junit.After
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowActivityManager.ApplicationExitInfoBuilder

/**
 * HyperOS 上从最近任务划掉 Zeta：系统结束进程，记的退出原因是「其他」、说明 SwipeUpClean（Xiaomi 17 实测，93897985），约一秒后因为绑着
 * 助理、无障碍、通知使用权又把进程拉起来。这时无障碍服务连上不为悬浮层起中枢（起了就连远程主机、发通知，划掉等于没划）；别的原因退出的照常起。 这里用 Robolectric 的
 * ActivityManager 摆出系统记的退出原因（[SwipedAway.lastExit] 读的就是它），真机上划掉的样子见手动核对。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SwipedAwayRelaunchTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private var service: ZetaAccessibilityService? = null

    @Before
    fun noRuntimeYet() {
        ZetaRuntime.setForTest(null)
    }

    @After
    fun disconnect() {
        service?.onUnbind(null)
        ZetaRuntime.ifCreated()?.host?.shutdown()
        ZetaRuntime.setForTest(null)
    }

    /** 系统记下的最近一次退出：原因 [reason]、说明 [description]，开机以后的。 */
    private fun lastExit(reason: Int, description: String?) =
        shadowOf(app.getSystemService(ActivityManager::class.java))
            .addApplicationExitInfo(
                ApplicationExitInfoBuilder.newBuilder()
                    .setProcessName(app.packageName)
                    .setReason(reason)
                    .setDescription(description)
                    .setTimestamp(System.currentTimeMillis())
                    .build(),
            )

    /** 系统把无障碍服务连上（被拉起的进程里还没有中枢）。 */
    private fun connect() {
        val created = Robolectric.buildService(ZetaAccessibilityService::class.java).create().get()
        service = created
        ZetaAccessibilityService::class
            .java
            .getDeclaredMethod("onServiceConnected")
            .apply { isAccessible = true }
            .invoke(created)
        shadowOf(Looper.getMainLooper()).idle()
    }

    @Test
    fun swipedFromRecentsDoesNotStartTheRuntime() {
        lastExit(ApplicationExitInfo.REASON_OTHER, "SwipeUpClean")
        assertTrue(SwipedAway.lastExit(app))
        connect()
        assertNull("划掉后被拉起：不为悬浮层起中枢", ZetaRuntime.ifCreated())
    }

    @Test
    fun otherExitsStartTheRuntimeAsBefore() {
        // 中枢子进程意外退出后 Zeta 跟着退出、被系统拉起：照常起
        lastExit(ApplicationExitInfo.REASON_SIGNALED, null)
        assertFalse(SwipedAway.lastExit(app))
        connect()
        assertNotNull("别的原因退出：照常起中枢挂悬浮层", ZetaRuntime.ifCreated())
    }

    @Test
    fun beforeBootDoesNotCount() {
        shadowOf(app.getSystemService(ActivityManager::class.java))
            .addApplicationExitInfo(
                ApplicationExitInfoBuilder.newBuilder()
                    .setProcessName(app.packageName)
                    .setReason(ApplicationExitInfo.REASON_OTHER)
                    .setDescription("SwipeUpClean")
                    .setTimestamp(0)
                    .build(),
            )
        assertFalse("开机前划掉的不算：开机后拉起的进程照常起中枢", SwipedAway.lastExit(app))
    }
}
