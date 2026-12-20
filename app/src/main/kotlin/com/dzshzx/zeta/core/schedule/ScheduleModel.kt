package com.dzshzx.zeta.core.schedule

import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.hostBackend
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.migration.ArchivedScheduledTask
import com.dzshzx.zeta.core.migration.isArchivedJson
import com.dzshzx.zeta.core.migration.normalizeArchivedJson
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.time.DayOfWeek
import java.time.Instant
import java.time.LocalDate
import java.time.LocalDateTime
import java.time.LocalTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit
import java.util.UUID
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

/** 定时任务怎么重复：[key] 是存储和手机工具参数里的写法，[label] 是编辑页上的叫法。 */
enum class RuleKind(val key: String) {
    Once("once"),
    Daily("daily"),
    Weekly("weekly"),
    Interval("interval");

    val label: String
        get() =
            when (this) {
                Once -> Strings.scheduleRuleOnce()
                Daily -> Strings.scheduleRuleDaily()
                Weekly -> Strings.scheduleRuleWeekly()
                Interval -> Strings.scheduleRuleInterval()
            }

    companion object {
        fun of(key: String?): RuleKind? = entries.firstOrNull { it.key == key }
    }
}

/** 定时任务什么时候跑。时刻都是手机的本地时间，精确到分钟。 */
sealed interface ScheduleRule {
    val kind: RuleKind

    /** 几点跑：单次是到点的那一刻，间隔是第一次的时刻。 */
    val time: LocalTime

    /** 到点跑一次，跑过就自动关掉。 */
    data class Once(val at: LocalDateTime) : ScheduleRule {
        override val kind
            get() = RuleKind.Once

        override val time: LocalTime
            get() = at.toLocalTime()
    }

    data class Daily(override val time: LocalTime) : ScheduleRule {
        override val kind
            get() = RuleKind.Daily
    }

    /** 每周的这几天。 */
    data class Weekly(val days: Set<DayOfWeek>, override val time: LocalTime) : ScheduleRule {
        override val kind
            get() = RuleKind.Weekly
    }

    /** 从 [start] 起每隔 [hours] 小时（按绝对时间算，跨日照常往后排）。 */
    data class Interval(val hours: Int, val start: LocalDateTime) : ScheduleRule {
        override val kind
            get() = RuleKind.Interval

        override val time: LocalTime
            get() = start.toLocalTime()
    }

    companion object {
        const val MAX_INTERVAL_HOURS = 168
    }
}

enum class RunOutcome(val key: String) {
    Running("running"),
    Done("done"),

    /** 只在有变化时提醒的任务：Claude 上报这次没有值得说的，没发通知。 */
    NoChange("no_change"),
    Failed("failed"),
    Stopped("stopped"),

    /** Zeta 在这一轮结束前被关掉了，没等到结果（Claude Code 可能已经在后台跑完）。 */
    Interrupted("interrupted");

    val label: String
        get() =
            when (this) {
                Running -> Strings.scheduleOutcomeRunning()
                Done -> Strings.scheduleOutcomeDone()
                NoChange -> Strings.scheduleOutcomeNoChange()
                Failed -> Strings.scheduleOutcomeFailed()
                Stopped -> Strings.scheduleOutcomeStopped()
                Interrupted -> Strings.scheduleOutcomeInterrupted()
            }

    companion object {
        fun of(key: String?): RunOutcome? = entries.firstOrNull { it.key == key }
    }
}

/** 一次运行：开始时间、结果、那次的会话和回答开头（或出错原因）。 */
data class TaskRun(
    val at: Long,
    val outcome: RunOutcome,
    val sessionId: String? = null,
    val summary: String = "",
    /** 是用户点的“立即运行一次”，不是到点触发的。 */
    val manual: Boolean = false,
)

