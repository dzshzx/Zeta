package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.i18n.Strings
import kotlinx.coroutines.delay
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable
internal fun AgentSectionTitle(active: Boolean, count: Int, waiting: Int = 0) {
    val title = if (active) Strings.chatStatusTodoInProgress() else Strings.tasksStateEnded()
    val color = MiuixTheme.colorScheme.onSurfaceVariantSummary
    Row(
        Modifier.fillMaxWidth().padding(start = 8.dp, end = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            "$title · $count",
            style = MiuixTheme.textStyles.body2,
            color = color,
            modifier = Modifier.weight(1f),
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        if (waiting > 0) {
            Text(
                Strings.subagentsWaitingCount(waiting),
                style = MiuixTheme.textStyles.footnote1,
                color = color,
            )
        }
    }
}

@Composable
internal fun AgentEmptyActiveNote(modifier: Modifier = Modifier) {
    Text(
        Strings.subagentsNoActive(),
        style = MiuixTheme.textStyles.body2,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        modifier = modifier.padding(horizontal = 8.dp, vertical = 4.dp),
    )
}

/**
 * 非「进行中 / 已结束」分组（如协同/阶段分组）的子代理行状态归一化：
 * 保留正常状态显示，仅处理告警、已终止，以及失去活跃分支的残留 running/waiting。
 */
internal fun agentUngroupedRowStatus(
    statusCode: String,
    statusText: String,
    ongoing: Boolean,
    killed: Boolean = false,
    tone: StatusTone? = null,
    hasAlert: Boolean = false,
): String {
    val code = statusCode.trim().lowercase()
    if (hasAlert || tone == StatusTone.Error || tone == StatusTone.Warning) return statusText
    if (killed || code == "killed") return Strings.agentTreeStatusKilled()
    if (!ongoing && (code == "running" || code == "waiting")) {
        return Strings.tasksStateEnded()
    }
    return statusText
}

/**
 * 统一「进行中 / 已结束」分组内的子代理行状态显隐规则：
 * - 在「进行中」分组内（[activeGroup] = true）：去掉泛化「运行中 / 正在工作」兜底；保留等待中、正在停止、告警态，以及活跃子树内已完成的非运行子节点。
 * - 在「已结束」分组内（[activeGroup] = false）：去掉泛化「已结束」与「已完成」；仅保留异常/中断结局（失败、出错、已停止、已终止、告警）。
 */
internal fun agentGroupedRowStatus(
    activeGroup: Boolean,
    statusCode: String,
    statusText: String,
    ongoing: Boolean = activeGroup,
    waiting: Boolean = false,
    stopping: Boolean = false,
    killed: Boolean = false,
    tone: StatusTone? = null,
    hasAlert: Boolean = false,
): String {
    val code = statusCode.trim().lowercase()
    val isWaiting = waiting || code == "waiting"
    val isKilled = killed || code == "killed"
    if (hasAlert || tone == StatusTone.Error || tone == StatusTone.Warning) return statusText
    if (isKilled) return Strings.agentTreeStatusKilled()
    if (activeGroup) {
        if (stopping) return Strings.tasksStopping()
        if (isWaiting) return Strings.agentTreeStatusWaiting()
        if (!ongoing || (code.isNotEmpty() && code != "running")) return statusText
        return ""
    }
    return when (code) {
        "failed",
        "error",
        "stopped" -> statusText
        else -> ""
    }
}

@Composable
internal fun agentTimeText(startedAt: Long, endedAt: Long, active: Boolean): String {
    if (active) return if (startedAt > 0) formatElapsed(rememberNow() - startedAt) else ""
    if (endedAt <= 0) return ""
    // 结束项只在分钟变化时更新，不让历史列表一直驱动秒钟。
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val visible = LocalIndicatorsActive.current
    var minutes by
        remember(endedAt) { mutableLongStateOf((WallClock.millis() - endedAt) / 60_000L) }
    LaunchedEffect(lifecycle, visible, endedAt) {
        if (!visible) return@LaunchedEffect
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                val age = WallClock.millis() - endedAt
                minutes = age / 60_000L
                delay(60_000L - age.mod(60_000L))
            }
        }
    }
    return when {
        minutes < 1 -> Strings.subagentsJustNow()
        minutes < 60 -> Strings.subagentsAgoMinutes(minutes.toInt())
        minutes < 1440 -> Strings.subagentsAgoHours((minutes / 60).toInt())
        else -> Strings.subagentsAgoDays((minutes / 1440).toInt())
    }
}
