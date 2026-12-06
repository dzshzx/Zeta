package com.dzshzx.zeta.ui.settings

import android.app.Application
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.LocalDateSerializer
import com.dzshzx.zeta.core.LocalTimeSerializer
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.schedule.RuleKind
import com.dzshzx.zeta.core.schedule.RunOutcome
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleRunner
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.core.schedule.TaskDraft
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.mappedJsonSaver
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.EditorPage
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.SelectPill
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.ValuePickerRow
import java.time.DayOfWeek
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import kotlinx.serialization.Serializable
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.BasicComponentDefaults
import top.yukonga.miuix.kmp.preference.SwitchPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 新建任务的默认时刻。 */
private val DefaultTime: LocalTime = LocalTime.of(8, 0)

/** 新建任务（或从别的方式切到每周时）默认选的星期：周一到周五。 */
private val Workdays: Set<DayOfWeek> =
    setOf(
        DayOfWeek.MONDAY,
        DayOfWeek.TUESDAY,
        DayOfWeek.WEDNESDAY,
        DayOfWeek.THURSDAY,
        DayOfWeek.FRIDAY,
    )

/** 间隔方式默认每隔几小时。 */
private const val DefaultHours = 3

/** 指令框最多显示几行，更长时在框里滚动。 */
private const val PromptMaxLines = 10

/** 编辑页上开着的对话框，同一时间最多一个。 */
private enum class EditorDialog {
    Time,
    Date,
    Hours,
    Cwd,
    Delete,
}

/**
 * 新建或编辑一个任务。原任务每次重组都按 [taskId] 从清单里重新取（运行记录实时更新），页面退场期间停在退场前那一刻；输入框的值随配置变化保留；有未保存修改时返回会弹出确认。
 * 编辑时下面还有运行记录和删除。
 */
@Composable
internal fun TaskEditor(
    backend: String,
    taskId: String?,
    defaultHarness: String,
    onBack: () -> Unit,
    onOpenConversation: () -> Unit,
) {
    val app = LocalContext.current.applicationContext as Application
    val deviceSettings = LocalDeviceSettings.current
    val scheduleRunner = LocalPlatform.current.scheduleRunner
    val closing = remember { CloseOnce() }
    val original =
        heldWhileLeaving(taskId?.let { id -> ScheduleStore.observed.firstOrNull { it.id == id } })
    val form = rememberSaveable(saver = TaskFormSaver) { TaskForm(original, defaultHarness) }
    var dialog by remember { mutableStateOf<EditorDialog?>(null) }
    // 点「立即运行一次」的返回信息，保留到编辑页关闭
    var runMessage by remember { mutableStateOf<String?>(null) }
    val now = WallClock.instant()
    val zone = ZoneId.systemDefault()
    val rule = form.rule()
    val edited = Schedules.edit(original, form.draft(rule), enabled = null, now, zone)
    val problem = edited.problem
    val visibleProblem = problem?.takeIf { form.started() || original != null }
    val footer =
        if (visibleProblem != null) null
        else timeFooter(null, Schedules.nextTrigger(rule, now, zone), now, zone)
    fun save() {
        if (problem != null) return
        closing.run {
            saveTask(app, backend, original, edited.draft, now)
            onBack()
        }
    }

    EditorPage(
        title =
            if (original == null) Strings.settingsScheduleNew() else Strings.settingsScheduleEdit(),
        dirty = form.dirty,
        canSave = problem == null && !closing.done,
        onSave = ::save,
        onBack = onBack,
        dialogs = {
            EditorDialogs(
                dialog = dialog,
                form = form,
                defaultCwd = deviceSettings.defaultCwd(backend),
                original = original,
                onClose = { dialog = null },
                onDelete = {
                    dialog = null
                    closing.run {
                        original?.let { deleteTask(app, it) }
                        onBack()
                    }
                },
            )
        },
    ) {
        item(key = "name") { NameField(form) }
        item(key = "prompt") { PromptField(form) }
        item(key = "time") { TimeGroup(form, footer) { dialog = it } }
        visibleProblem?.let { text ->
            item(key = "problem") { ListNotice(text, StatusTone.Error) }
        }
        item(key = "run") {
            RunGroup(backend, form) { dialog = EditorDialog.Cwd }
        }
        item(key = "alert") {
            OnlyOnChangeGroup(form.onlyOnChange) { form.onlyOnChange = it }
        }
        if (original != null) {
            item(key = "record") {
                RecordGroup(original, now, zone, runMessage, onOpenConversation) {
                    runMessage = scheduleRunner.start(original, manual = true)
                }
            }
            item(key = "delete") {
                PreferenceGroup {
                    item {
                        DangerRow(Strings.settingsScheduleDeleteTask()) {
                            dialog = EditorDialog.Delete
                        }
                    }
                }
            }
        }
    }
}

