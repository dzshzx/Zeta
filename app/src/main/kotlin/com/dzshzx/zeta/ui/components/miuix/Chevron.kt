package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable
fun Chevron(
    expanded: Boolean,
    modifier: Modifier = Modifier.padding(start = ZetaSpacing.XsPlus),
    size: Dp = 17.dp,
    tint: Color = MiuixTheme.colorScheme.onSurfaceVariantActions,
) {
    RotatingChevron(if (expanded) 0f else -90f, modifier, size, tint)
}

/** 底部展开/收起行用的纵向箭头：收起朝下，展开朝上。 */
@Composable
fun VerticalChevron(
    expanded: Boolean,
    modifier: Modifier = Modifier.padding(start = ZetaSpacing.XsPlus),
) {
    RotatingChevron(if (expanded) 180f else 0f, modifier)
}

@Composable
private fun RotatingChevron(
    targetDegrees: Float,
    modifier: Modifier,
    size: Dp = 17.dp,
    tint: Color = MiuixTheme.colorScheme.onSurfaceVariantActions,
) {
    val rotation = animateFloatAsState(targetDegrees, ZetaMotion.SpatialSnappy, label = "chevron")
    Icon(
        imageVector = ZetaIcons.ChevronDown,
        contentDescription = null,
        modifier =
            modifier.size(size).drawWithContent {
                val deg = rotation.value
                if (deg == 0f) drawContent() else rotate(deg) { this@drawWithContent.drawContent() }
            },
        tint = tint,
    )
}
