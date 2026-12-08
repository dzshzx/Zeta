package com.dzshzx.zeta.core.schedule

import android.app.AlarmManager
import android.app.Application
import android.content.Context
import android.net.Uri
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Settings
import java.time.LocalDateTime
import java.time.LocalTime
import java.time.ZoneId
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
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowAlarmManager

/** [ScheduleAlarms] 精确/降级闹钟调度、[cancel]、[sync] 孤儿闹钟清理与 [fired] 同点防重触发测试。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class ScheduleAlarmsTest {
    private val app: Application = ApplicationProvider.getApplicationContext()
    private val zone = ZoneId.systemDefault()

    private val alarmManager
        get() = app.getSystemService(AlarmManager::class.java)

    private val shadowAlarms
        get() = shadowOf(alarmManager)

    @Before
    fun setUp() {
        ScheduleAlarms.clearFiredForTest()
        ShadowAlarmManager.reset()
        app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE).edit().clear().commit()
    }

    @After
    fun tearDown() {
        ScheduleAlarms.clearFiredForTest()
        ShadowAlarmManager.reset()
    }

    private fun dailyTask(id: String, time: LocalTime, enabled: Boolean = true) =
        ScheduledTask(
            id = id,
            name = "任务 $id",
            prompt = "检查一下",
            rule = ScheduleRule.Daily(time),
            enabled = enabled,
        )

    @Test
    fun armUsesAlarmClockWhenExactPermissionIsGrantedAndFallsBackWithoutPermission() {
        val at = System.currentTimeMillis() + 120_000L

        ShadowAlarmManager.setCanScheduleExactAlarms(true)
        assertTrue(ScheduleAlarms.exact(app))
        ScheduleAlarms.arm(app, "exact-task", at)

        assertEquals(1, shadowAlarms.scheduledAlarms.size)
        val exactAlarm = shadowAlarms.scheduledAlarms.single()
        assertEquals(at, exactAlarm.triggerAtTime)
        assertNotNull("精确闹钟应通过 setAlarmClock 附带 showIntent", exactAlarm.showIntent)
        val exactIntent = shadowOf(exactAlarm.operation).savedIntent
        assertEquals(ScheduleAlarms.ACTION_FIRE, exactIntent.action)
        assertEquals(Uri.fromParts("zeta-schedule", "exact-task", null), exactIntent.data)
        assertEquals("exact-task", exactIntent.getStringExtra(ScheduleAlarms.EXTRA_TASK))
        assertEquals(at, exactIntent.getLongExtra(ScheduleAlarms.EXTRA_AT, -1L))

        ScheduleAlarms.cancel(app, "exact-task")
        assertTrue(shadowAlarms.scheduledAlarms.isEmpty())

        // 无精确闹钟权限时退回到 setAndAllowWhileIdle
        ShadowAlarmManager.setCanScheduleExactAlarms(false)
        assertFalse(ScheduleAlarms.exact(app))
        ScheduleAlarms.arm(app, "idle-task", at)

        assertEquals(1, shadowAlarms.scheduledAlarms.size)
        val fallbackAlarm = shadowAlarms.scheduledAlarms.single()
        assertEquals(at, fallbackAlarm.triggerAtTime)
        assertTrue(fallbackAlarm.allowWhileIdle)
        assertNull("降级闹钟不应走 setAlarmClock", fallbackAlarm.showIntent)
    }

    @Test
    fun cancelRemovesExistingAlarmAndIgnoresMissingAlarm() {
        val at = System.currentTimeMillis() + 60_000L
        ScheduleAlarms.arm(app, "t1", at)
        assertEquals(1, shadowAlarms.scheduledAlarms.size)

        ScheduleAlarms.cancel(app, "t1")
        assertTrue(shadowAlarms.scheduledAlarms.isEmpty())

        // 取消不存在的闹钟不抛异常
        ScheduleAlarms.cancel(app, "not-armed")
        assertTrue(shadowAlarms.scheduledAlarms.isEmpty())
    }

    @Test
    fun syncArmsEnabledTasksCancelsDisabledAndCleansOrphanAlarmsFromPrefs() {
        ShadowAlarmManager.setCanScheduleExactAlarms(true)
        val now = LocalDateTime.of(2026, 11, 20, 8, 0).atZone(zone).toInstant()
        val prefs = app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE)

        // 先为孤儿任务排好闹钟并写入 ARMED 登记，模拟任务被删除前的残留
        ScheduleAlarms.arm(app, "orphan", now.plusSeconds(3600).toEpochMilli())
        ScheduleAlarms.arm(app, "disabled", now.plusSeconds(7200).toEpochMilli())
        prefs.edit().putStringSet(ScheduleAlarms.ARMED, setOf("orphan", "disabled")).commit()

        val active = dailyTask("active", LocalTime.of(9, 0), enabled = true)
        val disabled = dailyTask("disabled", LocalTime.of(10, 0), enabled = false)
        val expiredOnce =
            ScheduledTask(
                id = "expired",
                name = "过期单次",
                prompt = "看一眼",
                rule = ScheduleRule.Once(LocalDateTime.of(2026, 11, 19, 8, 0)),
                enabled = true,
            )

        ScheduleAlarms.sync(app, listOf(active, disabled, expiredOnce), now = now)

        assertEquals(setOf("active"), prefs.getStringSet(ScheduleAlarms.ARMED, null))
        assertEquals(1, shadowAlarms.scheduledAlarms.size)
        val armed = shadowAlarms.scheduledAlarms.single()
        val expected = Schedules.nextTrigger(active.rule, now, zone)!!.toEpochMilli()
        assertEquals(expected, armed.triggerAtTime)
        assertEquals(
            "active",
            shadowOf(armed.operation).savedIntent.getStringExtra(ScheduleAlarms.EXTRA_TASK),
        )
    }

    @Test
    fun firedPreventsRearmingSameOccurrenceOnEarlySync() {
        ShadowAlarmManager.setCanScheduleExactAlarms(true)
        val rule = ScheduleRule.Daily(LocalTime.of(9, 0))
        val task = dailyTask("daily", LocalTime.of(9, 0))
        val plannedInstant = LocalDateTime.of(2026, 11, 20, 9, 0).atZone(zone).toInstant()
        val plannedMs = plannedInstant.toEpochMilli()
        val earlyNow = plannedInstant.minusSeconds(5)

        // 未到点前 sync 会排到今天的 09:00
        ScheduleAlarms.sync(app, listOf(task), now = earlyNow)
        assertEquals(listOf(plannedMs), shadowAlarms.scheduledAlarms.map { it.triggerAtTime })

        // 标记今天 09:00 已到点后，即便当前时刻仍早于 09:00，重排也会直接跳到明天 09:00
        ScheduleAlarms.fired("daily", plannedMs)
        ScheduleAlarms.sync(app, listOf(task), now = earlyNow)
        val nextDayMs = Schedules.nextTrigger(rule, plannedInstant, zone)!!.toEpochMilli()
        assertEquals(listOf(nextDayMs), shadowAlarms.scheduledAlarms.map { it.triggerAtTime })
    }
}
