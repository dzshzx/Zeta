package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.horizontalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Paint
import androidx.compose.ui.graphics.drawscope.ContentDrawScope
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.graphics.isSpecified
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.unit.dp
import kotlin.math.min

/** 单次离屏合成的最大边长（像素），远低于 GPU 16,384 px 纹理上限，避免超长内容分配离屏层失败退回主画布后被 DstIn 乘黑。 */
internal const val MaxOffscreenTilePx = 4096f

private val LayerPaint = Paint()

/** 内容横向超出时启用水平滚动并在视口边界直接裁切（不画左右边缘渐隐），未超出时不拦截父级横滑手势。 */
@Composable
fun Modifier.horizontalScrollOnOverflow(scrollState: ScrollState): Modifier {
    val canScroll by
        remember(scrollState) { derivedStateOf { scrollState.maxValue in 1 until Int.MAX_VALUE } }
    return horizontalScroll(scrollState, enabled = canScroll)
}

/**
 * 有边界的纵向滚动内容在还有东西没露出来的那一头渐隐，提示可以往那边滚。加在 `verticalScroll`
 * 的前面（画在视口上）。内容没超出时什么都不加，也不开离屏图层；滚动位置只在绘制时读，拖动中不重组。渐隐的长度最多 16dp，也不超过视口的 12%， 离那一头不到这么远时按实际距离缩短。
 *
 * - 传入确定实底色 [fadeColor] 时直接主画布单次绘制并叠画 [fadeColor] 边缘渐变，零离屏合成开销；
 * - 未指定 [fadeColor]（半透明玻璃面板或多色行底容器）时，按 [MaxOffscreenTilePx] 分片做离屏擦淡合成。
 */
fun Modifier.overflowFade(
    scrollState: ScrollState,
    fadeColor: Color = Color.Unspecified,
): Modifier =
    this.drawWithCache {
        val clip = android.graphics.Rect()
        val solidBrushes =
            if (shouldUseSolidFadeOverlay(fadeColor)) VerticalEdgeBrushCache(invert = false)
            else null
        val maskBrushes = if (solidBrushes == null) VerticalEdgeBrushCache(invert = true) else null
        onDrawWithContent {
            drawOverflowFade(scrollState, fadeColor, clip, solidBrushes, maskBrushes)
        }
    }

private fun ContentDrawScope.drawOverflowFade(
    scrollState: ScrollState,
    fadeColor: Color,
    clip: android.graphics.Rect,
    solidBrushes: VerticalEdgeBrushCache?,
    maskBrushes: VerticalEdgeBrushCache?,
) {
    val maxScroll = scrollState.maxValue
    val extent = size.height
    if (maxScroll !in 1 until Int.MAX_VALUE || extent <= 0f) {
        drawContent()
        return
    }
    val maxFade = min(16.dp.toPx(), extent * 0.12f)
    val startFade = min(scrollState.value.toFloat(), maxFade)
    val endFade = min((maxScroll - scrollState.value).toFloat(), maxFade)
    if (startFade <= 0.5f && endFade <= 0.5f) {
        drawContent()
        return
    }
    if (solidBrushes != null) {
        drawContent()
        drawSolidVerticalEdge(solidBrushes, fadeColor, startFade, atStart = true)
        drawSolidVerticalEdge(solidBrushes, fadeColor, endFade, atStart = false)
        return
    }
    val visible = visibleDrawRect(clip)
    if (visible.width <= 0f || visible.height <= 0f) return
    val mask = maskBrushes ?: return
    forEachOffscreenTile(visible) { tile -> drawFadedTile(tile, mask, startFade, endFade) }
}

internal fun shouldUseSolidFadeOverlay(fadeColor: Color): Boolean = fadeColor.isSpecified

private fun ContentDrawScope.drawSolidVerticalEdge(
    brushes: VerticalEdgeBrushCache,
    fadeColor: Color,
    length: Float,
    atStart: Boolean,
) {
    if (length <= 0.5f) return
    val from = if (atStart) 0f else size.height - length
    drawRect(
        brush = brushes.resolve(fadeColor, from, length, atStart),
        topLeft = Offset(0f, from),
        size = Size(size.width, length),
    )
}

