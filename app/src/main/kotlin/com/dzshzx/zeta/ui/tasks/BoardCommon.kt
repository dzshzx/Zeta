package com.dzshzx.zeta.ui.tasks

import androidx.compose.foundation.interaction.DragInteraction
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.chat.scrollToEnd
import com.dzshzx.zeta.ui.components.NoticeBlock
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.alertSeverityTone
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
        modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp).padding(bottom = 10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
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
    MiuixTheme.textStyles.body2.copy(fontSize = 14.sp, fontWeight = ZetaFontWeight.ItemTitle)
