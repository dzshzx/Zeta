package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.conv.SwarmCrewMember
import com.dzshzx.zeta.core.conv.SwarmKind
import com.dzshzx.zeta.core.conv.WorkflowMark
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.Colors
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val Colors.crewInk: Color
    get() = onBackground.copy(alpha = 0.78f).compositeOver(surface)

@Composable
internal fun WorkflowMarkIcon(mark: WorkflowMark, modifier: Modifier = Modifier) {
    val size = StatusMarkSize.Regular
    when (mark) {
        WorkflowMark.Done ->
            StatusMark(
                StatusMarkKind.Done,
                size,
                modifier = modifier,
                tint = MiuixTheme.colorScheme.crewInk,
            )
        WorkflowMark.Running -> StatusMark(StatusMarkKind.Running, size, modifier = modifier)
        WorkflowMark.Failed -> StatusMark(StatusMarkKind.Failed, size, modifier = modifier)
        WorkflowMark.Stopped -> StatusMark(StatusMarkKind.Stopped, size, modifier = modifier)
        WorkflowMark.Pending -> StatusMark(StatusMarkKind.Idle, size, modifier = modifier)
    }
}

internal val WorkflowMark.textTone: StatusTone
    get() =
        when (this) {
            WorkflowMark.Running -> StatusTone.Running
            WorkflowMark.Failed -> StatusTone.Error
            else -> StatusTone.Neutral
        }

@Composable
internal fun WorkflowBar(
    ended: Int,
    failed: Int,
    total: Int,
    modifier: Modifier = Modifier,
    thickness: Dp = 4.dp,
) {
    val colors = MiuixTheme.colorScheme
    val track = colors.onBackground.copy(alpha = if (colors.isDark) 0.2f else 0.11f)
    val done = colors.crewInk
    val bad = statusColor(StatusTone.Error)
    val max = total.coerceAtLeast(1)
    val clampedEnded = ended.coerceIn(0, max)
    Canvas(
        modifier.height(thickness).clip(CircleShape).semantics {
            progressBarRangeInfo =
                ProgressBarRangeInfo(
                    current = clampedEnded.toFloat(),
                    range = 0f..max.toFloat(),
                    steps = max,
                )
        },
    ) {
        drawRect(track)
        if (total <= 0) return@Canvas
        val unit = size.width / total
        val good = (ended - failed).coerceIn(0, total) * unit
        drawRect(done, size = Size(good, size.height))
        drawRect(
            bad,
            topLeft = Offset(good, 0f),
            size = Size(failed.coerceIn(0, total) * unit, size.height),
        )
    }
}

internal fun swarmKindIcon(kind: SwarmKind): ImageVector =
    when (kind) {
        SwarmKind.Coordinator -> ZetaIcons.SwarmCoordinator
        SwarmKind.Monitor -> ZetaIcons.Pulse
        SwarmKind.Build -> ZetaIcons.SwarmBuild
        SwarmKind.Research -> ZetaIcons.SwarmResearch
        SwarmKind.Review -> ZetaIcons.SwarmReview
        SwarmKind.Ops -> ZetaIcons.SwarmOps
        SwarmKind.Member -> ZetaIcons.SwarmMember
    }

@Composable
internal fun SwarmAvatar(
    member: SwarmCrewMember,
    diameter: Dp = 34.dp,
) {
    val colors = MiuixTheme.colorScheme
    val dot = diameter * 0.27f
    Box(Modifier.size(diameter)) {
        Box(
            modifier =
                Modifier.matchParentSize()
                    .background(avatarFill(member.kind), CircleShape)
                    .then(
                        if (member.kind == SwarmKind.Review) {
                            Modifier.border(ZetaStroke.Emphasis.dp, colors.crewInk, CircleShape)
                        } else {
                            Modifier
                        },
                    ),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = swarmKindIcon(member.kind),
                contentDescription = null,
                modifier = Modifier.size(diameter * 0.52f),
                tint =
                    when (member.kind) {
                        SwarmKind.Coordinator -> colors.surface
                        SwarmKind.Monitor -> colors.onSurfaceVariantSummary
                        else -> colors.crewInk
                    },
            )
        }
        Box(
            modifier =
                Modifier.align(Alignment.BottomEnd)
                    .offset(x = 2.dp, y = 2.dp)
                    .size(dot + 4.dp)
                    .background(cardSurfaceColor(), CircleShape),
            contentAlignment = Alignment.Center,
        ) {
            Box(Modifier.size(dot).background(statusColor(avatarDotTone(member)), CircleShape))
        }
    }
}

private fun avatarDotTone(member: SwarmCrewMember): StatusTone =
    when {
        member.alertSeverity.isNotEmpty() ->
            alertSeverityTone(member.alertSeverity) ?: StatusTone.Warning
        member.working -> StatusTone.Running
        else -> StatusTone.Neutral
    }

@Composable
@ReadOnlyComposable
private fun avatarFill(kind: SwarmKind): Color {
    val colors = MiuixTheme.colorScheme
    return when (kind) {
        SwarmKind.Coordinator -> colors.onBackground
        SwarmKind.Review -> Color.Transparent
        SwarmKind.Monitor -> colors.onBackground.copy(alpha = if (colors.isDark) 0.09f else 0.04f)
        else -> colors.onBackground.copy(alpha = if (colors.isDark) 0.18f else 0.08f)
    }
}

/** 将中枢归并好的告警严重度（`"error"` / `"warning"` / `"stuck"` / `""`）映射到界面语义色。 */
internal fun alertSeverityTone(severity: String): StatusTone? =
    when (severity) {
        "error" -> StatusTone.Error
        "warning",
        "stuck" -> StatusTone.Warning
        else -> null
    }

@Composable
internal fun SwarmMemberName(member: SwarmCrewMember) {
    val colors = MiuixTheme.colorScheme
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
            text = member.name,
            style = MiuixTheme.textStyles.body1,
            color = colors.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.widthIn(max = 200.dp),
        )
        if (member.identity.isNotEmpty()) {
            Spacer(Modifier.width(ZetaSpacing.Sm))
            SmallNote(
                member.identity,
                maxLines = 1,
                modifier = Modifier.weight(1f, fill = false),
            )
        }
    }
}

@Composable
internal fun SwarmMemberNow(member: SwarmCrewMember) {
    val alert = member.alert.ifEmpty { null }
    val text = alert ?: member.activity.takeIf { member.working && it.isNotEmpty() } ?: return
    val tone =
        if (alert != null) alertSeverityTone(member.alertSeverity) ?: StatusTone.Warning
        else StatusTone.Running
    Text(
        text = text,
        style = MiuixTheme.textStyles.footnote1,
        color = statusTextColor(tone),
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
    )
}
