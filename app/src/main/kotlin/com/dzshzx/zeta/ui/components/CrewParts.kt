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
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.conv.SwarmCrewMember
import com.dzshzx.zeta.core.conv.SwarmKind
import com.dzshzx.zeta.core.conv.WorkflowMark
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.Colors
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 工作流和协同队伍共用的小部件：输入框上方的进度条、工作流页、工作板都画它们。

/** 去色的实心部分（完成的记号、进度条走过的一段）：比正文浅一点的黑，深色下是白。 */
private val Colors.crewInk: Color
    get() = onBackground.copy(alpha = 0.78f).compositeOver(surface)

/** 工作流的状态图标：完成是去色的实心圆，进行中和失败用各自的颜色。 */
@Composable
internal fun WorkflowMarkIcon(mark: WorkflowMark) {
    val size = StatusMarkSize.Regular
    when (mark) {
        WorkflowMark.Done ->
            StatusMark(StatusMarkKind.Done, size, tint = MiuixTheme.colorScheme.crewInk)
        WorkflowMark.Running -> StatusMark(StatusMarkKind.Running, size)
        WorkflowMark.Failed -> StatusMark(StatusMarkKind.Failed, size)
        WorkflowMark.Stopped -> StatusMark(StatusMarkKind.Stopped, size)
        WorkflowMark.Pending -> StatusMark(StatusMarkKind.Idle, size)
    }
}

/** 行尾状态词的颜色语义：进行中、失败上色，其余用说明灰。 */
internal val WorkflowMark.textTone: StatusTone
    get() =
        when (this) {
            WorkflowMark.Running -> StatusTone.Running
            WorkflowMark.Failed -> StatusTone.Error
            else -> StatusTone.Neutral
        }

/** 进度条：走过的一段是深灰，其中失败的接在后面用红色。 */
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
    Canvas(modifier.height(thickness).clip(CircleShape)) {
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

/** 身份归类对应的图标。 */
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

/** 协同成员的头像：圆里是身份图标，右下角的点是工作中（蓝）还是等待（灰），出错时是告警色。协调者是黑底白图标，审查是空心描边，巡检最浅， 其余是浅灰底。 */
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
                            Modifier.border(1.5.dp, colors.crewInk, CircleShape)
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

/** 将中枢归并好的告警严重度（`"error"` / `"warning"` / `""`）映射到界面语义色。 */
internal fun alertSeverityTone(severity: String): StatusTone? =
    when (severity) {
        "error" -> StatusTone.Error
        "warning" -> StatusTone.Warning
        else -> null
    }

/** 名字和后面的身份排一行，放不下时先省略身份。 */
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
            Spacer(Modifier.width(8.dp))
            Text(
                text = member.identity,
                style = MiuixTheme.textStyles.footnote1,
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
        }
    }
}

/** 成员此刻的一行：出错写错误，工作中写在做什么；都没有时不占行。 */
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