data class ScheduledTask(
    val id: String,
    val name: String,
    /** 到点时原样发给 Claude 的指令。 */
    val prompt: String,
    val rule: ScheduleRule,
    val enabled: Boolean = true,
    /** 工作目录；null 用运行那一刻的默认工作目录。 */
    val cwd: String? = null,
    /** null 用 Claude Code 的默认模型。 */
    val model: String? = null,
    /** 运行时的权限模式。没有“跟随”：没人看着的运行能做什么，在任务上明确定，不随别处的默认值变。 */
    val permissionMode: String = Schedules.DEFAULT_MODE,
    /** 每次开新对话；false 时接着 [sessionId] 那个对话。 */
    val newSession: Boolean = true,
    /** 接着同一个对话时用的会话（第一次运行后才有）。 */
    val sessionId: String? = null,
    /** 只在有变化时提醒：Claude 上报“没有变化”时不发通知，只记进运行记录。 */
    val onlyOnChange: Boolean = false,
    val created: Long = 0L,
    val lastRun: TaskRun? = null,
    /** 到点时上一次还没跑完、跳过了几次，以及最近一次跳过的时间。 */
    val skips: Int = 0,
    val lastSkip: Long? = null,
    /** 在哪台远程主机上跑（[com.dzshzx.zeta.core.RemoteHost.id]）：闹钟都由手机排，到点在这台上起对话。建的时候定，之后不改。 */
    val backend: String = "",
    /** 使用哪个命令行工具（[Harnesses.ALL] 之一）。 */
    val harness: String = Harnesses.DEFAULT,
    /** 仅 Antigravity：运行时自动批准全部工具调用（不改设备设置）；非 Antigravity 恒为 false。 */
    val allowAll: Boolean = false,
)

/** 新建、编辑时用户填的那些；[toTask] 时再补上 id 和运行记录。 */
data class TaskDraft(
    val name: String,
    val prompt: String,
    val rule: ScheduleRule,
    val cwd: String? = null,
    val model: String? = null,
    val permissionMode: String = Schedules.DEFAULT_MODE,
    val newSession: Boolean = true,
    val enabled: Boolean = true,
    val onlyOnChange: Boolean = false,
    val harness: String = Harnesses.DEFAULT,
    val allowAll: Boolean = false,
)

/** Claude 在只在有变化时提醒的运行里上报的结论（手机工具 report_scheduled_run）。 */
data class RunReport(
    /** true：有结果要告诉用户；false：没有变化。 */
    val changed: Boolean,
    /** 一两句话：有结果时是通知的正文，没有变化时只记进运行记录。 */
    val summary: String,
)

/** 一次运行跑完以后记成什么、摘要写什么、发不发完成通知（见 [Schedules.settle]）。 */
data class Settled(val outcome: RunOutcome, val summary: String, val notify: Boolean)

/** 编辑的结果（见 [Schedules.edit]）：[draft] 是要存的样子，开关已经定好；[problem] 是不能保存的原因。 */
data class Edited(val draft: TaskDraft, val problem: String?)

object Schedules {
    /** 存在 SharedPreferences `zeta` 的哪个键下（[ScheduleStore]）。 */
    const val KEY = "scheduledTasks"
    const val MAX_TASKS = 50
    const val MAX_NAME = 40
    const val MAX_PROMPT = 8000

    /** 通知里那段摘要（回答的开头、Claude 上报的结论）最多多少字。 */
    const val MAX_SUMMARY = 200

    private const val STOPPED_NOTICE = "noticeStopped"

    /**
     * 没选权限模式的任务按自动判断跑：没人确认，由 Claude Code 判断每一步放不放行，一般不用停下来等用户。
     * 通知触发的规则不同，默认逐项确认（NotifyRules.DEFAULT_MODE）：通知谁都能发。
     */
    const val DEFAULT_MODE = "auto"

    private val HM: DateTimeFormatter = DateTimeFormatter.ofPattern("HH:mm")

