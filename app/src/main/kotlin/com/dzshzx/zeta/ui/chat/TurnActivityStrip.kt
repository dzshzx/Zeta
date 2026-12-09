package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.conv.TurnActivity
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ChatStrip
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.rememberNow
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 输入栏上方的轮次占用状态条：展示中枢算好的具体阻塞原因（执行工具、思考、等子代理或后台命令、系统状态）， 配实时秒表与点击跳转，避免工作组标题被图片或长步骤顶出视野后界面静止。 */
@Composable
internal fun TurnActivityStrip(
    conversation: Conversation,
    onLocateWork: ((Int) -> Unit)?,
    onOpenTasks: () -> Unit,
    onOpenSwarm: () -> Unit,
    onOpenAgentTree: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val act = conversation.turnActivity ?: return
    if (!act.prominent || act.text.isEmpty()) return
    val waiting = act.kind == "prompt"
    val tone = if (waiting) StatusTone.Warning else StatusTone.Running
    val onClick = turnActivityAction(act, onLocateWork, onOpenTasks, onOpenSwarm, onOpenAgentTree)
    val elapsed = rememberTurnElapsed(act, waiting)

    ChatStrip(
        modifier = modifier,
        onClick = onClick,
        onClickLabel = act.text,
    ) {
        StatusDot(tone = tone, breathing = !waiting)
        Spacer(Modifier.width(8.dp))
        Text(
            text = act.text,
            style = MiuixTheme.textStyles.body2.copy(fontWeight = FontWeight.Medium),
            color = MiuixTheme.colorScheme.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        if (elapsed != null) {
            Text(
                text = elapsed,
                style =
                    MiuixTheme.textStyles.footnote1.copy(
                        fontSize = 12.sp,
                        fontFeatureSettings = "tnum",
                    ),
                color = MiuixTheme.colorScheme.primary,
                maxLines = 1,
                modifier = Modifier.padding(start = 8.dp),
            )
        }
        if (onClick != null) {
            Icon(
                imageVector = MiuixSymbolIcons.ChevronForward,
                contentDescription = null,
                tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                modifier = Modifier.padding(start = 4.dp, end = 6.dp).size(16.dp),
            )
        }
    }
}

@Composable
private fun rememberTurnElapsed(act: TurnActivity, waiting: Boolean): String? {
    if (waiting || act.startedAt <= 0L) return null
    val ms = (rememberNow() - act.startedAt).coerceAtLeast(0L)
    return formatElapsed(ms)
}

private fun turnActivityAction(
    act: TurnActivity,
    onLocateWork: ((Int) -> Unit)?,
    onOpenTasks: () -> Unit,
    onOpenSwarm: () -> Unit,
    onOpenAgentTree: () -> Unit,
): (() -> Unit)? =
    when (act.target) {
        "work" ->
            if (act.workRow >= 0 && onLocateWork != null) {
                { onLocateWork(act.workRow) }
            } else {
                null
            }
        "agent_tree" -> onOpenAgentTree
        "swarm" -> onOpenSwarm
        "tasks" -> onOpenTasks
        else -> null
    }
