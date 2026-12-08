package com.dzshzx.zeta.core.schedule

import android.Manifest
import android.app.AlarmManager
import android.app.Application
import android.content.Context
import android.content.Intent
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.LinuxEnvConfig
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.testRuntime
import java.time.Instant
import java.time.LocalTime
import java.time.ZoneId
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowAlarmManager

/** [ScheduleReceiver] 闹钟到点广播（含缺 `EXTRA_TASK` 早退与正常触发 [ScheduleRunner]）及系统重排广播测试。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class ScheduleReceiverTest {
    private val app: Application = ApplicationProvider.getApplicationContext()
    private val runtimes = mutableListOf<ZetaRuntime>()

    private val alarms
        get() = shadowOf(app.getSystemService(AlarmManager::class.java)).scheduledAlarms

    @Before
    fun setUp() {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        ZetaRuntime.setForTest(null)
        ScheduleAlarms.clearFiredForTest()
        ShadowAlarmManager.reset()
        ScheduleStore.update(app) { emptyList() }
    }

    @After
    fun tearDown() {
        runtimes.forEach { runCatching { it.host.shutdown() } }
        runtimes.clear()
        ZetaRuntime.setForTest(null)
        ScheduleAlarms.clearFiredForTest()
        ShadowAlarmManager.reset()
    }

    private fun setupRuntime(): Pair<ZetaRuntime, InMemoryHubTransport> {
        Settings.of(app).env =
            LinuxEnvConfig(
                rootfs = "/data/local/zeta/debian/rootfs",
                user = "dzshzx",
                uid = 5000,
                gid = 5000,
                home = "/home/dzshzx",
                defaultCwd = "/workspace/claude",
            )
        val transport =
            InMemoryHubTransport().apply {
                onCall("bg.open_and_send") { params ->
                    val cwd = (params["cwd"] as? JsonPrimitive)?.content.orEmpty()
                    buildJsonObject {
                        put("conv_id", "c-sched")
                        put("backend", Backends.LOCAL)
                        put("session_id", "")
                        put("key", "k-sched")
                        put("cwd", cwd)
                        put("harness", "claude")
                        put("busy", true)
                    }
                }
            }
        val runtime =
            testRuntime(app, transport = transport, registerProcess = true).also(runtimes::add)
        runtime.platform.environment.setup = SetupState.Ready
        return runtime to transport
    }

    @Test
    fun actionFireWithoutTaskExtraReturnsEarlyWithoutCreatingRuntime() {
        assertNull(ZetaRuntime.ifCreated())
        ScheduleReceiver().onReceive(app, Intent(ScheduleAlarms.ACTION_FIRE))
        assertNull(ZetaRuntime.ifCreated())
        assertTrue(alarms.isEmpty())
    }

    @Test
    fun actionFireTriggersScheduleRunnerAndRearmsNextOccurrence() {
        val (runtime, transport) = setupRuntime()
        val rule = ScheduleRule.Daily(LocalTime.of(9, 0))
        val task = ScheduledTask("daily-1", "每日巡检", "看一下状态", rule, backend = Backends.LOCAL)
        ScheduleStore.update(app) { listOf(task) }

        val planned = Schedules.nextTrigger(rule, Instant.now(), ZoneId.systemDefault())!!
        val intent =
            Intent(ScheduleAlarms.ACTION_FIRE)
                .putExtra(ScheduleAlarms.EXTRA_TASK, "daily-1")
                .putExtra(ScheduleAlarms.EXTRA_AT, planned.toEpochMilli())

        ScheduleReceiver().onReceive(app, intent)

        val expectedNext =
            Schedules.nextTrigger(rule, planned, ZoneId.systemDefault())!!.toEpochMilli()
        assertEquals(listOf(expectedNext), alarms.map { it.triggerAtTime })
        val stored = ScheduleStore.find(app, "daily-1")!!
        assertNotNull(stored.lastRun)
        assertEquals(RunOutcome.Running, stored.lastRun?.outcome)

        val call = transport.awaitCall("bg.open_and_send")
        runtime.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals("看一下状态", (call.params["text"] as? JsonPrimitive)?.content)
    }

    @Test
    fun systemBroadcastsResyncAlarmsAndIgnoreUnrelatedActions() {
        ShadowAlarmManager.setCanScheduleExactAlarms(true)
        val task =
            ScheduledTask(
                id = "boot-task",
                name = "定时备份",
                prompt = "跑一次",
                rule = ScheduleRule.Daily(LocalTime.of(10, 0)),
                backend = Backends.LOCAL,
            )
        ScheduleStore.update(app) { listOf(task) }

        // 先取消掉已有闹钟并写入孤儿 ARMED 记录，验证只有受支持广播会重排并清理孤儿
        ScheduleAlarms.cancel(app, "boot-task")
        val prefs = app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE)
        prefs.edit().putStringSet(ScheduleAlarms.ARMED, setOf("boot-task", "orphan")).commit()
        assertTrue(alarms.isEmpty())

        ScheduleReceiver().onReceive(app, Intent("com.example.UNRELATED"))
        assertTrue(alarms.isEmpty())
        assertNull(ZetaRuntime.ifCreated())

        val resyncActions =
            listOf(
                Intent.ACTION_BOOT_COMPLETED,
                Intent.ACTION_MY_PACKAGE_REPLACED,
                Intent.ACTION_TIME_CHANGED,
                Intent.ACTION_TIMEZONE_CHANGED,
                AlarmManager.ACTION_SCHEDULE_EXACT_ALARM_PERMISSION_STATE_CHANGED,
            )
        for (action in resyncActions) {
            ScheduleAlarms.cancel(app, "boot-task")
            ScheduleAlarms.arm(app, "orphan", System.currentTimeMillis() + 60_000L)
            prefs.edit().putStringSet(ScheduleAlarms.ARMED, setOf("boot-task", "orphan")).commit()

            ScheduleReceiver().onReceive(app, Intent(action))

            assertEquals("广播 $action 应只保留启用任务的闹钟", 1, alarms.size)
            assertEquals(
                "boot-task",
                shadowOf(alarms.single().operation)
                    .savedIntent
                    .getStringExtra(ScheduleAlarms.EXTRA_TASK),
            )
            assertEquals(setOf("boot-task"), prefs.getStringSet(ScheduleAlarms.ARMED, null))
        }
    }
}