    /** 时刻写成两位数的「时:分」（「07:05」），与 locale 无关。 */
    internal fun clock(time: LocalTime): String = time.format(HM)

    /** 星期几的简称（「一」「Mon」），按 [DayOfWeek.value] 从 1 起。 */
    fun dayShort(day: DayOfWeek): String =
        when (day) {
            DayOfWeek.MONDAY -> Strings.scheduleDayShortMon()
            DayOfWeek.TUESDAY -> Strings.scheduleDayShortTue()
            DayOfWeek.WEDNESDAY -> Strings.scheduleDayShortWed()
            DayOfWeek.THURSDAY -> Strings.scheduleDayShortThu()
            DayOfWeek.FRIDAY -> Strings.scheduleDayShortFri()
            DayOfWeek.SATURDAY -> Strings.scheduleDayShortSat()
            DayOfWeek.SUNDAY -> Strings.scheduleDayShortSun()
        }

    fun newId(): String = UUID.randomUUID().toString().replace("-", "").take(8)

    fun draftOf(task: ScheduledTask) =
        TaskDraft(
            task.name,
            task.prompt,
            task.rule,
            task.cwd,
            task.model,
            task.permissionMode,
            task.newSession,
            task.enabled,
            task.onlyOnChange,
            task.harness,
            Harnesses.allowAll(task.harness, task.allowAll),
        )

    /** 编辑保存：规则以外的运行记录照旧；换了“开新对话”的方式或切换工具就不再接着原来那个会话。 */
    fun applyDraft(task: ScheduledTask, draft: TaskDraft): ScheduledTask {
        val nextHarness = Harnesses.resolveOrDefault(draft.harness)
        val resetSession = draft.newSession != task.newSession || nextHarness != task.harness
        return task.copy(
            name = draft.name.trim(),
            prompt = draft.prompt.trim(),
            rule = draft.rule,
            cwd = draft.cwd?.trim()?.takeIf { it.isNotEmpty() },
            model = draft.model,
            permissionMode = draft.permissionMode,
            allowAll = Harnesses.allowAll(nextHarness, draft.allowAll),
            newSession = draft.newSession,
            enabled = draft.enabled,
            onlyOnChange = draft.onlyOnChange,
            harness = nextHarness,
            sessionId = if (resetSession) null else task.sessionId,
        )
    }

    fun toTask(
        draft: TaskDraft,
        now: Long,
        backend: String,
        id: String = newId(),
    ) =
        applyDraft(
            ScheduledTask(
                id = id,
                name = "",
                prompt = "",
                rule = draft.rule,
                newSession = draft.newSession,
                created = now,
                backend = backend,
            ),
            draft,
        )

    /**
     * 新建或编辑一个任务（设置页的编辑器、手机工具 update_scheduled_task 共用）：[draft] 是改完的样子（它的 enabled 不看）， [enabled]
     * 是这次明确给的开关，没给为 null。改了时间就当用户要它重新开始：关着的打开，除非明确给了开关； 没改时间、改完还关着的不看时间，跑过、被自动关掉的单次任务也能改名、改指令。新建时
     * [original] 为 null。
     */
    fun edit(
        original: ScheduledTask?,
        draft: TaskDraft,
        enabled: Boolean?,
        now: Instant,
        zone: ZoneId,
    ): Edited {
        val ruleChanged = original == null || draft.rule != original.rule
        val on = enabled ?: (original == null || original.enabled || ruleChanged)
        val result = draft.copy(enabled = on)
        return Edited(result, problem(result, now, zone, checkRule = ruleChanged || on))
    }

