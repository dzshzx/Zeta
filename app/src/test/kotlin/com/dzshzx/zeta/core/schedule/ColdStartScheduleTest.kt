package com.dzshzx.zeta.core.schedule

import android.Manifest
import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.EnvController
import com.dzshzx.zeta.core.EnvStatus
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.testRuntime
import java.time.Instant
import java.time.LocalTime
import java.time.ZoneId
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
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
class ColdStartScheduleTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val runtimes = mutableListOf<ZetaRuntime>()

    @Before
    fun setUp() {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        ScheduleStore.update(app) { emptyList() }
    }

    @After
    fun tearDown() {
        runtimes.forEach { runCatching { it.host.shutdown() } }
        runtimes.clear()
    }

    private fun coldRuntime(result: SetupState): Pair<ZetaRuntime, InMemoryHubTransport> {
        Settings.of(app).env =
            LinuxEnvConfig(
                rootfs = "/data/local/zeta/debian/rootfs",
                user = "dzshzx",
                uid = 5000,
                gid = 5000,
                home = "/home/dzshzx",
                defaultCwd = "/workspace/claude",
            )
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = testRuntime(app, transport = transport).also(runtimes::add)
        runtime.platform.environment.setup = SetupState.Checking
        runtime.platform.environment.detect = { EnvController.SetupResult(result, EnvStatus()) }
        return runtime to transport
    }

    private fun fire(runner: ScheduleRunner, id: String) {
        val rule = ScheduleRule.Daily(LocalTime.of(3, 0))
        ScheduleStore.update(app) {
            it + ScheduledTask(id, "冷启动 $id", "看一下", rule, backend = Backends.LOCAL)
        }
        val planned = Schedules.nextTrigger(rule, Instant.now(), ZoneId.systemDefault())!!
        runner.fire(id, planned.toEpochMilli())
    }

    private fun lastRun(id: String) = ScheduleStore.find(app, id)!!.lastRun

    @Test
    fun alarmBeforeTheEnvironmentIsCheckedStillRuns() {
        val (runtime, transport) = coldRuntime(SetupState.Ready)
        val runner = runtime.platform.scheduleRunner
        fire(runner, "cold")
        assertNull("还没查完环境：不先记失败", lastRun("cold"))
        assertTrue("等着查环境期间算在跑，同一个任务不再起一次", runner.isRunning("cold"))

        awaitMain(10_000) { transport.calls("bg.open_and_send").isNotEmpty() }
        assertEquals(RunOutcome.Running, lastRun("cold")!!.outcome)
    }

    @Test
    fun alarmWhenTheCheckFindsNoRootFailsWithTheReason() {
        val (runtime, _) = coldRuntime(SetupState.NoRoot)
        val runner = runtime.platform.scheduleRunner
        fire(runner, "noroot")
        awaitMain(10_000) { lastRun("noroot") != null }
        assertEquals(RunOutcome.Failed, lastRun("noroot")!!.outcome)
        assertFalse(runner.isRunning("noroot"))
    }
}
