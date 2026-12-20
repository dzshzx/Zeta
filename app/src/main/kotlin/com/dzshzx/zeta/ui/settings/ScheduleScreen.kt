package com.dzshzx.zeta.ui.settings

import android.app.Application
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionId
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.migration.ArchivedAutomationView
import com.dzshzx.zeta.core.migration.mergeArchivedAutomations
import com.dzshzx.zeta.core.schedule.ScheduleAlarms
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SwitchWithDividerPreference
import java.time.ZoneId
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.preference.ArrowPreference

@Composable
internal fun ScheduleEntry(backend: String, onOpen: () -> Unit) {
    val context = LocalContext.current
    LaunchedEffect(Unit) { withContext(Dispatchers.IO) { ScheduleStore.load(context) } }
    val tasks = ScheduleStore.observed.filter { it.backend == backend }
    val enabled = tasks.filter { it.enabled }
    val now = WallClock.instant()
    val zone = ZoneId.systemDefault()
    val next = enabled.mapNotNull { Schedules.nextTrigger(it.rule, now, zone) }.minOrNull()
    ArrowPreference(
        title = Strings.settingsTitleSchedules(),
        summary = next?.let { Strings.settingsScheduleNext(Schedules.formatWhen(it, now, zone)) },
        endActions = {
            if (tasks.isNotEmpty()) {
                PreferenceValue(
                    if (enabled.isEmpty()) Strings.settingsScheduleAllOff()
                    else Strings.settingsScheduleOnCount(enabled.size),
                )
            }
        },
        onClick = onOpen,
    )
}

@Composable
internal fun ScheduleScreen(
    backend: String,
    onBack: () -> Unit,
    onOpenConversation: () -> Unit,
    defaultHarness: String = Harnesses.DEFAULT,
) {
    val app = LocalContext.current.applicationContext as Application
    LaunchedEffect(Unit) { withContext(Dispatchers.IO) { ScheduleStore.load(app) } }
    val total = ScheduleStore.observed.size
    val canAdd = total < Schedules.MAX_TASKS
    val tasks = ScheduleStore.observed.filter { it.backend == backend }
    val hubArchived = rememberHubArchivedAutomations(backend)
    val archived =
        mergeArchivedAutomations(
            local =
                ScheduleStore.archivedObserved.map { item ->
                    ArchivedAutomationView(
                        id = item.id,
                        name = item.name,
                        prompt = item.prompt,
                        backend = item.backend,
                        harness = item.harness,
                        deletable = true,
                        fromHub = false,
                    )
                },
            hub =
                hubArchived.scheduledTasks.map { item ->
                    ArchivedAutomationView(
                        id = item.id,
                        name = item.name,
                        prompt = item.prompt,
                        backend = item.backend,
                        harness = item.harness,
                        deletable = false,
                        fromHub = true,
                    )
                },
            backend = backend,
        )
    val exact = rememberPermissionState(ScheduleAlarms::exact)
    var nextOpenId by rememberSaveable { mutableIntStateOf(0) }
    var editing by
        rememberSaveable(stateSaver = OpenTargetSaver) { mutableStateOf<OpenTarget?>(null) }
    var selectedArchived by remember { mutableStateOf<ArchivedAutomationView?>(null) }

    MiuixPage(
        title = Strings.settingsTitleSchedules(),
        onBack = onBack,
        actions = {
            IconActionButton(
                MiuixSymbolIcons.Add,
                Strings.settingsScheduleNew(),
                enabled = canAdd,
            ) {
                editing = OpenTarget(++nextOpenId, null)
            }
        },
        dialogs = {
            ArchivedAutomationDialogs(
                selected = selectedArchived,
                onDismiss = { selectedArchived = null },
                onDelete = { item -> ScheduleStore.deleteArchivedTask(app, item.id) },
            )
        },
    ) {
        if (!exact) {
            item(key = "exact") {
                PermissionFixNotice(
                    PermissionId.ExactAlarm,
                    Strings.settingsScheduleExactAlarmMissing(),
                    Strings.settingsScheduleExactAlarmReason(),
                    StatusTone.Warning,
                )
            }
        }
        if (!canAdd) {
            item(key = "limit") {
                ListNotice(
                    text = Strings.settingsScheduleLimitReached(Schedules.MAX_TASKS),
                    tone = StatusTone.Neutral,
                    summary = Strings.settingsScheduleLimitReachedSummary(),
                )
            }
        }
        item(key = "tasks") { TaskList(app, tasks) { editing = OpenTarget(++nextOpenId, it.id) } }
        if (archived.isNotEmpty()) {
            item(key = "archived") {
                ArchivedAutomationsGroup(
                    title = Strings.settingsScheduleArchivedTitle(archived.size),
                    footer = Strings.settingsScheduleArchivedFooter(),
                    items = archived,
                    onOpen = { selectedArchived = it },
                )
            }
        }
    }

    SlideInPage(editing, onBack = { editing = null }) { target ->
        key(target.openId) {
            TaskEditor(
                backend = backend,
                taskId = target.id,
                defaultHarness = defaultHarness,
                onBack = { editing = null },
                onOpenConversation = onOpenConversation,
            )
        }
    }
}

@Composable
private fun TaskList(
    app: Application,
    tasks: List<ScheduledTask>,
    onEdit: (ScheduledTask) -> Unit,
) {
    val now = WallClock.instant()
    val zone = ZoneId.systemDefault()
    PreferenceGroup(
        title = Strings.settingsScheduleListTitle(tasks.size),
        footer = Strings.settingsScheduleListFooter(),
    ) {
        if (tasks.isEmpty()) {
            item { EmptyRow(Strings.settingsScheduleEmpty(), Strings.settingsScheduleEmptyHint()) }
        }
        tasks.forEach { task ->
            val summary = taskSummary(task, now, zone)
            item(key = task.id) {
                SwitchWithDividerPreference(
                    title = task.name,
                    summary = summary,
                    checked = task.enabled,
                    onCheckedChange = { on ->
                        ScheduleStore.updateTask(app, task.id) { it.copy(enabled = on) }
                    },
                    onClick = { onEdit(task) },
                )
            }
        }
    }
}
