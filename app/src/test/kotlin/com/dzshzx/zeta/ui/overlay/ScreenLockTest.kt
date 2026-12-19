package com.dzshzx.zeta.ui.overlay

import android.accessibilityservice.AccessibilityService
import android.app.Application
import android.app.KeyguardManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.content.IntentFilter
import android.os.Looper
import android.os.PowerManager
import android.view.Display
import android.view.accessibility.AccessibilityEvent
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.ScreenLock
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
        ScreenLock.resetForTest()
        shadowOf(powerManager).setIsInteractive(true)
        shadowOf(keyguardManager).setKeyguardLocked(false)
    }

    @After
    fun tearDown() {
        ScreenLock.resetForTest()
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

        ScreenLock.attach(app)
        assertEquals(1, screenReceiverCount())

        shadowOf(powerManager).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        idle()
        assertTrue(ScreenLock.locked.value)

        ScreenLock.detach()
        assertEquals(0, screenReceiverCount())
        assertFalse(ScreenLock.locked.value)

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

        shadowOf(powerManager).setIsInteractive(false)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        idle()
        assertTrue(ScreenLock.locked.value)

        shadowOf(powerManager).setIsInteractive(true)
        shadowOf(keyguardManager).setKeyguardLocked(true)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
        idle()
        assertTrue(ScreenLock.locked.value)

        shadowOf(keyguardManager).setKeyguardLocked(false)
        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        idle()
        assertFalse(ScreenLock.locked.value)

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
    fun screenOffRaceLocksImmediatelyAndNotifiesListeners() {
        val events = mutableListOf<String>()
        ScreenLock.attach(app, ScreenLock.OWNER_AGENT_SERVICE, recorder(events))
        assertFalse(ScreenLock.locked.value)
        assertEquals("附着时只同步状态，不触发回调", emptyList<String>(), events)

        // 息屏瞬间系统可能仍报 isInteractive=true 且 isKeyguardLocked=false
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        idle()
        assertTrue(ScreenLock.locked.value)
        assertEquals(listOf("locked=true", "off/true"), events)
        events.clear()

        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        idle()
        assertFalse(ScreenLock.locked.value)
        assertEquals(listOf("locked=false", "unlocked/false"), events)

        ScreenLock.detach(ScreenLock.OWNER_AGENT_SERVICE)
        events.clear()
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        idle()
        assertEquals("断开后不再派发", emptyList<String>(), events)
    }

    /** 记下事件与派发那一刻 [ScreenLock.locked] 的值：状态须先更新再派发。 */
    private fun recorder(events: MutableList<String>) =
        object : ScreenLock.Listener {
            override fun onLockedChanged(locked: Boolean) {
                events.add("locked=$locked")
            }

            override fun onScreenOff() {
                events.add("off/${ScreenLock.locked.value}")
            }

            override fun onScreenOn() {
                events.add("on/${ScreenLock.locked.value}")
            }

            override fun onUnlocked() {
                events.add("unlocked/${ScreenLock.locked.value}")
            }
        }

    @Test
    fun eachBroadcastDispatchesOncePerOwnerWithOneReceiver() {
        val first = mutableListOf<String>()
        val second = mutableListOf<String>()
        ScreenLock.attach(app, "first", recorder(first))
        ScreenLock.attach(app, "second", recorder(second))
        ScreenLock.attach(app, "first", recorder(first))
        assertEquals(1, screenReceiverCount())

        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        shadowOf(keyguardManager).setKeyguardLocked(true)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
        idle()
        assertEquals(listOf("locked=true", "off/true", "on/true"), first)
        assertEquals(first, second)
    }

    @Test
    fun windowChangeAnnouncesMissedUnlockOnce() {
        val events = mutableListOf<String>()
        ScreenLock.attach(app, ScreenLock.OWNER_HUB_HOST, recorder(events))
        shadowOf(keyguardManager).setKeyguardLocked(true)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
        idle()
        events.clear()

        ScreenLock.onWindowChanged()
        assertEquals("锁屏还在时窗口切换不算解锁", emptyList<String>(), events)

        // USER_PRESENT 没来，状态先被别处的重读翻成解锁，事件仍须补上一次
        shadowOf(keyguardManager).setKeyguardLocked(false)
        assertFalse(ScreenLock.refresh(app))
        assertEquals(listOf("locked=false"), events)
        ScreenLock.onWindowChanged()
        ScreenLock.onWindowChanged()
        assertEquals(listOf("locked=false", "unlocked/false"), events)
    }

    @Test
    fun windowChangeRereadsWhenUserPresentArrivesBeforeKeyguardClears() {
        ScreenLock.attach(app)
        shadowOf(keyguardManager).setKeyguardLocked(true)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        idle()
        assertTrue(ScreenLock.locked.value)

        shadowOf(keyguardManager).setKeyguardLocked(false)
        ScreenLock.onWindowChanged()
        assertFalse(ScreenLock.locked.value)
    }

    @Test
    fun screenOffGuardSurvivesRefreshWhileScreenReportedDark() {
        ScreenLock.attach(app, ScreenLock.OWNER_AGENT_SERVICE)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        idle()
        assertTrue(ScreenLock.refresh(app, interactive = false))
        assertTrue("竞态窗口内系统仍报亮屏未锁，不得当作解锁", ScreenLock.refresh(app, interactive = true))
    }

    @Test
    fun multipleOwnersKeepReceiverAliveUntilLastOwnerDetaches() {
        ScreenLock.attach(app, ScreenLock.OWNER_AGENT_SERVICE)
        ScreenLock.attach(app, ScreenLock.OWNER_ACCESSIBILITY)
        assertEquals(1, screenReceiverCount())

        shadowOf(keyguardManager).setKeyguardLocked(true)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
        idle()
        assertTrue(ScreenLock.locked.value)

        // 仅断开无障碍时，AgentService 的锁屏监听与当前状态均须保留
        ScreenLock.detach(ScreenLock.OWNER_ACCESSIBILITY)
        assertEquals(1, screenReceiverCount())
        assertTrue(ScreenLock.locked.value)

        shadowOf(keyguardManager).setKeyguardLocked(false)
        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        idle()
        assertFalse(ScreenLock.locked.value)

        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        idle()
        assertTrue(ScreenLock.locked.value)

        // 最后一个 owner 断开后才注销接收器并复位状态
        ScreenLock.detach(ScreenLock.OWNER_AGENT_SERVICE)
        assertEquals(0, screenReceiverCount())
        assertFalse(ScreenLock.locked.value)
    }

    @Test
    fun attachRebindsSafelyWhenApplicationInstanceChanges() {
        var otherReceiverCount = 0
        val otherApp =
            object : ContextWrapper(app) {
                override fun getApplicationContext(): Context = this

                override fun registerReceiver(
                    receiver: BroadcastReceiver?,
                    filter: IntentFilter,
                    flags: Int,
                ): Intent? {
                    otherReceiverCount++
                    return null
                }

                override fun unregisterReceiver(receiver: BroadcastReceiver?) {
                    otherReceiverCount--
                }
            }
        ScreenLock.attach(app, ScreenLock.OWNER_ACCESSIBILITY)
        assertEquals(1, screenReceiverCount())

        ScreenLock.attach(otherApp, ScreenLock.OWNER_AGENT_SERVICE)
        assertEquals(0, screenReceiverCount())
        assertEquals(1, otherReceiverCount)

        ScreenLock.detach(ScreenLock.OWNER_AGENT_SERVICE)
        assertEquals(0, otherReceiverCount)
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
            assertFalse(ScreenLock.hides(7))
            assertFalse(ScreenLock.hides(null as AccessibilityService?))
            assertTrue(ScreenLock.hides(service))

            app.getSharedPreferences("zeta", Context.MODE_PRIVATE)
                .edit()
                .putInt("phoneDisplay", 7)
                .commit()
            assertFalse(ScreenLock.hides(service))
        } finally {
            controller.destroy()
        }
    }

    @Test
    fun screenOnPreservesMainActivityResumedAndDetachKeepsFlag() {
        ScreenLock.attach(app, ScreenLock.OWNER_AGENT_SERVICE)
        shadowOf(keyguardManager).setKeyguardLocked(true)
        shadowOf(powerManager).setIsInteractive(true)

        ScreenLock.setMainActivityResumed(true)
        assertFalse(ScreenLock.refresh(app, interactive = true))
        assertFalse(ScreenLock.locked.value)

        // detach 只移除接收器持有者，不得清除由 HubHost 维护的 mainActivityResumed
        ScreenLock.detach(ScreenLock.OWNER_AGENT_SERVICE)

        // 重新附着与迟到的 ACTION_SCREEN_ON 都须保留前台 MainActivity 已确立的解锁态
        ScreenLock.attach(app, ScreenLock.OWNER_AGENT_SERVICE)
        assertFalse(ScreenLock.locked.value)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
        idle()
        assertFalse(ScreenLock.locked.value)

        // 息屏广播仍须清除 mainActivityResumed 并立即锁上
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        idle()
        assertTrue(ScreenLock.locked.value)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
        idle()
        assertTrue(ScreenLock.locked.value)
    }
}