/** 存下任务：新建的追加到清单末尾，编辑的照草稿改原任务。 */
private fun saveTask(
    app: Application,
    backend: String,
    original: ScheduledTask?,
    draft: TaskDraft,
    now: Instant,
) {
    if (original == null) {
        ScheduleStore.update(app) {
            it + Schedules.toTask(draft, now.toEpochMilli(), backend = backend)
        }
    } else {
        ScheduleStore.updateTask(app, original.id) { Schedules.applyDraft(it, draft) }
    }
}

/** 删掉任务和它留在通知栏里的通知；之前运行留下的对话不删。 */
private fun deleteTask(app: Application, task: ScheduledTask) {
    ScheduleStore.update(app) { list -> list.filterNot { it.id == task.id } }
    ScheduleRunner.clearNotification(app, task.id)
}

@Composable
private fun NameField(form: TaskForm) {
    FieldGroup(title = Strings.settingsScheduleName()) {
        TextField(
            value = form.name,
            onValueChange = { form.name = it.clipChars(Schedules.MAX_NAME) },
            label = Strings.settingsScheduleNameHint(),
            showClearButton = true,
            singleLine = true,
        )
    }
}

@Composable
private fun PromptField(form: TaskForm) {
    FieldGroup(title = Strings.settingsSchedulePrompt()) {
        TextField(
            value = form.prompt,
            onValueChange = { form.prompt = it },
            label = Strings.settingsSchedulePromptHint(),
            maxLines = PromptMaxLines,
        )
    }
}

/** 时间一组：重复方式、按方式不同的日期、星期或间隔，最后是时刻；组下说明是不能保存的原因或下次运行时间。 */
@Composable
private fun TimeGroup(form: TaskForm, footer: String?, onDialog: (EditorDialog) -> Unit) {
    val today = WallClock.today()
    val kind = form.kind
    PreferenceGroup(title = Strings.settingsScheduleTime(), footer = footer) {
        item(key = "kind") {
            SegmentedTabs(
                tabs = RuleKind.entries.map { it.label },
                selectedIndex = kind.ordinal,
                onSelect = { form.kind = RuleKind.entries[it] },
                modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
            )
        }
        when (kind) {
            RuleKind.Once ->
                item(key = "date") {
                    ValuePickerRow(
                        Strings.settingsScheduleDate(),
                        scheduleDateText(form.date, today),
                    ) {
                        onDialog(EditorDialog.Date)
                    }
                }
            RuleKind.Daily -> Unit
            RuleKind.Weekly -> item(key = "days") { DayPills(form) }
            RuleKind.Interval -> {
                item(key = "every") {
                    ValuePickerRow(
                        Strings.settingsScheduleEvery(),
                        Strings.settingsScheduleHours(form.hours),
                    ) {
                        onDialog(EditorDialog.Hours)
                    }
                }
                item(key = "start") {
                    ValuePickerRow(
                        Strings.settingsScheduleStartDate(),
                        scheduleDateText(form.date, today),
                    ) {
                        onDialog(EditorDialog.Date)
                    }
                }
            }
        }
        item(key = "clock") {
            ValuePickerRow(
                if (kind == RuleKind.Interval) Strings.settingsScheduleStartTime()
                else Strings.settingsScheduleTime(),
                Schedules.clock(form.time),
            ) {
                onDialog(EditorDialog.Time)
            }
        }
    }
}

/** 每周的七天，固定从周一排到周日，两端对齐；可以多选，也可以一个都不选。 */
@Composable
private fun DayPills(form: TaskForm) {
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        DayOfWeek.entries.forEach { day ->
            val selected = day in form.days
            SelectPill(
                text = Schedules.dayShort(day),
                selected = selected,
                onClick = { form.days = if (selected) form.days - day else form.days + day },
            )
        }
    }
}

