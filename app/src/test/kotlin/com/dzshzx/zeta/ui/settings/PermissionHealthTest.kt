package com.dzshzx.zeta.ui.settings

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.AccountStatus
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionId
import com.dzshzx.zeta.core.PermissionSnapshot
import com.dzshzx.zeta.core.PermissionStatus
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.ui.Fixtures
import java.time.LocalTime
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class PermissionHealthTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private val allGood =
        PermissionSnapshot(
            accessibilityListed = true,
            accessibilityConnected = true,
            ignoringBatteryOptimizations = true,
            backgroundRestricted = false,
            notificationsGranted = true,
            blockedChannels = emptyList(),
            notificationHistory = true,
            backgroundStart = true,
            exactAlarms = true,
            autoStart = true,
            notificationListener = true,
            microphone = true,
            health = true,
        )

    private fun items(
        snapshot: PermissionSnapshot?,
        runtime: ZetaRuntime = Fixtures.readyRuntime(app),
    ) =
        PermissionHealth.items(
                snapshot,
                runtime.settings,
                runtime.deviceSettings,
                runtime.platform.environment,
            )
            .associateBy { it.id }

    private fun item(
        id: PermissionId,
        snapshot: PermissionSnapshot?,
        runtime: ZetaRuntime = Fixtures.readyRuntime(app),
    ) = items(snapshot, runtime).getValue(id)

    private val order =
        listOf(
            PermissionId.Root,
            PermissionId.Linux,
            PermissionId.Accessibility,
            PermissionId.Battery,
            PermissionId.BackgroundStart,
            PermissionId.Notifications,
            PermissionId.Microphone,
            PermissionId.NotificationHistory,
            PermissionId.Health,
            PermissionId.ExactAlarm,
            PermissionId.AutoStart,
            PermissionId.NotificationListener,
        )

    @Before
    fun clearRules() {
        ScheduleStore.update(app) { emptyList() }
        NotifyRuleStore.update(app) { emptyList() }
    }

    @After
    fun tearDown() {
        ZetaRuntime.ifCreated()?.host?.shutdown()
        ZetaRuntime.setForTest(null)
    }

    @Test
    fun everythingGrantedIsReady() {
        val runtime = Fixtures.readyRuntime(app)
        val items =
            PermissionHealth.items(
                allGood,
                runtime.settings,
                runtime.deviceSettings,
                runtime.platform.environment,
            )
        assertEquals(order, items.map { it.id })
        assertEquals(
            emptyList<PermissionItem>(),
            items.filter { it.status != PermissionStatus.Ready },
        )
        assertTrue(items.none { it.needsAttention || it.rootFixable })
    }

    @Test
    fun checkingShowsEveryItemAsChecking() {
        val runtime = Fixtures.bareRuntime(app, SetupState.Checking)
        val items =
            PermissionHealth.items(
                null,
                runtime.settings,
                runtime.deviceSettings,
                runtime.platform.environment,
            )
        assertEquals(
            order - PermissionId.AutoStart,
            items.map { it.id },
        )
        assertTrue(items.all { it.status == PermissionStatus.Checking && !it.needsAttention })
    }

    @Test
    fun rootAndLinuxFollowTheSetupState() {
        val noRoot = items(allGood, Fixtures.bareRuntime(app, SetupState.NoRoot))
        assertEquals(PermissionStatus.Missing, noRoot.getValue(PermissionId.Root).status)
        assertEquals(
            "没有 root 时 Linux 环境谈不上",
            PermissionStatus.Idle,
            noRoot.getValue(PermissionId.Linux).status,
        )

        val noEnv = items(allGood, Fixtures.bareRuntime(app, SetupState.NoEnvironment))
        assertEquals(PermissionStatus.Ready, noEnv.getValue(PermissionId.Root).status)
        assertEquals(PermissionStatus.Missing, noEnv.getValue(PermissionId.Linux).status)

        val signedOut = Fixtures.readyRuntime(app)
        signedOut.platform.environment.setAccount(
            Harnesses.CLAUDE,
            AccountStatus(loggedIn = false, email = null, plan = null),
        )
        assertEquals(
            PermissionStatus.Attention,
            item(PermissionId.Linux, allGood, signedOut).status,
        )
    }

    @Test
    fun accessibility() {
        val off = allGood.copy(accessibilityListed = false, accessibilityConnected = false)
        val listedOnly = allGood.copy(accessibilityConnected = false)

        val reconnect = item(PermissionId.Accessibility, listedOnly)
        assertEquals(PermissionStatus.Attention, reconnect.status)
        assertTrue(reconnect.rootFixable)

        val auto = item(PermissionId.Accessibility, off)
        assertEquals(PermissionStatus.Idle, auto.status)
        assertTrue(auto.rootFixable)

        val noRoot =
            item(PermissionId.Accessibility, off, Fixtures.bareRuntime(app, SetupState.NoRoot))
        assertEquals(PermissionStatus.Missing, noRoot.status)
        assertFalse(noRoot.rootFixable)

        val phoneOff = Fixtures.readyRuntime(app).also { it.settings.phoneTools = false }
        assertEquals(
            PermissionStatus.Idle,
            item(PermissionId.Accessibility, listedOnly, phoneOff).status,
        )
    }

    @Test
    fun batteryAndNotifications() {
        assertEquals(
            PermissionStatus.Missing,
            item(PermissionId.Battery, allGood.copy(ignoringBatteryOptimizations = false)).status,
        )
        val restricted = item(PermissionId.Battery, allGood.copy(backgroundRestricted = true))
        assertEquals(PermissionStatus.Attention, restricted.status)
        assertTrue(restricted.rootFixable)

        assertEquals(
            PermissionStatus.Missing,
            item(PermissionId.Notifications, allGood.copy(notificationsGranted = false)).status,
        )
        val blocked =
            item(PermissionId.Notifications, allGood.copy(blockedChannels = listOf("运行状态")))
        assertEquals(PermissionStatus.Attention, blocked.status)
        assertTrue(blocked.summary, "运行状态" in blocked.summary!!)
        assertFalse("被关的渠道只能到系统设置里打开", blocked.rootFixable)
    }

    @Test
    fun backgroundStart() {
        val slow = item(PermissionId.BackgroundStart, allGood.copy(backgroundStart = false))
        assertEquals(PermissionStatus.Attention, slow.status)
        val blocked =
            item(
                PermissionId.BackgroundStart,
                allGood.copy(backgroundStart = false),
                Fixtures.bareRuntime(app, SetupState.NoRoot),
            )
        assertEquals(PermissionStatus.Missing, blocked.status)
        assertFalse(PermissionId.BackgroundStart in items(allGood.copy(backgroundStart = null)))
    }

    @Test
    fun optionalItemsAreIdleWhenMissing() {
        val missing =
            items(allGood.copy(microphone = false, notificationHistory = false, health = false))
        for (id in
            listOf(
                PermissionId.Microphone,
                PermissionId.NotificationHistory,
                PermissionId.Health,
            )) {
            assertEquals(id.name, PermissionStatus.Idle, missing.getValue(id).status)
            assertTrue(id.name, missing.getValue(id).rootFixable)
        }
        assertFalse(PermissionId.Health in items(allGood.copy(health = null)))
    }

    @Test
    fun scheduleAndNotifyItemsMatterOnlyWithEnabledRules() {
        val lacking =
            allGood.copy(exactAlarms = false, autoStart = false, notificationListener = false)
        val ids =
            listOf(
                PermissionId.ExactAlarm,
                PermissionId.AutoStart,
                PermissionId.NotificationListener,
            )

        val idle = items(lacking)
        for (id in ids) assertEquals(id.name, PermissionStatus.Idle, idle.getValue(id).status)

        ScheduleStore.update(app) {
            listOf(
                ScheduledTask(
                    id = "t1",
                    name = "早报",
                    prompt = "汇总通知",
                    rule = ScheduleRule.Daily(LocalTime.of(8, 0)),
                    newSession = true,
                    sessionId = null,
                    created = 1,
                ),
            )
        }
        NotifyRuleStore.update(app) {
            listOf(
                NotifyRule(
                    id = "r1",
                    name = "快递",
                    packageName = "com.x",
                    appLabel = "X",
                    prompt = "看看",
                ),
            )
        }
        val needed = items(lacking)
        for (id in ids) assertEquals(id.name, PermissionStatus.Missing, needed.getValue(id).status)
        assertFalse("不是小米系统时不列自启动", PermissionId.AutoStart in items(lacking.copy(autoStart = null)))
    }
}
