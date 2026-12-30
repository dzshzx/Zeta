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
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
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
        Modifier.fillMaxWidth()
            .padding(start = ZetaSpacing.Sm, end = ZetaSpacing.Sm, bottom = ZetaSpacing.Sm)
            .semantics(
                mergeDescendants = true,
            ) {
                heading()
            },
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
        modifier = modifier.padding(horizontal = ZetaSpacing.Sm, vertical = ZetaSpacing.Xs),
    )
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
