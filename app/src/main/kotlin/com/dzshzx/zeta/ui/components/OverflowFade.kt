package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.gestures.BringIntoViewSpec
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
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
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerInputChange
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Dp
import kotlin.math.abs
import kotlin.math.min

internal const val MaxOffscreenTilePx = 4096f
internal val OverflowFadeMaxLength: Dp = ZetaSpacing.Lg
internal val PanelBringIntoViewBottomClearance: Dp = ZetaControlSize.Tall

private val LayerPaint = Paint()

/**
 * 为带边缘渐隐和输入框外框留白的纵向滚动容器计算 `BringIntoView` 滚距：
 * - 请求矩形（例如 `BasicTextField` 内部光标行）贴近视口上下沿时，额外预留 [topClearancePx] 与 [bottomClearancePx]，
 *   确保外层输入框圆角描边、底部内边距与容器留白完整露出并避开 `overflowFade` 渐隐带；
 * - 视口较矮放不下全部留白时按剩余空间等比收窄，目标高于视口时按最小滚距对齐，绝不把目标推出视口。
 */
internal fun calculatePaddedBringIntoViewScroll(
    offset: Float,
    size: Float,
    containerSize: Float,
    topClearancePx: Float,
    bottomClearancePx: Float,
): Float {
    if (containerSize <= 0f) return 0f
    val safeSize = size.coerceAtLeast(0f)
    val extraRoom = (containerSize - safeSize).coerceAtLeast(0f)
    val desiredTop = topClearancePx.coerceAtLeast(0f)
    val desiredBottom = bottomClearancePx.coerceAtLeast(0f)
    val totalDesired = desiredTop + desiredBottom
    val (topPad, bottomPad) =
        if (totalDesired <= extraRoom || totalDesired <= 0f) {
            desiredTop to desiredBottom
        } else {
            val scale = extraRoom / totalDesired
            (desiredTop * scale) to (desiredBottom * scale)
        }
    val visibleStart = topPad
    val visibleEnd = containerSize - bottomPad
    val leading = offset - visibleStart
    val trailing = offset + safeSize - visibleEnd
    return when {
        leading >= 0f && trailing <= 0f -> 0f
        leading < 0f && trailing > 0f -> 0f
        abs(leading) < abs(trailing) -> leading
        else -> trailing
    }
}

/**
 * 按外层纵向滚动视口尺寸 [viewportSizePx] 限定带净空 `BringIntoView` 的生效范围：
 * 仅当请求所属容器尺寸与绑定滚动视口一致时才施加边缘净空，避免子树内嵌套横向滚动条或内部多行输入框误用外层净空。
 */
internal fun calculateScopedPaddedBringIntoViewScroll(
    fallback: BringIntoViewSpec,
    viewportSizePx: Int,
    offset: Float,
    size: Float,
    containerSize: Float,
    topClearancePx: Float,
    bottomClearancePx: Float,
): Float {
    if (viewportSizePx <= 1 || abs(containerSize - viewportSizePx.toFloat()) > 2f) {
        return fallback.calculateScrollDistance(offset, size, containerSize)
    }
    return calculatePaddedBringIntoViewScroll(
        offset = offset,
        size = size,
        containerSize = containerSize,
        topClearancePx = topClearancePx,
        bottomClearancePx = bottomClearancePx,
    )
}

/**
 * 为可滚动弹层与对话框的外层纵向 [scrollState] 提供带上下边缘净空的 [LocalBringIntoViewSpec]，防止焦点输入框底边被裁切或压进渐隐带；
 * 非目标视口尺寸的请求回退至父级 spec，调用方同时应在滚动容器子节点处恢复父级 spec 以彻底隔绝嵌套滚动容器。
 */
@Composable
internal fun ProvideScrollEdgeBringIntoView(
    scrollState: ScrollState,
    topClearance: Dp = OverflowFadeMaxLength,
    bottomClearance: Dp = PanelBringIntoViewBottomClearance,
    content: @Composable () -> Unit,
) {
    val density = LocalDensity.current
    val parentSpec = LocalBringIntoViewSpec.current
    val topPx = with(density) { topClearance.toPx() }
    val bottomPx = with(density) { bottomClearance.toPx() }
    val spec =
        remember(scrollState, parentSpec, topPx, bottomPx) {
            object : BringIntoViewSpec {
                override fun calculateScrollDistance(
                    offset: Float,
                    size: Float,
                    containerSize: Float,
                ): Float =
                    calculateScopedPaddedBringIntoViewScroll(
                        fallback = parentSpec,
                        viewportSizePx = scrollState.viewportSize,
                        offset = offset,
                        size = size,
                        containerSize = containerSize,
                        topClearancePx = topPx,
                        bottomClearancePx = bottomPx,
                    )
            }
        }
    CompositionLocalProvider(LocalBringIntoViewSpec provides spec, content = content)
}

internal enum class HorizontalDragDecision {
    Undecided,
    LockHorizontal,
    YieldVertical,
}

/** 根据累计位移与 [touchSlop] 判定本次拖曳应锁定水平消费还是让出给纵向滚动。 */
internal fun classifyHorizontalDrag(
    totalX: Float,
    totalY: Float,
    touchSlop: Float,
): HorizontalDragDecision {
    val absX = abs(totalX)
    val absY = abs(totalY)
    if (absY > touchSlop && absY > absX) return HorizontalDragDecision.YieldVertical
    if (absX >= touchSlop && absX >= absY) return HorizontalDragDecision.LockHorizontal
    return HorizontalDragDecision.Undecided
}

