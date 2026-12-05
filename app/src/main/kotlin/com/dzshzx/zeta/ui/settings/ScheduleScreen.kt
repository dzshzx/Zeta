package com.dzshzx.zeta.ui.settings

import android.app.Application
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.schedule.ScheduleAlarms
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.SwitchWithDividerPreference
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import java.time.ZoneId
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.preference.ArrowPreference

/** 设备页上的入口：主机 [backend] 上几个任务开着，最早的下次运行在什么时候。 */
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
        startAction = { SettingsIcon(ZetaIcons.Clock) },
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

/** 打开的编辑页；每次打开递增 [openId]，转屏时保持不变。[id] 为 null 是新建。 */
private data class EditTarget(val openId: Int, val id: String?)

private val EditTargetSaver =
    listSaver<EditTarget?, Any?>(
        save = { if (it == null) emptyList() else listOf(it.openId, it.id) },
        restore = { if (it.isEmpty()) null else EditTarget(it[0] as Int, it[1] as String?) },
    )

/** 主机 [backend] 上的定时任务：列表、开关；「+」新建，点一个进去编辑。闹钟都在手机上排，到点在这台主机上起对话。 */
@Composable
internal fun ScheduleScreen(
    hub: ConversationHub,
    backend: String,
    onBack: () -> Unit,
    onOpenConversation: () -> Unit,
    defaultHarness: String = Harnesses.DEFAULT,
) {
    val app = LocalContext.current.applicationContext as Application
    LaunchedEffect(Unit) { withContext(Dispatchers.IO) { ScheduleStore.load(app) } }
    // 上限按全部设备的任务一起算
    val total = ScheduleStore.observed.size
    val tasks = ScheduleStore.observed.filter { it.backend == backend }
    val exact = rememberPermissionState(ScheduleAlarms::exact)
    var nextOpenId by rememberSaveable { mutableIntStateOf(0) }
    var editing by
        rememberSaveable(stateSaver = EditTargetSaver) { mutableStateOf<EditTarget?>(null) }

    MiuixPage(
        title = Strings.settingsTitleSchedules(),
        onBack = onBack,
        actions = {
            IconActionButton(
                MiuixSymbolIcons.Add,
                Strings.settingsScheduleNew(),
                enabled = total < Schedules.MAX_TASKS,
            ) {
                editing = EditTarget(++nextOpenId, null)
            }
        },
    ) {
        if (!exact) {
            item(key = "exact") {
                PermissionFixNotice(
                    hub,
                    PermissionId.ExactAlarm,
                    Strings.settingsScheduleExactAlarmMissing(),
                    Strings.settingsScheduleExactAlarmReason(),
                    StatusTone.Warning,
                )
            }
        }
        item(key = "tasks") { TaskList(app, tasks) { editing = EditTarget(++nextOpenId, it.id) } }
    }

    SlideInPage(editing, onBack = { editing = null }) { target ->
        key(target.openId) {
            TaskEditor(
                hub = hub,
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
                    // 不校验：过了时间的单次任务也照样打开，摘要会写「时间已过」
                    onCheckedChange = { on ->
                        ScheduleStore.updateTask(app, task.id) { it.copy(enabled = on) }
                    },
                    onClick = { onEdit(task) },
                )
            }
        }
    }
}
