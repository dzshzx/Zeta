package com.dzshzx.zeta.ui.components

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.ScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 全应用唯一轻量横向滚动条 Token 真源： 表格、非折行代码块、块级 LaTeX 公式、Diff、文件阅读与 CSV 共用完全一致的颜色、粗细与圆角；严格零左右边缘渐隐。 */
object ZetaScrollbarDefaults {
    val Thickness: Dp = 3.dp
    val CornerRadius: Dp = 1.5.dp
    val HorizontalInset: Dp = 8.dp
    val BottomInset: Dp = 3.dp
    val MinThumbWidth: Dp = 28.dp
    const val RestingAlphaLight: Float = 0.28f
    const val RestingAlphaDark: Float = 0.36f
    const val ActiveAlphaLight: Float = 0.52f
    const val ActiveAlphaDark: Float = 0.62f
    const val TrackAlphaLight: Float = 0.06f
    const val TrackAlphaDark: Float = 0.08f
    const val ActiveHoldMs: Long = 800L
    const val ActiveFadeInMs: Int = 120
    const val ActiveFadeOutMs: Int = 240

    /** 按全应用统一 Token 计算滑块颜色；[activeFraction] 在 0（静止常驻）与 1（拖动高亮）之间线性插值。 */
    fun thumbColor(onBackground: Color, isDark: Boolean, activeFraction: Float = 0f): Color {
        val rest = if (isDark) RestingAlphaDark else RestingAlphaLight
        val active = if (isDark) ActiveAlphaDark else ActiveAlphaLight
        val t = activeFraction.coerceIn(0f, 1f)
        return onBackground.copy(alpha = rest + (active - rest) * t)
    }

    /** 按全应用统一 Token 计算轨道底色。 */
    fun trackColor(onBackground: Color, isDark: Boolean): Color =
        onBackground.copy(alpha = if (isDark) TrackAlphaDark else TrackAlphaLight)
}

@Immutable
internal data class HorizontalThumbMetrics(
    val visible: Boolean,
    val trackLeft: Float,
    val trackWidth: Float,
    val thumbLeft: Float,
    val thumbWidth: Float,
)

/** 计算轻量横向滚动条几何参数： 仅在 [maxScrollValue] 落于 `1 until Int.MAX_VALUE`（实际发生横向溢出）且视口宽度大于左右内边距之和时可见。 */
internal fun computeHorizontalThumbMetrics(
    scrollValue: Int,
    maxScrollValue: Int,
    viewportWidthPx: Float,
    horizontalInsetPx: Float,
    minThumbWidthPx: Float,
): HorizontalThumbMetrics {
    if (maxScrollValue !in 1 until Int.MAX_VALUE || viewportWidthPx <= 0f) {
        return HorizontalThumbMetrics(
            visible = false,
            trackLeft = 0f,
            trackWidth = 0f,
            thumbLeft = 0f,
            thumbWidth = 0f,
        )
    }
    val trackLeft = horizontalInsetPx.coerceAtLeast(0f)
    val trackWidth = (viewportWidthPx - trackLeft * 2f).coerceAtLeast(0f)
    if (trackWidth <= 0f) {
        return HorizontalThumbMetrics(
            visible = false,
            trackLeft = 0f,
            trackWidth = 0f,
            thumbLeft = 0f,
            thumbWidth = 0f,
        )
    }
    val totalContentWidth = viewportWidthPx + maxScrollValue.toFloat()
    val rawThumb = trackWidth * (viewportWidthPx / totalContentWidth)
    val thumbWidth = rawThumb.coerceIn(minOf(minThumbWidthPx, trackWidth), trackWidth)
    val fraction = (scrollValue.toFloat() / maxScrollValue.toFloat()).coerceIn(0f, 1f)
    val thumbLeft = trackLeft + (trackWidth - thumbWidth) * fraction
    return HorizontalThumbMetrics(
        visible = true,
        trackLeft = trackLeft,
        trackWidth = trackWidth,
        thumbLeft = thumbLeft,
        thumbWidth = thumbWidth,
    )
}