    /** 不能保存的原因；能保存时为 null。[now] 用来判断单次任务的时间是不是已经过了。 [checkRule] 为 false 时不看时间（见 [edit]）。 */
    fun problem(draft: TaskDraft, now: Instant, zone: ZoneId, checkRule: Boolean = true): String? {
        val name = draft.name.trim()
        val cwd = draft.cwd?.trim().orEmpty()
        return when {
            name.isEmpty() -> Strings.scheduleNameMissing()
            name.length > MAX_NAME -> Strings.scheduleNameTooLong(MAX_NAME)
            draft.prompt.isBlank() -> Strings.schedulePromptMissing()
            draft.prompt.length > MAX_PROMPT -> Strings.schedulePromptTooLong(MAX_PROMPT)
            cwd.isNotEmpty() && (!cwd.startsWith("/") || '\n' in cwd) ->
                Strings.scheduleCwdNotAbsolute()
            checkRule -> ruleProblem(draft.rule, now, zone)
            else -> null
        }
    }

    fun ruleProblem(rule: ScheduleRule, now: Instant, zone: ZoneId): String? =
        when (rule) {
            is ScheduleRule.Once ->
                if (nextTrigger(rule, now, zone) == null) Strings.scheduleTimePassed() else null
            is ScheduleRule.Weekly -> if (rule.days.isEmpty()) Strings.schedulePickADay() else null
            is ScheduleRule.Interval ->
                if (rule.hours !in 1..ScheduleRule.MAX_INTERVAL_HOURS)
                    Strings.scheduleIntervalRange(ScheduleRule.MAX_INTERVAL_HOURS)
                else null
            is ScheduleRule.Daily -> null
        }

    /**
     * [after] 之后（不含）下一次该跑的时刻；单次任务时间已过、每周一天都没选时为 null。 本地时刻在夏令时跳过的那一小时里时按 java.time 的规则往后挪，不另做处理。
     */
    fun nextTrigger(rule: ScheduleRule, after: Instant, zone: ZoneId): Instant? {
        val today = after.atZone(zone).toLocalDate()
        fun at(date: LocalDate, time: LocalTime): Instant =
            date.atTime(time).atZone(zone).toInstant()
        return when (rule) {
            is ScheduleRule.Once -> rule.at.atZone(zone).toInstant().takeIf { it.isAfter(after) }
            is ScheduleRule.Daily ->
                at(today, rule.time).takeIf { it.isAfter(after) }
                    ?: at(today.plusDays(1), rule.time)
            is ScheduleRule.Weekly ->
                (0L..7L)
                    .asSequence()
                    .map { today.plusDays(it) }
                    .filter { it.dayOfWeek in rule.days }
                    .map { at(it, rule.time) }
                    .firstOrNull { it.isAfter(after) }
            is ScheduleRule.Interval -> {
                if (rule.hours <= 0) return null
                val start = rule.start.atZone(zone).toInstant()
                if (after.isBefore(start)) return start
                val period = rule.hours * 3_600_000L
                val passed = (after.toEpochMilli() - start.toEpochMilli()) / period + 1
                start.plusMillis(passed * period)
            }
        }
    }

    /** “每天 08:00”“每周一、三、五 08:00”“每 3 小时”这样的一句。 */
    fun describe(rule: ScheduleRule): String =
        when (rule) {
            is ScheduleRule.Once ->
                Strings.scheduleDescribeOnce(
                    Strings.scheduleMonthDay(
                        rule.at.monthValue.toString(),
                        rule.at.dayOfMonth.toString(),
                    ),
                    rule.at.toLocalTime().format(HM),
                )
            is ScheduleRule.Daily -> Strings.scheduleDescribeDaily(rule.time.format(HM))
            is ScheduleRule.Weekly ->
                Strings.scheduleDescribeWeekly(weekdays(rule.days), rule.time.format(HM))
            is ScheduleRule.Interval ->
                Strings.scheduleDescribeInterval(rule.hours, rule.start.toLocalTime().format(HM))
        }

