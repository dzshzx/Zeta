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
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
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
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.SelectPill
import com.dzshzx.zeta.ui.components.miuix.TextField
import java.time.DayOfWeek
import java.time.Instant
import java.time.LocalTime
import java.time.ZoneId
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
 * 新建或编辑一个任务。原任务每次重组都按 [taskId] 从清单里重新取（运行记录实时更新），保存或删除后停在关闭那一刻；输入框的值只在打开时取一次；返回直接丢掉没保存的修改。
 * 编辑时下面还有运行记录和删除。
 */
@Composable
internal fun TaskEditor(
    hub: ConversationHub,
    backend: String,
    taskId: String?,
    defaultHarness: String,
    onBack: () -> Unit,
    onOpenConversation: () -> Unit,
) {
    val app = LocalContext.current.applicationContext as Application
    val closing = remember { EditorClosing<ScheduledTask>() }
    val original =
        closing.hold(taskId?.let { id -> ScheduleStore.observed.firstOrNull { it.id == id } })
    val form = remember { TaskForm(original, defaultHarness) }
    var dialog by remember { mutableStateOf<EditorDialog?>(null) }
    // 点「立即运行一次」的返回信息，保留到编辑页关闭
    var runMessage by remember { mutableStateOf<String?>(null) }
    val now = WallClock.instant()
    val zone = ZoneId.systemDefault()
    val rule = form.rule()
    val edited = Schedules.edit(original, form.draft(rule), enabled = null, now, zone)
    val problem = edited.problem
    val footer =
        timeFooter(
            problem.takeIf { form.started() || original != null },
            Schedules.nextTrigger(rule, now, zone),
            now,
            zone,
        )

    fun save() {
        if (problem != null) return
        closing.close(original) {
            saveTask(app, backend, original, edited.draft, now)
            onBack()
        }
    }

    MiuixPage(
        title =
            if (original == null) Strings.settingsScheduleNew() else Strings.settingsScheduleEdit(),
        onBack = onBack,
        actions = {
            IconActionButton(
                icon = MiuixSymbolIcons.Ok,
                contentDescription = Strings.commonSave(),
                enabled = problem == null && !closing.closing,
                onClick = ::save,
            )
        },
        dialogs = {
            EditorDialogs(
                dialog = dialog,
                form = form,
                defaultCwd = hub.defaultCwd(backend),
                original = original,
                onClose = { dialog = null },
                onDelete = {
                    dialog = null
                    closing.close(original) {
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
        item(key = "run") {
            RunGroup(hub, backend, form) { dialog = EditorDialog.Cwd }
        }
        item(key = "alert") {
            OnlyOnChangeGroup(hub, form.onlyOnChange) { form.onlyOnChange = it }
        }
        if (original != null) {
            item(key = "record") {
                RecordGroup(hub, original, now, zone, runMessage, onOpenConversation) {
                    runMessage = ScheduleRunner.start(app, original, manual = true)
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
                clockText(form.time),
            ) {
                onDialog(EditorDialog.Time)
            }
        }
    }
}

private fun clockText(time: LocalTime): String = "%02d:%02d".format(time.hour, time.minute)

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
    hub: ConversationHub,
    backend: String,
    form: TaskForm,
    onPickCwd: () -> Unit,
) {
    PreferenceGroup(
        title = Strings.settingsScheduleRunGroup(),
        footer = Strings.settingsScheduleRunFooter(),
    ) {
        item(key = "harness") { HarnessPreference(form.harness, form::changeHarness) }
        item(key = "cwd") {
            BasicComponent(
                title = Strings.commonWorkingDir(),
                summary =
                    form.cwd.ifBlank {
                        Strings.settingsScheduleDefaultCwd(hub.defaultCwd(backend))
                    },
                onClick = onPickCwd,
            )
        }
        item(key = "model") {
            ModelPreference(hub, backend, form.model, form.harness) { form.model = it }
        }
        item(key = "mode") {
            PermissionModePreference(
                harness = form.harness,
                mode = form.mode,
                allowAll = form.allowAll,
                onMode = { form.mode = it },
                onAllowAll = { form.allowAll = it },
            )
        }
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
    hub: ConversationHub,
    task: ScheduledTask,
    now: Instant,
    zone: ZoneId,
    runMessage: String?,
    onOpenConversation: () -> Unit,
    onRunNow: () -> Unit,
) {
    val running = task.lastRun?.outcome == RunOutcome.Running || ScheduleRunner.isRunning(task.id)
    PreferenceGroup(title = Strings.commonRunHistory()) {
        task.lastRun?.let { run ->
            item(key = "last") { LastRunRow(hub, run, now, zone, onOpenConversation) }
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

/** 编辑页上的各项，打开时从原任务（新建时从默认值）取一次。切换重复方式时日期、星期、间隔、时刻各自保留。 */
@Stable
private class TaskForm(original: ScheduledTask?, defaultHarness: String) {
    private val rule = original?.rule

    var name by mutableStateOf(original?.name.orEmpty())
    var prompt by mutableStateOf(original?.prompt.orEmpty())
    var kind by mutableStateOf(rule?.kind ?: RuleKind.Daily)
    var time by mutableStateOf(rule?.time ?: DefaultTime)
    var date by
        mutableStateOf(
            when (rule) {
                is ScheduleRule.Once -> rule.at.toLocalDate()
                is ScheduleRule.Interval -> rule.start.toLocalDate()
                else -> WallClock.today()
            },
        )
    var days by mutableStateOf((rule as? ScheduleRule.Weekly)?.days ?: Workdays)
    var hours by mutableStateOf((rule as? ScheduleRule.Interval)?.hours ?: DefaultHours)
    var harness by mutableStateOf(Harnesses.normalize(original?.harness ?: defaultHarness))
    var cwd by mutableStateOf(original?.cwd.orEmpty())
    var model by mutableStateOf(original?.model)
    var mode by mutableStateOf(original?.permissionMode ?: Schedules.DEFAULT_MODE)
    var allowAll by mutableStateOf(original?.allowAll ?: false)
    var newSession by mutableStateOf(original?.newSession ?: true)
    var onlyOnChange by mutableStateOf(original?.onlyOnChange ?: false)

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

    /** 换了工具：模型回到跟随默认，权限模式和全部放行按新工具换算；选的还是同一个时不动。 */
    fun changeHarness(chosen: String) {
        if (chosen == harness) return
        val (nextMode, nextAllowAll) = migratePermissionForHarness(chosen, mode, allowAll)
        harness = chosen
        model = null
        mode = nextMode
        allowAll = nextAllowAll
    }

    /** 名称或指令填过了：新建页这时才说哪里还不对，刚打开时先显示下次运行时间。 */
    fun started(): Boolean = name.isNotBlank() || prompt.isNotBlank()
}
