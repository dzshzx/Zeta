package com.dzshzx.zeta.ui.settings

import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.schedule.RunOutcome
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.core.schedule.TaskRun
import com.dzshzx.zeta.i18n.Strings
import java.time.LocalDateTime
import java.time.LocalTime
import java.time.ZoneId
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 定时任务、通知触发列表里每一项的摘要一行，和任务编辑器里时间、立即运行下面的说明。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class ScheduleSummariesTest {
    private val zone: ZoneId = ZoneId.of("Asia/Shanghai")
    private val now = LocalDateTime.parse("2026-11-19T10:00").atZone(zone).toInstant()
    private val daily = ScheduleRule.Daily(LocalTime.of(8, 0))
    private val past = ScheduleRule.Once(LocalDateTime.parse("2026-11-18T09:00"))

    private fun task(
        rule: ScheduleRule = daily,
        enabled: Boolean = true,
        last: RunOutcome? = null,
        harness: String = Harnesses.DEFAULT,
    ) =
        ScheduledTask(
            id = "t1",
            name = "早报",
            prompt = "汇总通知",
            rule = rule,
            enabled = enabled,
            lastRun = last?.let { TaskRun(at = 1, outcome = it) },
            harness = harness,
        )

    private fun line(vararg parts: String?) = listOfNotNull(*parts).joinToString(" · ")

    @Test
    fun taskSummarySaysTheRuleAndTheLatestState() {
        val rule = Schedules.describe(daily)
        assertEquals("没跑过：只有规则", rule, taskSummary(task(), now, zone))
        assertEquals(
            line(rule, Strings.settingsScheduleLastOutcome(outcomeWord(RunOutcome.Failed))),
            taskSummary(task(last = RunOutcome.Failed), now, zone),
        )
        assertEquals(
            line(rule, Strings.settingsScheduleRunning()),
            taskSummary(task(last = RunOutcome.Running), now, zone),
        )
        // 只跑一次的时间已经过了：开着也不会再跑，比上次的结果要紧
        val once = Schedules.describe(past)
        assertEquals(
            line(once, Strings.settingsScheduleTimePassed()),
            taskSummary(task(rule = past, last = RunOutcome.Done), now, zone),
        )
        assertEquals(
            "关着的不提时间过了",
            line(once, Strings.settingsScheduleLastOutcome(outcomeWord(RunOutcome.Done))),
            taskSummary(task(rule = past, enabled = false, last = RunOutcome.Done), now, zone),
        )
        assertEquals(
            "不是默认工具时前面标上",
            line(Harnesses.shortTitle(Harnesses.AGY), rule),
            taskSummary(task(harness = Harnesses.AGY), now, zone),
        )
    }

    @Test
    fun timeFooterPrefersTheProblem() {
        val next = now.plusSeconds(3_600)
        assertEquals("名称还没填", timeFooter("名称还没填", next, now, zone))
        assertEquals(
            Strings.settingsScheduleNextRun(Schedules.formatWhen(next, now, zone)),
            timeFooter(null, next, now, zone),
        )
        assertNull(timeFooter(null, null, now, zone))
    }

    @Test
    fun runNowSummaryFollowsTheRun() {
        assertEquals(Strings.settingsScheduleRunningOnChange(), runNowSummary(true, true, "旧消息"))
        assertEquals(Strings.settingsScheduleRunningNotify(), runNowSummary(true, false, "旧消息"))
        assertEquals("旧消息", runNowSummary(false, true, "旧消息"))
        assertEquals(Strings.settingsScheduleRunNowHint(), runNowSummary(false, false, null))
    }

    @Test
    fun ruleSummarySaysTheAppAndTodaysFires() {
        val today = now.atZone(zone).toLocalDate()
        val rule =
            NotifyRule(id = "r1", name = "快递", packageName = "com.x", appLabel = "X", prompt = "看看")
        val nowMs = now.toEpochMilli()
        assertEquals("X", ruleSummary(rule, nowMs, zone))
        assertEquals("没有应用名时用包名", "com.x", ruleSummary(rule.copy(appLabel = " "), nowMs, zone))
        assertEquals(
            line(
                "X",
                Strings.notifyFiredToday(3),
                Strings.settingsScheduleLastOutcome(outcomeWord(RunOutcome.Done)),
            ),
            ruleSummary(
                rule.copy(firedDay = today, firedCount = 3, lastRun = TaskRun(1, RunOutcome.Done)),
                nowMs,
                zone,
            ),
        )
        assertEquals(
            "昨天触发的不算今天",
            "X",
            ruleSummary(rule.copy(firedDay = today.minusDays(1), firedCount = 3), nowMs, zone),
        )
        assertEquals(
            "正在跑时只说在跑",
            line(Harnesses.shortTitle(Harnesses.AGY), "X", Strings.settingsScheduleRunning()),
            ruleSummary(
                rule.copy(
                    harness = Harnesses.AGY,
                    firedDay = today,
                    firedCount = 1,
                    lastRun = TaskRun(1, RunOutcome.Running),
                ),
                nowMs,
                zone,
            ),
        )
    }
}