    fun weekdays(days: Set<DayOfWeek>): String {
        val workdays =
            setOf(
                DayOfWeek.MONDAY,
                DayOfWeek.TUESDAY,
                DayOfWeek.WEDNESDAY,
                DayOfWeek.THURSDAY,
                DayOfWeek.FRIDAY,
            )
        return when (days) {
            DayOfWeek.entries.toSet() -> Strings.scheduleEveryDay()
            workdays -> Strings.scheduleWorkdays()
            setOf(DayOfWeek.SATURDAY, DayOfWeek.SUNDAY) -> Strings.scheduleWeekend()
            else ->
                Strings.scheduleWeeklyDays(
                    days.sorted().joinToString(Strings.scheduleDaySeparator()) { dayShort(it) },
                )
        }
    }

    fun weekdayName(day: DayOfWeek): String = Strings.scheduleWeekdayName(dayShort(day))

    /** 界面上说一个时刻：“今天 08:00”“明天 08:00”“11月22日 周六 08:00”。 */
    fun formatWhen(at: Instant, now: Instant, zone: ZoneId): String {
        val time = at.atZone(zone)
        val days = ChronoUnit.DAYS.between(now.atZone(zone).toLocalDate(), time.toLocalDate())
        val hm = time.toLocalTime().format(HM)
        return when (days) {
            0L -> Strings.scheduleToday(hm)
            1L -> Strings.scheduleTomorrow(hm)
            -1L -> Strings.scheduleYesterday(hm)
            else -> {
                val sameYear = time.year == now.atZone(zone).year
                val month = time.monthValue.toString()
                val day = time.dayOfMonth.toString()
                val date =
                    if (sameYear) Strings.scheduleMonthDay(month, day)
                    else Strings.scheduleYearMonthDay(time.year.toString(), month, day)
                Strings.scheduleDateTime(date, weekdayName(time.dayOfWeek), hm)
            }
        }
    }

    /** 回答的开头，给通知和列表用：去掉 Markdown 的标记、合并空白，太长截断。 */
    fun preview(text: String, limit: Int = MAX_SUMMARY): String {
        val plain =
            text
                .lineSequence()
                .map { line ->
                    line
                        .trim()
                        .replace(Regex("^#{1,6}\\s+"), "")
                        .replace(Regex("^(?:[-*+]|\\d+[.)])\\s+"), "")
                        .replace(Regex("^>\\s?"), "")
                }
                .filter {
                    it.isNotEmpty() && !it.startsWith("```") && !Regex("^[-*_|: ]{3,}$").matches(it)
                }
                .joinToString(" ")
                .replace(Regex("!\\[([^\\]]*)]\\([^)]*\\)"), "$1")
                .replace(Regex("\\[([^\\]]+)]\\([^)]*\\)"), "$1")
                .replace(Regex("(\\*\\*|__|`)"), "")
                .replace(Regex("\\s+"), " ")
                .trim()
        return plain.clipChars(limit, "…")
    }

    /** 这一轮的结果：看这次发出的那条消息之后的内容。回答取最后一段（前面多是“我先看看”），出错取提示。 */
    fun outcomeOf(items: List<ChatItem>, prompt: String): Pair<RunOutcome, String> {
        val mine = items.indexOfLast { it is UserItem && it.text == prompt }
        val tail = if (mine < 0) items.takeLastWhile { it !is UserItem } else items.drop(mine + 1)
        val answer =
            tail.filterIsInstance<AnswerItem>().lastOrNull { it.text.isNotBlank() }?.text.orEmpty()
        val notices = tail.filterIsInstance<NoticeItem>()
        val error = notices.lastOrNull { it.error }?.said()
        return when {
            notices.any { it.code == STOPPED_NOTICE } ->
                RunOutcome.Stopped to
                    (Schedules.preview(answer).ifBlank { Strings.scheduleStoppedSummary() })
            error != null -> RunOutcome.Failed to Schedules.preview(error)
            mine < 0 -> RunOutcome.Failed to Strings.scheduleNotSent()
            else -> RunOutcome.Done to Schedules.preview(answer)
        }
    }

