package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.runtime.Stable
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp

/**
 * 延迟到测量阶段读取顶/底浮层像素高度的 [PaddingValues]，避免 `onSizeChanged` 或键盘动画引发列表与空状态页逐帧重组。
 *
 * 当 [topPx] / [bottomPx] 为 null 时回退到 [base] 对应方向的留白，再叠加上下额外间距。
 */
@Stable
class DynamicInsetPadding(
    private val density: Density,
    private val base: PaddingValues = PaddingValues(0.dp),
    private val topExtra: Dp = 0.dp,
    private val bottomExtra: Dp = 0.dp,
    private val topPx: (() -> Int)? = null,
    private val bottomPx: (() -> Int)? = null,
) : PaddingValues {
    override fun calculateLeftPadding(layoutDirection: LayoutDirection): Dp =
        base.calculateLeftPadding(layoutDirection)

    override fun calculateTopPadding(): Dp =
        (topPx?.let { with(density) { it().toDp() } } ?: base.calculateTopPadding()) + topExtra

    override fun calculateRightPadding(layoutDirection: LayoutDirection): Dp =
        base.calculateRightPadding(layoutDirection)

    override fun calculateBottomPadding(): Dp =
        (bottomPx?.let { with(density) { it().toDp() } } ?: base.calculateBottomPadding()) +
            bottomExtra
}