/** 运行方式：命令行工具、工作目录、模型、权限模式、每次开新对话。 */
@Composable
private fun RunGroup(
    backend: String,
    form: TaskForm,
    onPickCwd: () -> Unit,
) {
    UnattendedRunGroup(
        backend = backend,
        params = form.runParams(),
        footer = Strings.settingsScheduleRunFooter(),
        onChange = form::applyRunParams,
        onPickCwd = onPickCwd,
    ) {
        item(key = "session") {
            SwitchPreference(
                title = Strings.settingsScheduleNewSession(),
                summary =
                    if (form.newSession) Strings.settingsScheduleNewSessionOn()
                    else Strings.settingsScheduleNewSessionOff(),
                checked = form.newSession,
                onCheckedChange = { form.newSession = it },
            )
        }
    }
}

/** 运行记录：上一次运行、跳过次数，和「立即运行一次」（跑的是已保存的任务，不含没保存的修改）。 */
@Composable
private fun RecordGroup(
    task: ScheduledTask,
    now: Instant,
    zone: ZoneId,
    runMessage: String?,
    onOpenConversation: () -> Unit,
    onRunNow: () -> Unit,
) {
    val scheduleRunner = LocalPlatform.current.scheduleRunner
    val running = task.lastRun?.outcome == RunOutcome.Running || scheduleRunner.isRunning(task.id)
    PreferenceGroup(title = Strings.commonRunHistory()) {
        task.lastRun?.let { run ->
            item(key = "last") { LastRunRow(run, now, zone, onOpenConversation) }
        }
        if (task.skips > 0) {
            item(key = "skips") {
                SkipsRow(
                    task.skips,
                    task.lastSkip,
                    Strings.settingsScheduleSkippedBusy(),
                    now,
                    zone,
                )
            }
        }
        item(key = "runNow") {
            BasicComponent(
                title = Strings.settingsScheduleRunNow(),
                titleColor =
                    BasicComponentDefaults.titleColor(color = MiuixTheme.colorScheme.primary),
                summary = runNowSummary(running, task.onlyOnChange, runMessage),
                enabled = !running,
                onClick = onRunNow,
            )
        }
    }
}

/** 编辑页的对话框：时刻、日期、间隔、工作目录和删除确认。确认或取消都关掉对话框。 */
@Composable
private fun EditorDialogs(
    dialog: EditorDialog?,
    form: TaskForm,
    defaultCwd: String,
    original: ScheduledTask?,
    onClose: () -> Unit,
    onDelete: () -> Unit,
) {
    TimeDialog(
        visible = dialog == EditorDialog.Time,
        initial = form.time,
        onConfirm = {
            form.time = it
            onClose()
        },
        onDismiss = onClose,
    )
    DateDialog(
        visible = dialog == EditorDialog.Date,
        initial = form.date,
        today = WallClock.today(),
        onConfirm = {
            form.date = it
            onClose()
        },
        onDismiss = onClose,
    )
    HoursDialog(
        visible = dialog == EditorDialog.Hours,
        initial = form.hours,
        onConfirm = {
            form.hours = it
            onClose()
        },
        onDismiss = onClose,
    )
    CwdDialog(
        visible = dialog == EditorDialog.Cwd,
        cwd = form.cwd,
        defaultCwd = defaultCwd,
        onConfirm = {
            form.cwd = it
            onClose()
        },
        onDismiss = onClose,
    )
    ConfirmDialog(
        show = dialog == EditorDialog.Delete,
        title = Strings.settingsScheduleDeleteTitle(),
        summary = original?.let { Strings.settingsScheduleDeleteSummary(it.name) },
        confirmText = Strings.commonDelete(),
        onConfirm = onDelete,
        onDismissRequest = onClose,
        destructive = true,
    )
}