/**
 * 水平消费锁：挂在 `horizontalScroll` 外侧，在 Main 阶段晚于内层水平滚动、早于外层抽屉（`anchoredDraggable`）运行。
 * - 内容实际溢出时内层 `horizontalScroll` 先消费滚动，到达边缘未消费的水平余量由本锁兜底消费；
 * - 内容未溢出（如短表格、短代码块）时消费水平拖曳，防止在代码/表格上横滑误拉出侧栏抽屉（P1-07）；
 * - 纵向滑动、点击与长按选字均不拦截，正常透传。
 */
@Composable
internal fun Modifier.lockHorizontalDrag(
    key1: Any? = Unit,
    key2: Any? = Unit,
    shouldLock: (PointerInputChange) -> Boolean = { true },
): Modifier {
    val currentShouldLock by rememberUpdatedState(shouldLock)
    return pointerInput(key1, key2) {
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Main)
            if (!currentShouldLock(down)) return@awaitEachGesture
            val slop = viewConfiguration.touchSlop
            val longPressTimeout = viewConfiguration.longPressTimeoutMillis
            var totalX = 0f
            var totalY = 0f
            var lockedHorizontal = false
            while (true) {
                val event = awaitPointerEvent(PointerEventPass.Main)
                val change = event.changes.firstOrNull { it.id == down.id } ?: break
                if (!change.pressed) {
                    if (lockedHorizontal) change.consume()
                    break
                }
                if (lockedHorizontal) {
                    change.consume()
                    continue
                }
                if (change.uptimeMillis - down.uptimeMillis >= longPressTimeout) {
                    break
                }
                val delta = change.position - change.previousPosition
                totalX += delta.x
                totalY += delta.y
                when (classifyHorizontalDrag(totalX, totalY, slop)) {
                    HorizontalDragDecision.YieldVertical -> break
                    HorizontalDragDecision.LockHorizontal -> {
                        lockedHorizontal = true
                        change.consume()
                    }
                    HorizontalDragDecision.Undecided -> Unit
                }
            }
        }
    }
}

/**
 * 内容横向超出时启用水平滚动并在视口边界直接裁切（不画左右边缘渐隐）；无论是否实际溢出，外层均附加水平消费锁，
 * 防止短表格/短代码块或滚至边界时透传给外层侧栏抽屉，同时纵向滚动与点击/长按正常透传。
 */
@Composable
fun Modifier.horizontalScrollOnOverflow(scrollState: ScrollState): Modifier {
    val canScroll by
        remember(scrollState) { derivedStateOf { scrollState.maxValue in 1 until Int.MAX_VALUE } }
    return this.lockHorizontalDrag().horizontalScroll(scrollState, enabled = canScroll)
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

/** [LazyListState] 版本的纵向边缘渐隐：滚动位置与溢出状态只在绘制阶段读取，拖动中不触发重组。 */
fun Modifier.overflowFade(
    listState: LazyListState,
    fadeColor: Color = Color.Unspecified,
): Modifier =
    this.drawWithCache {
        val clip = android.graphics.Rect()
        val solidBrushes =
            if (shouldUseSolidFadeOverlay(fadeColor)) VerticalEdgeBrushCache(invert = false)
            else null
        val maskBrushes = if (solidBrushes == null) VerticalEdgeBrushCache(invert = true) else null
        onDrawWithContent {
            drawOverflowFade(listState, fadeColor, clip, solidBrushes, maskBrushes)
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
    val maxFade = min(OverflowFadeMaxLength.toPx(), extent * 0.12f)
    val startFade = min(scrollState.value.toFloat(), maxFade)
    val endFade = min((maxScroll - scrollState.value).toFloat(), maxFade)
    drawVerticalEdgeFade(startFade, endFade, fadeColor, clip, solidBrushes, maskBrushes)
}

private fun ContentDrawScope.drawOverflowFade(
    listState: LazyListState,
    fadeColor: Color,
    clip: android.graphics.Rect,
    solidBrushes: VerticalEdgeBrushCache?,
    maskBrushes: VerticalEdgeBrushCache?,
) {
    val info = listState.layoutInfo
    val extent = size.height
    if (info.totalItemsCount <= 0 || extent <= 0f) {
        drawContent()
        return
    }
    val maxFade = min(OverflowFadeMaxLength.toPx(), extent * 0.12f)
    val backwardFade =
        when {
            !listState.canScrollBackward -> 0f
            listState.firstVisibleItemIndex > 0 -> maxFade
            else -> min(listState.firstVisibleItemScrollOffset.toFloat(), maxFade)
        }
    val last = info.visibleItemsInfo.lastOrNull()
    val forwardFade =
        when {
            !listState.canScrollForward || last == null -> 0f
            last.index < info.totalItemsCount - 1 -> maxFade
            else -> {
                val overflow =
                    (last.offset + last.size + info.afterContentPadding) - info.viewportEndOffset
                min(overflow.coerceAtLeast(0).toFloat(), maxFade)
            }
        }
    val startFade = if (info.reverseLayout) forwardFade else backwardFade
    val endFade = if (info.reverseLayout) backwardFade else forwardFade
    drawVerticalEdgeFade(startFade, endFade, fadeColor, clip, solidBrushes, maskBrushes)
}

private fun ContentDrawScope.drawVerticalEdgeFade(
    startFade: Float,
    endFade: Float,
    fadeColor: Color,
    clip: android.graphics.Rect,
    solidBrushes: VerticalEdgeBrushCache?,
    maskBrushes: VerticalEdgeBrushCache?,
) {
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

private fun ContentDrawScope.visibleDrawRect(clip: android.graphics.Rect): Rect {
    if (!drawContext.canvas.nativeCanvas.getClipBounds(clip)) return Rect.Zero
    val full = Rect(0f, 0f, size.width, size.height)
    val clipped =
        Rect(clip.left.toFloat(), clip.top.toFloat(), clip.right.toFloat(), clip.bottom.toFloat())
    return clipped.intersect(full)
}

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
