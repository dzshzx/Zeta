package com.dzshzx.zeta.core

import android.app.Application
import android.graphics.PixelFormat
import android.graphics.Rect
import android.media.ImageReader
import android.os.HandlerThread
import android.os.Looper
import androidx.compose.runtime.snapshots.Snapshot
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubPrefs
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.notify.NotifyTriggers
import com.dzshzx.zeta.core.notify.PostedNotification
import com.dzshzx.zeta.core.notify.ZetaNotificationListener
import com.dzshzx.zeta.core.schedule.RunOutcome
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleRunner
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.newFakeScreen
import java.time.LocalTime
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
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
class StateConsolidationTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val driver = NoticeTestDriver(app)
    private val runtimes = mutableListOf<ZetaRuntime>()

    @Before fun setUp() = driver.setUp()

    @After
    fun tearDown() {
        runtimes.forEach { runCatching { it.host.shutdown() } }
        runtimes.clear()
        ZetaRuntime.setForTest(null)
        driver.tearDown()
    }

    private fun newRuntime(registerProcess: Boolean = false): ZetaRuntime =
        testRuntime(
                app,
                transport = InMemoryHubTransport().installDefaultConvHandlers(),
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
                registerProcess = registerProcess,
            )
            .also(runtimes::add)

    @Test
    fun darkThemeSeedIsNonObservableAndDeviceSettingsIsSingleSourceOfTruth() {
        val settings = Settings.of(app)
        settings.writeDarkThemeSeed(true)

        val settingsReads = HashSet<Any>()
        val settingsSnap = Snapshot.takeSnapshot(readObserver = { settingsReads += it })
        val seeded =
            try {
                settingsSnap.enter { settings.readDarkThemeSeed() }
            } finally {
                settingsSnap.dispose()
            }
        assertEquals(true, seeded)
        assertTrue("Settings 冷启动种子不得再维护第二份 Compose 状态", settingsReads.isEmpty())

        val deviceSettings = DeviceSettingsStore(settings)
        val dsReads = HashSet<Any>()
        val dsSnap = Snapshot.takeSnapshot(readObserver = { dsReads += it })
        val initial =
            try {
                dsSnap.enter { deviceSettings.darkTheme }
            } finally {
                dsSnap.dispose()
            }
        assertEquals(true, initial)
        assertEquals("DeviceSettingsStore.darkTheme 应是唯一 Compose 可观察真源", 1, dsReads.size)

        deviceSettings.setDarkTheme(false)
        assertEquals(false, deviceSettings.darkTheme)
        assertEquals(false, settings.readDarkThemeSeed())

        deviceSettings.applyHubPrefs(HubPrefs(dark = null, autoLoadRemoteImages = false))
        assertNull(deviceSettings.darkTheme)
        assertNull(settings.readDarkThemeSeed())
    }

    @Test
    fun platformCoordinatorOverlayStateIsUnidirectionalAndTriggersAlertsOnVisibilityFlip() {
        val runtime = newRuntime()
        runtime.deviceSettings.useHost(Fixtures.workstation)
        runtime.conversations.renewBlank()
        runtime.conversations.foreground = false

        val platform = runtime.platform
        val chat = runtime.conversations.current
        val worker = HandlerThread("state-consolidation-vd").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        try {
            chat.phone.slot.agentDisplay = newFakeScreen(reader, worker)
            chat.phone.slot.agentDisplayAsleep = false
            chat.core { it.copy(busy = true, title = "胶囊焦点联动") }
            chat.phone.engage()
            shadowOf(Looper.getMainLooper()).idle()
            platform.alerts.sync()

            val initial = platform.overlayState.value
            assertNull(initial.capsuleBounds)
            assertFalse(initial.capsuleDocked)
            assertNull(initial.imeTopPx)
            assertFalse(initial.gestureYielded)
            assertFalse(initial.capsuleVisible)
            assertNotNull(
                "胶囊未展示时，进行中的后台对话应上超级岛",
                driver.statusNotification()?.extras?.getString(FocusParam.EXTRA),
            )

            val bounds = Rect(10, 20, 210, 100)
            platform.updateCapsuleBounds(bounds)
            assertEquals(bounds, platform.overlayState.value.capsuleBounds)
            assertTrue(platform.overlayState.value.capsuleVisible)
            assertNull(
                "capsuleVisible false -> true 应自动触发 alerts.activityChanged() 让位超级岛",
                driver.statusNotification()?.extras?.getString(FocusParam.EXTRA),
            )

            platform.updateCapsuleDocked(true)
            assertTrue(platform.overlayState.value.capsuleDocked)
            assertFalse(
                "停靠态 capsuleVisible 应为 false，放行超级岛",
                platform.overlayState.value.capsuleVisible,
            )
            assertNotNull(
                "capsuleVisible true -> false（停靠）应自动触发 alerts.activityChanged() 回弹超级岛",
                driver.statusNotification()?.extras?.getString(FocusParam.EXTRA),
            )

            platform.updateCapsuleDocked(false)
            assertTrue(platform.overlayState.value.capsuleVisible)
            assertNull(
                "重新展开胶囊应再次自动撤下超级岛",
                driver.statusNotification()?.extras?.getString(FocusParam.EXTRA),
            )

            platform.updateMainImeTop(1200)
            platform.setGestureYielded(true)
            assertEquals(1200, platform.overlayState.value.imeTopPx)
            assertTrue(platform.overlayState.value.gestureYielded)
            assertNull(
                "仅更新 IME 与手势让位不改变 capsuleVisible，超级岛维持让位",
                driver.statusNotification()?.extras?.getString(FocusParam.EXTRA),
            )

            platform.clearCapsuleWindow()
            assertNull(platform.overlayState.value.capsuleBounds)
            assertFalse(platform.overlayState.value.capsuleDocked)
        } finally {
            chat.phone.slot.agentDisplay = null
            reader.close()
            worker.quitSafely()
        }
        assertFalse(platform.overlayState.value.capsuleVisible)
        assertEquals("清空胶囊窗口不应误清 IME 位置", 1200, platform.overlayState.value.imeTopPx)
        assertNotNull(
            "clearCapsuleWindow 翻转 capsuleVisible true -> false 应自动回弹超级岛",
            driver.statusNotification()?.extras?.getString(FocusParam.EXTRA),
        )
    }

    @Test
    fun notificationListenerReusesColdStoreAndSwitchesToRuntimeStore() {
        assertNull("冷启动测试开始前不得已装配 ZetaRuntime", ZetaRuntime.ifCreated())
        val controller = Robolectric.buildService(ZetaNotificationListener::class.java).create()
        val listener = controller.get()

        val cold1 = listener.resolveRuleStore()
        val cold2 = listener.resolveRuleStore()
        assertSame("冷启动未装配 runtime 时应复用服务级 coldStore，避免每条通知重建击穿缓存", cold1, cold2)
        assertNull("读取 coldStore 不得提前拉起 ZetaRuntime", ZetaRuntime.ifCreated())

        val rt = newRuntime(registerProcess = true)
        val runtimeStore = listener.resolveRuleStore()
        assertSame("runtime 装配后应切换复用 ZetaRuntime.notifyRules", rt.notifyRules, runtimeStore)

        // 验证切换到 runtime 时已顺手释放旧 coldStore
        ZetaRuntime.setForTest(null)
        val coldAfterRelease = listener.resolveRuleStore()
        assertNotSame("切换到 runtime 时应释放旧 coldStore", cold1, coldAfterRelease)

        listener.onListenerDisconnected()
        val coldAfterDisconnect = listener.resolveRuleStore()
        assertNotSame("onListenerDisconnected 应清空 coldStore", coldAfterRelease, coldAfterDisconnect)

        controller.destroy()
        val coldAfterDestroy = listener.resolveRuleStore()
        assertNotSame("onDestroy 应清空 coldStore", coldAfterDisconnect, coldAfterDestroy)
    }

    @Test
    fun notifyTriggersOnPostedDefaultsStoreToCustomRunner() {
        val runtime = newRuntime()
        runtime.deviceSettings.useHost(Fixtures.workstation)
        val customStore = NotifyRuleStore()
        val customRunner =
            ScheduleRunner(
                app = app,
                deviceSettings = runtime.deviceSettings,
                conversations = runtime.conversations,
                sessionList = runtime.sessionList,
                schedules = runtime.schedules,
                notifyRules = customStore,
            )
        val rule =
            NotifyRule(
                id = "n-custom-runner",
                name = "自定义 Runner 规则",
                packageName = "com.example.runner",
                appLabel = "RunnerApp",
                prompt = "{text}",
                backend = Fixtures.workstation.id,
            )
        customStore.update(app) { listOf(rule) }
        assertNull(
            "确认未装配进程单例 runtime，检验 onPosted 默认参数绑定 runner.notifyRules",
            ZetaRuntime.ifCreated(),
        )

        NotifyTriggers.onPosted(
            app = app,
            n =
                PostedNotification(
                    key = "k-custom-runner-1",
                    postTime = 123_456L,
                    packageName = "com.example.runner",
                    title = "新消息",
                    text = "触发内容",
                ),
            runner = customRunner,
        )

        val updated = customStore.find(app, "n-custom-runner")
        assertNotNull(updated)
        assertEquals("应写回 customRunner.notifyRules 而非另建临时 store", 1, updated!!.firedCount)
        assertEquals(
            "同一 store 实例应同时记录运行失败结果（无 bridgeProvider）",
            RunOutcome.Failed,
            updated.lastRun?.outcome,
        )
    }

    @Test
    fun scheduleAndNotifyStoresAreOwnedPerRuntimeInstance() {
        val rt1 = newRuntime()
        val rt2 = newRuntime()
        assertNotSame(rt1.schedules, rt2.schedules)
        assertNotSame(rt1.notifyRules, rt2.notifyRules)
        assertEquals(rt1.schedules, rt1.platform.schedules)
        assertEquals(rt1.notifyRules, rt1.platform.notifyRules)

        val task =
            ScheduledTask(
                id = "t-isolated",
                name = "隔离任务",
                prompt = "hi",
                rule = ScheduleRule.Daily(LocalTime.of(8, 0)),
                backend = Fixtures.workstation.id,
            )
        val rule =
            NotifyRule(
                id = "r-isolated",
                name = "隔离规则",
                packageName = "com.example.iso",
                appLabel = "Iso",
                prompt = "{text}",
                backend = Fixtures.workstation.id,
            )
        rt1.schedules.update(app) { listOf(task) }
        rt1.notifyRules.update(app) { listOf(rule) }

        assertEquals(listOf("t-isolated"), rt1.schedules.observed.map { it.id })
        assertEquals(listOf("r-isolated"), rt1.notifyRules.observed.map { it.id })
        assertTrue("未加载的另一 runtime 实例内存态不得被串扰", rt2.schedules.observed.isEmpty())
        assertTrue("未加载的另一 runtime 实例内存态不得被串扰", rt2.notifyRules.observed.isEmpty())
    }

    @Test
    fun sessionListRevealRequestsConsumeOnlyMatchingId() {
        val runtime = newRuntime()
        val list = runtime.sessionList
        assertNull(list.revealRequests.value)

        list.requestReveal("s-1")
        assertEquals("s-1", list.revealRequests.value)

        list.requestReveal("s-2")
        list.consumeReveal("s-1")
        assertEquals("消费旧 ID 不得覆盖更新后的定位请求", "s-2", list.revealRequests.value)

        list.consumeReveal("s-2")
        assertNull(list.revealRequests.value)
    }
}
