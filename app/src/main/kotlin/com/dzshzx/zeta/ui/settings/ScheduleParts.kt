package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionId
import com.dzshzx.zeta.core.hub.HubArchivedAutomation
import com.dzshzx.zeta.core.hub.HubArchivedAutomations
import com.dzshzx.zeta.core.migration.ArchivedAutomationView
import com.dzshzx.zeta.core.migration.mergeArchivedAutomations
import com.dzshzx.zeta.core.schedule.RunOutcome
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.core.schedule.TaskRun
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPageLeaving
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.SwitchPreference
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.nullableJsonSaver
import java.time.Instant
import java.time.ZoneId
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Serializable internal data class OpenTarget(val openId: Int, val id: String?)

internal val OpenTargetSaver = nullableJsonSaver<OpenTarget>()

internal data class RunParams(
    val harness: String,
    val cwd: String,
    val model: String?,
    val mode: String,
    val allowAll: Boolean,
) {
    fun withHarness(chosen: String): RunParams {
        if (chosen == harness) return this
        val (nextMode, nextAllowAll) = migratePermissionForHarness(chosen, mode, allowAll)
        return copy(
            harness = chosen,
            model = null,
            mode = nextMode,
            allowAll = nextAllowAll,
        )
    }
}

@Composable
internal fun rememberHubArchivedAutomations(backend: String): HubArchivedAutomations {
    val bridge = LocalHubBridge.current
    var archived by remember(backend, bridge) { mutableStateOf(HubArchivedAutomations()) }
    LaunchedEffect(backend, bridge) {
        archived =
            if (bridge == null) {
                HubArchivedAutomations()
            } else {
                withContext(Dispatchers.IO) {
                    runCatching { bridge.config.fetchArchivedAutomations() }
                        .getOrDefault(HubArchivedAutomations())
                }
            }
    }
    return archived
}

internal fun HubArchivedAutomation.toArchivedView(): ArchivedAutomationView =
    ArchivedAutomationView(
        id = id,
        name = name,
        prompt = prompt,
        backend = backend,
        harness = harness,
        fromHub = true,
    )

internal fun <T> mergeArchivedWithHub(
    local: List<T>,
    hub: List<HubArchivedAutomation>,
    backend: String,
    mapLocal: (T) -> ArchivedAutomationView,
): List<ArchivedAutomationView> =
    mergeArchivedAutomations(
        local = local.map(mapLocal),
        hub = hub.map(HubArchivedAutomation::toArchivedView),
        backend = backend,
    )

@Composable
internal fun ArchivedAutomationsGroup(
    title: String,
    footer: String,
    items: List<ArchivedAutomationView>,
    onOpen: (ArchivedAutomationView) -> Unit,
) {
    if (items.isEmpty()) return
    PreferenceGroup(title = title, footer = footer) {
        items.forEach { item ->
            val summary =
                listOfNotNull(
                        harnessBadge(item.harness),
                        item.subtitle.takeIf { it.isNotBlank() },
                        Strings.sidebarArchivedMark(),
                        if (item.fromHub) Strings.settingsArchivedReadOnlyHub() else null,
                    )
                    .joinToString(Separator)
            item(key = "archived-${item.id}") {
                BasicComponent(
                    title = item.name,
                    summary = summary,
                    onClick = { onOpen(item) },
                )
            }
        }
    }
}

