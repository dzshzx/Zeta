package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.phone.FakeAgentDisplay
import com.dzshzx.zeta.phone.MainThread
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.phone.RecordingShell
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import com.dzshzx.zeta.phone.testPhoneTools
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException
import java.util.concurrent.atomic.AtomicInteger
import org.junit.After
import org.junit.Assert.assertEquals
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

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class PhoneHostOverlayDetachTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val screens = AtomicInteger(20)
    private val transport = InMemoryHubTransport().installDefaultConvHandlers()
    private lateinit var rt: ZetaRuntime
    private lateinit var host: PhoneHost

    @Before
    fun setUp() {
        host =
            PhoneHost(app, Settings.of(app), { rt.conversations }) {
                backend,
                beforeCreate,
                onScreenGone,
                isBusy,
                onChanged,
                _ ->
                testPhoneTools(
                    context = app,
                    backend = backend,
                    main = MainThread.android(),
                    beforeCreate = beforeCreate,
                    onScreenGone = onScreenGone,
                    isBusy = isBusy,
                    onChanged = onChanged,
                    shell = RecordingShell(),
                    createDisplay = { FakeAgentDisplay(displayId = screens.incrementAndGet()) },
                )
            }
        rt = testRuntime(app, transport, syncInitialSnapshot = false, phoneRegistry = host)
        rt.bridge.start()
        rt.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
    }

    @After
    fun tearDown() {
        ZetaRuntime.setForTest(null)
        rt.host.shutdown()
    }

    private fun CompletableFuture<String?>.isStillBlocked(): Boolean =
        try {
            get(150, TimeUnit.MILLISECONDS)
            false
        } catch (_: TimeoutException) {
            true
        }

    @Test
    fun releaseOrphanedOverlayPausesCancelsConversationAndBridgedGatesWithoutResuming() {
        val convPhone = host.phoneFor("conv-1", "r-1")
        val bridgedPhone = host.openBridged("ext-1", "r-1") { true }
        val idlePhone = host.phoneFor("conv-idle", "r-1")

        convPhone.pauseByUser()
        bridgedPhone.gate.set(pause = false, control = true)
        assertTrue(convPhone.paused && convPhone.gate.held)
        assertTrue(bridgedPhone.userControlling && bridgedPhone.gate.held)
        assertFalse(idlePhone.gate.held)

        val convWait = CompletableFuture.supplyAsync { convPhone.gate.await() }
        val bridgedWait = CompletableFuture.supplyAsync { bridgedPhone.gate.await() }
        assertTrue(convWait.isStillBlocked())
        assertTrue(bridgedWait.isStillBlocked())

        host.releaseOrphanedOverlayPauses()

        val convReason = convWait.get(2, TimeUnit.SECONDS)
        val bridgedReason = bridgedWait.get(2, TimeUnit.SECONDS)
        assertEquals(PhoneTools.OVERLAY_DETACHED, convReason)
        assertEquals(PhoneTools.OVERLAY_DETACHED, bridgedReason)
        assertNotNull("绝不能用 resumeByUser() 返回 null 放行高危操作", convReason)
        assertNotNull("绝不能用 resumeByUser() 返回 null 放行外部 CLI 操作", bridgedReason)
        assertFalse(convPhone.paused)
        assertFalse(convPhone.userControlling)
        assertFalse(convPhone.gate.held)
        assertFalse(bridgedPhone.paused)
        assertFalse(bridgedPhone.userControlling)
        assertFalse(bridgedPhone.gate.held)
        assertNull("解除后新调用不应被旧取消原因拦截", convPhone.gate.await())
        assertNull("未暂停的会话不受影响", idlePhone.gate.await())
    }

    @Test
    fun accessibilityServiceDetachOverlaysReleasesOrphanedPauses() {
        ZetaRuntime.setForTest(rt)
        val realHost = rt.platform.phoneHost
        val phone = realHost.phoneFor("conv-a11y", "r-1")
        phone.pauseByUser()
        val waiting = CompletableFuture.supplyAsync { phone.gate.await() }
        assertTrue(waiting.isStillBlocked())

        val controller = Robolectric.buildService(ZetaAccessibilityService::class.java).create()
        val service = controller.get()
        // 触发 onServiceConnected 建立 ZetaAccessibilityService.instance
        val onConnected =
            ZetaAccessibilityService::class.java.getDeclaredMethod("onServiceConnected")
        onConnected.isAccessible = true
        onConnected.invoke(service)
        assertEquals(service, ZetaAccessibilityService.instance)

        // onUnbind 走 detachOverlays()
        service.onUnbind(null)
        shadowOf(Looper.getMainLooper()).idle()

        assertNull(ZetaAccessibilityService.instance)
        assertEquals(PhoneTools.OVERLAY_DETACHED, waiting.get(2, TimeUnit.SECONDS))
        assertFalse(phone.paused)
        assertFalse(phone.userControlling)
        assertFalse(phone.gate.held)
        controller.destroy()
    }
}
