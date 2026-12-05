package com.dzshzx.zeta.ui.layout

import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.coerceAtLeast
import androidx.compose.ui.unit.dp

/** 系统原始密度，不随「界面缩放」变；由 ZetaTheme 提供，没提供时按当前 LocalDensity 算。 */
val LocalPlatformDensity: ProvidableCompositionLocal<Density?> = staticCompositionLocalOf { null }

/** 窗口宽度（按系统密度换算）达到这么宽就按宽屏排版。 */
private val WideScreenMinWidth = 600.dp

/** 宽屏上页面内容的最大宽度，居中摆放。 */
private val WideContentMaxWidth = 800.dp

/** 宽度 [widthPx] 像素的窗口按密度 [density] 换算后够不够宽屏。 */
fun isWideScreen(widthPx: Int, density: Density): Boolean =
    with(density) { widthPx.toDp() } >= WideScreenMinWidth

/** 当前窗口是不是宽屏。用系统密度换算窗口宽度：界面缩放改了 LocalDensity 后，同一个窗口的判断不跟着翻转（不然调大缩放会让平板突然变成手机排版）。 窗口尺寸变了会重新算。 */
@Composable
fun rememberIsWideScreen(): Boolean {
    val density = LocalPlatformDensity.current ?: LocalDensity.current
    return isWideScreen(LocalWindowInfo.current.containerSize.width, density)
}

/** 宽屏上把内容限制在 800dp 宽的居中一栏时，左右各要留多宽。窄屏或可用宽度不到 800dp 时为 0。 */
internal fun wideSidePadding(wide: Boolean, available: Dp): Dp =
    if (wide) ((available - WideContentMaxWidth) / 2).coerceAtLeast(0.dp) else 0.dp

/**
 * 计算宽屏时左右该留的空白 `sidePadding` 并交给 [content]。列表本身仍是全宽，调用方把它加到列表内容的左右内边距上：
 * 两侧空白处也能拖动列表，没有滚不动的死区。[fillMaxHeight] 为 false 时仅撑满宽度，用于底栏等按自身高度排布的槽位。
 */
@Composable
fun WidePageContent(
    modifier: Modifier = Modifier,
    fillMaxHeight: Boolean = true,
    content: @Composable (sidePadding: Dp) -> Unit,
) {
    val wide = rememberIsWideScreen()
    val sized = if (fillMaxHeight) modifier.fillMaxSize() else modifier.fillMaxWidth()
    BoxWithConstraints(sized) { content(wideSidePadding(wide, maxWidth)) }
}