@Composable
internal fun ArchivedAutomationDialogs(
    selected: ArchivedAutomationView?,
    onDismiss: () -> Unit,
    onDelete: (ArchivedAutomationView) -> Unit,
) {
    var confirmingDelete by
        remember(selected?.id, selected?.fromHub) {
            mutableStateOf<ArchivedAutomationView?>(null)
        }
    val shown = selected
    val summary = shown?.let { item ->
        val toolTitle = Harnesses.parseOrNull(item.harness)?.let(Harnesses::title) ?: item.harness
        listOfNotNull(
                toolTitle.takeIf { it.isNotBlank() }?.let(Strings::settingsArchivedDetailHarness),
                item.subtitle.takeIf { it.isNotBlank() },
                if (item.fromHub) Strings.settingsArchivedReadOnlyHub() else null,
                Strings.settingsArchivedDetailBadge(),
            )
            .joinToString(Separator)
    }
    val detailContent: (@Composable () -> Unit)? =
        shown
            ?.prompt
            ?.takeIf { it.isNotBlank() }
            ?.let { prompt ->
                {
                    Column(
                        modifier = Modifier.padding(top = 4.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Text(
                            text = Strings.settingsArchivedDetailPrompt(),
                            style = MiuixTheme.textStyles.footnote1,
                            color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                        )
                        Text(
                            text = prompt,
                            style = MiuixTheme.textStyles.body2,
                            color = MiuixTheme.colorScheme.onSurface,
                        )
                    }
                }
            }
    if (shown != null && confirmingDelete == null) {
        if (shown.deletable) {
            ConfirmDialog(
                show = true,
                title = shown.name,
                summary = summary,
                cancelText = Strings.commonClose(),
                confirmText = Strings.commonDelete(),
                destructive = true,
                onConfirm = { confirmingDelete = shown },
                onDismissRequest = onDismiss,
                content = detailContent,
            )
        } else {
            NoticeDialog(
                show = true,
                title = shown.name,
                summary = summary,
                onDismissRequest = onDismiss,
                content = detailContent,
            )
        }
    }
    confirmingDelete?.let { target ->
        ConfirmDialog(
            show = true,
            title = Strings.settingsArchivedDeleteTitle(),
            summary = Strings.settingsArchivedDeleteSummary(target.name),
            confirmText = Strings.commonDelete(),
            destructive = true,
            onConfirm = {
                confirmingDelete = null
                onDismiss()
                onDelete(target)
            },
            onDismissRequest = { confirmingDelete = null },
        )
    }
}

@Composable
internal fun UnattendedRunGroup(
    backend: String,
    params: RunParams,
    footer: String,
    onChange: (RunParams) -> Unit,
    onPickCwd: () -> Unit,
    enabled: Boolean = true,
    cwdRow: @Composable (cwd: String, defaultCwd: String, onPick: () -> Unit) -> Unit =
        { cwd, defaultCwd, onPick ->
            ActionRow(
                title = Strings.commonWorkingDir(),
                summary = cwd.ifBlank { Strings.settingsScheduleDefaultCwd(defaultCwd) },
                enabled = enabled,
                onClick = onPick,
            )
        },
    extraItems: PreferenceGroupScope.() -> Unit = {},
) {
    val defaultCwd = LocalDeviceSettings.current.defaultCwd(backend)
    PreferenceGroup(
        title = Strings.settingsScheduleRunGroup(),
        footer = footer,
    ) {
        item(key = "harness") {
            HarnessPreference(params.harness, enabled = enabled) { chosen ->
                onChange(params.withHarness(chosen))
            }
        }
        item(key = "cwd") { cwdRow(params.cwd, defaultCwd, onPickCwd) }
        item(key = "model") {
            ModelPreference(backend, params.model, params.harness, enabled = enabled) { model ->
                onChange(params.copy(model = model))
            }
        }
        item(key = "mode") {
            PermissionModePreference(
                harness = params.harness,
                mode = params.mode,
                allowAll = params.allowAll,
                enabled = enabled,
                onMode = { mode -> onChange(params.copy(mode = mode)) },
                onAllowAll = { allowAll -> onChange(params.copy(allowAll = allowAll)) },
            )
        }
        extraItems()
    }
}

private const val Separator = " · "

internal fun outcomeWord(outcome: RunOutcome): String = outcome.label

internal fun taskSummary(task: ScheduledTask, now: Instant, zone: ZoneId): String {
    val last = task.lastRun
    val state =
        when {
            last?.outcome == RunOutcome.Running -> Strings.settingsScheduleRunning()
            task.enabled && Schedules.nextTrigger(task.rule, now, zone) == null ->
                Strings.settingsScheduleTimePassed()
            last != null -> Strings.settingsScheduleLastOutcome(outcomeWord(last.outcome))
            else -> null
        }
    return listOfNotNull(harnessBadge(task.harness), Schedules.describe(task.rule), state)
        .joinToString(Separator)
}

internal fun timeFooter(problem: String?, next: Instant?, now: Instant, zone: ZoneId): String? =
    problem ?: next?.let { Strings.settingsScheduleNextRun(Schedules.formatWhen(it, now, zone)) }

internal fun runNowSummary(running: Boolean, onlyOnChange: Boolean, runMessage: String?): String =
    when {
        running && onlyOnChange -> Strings.settingsScheduleRunningOnChange()
        running -> Strings.settingsScheduleRunningNotify()
        else -> runMessage ?: Strings.settingsScheduleRunNowHint()
    }

/** 缺一项权限时列表顶上的提示块，点了去授予：有 root 先试 root，不行再打开系统设置。处理期间摘要换成「正在授予」且不能再点。 拿没拿到由调用方重新读取后决定还显不显示。 */
@Composable
internal fun PermissionFixNotice(
    id: PermissionId,
    title: String,
    reason: String,
    tone: StatusTone,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var fixing by remember { mutableStateOf(false) }
    val root = rememberHasRoot() != false // 没查出来时当作有：先试 root，不行还会打开系统设置
    val summary =
        when {
            fixing -> Strings.commonGranting()
            root -> Strings.settingsScheduleFixViaRoot(reason)
            else -> Strings.settingsScheduleFixInSettings(reason)
        }
    ListNotice(
        text = title,
        tone = tone,
        summary = summary,
        permission = true,
        onClick =
            if (fixing) null
            else {
                {
                    fixing = true
                    scope.launch {
                        try {
                            fixPermission(context, id, tryRoot = root)
                        } finally {
                            fixing = false
                        }
                    }
                }
            },
    )
}

@Stable
internal class CloseOnce {
    var done by mutableStateOf(false)
        private set

    fun run(action: () -> Unit) {
        if (done) return
        done = true
        action()
    }
}

/** 编辑页上该用的原对象：平时是清单里此刻的 [live]；页面退场期间（[LocalPageLeaving]）沿用退场前最后一次的值，刚删掉时不会闪成新建页。 */
@Composable
internal fun <T> heldWhileLeaving(live: T): T {
    val leaving = LocalPageLeaving.current
    val held = remember { Held(live) }
    if (!leaving) held.value = live
    return held.value
}

private class Held<T>(var value: T)

@Composable
internal fun CwdDialog(
    visible: Boolean,
    cwd: String,
    defaultCwd: String,
    onConfirm: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val opening = rememberOpening(visible)
    var input by remember(opening) { mutableStateOf(cwd) }
    TextInputDialog(
        show = visible,
        title = Strings.commonWorkingDir(),
        value = input,
        onValueChange = { input = it },
        confirmText = Strings.commonOk(),
        onConfirm = { onConfirm(input.trim()) },
        onDismissRequest = onDismiss,
        summary = Strings.settingsScheduleCwdSummary(defaultCwd),
        label = defaultCwd,
    )
}

@Composable
internal fun SkipsRow(skips: Int, lastSkip: Long?, reason: String, now: Instant, zone: ZoneId) {
    if (skips <= 0) return
    val summary =
        lastSkip?.let {
            reason + Separator + Schedules.formatWhen(Instant.ofEpochMilli(it), now, zone)
        } ?: reason
    BasicComponent(title = Strings.settingsScheduleSkips(skips), summary = summary)
}

@Composable
internal fun OnlyOnChangeGroup(
    checked: Boolean,
    enabled: Boolean = true,
    onChange: (Boolean) -> Unit,
) {
    val settings = LocalSettings.current
    val summary =
        when {
            checked && !settings.phoneTools -> Strings.settingsScheduleOnlyOnChangeNoTools()
            checked -> Strings.settingsScheduleOnlyOnChangeOn()
            else -> Strings.settingsScheduleOnlyOnChangeOff()
        }
    PreferenceGroup(
        title = Strings.settingsScheduleAlertGroup(),
        footer = Strings.settingsScheduleOnlyOnChangeFooter(),
    ) {
        item {
            SwitchPreference(
                title = Strings.settingsScheduleOnlyOnChange(),
                summary = summary,
                checked = checked,
                enabled = enabled,
                onCheckedChange = onChange,
            )
        }
    }
}

@Composable
internal fun LastRunRow(
    run: TaskRun,
    now: Instant,
    zone: ZoneId,
    onOpenConversation: () -> Unit,
) {
    val conversations = LocalConversations.current
    val title = Strings.settingsScheduleLastRun(outcomeWord(run.outcome))
    val summary = lastRunSummary(run, now, zone)
    val session = run.sessionId
    if (session == null) {
        BasicComponent(title = title, summary = summary)
    } else {
        ArrowPreference(
            title = title,
            summary = summary,
            onClick = {
                conversations.openConversation(session)
                onOpenConversation()
            },
        )
    }
}

private fun lastRunSummary(run: TaskRun, now: Instant, zone: ZoneId): String {
    val time = Schedules.formatWhen(Instant.ofEpochMilli(run.at), now, zone)
    val manual = if (run.manual) Strings.settingsScheduleManual() else ""
    val showSummary = run.sessionId == null || run.outcome == RunOutcome.NoChange
    val detail = run.summary.takeIf { showSummary && it.isNotBlank() }
    return time + manual + (detail?.let { Separator + it } ?: "")
}
