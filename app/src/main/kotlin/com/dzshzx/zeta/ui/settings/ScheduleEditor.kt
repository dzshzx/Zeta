package com.dzshzx.zeta.ui.settings

import android.app.Application
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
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
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.EditorPage
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.SelectPill
import com.dzshzx.zeta.ui.components.miuix.TextField
import java.time.DayOfWeek
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import kotlinx.serialization.Serializable
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.BasicComponentDefaults
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.preference.SwitchPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val DefaultTime: LocalTime = LocalTime.of(8, 0)

private val Workdays: Set<DayOfWeek> =
    setOf(
        DayOfWeek.MONDAY,
        DayOfWeek.TUESDAY,
        DayOfWeek.WEDNESDAY,
        DayOfWeek.THURSDAY,
        DayOfWeek.FRIDAY,
    )

private const val DefaultHours = 3

private const val PromptMaxLines = 10

private enum class EditorDialog {
    Time,
    Date,
    Hours,
    Cwd,
    Delete,
}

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
    val isArchived = original?.archived == true
    val editable = !isArchived
    val form = rememberSaveable(saver = TaskFormSaver) { TaskForm(original, defaultHarness) }
    var dialog by remember { mutableStateOf<EditorDialog?>(null) }
    var runMessage by remember { mutableStateOf<String?>(null) }
    val now = WallClock.instant()
    val zone = ZoneId.systemDefault()
    val rule = form.rule()
    val edited = Schedules.edit(original, form.draft(rule), enabled = null, now, zone)
    val problem = edited.problem
    val visibleProblem =
        if (isArchived) null else problem?.takeIf { form.started() || original != null }
    val footer =
        if (isArchived || visibleProblem != null) null
        else timeFooter(null, Schedules.nextTrigger(rule, now, zone), now, zone)
    fun save() {
        if (isArchived || problem != null) return
        closing.run {
            saveTask(app, backend, original, edited.draft, now)
            onBack()
        }
    }

    EditorPage(
        title =
            if (original == null) Strings.settingsScheduleNew() else Strings.settingsScheduleEdit(),
        dirty = editable && form.dirty,
        canSave = editable && problem == null && !closing.done,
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
        item(key = "name") { NameField(form, editable) }
        item(key = "prompt") { PromptField(form, editable) }
        item(key = "time") { TimeGroup(form, footer, editable) { dialog = it } }
        visibleProblem?.let { text ->
            item(key = "problem") { ListNotice(text, StatusTone.Error) }
        }
        item(key = "run") {
            RunGroup(backend, form, editable) { dialog = EditorDialog.Cwd }
        }
        item(key = "alert") {
            OnlyOnChangeGroup(form.onlyOnChange, enabled = editable) { form.onlyOnChange = it }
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

private fun deleteTask(app: Application, task: ScheduledTask) {
    ScheduleStore.update(app) { list -> list.filterNot { it.id == task.id } }
    ScheduleRunner.clearNotification(app, task.id)
}

@Composable
private fun NameField(form: TaskForm, enabled: Boolean) {
    FieldGroup(title = Strings.settingsScheduleName()) {
        TextField(
            value = form.name,
            onValueChange = { form.name = it.clipChars(Schedules.MAX_NAME) },
            label = Strings.settingsScheduleNameHint(),
            enabled = enabled,
            showClearButton = enabled,
            singleLine = true,
        )
    }
}

@Composable
private fun PromptField(form: TaskForm, enabled: Boolean) {
    FieldGroup(title = Strings.settingsSchedulePrompt()) {
        TextField(
            value = form.prompt,
            onValueChange = { form.prompt = it },
            label = Strings.settingsSchedulePromptHint(),
            enabled = enabled,
            maxLines = PromptMaxLines,
        )
    }
}

@Composable
private fun TimeGroup(
    form: TaskForm,
    footer: String?,
    enabled: Boolean,
    onDialog: (EditorDialog) -> Unit,
) {
    val today = WallClock.today()
    val kind = form.kind
    PreferenceGroup(title = Strings.settingsScheduleTime(), footer = footer) {
        item(key = "kind") {
            SegmentedTabs(
                tabs = RuleKind.entries.map { it.label },
                selectedIndex = kind.ordinal,
                onSelect = { form.kind = RuleKind.entries[it] },
                modifier = Modifier.fillMaxWidth().padding(CardRowPadding),
                enabled = enabled,
            )
        }
        when (kind) {
            RuleKind.Once ->
                item(key = "date") {
                    ArrowPreference(
                        title = Strings.settingsScheduleDate(),
                        endActions = { PreferenceValue(scheduleDateText(form.date, today)) },
                        enabled = enabled,
                        onClick = { onDialog(EditorDialog.Date) },
                    )
                }
            RuleKind.Daily -> Unit
            RuleKind.Weekly ->
                item(key = "days") {
                    DayPills({ form.days }, enabled = enabled) { form.days = it }
                }
            RuleKind.Interval -> {
                item(key = "every") {
                    ArrowPreference(
                        title = Strings.settingsScheduleEvery(),
                        endActions = { PreferenceValue(Strings.settingsScheduleHours(form.hours)) },
                        enabled = enabled,
                        onClick = { onDialog(EditorDialog.Hours) },
                    )
                }
                item(key = "start") {
                    ArrowPreference(
                        title = Strings.settingsScheduleStartDate(),
                        endActions = { PreferenceValue(scheduleDateText(form.date, today)) },
                        enabled = enabled,
                        onClick = { onDialog(EditorDialog.Date) },
                    )
                }
            }
        }
        item(key = "clock") {
            ArrowPreference(
                title =
                    if (kind == RuleKind.Interval) Strings.settingsScheduleStartTime()
                    else Strings.settingsScheduleTime(),
                endActions = { PreferenceValue(Schedules.clock(form.time)) },
                enabled = enabled,
                onClick = { onDialog(EditorDialog.Time) },
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun DayPills(
    selectedDays: () -> Set<DayOfWeek>,
    enabled: Boolean = true,
    onChange: (Set<DayOfWeek>) -> Unit,
) {
    FlowRow(
        Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        val days = selectedDays()
        DayOfWeek.entries.forEach { day ->
            SelectPill(
                text = Schedules.dayShort(day),
                selected = day in days,
                onClick = {
                    if (!enabled) return@SelectPill
                    // 两次点按之间可能还没重组，按这一刻的选择切换。
                    val current = selectedDays()
                    onChange(if (day in current) current - day else current + day)
                },
            )
        }
    }
}

@Composable
private fun RunGroup(
    backend: String,
    form: TaskForm,
    enabled: Boolean,
    onPickCwd: () -> Unit,
) {
    UnattendedRunGroup(
        backend = backend,
        params = form.runParams(),
        footer = Strings.settingsScheduleRunFooter(),
        onChange = form::applyRunParams,
        onPickCwd = onPickCwd,
        enabled = enabled,
    ) {
        item(key = "session") {
            SwitchPreference(
                title = Strings.settingsScheduleNewSession(),
                summary =
                    if (form.newSession) Strings.settingsScheduleNewSessionOn()
                    else Strings.settingsScheduleNewSessionOff(),
                checked = form.newSession,
                enabled = enabled,
                onCheckedChange = { form.newSession = it },
            )
        }
    }
}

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
                enabled = !running && !task.archived,
                onClick = onRunNow,
            )
        }
    }
}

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
            val rawHarness = original?.harness ?: defaultHarness
            val resolvedHarness =
                if (original?.archived == true) {
                    Harnesses.parseOrNull(rawHarness)
                        ?: rawHarness.trim().ifEmpty { Harnesses.DEFAULT }
                } else {
                    Harnesses.resolveOrDefault(rawHarness)
                }
            val defaultMode =
                if (Harnesses.parseOrNull(resolvedHarness) != null) {
                    Harnesses.normalizePermission(resolvedHarness, Schedules.DEFAULT_MODE, false)
                        .first
                } else {
                    Schedules.DEFAULT_MODE
                }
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

    fun started(): Boolean = name.isNotBlank() || prompt.isNotBlank()
}
