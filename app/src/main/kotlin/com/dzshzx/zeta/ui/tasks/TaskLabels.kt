package com.dzshzx.zeta.ui.tasks

import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.core.singleLine
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings

object TaskLabels {
    fun kind(task: BackgroundTask): String =
        when (task.kind) {
            TaskKind.Command -> CoreStrings.tasksKindCommand()
            TaskKind.Monitor -> CoreStrings.tasksKindMonitor()
            TaskKind.Agent ->
                task.agentType
                    ?.takeIf { it.isNotBlank() }
                    ?.let { CoreStrings.tasksKindAgentType(it) } ?: CoreStrings.tasksKindAgent()
            TaskKind.Other -> task.type.ifBlank { CoreStrings.tasksKindOther() }
        }

    fun page(task: BackgroundTask): String =
        if (task.kind == TaskKind.Agent) CoreStrings.tasksKindAgent() else kind(task)

    fun title(task: BackgroundTask): String =
        task.description
            .singleLine()
            .ifEmpty {
                task.command
                    ?.lineSequence()
                    ?.firstOrNull { it.isNotBlank() }
                    ?.singleLine()
                    .orEmpty()
            }
            .ifEmpty { kind(task) }

    fun state(task: BackgroundTask): String =
        if (task.stopping) Strings.tasksStopping() else state(task.state)

    fun state(state: TaskState): String =
        when (state) {
            TaskState.Running -> Strings.tasksStateRunning()
            TaskState.Completed -> Strings.tasksStateCompleted()
            TaskState.Failed -> Strings.tasksStateFailed()
            TaskState.Stopped -> Strings.tasksStateStopped()
            TaskState.Ended -> Strings.tasksStateEnded()
        }

    /** 子代理任务列在「进行中 / 已结束」分组里时的行尾状态：组名已经说了的留空，只写正在停止、失败和已停止（规则同中枢的 `GroupStatusText`）。 */
    fun groupState(task: BackgroundTask): String =
        when (task.state) {
            TaskState.Running -> if (task.stopping) Strings.tasksStopping() else ""
            TaskState.Failed,
            TaskState.Stopped -> state(task.state)
            TaskState.Completed,
            TaskState.Ended -> ""
        }

    fun hasElapsed(task: BackgroundTask): Boolean =
        task.startedAt > 0L && (task.running || task.endedAt != null)

    /** 仅当有有效起始时间且仍在运行或已记录结束时间时才返回耗时；运行中直接返回纯耗时，避免与行尾「运行中」重复。 */
    fun elapsedOrNull(task: BackgroundTask, now: Long): String? {
        if (!hasElapsed(task)) return null
        val time = formatElapsed(task.elapsedMs(now))
        return if (task.running) time else Strings.tasksSummaryTook(time)
    }

    fun conversation(busy: Boolean, waiting: Boolean, tasks: Int, schedule: String?): String {
        val state =
            when {
                waiting -> Strings.sidebarStatusWaiting()
                busy -> Strings.tasksConvAnswering()
                tasks > 0 -> Strings.tasksConvTasks(tasks)
                else -> Strings.tasksConvIdle()
            }
        return if (schedule == null) state else Strings.tasksConvSchedule(schedule, state)
    }

    fun outputHeader(totalBytes: Long, truncated: Boolean): String =
        when {
            totalBytes <= 0 -> Strings.tasksOutput()
            truncated -> Strings.tasksOutputTruncated(formatBytes(totalBytes))
            else -> Strings.tasksOutputSize(formatBytes(totalBytes))
        }
}
