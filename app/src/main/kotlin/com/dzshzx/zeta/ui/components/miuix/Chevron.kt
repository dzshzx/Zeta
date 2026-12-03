package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val ChevronRotationSpec = tween<Float>(180)

/** 展开箭头：收着朝右，展开时转到朝下（图标朝下，收着时转 -90 度）。默认是聊天页的大小和颜色，[modifier] 默认在左边留 6dp。 */
@Composable
fun Chevron(
    expanded: Boolean,
    modifier: Modifier = Modifier.padding(start = 6.dp),
    size: Dp = 17.dp,
    tint: Color = MiuixTheme.colorScheme.onBackgroundVariant.copy(alpha = 0.7f),
) {
    val rotation =
        animateFloatAsState(if (expanded) 0f else -90f, ChevronRotationSpec, label = "chevron")
    Icon(
        imageVector = ZetaIcons.ChevronDown,
        contentDescription = if (expanded) Strings.chatCollapse() else Strings.chatExpand(),
        modifier = modifier.size(size).graphicsLayer { rotationZ = rotation.value },
        tint = tint,
    )
}
