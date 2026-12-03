package com.dzshzx.zeta.ui.overlay

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.isDark
import top.yukonga.miuix.kmp.theme.MiuixTheme

// 悬浮窗上浮在别的应用上面的面板（状态胶囊、结果卡片）共用的表面：不在 Miuix Scaffold 里，自己画底色、阴影和描边。

/** 浮层面板的底色：留一点点透明。面板里要和底色接上的渐隐也用它。 */
@Composable
internal fun overlayPanelColor(): Color {
    val colors = MiuixTheme.colorScheme
    return colors.surface.copy(alpha = if (colors.isDark) 0.96f else 0.99f)
}

/** 浮层面板的表面：[elevation] 高的阴影，裁成 [shape]，铺上 [overlayPanelColor]，描边用最淡的一档中性色。 */
@Composable
internal fun Modifier.overlayPanel(shape: Shape, elevation: Dp): Modifier {
    val colors = MiuixTheme.colorScheme
    val dark = colors.isDark
    return shadow(
            elevation = elevation,
            shape = shape,
            ambientColor = Color.Black.copy(alpha = if (dark) 0.45f else 0.18f),
            spotColor = Color.Black.copy(alpha = if (dark) 0.55f else 0.22f),
        )
        .clip(shape)
        .background(overlayPanelColor(), shape)
        .border(0.6.dp, colors.disabledOnSecondaryVariant, shape)
}
