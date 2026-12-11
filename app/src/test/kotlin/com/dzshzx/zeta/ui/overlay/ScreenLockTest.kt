package com.dzshzx.zeta.ui.overlay

import android.accessibilityservice.AccessibilityService
import android.app.Application
import android.app.KeyguardManager
import android.content.Context
import android.content.Intent
import android.os.Looper
import android.os.PowerManager
import android.view.Display
import android.view.accessibility.AccessibilityEvent
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.testRuntime
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** [ScreenLock] 单例在 Android 环境下的广播注册幂等性、系统电源/锁屏状态刷新与悬浮层隐藏判断。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class ScreenLockTest {
    private val app: Application = ApplicationProvider.getApplicationContext()
    private val powerManager
        get() = app.getSystemService(PowerManager::class.java)

    private val keyguardManager
        get() = app.getSystemService(KeyguardManager::class.java)

    private val runtimes = mutableListOf<ZetaRuntime>()

    @Before
    fun setUp() {
        ScreenLock.detach()
        shadowOf(powerManager).setIsInteractive(true)
        shadowOf(keyguardManager).setKeyguardLocked(false)
    }

    @After
    fun tearDown() {
        ScreenLock.detach()
        runtimes.forEach { runCatching { it.host.shutdown() } }
        runtimes.clear()
        ZetaRuntime.setForTest(null)
    }

    private fun idle() = shadowOf(Looper.getMainLooper()).idle()

    private fun screenReceiverCount(): Int =
        shadowOf(app).registeredReceivers.count {
            it.intentFilter.hasAction(Intent.ACTION_SCREEN_OFF)
        }

    @Test
    fun attachAndDetachAreIdempotent() {
        assertEquals(0, screenReceiverCount())
        assertFalse(ScreenLock.locked.value)

        ScreenLock.attach(app)
        assertEquals(1, screenReceiverCount())
        assertTrue(shadowOf(app).hasReceiverForIntent(Intent(Intent.ACTION_SCREEN_OFF)))
        assertTrue(shadowOf(app).hasReceiverForIntent(Intent(Intent.ACTION_SCREEN_ON)))
        assertTrue(shadowOf(app).hasReceiverForIntent(Intent(Intent.ACTION_USER_PRESENT)))

        // 重复 attach 会先注销旧接收器，不重复注册
        ScreenLock.attach(app)
        assertEquals(1, screenReceiverCount())

        // 锁屏后 detach 会注销接收器并将状态复位为 false
        shadowOf(powerManager).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        idle()
        assertTrue(ScreenLock.locked.value)

        ScreenLock.detach()
        assertEquals(0, screenReceiverCount())
        assertFalse(ScreenLock.locked.value)

        // 重复 detach 不抛异常且保持复位状态
        ScreenLock.detach()
        assertEquals(0, screenReceiverCount())
        assertFalse(ScreenLock.locked.value)
    }

    @Test
    fun attachReadsCurrentPowerAndKeyguardStateImmediately() {
        shadowOf(powerManager).setIsInteractive(false)
        ScreenLock.attach(app)
        assertTrue(ScreenLock.locked.value)

        ScreenLock.detach()
        shadowOf(powerManager).setIsInteractive(true)
        shadowOf(keyguardManager).setKeyguardLocked(true)
        ScreenLock.attach(app)
        assertTrue(ScreenLock.locked.value)
    }

    @Test
    fun broadcastsRefreshLockedStateAcrossScreenOffOnAndUnlock() {
        ScreenLock.attach(app)
        assertFalse(ScreenLock.locked.value)

        // 息屏广播触发刷新为锁定
        shadowOf(powerManager).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        idle()
        assertTrue(ScreenLock.locked.value)

        // 亮屏但仍在锁屏界面上，继续保持锁定
        shadowOf(powerManager).setIsInteractive(true)
        shadowOf(keyguardManager).setKeyguardLocked(true)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
        idle()
        assertTrue(ScreenLock.locked.value)

        // 用户解锁广播触发恢复显示
        shadowOf(keyguardManager).setKeyguardLocked(false)
        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        idle()
        assertFalse(ScreenLock.locked.value)

        // 亮屏时锁屏界面已不在（如无锁屏密码），直接解除锁定
        shadowOf(powerManager).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        idle()
        assertTrue(ScreenLock.locked.value)

        shadowOf(powerManager).setIsInteractive(true)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
        idle()
        assertFalse(ScreenLock.locked.value)
    }

    @Test
    fun windowChangeRereadsUnlockWhenUserPresentNeverArrives() {
        testRuntime(app, attachHubBridge = false, registerProcess = true).also(runtimes::add)
        val controller = Robolectric.buildService(ZetaAccessibilityService::class.java).create()
        val service = controller.get()
        val windowChanged = AccessibilityEvent(AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED)
        try {
            ScreenLock.attach(app)
            shadowOf(powerManager).setIsInteractive(false)
            shadowOf(keyguardManager).setKeyguardLocked(true)
            app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
            idle()
            assertTrue(ScreenLock.locked.value)

            // 锁屏上亮屏后的窗口变化：系统仍报锁着，不得放出悬浮层
            shadowOf(powerManager).setIsInteractive(true)
            service.onAccessibilityEvent(windowChanged)
            assertTrue(ScreenLock.locked.value)

            // 解锁了但 USER_PRESENT 没来（HyperOS 冻结过的应用收不到），下一次窗口变化按系统真值解除
            shadowOf(keyguardManager).setKeyguardLocked(false)
            service.onAccessibilityEvent(windowChanged)
            assertFalse(ScreenLock.locked.value)
        } finally {
            controller.destroy()
        }
    }

    @Test
    fun hidesRespectsDisplayIdAndAccessibilityServiceMainDisplay() {
        testRuntime(app, attachHubBridge = false, registerProcess = true).also(runtimes::add)
        val controller = Robolectric.buildService(ZetaAccessibilityService::class.java).create()
        val service = controller.get()
        try {
            ScreenLock.attach(app)
            assertFalse(ScreenLock.hides(Display.DEFAULT_DISPLAY))
            assertFalse(ScreenLock.hides(7))
            assertFalse(ScreenLock.hides(null as AccessibilityService?))
            assertFalse(ScreenLock.hides(service))

            shadowOf(keyguardManager).setKeyguardLocked(true)
            app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
            idle()
            assertTrue(ScreenLock.hides(Display.DEFAULT_DISPLAY))
            // 调试构建下非 0 号虚拟屏豁免锁屏隐藏
            assertFalse(ScreenLock.hides(7))
            assertFalse(ScreenLock.hides(null as AccessibilityService?))
            assertTrue(ScreenLock.hides(service))

            // 当调试构建把 phoneDisplay 指向虚拟屏时，服务主屏也不被锁屏隐藏
            app.getSharedPreferences("zeta", Context.MODE_PRIVATE)
                .edit()
                .putInt("phoneDisplay", 7)
                .commit()
            assertFalse(ScreenLock.hides(service))
        } finally {
            controller.destroy()
        }
    }
}