/**
 * 全应用唯一轻量横向滚动条修饰符（挂在 `horizontalScrollOnOverflow` / `horizontalScroll` 外侧以固定于视口坐标系）：
 * - 严格无左右边缘渐隐；
 * - 仅在 `scrollState.maxValue in 1 until Int.MAX_VALUE`（实际横向溢出）时绘制；
 * - 全在 `drawWithContent` 阶段读取 `scrollState.value` / `maxValue`，滚动期零重组；
 * - 静止态以柔和低透明度提示可横滚，拖动期提亮并在松手 [ZetaScrollbarDefaults.ActiveHoldMs] 后平滑回落。
 */
@Composable
fun Modifier.zetaHorizontalScrollbar(
    scrollState: ScrollState,
    bottomInset: Dp = ZetaScrollbarDefaults.BottomInset,
    horizontalInset: Dp = ZetaScrollbarDefaults.HorizontalInset,
    startInset: Dp = 0.dp,
): Modifier {
    val colorScheme = MiuixTheme.colorScheme
    val onBackground = colorScheme.onBackground
    val isDark = colorScheme.isDark
    val activeFraction = remember(scrollState) { Animatable(0f) }

    LaunchedEffect(scrollState) {
        snapshotFlow { scrollState.isScrollInProgress }
            .collectLatest { scrolling ->
                val scale = currentMotionScale()
                if (scrolling) {
                    if (scale <= 0f) {
                        activeFraction.snapTo(1f)
                    } else {
                        activeFraction.animateTo(
                            targetValue = 1f,
                            animationSpec = tween(ZetaScrollbarDefaults.ActiveFadeInMs),
                        )
                    }
                } else {
                    if (activeFraction.value <= 0f) return@collectLatest
                    if (scale <= 0f) {
                        activeFraction.snapTo(0f)
                    } else {
                        delay((ZetaScrollbarDefaults.ActiveHoldMs * scale).toLong())
                        activeFraction.animateTo(
                            targetValue = 0f,
                            animationSpec = tween(ZetaScrollbarDefaults.ActiveFadeOutMs),
                        )
                    }
                }
            }
    }

    return this.drawWithContent {
        drawContent()
        val maxScrollValue = scrollState.maxValue
        val startPx = startInset.toPx().coerceAtLeast(0f)
        val viewportWidth = (size.width - startPx).coerceAtLeast(0f)
        if (maxScrollValue !in 1 until Int.MAX_VALUE || viewportWidth <= 0f) return@drawWithContent
        val trackLeft = horizontalInset.toPx().coerceAtLeast(0f)
        val trackWidth = (viewportWidth - trackLeft * 2f).coerceAtLeast(0f)
        if (trackWidth <= 0f) return@drawWithContent
        val totalContentWidth = viewportWidth + maxScrollValue.toFloat()
        val minThumbWidthPx = ZetaScrollbarDefaults.MinThumbWidth.toPx()
        val rawThumb = trackWidth * (viewportWidth / totalContentWidth)
        val thumbWidth = rawThumb.coerceIn(minOf(minThumbWidthPx, trackWidth), trackWidth)
        val fraction = (scrollState.value.toFloat() / maxScrollValue.toFloat()).coerceIn(0f, 1f)
        val thumbLeft = trackLeft + (trackWidth - thumbWidth) * fraction
        val thickness = ZetaScrollbarDefaults.Thickness.toPx()
        val radius = ZetaScrollbarDefaults.CornerRadius.toPx()
        val top = (size.height - bottomInset.toPx() - thickness).coerceAtLeast(0f)
        val corner = CornerRadius(radius, radius)
        drawRoundRect(
            color = ZetaScrollbarDefaults.trackColor(onBackground, isDark),
            topLeft = Offset(startPx + trackLeft, top),
            size = Size(trackWidth, thickness),
            cornerRadius = corner,
        )
        drawRoundRect(
            color = ZetaScrollbarDefaults.thumbColor(onBackground, isDark, activeFraction.value),
            topLeft = Offset(startPx + thumbLeft, top),
            size = Size(thumbWidth, thickness),
            cornerRadius = corner,
        )
    }
}
