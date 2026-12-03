package com.dzshzx.zeta.core.schedule

import android.Manifest
import android.app.AlarmManager
import android.app.Application
import android.app.Notification
import android.app.NotificationManager
import android.content.Context
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.Notifier
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.tools.ScheduleTools
import com.dzshzx.zeta.shots.Fixtures
import java.time.Duration
import java.time.Instant
import java.time.LocalDateTime
import java.time.LocalTime
import java.time.ZoneId
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 定时任务的闹钟到点（[ScheduleRunner.fire]）和跑的期间的检查（每 2 秒一轮）：下一次从排定的时刻往后排、一次性的跑完就关、删掉的任务收掉闹钟；
 * 会话号一到就记下、等确认时提醒一次、闲下来收尾。核心是 [FakeCore]，主线程的时钟由测试拨。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class ScheduleRunnerTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val zone = ZoneId.systemDefault()

    private val alarms
        get() = shadowOf(app.getSystemService(AlarmManager::class.java)).scheduledAlarms

    @Before
    fun setUp() {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        ScheduleStore.update(app) { emptyList() }
    }

    private fun core(): FakeCore = FakeCore().install(Fixtures.readyHub(app))

    /** 主线程的时钟拨过一轮检查。 */
    private fun nextRound() = shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(2_100))

    private fun idle() = shadowOf(Looper.getMainLooper()).idle()

    private fun task(id: String, rule: ScheduleRule, enabled: Boolean = true) =
        ScheduledTask(id, "任务 $id", "看一下", rule, enabled = enabled, backend = Backends.LOCAL)
            .also { t -> ScheduleStore.update(app) { it + t } }

    @Test
    fun earlyDeliveryArmsTheNextOccurrenceAfterThePlannedOne() {
        core()
        val rule = ScheduleRule.Daily(LocalTime.of(9, 0))
        task("daily", rule)
        val planned = Schedules.nextTrigger(rule, Instant.now(), zone)!!.toEpochMilli()

        // 闹钟早了 5 秒送达：下一次不能还是这一次
        ScheduleRunner.fire(app, "daily", planned, now = planned - 5_000)

        val next = Schedules.nextTrigger(rule, Instant.ofEpochMilli(planned), zone)!!.toEpochMilli()
        assertEquals(listOf(next), alarms.map { it.triggerAtTime })
        assertNotEquals(planned, next)
        assertNotNull("这一次照样跑了", ScheduleStore.find(app, "daily")!!.lastRun)
        nextRound()
        assertFalse(ScheduleRunner.isRunning("daily"))
    }

    @Test
    fun aOneOffTaskIsTurnedOffWhenItFires() {
        core()
        val at = LocalDateTime.now().plusHours(1).withNano(0)
        task("once", ScheduleRule.Once(at))

        ScheduleRunner.fire(app, "once", at.atZone(zone).toInstant().toEpochMilli())

        val fired = ScheduleStore.find(app, "once")!!
        assertFalse(fired.enabled)
        assertNotNull(fired.lastRun)
        assertEquals("不再排下一次", emptyList<Any>(), alarms)
        nextRound()
        assertFalse(ScheduleRunner.isRunning("once"))
    }

    @Test
    fun alarmsOfDeletedTasksAreCancelledAndDisabledTasksDoNotRun() {
        core()
        val at = System.currentTimeMillis() + 60_000
        ScheduleAlarms.arm(app, "gone", at)
        assertEquals(1, alarms.size)
        ScheduleRunner.fire(app, "gone", at)
        assertEquals("任务删了，闹钟一并收掉", emptyList<Any>(), alarms)

        task("off", ScheduleRule.Daily(LocalTime.of(9, 0)), enabled = false)
        ScheduleRunner.fire(app, "off", at)
        assertNull("关掉的任务不跑", ScheduleStore.find(app, "off")!!.lastRun)
        assertFalse(ScheduleRunner.isRunning("off"))
    }

    private class MemoryRecords : RunRecords {
        var record = RunRecord(lastRun = null, skips = 0, lastSkip = null, sessionId = null)
        override val kind = "test"
        override val fallbackName = "测试任务"

        override fun name(context: Context, id: String) = "巡检"

        override fun update(context: Context, id: String, change: (RunRecord) -> RunRecord) {
            record = change(record)
        }
    }

    private fun confirmation(): Notification? =
        shadowOf(app.getSystemService(NotificationManager::class.java))
            .getNotification("test:t", Notifier.ID_SCHEDULE)

    @Test
    fun eachRoundRecordsTheSessionAsksOnceAndFinishesWhenIdle() {
        val core = core()
        val records = MemoryRecords()
        val spec =
            RunSpec(
                id = "t",
                name = "巡检",
                prompt = "看一下",
                backend = Backends.LOCAL,
                cwd = null,
                model = null,
                permissionMode = "default",
                newSession = false,
                sessionId = null,
                hint = "",
            )
        assertNull(ScheduleRunner.start(app, records, spec, manual = false))
        val conv = core.next("conv.open").conv
        idle()
        core.state(conv) { it.copy(busy = true) }
        idle()
        assertEquals(RunOutcome.Running, records.record.lastRun?.outcome)

        // 会话号到了：下一轮就记下，接着同一个对话的任务以后接着它
        core.state(conv) { it.copy(session = "s-new") }
        nextRound()
        assertEquals("s-new", records.record.sessionId)
        assertEquals("s-new", records.record.lastRun?.sessionId)
        assertTrue(ScheduleRunner.isRunning(records, "t"))

        // 等确认：没人看着这个对话时提醒一次，同一个请求之后几轮不再提醒
        val request =
            PermissionRequest(
                requestId = "r1",
                toolName = "Bash",
                input = JsonObject(emptyMap()),
                notice = "Claude 想用 Bash",
                look = ToolLook(icon = "terminal", title = "列出文件"),
            )
        core.state(conv) { it.copy(prompts = listOf(request)) }
        nextRound()
        val asked = confirmation()
        assertNotNull("等确认时应提醒", asked)
        // 测试版的通知标题前面另有版本名
        val title = asked!!.extras.getCharSequence(Notification.EXTRA_TITLE).toString()
        assertTrue(title, title.endsWith(Strings.scheduleNeedsConfirmTitle("巡检")))
        app.getSystemService(NotificationManager::class.java).cancelAll()
        nextRound()
        assertNull("同一个请求只提醒一次", confirmation())

        // 回应了、答完了：下一轮收尾，不再算在跑
        core.state(conv) { it.copy(prompts = emptyList(), busy = false) }
        nextRound()
        assertFalse(ScheduleRunner.isRunning(records, "t"))
        assertNotEquals(RunOutcome.Running, records.record.lastRun?.outcome)
        assertEquals("s-new", records.record.sessionId)
    }

    private fun spec(
        permissionMode: String = "default",
        newSession: Boolean = false,
        sessionId: String? = null,
        onlyOnChange: Boolean = false,
    ) =
        RunSpec(
            id = "t",
            name = "巡检",
            prompt = "看一下",
            backend = Backends.LOCAL,
            cwd = null,
            model = null,
            permissionMode = permissionMode,
            newSession = newSession,
            sessionId = sessionId,
            hint = "",
            onlyOnChange = onlyOnChange,
        )

    /** 核心那边这一轮开始、拿到会话号 [session]，检查一轮记下它。 */
    private fun started(core: FakeCore, conv: String, session: String) {
        idle()
        core.state(conv) { it.copy(busy = true, session = session) }
        nextRound()
    }

    /** 核心那边这一轮答完（对话里是指令和回答 [answer]），检查一轮收尾。 */
    private fun answered(core: FakeCore, conv: String, answer: String) {
        core.push(
            """{"type":"conv.items","conv":"$conv","full":true,"items":[""" +
                """{"kind":"user","id":"u1","text":"看一下"},{"kind":"answer","id":"a1","text":"$answer"}]}""",
        )
        core.state(conv) { it.copy(busy = false) }
        nextRound()
    }

    /**
     * 每条消息按发的人的权限模式跑：定时任务的两次都带着任务定的模式和拦管理工具的规则，第二次接着第一次开的同一个对话；
     * 中间用户在这个对话里自己发的一条两样都不带（核心按用户的模式跑、撤掉规则，见 helper 的
     * TestEachMessageRunsInItsSendersModeThroughCore）。
     */
    @Test
    fun runsSendTheTasksModeAndRulesButTheUsersOwnMessageDoesNot() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val records = MemoryRecords()
        assertNull(ScheduleRunner.start(app, records, spec("bypassPermissions"), manual = false))
        val conv = core.next("conv.open").conv
        val first = core.next("conv.send")
        assertEquals("bypassPermissions", first.str("mode"))
        assertEquals(ScheduleTools.unattendedRules, first.params["rules"])
        started(core, conv, "s1")
        answered(core, conv, "第一次跑完")
        assertFalse(ScheduleRunner.isRunning(records, "t"))

        val chat = hub.findConversation("s1")!!
        chat.send("我自己发的")
        val mine = core.next("conv.send")
        assertEquals(conv, mine.conv)
        assertNull("用户自己发的不带模式：${mine.params}", mine.params["mode"])
        assertNull("用户自己发的不带规则：${mine.params}", mine.params["rules"])
        core.state(conv) { it.copy(busy = false) }
        idle()

        assertNull(
            ScheduleRunner.start(
                app,
                records,
                spec("bypassPermissions", sessionId = records.record.sessionId),
                manual = false,
            ),
        )
        val second = core.next("conv.send")
        assertEquals("第二次接着同一个对话", conv, second.conv)
        assertEquals("bypassPermissions", second.str("mode"))
        assertEquals(ScheduleTools.unattendedRules, second.params["rules"])
    }

    /**
     * 只在有变化时提醒，跑两次：第一次 Claude 上报没有变化，记成没有变化、不发通知；第二次上报有结果，记成完成，通知的正文是上报的摘要。 上报走手机工具
     * report_scheduled_run 那条路（[ScheduleTools.report]），记在跑它的对话挂着的这次运行上。
     */
    @Test
    fun onlyOnChangeStaysQuietUntilTheReportHasNews() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val records = MemoryRecords()
        val report = { session: String, json: String ->
            val run = hub.findConversation(session)!!.unattended as UnattendedRun
            ScheduleTools.report(Json.parseToJsonElement(json).jsonObject, run)
        }

        ScheduleRunner.start(
            app,
            records,
            spec(newSession = true, onlyOnChange = true),
            manual = false,
        )
        val first = core.next("conv.open").conv
        started(core, first, "s1")
        report("s1", """{"outcome":"no_change","summary":"还是 2999，没有降价"}""")
        answered(core, first, "没有变化：还是 2999。")
        val quiet = records.record.lastRun!!
        assertEquals(RunOutcome.NoChange, quiet.outcome)
        assertEquals("还是 2999，没有降价", quiet.summary)
        assertNull("没有变化不发通知", confirmation())

        ScheduleRunner.start(
            app,
            records,
            spec(newSession = true, onlyOnChange = true),
            manual = false,
        )
        val second = core.next("conv.open").conv
        assertNotEquals("每次开新对话", first, second)
        started(core, second, "s2")
        report("s2", """{"outcome":"deliver","summary":"降到 2799 了，比上次便宜 200"}""")
        answered(core, second, "降价了：2799。")
        val news = records.record.lastRun!!
        assertEquals(RunOutcome.Done, news.outcome)
        assertEquals("降到 2799 了，比上次便宜 200", news.summary)
        val notified = confirmation()
        assertNotNull("有结果要发通知", notified)
        assertEquals(
            "降到 2799 了，比上次便宜 200",
            notified!!.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
    }
}
