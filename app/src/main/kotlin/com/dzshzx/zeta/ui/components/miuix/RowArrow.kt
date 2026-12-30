package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.wrapContentSize
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.ZetaSpacing
import top.yukonga.miuix.kmp.icon.MiuixIcons
import top.yukonga.miuix.kmp.icon.symbol.Next
import top.yukonga.miuix.kmp.symbol.SymbolWeights
import top.yukonga.miuix.kmp.symbol.rememberSymbolPainter
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 行尾「点进去」的箭头，和 Miuix `ArrowPreference` 行尾的同一个（同样的符号、字重、尺寸和颜色）。`ArrowPreference` 的标题和说明只收一段文字，内容要自己排
 * （名字后跟小字、两种颜色的几行）又要点进去的行用 `BasicComponent` 的内容插槽，把它放在 `endActions` 的最后。箭头前面和 `ArrowPreference` 一样空
 * 8dp。
 */
@Composable
fun RowScope.RowArrow(leadingGap: Boolean = true) {
    val flip =
        if (LocalLayoutDirection.current == LayoutDirection.Rtl) {
            Modifier.graphicsLayer { scaleX = -1f }
        } else {
            Modifier
        }
    if (leadingGap) Spacer(Modifier.width(ZetaSpacing.Sm))
    Image(
        painter = rememberSymbolPainter(MiuixIcons.Symbol.Next, SymbolWeights.Light),
        contentDescription = null,
        modifier =
            Modifier.size(width = 10.dp, height = 16.dp)
                .align(Alignment.CenterVertically)
                .wrapContentSize(unbounded = true)
                .size(width = 12.dp, height = 32.dp)
                .then(flip),
        colorFilter = ColorFilter.tint(MiuixTheme.colorScheme.onSurfaceVariantActions),
    )
}