/** 定时任务表单的一份不可变快照，用于脏状态比对与转屏恢复。 */
@Serializable
private data class TaskFormSnapshot(
    val name: String,
    val prompt: String,
    val kind: RuleKind,
    @Serializable(with = LocalTimeSerializer::class) val time: LocalTime,
    @Serializable(with = LocalDateSerializer::class) val date: LocalDate,
    val days: Set<DayOfWeek>,
    val hours: Int,
    val harness: String,
    val cwd: String,
    val model: String?,
    val mode: String,
    val allowAll: Boolean,
    val newSession: Boolean,
    val onlyOnChange: Boolean,
) {
    companion object {
        fun initialOf(original: ScheduledTask?, defaultHarness: String): TaskFormSnapshot {
            val rule = original?.rule
            val resolvedHarness = Harnesses.normalize(original?.harness ?: defaultHarness)
            val defaultMode =
                Harnesses.normalizePermission(resolvedHarness, Schedules.DEFAULT_MODE, false).first
            return TaskFormSnapshot(
                name = original?.name.orEmpty(),
                prompt = original?.prompt.orEmpty(),
                kind = rule?.kind ?: RuleKind.Daily,
                time = rule?.time ?: DefaultTime,
                date =
                    when (rule) {
                        is ScheduleRule.Once -> rule.at.toLocalDate()
                        is ScheduleRule.Interval -> rule.start.toLocalDate()
                        else -> WallClock.today()
                    },
                days = (rule as? ScheduleRule.Weekly)?.days ?: Workdays,
                hours = (rule as? ScheduleRule.Interval)?.hours ?: DefaultHours,
                harness = resolvedHarness,
                cwd = original?.cwd.orEmpty(),
                model = original?.model,
                mode = original?.permissionMode ?: defaultMode,
                allowAll = original?.allowAll ?: false,
                newSession = original?.newSession ?: true,
                onlyOnChange = original?.onlyOnChange ?: false,
            )
        }
    }
}

@Serializable
private data class TaskFormSaved(val initial: TaskFormSnapshot, val current: TaskFormSnapshot)

private val TaskFormSaver =
    mappedJsonSaver<TaskForm, TaskFormSaved>(
        toSaved = { form -> TaskFormSaved(form.initial, form.snapshot()) },
        fromSaved = { saved -> TaskForm(initial = saved.initial, current = saved.current) },
    )

/** 编辑页上的各项，打开时从原任务（新建时从默认值）取一次。切换重复方式时日期、星期、间隔、时刻各自保留。 */
@Stable
private class TaskForm(val initial: TaskFormSnapshot, current: TaskFormSnapshot = initial) {
    constructor(
        original: ScheduledTask?,
        defaultHarness: String,
    ) : this(TaskFormSnapshot.initialOf(original, defaultHarness))

    var name by mutableStateOf(current.name)
    var prompt by mutableStateOf(current.prompt)
    var kind by mutableStateOf(current.kind)
    var time by mutableStateOf(current.time)
    var date by mutableStateOf(current.date)
    var days by mutableStateOf(current.days)
    var hours by mutableStateOf(current.hours)
    var harness by mutableStateOf(current.harness)
    var cwd by mutableStateOf(current.cwd)
    var model by mutableStateOf(current.model)
    var mode by mutableStateOf(current.mode)
    var allowAll by mutableStateOf(current.allowAll)
    var newSession by mutableStateOf(current.newSession)
    var onlyOnChange by mutableStateOf(current.onlyOnChange)

    val dirty: Boolean
        get() = snapshot() != initial

    fun snapshot(): TaskFormSnapshot =
        TaskFormSnapshot(
            name = name,
            prompt = prompt,
            kind = kind,
            time = time,
            date = date,
            days = days,
            hours = hours,
            harness = harness,
            cwd = cwd,
            model = model,
            mode = mode,
            allowAll = allowAll,
            newSession = newSession,
            onlyOnChange = onlyOnChange,
        )

    /** 按当前填的各项拼出的规则。 */
    fun rule(): ScheduleRule =
        when (kind) {
            RuleKind.Once -> ScheduleRule.Once(date.atTime(time))
            RuleKind.Daily -> ScheduleRule.Daily(time)
            RuleKind.Weekly -> ScheduleRule.Weekly(days, time)
            RuleKind.Interval -> ScheduleRule.Interval(hours, date.atTime(time))
        }

    fun draft(rule: ScheduleRule): TaskDraft =
        TaskDraft(
            name,
            prompt,
            rule,
            cwd,
            model,
            mode,
            newSession,
            onlyOnChange = onlyOnChange,
            harness = harness,
            allowAll = allowAll,
        )

    fun runParams(): RunParams = RunParams(harness, cwd, model, mode, allowAll)

    fun applyRunParams(params: RunParams) {
        harness = params.harness
        cwd = params.cwd
        model = params.model
        mode = params.mode
        allowAll = params.allowAll
    }

    /** 名称或指令填过了：新建页这时才说哪里还不对，刚打开时先显示下次运行时间。 */
    fun started(): Boolean = name.isNotBlank() || prompt.isNotBlank()
}