    /**
     * 一次运行跑完：[outcome]、[answer] 是 [outcomeOf] 看对话得出的，[report] 是 Claude 上报的结论（没上报为 null）， [asked]
     * 是这次停下来等过用户确认。只在有变化时提醒的任务，Claude 上报了“没有变化”才不发通知，记成 [RunOutcome.NoChange]；
     * 没上报、出了错、等过确认的照常提醒（宁可多提醒一次，不漏）。上报了有结果的，通知用它的摘要。用户叫停的不提醒。 不是只在有变化时提醒的任务不看上报。
     */
    fun settle(
        outcome: RunOutcome,
        answer: String,
        onlyOnChange: Boolean,
        report: RunReport?,
        asked: Boolean,
    ): Settled {
        if (outcome != RunOutcome.Done || !onlyOnChange || report == null)
            return Settled(outcome, answer, notify = outcome != RunOutcome.Stopped)
        val summary = preview(report.summary)
        return if (report.changed) {
            Settled(RunOutcome.Done, summary.ifBlank { answer }, notify = true)
        } else {
            Settled(
                RunOutcome.NoChange,
                summary.ifBlank { RunOutcome.NoChange.label },
                notify = asked,
            )
        }
    }

    /** “08:00”“8:00”“0800”。 */
    fun parseTime(text: String?): LocalTime? {
        val t = text?.trim().orEmpty()
        val m = Regex("^(\\d{1,2}):?(\\d{2})$").matchEntire(t) ?: return null
        val hour = m.groupValues[1].toInt()
        val minute = m.groupValues[2].toInt()
        return if (hour in 0..23 && minute in 0..59) LocalTime.of(hour, minute) else null
    }

    /** “2026-11-20T08:00”“2026-11-20 08:00”；秒数舍掉。 */
    fun parseDateTime(text: String?): LocalDateTime? {
        val t = text?.trim()?.replace(' ', 'T').orEmpty()
        if (t.isEmpty()) return null
        return runCatching { LocalDateTime.parse(t).truncatedTo(ChronoUnit.MINUTES) }.getOrNull()
    }

    private val DAY_KEYS = listOf("mon", "tue", "wed", "thu", "fri", "sat", "sun")

    /** “mon”“monday”“1”（周一）到“sun”“7”。 */
    fun parseDay(text: String): DayOfWeek? {
        val t = text.trim().lowercase()
        t.toIntOrNull()?.let {
            return if (it in 1..7) DayOfWeek.of(it) else null
        }
        val index = DAY_KEYS.indexOfFirst { t.startsWith(it) }
        return if (index >= 0) DayOfWeek.of(index + 1) else null
    }

