package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.horizontalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.drawscope.ContentDrawScope
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.dp
import kotlin.math.min

/** 内容横向超出时才启用水平滚动并在溢出侧渐隐，未超出时不拦截父级横滑手势。 */
@Composable
fun Modifier.horizontalScrollOnOverflow(scrollState: ScrollState): Modifier {
    val canScroll by
        remember(scrollState) { derivedStateOf { scrollState.maxValue in 1 until Int.MAX_VALUE } }
    return overflowFade(scrollState, Orientation.Horizontal)
        .horizontalScroll(scrollState, enabled = canScroll)
}

/**
 * 能滚动的内容在还有东西没露出来的那一头渐隐，提示可以往那边滚，也不让文字被边缘齐刷刷切掉一半。加在 `horizontalScroll`、`verticalScroll`
 * 的前面（画在视口上）。内容没超出时什么都不加，也不开离屏图层；滚动位置只在绘制时读，拖动中不重组。渐隐的长度最多 16dp，也不超过视口的 12%， 离那一头不到这么远时按实际距离缩短。
 */
fun Modifier.overflowFade(scrollState: ScrollState, orientation: Orientation): Modifier =
    this.graphicsLayer {
            compositingStrategy =
                if (scrollState.maxValue > 0) CompositingStrategy.Offscreen
                else CompositingStrategy.Auto
        }
        .drawWithContent {
            drawContent()
            val maxScroll = scrollState.maxValue
            val extent = if (orientation == Orientation.Horizontal) size.width else size.height
            if (maxScroll <= 0 || extent <= 0f) return@drawWithContent
            val maxFade = min(16.dp.toPx(), extent * 0.12f)
            fadeEdge(orientation, min(scrollState.value.toFloat(), maxFade), atStart = true)
            fadeEdge(
                orientation,
                min((maxScroll - scrollState.value).toFloat(), maxFade),
                atStart = false,
            )
        }

/** 把视口的一头（[atStart] 是左或上）[length] 像素擦成渐隐。 */
private fun ContentDrawScope.fadeEdge(orientation: Orientation, length: Float, atStart: Boolean) {
    if (length <= 0.5f) return
    val horizontal = orientation == Orientation.Horizontal
    val extent = if (horizontal) size.width else size.height
    val from = if (atStart) 0f else extent - length
    val stops =
        if (atStart) listOf(Color.Transparent, Color.Black)
        else listOf(Color.Black, Color.Transparent)
    drawRect(
        brush =
            if (horizontal) Brush.horizontalGradient(stops, startX = from, endX = from + length)
            else Brush.verticalGradient(stops, startY = from, endY = from + length),
        topLeft = if (horizontal) Offset(from, 0f) else Offset(0f, from),
        size = if (horizontal) Size(length, size.height) else Size(size.width, length),
        blendMode = BlendMode.DstIn,
    )
}
