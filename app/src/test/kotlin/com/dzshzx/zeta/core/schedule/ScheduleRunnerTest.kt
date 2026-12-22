package com.dzshzx.zeta.core.schedule

import android.Manifest
import android.app.AlarmManager
import android.app.Application
import android.app.Notification
import android.app.NotificationManager
import android.content.Context
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.Notifier
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.ZetaHubProtocol
import com.dzshzx.zeta.core.testRuntime
import com.dzshzx.zeta.core.useHost
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.tools.ScheduleTools
import java.time.Instant
import java.time.LocalDateTime
import java.time.LocalTime
import java.time.ZoneId
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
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

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class ScheduleRunnerTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val zone = ZoneId.systemDefault()
    private val runtimes = mutableListOf<ZetaRuntime>()

    private val alarms
        get() = shadowOf(app.getSystemService(AlarmManager::class.java)).scheduledAlarms

    @Before
    fun setUp() {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        ScheduleStore().update(app) { emptyList() }
        app.getSystemService(NotificationManager::class.java).cancelAll()
    }

    @After
    fun tearDown() {
        runtimes.forEach { runCatching { it.host.shutdown() } }
        runtimes.clear()
    }

    private val testHostId = "r-00000001"

    private fun setupRuntime(): Pair<ZetaRuntime, InMemoryHubTransport> {
        val seq = AtomicInteger(0)
        val convBySession = HashMap<String, String>()
        val transport =
            InMemoryHubTransport().apply {
                onCall("bg.open_and_send") { params ->
                    val session = (params["session_id"] as? JsonPrimitive)?.content.orEmpty()
                    val convId =
                        if (session.isNotEmpty()) {
                            convBySession.getOrPut(session) { "c${seq.incrementAndGet()}" }
                        } else {
                            "c${seq.incrementAndGet()}"
                        }
                    val cwd = (params["cwd"] as? JsonPrimitive)?.content.orEmpty()
                    val harness =
                        (params["harness"] as? JsonPrimitive)?.content?.ifEmpty { null }
                            ?: Harnesses.AGY
                    buildJsonObject {
                        put("conv_id", convId)
                        put("backend", testHostId)
                        put("session_id", session)
                        put("key", "k-$convId")
                        put("cwd", cwd)
                        put("harness", harness)
                        put("busy", true)
                    }
                }
            }
        val runtime = testRuntime(app, transport = transport).also(runtimes::add)
        runtime.deviceSettings.useHost()
        runtime.conversations.renewBlank()
        return runtime to transport
    }

    private fun idle() = shadowOf(Looper.getMainLooper()).idle()

    private fun drain(runtime: ZetaRuntime) {
        runtime.bridge.flush()
        idle()
    }

    private fun awaitBgOpen(
        runtime: ZetaRuntime,
        transport: InMemoryHubTransport,
    ): Pair<String, InMemoryHubTransport.RecordedCall> {
        val call = transport.awaitCall("bg.open_and_send")
        drain(runtime)
        val convId =
            runtime.conversations.liveConversations
                .mapNotNull { runtime.bridge.convIdOf(it) }
                .last()
        return convId to call
    }

    private val convSessions = HashMap<String, String>()

    private fun pushConvState(
        transport: InMemoryHubTransport,
        convId: String,
        busy: Boolean = true,
        session: String? = null,
        title: String? = null,
        prompts: JsonArray? = null,
        items: JsonArray? = null,
    ) {
        val effectiveSession = session?.also { convSessions[convId] = it } ?: convSessions[convId]
        val chat = buildJsonObject {
            put("conv_id", convId)
            put("backend", testHostId)
            put("connected", true)
            put("busy", busy)
            if (effectiveSession != null) put("session", effectiveSession)
            if (title != null) put("title", title)
            if (prompts != null) put("prompts", prompts)
            if (items != null) put("items", items)
        }
        transport.pushConversationsDelta(listOf(chat))
        idle()
    }

    private fun task(
        runtime: ZetaRuntime,
        id: String,
        rule: ScheduleRule,
        enabled: Boolean = true,
    ) =
        ScheduledTask(id, "任务 $id", "看一下", rule, enabled = enabled, backend = testHostId).also { t
            ->
            runtime.schedules.update(app) { it + t }
        }

    @Test
    fun earlyDeliveryArmsTheNextOccurrenceAfterThePlannedOne() {
        val (runtime, transport) = setupRuntime()
        val runner = runtime.platform.scheduleRunner
        val rule = ScheduleRule.Daily(LocalTime.of(9, 0))
        task(runtime, "daily", rule)
        val planned = Schedules.nextTrigger(rule, Instant.now(), zone)!!.toEpochMilli()

        runner.fire("daily", planned, now = planned - 5_000)

        val next = Schedules.nextTrigger(rule, Instant.ofEpochMilli(planned), zone)!!.toEpochMilli()
        assertEquals(listOf(next), alarms.map { it.triggerAtTime })
        assertNotEquals(planned, next)
        assertNotNull("这一次照样跑了", runtime.schedules.find(app, "daily")!!.lastRun)
        val (convId, _) = awaitBgOpen(runtime, transport)
        assertTrue(runner.isRunning("daily"))
        transport.pushEvent(
            ZetaHubProtocol.parseObject(
                """{"type":"turnFinished","conv_id":"$convId","backend":"$testHostId","outcome":"done"}""",
            ),
            eventSeq = transport.nextSeq(),
        )
        idle()
        assertFalse(runner.isRunning("daily"))
    }

    @Test
    fun aTaskThatWakesTheProcessWaitsForTheDeviceList() {
        val transport =
            InMemoryHubTransport().setPendingSnapshot().onCall("bg.open_and_send") {
                buildJsonObject {
                    put("conv_id", "c1")
                    put("backend", testHostId)
                    put("key", "k-c1")
                    put("busy", true)
                }
            }
        val runtime =
            testRuntime(app, transport = transport, syncInitialSnapshot = false).also(runtimes::add)
        val runner = runtime.platform.scheduleRunner
        task(runtime, "cold", ScheduleRule.Daily(LocalTime.of(9, 0)))

        runner.fire("cold", System.currentTimeMillis())
        drain(runtime)
        assertTrue("没有界面时也要自己叫起中枢", transport.isRunning)
        assertTrue("等设备清单期间算正在运行", runner.isRunning("cold"))
        assertNull("设备清单没到不算失败", runtime.schedules.find(app, "cold")!!.lastRun)

        runtime.deviceSettings.useHost()
        awaitBgOpen(runtime, transport)
        assertEquals(RunOutcome.Running, runtime.schedules.find(app, "cold")!!.lastRun!!.outcome)
    }

    @Test
    fun aTaskFailsWhenTheDeviceListNeverArrives() {
        val transport = InMemoryHubTransport().setPendingSnapshot()
        val runtime =
            testRuntime(app, transport = transport, syncInitialSnapshot = false).also(runtimes::add)
        val runner = runtime.platform.scheduleRunner
        task(runtime, "stuck", ScheduleRule.Daily(LocalTime.of(9, 0)))

        runner.fire("stuck", System.currentTimeMillis())
        shadowOf(Looper.getMainLooper()).idleFor(java.time.Duration.ofSeconds(30))

        assertFalse(runner.isRunning("stuck"))
        val last = runtime.schedules.find(app, "stuck")!!.lastRun!!
        assertEquals(RunOutcome.Failed, last.outcome)
        assertEquals(Strings.coreHubNotRunning(), last.summary)
    }

    @Test
    fun aOneOffTaskIsTurnedOffWhenItFires() {
        val (runtime, transport) = setupRuntime()
        val runner = runtime.platform.scheduleRunner
        val at = LocalDateTime.now().plusHours(1).withNano(0)
        task(runtime, "once", ScheduleRule.Once(at))

        runner.fire("once", at.atZone(zone).toInstant().toEpochMilli())

        val fired = runtime.schedules.find(app, "once")!!
        assertFalse(fired.enabled)
        assertNotNull(fired.lastRun)
        assertEquals("不再排下一次", emptyList<Any>(), alarms)
        val (convId, _) = awaitBgOpen(runtime, transport)
        assertTrue(runner.isRunning("once"))
        transport.pushEvent(
            ZetaHubProtocol.parseObject(
                """{"type":"turnFinished","conv_id":"$convId","backend":"$testHostId","outcome":"done"}""",
            ),
            eventSeq = transport.nextSeq(),
        )
        idle()
        assertFalse(runner.isRunning("once"))
    }

    @Test
    fun alarmsOfDeletedTasksAreCancelledAndDisabledTasksDoNotRun() {
        val (runtime, _) = setupRuntime()
        val runner = runtime.platform.scheduleRunner
        val at = System.currentTimeMillis() + 60_000
        ScheduleAlarms.arm(app, "gone", at)
        assertEquals(1, alarms.size)
        runner.fire("gone", at)
        assertEquals("任务删了，闹钟一并收掉", emptyList<Any>(), alarms)

        task(runtime, "off", ScheduleRule.Daily(LocalTime.of(9, 0)), enabled = false)
        runner.fire("off", at)
        assertNull("关掉的任务不跑", runtime.schedules.find(app, "off")!!.lastRun)
        assertFalse(runner.isRunning("off"))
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
        val (runtime, transport) = setupRuntime()
        val runner = runtime.platform.scheduleRunner
        val records = MemoryRecords()
        val spec =
            RunSpec(
                id = "t",
                name = "巡检",
                prompt = "看一下",
                backend = testHostId,
                cwd = null,
                model = null,
                permissionMode = "default",
                newSession = false,
                sessionId = null,
                hint = "",
            )
        assertNull(runner.start(records, spec, manual = false))
        val (convId, _) = awaitBgOpen(runtime, transport)
        assertEquals(RunOutcome.Running, records.record.lastRun?.outcome)

        pushConvState(transport, convId, busy = true, session = "s-new")
        assertEquals("s-new", records.record.sessionId)
        assertEquals("s-new", records.record.lastRun?.sessionId)
        assertTrue(runner.isRunning(records, "t"))

        val promptArr = buildJsonArray {
            add(
                buildJsonObject {
                    put("kind", "permission")
                    put("request_id", "r1")
                    put("tool_name", "Bash")
                    put("notice", "Claude 想用 Bash")
                    putJsonObject("look") {
                        put("icon", "terminal")
                        put("title", "列出文件")
                    }
                },
            )
        }
        pushConvState(transport, convId, busy = true, session = "s-new", prompts = promptArr)
        val asked = confirmation()
        assertNotNull("等确认时应提醒", asked)
        val title = asked!!.extras.getCharSequence(Notification.EXTRA_TITLE).toString()
        assertTrue(title, title.endsWith(Strings.scheduleNeedsConfirmTitle("巡检")))
        app.getSystemService(NotificationManager::class.java).cancelAll()
        pushConvState(
            transport,
            convId,
            busy = true,
            session = "s-new",
            title = "巡检中",
            prompts = promptArr,
        )
        assertNull("同一个请求只提醒一次", confirmation())

        pushConvState(
            transport,
            convId,
            busy = false,
            session = "s-new",
            prompts = buildJsonArray {},
        )
        assertFalse(runner.isRunning(records, "t"))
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
            backend = testHostId,
            cwd = null,
            model = null,
            permissionMode = permissionMode,
            newSession = newSession,
            sessionId = sessionId,
            hint = "",
            onlyOnChange = onlyOnChange,
        )

    private fun started(transport: InMemoryHubTransport, convId: String, session: String) {
        pushConvState(transport, convId, busy = true, session = session)
    }

    private fun answered(transport: InMemoryHubTransport, convId: String, answer: String) {
        val items = buildJsonArray {
            add(
                buildJsonObject {
                    put("full", true)
                    put("at", 0)
                    put("remove", 0)
                    put(
                        "items",
                        buildJsonArray {
                            add(
                                buildJsonObject {
                                    put("kind", "user")
                                    put("id", "u1")
                                    put("text", "看一下")
                                },
                            )
                            add(
                                buildJsonObject {
                                    put("kind", "answer")
                                    put("id", "a1")
                                    put("text", answer)
                                },
                            )
                        },
                    )
                },
            )
        }
        pushConvState(transport, convId, busy = false, items = items)
    }

    @Test
    fun runsSendTheTasksModeAndRulesButTheUsersOwnMessageDoesNot() {
        val (runtime, transport) = setupRuntime()
        val runner = runtime.platform.scheduleRunner
        val records = MemoryRecords()
        assertNull(runner.start(records, spec("bypassPermissions"), manual = false))
        val (convId, first) = awaitBgOpen(runtime, transport)
        assertEquals("bypassPermissions", (first.params["mode"] as? JsonPrimitive)?.content)
        assertEquals(ScheduleTools.unattendedRules, first.params["rules"])
        started(transport, convId, "s1")
        answered(transport, convId, "第一次跑完")
        assertFalse(runner.isRunning(records, "t"))

        val chat = runtime.conversations.findConversation("s1")!!
        chat.send("我自己发的")
        val mine = transport.awaitCall("chat.send")
        drain(runtime)
        assertEquals(convId, (mine.params["conv_id"] as? JsonPrimitive)?.content)
        assertNull("用户自己发的不带模式：${mine.params}", mine.params["mode"])
        assertNull("用户自己发的不带规则：${mine.params}", mine.params["rules"])
        pushConvState(transport, convId, busy = false, session = "s1")

        assertNull(
            runner.start(
                records,
                spec("bypassPermissions", sessionId = records.record.sessionId),
                manual = false,
            ),
        )
        val second = transport.awaitCall("bg.open_and_send")
        drain(runtime)
        assertEquals("第二次接着同一个对话", "s1", (second.params["session_id"] as? JsonPrimitive)?.content)
        assertEquals("bypassPermissions", (second.params["mode"] as? JsonPrimitive)?.content)
        assertEquals(ScheduleTools.unattendedRules, second.params["rules"])
    }

    @Test
    fun onlyOnChangeStaysQuietUntilTheReportHasNews() {
        val (runtime, transport) = setupRuntime()
        val runner = runtime.platform.scheduleRunner
        val records = MemoryRecords()
        val report = { session: String, json: String ->
            val run = runtime.conversations.findConversation(session)!!.unattended as UnattendedRun
            ScheduleTools.report(Json.parseToJsonElement(json).jsonObject, run)
        }

        runner.start(records, spec(newSession = true, onlyOnChange = true), manual = false)
        val (first, _) = awaitBgOpen(runtime, transport)
        started(transport, first, "s1")
        report("s1", """{"outcome":"no_change","summary":"还是 2999，没有降价"}""")
        answered(transport, first, "没有变化：还是 2999。")
        val quiet = records.record.lastRun!!
        assertEquals(RunOutcome.NoChange, quiet.outcome)
        assertEquals("还是 2999，没有降价", quiet.summary)
        assertNull("没有变化不发通知", confirmation())

        runner.start(records, spec(newSession = true, onlyOnChange = true), manual = false)
        val (second, _) = awaitBgOpen(runtime, transport)
        assertNotEquals("每次开新对话", first, second)
        started(transport, second, "s2")
        report("s2", """{"outcome":"deliver","summary":"降到 2799 了，比上次便宜 200"}""")
        answered(transport, second, "降价了：2799。")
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

    private fun assertSchedulePlaintext(
        notification: Notification?,
        expectedTitlePart: String,
        expectedTextPart: String,
    ) {
        assertNotNull("应发出定时任务通知", notification)
        assertTrue("断言正文片段不能为空", expectedTextPart.isNotBlank())
        assertNull("不再附带脱敏 publicVersion", notification!!.publicVersion)
        val title = notification.extras.getCharSequence(Notification.EXTRA_TITLE).toString()
        val text = notification.extras.getCharSequence(Notification.EXTRA_TEXT).toString()
        assertTrue("标题应保留原文（实得：$title）", title.contains(expectedTitlePart))
        assertTrue("正文应保留原文（实得：$text）", text.contains(expectedTextPart))
    }

    @Test
    fun failSyncPendingAndFinishNotificationsKeepPlaintextWhenLocked() {
        val keyguard = shadowOf(app.getSystemService(android.app.KeyguardManager::class.java))
        val power = shadowOf(app.getSystemService(android.os.PowerManager::class.java))
        keyguard.setKeyguardLocked(true)
        power.setIsInteractive(false)
        try {
            val (runtime, transport) = setupRuntime()
            val runner = runtime.platform.scheduleRunner
            val taskName = "每日账单巡检"
            val promptDetail = "ls -la /tmp/reports"
            val answerSummary = "今日巡检正常 9876"
            val records =
                object : RunRecords {
                    var record =
                        RunRecord(lastRun = null, skips = 0, lastSkip = null, sessionId = null)
                    override val kind = "test"
                    override val fallbackName = "测试任务"

                    override fun name(context: Context, id: String) = taskName

                    override fun update(
                        context: Context,
                        id: String,
                        change: (RunRecord) -> RunRecord,
                    ) {
                        record = change(record)
                    }
                }

            // 1. fail() 锁屏仍保留任务名与报错原文
            val missingHostSpec =
                RunSpec(
                    id = "t-fail",
                    name = taskName,
                    prompt = "检查",
                    backend = "r-missing",
                    cwd = null,
                    model = null,
                    permissionMode = "default",
                    newSession = true,
                    sessionId = null,
                    hint = "",
                )
            val reason = runner.start(records, missingHostSpec, manual = false)
            assertNotNull(reason)
            val failNote =
                shadowOf(app.getSystemService(NotificationManager::class.java))
                    .getNotification("test:t-fail", Notifier.ID_SCHEDULE)
            assertSchedulePlaintext(failNote, taskName, reason!!)

            // 2. syncPending() 锁屏仍保留任务名与待确认详情
            val runSpec =
                RunSpec(
                    id = "t",
                    name = taskName,
                    prompt = "看一下",
                    backend = testHostId,
                    cwd = null,
                    model = null,
                    permissionMode = "default",
                    newSession = false,
                    sessionId = null,
                    hint = "",
                )
            assertNull(runner.start(records, runSpec, manual = false))
            val (convId, _) = awaitBgOpen(runtime, transport)
            val promptArr = buildJsonArray {
                add(
                    buildJsonObject {
                        put("kind", "permission")
                        put("request_id", "r-plain")
                        put("tool_name", "Bash")
                        put("notice", promptDetail)
                        putJsonObject("look") {
                            put("icon", "terminal")
                            put("title", promptDetail)
                        }
                    },
                )
            }
            pushConvState(
                transport,
                convId,
                busy = true,
                session = "s-plain",
                prompts = promptArr,
            )
            assertSchedulePlaintext(confirmation(), taskName, promptDetail)

            // 3. finish() 锁屏仍保留任务名与回答正文
            app.getSystemService(NotificationManager::class.java).cancelAll()
            pushConvState(
                transport,
                convId,
                busy = true,
                session = "s-plain",
                prompts = buildJsonArray {},
            )
            answered(transport, convId, answerSummary)
            assertSchedulePlaintext(confirmation(), taskName, answerSummary)
        } finally {
            keyguard.setKeyguardLocked(false)
            power.setIsInteractive(true)
        }
    }
}
