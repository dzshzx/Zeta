package com.dzshzx.zeta.phone.tools

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PhoneHost
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.schedule.RunReport
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.core.schedule.UnattendedRun
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.UiLanguage
import java.io.File
import java.time.DayOfWeek
import java.time.Instant
import java.time.LocalDateTime
import java.time.LocalTime
import java.time.ZoneId
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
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
class ScheduleToolsTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val shanghai = ZoneId.of("Asia/Shanghai")
    private val now: Instant = LocalDateTime.parse("2026-11-19T10:00").atZone(shanghai).toInstant()

    private fun args(json: String): JsonObject = Json.parseToJsonElement(json).jsonObject

    private fun text(result: JsonObject): String =
        ((result["content"] as JsonArray)[0] as JsonObject).str("text").orEmpty()

    private fun failed(result: JsonObject) = result.bool("isError") == true

    private val daily =
        ScheduledTask(
            id = "t1",
            name = "早报",
            prompt = "汇总通知",
            rule = ScheduleRule.Daily(LocalTime.of(8, 0)),
            newSession = false,
            sessionId = "s-1",
            created = 1,
        )

    private fun update(task: ScheduledTask, json: String) =
        ScheduleTools.updated(task, args(json), now, shanghai)

    @Before
    fun clear() {
        ZetaRuntime.setForTest(null)
        ScheduleStore.forContext(app).update(app) { emptyList() }
    }

    @After
    fun tearDown() {
        ZetaRuntime.setForTest(null)
    }

    @Test
    fun unattendedRulesDenyOnlyZetasManagingTools() {
        assertEquals(
            listOf(
                "create_scheduled_task",
                "list_scheduled_tasks",
                "update_scheduled_task",
                "delete_scheduled_task",
                "run_scheduled_task",
                "report_scheduled_run",
            ),
            ScheduleTools.tools.map { it.name },
        )
        val sharedRules =
            Json.parseToJsonElement(File("../helper/testdata/unattended-rules.json").readText())
                .jsonObject
        assertEquals(sharedRules, ScheduleTools.unattendedRules)
        assertEquals(
            """{"deny":["mcp__zeta-phone-use__create_scheduled_task","mcp__zeta-phone-use__list_scheduled_tasks","mcp__zeta-phone-use__update_scheduled_task",""" +
                """"mcp__zeta-phone-use__delete_scheduled_task","mcp__zeta-phone-use__run_scheduled_task"],"allow":["mcp__zeta-phone-use__report_scheduled_run"]}""",
            ScheduleTools.unattendedRules.toString(),
        )
        val run = UnattendedRun(onlyOnChange = true)
        assertTrue(failed(ScheduleTools.refusal("run_scheduled_task", run)!!))
        assertNull(ScheduleTools.refusal("report_scheduled_run", run))
        assertNull(ScheduleTools.refusal("run_scheduled_task", null))
    }

    @Test
    fun callCarriesTheUnattendedRun() {
        val run = UnattendedRun(onlyOnChange = true)
        val inRun = CallContext(app, "r-1", run)
        val create = """{"name":"x","prompt":"y","repeat":"daily","time":"08:00"}"""
        assertTrue(failed(ScheduleTools.call(inRun, "create_scheduled_task", args(create))))
        assertTrue(failed(ScheduleTools.call(inRun, "list_scheduled_tasks", args("{}"))))
        assertEquals(emptyList<ScheduledTask>(), ScheduleStore.forContext(app).load(app))
        assertFalse(
            failed(
                ScheduleTools.call(
                    inRun,
                    "report_scheduled_run",
                    args("""{"outcome":"deliver","summary":"到货了"}"""),
                ),
            ),
        )
        assertEquals(RunReport(changed = true, summary = "到货了"), run.report)
        val plain = CallContext(app, "r-1")
        assertEquals("还没有定时任务", text(ScheduleTools.call(plain, "list_scheduled_tasks", args("{}"))))
        assertTrue(
            "不用上报" in
                text(
                    ScheduleTools.call(
                        plain,
                        "report_scheduled_run",
                        args("""{"outcome":"no_change","summary":"x"}"""),
                    ),
                ),
        )
    }

    @Test
    fun clientsOutsideZetaCannotCreateTasks() {
        val local = CallContext(app, PhoneHost.LOCAL_BRIDGE_BACKEND)
        val create = """{"name":"x","prompt":"y","repeat":"daily","time":"08:00"}"""
        assertTrue(failed(ScheduleTools.call(local, "create_scheduled_task", args(create))))
        assertEquals(
            "建了也没有主机可跑",
            emptyList<ScheduledTask>(),
            ScheduleStore.forContext(app).load(app),
        )
    }

    @Test
    fun repliesToClaudeStayInTheSourceLanguage() {
        ScheduleStore.forContext(app).update(app) { listOf(daily.copy(backend = "r-1")) }
        val zh = Schedules.describe(daily.rule)
        UiLanguage.current = UiLanguage.ENGLISH
        try {
            val en = Schedules.describe(daily.rule)
            assertNotEquals(zh, en)
            val listed =
                text(
                    ScheduleTools.call(
                        CallContext(app, "r-1"),
                        "list_scheduled_tasks",
                        args("{}"),
                    ),
                )
            assertTrue(listed, zh in listed && en !in listed)
            assertEquals(UiLanguage.ENGLISH, UiLanguage.current)
        } finally {
            UiLanguage.current = UiLanguage.SOURCE
        }
    }

    @Test
    fun reportIsRecordedOnTheRun() {
        val run = UnattendedRun(onlyOnChange = true)
        val quiet =
            ScheduleTools.report(args("""{"outcome":"no_change","summary":"价格还是 2999"}"""), run)
        assertFalse(failed(quiet))
        assertEquals(RunReport(changed = false, summary = "价格还是 2999"), run.report)
        assertTrue(
            failed(ScheduleTools.report(args("""{"outcome":"deliver","summary":" "}"""), run)),
        )
        assertTrue(failed(ScheduleTools.report(args("""{"outcome":"maybe","summary":"x"}"""), run)))
        ScheduleTools.report(args("""{"outcome":"deliver","summary":"降到 2799 了"}"""), run)
        assertEquals(RunReport(changed = true, summary = "降到 2799 了"), run.report)
        val idle = ScheduleTools.report(args("""{"outcome":"no_change","summary":"x"}"""), null)
        assertTrue(!failed(idle) && "不用上报" in text(idle))
        val always = UnattendedRun(onlyOnChange = false)
        assertTrue(
            "不用上报" in
                text(
                    ScheduleTools.report(args("""{"outcome":"no_change","summary":"x"}"""), always),
                ),
        )
        assertNull(always.report)
    }

    @Test
    fun updateChangesOnlyWhatIsGiven() {
        val renamed = update(daily, """{"id":"t1","name":"晨报","only_on_change":true}""")
        assertEquals(daily.copy(name = "晨报", onlyOnChange = true), renamed)
        assertEquals(
            daily.copy(rule = ScheduleRule.Daily(LocalTime.of(9, 30))),
            update(daily, """{"id":"t1","time":"09:30"}"""),
        )
        assertNull(update(daily, """{"id":"t1","new_session":true}""").sessionId)
        val custom = daily.copy(cwd = "/workspace/a", model = "opus", permissionMode = "plan")
        assertEquals(
            daily,
            update(custom, """{"id":"t1","cwd":"","model":"","permission_mode":""}"""),
        )
        assertEquals(custom, update(custom, """{"id":"t1","cwd":null}"""))
        assertEquals(
            "permission_mode 只能是 default、acceptEdits、plan、auto",
            runCatching { update(daily, """{"id":"t1","permission_mode":"yolo"}""") }
                .exceptionOrNull()
                ?.message,
        )
    }

    @Test
    fun codexTakesPermissionPicks() {
        fun create(mode: String) =
            ScheduleTools.call(
                CallContext(app, "r-1", harness = Harnesses.CODEX),
                "create_scheduled_task",
                args(
                    """{"name":"巡检","prompt":"看看日志","repeat":"daily","time":"09:00","permission_mode":"$mode"}""",
                ),
            )
        assertFalse(failed(create("")))
        val unset = ScheduleStore.forContext(app).load(app).single()
        assertEquals(
            "没写权限的任务用自动审核，不照设置",
            "approval_policy=on-request,approvals_reviewer=auto_review",
            unset.permissionMode,
        )
        ScheduleStore.forContext(app).update(app) { emptyList() }
        val bad = create("yolo")
        assertTrue(failed(bad))
        assertTrue(
            text(bad),
            "config，或用逗号连起来的「键=值」（没写的键照设备设置）：approval_policy=never|on-request, " +
                "approvals_reviewer=user|auto_review, sandbox_mode=read-only|workspace-write|danger-full-access" in
                text(bad),
        )
        val created = create("approval_policy=never,sandbox_mode=read-only")
        assertFalse(text(created), failed(created))
        assertEquals(
            "approval_policy=never,sandbox_mode=read-only",
            ScheduleStore.forContext(app).load(app).single().permissionMode,
        )
    }

    @Test
    fun agyModesAndAllowAllValidation() {
        val created =
            ScheduleTools.call(
                CallContext(app, "r-1", harness = Harnesses.AGY),
                "create_scheduled_task",
                args(
                    """{"name":"巡检","prompt":"看看日志","repeat":"daily","time":"09:00","permission_mode":"plan","allow_all":true}""",
                ),
            )
        assertFalse(text(created), failed(created))
        val agyTask = ScheduleStore.forContext(app).load(app).single()
        assertEquals(Harnesses.AGY, agyTask.harness)
        assertEquals("plan", agyTask.permissionMode)
        assertTrue(agyTask.allowAll)
        val desc = ScheduleTools.describe(agyTask, now, shanghai)
        assertTrue(desc, "工具 Antigravity" in desc && "权限模式 plan" in desc && "全部放行" in desc)

        val badAgyCreate =
            ScheduleTools.call(
                CallContext(app, "r-1", harness = Harnesses.AGY),
                "create_scheduled_task",
                args(
                    """{"name":"坏任务","prompt":"看看","repeat":"daily","time":"09:00","permission_mode":"bypassPermissions"}""",
                ),
            )
        assertTrue(failed(badAgyCreate))
        assertTrue(
            text(badAgyCreate),
            "permission_mode 只能是 default、acceptEdits、plan、auto" in text(badAgyCreate),
        )

        val badCodexCreate =
            ScheduleTools.call(
                CallContext(app, "r-1", harness = Harnesses.CODEX),
                "create_scheduled_task",
                args(
                    """{"name":"坏任务","prompt":"看看","repeat":"daily","time":"09:00","allow_all":true}""",
                ),
            )
        assertTrue(failed(badCodexCreate))

        val codexDanger =
            daily.copy(
                harness = Harnesses.CODEX,
                permissionMode = "approval_policy=never,sandbox_mode=danger-full-access",
            )
        val switched = update(codexDanger, """{"id":"t1","harness":"agy"}""")
        assertEquals(Harnesses.AGY, switched.harness)
        assertEquals("auto", switched.permissionMode)
        assertTrue(switched.allowAll)

        val planned =
            update(codexDanger, """{"id":"t1","harness":"agy","permission_mode":"plan"}""")
        assertEquals("plan", planned.permissionMode)
        assertFalse(planned.allowAll)

        val migrated =
            update(
                codexDanger,
                """{"id":"t1","harness":"agy","permission_mode":"auto","allow_all":true}""",
            )
        assertEquals(Harnesses.AGY, migrated.harness)
        assertEquals("auto", migrated.permissionMode)
        assertTrue(migrated.allowAll)

        val backToCodex = update(migrated, """{"id":"t1","harness":"codex"}""")
        assertEquals(Harnesses.CODEX, backToCodex.harness)
        assertFalse(backToCodex.allowAll)
    }

    @Test
    fun scheduleFieldsMergeIntoTheOldRule() {
        val weekly =
            daily.copy(rule = ScheduleRule.Weekly(setOf(DayOfWeek.MONDAY), LocalTime.of(8, 0)))
        assertEquals(
            ScheduleRule.Weekly(setOf(DayOfWeek.TUESDAY, DayOfWeek.FRIDAY), LocalTime.of(8, 0)),
            update(weekly, """{"id":"t1","days":["tue","fri"]}""").rule,
        )
        assertEquals(
            ScheduleRule.Weekly(setOf(DayOfWeek.SATURDAY), LocalTime.of(8, 0)),
            update(daily, """{"id":"t1","repeat":"weekly","days":["sat"]}""").rule,
        )
        assertTrue(
            runCatching { update(daily, """{"id":"t1","repeat":"weekly"}""") }.exceptionOrNull()
                is BadInput,
        )
        val interval =
            daily.copy(rule = ScheduleRule.Interval(3, LocalDateTime.parse("2026-11-19T06:00")))
        assertEquals(
            ScheduleRule.Interval(6, LocalDateTime.parse("2026-11-19T06:00")),
            update(interval, """{"id":"t1","every_hours":6}""").rule,
        )
        val once = daily.copy(rule = ScheduleRule.Once(LocalDateTime.parse("2026-11-20T08:00")))
        assertEquals(
            ScheduleRule.Once(LocalDateTime.parse("2026-11-20T21:15")),
            update(once, """{"id":"t1","time":"21:15"}""").rule,
        )
        assertTrue(
            runCatching { update(daily, """{"id":"t1","time":"9点"}""") }.exceptionOrNull()
                is BadInput,
        )
    }

    @Test
    fun changingTheScheduleTurnsATaskBackOn() {
        val ran =
            daily.copy(
                rule = ScheduleRule.Once(LocalDateTime.parse("2026-11-18T08:00")),
                enabled = false,
            )
        assertEquals(ran.copy(name = "旧提醒"), update(ran, """{"id":"t1","name":"旧提醒"}"""))
        val again = update(ran, """{"id":"t1","at":"2026-11-21T08:00"}""")
        assertTrue(again.enabled)
        assertEquals(ScheduleRule.Once(LocalDateTime.parse("2026-11-21T08:00")), again.rule)
        assertFalse(update(ran, """{"id":"t1","at":"2026-11-21T08:00","enabled":false}""").enabled)
        val past = runCatching {
            update(ran, """{"id":"t1","at":"2026-11-19T09:00"}""")
        }
            .exceptionOrNull()
            ?.message
            .orEmpty()
        assertTrue(past, past.startsWith("所选时间已过") && "2026-11-19T10:00" in past)
        assertFalse(update(daily, """{"id":"t1","enabled":false}""").enabled)
    }

    @Test
    fun toolsReadAndWriteTheStore() {
        val created =
            ScheduleTools.call(
                CallContext(app, "r-1"),
                "create_scheduled_task",
                args(
                    """{"name":"价格监控","prompt":"看看降价没有","repeat":"interval","every_hours":3,"only_on_change":true}""",
                ),
            )
        assertFalse(text(created), failed(created))
        val task = ScheduleStore.forContext(app).load(app).single()
        assertTrue(task.onlyOnChange)
        val updated =
            ScheduleTools.call(
                CallContext(app, "r-1"),
                "update_scheduled_task",
                args("""{"id":"${task.id}","every_hours":6,"only_on_change":false}"""),
            )
        assertFalse(text(updated), failed(updated))
        assertTrue(text(updated), "每 6 小时" in text(updated))
        val saved = ScheduleStore.forContext(app).load(app).single()
        assertEquals(6, (saved.rule as ScheduleRule.Interval).hours)
        assertFalse(saved.onlyOnChange)
        assertTrue(
            "没有要改的" in
                text(
                    ScheduleTools.call(
                        CallContext(app, "r-1"),
                        "update_scheduled_task",
                        args("""{"id":"${task.id}"}"""),
                    ),
                ),
        )
        assertTrue(
            failed(
                ScheduleTools.call(
                    CallContext(app, "r-1"),
                    "update_scheduled_task",
                    args("""{"id":"nope","name":"x"}"""),
                ),
            ),
        )
        assertTrue(
            failed(
                ScheduleTools.call(
                    CallContext(app, "r-1"),
                    "run_scheduled_task",
                    args("""{"id":"nope"}"""),
                ),
            ),
        )
        assertTrue(
            "只在有变化时提醒" !in
                text(
                    ScheduleTools.call(
                        CallContext(app, "r-1"),
                        "list_scheduled_tasks",
                        args("{}"),
                    ),
                ),
        )
    }
}