/** 当前画布裁剪边界与本节点范围的交集；裁剪区为空时返回 [Rect.Zero] 直接跳过绘制。 */
private fun ContentDrawScope.visibleDrawRect(clip: android.graphics.Rect): Rect {
    if (!drawContext.canvas.nativeCanvas.getClipBounds(clip)) return Rect.Zero
    val full = Rect(0f, 0f, size.width, size.height)
    val clipped =
        Rect(clip.left.toFloat(), clip.top.toFloat(), clip.right.toFloat(), clip.bottom.toFloat())
    return clipped.intersect(full)
}

/** 把 [area] 按 [MaxOffscreenTilePx] 切成不重叠的小块；普通屏幕视口通常只有 1 块。 */
internal inline fun forEachOffscreenTile(area: Rect, block: (Rect) -> Unit) {
    var top = area.top
    while (top < area.bottom) {
        val bottom = min(top + MaxOffscreenTilePx, area.bottom)
        var left = area.left
        while (left < area.right) {
            val right = min(left + MaxOffscreenTilePx, area.right)
            block(Rect(left, top, right, bottom))
            left = right
        }
        top = bottom
    }
}

/** 在单个 [tile] 离屏层里绘制内容，并用 DstIn 把落在该片内的边缘渐隐擦淡；完全不落入渐隐区的中间片直接绘制。 */
private fun ContentDrawScope.drawFadedTile(
    tile: Rect,
    brushes: VerticalEdgeBrushCache,
    startFade: Float,
    endFade: Float,
) {
    val needsFade = tileOverlapsFade(tile.top, tile.bottom, size.height, startFade, endFade)
    clipRect(tile.left, tile.top, tile.right, tile.bottom) {
        if (!needsFade) {
            this@drawFadedTile.drawContent()
            return@clipRect
        }
        drawContext.canvas.saveLayer(tile, LayerPaint)
        try {
            this@drawFadedTile.drawContent()
            this@drawFadedTile.fadeVerticalEdge(brushes, startFade, atStart = true, tile = tile)
            this@drawFadedTile.fadeVerticalEdge(brushes, endFade, atStart = false, tile = tile)
        } finally {
            drawContext.canvas.restore()
        }
    }
}

internal fun tileOverlapsFade(
    tileStart: Float,
    tileEnd: Float,
    extent: Float,
    startFade: Float,
    endFade: Float,
): Boolean {
    val hitsStart = startFade > 0.5f && tileStart < startFade && tileEnd > 0f
    val hitsEnd = endFade > 0.5f && tileEnd > extent - endFade && tileStart < extent
    return hitsStart || hitsEnd
}

/** 把视口的一头（[atStart] 是上边）[length] 像素在 [tile] 范围内擦成渐隐。 */
private fun ContentDrawScope.fadeVerticalEdge(
    brushes: VerticalEdgeBrushCache,
    length: Float,
    atStart: Boolean,
    tile: Rect,
) {
    if (length <= 0.5f) return
    val from = if (atStart) 0f else size.height - length
    val to = from + length
    if (tile.bottom <= from || tile.top >= to) return
    drawRect(
        brush = brushes.resolve(Color.Black, from, length, atStart),
        topLeft = Offset(tile.left, from),
        size = Size(tile.width, length),
        blendMode = BlendMode.DstIn,
    )
}

/** 缓存纵向渐隐所需的两端色彩数组与渐变画刷，避免滚动与局部动画重绘时每帧分配临时列表与着色器。 */
private class VerticalEdgeBrushCache(private val invert: Boolean) {
    private var cachedColor = Color.Unspecified
    private var startColors = emptyList<Color>()
    private var endColors = emptyList<Color>()
    private var topLength = -1f
    private var topBrush: Brush? = null
    private var bottomFrom = -1f
    private var bottomLength = -1f
    private var bottomBrush: Brush? = null

    fun resolve(color: Color, from: Float, length: Float, atStart: Boolean): Brush {
        if (cachedColor != color) {
            cachedColor = color
            val edge = if (invert) Color.Transparent else color
            val inner = if (invert) color else color.copy(alpha = 0f)
            startColors = listOf(edge, inner)
            endColors = listOf(inner, edge)
            topBrush = null
            bottomBrush = null
        }
        if (atStart) {
            if (topBrush == null || topLength != length) {
                topLength = length
                topBrush = Brush.verticalGradient(startColors, startY = from, endY = from + length)
            }
            return topBrush!!
        }
        if (bottomBrush == null || bottomFrom != from || bottomLength != length) {
            bottomFrom = from
            bottomLength = length
            bottomBrush = Brush.verticalGradient(endColors, startY = from, endY = from + length)
        }
        return bottomBrush!!
    }
}
