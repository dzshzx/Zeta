package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.PermissionId
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.schedule.RunOutcome
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.core.schedule.TaskRun
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalPageLeaving
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.nullableJsonSaver
import java.time.Instant
import java.time.ZoneId
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.preference.SwitchPreference

// 定时任务页和通知触发页共用的摘要文字与界面零件。

/** 打开的编辑页目标；每次打开递增 [openId]，转屏时保持不变。[id] 为 null 是新建。 */
@Serializable internal data class OpenTarget(val openId: Int, val id: String?)

internal val OpenTargetSaver = nullableJsonSaver<OpenTarget>()

/** 后台运行编辑页共用的运行参数（定时任务、通知触发）：命令行工具、工作目录、模型、权限模式与 Antigravity 全部放行开关。 */
internal data class RunParams(
    val harness: String,
    val cwd: String,
    val model: String?,
    val mode: String,
    val allowAll: Boolean,
) {
    /** 切换命令行工具：不同工具的模型清单不同，切工具时清空模型并按目标工具迁移权限模式与 `allowAll`。 */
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

/**
 * 后台运行编辑页共用的「运行方式」一组（定时任务与通知触发共用）：命令行工具、工作目录、模型与权限模式。 [cwdRow]
 * 默认渲染为点击弹出路径输入框的行，保留为可替换插槽，便于后续接入远程目录选择器时只改一处入口。
 */
@Composable
internal fun UnattendedRunGroup(
    backend: String,
    params: RunParams,
    footer: String,
    onChange: (RunParams) -> Unit,
    onPickCwd: () -> Unit,
    cwdRow: @Composable (cwd: String, defaultCwd: String, onPick: () -> Unit) -> Unit =
        { cwd, defaultCwd, onPick ->
            BasicComponent(
                title = Strings.commonWorkingDir(),
                summary = cwd.ifBlank { Strings.settingsScheduleDefaultCwd(defaultCwd) },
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
            HarnessPreference(params.harness) { chosen -> onChange(params.withHarness(chosen)) }
        }
        item(key = "cwd") { cwdRow(params.cwd, defaultCwd, onPickCwd) }
        item(key = "model") {
            ModelPreference(backend, params.model, params.harness) { model ->
                onChange(params.copy(model = model))
            }
        }
        item(key = "mode") {
            PermissionModePreference(
                harness = params.harness,
                mode = params.mode,
                allowAll = params.allowAll,
                onMode = { mode -> onChange(params.copy(mode = mode)) },
                onAllowAll = { allowAll -> onChange(params.copy(allowAll = allowAll)) },
            )
        }
        extraItems()
    }
}

private const val Separator = " · "

/** 运行结果的叫法。 */
internal fun outcomeWord(outcome: RunOutcome): String = outcome.label

/** 列表里一个任务的摘要：非默认工具的简称、规则、状态（运行中、时间已过、上次结果），没有的部分省掉。 */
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

/** 时间一组下面的说明：有不能保存的原因就说原因，否则说下次运行时间；都没有时为 null。 */
internal fun timeFooter(problem: String?, next: Instant?, now: Instant, zone: ZoneId): String? =
    problem ?: next?.let { Strings.settingsScheduleNextRun(Schedules.formatWhen(it, now, zone)) }

/** 「立即运行一次」下面的说明：运行中时说结果怎么告诉用户；没在运行时是上次点击的返回信息，没有就是提示。 */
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
    val platform = LocalPlatform.current
    val scope = rememberCoroutineScope()
    var fixing by remember { mutableStateOf(false) }
    val root = platform.environment.setup != SetupState.NoRoot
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

/**
 * 编辑页（定时任务、通知触发）的保存、删除只做一次。页面退场时由 `SlideInPage` 挡住输入，但那要等下一帧重组才生效； 点下到下一帧之间的再次点按，和退场时还在淡出的对话框上的点按，
 * 都靠这里拦下。
 */
@Stable
internal class CloseOnce {
    var done by mutableStateOf(false)
        private set

    /** 还没执行过时执行 [action]（保存或删除并关掉页面）；执行过了就什么都不做。 */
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

/** 不参与快照的一格：只在组合里改写和读取，改了不引起重组。 */
private class Held<T>(var value: T)

/** 改工作目录：框里的占位字是默认目录；确认时交出去掉首尾空白的输入，空字符串表示用默认目录。每次打开都从 [cwd] 重新填。 */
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

/** 跳过了几次（上一次还没跑完等原因）和最近一次跳过的时间；没跳过时不显示。 */
@Composable
internal fun SkipsRow(skips: Int, lastSkip: Long?, reason: String, now: Instant, zone: ZoneId) {
    if (skips <= 0) return
    val summary =
        lastSkip?.let {
            reason + Separator + Schedules.formatWhen(Instant.ofEpochMilli(it), now, zone)
        } ?: reason
    BasicComponent(title = Strings.settingsScheduleSkips(skips), summary = summary)
}

/** 「提醒」一组：只在有变化时提醒的开关；开着而手机工具关着时提醒它用不上。 */
@Composable
internal fun OnlyOnChangeGroup(
    checked: Boolean,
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
                onCheckedChange = onChange,
            )
        }
    }
}

/** 上一次运行：结果、时间（手动运行的加标记）；没有对话或结果是「没有变化」时再接上那次的说明。有对话时点了打开它。 */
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
    // 有对话时回答在对话里看，这里不重复；没有对话或「没有变化」时说明就是全部结果
    val showSummary = run.sessionId == null || run.outcome == RunOutcome.NoChange
    val detail = run.summary.takeIf { showSummary && it.isNotBlank() }
    return time + manual + (detail?.let { Separator + it } ?: "")
}
