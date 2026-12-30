package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.DragInteraction
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.chat.scrollToEnd
import com.dzshzx.zeta.ui.components.FirstLineAlignedRow
import com.dzshzx.zeta.ui.components.FirstLineTrailingAlignment
import com.dzshzx.zeta.ui.components.NoticeBlock
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.alertSeverityTone
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Immutable
internal data class BoardAlertItem(
    val text: String,
    val severity: String,
    val targetId: String,
)

@Composable
internal fun BoardAlertsList(
    items: List<BoardAlertItem>,
    onOpenTarget: (String) -> Unit,
) {
    Column(
        modifier =
            Modifier.fillMaxWidth()
                .padding(horizontal = ZetaSpacing.Md)
                .padding(bottom = ZetaSpacing.SmPlus),
        verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
    ) {
        items.forEach { item ->
            val targetId = item.targetId
            NoticeBlock(
                text = item.text,
                tone = alertSeverityTone(item.severity) ?: StatusTone.Warning,
                onClick = if (targetId.isNotBlank()) ({ onOpenTarget(targetId) }) else null,
            )
        }
    }
}

internal fun Modifier.boardAccentBar(color: Color): Modifier = drawBehind {
    val strokeW = 3.dp.toPx()
    val halfStroke = strokeW / 2f
    val x = 6.dp.toPx() + halfStroke
    val top = 12.dp.toPx() + halfStroke
    val bottom = (size.height - 12.dp.toPx() - halfStroke).coerceAtLeast(top)
    drawLine(
        color = color,
        start = Offset(x, top),
        end = Offset(x, bottom),
        strokeWidth = strokeW,
        cap = StrokeCap.Round,
    )
}

@Composable
internal fun BoardFollowEffects(
    active: Boolean,
    listState: LazyListState,
    lastKey: Any?,
    itemCount: Int,
    followingLatest: Boolean,
    onCancelFollow: () -> Unit,
) {
    val currentCancelFollow by rememberUpdatedState(onCancelFollow)
    LaunchedEffect(listState) {
        listState.interactionSource.interactions.collect { interaction ->
            if (interaction is DragInteraction.Start) currentCancelFollow()
        }
    }
    LaunchedEffect(active, followingLatest, lastKey, itemCount) {
        if (active && followingLatest && itemCount > 0 && !listState.isScrollInProgress) {
            listState.scrollToEnd()
        }
    }
}

/** 看板消息的收发人和标题共用此字号，与正文保持相同行宽。 */
@Composable
internal fun boardItemTitleStyle(): TextStyle =
    ZetaType.BodyMedium.copy(fontWeight = ZetaFontWeight.ItemTitle)

/** 看板先给时间、类型和频道留出位置，收发人过长时在行尾省略。 */
@Composable
internal fun BoardMessageHeader(
    sender: String,
    recipients: String,
    time: String,
    timeWidth: Dp,
    leading: (@Composable () -> Unit)? = null,
    trailing: (@Composable () -> Unit)? = null,
) {
    val colors = MiuixTheme.colorScheme
    val secondary = colors.onSurfaceVariantSummary
    val recipientSize = ZetaType.Label.fontSize
    val route =
        remember(sender, recipients, secondary, recipientSize) {
            buildAnnotatedString {
                append(sender)
                if (recipients.isNotEmpty()) {
                    withStyle(
                        SpanStyle(
                            color = secondary,
                            fontSize = recipientSize,
                            fontWeight = ZetaFontWeight.Body,
                        ),
                    ) {
                        append(" → $recipients")
                    }
                }
            }
        }
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Row(
            Modifier.weight(1f),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.XsPlus),
        ) {
            leading?.invoke()
            Text(
                text = route,
                style = boardItemTitleStyle(),
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
            trailing?.invoke()
        }
        if (time.isNotBlank()) {
            Spacer(Modifier.width(ZetaSpacing.Sm))
            Text(
                text = time,
                style = ZetaType.Caption,
                color = colors.onSurfaceVariantActions,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.widthIn(max = timeWidth),
            )
        }
    }
}

/** 只有能打开详情的成员才提供按钮语义。带状态的行保留箭头位，保持各行状态对齐。传 [firstLineStyle] 时行首与正文首行光学对齐。 */
@Composable
internal fun BoardMemberRow(
    onOpen: (() -> Unit)?,
    leading: @Composable RowScope.() -> Unit,
    status: (@Composable () -> Unit)? = null,
    firstLineStyle: TextStyle? = null,
    supporting: (@Composable () -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val interaction =
        if (onOpen != null) Modifier.clickable(role = Role.Button, onClick = onOpen)
        else Modifier.semantics(mergeDescendants = true) {}
    if (firstLineStyle != null) {
        FirstLineAlignedRow(
            firstLineStyle = firstLineStyle,
            leading = { Row(verticalAlignment = Alignment.CenterVertically, content = leading) },
            trailing =
                if (status != null || onOpen != null) {
                    {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            if (status != null) status()
                            if (onOpen != null) RowArrow()
                            else if (status != null) Spacer(Modifier.width(ZetaIconSize.Lg))
                        }
                    }
                } else null,
            supporting = supporting,
            leadingGap = ZetaSpacing.Md,
            trailingGap = if (status != null) ZetaSpacing.Sm else 0.dp,
            trailingAlignment = FirstLineTrailingAlignment.CenterVertically,
            modifier = Modifier.fillMaxWidth().then(interaction).padding(CardRowPadding),
        ) {
            content()
        }
        return
    }
    Row(
        Modifier.fillMaxWidth().then(interaction).padding(CardRowPadding),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        leading()
        Spacer(Modifier.width(ZetaSpacing.Md))
        Column(Modifier.weight(1f)) {
            content()
            supporting?.invoke()
        }
        if (status != null) {
            Spacer(Modifier.width(ZetaSpacing.Sm))
            status()
        }
        if (onOpen != null) RowArrow() else if (status != null) Spacer(Modifier.width(18.dp))
    }
}