    private val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
    }

    fun encode(tasks: List<ScheduledTask>): String = buildJsonArray {
        for (task in tasks) add(encodeTask(task))
    }
        .toString()

    fun encodeWithArchived(
        tasks: List<ScheduledTask>,
        archived: List<ArchivedScheduledTask>,
    ): String = buildJsonArray {
        for (task in tasks) add(encodeTask(task))
        for (item in archived) add(encodeArchivedTask(item))
    }
        .toString()

    internal fun encodeArchivedTask(item: ArchivedScheduledTask): JsonObject =
        normalizeArchivedJson(JsonObject(item.raw + ("id" to JsonPrimitive(item.id))))

    internal fun encodeTask(task: ScheduledTask): JsonObject = buildJsonObject {
        put("id", task.id)
        put("name", task.name)
        put("prompt", task.prompt)
        put("rule", encodeRule(task.rule))
        put("enabled", task.enabled)
        task.cwd?.let { put("cwd", it) }
        task.model?.let { put("model", it) }
        if (task.backend.isNotEmpty()) put("backend", task.backend)
        put("harness", task.harness)
        put("permissionMode", task.permissionMode)
        if (Harnesses.allowAll(task.harness, task.allowAll)) put("allowAll", true)
        put("newSession", task.newSession)
        task.sessionId?.let { put("sessionId", it) }
        if (task.onlyOnChange) put("onlyOnChange", true)
        put("created", task.created)
        task.lastRun?.let { put("lastRun", encodeRun(it)) }
        if (task.skips > 0) put("skips", task.skips)
        task.lastSkip?.let { put("lastSkip", it) }
    }

    /** 一次运行的记录（定时任务和通知触发的规则共用这个格式）。 */
    fun encodeRun(run: TaskRun): JsonObject = buildJsonObject {
        put("at", run.at)
        put("outcome", run.outcome.key)
        run.sessionId?.let { put("session", it) }
        put("summary", run.summary)
        if (run.manual) put("manual", true)
    }

    fun decodeRun(o: JsonObject?): TaskRun? {
        o ?: return null
        val at = o.long("at") ?: return null
        val outcome = RunOutcome.of(o.str("outcome")) ?: return null
        return TaskRun(
            at,
            outcome,
            o.str("session"),
            o.str("summary").orEmpty(),
            o.bool("manual") == true,
        )
    }

    /** Zeta 进程刚起来时：上一个进程里没等到结果的那次运行记成中断。 */
    fun interrupted(run: TaskRun?): TaskRun? =
        if (run?.outcome == RunOutcome.Running)
            run.copy(
                outcome = RunOutcome.Interrupted,
                summary = Strings.scheduleInterruptedSummary(),
            )
        else run

    private fun encodeRule(rule: ScheduleRule): JsonObject = buildJsonObject {
        put("kind", rule.kind.key)
        when (rule) {
            is ScheduleRule.Once -> put("at", rule.at.toString())
            is ScheduleRule.Daily -> put("time", rule.time.format(HM))
            is ScheduleRule.Weekly -> {
                putJsonArray("days") { rule.days.sorted().forEach { add(JsonPrimitive(it.value)) } }
                put("time", rule.time.format(HM))
            }
            is ScheduleRule.Interval -> {
                put("hours", rule.hours)
                put("start", rule.start.toString())
            }
        }
    }

    /** 容错：整段不是 JSON 数组时当成没有任务；自动排除 `"archived": true` 历史只读项，活跃任务保证 `harness` 合法。 */
    fun decode(text: String?): List<ScheduledTask> = decodePartitioned(text).first

    /** 容错提取历史只读归档定时任务（`"archived": true`），不进入活跃调度列表。 */
    fun decodeArchivedTasks(text: String?): List<ArchivedScheduledTask> =
        decodePartitioned(text).second

    /** 一次解析并将活跃定时任务与历史归档任务彻底分流。 */
    internal fun decodePartitioned(
        text: String?,
    ): Pair<List<ScheduledTask>, List<ArchivedScheduledTask>> {
        if (text.isNullOrBlank()) return emptyList<ScheduledTask>() to emptyList()
        val array =
            runCatching { json.parseToJsonElement(text) as? JsonArray }.getOrNull()
                ?: return emptyList<ScheduledTask>() to emptyList()
        val active = ArrayList<ScheduledTask>()
        val archived = ArrayList<ArchivedScheduledTask>()
        val seenActive = HashSet<String>()
        val seenArchived = HashSet<String>()
        for (element in array) {
            if (isArchivedJson(element)) {
                val item = runCatching { decodeArchivedTask(element) }.getOrNull() ?: continue
                if (seenArchived.add(item.id)) archived += item
            } else {
                val task = runCatching { decodeTask(element) }.getOrNull() ?: continue
                if (seenActive.add(task.id)) active += task
            }
        }
        return active to archived
    }

    /** 单个历史归档定时任务；未标记 `archived=true` 或缺失关键字段时返回 null。 */
    internal fun decodeArchivedTask(element: JsonElement): ArchivedScheduledTask? {
        val o = element as? JsonObject ?: return null
        if (!isArchivedJson(o)) return null
        val id = o.str("id")?.takeIf { it.isNotBlank() } ?: return null
        val prompt = o.str("prompt")?.takeIf { it.isNotBlank() } ?: return null
        val backend = o.hostBackend() ?: return null
        val harness = o.str("harness")?.trim()?.takeIf { it.isNotEmpty() } ?: return null
        val name =
            o.str("name")?.takeIf { it.isNotBlank() }
                ?: prompt.lineSequence().first().clipChars(MAX_NAME)
        val permissionMode = o.str("permissionMode")?.takeIf { it.isNotBlank() } ?: DEFAULT_MODE
        return ArchivedScheduledTask(
            id = id,
            name = name,
            prompt = prompt,
            backend = backend,
            harness = harness,
            permissionMode = permissionMode,
            raw = normalizeArchivedJson(o),
        )
    }

    /** 一个活跃任务；归档项、缺了必要的字段或工具不合法时为 null，格式不对可能抛异常（[decodePartitioned] 兜着）。 */
    internal fun decodeTask(element: JsonElement): ScheduledTask? {
        val o = element as? JsonObject ?: return null
        if (isArchivedJson(o)) return null
        val id = o.str("id")?.takeIf { it.isNotBlank() } ?: return null
        val prompt = o.str("prompt")?.takeIf { it.isNotBlank() } ?: return null
        val rule = decodeRule(o.obj("rule")) ?: return null
        val backend = o.hostBackend() ?: return null
        val rawHarness = o.str("harness")?.trim().orEmpty()
        val harness = Harnesses.parseOrNull(rawHarness) ?: return null
        val rawMode = o.str("permissionMode")?.takeIf { it.isNotBlank() } ?: DEFAULT_MODE
        val (permissionMode, allowAll) =
            Harnesses.normalizePermission(harness, rawMode, o.bool("allowAll") == true)
        return ScheduledTask(
            id = id,
            name =
                o.str("name")?.takeIf { it.isNotBlank() }
                    ?: prompt.lineSequence().first().clipChars(MAX_NAME),
            prompt = prompt,
            rule = rule,
            enabled = o.bool("enabled") ?: true,
            cwd = o.str("cwd")?.takeIf { it.isNotBlank() },
            model = o.str("model")?.takeIf { it.isNotBlank() },
            permissionMode = permissionMode,
            allowAll = allowAll,
            newSession = o.bool("newSession") ?: true,
            sessionId = o.str("sessionId")?.takeIf { it.isNotBlank() },
            onlyOnChange = o.bool("onlyOnChange") == true,
            backend = backend,
            harness = harness,
            created = o.long("created") ?: 0L,
            lastRun = decodeRun(o.obj("lastRun")),
            skips = (o.int("skips") ?: 0).coerceAtLeast(0),
            lastSkip = o.long("lastSkip"),
        )
    }

    internal fun decodeRule(o: JsonObject?): ScheduleRule? {
        o ?: return null
        return when (RuleKind.of(o.str("kind"))) {
            RuleKind.Once -> parseDateTime(o.str("at"))?.let { ScheduleRule.Once(it) }
            RuleKind.Daily -> parseTime(o.str("time"))?.let { ScheduleRule.Daily(it) }
            RuleKind.Weekly -> {
                val time = parseTime(o.str("time")) ?: return null
                val days =
                    o.arr("days")
                        .orEmpty()
                        .mapNotNull { (it as? JsonPrimitive)?.content?.let(::parseDay) }
                        .toSet()
                if (days.isEmpty()) null else ScheduleRule.Weekly(days, time)
            }
            RuleKind.Interval -> {
                val hours =
                    o.int("hours")?.takeIf { it in 1..ScheduleRule.MAX_INTERVAL_HOURS }
                        ?: return null
                parseDateTime(o.str("start"))?.let { ScheduleRule.Interval(hours, it) }
            }
            null -> null
        }
    }
}
